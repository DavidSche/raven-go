package api

import (
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	maxFailedLoginAttempts = 5
	maxLoginFailureEntries = 1024
	loginFailureWindow     = 15 * time.Minute
	loginLockoutDuration   = 15 * time.Minute
)

type loginFailureState struct {
	failures        int
	windowStartedAt time.Time
	lockedUntil     time.Time
}

type LoginRateLimitDecision struct {
	Allowed    bool
	RetryAfter time.Duration
}

type LoginRateLimiter struct {
	mu       sync.Mutex
	failures map[string]*loginFailureState
	capacity int
	now      func() time.Time
}

func NewLoginRateLimiter() *LoginRateLimiter {
	return newLoginRateLimiterWithCapacity(maxLoginFailureEntries)
}

func newLoginRateLimiterWithCapacity(capacity int) *LoginRateLimiter {
	if capacity < 1 {
		capacity = 1
	}
	return &LoginRateLimiter{
		failures: make(map[string]*loginFailureState),
		capacity: capacity,
		now:      time.Now,
	}
}

func (l *LoginRateLimiter) Decide(key string) LoginRateLimitDecision {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.failures[key]
	if exists && now.Sub(state.windowStartedAt) >= loginFailureWindow && now.After(state.lockedUntil) {
		delete(l.failures, key)
		exists = false
	}
	if exists && now.Before(state.lockedUntil) {
		return LoginRateLimitDecision{
			Allowed:    false,
			RetryAfter: state.lockedUntil.Sub(now),
		}
	}
	return LoginRateLimitDecision{Allowed: true}
}

func (l *LoginRateLimiter) RecordFailure(key string) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.failures[key]; !exists {
		l.evictLocked(now)
	}
	state, exists := l.failures[key]
	if !exists || now.Sub(state.windowStartedAt) >= loginFailureWindow {
		state = &loginFailureState{windowStartedAt: now}
		l.failures[key] = state
	}

	state.failures++
	if state.failures >= maxFailedLoginAttempts {
		state.lockedUntil = now.Add(loginLockoutDuration)
	}
}

func (l *LoginRateLimiter) evictLocked(now time.Time) {
	for key, state := range l.failures {
		if now.Sub(state.windowStartedAt) >= loginFailureWindow && now.After(state.lockedUntil) {
			delete(l.failures, key)
		}
	}
	if len(l.failures) < l.capacity {
		return
	}

	oldestKey := ""
	var oldestStartedAt time.Time
	for key, state := range l.failures {
		older := state.windowStartedAt.Before(oldestStartedAt)
		tie := state.windowStartedAt.Equal(oldestStartedAt) && key < oldestKey
		if oldestKey == "" || older || tie {
			oldestKey = key
			oldestStartedAt = state.windowStartedAt
		}
	}
	if oldestKey != "" {
		delete(l.failures, oldestKey)
	}
}

func (l *LoginRateLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, key)
}

func loginRateLimitKey(c *gin.Context, username string) string {
	remoteIP := c.RemoteIP()
	if remoteIP == "" {
		remoteIP = c.Request.RemoteAddr
	}
	return remoteIP + "\x00" + strings.ToLower(username)
}

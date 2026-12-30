package api

import (
	"testing"
	"time"
)

func TestLoginRateLimiter_LocksAndExpires(t *testing.T) {
	current := time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)
	limiter := NewLoginRateLimiter()
	limiter.now = func() time.Time { return current }

	for attempt := 1; attempt < maxFailedLoginAttempts; attempt++ {
		limiter.RecordFailure("client\x00alice")
		if decision := limiter.Decide("client\x00alice"); !decision.Allowed {
			t.Fatalf("attempt %d unexpectedly locked: %+v", attempt, decision)
		}
	}

	limiter.RecordFailure("client\x00alice")
	decision := limiter.Decide("client\x00alice")
	if decision.Allowed {
		t.Fatal("fifth failed login must lock the key")
	}
	if decision.RetryAfter != loginLockoutDuration {
		t.Fatalf("retry after = %v, want %v", decision.RetryAfter, loginLockoutDuration)
	}

	current = current.Add(loginLockoutDuration - time.Second)
	if decision := limiter.Decide("client\x00alice"); decision.Allowed {
		t.Fatal("key must remain locked until lockout expires")
	}

	current = current.Add(2 * time.Second)
	if decision := limiter.Decide("client\x00alice"); !decision.Allowed {
		t.Fatalf("expired lockout must allow retry: %+v", decision)
	}

	limiter.RecordFailure("client\x00alice")
	if decision := limiter.Decide("client\x00alice"); !decision.Allowed {
		t.Fatalf("expired state must restart failure window: %+v", decision)
	}
}

func TestLoginRateLimiter_BoundsFailureStateMemory(t *testing.T) {
	current := time.Date(2026, 9, 13, 10, 0, 0, 0, time.UTC)
	limiter := newLoginRateLimiterWithCapacity(2)
	limiter.now = func() time.Time { return current }

	for attempt := 0; attempt < maxFailedLoginAttempts-1; attempt++ {
		limiter.RecordFailure("client\x00alice")
	}
	limiter.RecordFailure("client\x00bob")
	if len(limiter.failures) != 2 {
		t.Fatalf("failure state count = %d, want 2", len(limiter.failures))
	}

	current = current.Add(time.Nanosecond)
	limiter.RecordFailure("client\x00carol")
	if len(limiter.failures) != 2 {
		t.Fatalf("bounded failure state count = %d, want 2", len(limiter.failures))
	}
	if _, exists := limiter.failures["client\x00alice"]; exists {
		t.Fatal("oldest failure state must be evicted when capacity is reached")
	}
	if decision := limiter.Decide("client\x00alice"); !decision.Allowed {
		t.Fatalf("evicted key must start with a clean failure state: %+v", decision)
	}

	current = current.Add(time.Nanosecond)
	limiter.RecordFailure("client\x00bob")
	if len(limiter.failures) != 2 {
		t.Fatalf("failure state count after updating existing key = %d, want 2", len(limiter.failures))
	}
	if _, exists := limiter.failures["client\x00carol"]; !exists {
		t.Fatal("updating an existing key must not evict unrelated failure state")
	}
}

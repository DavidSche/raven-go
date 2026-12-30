package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/DavidSche/raven-go/internal/store/model"

	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const jwtSecretEnvKey = "raven_JWT_SECRET"
const defaultJWTExpiry = 24 * time.Hour

// 角色常量：与前端 users-page 的角色选项、doc/develop/api-contract-matrix.md 保持同源。
// 任意字符串角色一律视为非法（RequireRole 只按白名单匹配，避免拼写错误静默放行）。
const (
	RoleAdmin    = "admin"
	RoleOperator = "operator"
	RoleViewer   = "viewer"
)

// 密码策略（CreateUser / UpdateUser / ChangePassword 的唯一实现入口）。
const (
	minPasswordLength = 8
	maxPasswordLength = 128
)

// M24: httpOnly cookie 用于浏览器会话，JWT 同时通过 JSON body 返回以供 CLI/SDK 使用
const jwtCookieName = "raven_jwt_token"
const jwtCookieMaxAge = int(24 * time.Hour / time.Second)

type AuthHandler struct {
	dataStore    storeAdapter
	jwtSecret    []byte
	secureCookie bool
	loginLimiter *LoginRateLimiter
}

type storeAdapter interface {
	SaveUser(ctx context.Context, u *model.UserRecord) error
	GetUser(ctx context.Context, id string) (*model.UserRecord, error)
	GetUserByUsername(ctx context.Context, username string) (*model.UserRecord, error)
	UpdateUser(ctx context.Context, u *model.UserRecord) error
	ListUsers(ctx context.Context) ([]*model.UserRecord, error)
	DeleteUser(ctx context.Context, id string) error
	PatchUserLastLogin(ctx context.Context, id string) error

	SaveSystemConfig(ctx context.Context, c *model.SystemConfig) error
	GetSystemConfig(ctx context.Context, category, key string) (*model.SystemConfig, error)
	ListSystemConfigs(ctx context.Context, category string) ([]*model.SystemConfig, error)
	ListSystemConfigCategories(ctx context.Context) ([]string, error)
	DeleteSystemConfig(ctx context.Context, category, key string) error
	BatchSaveSystemConfigs(ctx context.Context, configs []*model.SystemConfig) error
}

// NewAuthHandler 创建认证处理器。
// JWT 密钥不可用（熵源失败）时返回错误而不是 panic 或使用空密钥：
// 空密钥意味着任何人都能伪造 token，必须由调用方在启动期显式失败。
func NewAuthHandler(dataStore storeAdapter, jwtSecretFromConfig string, secureCookie ...bool) (*AuthHandler, error) {
	secret, err := getJWTSecret(jwtSecretFromConfig)
	if err != nil {
		return nil, err
	}
	sc := len(secureCookie) > 0 && secureCookie[0]
	return &AuthHandler{
		dataStore:    dataStore,
		jwtSecret:    secret,
		secureCookie: sc,
		loginLimiter: NewLoginRateLimiter(),
	}, nil
}

func (h *AuthHandler) GetJWTSecret() []byte {
	return h.jwtSecret
}

func getJWTSecret(configSecret string) ([]byte, error) {
	// 优先级1: 配置文件 server.jwt_secret
	if configSecret != "" {
		return []byte(configSecret), nil
	}
	// 优先级2: 环境变量 raven_JWT_SECRET
	if envSecret := os.Getenv(jwtSecretEnvKey); envSecret != "" {
		return []byte(envSecret), nil
	}
	// 优先级3: 随机生成（每次重启 token 失效）
	log.Printf("[WARN] server.jwt_secret 未配置且 %s 环境变量未设置，使用随机生成的 JWT 密钥（服务器重启后所有已签发的 token 将失效）。生产环境请在 config.yaml 中设置 server.jwt_secret。", jwtSecretEnvKey)
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// rand.Read 失败时不能返回空密钥（空密钥 = 任意 token 可伪造），
		// 也不能 panic（库代码不应终止进程），而是把错误交给启动流程处理。
		return nil, fmt.Errorf("crypto/rand.Read failed: %w; set %s env or fix system entropy source", err, jwtSecretEnvKey)
	}
	return []byte(hex.EncodeToString(b)), nil
}

// validatePasswordPolicy 是密码写入路径的统一策略：
// 长度用 rune 计数（避免中文密码被按字节误判），拒绝空白密码。
func validatePasswordPolicy(password string) error {
	if utf8.RuneCountInString(password) < minPasswordLength {
		return fmt.Errorf("password must be at least %d characters", minPasswordLength)
	}
	if utf8.RuneCountInString(password) > maxPasswordLength {
		return fmt.Errorf("password must be at most %d characters", maxPasswordLength)
	}
	if strings.TrimSpace(password) == "" {
		return errors.New("password must not be blank")
	}
	return nil
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type LoginResponse struct {
	Token                  string      `json:"token"`
	ExpiresAt              time.Time   `json:"expires_at"`
	User                   UserPayload `json:"user"`
	PasswordChangeRequired bool        `json:"password_change_required,omitempty"`
}

type UserPayload struct {
	ID          string     `json:"id"`
	Username    string     `json:"username"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

// Login
// @Accept json
// @Produce json
// @Summary Login
// @Tags auth
// @Param body body LoginRequest true "Login credentials"
// @Success 200 {object} LoginResponse
// @Failure 400 {object} APIError
// @Failure 401 {object} APIError
// @Failure 403 {object} APIResponse
// @Failure 429 {object} APIError
// @Router /api/v1/auth/login [post]
func (h *AuthHandler) setJWTCookie(c *gin.Context, token string) {
	h.setSessionCookie(c, token, jwtCookieMaxAge)
}

func (h *AuthHandler) clearJWTCookie(c *gin.Context) {
	h.setSessionCookie(c, "", -1)
}

func (h *AuthHandler) setSessionCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     jwtCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		Secure:   h.secureCookie,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// ClearJWTCookie 导出包装，供 CompositeAuthMiddleware 中 cookie token 无效时清除
func (h *AuthHandler) ClearJWTCookie(c *gin.Context) {
	h.clearJWTCookie(c)
}

// signUserToken 是签发用户会话 JWT 的唯一实现（Login / ChangePassword 共用），
// 避免两处 claim 集合（sub/name/role/exp/iat/scope）各自漂移形成语义差异。
func (h *AuthHandler) signUserToken(user *model.UserRecord, passwordChangeRequired bool) (string, time.Time, error) {
	expiresAt := time.Now().Add(defaultJWTExpiry)
	claims := jwt.MapClaims{
		"sub":  user.ID,
		"name": user.Username,
		"role": user.Role,
		"exp":  expiresAt.Unix(),
		"iat":  time.Now().Unix(),
	}
	if passwordChangeRequired {
		claims["scope"] = passwordChangeScope
	}
	tokenString, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(h.jwtSecret)
	if err != nil {
		return "", time.Time{}, err
	}
	return tokenString, expiresAt, nil
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	attemptKey := loginRateLimitKey(c, req.Username)
	if decision := h.loginLimiter.Decide(attemptKey); !decision.Allowed {
		retryAfterSeconds := int64(decision.RetryAfter.Seconds())
		if retryAfterSeconds < 1 {
			retryAfterSeconds = 1
		}
		c.Header("Retry-After", strconv.FormatInt(retryAfterSeconds, 10))
		RespondError(c, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "too many failed login attempts")
		return
	}

	user, err := h.dataStore.GetUserByUsername(c.Request.Context(), req.Username)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to query user")
		return
	}
	if user == nil {
		h.loginLimiter.RecordFailure(attemptKey)
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid username or password")
		return
	}
	if user.Status != "active" {
		RespondError(c, http.StatusForbidden, "FORBIDDEN", "account is disabled")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		h.loginLimiter.RecordFailure(attemptKey)
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid username or password")
		return
	}

	h.loginLimiter.Reset(attemptKey)

	// ============================================================
	// P0-3: 默认密码强制修改语义
	//
	// 当 PasswordChangeRequired=true 时:
	//   - 返回 HTTP 403 + { code: "PASSWORD_EXPIRED" }
	//   - 仍发放 JWT，但带有 scope=password_change 限制
	//   - 受限 token 仅能访问 /auth/change-password
	//   - 前端 / CLI / SDK 行为一致
	//
	// 设计理由（Web/CLI/SDK 统一）：
	//   - 企业系统惯例（Jenkins/Harbor/GitLab 首次登录强制改密）
	//   - 不依赖前端跳转，所有客户端统一处理 403 响应
	//   - PasswordChangeRequired 通用化后可复用于 LDAP/90天过期
	// ============================================================
	tokenString, expiresAt, err := h.signUserToken(user, user.PasswordChangeRequired)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to generate token")
		return
	}

	// M24: 设置 httpOnly cookie
	h.setJWTCookie(c, tokenString)

	if err := h.dataStore.PatchUserLastLogin(c.Request.Context(), user.ID); err != nil {
		log.Printf("[WARN] failed to update last login time for user %s: %v", user.ID, err)
	}

	if user.PasswordChangeRequired {
		// 返回 403 而非 200，语义明确：认证通过但操作被条件限制
		RespondErrorWithData(c, http.StatusForbidden, "PASSWORD_EXPIRED", "password change required", LoginResponse{
			Token:                  tokenString,
			ExpiresAt:              expiresAt,
			User:                   userToPayload(user),
			PasswordChangeRequired: true,
		})
		return
	}

	RespondOK(c, LoginResponse{
		Token:     tokenString,
		ExpiresAt: expiresAt,
		User:      userToPayload(user),
	})
}

// GetCurrentUser
// @Accept json
// @Produce json
// @Summary Get CurrentUser
// @Tags auth
// @Success 200 {object} UserPayload
// @Failure 401 {object} APIError
// @Failure 404 {object} APIError
// @Security BearerAuth
// @Router /api/v1/auth/me [get]
func (h *AuthHandler) GetCurrentUser(c *gin.Context) {
	userID, exists := c.Get("userID")
	if !exists {
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	userIDStr, ok := userID.(string)
	if !ok || userIDStr == "" {
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	// 非数据库身份（匿名 / API Key）：角色必须与 CompositeAuthMiddleware 写入的 userRole 一致，
	// 否则前端会按错误角色渲染（曾把 API Key 误报为 viewer）。
	if userIDStr == authSourceAnonymous || userIDStr == authSourceAPIKey {
		role := RoleViewer
		if v, exists := c.Get("userRole"); exists {
			if r, ok := v.(string); ok && r != "" {
				role = r
			}
		}
		displayName := "Anonymous User"
		if userIDStr == authSourceAPIKey {
			displayName = "API Key"
		}
		RespondOK(c, UserPayload{
			ID:          userIDStr,
			Username:    userIDStr,
			DisplayName: displayName,
			Role:        role,
		})
		return
	}

	user, err := h.dataStore.GetUser(c.Request.Context(), userIDStr)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "user not found")
		return
	}

	RespondOK(c, userToPayload(user))
}

type CreateUserRequest struct {
	Username    string `json:"username" binding:"required"`
	Password    string `json:"password" binding:"required"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
}

// CreateUser
// @Accept json
// @Produce json
// @Summary Create a User
// @Tags auth
// @Param body body CreateUserRequest true "User details"
// @Success 201 {object} UserPayload
// @Failure 400 {object} APIError
// @Failure 409 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/users [post]
func (h *AuthHandler) CreateUser(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if err := validatePasswordPolicy(req.Password); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	existing, _ := h.dataStore.GetUserByUsername(c.Request.Context(), req.Username)
	if existing != nil {
		RespondError(c, http.StatusConflict, "CONFLICT", "username already exists")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to hash password")
		return
	}

	role := req.Role
	if role == "" {
		role = RoleViewer
	}
	if !isKnownRole(role) {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "unknown role: "+role)
		return
	}

	id := "user_" + generateID()
	user := &model.UserRecord{
		ID:           id,
		Username:     req.Username,
		PasswordHash: string(hash),
		DisplayName:  req.DisplayName,
		Role:         role,
		Status:       "active",
	}

	if err := h.dataStore.SaveUser(c.Request.Context(), user); err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_FAILED", err.Error())
		return
	}

	RespondCreated(c, userToPayload(user))
}

type UpdateUserRequest struct {
	DisplayName *string `json:"display_name"`
	Role        *string `json:"role"`
	Status      *string `json:"status"`
	Password    *string `json:"password"`
}

// UpdateUser
// @Accept json
// @Produce json
// @Summary Update a User
// @Tags auth
// @Param id path string true "id"
// @Param body body UpdateUserRequest true "User fields"
// @Success 200 {object} UserPayload
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/users/{id} [put]
func (h *AuthHandler) UpdateUser(c *gin.Context) {
	id := c.Param("id")

	user, err := h.dataStore.GetUser(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "user not found")
		return
	}

	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	if req.DisplayName != nil {
		user.DisplayName = *req.DisplayName
	}
	if req.Role != nil {
		if !isKnownRole(*req.Role) {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "unknown role: "+*req.Role)
			return
		}
		user.Role = *req.Role
	}
	if req.Status != nil {
		user.Status = *req.Status
	}
	if req.Password != nil && *req.Password != "" {
		if err := validatePasswordPolicy(*req.Password); err != nil {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		// 管理员重置密码时同样要求与原密码不同，避免「重置」实际是空操作。
		if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(*req.Password)) == nil {
			RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "new password must differ from the current password")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*req.Password), bcrypt.DefaultCost)
		if err != nil {
			RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to hash password")
			return
		}
		user.PasswordHash = string(hash)
	}

	if err := h.dataStore.UpdateUser(c.Request.Context(), user); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}

	RespondOK(c, userToPayload(user))
}

// ListUsers
// @Produce json
// @Summary List Users
// @Tags auth
// @Success 200 {object} map[string][]UserPayload
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/users [get]
func (h *AuthHandler) ListUsers(c *gin.Context) {
	users, err := h.dataStore.ListUsers(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	items := make([]UserPayload, 0, len(users))
	for _, u := range users {
		items = append(items, userToPayload(u))
	}

	RespondOK(c, gin.H{"items": items})
}

// DeleteUser
// @Produce json
// @Summary Delete a User
// @Tags auth
// @Param id path string true "id"
// @Success 200 {object} APIResponse
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/users/{id} [delete]
func (h *AuthHandler) DeleteUser(c *gin.Context) {
	id := c.Param("id")

	if err := h.dataStore.DeleteUser(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "deleted"})
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

// ChangePassword
// @Accept json
// @Produce json
// @Summary Change Password
// @Tags auth
// @Param body body ChangePasswordRequest true "Old and new password"
// @Success 200 {object} LoginResponse
// @Failure 400 {object} APIError
// @Failure 401 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/auth/change-password [post]
func (h *AuthHandler) ChangePassword(c *gin.Context) {
	userID, exists := c.Get("userID")
	if !exists {
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	userIDStr, ok := userID.(string)
	if !ok || userIDStr == "" {
		RespondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	if err := validatePasswordPolicy(req.NewPassword); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	user, err := h.dataStore.GetUser(c.Request.Context(), userIDStr)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", "user not found")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.OldPassword)); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "current password is incorrect")
		return
	}

	if req.NewPassword == req.OldPassword {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "new password must differ from the current password")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to hash password")
		return
	}
	user.PasswordHash = string(hash)

	// 改密成功后清除 PasswordChangeRequired 标记
	user.PasswordChangeRequired = false

	if err := h.dataStore.UpdateUser(c.Request.Context(), user); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}

	// 生成新 JWT（移除了 scope=password_change 限制）
	tokenString, expiresAt, err := h.signUserToken(user, false)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to generate new token")
		return
	}

	// M24: 改密成功，更新 httpOnly cookie
	h.setJWTCookie(c, tokenString)

	RespondOK(c, LoginResponse{
		Token:     tokenString,
		ExpiresAt: expiresAt,
		User:      userToPayload(user),
	})
}

// Logout 清除 httpOnly cookie
// @Produce json
// @Summary Logout
// @Tags auth
// @Success 200 {object} APIResponse
// @Router /api/v1/auth/logout [post]
func (h *AuthHandler) Logout(c *gin.Context) {
	h.clearJWTCookie(c)
	RespondOK(c, gin.H{"message": "logged out"})
}

// RequireRole 按角色白名单放行。缺失 userRole 或类型不是 string 时一律 403：
// 直接 userRole.(string) 在上下文被污染时会 panic，把权限不足升级为 500/进程级故障。
func (h *AuthHandler) RequireRole(roles ...string) gin.HandlerFunc {
	roleSet := make(map[string]bool, len(roles))
	for _, r := range roles {
		roleSet[r] = true
	}
	return func(c *gin.Context) {
		rawRole, exists := c.Get("userRole")
		if !exists {
			RespondError(c, http.StatusForbidden, "FORBIDDEN", "insufficient permissions")
			c.Abort()
			return
		}
		role, ok := rawRole.(string)
		if !ok || !roleSet[role] {
			RespondError(c, http.StatusForbidden, "FORBIDDEN", "insufficient permissions")
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireOperator 放行 admin/operator：用于「可回滚的日常写操作」（创建/更新/启动/停止/重载）。
func (h *AuthHandler) RequireOperator() gin.HandlerFunc {
	return h.RequireRole(RoleAdmin, RoleOperator)
}

// isKnownRole 校验角色取值，避免写入拼写错误的角色（该用户之后既不是 admin 也不是 viewer）。
func isKnownRole(role string) bool {
	switch role {
	case RoleAdmin, RoleOperator, RoleViewer:
		return true
	default:
		return false
	}
}

func userToPayload(u *model.UserRecord) UserPayload {
	return UserPayload{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        u.Role,
		Status:      u.Status,
		LastLoginAt: u.LastLoginAt,
	}
}

var (
	idFallbackCounter atomic.Uint64
	warnEntropyOnce   sync.Once
)

// randomHex 返回 n 字节的随机 hex 字符串；熵源不可用时返回 ok=false 由调用方降级。
func randomHex(n int) (string, bool) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		warnEntropyOnce.Do(func() {
			log.Printf("[ERROR] crypto/rand.Read failed: %v; falling back to time+counter identifiers (weaker uniqueness)", err)
		})
		return "", false
	}
	return hex.EncodeToString(b), true
}

// generateID 生成用户 ID 随机后缀。
// 熵源失败时不再忽略错误返回空串（会造成 user_ 重复 ID 覆盖数据），
// 而是降级为「时间戳 + 单调计数器」，保证同进程内唯一。
func generateID() string {
	if id, ok := randomHex(6); ok {
		return id
	}
	return fmt.Sprintf("%x%04x", time.Now().UnixNano(), idFallbackCounter.Add(1)&0xffff)
}

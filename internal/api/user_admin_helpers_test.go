package api

// =============================================================================
// 用户管理 P0 契约回归测试装配辅助（user_admin_handler_test.go 专用）
// =============================================================================

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
)

// ginNewWithRole 返回注入固定角色的最小路由（模拟中间件身份注入后到达 handler）。
func ginNewWithRole(role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", "test-admin")
		c.Set("userRole", role)
		c.Next()
	})
	return r
}

// jsonUnmarshalStrict 解码 JSON 响应体。
func jsonUnmarshalStrict(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

// response.go
package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// APIError API 错误结构
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// APIResponse 统一 API 响应结构
type APIResponse struct {
	Success bool      `json:"success"`
	Data    any       `json:"data,omitempty"`
	Error   *APIError `json:"error,omitempty"`
}

func RespondOK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, APIResponse{Success: true, Data: data})
}

func RespondCreated(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, APIResponse{Success: true, Data: data})
}

func RespondError(c *gin.Context, status int, code, message string) {
	c.JSON(status, APIResponse{
		Success: false,
		Error:   &APIError{Code: code, Message: message},
	})
}

func RespondErrorWithData(c *gin.Context, status int, code, message string, data any) {
	c.JSON(status, APIResponse{
		Success: false,
		Error:   &APIError{Code: code, Message: message},
		Data:    data,
	})
}

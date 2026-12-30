package api

import (
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/gin-gonic/gin"
)

func sanitizedRequestLogger() gin.HandlerFunc {
	return gin.LoggerWithFormatter(sanitizedLogFormatter)
}

func sanitizedRequestLoggerTo(output io.Writer) gin.HandlerFunc {
	return gin.LoggerWithConfig(gin.LoggerConfig{
		Formatter: sanitizedLogFormatter,
		Output:    output,
	})
}

func sanitizedLogFormatter(param gin.LogFormatterParams) string {
	param.Path = sanitizeRequestPath(param.Path)
	return fmt.Sprintf(
		"[GIN] %v | %3d | %13v | %-7s %s\n",
		param.TimeStamp.Format(time.RFC3339),
		param.StatusCode,
		param.Latency,
		param.Method,
		param.Path,
	)
}

func sanitizeRequestPath(rawPath string) string {
	parsed, err := url.Parse(rawPath)
	if err != nil {
		return rawPath
	}
	query := parsed.Query()
	if query.Get("token") == "" {
		return rawPath
	}
	query.Set("token", "[REDACTED]")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

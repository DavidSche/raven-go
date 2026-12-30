package cvat

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// 测试辅助：最小 server、HTTP 记录、HMAC 计算
// ============================================================

// newMinimalServer 创建单 handler 的 httptest server
func newMinimalServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

// readAllBody 读取并关闭请求 body，返回字符串
func readAllBody(t *testing.T, r *http.Request) string {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(body)
}

// jsonUnmarshalString 是 json.Unmarshal 的字符串签名辅助
func jsonUnmarshalString(data string, v any) error {
	return json.Unmarshal([]byte(data), v)
}

// computeHMACHex 计算 HMAC-SHA256 裸 hex 签名（CVAT X-Signature-256 格式）
func computeHMACHex(t *testing.T, secret string, body []byte) string {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// serveRawWebhook 用 httptest.ResponseRecorder 调用 HandleRawWebhook，
// 返回状态码与响应体。
func serveRawWebhook(t *testing.T, d *CvatDriver, body []byte, signature string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/integrations/cvat/webhook", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if signature != "" {
		req.Header.Set("X-Signature-256", signature)
	}
	rec := httptest.NewRecorder()
	d.HandleRawWebhook(rec, req)
	return rec.Code, rec.Body.String()
}

// newTestDriverWithDetector 构造带自定义检测函数的已启动 driver
func newTestDriverWithDetector(t *testing.T, f *fakeCVATServer,
	detect func(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error)) *CvatDriver {
	t.Helper()
	cfg := map[string]any{
		"cvat_url":        f.server.URL,
		"auth_mode":       "token",
		"token":           "test-token",
		"data_dir":        t.TempDir(),
		"export_root_dir": t.TempDir(),
	}
	driver, err := NewCvatDriver(cfg, &integration.InferenceService{Detect: detect})
	if err != nil {
		t.Fatalf("NewCvatDriver: %v", err)
	}
	d := driver.(*CvatDriver)
	d.exportPollInterval = 5 * time.Millisecond
	if err := d.Start(); err != nil {
		t.Fatalf("driver Start: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop() })
	return d
}

var (
	_ = strings.TrimSpace // 引用保持（部分用例扩展使用）
	_ = bytes.MinRead
)

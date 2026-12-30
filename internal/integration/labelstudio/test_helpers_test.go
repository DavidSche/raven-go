package labelstudio

import (
	"context"
	"errors"
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/pkg/types"
)

// errorsAs 是 errors.As 的测试辅助别名（用例文件少带一个导入）
func errorsAs(err error, target any) bool {
	return errors.As(err, target)
}

// atomicInt32 是 sync/atomic.Int32 的别名（fake server 计数用）
type atomicInt32 = atomic.Int32

// detectionT 与 imageRect 为测试辅助别名（避免用例文件重复导入）
type detectionT = types.Detection

func imageRect(x0, y0, x1, y1 int) image.Rectangle {
	return image.Rect(x0, y0, x1, y1)
}

// newLSTestDriverWithDetector 构造带自定义检测函数的已启动 LS driver
func newLSTestDriverWithDetector(t *testing.T, f *fakeLSServer,
	detect func(ctx context.Context, img image.Image, modelKey string) ([]*types.Detection, error)) *LabelStudioDriver {
	t.Helper()
	cfg := map[string]any{
		"ls_url":          f.server.URL,
		"ls_api_token":    "refresh-token-1",
		"export_root_dir": t.TempDir(),
	}
	driver, err := NewLabelStudioDriver(cfg, &integration.InferenceService{Detect: detect})
	if err != nil {
		t.Fatalf("NewLabelStudioDriver: %v", err)
	}
	d := driver.(*LabelStudioDriver)
	d.pushRetryDelay = time.Millisecond
	if err := d.Start(); err != nil {
		t.Fatalf("driver Start: %v", err)
	}
	t.Cleanup(func() { _ = d.Stop() })
	return d
}

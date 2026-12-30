package events

// webhook_private_networks_test.go — 本包既有 webhook 测试使用 httptest（127.0.0.1），
// 默认的 SSRF 防护会拒绝回环地址。这里统一为测试进程放行私网地址
// （生产默认仍为 fail-closed；SSRF 校验本身在 webhook_subscriber_ssrf_test.go 中用显式配置测试）。

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if err := os.Setenv("RAVEN_WEBHOOK_ALLOW_PRIVATE_NETWORKS", "true"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

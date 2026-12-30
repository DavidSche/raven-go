package app

// ============================================================================
// Q6-T03 Bootstrap 装配契约测试（§5.6：internal/app ≥45%，基线 27.1%）
//
// Oracle：
//   - 成功装配（临时 SQLite + AutoSync + 空模型目录 → 零 ONNX 加载）：
//     Store/组件字段就绪、临时 DB 含种子数据（种子 admin）、rootCtx 可取消
//   - 失败路径：store 驱动级错误（postgres 缺 DSN / 不支持的驱动）按
//     Bootstrap 返回错误收敛，且不泄漏进程副作用（EventBus 由 Shutdown
//     的幂等 sync.Once 统一清理）
//   - Shutdown 幂等：资源字段置空后重复调用不 panic
//
// 清理纪律：成功路径只 rootCancel + Store.Close()（不触碰进程级
// ShutdownEventBus —— 它是 sync.Once，先停会殃及同进程其他测试的全局总线；
// 既有 TestApp_Shutdown_NilFields 已覆盖经 Shutdown 的完整路径）。
// ============================================================================

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/scenario"
)

// bootstrapCfg 返回可全链路装配的最小配置：
//   - 临时 SQLite（自动迁移 + WAL 关闭以加速）
//   - AutoSync=true + 空临时模型目录 → seedModels 跳过默认模型、
//     ScanAndSync 空转（零 ONNX 引擎加载，测试确定性）
//   - 日志输出到临时文件，避免污染仓库 logs/
func bootstrapCfg(t *testing.T) *config.Config {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.DefaultConfig()
	cfg.Store = config.StoreConfig{
		Driver:       "sqlite",
		DSN:          filepath.Join(tmp, "e2e.db"),
		AutoMigrate:  true,
		MaxOpenConns: 1,
	}
	cfg.AI.AutoSync = true
	cfg.AI.ModelsDir = filepath.Join(tmp, "models-empty") // 不创建 → 扫描空转
	cfg.AI.UseCUDA = false
	cfg.AI.OnnxLibPath = filepath.Join(tmp, "unused.dll")
	cfg.Logging.Output = filepath.Join(tmp, "server.log")
	cfg.Logging.RotateDaily = false
	cfg.Channel.MaxChannels = 4
	cfg.Server.Port = 0 // 不监听（Bootstrap 不启动 HTTP，防御性）
	return cfg
}

func TestBootstrap_FullAssemblyOnTempSQLite(t *testing.T) {
	cfg := bootstrapCfg(t)

	a, err := Bootstrap(cfg)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if a == nil {
		t.Fatal("Bootstrap returned nil app without error")
	}

	// Windows 清理纪律：任何后续断言失败（含 t.Fatal）都必须先释放 DB 句柄，
	// 否则 TempDir RemoveAll 撞上打开的 sqlite 文件（实测 "being used by
	// another process"）。Close 幂等，与尾部显式 Close 并存安全。
	t.Cleanup(func() {
		if a.rootCancel != nil {
			a.rootCancel()
		}
		_ = a.Store.Close()
	})

	// 装配完整性：核心组件字段全部就绪
	if a.Store == nil {
		t.Fatal("App.Store is nil after Bootstrap")
	}
	if a.ChannelMgr == nil {
		t.Fatal("App.ChannelMgr is nil after Bootstrap")
	}
	if a.InferenceMgr == nil {
		t.Fatal("App.InferenceMgr is nil after Bootstrap")
	}
	if a.IntegrationMgr == nil {
		t.Fatal("App.IntegrationMgr is nil after Bootstrap")
	}
	if a.EventBus == nil {
		t.Fatal("App.EventBus is nil after Bootstrap")
	}
	// ScenarioMgr 契约：Bootstrap 不装配（由 main.go 路由初始化后经
	// SetScenarioManager 注入），此刻必须为 nil；setter 可注入任意实例。
	if a.ScenarioMgr != nil {
		t.Error("ScenarioMgr should be nil after Bootstrap (wired later via SetScenarioManager)")
	}
	a.SetScenarioManager(&scenario.Manager{})
	if a.ScenarioMgr == nil {
		t.Error("SetScenarioManager must store the provided instance")
	}
	if a.WebSocketSub == nil {
		t.Fatal("App.WebSocketSub is nil after Bootstrap")
	}
	if a.NotifSvc == nil {
		t.Fatal("App.NotifSvc is nil after Bootstrap")
	}
	if a.DriverRegistry == nil {
		t.Fatal("App.DriverRegistry is nil after Bootstrap")
	}
	if a.rootCtx == nil || a.rootCancel == nil {
		t.Fatal("root context/cancel not initialized")
	}

	// 数据落地契约：临时库已种子化（SyncConfigWithStore 的业务配置来源）
	if _, err := a.Store.GetSystemConfig(context.Background(), "channel", "max_channels"); err != nil {
		t.Errorf("seeded system config missing in bootstrap store: %v", err)
	}
	if _, err := a.Store.GetAIGlobalConfig(context.Background(), "use_cuda"); err != nil {
		t.Errorf("seeded ai global config missing: %v", err)
	}
	u, err := a.Store.GetUserByUsername(context.Background(), "admin")
	if err != nil || u == nil {
		t.Errorf("seeded admin missing: u=%v err=%v", u, err)
	}

	// DriverRegistry 契约：生产驱动注册齐全
	types := a.DriverRegistry.ListTypes()
	have := map[string]bool{}
	for _, ty := range types {
		have[ty] = true
	}
	if !have["cvat"] || !have["label_studio"] {
		t.Errorf("DriverRegistry types = %v, want cvat + label_studio", types)
	}

	// 生命周期：rootCtx 可取消（所有后台 goroutine 的根）
	a.rootCancel()
	select {
	case <-a.RootContext().Done():
	default:
		t.Error("RootContext not cancelled after rootCancel()")
	}

	// 清理由 t.Cleanup 统一执行（rootCancel + Store.Close），确保任意
	// 失败路径都先释放句柄再删除临时目录
}

func TestBootstrap_StoreDriverError_PostgresWithoutDSN(t *testing.T) {
	cfg := bootstrapCfg(t)
	cfg.Store.Driver = "postgres"
	cfg.Store.DSN = "" // postgres 必须显式 DSN

	a, err := Bootstrap(cfg)
	if err == nil {
		t.Fatal("expected error for postgres without DSN")
	}
	if a != nil {
		t.Error("app must be nil on bootstrap failure")
	}
}

func TestBootstrap_StoreDriverError_UnknownDriver(t *testing.T) {
	cfg := bootstrapCfg(t)
	cfg.Store.Driver = "oracle"

	a, err := Bootstrap(cfg)
	if err == nil {
		t.Fatal("expected error for unsupported driver")
	}
	if a != nil {
		t.Error("app must be nil on bootstrap failure")
	}
}

func TestApp_Shutdown_IdempotentAfterBootstrap(t *testing.T) {
	cfg := bootstrapCfg(t)
	a, err := Bootstrap(cfg)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 第一次：完整优雅停机（内部走 ShutdownEventBus —— sync.Once 幂等）
	a.Shutdown(ctx)
	// 第二次：资源字段仍在但句柄已关，不得 panic（双停防护契约）
	a.Shutdown(ctx)

	// 兜底：Shutdown 异步日志路径可能晚于 TempDir 清理，确保句柄释放
	t.Cleanup(func() { _ = a.Store.Close() })
}

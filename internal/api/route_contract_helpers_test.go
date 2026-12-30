package api

// =============================================================================
// 路由契约矩阵测试装配辅助（route_contract_matrix_test.go 专用）
// =============================================================================

import (
	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/simulation"
)

// newContractSimulationService 与生产装配一致的仿真服务（零模型，不加载任何 ONNX 引擎）。
func newContractSimulationService(cfg *config.Config, mgr *inference.Manager) *simulation.Service {
	return simulation.NewService(cfg, mgr)
}

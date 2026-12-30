package pipeline

// M1: 原 DepthEngineProvider 接口（返回 inference.DepthEngine）及
// depthProviderAdapter / depthEngineAdapter 已删除。
// pipeline 根包现在直接使用 core.DepthEngineProvider（返回 core.DepthEngine）。
// inference → core 的适配由 scenario 包负责（scenario/depth_adapter.go），
// 使 pipeline 根包不再直接依赖 internal/inference。

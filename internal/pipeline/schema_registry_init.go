package pipeline

import (
	"github.com/DavidSche/raven-go/internal/pipeline/core"
)

// BuildSchemaRegistry — 构建所有 Stage 的 JSON Schema 缓存
// 启动时调用一次，API 请求直接返回缓存
//
// Now collects ConfigZero from ComponentRegistry automatically,
// no longer needs manual configTypes map.
func BuildSchemaRegistry() (*core.SchemaRegistry, error) {
	configTypes := make(map[string]any)

	// Collect ConfigZero from all registered stage components
	for _, comp := range core.ListComponents(core.ComponentStage) {
		if comp.ConfigZero != nil {
			configTypes[comp.Name] = comp.ConfigZero
		}
	}

	return core.NewSchemaRegistry(configTypes)
}

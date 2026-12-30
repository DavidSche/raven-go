package integration

// ============================================================
// 横切关注点：ConfigDecoder
//
// 所有集成的配置解析统一接口。
// 目标：Driver 不再自行写 config["xxx"] + switch type 模式，
// 而是由 ConfigDecoder 统一将 map[string]any 解码为强类型配置结构体。
//
// 每个集成定义自己的 Config struct，实现 DecodeFromMap 方法。
// Manager 层在 Create Driver 前先完成解码。
// ============================================================

// ConfigDecoder 将原始配置（map[string]any）解码为强类型配置。
type ConfigDecoder interface {
	// DecodeFromMap 解析 raw 配置并应用到接收者。
	// 接收者应为具体配置结构体指针。
	DecodeFromMap(raw map[string]any) error
}

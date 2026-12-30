package depth

// DepthConfig — 深度估算参数（Struct Tag 自动生成 JSON Schema）
type DepthConfig struct {
	ModelKey string `json:"model_key" title:"Model Key" desc:"Depth estimation model identifier" default:"depth_anything_v3" raven_ref:"model"`
}

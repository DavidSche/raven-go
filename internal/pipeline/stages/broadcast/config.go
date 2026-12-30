// M6: 修正包名，与目录名一致（规范 §9.2）
package broadcast

// BroadcastConfig — 流分发参数（Struct Tag 自动生成 JSON Schema）
type BroadcastConfig struct {
	Enabled bool `json:"enabled" title:"Enabled" desc:"Enable result broadcasting to subscribers" default:"true"`
}

// M6: 修正包名，与目录名一致（规范 §9.2）
package motion_compensation

// MotionCompensationConfig — 运动补偿参数（Struct Tag 自动生成 JSON Schema）
type MotionCompensationConfig struct {
	MaxLagMs int `json:"max_lag_ms" title:"Max Lag (ms)" desc:"Maximum inference lag in ms to apply motion compensation" default:"500" minimum:"0" maximum:"5000"`
}

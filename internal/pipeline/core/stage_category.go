package core

// StageCategory — Stage 分类枚举
// metadata.json 的 category 字段必须使用这些常量，启动时校验合法性
type StageCategory string

const (
	CategoryInput      StageCategory = "input"
	CategoryProcessing StageCategory = "processing"
	CategoryAnalytics  StageCategory = "analytics"
	CategoryOutput     StageCategory = "output"
)

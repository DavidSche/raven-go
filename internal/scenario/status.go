package scenario

// ScenarioStatus 是场景生命周期的持久化状态。
type ScenarioStatus string

const (
	// ScenarioStatusDraft 草稿/未部署（DB DEFAULT）
	ScenarioStatusDraft ScenarioStatus = "draft"
	// ScenarioStatusActive 已部署/运行中
	ScenarioStatusActive ScenarioStatus = "active"
	// ScenarioStatusPaused 已停止（可重新部署）
	ScenarioStatusPaused ScenarioStatus = "paused"
)

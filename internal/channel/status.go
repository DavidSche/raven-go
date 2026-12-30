package channel

// 持久化状态（DB status 字段取值）——单一事实源
type PersistStatus string

const (
	PersistStatusRunning PersistStatus = "running"
	PersistStatusStopped PersistStatus = "stopped"
	PersistStatusFailed  PersistStatus = "failed"
)

// 期望态（DB desired_status 字段）：用户最近一次显式意图
type DesiredStatus string

const (
	DesiredRunning DesiredStatus = "running"
	DesiredStopped DesiredStatus = "stopped"
)

// NormalizePersistStatus 将任意状态字符串归一化为合法的 PersistStatus，
// 未知值映射为 stopped。
func NormalizePersistStatus(s string) PersistStatus {
	switch PersistStatus(s) {
	case PersistStatusRunning, PersistStatusStopped, PersistStatusFailed:
		return PersistStatus(s)
	}
	return PersistStatusStopped
}

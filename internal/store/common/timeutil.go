package common

import "time"

// ============================================================
// P3-1: 时间解析工具
//
// SQLite 存储的 DATETIME 格式不确定（取决于 PRAGMA 设置），
// 需要尝试多种常见格式。
// PostgreSQL 使用 TIMESTAMPTZ 原生类型，无需此函数。
// ============================================================

// parseTimeFormats 尝试的 SQLite 时间格式列表
var parseTimeFormats = []string{
	time.RFC3339,
	"2006-01-02T15:04:05Z",
	"2006-01-02T15:04:05.000Z",
	"2006-01-02T15:04:05.000-07:00",
	"2006-01-02 15:04:05",
	"2006-01-02 15:04:05.000",
	"2006-01-02 15:04:05.999999999",
}

// ParseSQLiteTime 统一解析 SQLite 返回的时间字符串。
// 返回 zero time 表示解析失败（避免调用方每次都检查 error）。
func ParseSQLiteTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, f := range parseTimeFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// ParseSQLiteTimePtr 同 ParseSQLiteTime，但返回指针。
// 适用于可选时间字段。
func ParseSQLiteTimePtr(s string) *time.Time {
	if s == "" {
		return nil
	}
	t := ParseSQLiteTime(s)
	if t.IsZero() {
		return nil
	}
	return &t
}

// FormatSQLiteTime 将 time.Time 格式化为 SQLite datetime 格式。
func FormatSQLiteTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05.999999999")
}

// FormatSQLiteTimePtr 同 FormatSQLiteTime，但接受指针。
func FormatSQLiteTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05.999999999")
}

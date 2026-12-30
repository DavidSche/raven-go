package common

import (
	"database/sql"
	"time"
)

// ============================================================
// P3-完整: 统一 Repository
//
// 所有 CRUD 方法使用 SQLDialect 消除 PG/SQLite 方言差异。
// 时间字段使用 interface{} 扫描兼容两种后端。
// ============================================================

// Repository 提供所有实体类型的共享 CRUD 操作
type Repository struct {
	DB      *sql.DB
	Dialect SQLDialect
	// TimeParse 用于 SQLite 时间解析（PG 无需使用）
	TimeParse func(string) time.Time
	// TimeFormat 用于 SQLite 时间格式化
	TimeFormat func(time.Time) string
}

// NewRepository 创建统一 Repository
func NewRepository(db *sql.DB, dialect SQLDialect) *Repository {
	return &Repository{
		DB:      db,
		Dialect: dialect,
	}
}

// WithSQLiteTime 启用 SQLite 时间解析支持
func (r *Repository) WithSQLiteTime(parseFn func(string) time.Time, formatFn func(time.Time) string) *Repository {
	r.TimeParse = parseFn
	r.TimeFormat = formatFn
	return r
}

// scanTime 统一扫描时间字段，兼容 PG (time.Time) 和 SQLite (string)
func (r *Repository) scanTime(v interface{}) time.Time {
	if v == nil {
		return time.Time{}
	}
	switch tv := v.(type) {
	case time.Time:
		return tv
	case string:
		if r.TimeParse != nil {
			return r.TimeParse(tv)
		}
		return ParseSQLiteTime(tv)
	case []byte:
		s := string(tv)
		if r.TimeParse != nil {
			return r.TimeParse(s)
		}
		return ParseSQLiteTime(s)
	}
	return time.Time{}
}

// scanTimePtr 扫描可选时间字段
func (r *Repository) scanTimePtr(v interface{}) *time.Time {
	t := r.scanTime(v)
	if t.IsZero() {
		return nil
	}
	return &t
}

// formatTime 格式化时间（SQLite 需要）
func (r *Repository) formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if r.TimeFormat != nil {
		return r.TimeFormat(t)
	}
	return t.Format("2006-01-02 15:04:05")
}

// formatTimePtr 格式化可选时间指针
func (r *Repository) formatTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return r.formatTime(*t)
}

// formatTimeOrNil 返回时间参数（nil 表示 SQL NULL，兼容 PG TIMESTAMPTZ）。
// SQLite 无类型约束，空字符串也能存储；PG 严格类型检查下须传递 nil。
func (r *Repository) formatTimeOrNil(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return r.formatTime(t)
}

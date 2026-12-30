package common

import (
	"fmt"
)

// ============================================================
// P3-完整: SQL 方言抽象
//
// 消除 PostgreSQL 和 SQLite 之间 ~3800 行 CRUD 重复代码。
// 差异点集中在：
//   1. 参数占位符：$1  vs ?
//   2. 时间函数：NOW() vs CURRENT_TIMESTAMP
//   3. 时间类型：TIMESTAMPTZ vs DATETIME（Go 侧处理）
// ============================================================

// SQLDialect 抽象 SQL 方言差异
type SQLDialect interface {
	// Placeholder 返回第 i 个参数占位符（0-indexed）
	Placeholder(i int) string

	// Placeholders 返回前 n 个占位符，逗号分隔
	Placeholders(n int) string

	// Now 返回当前时间表达式
	Now() string

	// OnConflictDoNothing 返回 INSERT 的冲突忽略子句
	OnConflictDoNothing() string
}

// PostgresDialect PostgreSQL SQL 方言
type PostgresDialect struct{}

func (PostgresDialect) Placeholder(i int) string { return fmt.Sprintf("$%d", i+1) }

func (d PostgresDialect) Placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	s := make([]byte, 0, n*3)
	for i := 0; i < n; i++ {
		if i > 0 {
			s = append(s, ',', ' ')
		}
		s = append(s, []byte(fmt.Sprintf("$%d", i+1))...)
	}
	return string(s)
}

func (PostgresDialect) Now() string { return "NOW()" }

func (PostgresDialect) OnConflictDoNothing() string { return "ON CONFLICT DO NOTHING" }

// SQLiteDialect SQLite 方言
type SQLiteDialect struct{}

func (SQLiteDialect) Placeholder(i int) string { return "?" }

func (d SQLiteDialect) Placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	s := make([]byte, n*2)
	for i := 0; i < n; i++ {
		j := i * 2
		s[j] = '?'
		if i < n-1 {
			s[j+1] = ','
			s[j+2] = ' '
		}
	}
	return string(s)
}

func (SQLiteDialect) Now() string { return "CURRENT_TIMESTAMP" }

func (SQLiteDialect) OnConflictDoNothing() string { return "ON CONFLICT DO NOTHING" }

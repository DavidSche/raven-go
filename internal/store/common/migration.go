package common

import (
	"database/sql"
	"fmt"
)

// ============================================================
// P3-2: 统一 Migration Runner
//
// PostgreSQL 和 SQLite 的迁移逻辑完全相同：
//   1. 创建 schema_migrations 表
//   2. 获取当前最大版本号
//   3. 按顺序执行未应用的迁移
//
// 差异仅为 INSERT 占位符（$1 vs ?）。
// ============================================================

// Migration 单个迁移项
type Migration struct {
	Version int
	SQL     string
}

// Migrator 管理数据库迁移
type Migrator struct {
	db          *sql.DB
	migrations  []Migration
	placeholder string
}

// NewMigrator 创建迁移管理器。
// placeholder 为参数占位符（PostgreSQL: "$1", SQLite: "?"）。
func NewMigrator(db *sql.DB, migrations []Migration, placeholder string) *Migrator {
	return &Migrator{
		db:          db,
		migrations:  migrations,
		placeholder: placeholder,
	}
}

// Run 执行所有未应用的迁移
func (m *Migrator) Run() error {
	// 创建 schema_migrations 表（如未存在）
	if _, err := m.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	// 获取当前最大版本号
	var currentVersion int
	if err := m.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&currentVersion); err != nil {
		return fmt.Errorf("query current schema version: %w", err)
	}

	// 按顺序执行迁移
	for _, mf := range m.migrations {
		if mf.Version <= currentVersion {
			continue
		}

		if err := m.apply(mf); err != nil {
			return fmt.Errorf("apply migration v%d: %w", mf.Version, err)
		}
	}

	return nil
}

// apply 在事务中执行单个迁移
func (m *Migrator) apply(mf Migration) error {
	tx, err := m.db.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// 执行迁移 SQL
	if _, err := tx.Exec(mf.SQL); err != nil {
		return fmt.Errorf("exec migration v%d: %w", mf.Version, err)
	}

	// 记录迁移版本
	insertSQL := fmt.Sprintf("INSERT INTO schema_migrations (version) VALUES (%s)", m.placeholder)
	if _, err := tx.Exec(insertSQL, mf.Version); err != nil {
		return fmt.Errorf("record migration v%d: %w", mf.Version, err)
	}

	return tx.Commit()
}

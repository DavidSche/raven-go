package sqlite

import (
	"sort"
	"strings"
	"testing"
)

func TestMigrationList_VersionsAreSequential(t *testing.T) {
	if len(migrationList) == 0 {
		t.Fatal("migrationList is empty")
	}

	for i, m := range migrationList {
		expectedVersion := i + 1
		if m.version != expectedVersion {
			t.Errorf("migrationList[%d].version = %d, want %d", i, m.version, expectedVersion)
		}
	}
}

func TestMigrationList_NoDuplicateVersions(t *testing.T) {
	seen := make(map[int]bool)
	for _, m := range migrationList {
		if seen[m.version] {
			t.Errorf("duplicate migration version: %d", m.version)
		}
		seen[m.version] = true
	}
}

func TestMigrationList_SortedByVersion(t *testing.T) {
	sorted := make([]int, len(migrationList))
	for i, m := range migrationList {
		sorted[i] = m.version
	}
	if !sort.IntsAreSorted(sorted) {
		t.Error("migrationList is not sorted by version")
	}
}

func TestMigrationList_AllSQLNotEmpty(t *testing.T) {
	for _, m := range migrationList {
		trimmed := strings.TrimSpace(m.sql)
		if trimmed == "" {
			t.Errorf("migration v%d has empty SQL", m.version)
		}
	}
}

func TestMigrationList_SQLStartsWithValidKeyword(t *testing.T) {
	validKeywords := []string{
		"CREATE", "ALTER", "INSERT", "UPDATE", "DELETE", "DROP", "PRAGMA",
	}
	for _, m := range migrationList {
		// 跳过 SQL 注释行开头的迁移
		sql := strings.TrimSpace(m.sql)
		for strings.HasPrefix(sql, "--") {
			idx := strings.Index(sql, "\n")
			if idx < 0 {
				break
			}
			sql = strings.TrimSpace(sql[idx+1:])
		}
		upper := strings.ToUpper(sql)
		hasValidPrefix := false
		for _, kw := range validKeywords {
			if strings.HasPrefix(upper, kw) {
				hasValidPrefix = true
				break
			}
		}
		if !hasValidPrefix {
			t.Errorf("migration v%d SQL doesn't start with a valid keyword after stripping comments: %.50s...", m.version, sql)
		}
	}
}

func TestMigrationList_LastVersionIsMax(t *testing.T) {
	if len(migrationList) == 0 {
		return
	}
	last := migrationList[len(migrationList)-1]
	if last.version != len(migrationList) {
		t.Errorf("last migration version = %d, want %d (list length)", last.version, len(migrationList))
	}
}

func TestMigrationList_ContainsCriticalTables(t *testing.T) {
	allSQL := ""
	for _, m := range migrationList {
		allSQL += m.sql + "\n"
	}

	// schema_migrations 由 common.Migrator 程序化创建，不在迁移 SQL 中
	criticalTables := []string{
		"scenarios",
		"spatial_assets",
		"channels",
		"rules",
		"rule_scenarios",
		"actions",
		"action_scenarios",
		"subscriber_configs",
		"models",
		"profiles",
		"users",
		"system_configs",
		"integrations",
		"scene_packages",
		"notifications",
	}

	for _, table := range criticalTables {
		if !strings.Contains(allSQL, "CREATE TABLE IF NOT EXISTS "+table) &&
			!strings.Contains(allSQL, "CREATE TABLE "+table) {
			t.Errorf("critical table %q not created in any migration", table)
		}
	}

	// schema_migrations 由 Migrator 程序化创建
	if !strings.Contains(allSQL, "schema_migrations") {
		t.Log("schema_migrations is created programmatically by common.Migrator.Run()")
	}
}

func TestMigrationList_V15V16V17Order(t *testing.T) {
	// V14: users, V15: system_configs, V16: integrations, V17: models.enabled
	// V18: scene_packages, V21: notifications
	// Verify the order is correct
	v14Found, v15Found, v16Found, v17Found := false, false, false, false
	v18Found, v21Found := false, false

	for _, m := range migrationList {
		switch m.version {
		case 14:
			v14Found = true
			if !strings.Contains(m.sql, "users") {
				t.Error("migration V14 should create users table")
			}
		case 15:
			v15Found = true
			if !strings.Contains(m.sql, "system_configs") {
				t.Error("migration V15 should create system_configs table")
			}
		case 16:
			v16Found = true
			if !strings.Contains(m.sql, "integrations") {
				t.Error("migration V16 should create integrations table")
			}
		case 17:
			v17Found = true
			if !strings.Contains(m.sql, "ALTER TABLE models") {
				t.Error("migration V17 should alter models table")
			}
		case 18:
			v18Found = true
			if !strings.Contains(m.sql, "scene_packages") {
				t.Error("migration V18 should create scene_packages table")
			}
		case 21:
			v21Found = true
			if !strings.Contains(m.sql, "notifications") {
				t.Error("migration V21 should create notifications table")
			}
		}
	}

	if !v14Found {
		t.Error("migration V14 not found")
	}
	if !v15Found {
		t.Error("migration V15 not found")
	}
	if !v16Found {
		t.Error("migration V16 not found")
	}
	if !v17Found {
		t.Error("migration V17 not found")
	}
	if !v18Found {
		t.Error("migration V18 not found")
	}
	if !v21Found {
		t.Error("migration V21 not found")
	}
}

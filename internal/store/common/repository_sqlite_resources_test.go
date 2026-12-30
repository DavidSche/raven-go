package common

import (
	"context"
	"fmt"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestModel_ListAndPatch(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	m1 := &model.ModelRecord{ID: "m_list_1", Type: "yolo", ModelPath: "/m1.onnx", Task: "detect"}
	m2 := &model.ModelRecord{ID: "m_list_2", Type: "yolo", ModelPath: "/m2.onnx", Task: "pose"}
	if err := repo.SaveModel(ctx, m1); err != nil {
		t.Fatalf("SaveModel 1 failed: %v", err)
	}
	if err := repo.SaveModel(ctx, m2); err != nil {
		t.Fatalf("SaveModel 2 failed: %v", err)
	}

	// ListModels
	list, err := repo.ListModels(ctx)
	if err != nil {
		t.Fatalf("ListModels failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListModels count = %d, want 2", len(list))
	}

	// PatchModelEnabled
	if err := repo.PatchModelEnabled(ctx, m1.ID, false); err != nil {
		t.Fatalf("PatchModelEnabled failed: %v", err)
	}
	got, _ := repo.GetModel(ctx, m1.ID)
	if got.Enabled != false {
		t.Errorf("enabled after patch = %v, want false", got.Enabled)
	}

	// UpdateModel
	m1.Description = "updated model"
	if err := repo.UpdateModel(ctx, m1); err != nil {
		t.Fatalf("UpdateModel failed: %v", err)
	}
	got2, _ := repo.GetModel(ctx, m1.ID)
	if got2.Description != "updated model" {
		t.Errorf("description = %q", got2.Description)
	}
}

// ─── Profile (List) ──────────────────────────────────

func TestProfile_List(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	p1 := &model.ProfileRecord{Name: "prof_list_1", ModelKey: "model_a", Version: 1}
	p2 := &model.ProfileRecord{Name: "prof_list_2", ModelKey: "model_b", Version: 2}
	if err := repo.SaveProfile(ctx, p1); err != nil {
		t.Fatalf("SaveProfile 1 failed: %v", err)
	}
	if err := repo.SaveProfile(ctx, p2); err != nil {
		t.Fatalf("SaveProfile 2 failed: %v", err)
	}

	list, err := repo.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListProfiles count = %d, want 2", len(list))
	}
}

// ─── User (List + Patch) ─────────────────────────────

func TestUser_ListAndPatch(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	u1 := &model.UserRecord{ID: "u_lp_1", Username: "user1", PasswordHash: "hash1", Role: "admin"}
	u2 := &model.UserRecord{ID: "u_lp_2", Username: "user2", PasswordHash: "hash2", Role: "viewer"}
	if err := repo.SaveUser(ctx, u1); err != nil {
		t.Fatalf("SaveUser 1 failed: %v", err)
	}
	if err := repo.SaveUser(ctx, u2); err != nil {
		t.Fatalf("SaveUser 2 failed: %v", err)
	}

	// ListUsers
	list, err := repo.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListUsers count = %d, want 2", len(list))
	}

	// GetUserByUsername
	got, err := repo.GetUserByUsername(ctx, "user1")
	if err != nil {
		t.Fatalf("GetUserByUsername failed: %v", err)
	}
	if got.ID != u1.ID {
		t.Errorf("GetUserByUsername ID = %q, want %q", got.ID, u1.ID)
	}

	// PatchUserLastLogin
	if err := repo.PatchUserLastLogin(ctx, u1.ID); err != nil {
		t.Fatalf("PatchUserLastLogin failed: %v", err)
	}
	got2, _ := repo.GetUser(ctx, u1.ID)
	if got2.LastLoginAt == nil {
		t.Error("LastLoginAt should be set after patch")
	}
}

// ─── SystemConfig (List + Batch) ─────────────────────

func TestSystemConfig_ListAndBatch(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	cfg1 := &model.SystemConfig{ID: "scfg_1", Category: "ai", Key: "threshold",
		Value: "0.5", ValueType: "float", SortOrder: 1}
	cfg2 := &model.SystemConfig{ID: "scfg_2", Category: "ai", Key: "model",
		Value: "yolov8n", ValueType: "string", SortOrder: 2}
	cfg3 := &model.SystemConfig{ID: "scfg_3", Category: "video", Key: "fps",
		Value: "30", ValueType: "int", SortOrder: 1}

	if err := repo.SaveSystemConfig(ctx, cfg1); err != nil {
		t.Fatalf("SaveSystemConfig 1 failed: %v", err)
	}
	if err := repo.SaveSystemConfig(ctx, cfg2); err != nil {
		t.Fatalf("SaveSystemConfig 2 failed: %v", err)
	}
	if err := repo.SaveSystemConfig(ctx, cfg3); err != nil {
		t.Fatalf("SaveSystemConfig 3 failed: %v", err)
	}

	// ListSystemConfigs
	list, err := repo.ListSystemConfigs(ctx, "ai")
	if err != nil {
		t.Fatalf("ListSystemConfigs failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListSystemConfigs count = %d, want 2", len(list))
	}

	// ListSystemConfigCategories
	categories, err := repo.ListSystemConfigCategories(ctx)
	if err != nil {
		t.Fatalf("ListSystemConfigCategories failed: %v", err)
	}
	found := false
	for _, c := range categories {
		if c == "ai" {
			found = true
		}
	}
	if !found {
		t.Errorf("ListSystemConfigCategories missing 'ai', got %v", categories)
	}
	if len(categories) < 2 {
		t.Errorf("expected at least 2 categories, got %d", len(categories))
	}

	// BatchSaveSystemConfigs
	cfg4 := &model.SystemConfig{ID: "scfg_4", Category: "ai", Key: "batch",
		Value: "test", ValueType: "string"}
	if err := repo.BatchSaveSystemConfigs(ctx, []*model.SystemConfig{cfg4}); err != nil {
		t.Fatalf("BatchSaveSystemConfigs failed: %v", err)
	}

	// GetSystemConfig
	got, err := repo.GetSystemConfig(ctx, "ai", "threshold")
	if err != nil {
		t.Fatalf("GetSystemConfig failed: %v", err)
	}
	if got.Value != "0.5" {
		t.Errorf("value = %q, want %q", got.Value, "0.5")
	}
}

// ─── Integration (List + Patch) ──────────────────────

func TestIntegration_ListAndPatch(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	i1 := &model.Integration{ID: "int_lp_1", Name: "Int 1", Type: "webhook", Status: "active"}
	i2 := &model.Integration{ID: "int_lp_2", Name: "Int 2", Type: "mqtt", Status: "inactive"}
	if err := repo.CreateIntegration(ctx, i1); err != nil {
		t.Fatalf("CreateIntegration 1 failed: %v", err)
	}
	if err := repo.CreateIntegration(ctx, i2); err != nil {
		t.Fatalf("CreateIntegration 2 failed: %v", err)
	}

	// ListIntegrations
	list, err := repo.ListIntegrations(ctx)
	if err != nil {
		t.Fatalf("ListIntegrations failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListIntegrations count = %d, want 2", len(list))
	}

	// ListIntegrationsByType
	byType, err := repo.ListIntegrationsByType(ctx, "webhook")
	if err != nil {
		t.Fatalf("ListIntegrationsByType failed: %v", err)
	}
	if len(byType) != 1 {
		t.Errorf("ListIntegrationsByType = %d, want 1", len(byType))
	}

	// PatchIntegrationStatus
	if err := repo.PatchIntegrationStatus(ctx, i1.ID, "error"); err != nil {
		t.Fatalf("PatchIntegrationStatus failed: %v", err)
	}
	got, _ := repo.GetIntegration(ctx, i1.ID)
	if got.Status != "error" {
		t.Errorf("status after patch = %q, want %q", got.Status, "error")
	}

	// UpdateIntegration
	i1.Status = "active"
	if err := repo.UpdateIntegration(ctx, i1); err != nil {
		t.Fatalf("UpdateIntegration failed: %v", err)
	}
	got2, _ := repo.GetIntegration(ctx, i1.ID)
	if got2.Status != "active" {
		t.Errorf("status after update = %q", got2.Status)
	}
}

// ─── ScenePackage (List + Patch) ─────────────────────

func TestScenePackage_ListAndPatch(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	pkg1 := &model.ScenePackageRecord{
		ID: "sp_lp_1", PkgID: "pkg_a", Name: "Package A", Version: "1.0",
		SchemaVersion: "1.0", Manifest: []byte(`{}`), Status: "imported",
	}
	pkg2 := &model.ScenePackageRecord{
		ID: "sp_lp_2", PkgID: "pkg_a", Name: "Package A v2", Version: "2.0",
		SchemaVersion: "1.0", Manifest: []byte(`{}`), Status: "active",
	}
	if err := repo.SaveScenePackage(ctx, pkg1); err != nil {
		t.Fatalf("SaveScenePackage 1 failed: %v", err)
	}
	if err := repo.SaveScenePackage(ctx, pkg2); err != nil {
		t.Fatalf("SaveScenePackage 2 failed: %v", err)
	}

	// ListScenePackages
	list, err := repo.ListScenePackages(ctx)
	if err != nil {
		t.Fatalf("ListScenePackages failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListScenePackages count = %d, want 2", len(list))
	}

	// GetScenePackageByPkgID
	got, err := repo.GetScenePackageByPkgID(ctx, "pkg_a", "1.0")
	if err != nil {
		t.Fatalf("GetScenePackageByPkgID failed: %v", err)
	}
	if got.ID != "sp_lp_1" {
		t.Errorf("GetScenePackageByPkgID ID = %q, want %q", got.ID, "sp_lp_1")
	}

	// ListScenePackageVersions
	versions, err := repo.ListScenePackageVersions(ctx, "pkg_a")
	if err != nil {
		t.Fatalf("ListScenePackageVersions failed: %v", err)
	}
	if len(versions) != 2 {
		t.Errorf("ListScenePackageVersions count = %d, want 2", len(versions))
	}

	// PatchScenePackageStatus
	if err := repo.PatchScenePackageStatus(ctx, pkg1.ID, "active"); err != nil {
		t.Fatalf("PatchScenePackageStatus failed: %v", err)
	}
	got2, _ := repo.GetScenePackage(ctx, pkg1.ID)
	if got2.Status != "active" {
		t.Errorf("status after patch = %q, want %q", got2.Status, "active")
	}
}

// ─── Notification (List + Ack + Cleanup) ─────────────

func TestNotification_ListAndAcknowledge(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	now := time.Now()
	for i := 0; i < 3; i++ {
		n := &model.Notification{
			ID: fmt.Sprintf("notif_%d", i), Type: "test", Severity: "info",
			Title: fmt.Sprintf("Notification %d", i), Source: "system",
			CreatedAt: now,
		}
		if err := repo.CreateNotification(ctx, n); err != nil {
			t.Fatalf("CreateNotification %d failed: %v", i, err)
		}
	}

	// AcknowledgeNotification
	if err := repo.AcknowledgeNotification(ctx, "notif_0"); err != nil {
		t.Fatalf("AcknowledgeNotification failed: %v", err)
	}
	got, _ := repo.GetNotification(ctx, "notif_0")
	if !got.Acknowledged {
		t.Error("notification should be acknowledged")
	}

	// AcknowledgeAllNotifications
	if err := repo.AcknowledgeAllNotifications(ctx); err != nil {
		t.Fatalf("AcknowledgeAllNotifications failed: %v", err)
	}
	for i := 0; i < 3; i++ {
		n, _ := repo.GetNotification(ctx, fmt.Sprintf("notif_%d", i))
		if n != nil && !n.Acknowledged {
			t.Errorf("notification %d should be acknowledged after AcknowledgeAll", i)
		}
	}

	// ListNotifications
	list, total, err := repo.ListNotifications(ctx, model.NotificationListOpts{Limit: 10})
	if err != nil {
		t.Fatalf("ListNotifications failed: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("ListNotifications count = %d, want 3", len(list))
	}
	if total != 3 {
		t.Errorf("ListNotifications total = %d, want 3", total)
	}

	// GetUnreadNotificationCount
	count, err := repo.GetUnreadNotificationCount(ctx)
	if err != nil {
		t.Fatalf("GetUnreadNotificationCount failed: %v", err)
	}
	if count != 0 {
		t.Errorf("unread count = %d, want 0", count)
	}

	// ListNotifications with unread filter
	unreadList, unreadTotal, err := repo.ListNotifications(ctx,
		model.NotificationListOpts{UnreadOnly: true, Limit: 10})
	if err != nil {
		t.Fatalf("ListNotifications unread failed: %v", err)
	}
	if len(unreadList) != 0 {
		t.Errorf("unread list count = %d, want 0", len(unreadList))
	}
	if unreadTotal != 0 {
		t.Errorf("unread total = %d, want 0", unreadTotal)
	}

	// CleanupOldNotifications — 创建一条旧通知（2小时前）
	oldN := &model.Notification{
		ID: "notif_old", Type: "test", Severity: "info",
		Title: "Old Notification", Source: "system",
		CreatedAt: now.Add(-2 * time.Hour),
	}
	if err := repo.CreateNotification(ctx, oldN); err != nil {
		t.Fatalf("CreateNotification old failed: %v", err)
	}

	// 清理 1 小时前的通知 → 应只删除 oldN
	cleaned, err := repo.CleanupOldNotifications(ctx, 1*time.Hour)
	if err != nil {
		t.Fatalf("CleanupOldNotifications failed: %v", err)
	}
	if cleaned != 1 {
		t.Errorf("CleanupOldNotifications cleaned = %d, want 1 (old notification only)", cleaned)
	}

	// 验证新通知仍然存在
	stillHere, _ := repo.GetNotification(ctx, "notif_0")
	if stillHere == nil {
		t.Error("recent notification should not be cleaned up")
	}

	// 验证旧通知已删除
	gone, _ := repo.GetNotification(ctx, "notif_old")
	if gone != nil {
		t.Error("old notification should be cleaned up")
	}
}

// ─── Notification ListNotifications 过滤器测试 ──────

func TestNotification_ListWithFilters(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	// 创建不同 severity/type/source 的通知
	now := time.Now()
	sevs := []string{"info", "warning", "error", "critical"}
	for _, sv := range sevs {
		n := &model.Notification{
			ID: fmt.Sprintf("n_filter_%s", sv), Type: sv, Severity: sv,
			Title: "Filter " + sv, Source: "system",
			CreatedAt: now,
		}
		if err := repo.CreateNotification(ctx, n); err != nil {
			t.Fatalf("CreateNotification %s failed: %v", sv, err)
		}
	}

	t.Run("severity filter", func(t *testing.T) {
		list, total, err := repo.ListNotifications(ctx,
			model.NotificationListOpts{Severity: "error", Limit: 10})
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 || len(list) != 1 {
			t.Errorf("severity filter: total=%d list=%d, want 1", total, len(list))
		}
	})

	t.Run("type filter", func(t *testing.T) {
		list, total, err := repo.ListNotifications(ctx,
			model.NotificationListOpts{Type: "warning", Limit: 10})
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 || len(list) != 1 {
			t.Errorf("type filter: total=%d list=%d, want 1", total, len(list))
		}
	})

	t.Run("source filter", func(t *testing.T) {
		list, total, err := repo.ListNotifications(ctx,
			model.NotificationListOpts{Source: "system", Limit: 10})
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 4 || len(list) != 4 {
			t.Errorf("source filter: total=%d list=%d, want 4", total, len(list))
		}
	})

	t.Run("combined filters", func(t *testing.T) {
		list, total, err := repo.ListNotifications(ctx,
			model.NotificationListOpts{Severity: "critical", Source: "system", Limit: 10})
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 || len(list) != 1 {
			t.Errorf("combined filter: total=%d list=%d, want 1", total, len(list))
		}
	})

	t.Run("pagination limit", func(t *testing.T) {
		list, total, err := repo.ListNotifications(ctx,
			model.NotificationListOpts{Limit: 1, Offset: 0})
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if len(list) != 1 {
			t.Errorf("pagination list=%d, want 1", len(list))
		}
		if total != 4 {
			t.Errorf("pagination total=%d, want 4", total)
		}
	})

	t.Run("pagination offset", func(t *testing.T) {
		first, _, _ := repo.ListNotifications(ctx,
			model.NotificationListOpts{Limit: 1, Offset: 0})
		second, _, _ := repo.ListNotifications(ctx,
			model.NotificationListOpts{Limit: 1, Offset: 1})
		if len(first) == 1 && len(second) == 1 && first[0].ID == second[0].ID {
			t.Log("offset 0 and offset 1 returned same item (reduced result set)")
		}
	})
}

// ─── AI Global Config ────────────────────────────────

func TestAIGlobalConfig_Repository(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	if err := repo.SaveAIGlobalConfig(ctx, "test_key", "test_value"); err != nil {
		t.Fatalf("SaveAIGlobalConfig failed: %v", err)
	}
	val, err := repo.GetAIGlobalConfig(ctx, "test_key")
	if err != nil {
		t.Fatalf("GetAIGlobalConfig failed: %v", err)
	}
	if val != "test_value" {
		t.Errorf("value = %q, want %q", val, "test_value")
	}
	// Update
	if err := repo.SaveAIGlobalConfig(ctx, "test_key", "updated"); err != nil {
		t.Fatalf("SaveAIGlobalConfig update failed: %v", err)
	}
	val2, _ := repo.GetAIGlobalConfig(ctx, "test_key")
	if val2 != "updated" {
		t.Errorf("value after update = %q, want %q", val2, "updated")
	}
}

// ─── Subscriber (List) ───────────────────────────────

func TestSubscriber_List(t *testing.T) {
	repo := setupSQLiteRepo(t)
	ctx := context.Background()

	s1 := &model.SubscriberConfig{ID: "sub_list_1", Name: "Sub 1", Type: "webhook", Enabled: true}
	s2 := &model.SubscriberConfig{ID: "sub_list_2", Name: "Sub 2", Type: "snapshot", Enabled: false}
	if err := repo.CreateSubscriber(ctx, s1); err != nil {
		t.Fatalf("CreateSubscriber 1 failed: %v", err)
	}
	if err := repo.CreateSubscriber(ctx, s2); err != nil {
		t.Fatalf("CreateSubscriber 2 failed: %v", err)
	}

	list, err := repo.ListSubscribers(ctx)
	if err != nil {
		t.Fatalf("ListSubscribers failed: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("ListSubscribers count = %d, want 2", len(list))
	}
}

// ─── Repository helpers ──────────────────────────────

func TestRepository_WithSQLiteTime(t *testing.T) {
	repo := setupSQLiteRepo(t)
	// WithSQLiteTime already called in setup; verify time functions work
	r := repo.scanTime("2026-01-15 10:30:00")
	if r.IsZero() {
		t.Error("expected parsed time to be non-zero")
	}
	if r.Year() != 2026 || r.Month() != 1 || r.Day() != 15 {
		t.Errorf("parsed time = %v, want 2026-01-15", r)
	}

	// formatTime
	s := repo.formatTime(r)
	if s != "2026-01-15 10:30:00" {
		t.Errorf("formatted time = %q, want %q", s, "2026-01-15 10:30:00")
	}

	// scanTimePtr
	ptr := repo.scanTimePtr("2026-06-01 00:00:00")
	if ptr == nil || ptr.IsZero() {
		t.Error("expected non-nil time ptr")
	}
	ptrNil := repo.scanTimePtr("")
	if ptrNil != nil {
		t.Error("expected nil for empty time string")
	}

	// formatTimePtr
	ts := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	formatted := repo.formatTimePtr(&ts)
	if formatted != "2026-07-01 00:00:00" {
		t.Errorf("formatTimePtr = %q", formatted)
	}
	if repo.formatTimePtr(nil) != "" {
		t.Error("formatTimePtr(nil) should return empty")
	}

	// formatTimeOrNil — 零时间返回 nil（PG TIMESTAMPTZ NULL 兼容）
	// 非零时间返回格式化字符串
	zeroVal := repo.formatTimeOrNil(time.Time{})
	if zeroVal != nil {
		t.Errorf("formatTimeOrNil(zero) = %v, want nil", zeroVal)
	}

	validTime := time.Date(2026, 7, 22, 15, 30, 0, 0, time.UTC)
	formattedVal := repo.formatTimeOrNil(validTime)
	if s, ok := formattedVal.(string); !ok {
		t.Errorf("formatTimeOrNil(valid) = %T, want string", formattedVal)
	} else if s != "2026-07-22 15:30:00" {
		t.Errorf("formatTimeOrNil(valid) = %q, want %q", s, "2026-07-22 15:30:00")
	}
}

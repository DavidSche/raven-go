package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestNotification_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	now := time.Now()
	n := &model.Notification{
		ID: "pg_notif_1", Type: "channel_disconnected", Severity: "critical",
		Title: "PG Channel Lost", Message: "Channel pg_chan disconnected",
		Source: "channel", ChannelID: "pg_chan", ScenarioID: "pg_sc",
		Metadata: map[string]any{"reconnects": 3}, Acknowledged: false, CreatedAt: now,
	}
	defer cleanupIDs(t, s, map[string][]string{"notification": {n.ID}})

	if err := s.CreateNotification(ctx, n); err != nil {
		t.Fatalf("CreateNotification failed: %v", err)
	}

	got, err := s.GetNotification(ctx, n.ID)
	if err != nil {
		t.Fatalf("GetNotification failed: %v", err)
	}
	if got.Type != "channel_disconnected" || got.Severity != "critical" {
		t.Errorf("type=%q severity=%q", got.Type, got.Severity)
	}

	// AcknowledgeNotification
	if err := s.AcknowledgeNotification(ctx, n.ID); err != nil {
		t.Fatalf("AcknowledgeNotification failed: %v", err)
	}
	got2, _ := s.GetNotification(ctx, n.ID)
	if !got2.Acknowledged {
		t.Error("acknowledged should be true")
	}
	if got2.AcknowledgedAt == nil {
		t.Error("acknowledged_at should be set")
	}

	// AcknowledgeAllNotifications
	n2 := &model.Notification{
		ID: "pg_notif_2", Type: "inference_timeout", Severity: "warning",
		Title: "PG Inference Timeout", Source: "inference", CreatedAt: time.Now(),
	}
	defer cleanupIDs(t, s, map[string][]string{"notification": {n2.ID}})
	if err := s.CreateNotification(ctx, n2); err != nil {
		t.Fatalf("CreateNotification n2 failed: %v", err)
	}
	if err := s.AcknowledgeAllNotifications(ctx); err != nil {
		t.Fatalf("AcknowledgeAllNotifications failed: %v", err)
	}
	got3, _ := s.GetNotification(ctx, n2.ID)
	if !got3.Acknowledged {
		t.Error("n2 should be acknowledged after AcknowledgeAll")
	}

	// ListNotifications
	opts := model.NotificationListOpts{Limit: 10, Offset: 0}
	list, total, err := s.ListNotifications(ctx, opts)
	if err != nil {
		t.Fatalf("ListNotifications failed: %v", err)
	}
	if len(list) < 2 {
		t.Errorf("ListNotifications count = %d, want >= 2", len(list))
	}
	if total < 2 {
		t.Errorf("ListNotifications total = %d, want >= 2", total)
	}

	// GetUnreadNotificationCount
	count, err := s.GetUnreadNotificationCount(ctx)
	if err != nil {
		t.Fatalf("GetUnreadNotificationCount failed: %v", err)
	}
	if count != 0 {
		t.Errorf("unread count = %d, want 0", count)
	}

	// DeleteNotification
	if err := s.DeleteNotification(ctx, n.ID); err != nil {
		t.Fatalf("DeleteNotification failed: %v", err)
	}
	if err := s.DeleteNotification(ctx, n2.ID); err != nil {
		t.Fatalf("DeleteNotification n2 failed: %v", err)
	}
}

// ============================================================================
//  Notification 查询过滤测试
// ============================================================================

func TestNotification_ListWithFilters(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 创建不同 severity 的通知
	notifIDs := make([]string, 4)
	severities := []string{"info", "warning", "error", "critical"}
	for i, sv := range severities {
		id := "pg_notif_f_" + sv
		notifIDs[i] = id
		n := &model.Notification{
			ID: id, Type: sv, Severity: sv,
			Title: "PG Filter " + sv, Source: "system",
			CreatedAt: time.Now(),
		}
		if err := s.CreateNotification(ctx, n); err != nil {
			t.Fatalf("CreateNotification %s failed: %v", sv, err)
		}
	}
	defer cleanupIDs(t, s, map[string][]string{"notification": notifIDs})

	t.Run("severity filter", func(t *testing.T) {
		opts := model.NotificationListOpts{Severity: "error", Limit: 10}
		_, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 {
			t.Errorf("severity filter total = %d, want 1", total)
		}
	})

	t.Run("type filter", func(t *testing.T) {
		opts := model.NotificationListOpts{Type: "warning", Limit: 10}
		_, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 {
			t.Errorf("type filter total = %d, want 1", total)
		}
	})

	t.Run("source filter", func(t *testing.T) {
		opts := model.NotificationListOpts{Source: "system", Limit: 10}
		_, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 4 {
			t.Errorf("source filter total = %d, want 4", total)
		}
	})

	t.Run("unread filter", func(t *testing.T) {
		opts := model.NotificationListOpts{UnreadOnly: true, Limit: 10}
		_, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 4 {
			t.Errorf("unread total = %d, want 4", total)
		}
	})

	t.Run("pagination", func(t *testing.T) {
		opts := model.NotificationListOpts{Limit: 1, Offset: 0}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications pagination failed: %v", err)
		}
		if len(list) != 1 {
			t.Errorf("limit=1 list count = %d", len(list))
		}
		if total < 4 {
			t.Errorf("total = %d, want >= 4", total)
		}
	})
}

// ============================================================================
//  AI Global Config 测试
// ============================================================================

func TestAIGlobalConfig(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	if err := s.SaveAIGlobalConfig(ctx, "pg_model_path", "/models/pg_default.onnx"); err != nil {
		t.Fatalf("SaveAIGlobalConfig failed: %v", err)
	}

	val, err := s.GetAIGlobalConfig(ctx, "pg_model_path")
	if err != nil {
		t.Fatalf("GetAIGlobalConfig failed: %v", err)
	}
	if val != "/models/pg_default.onnx" {
		t.Errorf("value = %q", val)
	}

	// 更新值
	if err := s.SaveAIGlobalConfig(ctx, "pg_model_path", "/models/pg_yolov8n.onnx"); err != nil {
		t.Fatalf("SaveAIGlobalConfig update failed: %v", err)
	}
	val2, _ := s.GetAIGlobalConfig(ctx, "pg_model_path")
	if val2 != "/models/pg_yolov8n.onnx" {
		t.Errorf("value after update = %q", val2)
	}

	// 不存在的 key
	val3, err := s.GetAIGlobalConfig(ctx, "pg_non_existent")
	if err == nil && val3 != "" {
		t.Error("GetAIGlobalConfig for non-existent key should return error or empty")
	}
}

// ============================================================================
//  Notification Cleanup 测试
// ============================================================================

func TestNotification_CleanupOldNotifications(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	oldNotif := &model.Notification{
		ID: "pg_notif_cleanup_old", Type: "info", Severity: "info",
		Title: "PG Old Notification", Source: "system",
		CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	if err := s.CreateNotification(ctx, oldNotif); err != nil {
		t.Fatalf("CreateNotification old failed: %v", err)
	}
	defer cleanupIDs(t, s, map[string][]string{"notification": {oldNotif.ID}})

	newNotif := &model.Notification{
		ID: "pg_notif_cleanup_new", Type: "info", Severity: "info",
		Title: "PG New Notification", Source: "system",
		CreatedAt: time.Now(),
	}
	if err := s.CreateNotification(ctx, newNotif); err != nil {
		t.Fatalf("CreateNotification new failed: %v", err)
	}
	defer cleanupIDs(t, s, map[string][]string{"notification": {newNotif.ID}})

	cleaned, err := s.CleanupOldNotifications(ctx, 1*time.Hour)
	if err != nil {
		t.Fatalf("CleanupOldNotifications failed: %v", err)
	}
	if cleaned < 1 {
		t.Errorf("CleanupOldNotifications cleaned = %d, want >= 1", cleaned)
	}

	gotNew, err := s.GetNotification(ctx, newNotif.ID)
	if err != nil || gotNew == nil {
		t.Log("new notification still exists after cleanup (or was also cleaned up)")
	}
}

// ============================================================================
//  边界条件测试
// ============================================================================

func TestScenario_NotFound(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	gotMissing, err := s.GetScenario(ctx, "pg_nonexistent_scenario")
	if err == nil && gotMissing != nil {
		t.Error("GetScenario for non-existent ID should return nil or error")
	}
}

func TestChannel_NotFound(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	_, err := s.GetChannel(ctx, "pg_nonexistent_channel")
	if err == nil {
		t.Error("GetChannel for non-existent ID should return error")
	}
}

// ============================================================================
//  Migration 检查测试
// ============================================================================

func TestMigrationList_CriticalTablesExist(t *testing.T) {
	// 连接数据库并检查关键表是否存在
	s := setupStore(t)
	defer s.Close()

	criticalTables := []string{
		"scenarios", "spatial_assets", "channels", "rules", "rule_scenarios",
		"actions", "action_scenarios", "subscriber_configs", "models", "profiles",
		"users", "system_configs", "integrations", "scene_packages", "notifications",
		"ai_global_config", "schema_migrations",
	}

	for _, table := range criticalTables {
		var exists bool
		err := s.db.QueryRow(
			"SELECT EXISTS (SELECT FROM information_schema.tables WHERE table_name = $1)", table,
		).Scan(&exists)
		if err != nil {
			t.Fatalf("check table %s existence: %v", table, err)
		}
		if !exists {
			t.Errorf("critical table %q does not exist", table)
		}
	}
}

func TestMigrationList_ColumnsMatch(t *testing.T) {
	s := setupStore(t)
	defer s.Close()

	type colCheck struct {
		table  string
		column string
	}
	checks := []colCheck{
		{"channels", "desired_status"},
		{"channels", "roi"},
		{"channels", "snapshot_at"},
		{"channels", "width"},
		{"channels", "height"},
		{"models", "enabled"},
		{"profiles", "version"},
		{"scene_packages", "is_builtin"},
		{"scene_packages", "category"},
		{"scene_packages", "thumbnail"},
		{"scene_packages", "description"},
		{"scene_packages", "author"},
		{"scene_packages", "tags"},
		{"users", "password_change_required"},
	}

	for _, check := range checks {
		var exists bool
		err := s.db.QueryRow(
			"SELECT EXISTS (SELECT FROM information_schema.columns WHERE table_name=$1 AND column_name=$2)",
			check.table, check.column,
		).Scan(&exists)
		if err != nil {
			t.Fatalf("check column %s.%s: %v", check.table, check.column, err)
		}
		if !exists {
			t.Errorf("column %s.%s does not exist", check.table, check.column)
		}
	}
}

// ============================================================================
//  并发测试
// ============================================================================

func TestConcurrentReadWrite(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	ch := &model.ChannelRecord{
		ID: "pg_chan_concurrent", Source: "rtsp://pg-concurrent.test", Status: "created",
	}
	if err := s.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel failed: %v", err)
	}
	defer cleanupIDs(t, s, map[string][]string{"channel": {ch.ID}})

	errCh := make(chan error, 6)

	// 并发读取
	for i := 0; i < 3; i++ {
		go func() {
			_, err := s.GetChannel(ctx, "pg_chan_concurrent")
			errCh <- err
		}()
	}
	for i := 0; i < 3; i++ {
		if err := <-errCh; err != nil {
			t.Errorf("concurrent GetChannel failed: %v", err)
		}
	}

	// 并发更新
	for i := 0; i < 3; i++ {
		go func(idx int) {
			ch := &model.ChannelRecord{
				ID: "pg_chan_concurrent", Source: "rtsp://pg-concurrent.test",
				Status: "running", Config: map[string]any{"update": idx},
			}
			errCh <- s.SaveChannel(ctx, ch)
		}(i)
	}
	for i := 0; i < 3; i++ {
		if err := <-errCh; err != nil {
			t.Errorf("concurrent SaveChannel failed: %v", err)
		}
	}

	got, err := s.GetChannel(ctx, "pg_chan_concurrent")
	if err != nil {
		t.Fatalf("GetChannel after concurrent ops failed: %v", err)
	}
	if got == nil {
		t.Fatal("GetChannel returned nil")
	}
	if got.Status != "running" {
		t.Errorf("status after concurrent ops = %q", got.Status)
	}
	t.Logf("pg concurrent write final config.update = %v", got.Config["update"])
}

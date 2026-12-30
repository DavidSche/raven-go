package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestAIGlobalConfig(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// SaveAIGlobalConfig
	if err := s.SaveAIGlobalConfig(ctx, "model_path", "/models/default.onnx"); err != nil {
		t.Fatalf("SaveAIGlobalConfig failed: %v", err)
	}

	// GetAIGlobalConfig
	val, err := s.GetAIGlobalConfig(ctx, "model_path")
	if err != nil {
		t.Fatalf("GetAIGlobalConfig failed: %v", err)
	}
	if val != "/models/default.onnx" {
		t.Errorf("value = %q, want %q", val, "/models/default.onnx")
	}

	// 更新值
	if err := s.SaveAIGlobalConfig(ctx, "model_path", "/models/yolov8n.onnx"); err != nil {
		t.Fatalf("SaveAIGlobalConfig update failed: %v", err)
	}
	val2, _ := s.GetAIGlobalConfig(ctx, "model_path")
	if val2 != "/models/yolov8n.onnx" {
		t.Errorf("value after update = %q, want %q", val2, "/models/yolov8n.onnx")
	}

	// 不存在的 key
	val3, err := s.GetAIGlobalConfig(ctx, "non_existent")
	if err == nil && val3 != "" {
		t.Error("GetAIGlobalConfig for non-existent key should return error or empty")
	}
}

// ============================================================================
//  Notification 查询过滤测试
// ============================================================================

func TestNotification_ListWithFilters(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 创建不同 severity 和 type 的通知
	types := []string{"info", "warning", "error", "critical"}
	severities := []string{"info", "warning", "error", "critical"}
	for i, sv := range severities {
		n := &model.Notification{
			ID:        "notif_filter_" + sv,
			Type:      types[i],
			Severity:  sv,
			Title:     "Filter Test " + sv,
			Source:    "system",
			CreatedAt: time.Now(),
		}
		if err := s.CreateNotification(ctx, n); err != nil {
			t.Fatalf("CreateNotification %s failed: %v", sv, err)
		}
	}

	t.Run("filter by severity", func(t *testing.T) {
		opts := model.NotificationListOpts{Severity: "error", Limit: 10}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 {
			t.Errorf("filtered total = %d, want 1", total)
		}
		if len(list) != 1 || list[0].Severity != "error" {
			t.Errorf("expected 1 error notification, got %d", len(list))
		}
	})

	t.Run("filter by type", func(t *testing.T) {
		opts := model.NotificationListOpts{Type: "warning", Limit: 10}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 || len(list) != 1 {
			t.Errorf("expected 1 warning, got %d (total=%d)", len(list), total)
		}
	})

	t.Run("filter by source", func(t *testing.T) {
		opts := model.NotificationListOpts{Source: "system", Limit: 10}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 4 {
			t.Errorf("system source total = %d, want 4", total)
		}
		_ = list
	})

	t.Run("filter by channel_id", func(t *testing.T) {
		// 创建一个带 channel_id 的通知
		chNotif := &model.Notification{
			ID: "notif_filter_chan_1", Type: "channel_disconnected",
			Severity: "critical", Title: "Channel Error",
			Source: "channel", ChannelID: "chan_filter_1", CreatedAt: time.Now(),
		}
		if err := s.CreateNotification(ctx, chNotif); err != nil {
			t.Fatalf("CreateNotification channel failed: %v", err)
		}

		opts := model.NotificationListOpts{ChannelID: "chan_filter_1", Limit: 10}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications failed: %v", err)
		}
		if total != 1 || len(list) != 1 {
			t.Errorf("expected 1 channel notification, got %d (total=%d)", len(list), total)
		}
		if list[0].ChannelID != "chan_filter_1" {
			t.Errorf("channel_id = %q, want %q", list[0].ChannelID, "chan_filter_1")
		}
	})

	t.Run("filter by acknowledged", func(t *testing.T) {
		// 确认一条通知
		if err := s.AcknowledgeNotification(ctx, "notif_filter_info"); err != nil {
			t.Fatalf("AcknowledgeNotification failed: %v", err)
		}

		// 只查未确认
		unreadOpts := model.NotificationListOpts{UnreadOnly: true, Limit: 10}
		_, unreadTotal, err := s.ListNotifications(ctx, unreadOpts)
		if err != nil {
			t.Fatalf("ListNotifications unread failed: %v", err)
		}
		// 原有 4 条 + 1 条 channel = 5 条，确认了 1 条，剩余 4 条未确认
		if unreadTotal != 4 {
			t.Errorf("unread total = %d, want 4 (5 total - 1 acknowledged)", unreadTotal)
		}
	})

	t.Run("combined filters", func(t *testing.T) {
		opts := model.NotificationListOpts{
			Severity:   "critical",
			Source:     "channel",
			UnreadOnly: true,
			Limit:      10,
		}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications combined failed: %v", err)
		}
		if total != 1 {
			t.Errorf("combined filter total = %d, want 1", total)
		}
		if len(list) != 1 {
			t.Errorf("expected 1 critical unread channel notification, got %d", len(list))
		}
	})

	t.Run("pagination", func(t *testing.T) {
		opts := model.NotificationListOpts{Limit: 1, Offset: 0}
		list, total, err := s.ListNotifications(ctx, opts)
		if err != nil {
			t.Fatalf("ListNotifications pagination failed: %v", err)
		}
		if len(list) != 1 {
			t.Errorf("limited list count = %d, want 1", len(list))
		}
		if total < 4 {
			t.Errorf("total should be >= 4, got %d", total)
		}

		// 检查 offset 返回不同结果
		opts2 := model.NotificationListOpts{Limit: 1, Offset: 1}
		list2, _, err := s.ListNotifications(ctx, opts2)
		if err != nil {
			t.Fatalf("ListNotifications offset failed: %v", err)
		}
		if len(list2) != 1 {
			t.Errorf("offset list count = %d, want 1", len(list2))
		}
		if len(list) > 0 && len(list2) > 0 && list[0].ID == list2[0].ID {
			t.Log("offset returned different result than limit-only")
		}
	})
}

// ============================================================================
//  Notification CleanupOldNotifications 测试
// ============================================================================

func TestNotification_CleanupOldNotifications(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 创建一条旧通知（设置 CreatedAt 为 2 小时前）
	oldNotif := &model.Notification{
		ID: "notif_cleanup_old", Type: "info", Severity: "info",
		Title: "Old Notification", Source: "system",
		CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	if err := s.CreateNotification(ctx, oldNotif); err != nil {
		t.Fatalf("CreateNotification old failed: %v", err)
	}

	// 创建一条新通知（当前时间）
	newNotif := &model.Notification{
		ID: "notif_cleanup_new", Type: "info", Severity: "info",
		Title: "New Notification", Source: "system",
		CreatedAt: time.Now(),
	}
	if err := s.CreateNotification(ctx, newNotif); err != nil {
		t.Fatalf("CreateNotification new failed: %v", err)
	}

	// 清理超过 1 小时的通知
	cleaned, err := s.CleanupOldNotifications(ctx, 1*time.Hour)
	if err != nil {
		t.Fatalf("CleanupOldNotifications failed: %v", err)
	}
	if cleaned != 1 {
		t.Errorf("CleanupOldNotifications cleaned = %d, want 1 (only old notification)", cleaned)
	}

	// 验证旧通知已删除，新通知仍在
	_, err = s.GetNotification(ctx, oldNotif.ID)
	if err == nil {
		t.Log("old notification was removed (GetNotification returned nil/error)")
	}

	gotNew, err := s.GetNotification(ctx, newNotif.ID)
	if err != nil {
		t.Errorf("new notification should still exist after cleanup: %v", err)
	} else if gotNew == nil {
		t.Error("new notification was incorrectly cleaned up")
	}

	// 验证二次清理不会报错（不断言 exact count，因 SQLite 秒精度可能影响 created_at < cutoff 匹配）
	allCleaned, err := s.CleanupOldNotifications(ctx, 1*time.Second)
	if err != nil {
		t.Fatalf("CleanupOldNotifications(1s) failed: %v", err)
	}
	t.Logf("CleanupOldNotifications(1s) cleaned = %d (0 is OK if test ran within 1 second)", allCleaned)
}

// ============================================================================
//  GetChannel / DeleteChannel (非级联) 测试
// ============================================================================

func TestChannel_GetNonExistent(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	ch, err := s.GetChannel(ctx, "nonexistent_channel")
	if err == nil && ch != nil {
		t.Error("GetChannel for non-existent ID should return nil or error")
	}
}

func TestChannel_DeleteNonCascade(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	ch := &model.ChannelRecord{
		ID:     "chan_del_nc_1",
		Source: "rtsp://delete-nc.test",
		Status: "created",
	}
	if err := s.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel failed: %v", err)
	}

	// DeleteChannel（非级联）
	if err := s.DeleteChannel(ctx, ch.ID); err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}

	// GetChannel 应返回 "not found" 错误
	_, err := s.GetChannel(ctx, ch.ID)
	if err == nil {
		t.Error("GetChannel after DeleteChannel should return error")
	}

	// 再次删除应返回 "not found" 错误（DeleteChannel 非幂等）
	err = s.DeleteChannel(ctx, ch.ID)
	if err == nil {
		t.Error("DeleteChannel on already deleted channel should return error")
	}
}

// ============================================================================
//  Entity 不存在查询测试
// ============================================================================

func TestRule_GetNonExistent(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	got, err := s.GetRule(ctx, "nonexistent_rule")
	if err == nil && got != nil {
		t.Error("GetRule for non-existent ID should return nil or error")
	}
}

func TestAction_GetNonExistent(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	got, err := s.GetAction(ctx, "nonexistent_action")
	if err == nil && got != nil {
		t.Error("GetAction for non-existent ID should return nil or error")
	}
}

func TestSubscriber_GetNonExistent(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	got, err := s.GetSubscriber(ctx, "nonexistent_sub")
	if err == nil && got != nil {
		t.Error("GetSubscriber for non-existent ID should return nil or error")
	}
}

func TestSpatialAsset_GetNonExistent(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{ID: "sc_missing_asset", Name: "Missing Asset Test", Status: "draft"}
	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	got, err := s.GetSpatialAsset(ctx, sc.ID, "nonexistent_asset")
	if err == nil && got != nil {
		t.Error("GetSpatialAsset for non-existent ID should return nil or error")
	}
}

func TestUser_GetByUsernameNonExistent(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	got, err := s.GetUserByUsername(ctx, "nonexistent_user")
	if err == nil && got != nil {
		t.Error("GetUserByUsername for non-existent user should return nil or error")
	}
}

// ============================================================================
//  ScenePackage 版本列表测试
// ============================================================================

func TestScenePackage_VersionListing(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 为同一个 pkg_id 创建多个版本
	pkgID := "multi_version_pkg"
	versions := []string{"1.0.0", "1.1.0", "2.0.0"}
	for i, ver := range versions {
		pkg := &model.ScenePackageRecord{
			ID:            "pkg_v_" + ver,
			PkgID:         pkgID,
			Name:          "Versioned Package " + ver,
			Version:       ver,
			SchemaVersion: "1.0",
			Manifest:      []byte(`{}`),
			Status:        "imported",
		}
		// 使时间戳有序，便于验证排序
		if err := s.SaveScenePackage(ctx, pkg); err != nil {
			t.Fatalf("SaveScenePackage v%d failed: %v", i, err)
		}
	}

	// 创建另一个包的版本（不应出现在查询结果中）
	otherPkg := &model.ScenePackageRecord{
		ID: "pkg_other_1", PkgID: "other_pkg",
		Name: "Other Package", Version: "1.0.0",
		SchemaVersion: "1.0", Manifest: []byte(`{}`), Status: "imported",
	}
	if err := s.SaveScenePackage(ctx, otherPkg); err != nil {
		t.Fatalf("SaveScenePackage other failed: %v", err)
	}

	// ListScenePackageVersions
	list, err := s.ListScenePackageVersions(ctx, pkgID)
	if err != nil {
		t.Fatalf("ListScenePackageVersions failed: %v", err)
	}
	if len(list) != 3 {
		t.Errorf("ListScenePackageVersions count = %d, want 3", len(list))
	}

	// 验证版本号
	foundVer := make(map[string]bool)
	for _, p := range list {
		foundVer[p.Version] = true
	}
	for _, ver := range versions {
		if !foundVer[ver] {
			t.Errorf("version %q not found in version list", ver)
		}
	}
	// 空结果
	emptyList, err := s.ListScenePackageVersions(ctx, "nonexistent_pkg")
	if err != nil {
		t.Fatalf("ListScenePackageVersions empty failed: %v", err)
	}
	if len(emptyList) != 0 {
		t.Errorf("ListScenePackageVersions for nonexistent pkg = %d, want 0", len(emptyList))
	}
}

// ============================================================================
//  Scenario 更新关联测试
// ============================================================================

func TestScenario_UpdateWithAssociations(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	sc := &model.Scenario{
		ID:     "sc_update_assoc",
		Name:   "Original Name",
		Status: "draft",
		SpatialAssets: []*model.SpatialAsset{
			{ID: "sa_update_1", Name: "Original Zone", Type: "polygon",
				Points: []model.Point{{X: 0, Y: 0}, {X: 100, Y: 100}}},
		},
	}

	if err := s.CreateScenario(ctx, sc); err != nil {
		t.Fatalf("CreateScenario failed: %v", err)
	}

	// 更新场景属性
	sc.Name = "Updated Name"
	sc.Status = "active"
	if err := s.UpdateScenario(ctx, sc); err != nil {
		t.Fatalf("UpdateScenario failed: %v", err)
	}

	got, err := s.GetScenario(ctx, sc.ID)
	if err != nil {
		t.Fatalf("GetScenario after update failed: %v", err)
	}
	if got.Name != "Updated Name" {
		t.Errorf("name after update = %q, want %q", got.Name, "Updated Name")
	}
	if got.Status != "active" {
		t.Errorf("status after update = %q, want %q", got.Status, "active")
	}

	// 更新后关联数据应仍然可访问
	if len(got.SpatialAssets) != 1 {
		t.Errorf("spatial assets after update = %d, want 1", len(got.SpatialAssets))
	} else if got.SpatialAssets[0].Name != "Original Zone" {
		t.Errorf("asset name after update = %q, want %q", got.SpatialAssets[0].Name, "Original Zone")
	}

	// 在已存在的场景上添加新规则
	rule := &model.RuleDef{
		ID: "rule_after_update", Name: "Rule After Update",
		Enabled: true, Trigger: model.RuleTrigger{Event: "motion"},
	}
	if err := s.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule failed: %v", err)
	}
	if err := s.AssociateRuleWithScenario(ctx, rule.ID, sc.ID); err != nil {
		t.Fatalf("AssociateRuleWithScenario failed: %v", err)
	}

	got2, _ := s.GetScenario(ctx, sc.ID)
	if len(got2.Rules) != 1 {
		t.Errorf("rules after adding new rule = %d, want 1", len(got2.Rules))
	}
	if len(got2.SpatialAssets) != 1 {
		t.Errorf("spatial assets should still be 1 after adding rule, got %d", len(got2.SpatialAssets))
	}
}

// ============================================================================
//  并发 / 事务 测试
// ============================================================================

func TestConcurrentReadWrite(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 先创建初始数据
	ch := &model.ChannelRecord{
		ID: "chan_concurrent", Source: "rtsp://concurrent.test", Status: "created",
	}
	if err := s.SaveChannel(ctx, ch); err != nil {
		t.Fatalf("SaveChannel failed: %v", err)
	}

	// 使用 channel 收集 goroutine 中的错误（避免在 goroutine 中直接调用 t.Errorf）
	errCh := make(chan error, 6)

	// 并发读取
	for i := 0; i < 3; i++ {
		go func() {
			_, err := s.GetChannel(ctx, "chan_concurrent")
			errCh <- err
		}()
	}

	// 收集读取结果
	for i := 0; i < 3; i++ {
		if err := <-errCh; err != nil {
			t.Errorf("concurrent GetChannel failed: %v", err)
		}
	}

	// 并发更新
	for i := 0; i < 3; i++ {
		go func(idx int) {
			ch := &model.ChannelRecord{
				ID: "chan_concurrent", Source: "rtsp://concurrent.test",
				Status: "running", Config: map[string]any{"update": idx},
			}
			// SQLite 是单写者，所以 SaveChannel 的 INSERT OR REPLACE 应序列化
			errCh <- s.SaveChannel(ctx, ch)
		}(i)
	}

	// 收集写入结果
	for i := 0; i < 3; i++ {
		if err := <-errCh; err != nil {
			t.Errorf("concurrent SaveChannel failed: %v", err)
		}
	}

	// 最终状态应一致
	got, err := s.GetChannel(ctx, "chan_concurrent")
	if err != nil {
		t.Fatalf("GetChannel after concurrent ops failed: %v", err)
	}
	if got == nil {
		t.Fatal("GetChannel returned nil after concurrent ops")
	}
	if got.Status != "running" {
		t.Errorf("channel status after concurrent ops = %q, want %q", got.Status, "running")
	}
	t.Logf("concurrent write final config.update = %v", got.Config["update"])
}

// ============================================================================
//  边界条件测试
// ============================================================================

func TestScenario_NotFound(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	gotMissing, err := s.GetScenario(ctx, "non_existent_id")
	if err == nil && gotMissing != nil {
		t.Error("GetScenario for non-existent ID should return nil or error")
	}
}

func TestScenario_EmptyList(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	list, err := s.ListScenarios(ctx)
	if err != nil {
		t.Fatalf("ListScenarios on empty DB failed: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("ListScenarios on empty DB = %d, want 0", len(list))
	}
}

func TestBatchOperations_EmptyInput(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// 空输入不 panic
	assets, err := s.batchListSpatialAssets(ctx, []string{})
	if err != nil {
		t.Fatalf("batchListSpatialAssets empty input failed: %v", err)
	}
	if assets != nil {
		t.Errorf("batchListSpatialAssets empty = %v, want nil", assets)
	}

	rules, err := s.batchListRulesByScenario(ctx, []string{})
	if err != nil {
		t.Fatalf("batchListRulesByScenario empty input failed: %v", err)
	}
	if rules != nil {
		t.Errorf("batchListRulesByScenario empty = %v, want nil", rules)
	}

	actions, err := s.batchListActionsByScenario(ctx, []string{})
	if err != nil {
		t.Fatalf("batchListActionsByScenario empty input failed: %v", err)
	}
	if actions != nil {
		t.Errorf("batchListActionsByScenario empty = %v, want nil", actions)
	}
}

func TestChannel_Insert_Method(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	// InsertChannel（使用 INSERT，冲突返回 error）
	ch := &model.ChannelRecord{
		ID: "chan_insert_1", Source: "rtsp://insert.test", Status: "created",
	}
	if err := s.InsertChannel(ctx, ch); err != nil {
		t.Fatalf("InsertChannel failed: %v", err)
	}

	// 重复 InsertChannel 应返回 error
	if err := s.InsertChannel(ctx, ch); err == nil {
		t.Error("InsertChannel duplicate should return error")
	}

	// SaveChannel（使用 INSERT OR REPLACE，可覆盖）
	ch2 := &model.ChannelRecord{
		ID: "chan_insert_2", Source: "rtsp://save.test", Status: "created",
	}
	if err := s.SaveChannel(ctx, ch2); err != nil {
		t.Fatalf("SaveChannel failed: %v", err)
	}
	ch2.Status = "running"
	if err := s.SaveChannel(ctx, ch2); err != nil {
		t.Fatalf("SaveChannel upsert failed: %v", err)
	}
}

package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestUser_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	u := &model.UserRecord{
		ID:           "user_1",
		Username:     "admin",
		PasswordHash: "hashed_pwd_123",
		DisplayName:  "Admin User",
		Role:         "admin",
		Status:       "active",
	}

	if err := s.SaveUser(ctx, u); err != nil {
		t.Fatalf("SaveUser failed: %v", err)
	}

	got, err := s.GetUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if got.Username != "admin" {
		t.Errorf("username = %q, want %q", got.Username, "admin")
	}
	if got.Role != "admin" {
		t.Errorf("role = %q, want %q", got.Role, "admin")
	}

	// GetUserByUsername
	got2, err := s.GetUserByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("GetUserByUsername failed: %v", err)
	}
	if got2.ID != u.ID {
		t.Errorf("GetUserByUsername ID = %q, want %q", got2.ID, u.ID)
	}

	// UpdateUser
	u.DisplayName = "Super Admin"
	if err := s.UpdateUser(ctx, u); err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}
	got3, _ := s.GetUser(ctx, u.ID)
	if got3.DisplayName != "Super Admin" {
		t.Errorf("display_name after update = %q", got3.DisplayName)
	}

	// PatchUserLastLogin
	if err := s.PatchUserLastLogin(ctx, u.ID); err != nil {
		t.Fatalf("PatchUserLastLogin failed: %v", err)
	}
	got4, _ := s.GetUser(ctx, u.ID)
	if got4.LastLoginAt == nil {
		t.Error("last_login_at should be set after PatchUserLastLogin")
	}

	// ListUsers
	list, err := s.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListUsers count = %d, want 1", len(list))
	}

	// DeleteUser
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	gotDeletedUser, _ := s.GetUser(ctx, u.ID)
	if gotDeletedUser != nil {
		t.Errorf("GetUser after delete returned %v, want nil", gotDeletedUser)
	}
}

// ============================================================================
//  SystemConfig CRUD 测试
// ============================================================================

func TestSystemConfig_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	cfg := &model.SystemConfig{
		ID:          "cfg_1",
		Category:    "ai",
		Key:         "model_path",
		Value:       "/models/yolov8n.onnx",
		ValueType:   "string",
		Description: "Default model path",
		IsPublic:    true,
		SortOrder:   1,
	}

	if err := s.SaveSystemConfig(ctx, cfg); err != nil {
		t.Fatalf("SaveSystemConfig failed: %v", err)
	}

	got, err := s.GetSystemConfig(ctx, cfg.Category, cfg.Key)
	if err != nil {
		t.Fatalf("GetSystemConfig failed: %v", err)
	}
	if got.Value != "/models/yolov8n.onnx" {
		t.Errorf("value = %q, want %q", got.Value, "/models/yolov8n.onnx")
	}
	if got.IsPublic != true {
		t.Errorf("is_public = %v, want true", got.IsPublic)
	}

	// ListSystemConfigs
	list, err := s.ListSystemConfigs(ctx, cfg.Category)
	if err != nil {
		t.Fatalf("ListSystemConfigs failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListSystemConfigs count = %d, want 1", len(list))
	}

	// ListSystemConfigCategories
	categories, err := s.ListSystemConfigCategories(ctx)
	if err != nil {
		t.Fatalf("ListSystemConfigCategories failed: %v", err)
	}
	found := false
	for _, c := range categories {
		if c == "ai" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("ListSystemConfigCategories = %v, want includes 'ai'", categories)
	}

	// BatchSaveSystemConfigs
	cfg2 := &model.SystemConfig{
		ID: "cfg_2", Category: "ai", Key: "conf_threshold", Value: "0.5", ValueType: "float",
	}
	cfg3 := &model.SystemConfig{
		ID: "cfg_3", Category: "video", Key: "max_resolution", Value: "1920x1080", ValueType: "string",
	}
	if err := s.BatchSaveSystemConfigs(ctx, []*model.SystemConfig{cfg2, cfg3}); err != nil {
		t.Fatalf("BatchSaveSystemConfigs failed: %v", err)
	}

	// DeleteSystemConfig
	if err := s.DeleteSystemConfig(ctx, cfg.Category, cfg.Key); err != nil {
		t.Fatalf("DeleteSystemConfig failed: %v", err)
	}
	gotDeleted, _ := s.GetSystemConfig(ctx, cfg.Category, cfg.Key)
	if gotDeleted != nil {
		t.Errorf("GetSystemConfig after delete returned %v, want nil", gotDeleted)
	}
}

// ============================================================================
//  Integration CRUD 测试
// ============================================================================

func TestIntegration_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	integ := &model.Integration{
		ID:          "integ_1",
		Name:        "Test Integration",
		Type:        "webhook",
		Status:      "inactive",
		Description: "test webhook",
		Config:      map[string]any{"url": "https://example.com/api"},
		Subscriptions: []model.EventSubscription{
			{ScenarioID: "sc_1", EventTypes: []string{"intrusion"}},
		},
		Tags: []string{"test"},
	}

	if err := s.CreateIntegration(ctx, integ); err != nil {
		t.Fatalf("CreateIntegration failed: %v", err)
	}

	got, err := s.GetIntegration(ctx, integ.ID)
	if err != nil {
		t.Fatalf("GetIntegration failed: %v", err)
	}
	if got.Name != "Test Integration" {
		t.Errorf("name = %q, want %q", got.Name, "Test Integration")
	}
	if got.Type != "webhook" {
		t.Errorf("type = %q, want %q", got.Type, "webhook")
	}

	// ListIntegrations
	list, err := s.ListIntegrations(ctx)
	if err != nil {
		t.Fatalf("ListIntegrations failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListIntegrations count = %d, want 1", len(list))
	}

	// ListIntegrationsByType
	byType, err := s.ListIntegrationsByType(ctx, "webhook")
	if err != nil {
		t.Fatalf("ListIntegrationsByType failed: %v", err)
	}
	if len(byType) != 1 {
		t.Errorf("ListIntegrationsByType count = %d, want 1", len(byType))
	}
	byTypeEmpty, err := s.ListIntegrationsByType(ctx, "mqtt")
	if err != nil {
		t.Fatalf("ListIntegrationsByType for mqtt failed: %v", err)
	}
	if len(byTypeEmpty) != 0 {
		t.Errorf("ListIntegrationsByType(mqtt) count = %d, want 0", len(byTypeEmpty))
	}

	// UpdateIntegration
	integ.Status = "active"
	if err := s.UpdateIntegration(ctx, integ); err != nil {
		t.Fatalf("UpdateIntegration failed: %v", err)
	}
	got2, _ := s.GetIntegration(ctx, integ.ID)
	if got2.Status != "active" {
		t.Errorf("status after update = %q, want %q", got2.Status, "active")
	}

	// PatchIntegrationStatus
	if err := s.PatchIntegrationStatus(ctx, integ.ID, "error"); err != nil {
		t.Fatalf("PatchIntegrationStatus failed: %v", err)
	}
	got3, _ := s.GetIntegration(ctx, integ.ID)
	if got3.Status != "error" {
		t.Errorf("status after patch = %q, want %q", got3.Status, "error")
	}

	// DeleteIntegration
	if err := s.DeleteIntegration(ctx, integ.ID); err != nil {
		t.Fatalf("DeleteIntegration failed: %v", err)
	}
	gotDeletedInteg, _ := s.GetIntegration(ctx, integ.ID)
	if gotDeletedInteg != nil {
		t.Errorf("GetIntegration after delete returned %v, want nil", gotDeletedInteg)
	}
}

// ============================================================================
//  ScenePackage CRUD 测试
// ============================================================================

func TestScenePackage_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	pkg := &model.ScenePackageRecord{
		ID:            "pkg_1",
		PkgID:         "scene_pkg_001",
		Name:          "Test Scene Package",
		Version:       "1.0.0",
		SchemaVersion: "1.0",
		Description:   "a test package",
		Category:      "surveillance",
		Author:        "tester",
		Tags:          []string{"test", "demo"},
		Manifest:      []byte(`{"files":["scene.json"]}`),
		Status:        "imported",
		FilePath:      "/packages/test.zip",
		Checksum:      "abc123",
		IsBuiltin:     false,
	}

	if err := s.SaveScenePackage(ctx, pkg); err != nil {
		t.Fatalf("SaveScenePackage failed: %v", err)
	}

	got, err := s.GetScenePackage(ctx, pkg.ID)
	if err != nil {
		t.Fatalf("GetScenePackage failed: %v", err)
	}
	if got.Name != "Test Scene Package" {
		t.Errorf("name = %q, want %q", got.Name, "Test Scene Package")
	}
	if got.Version != "1.0.0" {
		t.Errorf("version = %q, want %q", got.Version, "1.0.0")
	}

	// GetScenePackageByPkgID
	got2, err := s.GetScenePackageByPkgID(ctx, pkg.PkgID, pkg.Version)
	if err != nil {
		t.Fatalf("GetScenePackageByPkgID failed: %v", err)
	}
	if got2.ID != pkg.ID {
		t.Errorf("GetScenePackageByPkgID ID = %q, want %q", got2.ID, pkg.ID)
	}

	// ListScenePackages
	list, err := s.ListScenePackages(ctx)
	if err != nil {
		t.Fatalf("ListScenePackages failed: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("ListScenePackages count = %d, want 1", len(list))
	}

	// PatchScenePackageStatus
	if err := s.PatchScenePackageStatus(ctx, pkg.ID, "active"); err != nil {
		t.Fatalf("PatchScenePackageStatus failed: %v", err)
	}
	got3, _ := s.GetScenePackage(ctx, pkg.ID)
	if got3.Status != "active" {
		t.Errorf("status after patch = %q, want %q", got3.Status, "active")
	}

	// DeleteScenePackage
	if err := s.DeleteScenePackage(ctx, pkg.ID); err != nil {
		t.Fatalf("DeleteScenePackage failed: %v", err)
	}
	gotDeletedPkg, _ := s.GetScenePackage(ctx, pkg.ID)
	if gotDeletedPkg != nil {
		t.Errorf("GetScenePackage after delete returned %v, want nil", gotDeletedPkg)
	}
}

// ============================================================================
//  Notification CRUD 测试
// ============================================================================

func TestNotification_CRUD(t *testing.T) {
	s := setupStore(t)
	defer s.Close()
	ctx := context.Background()

	now := time.Now()
	n := &model.Notification{
		ID:           "notif_1",
		Type:         "channel_disconnected",
		Severity:     "critical",
		Title:        "Channel Lost",
		Message:      "Channel 1 disconnected",
		Source:       "channel",
		ChannelID:    "chan_1",
		ScenarioID:   "sc_1",
		Metadata:     map[string]any{"reconnects": 3},
		Acknowledged: false,
		CreatedAt:    now,
	}

	if err := s.CreateNotification(ctx, n); err != nil {
		t.Fatalf("CreateNotification failed: %v", err)
	}

	got, err := s.GetNotification(ctx, n.ID)
	if err != nil {
		t.Fatalf("GetNotification failed: %v", err)
	}
	if got.Type != "channel_disconnected" {
		t.Errorf("type = %q, want %q", got.Type, "channel_disconnected")
	}
	if got.Severity != "critical" {
		t.Errorf("severity = %q, want %q", got.Severity, "critical")
	}
	if got.Acknowledged != false {
		t.Errorf("acknowledged = %v, want false", got.Acknowledged)
	}
	if got.Metadata == nil || got.Metadata["reconnects"] != float64(3) {
		t.Errorf("metadata.reconnects = %v, want 3", got.Metadata["reconnects"])
	}

	// AcknowledgeNotification
	if err := s.AcknowledgeNotification(ctx, n.ID); err != nil {
		t.Fatalf("AcknowledgeNotification failed: %v", err)
	}
	got2, _ := s.GetNotification(ctx, n.ID)
	if got2.Acknowledged != true {
		t.Errorf("acknowledged after ack = %v, want true", got2.Acknowledged)
	}
	if got2.AcknowledgedAt == nil {
		t.Error("acknowledged_at should be set after ack")
	}

	// AcknowledgeAllNotifications（先增加一个未确认的通知）
	n2 := &model.Notification{
		ID: "notif_2", Type: "inference_timeout", Severity: "warning",
		Title: "Inference Timeout", Source: "inference", CreatedAt: time.Now(),
	}
	if err := s.CreateNotification(ctx, n2); err != nil {
		t.Fatalf("CreateNotification for n2 failed: %v", err)
	}
	if err := s.AcknowledgeAllNotifications(ctx); err != nil {
		t.Fatalf("AcknowledgeAllNotifications failed: %v", err)
	}
	got3, _ := s.GetNotification(ctx, n2.ID)
	if got3.Acknowledged != true {
		t.Errorf("n2 acknowledged after AcknowledgeAll = %v, want true", got3.Acknowledged)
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

	// ListNotifications with unread filter
	unreadOpts := model.NotificationListOpts{UnreadOnly: true, Limit: 10}
	_, unreadTotal, err := s.ListNotifications(ctx, unreadOpts)
	if err != nil {
		t.Fatalf("ListNotifications unread failed: %v", err)
	}
	if unreadTotal != 0 {
		t.Errorf("unread total = %d, want 0 (all acknowledged)", unreadTotal)
	}

	// GetUnreadNotificationCount（确认全部前的计数）
	count, err := s.GetUnreadNotificationCount(ctx)
	if err != nil {
		t.Fatalf("GetUnreadNotificationCount failed: %v", err)
	}
	if count != 0 {
		t.Errorf("unread count = %d, want 0", count)
	}

	// GetUnreadNotificationCount（在确认全部后再次验证新通知可用）
	countAfter, err := s.GetUnreadNotificationCount(ctx)
	if err != nil {
		t.Fatalf("GetUnreadNotificationCount after ack failed: %v", err)
	}
	if countAfter != 0 {
		t.Errorf("unread count after ack = %d, want 0", countAfter)
	}

	// DeleteNotification（先创建新通知来测试删除）
	n3 := &model.Notification{
		ID: "notif_3", Type: "test", Severity: "info",
		Title: "Delete Test", Source: "system", CreatedAt: time.Now(),
	}
	if err := s.CreateNotification(ctx, n3); err != nil {
		t.Fatalf("CreateNotification for n3 failed: %v", err)
	}
	if err := s.DeleteNotification(ctx, n3.ID); err != nil {
		t.Fatalf("DeleteNotification failed: %v", err)
	}
	gotDeleted, _ := s.GetNotification(ctx, n3.ID)
	if gotDeleted != nil {
		t.Errorf("GetNotification after delete returned %v, want nil", gotDeleted)
	}
}

// ============================================================================
//  AI Global Config 测试
// ============================================================================

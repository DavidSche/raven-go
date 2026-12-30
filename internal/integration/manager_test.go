package integration

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ==================== Mock Store ====================
//
// mockMgrStore 嵌入 store.Store 接口（nil），仅覆盖集成相关方法。
// 未覆盖的方法会在调用时 panic，帮助发现意外的依赖。

type mockMgrStore struct {
	store.Store
	mu             sync.Mutex
	integrations   map[string]*model.Integration
	statusPatches  map[string]string
	createErr      error
	getErr         error
	deleteErr      error
	updateErr      error
	updateCalls    int
	patchStatusErr error
}

func newMockMgrStore() *mockMgrStore {
	return &mockMgrStore{
		integrations:  make(map[string]*model.Integration),
		statusPatches: make(map[string]string),
	}
}

func (m *mockMgrStore) CreateIntegration(ctx context.Context, i *model.Integration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.createErr != nil {
		return m.createErr
	}
	m.integrations[i.ID] = i
	return nil
}

func (m *mockMgrStore) GetIntegration(ctx context.Context, id string) (*model.Integration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return nil, m.getErr
	}
	i, ok := m.integrations[id]
	if !ok {
		return nil, fmt.Errorf("integration %s not found", id)
	}
	return i, nil
}

func (m *mockMgrStore) ListIntegrations(ctx context.Context) ([]*model.Integration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]*model.Integration, 0, len(m.integrations))
	for _, i := range m.integrations {
		result = append(result, i)
	}
	return result, nil
}

func (m *mockMgrStore) ListIntegrationsByType(ctx context.Context, intType string) ([]*model.Integration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var result []*model.Integration
	for _, i := range m.integrations {
		if i.Type == intType {
			result = append(result, i)
		}
	}
	return result, nil
}

func (m *mockMgrStore) UpdateIntegration(ctx context.Context, i *model.Integration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updateErr != nil {
		return m.updateErr
	}
	m.updateCalls++
	m.integrations[i.ID] = i
	return nil
}

func (m *mockMgrStore) PatchIntegrationStatus(ctx context.Context, id, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.patchStatusErr != nil {
		return m.patchStatusErr
	}
	m.statusPatches[id] = status
	if i, ok := m.integrations[id]; ok {
		i.Status = status
	}
	return nil
}

func (m *mockMgrStore) DeleteIntegration(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.integrations, id)
	return nil
}

func (m *mockMgrStore) getStatusPatch(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusPatches[id]
}

// ==================== 辅助函数 ====================

func newTestManager() (*Manager, *mockMgrStore, *DriverRegistry) {
	st := newMockMgrStore()
	registry := NewDriverRegistry()
	registry.RegisterConfigValidator("mock", func(config map[string]any) error {
		return nil
	})
	mgr := NewManager(st, registry, nil, nil)
	return mgr, st, registry
}

func newTestIntegrationWithStatus(id, status string) *model.Integration {
	return &model.Integration{
		ID:     id,
		Name:   "test-" + id,
		Type:   "mock",
		Status: status,
		Config: map[string]any{},
	}
}

// ==================== NewManager 测试 ====================

func TestNewManager(t *testing.T) {
	st := newMockMgrStore()
	registry := NewDriverRegistry()
	mgr := NewManager(st, registry, nil, nil)

	if mgr == nil {
		t.Fatal("NewManager returned nil")
	}
	if mgr.store != st {
		t.Error("store not set correctly")
	}
	if mgr.registry != registry {
		t.Error("registry not set correctly")
	}
	if mgr.runtimes == nil {
		t.Error("runtimes map is nil")
	}
}

// ==================== Create 测试 ====================

func TestManager_Create(t *testing.T) {
	mgr, st, _ := newTestManager()

	i := &model.Integration{
		ID:   "int-1",
		Name: "test",
		Type: "mock",
	}
	if err := mgr.Create(context.Background(), i); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	// 验证存储中有该集成
	got, err := st.GetIntegration(context.Background(), "int-1")
	if err != nil {
		t.Fatalf("GetIntegration: %v", err)
	}
	if got.Name != "test" {
		t.Errorf("stored Name = %q, want %q", got.Name, "test")
	}
}

func TestManager_Create_DefaultStatus(t *testing.T) {
	mgr, st, _ := newTestManager()

	i := &model.Integration{
		ID:   "int-1",
		Name: "test",
		Type: "mock",
		// Status 为空
	}
	if err := mgr.Create(context.Background(), i); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, _ := st.GetIntegration(context.Background(), "int-1")
	if got.Status != "inactive" {
		t.Errorf("Status = %q, want %q (default)", got.Status, "inactive")
	}
}

func TestManager_Create_StoreError(t *testing.T) {
	mgr, st, _ := newTestManager()
	st.createErr = errors.New("db error")

	i := &model.Integration{ID: "int-1", Name: "test", Type: "mock"}
	if err := mgr.Create(context.Background(), i); err == nil {
		t.Error("Create should return error when store fails")
	}
}

// ==================== Get 测试 ====================

func TestManager_Get(t *testing.T) {
	mgr, st, _ := newTestManager()

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")

	got, err := mgr.Get(context.Background(), "int-1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != "int-1" {
		t.Errorf("ID = %q, want %q", got.ID, "int-1")
	}
}

func TestManager_Get_NotFound(t *testing.T) {
	mgr, _, _ := newTestManager()

	_, err := mgr.Get(context.Background(), "nonexistent")
	if err == nil {
		t.Error("Get should return error for non-existent integration")
	}
}

// ==================== List 测试 ====================

func TestManager_List(t *testing.T) {
	mgr, st, _ := newTestManager()

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	st.integrations["int-2"] = newTestIntegrationWithStatus("int-2", "inactive")

	list, err := mgr.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("List count = %d, want 2", len(list))
	}
}

func TestManager_List_Empty(t *testing.T) {
	mgr, _, _ := newTestManager()

	list, err := mgr.List(context.Background())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("List count = %d, want 0", len(list))
	}
}

// ==================== Update 测试 ====================

func TestManager_Update(t *testing.T) {
	mgr, st, _ := newTestManager()

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")

	updated := &model.Integration{
		ID:     "int-1",
		Name:   "updated-name",
		Type:   "mock",
		Status: "active",
	}
	if err := mgr.Update(context.Background(), updated); err != nil {
		t.Fatalf("Update: %v", err)
	}

	got, _ := st.GetIntegration(context.Background(), "int-1")
	if got.Name != "updated-name" {
		t.Errorf("Name after update = %q, want %q", got.Name, "updated-name")
	}
}

func TestManager_Update_StoreError(t *testing.T) {
	mgr, st, _ := newTestManager()
	st.updateErr = errors.New("db error")

	i := &model.Integration{ID: "int-1", Name: "test", Type: "mock"}
	if err := mgr.Update(context.Background(), i); err == nil {
		t.Error("Update should return error when store fails")
	}
}

// ==================== Delete 测试 ====================

func TestManager_Delete(t *testing.T) {
	mgr, st, _ := newTestManager()

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "inactive")

	if err := mgr.Delete(context.Background(), "int-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	// 验证已删除
	if _, err := st.GetIntegration(context.Background(), "int-1"); err == nil {
		t.Error("integration should be deleted from store")
	}
}

func TestManager_Delete_ActiveReturnsError(t *testing.T) {
	mgr, st, registry := newTestManager()

	// 注册一个 mock driver factory
	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	// 创建并启动集成
	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 删除活跃的集成应返回错误
	if err := mgr.Delete(context.Background(), "int-1"); err == nil {
		t.Error("Delete should return error for active integration")
	}

	// 清理
	mgr.StopAll()
}

func TestManager_Delete_StoreError(t *testing.T) {
	mgr, st, _ := newTestManager()
	st.deleteErr = errors.New("db error")

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "inactive")
	if err := mgr.Delete(context.Background(), "int-1"); err == nil {
		t.Error("Delete should return error when store fails")
	}
}

// ==================== Start / Stop 测试 ====================

func TestManager_StartStop(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "inactive")

	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 验证 runtime 已创建
	rt, ok := mgr.GetRuntime("int-1")
	if !ok {
		t.Fatal("runtime not found after Start")
	}
	if rt.Status() != RuntimeActive {
		t.Errorf("runtime Status = %q, want %q", rt.Status(), RuntimeActive)
	}

	// 验证状态被 patch 为 active
	if patch := st.getStatusPatch("int-1"); patch != "active" {
		t.Errorf("status patch = %q, want %q", patch, "active")
	}

	// Stop
	if err := mgr.Stop(context.Background(), "int-1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	// 验证 runtime 已移除
	if _, ok := mgr.GetRuntime("int-1"); ok {
		t.Error("runtime should be removed after Stop")
	}

	// 验证状态被 patch 为 inactive
	if patch := st.getStatusPatch("int-1"); patch != "inactive" {
		t.Errorf("status patch = %q, want %q", patch, "inactive")
	}
}

func TestManager_Start_AlreadyActive(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("first Start: %v", err)
	}

	// 再次 Start 应返回错误
	if err := mgr.Start(context.Background(), "int-1"); err == nil {
		t.Error("Start should return error for already active integration")
	}

	mgr.StopAll()
}

func TestManager_Start_NotFound(t *testing.T) {
	mgr, _, registry := newTestManager()
	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	if err := mgr.Start(context.Background(), "nonexistent"); err == nil {
		t.Error("Start should return error for non-existent integration")
	}
}

func TestManager_Start_UnknownType(t *testing.T) {
	mgr, st, _ := newTestManager()
	// 不注册任何 driver factory

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "inactive")
	if err := mgr.Start(context.Background(), "int-1"); err == nil {
		t.Error("Start should return error for unknown driver type")
	}
}

func TestManager_Start_DriverStartError(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock", startErr: errors.New("driver init failed")}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "inactive")
	if err := mgr.Start(context.Background(), "int-1"); err == nil {
		t.Error("Start should return error when driver.Start fails")
	}
}

func TestManager_Stop_NotRunning(t *testing.T) {
	mgr, _, _ := newTestManager()

	if err := mgr.Stop(context.Background(), "nonexistent"); err == nil {
		t.Error("Stop should return error for non-running integration")
	}
}

// ==================== Restart 测试 ====================

func TestManager_Restart(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Restart
	if err := mgr.Restart(context.Background(), "int-1"); err != nil {
		t.Fatalf("Restart: %v", err)
	}

	// 验证 runtime 仍存在且 active
	rt, ok := mgr.GetRuntime("int-1")
	if !ok {
		t.Fatal("runtime not found after Restart")
	}
	if rt.Status() != RuntimeActive {
		t.Errorf("runtime Status after Restart = %q, want %q", rt.Status(), RuntimeActive)
	}

	mgr.StopAll()
}

func TestManager_Restart_NotRunning(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "inactive")

	// Restart 一个未运行的集成应直接 Start
	if err := mgr.Restart(context.Background(), "int-1"); err != nil {
		t.Fatalf("Restart on non-running: %v", err)
	}

	mgr.StopAll()
}

// ==================== GetRuntime / ListRuntimes / AllMetrics 测试 ====================

func TestManager_GetRuntime_NotFound(t *testing.T) {
	mgr, _, _ := newTestManager()

	if _, ok := mgr.GetRuntime("nonexistent"); ok {
		t.Error("GetRuntime should return false for non-existent runtime")
	}
}

func TestManager_ListRuntimes_Empty(t *testing.T) {
	mgr, _, _ := newTestManager()

	list := mgr.ListRuntimes()
	if len(list) != 0 {
		t.Errorf("ListRuntimes count = %d, want 0", len(list))
	}
}

func TestManager_ListRuntimes(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	st.integrations["int-2"] = newTestIntegrationWithStatus("int-2", "active")

	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start int-1: %v", err)
	}
	if err := mgr.Start(context.Background(), "int-2"); err != nil {
		t.Fatalf("Start int-2: %v", err)
	}

	list := mgr.ListRuntimes()
	if len(list) != 2 {
		t.Errorf("ListRuntimes count = %d, want 2", len(list))
	}
	if list["int-1"] != RuntimeActive {
		t.Errorf("int-1 status = %q, want %q", list["int-1"], RuntimeActive)
	}
	if list["int-2"] != RuntimeActive {
		t.Errorf("int-2 status = %q, want %q", list["int-2"], RuntimeActive)
	}

	mgr.StopAll()
}

func TestManager_AllMetrics(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	metrics := mgr.AllMetrics()
	if len(metrics) != 1 {
		t.Errorf("AllMetrics count = %d, want 1", len(metrics))
	}
	if _, ok := metrics["int-1"]; !ok {
		t.Error("AllMetrics should contain int-1")
	}

	mgr.StopAll()
}

// ==================== StopAll 测试 ====================

func TestManager_StopAll(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	st.integrations["int-2"] = newTestIntegrationWithStatus("int-2", "active")

	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start int-1: %v", err)
	}
	if err := mgr.Start(context.Background(), "int-2"); err != nil {
		t.Fatalf("Start int-2: %v", err)
	}

	mgr.StopAll()

	// 验证所有 runtime 已停止并移除
	if _, ok := mgr.GetRuntime("int-1"); ok {
		t.Error("int-1 should be removed after StopAll")
	}
	if _, ok := mgr.GetRuntime("int-2"); ok {
		t.Error("int-2 should be removed after StopAll")
	}

	// ListRuntimes 应为空
	if list := mgr.ListRuntimes(); len(list) != 0 {
		t.Errorf("ListRuntimes after StopAll = %d, want 0", len(list))
	}
}

func TestManager_StopAll_Empty(t *testing.T) {
	mgr, _, _ := newTestManager()

	// StopAll 在没有 runtime 时不应 panic
	mgr.StopAll()
}

// ==================== Registry 测试 ====================

func TestManager_Registry(t *testing.T) {
	st := newMockMgrStore()
	registry := NewDriverRegistry()
	mgr := NewManager(st, registry, nil, nil)

	if mgr.Registry() != registry {
		t.Error("Registry() returned wrong registry")
	}
}

// ==================== LoadFromStore 测试 ====================

func TestManager_LoadFromStore(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	// 创建几个集成，有些 active 有些 inactive
	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	st.integrations["int-2"] = newTestIntegrationWithStatus("int-2", "inactive")
	st.integrations["int-3"] = newTestIntegrationWithStatus("int-3", "active")

	mgr.LoadFromStore(context.Background())

	// 验证只有 active 的被启动
	if _, ok := mgr.GetRuntime("int-1"); !ok {
		t.Error("int-1 (active) should be started")
	}
	if _, ok := mgr.GetRuntime("int-2"); ok {
		t.Error("int-2 (inactive) should not be started")
	}
	if _, ok := mgr.GetRuntime("int-3"); !ok {
		t.Error("int-3 (active) should be started")
	}

	mgr.StopAll()
}

func TestManager_LoadFromStore_StartError(t *testing.T) {
	mgr, st, registry := newTestManager()

	// 注册一个总是失败的 driver factory
	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock", startErr: errors.New("init failed")}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")

	// LoadFromStore 不应 panic，应将状态 patch 为 "error"
	mgr.LoadFromStore(context.Background())

	if patch := st.getStatusPatch("int-1"); patch != "error" {
		t.Errorf("status patch for failed start = %q, want %q", patch, "error")
	}

	mgr.StopAll()
}

// ==================== Update with Active Runtime 测试 ====================

func TestManager_Update_RefreshesActiveRuntime(t *testing.T) {
	mgr, st, registry := newTestManager()

	registry.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriver{typeStr: "mock"}, nil
	})

	st.integrations["int-1"] = newTestIntegrationWithStatus("int-1", "active")
	if err := mgr.Start(context.Background(), "int-1"); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// 更新集成，添加订阅配置
	updated := &model.Integration{
		ID:     "int-1",
		Name:   "updated",
		Type:   "mock",
		Status: "active",
		Subscriptions: []model.EventSubscription{
			{ScenarioID: "sc1", EventTypes: []string{"intrusion"}},
		},
	}
	if err := mgr.Update(context.Background(), updated); err != nil {
		t.Fatalf("Update: %v", err)
	}

	// 验证 runtime 中的 integration 也被更新
	rt, ok := mgr.GetRuntime("int-1")
	if !ok {
		t.Fatal("runtime not found")
	}
	gotIntegration := rt.Integration()
	if gotIntegration.Name != "updated" {
		t.Errorf("runtime integration Name = %q, want %q", gotIntegration.Name, "updated")
	}
	if len(gotIntegration.Subscriptions) != 1 {
		t.Errorf("runtime integration subscriptions count = %d, want 1", len(gotIntegration.Subscriptions))
	}

	mgr.StopAll()
}

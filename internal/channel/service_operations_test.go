package channel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestCleanupChannelResources_CleansFlowGraph(t *testing.T) {
	svc, runtimeMgr, _ := makeSvc(t)

	svc.SetFlowGraph("cam-cleanup-fg", json.RawMessage(`{"nodes":["a"]}`))
	if svc.GetFlowGraph("cam-cleanup-fg") == nil {
		t.Fatal("flow graph should exist before cleanup")
	}

	svc.cleanupChannelResources("cam-cleanup-fg")

	if svc.GetFlowGraph("cam-cleanup-fg") != nil {
		t.Error("flow graph should be removed after cleanupChannelResources")
	}

	// RemoveRuntime 应被调用
	if len(runtimeMgr.removeRuntimeCalls) != 1 || runtimeMgr.removeRuntimeCalls[0] != "cam-cleanup-fg" {
		t.Errorf("RemoveRuntime not called, calls: %v", runtimeMgr.removeRuntimeCalls)
	}

	// 其他通道不受影响
	svc.SetFlowGraph("cam-cleanup-keep", json.RawMessage(`{"nodes":["b"]}`))
	if svc.GetFlowGraph("cam-cleanup-keep") == nil {
		t.Error("other channel flow graph should still exist after cleanup")
	}

	// 清理后可重新 Set（map 未被破坏）
	svc.SetFlowGraph("cam-cleanup-fg", json.RawMessage(`{"nodes":["c"]}`))
	if svc.GetFlowGraph("cam-cleanup-fg") == nil {
		t.Error("flow graph should be settable again after cleanup")
	}
} // TestDeleteChannel_CleansFlowGraph_StoreError 验证 store 级联删除失败时
// flowGraphs 仍被清理（清理独立于 store 错误路径）。
// 注意：通道需先在内存中存在（memErr==nil），store 错误才会被正确忽略；
// 若通道不存在且 store 错误，DeleteChannel 会返回 NOT_FOUND（与现有
// TestDeleteChannel_StoreError 的行为一致），无法测到本目标场景。
func TestDeleteChannel_CleansFlowGraph_StoreError(t *testing.T) {
	svc, _, mockStr := makeSvc(t)

	if _, err := svc.channelMgr.CreateChannel("cam-del-err-fg", "rtsp://test/x"); err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}
	svc.SetFlowGraph("cam-del-err-fg", json.RawMessage(`{"nodes":["a"]}`))
	mockStr.deleteCascadeErr = errors.New("db connection lost")

	if err := svc.DeleteChannel(context.Background(), "cam-del-err-fg"); err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}

	if svc.GetFlowGraph("cam-del-err-fg") != nil {
		t.Error("flow graph should be removed even when store cascade fails")
	}

	// 证明 store 错误分支确实被触发（防止误删 deleteCascadeErr 后测试空转）
	if len(mockStr.deleteCascadeCalls) != 1 || mockStr.deleteCascadeCalls[0] != "cam-del-err-fg" {
		t.Errorf("DeleteChannelCascade should be attempted, calls: %v", mockStr.deleteCascadeCalls)
	}
}

// TestFlowGraphs_ConcurrentSetGetDelete 验证 flowMu 保护下并发
// SetFlowGraph/GetFlowGraph/DeleteChannel 无数据竞争（配合 -race 运行），
// 且删除后无残留。
func TestFlowGraphs_ConcurrentSetGetDelete(t *testing.T) {
	svc, _, _ := makeSvc(t)

	const goroutines = 8
	const iterations = 500

	var wg sync.WaitGroup

	// 写者 goroutine：并发 Set + Get
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			id := fmt.Sprintf("cam-conc-%d", g)
			for i := 0; i < iterations; i++ {
				svc.SetFlowGraph(id, json.RawMessage(`{"nodes":[1]}`))
				_ = svc.GetFlowGraph(id)
			}
		}(g)
	}

	// 删除者 goroutine：并发 DeleteChannel
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < iterations; i++ {
			for g := 0; g < goroutines; g++ {
				_ = svc.DeleteChannel(context.Background(), fmt.Sprintf("cam-conc-%d", g))
			}
		}
	}()

	wg.Wait()

	// 删除后无残留：最后显式删除一次，确认 map 中无条目
	for g := 0; g < goroutines; g++ {
		id := fmt.Sprintf("cam-conc-%d", g)
		_ = svc.DeleteChannel(context.Background(), id)
		if svc.GetFlowGraph(id) != nil {
			t.Errorf("flow graph for %s should be removed after delete", id)
		}
	}
}

func TestDeleteChannel(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Create channel
	_, err := svc.CreateWithProbe(context.Background(), "cam-del1", "rtsp://test/del", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	// Delete it
	err = svc.DeleteChannel(context.Background(), "cam-del1")
	if err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}

	// Should be removed from memory
	_, exists := svc.channelMgr.GetChannel("cam-del1")
	if exists {
		t.Error("channel still exists in manager after DeleteChannel")
	}

	// RuntimeManager.RemoveRuntime should be called
	if len(runtimeMgr.removeRuntimeCalls) != 1 || runtimeMgr.removeRuntimeCalls[0] != "cam-del1" {
		t.Errorf("RemoveRuntime not called, calls: %v", runtimeMgr.removeRuntimeCalls)
	}

	// Store.DeleteChannelCascade should be called
	if len(mockStr.deleteCascadeCalls) != 1 || mockStr.deleteCascadeCalls[0] != "cam-del1" {
		t.Errorf("DeleteChannelCascade not called, calls: %v", mockStr.deleteCascadeCalls)
	}
}

func TestDeleteChannel_NotFound(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Delete of nonexistent channel should be idempotent (no error)
	err := svc.DeleteChannel(context.Background(), "nonexistent")
	if err != nil {
		t.Fatalf("DeleteChannel should be idempotent, got: %v", err)
	}

	// RemoveRuntime should still be called
	if len(runtimeMgr.removeRuntimeCalls) != 1 || runtimeMgr.removeRuntimeCalls[0] != "nonexistent" {
		t.Errorf("RemoveRuntime not called for nonexistent, calls: %v", runtimeMgr.removeRuntimeCalls)
	}

	// DeleteChannelCascade should still be called (idempotent — store always gets clean-up attempt)
	if len(mockStr.deleteCascadeCalls) != 1 || mockStr.deleteCascadeCalls[0] != "nonexistent" {
		t.Errorf("DeleteChannelCascade should be called for nonexistent, calls: %v", mockStr.deleteCascadeCalls)
	}
}

// ============================================================
// Tests: CheckChannelStatus
// ============================================================

func TestCheckChannelStatus_FromMemory(t *testing.T) {
	svc, _, mockStr := makeSvc(t)

	// Create a channel in memory
	result, err := svc.CreateWithProbe(context.Background(), "cam-check1", "rtsp://test/check", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}
	_ = result

	origProbe := probeStreamFn
	probeStreamFn = func(_ string, _ time.Duration, _ string, _, _, _ int) *ProbeResult {
		return &ProbeResult{
			Online:    true,
			Width:     1920,
			Height:    1080,
			Frame:     testFrame(),
			LatencyMs: 50,
		}
	}
	defer func() { probeStreamFn = origProbe }()

	pr, err := svc.CheckChannelStatus(context.Background(), "cam-check1")
	if err != nil {
		t.Fatalf("CheckChannelStatus failed: %v", err)
	}
	if pr == nil {
		t.Fatal("CheckChannelStatus returned nil")
	}
	if !pr.Online {
		t.Error("expected online=true")
	}
	if pr.Width != 1920 || pr.Height != 1080 {
		t.Errorf("resolution = %dx%d, want 1920x1080", pr.Width, pr.Height)
	}

	// Store should have been updated with resolution
	foundRes := false
	for _, call := range mockStr.patchResolutionCalls {
		if call.id == "cam-check1" && call.width == 1920 && call.height == 1080 {
			foundRes = true
			break
		}
	}
	if !foundRes {
		t.Error("PatchChannelResolution not called with new resolution")
	}
}

func TestCheckChannelStatus_NotFound(t *testing.T) {
	svc, _, _ := makeSvc(t)

	_, err := svc.CheckChannelStatus(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent channel")
	}
	var svcErr *ServiceError
	if !errors.As(err, &svcErr) {
		t.Fatalf("expected *ServiceError, got %T", err)
	}
	if svcErr.Code != "NOT_FOUND" {
		t.Errorf("ServiceError.Code = %q, want %q", svcErr.Code, "NOT_FOUND")
	}
}

// ============================================================
// Tests: ReconnectChannel
// ============================================================

func TestReconnectChannel_FromMemory(t *testing.T) {
	svc, _, _ := makeSvc(t)

	_, err := svc.CreateWithProbe(context.Background(), "cam-recon1", "rtsp://test/recon", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	err = svc.ReconnectChannel(context.Background(), "cam-recon1")
	if err != nil {
		t.Fatalf("ReconnectChannel failed: %v", err)
	}

	ch, exists := svc.channelMgr.GetChannel("cam-recon1")
	if !exists {
		t.Fatal("channel should still exist after reconnect")
	}
	// After reconnect, state should be Running (Start is called at end of Reconnect)
	if ch.GetState() != ChannelStateRunning {
		t.Errorf("After reconnect, state = %q, want %q", ch.GetState(), ChannelStateRunning)
	}
}

func TestReconnectChannel_FromStore(t *testing.T) {
	svc, _, mockStr := makeSvc(t)

	mockStr.channels["cam-recon2"] = &store.ChannelRecord{
		ID:     "cam-recon2",
		Source: "rtsp://test/recon2",
	}

	err := svc.ReconnectChannel(context.Background(), "cam-recon2")
	if err != nil {
		t.Fatalf("ReconnectChannel from store failed: %v", err)
	}

	ch, exists := svc.channelMgr.GetChannel("cam-recon2")
	if !exists {
		t.Fatal("channel should be created from store after reconnect")
	}
	if ch.GetState() != ChannelStateRunning {
		t.Errorf("After reconnect from store, state = %q, want %q", ch.GetState(), ChannelStateRunning)
	}
}

// ============================================================
// Tests: UpdateChannel
// ============================================================

func TestUpdateChannel_SourceAndProfile(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	_, err := svc.CreateWithProbe(context.Background(), "cam-upd1", "rtsp://test/orig", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	if err := svc.UpdateChannel(context.Background(), "cam-upd1", "rtsp://test/new", "profile2", "", "always"); err != nil {
		t.Fatalf("UpdateChannel failed: %v", err)
	}

	// Source should be updated in memory
	ch, exists := svc.channelMgr.GetChannel("cam-upd1")
	if !exists {
		t.Fatal("channel should exist")
	}
	if ch.Source != "rtsp://test/new" {
		t.Errorf("channel Source = %q, want %q", ch.Source, "rtsp://test/new")
	}

	// Display mode should be set via RuntimeManager
	foundDisplay := false
	for _, call := range runtimeMgr.setDisplayModeCalls {
		if call.channelID == "cam-upd1" && call.mode == "always" {
			foundDisplay = true
			break
		}
	}
	if !foundDisplay {
		t.Error("SetDisplayMode not called with 'always'")
	}

	// Store should be updated
	rec, err := mockStr.GetChannel(context.Background(), "cam-upd1")
	if err != nil {
		t.Fatalf("GetChannel failed: %v", err)
	}
	if rec == nil || rec.Source != "rtsp://test/new" {
		t.Errorf("store Source = %v, want rtsp://test/new", rec)
	}
}

// ============================================================
// Tests: FlowGraph
// ============================================================

func TestFlowGraph(t *testing.T) {
	svc, _, _ := makeSvc(t)

	// Initially nil
	graph := svc.GetFlowGraph("cam-f1")
	if graph != nil {
		t.Errorf("initial flow graph = %v, want nil", graph)
	}

	// Set and get
	data := json.RawMessage(`{"nodes":["a","b"]}`)
	svc.SetFlowGraph("cam-f1", data)

	got := svc.GetFlowGraph("cam-f1")
	if got == nil {
		t.Fatal("GetFlowGraph returned nil after Set")
	}
	var parsed map[string]any
	if err := json.Unmarshal(got, &parsed); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	nodes, ok := parsed["nodes"].([]any)
	if !ok || len(nodes) != 2 {
		t.Errorf("nodes = %v, want [a, b]", nodes)
	}

	// Different channel should not affect each other
	graph2 := svc.GetFlowGraph("cam-f2")
	if graph2 != nil {
		t.Errorf("flow graph for different channel = %v, want nil", graph2)
	}
}

// ============================================================
// Tests: RestoreChannels
// ============================================================

func TestRestoreActiveScenarios_CanceledContextDoesNotDeploy(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mockStr.listScenariosHook = cancel
	mockStr.scenarios = []*model.Scenario{
		{ID: "sc-canceled", Status: "active"},
	}

	svc.restoreActiveScenarios(ctx)

	if !mockStr.listScenariosCalled {
		t.Fatal("scenario list was not queried")
	}
	if len(runtimeMgr.deployScenarioCalls) != 0 {
		t.Fatalf("canceled restore deployed scenarios: %v", runtimeMgr.deployScenarioCalls)
	}
}

func TestRestoreChannels(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Pre-populate store with one running and one stopped channel
	mockStr.channels["cam-res1"] = &store.ChannelRecord{
		ID:            "cam-res1",
		Source:        "rtsp://test/res1",
		Status:        string(PersistStatusRunning),
		DesiredStatus: string(DesiredRunning),
	}
	mockStr.channels["cam-res2"] = &store.ChannelRecord{
		ID:            "cam-res2",
		Source:        "rtsp://test/res2",
		Status:        string(PersistStatusStopped),
		DesiredStatus: string(DesiredStopped),
	}
	mockStr.channels["cam-res3"] = &store.ChannelRecord{
		ID:            "cam-res3",
		Source:        "",
		Status:        string(PersistStatusRunning),
		DesiredStatus: string(DesiredRunning),
	}
	mockStr.scenarios = []*model.Scenario{
		{ID: "sc-active-1", Status: "active"},
	}

	svc.restoreScenariosDelay = 0

	svc.RestoreChannels(context.Background())

	// cam-res1 (running/desired=running) should be restored
	_, exists := svc.channelMgr.GetChannel("cam-res1")
	if !exists {
		t.Error("cam-res1 should be restored (running + desired=running)")
	}

	// cam-res2 (stopped/desired=stopped) should NOT be restored
	_, exists = svc.channelMgr.GetChannel("cam-res2")
	if exists {
		t.Error("cam-res2 should NOT be restored (desired=stopped)")
	}

	// cam-res3 (empty source) should NOT be restored
	_, exists = svc.channelMgr.GetChannel("cam-res3")
	if exists {
		t.Error("cam-res3 should NOT be restored (empty source)")
	}

	// Should have called EnsureRuntime for restored channel
	ensureCalled := false
	for _, call := range runtimeMgr.ensureRuntimeCalls {
		if call.channelID == "cam-res1" {
			ensureCalled = true
			break
		}
	}
	if !ensureCalled {
		t.Error("EnsureRuntime not called for restored channel cam-res1")
	}

	// Should have called DeployScenario for active scenarios
	if len(runtimeMgr.deployScenarioCalls) != 1 || runtimeMgr.deployScenarioCalls[0] != "sc-active-1" {
		t.Errorf("DeployScenario calls = %v, want [sc-active-1]", runtimeMgr.deployScenarioCalls)
	}
}

func TestRestoreChannels_RecoversScenarioDeployPanic(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)
	svc.restoreScenariosDelay = 0
	mockStr.scenarios = []*model.Scenario{
		{ID: "sc-panic", Status: "active"},
	}
	runtimeMgr.deployScenarioPanic = errors.New("deploy panic")

	svc.RestoreChannels(context.Background())

	if len(runtimeMgr.deployScenarioCalls) != 0 {
		t.Fatalf("panicking deploy should not be recorded: %v", runtimeMgr.deployScenarioCalls)
	}
}

// ============================================================
// Tests: Error types
// ============================================================

func TestServiceError_ImplementsError(t *testing.T) {
	err := &ServiceError{Code: "TEST_CODE", Message: "test message"}
	if err.Error() != "test message" {
		t.Errorf("Error() = %q, want %q", err.Error(), "test message")
	}
}

func TestServiceError_Unwrap(t *testing.T) {
	inner := errors.New("inner error")
	err := &ServiceError{Code: "WRAP", Message: "wrapped", Err: inner}
	if !errors.Is(err, inner) {
		t.Error("ServiceError should wrap inner error")
	}
}

// ============================================================
// Tests: UpdateChannel — 部分字段更新
// ============================================================

func TestUpdateChannel_ProfileOnlyPersists(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	_, err := svc.CreateWithProbe(context.Background(), "cam-upd-prof", "rtsp://test/orig", "initial-prof", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	if err := svc.UpdateChannel(context.Background(), "cam-upd-prof", "", "new-profile", "", ""); err != nil {
		t.Fatalf("UpdateChannel failed: %v", err)
	}

	ch, exists := svc.channelMgr.GetChannel("cam-upd-prof")
	if !exists {
		t.Fatal("channel should still exist")
	}
	if ch.Source != "rtsp://test/orig" {
		t.Errorf("channel Source changed = %q, want %q", ch.Source, "rtsp://test/orig")
	}

	if len(runtimeMgr.setDisplayModeCalls) != 0 {
		t.Errorf("SetDisplayMode unexpectedly called: %v", runtimeMgr.setDisplayModeCalls)
	}

	storeRec, _ := mockStr.GetChannel(context.Background(), "cam-upd-prof")
	if storeRec == nil {
		t.Fatal("store record should still exist")
	}
	if storeRec.Profile != "new-profile" {
		t.Errorf("store Profile = %q, want %q", storeRec.Profile, "new-profile")
	}
	if storeRec.Source != "rtsp://test/orig" {
		t.Errorf("store Source = %q, want unchanged", storeRec.Source)
	}
}

func TestUpdateChannel_StatusOnlyPersists(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)
	_, err := svc.CreateWithProbe(context.Background(), "cam-status-only", "rtsp://test/orig", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	if err := svc.UpdateChannel(context.Background(), "cam-status-only", "", "", string(PersistStatusStopped), ""); err != nil {
		t.Fatalf("UpdateChannel failed: %v", err)
	}

	rec, err := mockStr.GetChannel(context.Background(), "cam-status-only")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if rec == nil || rec.Status != string(PersistStatusStopped) {
		t.Fatalf("stored status = %+v, want %q", rec, PersistStatusStopped)
	}
	if len(runtimeMgr.setDisplayModeCalls) != 0 {
		t.Fatalf("SetDisplayMode calls = %v, want none", runtimeMgr.setDisplayModeCalls)
	}
}

func TestUpdateChannel_RejectsInvalidStatusWithoutMutation(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)
	_, err := svc.CreateWithProbe(context.Background(), "cam-invalid-status", "rtsp://test/orig", "initial-profile", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	if err := svc.UpdateChannel(context.Background(), "cam-invalid-status", "", "", "archived", ""); err == nil {
		t.Fatal("UpdateChannel returned nil error")
	} else {
		var serviceErr *ServiceError
		if !errors.As(err, &serviceErr) {
			t.Fatalf("error = %T, want *ServiceError", err)
		}
		if serviceErr.Code != "INVALID_STATUS" {
			t.Fatalf("ServiceError.Code = %q, want %q", serviceErr.Code, "INVALID_STATUS")
		}
	}

	rec, _ := mockStr.GetChannel(context.Background(), "cam-invalid-status")
	if rec == nil || rec.Status != string(PersistStatusRunning) || rec.Profile != "initial-profile" {
		t.Fatalf("stored record = %+v, want unchanged", rec)
	}
	if len(runtimeMgr.setDisplayModeCalls) != 0 {
		t.Fatalf("SetDisplayMode calls = %v, want none", runtimeMgr.setDisplayModeCalls)
	}
}

// ============================================================
// Tests: StopChannel — 已停止通道幂等
// ============================================================

func TestStopChannel_Idempotent(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Create + start a channel
	_, err := svc.CreateWithProbe(context.Background(), "cam-ido1", "rtsp://test/ido", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	// First stop — should succeed
	err = svc.StopChannel(context.Background(), "cam-ido1")
	if err != nil {
		t.Fatalf("first StopChannel failed: %v", err)
	}

	// Record calls after first stop
	stopRuntimeCount1 := len(runtimeMgr.stopRuntimeCalls)
	patchStatusCount1 := len(mockStr.patchStatusCalls)

	// Second stop — should also succeed (idempotent)
	err = svc.StopChannel(context.Background(), "cam-ido1")
	if err != nil {
		t.Fatalf("second StopChannel should be idempotent, got: %v", err)
	}

	// Channel state should still be stopped
	ch, exists := svc.channelMgr.GetChannel("cam-ido1")
	if !exists {
		t.Fatal("channel should still exist after stop")
	}
	if ch.GetState() != ChannelStateStopped {
		t.Errorf("After second stop, state = %q, want %q", ch.GetState(), ChannelStateStopped)
	}

	// The second stop should have called StopRuntime again
	if len(runtimeMgr.stopRuntimeCalls) <= stopRuntimeCount1 {
		t.Error("StopRuntime should be called again on second stop")
	}

	// The second stop should have called persistStatus again
	if len(mockStr.patchStatusCalls) <= patchStatusCount1 {
		t.Error("persistStatus should be called again on second stop")
	}

	// Verify persisted status is stopped
	foundStopped := false
	for _, call := range mockStr.patchStatusCalls {
		if call.id == "cam-ido1" && call.status == string(PersistStatusStopped) {
			foundStopped = true
		}
	}
	if !foundStopped {
		t.Error("PatchChannelStatus(stopped) should have been called at least once")
	}
}

// ============================================================
// Tests: DeleteChannel — store 返回错误时
// ============================================================

func TestDeleteChannel_StoreError(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Case 1: Channel exists in memory, store cascade fails
	// The store error should be swallowed (channel is still removed from memory)
	_, err := svc.CreateWithProbe(context.Background(), "cam-del-err1", "rtsp://test/del-err", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	mockStr.deleteCascadeErr = errors.New("db connection lost")
	err = svc.DeleteChannel(context.Background(), "cam-del-err1")
	if err != nil {
		t.Fatalf("DeleteChannel should succeed even with store error, got: %v", err)
	}

	// Channel should be removed from memory regardless
	_, exists := svc.channelMgr.GetChannel("cam-del-err1")
	if exists {
		t.Error("channel should be removed from memory despite store error")
	}

	// RemoveRuntime should have been called
	if len(runtimeMgr.removeRuntimeCalls) == 0 || runtimeMgr.removeRuntimeCalls[len(runtimeMgr.removeRuntimeCalls)-1] != "cam-del-err1" {
		t.Errorf("RemoveRuntime not called for cam-del-err1, calls: %v", runtimeMgr.removeRuntimeCalls)
	}

	// Case 2: Channel not in memory, store cascade fails
	// Both memErr and storeErr are non-nil → should return NOT_FOUND
	// (deleteCascadeErr already set from Case 1)

	err = svc.DeleteChannel(context.Background(), "cam-del-err-nonexist")
	if err == nil {
		t.Fatal("expected error when channel not in memory AND store cascade fails")
	}
	var svcErr *ServiceError
	if !errors.As(err, &svcErr) {
		t.Fatalf("expected *ServiceError, got %T", err)
	}
	if svcErr.Code != "NOT_FOUND" {
		t.Errorf("ServiceError.Code = %q, want %q", svcErr.Code, "NOT_FOUND")
	}
}

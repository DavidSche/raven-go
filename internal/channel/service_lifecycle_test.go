package channel

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/types"
)

// ============================================================
// Mock: 可记录调用的 RuntimeManager
// ============================================================

type mockRuntimeManager struct {
	t *testing.T

	ensureRuntimeCalls       []ensureRuntimeCall
	stopRuntimeCalls         []string // channelIDs
	removeRuntimeCalls       []string // channelIDs
	setDisplayModeCalls      []setDisplayModeCall
	injectSpatialAssetsCalls []injectSpatialAssetsCall
	deployScenarioCalls      []string          // scenarioIDs
	getRuntimeStateResults   map[string]string // channelID → state
	deployCh                 chan struct{}     // 每次 DeployScenario 发送信号（显式同步，替代固定 sleep）
	deployScenarioPanic      any
	setROIPolygonCalls       int
	clearROICalls            int
}

type ensureRuntimeCall struct {
	channelID   string
	resolvedCfg *config.ResolvedChannelConfig
}
type setDisplayModeCall struct {
	channelID, mode string
}
type injectSpatialAssetsCall struct {
	channelID string
	assets    []types.SpatialAssetDef
}

func newMockRuntimeManager(t *testing.T) *mockRuntimeManager {
	return &mockRuntimeManager{
		t:                      t,
		getRuntimeStateResults: make(map[string]string),
		deployCh:               make(chan struct{}, 64),
	}
}

func (m *mockRuntimeManager) EnsureRuntime(_ context.Context, channelID string, resolvedCfg *config.ResolvedChannelConfig) error {
	m.ensureRuntimeCalls = append(m.ensureRuntimeCalls, ensureRuntimeCall{channelID: channelID, resolvedCfg: resolvedCfg})
	return nil
}

func (m *mockRuntimeManager) StopRuntime(_ context.Context, channelID string) {
	m.stopRuntimeCalls = append(m.stopRuntimeCalls, channelID)
}

func (m *mockRuntimeManager) RemoveRuntime(channelID string) {
	m.removeRuntimeCalls = append(m.removeRuntimeCalls, channelID)
}

func (m *mockRuntimeManager) SetDisplayMode(channelID, mode string) {
	m.setDisplayModeCalls = append(m.setDisplayModeCalls, setDisplayModeCall{channelID: channelID, mode: mode})
}

func (m *mockRuntimeManager) GetPipelineRuntimeStatus(_ string) map[string]any {
	return nil
}

func (m *mockRuntimeManager) InjectSpatialAssets(channelID string, assets []types.SpatialAssetDef) {
	m.injectSpatialAssetsCalls = append(m.injectSpatialAssetsCalls, injectSpatialAssetsCall{channelID: channelID, assets: assets})
}

func (m *mockRuntimeManager) DeployScenario(_ context.Context, scenarioID string) error {
	if m.deployScenarioPanic != nil {
		panic(m.deployScenarioPanic)
	}
	m.deployScenarioCalls = append(m.deployScenarioCalls, scenarioID)
	select {
	case m.deployCh <- struct{}{}:
	default:
	}
	return nil
}

func (m *mockRuntimeManager) GetRuntimeState(channelID string) string {
	return m.getRuntimeStateResults[channelID]
}

func (m *mockRuntimeManager) GetROIRegions(_ string) []*types.ROI {
	return nil
}

func (m *mockRuntimeManager) GetROILines(_ string) []LineFormatData {
	return nil
}

func (m *mockRuntimeManager) SetROIPolygons(_ string, _ []types.ROIPolygonData) {
	m.setROIPolygonCalls++
}

func (m *mockRuntimeManager) ClearROIPolygons(_ string) {
	m.clearROICalls++
}

func (m *mockRuntimeManager) SetROILines(_ string, _ []types.LineData) {}

// ============================================================
// Mock: store.Store（嵌入 interface，只覆写需测试的方法）
// ============================================================

type mockStore struct {
	store.Store

	t                    *testing.T
	channels             map[string]*store.ChannelRecord
	profiles             map[string]*model.ProfileRecord
	scenarios            []*model.Scenario
	listChannelsErr      error
	getChannelErr        error
	insertChannelErr     error
	updateChannelErr     error
	saveChannelErr       error
	saveChannelCalls     int
	patchStatusCalls     []patchStatusCall
	patchDesiredCalls    []patchDesiredCall
	patchResolutionCalls []patchResolutionCall
	deleteCascadeErr     error
	deleteCascadeCalls   []string
	listScenariosCalled  bool
	listScenariosHook    func()
}

type patchStatusCall struct {
	id     string
	status string
}
type patchDesiredCall struct {
	id      string
	desired string
}
type patchResolutionCall struct {
	id     string
	width  int
	height int
}

func newMockStore(t *testing.T) *mockStore {
	return &mockStore{
		t:         t,
		channels:  make(map[string]*store.ChannelRecord),
		profiles:  make(map[string]*model.ProfileRecord),
		scenarios: []*model.Scenario{},
	}
}

func (s *mockStore) GetChannel(_ context.Context, id string) (*store.ChannelRecord, error) {
	if s.getChannelErr != nil {
		return nil, s.getChannelErr
	}
	rec, ok := s.channels[id]
	if !ok {
		return nil, nil
	}
	return rec, nil
}

func (s *mockStore) ListChannels(_ context.Context) ([]*store.ChannelRecord, error) {
	if s.listChannelsErr != nil {
		return nil, s.listChannelsErr
	}
	result := make([]*store.ChannelRecord, 0, len(s.channels))
	for _, rec := range s.channels {
		result = append(result, rec)
	}
	return result, nil
}

func (s *mockStore) InsertChannel(_ context.Context, ch *store.ChannelRecord) error {
	if s.insertChannelErr != nil {
		return s.insertChannelErr
	}
	if _, exists := s.channels[ch.ID]; exists {
		return errors.New("duplicate channel")
	}
	s.channels[ch.ID] = ch
	return nil
}

func (s *mockStore) UpdateChannel(_ context.Context, ch *store.ChannelRecord) error {
	if s.updateChannelErr != nil {
		return s.updateChannelErr
	}
	s.channels[ch.ID] = ch
	return nil
}

func (s *mockStore) SaveChannel(_ context.Context, ch *store.ChannelRecord) error {
	s.saveChannelCalls++
	if s.saveChannelErr != nil {
		return s.saveChannelErr
	}
	s.channels[ch.ID] = ch
	return nil
}

func (s *mockStore) PatchChannelStatus(_ context.Context, id, status string) error {
	s.patchStatusCalls = append(s.patchStatusCalls, patchStatusCall{id: id, status: status})
	return nil
}

func (s *mockStore) PatchChannelDesiredStatus(_ context.Context, id, desired string) error {
	s.patchDesiredCalls = append(s.patchDesiredCalls, patchDesiredCall{id: id, desired: desired})
	return nil
}

func (s *mockStore) PatchChannelResolution(_ context.Context, id string, width, height int) error {
	s.patchResolutionCalls = append(s.patchResolutionCalls, patchResolutionCall{id: id, width: width, height: height})
	return nil
}

func (s *mockStore) DeleteChannelCascade(_ context.Context, id string) error {
	s.deleteCascadeCalls = append(s.deleteCascadeCalls, id)
	if s.deleteCascadeErr != nil {
		return s.deleteCascadeErr
	}
	return nil
}

func (s *mockStore) GetProfile(_ context.Context, name string) (*model.ProfileRecord, error) {
	rec, ok := s.profiles[name]
	if !ok {
		return nil, nil
	}
	return rec, nil
}

func (s *mockStore) ListScenarios(_ context.Context) ([]*model.Scenario, error) {
	s.listScenariosCalled = true
	if s.listScenariosHook != nil {
		s.listScenariosHook()
	}
	return s.scenarios, nil
}

// ============================================================
// 测试辅助
// ============================================================

func testConfig() *config.Config {
	return &config.Config{
		Channel: config.ChannelConfig{
			TargetFPS:             25,
			FrameQueueSize:        10,
			ReadWidth:             640,
			ReadHeight:            480,
			RTSPTransport:         "tcp",
			ProbeSize:             1024,
			AnalyzeDuration:       1000000,
			MaxDelay:              500000,
			MaxRetries:            3,
			ReconnectBaseDelay:    2000,
			ReconnectMaxDelay:     60000,
			ReconnectSlowProbe:    10,
			ReconnectSlowInterval: 300000,
			ReadFrameTimeout:      5000,
			DecoderStartRetries:   3,
			DecoderStartDelay:     500,
			ValidateTimeout:       5000,
			HealthCheckInterval:   5000,
			HealthDegradedSec:     10,
			HealthDisconnectedSec: 60,
		},
		Outputs: config.OutputsConfig{
			WebRTC: config.WebRTCOutputConfig{
				DisplayMaxDelay:      200,
				DisplayOverlayMaxAge: 5000,
			},
		},
	}
}

// testFrame 返回一个简单的测试用图像（1x1 红色像素）。
func testFrame() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	return img
}

// makeSvc 构造一个 *Service 并返回其依赖 mock 的引用，方便断言。
func makeSvc(t *testing.T) (*Service, *mockRuntimeManager, *mockStore) {
	t.Helper()

	cfg := testConfig()
	channelCfg := &ChannelConfig{
		FrameQueueSize: 10,
	}
	chMgr := NewManager(channelCfg)
	runtimeMgr := newMockRuntimeManager(t)
	mockStr := newMockStore(t)

	svc := NewService(chMgr, runtimeMgr, mockStr, nil, cfg)

	// 覆盖探测函数：默认返回一个在线结果
	origProbe := probeStreamFn
	probeStreamFn = func(_ string, _ time.Duration, _ string, _, _, _ int) *ProbeResult {
		return &ProbeResult{
			Online:    true,
			Width:     640,
			Height:    480,
			Frame:     testFrame(),
			LatencyMs: 100,
		}
	}
	t.Cleanup(func() { probeStreamFn = origProbe })

	return svc, runtimeMgr, mockStr
}

// ============================================================
// Tests: NewService
// ============================================================

func TestNewService(t *testing.T) {
	cfg := testConfig()
	chMgr := NewManager(&ChannelConfig{FrameQueueSize: 10})
	runtimeMgr := newMockRuntimeManager(t)
	mockStr := newMockStore(t)

	svc := NewService(chMgr, runtimeMgr, mockStr, nil, cfg)

	if svc == nil {
		t.Fatal("NewService returned nil")
	}
	if svc.channelMgr != chMgr {
		t.Error("channelMgr not set")
	}
	if svc.runtimeMgr != runtimeMgr {
		t.Error("runtimeMgr not set")
	}
	if svc.store != mockStr {
		t.Error("store not set")
	}
	if svc.config != cfg {
		t.Error("config not set")
	}
	if svc.flowGraphs == nil {
		t.Error("flowGraphs map not initialized")
	}
}

// ============================================================
// Tests: CreateWithProbe
// ============================================================

func TestCreateWithProbe_Success(t *testing.T) {
	svc, runtimeMgr, _ := makeSvc(t)

	result, err := svc.CreateWithProbe(context.Background(), "cam-1", "rtsp://test/stream", "default", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}
	if result == nil {
		t.Fatal("CreateWithProbe returned nil result")
	}
	if result.Channel == nil {
		t.Fatal("CreateWithProbe returned nil Channel")
	}
	if result.Channel.ID != "cam-1" {
		t.Errorf("Channel.ID = %q, want %q", result.Channel.ID, "cam-1")
	}
	if result.Channel.Source != "rtsp://test/stream" {
		t.Errorf("Channel.Source = %q, want %q", result.Channel.Source, "rtsp://test/stream")
	}
	if result.Channel.GetState() != ChannelStateRunning {
		t.Errorf("Channel state = %q, want %q", result.Channel.GetState(), ChannelStateRunning)
	}

	// RuntimeManager.EnsureRuntime should have been called
	if len(runtimeMgr.ensureRuntimeCalls) != 1 {
		t.Fatalf("EnsureRuntime called %d times, want 1", len(runtimeMgr.ensureRuntimeCalls))
	}
	if runtimeMgr.ensureRuntimeCalls[0].channelID != "cam-1" {
		t.Errorf("EnsureRuntime channelID = %q, want %q", runtimeMgr.ensureRuntimeCalls[0].channelID, "cam-1")
	}

	// Second creation with same ID should fail with CONFLICT
	_, err = svc.CreateWithProbe(context.Background(), "cam-1", "rtsp://test/stream2", "", nil)
	if err == nil {
		t.Fatal("expected CONFLICT error for duplicate channel")
	}
	var svcErr *ServiceError
	if !errors.As(err, &svcErr) {
		t.Fatalf("expected *ServiceError, got %T", err)
	}
	if svcErr.Code != "CONFLICT" {
		t.Errorf("ServiceError.Code = %q, want %q", svcErr.Code, "CONFLICT")
	}
}

func TestCreateWithProbe_StreamOffline(t *testing.T) {
	svc, _, _ := makeSvc(t)

	// Override probeStreamFn to return offline
	origProbe := probeStreamFn
	probeStreamFn = func(_ string, _ time.Duration, _ string, _, _, _ int) *ProbeResult {
		return &ProbeResult{Online: false, Error: "connection refused"}
	}
	defer func() { probeStreamFn = origProbe }()

	_, err := svc.CreateWithProbe(context.Background(), "cam-offline", "rtsp://offline", "", nil)
	if err == nil {
		t.Fatal("expected error for offline stream")
	}
	var svcErr *ServiceError
	if !errors.As(err, &svcErr) {
		t.Fatalf("expected *ServiceError, got %T", err)
	}
	if svcErr.Code != "STREAM_OFFLINE" {
		t.Errorf("ServiceError.Code = %q, want %q", svcErr.Code, "STREAM_OFFLINE")
	}
}

func TestCreateWithProbe_InsertErrorRecoversThroughUpdate(t *testing.T) {
	svc, runtimeMgr, mockStore := makeSvc(t)
	mockStore.insertChannelErr = errors.New("insert connection reset")

	result, err := svc.CreateWithProbe(context.Background(), "cam-persist-fallback", "rtsp://test/persist", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe fallback failed: %v", err)
	}
	if result == nil || result.Channel == nil {
		t.Fatalf("result = %+v, want started channel", result)
	}

	rec, err := mockStore.GetChannel(context.Background(), "cam-persist-fallback")
	if err != nil {
		t.Fatalf("GetChannel: %v", err)
	}
	if rec == nil || rec.Source != "rtsp://test/persist" {
		t.Fatalf("stored record = %+v, want fallback-persisted channel", rec)
	}
	if len(runtimeMgr.ensureRuntimeCalls) != 1 {
		t.Fatalf("EnsureRuntime calls = %d, want 1", len(runtimeMgr.ensureRuntimeCalls))
	}
}

func TestCreateWithProbe_PersistFailureFailsAndCleansUp(t *testing.T) {
	svc, runtimeMgr, mockStore := makeSvc(t)
	mockStore.insertChannelErr = errors.New("insert connection lost")
	mockStore.updateChannelErr = errors.New("update connection lost")

	result, err := svc.CreateWithProbe(context.Background(), "cam-persist-failed", "rtsp://test/persist", "", nil)
	if err == nil {
		t.Fatal("CreateWithProbe returned nil error after persistence failure")
	}
	if result != nil {
		t.Fatalf("result = %+v, want nil", result)
	}

	var serviceErr *ServiceError
	if !errors.As(err, &serviceErr) {
		t.Fatalf("error = %T, want *ServiceError", err)
	}
	if serviceErr.Code != "PERSIST_FAILED" {
		t.Fatalf("ServiceError.Code = %q, want %q", serviceErr.Code, "PERSIST_FAILED")
	}

	if _, exists := svc.channelMgr.GetChannel("cam-persist-failed"); exists {
		t.Error("channel remained in memory after persistence failure")
	}
	if len(runtimeMgr.removeRuntimeCalls) != 1 || runtimeMgr.removeRuntimeCalls[0] != "cam-persist-failed" {
		t.Fatalf("RemoveRuntime calls = %v, want [cam-persist-failed]", runtimeMgr.removeRuntimeCalls)
	}
	if _, err := mockStore.GetChannel(context.Background(), "cam-persist-failed"); err != nil {
		t.Fatalf("GetChannel after cleanup: %v", err)
	}
}

// ============================================================
// Tests: StartChannel
// ============================================================

func TestStartChannel_FromMemory(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// First create channel in memory
	ch, err := svc.channelMgr.CreateChannel("cam-start1", "rtsp://test/start")
	if err != nil {
		t.Fatalf("CreateChannel failed: %v", err)
	}

	// Simulate a runtime that was previously running but is now stopped
	runtimeMgr.getRuntimeStateResults["cam-start1"] = "stopped"

	// Now start it through Service
	err = svc.StartChannel(context.Background(), "cam-start1")
	if err != nil {
		t.Fatalf("StartChannel failed: %v", err)
	}

	if ch.GetState() != ChannelStateRunning {
		t.Errorf("Channel state = %q, want %q", ch.GetState(), ChannelStateRunning)
	}

	// Should have patched status in store
	foundPatch := false
	for _, call := range mockStr.patchStatusCalls {
		if call.id == "cam-start1" && call.status == string(PersistStatusRunning) {
			foundPatch = true
			break
		}
	}
	if !foundPatch {
		t.Error("PatchChannelStatus(running) not called for channel")
	}

	// Runtime should have been started via EnsureRuntime
	if len(runtimeMgr.ensureRuntimeCalls) != 1 {
		t.Fatalf("EnsureRuntime called %d times, want 1", len(runtimeMgr.ensureRuntimeCalls))
	}
	lastCall := runtimeMgr.ensureRuntimeCalls[len(runtimeMgr.ensureRuntimeCalls)-1]
	if lastCall.channelID != "cam-start1" {
		t.Errorf("last EnsureRuntime channelID = %q, want %q", lastCall.channelID, "cam-start1")
	}
}

func TestStartChannel_FromStore(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Pre-populate store with channel record
	mockStr.channels["cam-store1"] = &store.ChannelRecord{
		ID:     "cam-store1",
		Source: "rtsp://test/store",
		Status: string(PersistStatusRunning),
	}

	err := svc.StartChannel(context.Background(), "cam-store1")
	if err != nil {
		t.Fatalf("StartChannel from store failed: %v", err)
	}

	// Channel should now be in memory
	ch, exists := svc.channelMgr.GetChannel("cam-store1")
	if !exists {
		t.Fatal("channel not created in manager")
	}
	if ch.GetState() != ChannelStateRunning {
		t.Errorf("Channel state = %q, want %q", ch.GetState(), ChannelStateRunning)
	}

	if len(runtimeMgr.ensureRuntimeCalls) == 0 {
		t.Error("EnsureRuntime should be called when restoring from store")
	}
}

func TestStartChannel_NotFound(t *testing.T) {
	svc, _, _ := makeSvc(t)

	err := svc.StartChannel(context.Background(), "nonexistent")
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
// Tests: StopChannel
// ============================================================

func TestStopChannel(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)

	// Create + start a channel first
	result, err := svc.CreateWithProbe(context.Background(), "cam-stop1", "rtsp://test/stop", "", nil)
	if err != nil {
		t.Fatalf("CreateWithProbe failed: %v", err)
	}

	// Now stop it
	err = svc.StopChannel(context.Background(), "cam-stop1")
	if err != nil {
		t.Fatalf("StopChannel failed: %v", err)
	}

	if result.Channel.GetState() != ChannelStateStopped {
		t.Errorf("After Stop, state = %q, want %q", result.Channel.GetState(), ChannelStateStopped)
	}

	// RuntimeManager.StopRuntime should be called
	if len(runtimeMgr.stopRuntimeCalls) != 1 || runtimeMgr.stopRuntimeCalls[0] != "cam-stop1" {
		t.Errorf("StopRuntime not called for cam-stop1, calls: %v", runtimeMgr.stopRuntimeCalls)
	}

	// Store status should be updated
	foundStop := false
	for _, call := range mockStr.patchStatusCalls {
		if call.id == "cam-stop1" && call.status == string(PersistStatusStopped) {
			foundStop = true
			break
		}
	}
	if !foundStop {
		t.Error("PatchChannelStatus(stopped) not called")
	}
}

func TestStopChannel_NotFound(t *testing.T) {
	svc, _, _ := makeSvc(t)

	err := svc.StopChannel(context.Background(), "nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent channel")
	}
	var svcErr *ServiceError
	if !errors.As(err, &svcErr) {
		t.Fatalf("expected *ServiceError, got %T", err)
	}
	if svcErr.Code != "STOP_FAILED" {
		t.Errorf("ServiceError.Code = %q, want %q", svcErr.Code, "STOP_FAILED")
	}
}

// ============================================================
// Tests: DeleteChannel
// ============================================================

// TestDeleteChannel_CleansFlowGraph 验证 DeleteChannel 清理 flowGraphs，
// 防止 flowGraphs 随动态 channelID 无界增长。
func TestDeleteChannel_CleansFlowGraph(t *testing.T) {
	svc, _, _ := makeSvc(t)

	svc.SetFlowGraph("cam-del-fg", json.RawMessage(`{"nodes":["a"]}`))
	if svc.GetFlowGraph("cam-del-fg") == nil {
		t.Fatal("flow graph should exist before delete")
	}

	// 删除不存在的通道也应清理 flowGraphs（幂等）
	if err := svc.DeleteChannel(context.Background(), "cam-del-fg"); err != nil {
		t.Fatalf("DeleteChannel failed: %v", err)
	}

	if svc.GetFlowGraph("cam-del-fg") != nil {
		t.Error("flow graph should be removed after DeleteChannel")
	}

	// 其他通道不受影响
	svc.SetFlowGraph("cam-keep", json.RawMessage(`{"nodes":["b"]}`))
	if svc.GetFlowGraph("cam-keep") == nil {
		t.Error("other channel flow graph should still exist")
	}
}

// TestCleanupChannelResources_CleansFlowGraph 验证回滚路径 cleanupChannelResources
// （CreateWithProbe / startChannelFromRecord 失败时的资源回收）同样清理 flowGraphs。

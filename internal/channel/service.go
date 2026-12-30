// Package channel 提供视频通道的生命周期管理、RTSP 探测、持久化同步等业务逻辑。
// Service 层封装了通道从"创建→探测→启动→runtime→持久化→ROI恢复→DSL规则应用"
// 的完整编排流程，Handler 层仅做 HTTP 参数校验和响应序列化。
//
// 为避免包引用循环（channel ↔ scenario），Service 通过 RuntimeManager / RuntimeHandle
// 接口与 scenario 包协作，不在 import 中直接引用 scenario 或 pipeline。
package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/pkg/events"
	"github.com/DavidSche/raven-go/pkg/logger"
	"github.com/DavidSche/raven-go/pkg/types"

	"go.uber.org/zap"
)

// probeStreamFn 可替换的探测函数指针，测试时替换为 mock 以模拟 RTSP 探测结果。
var probeStreamFn = ProbeStream

// ============================================================
// 接口抽象：避免 channel ↔ scenario 包引用循环
// scenario.Manager 实现此接口，channel.Service 通过接口而非具体类型调用。
//
// 注意：不返回 RuntimeHandle 类型，因为 scenario.Manager 的方法返回
// 具体类型 *scenario.ChannelRuntime，Go 接口匹配要求精确签名匹配。
// 改为以操作粒度的接口方法避免类型匹配问题。
// ============================================================

// RuntimeManager 抽象 scenario.Manager 中 Service 需要的方法。
type RuntimeManager interface {
	// EnsureRuntime 确保通道 scenario runtime 存在并启动。
	// 参数 resolvedCfg 为 nil 时仅保证 runtime 创建但不更新配置。
	EnsureRuntime(ctx context.Context, channelID string, resolvedCfg *config.ResolvedChannelConfig) error

	// StopRuntime 停止通道 runtime。
	StopRuntime(ctx context.Context, channelID string)

	// RemoveRuntime 删除通道 runtime。
	RemoveRuntime(channelID string)

	// SetDisplayMode 设置通道显示模式。
	SetDisplayMode(channelID, mode string)

	// GetPipelineRuntimeStatus 获取通道运行时状态。
	GetPipelineRuntimeStatus(channelID string) map[string]any

	// InjectSpatialAssets 注入空间资产（ROI 数据）到指定的 channel runtime。
	InjectSpatialAssets(channelID string, assets []types.SpatialAssetDef)

	// DeployScenario 部署场景。
	DeployScenario(ctx context.Context, scenarioID string) error

	// GetRuntimeState 获取通道 runtime 状态字符串。
	GetRuntimeState(channelID string) string

	// GetROIRegions 获取通道的所有 ROI 区域。
	GetROIRegions(channelID string) []*types.ROI

	// GetROILines 获取通道的所有标线（以 LineFormatData 表示，避免依赖 pipeline/spatial）。
	GetROILines(channelID string) []LineFormatData

	// SetROIPolygons 批量设置通道 ROI 多边形。
	SetROIPolygons(channelID string, polygons []types.ROIPolygonData)

	// ClearROIPolygons 清除通道所有 ROI 区域和标线。
	ClearROIPolygons(channelID string)

	// SetROILines 批量设置通道标线。
	SetROILines(channelID string, lines []types.LineData)
}

// ServiceError 封装通道业务层的错误类型，Handler 层可根据类型判断 HTTP 状态码。
type ServiceError struct {
	Code    string // STREAM_OFFLINE / CONFLICT / START_FAILED / STOP_FAILED / RECONNECT_FAILED / NOT_FOUND / SOURCE_NOT_CONFIGURED
	Message string
	Err     error
}

func (e *ServiceError) Error() string { return e.Message }
func (e *ServiceError) Unwrap() error { return e.Err }

// CreateResult 封装通道创建/启动的结果。
type CreateResult struct {
	Channel     *Channel
	ResolvedCfg config.ResolvedChannelConfig
}

// Service 是通道业务服务层，处理通道的完整生命周期管理。
// 不直接依赖 scenario 包，通过 RuntimeManager 接口协作。
type Service struct {
	channelMgr            *Manager
	runtimeMgr            RuntimeManager
	store                 store.Store
	eventBus              events.EventBus
	config                *config.Config
	log                   *zap.SugaredLogger
	flowGraphs            map[string]json.RawMessage
	flowMu                sync.RWMutex
	restoreScenariosDelay time.Duration
}

// NewService 创建通道业务服务。
func NewService(
	channelMgr *Manager,
	runtimeMgr RuntimeManager,
	store store.Store,
	eventBus events.EventBus,
	cfg *config.Config,
) *Service {
	return &Service{
		channelMgr: channelMgr,
		runtimeMgr: runtimeMgr,
		store:      store,
		eventBus:   eventBus,
		config:     cfg,
		log: logger.With(
			zap.String("component", "channel_service"),
		),
		flowGraphs:            make(map[string]json.RawMessage),
		restoreScenariosDelay: 1 * time.Second,
	}
}

// ============================================================
// 核心业务方法
// ============================================================

// CreateWithProbe 完整的通道创建流程：
//  1. RTSP 探测 → 2. 保存快照 → 3. 内存创建 → 4. 配置解析
//  5. 通道启动 → 6. Runtime 启动 → 7. 持久化 → 8. ROI 注入
func (s *Service) CreateWithProbe(ctx context.Context, id, source, profile string, pipeline *config.PipelineConfig) (*CreateResult, error) {
	createStartedAt := time.Now()

	// 第1步：RTSP 探测
	probeResult := probeStreamFn(
		source, 10*time.Second,
		s.config.Channel.RTSPTransport, s.config.Channel.ProbeSize,
		s.config.Channel.AnalyzeDuration, s.config.Channel.MaxDelay,
	)
	if !probeResult.Online {
		return nil, &ServiceError{
			Code:    "STREAM_OFFLINE",
			Message: fmt.Sprintf("通道离线或无法拉流: %s", probeResult.Error),
		}
	}

	// 第2步：保存快照
	if probeResult.Frame != nil {
		if err := saveChannelSnapshot(id, probeResult.Frame); err != nil {
			s.log.Warnw("failed to save channel snapshot", "channelID", id, "error", err)
		}
	}

	// 第3步：内存创建
	ch, err := s.channelMgr.CreateChannel(id, source)
	if err != nil {
		return nil, &ServiceError{Code: "CONFLICT", Message: err.Error(), Err: err}
	}

	// 第4步：配置解析
	resolvedConfig := s.resolveChannelConfig(ctx, profile, pipeline)

	// 第5+6步：启动通道 + runtime（失败回滚）
	if err := s.startChannelAndRuntime(ctx, ch, resolvedConfig); err != nil {
		s.cleanupChannelResources(id)
		return nil, &ServiceError{Code: "START_FAILED", Message: err.Error(), Err: err}
	}

	// 第7步：持久化
	rec := &store.ChannelRecord{
		ID: id, Source: source, Profile: profile,
		Status: string(PersistStatusRunning), DesiredStatus: string(DesiredRunning),
		Width: probeResult.Width, Height: probeResult.Height, SnapshotAt: time.Now(),
	}
	if err := s.store.InsertChannel(ctx, rec); err != nil {
		if updateErr := s.store.UpdateChannel(ctx, rec); updateErr != nil {
			s.cleanupChannelResources(rec.ID)
			return nil, &ServiceError{
				Code:    "PERSIST_FAILED",
				Message: fmt.Sprintf("recover channel insert: %v", updateErr),
				Err:     updateErr,
			}
		}
	}

	// 第8步：ROI 注入（非关键路径）
	s.loadROIForChannel(ctx, id)

	s.log.Infow("channel created and started successfully",
		"channelID", id, "elapsed", time.Since(createStartedAt).String())
	return &CreateResult{Channel: ch, ResolvedCfg: resolvedConfig}, nil
}

// StartFromStore 从持久化记录恢复通道。
func (s *Service) StartFromStore(ctx context.Context, id string) (*CreateResult, error) {
	rec, err := s.store.GetChannel(ctx, id)
	if err != nil || rec == nil {
		return nil, &ServiceError{Code: "NOT_FOUND", Message: "通道不存在或已被删除"}
	}
	if rec.Source == "" {
		return nil, &ServiceError{
			Code:    "SOURCE_NOT_CONFIGURED",
			Message: fmt.Sprintf("通道 [%s] 未配置视频源", id),
		}
	}
	return s.startChannelFromRecord(ctx, rec)
}

// StartChannel 启动通道，不在内存中则从 store 恢复。
func (s *Service) StartChannel(ctx context.Context, id string) error {
	if _, exists := s.channelMgr.GetChannel(id); exists {
		if err := s.channelMgr.StartChannel(id); err != nil {
			return &ServiceError{Code: "START_FAILED", Message: err.Error(), Err: err}
		}
		s.startChannelRuntime(ctx, id)
		s.persistStatus(ctx, id, PersistStatusRunning, DesiredRunning)
		return nil
	}
	_, err := s.StartFromStore(ctx, id)
	return err
}

// StopChannel 停止通道。
func (s *Service) StopChannel(ctx context.Context, id string) error {
	if s.runtimeMgr != nil {
		s.runtimeMgr.StopRuntime(ctx, id)
	}
	if err := s.channelMgr.StopChannel(id); err != nil {
		return &ServiceError{Code: "STOP_FAILED", Message: err.Error(), Err: err}
	}
	s.persistStatus(ctx, id, PersistStatusStopped, DesiredStopped)
	return nil
}

// ReconnectChannel 重连通道。
func (s *Service) ReconnectChannel(ctx context.Context, id string) error {
	if _, exists := s.channelMgr.GetChannel(id); exists {
		if err := s.channelMgr.ReconnectChannel(id); err != nil {
			return &ServiceError{Code: "RECONNECT_FAILED", Message: err.Error(), Err: err}
		}
		s.startChannelRuntime(ctx, id)
		s.persistStatus(ctx, id, PersistStatusRunning, DesiredRunning)
		return nil
	}
	_, err := s.StartFromStore(ctx, id)
	return err
}

// DeleteChannel 删除通道。
func (s *Service) DeleteChannel(ctx context.Context, id string) error {
	if s.runtimeMgr != nil {
		s.runtimeMgr.RemoveRuntime(id)
	}
	// 清理该通道的流程图缓存，防止 flowGraphs 随动态 channelID 无界增长
	s.flowMu.Lock()
	delete(s.flowGraphs, id)
	s.flowMu.Unlock()
	memErr := s.channelMgr.DeleteChannel(id)
	if s.store != nil {
		if storeErr := s.store.DeleteChannelCascade(ctx, id); storeErr != nil && memErr != nil {
			return &ServiceError{Code: "NOT_FOUND", Message: fmt.Sprintf("channel %s not found", id), Err: memErr}
		}
	} else if memErr != nil {
		return &ServiceError{Code: "NOT_FOUND", Message: fmt.Sprintf("channel %s not found", id), Err: memErr}
	}
	return nil
}

// CheckChannelStatus 探测通道连通性。
func (s *Service) CheckChannelStatus(ctx context.Context, id string) (*ProbeResult, error) {
	source, err := s.resolveChannelSource(ctx, id)
	if err != nil {
		return nil, err
	}
	probeResult := probeStreamFn(
		source, 10*time.Second,
		s.config.Channel.RTSPTransport, s.config.Channel.ProbeSize,
		s.config.Channel.AnalyzeDuration, s.config.Channel.MaxDelay,
	)
	if s.store != nil {
		_ = s.store.PatchChannelResolution(ctx, id, probeResult.Width, probeResult.Height)
	}
	if probeResult.Online && probeResult.Frame != nil {
		_ = saveChannelSnapshot(id, probeResult.Frame)
	}
	return probeResult, nil
}

// UpdateChannel 更新通道信息。
func (s *Service) UpdateChannel(ctx context.Context, id, source, profile, status, display string) error {
	if display != "" && !slices.Contains([]string{"always", "on_demand", "hidden"}, display) {
		return &ServiceError{
			Code:    "INVALID_DISPLAY",
			Message: "display must be one of: always, on_demand, hidden",
		}
	}
	if status != "" && !slices.Contains([]PersistStatus{PersistStatusRunning, PersistStatusStopped, PersistStatusFailed}, PersistStatus(status)) {
		return &ServiceError{
			Code:    "INVALID_STATUS",
			Message: "status must be one of: running, stopped, failed",
		}
	}

	_, exists := s.channelMgr.GetChannel(id)
	if s.store != nil {
		existing, err := s.store.GetChannel(ctx, id)
		if err != nil {
			return &ServiceError{Code: "UPDATE_FAILED", Message: fmt.Sprintf("get channel %s: %v", id, err), Err: err}
		}
		if existing == nil && !exists {
			return &ServiceError{
				Code:    "NOT_FOUND",
				Message: fmt.Sprintf("channel %s not found", id),
			}
		}
		if existing != nil {
			if source != "" {
				existing.Source = source
			}
			if profile != "" {
				existing.Profile = profile
			}
			if status != "" {
				existing.Status = status
			}
			if err := s.store.UpdateChannel(ctx, existing); err != nil {
				s.log.Warnw("failed to update channel in store", "channelID", id, "error", err)
				return &ServiceError{Code: "UPDATE_FAILED", Message: fmt.Sprintf("update channel in store: %v", err), Err: err}
			}
		}
	}

	if ch, exists := s.channelMgr.GetChannel(id); exists {
		if display != "" {
			s.runtimeMgr.SetDisplayMode(id, display)
		}
		if source != "" && ch.Source != source {
			s.channelMgr.UpdateChannelSource(id, source)
		}
	} else if s.store == nil {
		return &ServiceError{
			Code:    "NOT_FOUND",
			Message: fmt.Sprintf("channel %s not found", id),
		}
	}
	return nil
}

// ============================================================
// 通道恢复
// ============================================================

// RestoreChannels 从 store 恢复所有 desired_status=running 的通道。
func (s *Service) RestoreChannels(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Errorw("panic recovered during channel restore", "error", r)
		}
	}()
	if s.store == nil {
		return
	}
	records, err := s.store.ListChannels(ctx)
	if err != nil {
		s.log.Warnw("failed to list channels for restore", "error", err)
		return
	}
	for _, rec := range records {
		if rec.Status == string(PersistStatusFailed) || rec.Source == "" {
			continue
		}
		desired := rec.DesiredStatus
		if desired == "" {
			desired = string(DesiredRunning)
		}
		if desired != string(DesiredRunning) {
			continue
		}
		if _, err := s.startChannelFromRecord(ctx, rec); err != nil {
			s.log.Warnw("failed to restore channel", "channelID", rec.ID, "error", err)
			_ = s.store.PatchChannelStatus(ctx, rec.ID, string(PersistStatusFailed))
		}
	}
	if s.runtimeMgr == nil || s.store == nil {
		return
	}
	timer := time.NewTimer(s.restoreScenariosDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
		s.restoreActiveScenarios(ctx)
	}
}

// ListROI 获取通道的 ROI 数据（优先从 runtime 获取，降级到持久化存储）。
// 封装了 pipeline ROI 与 store ROI 两条获取路径，Handler 无需关注实现细节。
func (s *Service) ListROI(ctx context.Context, channelID string) ([]map[string]any, error) {
	if s.runtimeMgr != nil {
		regions := s.runtimeMgr.GetROIRegions(channelID)
		if regions != nil {
			lines := s.runtimeMgr.GetROILines(channelID)
			return FormatPipelineROIData(regions, lines), nil
		}
	}
	// Fallback to store
	if s.store != nil {
		return ListChannelROIFromStore(ctx, s.store, channelID)
	}
	return nil, ErrChannelNotFound
}

// ListLines 获取通道的所有标线。
func (s *Service) ListLines(ctx context.Context, channelID string) ([]LineFormatData, error) {
	if s.runtimeMgr != nil {
		lines := s.runtimeMgr.GetROILines(channelID)
		if lines != nil {
			return lines, nil
		}
	}
	return nil, ErrChannelNotFound
}

// SetROIPolygons 批量设置通道 ROI 多边形并持久化到 store。
func (s *Service) SetROIPolygons(ctx context.Context, channelID string, polygons []types.ROIPolygonData) error {
	if s.store != nil {
		roiJSON, err := json.Marshal(polygons)
		if err != nil {
			return fmt.Errorf("marshal roi polygons: %w", err)
		}
		ch, err := s.store.GetChannel(ctx, channelID)
		if err != nil {
			return fmt.Errorf("get channel for roi persist: %w", err)
		}
		if ch != nil {
			ch.ROI = roiJSON
			if saveErr := s.store.SaveChannel(ctx, ch); saveErr != nil {
				return fmt.Errorf("save channel after ROI update: %w", saveErr)
			}
		}
	}
	if s.runtimeMgr != nil {
		s.runtimeMgr.SetROIPolygons(channelID, polygons)
	}
	return nil
}

// ClearROI 清除通道所有 ROI 区域和标线。
func (s *Service) ClearROI(ctx context.Context, channelID string) error {
	if s.store != nil {
		ch, err := s.store.GetChannel(ctx, channelID)
		if err != nil {
			return fmt.Errorf("get channel for roi clear: %w", err)
		}
		if ch != nil {
			ch.ROI = nil
			if saveErr := s.store.SaveChannel(ctx, ch); saveErr != nil {
				return fmt.Errorf("save channel after ROI clear: %w", saveErr)
			}
		}
	}
	if s.runtimeMgr != nil {
		s.runtimeMgr.ClearROIPolygons(channelID)
	}
	return nil
}

// SetLines 批量设置通道标线（仅内存态，暂不持久化到 store）。
func (s *Service) SetLines(ctx context.Context, channelID string, lines []types.LineData) error {
	if s.runtimeMgr != nil {
		s.runtimeMgr.SetROILines(channelID, lines)
		return nil
	}
	return ErrChannelNotFound
}

// SetFlowGraph 设置流程图数据。
func (s *Service) SetFlowGraph(channelID string, graph json.RawMessage) {
	s.flowMu.Lock()
	s.flowGraphs[channelID] = graph
	s.flowMu.Unlock()
}

// GetFlowGraph 获取流程图数据。
func (s *Service) GetFlowGraph(channelID string) json.RawMessage {
	s.flowMu.RLock()
	defer s.flowMu.RUnlock()
	return s.flowGraphs[channelID]
}

// ============================================================
// 内部辅助方法
// ============================================================

func (s *Service) startChannelFromRecord(ctx context.Context, rec *store.ChannelRecord) (*CreateResult, error) {
	ch, err := s.channelMgr.CreateChannel(rec.ID, rec.Source)
	if err != nil {
		return nil, &ServiceError{Code: "CONFLICT", Message: err.Error(), Err: err}
	}
	resolvedConfig := s.resolveChannelConfig(ctx, rec.Profile, nil)

	if s.runtimeMgr != nil {
		if err := s.runtimeMgr.EnsureRuntime(ctx, rec.ID, &resolvedConfig); err != nil {
			s.log.Warnw("failed to ensure runtime", "channelID", rec.ID, "error", err)
		}
	}
	if err := ch.Start(); err != nil {
		s.cleanupChannelResources(rec.ID)
		return nil, &ServiceError{Code: "START_FAILED", Message: fmt.Sprintf("start channel: %v", err), Err: err}
	}
	if s.store != nil {
		_ = s.store.PatchChannelStatus(ctx, rec.ID, string(PersistStatusRunning))
	}
	// ROI 注入
	s.loadROIForChannel(ctx, rec.ID)
	return &CreateResult{Channel: ch, ResolvedCfg: resolvedConfig}, nil
}

func (s *Service) startChannelAndRuntime(ctx context.Context, ch *Channel, resolvedCfg config.ResolvedChannelConfig) error {
	if err := ch.Start(); err != nil {
		return fmt.Errorf("start channel: %w", err)
	}
	if s.runtimeMgr != nil {
		if err := s.runtimeMgr.EnsureRuntime(ctx, ch.ID, &resolvedCfg); err != nil {
			return fmt.Errorf("ensure runtime: %w", err)
		}
	}
	return nil
}

func (s *Service) startChannelRuntime(ctx context.Context, id string) {
	if s.runtimeMgr != nil {
		state := s.runtimeMgr.GetRuntimeState(id)
		if state != "running" && state != "" {
			if err := s.runtimeMgr.EnsureRuntime(ctx, id, nil); err != nil {
				s.log.Warnw("failed to start channel runtime", "channelID", id, "error", err)
			}
		}
	}
}

func (s *Service) resolveChannelConfig(ctx context.Context, profileName string, customPipeline *config.PipelineConfig) config.ResolvedChannelConfig {
	var profile *config.ChannelProfile
	if profileName != "" && s.store != nil {
		if rec, err := s.store.GetProfile(ctx, profileName); err == nil && rec != nil {
			cp := config.ChannelProfile{
				Description: rec.Description, ModelKey: rec.ModelKey,
				TargetFPS: rec.TargetFPS, DSLRules: rec.DSLRules, Graph: rec.Graph,
			}
			if rec.Pipeline != nil {
				cp.Pipeline = &config.PipelineConfig{Stages: make([]config.StageConfig, len(rec.Pipeline.Stages))}
				for i, st := range rec.Pipeline.Stages {
					cp.Pipeline.Stages[i] = config.StageConfig{
						Name: st.Name, Enabled: st.Enabled, Params: st.Params,
						ChannelRef: st.ChannelRef, ModelKey: st.ModelKey,
					}
				}
			}
			profile = &cp
		}
	}
	resolved := config.ResolveChannelProfile(&s.config.Channel, &s.config.Outputs, s.config.Pipeline, profile)
	if customPipeline != nil && len(customPipeline.Stages) > 0 {
		resolved.Pipeline = customPipeline
	}
	return resolved
}

func (s *Service) resolveChannelSource(ctx context.Context, id string) (string, error) {
	if ch, exists := s.channelMgr.GetChannel(id); exists {
		return ch.Source, nil
	}
	if s.store != nil {
		if rec, err := s.store.GetChannel(ctx, id); err == nil && rec != nil {
			return rec.Source, nil
		}
	}
	return "", &ServiceError{Code: "NOT_FOUND", Message: "channel not found"}
}

func (s *Service) loadROIForChannel(ctx context.Context, channelID string) {
	if s.store == nil || s.runtimeMgr == nil {
		return
	}
	chRec, err := s.store.GetChannel(ctx, channelID)
	if err != nil || chRec == nil || len(chRec.ROI) == 0 {
		return
	}
	var polygons []types.ROIPolygonData
	if json.Unmarshal(chRec.ROI, &polygons) != nil || len(polygons) == 0 {
		return
	}
	s.runtimeMgr.InjectSpatialAssets(channelID, convertROIPolygonsToAssets(polygons))
}

func (s *Service) cleanupChannelResources(channelID string) {
	if s.runtimeMgr != nil {
		s.runtimeMgr.RemoveRuntime(channelID)
	}
	_ = s.channelMgr.DeleteChannel(channelID)
	// 清理该通道的流程图缓存，防止 flowGraphs 随动态 channelID 无界增长
	s.flowMu.Lock()
	delete(s.flowGraphs, channelID)
	s.flowMu.Unlock()
	s.log.Infow("channel resources cleaned up", "channelID", channelID)
}

func (s *Service) persistStatus(ctx context.Context, id string, status PersistStatus, desired DesiredStatus) {
	if s.store == nil {
		return
	}
	_ = s.store.PatchChannelStatus(ctx, id, string(status))
	_ = s.store.PatchChannelDesiredStatus(ctx, id, string(desired))
}

func (s *Service) restoreActiveScenarios(ctx context.Context) {
	if s.store == nil || s.runtimeMgr == nil {
		return
	}
	scenarios, err := s.store.ListScenarios(ctx)
	if err != nil {
		s.log.Warnw("failed to list scenarios for restore", "error", err)
		return
	}
	for _, sc := range scenarios {
		if err := ctx.Err(); err != nil {
			return
		}
		if sc.Status != "active" {
			continue
		}
		if err := s.runtimeMgr.DeployScenario(ctx, sc.ID); err != nil {
			s.log.Warnw("failed to restore active scenario", "scenarioID", sc.ID, "error", err)
		} else {
			s.log.Infow("active scenario restored", "scenarioID", sc.ID)
		}
	}
}

// ============================================================
// 类型转换
// ============================================================

func convertROIPolygonsToAssets(polygons []types.ROIPolygonData) []types.SpatialAssetDef {
	assets := make([]types.SpatialAssetDef, 0, len(polygons))
	for _, p := range polygons {
		assets = append(assets, types.SpatialAssetDef{
			Name: p.Name, Type: p.Type, Points: convertPoints(p.Points),
		})
	}
	return assets
}

func convertPoints(points [][]float64) []types.SpatialAssetPoint {
	result := make([]types.SpatialAssetPoint, len(points))
	for i, pt := range points {
		if len(pt) >= 2 {
			result[i] = types.SpatialAssetPoint{X: pt[0], Y: pt[1]}
		}
	}
	return result
}

// ============================================================
// 快照管理
// ============================================================

func saveChannelSnapshot(channelID string, img image.Image) error {
	if img == nil || !isSafeChannelID(channelID) {
		return nil
	}
	snapDir := "./data/snapshots"
	if err := os.MkdirAll(snapDir, 0755); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(snapDir, channelID+".jpg"))
	if err != nil {
		return err
	}
	defer f.Close()
	return jpeg.Encode(f, img, &jpeg.Options{Quality: 85})
}

// GetChannelSnapshotPath 返回通道快照的磁盘路径。
func GetChannelSnapshotPath(channelID string) string {
	if !isSafeChannelID(channelID) {
		return ""
	}
	snapPath := filepath.Join("./data/snapshots", channelID+".jpg")
	if _, err := os.Stat(snapPath); err == nil {
		return snapPath
	}
	return ""
}

func isSafeChannelID(id string) bool {
	if id == "" {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z') && !(c >= 'A' && c <= 'Z') &&
			!(c >= '0' && c <= '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

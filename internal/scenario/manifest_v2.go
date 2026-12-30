package scenario

import (
	"encoding/json"
	"fmt"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── Manifest Schema v2.0 — DAG Pipeline + UI Declaration ─────────────────
//
// v2.0 在 v1.0 基础上新增：
//   1. PipelineDAG — 显式声明多模型协作的有向无环图（替代线性 stages 数组）
//   2. UIDeclaration — 场景包声明所需的 UI 组件（panel/overlays/widgets/actions）
//   3. Integrations — 场景包声明 Integration Driver 绑定
//   4. Dependencies — 场景包依赖的其他场景包
//   5. Capabilities — 场景包所需的 Stage 能力声明
//
// 向后兼容：
//   - v1.0 的 Pipeline *model.PipelineDef 字段保留，v2.0 使用 PipelineDAG
//   - 实例化时优先检查 PipelineDAG，为空则回退到 Pipeline（v1.0 兼容）
//   - UIDeclaration 为可选字段，为空时前端使用通用检测 Panel

// ManifestV2 — v2.0 场景包清单（扩展 Manifest）
//
// 与 v1.0 Manifest 的关系：
//   - v1.0 Manifest 是 v2.0 的子集（Pipeline + Rules + Contracts）
//   - v2.0 新增 PipelineDAG / UI / Integrations / Dependencies / Capabilities
//   - 导入时根据 schema_version 区分：1.0 用 Manifest，2.0 用 ManifestV2
type ManifestV2 struct {
	// ── v1.0 字段（完全兼容）──
	SchemaVersion         string                 `json:"schema_version"` // "2.0"
	PkgID                 string                 `json:"pkg_id"`
	Version               string                 `json:"version"`
	Name                  string                 `json:"name"`
	Description           string                 `json:"description,omitempty"`
	Category              string                 `json:"category,omitempty"`
	Thumbnail             string                 `json:"thumbnail,omitempty"`
	RequiredChannels      []ChannelContract      `json:"required_channels"`
	RequiredSpatialAssets []SpatialAssetContract `json:"required_spatial_assets"`
	RequiredModels        []ModelContract        `json:"required_models"`
	Profile               string                 `json:"profile,omitempty"`

	// ── v1.0 Pipeline（线性 stages，向后兼容）──
	// 当 PipelineDAG 为空时使用此字段
	Pipeline *json.RawMessage `json:"pipeline,omitempty"` // 延迟解析为 model.PipelineDef

	// ── v2.0 新增：DAG Pipeline ──
	// 当存在时优先使用，支持多模型协作的显式 DAG 表达
	PipelineDAG *PipelineDAG `json:"pipeline_dag,omitempty"`

	// ── v1.0 Rules ──
	Rules []ManifestRule `json:"rules,omitempty"`

	// ── v2.0 新增：UI 声明 ──
	// 声明场景包所需的专属 UI 组件，前端据此动态加载
	UI *UIDeclaration `json:"ui,omitempty"`

	// ── v2.0 新增：Integration 绑定 ──
	// 声明场景包所需的 Integration Driver（Webhook/MQTT/Kafka 等）
	Integrations []IntegrationContract `json:"integrations,omitempty"`

	// ── v2.0 新增：场景包依赖 ──
	// 声明对其他场景包的依赖，支持契约复用
	Dependencies []PackageDependency `json:"dependencies,omitempty"`

	// ── v2.0 新增：能力声明 ──
	// 声明场景包所需的 Stage 能力，用于实例化前校验
	Capabilities []string `json:"capabilities,omitempty"`

	// ── v2.0 新增：签名 ──
	// 场景包签名，用于验真（P1 实现）
	Signature *PackageSignature `json:"signature,omitempty"`
}

// ─── Pipeline DAG ────────────────────────────────────────────────────────

// PipelineDAG — 有向无环图 Pipeline 定义
//
// 相比 v1.0 的线性 stages 数组，DAG 支持：
//   - 多模型协作（detect → seg/pose 并行裁剪推理）
//   - 显式数据流（节点间通过 DataKey 传递数据）
//   - 条件分支（基于 Stage 输出决定后续路径）
type PipelineDAG struct {
	Nodes []PipelineNode `json:"nodes"`
	Edges []PipelineEdge `json:"edges"`
}

// PipelineNode — DAG 中的一个处理节点
type PipelineNode struct {
	// ID 节点唯一标识（DAG 内局部唯一）
	ID string `json:"id"`

	// Stage 节点对应的 Stage 名称（如 "inferencer", "pose", "rule_engine"）
	Stage string `json:"stage"`

	// Enabled 是否启用
	Enabled bool `json:"enabled"`

	// ModelKey 模型引用（占位符，如 "${detector}"）
	// 仅推理类节点需要
	ModelKey string `json:"model_key,omitempty"`

	// Mode 推理模式：full_frame / roi_crop / roi
	Mode string `json:"mode,omitempty"`

	// Params Stage 配置参数（JSON）
	Params map[string]any `json:"params,omitempty"`

	// Inputs 输入数据引用：DataKey → "nodeID.DataKey"
	// 例如 {"detections": "detect_main.DataDetections"}
	Inputs map[string]string `json:"inputs,omitempty"`

	// Outputs 输出数据声明：DataKey 列表
	Outputs []string `json:"outputs,omitempty"`

	// Position 前端可视化位置（可选）
	Position *NodePosition `json:"position,omitempty"`
}

// NodePosition — 前端 ReactFlow 节点位置
type NodePosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// PipelineEdge — DAG 中的边（数据流）
type PipelineEdge struct {
	// From 源节点 ID
	From string `json:"from"`

	// To 目标节点 ID
	To string `json:"to"`

	// DataKey 传输的数据键（可选，用于前端显示）
	DataKey string `json:"data_key,omitempty"`

	// Label 边标签（前端显示）
	Label string `json:"label,omitempty"`
}

// ─── UI Declaration ──────────────────────────────────────────────────────

// UIDeclaration — 场景包 UI 声明
//
// 声明场景包所需的专属 UI 组件，前端 ScenarioUIRenderer 据此动态渲染：
//  1. Panel — 专属 UI 面板（通过 Panel Registry 解析）
//  2. Overlays — 视频叠加层（mask/text/skeleton）
//  3. Widgets — 数据可视化组件（gauge/counter/chart 等）
//  4. Actions — 操作按钮（静默/导出/部署）
type UIDeclaration struct {
	// Panel 专属 Panel ID（对应 Panel Registry 中的 descriptor.id）
	// 为空时前端使用通用检测 Panel
	Panel string `json:"panel,omitempty"`

	// PanelConfig Panel 配置参数
	PanelConfig map[string]any `json:"panel_config,omitempty"`

	// Overlays 视频叠加层列表
	Overlays []UIOverlay `json:"overlays,omitempty"`

	// Widgets 数据可视化组件列表
	Widgets []UIWidget `json:"widgets,omitempty"`

	// Actions 操作按钮列表
	Actions []UIAction `json:"actions,omitempty"`

	// Video v2.1：视频画面定制声明（布局/主视觉/叠加层/辅助视图）。
	// 缺省时前端走统一基础画面（single + server overlay），保证存量场景零回归。
	Video *VideoDeclaration `json:"video,omitempty"`
}

// ─── Video Declaration (v2.1) ──────────────────────────────────────────────

// VideoDeclaration — 视频画面定制声明
//
// 让场景包以声明式方式定制视频墙 / 视频窗口的呈现形态：
// 布局形态 + 叠加层 + 辅助视图 + data key 绑定。
// 与前端 raven-console/src/services/api/types.ts 的 VideoDeclaration 同源。
type VideoDeclaration struct {
	// Layout 视频布局形态：single/focus/pip/split/bev/dashboard
	// 缺省 single（统一基础画面）
	Layout string `json:"layout,omitempty"`

	// PrimaryChannel 主通道 key（对应 required_channels[].key）
	PrimaryChannel string `json:"primary_channel,omitempty"`

	// OverlayMode 叠加渲染路径：server（服务端预绘制）/ client（前端绘制）/ mixed
	// 缺省 server
	OverlayMode string `json:"overlay_mode,omitempty"`

	// Layers 视频叠加层列表（复用 UIOverlay，Type 支持扩展类型）
	Layers []UIOverlay `json:"layers,omitempty"`

	// Decor 装饰元素（HUD/读数/坐标轴/水印等）
	Decor []VideoDecor `json:"decor,omitempty"`

	// PiP 画中画配置（深度/鸟瞰/第二路）
	PiP *VideoPip `json:"pip,omitempty"`

	// Split 分屏对比配置
	Split *VideoSplit `json:"split,omitempty"`

	// Focus 焦点通道配置
	Focus *VideoFocus `json:"focus,omitempty"`

	// Template 视频模板 ID（对应 scene-overlay-registry 中的 descriptor.id）
	Template string `json:"template,omitempty"`
}

// VideoPip — 画中画配置
type VideoPip struct {
	// DataKey 须为 stage_data_keys.go 中已存在或已规划的 DataKey 字符串值
	DataKey string `json:"data_key"`
	// Position 位置：tl/tr/bl/br，缺省 br
	Position string `json:"position,omitempty"`
	// Scale 缩放比例 0~1，缺省 0.22
	Scale float64 `json:"scale,omitempty"`
	// Opacity 透明度 0~1
	Opacity float64 `json:"opacity,omitempty"`
}

// VideoSplit — 分屏对比配置
type VideoSplit struct {
	// Mode 分屏方向：lr（左右）/ tb（上下）
	Mode string `json:"mode"`
	// Second 第二路 data_key 或 secondary channel key
	Second string `json:"second"`
	// Sync 是否逐帧同步（见方案 12.4 复杂度说明）
	Sync bool `json:"sync,omitempty"`
}

// VideoFocus — 焦点通道配置
type VideoFocus struct {
	// Crop 是否裁剪聚焦
	Crop bool `json:"crop,omitempty"`
	// Readout 顶部/侧边读数 data_key 列表
	Readout []string `json:"readout,omitempty"`
}

// VideoDecor — 装饰元素
type VideoDecor struct {
	// ID 装饰元素唯一标识
	ID string `json:"id"`
	// Kind 类型：hud/readout/overlay_action/axis/watermark
	Kind string `json:"kind"`
	// DataKey 关联的 StageData 键
	DataKey string `json:"data_key,omitempty"`
	// Position 位置
	Position string `json:"position,omitempty"`
	// Template 文本模板（如 "TTC {:.1f}s"）
	Template string `json:"template,omitempty"`
	// Color 颜色（hex）
	Color string `json:"color,omitempty"`
	// Opacity 透明度 0~1
	Opacity float64 `json:"opacity,omitempty"`
	// Icon 图标名称
	Icon string `json:"icon,omitempty"`
	// Action 可选关联 UIAction.ID
	Action string `json:"action,omitempty"`
}

// UIOverlay — 视频叠加层
//
// Type 基础值（v2.0）：mask / text / skeleton / bbox / track_trail
// Type 扩展值（v2.1，仅用于 UIDeclaration.Video.Layers）：
//
//	crosshair / depth / bev_inset / heatmap / parking_grid /
//	ocr_panel / speed_readout / zone_flash / lane_lines
//
// 字段结构保持不变，扩展类型仅由 scene_package_handler.validOverlayTypes 校验。
type UIOverlay struct {
	// ID 叠加层唯一标识
	ID string `json:"id"`

	// Type 叠加类型（基础 + 扩展，见上方注释）
	Type string `json:"type"`

	// DataKey 关联的 StageData 键
	DataKey string `json:"data_key"`

	// ColorMap 颜色映射（mask 类型）：jet / hot / viridis
	ColorMap string `json:"color_map,omitempty"`

	// Opacity 透明度（0-1）
	Opacity float64 `json:"opacity,omitempty"`

	// Template 文本模板（text 类型），支持 {{variable}} 占位符
	Template string `json:"template,omitempty"`

	// Position 位置：top-left / top-right / bottom-left / bottom-right / bbox-top
	Position string `json:"position,omitempty"`

	// Color 颜色（hex 格式，如 "#ff6600"）
	Color string `json:"color,omitempty"`

	// Connections 骨架连接（skeleton 类型），如 "coco17"
	Connections string `json:"connections,omitempty"`
}

// UIWidget — 数据可视化组件
type UIWidget struct {
	// ID Widget 唯一标识
	ID string `json:"id"`

	// Type Widget 类型：
	//   gauge / counter / line-chart / bar-chart / pie-chart
	//   heatmap / grid / table / text / timeline
	//   skeleton / track-trail / alert-indicator / progress-bar
	Type string `json:"type"`

	// Title Widget 标题
	Title string `json:"title,omitempty"`

	// DataKey 关联的 StageData 键
	DataKey string `json:"data_key"`

	// Config Widget 配置（类型相关）
	Config map[string]any `json:"config,omitempty"`
}

// UIAction — 操作按钮
type UIAction struct {
	// ID Action 唯一标识
	ID string `json:"id"`

	// Label 按钮文本
	Label string `json:"label"`

	// Icon 图标名称（lucide-react 图标名）
	Icon string `json:"icon,omitempty"`

	// API 调用的 API（如 "POST /api/v1/scenarios/:id/mute"）
	API string `json:"api"`

	// Confirm 是否需要确认对话框
	Confirm bool `json:"confirm,omitempty"`

	// ConfirmMessage 确认对话框消息
	ConfirmMessage string `json:"confirm_message,omitempty"`
}

// ─── Integration Contract ────────────────────────────────────────────────

// IntegrationContract — Integration Driver 绑定契约
type IntegrationContract struct {
	// Key 契约键（用于占位符引用）
	Key string `json:"key"`

	// Driver Integration Driver 类型：webhook / mqtt / kafka / email
	Driver string `json:"driver"`

	// Required 是否必需
	Required bool `json:"required"`

	// ConfigTemplate 配置模板（含占位符）
	// 实例化时用 integration_bindings 中的实际值替换
	ConfigTemplate map[string]any `json:"config_template,omitempty"`
}

// ─── Package Dependency ──────────────────────────────────────────────────

// PackageDependency — 场景包依赖声明
type PackageDependency struct {
	// PkgID 依赖的场景包 ID
	PkgID string `json:"pkg_id"`

	// Version 版本约束（语义化版本，如 ">=1.0.0"）
	Version string `json:"version"`

	// Alias 别名（用于占位符引用，如 "${base_intrusion.PRIMARY_CAM}"）
	Alias string `json:"alias,omitempty"`
}

// ─── Package Signature ───────────────────────────────────────────────────

// PackageSignature — 场景包签名
type PackageSignature struct {
	// Algorithm 签名算法：RS256 / ES256
	Algorithm string `json:"algorithm"`

	// KeyID 签名密钥 ID
	KeyID string `json:"key_id"`

	// Value 签名值（base64 编码）
	Value string `json:"value"`

	// IssuedBy 签发者
	IssuedBy string `json:"issued_by"`

	// IssuedAt 签发时间（Unix 时间戳）
	IssuedAt int64 `json:"issued_at"`
}

// ─── 解析与校验 ───────────────────────────────────────────────────────────

// ParseManifestV2 从 JSON 解析 ManifestV2
func ParseManifestV2(data []byte) (*ManifestV2, error) {
	var m ManifestV2
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse manifest v2: %w", err)
	}
	return &m, nil
}

// Validate 校验 ManifestV2 完整性
func (m *ManifestV2) Validate() error {
	if m.SchemaVersion != "2.0" {
		return fmt.Errorf("manifest v2 requires schema_version=2.0, got %q", m.SchemaVersion)
	}
	if m.PkgID == "" {
		return fmt.Errorf("pkg_id is required")
	}
	if m.Version == "" {
		return fmt.Errorf("version is required")
	}
	if m.Name == "" {
		return fmt.Errorf("name is required")
	}
	if len(m.RequiredChannels) == 0 {
		return fmt.Errorf("at least one required_channel is required")
	}
	if len(m.RequiredSpatialAssets) == 0 {
		return fmt.Errorf("at least one required_spatial_asset is required")
	}

	// DAG 校验
	if m.PipelineDAG != nil {
		if err := m.PipelineDAG.Validate(); err != nil {
			return fmt.Errorf("pipeline_dag invalid: %w", err)
		}
	}

	// Pipeline 和 PipelineDAG 至少有一个
	if m.Pipeline == nil && m.PipelineDAG == nil {
		return fmt.Errorf("either pipeline or pipeline_dag is required")
	}

	return nil
}

// Validate 校验 PipelineDAG 完整性
func (d *PipelineDAG) Validate() error {
	if len(d.Nodes) == 0 {
		return fmt.Errorf("dag requires at least one node")
	}

	// 检查节点 ID 唯一性
	nodeIDs := make(map[string]bool, len(d.Nodes))
	for _, n := range d.Nodes {
		if n.ID == "" {
			return fmt.Errorf("node id is required")
		}
		if nodeIDs[n.ID] {
			return fmt.Errorf("duplicate node id: %s", n.ID)
		}
		nodeIDs[n.ID] = true
		if n.Stage == "" {
			return fmt.Errorf("node %s: stage is required", n.ID)
		}
	}

	// 检查边的节点引用有效性
	for _, e := range d.Edges {
		if !nodeIDs[e.From] {
			return fmt.Errorf("edge from unknown node: %s", e.From)
		}
		if !nodeIDs[e.To] {
			return fmt.Errorf("edge to unknown node: %s", e.To)
		}
		if e.From == e.To {
			return fmt.Errorf("self-loop not allowed: %s", e.From)
		}
	}

	// 检查无环（拓扑排序）
	if err := detectCycle(d.Nodes, d.Edges); err != nil {
		return err
	}

	return nil
}

// detectCycle 使用 Kahn 算法检测环
func detectCycle(nodes []PipelineNode, edges []PipelineEdge) error {
	// 构建邻接表和入度
	adj := make(map[string][]string, len(nodes))
	inDegree := make(map[string]int, len(nodes))
	for _, n := range nodes {
		inDegree[n.ID] = 0
	}
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
		inDegree[e.To]++
	}

	// Kahn 算法
	queue := make([]string, 0, len(nodes))
	for id, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, id)
		}
	}

	visited := 0
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		visited++
		for _, neighbor := range adj[node] {
			inDegree[neighbor]--
			if inDegree[neighbor] == 0 {
				queue = append(queue, neighbor)
			}
		}
	}

	if visited != len(nodes) {
		return fmt.Errorf("cycle detected in pipeline DAG (visited %d/%d nodes)", visited, len(nodes))
	}
	return nil
}

// HasDAG 判断是否使用 DAG Pipeline
func (m *ManifestV2) HasDAG() bool {
	return m.PipelineDAG != nil && len(m.PipelineDAG.Nodes) > 0
}

// HasUI 判断是否有 UI 声明
func (m *ManifestV2) HasUI() bool {
	return m.UI != nil
}

// HasIntegrations 判断是否有 Integration 绑定
func (m *ManifestV2) HasIntegrations() bool {
	return len(m.Integrations) > 0
}

// ToLinearPipeline 将 PipelineDAG 转换为线性 PipelineDef（拓扑排序）。
//
// 用于将 v2.0 的 DAG Pipeline 适配到 v1.0 的线性运行时模型：
//   - 按 Kahn 拓扑排序确定节点执行顺序
//   - 每个 DAG 节点映射为一个 PipelineStageDef
//   - node.Stage → stage.Name, node.ModelKey → stage.ModelKey, node.Params → stage.Params
//   - 同层级节点按 Node.ID 字母序保证确定性
//
// 调用前应已通过 Validate() 校验无环。
func (d *PipelineDAG) ToLinearPipeline() *model.PipelineDef {
	stages := make([]model.PipelineStageDef, 0, len(d.Nodes))

	// 构建邻接表和入度
	adj := make(map[string][]string, len(d.Nodes))
	inDegree := make(map[string]int, len(d.Nodes))
	nodeMap := make(map[string]PipelineNode, len(d.Nodes))
	for _, n := range d.Nodes {
		inDegree[n.ID] = 0
		nodeMap[n.ID] = n
	}
	for _, e := range d.Edges {
		adj[e.From] = append(adj[e.From], e.To)
		inDegree[e.To]++
	}

	// Kahn 算法：入度为 0 的节点入队（按 ID 排序保证确定性）
	queue := make([]string, 0, len(d.Nodes))
	for id, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	// 排序初始队列
	sortNodeIDs(queue)

	for len(queue) > 0 {
		nodeID := queue[0]
		queue = queue[1:]
		n := nodeMap[nodeID]

		stages = append(stages, model.PipelineStageDef{
			Name:     n.Stage,
			Enabled:  n.Enabled,
			Params:   n.Params,
			ModelKey: n.ModelKey,
			Mode:     n.Mode,
		})

		// 减少后继节点入度
		nextReady := make([]string, 0)
		for _, neighbor := range adj[nodeID] {
			inDegree[neighbor]--
			if inDegree[neighbor] == 0 {
				nextReady = append(nextReady, neighbor)
			}
		}
		sortNodeIDs(nextReady)
		// 合并到队列（保持确定性）
		queue = append(nextReady, queue...)
		// 重新排序队列以保证同层确定性
		sortNodeIDs(queue)
	}

	return &model.PipelineDef{Stages: stages}
}

// sortNodeIDs 原地对节点 ID 切片排序
func sortNodeIDs(ids []string) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j-1] > ids[j]; j-- {
			ids[j-1], ids[j] = ids[j], ids[j-1]
		}
	}
}

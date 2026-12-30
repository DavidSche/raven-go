package cvat

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// LabelMapping — 模型类别到 CVAT 标签的映射
type LabelMapping struct {
	ModelClass    string   `json:"model_class"`
	CVATLabelID   int      `json:"cvat_label_id"`
	CVATLabelName string   `json:"cvat_label_name"`
	Aliases       []string `json:"aliases,omitempty"`
	Sublabels     []Label  `json:"sublabels,omitempty"` // skeleton 类型的子标签
}

// resourceKey — 缓存键（projectID + taskID）
type resourceKey struct {
	ProjectID int
	TaskID    int
}

// cacheEntry — 缓存条目（含 etag 版本号）
type cacheEntry struct {
	mapping map[string]*LabelMapping // modelClassName → LabelMapping
	etag    string                   // 标签版本标识
}

// LabelMapper — 标签映射器（缓存粒度: project+task+etag）
type LabelMapper struct {
	cache map[resourceKey]*cacheEntry
	mu    sync.RWMutex
}

// NewLabelMapper 创建标签映射器
func NewLabelMapper() *LabelMapper {
	return &LabelMapper{
		cache: make(map[resourceKey]*cacheEntry),
	}
}

// Resolve 将模型类别名解析为 CVAT LabelID
// 支持别名匹配：Person / person / human / pedestrian → 同一个 label
func (m *LabelMapper) Resolve(ctx context.Context, projectID, taskID int, className string, fetchLabels func(ctx context.Context, projectID, taskID int) ([]Label, string, error)) (*LabelMapping, error) {
	key := resourceKey{ProjectID: projectID, TaskID: taskID}
	lowerClass := strings.ToLower(className)

	// 第一次检查（读锁）
	m.mu.RLock()
	entry, ok := m.cache[key]
	m.mu.RUnlock()

	if ok {
		if mapping, found := entry.mapping[lowerClass]; found {
			return mapping, nil
		}
	}

	// 慢路径：从 CVAT 获取标签并构建映射
	labels, etag, err := fetchLabels(ctx, projectID, taskID)
	if err != nil {
		return nil, fmt.Errorf("fetch labels for project=%d task=%d: %w", projectID, taskID, err)
	}

	mapping := buildMapping(labels)

	// 第二次检查（写锁 + 双重检查）：防止并发请求重复获取
	m.mu.Lock()
	if existing, exists := m.cache[key]; exists && existing.etag == etag {
		// 另一个 goroutine 已缓存
		m.mu.Unlock()
		if lm, found := existing.mapping[lowerClass]; found {
			return lm, nil
		}
		return nil, fmt.Errorf("no CVAT label found for model class %q (project=%d, task=%d)", className, projectID, taskID)
	}
	m.cache[key] = &cacheEntry{
		mapping: mapping,
		etag:    etag,
	}
	m.mu.Unlock()

	if lm, found := mapping[lowerClass]; found {
		return lm, nil
	}

	return nil, fmt.Errorf("no CVAT label found for model class %q (project=%d, task=%d)", className, projectID, taskID)
}

// Invalidate 使指定资源的缓存失效
// 仅在 label/project/task 变更时调用，annotation 变更不触发
func (m *LabelMapper) Invalidate(projectID, taskID int) {
	key := resourceKey{ProjectID: projectID, TaskID: taskID}
	m.mu.Lock()
	delete(m.cache, key)
	m.mu.Unlock()
}

// InvalidateAll 使所有缓存失效
func (m *LabelMapper) InvalidateAll() {
	m.mu.Lock()
	m.cache = make(map[resourceKey]*cacheEntry)
	m.mu.Unlock()
}

// buildMapping 从 CVAT 标签列表构建映射
// 键为小写类名（支持别名）
func buildMapping(labels []Label) map[string]*LabelMapping {
	mapping := make(map[string]*LabelMapping)

	for i := range labels {
		label := &labels[i]
		lm := &LabelMapping{
			ModelClass:    label.Name,
			CVATLabelID:   label.ID,
			CVATLabelName: label.Name,
			Aliases:       []string{},
			Sublabels:     label.Sublabels,
		}

		// 主名（小写）
		mapping[strings.ToLower(label.Name)] = lm

		// 常见别名
		aliases := generateAliases(label.Name)
		for _, alias := range aliases {
			if _, exists := mapping[strings.ToLower(alias)]; !exists {
				mapping[strings.ToLower(alias)] = lm
			}
		}
	}

	return mapping
}

// generateAliases 为常见类别名生成别名列表
func generateAliases(name string) []string {
	lower := strings.ToLower(name)
	var aliases []string

	// 常见类别别名映射
	switch lower {
	case "person", "people", "human", "pedestrian", "man", "woman":
		aliases = []string{"person", "people", "human", "pedestrian", "man", "woman"}
	case "car", "vehicle", "automobile":
		aliases = []string{"car", "vehicle", "automobile"}
	case "truck", "lorry":
		aliases = []string{"truck", "lorry"}
	case "bicycle", "bike":
		aliases = []string{"bicycle", "bike"}
	case "motorcycle", "motorbike", "motor":
		aliases = []string{"motorcycle", "motorbike", "motor"}
	case "bus", "minibus":
		aliases = []string{"bus", "minibus"}
	case "dog", "canine":
		aliases = []string{"dog", "canine"}
	case "cat", "feline":
		aliases = []string{"cat", "feline"}
	}

	return aliases
}

// computeETag 根据标签列表计算版本标识
func computeETag(labels []Label) string {
	var sb strings.Builder
	for _, l := range labels {
		sb.WriteString(fmt.Sprintf("%d:%s:%d|", l.ID, l.Name, l.ProjectID))
	}
	return sb.String()
}

// CleanStale 清理超过 maxAge 的缓存条目
func (m *LabelMapper) CleanStale(maxAge time.Duration) int {
	m.mu.Lock()
	defer m.mu.Unlock()

	// LabelMapper 当前不记录时间戳，仅提供接口
	// 后续可按需增加 lastAccess 字段
	return 0
}

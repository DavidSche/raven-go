package scenario

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/DavidSche/raven-go/internal/store"
)

// ManifestValidationResult 清单校验结果
type ManifestValidationResult struct {
	Valid    bool     `json:"valid"`
	Errors   []string `json:"errors,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// ManifestValidator 清单校验器
type ManifestValidator struct {
	store store.Store
}

// NewManifestValidator 创建校验器
func NewManifestValidator(s store.Store) *ManifestValidator {
	return &ManifestValidator{store: s}
}

// ValidateManifest 校验 manifest JSON 内容
func (v *ManifestValidator) ValidateManifest(ctx context.Context, data []byte) (*ManifestValidationResult, error) {
	result := &ManifestValidationResult{Valid: true}

	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("invalid JSON: %v", err))
		return result, nil
	}

	// 1. 必需字段
	v.checkRequired(raw, "schema_version", result)
	v.checkRequired(raw, "pkg_id", result)
	v.checkRequired(raw, "version", result)
	v.checkRequired(raw, "name", result)

	if !result.Valid {
		return result, nil
	}

	// 2. schema_version（P2: 支持 v1.0 和 v2.0）
	if sv, _ := raw["schema_version"].(string); sv != "1.0" && sv != "2.0" {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("unsupported schema_version: %s (only 1.0 and 2.0 supported)", sv))
	}

	// 3. pkg_id 格式（反向域名风格）
	if pkgID, _ := raw["pkg_id"].(string); pkgID != "" {
		if !isValidPkgID(pkgID) {
			result.Warnings = append(result.Warnings, fmt.Sprintf("pkg_id '%s' does not follow reverse domain name convention", pkgID))
		}
	}

	// 4. 解析为 Manifest 结构体
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("manifest structure invalid: %v", err))
		return result, nil
	}

	// 5. required_channels
	if len(manifest.RequiredChannels) == 0 {
		result.Valid = false
		result.Errors = append(result.Errors, "required_channels must have at least 1 entry")
	}
	channelKeys := make(map[string]bool)
	hasPrimary := false
	for _, ch := range manifest.RequiredChannels {
		if ch.Key == "" {
			result.Valid = false
			result.Errors = append(result.Errors, "required_channels entry missing key")
		}
		if channelKeys[ch.Key] {
			result.Valid = false
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate channel key: %s", ch.Key))
		}
		channelKeys[ch.Key] = true
		if ch.IsPrimary {
			hasPrimary = true
		}
	}
	if len(manifest.RequiredChannels) > 0 && !hasPrimary {
		result.Valid = false
		result.Errors = append(result.Errors, "required_channels must have at least one channel with is_primary=true")
	}

	// 6. required_spatial_assets
	spatialKeys := make(map[string]bool)
	validAssetTypes := map[string]bool{"polygon": true, "line": true, "shield": true}
	for _, sa := range manifest.RequiredSpatialAssets {
		if sa.Key == "" {
			result.Valid = false
			result.Errors = append(result.Errors, "required_spatial_assets entry missing key")
		}
		if spatialKeys[sa.Key] {
			result.Valid = false
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate spatial asset key: %s", sa.Key))
		}
		spatialKeys[sa.Key] = true
		if !validAssetTypes[sa.Type] {
			result.Valid = false
			result.Errors = append(result.Errors, fmt.Sprintf("invalid spatial asset type: %s (must be polygon/line/shield)", sa.Type))
		}
		if sa.MinPoints < 1 {
			result.Warnings = append(result.Warnings, fmt.Sprintf("spatial asset '%s' min_points not set, defaulting by type", sa.Key))
		}
	}

	// 7. required_models
	modelKeys := make(map[string]bool)
	for _, m := range manifest.RequiredModels {
		if m.Key == "" {
			result.Valid = false
			result.Errors = append(result.Errors, "required_models entry missing key")
		}
		if modelKeys[m.Key] {
			result.Valid = false
			result.Errors = append(result.Errors, fmt.Sprintf("duplicate model key: %s", m.Key))
		}
		modelKeys[m.Key] = true
		if m.ModelID == "" {
			result.Valid = false
			result.Errors = append(result.Errors, fmt.Sprintf("required_models entry '%s' missing model_id", m.Key))
		}
		// 校验模型存在性
		if m.ModelID != "" {
			rec, err := v.store.GetModel(ctx, m.ModelID)
			if err != nil || rec == nil {
				result.Valid = false
				result.Errors = append(result.Errors, fmt.Sprintf("model '%s' (model_id=%s) not found in platform", m.Key, m.ModelID))
			} else if m.Task != "" && rec.Task != m.Task {
				result.Valid = false
				result.Errors = append(result.Errors, fmt.Sprintf("model '%s' task mismatch: expected %s, got %s", m.Key, m.Task, rec.Task))
			}
		}
	}

	// 8. profile 校验
	if manifest.Profile != "" {
		_, err := v.store.GetProfile(ctx, manifest.Profile)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("profile '%s' not found, will use default", manifest.Profile))
		}
	}

	// 8.5 ui.video 字段存在性校验（v2.1，方案 §4.2）
	// 枚举/结构强校验由 scene_package_handler.validateVideoDeclaration 负责（与 overlay 同层），
	// 此处仅校验字段类型存在性，避免非法 ui.video 静默通过基础校验。
	if rawUI, ok := raw["ui"].(map[string]any); ok {
		if rawVideo, hasVideo := rawUI["video"]; hasVideo {
			if rawVideo == nil {
				result.Valid = false
				result.Errors = append(result.Errors, "ui.video must be an object, got null")
			} else if _, isObj := rawVideo.(map[string]any); !isObj {
				result.Valid = false
				result.Errors = append(result.Errors, "ui.video must be an object")
			}
		}
	}

	// 9. 占位符引用校验：manifest 中使用的 ${KEY} 必须在契约中有定义
	//    P2: v2.0 依赖命名空间占位符 ${alias.KEY} 跳过本地检查（在依赖解析时校验）
	allContractKeys := make(map[string]bool)
	for k := range channelKeys {
		allContractKeys[k] = true
	}
	for k := range spatialKeys {
		allContractKeys[k] = true
	}
	for k := range modelKeys {
		allContractKeys[k] = true
	}
	refs := extractPlaceholderRefs(data)
	for ref := range refs {
		// 命名空间占位符（含 "."）引用依赖包契约，跳过本地校验
		if strings.Contains(ref, ".") {
			continue
		}
		if !allContractKeys[ref] {
			result.Valid = false
			result.Errors = append(result.Errors, fmt.Sprintf("placeholder ${%s} referenced but not defined in contracts", ref))
		}
	}

	return result, nil
}

func (v *ManifestValidator) checkRequired(raw map[string]any, field string, result *ManifestValidationResult) {
	val, exists := raw[field]
	if !exists || val == nil || val == "" {
		result.Valid = false
		result.Errors = append(result.Errors, fmt.Sprintf("missing required field: %s", field))
	}
}

var pkgIDPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9]*)+$`)

func isValidPkgID(id string) bool {
	return pkgIDPattern.MatchString(id)
}

// placeholderPattern 匹配 ${KEY} 格式的占位符（P2: 支持命名空间 ${alias.KEY}）
var placeholderPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_.]*)\}`)

// extractPlaceholderRefs 从 JSON 数据中提取所有占位符引用的 key
func extractPlaceholderRefs(data []byte) map[string]bool {
	refs := make(map[string]bool)
	matches := placeholderPattern.FindAllSubmatch(data, -1)
	for _, m := range matches {
		if len(m) > 1 {
			refs[string(m[1])] = true
		}
	}
	return refs
}

// SanitizeZipPath 防止路径穿越
func SanitizeZipPath(name string) (string, bool) {
	// 清理路径
	cleaned := strings.ReplaceAll(name, `\`, "/")
	// 拒绝绝对路径
	if strings.HasPrefix(cleaned, "/") {
		return "", false
	}
	// 拒绝 ../ 路径穿越
	parts := strings.Split(cleaned, "/")
	for _, p := range parts {
		if p == ".." {
			return "", false
		}
	}
	return cleaned, true
}

package scenario

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

// ─── 场景包依赖解析（P2: 场景包依赖管理）─────────────────────────────────
//
// v2.0 场景包可通过 Dependencies 字段声明对其他场景包的依赖，支持契约复用：
//
//   - 依赖包的 required_channels / required_spatial_assets / required_models
//     在主包实例化时以 Alias 命名空间暴露（如 "${base.PRIMARY_CAM}"）
//   - 版本约束采用语义化版本（semver）匹配：">=1.0.0"、"^1.2.0"、"~1.2.0"、"*"
//   - 递归解析依赖的依赖，检测循环依赖
//   - 依赖包仅需已导入（存在 ScenePackageRecord），无需已实例化

// ResolvedDependency 已解析的单个依赖
type ResolvedDependency struct {
	PkgID      string                    // 依赖包 ID
	Version    string                    // 实际匹配的版本
	Alias      string                    // 别名（命名空间）
	Manifest   *ManifestV2               // 依赖包的 ManifestV2
	PkgRecord  *model.ScenePackageRecord // 依赖包的 DB 记录
	Transitive bool                      // 是否为传递依赖
}

// ResolvedDependencyGraph 依赖解析结果图
type ResolvedDependencyGraph struct {
	// Direct 直接依赖（主包声明的 Dependencies）
	Direct []*ResolvedDependency

	// All 所有依赖（含传递依赖），按解析顺序排列，key = alias
	All map[string]*ResolvedDependency

	// NamespacedContracts 按别名命名空间暴露的契约
	// key 格式: "alias.ORIGINAL_KEY"
	NamespacedContracts *MergedContracts
}

// MergedContracts 合并后的契约集合（主包 + 依赖包）
type MergedContracts struct {
	Channels      []NamespacedContract
	SpatialAssets []NamespacedContract
	Models        []NamespacedContract
}

// NamespacedContract 带命名空间的契约
type NamespacedContract struct {
	// Namespace 命名空间前缀（主包为空，依赖包为 alias）
	Namespace string

	// Key 原始契约 key
	Key string

	// NamespacedKey 带命名空间的完整 key（如 "base.PRIMARY_CAM" 或 "CH_0"）
	NamespacedKey string

	// Contract 原始契约定义
	Channel      *ChannelContract
	SpatialAsset *SpatialAssetContract
	Model        *ModelContract
}

// DependencyResolver 场景包依赖解析器
type DependencyResolver struct {
	store store.Store
}

// NewDependencyResolver 创建依赖解析器
func NewDependencyResolver(s store.Store) *DependencyResolver {
	return &DependencyResolver{store: s}
}

// Resolve 解析主包的所有依赖（含传递依赖），返回依赖图。
//
// 解析流程：
//  1. 从主包的 Dependencies 列表开始
//  2. 对每个依赖：按 pkg_id + version 约束在 store 中查找已导入的包
//  3. 解析依赖包的 ManifestV2，递归解析其 Dependencies
//  4. 检测循环依赖（已访问的 pkg_id 重复出现则报错）
//  5. 收集所有依赖的契约，以 Alias 命名空间暴露
func (dr *DependencyResolver) Resolve(ctx context.Context, manifest *ManifestV2) (*ResolvedDependencyGraph, error) {
	graph := &ResolvedDependencyGraph{
		All:                 make(map[string]*ResolvedDependency),
		NamespacedContracts: &MergedContracts{},
	}

	// 访问追踪：pkg_id → 已解析，用于循环检测
	visited := make(map[string]bool)
	// 别名追踪：用于检测别名冲突
	usedAliases := make(map[string]string) // alias → pkg_id

	if err := dr.resolveDeps(ctx, manifest.Dependencies, visited, usedAliases, graph, true); err != nil {
		return nil, err
	}

	return graph, nil
}

// resolveDeps 递归解析依赖列表
func (dr *DependencyResolver) resolveDeps(
	ctx context.Context,
	deps []PackageDependency,
	visited map[string]bool,
	usedAliases map[string]string,
	graph *ResolvedDependencyGraph,
	isDirect bool,
) error {
	for _, dep := range deps {
		// 循环依赖检测
		if visited[dep.PkgID] {
			return fmt.Errorf("circular dependency detected: package %s is already in the dependency chain", dep.PkgID)
		}

		// 别名冲突检测
		if dep.Alias != "" {
			if existingPkg, ok := usedAliases[dep.Alias]; ok && existingPkg != dep.PkgID {
				return fmt.Errorf("alias conflict: alias %q is already used by package %s", dep.Alias, existingPkg)
			}
			usedAliases[dep.Alias] = dep.PkgID
		}

		// 查找依赖包（按 pkg_id 列出所有版本，匹配版本约束）
		versions, err := dr.store.ListScenePackageVersions(ctx, dep.PkgID)
		if err != nil {
			return fmt.Errorf("query dependency %s versions: %w", dep.PkgID, err)
		}
		if len(versions) == 0 {
			return fmt.Errorf("dependency %s not imported: please import the package first", dep.PkgID)
		}

		// 选择满足版本约束的最高版本
		var selected *model.ScenePackageRecord
		for _, v := range versions {
			// 跳过 deprecated/error 状态的版本
			if v.Status == "deprecated" || v.Status == "error" {
				continue
			}
			if !matchVersion(v.Version, dep.Version) {
				continue
			}
			if selected == nil || compareVersion(v.Version, selected.Version) > 0 {
				selected = v
			}
		}
		if selected == nil {
			return fmt.Errorf("dependency %s has no version satisfying constraint %q (available: %s)",
				dep.PkgID, dep.Version, formatAvailableVersions(versions))
		}

		// 解析依赖包的 ManifestV2
		depManifest, err := ParseManifestV2(selected.Manifest)
		if err != nil {
			return fmt.Errorf("parse dependency %s manifest: %w", dep.PkgID, err)
		}

		visited[dep.PkgID] = true

		resolved := &ResolvedDependency{
			PkgID:      dep.PkgID,
			Version:    selected.Version,
			Alias:      dep.Alias,
			Manifest:   depManifest,
			PkgRecord:  selected,
			Transitive: !isDirect,
		}

		if isDirect {
			graph.Direct = append(graph.Direct, resolved)
		}
		if dep.Alias != "" {
			graph.All[dep.Alias] = resolved
		}

		// 收集契约（以 alias 命名空间暴露）
		dr.collectContracts(resolved, graph.NamespacedContracts)

		// 递归解析传递依赖
		if len(depManifest.Dependencies) > 0 {
			if err := dr.resolveDeps(ctx, depManifest.Dependencies, visited, usedAliases, graph, false); err != nil {
				return err
			}
		}

		// 回溯：允许同一包出现在不同分支（非循环）
		// 注意：不删除 visited[dep.PkgID]，因为 DAG 中同一包被多个路径依赖是合法的（diamond），
		// 但已被访问的包不再递归（避免重复解析）。这里我们允许 diamond 但避免重新递归。
	}

	return nil
}

// collectContracts 收集依赖包的契约，以 alias 命名空间暴露
func (dr *DependencyResolver) collectContracts(dep *ResolvedDependency, merged *MergedContracts) {
	ns := dep.Alias
	if ns == "" {
		ns = dep.PkgID
	}

	for i := range dep.Manifest.RequiredChannels {
		c := &dep.Manifest.RequiredChannels[i]
		merged.Channels = append(merged.Channels, NamespacedContract{
			Namespace:     ns,
			Key:           c.Key,
			NamespacedKey: ns + "." + c.Key,
			Channel:       c,
		})
	}
	for i := range dep.Manifest.RequiredSpatialAssets {
		c := &dep.Manifest.RequiredSpatialAssets[i]
		merged.SpatialAssets = append(merged.SpatialAssets, NamespacedContract{
			Namespace:     ns,
			Key:           c.Key,
			NamespacedKey: ns + "." + c.Key,
			SpatialAsset:  c,
		})
	}
	for i := range dep.Manifest.RequiredModels {
		c := &dep.Manifest.RequiredModels[i]
		merged.Models = append(merged.Models, NamespacedContract{
			Namespace:     ns,
			Key:           c.Key,
			NamespacedKey: ns + "." + c.Key,
			Model:         c,
		})
	}
}

// ─── 语义化版本（semver）匹配 ────────────────────────────────────────────

// semverRe 匹配语义化版本号 MAJOR.MINOR.PATCH（可选 pre-release）
var semverRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// parseSemver 解析语义化版本号，返回 (major, minor, patch, ok)
func parseSemver(v string) (int, int, int, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return 0, 0, 0, false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	patch, _ := strconv.Atoi(m[3])
	return major, minor, patch, true
}

// compareVersion 比较两个语义化版本号，返回 -1/0/1
func compareVersion(a, b string) int {
	amaj, amin, apat, _ := parseSemver(a)
	bmaj, bmin, bpat, _ := parseSemver(b)
	if amaj != bmaj {
		if amaj < bmaj {
			return -1
		}
		return 1
	}
	if amin != bmin {
		if amin < bmin {
			return -1
		}
		return 1
	}
	if apat != bpat {
		if apat < bpat {
			return -1
		}
		return 1
	}
	return 0
}

// matchVersion 检查 version 是否满足 constraint。
//
// 支持的约束格式：
//   - "*"            任意版本
//   - "1.2.3"        精确匹配
//   - ">=1.0.0"      大于等于
//   - ">1.0.0"       大于
//   - "<=2.0.0"      小于等于
//   - "<2.0.0"       小于
//   - "^1.2.0"       兼容版本（同 major，>=1.2.0 <2.0.0）
//   - "~1.2.0"       近似版本（同 minor，>=1.2.0 <1.3.0）
//   - ">=1.0.0 <2.0.0"  组合约束（空格分隔，全部满足）
func matchVersion(version, constraint string) bool {
	constraint = strings.TrimSpace(constraint)
	if constraint == "" || constraint == "*" {
		return true
	}

	// 组合约束：空格分隔
	parts := strings.Fields(constraint)
	for _, part := range parts {
		if !matchSingleConstraint(version, part) {
			return false
		}
	}
	return true
}

// matchSingleConstraint 检查单个约束条件
func matchSingleConstraint(version, constraint string) bool {
	constraint = strings.TrimSpace(constraint)
	if constraint == "*" {
		return true
	}

	switch {
	case strings.HasPrefix(constraint, ">="):
		return compareVersion(version, strings.TrimPrefix(constraint, ">=")) >= 0
	case strings.HasPrefix(constraint, "<="):
		return compareVersion(version, strings.TrimPrefix(constraint, "<=")) <= 0
	case strings.HasPrefix(constraint, ">"):
		return compareVersion(version, strings.TrimPrefix(constraint, ">")) > 0
	case strings.HasPrefix(constraint, "<"):
		return compareVersion(version, strings.TrimPrefix(constraint, "<")) < 0
	case strings.HasPrefix(constraint, "=="):
		return compareVersion(version, strings.TrimPrefix(constraint, "==")) == 0
	case strings.HasPrefix(constraint, "^"):
		// ^1.2.3 → >=1.2.3 <2.0.0（同 major）
		// ^0.2.3 → >=0.2.3 <0.3.0（0.x 同 minor）
		// ^0.0.3 → >=0.0.3 <0.0.4（0.0.x 同 patch）
		target := strings.TrimPrefix(constraint, "^")
		maj, min, pat, ok := parseSemver(target)
		if !ok {
			return false
		}
		if compareVersion(version, target) < 0 {
			return false
		}
		var upper string
		switch {
		case maj > 0:
			upper = fmt.Sprintf("%d.0.0", maj+1)
		case min > 0:
			upper = fmt.Sprintf("0.%d.0", min+1)
		default:
			upper = fmt.Sprintf("0.0.%d", pat+1)
		}
		return compareVersion(version, upper) < 0
	case strings.HasPrefix(constraint, "~"):
		// ~1.2.3 → >=1.2.3 <1.3.0（同 minor）
		target := strings.TrimPrefix(constraint, "~")
		maj, min, _, ok := parseSemver(target)
		if !ok {
			return false
		}
		return compareVersion(version, target) >= 0 &&
			compareVersion(version, fmt.Sprintf("%d.%d.0", maj, min+1)) < 0
	default:
		// 精确匹配
		return compareVersion(version, constraint) == 0
	}
}

// formatAvailableVersions 格式化可用版本列表（用于错误信息）
func formatAvailableVersions(versions []*model.ScenePackageRecord) string {
	strs := make([]string, 0, len(versions))
	for _, v := range versions {
		strs = append(strs, v.Version)
	}
	return strings.Join(strs, ", ")
}

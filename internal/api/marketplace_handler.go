// marketplace_handler.go
package api

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"
)

// MarketplaceHandler 场景包市场 API Handler
//
// 市场是已导入场景包的浏览/下载/同步层，提供：
//   - Browse：按 pkg_id 聚合，展示每个包的最新版本摘要
//   - GetPackage：包详情 + 全部版本列表
//   - Download：下载指定包的 ZIP 文件
//   - Sync：从远程注册表拉取场景包（best-effort，通过 RAVEN_MARKETPLACE_URL 环境变量配置）
//
// 设计原则：
//   - 市场只读已导入的 ScenePackageRecord，不重复存储
//   - 版本排序采用 semver 比较，非 semver 版本按字符串序回退
//   - 远程同步是 best-effort：远程不可达时不阻塞本地浏览
type MarketplaceHandler struct {
	store   store.Store
	dataDir string
}

var (
	marketplaceIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	marketplaceDialTimeout = 5 * time.Second
)

var marketplaceTransport = &http.Transport{
	DialContext:           marketplaceDialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          100,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: time.Second,
}

var (
	marketplaceJSONClient = &http.Client{
		Timeout:   30 * time.Second,
		Transport: marketplaceTransport,
	}
	marketplaceZIPClient = &http.Client{
		Timeout:   5 * time.Minute,
		Transport: marketplaceTransport,
	}
)

func marketplaceDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("split marketplace address: %w", err)
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolve marketplace host: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("marketplace host has no addresses")
	}

	dialer := &net.Dialer{Timeout: marketplaceDialTimeout}
	var lastErr error
	for _, ip := range ips {
		if !isAllowedMarketplaceIP(ip.IP) {
			lastErr = fmt.Errorf("marketplace address %s is not allowed", ip.IP)
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no allowed marketplace address")
	}
	return nil, lastErr
}

func isAllowedMarketplaceIP(ip net.IP) bool {
	if os.Getenv("RAVEN_MARKETPLACE_ALLOW_PRIVATE_NETWORKS") == "true" {
		return true
	}
	return !ip.IsUnspecified() &&
		!ip.IsLoopback() &&
		!ip.IsPrivate() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast()
}

func validateMarketplaceIdentity(pkgID, version string) error {
	if !marketplaceIDPattern.MatchString(pkgID) || strings.Contains(pkgID, "..") {
		return fmt.Errorf("invalid pkg_id %q", pkgID)
	}
	if !marketplaceIDPattern.MatchString(version) || strings.Contains(version, "..") {
		return fmt.Errorf("invalid version %q", version)
	}
	return nil
}

func validateMarketplaceRemoteURL(ctx context.Context, rawURL string) error {
	parsedURL, err := neturl.Parse(rawURL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		parsedURL.Host == "" || parsedURL.RawQuery != "" || parsedURL.Fragment != "" {
		return fmt.Errorf("remote_url must be an HTTP(S) registry base URL without query or fragment")
	}

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, parsedURL.Hostname())
	if err != nil {
		return fmt.Errorf("resolve marketplace host: %w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("marketplace host has no addresses")
	}
	for _, ip := range ips {
		if !isAllowedMarketplaceIP(ip.IP) {
			return fmt.Errorf("marketplace address %s is not allowed", ip.IP)
		}
	}
	return nil
}

func isPathWithinRoot(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." {
		return false
	}
	return !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func resolveExistingPathWithin(root, path string) (string, error) {
	if root == "" || path == "" {
		return "", fmt.Errorf("path is outside storage root")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve storage root: %w", err)
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve package path: %w", err)
	}
	if !isPathWithinRoot(rootAbs, pathAbs) {
		return "", fmt.Errorf("path is outside storage root")
	}
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", fmt.Errorf("resolve storage root: %w", err)
	}
	pathResolved, err := filepath.EvalSymlinks(pathAbs)
	if err != nil {
		return "", fmt.Errorf("resolve package path: %w", err)
	}
	if !isPathWithinRoot(rootResolved, pathResolved) {
		return "", fmt.Errorf("path is outside storage root")
	}
	return pathResolved, nil
}

func prepareWritePathWithin(root, path string) (string, error) {
	if root == "" || path == "" {
		return "", fmt.Errorf("path is outside storage root")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve storage root: %w", err)
	}
	pathAbs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve package path: %w", err)
	}
	if !isPathWithinRoot(rootAbs, pathAbs) {
		return "", fmt.Errorf("path is outside storage root")
	}
	if err := os.MkdirAll(rootAbs, 0755); err != nil {
		return "", fmt.Errorf("create storage root: %w", err)
	}
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", fmt.Errorf("resolve storage root: %w", err)
	}
	parentResolved, err := filepath.EvalSymlinks(filepath.Dir(pathAbs))
	if err != nil {
		return "", fmt.Errorf("resolve package directory: %w", err)
	}
	if !isPathWithinRoot(rootResolved, parentResolved) {
		return "", fmt.Errorf("path is outside storage root")
	}
	return filepath.Join(parentResolved, filepath.Base(pathAbs)), nil
}

// NewMarketplaceHandler 创建市场 Handler
func NewMarketplaceHandler(dataStore store.Store, dataDir string) *MarketplaceHandler {
	return &MarketplaceHandler{
		store:   dataStore,
		dataDir: dataDir,
	}
}

// MarketplacePackageSummary 市场包摘要（按 pkg_id 聚合的最新版本）
type MarketplacePackageSummary struct {
	PkgID         string    `json:"pkg_id"`
	Name          string    `json:"name"`
	Version       string    `json:"version"`
	SchemaVersion string    `json:"schema_version"`
	Description   string    `json:"description,omitempty"`
	Category      string    `json:"category,omitempty"`
	Thumbnail     string    `json:"thumbnail,omitempty"`
	Author        string    `json:"author,omitempty"`
	Tags          []string  `json:"tags,omitempty"`
	LatestID      string    `json:"latest_id"`
	Status        string    `json:"status"`
	Checksum      string    `json:"checksum"`
	VersionCount  int       `json:"version_count"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// MarketplacePackageDetail 市场包详情（含全部版本）
type MarketplacePackageDetail struct {
	MarketplacePackageSummary
	Versions []MarketplaceVersionSummary `json:"versions"`
}

// MarketplaceVersionSummary 版本摘要
type MarketplaceVersionSummary struct {
	ID        string    `json:"id"`
	Version   string    `json:"version"`
	Status    string    `json:"status"`
	Checksum  string    `json:"checksum"`
	IsBuiltin bool      `json:"is_builtin"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Browse 浏览市场包（按 pkg_id 聚合，展示最新版本）
// @Summary Browse marketplace packages
// @Tags marketplace
// @Produce json
// @Param category query string false "Filter by category"
// @Param q query string false "Search query (name/description/tags)"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/marketplace/packages [get]
func (h *MarketplaceHandler) Browse(c *gin.Context) {
	pkgs, err := h.store.ListScenePackages(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if pkgs == nil {
		pkgs = []*model.ScenePackageRecord{}
	}

	category := c.Query("category")
	query := strings.ToLower(strings.TrimSpace(c.Query("q")))

	// 按 pkg_id 聚合
	groups := make(map[string][]*model.ScenePackageRecord)
	for _, p := range pkgs {
		// 过滤 disabled/error 状态的包（不展示在市场中）
		if p.Status == "disabled" || p.Status == "error" {
			continue
		}
		// 分类过滤
		if category != "" && p.Category != category {
			continue
		}
		// 搜索过滤
		if query != "" {
			haystack := strings.ToLower(p.Name + " " + p.Description + " " + p.PkgID + " " + strings.Join(p.Tags, " "))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		groups[p.PkgID] = append(groups[p.PkgID], p)
	}

	// 每组选最新版本
	summaries := make([]MarketplacePackageSummary, 0, len(groups))
	for pkgID, versions := range groups {
		latest := pickLatestVersion(versions)
		summaries = append(summaries, MarketplacePackageSummary{
			PkgID:         pkgID,
			Name:          latest.Name,
			Version:       latest.Version,
			SchemaVersion: latest.SchemaVersion,
			Description:   latest.Description,
			Category:      latest.Category,
			Thumbnail:     latest.Thumbnail,
			Author:        latest.Author,
			Tags:          latest.Tags,
			LatestID:      latest.ID,
			Status:        latest.Status,
			Checksum:      latest.Checksum,
			VersionCount:  len(versions),
			CreatedAt:     latest.CreatedAt,
			UpdatedAt:     latest.UpdatedAt,
		})
	}

	// 按 Name 字母序排序，保证确定性
	sort.Slice(summaries, func(i, j int) bool {
		if summaries[i].Name != summaries[j].Name {
			return summaries[i].Name < summaries[j].Name
		}
		return summaries[i].PkgID < summaries[j].PkgID
	})

	RespondOK(c, gin.H{
		"items": summaries,
		"total": len(summaries),
	})
}

// GetPackage 获取市场包详情（含全部版本）
// @Summary Get marketplace package detail
// @Tags marketplace
// @Produce json
// @Param pkgId path string true "Package ID (pkg_id, not record id)"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/marketplace/packages/{pkgId} [get]
func (h *MarketplaceHandler) GetPackage(c *gin.Context) {
	pkgID := c.Param("pkgId")
	if pkgID == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "pkgId is required")
		return
	}

	versions, err := h.store.ListScenePackageVersions(c.Request.Context(), pkgID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_VERSIONS_FAILED", err.Error())
		return
	}
	if len(versions) == 0 {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("package %s not found in marketplace", pkgID))
		return
	}

	// 过滤 disabled/error（除非全部都是，则展示最新）
	visible := make([]*model.ScenePackageRecord, 0, len(versions))
	for _, v := range versions {
		if v.Status != "disabled" && v.Status != "error" {
			visible = append(visible, v)
		}
	}
	if len(visible) == 0 {
		visible = versions // 全部禁用时仍返回，但标记状态
	}

	latest := pickLatestVersion(visible)
	versionSummaries := make([]MarketplaceVersionSummary, 0, len(visible))
	for _, v := range visible {
		versionSummaries = append(versionSummaries, MarketplaceVersionSummary{
			ID:        v.ID,
			Version:   v.Version,
			Status:    v.Status,
			Checksum:  v.Checksum,
			IsBuiltin: v.IsBuiltin,
			CreatedAt: v.CreatedAt,
			UpdatedAt: v.UpdatedAt,
		})
	}

	detail := MarketplacePackageDetail{
		MarketplacePackageSummary: MarketplacePackageSummary{
			PkgID:         pkgID,
			Name:          latest.Name,
			Version:       latest.Version,
			SchemaVersion: latest.SchemaVersion,
			Description:   latest.Description,
			Category:      latest.Category,
			Thumbnail:     latest.Thumbnail,
			Author:        latest.Author,
			Tags:          latest.Tags,
			LatestID:      latest.ID,
			Status:        latest.Status,
			Checksum:      latest.Checksum,
			VersionCount:  len(visible),
			CreatedAt:     latest.CreatedAt,
			UpdatedAt:     latest.UpdatedAt,
		},
		Versions: versionSummaries,
	}

	RespondOK(c, detail)
}

// Download 下载市场包 ZIP 文件
// @Summary Download marketplace package ZIP
// @Tags marketplace
// @Produce application/zip
// @Param pkgId path string true "Package ID (pkg_id)"
// @Param version query string false "Specific version (defaults to latest)"
// @Success 200 {file} binary "ZIP file"
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/marketplace/packages/{pkgId}/download [get]
func (h *MarketplaceHandler) Download(c *gin.Context) {
	pkgID := c.Param("pkgId")
	if pkgID == "" {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "pkgId is required")
		return
	}

	versions, err := h.store.ListScenePackageVersions(c.Request.Context(), pkgID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_VERSIONS_FAILED", err.Error())
		return
	}
	if len(versions) == 0 {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("package %s not found", pkgID))
		return
	}

	// 选择目标版本
	var target *model.ScenePackageRecord
	requestedVersion := c.Query("version")
	if requestedVersion != "" {
		for _, v := range versions {
			if v.Version == requestedVersion {
				target = v
				break
			}
		}
		if target == nil {
			RespondError(c, http.StatusNotFound, "VERSION_NOT_FOUND",
				fmt.Sprintf("version %s not found for package %s", requestedVersion, pkgID))
			return
		}
	} else {
		target = pickLatestVersion(versions)
	}

	if err := validateMarketplaceIdentity(pkgID, target.Version); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_PACKAGE_IDENTITY", err.Error())
		return
	}

	if target.FilePath == "" {
		RespondError(c, http.StatusNotFound, "NO_FILE", "package ZIP file path is empty")
		return
	}
	if _, err := os.Stat(target.FilePath); err != nil {
		RespondError(c, http.StatusNotFound, "FILE_MISSING",
			"package ZIP file not found on disk")
		return
	}
	filePath, err := resolveExistingPathWithin(h.dataDir, target.FilePath)
	if err != nil {
		RespondError(c, http.StatusNotFound, "FILE_PATH_INVALID", err.Error())
		return
	}

	fileName := fmt.Sprintf("%s_%s.zip", pkgID, target.Version)
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", fileName))
	c.File(filePath)
}

// MarketplaceSyncRequest 同步请求
type MarketplaceSyncRequest struct {
	// RemoteURL 远程注册表地址（可选，覆盖环境变量 RAVEN_MARKETPLACE_URL）
	RemoteURL string `json:"remote_url,omitempty"`
	// PkgIDs 仅同步指定的 pkg_id 列表（可选，为空则同步远程索引中的全部包）
	PkgIDs []string `json:"pkg_ids,omitempty"`
	// Force 是否强制重新拉取已存在的版本
	Force bool `json:"force,omitempty"`
}

// Sync 从远程注册表同步场景包
//
// 远程注册表需实现以下契约（best-effort，远程不可达时返回 503 但不影响本地）：
//   - GET  /api/v1/marketplace/packages         → 返回 {items: [{pkg_id, version, ...}]}
//   - GET  /api/v1/marketplace/packages/:pkgId/download → 返回 ZIP 文件
//
// 远程地址通过 RAVEN_MARKETPLACE_URL 环境变量配置，默认空（不同步）。
//
// @Summary Sync packages from remote registry
// @Tags marketplace
// @Accept json
// @Produce json
// @Param body body MarketplaceSyncRequest false "Sync options"
// @Success 200 {object} object
// @Failure 503 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/marketplace/sync [post]
func (h *MarketplaceHandler) Sync(c *gin.Context) {
	remoteURL := strings.TrimSpace(os.Getenv("RAVEN_MARKETPLACE_URL"))

	var req MarketplaceSyncRequest
	if err := c.ShouldBindJSON(&req); err == nil && req.RemoteURL != "" {
		remoteURL = strings.TrimRight(req.RemoteURL, "/")
	}

	if remoteURL == "" {
		RespondError(c, http.StatusServiceUnavailable, "NO_REMOTE",
			"marketplace sync is disabled: set RAVEN_MARKETPLACE_URL environment variable or pass remote_url in request body")
		return
	}

	parsedRemoteURL, err := neturl.Parse(remoteURL)
	if err != nil || (parsedRemoteURL.Scheme != "http" && parsedRemoteURL.Scheme != "https") ||
		parsedRemoteURL.Host == "" || parsedRemoteURL.RawQuery != "" || parsedRemoteURL.Fragment != "" {
		RespondError(c, http.StatusBadRequest, "INVALID_REMOTE_URL",
			"remote_url must be an HTTP(S) registry base URL without query or fragment")
		return
	}

	// 1. 拉取远程索引
	if err := validateMarketplaceRemoteURL(c.Request.Context(), remoteURL); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REMOTE_URL", err.Error())
		return
	}
	remotePackages, err := fetchRemoteIndex(c.Request.Context(), remoteURL)
	if err != nil {
		RespondError(c, http.StatusBadGateway, "REMOTE_UNREACHABLE",
			fmt.Sprintf("failed to fetch remote index: %v", err))
		return
	}

	// 按 pkg_id 过滤
	if len(req.PkgIDs) > 0 {
		wanted := make(map[string]bool, len(req.PkgIDs))
		for _, id := range req.PkgIDs {
			wanted[id] = true
		}
		filtered := make([]MarketplacePackageSummary, 0, len(remotePackages))
		for _, p := range remotePackages {
			if wanted[p.PkgID] {
				filtered = append(filtered, p)
			}
		}
		remotePackages = filtered
	}

	for _, remotePackage := range remotePackages {
		if err := validateMarketplaceIdentity(remotePackage.PkgID, remotePackage.Version); err != nil {
			RespondError(c, http.StatusBadRequest, "INVALID_PACKAGE_IDENTITY", err.Error())
			return
		}
	}

	// 2. 逐个拉取并导入
	synced := make([]gin.H, 0, len(remotePackages))
	syncedCount := 0
	failedCount := 0
	for _, rp := range remotePackages {
		// 检查本地是否已存在该版本
		existing, _ := h.store.GetScenePackageByPkgID(c.Request.Context(), rp.PkgID, rp.Version)
		if existing != nil && !req.Force {
			synced = append(synced, gin.H{
				"pkg_id":  rp.PkgID,
				"version": rp.Version,
				"status":  "already_exists",
			})
			continue
		}

		// 下载远程 ZIP
		zipData, dlErr := fetchRemotePackage(c.Request.Context(), remoteURL, rp.PkgID, rp.Version)
		if dlErr != nil {
			failedCount++
			synced = append(synced, gin.H{
				"pkg_id":  rp.PkgID,
				"version": rp.Version,
				"status":  "failed",
				"error":   dlErr.Error(),
			})
			continue
		}

		// 保存到数据目录并导入
		importErr := h.importSyncedPackage(c.Request.Context(), zipData, rp)
		if importErr != nil {
			failedCount++
			synced = append(synced, gin.H{
				"pkg_id":  rp.PkgID,
				"version": rp.Version,
				"status":  "failed",
				"error":   importErr.Error(),
			})
			continue
		}

		syncedCount++
		synced = append(synced, gin.H{
			"pkg_id":  rp.PkgID,
			"version": rp.Version,
			"status":  "synced",
		})
	}

	RespondOK(c, gin.H{
		"remote_url": remoteURL,
		"total":      len(remotePackages),
		"synced":     syncedCount,
		"failed":     failedCount,
		"skipped":    len(remotePackages) - syncedCount - failedCount,
		"details":    synced,
	})
}

// importSyncedPackage 将远程下载的 ZIP 导入本地存储
func (h *MarketplaceHandler) importSyncedPackage(ctx context.Context, zipData []byte, summary MarketplacePackageSummary) error {
	// 保存 ZIP 到数据目录
	pkgDir := filepath.Join(h.dataDir, "scene-packages")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		return fmt.Errorf("create pkg dir: %w", err)
	}
	pkgFileName := fmt.Sprintf("%s_%s.zip", summary.PkgID, summary.Version)
	pkgFilePath, err := prepareWritePathWithin(pkgDir, filepath.Join(pkgDir, pkgFileName))
	if err != nil {
		return err
	}
	if err := os.WriteFile(pkgFilePath, zipData, 0644); err != nil {
		return fmt.Errorf("write zip: %w", err)
	}

	// 计算 checksum
	checksum, err := computeChecksumBytes(zipData)
	if err != nil {
		return fmt.Errorf("compute checksum: %w", err)
	}

	// 解析 manifest（从 ZIP 中提取）
	manifestData, err := extractManifestFromBytes(zipData)
	if err != nil {
		return fmt.Errorf("extract manifest: %w", err)
	}
	validation, err := scenario.NewManifestValidator(h.store).ValidateManifest(ctx, manifestData)
	if err != nil {
		return fmt.Errorf("validate manifest: %w", err)
	}
	if !validation.Valid {
		return fmt.Errorf("invalid manifest: %s", strings.Join(validation.Errors, "; "))
	}
	var manifest scenario.Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return fmt.Errorf("decode manifest: %w", err)
	}
	if manifest.PkgID != summary.PkgID || manifest.Version != summary.Version {
		return fmt.Errorf("manifest identity %s@%s does not match remote summary %s@%s",
			manifest.PkgID, manifest.Version, summary.PkgID, summary.Version)
	}

	// 创建记录
	now := time.Now()
	pkgRecord := &model.ScenePackageRecord{
		ID:            generatePkgID(),
		PkgID:         summary.PkgID,
		Name:          manifest.Name,
		Version:       summary.Version,
		SchemaVersion: summary.SchemaVersion,
		Description:   manifest.Description,
		Category:      manifest.Category,
		Thumbnail:     manifest.Thumbnail,
		Author:        manifest.Author,
		Tags:          manifest.Tags,
		Manifest:      manifestData,
		Status:        "imported",
		FilePath:      pkgFilePath,
		Checksum:      checksum,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := h.store.SaveScenePackage(ctx, pkgRecord); err != nil {
		os.Remove(pkgFilePath)
		return fmt.Errorf("save record: %w", err)
	}

	return nil
}

// ─── 辅助函数 ─────────────────────────────────────────────────────────────

// pickLatestVersion 从版本列表中选择最新版本（semver 比较，非 semver 按字符串序回退）
func pickLatestVersion(versions []*model.ScenePackageRecord) *model.ScenePackageRecord {
	if len(versions) == 0 {
		return nil
	}
	latest := versions[0]
	for _, v := range versions[1:] {
		if compareSemverOrString(v.Version, latest.Version) > 0 {
			latest = v
		}
	}
	return latest
}

// compareSemverOrString 比较 semver 版本，非 semver 时按字符串序回退
// 返回: 1 if a > b, -1 if a < b, 0 if equal
func compareSemverOrString(a, b string) int {
	am, ai, ap, okA := parseSimpleSemver(a)
	bm, bi, bp, okB := parseSimpleSemver(b)
	if okA && okB {
		if am != bm {
			if am > bm {
				return 1
			}
			return -1
		}
		if ai != bi {
			if ai > bi {
				return 1
			}
			return -1
		}
		if ap != bp {
			if ap > bp {
				return 1
			}
			return -1
		}
		return 0
	}
	// 非 semver 回退到字符串比较
	if a > b {
		return 1
	}
	if a < b {
		return -1
	}
	return 0
}

// parseSimpleSemver 解析 "major.minor.patch" 格式，返回各部分和是否成功
func parseSimpleSemver(v string) (major, minor, patch int, ok bool) {
	v = strings.TrimPrefix(v, "v")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	// 去除预发布后缀（如 1.0.0-rc1 → 1.0.0）
	for i, p := range parts {
		if idx := strings.IndexAny(p, "-+"); idx >= 0 {
			parts[i] = p[:idx]
		}
	}
	m, ok1 := atoiSafe(parts[0])
	min, ok2 := atoiSafe(parts[1])
	pat, ok3 := atoiSafe(parts[2])
	if !ok1 || !ok2 || !ok3 {
		return 0, 0, 0, false
	}
	return m, min, pat, true
}

// atoiSafe 安全的字符串转整数
func atoiSafe(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	result := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
		result = result*10 + int(c-'0')
	}
	return result, true
}

// computeChecksumBytes 计算字节数组的 SHA256
func computeChecksumBytes(data []byte) (string, error) {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

// extractManifestFromBytes 从 ZIP 字节数据中提取 manifest.json
func extractManifestFromBytes(zipData []byte) (json.RawMessage, error) {
	reader, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}

	for _, f := range reader.File {
		base := filepath.Base(f.Name)
		if base != "manifest.json" {
			continue
		}
		if f.UncompressedSize64 > maxManifestSize {
			return nil, fmt.Errorf("manifest.json exceeds %dKB limit", maxManifestSize/1024)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open manifest.json: %w", err)
		}
		defer rc.Close()
		data, err := io.ReadAll(io.LimitReader(rc, maxManifestSize+1))
		if err != nil {
			return nil, fmt.Errorf("read manifest.json: %w", err)
		}
		if len(data) > maxManifestSize {
			return nil, fmt.Errorf("manifest.json exceeds %dKB limit", maxManifestSize/1024)
		}
		return json.RawMessage(data), nil
	}
	return nil, fmt.Errorf("manifest.json not found in zip")
}

// maxErrorBodySize 限制错误响应体读取长度。
// 错误分支同样面对不可信远端：无限制 io.ReadAll 会被超大/无限响应体拖垮内存（GO-18）。
const maxErrorBodySize = 8 * 1024

// readErrorBody 读取错误响应体（限长），用于诊断信息。
func readErrorBody(body io.Reader) string {
	data, err := io.ReadAll(io.LimitReader(body, maxErrorBodySize))
	if err != nil {
		return ""
	}
	return string(data)
}

// fetchRemoteIndex 从远程注册表拉取包索引
func fetchRemoteIndex(ctx context.Context, remoteURL string) ([]MarketplacePackageSummary, error) {
	url := fmt.Sprintf("%s/api/v1/marketplace/packages", remoteURL)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := marketplaceJSONClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote returned %d: %s", resp.StatusCode, readErrorBody(resp.Body))
	}

	var result struct {
		Success bool `json:"success"`
		Data    struct {
			Items []MarketplacePackageSummary `json:"items"`
		} `json:"data"`
		// 兼容非包装格式
		Items []MarketplacePackageSummary `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(result.Data.Items) > 0 {
		return result.Data.Items, nil
	}
	return result.Items, nil
}

// fetchRemotePackage 从远程注册表下载指定包的 ZIP
func fetchRemotePackage(ctx context.Context, remoteURL, pkgID, version string) ([]byte, error) {
	url := fmt.Sprintf("%s/api/v1/marketplace/packages/%s/download?version=%s", remoteURL, pkgID, version)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/zip")

	resp, err := marketplaceZIPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote returned %d: %s", resp.StatusCode, readErrorBody(resp.Body))
	}

	// 限制最大 100MB
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxZipSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxZipSize {
		return nil, fmt.Errorf("package exceeds %dMB limit", maxZipSize/1024/1024)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty response")
	}
	return data, nil
}

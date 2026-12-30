package api

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/DavidSche/raven-go/internal/integration"
	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/simulation"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	maxZipSize      = 100 * 1024 * 1024 // 100MB
	maxFileCount    = 50
	maxManifestSize = 1 * 1024 * 1024 // 1MB
)

// ScenePackageHandler 场景包 API Handler
type ScenePackageHandler struct {
	store          store.Store
	validator      *scenario.ManifestValidator
	instantiator   *scenario.Instantiator
	exporter       *scenario.Exporter
	scenarioMgr    *scenario.Manager
	integrationMgr *integration.Manager
	simulationSvc  *simulation.Service
	dataDir        string
	log            *zap.SugaredLogger
}

// NewScenePackageHandler 创建场景包 Handler
func NewScenePackageHandler(dataStore store.Store, scenarioMgr *scenario.Manager, integrationMgr *integration.Manager, dataDir string) *ScenePackageHandler {
	return &ScenePackageHandler{
		store:          dataStore,
		validator:      scenario.NewManifestValidator(dataStore),
		instantiator:   scenario.NewInstantiator(dataStore),
		exporter:       scenario.NewExporter(dataStore),
		scenarioMgr:    scenarioMgr,
		integrationMgr: integrationMgr,
		dataDir:        dataDir,
		log:            logger.With(zap.String("component", "scene_package_handler")),
	}
}

// SetSimulationService 注入仿真服务（P1-4 场景包测试框架使用）
// 在 router 初始化后调用，因为 simulationSvc 在 handler 之后创建。
func (h *ScenePackageHandler) SetSimulationService(svc *simulation.Service) {
	h.simulationSvc = svc
}

// List 列出已导入的场景包
// @Summary List scene packages
// @Tags scene-package
// @Produce json
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages [get]
func (h *ScenePackageHandler) List(c *gin.Context) {
	pkgs, err := h.store.ListScenePackages(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_FAILED", err.Error())
		return
	}
	if pkgs == nil {
		pkgs = []*model.ScenePackageRecord{}
	}
	RespondOK(c, gin.H{"items": pkgs})
}

// Get 获取单个场景包详情
// @Produce json
// @Summary Get scene package
// @Tags scene-package
// @Param id path string true "Scene package ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id} [get]
func (h *ScenePackageHandler) Get(c *gin.Context) {
	id := c.Param("id")
	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("scene package %s not found", id))
		return
	}

	// 计算实例统计：查询包含 "from_package:{pkg_id}" tag 的 Scenario 数量
	instanceCount := h.getInstanceCount(c, pkg.PkgID)

	RespondOK(c, gin.H{
		"id":             pkg.ID,
		"pkg_id":         pkg.PkgID,
		"name":           pkg.Name,
		"version":        pkg.Version,
		"schema_version": pkg.SchemaVersion,
		"description":    pkg.Description,
		"author":         pkg.Author,
		"tags":           pkg.Tags,
		"manifest":       pkg.Manifest,
		"status":         pkg.Status,
		"file_path":      pkg.FilePath,
		"checksum":       pkg.Checksum,
		"instance_count": instanceCount,
		"created_at":     pkg.CreatedAt,
		"updated_at":     pkg.UpdatedAt,
	})
}

// UpdateStatus 更新场景包状态
// @Accept json
// @Produce json
// @Summary Update a Status
// @Tags scene-package
// @Param id path string true "Scene package ID"
// @Success 200 {object} object
// @Failure 400 {object} APIError
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/status [put]
func (h *ScenePackageHandler) UpdateStatus(c *gin.Context) {
	id := c.Param("id")

	var req struct {
		Status string `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	// 只允许 imported ↔ disabled 切换
	if req.Status != "imported" && req.Status != "disabled" {
		RespondError(c, http.StatusBadRequest, "INVALID_STATUS", "only 'imported' and 'disabled' status are allowed")
		return
	}

	// 检查场景包是否存在
	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("scene package %s not found", id))
		return
	}

	if pkg.Status == req.Status {
		RespondOK(c, gin.H{"id": pkg.ID, "status": pkg.Status})
		return
	}

	if err := h.store.PatchScenePackageStatus(c.Request.Context(), id, req.Status); err != nil {
		RespondError(c, http.StatusInternalServerError, "UPDATE_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"id": id, "status": req.Status})
}

// Delete 删除场景包
// @Produce json
// @Summary Delete scene package
// @Tags scene-package
// @Param id path string true "Scene package ID"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id} [delete]
func (h *ScenePackageHandler) Delete(c *gin.Context) {
	id := c.Param("id")

	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND", fmt.Sprintf("scene package %s not found", id))
		return
	}

	// 删除 ZIP 文件
	if pkg.FilePath != "" {
		os.Remove(pkg.FilePath)
	}

	// 删除数据库记录
	if err := h.store.DeleteScenePackage(c.Request.Context(), id); err != nil {
		RespondError(c, http.StatusInternalServerError, "DELETE_FAILED", err.Error())
		return
	}

	RespondOK(c, gin.H{"message": "deleted"})
}

// Export 从现有 Scenario 导出为场景包 ZIP
// @Accept json
// @Produce json
// @Summary Export scenario
// @Tags scene-package
// @Param id path string true "Scenario ID"
// @Param body body scenario.ExportOptions false "Export options (optional)"
// @Success 200 {file} binary "ZIP file"
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scenarios/{id}/export [post]
func (h *ScenePackageHandler) Export(c *gin.Context) {
	scenarioID := c.Param("id")

	var opts scenario.ExportOptions
	if err := c.ShouldBindJSON(&opts); err != nil {
		// 请求体可选，忽略解析错误
		opts = scenario.ExportOptions{}
	}

	zipData, err := h.exporter.ExportScenario(c.Request.Context(), scenarioID, &opts)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "EXPORT_FAILED", err.Error())
		return
	}

	pkgID := opts.PkgID
	if pkgID == "" {
		pkgID = "exported"
	}
	fileName := fmt.Sprintf("%s.zip", pkgID)

	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", fileName))
	c.Data(http.StatusOK, "application/zip", zipData)
}

// getInstanceCount 获取场景包的实例数量
func (h *ScenePackageHandler) getInstanceCount(c *gin.Context, pkgID string) int {
	scenarios, err := h.store.ListScenarios(c.Request.Context())
	if err != nil {
		return 0
	}
	count := 0
	tag := "from_package:" + pkgID
	for _, sc := range scenarios {
		for _, t := range sc.Tags {
			if t == tag {
				count++
				break
			}
		}
	}
	return count
}

// Import 导入场景包
// @Accept multipart/form-data
// @Produce json
// @Summary Import scene package
// @Tags scene-package
// @Param file formData file true "ZIP file"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 409 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/import [post]
func (h *ScenePackageHandler) Import(c *gin.Context) {
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "missing file field")
		return
	}
	defer file.Close()

	if header.Size > maxZipSize {
		RespondError(c, http.StatusBadRequest, "FILE_TOO_LARGE", fmt.Sprintf("zip file exceeds %dMB limit", maxZipSize/(1024*1024)))
		return
	}

	// 保存到临时文件
	tmpDir := os.TempDir()
	tmpPath := filepath.Join(tmpDir, fmt.Sprintf("scene_pkg_%d.zip", time.Now().UnixMilli()))
	defer os.Remove(tmpPath)

	dst, err := os.Create(tmpPath)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "CREATE_TMP_FAILED", err.Error())
		return
	}
	if _, err := io.Copy(dst, file); err != nil {
		dst.Close()
		RespondError(c, http.StatusInternalServerError, "SAVE_TMP_FAILED", err.Error())
		return
	}
	dst.Close()

	// 计算 checksum
	checksum, err := h.computeChecksum(tmpPath)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "CHECKSUM_FAILED", err.Error())
		return
	}

	// 读取并校验 ZIP
	manifestData, err := h.extractManifest(tmpPath)
	if err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_ZIP", err.Error())
		return
	}

	// 校验 manifest
	result, err := h.validator.ValidateManifest(c.Request.Context(), manifestData)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "VALIDATE_FAILED", err.Error())
		return
	}
	if !result.Valid {
		RespondError(c, http.StatusBadRequest, "MANIFEST_INVALID", fmt.Sprintf("manifest validation failed: %v", result.Errors))
		return
	}

	// 解析 manifest 获取元数据
	var manifest scenario.Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		RespondError(c, http.StatusBadRequest, "MANIFEST_PARSE_FAILED", err.Error())
		return
	}

	// 幂等性检查：同一 pkg_id + version 已存在则返回已有记录
	existing, err := h.store.GetScenePackageByPkgID(c.Request.Context(), manifest.PkgID, manifest.Version)
	if err == nil && existing != nil {
		RespondError(c, http.StatusConflict, "ALREADY_EXISTS", fmt.Sprintf("scene package %s@%s already imported", manifest.PkgID, manifest.Version))
		return
	}

	// 保存 ZIP 到数据目录
	pkgDir := filepath.Join(h.dataDir, "scene-packages")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}
	pkgFileName := fmt.Sprintf("%s_%s.zip", manifest.PkgID, manifest.Version)
	pkgFilePath := filepath.Join(pkgDir, pkgFileName)
	if err := copyFile(tmpPath, pkgFilePath); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	// 创建记录
	now := time.Now()
	pkgRecord := &model.ScenePackageRecord{
		ID:            generatePkgID(),
		PkgID:         manifest.PkgID,
		Name:          manifest.Name,
		Version:       manifest.Version,
		SchemaVersion: manifest.SchemaVersion,
		Description:   manifest.Description,
		Author:        "", // 从 manifest 扩展字段提取（如有）
		Tags:          nil,
		Manifest:      json.RawMessage(manifestData),
		Status:        "imported",
		FilePath:      pkgFilePath,
		Checksum:      checksum,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	// 从 manifest 原始 JSON 提取 author 和 tags
	var rawManifest map[string]any
	if json.Unmarshal(manifestData, &rawManifest) == nil {
		if a, ok := rawManifest["author"].(string); ok {
			pkgRecord.Author = a
		}
		if t, ok := rawManifest["tags"].([]any); ok {
			for _, v := range t {
				if s, ok := v.(string); ok {
					pkgRecord.Tags = append(pkgRecord.Tags, s)
				}
			}
		}
	}

	if err := h.store.SaveScenePackage(c.Request.Context(), pkgRecord); err != nil {
		os.Remove(pkgFilePath)
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	RespondCreated(c, pkgRecord)
}

// Create 从 Manifest JSON 直接创建场景包（P2 无代码场景编辑器使用）
//
// 与 Import 不同：Import 接收 ZIP 文件，Create 接收原始 Manifest JSON body，
// 服务端负责打包为 ZIP 并落盘。这样前端无代码编辑器无需在浏览器中打包 ZIP。
//
// @Accept json
// @Produce json
// @Summary Create scene package from manifest
// @Tags scene-package
// @Param body body object true "Manifest JSON"
// @Success 201 {object} model.ScenePackageRecord
// @Failure 400 {object} APIError
// @Failure 409 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/create [post]
func (h *ScenePackageHandler) Create(c *gin.Context) {
	manifestData, err := io.ReadAll(io.LimitReader(c.Request.Body, maxManifestSize))
	if err != nil {
		RespondError(c, http.StatusBadRequest, "READ_BODY_FAILED", err.Error())
		return
	}
	if len(manifestData) == 0 {
		RespondError(c, http.StatusBadRequest, "EMPTY_MANIFEST", "manifest body is empty")
		return
	}

	// 1. 校验 manifest
	result, err := h.validator.ValidateManifest(c.Request.Context(), manifestData)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "VALIDATE_FAILED", err.Error())
		return
	}
	if !result.Valid {
		RespondError(c, http.StatusBadRequest, "MANIFEST_INVALID", fmt.Sprintf("manifest validation failed: %v", result.Errors))
		return
	}

	// 2. 解析 manifest 获取元数据
	var manifest scenario.Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		RespondError(c, http.StatusBadRequest, "MANIFEST_PARSE_FAILED", err.Error())
		return
	}

	// 3. 幂等性检查：同一 pkg_id + version 已存在则返回 409
	existing, err := h.store.GetScenePackageByPkgID(c.Request.Context(), manifest.PkgID, manifest.Version)
	if err == nil && existing != nil {
		RespondError(c, http.StatusConflict, "ALREADY_EXISTS", fmt.Sprintf("scene package %s@%s already imported", manifest.PkgID, manifest.Version))
		return
	}

	// 4. 在内存中打包为 ZIP（仅含 manifest.json）
	var zipBuf bytes.Buffer
	zipW := zip.NewWriter(&zipBuf)
	manifestEntry, err := zipW.Create("manifest.json")
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "ZIP_CREATE_FAILED", err.Error())
		return
	}
	if _, err := manifestEntry.Write(manifestData); err != nil {
		RespondError(c, http.StatusInternalServerError, "ZIP_WRITE_FAILED", err.Error())
		return
	}
	if err := zipW.Close(); err != nil {
		RespondError(c, http.StatusInternalServerError, "ZIP_CLOSE_FAILED", err.Error())
		return
	}

	// 5. 计算 checksum
	checksum := fmt.Sprintf("%x", sha256.Sum256(manifestData))

	// 6. 保存 ZIP 到数据目录
	pkgDir := filepath.Join(h.dataDir, "scene-packages")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}
	pkgFileName := fmt.Sprintf("%s_%s.zip", manifest.PkgID, manifest.Version)
	pkgFilePath := filepath.Join(pkgDir, pkgFileName)
	if err := os.WriteFile(pkgFilePath, zipBuf.Bytes(), 0644); err != nil {
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	// 7. 创建记录
	now := time.Now()
	pkgRecord := &model.ScenePackageRecord{
		ID:            generatePkgID(),
		PkgID:         manifest.PkgID,
		Name:          manifest.Name,
		Version:       manifest.Version,
		SchemaVersion: manifest.SchemaVersion,
		Description:   manifest.Description,
		Author:        "",
		Tags:          nil,
		Manifest:      json.RawMessage(manifestData),
		Status:        "imported",
		FilePath:      pkgFilePath,
		Checksum:      checksum,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	// 从 manifest 原始 JSON 提取 author/tags/category
	var rawManifest map[string]any
	if json.Unmarshal(manifestData, &rawManifest) == nil {
		if a, ok := rawManifest["author"].(string); ok {
			pkgRecord.Author = a
		}
		if t, ok := rawManifest["tags"].([]any); ok {
			for _, v := range t {
				if s, ok := v.(string); ok {
					pkgRecord.Tags = append(pkgRecord.Tags, s)
				}
			}
		}
	}

	if err := h.store.SaveScenePackage(c.Request.Context(), pkgRecord); err != nil {
		os.Remove(pkgFilePath)
		RespondError(c, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}

	RespondCreated(c, pkgRecord)
}

// Instantiate 实例化场景包
// @Accept json
// @Produce json
// @Summary Instantiate
// @Tags scene-package
// @Param id path string true "Scene package ID"
// @Param body body scenario.InstantiationParams true "Instantiation params"
// @Success 201 {object} object
// @Failure 400 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/instantiate [post]
func (h *ScenePackageHandler) Instantiate(c *gin.Context) {
	packageID := c.Param("id")

	var req scenario.InstantiationParams
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	sc, err := h.instantiator.InstantiateFromPackage(c.Request.Context(), packageID, &req)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "INSTANTIATE_FAILED", err.Error())
		return
	}

	deployed := false
	if req.AutoDeploy {
		if deployErr := h.scenarioMgr.DeployScenario(c.Request.Context(), sc.ID); deployErr != nil {
			// 实例化成功但部署失败，返回场景信息但标记部署失败
			RespondOK(c, gin.H{
				"scenario_id":   sc.ID,
				"scenario_name": sc.Name,
				"deployed":      false,
				"deploy_error":  deployErr.Error(),
			})
			return
		}
		deployed = true
	}

	RespondCreated(c, gin.H{
		"scenario_id":   sc.ID,
		"scenario_name": sc.Name,
		"deployed":      deployed,
	})
}

// extractManifest 从 ZIP 中提取 manifest.json
func (h *ScenePackageHandler) extractManifest(zipPath string) ([]byte, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	defer r.Close()

	fileCount := 0
	var manifestData []byte

	for _, f := range r.File {
		fileCount++
		if fileCount > maxFileCount {
			return nil, fmt.Errorf("zip contains more than %d files", maxFileCount)
		}

		// 路径安全校验
		cleanName, ok := scenario.SanitizeZipPath(f.Name)
		if !ok {
			return nil, fmt.Errorf("unsafe path in zip: %s", f.Name)
		}

		if filepath.Base(cleanName) != "manifest.json" {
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

		manifestData, err = io.ReadAll(rc)
		if err != nil {
			return nil, fmt.Errorf("read manifest.json: %w", err)
		}
	}

	if manifestData == nil {
		return nil, fmt.Errorf("manifest.json not found in zip")
	}

	return manifestData, nil
}

// computeChecksum 计算文件 SHA256
func (h *ScenePackageHandler) computeChecksum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// generatePkgID 生成场景包 ID
func generatePkgID() string {
	return fmt.Sprintf("sp_%d", time.Now().UnixMilli())
}

// copyFile 复制文件
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

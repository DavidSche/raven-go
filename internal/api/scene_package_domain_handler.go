package api

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/DavidSche/raven-go/internal/scenario"
	"github.com/DavidSche/raven-go/internal/store/model"

	"github.com/gin-gonic/gin"
)

// ──────────────────────────────────────────────────────────────────────────
// P1-1: 场景包版本管理与回滚
// ──────────────────────────────────────────────────────────────────────────

// ListVersions 列出指定 pkg_id 的所有版本
// @Summary List scene package versions
// @Tags scene-package
// @Produce json
// @Param pkgId path string true "Package ID"
// @Success 200 {object} object
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/versions/{pkgId} [get]
func (h *ScenePackageHandler) ListVersions(c *gin.Context) {
	pkgID := c.Param("pkgId")
	versions, err := h.store.ListScenePackageVersions(c.Request.Context(), pkgID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_VERSIONS_FAILED", err.Error())
		return
	}
	if versions == nil {
		versions = []*model.ScenePackageRecord{}
	}

	// 构建版本摘要（不含完整 manifest，减少传输量）
	summaries := make([]gin.H, 0, len(versions))
	for _, v := range versions {
		summaries = append(summaries, gin.H{
			"id":         v.ID,
			"version":    v.Version,
			"status":     v.Status,
			"checksum":   v.Checksum,
			"is_builtin": v.IsBuiltin,
			"created_at": v.CreatedAt,
			"updated_at": v.UpdatedAt,
		})
	}

	RespondOK(c, gin.H{
		"pkg_id":   pkgID,
		"versions": summaries,
		"total":    len(summaries),
	})
}

// Rollback 回滚到指定版本
//
// 回滚语义：
//  1. 将同 pkg_id 的所有其他版本状态设为 "deprecated"
//  2. 将目标版本状态设为 "active"
//  3. 返回激活的版本记录
//
// 注意：回滚不影响已实例化的 Scenario，仅影响后续实例化使用的默认版本。
// @Summary Rollback to a specific version
// @Tags scene-package
// @Produce json
// @Param id path string true "Scene package record ID (target version)"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/rollback [post]
func (h *ScenePackageHandler) Rollback(c *gin.Context) {
	id := c.Param("id")

	// 1. 获取目标版本
	target, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND",
			fmt.Sprintf("scene package %s not found", id))
		return
	}

	// 2. 获取同 pkg_id 的所有版本
	versions, err := h.store.ListScenePackageVersions(c.Request.Context(), target.PkgID)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, "LIST_VERSIONS_FAILED", err.Error())
		return
	}

	// 3. 将其他版本设为 deprecated，目标版本设为 active
	for _, v := range versions {
		if v.ID == id {
			continue // 跳过目标版本
		}
		if v.Status == "active" || v.Status == "imported" {
			if err := h.store.PatchScenePackageStatus(c.Request.Context(), v.ID, "deprecated"); err != nil {
				RespondError(c, http.StatusInternalServerError, "ROLLBACK_FAILED",
					fmt.Sprintf("failed to deprecate version %s: %v", v.Version, err))
				return
			}
		}
	}

	// 4. 激活目标版本
	if err := h.store.PatchScenePackageStatus(c.Request.Context(), id, "active"); err != nil {
		RespondError(c, http.StatusInternalServerError, "ROLLBACK_FAILED",
			fmt.Sprintf("failed to activate version %s: %v", target.Version, err))
		return
	}

	RespondOK(c, gin.H{
		"message":    fmt.Sprintf("rolled back to version %s", target.Version),
		"pkg_id":     target.PkgID,
		"version":    target.Version,
		"id":         target.ID,
		"status":     "active",
		"deprecated": len(versions) - 1,
	})
}

// ──────────────────────────────────────────────────────────────────────────
// P1-2: 场景包签名验真
// ──────────────────────────────────────────────────────────────────────────

// VerifySignature 验证场景包签名
// @Summary Verify scene package signature
// @Tags scene-package
// @Accept json
// @Produce json
// @Param id path string true "Scene package ID"
// @Param body body object true "Public key (PEM)"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/verify [post]
func (h *ScenePackageHandler) VerifySignature(c *gin.Context) {
	id := c.Param("id")

	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND",
			fmt.Sprintf("scene package %s not found", id))
		return
	}

	var req struct {
		PublicKeyPEM string `json:"public_key_pem" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	hasSig := scenario.HasSignature(pkg.Manifest)
	if !hasSig {
		RespondOK(c, gin.H{
			"verified":      false,
			"has_signature": false,
			"message":       "manifest does not contain a signature field",
		})
		return
	}

	verified, verifyErr := scenario.VerifyPackageSignature(pkg.Manifest, req.PublicKeyPEM)
	if verifyErr != nil {
		RespondError(c, http.StatusInternalServerError, "VERIFY_FAILED", verifyErr.Error())
		return
	}

	// 解析签名元数据
	var manifestRaw map[string]json.RawMessage
	if err := json.Unmarshal(pkg.Manifest, &manifestRaw); err != nil {
		RespondError(c, http.StatusInternalServerError, "VERIFY_FAILED", err.Error())
		return
	}
	var sigInfo scenario.PackageSignature
	if sigRaw, ok := manifestRaw["signature"]; ok {
		if err := json.Unmarshal(sigRaw, &sigInfo); err != nil {
			RespondError(c, http.StatusInternalServerError, "VERIFY_FAILED", err.Error())
			return
		}
	}

	RespondOK(c, gin.H{
		"verified":      verified,
		"has_signature": true,
		"signature":     sigInfo,
	})
}

// ──────────────────────────────────────────────────────────────────────────
// P1-3: 场景包与 Integration Driver 打通
// ──────────────────────────────────────────────────────────────────────────

// BindIntegrations 将场景包声明的 Integration Contract 绑定到 Integration Manager
//
// 请求体：
//
//	{
//	  "bindings": {
//	    "alert_webhook": {
//	      "url": "https://example.com/webhook",
//	      "secret": "xxx"
//	    }
//	  }
//	}
//
// 其中 "alert_webhook" 对应 manifest.integrations[].key，
// binding 的内容会合并到 config_template 中替换占位符。
//
// @Summary Bind scene package integrations
// @Tags scene-package
// @Accept json
// @Produce json
// @Param id path string true "Scene package ID"
// @Param body body object true "Integration bindings"
// @Success 200 {object} object
// @Failure 404 {object} APIError
// @Failure 500 {object} APIError
// @Security BearerAuth
// @Router /api/v1/scene-packages/{id}/bind-integrations [post]
func (h *ScenePackageHandler) BindIntegrations(c *gin.Context) {
	if h.integrationMgr == nil {
		RespondError(c, http.StatusServiceUnavailable, "INTEGRATION_UNAVAILABLE",
			"integration manager is not initialized")
		return
	}

	id := c.Param("id")
	pkg, err := h.store.GetScenePackage(c.Request.Context(), id)
	if err != nil {
		RespondError(c, http.StatusNotFound, "NOT_FOUND",
			fmt.Sprintf("scene package %s not found", id))
		return
	}

	// 解析 Manifest v2.0（含 integrations 字段）
	var manifestV2 scenario.ManifestV2
	if err := json.Unmarshal(pkg.Manifest, &manifestV2); err != nil {
		RespondError(c, http.StatusBadRequest, "MANIFEST_PARSE_FAILED",
			fmt.Sprintf("failed to parse manifest as v2: %v", err))
		return
	}

	if len(manifestV2.Integrations) == 0 {
		RespondOK(c, gin.H{
			"bound":   0,
			"message": "manifest does not declare any integrations",
		})
		return
	}

	var req struct {
		Bindings map[string]map[string]any `json:"bindings"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if req.Bindings == nil {
		req.Bindings = map[string]map[string]any{}
	}

	// 为每个 IntegrationContract 创建 Integration 记录
	created := make([]gin.H, 0, len(manifestV2.Integrations))
	boundCount := 0
	for _, contract := range manifestV2.Integrations {
		// 合并 config_template 与用户提供的 bindings
		config := mergeIntegrationConfig(contract.ConfigTemplate, req.Bindings[contract.Key])

		integrationID := fmt.Sprintf("%s_%s_%s", pkg.PkgID, contract.Key, contract.Driver)
		integrationRecord := &model.Integration{
			ID:     integrationID,
			Name:   fmt.Sprintf("%s - %s", pkg.Name, contract.Key),
			Type:   contract.Driver,
			Config: config,
			Status: "inactive",
		}

		if createErr := h.integrationMgr.Create(c.Request.Context(), integrationRecord); createErr != nil {
			// 检查是否已存在（幂等）
			if existing, getErr := h.integrationMgr.Get(c.Request.Context(), integrationID); getErr == nil && existing != nil {
				// 更新配置
				existing.Config = config
				status := "updated"
				if uerr := h.integrationMgr.Update(c.Request.Context(), existing); uerr != nil {
					h.log.Warnw("failed to update existing integration", "id", integrationID, "key", contract.Key, "error", uerr)
					status = "update_failed"
				}
				created = append(created, gin.H{
					"key":            contract.Key,
					"driver":         contract.Driver,
					"integration_id": integrationID,
					"status":         status,
				})
				boundCount++
				continue
			}
			created = append(created, gin.H{
				"key":    contract.Key,
				"driver": contract.Driver,
				"error":  createErr.Error(),
			})
			continue
		}

		created = append(created, gin.H{
			"key":            contract.Key,
			"driver":         contract.Driver,
			"integration_id": integrationID,
			"status":         "created",
		})
		boundCount++
	}

	RespondOK(c, gin.H{
		"bound":        boundCount,
		"total":        len(manifestV2.Integrations),
		"integrations": created,
	})
}

// mergeIntegrationConfig 合并 config_template 与用户提供的 binding 值
func mergeIntegrationConfig(template map[string]any, binding map[string]any) map[string]any {
	result := make(map[string]any)
	for k, v := range template {
		result[k] = v
	}
	for k, v := range binding {
		result[k] = v
	}
	return result
}

package inference

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
	"github.com/DavidSche/raven-go/pkg/logger"

	"go.uber.org/zap"
)

// SyncResult describes the outcome of a model directory sync operation.
type SyncResult struct {
	Scanned     int      `json:"scanned"`
	Added       int      `json:"added"`
	Skipped     int      `json:"skipped"`
	Errors      int      `json:"errors"`
	AddedKeys   []string `json:"added_keys,omitempty"`
	SkippedKeys []string `json:"skipped_keys,omitempty"`
	ErrorMsgs   []string `json:"error_msgs,omitempty"`
}

// rmpManifest is a minimal representation of the RMP manifest.json used by the scanner.
// It mirrors the fields needed for auto-registration; full parsing is done by raven-onnxruntime.
type rmpManifest struct {
	FormatVersion string            `json:"format_version"`
	ModelType     string            `json:"model_type"`
	ModelVersion  string            `json:"model_version"`
	Task          string            `json:"task"`
	Runtime       string            `json:"runtime"`
	InputSize     []int             `json:"input_size"`
	Labels        string            `json:"labels,omitempty"`
	SubModels     map[string]string `json:"sub_models"`
	Params        map[string]any    `json:"params,omitempty"`
}

// ModelScanner scans a directory for ONNX model files and RMP model packages, and auto-registers them.
type ModelScanner struct {
	inferenceMgr *Manager
	dataStore    store.Store
	config       *config.Config
	log          *zap.SugaredLogger
}

// NewModelScanner creates a new ModelScanner.
func NewModelScanner(inferenceMgr *Manager, dataStore store.Store, cfg *config.Config) *ModelScanner {
	return &ModelScanner{
		inferenceMgr: inferenceMgr,
		dataStore:    dataStore,
		config:       cfg,
		log:          logger.With(zap.String("component", "model_scanner")),
	}
}

// ScanAndSync scans the configured models directory and registers any new models found.
// It supports two model layouts:
//
//  1. RMP Model Package (directory with manifest.json):
//     models/sam3/manifest.json + *.onnx → one model, key="sam3"
//     models/grounded-sam2/manifest.json + *.onnx → one model, key="grounded-sam2"
//
//  2. Standalone ONNX file (no manifest):
//     models/yolo26n.onnx → one model, key="default" (well-known) or filename-based
//
// RMP directories take precedence: if a subdirectory contains manifest.json,
// its ONNX files are NOT individually registered.
func (s *ModelScanner) ScanAndSync(ctx context.Context) (*SyncResult, error) {
	modelsDir := s.config.AI.GetEffectiveModelsDir()
	result := &SyncResult{}

	// Resolve to absolute path for reliable walking
	absModelsDir, err := filepath.Abs(modelsDir)
	if err != nil {
		s.log.Warnw("failed to resolve models dir to absolute path, using as-is", "dir", modelsDir, "error", err)
		absModelsDir = modelsDir
	}

	// Resolve symlinks so filepath.Walk can traverse into the real directory
	evalModelsDir, err := filepath.EvalSymlinks(absModelsDir)
	if err != nil {
		s.log.Warnw("failed to evaluate symlinks for models dir, using absolute path", "dir", absModelsDir, "error", err)
		evalModelsDir = absModelsDir
	}

	// Check directory exists
	if _, err := os.Stat(evalModelsDir); os.IsNotExist(err) {
		return result, fmt.Errorf("models directory does not exist: %s (resolved: %s)", modelsDir, evalModelsDir)
	}
	s.log.Infow("model scan starting", "configured_dir", modelsDir, "resolved_dir", evalModelsDir)

	// Get existing model keys from DB
	existingModels, err := s.dataStore.ListModels(ctx)
	if err != nil {
		return result, fmt.Errorf("failed to list existing models: %w", err)
	}
	existingKeys := make(map[string]bool)
	for _, m := range existingModels {
		existingKeys[m.ID] = true
	}

	// Phase 1: Discover RMP directories and standalone ONNX files
	rmpDirs, standaloneOnnx, err := s.discoverModels(evalModelsDir)
	if err != nil {
		return result, fmt.Errorf("failed to discover models: %w", err)
	}

	result.Scanned = len(rmpDirs) + len(standaloneOnnx)
	s.log.Infow("model directory scan",
		"dir", evalModelsDir,
		"rmp_packages", len(rmpDirs),
		"standalone_onnx", len(standaloneOnnx),
		"existing", len(existingKeys),
	)

	// Phase 2: Register RMP model packages
	for _, rmpDir := range rmpDirs {
		modelKey := deriveRMPModelKey(evalModelsDir, rmpDir)

		if existingKeys[modelKey] {
			s.log.Infow("RMP model already registered, skipping", "key", modelKey, "path", rmpDir)
			result.Skipped++
			result.SkippedKeys = append(result.SkippedKeys, modelKey)
			continue
		}

		modelCfg := inferModelConfigFromRMPDir(rmpDir)
		s.registerModel(ctx, modelKey, &modelCfg, result)
	}

	// Phase 3: Register standalone ONNX files
	for _, fpath := range standaloneOnnx {
		modelKey := deriveModelKey(evalModelsDir, fpath)

		if existingKeys[modelKey] {
			// 已有模型：检查类型是否匹配，不匹配则更新
			record, err := s.dataStore.GetModel(ctx, modelKey)
			if err != nil || record == nil {
				s.log.Infow("model already registered but cannot fetch, skipping", "key", modelKey, "error", err)
				result.Skipped++
				result.SkippedKeys = append(result.SkippedKeys, modelKey)
				continue
			}
			autoCfg := inferModelConfigFromPath(fpath)
			if record.Type != autoCfg.Type {
				s.log.Warnw("model type mismatch, updating",
					"key", modelKey,
					"oldType", record.Type,
					"newType", autoCfg.Type,
				)
				record.Type = autoCfg.Type
				record.Task = autoCfg.Task
				record.Description = autoCfg.Description
				record.InputSize = autoCfg.InputSize
				record.NumClasses = autoCfg.NumClasses
				record.ConfThreshold = autoCfg.ConfThreshold
				record.IOUThreshold = autoCfg.IOUThreshold
				record.MaskThreshold = autoCfg.MaskThreshold
				record.Segmentation = autoCfg.Segmentation
				if err := s.dataStore.SaveModel(ctx, record); err != nil {
					s.log.Warnw("failed to update model type in DB", "key", modelKey, "error", err)
				} else {
					s.log.Infow("model type updated in DB (restart required to take effect)",
						"key", modelKey, "type", autoCfg.Type)
				}
			} else {
				s.log.Infow("model already registered, skipping", "key", modelKey, "path", fpath)
			}
			result.Skipped++
			result.SkippedKeys = append(result.SkippedKeys, modelKey)
			continue
		}

		modelCfg := inferModelConfigFromPath(fpath)
		s.registerModel(ctx, modelKey, &modelCfg, result)
	}

	s.log.Infow("model sync complete",
		"scanned", result.Scanned,
		"added", result.Added,
		"skipped", result.Skipped,
		"errors", result.Errors,
	)

	// Validate critical model keys availability
	s.validateCriticalModels(ctx)

	return result, nil
}

// discoverModels walks the models directory and classifies entries into:
// - rmpDirs: subdirectories containing manifest.json (RMP model packages)
// - standaloneOnnx: .onnx files NOT inside any RMP directory
func (s *ModelScanner) discoverModels(modelsDir string) (rmpDirs []string, standaloneOnnx []string, err error) {
	// First pass: find all RMP directories
	rmpDirSet := make(map[string]bool) // tracks directories that are RMP packages
	walkCount := 0

	err = filepath.Walk(modelsDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			s.log.Warnw("walk error", "path", path, "error", walkErr)
			return nil
		}
		walkCount++
		if info.IsDir() {
			return nil
		}
		if strings.EqualFold(info.Name(), "manifest.json") {
			dir := filepath.Dir(path)
			rmpDirs = append(rmpDirs, dir)
			rmpDirSet[dir] = true
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to walk models directory for RMP discovery: %w", err)
	}
	s.log.Infow("RMP discovery walk complete", "dir", modelsDir, "entries_walked", walkCount, "rmp_found", len(rmpDirs))

	// Second pass: find standalone ONNX files (not inside RMP directories)
	onnxCount := 0
	err = filepath.Walk(modelsDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(info.Name()), ".onnx") {
			return nil
		}
		onnxCount++
		// Skip ONNX files inside RMP directories
		dir := filepath.Dir(path)
		if rmpDirSet[dir] {
			s.log.Debugw("skipping ONNX inside RMP dir", "file", path, "rmpDir", dir)
			return nil
		}
		standaloneOnnx = append(standaloneOnnx, path)
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to walk models directory for standalone ONNX: %w", err)
	}
	s.log.Infow("ONNX discovery walk complete", "dir", modelsDir, "total_onnx", onnxCount, "standalone", len(standaloneOnnx))

	return rmpDirs, standaloneOnnx, nil
}

// registerModel handles the common logic of registering a model (engine creation + DB save).
func (s *ModelScanner) registerModel(ctx context.Context, modelKey string, modelCfg *config.ModelConfig, result *SyncResult) {
	isEnabled := isWellKnownModelKey(modelKey)

	if isEnabled {
		if s.inferenceMgr != nil {
			// 按 Task 统一路由：depth 模型走 RegisterDepthEngine，其余走检测 worker pool，
			// 避免两处维护深度/检测分支的重复逻辑。
			if err := s.inferenceMgr.RegisterModelByTask(modelKey, modelCfg); err != nil {
				s.log.Warnw("failed to load model during sync, skipping", "key", modelKey, "path", modelCfg.ModelPath, "error", err)
				result.Errors++
				result.ErrorMsgs = append(result.ErrorMsgs, fmt.Sprintf("%s: %s", modelKey, err.Error()))
				return
			}
		}
	}

	record := &model.ModelRecord{
		ID:            modelKey,
		Type:          modelCfg.Type,
		ModelPath:     modelCfg.ModelPath,
		NumThreads:    modelCfg.NumThreads,
		ConfThreshold: modelCfg.ConfThreshold,
		IOUThreshold:  modelCfg.IOUThreshold,
		MaskThreshold: modelCfg.MaskThreshold,
		InputSize:     modelCfg.InputSize,
		NumClasses:    modelCfg.NumClasses,
		Classes:       modelCfg.Classes,
		Half:          modelCfg.Half,
		Int8:          modelCfg.Int8,
		Segmentation:  modelCfg.Segmentation,
		Task:          modelCfg.Task,
		Description:   modelCfg.Description,
		Enabled:       isEnabled,
	}
	if err := s.dataStore.SaveModel(ctx, record); err != nil {
		if s.inferenceMgr != nil {
			if uerr := s.inferenceMgr.UnregisterModel(modelKey); uerr != nil {
				s.log.Warnw("failed to unregister model after DB save failure", "key", modelKey, "error", uerr)
			}
		}
		s.log.Warnw("failed to save model to DB during sync", "key", modelKey, "error", err)
		result.Errors++
		result.ErrorMsgs = append(result.ErrorMsgs, fmt.Sprintf("%s: db save failed: %s", modelKey, err.Error()))
		return
	}

	s.log.Infow("model auto-registered", "key", modelKey, "type", modelCfg.Type, "task", modelCfg.Task, "path", modelCfg.ModelPath)
	result.Added++
	result.AddedKeys = append(result.AddedKeys, modelKey)
}

// validateCriticalModels checks that critical model keys (e.g. "default") are available.
// Many parts of the system depend on the "default" model key for channel registration and profiles.
func (s *ModelScanner) validateCriticalModels(ctx context.Context) {
	criticalKeys := []string{"default"}
	for _, key := range criticalKeys {
		record, err := s.dataStore.GetModel(ctx, key)
		if err != nil || record == nil {
			s.log.Warnw("critical model key not found in registry - system features may not work correctly",
				"key", key,
				"hint", "ensure a model file matching this key exists in the models directory, or manually register it via API")
		} else if !record.Enabled {
			s.log.Warnw("critical model key exists but is not enabled - system features may not work correctly",
				"key", key,
				"hint", "enable this model via API or UI to restore functionality")
		}
	}
}

// wellKnownKeyMap maps common model filenames to semantic keys used by profiles/scenarios.
var wellKnownKeyMap = map[string]string{
	"yolo26n.onnx":          "default",
	"yolo26n-pose.onnx":     "pose",
	"yolo26n-seg.onnx":      "seg",
	"yolo26n-vehicle.onnx":  "vehicle",
	"yolov11n.onnx":         "default",
	"yolov11n-pose.onnx":    "pose",
	"yolov11n-seg.onnx":     "seg",
	"yolov11n-vehicle.onnx": "vehicle",
}

// wellKnownModelKeys is the set of model keys that should be enabled by default.
var wellKnownModelKeys = map[string]bool{
	"default":   true,
	"pose":      true,
	"seg":       true,
	"vehicle":   true,
	"da3-small": true,
}

// isWellKnownModelKey checks if a model key is a well-known built-in model that should be enabled by default.
func isWellKnownModelKey(key string) bool {
	return wellKnownModelKeys[key]
}

// deriveRMPModelKey generates a model key from an RMP directory path.
// It uses the directory name as the key.
// e.g., "./models/sam3" → "sam3"
// e.g., "./models/grounded-sam2" → "grounded-sam2"
func deriveRMPModelKey(modelsDir, rmpDirPath string) string {
	rel, err := filepath.Rel(modelsDir, rmpDirPath)
	if err != nil {
		rel = rmpDirPath
	}
	// Use the last directory component as the key
	key := filepath.Base(rel)
	key = strings.ReplaceAll(key, " ", "_")
	return key
}

// deriveModelKey generates a unique model key from the file path relative to the models directory.
// It first checks wellKnownKeyMap for common filenames, then falls back to filename-based derivation.
func deriveModelKey(modelsDir, filePath string) string {
	filename := strings.ToLower(filepath.Base(filePath))
	if key, ok := wellKnownKeyMap[filename]; ok {
		return key
	}

	rel, err := filepath.Rel(modelsDir, filePath)
	if err != nil {
		rel = filePath
	}

	base := strings.TrimSuffix(rel, filepath.Ext(rel))
	key := filepath.Base(base)
	key = strings.ReplaceAll(key, " ", "_")
	key = strings.ReplaceAll(key, "(", "_")
	key = strings.ReplaceAll(key, ")", "_")

	return key
}

// loadRMPManifest reads and parses a minimal manifest.json from the given directory.
func loadRMPManifest(dir string) (*rmpManifest, error) {
	manifestPath := filepath.Join(dir, "manifest.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("cannot read manifest %q: %w", manifestPath, err)
	}
	m := &rmpManifest{}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("cannot parse manifest %q: %w", manifestPath, err)
	}
	return m, nil
}

// inferModelConfigFromRMPDir creates a ModelConfig from an RMP model package directory.
// It reads manifest.json for metadata and falls back to directory-name-based inference.
func inferModelConfigFromRMPDir(rmpDir string) config.ModelConfig {
	cfg := config.ModelConfig{
		ModelPath:     rmpDir, // ModelPath points to the directory, not a single .onnx
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		MaskThreshold: 0.5,
		InputSize:     640,
		NumClasses:    80,
		Classes:       []int{0},
		Half:          false,
	}

	mf, err := loadRMPManifest(rmpDir)
	if err != nil {
		// Fallback: infer from directory name。
		// 仅基于目录名推导类型（不扫描完整路径，避免父目录/临时目录名误匹配），
		// 再应用引擎对齐的类型默认值（权威 = raven-onnxruntime Default*Config，
		// 与 inferModelConfigFromPath 同一套值，由 scanner_engine_consistency_test.go
		// 钉住），保证无 manifest 的 RMP 包与独立 ONNX 文件推导出相同的默认配置。
		log := logger.With(zap.String("component", "model_scanner"))
		log.Warnw("failed to load manifest.json, falling back to directory name inference", "dir", rmpDir, "error", err)
		dirName := strings.ToLower(filepath.Base(rmpDir))
		cfg.Type = inferTypeFromName(dirName)
		applyTypeDefaults(&cfg, cfg.Type)
		// 自定义车辆模型（与 inferModelConfigFromPath 的 vehicle 分支保持一致）
		if cfg.Type == "yolo26" && containsAny(dirName, "vehicle", "car", "traffic") {
			cfg.NumClasses = 8
			cfg.Classes = []int{1, 2, 3, 5, 7}
			cfg.ConfThreshold = 0.4
			cfg.InputSize = 640
		}
		cfg.Task = resolveScannedTask("", cfg.Type)
		cfg.Segmentation = cfg.Task == "segmentation"
		cfg.Description = fmt.Sprintf("Auto-detected model package (%s)", cfg.Type)
		return cfg
	}

	// Populate config from manifest
	cfg.Type = mf.ModelType
	cfg.Task = resolveScannedTask(mf.Task, mf.ModelType)
	cfg.Segmentation = cfg.Task == "segmentation"
	cfg.Description = fmt.Sprintf("RMP model package (%s v%s)", mf.ModelType, mf.ModelVersion)

	if len(mf.InputSize) > 0 {
		cfg.InputSize = mf.InputSize[0] // Use first dimension as input size
	}

	// Extract common params from manifest
	if mf.Params != nil {
		if v, ok := mf.Params["conf_threshold"]; ok {
			if f, ok := v.(float64); ok {
				cfg.ConfThreshold = float32(f)
			}
		}
		if v, ok := mf.Params["iou_threshold"]; ok {
			if f, ok := v.(float64); ok {
				cfg.IOUThreshold = float32(f)
			}
		}
		if v, ok := mf.Params["mask_threshold"]; ok {
			if f, ok := v.(float64); ok {
				cfg.MaskThreshold = float32(f)
			}
		}
		if v, ok := mf.Params["num_classes"]; ok {
			if f, ok := v.(float64); ok {
				cfg.NumClasses = int(f)
			}
		}
		if v, ok := mf.Params["max_text_len"]; ok {
			if f, ok := v.(float64); ok {
				cfg.MaxTextLen = int(f)
			}
		}
	}

	// Model-type specific defaults
	applyRMPSpecialTypeDefaults(&cfg)

	// For depth models, ModelPath must point to a specific .onnx file (not directory)
	if cfg.Task == "depth" {
		if onnxPath := findPrimaryOnnxFile(rmpDir); onnxPath != "" {
			cfg.ModelPath = onnxPath
		}
	}

	return cfg
}

// resolveScannedTask follows the scanner routing contract:
// manifest.task first, then registry metadata, then type-based fallback.
func resolveScannedTask(manifestTask string, modelType string) string {
	if manifestTask != "" {
		return manifestTask
	}
	modelType = strings.ToLower(modelType)
	for _, meta := range RegisteredModelMetas() {
		if strings.ToLower(meta.Value) == modelType && meta.Task != "" {
			return meta.Task
		}
	}
	return InferTaskFromType(modelType)
}

// applyTypeDefaults 应用类型对应的引擎对齐默认值（Conf/IOU/InputSize/NumClasses）。
// 权威 = raven-onnxruntime Default*Config，与 inferModelConfigFromPath 的推导值一致，
// 由 scanner_engine_consistency_test.go 钉住（三方闭环：raven-go ↔ 引擎 ↔ raven-console 预设）。
// 未列出的类型（含 sam3/sam2/da3/groundingdino/grounded-sam2）走 applyRMPSpecialTypeDefaults。
func applyTypeDefaults(cfg *config.ModelConfig, typ string) {
	cfg.Type = typ // 同步 Type，供尾部 applyRMPSpecialTypeDefaults（按 cfg.Type 分派）使用
	switch typ {
	case "yolo26", "yolo26-seg":
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.45
		cfg.MaskThreshold = 0.50
		cfg.InputSize = 1280
		cfg.NumClasses = 80
	case "yolo26-pose":
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 1280
		cfg.NumClasses = 1
	case "yolo26-obb":
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 1280
		cfg.NumClasses = 0 // 0 = 使用引擎默认（OBB 模型通道数远小于检测默认 80）
	case "yolo26-cls":
		cfg.ConfThreshold = 0
		cfg.IOUThreshold = 0
		cfg.InputSize = 640
		cfg.NumClasses = 1000 // ImageNet-1k 真实模型元数据
	case "yolov11", "yolov11-seg":
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.50
		cfg.MaskThreshold = 0.50
		cfg.InputSize = 640
		cfg.NumClasses = 80
	case "yolov11-pose":
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.50
		cfg.InputSize = 640
		cfg.NumClasses = 1
	case "yolov11-obb":
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.50
		cfg.InputSize = 1024
		cfg.NumClasses = 0 // 0 = 使用引擎默认
	case "yolov11-cls":
		cfg.ConfThreshold = 0
		cfg.IOUThreshold = 0
		cfg.InputSize = 640
		cfg.NumClasses = 1000
	case "rf-detr", "rf-detr-seg":
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 640 // 引擎 InputSize=0（自动），按官方导出约定钉住 640
		cfg.NumClasses = 80
	case "rf-detr-kp":
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 576
		cfg.NumClasses = 90
	case "ltdetr", "ltdetr-vitt", "ltdetr-vits", "ltdetr-vittplus":
		cfg.ConfThreshold = 0.50
		cfg.InputSize = 640 // 引擎 InputSize=0（自动），按官方导出约定钉住 640
		cfg.NumClasses = 80
	case "edgecrafter", "edgecrafter-seg":
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 640 // 引擎 InputSize=0（自动），按官方导出约定钉住 640
		cfg.NumClasses = 80
	case "edgecrafter-pose":
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 640 // 引擎 InputSize=0（自动），按官方导出约定钉住 640
		cfg.NumClasses = 2
	case "dfine", "dfine-seg":
		cfg.ConfThreshold = 0.50
		cfg.InputSize = 640
		cfg.NumClasses = 80
	}
	// sam3/sam2/da3/groundingdino/grounded-sam2 → RMP 专属默认值
	applyRMPSpecialTypeDefaults(cfg)
}

// applyRMPSpecialTypeDefaults 应用 RMP 专属类型（sam3/sam2/da3 及 GroundingDINO/GSAM2）
// 的默认配置。这些类型以 manifest 为主（有 manifest 时输入尺寸/类数来自 manifest 或引擎），
// 此处仅在 manifest 未显式提供时兜底。
// groundingdino/grounded-sam2 与 inferModelConfigFromPath 的推导值一致。
func applyRMPSpecialTypeDefaults(cfg *config.ModelConfig) {
	switch cfg.Type {
	case "groundingdino":
		cfg.ConfThreshold = 0.35
		cfg.InputSize = 800
		cfg.MaxTextLen = 256
	case "grounded-sam2":
		cfg.ConfThreshold = 0.35
		cfg.InputSize = 800
		cfg.MaxTextLen = 256
	case "sam3", "efficientsam3":
		cfg.InputSize = 1008
		cfg.NumClasses = 0
		cfg.Classes = nil
	case "sam2":
		cfg.InputSize = 1024
		cfg.NumClasses = 0
		cfg.Classes = nil
	case "da3", "depth-anything-v3", "depth_anything_v3":
		cfg.InputSize = 518
		cfg.NumClasses = 0
		cfg.Classes = nil
		cfg.ConfThreshold = 0
		cfg.IOUThreshold = 0
	}
}

// InferModelConfig 根据模型路径推导模型类型与引擎对齐的默认配置。
// 目录（含 manifest.json 的 RMP 包）走 RMP 推导，否则按独立 ONNX 文件路径推导。
// 权威 = raven-onnxruntime Default*Config（见 scanner_engine_consistency_test.go）。
// 供外部入口（如手动注册 API）复用 scanner 推导，避免多入口漂移。
func InferModelConfig(modelPath string) config.ModelConfig {
	if fi, err := os.Stat(modelPath); err == nil && fi.IsDir() {
		return inferModelConfigFromRMPDir(modelPath)
	}
	return inferModelConfigFromPath(modelPath)
}

// DefaultConfigForType 返回模型类型对应的引擎对齐默认配置
// （ConfThreshold / IOUThreshold / InputSize / NumClasses）。
// 与 scanner 推导（inferModelConfigFromPath / inferModelConfigFromRMPDir）同一套值，
// 供手动注册 API 等入口填充默认值，避免第三个入口漂移（三方闭环：
// raven-go scanner/API ↔ raven-onnxruntime 引擎 ↔ raven-console 预设）。
func DefaultConfigForType(typ string) config.ModelConfig {
	cfg := config.ModelConfig{}
	applyTypeDefaults(&cfg, typ)
	return cfg
}

// inferModelConfigFromPath auto-detects model type, task, and default config
// based on the model file path naming conventions (for standalone ONNX files).
func inferModelConfigFromPath(modelPath string) config.ModelConfig {
	base := strings.ToLower(filepath.Base(modelPath))
	dir := strings.ToLower(filepath.Dir(modelPath))

	cfg := config.ModelConfig{
		ModelPath:     modelPath,
		NumThreads:    1,
		ConfThreshold: 0.45,
		IOUThreshold:  0.5,
		MaskThreshold: 0.5,
		InputSize:     640,
		NumClasses:    80,
		Classes:       []int{0},
		Half:          false,
	}

	// Detect model type and task from filename patterns
	cfg.Type = inferTypeFromName(base)
	cfg.Task = resolveScannedTask("", cfg.Type)
	cfg.Segmentation = cfg.Task == "segmentation"

	// Apply type-specific overrides
	switch {
	// D-FINE detection (must check before generic yolo26；Conf 与引擎
	// DefaultConfig 一致 0.5)
	case containsAny(base, "dfine", "d-fine"):
		cfg.Task = "detect"
		cfg.ConfThreshold = 0.50
		if containsAny(base, "seg") {
			cfg.Description = "D-FINE-seg instance segmentation model"
		} else {
			cfg.Description = "D-FINE detection model"
		}

	// YOLO26 pose（官方导出 imgsz=1280 动态输入，与引擎 DefaultPoseConfig 对齐：
	// Conf 0.45 / IOU 0.45 / InputSize 1280 / NumClasses 1；
	// 静态输入模型如 yolo26x-pose 固定 640 由引擎按真实输入形状自动适配）
	case containsAny(base, "yolo26", "yolov26") && containsAny(base, "pose"):
		cfg.NumClasses = 1
		cfg.ConfThreshold = 0.45
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 1280
		cfg.Description = "YOLO26 pose estimation model"

	// YOLO26 segmentation（同上，官方导出 imgsz=1280；IOU 与引擎 DefaultSegConfig 一致 0.45）
	case containsAny(base, "yolo26", "yolov26") && containsAny(base, "seg"):
		cfg.IOUThreshold = 0.45
		cfg.MaskThreshold = 0.50
		cfg.InputSize = 1280
		cfg.Description = "YOLO26 instance segmentation model"

	// YOLO26 OBB
	case containsAny(base, "yolo26", "yolov26") && containsAny(base, "obb"):
		cfg.Task = "obb" // P2: 与 yolo26-obb predictor 注册的 Task:"obb" 保持一致
		// NumClasses=0 表示使用引擎默认（OBB 模型通道数远小于检测默认 80）
		cfg.NumClasses = 0
		// yolo26-obb 官方导出 imgsz=1280（动态输入），与引擎 DefaultOBBConfig 一致；
		// 静态输入模型（如 yolo26x-obb 固定 1024）由引擎按真实输入形状自动适配。
		cfg.InputSize = 1280
		// IOU 与引擎 DefaultOBBConfig 一致 0.45
		cfg.IOUThreshold = 0.45
		cfg.Description = "YOLO26 oriented bounding box model"

	// YOLO26 classification
	case containsAny(base, "yolo26", "yolov26") && containsAny(base, "cls"):
		cfg.Task = "classify" // 与 yolo26-cls predictor 注册的 Task:"classify" 保持一致
		cfg.NumClasses = 1000
		cfg.ConfThreshold = 0
		cfg.IOUThreshold = 0
		cfg.Description = "YOLO26 image classification model"

	// YOLO26 detect (generic)（官方导出 imgsz=1280 动态输入，与引擎 DefaultConfig 对齐：
	// Conf 0.45 / IOU 0.45 / InputSize 1280 / NumClasses 80；
	// 静态输入模型如 yolo26x 固定 640 由引擎按真实输入形状自动适配）
	case containsAny(base, "yolo26", "yolov26"):
		cfg.Task = "detect"
		// IOU 与引擎 DefaultConfig 一致 0.45
		cfg.IOUThreshold = 0.45
		if containsAny(base, "vehicle", "car", "traffic") {
			// 车辆模型保持 640：自定义训练模型，官方 imgsz 不一致（无 1280 导出约定）
			cfg.NumClasses = 8
			cfg.Classes = []int{1, 2, 3, 5, 7}
			cfg.ConfThreshold = 0.4
			cfg.Description = "YOLO26 vehicle detection model"
		} else {
			cfg.InputSize = 1280
			cfg.Description = "YOLO26 object detection model"
		}

	// YOLOv11 pose（文件名可能不带 v，如 yolo11s-pose.onnx；Conf 与引擎
	// DefaultPoseConfig 一致 0.45）
	case containsAny(base, "yolov11", "yolo11") && containsAny(base, "pose"):
		cfg.NumClasses = 1
		cfg.ConfThreshold = 0.45
		cfg.Description = "YOLOv11 pose estimation model"

	// YOLOv11 segmentation
	case containsAny(base, "yolov11", "yolo11") && containsAny(base, "seg"):
		cfg.MaskThreshold = 0.50
		cfg.Description = "YOLOv11 instance segmentation model"

	// YOLOv11 OBB
	case containsAny(base, "yolov11", "yolo11") && containsAny(base, "obb"):
		cfg.Task = "obb"
		// NumClasses=0 表示使用引擎默认（OBB 模型通道数远小于检测默认 80）
		cfg.NumClasses = 0
		// OBB 模型按 1024 导出（Ultralytics yolo*-obb 默认 imgsz），与引擎 DefaultOBBConfig 一致
		cfg.InputSize = 1024
		cfg.Description = "YOLOv11 oriented bounding box model"

	// YOLOv11 classification
	case containsAny(base, "yolov11", "yolo11") && containsAny(base, "cls"):
		cfg.Task = "classify"
		cfg.NumClasses = 1000
		cfg.ConfThreshold = 0
		cfg.IOUThreshold = 0
		cfg.Description = "YOLOv11 image classification model"

	// YOLOv11 detect
	case containsAny(base, "yolov11", "yolo11"):
		cfg.Task = "detect"
		cfg.Description = "YOLOv11 object detection model"

	// RF-DETR keypoint（文件名可能无连字符，如 rfdetr-keypoint-preview.onnx；
	// 与引擎 DefaultKpConfig 对齐：Conf 0.5 / IOU 0.45 / InputSize 576 / NumClasses 90）
	case containsAny(base, "rf-detr", "rfdetr") && (strings.Contains(base, "-kp") || containsAny(base, "keypoint")):
		cfg.Task = "pose"
		cfg.NumClasses = 90
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.InputSize = 576
		cfg.Description = "RF-DETR keypoint estimation model"

	// RF-DETR segmentation（Conf/IOU 与引擎 DefaultSegConfig 一致：0.5 / 0.45）
	case containsAny(base, "rf-detr", "rfdetr") && containsAny(base, "seg"):
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.Description = "RF-DETR instance segmentation model"

	// RF-DETR detect（Conf/IOU 与引擎 DefaultConfig 一致：0.5 / 0.45）
	case containsAny(base, "rf-detr", "rfdetr"):
		cfg.Task = "detect"
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.Description = "RF-DETR object detection model"

	// LTDETR（Conf 与引擎 DefaultConfig 一致 0.5）
	case containsAny(base, "ltdetr"):
		cfg.Task = "detect"
		cfg.ConfThreshold = 0.50
		cfg.Description = "LTDETR object detection model"

	// EdgeCrafter pose（与引擎 DefaultPoseConfig 对齐：Conf 0.5 / IOU 0.45 / NumClasses 2）
	case containsAny(base, "edgecrafter", "ec") && containsAny(base, "pose"):
		cfg.NumClasses = 2
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.Description = "EdgeCrafter pose estimation model"

	// EdgeCrafter segmentation（Conf/IOU 与引擎 DefaultSegConfig 一致：0.5 / 0.45）
	case containsAny(base, "edgecrafter", "ec") && containsAny(base, "seg"):
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.Description = "EdgeCrafter instance segmentation model"

	// EdgeCrafter detect（Conf/IOU 与引擎 DefaultConfig 一致：0.5 / 0.45）
	case containsAny(base, "edgecrafter", "ec"):
		cfg.Task = "detect"
		cfg.ConfThreshold = 0.50
		cfg.IOUThreshold = 0.45
		cfg.Description = "EdgeCrafter object detection model"

	// GroundingDINO open-vocabulary detection
	case containsAny(base, "groundingdino", "grounding-dino", "gdino"):
		cfg.Task = "detect"
		cfg.ConfThreshold = 0.35
		cfg.InputSize = 800
		cfg.MaxTextLen = 256
		cfg.Description = "GroundingDINO open-vocabulary object detection model"

	// Grounded-SAM-2 open-vocabulary instance segmentation
	case containsAny(base, "grounded-sam2", "grounded-sam-2", "gsam2", "groundedsam2"):
		cfg.ConfThreshold = 0.35
		cfg.InputSize = 800
		cfg.MaxTextLen = 256
		cfg.Description = "Grounded-SAM-2 open-vocabulary instance segmentation model"

	// Depth-Anything-3 depth estimation
	case containsAny(base, "depth_anything", "depth-anything", "da3"):
		cfg.Task = "depth"
		cfg.InputSize = 518
		cfg.NumClasses = 0
		cfg.Classes = nil
		cfg.ConfThreshold = 0
		cfg.IOUThreshold = 0
		if containsAny(base, "small", "s") && !containsAny(base, "seg") {
			cfg.Description = "Depth-Anything-3 Small depth estimation model"
		} else if containsAny(base, "base", "b") {
			cfg.Description = "Depth-Anything-3 Base depth estimation model"
		} else if containsAny(base, "large", "l") {
			cfg.Description = "Depth-Anything-3 Large depth estimation model"
		} else if containsAny(base, "giant", "g") {
			cfg.Description = "Depth-Anything-3 Giant depth estimation model"
		} else {
			cfg.Description = "Depth-Anything-3 depth estimation model"
		}

	default:
		// Try to infer from directory name
		cfg.Type = inferTypeFromDir(dir)
		cfg.Task = resolveScannedTask("", cfg.Type)
		cfg.Segmentation = cfg.Task == "segmentation"
		cfg.Description = fmt.Sprintf("Auto-detected model (%s)", cfg.Type)
	}

	// Auto-infer task if still empty
	if cfg.Task == "" {
		cfg.Task = resolveScannedTask("", cfg.Type)
	}
	cfg.Segmentation = cfg.Task == "segmentation"

	return cfg
}

// inferTypeFromName infers model type from a filename or directory name.
func inferTypeFromName(name string) string {
	n := strings.ToLower(name)
	switch {
	case containsAny(n, "yolo26", "yolov26") && containsAny(n, "pose"):
		return "yolo26-pose"
	case containsAny(n, "yolo26", "yolov26") && containsAny(n, "seg"):
		return "yolo26-seg"
	case containsAny(n, "yolo26", "yolov26") && containsAny(n, "obb"):
		return "yolo26-obb"
	case containsAny(n, "yolo26", "yolov26") && containsAny(n, "cls"):
		return "yolo26-cls"
	case containsAny(n, "yolo26", "yolov26"):
		return "yolo26"
	// YOLO11 官方导出文件名不带 v（yolo11s.onnx），yolov11 为注册类型名
	case containsAny(n, "yolov11", "yolo11") && containsAny(n, "pose"):
		return "yolov11-pose"
	case containsAny(n, "yolov11", "yolo11") && containsAny(n, "seg"):
		return "yolov11-seg"
	case containsAny(n, "yolov11", "yolo11") && containsAny(n, "obb"):
		return "yolov11-obb"
	case containsAny(n, "yolov11", "yolo11") && containsAny(n, "cls"):
		return "yolov11-cls"
	case containsAny(n, "yolov11", "yolo11"):
		return "yolov11"
	case containsAny(n, "rf-detr", "rfdetr") && (strings.Contains(n, "-kp") || containsAny(n, "keypoint")):
		return "rf-detr-kp"
	case containsAny(n, "rf-detr", "rfdetr") && containsAny(n, "seg"):
		return "rf-detr-seg"
	case containsAny(n, "rf-detr", "rfdetr"):
		return "rf-detr"
	case containsAny(n, "ltdetr"):
		if containsAny(n, "vittplus", "vitt-plus", "vitt_plus") {
			return "ltdetr-vittplus"
		} else if containsAny(n, "vitt") {
			return "ltdetr-vitt"
		} else if containsAny(n, "vits") {
			return "ltdetr-vits"
		}
		return "ltdetr"
	case containsAny(n, "edgecrafter", "ec") && containsAny(n, "pose"):
		return "edgecrafter-pose"
	case containsAny(n, "edgecrafter", "ec") && containsAny(n, "seg"):
		return "edgecrafter-seg"
	case containsAny(n, "edgecrafter", "ec"):
		return "edgecrafter"
	case containsAny(n, "groundingdino", "grounding-dino", "gdino"):
		return "groundingdino"
	case containsAny(n, "grounded-sam2", "grounded-sam-2", "gsam2", "groundedsam2"):
		return "grounded-sam2"
	case containsAny(n, "efficientsam3", "efficient-sam3", "esam3"):
		return "efficientsam3"
	case containsAny(n, "sam3", "sam-3"):
		return "sam3"
	case containsAny(n, "sam2", "sam-2"):
		return "sam2"
	case containsAny(n, "depth_anything", "depth-anything", "da3"):
		return "depth-anything-v3"
	// D-FINE detection models
	case containsAny(n, "dfine", "d-fine") && containsAny(n, "seg"):
		return "dfine-seg"
	case containsAny(n, "dfine", "d-fine"):
		return "dfine"
	default:
		return "yolo26"
	}
}

// inferTypeFromDir tries to guess the model type from the directory name.
func inferTypeFromDir(dir string) string {
	parts := strings.Split(strings.ToLower(dir), string(filepath.Separator))
	for _, part := range parts {
		if t := inferTypeFromName(part); t != "yolo26" {
			return t
		}
	}
	return "yolo26"
}

// containsAny checks if s contains any of the substrings.
func containsAny(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// findPrimaryOnnxFile finds the primary ONNX file in a directory.
// It prefers files without "_sim" suffix (full precision), falling back to any .onnx file.
func findPrimaryOnnxFile(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}

	// First pass: prefer non-_sim ONNX files
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := strings.ToLower(e.Name())
		if strings.HasSuffix(name, ".onnx") && !strings.Contains(name, "_sim") {
			return filepath.Join(dir, e.Name())
		}
	}

	// Second pass: fallback to any ONNX file
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".onnx") {
			return filepath.Join(dir, e.Name())
		}
	}

	return ""
}

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	vision "github.com/DavidSche/raven-onnxruntime/vision"
	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/config"
	"github.com/DavidSche/raven-go/internal/inference"
	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/internal/store/model"
)

const reloadRollbackModelType = "test-model-reload-rollback"

type reloadRollbackPredictor struct{}

func (reloadRollbackPredictor) Predict(image.Image, vision.Prompt) ([]vision.Detection, error) {
	return nil, nil
}

func (reloadRollbackPredictor) Destroy() {}

var registerReloadRollbackPredictorOnce sync.Once

func registerReloadRollbackPredictor() {
	registerReloadRollbackPredictorOnce.Do(func() {
		inference.RegisterPredictor(inference.ModelMeta{
			Value: reloadRollbackModelType,
			Task:  "detect",
			Order: 9100,
		}, func(cfg *config.ModelConfig) (vision.Predictor, error) {
			if filepath.Base(cfg.ModelPath) == "bad.onnx" {
				return nil, errors.New("simulated reload failure")
			}
			return reloadRollbackPredictor{}, nil
		})
	})
}

func TestNewModelHandler(t *testing.T) {
	t.Run("stores fields correctly", func(t *testing.T) {
		mockStr := &modelMockStore{}
		cfg := &config.Config{}
		h := NewModelHandler(mockStr, nil, cfg)

		if h.dataStore == nil {
			t.Fatal("dataStore should not be nil")
		}
		if h.dataStore != mockStr {
			t.Error("dataStore should be the same instance")
		}
		if h.config != cfg {
			t.Error("config should be the same instance")
		}
		if h.inferenceManager != nil {
			t.Error("inferenceManager should be nil when passed nil")
		}
		if h.modelScanner != nil {
			t.Error("modelScanner should be nil when inferenceMgr is nil")
		}
		if h.log == nil {
			t.Error("log should be initialized")
		}
	})

	t.Run("nil config is accepted", func(t *testing.T) {
		mockStr := &modelMockStore{}
		h := NewModelHandler(mockStr, nil, nil)
		if h.config != nil {
			t.Error("config should be nil when constructed with nil")
		}
	})

	t.Run("nil dataStore is accepted", func(t *testing.T) {
		h := NewModelHandler(nil, nil, &config.Config{})
		if h.dataStore != nil {
			t.Error("dataStore should be nil when constructed with nil")
		}
	})
}

func TestModelHandler_ListModelTypes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mockStr := &modelMockStore{}
	h := NewModelHandler(mockStr, nil, &config.Config{})

	t.Run("returns OK with model types", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/model-types", nil)

		h.ListModelTypes(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		if data["model_types"] == nil {
			t.Error("model_types should not be nil")
		}
	})
}

func TestModelHandler_GetAIConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mockStr := &modelMockStore{}
	h := NewModelHandler(mockStr, nil, &config.Config{})

	t.Run("returns OK with ai config", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/ai-config", nil)

		h.GetAIConfig(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		// use_coreml 与 use_cuda 同为 AI 全局配置必含键（前端配置页依赖）
		for _, key := range []string{"use_cuda", "use_coreml", "onnx_lib_path", "models_dir", "auto_sync"} {
			if _, ok := data[key]; !ok {
				t.Errorf("ai-config response missing key %q", key)
			}
		}
		if v, ok := data["use_coreml"].(bool); !ok || v {
			t.Errorf("use_coreml should be bool false on empty store, got %v (%T)", data["use_coreml"], data["use_coreml"])
		}
	})
}

func TestModelHandler_ListModels(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("empty store returns empty list", func(t *testing.T) {
		mockStr := &modelMockStore{}
		h := NewModelHandler(mockStr, nil, &config.Config{})

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/models", nil)

		h.ListModels(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data, ok := apiResp.Data.(map[string]any)
		if !ok {
			t.Fatal("data should be a map")
		}
		if data["models"] == nil {
			t.Error("models should not be nil")
		}
	})
}

func TestModelHandler_SyncModels(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("nil scanner returns 503", func(t *testing.T) {
		mockStr := &modelMockStore{}
		h := NewModelHandler(mockStr, nil, &config.Config{})

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodPost, "/models/sync", nil)

		h.SyncModels(c)

		if w.Code != http.StatusServiceUnavailable {
			t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
		}
	})
}

// modelMockStore implements store.Store with minimal stubs for model handler tests.
type modelMockStore struct {
	store.Store
	model               *model.ModelRecord
	getModelErr         error
	deleteErr           error
	deleteCalls         int
	listIntegrationsErr error
	listScenariosErr    error
	listProfilesErr     error
	updateErr           error
	updateCalls         int
}

func (s *modelMockStore) GetModel(context.Context, string) (*model.ModelRecord, error) {
	if s.getModelErr != nil {
		return nil, s.getModelErr
	}
	return s.model, nil
}

func (s *modelMockStore) UpdateModel(_ context.Context, record *model.ModelRecord) error {
	if s.updateErr != nil {
		return s.updateErr
	}
	s.model = record
	s.updateCalls++
	return nil
}

func (s *modelMockStore) DeleteModel(context.Context, string) error {
	s.deleteCalls++
	return s.deleteErr
}

func (s *modelMockStore) ListIntegrations(context.Context) ([]*model.Integration, error) {
	return nil, s.listIntegrationsErr
}

func (s *modelMockStore) ListScenarios(context.Context) ([]*model.Scenario, error) {
	return nil, s.listScenariosErr
}

func (s *modelMockStore) ListProfiles(context.Context) ([]*model.ProfileRecord, error) {
	return nil, s.listProfilesErr
}

func TestModelHandler_UpdateModel_AppliesIdentityFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const supportedType = "test-update-segmentation"
	inference.RegisterPredictor(inference.ModelMeta{
		Value: supportedType,
		Task:  "segmentation",
		Order: 9000,
	}, func(*config.ModelConfig) (vision.Predictor, error) {
		return nil, errors.New("not loaded in handler test")
	})

	mockStr := &modelMockStore{model: &model.ModelRecord{
		ID:        "model-a",
		Type:      "yolo26",
		ModelPath: "old.onnx",
		Task:      "detect",
		Enabled:   false,
	}}
	handler := NewModelHandler(mockStr, nil, &config.Config{})
	router := gin.New()
	router.PATCH("/api/v1/models/:key", handler.UpdateModel)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/api/v1/models/model-a", bytes.NewBufferString(
		`{"type":"test-update-segmentation","model_path":"new.onnx","task":"segmentation","segmentation":true,"mask_threshold":0.35}`,
	))
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}

	record := mockStr.model
	if record == nil {
		t.Fatal("stored model is nil")
	}
	if record.Type != supportedType {
		t.Errorf("Type = %q, want %q", record.Type, supportedType)
	}
	if record.ModelPath != "new.onnx" {
		t.Errorf("ModelPath = %q, want %q", record.ModelPath, "new.onnx")
	}
	if record.Task != "segmentation" {
		t.Errorf("Task = %q, want %q", record.Task, "segmentation")
	}
	if !record.Segmentation {
		t.Error("Segmentation = false, want true")
	}
	if record.MaskThreshold != 0.35 {
		t.Errorf("MaskThreshold = %v, want 0.35", record.MaskThreshold)
	}
	if mockStr.updateCalls != 1 {
		t.Fatalf("UpdateModel calls = %d, want 1", mockStr.updateCalls)
	}
	body := recorder.Body.String()
	for _, want := range []string{supportedType, "new.onnx", "segmentation", "mask_threshold"} {
		if !strings.Contains(body, want) {
			t.Errorf("response body = %s, want substring %q", body, want)
		}
	}
}

func TestModelHandler_UpdateModel_RejectsUnknownTypeWithoutMutation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	record := &model.ModelRecord{
		ID:        "model-b",
		Type:      "yolo26",
		ModelPath: "old.onnx",
		Task:      "detect",
		Enabled:   false,
	}
	mockStr := &modelMockStore{model: record}
	handler := NewModelHandler(mockStr, nil, &config.Config{})
	router := gin.New()
	router.PATCH("/api/v1/models/:key", handler.UpdateModel)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/api/v1/models/model-b", bytes.NewBufferString(
		`{"type":"does-not-exist","model_path":"new.onnx"}`,
	))
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}
	if mockStr.updateCalls != 0 {
		t.Fatalf("UpdateModel calls = %d, want 0", mockStr.updateCalls)
	}
	if record.Type != "yolo26" || record.ModelPath != "old.onnx" {
		t.Fatalf("record = %+v, want unchanged", record)
	}
}

func TestModelHandler_UpdateModel_ReloadFailurePreservesOldEngine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerReloadRollbackPredictor()
	tempDir := t.TempDir()
	goodPath := filepath.Join(tempDir, "good.onnx")
	badPath := filepath.Join(tempDir, "bad.onnx")
	if err := os.WriteFile(goodPath, []byte("good"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}

	inferenceCfg := &config.Config{
		AI: config.AIConfig{Models: map[string]config.ModelConfig{}},
		Runtime: config.RuntimeConfig{Inference: config.InferenceConfig{
			NumWorkers: 1,
			MaxBatch:   1,
			QueueSize:  8,
		}},
	}
	inferenceManager, err := inference.NewManager(inferenceCfg)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { inferenceManager.Stop() })

	oldConfig := &config.ModelConfig{
		Type:      reloadRollbackModelType,
		ModelPath: goodPath,
		InputSize: 64,
		Task:      "detect",
	}
	if err := inferenceManager.RegisterModelByTask("model-reload-rollback", oldConfig); err != nil {
		t.Fatalf("register old model: %v", err)
	}

	record := &model.ModelRecord{
		ID:        "model-reload-rollback",
		Type:      reloadRollbackModelType,
		ModelPath: "good.onnx",
		Task:      "detect",
		Enabled:   true,
	}
	mockStr := &modelMockStore{model: record}
	handler := NewModelHandler(mockStr, inferenceManager, inferenceCfg)
	router := gin.New()
	router.PATCH("/api/v1/models/:key", handler.UpdateModel)

	request := httptest.NewRequest(http.MethodPatch, "/api/v1/models/model-reload-rollback", bytes.NewBufferString(
		`{"model_path":"`+filepath.ToSlash(badPath)+`"}`,
	))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusBadRequest, recorder.Body.String())
	}

	managerConfig, err := inferenceManager.GetModelConfig("model-reload-rollback")
	if err != nil {
		t.Fatalf("old engine config missing after reload failure: %v", err)
	}
	if filepath.Base(managerConfig.ModelPath) != filepath.Base(goodPath) || managerConfig.Type != reloadRollbackModelType {
		t.Fatalf("manager config = %+v, want old config", managerConfig)
	}
	if mockStr.updateCalls != 0 {
		t.Fatalf("UpdateModel calls = %d, want 0", mockStr.updateCalls)
	}
	if record.ModelPath != "good.onnx" {
		t.Fatalf("stored record path = %q, want unchanged", record.ModelPath)
	}
}

func TestModelHandler_DeleteModel_PersistenceFailureRestoresEngine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerReloadRollbackPredictor()
	tempDir := t.TempDir()
	goodPath := filepath.Join(tempDir, "good.onnx")
	if err := os.WriteFile(goodPath, []byte("good"), 0o600); err != nil {
		t.Fatal(err)
	}

	inferenceCfg := &config.Config{
		AI: config.AIConfig{Models: map[string]config.ModelConfig{}},
		Runtime: config.RuntimeConfig{Inference: config.InferenceConfig{
			NumWorkers: 1,
			MaxBatch:   1,
			QueueSize:  8,
		}},
	}
	inferenceManager, err := inference.NewManager(inferenceCfg)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { inferenceManager.Stop() })

	oldConfig := &config.ModelConfig{
		Type:      reloadRollbackModelType,
		ModelPath: goodPath,
		InputSize: 64,
		Task:      "detect",
	}
	if err := inferenceManager.RegisterModelByTask("model-delete-rollback", oldConfig); err != nil {
		t.Fatalf("register old model: %v", err)
	}

	mockStr := &modelMockStore{
		model: &model.ModelRecord{
			ID:        "model-delete-rollback",
			Type:      reloadRollbackModelType,
			ModelPath: goodPath,
			Task:      "detect",
			Enabled:   true,
		},
		deleteErr: errors.New("database unavailable"),
	}
	handler := NewModelHandler(mockStr, inferenceManager, inferenceCfg)
	router := gin.New()
	router.DELETE("/api/v1/models/:key", handler.DeleteModel)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/models/model-delete-rollback", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
	}
	if mockStr.deleteCalls != 1 {
		t.Fatalf("DeleteModel calls = %d, want 1", mockStr.deleteCalls)
	}

	managerConfig, err := inferenceManager.GetModelConfig("model-delete-rollback")
	if err != nil {
		t.Fatalf("old engine config missing after delete failure: %v", err)
	}
	if filepath.Base(managerConfig.ModelPath) != filepath.Base(goodPath) || managerConfig.Type != reloadRollbackModelType {
		t.Fatalf("manager config = %+v, want old config", managerConfig)
	}
	if mockStr.model == nil {
		t.Fatal("stored record should remain unchanged")
	}
}

func TestModelHandler_DeleteModel_ReferenceCheckFailurePreventsDelete(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name  string
		setup func(*modelMockStore)
	}{
		{name: "integrations", setup: func(s *modelMockStore) { s.listIntegrationsErr = errors.New("database unavailable") }},
		{name: "scenarios", setup: func(s *modelMockStore) { s.listScenariosErr = errors.New("database unavailable") }},
		{name: "profiles", setup: func(s *modelMockStore) { s.listProfilesErr = errors.New("database unavailable") }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mockStr := &modelMockStore{
				model: &model.ModelRecord{ID: "model-in-use"},
			}
			test.setup(mockStr)
			handler := NewModelHandler(mockStr, nil, &config.Config{})
			router := gin.New()
			router.DELETE("/api/v1/models/:key", handler.DeleteModel)

			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/models/model-in-use", nil))
			if recorder.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusInternalServerError, recorder.Body.String())
			}
			if mockStr.deleteCalls != 0 {
				t.Fatalf("DeleteModel calls = %d, want 0", mockStr.deleteCalls)
			}
		})
	}
}

func TestModelHandler_DeleteModel_SuccessUnregistersEngine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	registerReloadRollbackPredictor()
	tempDir := t.TempDir()
	goodPath := filepath.Join(tempDir, "good.onnx")
	if err := os.WriteFile(goodPath, []byte("good"), 0o600); err != nil {
		t.Fatal(err)
	}

	inferenceCfg := &config.Config{
		AI:      config.AIConfig{Models: map[string]config.ModelConfig{}},
		Runtime: config.RuntimeConfig{Inference: config.InferenceConfig{NumWorkers: 1, MaxBatch: 1, QueueSize: 8}},
	}
	inferenceManager, err := inference.NewManager(inferenceCfg)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	t.Cleanup(func() { inferenceManager.Stop() })
	if err := inferenceManager.RegisterModelByTask("model-delete-success", &config.ModelConfig{
		Type:      reloadRollbackModelType,
		ModelPath: goodPath,
		InputSize: 64,
		Task:      "detect",
	}); err != nil {
		t.Fatalf("register model: %v", err)
	}

	mockStr := &modelMockStore{model: &model.ModelRecord{ID: "model-delete-success"}}
	handler := NewModelHandler(mockStr, inferenceManager, inferenceCfg)
	router := gin.New()
	router.DELETE("/api/v1/models/:key", handler.DeleteModel)

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/api/v1/models/model-delete-success", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	if mockStr.deleteCalls != 1 {
		t.Fatalf("DeleteModel calls = %d, want 1", mockStr.deleteCalls)
	}
	if _, err := inferenceManager.GetModelConfig("model-delete-success"); err == nil {
		t.Fatal("model config should be unregistered after successful delete")
	}
}

func (s *modelMockStore) ListModels(ctx context.Context) ([]*model.ModelRecord, error) {
	return nil, nil
}

func (s *modelMockStore) GetAIGlobalConfig(ctx context.Context, key string) (string, error) {
	return "", nil
}

func (s *modelMockStore) SaveAIGlobalConfig(ctx context.Context, key, value string) error {
	return nil
}

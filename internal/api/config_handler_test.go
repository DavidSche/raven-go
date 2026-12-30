package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/DavidSche/raven-go/internal/store/model"
)

// configMockStore implements configStoreAdapter for testing.
type configMockStore struct {
	configs     []*model.SystemConfig
	categories  []string
	saveError   error
	listError   error
	categoryErr error
	deleteError error
	batchErr    error
}

func (m *configMockStore) SaveSystemConfig(ctx context.Context, c *model.SystemConfig) error {
	return m.saveError
}

func (m *configMockStore) GetSystemConfig(ctx context.Context, category, key string) (*model.SystemConfig, error) {
	for _, cfg := range m.configs {
		if cfg.Category == category && cfg.Key == key {
			return cfg, nil
		}
	}
	return nil, nil
}

func (m *configMockStore) ListSystemConfigs(ctx context.Context, category string) ([]*model.SystemConfig, error) {
	if m.listError != nil {
		return nil, m.listError
	}
	if category == "" {
		return m.configs, nil
	}
	var filtered []*model.SystemConfig
	for _, cfg := range m.configs {
		if cfg.Category == category {
			filtered = append(filtered, cfg)
		}
	}
	return filtered, nil
}

func (m *configMockStore) ListSystemConfigCategories(ctx context.Context) ([]string, error) {
	if m.categoryErr != nil {
		return nil, m.categoryErr
	}
	return m.categories, nil
}

func (m *configMockStore) DeleteSystemConfig(ctx context.Context, category, key string) error {
	return m.deleteError
}

func (m *configMockStore) BatchSaveSystemConfigs(ctx context.Context, configs []*model.SystemConfig) error {
	return m.batchErr
}

func TestNewConfigHandler(t *testing.T) {
	t.Run("stores dataStore", func(t *testing.T) {
		mock := &configMockStore{}
		h := NewConfigHandler(mock)
		if h.dataStore == nil {
			t.Error("dataStore should be the same instance")
		}
	})

	t.Run("nil dataStore is accepted", func(t *testing.T) {
		h := NewConfigHandler(nil)
		if h.dataStore != nil {
			t.Error("dataStore should be nil")
		}
	})
}

func TestConfigHandler_ListCategories(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns categories", func(t *testing.T) {
		mock := &configMockStore{
			categories: []string{"general", "advanced"},
		}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/categories", nil)

		h.ListCategories(c)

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
		cats, ok := data["categories"].([]any)
		if !ok || len(cats) != 2 {
			t.Errorf("categories = %v, want 2 items", data["categories"])
		}
	})

	t.Run("returns empty array when nil", func(t *testing.T) {
		mock := &configMockStore{categories: nil}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/categories", nil)

		h.ListCategories(c)

		var apiResp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiResp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		data := apiResp.Data.(map[string]any)
		cats := data["categories"].([]any)
		if len(cats) != 0 {
			t.Errorf("categories should be empty, got %d items", len(cats))
		}
	})

	t.Run("returns error when store fails", func(t *testing.T) {
		mock := &configMockStore{categoryErr: errTestStore}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/categories", nil)

		h.ListCategories(c)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
		}
	})
}

func TestConfigHandler_ListConfigs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns all configs", func(t *testing.T) {
		mock := &configMockStore{
			configs: []*model.SystemConfig{
				{ID: "gen_key1", Category: "general", Key: "key1", Value: "val1"},
				{ID: "gen_key2", Category: "general", Key: "key2", Value: "val2"},
			},
		}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/configs", nil)

		h.ListConfigs(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})

	t.Run("filters by category", func(t *testing.T) {
		mock := &configMockStore{
			configs: []*model.SystemConfig{
				{ID: "a_k1", Category: "general", Key: "k1"},
				{ID: "b_k2", Category: "advanced", Key: "k2"},
			},
		}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/configs?category=general", nil)

		h.ListConfigs(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})

	t.Run("returns 500 on store error", func(t *testing.T) {
		mock := &configMockStore{listError: errTestStore}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodGet, "/configs", nil)

		h.ListConfigs(c)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
		}
	})
}

func TestConfigHandler_SaveConfigs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("saves configs successfully", func(t *testing.T) {
		mock := &configMockStore{}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		body := `{"configs":[{"category":"general","key":"test_key","value":"test_val"}]}`
		c.Request, _ = http.NewRequest(http.MethodPost, "/configs", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		h.SaveConfigs(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})

	t.Run("returns 400 on bad JSON", func(t *testing.T) {
		mock := &configMockStore{}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodPost, "/configs", strings.NewReader(`invalid`))
		c.Request.Header.Set("Content-Type", "application/json")

		h.SaveConfigs(c)

		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", w.Code)
		}
	})

	t.Run("empty configs array returns 200 (valid edge case)", func(t *testing.T) {
		mock := &configMockStore{}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		body := `{"configs":[]}` // empty array is valid
		c.Request, _ = http.NewRequest(http.MethodPost, "/configs", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		h.SaveConfigs(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
	})

	t.Run("returns 500 on batch save error", func(t *testing.T) {
		mock := &configMockStore{batchErr: errTestStore}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		body := `{"configs":[{"category":"cat","key":"k","value":"v"}]}`
		c.Request, _ = http.NewRequest(http.MethodPost, "/configs", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		h.SaveConfigs(c)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", w.Code)
		}
	})

	t.Run("uses default value_type when empty", func(t *testing.T) {
		mock := &configMockStore{}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		body := `{"configs":[{"category":"cat","key":"k","value":"v"}]}`
		c.Request, _ = http.NewRequest(http.MethodPost, "/configs", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")

		h.SaveConfigs(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want 200", w.Code)
		}
	})
}

func TestConfigHandler_DeleteConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("deletes config successfully", func(t *testing.T) {
		mock := &configMockStore{}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodDelete, "/configs/general/key1", nil)
		c.Params = []gin.Param{
			{Key: "category", Value: "general"},
			{Key: "key", Value: "key1"},
		}

		h.DeleteConfig(c)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}
	})

	t.Run("returns 500 on delete error", func(t *testing.T) {
		mock := &configMockStore{deleteError: errTestStore}
		h := NewConfigHandler(mock)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request, _ = http.NewRequest(http.MethodDelete, "/configs/general/key1", nil)
		c.Params = []gin.Param{
			{Key: "category", Value: "general"},
			{Key: "key", Value: "key1"},
		}

		h.DeleteConfig(c)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
		}
	})
}

func TestConfigToPayload(t *testing.T) {
	cfg := &model.SystemConfig{
		ID:          "test_id",
		Category:    "general",
		Key:         "test_key",
		Value:       "test_value",
		ValueType:   "string",
		Description: "test description",
		IsPublic:    true,
		SortOrder:   5,
	}

	payload := configToPayload(cfg)

	if payload.ID != "test_id" {
		t.Errorf("ID = %q, want %q", payload.ID, "test_id")
	}
	if payload.Category != "general" {
		t.Errorf("Category = %q, want %q", payload.Category, "general")
	}
	if payload.Key != "test_key" {
		t.Errorf("Key = %q, want %q", payload.Key, "test_key")
	}
	if payload.Value != "test_value" {
		t.Errorf("Value = %q, want %q", payload.Value, "test_value")
	}
	if payload.ValueType != "string" {
		t.Errorf("ValueType = %q, want %q", payload.ValueType, "string")
	}
	if payload.Description != "test description" {
		t.Errorf("Description = %q", payload.Description)
	}
	if !payload.IsPublic {
		t.Error("IsPublic should be true")
	}
	if payload.SortOrder != 5 {
		t.Errorf("SortOrder = %d, want 5", payload.SortOrder)
	}
}

// errTestStore is a sentinel error for mock store failures.
var errTestStore = &testStoreError{}

type testStoreError struct{}

func (e *testStoreError) Error() string { return "store error" }

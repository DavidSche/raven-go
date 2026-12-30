package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRespondOK(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns 200 with success data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondOK(c, gin.H{"key": "value"})

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}

		var resp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if !resp.Success {
			t.Error("Success should be true")
		}
		if resp.Error != nil {
			t.Errorf("Error should be nil, got %v", resp.Error)
		}
	})

	t.Run("returns 200 with nil data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondOK(c, nil)

		if w.Code != http.StatusOK {
			t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
		}

		var resp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if !resp.Success {
			t.Error("Success should be true")
		}
	})

	t.Run("returns 200 with string data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondOK(c, "plain string")

		var resp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if !resp.Success {
			t.Error("Success should be true")
		}
	})
}

func TestRespondCreated(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns 201 with data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondCreated(c, gin.H{"id": "abc"})

		if w.Code != http.StatusCreated {
			t.Errorf("status = %d, want %d", w.Code, http.StatusCreated)
		}

		var resp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if !resp.Success {
			t.Error("Success should be true")
		}
	})

	t.Run("returns 201 with nil data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondCreated(c, nil)

		if w.Code != http.StatusCreated {
			t.Errorf("status = %d, want %d", w.Code, http.StatusCreated)
		}
	})
}

func TestRespondError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns 400 with error details", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondError(c, http.StatusBadRequest, "BAD_REQUEST", "invalid input")

		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
		}

		var resp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if resp.Success {
			t.Error("Success should be false for error")
		}
		if resp.Error == nil {
			t.Fatal("Error should not be nil")
		}
		if resp.Error.Code != "BAD_REQUEST" {
			t.Errorf("Error.Code = %q, want %q", resp.Error.Code, "BAD_REQUEST")
		}
		if resp.Error.Message != "invalid input" {
			t.Errorf("Error.Message = %q, want %q", resp.Error.Message, "invalid input")
		}
	})

	t.Run("returns 500 with error", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondError(c, http.StatusInternalServerError, "INTERNAL", "server error")

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
		}
	})

	t.Run("returns 404 with error", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondError(c, http.StatusNotFound, "NOT_FOUND", "resource not found")

		if w.Code != http.StatusNotFound {
			t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
		}
	})
}

func TestRespondErrorWithData(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("returns 400 with error and data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondErrorWithData(c, http.StatusBadRequest, "VALIDATION_ERROR", "validation failed", gin.H{"field": "name"})

		if w.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", w.Code, http.StatusBadRequest)
		}

		var resp APIResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if resp.Success {
			t.Error("Success should be false")
		}
		if resp.Error == nil {
			t.Fatal("Error should not be nil")
		}
		if resp.Data == nil {
			t.Error("Data should not be nil")
		}
	})

	t.Run("returns 500 with error and nil data", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)

		RespondErrorWithData(c, http.StatusInternalServerError, "ERR", "msg", nil)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", w.Code, http.StatusInternalServerError)
		}
	})
}

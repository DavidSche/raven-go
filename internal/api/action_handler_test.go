package api

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/store/model"
)

func TestValidateActionDef(t *testing.T) {
	t.Run("complete action passes validation", func(t *testing.T) {
		a := model.ActionDef{
			ID:   "action_test",
			Name: "test action",
			Type: "http",
		}
		if err := validateActionDef(a); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("empty id returns error", func(t *testing.T) {
		a := model.ActionDef{
			ID:   "",
			Name: "test",
			Type: "http",
		}
		if err := validateActionDef(a); err == nil {
			t.Error("expected error for empty id, got nil")
		} else if err.Error() != "id is required" {
			t.Errorf("got %q, want %q", err.Error(), "id is required")
		}
	})

	t.Run("empty name returns error", func(t *testing.T) {
		a := model.ActionDef{
			ID:   "action_test",
			Name: "",
			Type: "http",
		}
		if err := validateActionDef(a); err == nil {
			t.Error("expected error for empty name, got nil")
		} else if err.Error() != "name is required" {
			t.Errorf("got %q, want %q", err.Error(), "name is required")
		}
	})

	t.Run("empty type returns error", func(t *testing.T) {
		a := model.ActionDef{
			ID:   "action_test",
			Name: "test",
			Type: "",
		}
		if err := validateActionDef(a); err == nil {
			t.Error("expected error for empty type, got nil")
		} else if err.Error() != "type is required" {
			t.Errorf("got %q, want %q", err.Error(), "type is required")
		}
	})

	t.Run("all fields empty returns first error (id)", func(t *testing.T) {
		a := model.ActionDef{}
		if err := validateActionDef(a); err == nil {
			t.Error("expected error for empty action, got nil")
		} else if err.Error() != "id is required" {
			t.Errorf("got %q, want %q", err.Error(), "id is required")
		}
	})

	t.Run("nil params is valid", func(t *testing.T) {
		a := model.ActionDef{
			ID:     "action_test",
			Name:   "test",
			Type:   "webhook",
			Params: nil,
		}
		if err := validateActionDef(a); err != nil {
			t.Errorf("expected no error for nil params, got: %v", err)
		}
	})
}

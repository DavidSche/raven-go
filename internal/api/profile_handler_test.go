package api

import (
	"testing"
)

func TestValidateProfileRequest(t *testing.T) {
	t.Run("complete profile request passes validation", func(t *testing.T) {
		r := SaveProfileRequest{
			Name: "test-profile",
		}
		if err := validateProfileRequest(r); err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("empty name returns error", func(t *testing.T) {
		r := SaveProfileRequest{
			Name: "",
		}
		if err := validateProfileRequest(r); err == nil {
			t.Error("expected error for empty name, got nil")
		} else if err.Error() != "name is required" {
			t.Errorf("got %q, want %q", err.Error(), "name is required")
		}
	})

	t.Run("profile with only name and optional fields is valid", func(t *testing.T) {
		r := SaveProfileRequest{
			Name:        "my-profile",
			Description: "optional desc",
			ModelKey:    "default",
		}
		if err := validateProfileRequest(r); err != nil {
			t.Errorf("expected no error for valid profile, got: %v", err)
		}
	})
}

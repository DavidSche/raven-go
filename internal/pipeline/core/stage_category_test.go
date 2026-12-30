package core

import (
	"testing"
)

// contains is a simple helper for sub-string check (shared across core tests).
func contains(s, substr string) bool {
	return len(s) >= len(substr) && containsSub(s, substr)
}

func containsSub(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestStageCategoryConstants(t *testing.T) {
	if string(CategoryInput) != "input" {
		t.Errorf("CategoryInput = %q, want %q", CategoryInput, "input")
	}
	if string(CategoryProcessing) != "processing" {
		t.Errorf("CategoryProcessing = %q, want %q", CategoryProcessing, "processing")
	}
	if string(CategoryAnalytics) != "analytics" {
		t.Errorf("CategoryAnalytics = %q, want %q", CategoryAnalytics, "analytics")
	}
	if string(CategoryOutput) != "output" {
		t.Errorf("CategoryOutput = %q, want %q", CategoryOutput, "output")
	}
}

package api

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/inference"
	_ "github.com/DavidSche/raven-go/internal/inference/models"
)

func TestModelTypesContractContainsPatchCore(t *testing.T) {
	found := false
	for _, modelType := range inference.ModelTypeList() {
		if modelType.Value != "patchcore" {
			continue
		}
		found = true
		if modelType.Task != "anomaly" {
			t.Fatalf("PatchCore task = %q, want %q", modelType.Task, "anomaly")
		}
		if modelType.Label != "PatchCore" {
			t.Fatalf("PatchCore label = %q, want %q", modelType.Label, "PatchCore")
		}
	}
	if !found {
		t.Fatal("ModelTypeList does not contain PatchCore")
	}
}

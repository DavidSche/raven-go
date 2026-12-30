// Package anomalyqualification contains the production replay aggregation
// contract for Scenario Qualification Profile v1. It converts immutable
// ground-truth and runtime replay records into Result v1 metrics; it never
// changes thresholds or declares a scenario qualified by itself.
package anomalyqualification

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

func LoadReplayManifestFile(path string) (*ReplayManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read replay manifest: %w", err)
	}
	return DecodeReplayManifest(data)
}

func DecodeReplayManifest(data []byte) (*ReplayManifest, error) {
	var manifest ReplayManifest
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, fmt.Errorf("parse replay manifest: %w", err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func LoadGroundTruthFile(path string) ([]GroundTruthFrame, error) {
	return decodeReplayRecords[GroundTruthFrame](path, "ground truth frames")
}

func LoadRuntimeFramesFile(path string) ([]RuntimeFrame, error) {
	return decodeReplayRecords[RuntimeFrame](path, "runtime frames")
}

func decodeReplayRecords[T any](path string, kind string) ([]T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", kind, err)
	}
	if strings.HasSuffix(strings.ToLower(path), ".jsonl") || strings.HasSuffix(strings.ToLower(path), ".ndjson") {
		return decodeReplayJSONL[T](data, kind)
	}
	return decodeReplayJSON[T](data, kind)
}

func decodeReplayJSON[T any](data []byte, kind string) ([]T, error) {
	var records []T
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&records); err != nil {
		return nil, fmt.Errorf("parse %s: %w", kind, err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, fmt.Errorf("validate %s trailing content: %w", kind, err)
	}
	return records, nil
}

func decodeReplayJSONL[T any](data []byte, kind string) ([]T, error) {
	records := make([]T, 0)
	for number, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var record T
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&record); err != nil {
			return nil, fmt.Errorf("parse %s line %d: %w", kind, number+1, err)
		}
		if err := requireEOF(decoder); err != nil {
			return nil, fmt.Errorf("validate %s line %d trailing content: %w", kind, number+1, err)
		}
		records = append(records, record)
	}
	return records, nil
}

func replayFloatPtr(value float64) *float64 {
	return &value
}

func replayInt64Ptr(value int64) *int64 {
	return &value
}

func SHA256File(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open file for SHA-256: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", fmt.Errorf("hash file: %w", err)
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil)), nil
}

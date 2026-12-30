package utils

import (
	"image"
	"testing"

	"github.com/DavidSche/raven-go/pkg/types"
)

func TestFilterDetections_MinConf(t *testing.T) {
	dets := []*types.Detection{
		{Score: 0.9, Box: image.Rect(0, 0, 100, 100)},
		{Score: 0.3, Box: image.Rect(0, 0, 100, 100)},
	}
	cfg := &FilterConfig{MinConf: 0.5}
	result := FilterDetections(dets, cfg)
	if len(result) != 1 {
		t.Errorf("expected 1, got %d", len(result))
	}
	if result[0].Score != 0.9 {
		t.Errorf("expected score 0.9, got %f", result[0].Score)
	}
}

func TestFilterDetections_MinBoxSize(t *testing.T) {
	dets := []*types.Detection{
		{Score: 0.9, Box: image.Rect(0, 0, 100, 100)},
		{Score: 0.9, Box: image.Rect(0, 0, 5, 5)},
	}
	cfg := &FilterConfig{MinBoxSize: 30}
	result := FilterDetections(dets, cfg)
	if len(result) != 1 {
		t.Errorf("expected 1, got %d", len(result))
	}
}

func TestFilterDetections_MaxObjects(t *testing.T) {
	dets := []*types.Detection{
		{Score: 0.9, Box: image.Rect(0, 0, 100, 100)},
		{Score: 0.8, Box: image.Rect(0, 0, 100, 100)},
		{Score: 0.7, Box: image.Rect(0, 0, 100, 100)},
	}
	cfg := &FilterConfig{MaxObjects: 2}
	result := FilterDetections(dets, cfg)
	if len(result) != 2 {
		t.Errorf("expected 2, got %d", len(result))
	}
}

func TestFilterDetections_FilterClasses(t *testing.T) {
	dets := []*types.Detection{
		{Score: 0.9, ClassID: 0, Box: image.Rect(0, 0, 100, 100)},
		{Score: 0.9, ClassID: 1, Box: image.Rect(0, 0, 100, 100)},
		{Score: 0.9, ClassID: 2, Box: image.Rect(0, 0, 100, 100)},
	}
	cfg := &FilterConfig{FilterClasses: []int{0, 2}}
	result := FilterDetections(dets, cfg)
	if len(result) != 2 {
		t.Errorf("expected 2, got %d", len(result))
	}
}

func TestFilterDetections_NilConfig(t *testing.T) {
	dets := []*types.Detection{
		{Score: 0.9, Box: image.Rect(0, 0, 100, 100)},
	}
	result := FilterDetections(dets, nil)
	if len(result) != 1 {
		t.Errorf("expected 1, got %d", len(result))
	}
}

func TestFilterDetections_Empty(t *testing.T) {
	cfg := &FilterConfig{MinConf: 0.5}
	result := FilterDetections(nil, cfg)
	if len(result) != 0 {
		t.Errorf("expected 0, got %d", len(result))
	}
}

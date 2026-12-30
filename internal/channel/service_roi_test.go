package channel

import (
	"context"
	"errors"
	"testing"

	"github.com/DavidSche/raven-go/internal/store"
	"github.com/DavidSche/raven-go/pkg/types"
)

func TestSetROIPolygons_ReturnsPersistenceError(t *testing.T) {
	svc, _, mockStr := makeSvc(t)
	mockStr.channels["camera-1"] = &store.ChannelRecord{ID: "camera-1"}
	mockStr.saveChannelErr = errors.New("disk full")

	err := svc.SetROIPolygons(context.Background(), "camera-1", []types.ROIPolygonData{
		{ID: "roi-1", Name: "zone", Type: "polygon"},
	})
	if err == nil {
		t.Fatal("SetROIPolygons should fail when persistence fails")
	}
	if mockStr.saveChannelCalls != 1 {
		t.Fatalf("SaveChannel calls = %d, want 1", mockStr.saveChannelCalls)
	}
	if runtimeMgr := svc.runtimeMgr.(*mockRuntimeManager); runtimeMgr.setROIPolygonCalls != 0 {
		t.Fatalf("runtime ROI update calls = %d, want 0", runtimeMgr.setROIPolygonCalls)
	}
}

func TestClearROI_ReturnsPersistenceError(t *testing.T) {
	svc, _, mockStr := makeSvc(t)
	mockStr.channels["camera-1"] = &store.ChannelRecord{ID: "camera-1", ROI: []byte(`[]`)}
	mockStr.saveChannelErr = errors.New("disk full")

	if err := svc.ClearROI(context.Background(), "camera-1"); err == nil {
		t.Fatal("ClearROI should fail when persistence fails")
	}
	if mockStr.saveChannelCalls != 1 {
		t.Fatalf("SaveChannel calls = %d, want 1", mockStr.saveChannelCalls)
	}
	if runtimeMgr := svc.runtimeMgr.(*mockRuntimeManager); runtimeMgr.clearROICalls != 0 {
		t.Fatalf("runtime ROI clear calls = %d, want 0", runtimeMgr.clearROICalls)
	}
}

func TestROIMutations_UpdateRuntimeAfterPersistence(t *testing.T) {
	svc, runtimeMgr, mockStr := makeSvc(t)
	mockStr.channels["camera-1"] = &store.ChannelRecord{ID: "camera-1"}

	if err := svc.SetROIPolygons(context.Background(), "camera-1", []types.ROIPolygonData{
		{ID: "roi-1", Name: "zone", Type: "polygon"},
	}); err != nil {
		t.Fatalf("SetROIPolygons: %v", err)
	}
	if runtimeMgr.setROIPolygonCalls != 1 {
		t.Fatalf("SetROIPolygons runtime calls = %d, want 1", runtimeMgr.setROIPolygonCalls)
	}

	if err := svc.ClearROI(context.Background(), "camera-1"); err != nil {
		t.Fatalf("ClearROI: %v", err)
	}
	if runtimeMgr.clearROICalls != 1 {
		t.Fatalf("ClearROI runtime calls = %d, want 1", runtimeMgr.clearROICalls)
	}
}

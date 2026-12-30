package stages

import (
	"testing"
	"time"
)

func TestStageData_Validate(t *testing.T) {
	// Valid data
	data := &StageData{
		ChannelID: "ch1",
		TaskType:  "detect",
	}
	if err := data.Validate(); err != nil {
		t.Errorf("valid data should pass: %v", err)
	}

	// Nil → error
	var nilData *StageData
	if err := nilData.Validate(); err == nil {
		t.Error("nil StageData should fail validation")
	}

	// Empty ChannelID → error
	data.ChannelID = ""
	if err := data.Validate(); err == nil {
		t.Error("empty ChannelID should fail validation")
	}
	data.ChannelID = "ch1"

	// Empty TaskType → error
	data.TaskType = ""
	if err := data.Validate(); err == nil {
		t.Error("empty TaskType should fail validation")
	}
	data.TaskType = "detect"

	// Metadata key too long → error
	data.Metadata = map[string]string{
		string(make([]byte, 65)): "value",
	}
	if err := data.Validate(); err == nil {
		t.Error("metadata key > 64 chars should fail")
	}
	data.Metadata = nil

	// Metadata value too long → error
	longVal := string(make([]byte, 1025))
	data.Metadata = map[string]string{"key": longVal}
	if err := data.Validate(); err == nil {
		t.Error("metadata value > 1024 chars should fail")
	}
}

func TestStageDataFromRegions(t *testing.T) {
	regions := []*DetectedRegion{
		{
			Label:      "car",
			Score:      0.9,
			TrackID:    1,
			SourceTask: "detect",
		},
		{
			Label:      "person",
			Score:      0.85,
			TrackID:    2,
			SourceTask: "detect",
		},
	}

	data := StageDataFromRegions("ch1", "reid", 100, 30*time.Millisecond, regions)
	if data == nil {
		t.Fatal("StageDataFromRegions returned nil")
	}
	if data.ChannelID != "ch1" {
		t.Errorf("ChannelID = %s, want ch1", data.ChannelID)
	}
	if data.TaskType != "reid" {
		t.Errorf("TaskType = %s, want reid", data.TaskType)
	}
	if data.FrameID != 100 {
		t.Errorf("FrameID = %d, want 100", data.FrameID)
	}
	if len(data.Regions) != 2 {
		t.Fatalf("got %d regions, want 2", len(data.Regions))
	}
	if data.Regions[0].Label != "car" {
		t.Errorf("region[0].Label = %s, want car", data.Regions[0].Label)
	}
	if data.Regions[1].Label != "person" {
		t.Errorf("region[1].Label = %s, want person", data.Regions[1].Label)
	}
}

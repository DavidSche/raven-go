package tracker

import (
	"testing"
)

func TestHungarianMatcher_EmptyTracks(t *testing.T) {
	m := NewHungarianMatcher()
	// 无轨迹，有检测
	matches, unmatchedRows, unmatchedCols := m.Match(nil, 0.8)
	if len(matches) != 0 {
		t.Errorf("expected 0 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_EmptyDetections(t *testing.T) {
	m := NewHungarianMatcher()
	// 有轨迹，无检测
	costMatrix := make([][]float32, 3)
	for i := range costMatrix {
		costMatrix[i] = make([]float32, 0)
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.8)
	if len(matches) != 0 {
		t.Errorf("expected 0 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 3 {
		t.Errorf("expected 3 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_PerfectMatch(t *testing.T) {
	m := NewHungarianMatcher()
	// 2 tracks, 2 detections — 完美匹配 (IoU=1.0 → 距离≈0)
	costMatrix := [][]float32{
		{0.0, 0.9},
		{0.9, 0.0},
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.8)
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}

	// 验证匹配对正确：track 0 → det 0, track 1 → det 1
	for _, m := range matches {
		if m[0] != m[1] {
			t.Errorf("expected diagonal match, got [%d, %d]", m[0], m[1])
		}
	}
}

func TestHungarianMatcher_ThresholdRejects(t *testing.T) {
	m := NewHungarianMatcher()
	// 3 tracks, 3 detections, 所有距离 > 阈值
	costMatrix := [][]float32{
		{0.9, 1.0, 1.0},
		{1.0, 0.9, 1.0},
		{1.0, 1.0, 0.9},
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.5)
	if len(matches) != 0 {
		t.Errorf("expected 0 matches (all above thresh), got %d", len(matches))
	}
	if len(unmatchedRows) != 3 {
		t.Errorf("expected 3 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 3 {
		t.Errorf("expected 3 unmatched cols, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_MoreTracksThanDetections(t *testing.T) {
	m := NewHungarianMatcher()
	// 3 tracks, 2 detections
	costMatrix := [][]float32{
		{0.1, 0.9},
		{0.9, 0.1},
		{0.8, 0.8},
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.8)
	// 至少应有 2 个匹配
	if len(matches) < 2 {
		t.Errorf("expected at least 2 matches, got %d", len(matches))
	}
	// 至少应有 1 行未匹配
	if len(unmatchedRows) < 1 {
		t.Errorf("expected at least 1 unmatched row, got %d", len(unmatchedRows))
	}
	// 所有检测应被匹配
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_MoreDetectionsThanTracks(t *testing.T) {
	m := NewHungarianMatcher()
	// 2 tracks, 3 detections
	costMatrix := [][]float32{
		{0.1, 0.9, 0.9},
		{0.9, 0.1, 0.9},
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.8)
	if len(matches) < 2 {
		t.Errorf("expected at least 2 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) < 1 {
		t.Errorf("expected at least 1 unmatched col, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_SingleTrackSingleDetection(t *testing.T) {
	m := NewHungarianMatcher()
	costMatrix := [][]float32{
		{0.1},
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.8)
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	if matches[0][0] != 0 || matches[0][1] != 0 {
		t.Errorf("expected match [0,0], got %v", matches[0])
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows")
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols")
	}
}

func TestHungarianMatcher_LargeMatrix(t *testing.T) {
	m := NewHungarianMatcher()
	// 10×10 对角矩阵：每个 track 对应一个 detection，距离 ≈ 0（完美匹配）
	n := 10
	costMatrix := make([][]float32, n)
	for i := range costMatrix {
		costMatrix[i] = make([]float32, n)
		for j := range costMatrix[i] {
			if i == j {
				costMatrix[i][j] = 0.0
			} else {
				costMatrix[i][j] = 1.0
			}
		}
	}

	matches, unmatchedRows, unmatchedCols := m.Match(costMatrix, 0.8)
	if len(matches) != n {
		t.Errorf("expected %d matches, got %d", n, len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows")
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols")
	}
}

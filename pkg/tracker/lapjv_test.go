package tracker

import (
	"math"
	"testing"
)

// ─── lapjv helper ─────────────────────────────────────

// solveAssignment 使用 LAPJV 求解最优分配并返回总成本
func solveAssignment(cost [][]float64) (totalCost float64, assignment []int, err error) {
	n := len(cost)
	if n == 0 {
		return 0, nil, nil
	}
	x := make([]int, n)
	y := make([]int, n)

	_, err = lapjv(n, cost, x, y)
	if err != nil {
		return 0, nil, err
	}

	assignment = make([]int, n)
	for i := 0; i < n; i++ {
		assignment[i] = x[i]
		if x[i] >= 0 && x[i] < n {
			totalCost += cost[i][x[i]]
		}
	}

	return totalCost, assignment, nil
}

// verifyAssignment 验证分配是否有效（每行一列、每列一行）
func verifyAssignment(t *testing.T, n int, assignment []int) {
	t.Helper()
	if len(assignment) != n {
		t.Fatalf("expected assignment length %d, got %d", n, len(assignment))
	}

	// 检查每列是否被恰好分配一次
	colUsed := make([]bool, n)
	for i, j := range assignment {
		if j < 0 || j >= n {
			t.Errorf("row %d assigned to invalid column %d", i, j)
			continue
		}
		if colUsed[j] {
			t.Errorf("column %d assigned to multiple rows (duplicate at row %d)", j, i)
		}
		colUsed[j] = true
	}

	// 检查是否所有列都被分配
	for j := 0; j < n; j++ {
		if !colUsed[j] {
			t.Errorf("column %d is unassigned", j)
		}
	}
}

// ─── 基本测试 ─────────────────────────────────────────

func TestLapjv_2x2_Simple(t *testing.T) {
	cost := [][]float64{
		{1.0, 2.0},
		{3.0, 4.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 2, assignment)

	// 最优分配：第0行→0 (1.0)，第1行→1 (4.0)，总成本=5.0
	if math.Abs(totalCost-5.0) > 1e-6 {
		t.Errorf("expected total cost 5.0, got %f", totalCost)
	}
}

func TestLapjv_2x2_Swap(t *testing.T) {
	// 最优解为交叉分配
	cost := [][]float64{
		{5.0, 1.0},
		{2.0, 10.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 2, assignment)

	// 最优分配：第0行→1 (1.0)，第1行→0 (2.0)，总成本=3.0
	if math.Abs(totalCost-3.0) > 1e-6 {
		t.Errorf("expected total cost 3.0, got %f", totalCost)
	}
}

func TestLapjv_3x3_Identity(t *testing.T) {
	cost := [][]float64{
		{1.0, 2.0, 3.0},
		{4.0, 1.0, 5.0},
		{6.0, 7.0, 1.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 3, assignment)

	// 最优分配：第0行→0 (1.0)，第1行→1 (1.0)，第2行→2 (1.0)，总成本=3.0
	if math.Abs(totalCost-3.0) > 1e-6 {
		t.Errorf("expected total cost 3.0, got %f", totalCost)
	}
}

func TestLapjv_3x3_AllSame(t *testing.T) {
	cost := [][]float64{
		{5.0, 5.0, 5.0},
		{5.0, 5.0, 5.0},
		{5.0, 5.0, 5.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 3, assignment)

	// 所有分配成本相同，总成本=15.0
	if math.Abs(totalCost-15.0) > 1e-6 {
		t.Errorf("expected total cost 15.0, got %f", totalCost)
	}
}

// ─── 边缘情况 ─────────────────────────────────────────

func TestLapjv_1x1(t *testing.T) {
	cost := [][]float64{
		{42.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 1, assignment)

	if math.Abs(totalCost-42.0) > 1e-6 {
		t.Errorf("expected total cost 42.0, got %f", totalCost)
	}
	if assignment[0] != 0 {
		t.Errorf("expected assignment[0]=0, got %d", assignment[0])
	}
}

func TestLapjv_4x4_Zeros(t *testing.T) {
	// 全零成本矩阵，任何分配都应该可行
	cost := [][]float64{
		{0, 0, 0, 0},
		{0, 0, 0, 0},
		{0, 0, 0, 0},
		{0, 0, 0, 0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 4, assignment)

	if totalCost != 0 {
		t.Errorf("expected total cost 0.0, got %f", totalCost)
	}
}

func TestLapjv_5x5_MixedRange(t *testing.T) {
	cost := [][]float64{
		{10.0, 20.0, 30.0, 40.0, 50.0},
		{50.0, 10.0, 20.0, 30.0, 40.0},
		{40.0, 50.0, 10.0, 20.0, 30.0},
		{30.0, 40.0, 50.0, 10.0, 20.0},
		{20.0, 30.0, 40.0, 50.0, 10.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 5, assignment)

	// 最优分配：每行分配至对角线元素 10.0，总成本=50.0
	if math.Abs(totalCost-50.0) > 1e-6 {
		t.Errorf("expected total cost 50.0, got %f (assignment: %v)", totalCost, assignment)
	}
}

func TestLapjv_4x4_Random(t *testing.T) {
	cost := [][]float64{
		{12.0, 7.0, 9.0, 3.0},
		{8.0, 11.0, 6.0, 14.0},
		{4.0, 5.0, 10.0, 2.0},
		{15.0, 1.0, 13.0, 16.0},
	}

	totalCost, assignment, err := solveAssignment(cost)
	if err != nil {
		t.Fatalf("lapjv failed: %v", err)
	}

	verifyAssignment(t, 4, assignment)

	// 验证成本至少是最低可能（暴力验证的小规模）：
	// 用穷举法求最小成本
	bruteForceMin := bruteForceAssignment(cost)
	if totalCost > bruteForceMin+1e-6 {
		t.Errorf("lapjv cost %f is greater than brute-force minimum %f (assignment: %v)",
			totalCost, bruteForceMin, assignment)
	}
}

// bruteForceAssignment 对 n≤6 的矩阵穷举所有排列求最小成本
func bruteForceAssignment(cost [][]float64) float64 {
	n := len(cost)
	if n > 6 {
		panic("bruteForceAssignment only supports n <= 6")
	}
	perm := make([]int, n)
	for i := 0; i < n; i++ {
		perm[i] = i
	}
	minCost := math.Inf(1)

	var generate func(int)
	generate = func(pos int) {
		if pos == n {
			var total float64
			for i, j := range perm {
				total += cost[i][j]
			}
			if total < minCost {
				minCost = total
			}
			return
		}
		for i := pos; i < n; i++ {
			perm[pos], perm[i] = perm[i], perm[pos]
			generate(pos + 1)
			perm[pos], perm[i] = perm[i], perm[pos]
		}
	}

	generate(0)
	return minCost
}

// ─── 匈牙利匹配器测试 (matcher integrates lapjv) ────

func TestHungarianMatcher_Basic(t *testing.T) {
	matcher := NewHungarianMatcher()

	// 3行 × 3列，IoU成本矩阵（值越小越匹配）
	costMatrix := [][]float32{
		{0.1, 0.8, 0.9},
		{0.9, 0.2, 0.7},
		{0.8, 0.9, 0.3},
	}

	matches, unmatchedRows, unmatchedCols := matcher.Match(costMatrix, 0.5)

	// 三个轨迹应各自匹配到最近的检测
	if len(matches) != 3 {
		t.Errorf("expected 3 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}

	// 验证每个匹配的成本不超过阈值
	for _, m := range matches {
		if costMatrix[m[0]][m[1]] > 0.5 {
			t.Errorf("match (%d,%d) has cost %f, exceeding threshold 0.5",
				m[0], m[1], costMatrix[m[0]][m[1]])
		}
	}
}

func TestHungarianMatcher_ThreshFiltering(t *testing.T) {
	matcher := NewHungarianMatcher()

	// 部分匹配成本超过阈值
	costMatrix := [][]float32{
		{0.1, 0.9},
		{0.8, 0.2},
	}

	matches, unmatchedRows, unmatchedCols := matcher.Match(costMatrix, 0.5)

	// 只应有2个匹配（两个都是低成本匹配）
	if len(matches) != 2 {
		t.Errorf("expected 2 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_AllAboveThresh(t *testing.T) {
	matcher := NewHungarianMatcher()

	costMatrix := [][]float32{
		{0.8, 0.9},
		{0.9, 0.85},
	}

	matches, unmatchedRows, _ := matcher.Match(costMatrix, 0.5)

	// 所有匹配成本超过阈值，不应有匹配
	if len(matches) != 0 {
		t.Errorf("expected 0 matches (all above thresh), got %d", len(matches))
	}
	if len(unmatchedRows) != 2 {
		t.Errorf("expected 2 unmatched rows, got %d", len(unmatchedRows))
	}
}

func TestHungarianMatcher_EmptyCostMatrix(t *testing.T) {
	matcher := NewHungarianMatcher()

	t.Run("zero rows", func(t *testing.T) {
		costMatrix := [][]float32{}
		matches, unmatchedRows, unmatchedCols := matcher.Match(costMatrix, 0.5)
		if len(matches) != 0 {
			t.Errorf("expected 0 matches, got %d", len(matches))
		}
		if len(unmatchedRows) != 0 {
			t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
		}
		if len(unmatchedCols) != 0 {
			t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
		}
	})

	t.Run("zero cols", func(t *testing.T) {
		costMatrix := [][]float32{{}}
		matches, unmatchedRows, _ := matcher.Match(costMatrix, 0.5)
		if len(matches) != 0 {
			t.Errorf("expected 0 matches, got %d", len(matches))
		}
		if len(unmatchedRows) != 1 {
			t.Errorf("expected 1 unmatched row, got %d", len(unmatchedRows))
		}
	})
}

func TestHungarianMatcher_MoreRowsThanCols(t *testing.T) {
	matcher := NewHungarianMatcher()

	// 3行 × 2列 — 至少 1 行无法匹配
	costMatrix := [][]float32{
		{0.1, 0.9},
		{0.9, 0.2},
		{0.8, 0.7},
	}

	matches, unmatchedRows, unmatchedCols := matcher.Match(costMatrix, 0.5)

	if len(matches) != 2 {
		t.Errorf("expected 2 matches (limited by cols), got %d", len(matches))
	}
	if len(unmatchedRows) != 1 {
		t.Errorf("expected 1 unmatched row, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 0 {
		t.Errorf("expected 0 unmatched cols, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_MoreColsThanRows(t *testing.T) {
	matcher := NewHungarianMatcher()

	// 2行 × 3列 — 至少 1 列无法匹配
	costMatrix := [][]float32{
		{0.1, 0.9, 0.8},
		{0.9, 0.2, 0.7},
	}

	matches, unmatchedRows, unmatchedCols := matcher.Match(costMatrix, 0.5)

	if len(matches) != 2 {
		t.Errorf("expected 2 matches, got %d", len(matches))
	}
	if len(unmatchedRows) != 0 {
		t.Errorf("expected 0 unmatched rows, got %d", len(unmatchedRows))
	}
	if len(unmatchedCols) != 1 {
		t.Errorf("expected 1 unmatched col, got %d", len(unmatchedCols))
	}
}

func TestHungarianMatcher_NegativeCosts(t *testing.T) {
	matcher := NewHungarianMatcher()

	// LAPJV 支持负成本（虽然 IoU 距离通常非负）
	costMatrix := [][]float32{
		{-1.0, 2.0},
		{2.0, -1.0},
	}

	matches, _, _ := matcher.Match(costMatrix, 0.5)
	// Negative costs can still produce valid matches
	if len(matches) != 2 {
		t.Errorf("expected 2 matches with negative costs, got %d", len(matches))
	}
}

// ─── HungarianMatcher 接口 ────────────────────────────

func TestHungarianMatcher_ImplementsMatcher(t *testing.T) {
	var m Matcher = NewHungarianMatcher()
	_ = m // compile-time interface check
}

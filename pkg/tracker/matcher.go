package tracker

// Matcher 关联器接口 — 所有 tracker 复用
// costMatrix 统一为距离矩阵（值越小越匹配，0=完美匹配）
type Matcher interface {
	// Match 执行关联匹配
	// costMatrix: 距离矩阵 [rows][cols]，值越小越匹配
	// thresh: 距离阈值，超过此值的匹配被拒绝
	// 返回：匹配对 [行索引, 列索引]，未匹配行，未匹配列
	Match(costMatrix [][]float32, thresh float32) (
		matches [][2]int, unmatchedRows, unmatchedCols []int)
}

// HungarianMatcher 基于 LAPJV 的匈牙利算法
type HungarianMatcher struct{}

// NewHungarianMatcher 创建匈牙利匹配器
func NewHungarianMatcher() *HungarianMatcher {
	return &HungarianMatcher{}
}

// Match 执行匈牙利算法关联
func (m *HungarianMatcher) Match(costMatrix [][]float32, thresh float32) (
	matches [][2]int, unmatchedRows, unmatchedCols []int) {

	nRows := len(costMatrix)
	if nRows == 0 {
		// No tracks to match — all detections are unmatched columns
		return nil, nil, nil
	}
	nCols := len(costMatrix[0])
	if nCols == 0 {
		// No detections to match — all tracks are unmatched rows
		for i := 0; i < nRows; i++ {
			unmatchedRows = append(unmatchedRows, i)
		}
		return
	}

	// 构建 LAPJV 需要的方阵
	n := nRows + nCols
	cost := make([][]float64, n)
	for i := range cost {
		cost[i] = make([]float64, n)
		costMax := float64(thresh) / 2.0
		for j := range cost[i] {
			cost[i][j] = costMax
		}
	}

	// 右下角置零（虚拟行列之间无成本）
	for i := nRows; i < n; i++ {
		for j := nCols; j < n; j++ {
			cost[i][j] = 0
		}
	}

	// 填入实际成本
	for i := 0; i < nRows; i++ {
		for j := 0; j < nCols; j++ {
			cost[i][j] = float64(costMatrix[i][j])
		}
	}

	x := make([]int, n)
	y := make([]int, n)

	_, _ = lapjv(n, cost, x, y)

	// 提取结果
	for i := 0; i < nRows; i++ {
		if x[i] < nCols {
			if costMatrix[i][x[i]] <= thresh {
				matches = append(matches, [2]int{i, x[i]})
			} else {
				unmatchedRows = append(unmatchedRows, i)
			}
		} else {
			unmatchedRows = append(unmatchedRows, i)
		}
	}

	for j := 0; j < nCols; j++ {
		if y[j] < 0 || y[j] >= nRows {
			unmatchedCols = append(unmatchedCols, j)
		} else {
			found := false
			for _, m := range matches {
				if m[1] == j {
					found = true
					break
				}
			}
			if !found {
				unmatchedCols = append(unmatchedCols, j)
			}
		}
	}

	return
}

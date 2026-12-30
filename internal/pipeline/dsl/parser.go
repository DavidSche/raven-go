package dsl

import (
	"fmt"
)

func ParseCondition(cond Condition) (ConditionEvaluator, error) {
	if cond.IsLeaf() {
		// 不变量：IsLeaf() 定义即 Fact != ""（见 ast.go），叶子分支无需再判空 fact。
		// m5: 初始化 RoiRefs 字段，使 PreparseRoiRefs 优化路径生效。
		return &FactCondition{
			Fact:     cond.Fact,
			Operator: cond.Operator,
			Value:    cond.Value,
			RoiRefs:  roiRefsToAny(cond.RoiRefs),
		}, nil
	}

	if len(cond.All) > 0 {
		children := make([]ConditionEvaluator, 0, len(cond.All))
		for i, child := range cond.All {
			eval, err := ParseCondition(child)
			if err != nil {
				return nil, fmt.Errorf("all[%d]: %w", i, err)
			}
			children = append(children, eval)
		}
		return &AllCondition{Children: children}, nil
	}

	if len(cond.Any) > 0 {
		children := make([]ConditionEvaluator, 0, len(cond.Any))
		for i, child := range cond.Any {
			eval, err := ParseCondition(child)
			if err != nil {
				return nil, fmt.Errorf("any[%d]: %w", i, err)
			}
			children = append(children, eval)
		}
		return &AnyCondition{Children: children}, nil
	}

	return nil, fmt.Errorf("condition must have fact, all, or any")
}

// roiRefsToAny 将 []string 形式的 ROI 引用列表转换为 FactCondition.RoiRefs 所需的 []any。
// m5: 用于在 ParseCondition / extractTriggerFromWhen 中预填充 RoiRefs 字段。
func roiRefsToAny(refs []string) []any {
	if len(refs) == 0 {
		return nil
	}
	out := make([]any, 0, len(refs))
	for _, r := range refs {
		out = append(out, r)
	}
	return out
}

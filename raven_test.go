package raven

import "testing"

// TestPackageCompilation 验证根包编译正确。
func TestPackageCompilation(t *testing.T) {
	// 该测试仅确保包可被编译且无循环依赖。
	// doc.go 中 export 了 package raven，无其他导出符号。
	_ = struct{}{}
}

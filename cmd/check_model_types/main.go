package main

import (
	"fmt"

	// Import all model adapters to trigger their init() registration
	"github.com/DavidSche/raven-go/internal/inference"
	_ "github.com/DavidSche/raven-go/internal/inference/models"
)

// 发版构建时由 -ldflags "-X main.version=... -X main.commit=... -X main.buildDate=..." 注入
// （见 scripts/build.sh / scripts/build.ps1）
//
//nolint:unused // 仅经 ldflags -X 注入的构建信息，代码内无引用
var (
	version   = "dev"
	commit    = "none"
	buildDate = "unknown"
)

func main() {
	types := inference.ModelTypeList()
	fmt.Println("=== Registered Model Types ===")
	for _, mt := range types {
		fmt.Printf("  Value: %-15s | Label: %-20s | Task: %-15s\n", mt.Value, mt.Label, mt.Task)
	}
	fmt.Println("==============================")

	// Also check InferTaskFromType
	fmt.Println("\n=== InferTaskFromType ===")
	testTypes := []string{"dfine", "d-fine", "dfine-seg", "d-fine-seg", "yolo26", "rf-detr"}
	for _, t := range testTypes {
		task := inference.InferTaskFromType(t)
		fmt.Printf("  %-15s → %s\n", t, task)
	}
	fmt.Println("==============================")
}

#!/usr/bin/env bash
# ============================================================================
# raven-go 本地质量门禁（bash 版，Git Bash / Linux / macOS 通用）
#
# 执行顺序：gofmt 检查 → go build → go vet → golangci-lint
# 任一步失败即中止并返回非零退出码（阻止提交/推送）。
#
# 用法：
#   ./lint.sh             # 全量检查
#   ./lint.sh --fix       # 自动修复可修复项（gofmt -w + golangci-lint --fix）后全量检查
# ============================================================================
set -euo pipefail
cd "$(dirname "$0")"

FIX_MODE=0
if [[ "${1:-}" == "--fix" ]]; then
  FIX_MODE=1
fi

echo "==> [1/4] gofmt"
if [[ $FIX_MODE -eq 1 ]]; then
  gofmt -w $(find . -name '*.go' -not -path './.git/*')
  echo "    gofmt -w done"
else
  DIRTY=$(gofmt -l . 2>/dev/null | grep -v '^\.git' || true)
  if [[ -n "$DIRTY" ]]; then
    echo "    ✗ 以下文件未通过 gofmt（运行 ./lint.sh --fix 自动修复）："
    echo "$DIRTY"
    exit 1
  fi
  echo "    ✓ clean"
fi

echo "==> [2/4] go build ./..."
go build ./...

echo "==> [3/4] go vet ./..."
go vet ./...

echo "==> [4/4] golangci-lint run ./..."
if ! command -v golangci-lint >/dev/null 2>&1; then
  echo "    ✗ golangci-lint 未安装。安装：go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest"
  exit 1
fi
if [[ $FIX_MODE -eq 1 ]]; then
  golangci-lint run --fix ./...
else
  golangci-lint run ./...
fi

echo ""
echo "✅ 全部通过：gofmt / go build / go vet / golangci-lint"

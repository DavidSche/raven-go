#!/usr/bin/env bash
# ============================================================================
# 安装 raven-go git hooks（core.hooksPath 指向本目录）
# 用法：bash scripts/git-hooks/install.sh
# 卸载：git config --unset core.hooksPath
# ============================================================================
set -euo pipefail
cd "$(dirname "$0")/../.."  # 仓库根目录

# 确保钩子可执行（Windows Git Bash 下无 +x 也能被 git 以 sh 执行，双保险）
chmod +x scripts/git-hooks/pre-commit 2>/dev/null || true

git config core.hooksPath scripts/git-hooks
echo "✅ pre-commit 钩子已安装（core.hooksPath = scripts/git-hooks）"
echo "   当前生效的钩子：$(git config core.hooksPath)"

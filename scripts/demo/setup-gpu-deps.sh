#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——GPU 依赖一键部署（CUDA 12.9 运行库 + cuDNN 9.26）
#
# 背景（2026-09-18 实测）：ORT 1.30（cuda12 变体）CUDA EP 依赖链（PE 导入表实证）：
#   静态：cublasLt64_12 / cublas64_12 / cudart64_12 + 运行时探测 cuDNN 9.x
# 系统环境两处缺口：
#   - cuDNN 9.2.1 缺 1.30 新导出符号（LoadLibrary Error 127）
#   - CUDA 运行库 12.2 对 1.30 构建基线过旧（Error 1114，DllMain 初始化失败）
#
# 本脚本将修复版部署到本地目录（不改系统 PATH、不需要 NVIDIA 账号登录）：
#   1. pip download nvidia-cudnn-cu12==9.26.0.51（PyPI 官方 NVIDIA wheel，
#      连带完整 CUDA 12.9 依赖链：cuda-runtime/cublas/nvrtc/cufft/curand/
#      cusolver/cusparse/nvjitlink——即 run-demo 实测通过的同一组合）
#   2. 解包全部 wheel 的 DLL，平铺部署到 GPU_DEPS_DIR
#   3. 校验关键 DLL 完整性并落 manifest
#
# PATH 注入由 run-demo.sh 启动时按进程前置完成（GPU_DEPS_DIR 约定共享），
# 系统环境零改动，删除部署目录即可回退。
#
# 用法：
#   bash scripts/demo/setup-gpu-deps.sh                 # 幂等安装（完整则跳过）
#   bash scripts/demo/setup-gpu-deps.sh --force         # 重新下载部署
#   bash scripts/demo/setup-gpu-deps.sh --verify-only   # 只校验不安装
#
# 环境变量：
#   GPU_DEPS_DIR  部署目录（默认 /d/devtool/cuda-runtime-12.9/bin，与
#                 run-demo.sh 注入路径一致；自定义后 run-demo 需同名变量）
#   CUDNN_VERSION cuDNN 版本（默认 9.26.0.51，2026-09-18 实测组合）
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RAVEN_GO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"

MODE="install"
for arg in "$@"; do
  case "$arg" in
    --force)      MODE="force" ;;
    --verify-only) MODE="verify" ;;
    *) echo "未知参数: $arg（支持 --force / --verify-only）"; exit 2 ;;
  esac
done

GPU_DEPS_DIR="${GPU_DEPS_DIR:-/d/devtool/cuda-runtime-12.9/bin}"
CUDNN_VERSION="${CUDNN_VERSION:-9.26.0.51}"
# wheel 缓存/临时文件/HTTP 缓存全部隔离到部署盘（与部署目录同盘），
# 避免系统盘空间依赖（2026-09-18 实测：C 盘满导致 pip Errno 28）。
# 纯字符串计算父目录（父目录可能尚不存在，不能用 cd）。
GPU_DEPS_PARENT="$(dirname "$GPU_DEPS_DIR")"
WORK_DIR="${GPU_DEPS_WORK_DIR:-$GPU_DEPS_PARENT/.wheel-cache}"
MANIFEST="$GPU_DEPS_DIR/.raven-gpu-deps-manifest"

# 下载清单：显式列出，与 2026-09-18 实测部署的 DLL 集一一对应。
# 注意：nvidia-cudnn-cu12 的 pip 依赖链只有 cublas+nvrtc（不会自动拉
# cudart/cufft/curand/cusolver/cusparse/nvjitlink），必须显式列出。
# 版本取自 2026-09-18 PyPI 实测组合（CUDA 12.9.x 线）。
WHEELS=(
  "nvidia-cudnn-cu12==$CUDNN_VERSION"
  "nvidia-cuda-runtime-cu12==12.9.79"
  "nvidia-cublas-cu12==12.9.2.10"
  "nvidia-cuda-nvrtc-cu12==12.9.86"
)

# 预检：wheel 约 3.5GB + 解包 DLL 约 1.1GB，部署盘峰值需约 5GB
check_disk_space() {
  local avail_mb
  avail_mb=$(df -Pm "$WORK_DIR" 2>/dev/null | awk 'NR==2{print $4}')
  if [ -n "$avail_mb" ] && [ "$avail_mb" -lt 5000 ]; then
    echo "FAIL: 部署盘可用空间不足（${avail_mb}MB < 5000MB）。wheel+解包峰值约 5GB；"
    echo "      可设 GPU_DEPS_WORK_DIR 指向其它盘，或清理后重试"
    exit 1
  fi
}

# 部署完整性判据（与 run-demo.sh 注入条件同口径）
verify_deployment() {
  local missing=()
  # 关键 DLL：CUDA 运行库三元组（provider 静态导入，PE 导入表实证）+
  # cuDNN 主干三件（9.x 平铺 DLL 集）。cufft/curand/cusolver/cusparse 为
  # cuDNN 可选伴生库（本仓推理路径未触），不列为必需。
  local required=(
    cudart64_12.dll cublas64_12.dll cublasLt64_12.dll
    cudnn64_9.dll cudnn_ops64_9.dll cudnn_cnn64_9.dll
  )
  for dll in "${required[@]}"; do
    [ -f "$GPU_DEPS_DIR/$dll" ] || missing+=("$dll")
  done
  if [ ${#missing[@]} -gt 0 ]; then
    echo "缺失: ${missing[*]}"
    return 1
  fi
  echo "关键 DLL 完整（${#required[@]} 项 + 全目录 $(ls "$GPU_DEPS_DIR" | wc -l) 个文件）"
  return 0
}

case "$MODE" in
  verify)
    echo "== 校验部署完整性：$GPU_DEPS_DIR =="
    if [ ! -d "$GPU_DEPS_DIR" ]; then
      echo "部署目录不存在。执行: bash scripts/demo/setup-gpu-deps.sh"
      exit 1
    fi
    if verify_deployment && [ -f "$MANIFEST" ]; then
      echo "manifest: $(head -1 "$MANIFEST" 2>/dev/null)"
      echo "VERIFY OK（run-demo.sh 启动时会自动 PATH 前置注入）"
      exit 0
    fi
    echo "VERIFY FAIL（部署不完整或缺 manifest）"
    exit 1
    ;;
esac

# ---------------------------------------------------------------- 安装模式
echo "== GPU 依赖部署（cuDNN $CUDNN_VERSION + CUDA 12.9 运行库链）=="
echo "   部署目录: $GPU_DEPS_DIR"

# 幂等：已完整且非 --force → 跳过
if [ "$MODE" = "install" ] && [ -d "$GPU_DEPS_DIR" ] && verify_deployment >/dev/null 2>&1; then
  echo "已部署且完整（幂等跳过）。复验: bash scripts/demo/setup-gpu-deps.sh --verify-only；重装: --force"
  exit 0
fi

# 前置检查：python/pip
PY="${PYTHON:-python}"
command -v "$PY" >/dev/null 2>&1 || { echo "FAIL: 未找到 python（wheel 下载/解包依赖）"; exit 1; }
"$PY" -m pip --version >/dev/null 2>&1 || { echo "FAIL: python -m pip 不可用"; exit 1; }

mkdir -p "$GPU_DEPS_DIR" "$WORK_DIR/pip-cache"
check_disk_space

echo "== [1/3] pip download ${#WHEELS[@]} 个 wheel（实测组合，见脚本头注释）=="
if [ "$MODE" = "force" ]; then
  rm -rf "$WORK_DIR"
  mkdir -p "$WORK_DIR/pip-cache"
fi
# pip 全程隔离：wheel 落 WORK_DIR，临时文件（TMP/TEMP/TMPDIR）与 HTTP 缓存
# （PIP_CACHE_DIR）也指向部署盘——不写系统盘、不污染全局 pip 缓存
for req in "${WHEELS[@]}"; do
  echo "   下载: $req"
  TMP="$WORK_DIR" TEMP="$WORK_DIR" TMPDIR="$WORK_DIR" PIP_CACHE_DIR="$WORK_DIR/pip-cache" \
    "$PY" -m pip download "$req" --only-binary=:all: --no-deps -d "$WORK_DIR" -q \
    || { echo "FAIL: wheel 下载失败（$req）；检查网络/PyPI 可达/磁盘空间"; exit 1; }
done
ls "$WORK_DIR"/nvidia_*.whl | wc -l | xargs echo "   下载 wheel 数:"

echo "== [2/3] 解包 DLL → $GPU_DEPS_DIR =="
"$PY" - "$WORK_DIR" "$GPU_DEPS_DIR" << 'PYEOF'
import glob, os, sys, zipfile
work, dest = sys.argv[1], sys.argv[2]
total = 0
for whl in sorted(glob.glob(os.path.join(work, "nvidia_*.whl"))):
    n = 0
    with zipfile.ZipFile(whl) as z:
        for name in z.namelist():
            if name.lower().endswith(".dll"):
                # 平铺：nvidia wheel 的 bin/ 目录结构 → 单一目录（Windows 加载按 PATH 扁平搜索）
                z.extract(name, dest)
                src = os.path.join(dest, name)
                flat = os.path.join(dest, os.path.basename(name))
                if os.path.abspath(src) != os.path.abspath(flat):
                    os.replace(src, flat)
                n += 1
    total += n
    print(f"   {os.path.basename(whl)}: {n} DLL")
print(f"共解包 {total} 个 DLL")
PYEOF
[ $? -eq 0 ] || { echo "FAIL: 解包失败"; exit 1; }

echo "== [3/3] 完整性校验 + manifest =="
if ! verify_deployment; then
  echo "FAIL: 部署不完整（wheel 内容异常？）"
  exit 1
fi
{
  echo "raven-gpu-deps manifest"
  echo "date: $(date '+%Y-%m-%d %H:%M:%S')"
  echo "cudnn: $CUDNN_VERSION (nvidia-cudnn-cu12, PyPI)"
  echo "cuda-runtime chain: 12.9.x（显式清单，与 2026-09-18 实测部署一致）"
  echo "wheels:"
  ls "$WORK_DIR"/nvidia_*.whl | xargs -n1 basename | sed 's/^/  /'
} > "$MANIFEST"
echo "manifest: $MANIFEST"

# 清理提示（wheel 留作离线重装；磁盘紧张可删）
echo "$WORK_DIR 保留 wheel 缓存（离线重装可复用；可整目录删除）"

cat << 'TIP'

部署完成。后续：
  - run-demo.sh 启动时自动 PATH 前置注入（无需手工配置）
  - 复验: bash scripts/demo/setup-gpu-deps.sh --verify-only
  - 回退: 删除部署目录即可（系统 PATH 全程未改动）
  - GPU 引擎复核: 演示日志 grep useCuda 应为 true
TIP

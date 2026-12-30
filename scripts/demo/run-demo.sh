#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——主入口
#
# 隔离原则（2026-09-18 实测修正）：演示使用独立端口/独立 SQLite 库/独立日志，
# 绝不连主库（主库历史通道会自动拉流跑推理，干扰演示且互相污染）。
#
# 用法：
#   bash scripts/demo/run-demo.sh --start-server    # 全流程（推荐）
#   bash scripts/demo/run-demo.sh --keep            # 结束后保留服务器运行
#   STAGE=s0 bash scripts/demo/run-demo.sh          # 只跑单阶段（联调用）
#
# 环境变量（全部可选）：
#   DEMO_PORT       演示端口，默认 17070（与主服务 7070 隔离）
#   DEMO_BASE_URL   默认 http://localhost:$DEMO_PORT
#   DEMO_ADMIN_USER 默认 admin（隔离库为种子 admin/admin → 自动改密闭环）
#   RAVEN_RTSP_USER/RAVEN_RTSP_PASS/RAVEN_RTSP_HOST  真实摄像头源（凭证纪律）
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RAVEN_GO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$RAVEN_GO_ROOT"

START_SERVER=0; KEEP_SERVER=0
for arg in "$@"; do
  case "$arg" in
    --start-server) START_SERVER=1 ;;
    --keep)         KEEP_SERVER=1 ;;
  esac
done

DEMO_PORT="${DEMO_PORT:-17070}"
export DEMO_BASE_URL="${DEMO_BASE_URL:-http://localhost:$DEMO_PORT}"
DEMO_PID_FILE="$SCRIPT_DIR/.demo-server.pid"
DEMO_CONFIG="$SCRIPT_DIR/.demo-config.yaml"

# ---------------------------------------------------------------- 演示配置生成
# 以 configs/config.yaml 为底稿（运行时参数经生产验证），仅改隔离四项：
#   端口 / DSN（独立 demo 库）/ auto_sync=false（关目录同步，模型走 API 添加）/
#   日志文件（不污染主日志）。不改任何仓库文件。
gen_demo_config() {
  # use_cuda: GPU 演示模式。缺省按平台自适应：Windows（NVIDIA）→ true；
  # macOS/无 CUDA 环境必须 false（vision 层对「请求 CUDA 但运行时无该 EP」
  # 是 fail-fast 设计，非静默降级——配置错了会中止启动）。显式 DEMO_USE_CUDA
  # 始终优先。旧库残留值不生效：空库时 seed 才从 config 种入。
  local cuda="${DEMO_USE_CUDA:-}"
  if [ -z "$cuda" ]; then
    if [ "$(uname -s)" = "Darwin" ]; then cuda="false"; else cuda="true"; fi
  fi
  # use_coreml: macOS CoreML EP（GPU/ANE）可选启用，与 use_cuda 运行时互斥。
  # 缺省 false（确定性优先）；macOS 演示者可显式 DEMO_USE_COREML=true 开启
  # （依赖 Apple 平台 ONNX Runtime dylib 内建 CoreML EP，无需额外部署）。
  local coreml="${DEMO_USE_COREML:-false}"
  local onnx_lib="./lib/onnxruntime.dll"
  if [ "$(uname -s)" = "Darwin" ]; then onnx_lib="./lib/onnxruntime.dylib"; fi
  sed -e "s/^    port: 7070/    port: $DEMO_PORT/" \
      -e "s|dsn: ./data/raven.db|dsn: ./data/raven-demo.db|" \
      -e "s/^    auto_sync: true/    auto_sync: false/" \
      -e "s/^    use_cuda: false/    use_cuda: $cuda/" \
      -e "s/^    use_coreml: false/    use_coreml: $coreml/" \
      -e "s|onnx_lib_path: ./lib/onnxruntime.dll|onnx_lib_path: $onnx_lib|" \
      -e "s|output: ./logs/raven-go.log|output: ./logs/raven-demo.log|" \
      configs/config.yaml > "$DEMO_CONFIG"
  echo "演示配置：$DEMO_CONFIG（端口 $DEMO_PORT，独立库 data/raven-demo.db，auto_sync=off，use_cuda=$cuda，use_coreml=$coreml）"
}

# ---------------------------------------------------------------- 服务器生命周期
start_server() {
  echo "== 构建 raven-go（go build）=="
  go build -o raven-go-demo.exe ./cmd/server || { echo "构建失败"; exit 1; }
  gen_demo_config
  echo "== 启动后端（scripts/start.sh 含端口占用检测）=="
  RAVEN_BIN="$RAVEN_GO_ROOT/raven-go-demo.exe" RAVEN_CONFIG="$DEMO_CONFIG" \
    PORT="$DEMO_PORT" nohup bash scripts/start.sh > "$SCRIPT_DIR/.demo-server.log" 2>&1 &
  echo $! > "$DEMO_PID_FILE"
}

# ---------------------------------------------------------------- GPU 环境（CUDA 运行库 + cuDNN）
# ORT 1.30（cuda12 变体）CUDA EP 依赖链（PE 导入表实证）：
#   静态：cublasLt64_12 / cublas64_12 / cudart64_12 + 运行时探测 cuDNN 9.x
# 系统环境两处缺口（2026-09-18 实测）：cuDNN 9.2.1 缺新导出符号（Error 127）、
# CUDA 运行库 12.2 对 1.30 构建基线过旧（Error 1114）。修复版由
# setup-gpu-deps.sh 一键部署到本地目录（PyPI NVIDIA wheel 全链，详见该脚本头
# 注释），此处按进程 PATH 前置注入——不改系统 PATH，可随时回退。
# Go 进程实证：CUDA session 创建 + yolo26n 推理通过（lagMs 780~1013 vs CPU 9140）。
GPU_DEPS_DIR="${GPU_DEPS_DIR:-/d/devtool/cuda-runtime-12.9/bin}"
CUDNN_926_BIN="D:\\devtool\\cudnn-windows-x86_64-9.26.0.51_cuda12\\bin"
# GPU 依赖注入仅 Windows（NVIDIA）适用；macOS/无 CUDA 环境跳过（CPU 推理，见 doc/user/macos部署说明.md）
if [ "$(uname -s)" != "Darwin" ]; then
  if [ -f "$GPU_DEPS_DIR/cudart64_12.dll" ] && [ -f "$GPU_DEPS_DIR/cudnn64_9.dll" ]; then
    export PATH="$GPU_DEPS_DIR:$PATH"
    echo "GPU 注入：CUDA 12.9 运行库 + cuDNN 9.26（PATH 前置，进程级；系统 PATH 不变）"
  elif [ -f "/d/devtool/cudnn-windows-x86_64-9.26.0.51_cuda12/bin/cudnn64_9.dll" ]; then
    export PATH="/d/devtool/cudnn-windows-x86_64-9.26.0.51_cuda12/bin:$PATH"
    echo "GPU 注入：仅 cuDNN 9.26（缺 CUDA 12.9 运行库目录，可能回退 Error 1114；建议 bash scripts/demo/setup-gpu-deps.sh）"
  else
    echo "提示：未找到 GPU 依赖部署目录（$GPU_DEPS_DIR）——CUDA EP 将降级 CPU（见 vision/onnx.go 回退语义）；一键部署: bash scripts/demo/setup-gpu-deps.sh"
  fi
fi

stop_server() {
  if [ -f "$DEMO_PID_FILE" ]; then
    local pid
    pid=$(cat "$DEMO_PID_FILE")
    kill "$pid" 2>/dev/null || true
    sleep 1
    taskkill //F //T //PID "$pid" >/dev/null 2>&1 || true
    rm -f "$DEMO_PID_FILE"
  fi
  # 兕底：按演示专用二进制名清理（不影响主服务二进制）
  taskkill //F //IM raven-go-demo.exe >/dev/null 2>&1 || true
}

cleanup_demo() {
  if [ "$KEEP_SERVER" = "1" ]; then
    return 0
  fi
  # 幂等清理演示数据（脚本可重跑；只动 demo 前缀资源）
  echo ""
  echo "== 清理演示资源（幂等）=="
  bash "$SCRIPT_DIR/teardown-demo.sh" 2>/dev/null || true
}

trap 'on_exit' EXIT
on_exit() {
  # 仅清理自己启动的会话：外部服务器模式（无 --start-server）不杀进程、
  # 不删资源（可能仍有其他会话在使用；需要时手工跑 teardown-demo.sh）
  if [ "$START_SERVER" = "1" ]; then
    if [ "$KEEP_SERVER" != "1" ]; then
      cleanup_demo
      stop_server
    else
      echo ""
      echo "== --keep：保留演示资源与服务器供 UI 观察（手工清理：bash scripts/demo/teardown-demo.sh）=="
    fi
  fi
}

# ---------------------------------------------------------------- 执行
if [ "$START_SERVER" = "1" ]; then
  start_server
fi

echo "目标服务：$DEMO_BASE_URL"
echo ""

# 仅主入口重置结果日志（teardown source demo-lib 不清空）
export DEMO_RESULTS_RESET=1

# 自启动服务器时等待就绪（避免 S0 在 bind 完成前开跑）
if [ "$START_SERVER" = "1" ]; then
  for i in $(seq 1 45); do
    sleep 2
    code=$(curl -s -m 2 -o /dev/null -w "%{http_code}" "${DEMO_BASE_URL}/health" 2>/dev/null)
    [ "$code" = "200" ] && break
  done
  if [ "$code" != "200" ]; then
    echo "服务器 90s 内未就绪——查看 scripts/demo/.demo-server.log"
    tail -5 "$SCRIPT_DIR/.demo-server.log" 2>/dev/null
    exit 1
  fi
  echo "服务器就绪（$DEMO_BASE_URL）"
fi

STAGE="${STAGE:-all}"
if [ "$STAGE" = "all" ]; then
  RC=0
  for s in s0-env.sh s1-models.sh s2-channels.sh s3-roi.sh s4-deploy.sh s5-observe.sh s6-verify.sh; do
    echo ""
    if ! bash "$SCRIPT_DIR/$s"; then
      echo "（$s 存在 FAIL——继续执行后续阶段以暴露全部问题）"
      RC=1
    fi
  done
  exit $RC
else
  # 单阶段联调：STAGE=s0 → s0-env.sh
  exec bash "$SCRIPT_DIR/${STAGE}.sh"
fi

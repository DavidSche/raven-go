#!/usr/bin/env bash
# ============================================================================
# raven-go 启动脚本（带端口占用检测）
#
# 为什么需要端口检测：
#   2026-08-10 生产事故复盘——端口 8080 被已运行实例占用时二次启动，新实例
#   HTTP server bind 失败触发 graceful shutdown，停止期间通道 context 被取消，
#   reader 报 "[degraded:video_reader] context canceled" 被误判为"不可恢复错误"
#   （前端弹 1501/152 通道永久错误）。本脚本在启动前检测端口，从源头避免。
#
# 用法：
#   bash scripts/start.sh                   # 用 configs/config.yaml（不存在则默认配置）
#   bash scripts/start.sh -config ./configs/config.yaml   # 透传参数给二进制
#   bash scripts/start.sh -h                # 查看帮助（同 --help）
#   PORT=9090 bash scripts/start.sh         # 显式指定端口（覆盖配置读取）
#   RAVEN_BIN=/path/to/raven-go bash scripts/start.sh     # 使用预构建二进制
#
# 环境变量：
#   PORT           HTTP 监听端口（默认从 configs/config.yaml 读取 server.port，
#                  读不到则 8080；显式设置时优先）
#   RAVEN_BIN      二进制路径（默认：仓库根 raven-go / raven-go.exe；不存在则 go build）
#   RAVEN_CONFIG   配置文件路径（默认 configs/config.yaml）
# ============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RAVEN_GO="$(dirname "$SCRIPT_DIR")"
cd "$RAVEN_GO"

# ---------------------------------------------------------------- 帮助
for arg in "$@"; do
    case "$arg" in
        -h|--help)
            cat <<'HELP'
Usage:
  bash scripts/start.sh [server-args...]

Start the raven-go server with HTTP-port occupancy detection. If the port is
already in use, the script refuses to start and prints a hint, preventing a
second instance from triggering false "channel unrecoverable error" alerts.

Options:
  -h, --help          show this help and exit
  [server-args...]    passed through to the raven-go binary, e.g.:
                        -config ./configs/config.yaml

Environment variables:
  PORT                HTTP listen port (default: read server.port from
                      configs/config.yaml, fallback 8080)
  RAVEN_BIN           prebuilt binary path (default: repo-root raven-go /
                      raven-go.exe; built automatically if missing)
  RAVEN_CONFIG        config file path (default: configs/config.yaml)

Examples:
  bash scripts/start.sh
  bash scripts/start.sh -config ./configs/config.yaml
  PORT=9090 bash scripts/start.sh
  RAVEN_BIN=/path/to/raven-go bash scripts/start.sh
HELP
            exit 0
            ;;
    esac
done

RAVEN_CONFIG="${RAVEN_CONFIG:-$RAVEN_GO/configs/config.yaml}"

# ---------------------------------------------------------------- 端口解析
# 优先级：环境变量 PORT > 配置文件 server 节内 port > 默认 8080
# PORT 显式设置时做合法性校验；配置解析限定在 server: 节内，避免误读其它配置节的 port。
if [ -n "${PORT:-}" ]; then
    case "$PORT" in
        ''|*[!0-9]*) echo "WARN: invalid PORT '$PORT', ignoring" >&2 ;;  # 非法值忽略，回落下方解析
        *) SERVER_PORT="$PORT" ;;
    esac
fi
if [ -z "${SERVER_PORT:-}" ] && [ -f "$RAVEN_CONFIG" ]; then
    # 取 server: 节（首个顶层键开头至下一个顶层键）内的 port 行
    cfg_port="$(sed -n '/^server:/,/^[[:alnum:]_]*:/p' "$RAVEN_CONFIG" | grep -E '^[[:space:]]*port:' | head -1 | awk '{print $2}' | tr -d '[:space:]')"
    case "$cfg_port" in
        ''|*[!0-9]*) SERVER_PORT="8080" ;;   # 空或非数字，回落默认
        *) SERVER_PORT="$cfg_port" ;;
    esac
fi
SERVER_PORT="${SERVER_PORT:-8080}"

# ---------------------------------------------------------------- 端口占用检测
# ss 优先，netstat 兜底；兼容 Linux / macOS / Windows Git Bash（LISTENING 也命中）。
# 仅匹配监听（listen）状态，出站连接不误报。
# 注意：若 ss 与 netstat 均不可用（最小化容器），检测静默通过（退化为无守卫）。
port_in_use() {
    local port="$1"
    if command -v ss >/dev/null 2>&1; then
        if ss -ltn 2>/dev/null | grep -E "[:.]${port}[[:space:]]" >/dev/null; then
            return 0
        fi
    fi
    if command -v netstat >/dev/null 2>&1; then
        if netstat -an 2>/dev/null | grep -i 'listen' | grep -E "[:.]${port}[[:space:]]" >/dev/null; then
            return 0
        fi
    fi
    return 1
}

if port_in_use "$SERVER_PORT"; then
    echo "ERROR: port ${SERVER_PORT} is already in use." >&2
    echo "  A raven-go instance may already be running." >&2
    echo "  Check the listener:" >&2
    echo "    ss -ltn | grep :${SERVER_PORT}          # Linux" >&2
    echo "    netstat -ano | grep :${SERVER_PORT}     # Windows" >&2
    echo "  Stop the existing instance first (systemctl stop raven-go)," >&2
    echo "  or set PORT to a different port matching your config." >&2
    exit 1
fi

# ---------------------------------------------------------------- 二进制解析
case "$(uname -s)" in
    MINGW*|MSYS*|CYGWIN*) EXE=".exe" ;;
    *) EXE="" ;;
esac

if [ -n "${RAVEN_BIN:-}" ]; then
    BIN="$RAVEN_BIN"
elif [ -f "$RAVEN_GO/raven-go$EXE" ]; then
    BIN="$RAVEN_GO/raven-go$EXE"
else
    echo "Binary not found, building ./cmd/server ..."
    go build -o "$RAVEN_GO/raven-go$EXE" ./cmd/server
    BIN="$RAVEN_GO/raven-go$EXE"
fi

# ---------------------------------------------------------------- 启动
echo "Starting raven-go (port ${SERVER_PORT}) ..."
if [ -f "$RAVEN_CONFIG" ] && ! printf '%s' "$*" | grep -q -- '-config'; then
    exec "$BIN" -config "$RAVEN_CONFIG" "$@"
fi
exec "$BIN" "$@"

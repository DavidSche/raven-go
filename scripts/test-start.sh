#!/usr/bin/env bash
# ============================================================================
# raven-go 启动脚本冒烟测试
#
# 验证 scripts/start.sh（及本机存在 PowerShell 时的 start.ps1）三类关键行为：
#   T1  -h/--help：退出码 0 且输出含 "Usage:"
#   T1b start.ps1 -h：退出码 0 且输出含 "Usage:"（无 PowerShell 时自动跳过）
#   T2  端口占用：拒绝启动（exit 1 + "already in use" 消息）
#   T3  空闲端口：stub 服务器真实启动并监听，HTTP 200 + -config 透传
#
# 用法：
#   bash scripts/test-start.sh                  # 全量（端口自动选 18100-19099 空闲随机）
#   SMOKE_PORT=8081 bash scripts/test-start.sh  # 固定端口
#
# 说明：
#   - T3 使用 stub 服务器（RAVEN_BIN 指向仓库内临时脚本）而非真实 raven-go
#     二进制：真实服务器依赖 DB/模型/onnxruntime，CI 上无法可靠启动。
#     stub 验证「二进制解析 + -config 透传 + 启动成功 + HTTP 200」完整链路。
#   - CI（ubuntu）无 powershell：start.ps1 行为测试自动跳过，仅测 start.sh
#   - 需 python 解释器（T2 监听 / T3 stub），无则对应项 SKIP
#   - 失败时 exit 1，任一通过项计入 PASS
# ============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
RAVEN_GO="$(dirname "$SCRIPT_DIR")"
cd "$RAVEN_GO"

PASS=0
FAIL=0
pass() { echo "  PASS: $1"; PASS=$((PASS + 1)); }
fail() { echo "  FAIL: $1" >&2; FAIL=$((FAIL + 1)); }

# ---------------------------------------------------------------- 端口选择
# 端口占用检测（与 scripts/start.sh 同款：ss 优先、netstat 兜底）
port_in_use() {
    local port="$1"
    if command -v ss >/dev/null 2>&1 && ss -ltn 2>/dev/null | grep -qE "[:.]${port}[[:space:]]"; then
        return 0
    fi
    if command -v netstat >/dev/null 2>&1 && netstat -an 2>/dev/null | grep -i 'listen' | grep -qE "[:.]${port}[[:space:]]"; then
        return 0
    fi
    return 1
}

pick_free_port() {
    local p
    while :; do
        p=$(( (RANDOM % 1000) + 18100 )) # 18100-19099（高区间，避开 CI 常用服务端口）
        if ! port_in_use "$p"; then
            echo "$p"
            return 0
        fi
    done
}

PORT="${SMOKE_PORT:-$(pick_free_port)}"

# ---------------------------------------------------------------- 清理工具
# 按端口杀监听进程：kill + taskkill 双保险（Windows 下 kill 可能只杀 bash wrapper，
# 子进程残留占用端口），重试至端口真正释放。
cleanup_port() {
    local port="$1" pid i
    for i in 1 2 3; do
        pid="$(netstat -ano 2>/dev/null | grep LISTENING | grep ":$port" | awk '{print $NF}' | head -1 || true)"
        [ -z "${pid:-}" ] && return 0
        kill "$pid" 2>/dev/null || true
        taskkill //F //PID "$pid" >/dev/null 2>&1 || true
        sleep 1
    done
    # 三次仍占用：报告但继续（不掩盖真实断言结果）
    echo "  WARN: port $port 清理未完全释放" >&2
}

STUB="/tmp/raven-go-smoke-server-stub.sh"   # 放 /tmp，避免 SIGKILL 时残留仓库内点文件
cleanup() {
    cleanup_port "$PORT"
    rm -f "$STUB"
}
trap 'cleanup' EXIT

# T3 用 stub 服务器：打印透传参数 + 在 $PORT 起 HTTP 200 服务
cat > "$STUB" <<'EOF'
#!/usr/bin/env bash
# raven-go 冒烟测试 stub 服务器（模拟真实服务器监听 + 回显透传参数）
echo "STUB_ARGS: $*" >&2
PY=""
for c in python python3; do
    if command -v "$c" >/dev/null 2>&1 && [ -n "$("$c" --version 2>/dev/null)" ]; then
        PY="$c"
        break
    fi
done
[ -n "$PY" ] || PY="python3"
exec "$PY" -c "import http.server,sys; http.server.HTTPServer(('127.0.0.1',int(sys.argv[1])), http.server.SimpleHTTPRequestHandler).serve_forever()" "${PORT:-8080}"
EOF
chmod +x "$STUB"

echo "=============================================================="
echo " raven-go start 脚本冒烟测试 (port=$PORT)"
echo "=============================================================="

# ---------------------------------------------------------------- T1: 帮助
echo "--- T1: start.sh -h ---"
if out="$(bash scripts/start.sh -h 2>&1)"; then
    if echo "$out" | grep -q "Usage:"; then
        pass "start.sh -h 退出码 0 且输出含 Usage"
    else
        fail "start.sh -h 输出缺少 Usage"
    fi
else
    fail "start.sh -h 退出码非 0"
fi

# PowerShell 探测：CI ubuntu 用 pwsh，Windows 本机用 powershell
PS_BIN=""
if command -v pwsh >/dev/null 2>&1; then
    PS_BIN="pwsh"
elif command -v powershell >/dev/null 2>&1; then
    PS_BIN="powershell"
fi
if [ -n "$PS_BIN" ]; then
    PS_ARGS=(-NoProfile -File)
    [ "$PS_BIN" = "powershell" ] && PS_ARGS=(-NoProfile -ExecutionPolicy Bypass -File)
    echo "--- T1b: start.ps1 -h ---"
    if out="$("$PS_BIN" "${PS_ARGS[@]}" scripts/start.ps1 -h 2>&1)"; then
        if echo "$out" | grep -q "Usage:"; then
            pass "start.ps1 -h 退出码 0 且输出含 Usage"
        else
            fail "start.ps1 -h 输出缺少 Usage"
        fi
    else
        fail "start.ps1 -h 退出码非 0"
    fi
else
    echo "  SKIP: 无 pwsh/powershell，跳过 start.ps1 行为测试"
fi

# ---------------------------------------------------------------- T2: 端口占用拒绝
# 解释器探测：--version 校验过滤 WindowsApps Store stub（python3 可能是假命令）
PY=""
for c in python python3; do
    if command -v "$c" >/dev/null 2>&1 && [ -n "$("$c" --version 2>/dev/null)" ]; then
        PY="$c"
        break
    fi
done
if [ -n "$PY" ]; then
    echo "--- T2: 端口占用拒绝 ---"
    "$PY" -c "import http.server; s=http.server.HTTPServer(('127.0.0.1',$PORT), http.server.SimpleHTTPRequestHandler); s.serve_forever()" \
        >/tmp/smoke_t2.log 2>&1 &
    LPID=$!
    sleep 2
    if ! port_in_use "$PORT"; then
        # 监听未生效（解释器 stub/沙箱），跳过而非失败，避免掩盖真实断言
        echo "  SKIP: $PY 无法真实监听端口（stub？），跳过 T2" >&2
        kill "$LPID" 2>/dev/null || true
        cleanup_port "$PORT"
    else
        if out="$(PORT=$PORT bash scripts/start.sh 2>&1)"; then
            fail "端口占用时 start.sh 未拒绝（退出码 0）"
        else
            rc=$?
            if [ "$rc" -eq 1 ] && echo "$out" | grep -q "already in use"; then
                pass "端口占用拒绝（exit $rc + already in use）"
            else
                fail "端口占用时退出码/消息异常（rc=$rc, out=$(echo "$out" | head -1)）"
            fi
        fi
        kill "$LPID" 2>/dev/null || true
        cleanup_port "$PORT"
    fi
else
    echo "  SKIP: 无可用 python3/python，跳过端口占用测试"
fi

# ---------------------------------------------------------------- T3: 空闲端口启动
echo "--- T3: 空闲端口启动（stub 服务器 + HTTP 200 + -config 透传）---"
PORT=$PORT RAVEN_BIN="$STUB" bash scripts/start.sh >/tmp/smoke_t3.log 2>&1 &
VPID=$!

ok=0
for _ in $(seq 1 30); do
    sleep 1
    if curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/" 2>/dev/null | grep -q '200'; then
        ok=1
        break
    fi
done

cfg_ok=0
grep -q 'STUB_ARGS: -config' /tmp/smoke_t3.log 2>/dev/null && cfg_ok=1

if [ "$ok" -eq 1 ] && [ "$cfg_ok" -eq 1 ]; then
    pass "空闲端口启动：HTTP 200 + -config 透传"
elif [ "$ok" -eq 1 ]; then
    fail "HTTP 200 但 -config 透传缺失"
else
    fail "stub 服务器未在 $PORT 监听"
    echo "--- T3 日志 ---" >&2
    tail -15 /tmp/smoke_t3.log 2>/dev/null >&2 || true
fi

kill "$VPID" 2>/dev/null || true
cleanup_port "$PORT"

# ---------------------------------------------------------------- 汇总
rm -f /tmp/smoke_t2.log /tmp/smoke_t3.log
echo ""
echo "=============================================================="
echo " 结果: $PASS 通过, $FAIL 失败"
echo "=============================================================="
if [ "$FAIL" -eq 0 ]; then
    echo "SMOKE OK"
    exit 0
fi
exit 1

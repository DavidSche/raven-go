#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——共享辅助库（被 run-demo.sh / teardown-demo.sh source）
#
# 职责（对应演示文档 §0 使用原则）：
#   - 结果记录：PASS/FAIL/BLOCKED 逐条落 .demo-results.log，收尾汇总
#   - 凭证纪律：密码/RTSP 凭证只走环境变量，任何值不写入仓库文件
#   - 断言口径：assert_eq / assert_contains / assert_json / assert_status
#   - HTTP：api 封装（自动带 Bearer；-1 网络错误转可读输出）
#   - JSON：jq 优先，python 兜底（本机无 jq 时仍可运行）
# ============================================================================
set -uo pipefail

# ---------------------------------------------------------------- 颜色与结果
if [ -t 1 ]; then
  C_G="\033[32m"; C_R="\033[31m"; C_Y="\033[33m"; C_B="\033[34m"; C_0="\033[0m"
else
  C_G=""; C_R=""; C_Y=""; C_B=""; C_0=""
fi

DEMO_RESULTS_LOG="${DEMO_RESULTS_LOG:-/tmp/raven-demo-results.log}"
# 仅主入口清空结果日志（run-demo.sh 设 DEMO_RESULTS_RESET=1）；
# teardown 等附属进程 source 本库时不清空，避免截断本轮记录
if [ "${DEMO_RESULTS_RESET:-0}" = "1" ]; then : > "$DEMO_RESULTS_LOG"; fi

# 全局默认值（set -u 下必须先初始化；可被外部环境覆盖）
DEMO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DEMO_BASE_URL="${DEMO_BASE_URL:-http://localhost:7070}"
DEMO_HTTP_TIMEOUT="${DEMO_HTTP_TIMEOUT:-10}"
DEMO_TOKEN="${DEMO_TOKEN:-}"

PASS_COUNT=0; FAIL_COUNT=0; BLOCKED_COUNT=0

pass() { echo -e "  ${C_G}PASS${C_0}: $1"; echo "PASS | $1" >> "$DEMO_RESULTS_LOG"; PASS_COUNT=$((PASS_COUNT+1)); }
fail() { echo -e "  ${C_R}FAIL${C_0}: $1"; echo "FAIL | $1" >> "$DEMO_RESULTS_LOG"; FAIL_COUNT=$((FAIL_COUNT+1)); }
blocked() { echo -e "  ${C_Y}BLOCKED${C_0}: $1"; echo "BLOCKED | $1" >> "$DEMO_RESULTS_LOG"; BLOCKED_COUNT=$((BLOCKED_COUNT+1)); }
info() { echo -e "${C_B}== $1 ==${C_0}"; }

# ---------------------------------------------------------------- 断言
assert_eq() { # assert_eq <描述> <期望> <实际>
  if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (期望 [$2] 实际 [$3])"; fi
}
assert_contains() { # assert_contains <描述> <haystack> <needle>
  case "$2" in *"$3"*) pass "$1";; *) fail "$1 (输出未包含 [$3])";; esac
}
assert_not_contains() {
  case "$2" in *"$3"*) fail "$1 (输出不应包含 [$3])";; *) pass "$1";; esac
}
assert_status() { # assert_status <描述> <期望码> <实际码>
  if [ "$3" = "-1" ]; then fail "$1 (网络错误/连接失败)"; return; fi
  assert_eq "$1" "$2" "$3"
}

# ---------------------------------------------------------------- JSON 提取
# 求值口径（台账 #23）：全部调用方传 python 表达式（obj 为根对象），
# 统一 python 求值。曾按「jq 优先、python 兕底」实现——装有 jq 的机器上
# jq 会对 python 表达式静默报错返回空串（可移植性缺陷），故废弃 jq 分支。
json_get() { # json_get <json文本> <python表达式，obj 为根对象>；失败输出空串
  JSON_DATA="$1" JSON_EXPR="$2" python -c '
import json, os, sys
try:
    obj = json.loads(os.environ["JSON_DATA"])
    out = eval(os.environ["JSON_EXPR"], {"obj": obj})
    print(out if out is not None else "")
except Exception:
    pass
' 2>/dev/null
}

# ---------------------------------------------------------------- demo 场景清扫
# 清扫全部 demo 专属场景（台账 #22）：demo- 前缀 + builtin_demo-*（S3 内置场景）
# + 历史 s6 场景名（dwell-verify / dsl-verify-*）+ 任何绑定 demo 通道的场景。
# 固定清单曾遗漏 builtin_demo-cam-01 / dsl-verify-scene——--keep 会话遗留后
# 引用未断开，通道/模型 DELETE 全被 409 挡住。供 teardown 兜底清理与
# s1/s2 幂等清理的 409 解挡复用。输出逐条清扫记录；无清扫目标返回 0。
# 依赖：DEMO_TOKEN 已就绪（调用方先 ensure_token）。
demo_sweep_scenarios() {
  if [ -z "${DEMO_TOKEN:-}" ]; then echo "sweep: 无登录态，跳过"; return 1; fi
  api_call GET /api/v1/scenarios
  if [ "$API_STATUS" != "200" ]; then echo "sweep: 场景清单获取失败（$API_STATUS）"; return 1; fi
  local ids
  ids=$(json_get "$RESP" "[sc.get('id','') for sc in (obj.get('data',{}) or {}).get('items',[]) if sc.get('id','').startswith(('demo-','builtin_demo-','dwell-verify','dsl-verify-')) or any((b or {}).get('channel_id','').startswith('demo-') for b in (sc.get('channel_bindings') or []))]")
  local sc
  for sc in $(echo "$ids" | tr -d "[],\"'" | tr ' ' '\n' | grep -v '^$'); do
    api_call POST "/api/v1/scenarios/$sc/stop" # 400=已是停止态，清理口径忽略
    api_call DELETE "/api/v1/scenarios/$sc"
    case "$API_STATUS" in
      200|404) echo "sweep: 场景 $sc 已清除（$API_STATUS）" ;;
      *)       echo "sweep: 场景 $sc 清除异常（$API_STATUS）" ;;
    esac
  done
  return 0
}

# ---------------------------------------------------------------- HTTP 封装
# api <METHOD> <PATH> [BODY] [EXTRA_CURL_ARGS...]
# 输出：响应体；状态码写入 API_STATUS（-1 = 连接失败）
# 并同步落盘 STATUS_FILE——$() 命令替换中函数在子 shell 运行，
# 全局赋值会随子 shell 消失，需用下方 api_call/public_call 包装器回传。
API_STATUS=0
STATUS_FILE="$DEMO_DIR/.demo-status"
# 注：不用 -o /dev/stdout（MSYS/Git-Bash 管道下 curl 退出码 23）；
# body 直接走 stdout，状态码写 STATUS_FILE 实现函数→调用方回传。
api() {
  local method="$1" path="$2" body="${3:-}"; shift 3 2>/dev/null || shift $#
  local args=(-s -m "$DEMO_HTTP_TIMEOUT" -X "$method" \
    -w "%{http_code}" -o "$STATUS_FILE.body" \
    -H "Authorization: Bearer ${DEMO_TOKEN:-}")
  if [ -n "$body" ]; then args+=(-H "Content-Type: application/json" -d "$body"); fi
  local code
  code=$(curl "${args[@]}" "$@" "${DEMO_BASE_URL}${path}" 2>/dev/null)
  local rc=$?
  if [ $rc -ne 0 ] || [ -z "$code" ]; then API_STATUS=-1; echo "-1" > "$STATUS_FILE"; echo ""; return; fi
  API_STATUS="$code"
  echo "$code" > "$STATUS_FILE"
  cat "$STATUS_FILE.body" 2>/dev/null
  rm -f "$STATUS_FILE.body"
}

# api_call：命令替换安全包装（body→RESP，状态→API_STATUS）
RESP=""
api_call() {
  RESP=$(api "$@")
  API_STATUS=$(cat "$STATUS_FILE" 2>/dev/null || echo "-1")
}

# 公开端点（无鉴权）：health / snapshot-image
public_get() { # public_get <PATH> -> 状态码写入 PUBLIC_STATUS + STATUS_FILE，体走 stdout
  local path="$1"
  local code
  code=$(curl -s -m "$DEMO_HTTP_TIMEOUT" -w "%{http_code}" -o "$STATUS_FILE.body" "${DEMO_BASE_URL}${path}" 2>/dev/null)
  local rc=$?
  if [ $rc -ne 0 ] || [ -z "$code" ]; then PUBLIC_STATUS=-1; echo "-1" > "$STATUS_FILE"; echo ""; return; fi
  PUBLIC_STATUS="$code"
  echo "$code" > "$STATUS_FILE"
  cat "$STATUS_FILE.body" 2>/dev/null
  rm -f "$STATUS_FILE.body"
}

# public_call：命令替换安全包装（body→PUBLIC_BODY，状态→PUBLIC_STATUS）
PUBLIC_BODY=""
public_call() {
  PUBLIC_BODY=$(public_get "$@")
  PUBLIC_STATUS=$(cat "$STATUS_FILE" 2>/dev/null || echo "-1")
}

# 登录（独立封装：不依赖全局 token）
do_login() { # do_login <user> <pass> -> 体走 stdout，状态码写 STATUS_FILE
  local body="{\"username\":\"$1\",\"password\":\"$2\"}"
  api POST /api/v1/auth/login "$body"
}

# login_call：命令替换安全登录（body→RESP，状态→API_STATUS）
login_call() {
  RESP=$(do_login "$1" "$2")
  API_STATUS=$(cat "$STATUS_FILE" 2>/dev/null || echo "-1")
}

# ensure_token：无 token 时自动登录（凭证来源：环境变量 > .demo-admin-pass 文件）。
# 用途：run-demo 以子进程串联各阶段，子进程无法回传导出变量——
# 每个阶段开头调用本函数恢复登录态（凭证仍只在内存/既有本地文件，不新增落盘面）。
ensure_token() {
  [ -n "$DEMO_TOKEN" ] && return 0
  local pass="${DEMO_ADMIN_PASS:-}"
  if [ -z "$pass" ] && [ -f "$DEMO_DIR/.demo-admin-pass" ]; then
    pass=$(cat "$DEMO_DIR/.demo-admin-pass" 2>/dev/null)
  fi
  [ -z "$pass" ] && { echo "  （无可用凭证：设 DEMO_ADMIN_PASS 或先跑 S0 改密闭环）"; return 1; }
  login_call "${DEMO_ADMIN_USER:-admin}" "$pass"
  DEMO_TOKEN=$(json_get "$RESP" "obj.get('data',{}).get('token','')")
  [ -n "$DEMO_TOKEN" ]
}

# ---------------------------------------------------------------- 等待
wait_health() { # wait_health <总超时秒>
  local deadline=$(( $(date +%s) + $1 ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    code=$(curl -s -m 2 -o /dev/null -w "%{http_code}" "${DEMO_BASE_URL}/health" 2>/dev/null || echo 0)
    [ "$code" = "200" ] && return 0
    sleep 1
  done
  return 1
}

wait_for() { # wait_for <描述> <总超时秒> <轮询间隔秒> <判定命令...>
  local desc="$1" timeout="$2" interval="$3"; shift 3
  local deadline=$(( $(date +%s) + timeout ))
  while [ "$(date +%s)" -lt "$deadline" ]; do
    if "$@" >/dev/null 2>&1; then pass "$desc"; return 0; fi
    sleep "$interval"
  done
  fail "$desc (等待 ${timeout}s 超时)"
  return 1
}

http_ok() { # http_ok <url> [curl额外参数...] —— HTTP 2xx 才成功（供 wait_for 判定）
  local code
  code=$(curl -sf -m 5 -o /dev/null -w "%{http_code}" "$@" 2>/dev/null) || return 1
  case "$code" in 2*) return 0;; *) return 1;; esac
}

# ---------------------------------------------------------------- 收尾汇总
summarize() {
  echo ""
  info "验收结果汇总（$DEMO_RESULTS_LOG）"
  echo -e "  ${C_G}PASS: $PASS_COUNT${C_0}  ${C_R}FAIL: $FAIL_COUNT${C_0}  ${C_Y}BLOCKED: $BLOCKED_COUNT${C_0}"
  if [ "$FAIL_COUNT" -gt 0 ]; then
    echo -e "${C_R}存在 FAIL 项——按演示文档 §6 失败处置流程定位后重跑${C_0}"
    return 1
  fi
  echo -e "${C_G}验收通过（BLOCKED 项见能力门禁记录）${C_0}"
  return 0
}

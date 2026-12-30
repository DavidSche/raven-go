#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——演示资源清理（幂等，只动 demo 前缀资源）
#
# 清理对象（台账 #22）：
#   场景：全部 demo 专属场景（demo_sweep_scenarios 动态发现：demo- 前缀 /
#         builtin_demo-* / 历史 dwell-verify / dsl-verify-* / 绑定 demo 通道者）
#   通道：demo-cam-01 / demo-cam-offline / demo-dwell-verify
#   模型：demo-vehicle
# 不触碰：种子数据、用户自建业务数据、非 demo 前缀资源
#
# 用法：bash scripts/demo/teardown-demo.sh   （需要 DEMO_TOKEN 或自动登录）
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# 独立运行默认指向演示实例（台账 #24）：run-demo 调用时已 export DEMO_BASE_URL
# 无感；手工单独执行时若不设则落在通用缺省 :7070（主服务）→ curl 失败被误报
# 为「无可用凭证」。演示实例端口约定 DEMO_PORT=17070，与 run-demo 同口径。
export DEMO_BASE_URL="${DEMO_BASE_URL:-http://localhost:${DEMO_PORT:-17070}}"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

# 静默模式：清理不需要刷屏 PASS/FAIL（仍记入结果日志）
pass() { echo "PASS | $1" >> "$DEMO_RESULTS_LOG"; }
fail() { echo "FAIL | $1" >> "$DEMO_RESULTS_LOG"; }

# ---------------------------------------------------------------- 登录（如无 token）
if [ -z "${DEMO_TOKEN:-}" ]; then
  admin_pass="${DEMO_ADMIN_PASS:-}"
  if [ -z "$admin_pass" ] && [ -f "$DEMO_DIR/.demo-admin-pass" ]; then
    admin_pass=$(cat "$DEMO_DIR/.demo-admin-pass")
  fi
  if [ -n "$admin_pass" ]; then
    login_call "${DEMO_ADMIN_USER:-admin}" "$admin_pass"
    DEMO_TOKEN=$(json_get "$RESP" "obj.get('data',{}).get('token','')")
    export DEMO_TOKEN
  fi
fi

if [ -z "${DEMO_TOKEN:-}" ]; then
  echo "（无可用凭证——跳过远程清理；演示资源保留，可用 UI 手工删除）"
  exit 0
fi

# ---------------------------------------------------------------- 场景（动态清扫，含内置场景与历史 s6 场景）
if demo_sweep_scenarios; then
  pass "场景清扫完成（demo 前缀 + builtin_demo-* + 历史 s6 + demo 通道绑定）"
else
  fail "场景清扫未完成（清单获取失败或无登录态）"
fi
# 固定名单兑底（清扫依赖清单接口；个别 409 残留在此补删）
for sc in demo-scene-01 dwell-verify; do
  api_call DELETE "/api/v1/scenarios/$sc"
  [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "404" ] || fail "兜底清理场景 $sc 失败（$API_STATUS）"
done

# ---------------------------------------------------------------- 通道
# GPU 模式实测：运行中通道的 DELETE 会同步停流（ffmpeg 终止 + 资源回收），
# 可能超过默认 10s 超时（curl 记 -1）。统一先 POST stop 再 DELETE，
# 并对停流相关调用局部放宽超时（仅本脚本进程，不影响其它阶段）。
# stop 400 = 已是停止态（状态机非法转换），清理口径下视为「无需停流」。
DEMO_HTTP_TIMEOUT=30
for ch in demo-cam-01 demo-cam-offline demo-dwell-verify; do
  api_call POST "/api/v1/channels/$ch/stop"
  if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "404" ] || [ "$API_STATUS" = "409" ] || [ "$API_STATUS" = "400" ]; then
    pass "停流通道 $ch（$API_STATUS）"
  else
    fail "停流通道 $ch 失败（$API_STATUS）"
  fi
  api_call DELETE "/api/v1/channels/$ch"
  if [ "$API_STATUS" = "409" ]; then
    # 台账 #22：仍有场景引用（历史场景名不在旧固定清单）→ 解挡重试
    demo_sweep_scenarios
    api_call DELETE "/api/v1/channels/$ch"
  fi
  [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "404" ] \
    && pass "清理通道 $ch（$API_STATUS）" || fail "清理通道 $ch 失败（$API_STATUS）"
done

# ---------------------------------------------------------------- 模型
api_call DELETE "/api/v1/models/demo-vehicle"
if [ "$API_STATUS" = "409" ]; then
  # 台账 #22：历史场景仍引用 → 场景清扫解挡后重试
  demo_sweep_scenarios
  api_call DELETE "/api/v1/models/demo-vehicle"
fi
[ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "404" ] \
  && pass "清理模型 demo-vehicle（$API_STATUS）" || fail "清理模型 demo-vehicle 失败（$API_STATUS）"

echo "清理完成（幂等：重复执行安全）"
exit 0

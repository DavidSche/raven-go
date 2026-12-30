#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S5 运行态联动验证（部署后运行时行为）
#
# 契约锚点：
#   GET  /api/v1/stats                        200（核心指标）
#   GET  /api/v1/events                       200（事件中心，EventBus 缓存 200 条）
#   GET  /api/v1/channels/:id/capture-snapshot POST（抓图）
#   GET  /api/v1/channels/:id/snapshot-image  200（公开端点，JPEG）
#   GET  /metrics                             200（Prometheus）
#   GET  /api/v1/logs                         200
#
# 说明：真实告警事件需要画面中出现进入 ROI 的目标——演示环境目标不可控，
#       本节断言「链路可达 + 数据结构合法」；目标入区联动属人工观察项。
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S5 运行态联动验证"
[ -f "$SCRIPT_DIR/.demo-env" ] && source "$SCRIPT_DIR/.demo-env"
ensure_token || { fail "S5 登录态不可用"; summarize; exit 1; }
CH="${DEMO_CHANNEL_ID:-demo-cam-01}"
SC_ID="${DEMO_SC_ID:-demo-scene-01}"

# ---------------------------------------------------------------- S5.0 重新部署
api_call POST "/api/v1/scenarios/$SC_ID/stop"
api_call POST "/api/v1/scenarios/$SC_ID/deploy"
assert_status "S5.0 场景重新部署 200（运行态验证前提）" "200" "$API_STATUS"

# ---------------------------------------------------------------- S5.1 核心指标
api_call GET /api/v1/stats
assert_status "S5.1 核心指标 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S5.2 快照链路
api_call POST "/api/v1/channels/$CH/capture-snapshot"
if [ "$API_STATUS" = "200" ]; then
  pass "S5.2 抓图触发成功"
  wait_for "S5.2 快照图片可公开访问" "20" "2" \
    curl -sf -m 5 -o /dev/null "${DEMO_BASE_URL}/api/v1/channels/$CH/snapshot-image"
  img_type=$(curl -s -m 5 -o /dev/null -w "%{content_type}" "${DEMO_BASE_URL}/api/v1/channels/$CH/snapshot-image" 2>/dev/null)
  assert_contains "S5.2 快照为图片内容（$img_type）" "$img_type" "image/"
else
  blocked "S5.2 抓图触发失败（$API_STATUS）——依赖通道视频流就绪，人工核对通道状态"
fi

# ---------------------------------------------------------------- S5.3 事件中心
api_call GET "/api/v1/events?limit=50"
assert_status "S5.3 事件中心可达 200" "200" "$API_STATUS"
info "S5.3 事件结构样例（前 200 字符）"
echo "$RESP" | head -c 200; echo

# ---------------------------------------------------------------- S5.4 Prometheus
resp=$(curl -s -m 5 "${DEMO_BASE_URL}/metrics" 2>/dev/null)
assert_contains "S5.4 Prometheus 指标暴露" "$resp" "go_"

# ---------------------------------------------------------------- S5.5 日志
api_call GET "/api/v1/logs?limit=20"
assert_status "S5.5 运行日志可达 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S5.6 收尾：停止演示场景
api_call POST "/api/v1/scenarios/$SC_ID/stop"
if [ "$API_STATUS" = "200" ]; then
  pass "S5.6 演示场景已停止（避免后台持续占用推理资源）"
elif [ "$API_STATUS" = "-1" ]; then
  fail "S5.6 停止请求网络错误"
else
  blocked "S5.6 场景停止返回 $API_STATUS（幂等，人工核对）"
fi

summarize
exit $?

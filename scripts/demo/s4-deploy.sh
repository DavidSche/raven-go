#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S4 Pipeline/规则装配与场景部署
#
# 契约锚点（doc/develop/api-contract-matrix.md §2.x scenarios/rules 组）：
#   GET  /api/v1/pipeline/components         200（组件目录）
#   GET  /api/v1/rules/types                 200（规则类型）
#   POST /api/v1/scenarios                   201（model.Scenario 全量定义）
#   GET  /api/v1/scenarios/:id/status        200（部署状态聚合）
#   POST /api/v1/scenarios/:id/deploy        200（DeployScenario：构建 pipeline +
#        绑定通道 + 启动 runtime）
#   POST /api/v1/scenarios/:id/stop          200
#
# 场景：
#   1. 组件/规则目录就绪（装配素材合法）
#   2. 创建完整场景：pipeline（detect→tracker→rule_engine→overlay）+
#      规则 DSL（闯入 + 快照/告警）+ 动作 + 通道绑定（S2 通道）
#   3. 部署 → 状态轮询 → 停止 → 幂等清理
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S4 Pipeline/规则装配与场景部署"
[ -f "$SCRIPT_DIR/.demo-env" ] && source "$SCRIPT_DIR/.demo-env"
ensure_token || { fail "S4 登录态不可用"; summarize; exit 1; }
CH="${DEMO_CHANNEL_ID:-demo-cam-01}"
SC_ID="demo-scene-01"
DEMO_MODEL_KEY="${DEMO_MODEL_KEY:-default}"

# ---------------------------------------------------------------- S4.1 组件目录
api_call GET /api/v1/pipeline/components
assert_status "S4.1 pipeline 组件目录 200" "200" "$API_STATUS"
assert_contains "S4.1 组件目录含 rule_engine" "$RESP" "rule_engine"

api_call GET /api/v1/rules/types
assert_status "S4.1 规则类型目录 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S4.2 幂等清理
api_call GET "/api/v1/scenarios/$SC_ID"
if [ "$API_STATUS" = "200" ]; then
  api_call POST "/api/v1/scenarios/$SC_ID/stop"   # 部署态先停
  api_call DELETE "/api/v1/scenarios/$SC_ID"
  assert_status "S4.2 幂等清理：删除旧演示场景" "200" "$API_STATUS"
else
  pass "S4.2 幂等清理：无残留演示场景"
fi

# ---------------------------------------------------------------- S4.3 创建完整场景
sc_body=$(cat <<EOF
{
  "id": "$SC_ID",
  "name": "演示-区域安全监控",
  "description": "端到端演示：车辆/人体检测 + 闯入告警 + 快照",
  "status": "draft",
  "channel_bindings": [{"channel_id": "$CH", "enabled": true}],
  "spatial_assets": [
    {"id": "demo-roi-scene", "name": "演示闯入区", "type": "region",
     "points": [{"x":0.3,"y":0.3},{"x":0.7,"y":0.3},{"x":0.7,"y":0.7},{"x":0.3,"y":0.7}],
     "channel_id": "$CH"}
  ],
  "pipeline": {"stages": [
    {"name": "detect", "enabled": true, "model_key": "$DEMO_MODEL_KEY"},
    {"name": "tracker", "enabled": true},
    {"name": "rule_engine", "enabled": true, "params": {"loitering_seconds": 5}},
    {"name": "filter", "enabled": true, "params": {"classes": [0, 2], "min_conf": 0.3}},
    {"name": "overlay", "enabled": true, "params": {"draw_bbox": true, "draw_label": true}},
    {"name": "broadcast", "enabled": true}
  ]},
  "rules": [{
    "id": "rule_demo_intrusion",
    "name": "闯入检测-演示",
    "enabled": true,
    "trigger": {"event": "enter_region", "roi_refs": ["demo-roi-scene"], "enabled": true},
    "when": {"all": [{"fact": "class", "operator": "eq", "value": "person"}]},
    "then": [
      {"action": "snapshot", "params": {"format": "jpeg", "quality": 85}},
      {"action": "alert", "params": {"event_type": "intrusion", "cooldown": 5, "message": "演示：检测到闯入"}}
    ]
  }],
  "actions": [{
    "id": "act_demo_alert",
    "type": "alert",
    "params": {"event_type": "intrusion", "cooldown": 5}
  }]
}
EOF
)
api_call POST /api/v1/scenarios "$sc_body"
resp="$RESP"
if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "201" ]; then
  pass "S4.3 场景创建（pipeline 6 stage + 规则 DSL + 动作 + 通道绑定）"
else
  fail "S4.3 场景创建失败（$API_STATUS：$resp）"; summarize
  exit 1
fi

# ---------------------------------------------------------------- S4.4 部署
api_call POST "/api/v1/scenarios/$SC_ID/deploy"
resp="$RESP"
if [ "$API_STATUS" = "200" ]; then
  pass "S4.4 场景部署成功（构建 pipeline + 绑定通道 + 启动 runtime）"
else
  fail "S4.4 场景部署失败（$API_STATUS：$resp）"
  echo "$resp" | head -c 400; echo
fi

# ---------------------------------------------------------------- S4.5 状态聚合
api_call GET "/api/v1/scenarios/$SC_ID/status"
assert_status "S4.5 部署状态查询 200" "200" "$API_STATUS"
assert_contains "S4.5 状态含通道绑定信息" "$RESP" "$CH"

# ---------------------------------------------------------------- S4.6 停止
api_call POST "/api/v1/scenarios/$SC_ID/stop"
assert_status "S4.6 场景停止 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S4.7 反向验证
api_call GET "/api/v1/scenarios/no-such-scenario/status"
if [ "$API_STATUS" = "-1" ]; then
  fail "S4.7 网络错误"
else
  assert_status "S4.7 反向：不存在场景状态 404" "404" "$API_STATUS"
fi

# ---------------------------------------------------------------- 交接
echo "DEMO_SC_ID=$SC_ID" >> "$SCRIPT_DIR/.demo-env"
pass "S4 交接：DEMO_SC_ID=$SC_ID"

summarize
exit $?

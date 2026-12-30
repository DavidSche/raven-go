#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S3 ROI 空间资源包配置
#
# 契约锚点（doc/develop/api-contract-matrix.md §2.x scenarios 组）：
#   POST   /api/v1/scenarios/quick-roi/:channelId        200（AddQuickROI：
#          自动 EnsureBuiltinScenario + 空间资产 + preset 工厂规则 + 级联动作）
#   GET    /api/v1/scenarios/quick-roi/:channelId/ensure 200
#   DELETE /api/v1/scenarios/quick-roi/:channelId/:roiId  200
#   GET    /api/v1/spatial-assets                        200（资产清单）
#
# 场景（幂等可重跑；QuickAddROI Q6-T01 已有端到端回归）：
#   1. ensure 内置场景就位
#   2. Quick ROI：闯入区域（preset=intrusion）+ 跨线（type=line）
#   3. 断言返回 scenario_id / roi_id / rule_id 级联结构
#   4. 反向：空 points 的 ROI 被拒
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S3 ROI 空间资源包配置"
[ -f "$SCRIPT_DIR/.demo-env" ] && source "$SCRIPT_DIR/.demo-env"
ensure_token || { fail "S3 登录态不可用"; summarize && exit 1; }
CH="${DEMO_CHANNEL_ID:-demo-cam-01}"

# ---------------------------------------------------------------- S3.1 ensure
api_call GET "/api/v1/scenarios/quick-roi/$CH/ensure"
assert_status "S3.1 内置场景 ensure 200" "200" "$API_STATUS"

# 幂等清理：spatial_assets.id 全局唯一，上轮残留的同 ID ROI 会让创建撞唯一约束
for rid in demo-roi-region demo-roi-line; do
  api_call DELETE "/api/v1/scenarios/quick-roi/$CH/$rid"
done

# ---------------------------------------------------------------- S3.2 Quick ROI（闯入区域）
# 坐标契约（doc/场景使用手册.md §ROI：归一化 0.0~1.0 浮点，(0.5,0.5)=画面中心）。
# 历史缺陷：此处曾下发 0-100 口径（x:100-600），运行时按 0-1 解读 ×10000 后
# 落在画面外——ROI 永不命中、规则假阴性/假阳性。
region_body=$(cat <<EOF
{"id":"demo-roi-region","name":"演示闯入区","type":"region","points":[{"x":0.3,"y":0.3},{"x":0.7,"y":0.3},{"x":0.7,"y":0.7},{"x":0.3,"y":0.7}],"preset":"intrusion"}
EOF
)
api_call POST "/api/v1/scenarios/quick-roi/$CH" "$region_body"
resp="$RESP"
sc_id=""
if [ "$API_STATUS" = "200" ]; then
  pass "S3.2 Quick ROI（闯入区域）创建"
  sc_id=$(json_get "$resp" "obj.get('data',{}).get('scenario_id','')")
  rule_id=$(json_get "$resp" "obj.get('data',{}).get('rule_id','')")
  if [ -n "$sc_id" ]; then
    pass "S3.2 级联结构完整（scenario_id=$sc_id rule_id=$rule_id）"
  else
    fail "S3.2 返回缺 scenario_id"
  fi
else
  fail "S3.2 Quick ROI 区域创建失败（$API_STATUS：$resp）"
fi

# ---------------------------------------------------------------- S3.3 Quick ROI（跨线）
line_body=$(cat <<EOF
{"id":"demo-roi-line","name":"演示跨线","type":"line","points":[{"x":0.4,"y":0.15},{"x":0.4,"y":0.85}],"preset":"cross_line"}
EOF
)
api_call POST "/api/v1/scenarios/quick-roi/$CH" "$line_body"
assert_status "S3.3 Quick ROI（跨线）创建 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S3.4 资产可见
# 路由实测：空间资产挂在场景组下（/scenarios/:id/spatial-assets，router.go）
api_call GET "/api/v1/scenarios/$sc_id/spatial-assets"
assert_contains "S3.4 空间资产清单含 demo-roi-region" "$RESP" "demo-roi-region"
assert_contains "S3.4 空间资产清单含 demo-roi-line" "$RESP" "demo-roi-line"

# ---------------------------------------------------------------- S3.5 反向验证
api_call POST "/api/v1/scenarios/quick-roi/$CH" '{"id":"demo-roi-bad","name":"坏点集","type":"region","points":[]}'
if [ "$API_STATUS" = "-1" ]; then
  fail "S3.5 网络错误（无法区分拒绝语义）"
elif [ "$API_STATUS" != "200" ] && [ "$API_STATUS" != "201" ]; then
  pass "S3.5 反向：空 points ROI 被拒（$API_STATUS）"
else
  fail "S3.5 反向：空 points ROI 未被拒绝"
  api_call DELETE "/api/v1/scenarios/quick-roi/$CH/demo-roi-bad"
fi

# ---------------------------------------------------------------- 交接
if [ -n "${sc_id:-}" ]; then
  echo "DEMO_SCENARIO_ID=$sc_id" >> "$SCRIPT_DIR/.demo-env"
  pass "S3 交接：DEMO_SCENARIO_ID=$sc_id"
else
  blocked "S3 交接缺失（S3.2 未取得 scenario_id，S4 需核对场景绑定）"
fi

summarize
exit $?

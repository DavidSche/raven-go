#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S1 模型添加
#
# 契约锚点（doc/develop/api-contract-matrix.md §2.x models 组）：
#   GET    /api/v1/models        200 {items:[...]}
#   POST   /api/v1/models        201/200（SaveModel）
#   DELETE /api/v1/models/:key   200
#   PATCH  /api/v1/models/:key   200（UpdateModel）
#
# 场景（幂等可重跑）：
#   1. 列举已注册模型（种子 default=yolo26n 人体检测）
#   2. 将本机真实 ONNX（models/dfine/dfine_n_coco.onnx）注册为 demo 模型
#   3. 断言模型条目字段（path/type/task/classes）
#   4. 反向：路径不存在/类型未知的注册请求被拒
#   5. 收尾输出 DEMO_MODEL_KEY 供后续 Stage 使用（s1 写入 env 文件）
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S1 模型添加"
ensure_token || { fail "S1 登录态不可用"; summarize; exit 1; }

DEMO_MODEL_KEY="demo-vehicle"
DEMO_MODEL_PATH="models/dfine/dfine_n_coco.onnx"

# ---------------------------------------------------------------- S1.0 GPU 全局配置
# ai:use_cuda=true（演示配置预设，空库 seed 时种入）→ 断言 GET 侧生效；
# 同时验证 POST ai-config 回读契约（不改变当前值）。
api_call GET /api/v1/ai-config
resp="$RESP"
assert_status "S1.0a GET ai-config 200" "200" "$API_STATUS"
cuda_val=$(json_get "$resp" "obj.get('data',{}).get('use_cuda')")
# 平台自适应期望（与 run-demo gen_demo_config 同口径）：Darwin→false，其它→true
if [ "$(uname -s)" = "Darwin" ]; then WANT_CUDA="false"; else WANT_CUDA="true"; fi
if [ "$cuda_val" = "$WANT_CUDA" ] || [ "$cuda_val" = "$(echo "$WANT_CUDA" | sed 's/^false$/False/;s/^true$/True/')" ]; then
  pass "S1.0b use_cuda=$WANT_CUDA（与平台期望一致）"
else
  fail "S1.0b use_cuda 期望 $WANT_CUDA，实际 '$cuda_val'（检查 gen_demo_config 与空库 seed）"
fi
POST_ONNX_LIB="./lib/onnxruntime.dll"
[ "$(uname -s)" = "Darwin" ] && POST_ONNX_LIB="./lib/onnxruntime.dylib"
api_call POST /api/v1/ai-config "{\"use_cuda\": $WANT_CUDA, \"onnx_lib_path\": \"$POST_ONNX_LIB\"}"
assert_status "S1.0c POST ai-config 回写 200" "200" "$API_STATUS"
# 实测契约：带字段即置位 changed → restart_required=true（与值是否相同无关）；
# 值未变故运行时无实际影响，此处仅验证回读契约，不执行重启。
restart_required=$(json_get "$RESP" "obj.get('data',{}).get('restart_required')")
assert_contains "S1.0d 回写置位 restart_required（实测契约）" "$resp" 'true'
echo "    （restart_required=$restart_required；写入值与运行值一致，无需重启）"

# ---------------------------------------------------------------- S1.1 列表
api_call GET /api/v1/models
resp="$RESP"
assert_status "S1.1 列举模型 200" "200" "$API_STATUS"
assert_contains "种子模型 default 存在（yolo26n）" "$resp" '"default"'
# 响应实测：data.models 数组（handler_types.go ModelInfo，gin.H{"models": ...}）
items_count=$(json_get "$resp" "len(obj.get('data',{}).get('models',[]))")
[ -n "$items_count" ] && [ "$items_count" != "0" ] && pass "模型清单非空（$items_count 条）" || fail "模型清单为空"

# ---------------------------------------------------------------- S1.2 幂等清理
api_call GET "/api/v1/models"
existing=$(json_get "$RESP" "[m.get('id') for m in obj.get('data',{}).get('models',[]) if m.get('id')=='$DEMO_MODEL_KEY']")
if [ "$existing" != "[]" ] && [ -n "$existing" ]; then
  api_call DELETE "/api/v1/models/$DEMO_MODEL_KEY"
  if [ "$API_STATUS" = "409" ]; then
    # 台账 #22：历史场景仍引用本模型（如 --keep 会话遗留）→ 场景清扫解挡后重试
    demo_sweep_scenarios
    api_call DELETE "/api/v1/models/$DEMO_MODEL_KEY"
  fi
  assert_status "S1.2 幂等清理：删除旧 demo 模型" "200" "$API_STATUS"
else
  pass "S1.2 幂等清理：无残留 demo 模型"
fi

# ---------------------------------------------------------------- S1.3 注册真实 ONNX
if [ ! -f "$DEMO_MODEL_PATH" ]; then
  blocked "S1.3 本机模型文件缺失（$DEMO_MODEL_PATH）——跳过注册，后续环节用种子 default 模型"
  echo "DEMO_MODEL_KEY=default" > "$SCRIPT_DIR/.demo-env"
  summarize && exit 0
fi
# 请求实测：SaveModelRequest{key, config, enable}（handler_types.go）
body=$(cat <<EOF
{
  "key": "$DEMO_MODEL_KEY",
  "enable": true,
  "config": {
    "type": "dfine",
    "model_path": "$DEMO_MODEL_PATH",
    "num_threads": 1,
    "conf_threshold": 0.3,
    "iou_threshold": 0.45,
    "input_size": 640,
    "num_classes": 80,
    "classes": [2, 3, 5, 7],
    "task": "detect",
    "description": "演示车辆检测（D-FINE COCO class 2/3/5/7）"
  }
}
EOF
)
api_call POST /api/v1/models "$body"
resp="$RESP"
if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "201" ]; then
  pass "S1.3 注册 demo 车辆检测模型（$DEMO_MODEL_KEY，真实 ONNX）"
else
  fail "S1.3 注册模型失败（状态 $API_STATUS：$resp）——回退种子模型继续"
  echo "DEMO_MODEL_KEY=default" > "$SCRIPT_DIR/.demo-env"
  summarize
  exit 1
fi

# ---------------------------------------------------------------- S1.4 字段校验
api_call GET "/api/v1/models"
m_path=$(json_get "$RESP" "[m.get('model_path') for m in obj.get('data',{}).get('models',[]) if m.get('id')=='$DEMO_MODEL_KEY'][0]")
assert_eq "S1.4 模型路径落库正确" "$DEMO_MODEL_PATH" "$m_path"
assert_contains "S1.4 类型映射 dfine" "$RESP" '"dfine"'

# ---------------------------------------------------------------- S1.5 反向验证
api_call POST /api/v1/models '{"id":"bad-model","type":"dfine","model_path":"models/__no_such__.onnx"}'
if [ "$API_STATUS" = "-1" ]; then
  fail "S1.5 网络错误（无法区分拒绝语义）"
elif [ "$API_STATUS" = "400" ] || [ "$API_STATUS" = "500" ]; then
  pass "S1.5 反向：不存在路径的注册被拒（$API_STATUS）"
else
  fail "S1.5 反向：不存在路径注册未被拒绝（状态 $API_STATUS）"
fi

# ---------------------------------------------------------------- 交接
echo "DEMO_MODEL_KEY=$DEMO_MODEL_KEY" > "$SCRIPT_DIR/.demo-env"
echo "DEMO_ADMIN_HINT=see-.demo-admin-pass" >> "$SCRIPT_DIR/.demo-env"
pass "S1 交接：DEMO_MODEL_KEY=$DEMO_MODEL_KEY（写入 .demo-env）"

summarize
exit $?

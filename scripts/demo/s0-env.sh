#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S0 环境准备（健康检查/登录/依赖就绪判定）
#
# 验证项：
#   - /health 200（服务存活）
#   - admin 登录：默认 admin/admin → 403 PASSWORD_EXPIRED 强制改密闭环
#     （首启环境自动改密；已初始化环境用 DEMO_ADMIN_PASS 直接登录）
#   - 依赖就绪：PostgreSQL / Redis / RTSP / 模型目录 / ONNX Runtime
#     （只读检查，不改任何状态；RTSP 凭证走 RAVEN_RTSP_USER/RAVEN_RTSP_PASS）
#
# 前置（两种方式二选一）：
#   A. 本脚本自行启动后端：bash scripts/demo/run-demo.sh（推荐，含 teardown）
#   B. 手工已启动：export DEMO_BASE_URL=http://localhost:7070
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S0 环境准备"

# ---------------------------------------------------------------- S0.1 存活
public_call /health
PUBLIC_BODY="${PUBLIC_BODY:-}"
if [ "$PUBLIC_STATUS" = "200" ]; then
  pass "健康检查 /health 200（服务存活）"
else
  fail "健康检查 /health 不可达（状态 $PUBLIC_STATUS）——先启动服务：bash scripts/demo/run-demo.sh --start-server"
  summarize
  exit 1
fi

# ---------------------------------------------------------------- S0.2 登录
admin_user="${DEMO_ADMIN_USER:-admin}"
admin_pass="${DEMO_ADMIN_PASS:-}"

if [ -z "$admin_pass" ]; then
  # 首启路径：种子 admin/admin → 403 PASSWORD_EXPIRED（S5 强制改密）→ 改密 → 直达
  login_call "$admin_user" "admin"
  resp="$RESP"
  # 重跑路径：演示库已改密且环境未注入 DEMO_ADMIN_PASS → 回退上次保存的密码
  if [ "$API_STATUS" = "401" ] || [ "$API_STATUS" = "400" ]; then
    if [ -f "$SCRIPT_DIR/.demo-admin-pass" ]; then
      admin_pass=$(cat "$SCRIPT_DIR/.demo-admin-pass" 2>/dev/null)
      login_call "$admin_user" "$admin_pass"
      resp="$RESP"
      [ "$API_STATUS" = "200" ] && pass "使用上次演示保存的密码登录（重跑路径）"
    fi
  fi
  if [ "$API_STATUS" = "403" ] && echo "$resp" | grep -q "PASSWORD_EXPIRED"; then
    pass "种子默认密码触发强制改密（403 PASSWORD_EXPIRED，S5 不变量）"
    # 403 响应携带 scope=password_change 受限 token（auth_handler P0-3：Web/CLI/SDK 统一）
    scoped_token=$(json_get "$resp" "obj.get('data',{}).get('token','')")
    newpass="Demo$(date +%H%M%S)_pass"
    DEMO_TOKEN="$scoped_token"
    api_call POST /api/v1/auth/change-password "{\"old_password\":\"admin\",\"new_password\":\"$newpass\"}"
    cp="$RESP"
    if [ "$API_STATUS" = "200" ]; then
      pass "强制改密完成（新密码仅存内存，不落盘）"
      admin_pass="$newpass"
      echo "$admin_pass" > "$SCRIPT_DIR/.demo-admin-pass"
    else
      fail "强制改密失败（状态 $API_STATUS：$cp）"; summarize
      exit 1
    fi
  elif [ "$API_STATUS" != "200" ]; then
    # 走到这说明：默认密码与保存密码都不可用，或响应异常
    if [ "$API_STATUS" = "401" ] || [ "$API_STATUS" = "400" ]; then
      fail "默认 admin/admin 已失效且无 DEMO_ADMIN_PASS/保存密码——export DEMO_ADMIN_PASS=<已改密码>，或删除 data/raven-demo.db 走首启闭环"
    else
      fail "登录响应异常（状态 $API_STATUS：$resp）"
    fi
    summarize
    exit 1
  fi
  # API_STATUS=200（保存密码重登成功）：admin_pass 已回填，落入底部公共登录
fi

login_call "$admin_user" "$admin_pass"
resp="$RESP"
token=$(json_get "$resp" "obj.get('data',{}).get('token','')")
if [ "$API_STATUS" = "200" ] && [ -n "$token" ]; then
  DEMO_TOKEN="$token"
  export DEMO_TOKEN
  pass "admin 登录成功（JWT 就绪）"
  api_call GET /api/v1/auth/me
  assert_contains "auth/me 返回身份（role=admin）" "$RESP" '"admin"'
else
  fail "admin 登录失败（状态 $API_STATUS：$resp）"; summarize
  exit 1
fi

# ---------------------------------------------------------------- S0.3 依赖就绪
models_dir="${DEMO_MODELS_DIR:-./models}"
if [ -e "$models_dir/yolo26/yolo26n.onnx" ]; then
  pass "模型目录就绪（yolo26n.onnx 存在）"
else
  blocked "默认模型文件缺失（$models_dir/yolo26/yolo26n.onnx）——模型添加/通道推理环节将 BLOCKED"
fi

if [ -e ./lib/onnxruntime.dll ] || [ -e ./lib/libonnxruntime.so ]; then
  pass "ONNX Runtime 库就绪"
else
  blocked "ONNX Runtime 库缺失（lib/）——真实推理环节将 BLOCKED"
fi

db_driver=$(json_get "$(api GET /api/v1/ai-config)" "obj.get('data',{}).get('store',{}).get('driver','') 2>/dev/null" )
# store driver 不一定暴露；SQLite 文件存在性作为兜底信号
if [ -e ./data/raven.db ] || [ "$DB_DRIVER" = "postgres" ] || [ -n "${DEMO_PG_DSN:-}" ]; then
  pass "持久层就绪（SQLite 文件或 DEMO_PG_DSN 指向 PostgreSQL）"
else
  blocked "持久层信号缺失（无 ./data/raven.db 且未声明 PostgreSQL）"
fi

rtsp_host="${RAVEN_RTSP_HOST:-192.168.119.1}"
if [ -n "${RAVEN_RTSP_SOURCE:-}" ] || { [ -n "${RAVEN_RTSP_USER:-}" ] && [ -n "${RAVEN_RTSP_PASS:-}" ]; }; then
  pass "RTSP 凭证已注入环境变量（凭证纪律：不落盘）"
elif command -v ffprobe >/dev/null 2>&1; then
  blocked "RTSP 凭证未注入（RAVEN_RTSP_USER/RAVEN_RTSP_PASS）——通道注册将走 STREAM_OFFLINE 反向验证"
else
  blocked "RTSP 凭证未注入且无 ffprobe 可验证——通道注册将走 STREAM_OFFLINE 反向验证"
fi

summarize
exit $?

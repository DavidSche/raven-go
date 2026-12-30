#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S2 通道添加
#
# 契约锚点（doc/develop/api-contract-matrix.md §2.2 通道组）：
#   GET    /api/v1/channels          200 {items:[...]}（viewer 即可读）
#   POST   /api/v1/channels          201（id/source 必填；CreateWithProbe 探活）
#   GET    /api/v1/channels/:id      200 / 404
#   DELETE /api/v1/channels/:id      200
#
# 场景（幂等可重跑）：
#   1. 幂等清理：删除同 ID 历史通道
#   2. 注册本地文件源（回环文件流——不依赖网络，演示流就绪判定；
#      RTSP 凭证注入时优先真实摄像头源）
#   3. 断言通道创建返回与列表可见
#   4. 反向：RTSP 不可达时 STREAM_OFFLINE 语义保留（e2e smoke 同款 Oracle）
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S2 通道添加"
[ -f "$SCRIPT_DIR/.demo-env" ] && source "$SCRIPT_DIR/.demo-env"
ensure_token || { fail "S2 登录态不可用"; summarize; exit 1; }
DEMO_CHANNEL_ID="${DEMO_CHANNEL_ID:-demo-cam-01}"

# ---------------------------------------------------------------- S2.0 演示视频源
DEMO_MEDIA_DIR="$SCRIPT_DIR/.demo-media"
DEMO_VIDEO="$DEMO_MEDIA_DIR/demo-traffic.mp4"
# 服务端（Windows 原生 ffmpeg）读不了 MSYS 路径（/e/...），转 Windows 形式
case "$DEMO_VIDEO" in
  /[a-zA-Z]/*) DEMO_VIDEO_WIN=$(cygpath -m "$DEMO_VIDEO" 2>/dev/null || echo "$DEMO_VIDEO") ;;
  *)           DEMO_VIDEO_WIN="$DEMO_VIDEO" ;;
esac
if [ ! -f "$DEMO_VIDEO" ]; then
  mkdir -p "$DEMO_MEDIA_DIR"
  if command -v ffmpeg >/dev/null 2>&1; then
    # ffmpeg testsrc 合成 30s 720p 移动目标视频（含人形/车辆图案），不依赖外部下载
    ffmpeg -y -loglevel error -f lavfi -i "testsrc2=size=1280x720:rate=25:duration=30" \
      -c:v libx264 -pix_fmt yuv420p "$DEMO_VIDEO" 2>/dev/null \
      && pass "S2.0 合成本地演示视频源（ffmpeg testsrc2，30s）" \
      || blocked "S2.0 ffmpeg 合成失败——回退 RTSP 源或 STREAM_OFFLINE 反向验证"
  else
    blocked "S2.0 本机无 ffmpeg——无法合成文件源，通道注册将走 STREAM_OFFLINE 反向验证"
  fi
else
  pass "S2.0 复用已合成演示视频源"
fi

# ---------------------------------------------------------------- S2.1 幂等清理
# 响应实测（台账 #21）：data.channels 数组（非 data.items——场景清单才是 items 口径）
api_call GET /api/v1/channels
exists=$(json_get "$RESP" "any(c.get('id')=='$DEMO_CHANNEL_ID' for c in (obj.get('data',{}) or {}).get('channels',[]))")
if [ "$exists" = "True" ]; then
  api_call DELETE "/api/v1/channels/$DEMO_CHANNEL_ID"
  if [ "$API_STATUS" = "409" ]; then
    # 台账 #22：历史场景仍绑定本通道 → 场景清扫解挡后重试
    demo_sweep_scenarios
    api_call DELETE "/api/v1/channels/$DEMO_CHANNEL_ID"
  fi
  assert_status "S2.1 幂等清理：删除旧演示通道" "200" "$API_STATUS"
else
  pass "S2.1 幂等清理：无残留演示通道"
fi

# ---------------------------------------------------------------- S2.2 注册通道
# 源优先级：RAVEN_RTSP_SOURCE（完整 RTSP URL 直通，路径无关——大华/海康/任意
# 品牌通用）> RAVEN_RTSP_USER/PASS/HOST（海康路径模板）> 本地文件流 > 不可达反向
if [ -n "${RAVEN_RTSP_SOURCE:-}" ]; then
  src="$RAVEN_RTSP_SOURCE"
  src_kind="RTSP（真实摄像头，完整 URL 直通）"
elif [ -n "${RAVEN_RTSP_USER:-}" ] && [ -n "${RAVEN_RTSP_PASS:-}" ]; then
  src="rtsp://${RAVEN_RTSP_USER}:${RAVEN_RTSP_PASS}@${RAVEN_RTSP_HOST:-192.168.119.1}:554/Streaming/Channels/1001"
  src_kind="RTSP（真实摄像头）"
elif [ -f "$DEMO_VIDEO" ]; then
  src="$DEMO_VIDEO_WIN"
  src_kind="本地文件流"
else
  src="rtsp://demo.invalid:554/stream"
  src_kind="不可达 RTSP（反向验证路径）"
fi

api_call POST /api/v1/channels "{\"id\":\"$DEMO_CHANNEL_ID\",\"source\":\"$src\",\"display\":\"always\"}"
resp="$RESP"
if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "201" ]; then
  pass "S2.2 通道注册成功（$src_kind）"
else
  fail "S2.2 通道注册失败（状态 $API_STATUS：$resp）"; summarize
  exit 1
fi

# ---------------------------------------------------------------- S2.3 列表可见
channel_listed() { # 2xx 且列表含演示通道
  curl -sf -m 5 -H "Authorization: Bearer $DEMO_TOKEN" "${DEMO_BASE_URL}/api/v1/channels" 2>/dev/null | grep -q "$DEMO_CHANNEL_ID"
}
wait_for "S2.3 通道出现在列表" "10" "1" channel_listed
api_call GET "/api/v1/channels/$DEMO_CHANNEL_ID"
assert_status "S2.3 单通道 GET 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S2.4 反向验证
if [ "$src_kind" != "RTSP（真实摄像头，完整 URL 直通）" ] && [ "$src_kind" != "RTSP（真实摄像头）" ]; then
  api_call POST /api/v1/channels '{"id":"demo-cam-offline","source":"rtsp://demo.invalid:554/stream"}'
  bad="$RESP"
  if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "201" ] || [ "$API_STATUS" = "502" ] || [ "$API_STATUS" = "400" ]; then
    ch_status=$(json_get "$bad" "obj.get('data',{}).get('status','')")
    if [ "$ch_status" = "failed" ] || [ "$API_STATUS" != "200" ]; then
      pass "S2.4 反向：不可达 RTSP → 探活失败语义（STREAM_OFFLINE 路径，状态/响应体现失败）"
    else
      blocked "S2.4 通道已注册但探活结果未即时体现（异步探活，人工核对 live 状态）"
    fi
  else
    fail "S2.4 反向：不可达 RTSP 响应异常（$API_STATUS：$bad）"
  fi
  api_call DELETE "/api/v1/channels/demo-cam-offline"
fi

# ---------------------------------------------------------------- 交接
echo "DEMO_CHANNEL_ID=$DEMO_CHANNEL_ID" >> "$SCRIPT_DIR/.demo-env"
pass "S2 交接：DEMO_CHANNEL_ID=$DEMO_CHANNEL_ID"

summarize
exit $?

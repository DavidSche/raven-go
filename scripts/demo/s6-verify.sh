#!/usr/bin/env bash
# ============================================================================
# raven-go 真实场景演示——S6 规则运行时语义验证（ROI 坐标契约 + 驻留 A/B）
#
# 对应演示文档 §6.1（cumulative 驻留 + region_count 触发器运行时验证）：
#   把「合成视频 + 可控 ROI + 事件时间线断言」的全自动 A/B 实验沉淀为
#   可重复的验收阶段，验证三项语义：
#     1. ROI 坐标契约（归一化 0.0~1.0）下四类空间规则真实命中（台账 #16）
#     2. region_count 触发器 count_operator/count_value 形态（ge1 非退化，台账 #19）
#     3. cumulative vs continuous 驻留的重进语义差异（累计保留 vs 清零重计，台账 #20）
#
# 方法（自定位校准，不硬编码目标坐标）：
#   S6.0 幂等清理（复跑安全）
#   S6.1 person-motion 素材保障（缺失时 ffmpeg 合成静止人形）+ 本地文件通道
#   S6.2 场景骨架：全屏 ROI + 四规则（s6_ 前缀，与库内其他事件隔离）
#        region_count-ge1 触发器形态 / cumulative dwell / continuous dwell / in_region 探针
#   S6.3 部署 + 等待首个规则事件（轮询，无固定 sleep）
#   S6.4 校准：全屏 ROI 下捕获事件检测框 → 换算 0-1 契约坐标 → PUT 热更新收紧
#   S6.5 基线：四规则按 cooldown 节奏触发
#   S6.6 负对照：ROI 移至空角落 → 全规则静默（cumulative 固化 / continuous 清零）
#   S6.7 复进判别：ROI 移回 → cumulative 立即复燃；continuous 重计后复燃（时差断言）
#   S6.8 收尾：stop + delete 场景/通道（自清理，不遗留演示资源）
#
# 契约锚点：
#   PUT  /api/v1/scenarios/:id/spatial-assets/:aid（ROI 热更新，即时生效）
#   GET  /api/v1/events（EventBus 缓存；按 attributes.rule_id 过滤）
#   事件分析判定在 s6_events_probe.py（时间线语义），本脚本只做编排与资源管理。
# ============================================================================
set -uo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=demo-lib.sh
source "$SCRIPT_DIR/demo-lib.sh"

info "S6 规则运行时语义验证（ROI 坐标契约 + 驻留 A/B）"
[ -f "$SCRIPT_DIR/.demo-env" ] && source "$SCRIPT_DIR/.demo-env"
ensure_token || { fail "S6 登录态不可用"; summarize; exit 1; }

CH="demo-dwell-verify"
SC="dwell-verify"
# 素材与帧尺寸口径一致：合成/内置视频均为 640x480，且本会话已实证
# 检测框坐标即管线处理帧空间（不随源分辨率缩放变化）
FRAME_W=640; FRAME_H=480

run_probe() { # run_probe <描述> <阶段名> —— python 探针统一编排
  local desc="$1" phase="$2"
  S6_TOKEN="$DEMO_TOKEN" S6_BASE_URL="$DEMO_BASE_URL" \
    S6_FRAME_W="$FRAME_W" S6_FRAME_H="$FRAME_H" \
    python "$SCRIPT_DIR/s6_events_probe.py" "$phase"
  local rc=$?
  case $rc in
    0) pass "$desc" ;;
    3) blocked "$desc（能力门禁，探针输出见上）" ;;
    *) fail "$desc（探针输出见上）" ;;
  esac
  return 0
}

# ---------------------------------------------------------------- S6.0 幂等清理
api_call POST "/api/v1/scenarios/$SC/stop"
api_call DELETE "/api/v1/scenarios/$SC"
api_call DELETE "/api/v1/channels/$CH"
pass "S6.0 幂等清理（复跑安全）"

# ---------------------------------------------------------------- S6.1 素材与通道
DEMO_MEDIA_DIR="$SCRIPT_DIR/.demo-media"
VID="$DEMO_MEDIA_DIR/person-motion.mp4"
if [ ! -f "$VID" ]; then
  mkdir -p "$DEMO_MEDIA_DIR"
  if command -v ffmpeg >/dev/null 2>&1; then
    # 合成 20s 640x480 静止人形（右下 1/4 区）：驻留语义需要位置稳定的目标
    ffmpeg -y -loglevel error -f lavfi \
      -i "color=c=gray@0x303030:s=640x480:d=20:r=12" -f lavfi \
      -i "color=c=black:s=80x160:d=20:r=12" \
      -filter_complex "[1]format=yuv420p[fg];[fg]drawbox=x=0:y=0:w=80:h=160:color=black@1:t=fill[fg2];[0][fg2]overlay=x=548:y=240" \
      -c:v libx264 -pix_fmt yuv420p "$VID" 2>/dev/null \
      && pass "S6.1 合成驻留验证素材（ffmpeg，20s 640x480 静止人形）" \
      || { blocked "S6.1 ffmpeg 合成失败——无法保障可检出目标"; summarize; exit 0; }
  else
    blocked "S6.1 本机无 ffmpeg 且无内置素材——S6 无法运行"
    summarize; exit 0
  fi
else
  pass "S6.1 复用内置驻留验证素材（person-motion.mp4）"
fi
case "$VID" in
  /[a-zA-Z]/*) VID_WIN=$(cygpath -m "$VID" 2>/dev/null || echo "$VID") ;;
  *)           VID_WIN="$VID" ;;
esac
api_call POST /api/v1/channels "{\"id\":\"$CH\",\"source\":\"$VID_WIN\",\"display\":\"always\"}"
if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "201" ]; then
  pass "S6.1 验证通道注册（本地文件源，decoder 循环播放）"
else
  blocked "S6.1 通道注册失败（$API_STATUS）——本地文件源应确定性成功，核对 ffmpeg 环境"
  summarize; exit 0
fi

# ---------------------------------------------------------------- S6.2 场景骨架
# 全屏 ROI（0.01~0.99）起步：先保证任意位置目标可命中，S6.4 再按实测检测框收紧；
# 规则全部 s6_ 前缀 + cooldown 3s；阈值 4s（12.5fps 素材下重计相位差可测）。
# 验证语义与类别无关，固定用种子 default（yolo26n person）——
# 不跟 DEMO_MODEL_KEY（s1 注册的 demo-vehicle 为 dfine 车辆模型，对合成人形不检出）。
# 规则全部 s6_ 前缀 + cooldown 3s；阈值 4s（12.5fps 素材下重计相位差可测）。
SC_BODY=$(cat <<EOF
{
  "id": "$SC",
  "name": "S6 驻留与区域计数验证",
  "status": "draft",
  "channel_bindings": [{"channel_id": "$CH", "enabled": true}],
  "spatial_assets": [
    {"id": "roi-person", "name": "目标区（校准后收紧）", "type": "region",
     "points": [{"x":0.01,"y":0.01},{"x":0.99,"y":0.01},{"x":0.99,"y":0.99},{"x":0.01,"y":0.99}],
     "channel_id": "$CH"}
  ],
  "pipeline": {"stages": [
    {"name": "detect", "enabled": true, "model_key": "default"},
    {"name": "tracker", "enabled": true},
    {"name": "rule_engine", "enabled": true}
  ]},
  "rules": [
    {"id": "s6_rc_ge1", "name": "S6 区域计数 ge1", "enabled": true,
     "trigger": {"event": "region_count", "roi_refs": ["roi-person"], "count_operator": "ge", "count_value": 1},
     "when": {"all": [{"fact": "class", "operator": "eq", "value": "person"}]},
     "then": [{"action": "alert", "params": {"event_type": "s6_rc", "cooldown": 3, "message": "s6 region_count>=1"}}]},
    {"id": "s6_dwell_cum", "name": "S6 驻留 cumulative", "enabled": true,
     "trigger": {"event": "dwell_time", "roi_refs": ["roi-person"], "dwell_threshold": 4},
     "when": {"all": [{"fact": "class", "operator": "eq", "value": "person"}]},
     "dwell_time_mode": "cumulative",
     "then": [{"action": "alert", "params": {"event_type": "s6_dcum", "cooldown": 3, "message": "s6 cumulative 4s"}}]},
    {"id": "s6_dwell_cont", "name": "S6 驻留 continuous", "enabled": true,
     "trigger": {"event": "dwell_time", "roi_refs": ["roi-person"], "dwell_threshold": 4},
     "when": {"all": [{"fact": "class", "operator": "eq", "value": "person"}]},
     "dwell_time_mode": "continuous",
     "then": [{"action": "alert", "params": {"event_type": "s6_dcont", "cooldown": 3, "message": "s6 continuous 4s"}}]},
    {"id": "s6_probe_inregion", "name": "S6 in_region 探针", "enabled": true,
     "trigger": {"event": "in_region", "roi_refs": ["roi-person"]},
     "when": {"all": [{"fact": "class", "operator": "eq", "value": "person"}]},
     "then": [{"action": "alert", "params": {"event_type": "s6_probe", "cooldown": 3, "message": "s6 in_region"}}]}
  ]
}
EOF
)
api_call POST /api/v1/scenarios "$SC_BODY"
if [ "$API_STATUS" = "200" ] || [ "$API_STATUS" = "201" ]; then
  pass "S6.2 验证场景创建（全屏 ROI + 四规则）"
else
  fail "S6.2 场景创建失败（$API_STATUS：$RESP）"
  summarize; exit 1
fi

api_call POST "/api/v1/scenarios/$SC/deploy"
assert_status "S6.3 场景部署 200" "200" "$API_STATUS"

# 等待首个 s6_ 规则事件（推理/检测就绪，轮询无固定 sleep）
events_have_s6() {
  api_call GET "/api/v1/events?limit=50"
  [ "$API_STATUS" = "200" ] || return 1
  case "$RESP" in *'"s6_'*) return 0 ;; *) return 1 ;; esac
}
if ! wait_for "S6.3 首个 s6_ 规则事件产生（80s 窗口）" "80" "3" events_have_s6; then
  blocked "S6.3 80s 内无 s6_ 规则事件——素材无可检出目标/推理未就绪"
  api_call POST "/api/v1/scenarios/$SC/stop"; api_call DELETE "/api/v1/scenarios/$SC"
  api_call DELETE "/api/v1/channels/$CH"
  summarize; exit 0
fi

# ---------------------------------------------------------------- S6.4 校准收紧 ROI
CALIB=$(S6_TOKEN="$DEMO_TOKEN" S6_BASE_URL="$DEMO_BASE_URL" \
  S6_FRAME_W="$FRAME_W" S6_FRAME_H="$FRAME_H" \
  python "$SCRIPT_DIR/s6_events_probe.py" calib)
rc=$?
if [ $rc -eq 3 ]; then
  blocked "S6.4 校准失败：未捕获检测框（探针输出见上）"
  api_call POST "/api/v1/scenarios/$SC/stop"; api_call DELETE "/api/v1/scenarios/$SC"
  api_call DELETE "/api/v1/channels/$CH"
  summarize; exit 0
elif [ $rc -ne 0 ] || [ -z "$CALIB" ]; then
  fail "S6.4 校准失败（rc=$rc）"
  summarize; exit 1
fi
assert_contains "S6.4 校准坐标为归一化 0-1 契约（0.0~1.0 浮点）" "$CALIB" '"x":0.'
api_call PUT "/api/v1/scenarios/$SC/spatial-assets/roi-person" "$CALIB"
assert_status "S6.4 校准 ROI 热更新 200" "200" "$API_STATUS"

# ---------------------------------------------------------------- S6.5-6.7 A/B 三段
run_probe "S6.5 基线：四规则按 cooldown 节奏触发" "baseline"

EMPTY_BODY='{"points":[{"x":0.01,"y":0.01},{"x":0.02,"y":0.01},{"x":0.02,"y":0.02},{"x":0.01,"y":0.02}]}'
api_call PUT "/api/v1/scenarios/$SC/spatial-assets/roi-person" "$EMPTY_BODY"
assert_status "S6.6 ROI 移至空角落 200" "200" "$API_STATUS"
run_probe "S6.6 负对照：ROI 移出后全规则静默" "negative"

api_call PUT "/api/v1/scenarios/$SC/spatial-assets/roi-person" "$CALIB"
assert_status "S6.7 ROI 移回目标 200" "200" "$API_STATUS"
run_probe "S6.7 复进判别：cumulative 立即复燃 / continuous 重计" "reentry"

# ---------------------------------------------------------------- S6.8 收尾（自清理）
api_call POST "/api/v1/scenarios/$SC/stop"
api_call DELETE "/api/v1/scenarios/$SC"
api_call DELETE "/api/v1/channels/$CH"
pass "S6.8 验证资源自清理（场景/通道）"

summarize
exit $?

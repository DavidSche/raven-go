#!/usr/bin/env python3
# ============================================================================
# s6-verify.sh 事件分析探针（演示 harness 内部组件，非独立入口）
#
# 用法: python s6_events_probe.py <calib|baseline|negative|reentry>
# 环境变量: S6_TOKEN / S6_BASE_URL / S6_FRAME_W / S6_FRAME_H
# 输出: 判定明细走 stderr（harness 日志可见）；calib 阶段向 stdout 输出收紧后
#       的 ROI points JSON（0-1 契约坐标，供 bash PUT 热更新）。
# 退出码: 0=通过  3=BLOCKED（能力门禁）  1=FAIL
#
# 事件时间线口径：全部取自 GET /api/v1/events（EventBus 环形缓存），时间戳为
# 服务端墙钟（与本机同源）；纳秒精度按秒截断解析（本阶段断言粒度 ≥1s）。
# 规则过滤用 s6_ 前缀——与库内可能残留的其他验证规则事件天然隔离。
# ============================================================================
import json
import os
import sys
import time
import urllib.request
from datetime import datetime, timedelta

PHASE = sys.argv[1] if len(sys.argv) > 1 else ""
TOKEN = os.environ.get("S6_TOKEN", "")
BASE = os.environ.get("S6_BASE_URL", "http://127.0.0.1:17070").rstrip("/")

RULES = ("s6_rc_ge1", "s6_dwell_cum", "s6_dwell_cont", "s6_probe_inregion")


def die(msg, code):
    print(msg, file=sys.stderr)
    sys.exit(code)


def events():
    req = urllib.request.Request(
        BASE + "/api/v1/events?limit=200",
        headers={"Authorization": "Bearer " + TOKEN},
    )
    return json.load(urllib.request.urlopen(req, timeout=10))["data"]["items"]


def rid(ev):
    return (ev.get("attributes") or {}).get("rule_id", "")


def ts_of(ev):
    try:
        return datetime.fromisoformat(ev["timestamp"].split(".")[0])
    except Exception:
        return None


def now():
    # 事件时间戳为服务端墙钟（与本机同源、同郡），统一用 naive 本地时间比较，
    # 避免 naive/aware 混比 TypeError；断言粒度 ≥1s，无需时区换算
    return datetime.now()


def collect(t_from):
    """按 rule_id 收集时间 ≥ t_from 的 s6_ 规则事件 -> {rule_id: [datetime,...]}"""
    out = {}
    for ev in events():
        r = rid(ev)
        if not r.startswith("s6_"):
            continue
        t = ts_of(ev)
        if t is None or t < t_from:
            continue
        out.setdefault(r, []).append(t)
    return out


# ---------------------------------------------------------------- calib 校准
if PHASE == "calib":
    W, H = int(os.environ["S6_FRAME_W"]), int(os.environ["S6_FRAME_H"])
    deadline, box = time.time() + 60, None
    while time.time() < deadline and box is None:
        for ev in events():
            if rid(ev).startswith("s6_") and (ev.get("detection") or {}).get("box"):
                box = ev["detection"]["box"]
                break
        if box is None:
            time.sleep(2)
    if box is None:
        die("60s 内未捕获任何 s6_ 规则事件/检测框——素材中无可检出目标", 3)
    mn, mx = box["Min"], box["Max"]
    cx, cy = (mn["X"] + mx["X"]) / 2 / W, (mn["Y"] + mx["Y"]) / 2 / H
    if not (0 < cx < 1 and 0 < cy < 1):
        die(f"检测中心 ({cx:.3f},{cy:.3f}) 超出归一化范围——帧尺寸 {W}x{H} 与检测坐标空间不符", 3)
    d = 0.12  # 半宽 12% 画面
    cl = lambda v: round(min(0.995, max(0.005, v)), 4)
    x0, x1, y0, y1 = cl(cx - d), cl(cx + d), cl(cy - d), cl(cy + d)
    print(f"calib: 检测中心 ({cx:.3f},{cy:.3f}) -> 校准 ROI x[{x0},{x1}] y[{y0},{y1}]", file=sys.stderr)
    print(json.dumps({"points": [{"x": x0, "y": y0}, {"x": x1, "y": y0},
                                 {"x": x1, "y": y1}, {"x": x0, "y": y1}]},
                     separators=(",", ":")))
    sys.exit(0)

# ---------------------------------------------------------------- baseline 基线
if PHASE == "baseline":
    time.sleep(3)  # ROI 刚收紧，让在途帧排空（cooldown 3s 同量级）
    t0 = now()
    time.sleep(15)
    got = collect(t0)
    for r in RULES:
        n = len(got.get(r, []))
        extra = f"（首条 {got[r][0].strftime('%H:%M:%S')}）" if n else ""
        print(f"  {r}: {n} 条{extra}", file=sys.stderr)
    missing = [r for r in RULES if not got.get(r)]
    if missing:
        die(f"基线缺失规则触发: {missing}", 1)
    print("baseline: 四规则均按 cooldown 节奏触发", file=sys.stderr)
    sys.exit(0)

# ---------------------------------------------------------------- negative 负对照
if PHASE == "negative":
    time.sleep(3)  # 排空移出瞬间的在途帧
    t0 = now()
    time.sleep(10)
    got = collect(t0)
    total = sum(len(v) for v in got.values())
    if total:
        for r, ts in sorted(got.items()):
            print(f"  {r}: {len(ts)} 条（首条 {ts[0].strftime('%H:%M:%S')}）", file=sys.stderr)
        die(f"负对照失败：ROI 移出后仍有 {total} 条 s6_ 规则事件（预期静默）", 1)
    print("negative: ROI 移出后 10s 全规则静默（cumulative 累计固化 / continuous 状态清零）", file=sys.stderr)
    sys.exit(0)

# ---------------------------------------------------------------- reentry 复进判别
if PHASE == "reentry":
    t0 = now()
    time.sleep(16)
    # 从 t0-2s 起收集：容忍 PUT 返回与探针启动间的归属斜差；
    # 负对照期已静默，无前置事件污染风险
    got = collect(t0 - timedelta(seconds=2))
    cum = min(got.get("s6_dwell_cum", []), default=None)
    cont = min(got.get("s6_dwell_cont", []), default=None)
    if cum is None or cont is None:
        die(f"复进阶段首发事件缺失 cum={cum} cont={cont}", 1)
    d_cum = (cum - t0).total_seconds()
    d_cont = (cont - t0).total_seconds()
    print(f"  cumulative 首发事件 t0{d_cum:+.1f}s；continuous 首发事件 t0{d_cont:+.1f}s"
          f"（时差 {d_cont - d_cum:.1f}s）", file=sys.stderr)
    if d_cum > 4:
        die(f"cumulative 未在 ROI 移回后 4s 内复燃（t0{d_cum:+.1f}s）——累计跨出区保留语义失效", 1)
    if d_cont - d_cum < 1.5:
        die(f"continuous 与 cumulative 首发时差 {d_cont - d_cum:.1f}s < 1.5s——重进清零重计语义失效", 1)
    print("reentry: cumulative 立即复燃（累计保留）；continuous 重计后复燃（重进清零）", file=sys.stderr)
    sys.exit(0)

die(f"未知阶段: {PHASE}", 1)

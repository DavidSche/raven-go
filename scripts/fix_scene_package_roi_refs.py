#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
fix_scene_package_roi_refs.py — 清理 C5 死契约（可选且未被引用的空间资产）

依据《doc/场景包manifest打包规范.md》对 C5 死契约逐包复核后的处置：

  A. 补接线（8 包）：规则使用 enter_region/exit_region 事件但 trigger 缺 roi_refs
     ——规则永不触发（死规则），且 v2 包强制要求 ≥1 空间资产。
     处置：给触发规则补 roi_refs: [\"${KEY}\"]，契约置 required:true。
  B. 删除（3 包）：契约既未被引用、语义上也无必需性（规则已绑定其他 ROI 或为
     跨通道计数、不使用空间几何）。
     处置：从 required_spatial_assets 移除该契约。

用法：
  python scripts/fix_scene_package_roi_refs.py            # dry-run
  python scripts/fix_scene_package_roi_refs.py --apply    # 实际写入
  python scripts/fix_scene_package_roi_refs.py --json     # JSON 输出

退出码：0 = 成功；1 = 运行错误。
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

# 包名 → (处置类型, 契约 key)
#   ("wire",  key)          A. 补接线：enter_region/exit_region 规则缺 roi_refs → 补 + required
#   ("remove", key)         B. 删除死契约
PLAN = {
    # ── A. 补接线：检测/计数类规则本应限定在 ROI 内（规则原文为 enter_region 事件） ──
    "different_blood_cell_type_counting":             ("wire", "COUNT_ZONE"),
    "fine_tune_yolo_for_fire_detection":              ("wire", "DETECT_ZONE"),
    "fine_tune_yolo_for_parking_space_monitoring":    ("wire", "ROI_PARKING"),
    "patient_fall_detection":                         ("wire", "DETECT_ZONE"),
    "pill_counting_using_yolov12":                    ("wire", "COUNT_ZONE"),
    "vehicle_number_plate_recognition":               ("wire", "DETECT_ZONE"),
    # 规则已绑定 PATIENT_BED，ROOM_ZONE 无任何引用且非语义必需 → 删除
    "components_recognition_in_hospital_rooms":       ("remove", "ROOM_ZONE"),
    # ── B. 删除：契约未引用且语义上非必需（规则已绑定其他 ROI / 跨通道计数） ──
    "cricket_bowler_analyzer_using_yolov8_pose":      ("remove", "CREASE_LINE"),
    "pullups_reps_counter":                           ("remove", "BAR_LINE"),
    "cross_parking_gathering":                        ("remove", "DETECT_ZONE"),
    "cross_perimeter_defense":                        ("remove", "PERIMETER_LINE"),
}


def load_manifest(mp: Path) -> tuple[dict, bool]:
    raw = mp.read_bytes()
    crlf = b"\r\n" in raw
    text = raw.decode("utf-8")
    if crlf:
        text = text.replace("\r\n", "\n")
    return json.loads(text), crlf


def save_manifest(mp: Path, data: dict, crlf: bool) -> None:
    out = json.dumps(data, ensure_ascii=False, indent=2)
    if crlf:
        out = out.replace("\n", "\r\n")
    mp.write_text(out + ("\r\n" if crlf else "\n"), encoding="utf-8", newline="")


def wire_roi(data: dict, key: str) -> list[dict]:
    """给 enter_region/exit_region 触发但缺 roi_refs 的规则补 roi_refs；契约置 required。"""
    actions: list[dict] = []
    ref = f"${{{key}}}"
    for r in data.get("rules") or []:
        trig = r.get("trigger") or {}
        if trig.get("event") not in ("enter_region", "exit_region"):
            continue
        if trig.get("roi_refs"):
            continue
        trig["roi_refs"] = [ref]
        actions.append({"rule": r.get("id"), "event": trig["event"], "added_roi_refs": [ref]})
    for sa in data.get("required_spatial_assets") or []:
        if sa.get("key") == key and sa.get("required") is False:
            sa["required"] = True
            actions.append({"contract": key, "required": True})
    return actions


def remove_contract(data: dict, key: str) -> list[dict]:
    """从 required_spatial_assets 移除契约（已移除则返回空动作，保证幂等）。"""
    assets = data.get("required_spatial_assets") or []
    before = len(assets)
    data["required_spatial_assets"] = [a for a in assets if a.get("key") != key]
    if not data["required_spatial_assets"]:
        data.pop("required_spatial_assets", None)
    removed = before - len(data.get("required_spatial_assets") or [])
    if removed <= 0:
        return []
    return [{"contract": key, "removed": removed}]


def main() -> int:
    parser = argparse.ArgumentParser(description="C5 死契约处置（补接线/删除）")
    parser.add_argument("--dir", default="scene_packages", help="场景包根目录（默认 ./scene_packages）")
    parser.add_argument("--apply", action="store_true", help="实际写入（默认 dry-run）")
    parser.add_argument("--json", action="store_true", help="JSON 输出")
    args = parser.parse_args()

    root = Path(args.dir)
    if not root.is_dir():
        print(f"[error] 目录不存在: {root}", file=sys.stderr)
        return 1

    report: list[dict] = []
    for pkg_name, (kind, key) in sorted(PLAN.items()):
        mp = root / pkg_name / "manifest.json"
        if not mp.is_file():
            report.append({"package": pkg_name, "severity": "error", "message": "manifest.json 不存在"})
            continue
        data, crlf = load_manifest(mp)
        try:
            actions = wire_roi(data, key) if kind == "wire" else remove_contract(data, key)
        except Exception as e:  # pragma: no cover
            report.append({"package": pkg_name, "severity": "error", "message": str(e)})
            continue
        if not actions:
            report.append({"package": pkg_name, "severity": "info", "message": f"无需处置（{key}）"})
            continue
        if args.apply:
            save_manifest(mp, data, crlf)
        report.append({
            "package": pkg_name,
            "action": kind,
            "key": key,
            "status": "FIXED" if args.apply else "PENDING",
            "detail": actions,
        })

    if args.json:
        print(json.dumps({"dry_run": not args.apply, "report": report}, ensure_ascii=False, indent=2))
    else:
        for r in report:
            if r.get("detail"):
                detail = "; ".join(
                    (a.get("rule") and f"rule[{a['rule']}]→{','.join(a['added_roi_refs'])}")
                    or (a.get("contract") and (f"contract[{a['contract']}]→required" if "required" in a else f"removed {a['contract']}"))
                    or a.get("message", "")
                    for a in r["detail"]
                )
                print(f"[{r.get('status', r.get('severity', '?'))}] {r['package']}: {r.get('action', '')} {r.get('key', '')} {detail}")
            else:
                print(f"[{r.get('severity', 'info')}] {r['package']}: {r.get('message', '')}")
        pending = [r for r in report if r.get("status")]
        print(f"\n=== 共 {len(report)} 个包，其中 {len(pending)} 个{'待处置（dry-run）' if not args.apply else '已处置'} ===")

    return 0


if __name__ == "__main__":
    sys.exit(main())

#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
fix_scene_package_required.py — 批量修正场景包 manifest 的 C1 违规
（被 ${KEY} 占位符引用但 required:false → required:true）

依据《doc/场景包manifest打包规范.md》规则 1。仅修改「被引用且 required:false」的空间资产，
不动其他字段；修改前打印每个修正的引用上下文供复核。

用法：
  python scripts/fix_scene_package_required.py                 # dry-run：仅列出待修项
  python scripts/fix_scene_package_required.py --apply         # 实际写入
  python scripts/fix_scene_package_required.py --dir PATH      # 指定场景包根目录
  python scripts/fix_scene_package_required.py --pkg a,b,c     # 仅处理指定包（分批用）
  python scripts/fix_scene_package_required.py --json          # 机器可读输出

退出码：0 = 成功（无论是否有待修项）；1 = 运行错误。
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

PLACEHOLDER_RE = re.compile(r"\$\{([A-Za-z_][A-Za-z0-9_.]*)\}")


def collect_reference_context(data: dict, key: str) -> list[str]:
    """收集 manifest 中引用指定空间资产 key 的位置（规则/管线参数）。

    注意：本函数仅用于 dry-run 展示引用上下文，覆盖 rules / pipeline.stages /
    pipeline_dag.nodes 三处常规位置；实际修正判定以整份 manifest 文本的
    ${KEY} 提取为准（与扫描器口径一致），两处口径不一致时不影响修正结果。
    """
    ctx: list[str] = []
    for r in data.get("rules") or []:
        if f"${{{key}}}" in json.dumps(r, ensure_ascii=False):
            ctx.append(f"rule[{r.get('id', '?')}] enabled={r.get('enabled')}")
    for st in (data.get("pipeline") or {}).get("stages") or []:
        if f"${{{key}}}" in json.dumps(st.get("params") or {}, ensure_ascii=False):
            ctx.append(f"stage[{st.get('name') or st.get('id')}].params")
    for n in (data.get("pipeline_dag") or {}).get("nodes") or []:
        if f"${{{key}}}" in json.dumps(n.get("params") or {}, ensure_ascii=False):
            ctx.append(f"dag[{n.get('id')}].params")
    return ctx


def fix_manifest(pkg_name: str, manifest_path: Path) -> list[dict]:
    """分析/修正单个 manifest，返回修正项明细。"""
    fixes: list[dict] = []
    text = manifest_path.read_text(encoding="utf-8")
    data = json.loads(text)

    refs = {k for k in PLACEHOLDER_RE.findall(text) if "." not in k}
    for sa in data.get("required_spatial_assets") or []:
        key = sa.get("key", "")
        if key in refs and sa.get("required") is False:
            fixes.append({
                "package": pkg_name,
                "key": key,
                "reference_context": collect_reference_context(data, key),
            })
    return fixes


def apply_fix(manifest_path: Path, keys: set[str]) -> None:
    """写入 required:true（保留原行尾格式）。"""
    raw = manifest_path.read_bytes()
    crlf = b"\r\n" in raw
    text = raw.decode("utf-8")
    if crlf:
        text = text.replace("\r\n", "\n")
    data = json.loads(text)
    changed = 0
    for sa in data.get("required_spatial_assets") or []:
        if sa.get("key") in keys and sa.get("required") is False:
            sa["required"] = True
            changed += 1
    out = json.dumps(data, ensure_ascii=False, indent=2)
    if crlf:
        out = out.replace("\n", "\r\n")
    manifest_path.write_text(out + ("\r\n" if crlf else "\n"), encoding="utf-8", newline="")
    assert changed == len(keys), f"{manifest_path.name}: 期望修正 {len(keys)} 项，实际 {changed} 项"


def main() -> int:
    parser = argparse.ArgumentParser(description="场景包 C1（被引用但 required:false）批量修正")
    parser.add_argument("--dir", default="scene_packages", help="场景包根目录（默认 ./scene_packages）")
    parser.add_argument("--apply", action="store_true", help="实际写入（默认 dry-run）")
    parser.add_argument("--pkg", default="", help="仅处理指定包（逗号分隔，分批用）")
    parser.add_argument("--json", action="store_true", help="JSON 输出")
    args = parser.parse_args()

    root = Path(args.dir)
    if not root.is_dir():
        print(f"[error] 目录不存在: {root}", file=sys.stderr)
        return 1

    pkg_filter = {p.strip() for p in args.pkg.split(",") if p.strip()} if args.pkg else None

    all_fixes: list[dict] = []
    for pkg_dir in sorted(root.iterdir()):
        if not pkg_dir.is_dir():
            continue
        if pkg_filter and pkg_dir.name not in pkg_filter:
            continue
        mp = pkg_dir / "manifest.json"
        if not mp.is_file():
            continue
        fixes = fix_manifest(pkg_dir.name, mp)
        if not fixes:
            continue
        if args.apply:
            apply_fix(mp, {f["key"] for f in fixes})
            status = "FIXED"
        else:
            status = "PENDING"
        for f in fixes:
            f["status"] = status
        all_fixes.extend(fixes)

    if args.json:
        print(json.dumps({"dry_run": not args.apply, "fixes": all_fixes}, ensure_ascii=False, indent=2))
    else:
        for f in all_fixes:
            ctx = "; ".join(f["reference_context"])
            print(f"[{f['status']}] {f['package']}: {f['key']}  (引用: {ctx})")
        print(f"\n=== 共 {len(all_fixes)} 项{'待修正（dry-run）' if not args.apply else '已修正'} ===")

    return 0


if __name__ == "__main__":
    sys.exit(main())

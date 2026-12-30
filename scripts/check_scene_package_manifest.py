#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
check_scene_package_manifest.py — 场景包 Manifest 打包规范合规扫描

依据《doc/场景包manifest打包规范.md》对 scene_packages/ 下全部 manifest.json 执行静态检查，
覆盖 4 类规则（与后端 ManifestValidator / 前端 spatial-asset-utils 语义对齐）：

  C1 引用-required 联动：被 ${KEY} 占位符引用的空间资产契约必须 required: true
      （占位符出现在 pipeline.stages[].params / pipeline_dag.nodes[].params /
       rules[].trigger.roi_refs / 动作参数等任意位置——后端 ResolveManifestPlaceholders
       对整份 manifest 递归替换，未绘制时占位符静默保留为字面量导致功能失效）
  C2 未声明 min_points：空间资产契约必须显式声明 min_points（后端缺省 line=2/其余=3，建议显式）
  C3 type 非法：type 必须是 polygon / line / shield
  C4 引用未定义：${KEY} 引用了 required_channels / required_spatial_assets / required_models
      契约之外的主包 key（含 "." 的依赖命名空间引用跳过本地检查）

用法：
  python scripts/check_scene_package_manifest.py [--dir PATH] [--strict] [--json]

  --dir    场景包根目录（默认 ./scene_packages）
  --strict 附加检查：required:false 且完全未被引用的空间资产也告警（死契约）
  --json   输出 JSON 报告（machine-readable）

退出码：0 = 全部合规；1 = 存在违规；2 = 运行错误。
"""

from __future__ import annotations

import argparse
import json
import re
import sys
from pathlib import Path

VALID_TYPES = {"polygon", "line", "shield"}
PLACEHOLDER_RE = re.compile(r"\$\{([A-Za-z_][A-Za-z0-9_.]*)\}")


def iter_manifests(root: Path):
    """遍历 scene_packages 根目录下的 manifest.json（仅一层子目录）。"""
    for pkg_dir in sorted(root.iterdir()):
        if not pkg_dir.is_dir():
            continue
        manifest_path = pkg_dir / "manifest.json"
        if manifest_path.is_file():
            yield pkg_dir.name, manifest_path


def find_placeholder_refs(text: str) -> set[str]:
    """提取整份 manifest 文本中的 ${KEY} 引用（与后端 extractPlaceholderRefs 语义一致）。"""
    return set(PLACEHOLDER_RE.findall(text))


def check_manifest(pkg_name: str, manifest_path: Path, strict: bool) -> list[dict]:
    """对单个 manifest 执行检查，返回违规条目列表。"""
    issues: list[dict] = []
    try:
        text = manifest_path.read_text(encoding="utf-8")
        data = json.loads(text)
    except json.JSONDecodeError as e:
        return [{"package": pkg_name, "severity": "error", "code": "C0",
                 "message": f"manifest.json 不是合法 JSON: {e}"}]
    spatial_contracts = data.get("required_spatial_assets") or []
    channel_keys = {c.get("key") for c in data.get("required_channels") or []}
    model_keys = {m.get("key") for m in data.get("required_models") or []}

    spatial_by_key = {}
    for i, sa in enumerate(spatial_contracts):
        key = sa.get("key", "")
        if not key:
            issues.append({"package": pkg_name, "severity": "error", "code": "C0",
                           "message": f"required_spatial_assets[{i}] 缺少 key"})
            continue
        spatial_by_key[key] = sa

        # C3: type 非法
        stype = sa.get("type")
        if stype not in VALID_TYPES:
            issues.append({"package": pkg_name, "severity": "error", "code": "C3",
                           "message": f"空间资产 '{key}' type='{stype}' 非法（必须为 polygon/line/shield）"})
        # C2: 未声明 min_points
        if sa.get("min_points") is None:
            issues.append({"package": pkg_name, "severity": "warn", "code": "C2",
                           "message": f"空间资产 '{key}' 未声明 min_points（建议显式声明，缺省 line=2/其余=3）"})
        # strict: 死契约（可选且未被引用）
        if strict and not sa.get("required"):
            refs = find_placeholder_refs(text)
            if key not in refs:
                issues.append({"package": pkg_name, "severity": "info", "code": "C5",
                               "message": f"空间资产 '{key}' required:false 且未被任何占位符引用（死契约，考虑删除或标 required）"})

    # C1: 被引用的空间资产必须 required: true
    refs = find_placeholder_refs(text)
    for key in sorted(refs):
        if "." in key:  # v2 依赖命名空间引用（${alias.KEY}），本地跳过
            continue
        sa = spatial_by_key.get(key)
        if sa is None:
            continue
        if not sa.get("required"):
            issues.append({"package": pkg_name, "severity": "error", "code": "C1",
                           "message": f"空间资产 '{key}' 被占位符引用但 required:false——实例化跳过时占位符静默保留为字面量、功能失效，应改 required:true"})

    # C4: 引用未定义（主包 key 不在任何契约中）
    known_keys = channel_keys | set(spatial_by_key.keys()) | model_keys
    for key in sorted(refs):
        if "." in key:
            continue
        if key not in known_keys:
            issues.append({"package": pkg_name, "severity": "error", "code": "C4",
                           "message": f"占位符 ${{{key}}} 引用了未定义的契约 key"})

    return issues


def main() -> int:
    parser = argparse.ArgumentParser(description="场景包 Manifest 打包规范合规扫描")
    parser.add_argument("--dir", default="scene_packages", help="场景包根目录（默认 ./scene_packages）")
    parser.add_argument("--strict", action="store_true", help="附加死契约检查（可选且未被引用）")
    parser.add_argument("--json", action="store_true", help="输出 JSON 报告")
    args = parser.parse_args()

    root = Path(args.dir)
    if not root.is_dir():
        print(f"[error] 目录不存在: {root}", file=sys.stderr)
        return 2

    all_issues: list[dict] = []
    total = 0
    for pkg_name, manifest_path in iter_manifests(root):
        total += 1
        all_issues.extend(check_manifest(pkg_name, manifest_path, args.strict))

    by_severity = {"error": 0, "warn": 0, "info": 0}
    for i in all_issues:
        by_severity[i["severity"]] = by_severity.get(i["severity"], 0) + 1

    if args.json:
        print(json.dumps({
            "total_packages": total,
            "violations": all_issues,
            "summary": by_severity,
        }, ensure_ascii=False, indent=2))
    else:
        if all_issues:
            for i in all_issues:
                print(f"[{i['severity'].upper():5s}] {i['code']} {i['package']}: {i['message']}")
        print(f"\n=== 共扫描 {total} 个场景包："
              f"error={by_severity['error']} warn={by_severity['warn']} info={by_severity['info']} ===")
        if by_severity["error"]:
            print("发现 error 级违规：请按《doc/场景包manifest打包规范.md》修正后再发版。")
        elif by_severity["warn"]:
            print("存在 warn 级建议项（不阻断）：建议按规范逐项收敛。")

    return 1 if by_severity["error"] else 0


if __name__ == "__main__":
    sys.exit(main())

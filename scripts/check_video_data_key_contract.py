#!/usr/bin/env python3
"""Check video data-key contract parity between raven-go and raven-console.

前后端 video data_key 契约交叉校验（CI 门禁）：

  python3 check_video_data_key_contract.py <go_contract.json> <console_contract.json>

对比两份契约文件（contracts/video-data-key-contract.json）的
pkg_id → data_keys 映射是否逐项一致。一致时打印摘要并退出 0；
存在漂移时打印逐条差异报告并退出 1（CI 据此失败）。

契约维护约定（方案 §7.3 前后端共建 data_key 契约）：
  - raven-go 侧：internal/scenario/video_forward.go 模板表 ↔ raven-go/contracts/
  - raven-console 侧：src/registry/video-templates/index.tsx 声明 ↔ raven-console/contracts/
  - 两侧契约文件必须逐项一致（本脚本强制），任何 pkg_id / data_key 变更
    必须同时更新两侧契约及对应实现。
"""

import json
import sys


def load(path: str) -> dict:
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, json.JSONDecodeError) as exc:
        print(f"ERROR: 无法读取/解析契约文件 {path}: {exc}")
        sys.exit(1)


def to_map(doc: dict) -> dict:
    """entries → {pkg_id: sorted(data_keys)}，排序保证比较稳定。"""
    return {e["pkg_id"]: sorted(e.get("data_keys", [])) for e in doc.get("entries", [])}


def main() -> int:
    if len(sys.argv) != 3:
        print(__doc__)
        return 2
    go_path, console_path = sys.argv[1], sys.argv[2]

    go_map = to_map(load(go_path))
    console_map = to_map(load(console_path))

    problems: list[str] = []
    for pkg in sorted(set(go_map) - set(console_map)):
        problems.append(f"  [-ra] 仅存在于 {go_path}: {pkg}")
    for pkg in sorted(set(console_map) - set(go_map)):
        problems.append(f"  [+cs] 仅存在于 {console_path}: {pkg}")
    for pkg in sorted(set(go_map) & set(console_map)):
        if go_map[pkg] != console_map[pkg]:
            problems.append(
                f"  [!=] {pkg} data_keys 不一致:\n"
                f"        raven-go      : {go_map[pkg]}\n"
                f"        raven-console : {console_map[pkg]}"
            )

    if not problems:
        print(f"OK: video data-key 契约一致（{len(go_map)} 个 pkg_id）")
        return 0

    print(f"FAIL: video data-key 契约漂移（{len(problems)} 处差异）:")
    print("\n".join(problems))
    print(
        "\n修复指引：同步更新两侧 contracts/video-data-key-contract.json，"
        "并保持 raven-go/video_forward.go 模板表与 "
        "raven-console/video-templates/index.tsx 声明一致。"
    )
    return 1


if __name__ == "__main__":
    sys.exit(main())

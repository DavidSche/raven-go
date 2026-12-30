#!/usr/bin/env python3
# ============================================================================
# Q6-T00 度量底座：Go 覆盖率语句数加权聚合报告
#
# 为什么不用 `go tool cover -func` 按包平均：函数平均覆盖率会被小函数稀释，
# 显著虚高（2026-09-17 实测：internal/api 函数平均 84.2% vs 语句加权 34.4%）。
# 本脚本按语句数加权（每条 coverage profile 记录的语句数而非记录条数），
# 与 doc/develop/TDD质量改进方案.md §5.6 阶段 6 基线口径一致。
#
# 用法：
#   go test -count=1 -coverprofile=coverage.out <packages>
#   python scripts/coverage_report.py --profile coverage.out --out doc/develop/coverage-lowlist-go.md
#   # 或直接 make coverage-report（先跑 coverage-go 再聚合）
#
# 输出：
#   1. 总语句覆盖率
#   2. 关键包表（两段/深层路径聚合，对照 §5.6 阈值）
#   3. 全部包表（源文件目录粒度，升序）
#   4. 低覆盖文件清单（≥ --min-stmts 且 < --max-cov，Q6 文件级跟踪口径）
# ============================================================================

import argparse
import collections
import datetime
import re
import sys

# §5.6 关键包聚合口径：前缀匹配（语句归属第一个命中的 marker，未命中不重复计入）
KEY_MARKERS = (
    "integration/cvat",
    "integration/labelstudio",
    "store/seed",
    "inference/models",
    "pipeline/stages",
)

# §5.6 阈值（阶段 5 质量阈值表沿用，不新增）
KEY_THRESHOLDS = {
    "internal/api": 60.0,
    "internal/scenario": 50.0,
    "integration/cvat": 40.0,
    "integration/labelstudio": 40.0,
    "store/seed": 40.0,
    "inference/models": 40.0,
    "internal/app": 45.0,
    "internal/pipeline": 50.0,
    "internal/channel": None,
    "internal/webrtc": None,
    "internal/store": None,
    "internal/simulation": None,
}

PROFILE_RE = re.compile(r"^(.+):(\d+\.\d+),(\d+\.\d+) (\d+) (\d+)$")


def module_rel(path: str) -> str:
    """去掉 module 前缀：以 /internal/、/pkg/ 或 /cmd/ 的最后出现处切分。"""
    for marker in ("/internal/", "/pkg/", "/cmd/"):
        idx = path.rfind(marker)
        if idx != -1:
            return path[idx + 1 :]
    return path


def key_bucket(rel_file: str):
    for marker in KEY_MARKERS:
        if marker in rel_file:
            return marker
    return None


def pkg_of(rel_file: str) -> str:
    """源文件目录粒度（与 make coverage-go 的 awk 汇总口径一致）。"""
    return rel_file.rsplit("/", 1)[0] if "/" in rel_file else rel_file


def top_pkg(rel_file: str) -> str:
    parts = rel_file.split("/")
    return "/".join(parts[:2]) if parts[0] == "internal" else parts[0]


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--profile", default="coverage.out")
    ap.add_argument("--out", default="doc/develop/coverage-lowlist-go.md")
    ap.add_argument("--min-stmts", type=int, default=60, help="文件清单最小语句数")
    ap.add_argument("--max-cov", type=float, default=55.0, help="文件清单最大覆盖率%%")
    args = ap.parse_args()

    pkg_stmt = collections.defaultdict(int)
    pkg_hit = collections.defaultdict(int)
    top_stmt = collections.defaultdict(int)
    top_hit = collections.defaultdict(int)
    key_stmt = collections.defaultdict(int)
    key_hit = collections.defaultdict(int)
    file_stmt = collections.defaultdict(int)
    file_hit = collections.defaultdict(int)
    total_stmt = total_hit = skipped = 0

    with open(args.profile, encoding="utf-8") as fh:
        for line in fh:
            m = PROFILE_RE.match(line.strip())
            if not m:
                continue  # mode 行 / 空行
            loc, _, _, num, cnt = m.groups()
            num, cnt = int(num), int(cnt)
            rel = module_rel(loc.split(":")[0])
            if rel.startswith(("ref/", "vendor/")):
                skipped += num
                continue
            total_stmt += num
            hit = cnt > 0
            total_hit += num if hit else 0
            p = pkg_of(rel)
            pkg_stmt[p] += num
            if hit:
                pkg_hit[p] += num
            t = top_pkg(rel)
            top_stmt[t] += num
            if hit:
                top_hit[t] += num
            k = key_bucket(rel)
            if k:
                key_stmt[k] += num
                if hit:
                    key_hit[k] += num
            file_stmt[rel] += num
            if hit:
                file_hit[rel] += num

    if total_stmt == 0:
        print("coverage profile 为空", file=sys.stderr)
        return 1

    def pct(h, s):
        return h / s * 100

    low_files = sorted(
        (pct(file_hit[f], file_stmt[f]), file_stmt[f], f)
        for f in file_stmt
        if file_stmt[f] >= args.min_stmts and pct(file_hit[f], file_stmt[f]) < args.max_cov
    )

    today = datetime.date.today().isoformat()
    lines = []
    lines.append("# Go 覆盖率低覆盖清单（Q6-T00 度量底座）")
    lines.append("")
    lines.append("> 生成：`make coverage-report`（scripts/coverage_report.py）。")
    lines.append("> 口径：**语句数加权**（函数平均会虚高，不采用），与 doc/develop/TDD质量改进方案.md §5.6 基线一致。")
    lines.append(f"> 文件清单阈值：≥{args.min_stmts} 语句且 <{args.max_cov:.0f}%；ref//vendor/ 语句（{skipped}）排除。")
    lines.append("")
    lines.append(f"- 生成日期：{today}")
    lines.append(f"- 总语句覆盖率：**{pct(total_hit, total_stmt):.1f}%**（{total_hit}/{total_stmt} 语句）")
    lines.append(f"- 低覆盖文件（≥{args.min_stmts} 语句且 <{args.max_cov:.0f}%）：**{len(low_files)} 个**")
    lines.append("")
    lines.append("## 关键包（对照 §5.6 阈值）")
    lines.append("")
    lines.append("| 包 | 覆盖率 | 语句数 | 阈值 | 达标 |")
    lines.append("|----|--------|--------|------|------|")

    def key_row(label, stmts, threshold):
        c = pct(key_hit[label], key_stmt[label])
        if threshold is None:
            return f"| {label} | {c:.1f}% | {key_stmt[label]} | — | （随变更增量） |"
        ok = "✅" if c >= threshold else "❌"
        return f"| {label} | {c:.1f}% | {key_stmt[label]} | ≥{threshold:.0f}% | {ok} |"

    for label in ("internal/api", "internal/scenario", "internal/app"):
        if label in top_stmt:
            c = pct(top_hit[label], top_stmt[label])
            th = KEY_THRESHOLDS[label]
            mark = "✅" if c >= th else "❌"
            lines.append(f"| {label} | {c:.1f}% | {top_stmt[label]} | ≥{th:.0f}% | {mark} |")
    for label in ("integration/cvat", "integration/labelstudio", "store/seed", "inference/models"):
        if label in key_stmt:
            lines.append(key_row(label, key_stmt[label], KEY_THRESHOLDS[label]))
    # 无深层 marker 的关键包用两段聚合
    for label in ("internal/pipeline", "internal/channel", "internal/webrtc", "internal/store", "internal/simulation"):
        if label in top_stmt:
            c = pct(top_hit[label], top_stmt[label])
            th = KEY_THRESHOLDS[label]
            note = "，inference/models 单列" if label == "internal/pipeline" else ""
            if th is None:
                lines.append(f"| {label}（两段聚合{note}） | {c:.1f}% | {top_stmt[label]} | — | （随变更增量） |")
            else:
                mark = "✅" if c >= th else "❌"
                lines.append(f"| {label}（两段聚合{note}） | {c:.1f}% | {top_stmt[label]} | ≥{th:.0f}% | {mark} |")
    lines.append("")

    lines.append("## 包覆盖（目录粒度，升序，仅列 <80%）")
    lines.append("")
    lines.append("| 包 | 覆盖率 | 语句数 |")
    lines.append("|----|--------|--------|")
    for p in sorted(pkg_stmt, key=lambda x: pct(pkg_hit[x], pkg_stmt[x])):
        c = pct(pkg_hit[p], pkg_stmt[p])
        if c < 80:
            lines.append(f"| {p} | {c:.1f}% | {pkg_stmt[p]} |")
    lines.append("")

    lines.append(f"## 低覆盖文件清单（{len(low_files)} 个）")
    lines.append("")
    lines.append("| 文件 | 覆盖率 | 语句数 |")
    lines.append("|------|--------|--------|")
    for c, s, f in low_files:
        lines.append(f"| {f} | {c:.1f}% | {s} |")
    lines.append("")

    with open(args.out, "w", encoding="utf-8", newline="\n") as fh:
        fh.write("\n".join(lines))
    print(f"✅ 报告已生成：{args.out}")
    print(f"   总语句覆盖率 {pct(total_hit, total_stmt):.1f}%；低覆盖文件 {len(low_files)} 个")
    return 0


if __name__ == "__main__":
    sys.exit(main())

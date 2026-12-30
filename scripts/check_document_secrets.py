#!/usr/bin/env python3
"""Reject credential-like literals in repository documentation and configs."""

from __future__ import annotations

import math
import re
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SCAN_ROOTS = (ROOT / "doc", ROOT / "docs", ROOT / "configs", ROOT / "contracts")
SCAN_SUFFIXES = {".md", ".yaml", ".yml", ".json", ".txt"}
SKIP_PATHS = {
    ROOT / "docs" / "docs.go",
    ROOT / "docs" / "swagger.json",
    ROOT / "docs" / "swagger.yaml",
}

JWT_PATTERN = re.compile(r"eyJ[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}")
HEX_PATTERN = re.compile(r"\b[A-Fa-f0-9]{32,}\b")
# Model artifact fingerprints are intentional, reviewable documentation.
SHA256_PREFIX_PATTERN = re.compile(r"(?i)(?<![0-9A-Fa-f])sha256:[0-9A-Fa-f]{64}(?![0-9A-Fa-f])")
# Exact non-secret identifiers found in historical review evidence. Keep this
# list narrow so random credential-like literals remain detected.
KNOWN_SEMANTIC_IDENTIFIERS = frozenset({
    "anomaly-export-v1",
    "min_region_area_mm2",
    "model-v1.0.0",
    "PaDiM-WideResNet50_2",
    "P90Score",
    "P95Score",
    "region-policy-v1",
    "RuleEngineStageV2",
    "runtime-contract-anomaly-v1",
    "threshold-v20260922-001",
    "wide_resnet50_2",
})
ASSIGNMENT_PATTERN = re.compile(
    r"(?i)(?:password|passwd|pass|secret|token|api[_-]?key)\s*['\":=]+\s*['\"]([^'\"\n]{8,})['\"]"
)
STANDALONE_TOKEN_PATTERN = re.compile(r"[A-Za-z0-9@._-]{8,}")
PLACEHOLDER_PATTERN = re.compile(
    r"(?i)(?:<[^>]+>|\*\*\*|\[REDACTED\]|your[_. -]|example[_. -]|placeholder|redacted|"
    r"password|passwd|pass|secret|token|api[_-]?key)"
)


def entropy(value: str) -> float:
    if not value:
        return 0.0
    counts: dict[str, int] = {}
    for char in value:
        counts[char] = counts.get(char, 0) + 1
    return -sum(
        (count / len(value)) * math.log2(count / len(value))
        for count in counts.values()
    )


def is_placeholder(value: str) -> bool:
    return bool(PLACEHOLDER_PATTERN.search(value))


def scan_file(path: Path) -> list[str]:
    findings: list[str] = []
    try:
        lines = path.read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeError) as exc:
        return [f"    [IO] {path}: {exc}"]

    for number, line in enumerate(lines, start=1):
        if JWT_PATTERN.search(line):
            findings.append(f"    [{path}:{number}] JWT-like token")
        raw_hex_matches = [
            match
            for match in HEX_PATTERN.finditer(line)
            if not SHA256_PREFIX_PATTERN.search(line[max(0, match.start() - 7):match.end() + 1])
        ]
        if raw_hex_matches:
            findings.append(f"    [{path}:{number}] high-entropy hexadecimal credential")

        assignment = ASSIGNMENT_PATTERN.search(line)
        if assignment and not is_placeholder(assignment.group(1)):
            findings.append(f"    [{path}:{number}] credential assignment")

        stripped = line.strip()
        if STANDALONE_TOKEN_PATTERN.fullmatch(stripped) and len(stripped) >= 8:
            if stripped in KNOWN_SEMANTIC_IDENTIFIERS:
                continue
            has_mixed_case = any(char.isupper() for char in stripped) and any(
                char.islower() for char in stripped
            )
            has_digit = any(char.isdigit() for char in stripped)
            if (has_mixed_case or len(stripped) >= 12) and has_digit and entropy(stripped) >= 3.0:
                findings.append(f"    [{path}:{number}] credential-like standalone token")
    return findings


def scan_repository() -> list[str]:
    findings: list[str] = []
    for root in SCAN_ROOTS:
        if not root.exists():
            continue
        for path in sorted(root.rglob("*")):
            if not path.is_file() or path.suffix.lower() not in SCAN_SUFFIXES or path in SKIP_PATHS:
                continue
            findings.extend(scan_file(path))
    return findings


def main() -> int:
    findings = scan_repository()
    if not findings:
        print("OK: no credential-like document literals")
        return 0

    print(f"FAIL: {len(findings)} credential-like document literal(s):")
    print("\n".join(findings))
    print("修复指引：使用 <token>、<password> 或本机环境变量，不要提交真实凭证。")
    return 1


if __name__ == "__main__":
    sys.exit(main())

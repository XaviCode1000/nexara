#!/usr/bin/env python3
"""File-size and suppression gate. Standard library only.

Usage: check_limits.py [ROOT]
ROOT defaults to the repository root (two levels above this file).
Applied migrations are immutable, so contracts/sql/migrations is exempt from
the size limit only; suppression comments are still checked.
"""
import os
import re
import sys
from pathlib import Path

MAX_LINES = 500
SUFFIXES = {".go", ".py", ".js", ".mjs", ".ts", ".tsx", ".sql"}
SKIP_DIRS = {"node_modules", "__pycache__", "evidencias"}
SIZE_EXEMPT = ("contracts", "sql", "migrations")
SUPPRESSION = re.compile(
    r"//\s*nolint|//\s*lint:ignore|#\s*noqa|#\s*ruff:|#\s*type:\s*ignore"
    r"|eslint-disable|biome-ignore|@ts-ignore|@ts-expect-error"
)
SELF = Path(__file__).resolve()


def candidates(root):
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [
            d for d in dirnames
            if not d.startswith(".") and d not in SKIP_DIRS
        ]
        for filename in filenames:
            path = Path(dirpath, filename)
            if path.suffix in SUFFIXES and path != SELF:
                yield path


def main():
    root = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else SELF.parents[2]
    if not root.is_dir():
        print(f"FAIL quality limits: root is not a directory: {root}")
        return 2

    findings = []
    for path in sorted(candidates(root), key=str):
        rel = path.relative_to(root)
        lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
        if len(lines) > MAX_LINES and rel.parts[:3] != SIZE_EXEMPT:
            findings.append(
                f"{rel.as_posix()}: {len(lines)} lines (limit {MAX_LINES}). "
                "Split by responsibility; do not create utils, helpers or part2 files."
            )
        for number, line in enumerate(lines, 1):
            if SUPPRESSION.search(line):
                findings.append(
                    f"{rel.as_posix()}:{number}: suppression comment: {line.strip()[:80]}\n"
                    "  Remove it and fix the finding; if the rule is wrong, ask the owner."
                )

    if findings:
        print("\n".join(findings))
        print(f"\nFAIL quality limits: {len(findings)} problem(s). Fix the code, not the limits.")
        return 1
    print("quality limits: OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())

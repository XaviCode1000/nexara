#!/usr/bin/env python3
"""PR size budget by review category (DL-44). Standard library only.

Usage: pr_size.py [--base REF] [--head REF] [--exception] [--json] [--quiet]

--base      merge base to compare against (default: origin/main)
--head      revision to measure (default: HEAD); the acceptance vectors use it
--exception treat blocks as warnings (the size:exception label, locally)
--json      machine-readable output (not with --quiet)
--quiet     only the verdict line (not with --json)

SIZE_EXCEPTION=1 in the environment is the same as --exception.

Exit codes: 0 ok or warn, 1 block, 2 environment error.

Why not raw lines: a change is measured by what a reviewer has to read, so the
diff is split into five categories with their own budget. `raw` is the review
load — code + tests + data — and never counts docs or noise, which are reported
only. A whole-file deletion counts as one line and a rename is classified by
its new path, both as in Google's small-CL guide. The budget is on
additions+deletions between the merge base and the head, never on the GitHub
API, which paginates and undercounts.
"""
import json
import os
import re
import subprocess
import sys

# Budgets per category: (warn, block). None means reported only, never capped.
# Also written in AGENTS.md, CONTRIBUTING.md, docs/DECISIONS.md (DL-44) and
# odd/tasks/pr-size-budget.md; update those together when changing a number.
BUDGETS = {
    "code": (300, 400),
    "tests": (500, 900),
    "data": (150, 300),
    "docs": (None, None),
    "noise": (None, None),
    "raw": (600, 1500),
}

LOCKFILES = {
    "mise.lock", "pnpm-lock.yaml", "go.sum", "package-lock.json",
    "Cargo.lock", "uv.lock", "composer.lock",
}
NOISE_DIRS = ("evidencias/",)
# Slash-prefixed so both root-level and nested testdata/ paths match.
TESTDATA = "/testdata/"
# Same 50% similarity threshold GitHub uses for rename detection.
RENAME_SIMILARITY = "-M50%"
CODE_SUFFIXES = (".go", ".py", ".sh", ".mjs", ".js", ".ts", ".tsx")
DATA_SUFFIXES = (".sql", ".json", ".yml", ".yaml", ".toml")
TEST_SUFFIXES = ("_test.go", "_test.py", "_test.mjs", "_test.js")

HINTS = {
    "code": "This is the part a reviewer reads closely; split by behaviour, not by file.",
    "tests": "Tests travel with the code they prove; if the behaviour is one, this is expected.",
    "data": "Configuration and data are read closely; split the change into smaller units.",
    "data_sql": "Split the migration at write time into consecutive forward-compatible migrations (DL-43).",
    "data_mixed": "Mixed data: split SQL migrations at write time into forward-compatible migrations (DL-43) and keep other configuration changes separate.",
    "raw": "The review load (code + tests + data) is too large to review in one sitting; split it or say why.",
}
BLOCK_HINT = ("Never separate a test from the code it proves. If the change is one unit, "
              "add the size:exception label and one line in the PR body saying why.")
DATA_BLOCK_HINT = ("If the change is one unit, add the size:exception label "
                   "and one line in the PR body saying why.")


class Environment(Exception):
    """Something the script cannot measure: no git, no base, not a repository."""


def run_git(*args):
    try:
        return subprocess.run(
            ("git", "-c", "core.quotePath=false") + args,
            capture_output=True, text=True, check=False,
        )
    except FileNotFoundError:
        raise Environment("git is not installed")


def git(*args):
    done = run_git(*args)
    if done.returncode != 0:
        raise Environment((done.stderr or done.stdout).strip() or "git failed")
    return done.stdout


def resolve(ref):
    """Resolve a ref to a commit, or None when the ref does not exist.

    A git failure with its own diagnostic is an environment error: returning
    None there would hide the real cause behind "run git fetch".
    """
    done = run_git("rev-parse", "--verify", "--quiet", ref + "^{commit}")
    if done.returncode != 0:
        detail = (done.stderr or done.stdout).strip()
        if detail:
            raise Environment(detail)
        return None
    return done.stdout.strip()


def new_path(raw):
    """Collapse git's rename notation to the new path.

    `dir/{old => new}/file` and `old => new` both name one file, and git can
    repeat the brace group when both a directory and a file change; the new
    name decides the category, so every group is replaced.
    """
    while True:
        match = re.search(r"\{(.*?) => (.*?)\}", raw)
        if not match:
            break
        raw = raw[:match.start()] + match.group(2) + raw[match.end():]
    if " => " in raw:
        return raw.split(" => ", 1)[1]
    return raw


def category(path):
    """First match wins. Only the noise directories and the testdata segment
    inspect the path; every other rule uses the basename (see DL-44).
    """
    base = path.rsplit("/", 1)[-1]
    if path.startswith(NOISE_DIRS):
        return "noise"
    if base in LOCKFILES or base.endswith(".lock"):
        return "noise"
    if TESTDATA in "/" + path or base.endswith(TEST_SUFFIXES) or base.startswith("test_"):
        return "tests"
    if base.endswith(".md"):
        return "docs"
    if base.endswith(DATA_SUFFIXES):
        return "data"
    if base.endswith(CODE_SUFFIXES):
        return "code"
    return "noise"


def measure(base, head):
    rng = f"{base}...{head}"
    removed = set()
    for line in git("diff", "--name-status", RENAME_SIMILARITY, rng).splitlines():
        fields = line.split("\t")
        if fields and fields[0] == "D" and len(fields) > 1:
            removed.add(fields[1])
    counts = {name: 0 for name in BUDGETS}
    files = sql_lines = 0
    for line in git("diff", "--numstat", RENAME_SIMILARITY, rng).splitlines():
        fields = line.split("\t")
        if len(fields) < 3:
            continue
        added, deleted, raw = fields[0], fields[1], "\t".join(fields[2:])
        path = new_path(raw)
        if added == "-" or deleted == "-":
            files += 1  # binary: counts as a file with zero lines in noise
            continue
        lines = 1 if path in removed else int(added) + int(deleted)
        name = category(path)
        counts[name] += lines
        if name in ("code", "tests", "data"):
            # raw is the review load: docs and noise are reported, never capped.
            counts["raw"] += lines
        if name == "data" and path.endswith(".sql"):
            sql_lines += lines
        files += 1
    return counts, files, sql_lines


def verdict(counts, exception):
    findings = []
    blocked = False
    for name in ("code", "tests", "data", "raw"):
        warn, block = BUDGETS[name]
        value = counts[name]
        if block is not None and value > block:
            findings.append((name, value, "block"))
            blocked = True
        elif warn is not None and value > warn:
            findings.append((name, value, "warn"))
    return findings, blocked and not exception


def data_hint_for(counts, sql_lines):
    if sql_lines == 0:
        return HINTS["data"]
    if sql_lines == counts["data"]:
        return HINTS["data_sql"]
    return HINTS["data_mixed"]


def render(counts, files, base, head, findings, data_hint, *, failed, exception):
    lines = []
    lines.append(f"pr size: range {base}...{head[:12]} ({files} files)")
    for name in ("code", "tests", "data", "docs", "noise", "raw"):
        warn, block = BUDGETS[name]
        limits = "reported only" if warn is None else f"warn {warn}, block {block}"
        lines.append(f"  {name:<6}{counts[name]:>6}   ({limits})")
    for name, value, level in findings:
        warn, block = BUDGETS[name]
        limit = block if level == "block" else warn
        label = "FAIL" if level == "block" and failed else "WARN"
        if name == "raw":
            body = HINTS["raw"]
        elif name == "data":
            body = data_hint
            if level == "block":
                body += " " + DATA_BLOCK_HINT
        elif level == "block":
            body = HINTS[name] + " " + BLOCK_HINT
        else:
            body = HINTS[name]
        lines.append(f"{label} pr size: {name} {value} over the {limit} "
                     f"{'block' if level == 'block' else 'warning'} line. {body}")
    if failed:
        lines.append("pr size: FAILED")
    elif findings:
        note = " (size:exception applied)" if exception else ""
        lines.append(f"pr size: OK with warnings{note}")
    else:
        lines.append("pr size: OK")
    return "\n".join(lines)


def main(argv):
    base_ref, head_ref = "origin/main", "HEAD"
    exception = os.environ.get("SIZE_EXCEPTION") == "1"
    as_json = quiet = False
    args = list(argv)
    while args:
        arg = args.pop(0)
        if arg in ("-h", "--help"):
            print(__doc__.strip())
            return 0
        if arg == "--exception":
            exception = True
        elif arg == "--json":
            as_json = True
        elif arg == "--quiet":
            quiet = True
        elif arg in ("--base", "--head"):
            if not args:
                print(f"FAIL pr size: {arg} needs a value", file=sys.stderr)
                return 2
            value = args.pop(0)
            if arg == "--base":
                base_ref = value
            else:
                head_ref = value
        else:
            print(f"FAIL pr size: unknown argument {arg}", file=sys.stderr)
            return 2

    if as_json and quiet:
        print("FAIL pr size: --json and --quiet cannot be combined", file=sys.stderr)
        return 2

    try:
        head = resolve(head_ref)
        if head is None:
            raise Environment(f"cannot resolve {head_ref}")
        base = resolve(base_ref)
        if base is None:
            raise Environment(f"no merge base with {base_ref}. Run git fetch origin main.")
        merge_base = git("merge-base", base, head).strip()
        counts, files, sql_lines = measure(merge_base, head)
    except Environment as error:
        print(f"FAIL pr size: {error}", file=sys.stderr)
        return 2

    findings, failed = verdict(counts, exception)
    if files == 0:
        # An empty range is never a clean bill of health: with work still in the
        # working tree it is a false OK, and the gate would measure nothing.
        try:
            dirty = git("status", "--porcelain").strip()
        except Environment as error:
            print(f"FAIL pr size: {error}", file=sys.stderr)
            return 2
        if dirty:
            print(f"FAIL pr size: nothing committed against {base_ref} yet. Commit your work "
                  f"first: uncommitted changes are not measured.", file=sys.stderr)
            return 2
        print(f"pr size: nothing to measure against {base_ref}", file=sys.stderr)
        return 0
    if as_json:
        print(json.dumps({
            "base": base_ref, "head": head, "files": files,
            "counts": counts,
            "findings": [{"category": n, "value": v, "level": l} for n, v, l in findings],
            "exception": exception, "failed": failed,
        }, indent=2, sort_keys=True))
    elif not quiet:
        print(render(counts, files, base_ref, head, findings,
                     data_hint_for(counts, sql_lines), failed=failed, exception=exception))
    elif failed:
        print("pr size: FAILED")
    elif findings:
        # A quiet "OK" that hides why it warned is a false comfort. The count is
        # the signal that the full output has something to read.
        print(f"pr size: OK with warnings ({len(findings)})")
    else:
        print("pr size: OK")
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

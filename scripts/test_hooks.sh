#!/bin/sh
# Tests scripts/start.sh and .githooks/pre-commit in an isolated temporary repo.
set -eu
A=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
T=$(mktemp -d /var/tmp/gps-hooks.XXXX)
trap 'rm -rf "$T"' EXIT

git init -q --bare -b main "$T/remote.git"
git clone -q "$T/remote.git" "$T/work"
cd "$T/work"
git config user.name test
git config user.email test@example.invalid
printf 'a\n' > file
git add file
git commit -q -m initial
git push -q -u origin main

mkdir -p .githooks
cp "$A/.githooks/pre-commit" .githooks/pre-commit
chmod +x .githooks/pre-commit
git add .githooks/pre-commit
git commit -q -m 'add hook'
git push -q origin main
git config core.hooksPath .githooks
git config fetch.prune true

expect_blocked() {
  if git commit -q --allow-empty -m 'should be blocked' 2>"$T/err"; then
    echo "FAIL $1: commit was allowed" >&2
    exit 1
  fi
  grep -q 'Do not commit' "$T/err" || { echo "FAIL $1: unexpected message" >&2; cat "$T/err" >&2; exit 1; }
  echo "OK   $1"
}

expect_allowed() {
  if ! git commit -q --allow-empty -m allowed 2>"$T/err"; then
    echo "FAIL $1: commit was blocked" >&2
    cat "$T/err" >&2
    exit 1
  fi
  echo "OK   $1"
}

# 1. main is blocked.
expect_blocked 'commit on main'

# 2. A feature branch with an upstream is allowed.
git switch -q -c feat/ok origin/main
git push -q -u origin feat/ok
expect_allowed 'feature branch with upstream'

# 3. A branch whose remote was deleted is blocked after fetch --prune.
git switch -q -c feat/gone origin/main
git push -q -u origin feat/gone
git push -q origin --delete feat/gone
git fetch --prune origin
track=$(git for-each-ref --format='%(upstream:track)' refs/heads/feat/gone)
[ "$track" = '[gone]' ] || { echo "FAIL setup: upstream:track = $track" >&2; exit 1; }
expect_blocked 'branch with deleted remote ([gone])'

# 4. start.sh creates a worktree and branch from origin/main, leaves the current checkout untouched.
before=$(git symbolic-ref --short HEAD)
sh "$A/scripts/start.sh" feat/fresh >"$T/out" 2>"$T/err"
wt="$T/nexara-wt/feat/fresh"
[ -d "$wt" ] || { echo 'FAIL start.sh: worktree not created' >&2; cat "$T/err" >&2; exit 1; }
[ "$(git -C "$wt" rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || { echo 'FAIL start.sh: worktree not based on origin/main' >&2; exit 1; }
[ "$(git -C "$wt" symbolic-ref --short HEAD)" = feat/fresh ] || { echo 'FAIL start.sh: wrong worktree branch' >&2; exit 1; }
[ "$(git symbolic-ref --short HEAD)" = "$before" ] || { echo 'FAIL start.sh: moved the current checkout' >&2; exit 1; }
echo 'OK   start.sh creates a worktree from origin/main'

# 5. start.sh refuses an existing worktree or branch without touching anything.
if sh "$A/scripts/start.sh" feat/fresh >"$T/err" 2>&1; then
  echo 'FAIL start.sh reused an existing worktree' >&2
  exit 1
fi
grep -q 'already exists' "$T/err" || { echo 'FAIL start.sh: unexpected error' >&2; cat "$T/err" >&2; exit 1; }
echo 'OK   start.sh refuses an existing worktree'

git switch -q -c feat/branch-only origin/main
if sh "$A/scripts/start.sh" feat/branch-only >"$T/err" 2>&1; then
  echo 'FAIL start.sh reused an existing branch' >&2
  exit 1
fi
grep -q 'already exists' "$T/err" || { echo 'FAIL start.sh: unexpected error' >&2; cat "$T/err" >&2; exit 1; }
echo 'OK   start.sh refuses an existing branch'
git switch -q "$before"
git branch -q -d feat/branch-only

# 6. start.sh rejects an invalid branch name.
if sh "$A/scripts/start.sh" 'bad..name' >"$T/err" 2>&1; then
  echo 'FAIL start.sh accepted an invalid branch name' >&2
  exit 1
fi
grep -q 'Invalid branch name' "$T/err" || { echo 'FAIL start.sh: unexpected error' >&2; cat "$T/err" >&2; exit 1; }
echo 'OK   start.sh rejects an invalid branch name'

# 7. The pre-commit hook works inside a linked worktree: allowed on a task branch.
if ! (cd "$wt" && git commit -q --allow-empty -m allowed 2>"$T/err"); then
  echo 'FAIL commit in linked worktree was blocked' >&2
  cat "$T/err" >&2
  exit 1
fi
echo 'OK   commit in linked worktree is allowed'

mkdir -p "$T/bad" "$T/good"
{ printf 'package x\n'; seq 500 | sed 's|^|// |'; } > "$T/bad/big.go"
printf 'package x\n\nvar _ = 1 //nolint:unused\n' > "$T/bad/suppressed.go"
printf 'package x\n\nconst ok = 1\n' > "$T/good/ok.go"

if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/good" 2>&1); then
  echo "ok quality limits: clean fixture passes"
else
  echo "FAIL quality limits: clean fixture failed:"; printf '%s\n' "$out"
fi

if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/bad" 2>&1); then
  echo "FAIL quality limits: bad fixtures were not blocked"
else
  if printf '%s\n' "$out" | grep -Fq 'big.go: 501 lines' \
     && printf '%s\n' "$out" | grep -Fq 'suppressed.go:3: suppression comment' \
     && printf '%s\n' "$out" | grep -Fq '2 problem(s)'; then
    echo "ok quality limits: 2 fixtures blocked"
  else
    echo "FAIL quality limits: unexpected output:"; printf '%s\n' "$out"
  fi
fi

echo 'hook checks passed'

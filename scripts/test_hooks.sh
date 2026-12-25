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

# 4. start.sh refuses a dirty tree and otherwise branches from origin/main.
printf 'dirty\n' > file
if sh "$A/scripts/start.sh" feat/dirty >"$T/err" 2>&1; then
  echo 'FAIL start.sh allowed uncommitted changes' >&2
  exit 1
fi
grep -q 'Uncommitted changes' "$T/err" || { echo 'FAIL start.sh: unexpected error' >&2; cat "$T/err" >&2; exit 1; }
echo 'OK   start.sh refuses uncommitted changes'

git restore file
sh "$A/scripts/start.sh" feat/fresh
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || { echo 'FAIL start.sh: not based on origin/main' >&2; exit 1; }
[ "$(git symbolic-ref --short HEAD)" = feat/fresh ] || { echo 'FAIL start.sh: wrong branch' >&2; exit 1; }
echo 'OK   start.sh branches from origin/main'

echo 'hook checks passed'

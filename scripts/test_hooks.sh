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

lim_rc=0

mkdir -p "$T/bad" "$T/good"
{ printf 'package x\n'; seq 500 | sed 's|^|// |'; } > "$T/bad/big.go"
printf 'package x\n\nvar _ = 1 //nolint:unused\n' > "$T/bad/suppressed.go"
printf 'package x\n\nconst ok = 1\n' > "$T/good/ok.go"
seq 500 | sed 's|^|// |' > "$T/good/five_hundred.go"

if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/good" 2>&1); then
  echo "ok quality limits: clean fixtures pass"
else
  echo "FAIL quality limits: clean fixtures failed:"; printf '%s\n' "$out"; lim_rc=1
fi

if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/bad" 2>&1); then
  echo "FAIL quality limits: bad fixtures were not blocked"; lim_rc=1
else
  if printf '%s\n' "$out" | grep -Fq 'big.go: 501 lines' \
     && printf '%s\n' "$out" | grep -Fq 'suppressed.go:3: suppression comment' \
     && printf '%s\n' "$out" | grep -Fq '2 problem(s)'; then
    echo "ok quality limits: 2 fixtures blocked"
  else
    echo "FAIL quality limits: unexpected output:"; printf '%s\n' "$out"; lim_rc=1
  fi
fi

# Applied migrations: size exempt, suppression still detected.
mkdir -p "$T/mig/contracts/sql/migrations"
seq 600 | sed 's|^|-- |' > "$T/mig/contracts/sql/migrations/0009_big.sql"
if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/mig" 2>&1); then
  echo "ok quality limits: migration size exempt"
else
  echo "FAIL quality limits: migration exemption broken:"; printf '%s\n' "$out"; lim_rc=1
fi

printf 'select 1; -- eslint-disable\n' > "$T/mig/contracts/sql/migrations/0010_dirty.sql"
if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/mig" 2>&1); then
  echo "FAIL quality limits: suppression in migration not detected"; lim_rc=1
elif printf '%s\n' "$out" | grep -Fq '0010_dirty.sql:1: suppression comment'; then
  echo "ok quality limits: suppression in migration detected"
else
  echo "FAIL quality limits: unexpected output:"; printf '%s\n' "$out"; lim_rc=1
fi

for d in node_modules .hidden evidencias __pycache__; do
  mkdir -p "$T/skip/$d"
  { printf 'package x\n'; seq 600 | sed 's|^|// |'; echo '//nolint:unused'; } > "$T/skip/$d/big.go"
done
if out=$(python3 "$A/contracts/quality/check_limits.py" "$T/skip" 2>&1); then
  echo "ok quality limits: skipped directories ignored"
else
  echo "FAIL quality limits: skipped dirs were scanned:"; printf '%s\n' "$out"; lim_rc=1
fi

code=0
python3 "$A/contracts/quality/check_limits.py" "$T/missing" >/dev/null 2>&1 || code=$?
if [ "$code" -eq 2 ]; then
  echo "ok quality limits: missing root exits 2"
else
  echo "FAIL quality limits: missing root exit $code, expected 2"; lim_rc=1
fi

[ "$lim_rc" -eq 0 ] || exit 1

# 8. PR size budget (DL-44): clean, warning, block, exception flag and env, deleted file,
# renamed .sql across directories, docs/noise, tests, data hints, raw, boundary, root
# testdata, flag conflict, --json values, CLI errors, missing base, git error and binary-only.
size_rc=0
S="$T/size"
git init -q -b main "$S"
cd "$S"
git config user.name test
git config user.email test@example.invalid
printf 'package x\n' > base.go
seq 300 | sed 's|^|// |' > doomed.go
mkdir -p contracts/sql
seq 60 | sed 's|^|-- |' > contracts/sql/schema.sql
git add . && git commit -q -m base

size_run() {
  got=0
  out=$(python3 "$A/contracts/quality/pr_size.py" --base main --head "$BR" "$@" 2>&1) || got=$?
}

size_ok() { # name, expected exit, grep -E pattern, expected line
  if [ "$got" -eq "$2" ] && printf '%s\n' "$out" | grep -Eq "$3" \
     && printf '%s\n' "$out" | grep -Fq "$4"; then
    echo "ok pr size: $1"
  else
    echo "FAIL pr size: $1 (exit $got)"; printf '%s\n' "$out"; size_rc=1
  fi
}

BR=feat/clean
git switch -q -c "$BR" main
seq 10 | sed 's|^|// |' > small.go
seq 20 | sed 's|^|// |' > small_test.go
git add . && git commit -q -m clean
size_run
size_ok 'clean change passes' 0 '^  code +10 ' 'pr size: OK'

BR=feat/warn
git switch -q -c "$BR" main
seq 310 | sed 's|^|// |' > big.go
git add . && git commit -q -m warn
size_run
size_ok 'warn does not block' 0 '^WARN pr size: code 310 over the 300 warning line' 'pr size: OK with warnings'
size_run --quiet
size_ok '--quiet still reports the warnings' 0 '^pr size: OK with warnings \(1\)$' 'OK with warnings (1)'

BR=feat/block
git switch -q -c "$BR" main
seq 410 | sed 's|^|// |' > huge.go
git add . && git commit -q -m block
size_run
size_ok 'block stops at 400' 1 '^FAIL pr size: code 410 over the 400 block line' 'pr size: FAILED'
size_run --exception
size_ok 'size:exception downgrades to warning' 0 'size:exception applied' 'pr size: OK with warnings'
got=0
out=$(SIZE_EXCEPTION=1 python3 "$A/contracts/quality/pr_size.py" --base main --head "$BR" 2>&1) || got=$?
if [ "$got" -eq 0 ] && printf '%s\n' "$out" | grep -Fq 'size:exception applied'; then
  echo 'ok pr size: SIZE_EXCEPTION=1 acts as --exception'
else
  echo "FAIL pr size: SIZE_EXCEPTION exit $got"; printf '%s\n' "$out"; size_rc=1
fi

BR=feat/removed
git switch -q -c "$BR" main
git rm -q doomed.go
git commit -q -m removed
size_run
size_ok 'a whole-file deletion counts as one line' 0 '^  raw +1 ' 'pr size: OK'

BR=feat/renamed
git switch -q -c "$BR" main
mkdir -p contracts/db/migrations
git mv contracts/sql/schema.sql contracts/db/migrations/0002_schema.sql
seq 5 | sed 's|^|-- |' >> contracts/db/migrations/0002_schema.sql
git add -A && git commit -q -m renamed
size_run
size_ok 'a renamed .sql across directories is data, not noise' 0 '^  data +5 ' 'pr size: OK'
if printf '%s\n' "$out" | grep -Eq '^  noise +0 '; then
  echo 'ok pr size: renamed .sql stays out of noise'
else
  echo 'FAIL pr size: renamed .sql landed in noise'; printf '%s\n' "$out"; size_rc=1
fi

BR=feat/uncommitted
git switch -q -c "$BR" main
printf '// dirty\n' >> base.go
size_run
if [ "$got" -eq 2 ] && printf '%s\n' "$out" | grep -Fq 'uncommitted changes are not measured'; then
  echo 'ok pr size: uncommitted work is not a clean bill of health'
else
  echo "FAIL pr size: uncommitted work exit $got"; printf '%s\n' "$out"; size_rc=1
fi
git checkout -q -- base.go

BR=feat/docs-noise
git switch -q -c "$BR" main
seq 900 | sed 's|^|# |' > guide.md
seq 2000 | sed 's|^|lock |' > pnpm-lock.yaml
git add . && git commit -q -m docs-noise
size_run
size_ok 'docs and noise never block or inflate raw' 0 '^  raw +0 ' 'pr size: OK'
if printf '%s\n' "$out" | grep -Eq '^  docs +900 ' \
   && printf '%s\n' "$out" | grep -Eq '^  noise +2000 '; then
  echo 'ok pr size: docs and lockfile lines are reported, not capped'
else
  echo 'FAIL pr size: docs or noise count wrong'; printf '%s\n' "$out"; size_rc=1
fi

BR=feat/tests-warn
git switch -q -c "$BR" main
seq 501 | sed 's|^|// |' > many_test.go
git add . && git commit -q -m tests-warn
size_run
size_ok 'tests warn at 500' 0 '^WARN pr size: tests 501 over the 500 warning line' 'pr size: OK with warnings'

BR=feat/data-block
git switch -q -c "$BR" main
mkdir -p contracts/sql/migrations
seq 301 | sed 's|^|-- |' > contracts/sql/migrations/0002_big.sql
git add . && git commit -q -m data-block
size_run
size_ok 'data block at 300 mentions migrations' 1 '^FAIL pr size: data 301 over the 300 block line' 'DL-43'

BR=feat/data-json
git switch -q -c "$BR" main
mkdir -p contracts/ui
seq 151 | sed 's|^|"k|' > contracts/ui/config.json
git add . && git commit -q -m data-json
size_run
size_ok 'non-SQL data warns with the configuration hint' 0 '^WARN pr size: data 151 over the 150 warning line' 'Configuration and data'
if printf '%s\n' "$out" | grep -Fq 'DL-43'; then
  echo 'FAIL pr size: non-SQL data got the migration hint'; printf '%s\n' "$out"; size_rc=1
else
  echo 'ok pr size: non-SQL data does not get the migration hint'
fi

BR=feat/raw-warn
git switch -q -c "$BR" main
seq 250 | sed 's|^|// |' > medium.go
seq 400 | sed 's|^|// |' > medium_test.go
git add . && git commit -q -m raw-warn
size_run
size_ok 'raw warns when code plus tests exceed 600' 0 '^WARN pr size: raw 650 over the 600 warning line' 'pr size: OK with warnings'

BR=feat/boundary
git switch -q -c "$BR" main
seq 400 | sed 's|^|// |' > boundary.go
git add . && git commit -q -m boundary
size_run
size_ok 'exactly 400 code warns but does not block' 0 '^WARN pr size: code 400 over the 300 warning line' 'pr size: OK with warnings'

BR=feat/testdata-root
git switch -q -c "$BR" main
mkdir -p testdata
printf 'x\n' > testdata/sample.json
git add . && git commit -q -m testdata-root
size_run
size_ok 'root testdata counts as tests, not data' 0 '^  tests +1 ' 'pr size: OK'

size_run --json --quiet
if [ "$got" -eq 2 ] && printf '%s\n' "$out" | grep -Fq 'cannot be combined'; then
  echo 'ok pr size: --json and --quiet are mutually exclusive'
else
  echo "FAIL pr size: --json --quiet exit $got"; printf '%s\n' "$out"; size_rc=1
fi

BR=feat/data-mixed
git switch -q -c "$BR" main
mkdir -p contracts/sql/migrations contracts/ui
seq 100 | sed 's|^|-- |' > contracts/sql/migrations/0003_mixed.sql
seq 60 | sed 's|^|"k|' > contracts/ui/mixed.json
git add . && git commit -q -m data-mixed
size_run
size_ok 'mixed SQL and config data gets a mixed hint' 0 '^WARN pr size: data 160 over the 150 warning line' 'Mixed data'
if printf '%s\n' "$out" | grep -Fq 'keep other configuration changes separate'; then
  echo 'ok pr size: mixed data hint names the configuration part'
else
  echo 'FAIL pr size: mixed data hint incomplete'; printf '%s\n' "$out"; size_rc=1
fi

BR=feat/json-shape
git switch -q -c "$BR" main
seq 400 | sed 's|^|// |' > boundary.go
git add . && git commit -q -m json-shape
got=0
out=$(python3 "$A/contracts/quality/pr_size.py" --base main --head "$BR" --json 2>&1) || got=$?
if [ "$got" -eq 0 ] && printf '%s\n' "$out" | python3 -c '
import json, sys
d = json.load(sys.stdin)
assert d["files"] == 1
assert d["counts"]["code"] == 400 and d["counts"]["raw"] == 400
assert d["findings"] == [{"category": "code", "value": 400, "level": "warn"}]
assert d["failed"] is False and d["exception"] is False
' 2>/dev/null; then
  echo 'ok pr size: --json structure and values'
else
  echo "FAIL pr size: --json output exit $got"; printf '%s\n' "$out"; size_rc=1
fi

size_run --bogus
if [ "$got" -eq 2 ] && printf '%s\n' "$out" | grep -Fq 'unknown argument --bogus'; then
  echo 'ok pr size: unknown argument exits 2'
else
  echo "FAIL pr size: unknown argument exit $got"; printf '%s\n' "$out"; size_rc=1
fi

got=0
out=$(python3 "$A/contracts/quality/pr_size.py" --base 2>&1) || got=$?
if [ "$got" -eq 2 ] && printf '%s\n' "$out" | grep -Fq -- '--base needs a value'; then
  echo 'ok pr size: missing option value exits 2'
else
  echo "FAIL pr size: missing option value exit $got"; printf '%s\n' "$out"; size_rc=1
fi

got=0
out=$(python3 "$A/contracts/quality/pr_size.py" --base no-such-ref --head "$BR" 2>&1) || got=$?
if [ "$got" -eq 2 ] && printf '%s\n' "$out" | grep -Fq 'no merge base with no-such-ref'; then
  echo 'ok pr size: missing base ref exits 2'
else
  echo "FAIL pr size: missing base ref exit $got"; printf '%s\n' "$out"; size_rc=1
fi

mkdir -p "$T/outside"
got=0
out=$(cd "$T/outside" && LC_ALL=C python3 "$A/contracts/quality/pr_size.py" --base main --head HEAD 2>&1) || got=$?
if [ "$got" -eq 2 ] && printf '%s\n' "$out" | grep -Fqi 'not a git repository'; then
  echo 'ok pr size: git environment error keeps the real diagnostic'
else
  echo "FAIL pr size: git error exit $got"; printf '%s\n' "$out"; size_rc=1
fi

BR=feat/binary
git switch -q -c "$BR" main
printf '\000\001\002' > blob.bin
git add . && git commit -q -m binary
size_run
size_ok 'a binary-only change is counted and passes' 0 '^  raw +0 ' 'pr size: OK'
if printf '%s\n' "$out" | grep -Fq '(1 files)' && ! printf '%s\n' "$out" | grep -Fq 'nothing to measure'; then
  echo 'ok pr size: binary-only change does not report nothing to measure'
else
  echo 'FAIL pr size: binary-only message wrong'; printf '%s\n' "$out"; size_rc=1
fi

[ "$size_rc" -eq 0 ] || exit 1

echo 'hook checks passed'

#!/bin/bash
# Runs all contract tests, IN SERIES: they share the database and running them together gives false failures.
# Creates a disposable PostgreSQL on port 5544 and deletes it when finished.
#   ./test.sh          what blocks a change (1–2 min)
#   ./test.sh --todo   adds data races and the 78 intentional breakages (2–4 min)
# Needs Go 1.27.5, Node 26, pnpm, uv, golangci-lint, python3 and PostgreSQL 18.7 or 17.12 (or later in those branches) with btree_gist. PG_BIN = initdb and pg_ctl folder.
cd "$(dirname "$0")" || exit 2
PG_BIN=${PG_BIN:-$(pg_config --bindir 2>/dev/null)}
[ -x "$PG_BIN/initdb" ] || { echo "Missing PostgreSQL: set PG_BIN"; exit 2; }
for c in go node pnpm uv golangci-lint python3; do command -v $c >/dev/null || { echo "Missing $c in PATH"; exit 2; }; done
T=$(mktemp -d /var/tmp/gps.XXXX); fail=0
export PG_DSN="host=$T port=5544 user=postgres dbname=test_permissions" PG_CTL="$PG_BIN/pg_ctl -D $T/pg -l $T/pg.log -w"
trap '$PG_CTL stop -m immediate >/dev/null 2>&1; rm -rf "$T"' EXIT
step(){ local n=$1 t=$SECONDS; shift; if "$@" >"$T/s" 2>&1; then echo "OK    $n ($((SECONDS-t)) s)  $(tail -1 "$T/s" | cut -c1-90)"; else fail=1; echo "FAIL $n"; tail -25 "$T/s"; fi; }
migrate_step(){
  local b; b=$(mktemp -d /var/tmp/mig.XXXX) || return 1
  (cd go && go build -o "$b/gps" ./cmd/gps) || { rm -rf "$b"; return 1; }
  "$PG_BIN/psql" -h "$T" -p 5544 -U postgres -d postgres -q -c "create database test_migrations" || { rm -rf "$b"; return 1; }
  GPS_DB_MIGRATE="host=$T port=5544 user=postgres dbname=test_migrations" "$b/gps" migrate || { rm -rf "$b"; return 1; }
  GPS_DB_MIGRATE="host=$T port=5544 user=postgres dbname=test_migrations" "$b/gps" migrate || { rm -rf "$b"; return 1; }
  "$PG_BIN/psql" -h "$T" -p 5544 -U postgres -d postgres -q -c "drop database test_migrations" || return 1
  rm -rf "$b"
}
"$PG_BIN/initdb" -D "$T/pg" -U postgres -E UTF8 --locale=C.UTF-8 -A trust >"$T/initdb.log" 2>&1 || { echo "FAIL initdb:"; cat "$T/initdb.log"; exit 2; }
printf "port=5544\nunix_socket_directories='$T'\nlisten_addresses=''\nshared_buffers=256MB\n" >> "$T/pg/postgresql.conf"
$PG_CTL start >/dev/null || { cat "$T/pg.log"; exit 2; }

step "JSON contract"              uv run -q json/validate_contract.py
step "interface dependencies"     sh -c 'cd ui && pnpm install --frozen-lockfile --ignore-scripts'
step "web dependencies"           sh -c 'cd web && pnpm install --frozen-lockfile --ignore-scripts'
step "web build"                  sh -c 'cd web && pnpm run build'
step "web tests"                  sh -c 'cd web && pnpm test'
step "FR/AR/EN texts"             node ui/verify_texts.mjs
step "package age and hash"       uv run -q supply/verify.py go ui web supply/lock
step "go mod verify"              sh -c 'cd go && go vet ./... && go mod verify'
step "golangci-lint"             sh -c 'cd go && golangci-lint run ./...'
step "quality limits"            python3 quality/check_limits.py
step "devsim converter"            python3 ../tools/devsim/fcd_to_codec8e_test.py
step "migrations: sql/migrations applied twice" migrate_step
step "permissions, session, log and raw" uv run -q sql/test_permissions.py "host=$T port=5544 user=postgres"
step "core and ingestion"         sh -c 'cd go && go test -count=1 -p 1 ./...'
step "branch hygiene hooks"       sh -c 'cd .. && sh scripts/test_hooks.sh'
if [ "$1" = --todo ]; then
  step "data races"               sh -c 'cd go && go test -race -count=1 -p 1 ./...'
  step "78 intentional breakages" sh -c 'bash mutants.sh | tee '"$T"'/m; ! grep -q SURVIVED '"$T"'/m && test $(grep -c "^detected" '"$T"'/m) = 78 && echo "78 of 78 detected"'
fi
exit $fail

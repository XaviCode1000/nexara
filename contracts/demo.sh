#!/bin/bash
# H1-20: brings up a disposable PostgreSQL, the gps processes (ingest, decode,
# rules, tasks, api) and the simulator with 10 GPS devices of 2 companies, and
# checks the four points of docs/PRD.md#done-when without intervention.
# Leaves the time of each stage under evidencias/YYYY-MM-DD/.
# Needs Go, PostgreSQL (PG_BIN or pg_config), python3 and curl.
set -uo pipefail
cd "$(dirname "$0")" || exit 2
ROOT=$(cd .. && pwd)
PG_BIN=${PG_BIN:-$(pg_config --bindir 2>/dev/null)}
[ -x "$PG_BIN/initdb" ] || { echo "Missing PostgreSQL: set PG_BIN"; exit 2; }
for c in go python3 curl; do command -v "$c" >/dev/null || { echo "Missing $c in PATH"; exit 2; }; done

T=$(mktemp -d /var/tmp/nexara-demo.XXXXXX) || exit 2
PNG=("$PG_BIN/psql" -h "$T" -U postgres -d nexara_demo -Atq)
ORIGIN=http://demo.nexara.local
PASSWORD=demo-correct-horse-battery
EVID_DIR="$ROOT/evidencias/$(date -u +%F)"
mkdir -p "$EVID_DIR"
EVID="$EVID_DIR/h1-20-demo-$(date -u +%H%M%S)-$$.log"
: > "$EVID"
RUN_START=$SECONDS
STAGE_START=$RUN_START
PIDS=()
DB_UP=0

cleanup(){
  for pid in "${PIDS[@]}"; do kill "$pid" 2>/dev/null; done
  sleep 0.3
  for pid in "${PIDS[@]}"; do kill -9 "$pid" 2>/dev/null; done
  [ "$DB_UP" = 1 ] && "$PG_BIN/pg_ctl" -D "$T/pg" -m immediate stop >/dev/null 2>&1
  rm -rf "$T"
}
trap cleanup EXIT

record(){ printf '%s\n' "$*" | tee -a "$EVID"; }
stage(){
  local now=$SECONDS
  record "$(printf '%-26s %3ss' "$1" "$((now-STAGE_START))")"
  STAGE_START=$now
}
fail(){ record "FAIL $*"; echo "demo: $*" >&2; for f in "$T"/*.err; do [ -s "$f" ] && { echo "--- $f"; tail -8 "$f"; }; done; exit 1; }
freeport(){ python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()'; }
uptime_rfc(){ python3 -c "import datetime,sys; print((datetime.datetime.now(datetime.timezone.utc)+datetime.timedelta(seconds=int(sys.argv[1]))).strftime('%Y-%m-%dT%H:%M:%SZ'))" "$1"; }
q(){ "${PNG[@]}" -p "$DBPORT" -v ON_ERROR_STOP=1 "$@"; }
qq(){ "${PNG[@]}" -p "$DBPORT" "$@" 2>/dev/null; }
drain(){
  local deadline=$((SECONDS+120)) n
  while [ $SECONDS -lt $deadline ]; do
    n=$(qq -c "select count(*) from security.raw_packet where decoded_at is null" || true)
    [ "$n" = "0" ] && return 0
    sleep 0.3
  done
  fail "decode did not drain ($n packets pending)"
}
wait_count(){ # sql expected timeout_seconds label
  local deadline=$((SECONDS+$3)) n
  while [ $SECONDS -lt $deadline ]; do
    n=$(qq -c "$1" || true)
    [ -n "$n" ] && [ "$n" -ge "$2" ] && return 0
    sleep 0.2
  done
  fail "$4: expected >= $2, got ${n:-none} ($1)"
}
sim(){ # args... ; prints acknowledged count
  local out="$T/sim-$RANDOM.out"
  "$T/simulator" -addr "127.0.0.1:$INGEST_PORT" "$@" >"$out" 2>"$out.err" || { cat "$out.err"; fail "simulator $*"; }
  sed -n 's/^acknowledged=\([0-9][0-9]*\).*/\1/p' "$out"
}
start_ingest(){
  GPS_DB_INGEST="$ING_DSN" GPS_TCP_ADDR="127.0.0.1:$INGEST_PORT" "$T/gps" ingest >"$T/ingest.out" 2>>"$T/ingest.err" &
  INGEST_PID=$!
  PIDS+=("$INGEST_PID")
}

record "H1-20 demo $(date -u +%FT%TZ) commit $(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)"

# ---- build and database ----
(cd "$ROOT/contracts/go" && go build -o "$T/gps" ./cmd/gps && go build -o "$T/simulator" ./cmd/simulator) || fail "go build"
DBPORT=$(freeport); INGEST_PORT=$(freeport); API_PORT=$(freeport)
"$PG_BIN/initdb" -D "$T/pg" -U postgres -E UTF8 --locale=C.UTF-8 -A trust >"$T/initdb.log" 2>&1 || fail "initdb"
printf "port=%s\nunix_socket_directories='%s'\nlisten_addresses=''\nshared_buffers=256MB\n" "$DBPORT" "$T" >> "$T/pg/postgresql.conf"
"$PG_BIN/pg_ctl" -D "$T/pg" -l "$T/pg.log" -w start >/dev/null 2>&1 || fail "start database"
DB_UP=1
"${PNG[@]}" -p "$DBPORT" -d postgres -c "create database nexara_demo" || fail "create database"
ADMIN_DSN="host=$T port=$DBPORT user=postgres dbname=nexara_demo"
ING_DSN="host=$T port=$DBPORT user=app_ingest dbname=nexara_demo"
API_DSN="host=$T port=$DBPORT user=app_api dbname=nexara_demo"
TASKS_DSN="host=$T port=$DBPORT user=app_tasks dbname=nexara_demo"
GPS_DB_MIGRATE="$ADMIN_DSN" "$T/gps" migrate >"$T/migrate.out" 2>"$T/migrate.err" || fail "migrate"

q -c "
insert into security.org(kind, name) values ('platform', 'PlatformDemo');
insert into security.org(kind, name, parent_id) select 'customer', n, id from security.org, (values ('CustomerA'), ('CustomerB')) v(n) where name = 'PlatformDemo';
insert into asset(org_id, name, kind)
  select o.id, case when o.name = 'CustomerA' then 'truck-' || g else 'van-' || g end, 'truck'
  from security.org o, generate_series(1, 5) g where o.name in ('CustomerA', 'CustomerB');
insert into security.device(imei) select '35630704244' || lpad(g::text, 4, '0') from generate_series(1, 10) g;
insert into security.sensor(mac, org_id, label)
  select '7CD9F4' || lpad(g::text, 6, '0'),
    case when g <= 5 then (select id from security.org where name = 'CustomerA') else (select id from security.org where name = 'CustomerB') end,
    'Fridge'
  from generate_series(1, 10) g;
insert into security.slot(device_id, slot, sensor_id, validity)
  select d.id, 1, s.id, tstzrange('2020-01-01', null)
  from security.device d join security.sensor s on s.mac = '7CD9F4' || lpad(right(d.imei, 4), 6, '0');
insert into security.device_installation(device_id, asset_id, validity)
  select d.id, a.id, tstzrange('2020-01-01', null)
  from security.device d
  cross join lateral (select right(d.imei, 4)::int g) x
  join security.org o on o.name = case when x.g <= 5 then 'CustomerA' else 'CustomerB' end
  join asset a on a.org_id = o.id and a.name = case when x.g <= 5 then 'truck-' || x.g else 'van-' || (x.g - 5) end;
insert into security.sensor_installation(sensor_id, asset_id, validity)
  select s.id, a.id, tstzrange('2020-01-01', null)
  from security.sensor s
  cross join lateral (select right(s.mac, 6)::int g) x
  join security.org o on o.name = case when x.g <= 5 then 'CustomerA' else 'CustomerB' end
  join asset a on a.org_id = o.id and a.name = case when x.g <= 5 then 'truck-' || x.g else 'van-' || (x.g - 5) end;
insert into rule(org_id, name, channel, min, max, hysteresis, enter_for, exit_for, max_gap, lost_after, remind, enabled)
  select id, 'cold-chain', 'temperature', 2, 8, 0.5, '10 minutes', '10 minutes', '1 minute', '10 minutes', '0', true
  from security.org where name in ('CustomerA', 'CustomerB');
set role app_owner; select security.ensure_partitions((now() at time zone 'UTC')::date); reset role;
" >/dev/null || fail "seed"
printf '%s\n' "$PASSWORD" | GPS_DB_MIGRATE="$ADMIN_DSN" "$T/gps" user create --email ana@companya.example --org CustomerA --role operator >"$T/user.out" 2>"$T/user.err" || fail "user create Company A"
printf '%s\n' "$PASSWORD" | GPS_DB_MIGRATE="$ADMIN_DSN" "$T/gps" user create --email bob@companyb.example --org CustomerB --role operator >"$T/user.out" 2>"$T/user.err" || fail "user create Company B"

# ---- processes ----
start_ingest
GPS_DB_INGEST="$ING_DSN" "$T/gps" decode >"$T/decode.out" 2>"$T/decode.err" & PIDS+=("$!")
GPS_DB_INGEST="$ING_DSN" "$T/gps" rules >"$T/rules.out" 2>"$T/rules.err" & PIDS+=("$!")
GPS_DB_TASKS="$TASKS_DSN" "$T/gps" tasks >"$T/tasks.out" 2>"$T/tasks.err" & PIDS+=("$!")
GPS_DB_API="$API_DSN" GPS_HTTP_ADDR="127.0.0.1:$API_PORT" GPS_ORIGIN="$ORIGIN" "$T/gps" api >"$T/api.out" 2>"$T/api.err" & PIDS+=("$!")
deadline=$((SECONDS+30))
until grep -q '^tasks day=' "$T/tasks.out" 2>/dev/null; do
  [ $SECONDS -ge $deadline ] && fail "tasks process did not finish its first pass"
  sleep 0.2
done
deadline=$((SECONDS+30))
until curl -s -o /dev/null "http://127.0.0.1:$API_PORT/api/v1/assets"; do
  [ $SECONDS -ge $deadline ] && fail "api did not start"
  sleep 0.2
done
API="http://127.0.0.1:$API_PORT"
stage "build, database, seed"

# ---- criterion 1: zero acknowledged data lost ----
# (a) stop the database while 10 devices are sending
"$T/simulator" -addr "127.0.0.1:$INGEST_PORT" -devices 10 -scenario normal -records 10 -seed 1 -start "$(uptime_rfc -1200)" >"$T/sim1.out" 2>"$T/sim1.err" &
SIM=$!
wait_count "select count(*) from security.raw_packet" 1 30 "first packets before stopping database"
"$PG_BIN/pg_ctl" -D "$T/pg" -m fast stop >/dev/null 2>&1 || fail "stop database"
sleep 2
"$PG_BIN/pg_ctl" -D "$T/pg" -l "$T/pg.log" -w start >/dev/null 2>&1 || fail "restart database"
wait "$SIM" || { cat "$T/sim1.err"; fail "simulator failed while the database was stopped"; }
ACKED1=$(sed -n 's/^acknowledged=\([0-9][0-9]*\).*/\1/p' "$T/sim1.out")
[ "$ACKED1" = "100" ] || fail "database stopped: acknowledged $ACKED1 of 100"
drain
SAVED=$(q -c "select count(*) from security.record")
[ "$SAVED" = "$ACKED1" ] || fail "database stopped: acknowledged $ACKED1, saved $SAVED"

# (b) kill reception while 10 devices are sending
"$T/simulator" -addr "127.0.0.1:$INGEST_PORT" -devices 10 -scenario normal -records 20 -seed 2 -start "$(uptime_rfc -600)" >"$T/sim2.out" 2>"$T/sim2.err" &
SIM=$!
wait_count "select count(*) from security.raw_packet" 101 30 "reception receiving before the kill"
{ kill -9 "$INGEST_PID"; wait "$INGEST_PID"; } 2>/dev/null
sleep 1
start_ingest
wait "$SIM" || { cat "$T/sim2.err"; fail "simulator failed while reception was down"; }
ACKED2=$(sed -n 's/^acknowledged=\([0-9][0-9]*\).*/\1/p' "$T/sim2.out")
[ "$ACKED2" = "200" ] || fail "reception killed: acknowledged $ACKED2 of 200"
drain
SAVED=$(q -c "select count(*) from security.record")
[ "$SAVED" = "300" ] || fail "reception killed: acknowledged 300 (100+200), saved $SAVED"
record "criterion 1: $ACKED1 + $ACKED2 acknowledged = $SAVED saved"
stage "criterion 1 zero lost"

# ---- criterion 2: two hours without network ----
SENSOR2=$(q -c "select s.id from security.sensor s join security.slot sl on sl.sensor_id = s.id join security.device d on d.id = sl.device_id where d.imei = '356307042440002' and sl.slot = 1")
BASE=$(q -c "select count(*) from reading where sensor_id = $SENSOR2 and channel = 'temperature'")
sim -devices 1 -first 2 -scenario normal -records 1 -seed 3 -start "$(uptime_rfc 0)" >/dev/null
drain
sim -devices 1 -first 2 -scenario normal -records 240 -seed 4 -interval 30s -start "$(uptime_rfc -14400)" >/dev/null
drain
AFTER=$(q -c "select count(*) from reading where sensor_id = $SENSOR2 and channel = 'temperature'")
[ $((AFTER-BASE)) = 241 ] || fail "offline history: expected 241 new readings (1 current + 240 of two hours), got $((AFTER-BASE))"
HIST=$(q -c "select count(*) from reading where sensor_id = $SENSOR2 and channel = 'temperature' and observed_at <= now() - interval '119 minutes'")
[ "$HIST" -ge 240 ] || fail "offline history: only $HIST readings older than 119 minutes"
LATEST=$(q -c "select (reading_state.observed_at = m.observed_at)::int from reading_state, (select max(observed_at) observed_at from reading where sensor_id = $SENSOR2 and channel = 'temperature') m where reading_state.sensor_id = $SENSOR2 and reading_state.channel = 'temperature'")
[ "$LATEST" = "1" ] || fail "current state went backwards after late history"
CURRENT=$(q -c "select (observed_at > now() - interval '2 minutes')::int from reading_state where sensor_id = $SENSOR2 and channel = 'temperature'")
[ "$CURRENT" = "1" ] || fail "current state is not the newest reading"
record "criterion 2: $((AFTER-BASE)) readings (241 = 1 current + 240 of 2 h), state stays at the newest"
stage "criterion 2 offline history"

# ---- criterion 3: one alert on a 30 min cold break, none on a 3 min door ----
ASSET1=$(q -c "select a.id from asset a join security.org o on o.id = a.org_id where o.name = 'CustomerA' and a.name = 'truck-1'")
ASSET6=$(q -c "select a.id from asset a join security.org o on o.id = a.org_id where o.name = 'CustomerB' and a.name = 'van-1'")
ASSET7=$(q -c "select a.id from asset a join security.org o on o.id = a.org_id where o.name = 'CustomerB' and a.name = 'van-2'")
SENSOR6=$(q -c "select s.id from security.sensor s join security.slot sl on sl.sensor_id = s.id join security.device d on d.id = sl.device_id where d.imei = '356307042440006' and sl.slot = 1")
SENSOR7=$(q -c "select s.id from security.sensor s join security.slot sl on sl.sensor_id = s.id join security.device d on d.id = sl.device_id where d.imei = '356307042440007' and sl.slot = 1")
sim -devices 1 -first 1 -scenario break -seed 5 -interval 30s -start "$(uptime_rfc -3300)" >/dev/null
sim -devices 1 -first 6 -scenario door-open -seed 6 -interval 30s -start "$(uptime_rfc -1800)" >/dev/null
sim -devices 1 -first 7 -scenario break -seed 7 -interval 30s -start "$(uptime_rfc -3300)" >/dev/null
drain
wait_count "select count(*) from notice where asset_id = $ASSET7" 1 60 "break notice"
wait_count "select count(*) from rule_state rs where rs.sensor_id in ($SENSOR6, $SENSOR7) and rs.last_at >= (select max(observed_at) from reading where sensor_id = rs.sensor_id and channel = 'temperature')" 2 60 "rules reached the door and break readings"
sleep 3
ALL7=$(q -c "select count(*) from notice where asset_id = $ASSET7")
KIND7=$(q -c "select kind from notice where asset_id = $ASSET7 order by id limit 1")
DOOR6=$(q -c "select count(*) from notice where asset_id = $ASSET6")
[ "$ALL7" = "1" ] || fail "30 min cold break: $ALL7 notices, want one"
[ "$DOOR6" = "0" ] || fail "3 min door open produced $DOOR6 notices, want none"
INC7=$(q -c "select count(*) from incident where asset_id = $ASSET7")
[ "$INC7" = "1" ] || fail "cold break incidents=$INC7, want 1"
record "criterion 3: 30 min break = $ALL7 alert ($KIND7), 3 min door = $DOOR6 alerts"
stage "criterion 3 alerts"

# ---- criterion 4: company B gets "does not exist" for company A ----
signin(){ # email password tag -> sets COOKIE
  local hdr="$T/hdr-$3"
  local code
  code=$(curl -sS -D "$hdr" -o "$T/signin-$3" -w '%{http_code}' -X POST "$API/api/v1/session" -H "Origin: $ORIGIN" -H 'Content-Type: application/json' --data "{\"email\":\"$1\",\"password\":\"$2\"}")
  [ "$code" = "200" ] || fail "sign in $1: HTTP $code ($(cat "$T/signin-$3"))"
  COOKIE=$(sed -n 's/.*[Ss]et-[Cc]ookie: \(__Host-session=[^;]*\).*/\1/p' "$hdr" | tr -d '\r')
  [ -n "$COOKIE" ] || fail "sign in $1: no session cookie"
}
signin bob@companyb.example "$PASSWORD" b
B_COOKIE=$COOKIE
signin ana@companya.example "$PASSWORD" a
A_COOKIE=$COOKIE
code=$(curl -sS -o "$T/b-assets" -w '%{http_code}' -H "Cookie: $B_COOKIE" "$API/api/v1/assets")
[ "$code" = "200" ] || fail "company B asset list: HTTP $code"
grep -q '"van-1"' "$T/b-assets" || fail "company B asset list misses its own asset: $(cat "$T/b-assets")"
! grep -q 'truck-' "$T/b-assets" || fail "company B asset list leaks company A assets"
FROM=$(uptime_rfc -86400); TO=$(uptime_rfc 0)
code=$(curl -sS -o "$T/foreign-readings" -w '%{http_code}' -H "Cookie: $B_COOKIE" "$API/api/v1/assets/$ASSET1/readings?from=$FROM&to=$TO")
[ "$code" = "404" ] || fail "company B readings of company A asset: HTTP $code"
code=$(curl -sS -o "$T/unknown-readings" -w '%{http_code}' -H "Cookie: $B_COOKIE" "$API/api/v1/assets/2147483647/readings?from=$FROM&to=$TO")
[ "$code" = "404" ] || fail "nonexistent asset readings: HTTP $code"
cmp -s "$T/foreign-readings" "$T/unknown-readings" || fail "company A asset and unknown asset give different readings bodies"
NOTICE_A=$(q -c "select id from notice where asset_id = $ASSET1 order by id limit 1")
[ -n "$NOTICE_A" ] || fail "company A has no notice to attack"
code=$(curl -sS -o "$T/foreign-ack" -w '%{http_code}' -X POST -H "Origin: $ORIGIN" -H "Cookie: $B_COOKIE" "$API/api/v1/alerts/$NOTICE_A/acknowledge")
[ "$code" = "404" ] || fail "company B acknowledging company A alert: HTTP $code"
code=$(curl -sS -o "$T/unknown-ack" -w '%{http_code}' -X POST -H "Origin: $ORIGIN" -H "Cookie: $B_COOKIE" "$API/api/v1/alerts/2147483647/acknowledge")
[ "$code" = "404" ] || fail "nonexistent alert acknowledge: HTTP $code"
cmp -s "$T/foreign-ack" "$T/unknown-ack" || fail "company A alert and unknown alert give different acknowledge bodies"
code=$(curl -sS -o "$T/b-alerts" -w '%{http_code}' -H "Cookie: $B_COOKIE" "$API/api/v1/alerts")
[ "$code" = "200" ] || fail "company B alert list: HTTP $code"
! grep -q "\"id\":$NOTICE_A[,}]" "$T/b-alerts" || fail "company B alert list leaks company A alert"
code=$(curl -sS -o "$T/a-assets" -w '%{http_code}' -H "Cookie: $A_COOKIE" "$API/api/v1/assets")
[ "$code" = "200" ] || fail "company A asset list: HTTP $code"
grep -q '"truck-1"' "$T/a-assets" || fail "company A asset list misses its own asset"
UNACKED=$(q -c "select count(*) from notice where id = $NOTICE_A and acked_by is null")
[ "$UNACKED" = "1" ] || fail "company B changed company A's alert"
record "criterion 4: company B gets the same 404 as a nonexistent id for company A readings and acknowledge"
stage "criterion 4 isolation"

TOTAL=$((SECONDS-RUN_START))
record "result OK total=${TOTAL}s"
echo "demo: OK in ${TOTAL}s (stages in evidencias/$(date -u +%F)/$(basename "$EVID"))"
exit 0

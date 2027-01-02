#!/bin/bash
# Intentionally breaks one rule at a time and checks that some test turns red.
# Usage: called by test.sh with --todo; needs PG_DSN and PG_CTL
A=$(cd "$(dirname "$0")" && pwd); M=$(mktemp -d /var/tmp/mut.XXXX)
mut(){ rm -rf $M; mkdir -p $M; cp -r "$A/go" $M/go; cp -r "$A/sql" $M/sql; if [ -d "$A/web/dist" ]; then mkdir -p "$M/web"; cp -r "$A/web/dist" "$M/web/dist"; fi; cp "$A/test.sh" "$A/mutants.sh" $M; python3 - "$M/go/$2" "$3" "$4" <<'PY'
import sys; p,a,b=sys.argv[1:]; s=open(p).read(); assert a in s,a; open(p,'w').write(s.replace(a,b,1))
PY
 o=$(cd $M/go && timeout 45 go test -count=1 -vet=off -timeout 40s ${6:+-run $6} $5 2>&1); if echo "$o" | grep -qE '^--- FAIL|panic: test timed out'; then echo "detected   $1  ← $(echo "$o" | grep -oE '^--- FAIL: \w+' | head -1 | cut -c11-)"; else echo "SURVIVED   $1  $(echo "$o" | tail -2 | tr '\n' ' ')"; fi; }
mut "no hysteresis" rules.go "h = r.Hysteresis" "h = 0" .
mut "a gap counts as time outside" rules.go "m.At.Sub(s.LastAt) > r.MaxGap" "false" .
mut "does not check our own health" rules.go "if !h.OK {" "if false {" .
mut "no grace after recovery" rules.go "h.RecoveredAt.After(ref)" "false" .
mut "sensor error counts as data" rules.go "if m.Quality != Valid {" "if false {" .
mut "late data enters live" rules.go "if !m.At.After(s.LastAt) {" "if false {" .
mut "silence loses the incident" rules.go "s.Held = s.Held || k == Opened" "s.Held = false" .
mut "notifies sensor by sensor" rules.go "p.SensorID != 0 && deviceDown[p.DeviceID]" "false" .
mut "no enter time" rules.go "m.At.Sub(s.Since) >= r.EnterFor" "true" .
mut "unsigned temperature" codec8e.go "float64(int16(v)) / 100" "float64(uint16(v)) / 100" .
mut "a ping cuts the connection" ingest.go "h[0] != 0xFF" "true" . TestPing
mut "ACK even if saving fails" ingest.go 'return false // silence: neither 0 nor partial ACK' '' ./pg TestDatabase
mut "0x00 with the database down" ingest.go "if errors.Is(err, ErrUnknownDevice) {" "if err != nil {" ./pg TestUnknownImei
mut "old data overwrites state" pg/store.go "where excluded.last_attempt_at > reading_state.last_attempt_at" "" ./pg TestOldData
mut "ignores repeated hash" pg/store.go "tag.RowsAffected() == 0" "tag.RowsAffected() < 0" ./pg TestLostAck
mut "slot without validity" pg/store.go "and r.slot = \$2 and r.validity @> \$3::timestamptz" "and r.slot = \$2" ./pg TestSensorChange
mut "accepts clock ahead" freshness.go "lag < -clockTolerance || " "" ./pg TestOldData
mut "error deletes last valid" pg/store.go "case when excluded.observed_at is null then reading_state.value else excluded.value end" "excluded.value" ./pg TestOldData
mut "an impossible packet blocks the queue" pg/store.go "if !permanent(err) {" "if true {" ./pg TestAbsurdDate
mut "missing partition treated as impossible data" pg/store.go "if missingPartition(err) {" "if false {" ./pg TestAbsurdDate
mut "missing partition needs a constraint name" pg/store.go "pe.ConstraintName == \"\"" "pe.ConstraintName == \"none\"" ./pg TestMissingPartitionDoesNotReadTheMessage
mut "fixed retry pause" pg/store.go "least(30 * power(2, retry_count), 3600)" "30" ./pg TestMissingPartitionBacksOff
mut "a decoded packet returns to pending" pg/store.go 'and decoded_at is null`, receivedAt, id, message)' '`, receivedAt, id, message)' ./pg TestMissingPartitionBacksOff
mut "position truncated" pg/store.go "math.Round(r.Lon*1e7)" "r.Lon*1e7" ./pg TestPositionIsRoundedNotTruncated
mut "accepts dates from years ago" freshness.go "|| lag > maxAge" "" ./pg TestAbsurdDate
mut "silences the unlinked slot" pg/store.go "if linked == 0 && m.Quality == contracts.Valid {" "if linked < 0 {" ./pg TestUnlinkedSlot
mut "empty env var accepted" cmd/gps/config.go 'if v, ok := lookup(name); !ok || v == "" {' 'if false {' ./cmd/gps
mut "modified migration accepted" cmd/gps/migrate.go "!bytes.Equal(f.hash[:], a.hash)" "!bytes.Equal(f.hash[:], f.hash[:])" ./cmd/gps TestMigrateDetectsModifiedFileByHash
mut "two migrators at once" cmd/gps/migrate.go "select pg_advisory_lock(hashtextextended('nexara.migrate', 0))" "select 1" ./cmd/gps TestMigrateConcurrentRunsWait
mut "minimum schema version not required" cmd/gps/schema.go "if maxVersion < minSchemaVersion {" "if false {" ./cmd/gps TestStartupRequiresMinimumSchemaVersion
mut "later incompatible migration accepted" cmd/gps/schema.go "if a.version > knownSchemaVersion && !a.compatible {" "if false {" ./cmd/gps TestStartupRefusesLaterIncompatibleMigration
mut "no per-IP connection cap" limits.go "if l.perIP[ip] >= l.maxPerIP {" "if false {" ./cmd/gps TestLimits
mut "no total connection cap" limits.go "if l.total >= l.maxTotal {" "if false {" ./cmd/gps TestLimits
mut "unknown IMEI row cap removed" pg/store.go "if rows < unknownImeiPerIPHour {" "if true {" ./cmd/gps TestLimits
mut "unknown IMEI attempt loses its IP" pg/store.go "values (\$1, 1, \$2, \$2, \$3::inet)" "values (\$1, 1, \$2, \$2, null)" ./cmd/gps TestLimits
mut "partition horizon alarm removed" cmd/gps/tasks.go "if !ok || days < tasksMinHorizonDays {" "if !ok && days < tasksMinHorizonDays {" ./cmd/gps TestTasks
mut "retire blocked alarm removed" cmd/gps/tasks.go "if !dropped {" "if false {" ./cmd/gps TestTasks
mut "tasks creates no partitions" cmd/gps/tasks.go "select security.ensure_partitions(\$1::date)" "select 0" ./cmd/gps TestTasks
mut "decode reports the age of the oldest packet as zero" cmd/gps/decode.go "int64(age/time.Second))" "int64(age*0))" ./cmd/gps TestDecode
mut "decode counts decoded packets as pending" cmd/gps/decode.go "from security.raw_packet where decoded_at is null" "from security.raw_packet where decoded_at is not null" ./cmd/gps TestDecode
mut "decode retries the database without waiting" cmd/gps/decode.go "if !pause(dbWait) {" "if false {" ./cmd/gps TestDecode
mut "detected later saved as a live notice" pg/rules.go "kind = contracts.LaterFind" "kind = contracts.Opened" ./cmd/gps TestRules
mut "late incident saved with live origin" pg/rules.go "string(e.Origin)).Scan(&id)" "string(contracts.SeenLive)).Scan(&id)" ./cmd/gps TestRules
mut "closed incident loses its end" pg/rules.go "!hasKind(kinds, contracts.Opened) && !hasKind(kinds, contracts.Closed)" "!hasKind(kinds, contracts.Opened)" ./cmd/gps TestRules
mut "archive readings go live instead of replay" pg/rules.go "if !rd.sample.At.After(st.LastAt) || rd.received.Sub(rd.sample.At) > rulesLateArrival {" "if false {" ./cmd/gps TestRules
mut "sign-in accepts any origin" api/api.go "if r.Header.Get(\"Origin\") != s.Origin {" "if r.Header.Get(\"Origin\") != s.Origin && false {" ./cmd/gps TestSession
mut "sign-out leaves the session alive" api/api.go "select security.close_session(\$1)" "select false" ./cmd/gps TestSession
mut "the session cookie is not HttpOnly" api/api.go "Name: CookieName, Value: raw, Path: \"/\", HttpOnly: true, Secure: true" "Name: CookieName, Value: raw, Path: \"/\", HttpOnly: false, Secure: true" ./cmd/gps TestSession
mut "five failures do not slow the account" api/limit.go "if len(times) < limit {" "if true {" ./cmd/gps TestSession
mut "org_id accepted from the client" api/assets.go "if offending {" "if false && offending {" ./cmd/gps TestAssets
mut "position always hidden" api/assets.go "if !e.canSeePos {" "if true {" ./cmd/gps TestAssets
mut "cursor does not continue the request" api/assets.go "if cursor != \"\" {" "if false {" ./cmd/gps TestAssets
mut "sensor error loses its cause" api/assets.go "if quality != string(contracts.Valid) {" "if false {" ./cmd/gps TestAssets
mut "routes are not listed for the attack suite" api/api.go "return out" "return nil" ./cmd/gps TestAttacks
mut "acknowledge accepts another company's alert" api/history.go "where id = \$2 and acked_by is null returning id, acked_by, acked_at" "where \$2 > 0 and acked_by is null returning id, acked_by, acked_at" ./cmd/gps TestAttacks
mut "unknown asset returns 200 instead of 404" api/history.go "if !visible {" "if false && !visible {" ./cmd/gps TestAttacks

mut "CSP allows inline scripts" api/web.go "script-src 'self'" "script-src 'self' 'unsafe-inline'" ./cmd/gps TestWeb
mut "hashed assets lose immutable cache" api/web.go "public, max-age=31536000, immutable" "public, max-age=60" ./cmd/gps TestWeb
mut "missing asset falls back to index" api/web.go 'if strings.HasPrefix(r.URL.Path, "/assets/") {' 'if false {' ./cmd/gps TestWeb
mut "map path falls back to the SPA" api/web.go 'if strings.HasPrefix(r.URL.Path, "/map/") {' 'if false {' ./cmd/gps TestWeb
# Same with SQL. It goes last because it recreates the database used by the ones above.
mutsql(){ rm -rf $M; cp -r "$A/sql" $M; python3 - "$M/migrations/$2" "$3" "$4" <<'PY'
import sys; p,a,b=sys.argv[1:]; s=open(p).read(); assert a in s,a; open(p,'w').write(s.replace(a,b,1))
PY
 o=$(NO_COST=1 timeout 60 uv run -q $M/test_permissions.py "${PG_DSN% dbname=*}" 2>&1 | grep '^FAIL'); if [ -n "$o" ]; then echo "detected   $1  ← $(echo "$o" | head -1 | cut -c7-90)"; else echo "SURVIVED   $1"; fi; }
mutsql "a revocation can be undone" 0001_schema.sql "and revoked_at is null) with check (org_id = (select security.own_org()) and revoked_at is not null)" ") with check (org_id = (select security.own_org()))"
mutsql "a read can write" 0001_schema.sql "and (a.action = 'write' or a.action like 'admin.%') \$\$" '$$'
mutsql "someone no longer a member still sees" 0002_db_closure.sql "join security.membership pe on pe.user_id = a.user_id and pe.org_id = a.org_id join security.app_user u on u.id = a.user_id and u.active" ""
mutsql "partitions without RLS" 0001_schema.sql "if t.table_name like 'public.%'" "if false"
mutsql "new functions open to everyone" 0001_schema.sql "alter default privileges revoke execute on functions from public;" ""
mutsql "no partitions towards the past" 0001_schema.sql "make_interval(months => t.months_back)" "make_interval(months => 0)"
mutsql "an action outside the list accepted" 0002_db_closure.sql "if p_action is null or p_action not in ('asset.live', 'asset.history', 'alert.read', 'write', 'export', 'admin.permission', 'admin.session') then" "if false then"
mutsql "alert.read and write read telemetry" 0002_db_closure.sql "else false end)" "else a.txid = pg_current_xact_id_if_assigned() end)"
mutsql "support without a second factor" 0002_db_closure.sql "(r = 'support' or p_action = 'export' or p_action like 'admin.%')" "(p_action = 'export' or p_action like 'admin.%')"
mutsql "shared permission shows before valid_from" 0002_db_closure.sql "and reading.observed_at >= s.valid_from" ""
mutsql "session renewed past 90 days" 0002_db_closure.sql "least(s.created_at + interval '90 days', now() + interval '30 days')" "now() + interval '30 days'"
mutsql "any role connects to the project database" 0002_db_closure.sql "execute format('revoke connect on database %I from public', current_database());" "null;"
mutsql "the maintenance database accepts the application roles" 0002_db_closure.sql "execute format('revoke connect on database %I from public', d);" "null;"
mutsql "app_tasks reads the session table" 0003_tasks.sql "grant execute on function security.ensure_partitions(date), security.retire_raw(date, boolean) to app_tasks;" "grant execute on function security.ensure_partitions(date), security.retire_raw(date, boolean) to app_tasks; grant select on security.session to app_tasks;"
mutsql "tasks functions run as the caller" 0003_tasks.sql "alter function security.ensure_partitions(date) security definer set search_path = pg_catalog, pg_temp;" "alter function security.ensure_partitions(date) set search_path = pg_catalog, pg_temp;"
mutsql "rules tables without forced RLS" 0004_rules.sql "alter table %I enable row level security; alter table %I force row level security" "alter table %I enable row level security; alter table %I enable row level security"
mutsql "notice key ignores a missing sensor" 0004_rules.sql "unique nulls not distinct (rule_id, asset_id, sensor_id, start, kind)" "unique (rule_id, asset_id, sensor_id, start, kind)"
mutsql "rule creation allowed with write alone" 0004_rules.sql "create policy write on rule for insert to app_api with check (org_id = (select security.own_org_admin()));" "create policy write on rule for insert to app_api with check (org_id = (select security.own_org()));"
mutsql "deferred packets without retry index" 0009_h1_04_followups.sql "create index if not exists raw_packet_retry_at_idx on security.raw_packet (retry_at) where decoded_at is null;" "select 1;"
mutsql "maintenance roles lose postgres" 0009_h1_04_followups.sql "execute format('grant connect on database postgres to %I', r);" "null;"
mutsql "template1 refuses other roles" 0009_h1_04_followups.sql "execute 'grant connect on database template1 to public';" "null;"
rm -rf $M
mut "readings accept more than 24 h" api/history.go "to.Sub(from) > readingsMaxRange" "to.Sub(from) > 48*time.Hour" ./cmd/gps TestHistory
mut "gaps are never marked" api/history.go "limit := 2 * liveSensorCadence" "limit := 1000 * time.Hour" ./cmd/gps TestHistory
mut "reader can acknowledge" api/history.go 'role != "admin" && role != "operator"' 'role != "nobody"' ./cmd/gps TestAlerts
mut "acknowledge uses alert.read instead of write" api/history.go "select security.open_request(\$1::bytea, \$2::bigint, 'write')" "select security.open_request(\$1::bytea, \$2::bigint, 'alert.read')" ./cmd/gps TestAlerts

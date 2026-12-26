#!/bin/bash
# Intentionally breaks one rule at a time and checks that some test turns red.
# Usage: called by test.sh with --todo; needs PG_DSN and PG_CTL
A=$(cd "$(dirname "$0")" && pwd); M=$(mktemp -d /var/tmp/mut.XXXX)
mut(){ rm -rf $M; mkdir -p $M; cp -r "$A/go" $M/go; cp -r "$A/sql" $M/sql; cp "$A/test.sh" "$A/mutants.sh" $M; python3 - "$M/go/$2" "$3" "$4" <<'PY'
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
mut "accepts dates from years ago" freshness.go "|| lag > maxAge" "" ./pg TestAbsurdDate
mut "silences the unlinked slot" pg/store.go "if linked == 0 && m.Quality == contracts.Valid {" "if linked < 0 {" ./pg TestUnlinkedSlot
mut "empty env var accepted" cmd/gps/config.go 'if v, ok := lookup(name); !ok || v == "" {' 'if false {' ./cmd/gps
mut "modified migration accepted" cmd/gps/migrate.go "!bytes.Equal(f.hash[:], a.hash)" "!bytes.Equal(f.hash[:], f.hash[:])" ./cmd/gps TestMigrateDetectsModifiedFileByHash
mut "two migrators at once" cmd/gps/migrate.go "select pg_advisory_lock(hashtextextended('nexara.migrate', 0))" "select 1" ./cmd/gps TestMigrateConcurrentRunsWait
mut "minimum schema version not required" cmd/gps/schema.go "if maxVersion < minSchemaVersion {" "if false {" ./cmd/gps TestStartupRequiresMinimumSchemaVersion
mut "later incompatible migration accepted" cmd/gps/schema.go "if a.version > knownSchemaVersion && !a.compatible {" "if false {" ./cmd/gps TestStartupRefusesLaterIncompatibleMigration
# Same with SQL. It goes last because it recreates the database used by the ones above.
mutsql(){ rm -rf $M; cp -r "$A/sql" $M; python3 - "$M/migrations/0001_schema.sql" "$2" "$3" <<'PY'
import sys; p,a,b=sys.argv[1:]; s=open(p).read(); assert a in s,a; open(p,'w').write(s.replace(a,b,1))
PY
 o=$(NO_COST=1 timeout 60 uv run -q $M/test_permissions.py "${PG_DSN% dbname=*}" 2>&1 | grep '^FAIL'); if [ -n "$o" ]; then echo "detected   $1  ← $(echo "$o" | head -1 | cut -c7-90)"; else echo "SURVIVED   $1"; fi; }
mutsql "a revocation can be undone" "and revoked_at is null) with check (org_id = (select security.own_org()) and revoked_at is not null)" ") with check (org_id = (select security.own_org()))"
mutsql "a read can write" "and (a.action = 'write' or a.action like 'admin.%') \$\$" '$$'
mutsql "someone no longer a member still sees" "join security.membership pe on pe.user_id = a.user_id and pe.org_id = a.org_id join security.app_user u on u.id = a.user_id and u.active" ""
mutsql "partitions without RLS" "if t.table_name like 'public.%'" "if false"
mutsql "new functions open to everyone" "alter default privileges revoke execute on functions from public;" ""
mutsql "no partitions towards the past" "make_interval(months => t.months_back)" "make_interval(months => 0)"
rm -rf $M

# /// script
# requires-python = ">=3.12"
# dependencies = ["psycopg[binary]==3.3.2"]
# ///
"""Checks the permission and access-log contract against a real PostgreSQL.
Usage: uv run test_permissions.py "host=/var/tmp port=5544 user=postgres"   (drops and creates the test_permissions database)"""
import hashlib, os, pathlib, statistics, sys, time
import psycopg
dsn = sys.argv[1]
with psycopg.connect(dsn + " dbname=postgres", autocommit=True) as c:
    # The migration is what closes the maintenance database: the test opens it first so a missing revoke shows.
    c.execute("grant connect on database postgres to public")
    # A role that already existed before the migration keeps its access to the maintenance databases.
    c.execute("do $$ begin if not exists (select 1 from pg_roles where rolname = 'probe_maint') then create role probe_maint login; end if; end $$")
    c.execute("revoke connect on database postgres from probe_maint")
    c.execute("revoke connect on database template1 from probe_maint")
    c.execute("drop database if exists test_permissions")
    # app_* roles are shared by every database on the server: the migration creates them only if missing.
    c.execute("create database test_permissions")
db = dsn + " dbname=test_permissions"
su = psycopg.connect(db, autocommit=True)
for migration in sorted(pathlib.Path(__file__).with_name("migrations").glob("*.sql")):
    su.execute(migration.read_text())
# The schema creates today's partitions. The tests use fixed December 2026 dates: request them separately.
su.execute("set role app_owner; select security.ensure_partitions('2026-12-24'); reset role")
ok = bad = 0
def check(name, cond, extra=""):
    global ok, bad
    ok, bad = ok + bool(cond), bad + (not cond)
    print(("OK   " if cond else "FAIL"), name, extra)

org = {}
for n, t, p in [("platform", "platform", None), ("D1", "distributor", "platform"), ("S1", "subdistributor", "D1"), ("S2", "subdistributor", "D1"),
                ("A", "customer", "S1"), ("B", "customer", "S2"), ("X", "customer", "platform"), ("Y", "customer", "platform")]:
    org[n] = su.execute("insert into security.org(parent_id,kind,name) values (%s,%s,%s) returning id", (org.get(p), t, n)).fetchone()[0]
def user(o, role):
    u = su.execute("insert into security.app_user(name) values (%s) returning id", (o + "-" + role,)).fetchone()[0]
    su.execute("insert into security.membership values (%s,%s,%s)", (u, org[o], role)); tok = f"tok-{o}-{role}".encode()
    su.execute("insert into security.session(token_hash,user_id,device,mfa_at) values (sha256(%s),%s,'test',now())", (tok, u)); return tok
tok = {o: user(o, "support" if o == "platform" else "admin") for o in org}
reader_tok = user("A", "reader")
assets = {}
for o in ("A", "B", "X", "Y"):
    assets[o] = su.execute("insert into asset(org_id,name,kind) values (%s,%s,'trailer') returning id", (org[o], "act-" + o)).fetchone()[0]
    su.execute("insert into reading select %s,%s,%s,'temperature','2026-12-20'::timestamptz + g*interval '1 min',false,now(),4.5,'valid',null,1 from generate_series(0,999) g", (org[o], assets[o], assets[o]))
    su.execute("insert into reading_state values (%s,%s,%s,'temperature',4.5,now(),now(),now(),'valid')", (org[o], assets[o], assets[o]))
    su.execute("insert into position select %s,%s,1,'2026-12-20'::timestamptz + g*interval '1 min',now(),367201000,31852000,50 from generate_series(0,999) g", (org[o], assets[o]))

api = psycopg.connect(db.replace("user=postgres", "user=app_api"))
def visible(o, table="reading", token=None, reason=None, action="asset.history"):
    """Organizations whose data the session of `o` sees."""
    try:
        with api.transaction():
            api.execute("select security.open_request(%s,%s,%s,p_reason=>%s)", (token or tok[o], org[o], action, reason))
            return {r[0] for r in api.execute(f"select distinct org_id from {table}").fetchall()}
    except psycopg.Error as e:
        return type(e).__name__ + ": " + str(e).split("\n")[0]
def fails(sql, args=(), conn=None, as_user=None, action="write"):
    conn = conn or api
    try:
        with conn.transaction():
            if as_user: conn.execute("select security.open_request(%s,%s,%s)", (tok[as_user], org[as_user], action))
            return conn.execute(sql, args).rowcount, None
    except psycopg.Error as e:
        return None, str(e).split("\n")[0]
def rows(sql, as_user, args=(), action="asset.history"):
    with api.transaction():
        api.execute("select security.open_request(%s,%s,%s)", (tok[as_user], org[as_user], action))
        return api.execute(sql, args).fetchone()[0]
def connect_error(user):
    try:
        psycopg.connect(db.replace("user=postgres", "user=" + user).replace("dbname=test_permissions", "dbname=postgres")).close(); return ""
    except psycopg.Error as e:
        return str(e).split("\n")[0]
O = org
print("\n# Isolation and access log")
with api.transaction(): n = api.execute("select count(*) from reading").fetchone()[0]
check("without opening a request, 0 rows", n == 0)
with api.transaction():
    api.execute("select set_config('app.request', gen_random_uuid()::text, true)"); n = api.execute("select count(*) from reading").fetchone()[0]
check("invented request, 0 rows", n == 0)
check("customer sees only its own", visible("A") == {O["A"]})
before = su.execute("select count(*) from security.access_log").fetchone()[0]; visible("A"); after = su.execute("select count(*) from security.access_log").fetchone()[0]
check("every read leaves 1 row in the access log", after - before == 1)
with api.transaction(): pid = api.execute("select security.open_request(%s,%s,'asset.history')", (tok["A"], O["A"])).fetchone()[0]
with api.transaction():
    api.execute("select set_config('app.request', %s, true)", (str(pid),)); n = api.execute("select count(*) from reading").fetchone()[0]
check("a history request is not reused in another transaction", n == 0)
with api.transaction(): pid = api.execute("select security.open_request(%s,%s,'asset.live')", (tok["A"], O["A"])).fetchone()[0]
with api.transaction():
    continued = api.execute("select security.continue_request(%s,%s)", (tok["A"], pid)).fetchone()[0]; n = api.execute("select count(distinct org_id) from reading_state").fetchone()[0]; h = api.execute("select count(*) from reading").fetchone()[0]
check("the live map can be continued, with the same session", continued and n == 1)
check("a live map request cannot read the history", h == 0)
with api.transaction(): other = api.execute("select security.continue_request(%s,%s)", (tok["B"], pid)).fetchone()[0]
check("another session cannot continue it", not other)
su.execute("update security.session set revoked_at=now() where token_hash=sha256(%s)", (tok["A"],))
with api.transaction():
    api.execute("select set_config('app.request', %s, true)", (str(pid),)); n = api.execute("select count(*) from reading_state").fetchone()[0]
check("a revoked session also cuts what was already open", n == 0); check("a revoked session cannot open requests", "invalid session" in str(visible("A")))
su.execute("update security.session set revoked_at=null where token_hash=sha256(%s)", (tok["A"],))
check("cannot open in a foreign organization", "no access" in str(fails("select security.open_request(%s,%s,'x')", (tok["A"], O["B"]))[1]))
check("the API cannot read the raw packet", "permission denied" in str(fails("select * from security.raw_packet")[1]))
check("the API cannot read or delete the access log", all("permission denied" in str(fails(q)[1]) for q in ("select * from security.access_log", "delete from security.access_log")))
own = psycopg.connect(db); own.execute("set role app_owner"); own.commit()
check("not even the table owner can modify the access log", all("cannot be modified" in str(fails(q, conn=own)[1]) for q in ("update security.access_log set action='x'", "delete from security.access_log", "truncate security.access_log")))
check("support without a reason, rejected", "reason" in str(visible("platform"))); check("support with a reason sees customers", visible("platform", reason="ticket 1234 without temperature") == {O[k] for k in "ABXY"})

print("\n# Closed actions: alert.read only reads alerts, write only writes (DL-42)")
check("an action outside the closed list, rejected", all("unknown action" in str(visible("A", action=a)) for a in ("asset.export", "admin.matrix", "read")))
check("alert.read opens but sees no telemetry, asset or permission rows", visible("A", action="alert.read") == set() and visible("A", "position", action="alert.read") == set() and visible("A", "asset", action="alert.read") == set() and visible("A", "asset_permission", action="alert.read") == set())
before = su.execute("select count(*) from security.access_log").fetchone()[0]; visible("A", action="alert.read"); after = su.execute("select count(*) from security.access_log").fetchone()[0]
check("reading alerts is recorded in the access log", after - before == 1)
check("alert.read cannot write", fails("update asset set name='alert' where id=%s", (assets["A"],), as_user="A", action="alert.read")[0] == 0)
check("write reads no telemetry", visible("A", action="write") == set() and visible("A", "position", action="write") == set())
check("write sees the assets of its own organization only", visible("A", "asset", action="write") == {O["A"]})
check("write records I'm on it in its own organization", fails("update asset set name=%s where id=%s", ("act-A", assets["A"]), as_user="A", action="write")[0] == 1)
su.execute("do $$ begin if not exists (select 1 from pg_roles where rolname = 'probe_app') then create role probe_app login; end if; end $$")
check("only the application roles connect to the project database", not su.execute("select has_database_privilege('probe_app', current_database(), 'CONNECT')").fetchone()[0] and su.execute("select has_database_privilege('app_api', current_database(), 'CONNECT')").fetchone()[0] and su.execute("select has_database_privilege('app_tasks', current_database(), 'CONNECT')").fetchone()[0])
check("the maintenance database refuses the application roles", all("permission denied" in connect_error(u) for u in ("app_api", "app_ingest", "app_audit", "app_tasks")))
check("other roles keep access to the maintenance databases", su.execute("select has_database_privilege('probe_maint', 'postgres', 'CONNECT')").fetchone()[0] and su.execute("select has_database_privilege('probe_maint', 'template1', 'CONNECT')").fetchone()[0])
check("a deferred packet has an index for its retry time", su.execute("select count(*) from pg_indexes where schemaname = 'security' and indexname = 'raw_packet_retry_at_idx'").fetchone()[0] == 1)

print("\n# Session: 30 days without use, 90 days from sign-in, second factor for support, administration and export")
H = "where token_hash = sha256(%s)"
su.execute("update security.session set mfa_at = null " + H, (tok["A"],))
check("without a second factor reads normally", visible("A") == {O["A"]})
check("without a second factor neither exports nor administers", all("second factor" in str(visible("A", action=a)) for a in ("export", "admin.permission")))
su.execute("update security.session set mfa_at = now() - interval '13 hours' " + H, (tok["A"],)); check("second factor from 13 h ago, rejected", "second factor" in str(visible("A", action="export")))
su.execute("update security.session set mfa_at = now() " + H, (tok["A"],)); check("with a second factor exports", visible("A", action="export") == {O["A"]})
su.execute("update security.session set mfa_at = null " + H, (tok["platform"],))
check("support without a second factor does not even read", "second factor" in str(visible("platform", reason="ticket 1234 without temperature")))
su.execute("update security.session set mfa_at = now() - interval '13 hours' " + H, (tok["platform"],))
check("support with a second factor from 13 h ago, rejected", "second factor" in str(visible("platform", reason="ticket 1234 without temperature")))
su.execute("update security.session set mfa_at = now() " + H, (tok["platform"],))
check("support with a second factor reads with a reason", visible("platform", reason="ticket 1234 without temperature") == {O[k] for k in "ABXY"})
su.execute("update security.session set last_seen_at = now() - interval '29 days', expires_at = now() + interval '1 day' " + H, (tok["A"],)); visible("A")
check("using it on day 29 renews it for another 30", su.execute("select expires_at > now() + interval '29 days' from security.session " + H, (tok["A"],)).fetchone()[0])
su.execute("update security.session set created_at = now() - interval '80 days', last_seen_at = now() - interval '2 days', expires_at = now() + interval '8 days' " + H, (tok["A"],)); visible("A")
check("using it on day 80 never goes past 90 days from sign-in", su.execute("select expires_at <= created_at + interval '90 days' and expires_at > now() + interval '9 days' from security.session " + H, (tok["A"],)).fetchone()[0])
check("a session past 90 days from sign-in, rejected", "check constraint" in str(fails("update security.session set created_at = now() - interval '80 days', last_seen_at = now(), expires_at = now() + interval '20 days'", conn=own)[1]))
su.execute("update security.session set created_at = now(), last_seen_at = now(), expires_at = now() + interval '30 days' " + H, (tok["A"],))
su.execute("update security.session set last_seen_at = now() - interval '31 days', expires_at = now() - interval '1 day' " + H, (tok["A"],)); check("31 days without use, expired", "invalid session" in str(visible("A")))
su.execute("update security.session set last_seen_at = now(), expires_at = now() + interval '30 days' " + H, (tok["A"],))
check("session longer than 30 days, rejected", "check constraint" in str(fails("update security.session set expires_at = now() + interval '31 days'", conn=own)[1]))

print("\n# Hierarchy")
check("off: distributor sees nobody", visible("D1") == set() and visible("S1") == set())
su.execute("update security.feature_flag set enabled=true, changed_by='test' where name='distributor_hierarchy'")
check("on: distributor sees its whole branch", visible("D1") == {O["A"], O["B"]}); check("on: subdistributor sees only its own", visible("S1") == {O["A"]} and visible("S2") == {O["B"]})
check("on: customer stays the same", visible("A") == {O["A"]}); check("on: direct X and Y are not visible from D1", O["X"] not in visible("D1"))
check("viewing downward does not allow writing", fails("update asset set name='stolen' where id=%s", (assets["A"],), as_user="D1")[0] == 0)
su.execute("update security.feature_flag set enabled=false"); check("turning it off returns to 0 without migrating data", visible("D1") == set())
check("invalid hierarchy, rejected", "invalid" in str(fails("insert into security.org(parent_id,kind,name) values (%s,'distributor','z')", (O["A"],), conn=own)[1]))
check("moving a branch, rejected", "migration" in str(fails("update security.org set parent_id=%s where id=%s", (O["S2"], O["A"]), conn=own)[1]))

print("\n# Writing and cross-company permissions (CC-3)")
check("reader cannot write", fails("select 1") and (lambda: (api.execute("begin"), api.execute("select security.open_request(%s,%s,'write')", (reader_tok, O["A"])), api.execute("update asset set name='n' where id=%s", (assets["A"],)).rowcount, api.execute("rollback")))()[2] == 0)
check("insert into another organization, rejected", "row-level security" in str(fails("insert into asset(org_id,name,kind) values (%s,'x','truck')", (O["B"],), as_user="A")[1]))
check("X does not see Y's temperature without permission", visible("X") == {O["X"]})
check("X cannot grant itself Y's asset", "row-level security" in str(fails("insert into asset_permission(org_id,grantee_org_id,asset_id,data_kind,valid_from) values (%s,%s,%s,'sensor',now())", (O["X"], O["X"], assets["Y"]), as_user="X", action="admin.permission")[1]))
GRANT = "insert into asset_permission(org_id,grantee_org_id,asset_id,data_kind,valid_from) values (%s,%s,%s,'sensor','2026-12-20 08:00')"
check("granting with an ordinary request, rejected", "row-level security" in str(fails(GRANT, (O["Y"], O["X"], assets["Y"]), as_user="Y")[1]))
check("Y grants its sensor", fails(GRANT, (O["Y"], O["X"], assets["Y"]), as_user="Y", action="admin.permission")[0] == 1)
check("X sees Y's temperature", visible("X") == {O["X"], O["Y"]}); check("but not its position", visible("X", "position") == {O["X"]}); check("and B still does not see it", visible("B") == {O["B"]})
check("a shared permission shows nothing before valid_from", rows("select count(*) from reading where asset_id=%s and observed_at < '2026-12-20 08:00'", "X", (assets["Y"],)) == 0 and rows("select count(*) from reading where asset_id=%s and observed_at >= '2026-12-20 08:00'", "X", (assets["Y"],)) > 0)
check("the owner still sees its own readings before valid_from", rows("select count(*) from reading where asset_id=%s and observed_at < '2026-12-20 08:00'", "Y", (assets["Y"],)) > 0)
check("X cannot revoke what belongs to Y", fails("update asset_permission set revoked_at=now()", as_user="X")[0] == 0)
check("X sees the shared asset metadata but not its position", visible("X", "asset") == {O["X"], O["Y"]} and visible("X", "position") == {O["X"]})
check("Y revokes and X stops seeing the past too", fails("update asset_permission set revoked_at=now()", as_user="Y")[0] == 1 and visible("X") == {O["X"]})
check("after revocation X no longer sees Y's asset", visible("X", "asset") == {O["X"]})


print("\n# Revoking is one-way")
u_op = su.execute("insert into security.app_user(name) values ('Y-operator') returning id").fetchone()[0]
su.execute("insert into security.membership values (%s,%s,'operator')", (u_op, O["Y"])); su.execute("insert into security.session(token_hash,user_id,device) values (sha256('tok-op'),%s,'test')", (u_op,))
tok["Yop"], org["Yop"] = b"tok-op", O["Y"]
UNDO = "update asset_permission set revoked_at = null"
check("an operator without a second factor cannot undo a revocation", fails(UNDO, as_user="Yop")[0] != 1 and O["Y"] not in visible("X"))
check("not even the admin: to share again you must grant", fails(UNDO, as_user="Y", action="admin.permission")[0] != 1 and O["Y"] not in visible("X"))
check("nor can a revocation date be moved", fails("update asset_permission set revoked_at = now() + interval '1 year'", as_user="Yop")[0] == 0)
fails(GRANT, (O["Y"], O["X"], assets["Y"]), as_user="Y", action="admin.permission")
check("an operator can revoke, without a second factor", visible("X") == {O["X"], O["Y"]} and fails("update asset_permission set revoked_at=now()", as_user="Yop")[0] == 1 and visible("X") == {O["X"]})
check("a read request does not write", fails("update asset set name='z' where id=%s", (assets["A"],), as_user="A", action="asset.history")[0] == 0)
GRANTP = "insert into asset_permission(org_id,grantee_org_id,asset_id,data_kind,valid_from) values (%s,%s,%s,'position','2026-12-20 08:00')"
check("Y grants its position from valid_from", fails(GRANTP, (O["Y"], O["X"], assets["Y"]), as_user="Y", action="admin.permission")[0] == 1)
check("a shared position starts at valid_from too", visible("X", "position") == {O["X"], O["Y"]} and rows("select count(*) from position where asset_id=%s and observed_at < '2026-12-20 08:00'", "X", (assets["Y"],)) == 0)

print("\n# Removing someone cuts what was already open")
def alive_after(sql, undo):
    with api.transaction(): p = api.execute("select security.open_request(%s,%s,'asset.live')", (tok["B"], O["B"])).fetchone()[0]
    su.execute(sql, (tok["B"],))
    with api.transaction(): api.execute("select security.continue_request(%s,%s)", (tok["B"], p)); n = api.execute("select count(*) from reading_state").fetchone()[0]
    su.execute(undo); return n
check("disabled user: 0 rows live", alive_after("update security.app_user set active=false where id=(select user_id from security.session where token_hash=sha256(%s))", "update security.app_user set active=true") == 0)
check("membership removed: 0 rows live", alive_after("delete from security.membership p using security.session s where s.user_id=p.user_id and s.token_hash=sha256(%s)", f"insert into security.membership select user_id,{O['B']},'admin' from security.session where token_hash=sha256('tok-B-admin')") == 0 and visible("B") == {O["B"]})

print("\n# Rules, rule state, incidents and notices (H1-10)")
rule_sensors, rule_ids, incident_ids, notice_ids, user_ids = {}, {}, {}, {}, {}
for o in ("A", "B"):
    rule_sensors[o] = su.execute("insert into security.sensor(mac,org_id) values (%s,%s) returning id", ("7CD9F4000011" if o == "A" else "7CD9F4000012", O[o])).fetchone()[0]
    rule_ids[o] = su.execute("insert into rule(org_id,name,channel,min) values (%s,%s,'temperature',2) returning id", (O[o], "rule-" + o)).fetchone()[0]
    su.execute("insert into rule_state(org_id,rule_id,sensor_id,cond) values (%s,%s,%s,'normal')", (O[o], rule_ids[o], rule_sensors[o]))
    incident_ids[o] = su.execute("insert into incident(org_id,rule_id,asset_id,sensor_id,start,origin) values (%s,%s,%s,%s,'2026-12-20 08:00','live') returning id", (O[o], rule_ids[o], assets[o], rule_sensors[o])).fetchone()[0]
    notice_ids[o] = su.execute("insert into notice(org_id,rule_id,asset_id,sensor_id,incident_id,start,kind) values (%s,%s,%s,%s,%s,'2026-12-20 08:00','opened') returning id", (O[o], rule_ids[o], assets[o], rule_sensors[o], incident_ids[o])).fetchone()[0]
    user_ids[o] = su.execute("select user_id from security.session where token_hash=sha256(%s)", (tok[o],)).fetchone()[0]
extra_sensor = su.execute("insert into security.sensor(mac,org_id) values ('7CD9F4000013',%s) returning id", (O["A"],)).fetchone()[0]
for t in ("rule", "rule_state", "incident", "notice"):
    check(f"{t}: A sees its rows, B sees none of A's", visible("A", t) == {O["A"]} and rows(f"select count(*) from {t} where org_id=%s", "B", (O["A"],)) == 0)
NOTICE_INS = "insert into notice(org_id,rule_id,asset_id,sensor_id,start,kind) values (%s,%s,%s,%s,%s,%s)"
rule_db = psycopg.connect(db)
def notice_key_rejected(args):
    try:
        with rule_db.transaction():
            rule_db.execute(NOTICE_INS, args); rule_db.execute(NOTICE_INS, args)
        return False
    except psycopg.Error as e:
        return "unique" in str(e).splitlines()[0]
def notice_insert(args):
    try:
        with rule_db.transaction(): rule_db.execute(NOTICE_INS, args)
        return True, ""
    except psycopg.Error as e:
        return False, str(e).splitlines()[0]
check("a notice repeats its key: rejected", notice_key_rejected((O["A"], rule_ids["A"], assets["A"], rule_sensors["A"], "2026-12-20 08:00", "opened")))
check("a notice key treats a missing sensor as equal", notice_key_rejected((O["A"], rule_ids["A"], assets["A"], None, "2026-12-20 09:00", "opened")))
kind_ok, kind_err = notice_insert((O["A"], rule_ids["A"], assets["A"], rule_sensors["A"], "2026-12-20 08:00", "closed"))
check("the kind is part of the notice key", kind_ok, kind_err)
RULE_INS = "insert into rule(org_id,name,channel,min) values (%s,%s,'temperature',2)"
check("B cannot insert a rule in A", "row-level security" in str(fails(RULE_INS, (O["A"], "stolen-rule"), as_user="B", action="admin.permission")[1]) and su.execute("select count(*) from rule where name='stolen-rule'").fetchone()[0] == 0)
check("a rule cannot be created with write alone", "row-level security" in str(fails(RULE_INS, (O["B"], "write-rule"), as_user="B", action="write")[1]) and su.execute("select count(*) from rule where name='write-rule'").fetchone()[0] == 0)
check("A admin with a second factor creates a rule", fails(RULE_INS, (O["A"], "rule-new"), as_user="A", action="admin.permission")[0] == 1)
check("B cannot update A's rule", fails("update rule set name='stolen' where id=%s", (rule_ids["A"],), as_user="B", action="admin.permission")[0] == 0 and su.execute("select name from rule where id=%s", (rule_ids["A"],)).fetchone()[0] == "rule-A")
check("A admin updates its rule", fails("update rule set enabled=false where id=%s", (rule_ids["A"],), as_user="A", action="admin.permission")[0] == 1 and su.execute("select enabled from rule where id=%s", (rule_ids["A"],)).fetchone()[0] is False)
denied = [
    fails("insert into rule_state(org_id,rule_id,sensor_id,cond) values (%s,%s,%s,'pending')", (O["A"], rule_ids["A"], extra_sensor), as_user="A", action="admin.permission")[1],
    fails("insert into incident(org_id,rule_id,asset_id,start,origin) values (%s,%s,%s,now(),'live')", (O["A"], rule_ids["A"], assets["A"]), as_user="A", action="admin.permission")[1],
    fails(NOTICE_INS, (O["A"], rule_ids["A"], assets["A"], None, "2026-12-20 10:00", "opened"), as_user="A", action="admin.permission")[1],
]
check("the API cannot insert rule state, incidents or notices", all("permission denied" in str(e) for e in denied), denied)
check("B cannot acknowledge A's notice", fails("update notice set acked_by=%s, acked_at=now() where id=%s", (user_ids["B"], notice_ids["A"]), as_user="B", action="write")[0] == 0 and su.execute("select acked_at from notice where id=%s", (notice_ids["A"],)).fetchone()[0] is None)
check("A acknowledges its notice with write", fails("update notice set acked_by=%s, acked_at=now() where id=%s", (user_ids["A"], notice_ids["A"]), as_user="A", action="write")[0] == 1 and su.execute("select acked_by, acked_at is not null from notice where id=%s", (notice_ids["A"],)).fetchone() == (user_ids["A"], True))

print("\n# Sign in and sign out (H1-12)")
login_id = su.execute("insert into security.app_user(name,email,pass_hash) values ('ana','ana@example.com','$argon2id$test') returning id").fetchone()[0]
su.execute("insert into security.membership values (%s,%s,'operator')", (login_id, O["A"]))
idle_id = su.execute("insert into security.app_user(name,email,pass_hash,active) values ('inactive','off@example.com','h',false) returning id").fetchone()[0]
su.execute("insert into security.membership values (%s,%s,'reader')", (idle_id, O["A"]))
lonely_id = su.execute("insert into security.app_user(name,email,pass_hash) values ('lonely','lonely@example.com','h') returning id").fetchone()[0]
row = api.execute("select user_id, name, active, pass_hash from security.login_account(' Ana@Example.com ')").fetchone()
check("the API finds an account by email for sign-in", row == (login_id, "ana", True, "$argon2id$test"), str(row))
check("an unknown email returns no account", api.execute("select count(*) from security.login_account('nobody@example.com')").fetchone()[0] == 0)
check("the API cannot read or write security tables directly", all("permission denied" in str(fails(q, conn=api)[1]) for q in (
    "select * from security.session", "select * from security.app_user", "select * from security.membership",
    f"insert into security.session(token_hash,user_id,device) values (sha256('x'),{login_id},'t')")))
th = hashlib.sha256(b"login-token").digest()
api.execute("select security.open_session(%s,%s,'test',%s)", (login_id, th, O["A"])); api.commit()
check("open_session stores the session and its chosen organization", su.execute("select count(*) from security.session where token_hash=%s and user_id=%s and org_id=%s and revoked_at is null", (th, login_id, O["A"])).fetchone()[0] == 1)
check("an inactive account cannot open a session", "account cannot sign in" in str(fails("select security.open_session(%s,%s,'test',%s)", (idle_id, hashlib.sha256(b"x").digest(), O["A"]), conn=api)[1]))
check("an account with no organization cannot open a session", "account cannot sign in" in str(fails("select security.open_session(%s,%s,'test',null)", (lonely_id, hashlib.sha256(b"y").digest()), conn=api)[1]))
orgs = api.execute("select org_id, role from security.session_orgs(%s)", (th,)).fetchall()
check("a live session lists its organizations", orgs == [(O["A"], "operator")], str(orgs))
multi_id = su.execute("insert into security.app_user(name,email,pass_hash) values ('multi','multi@example.com','h') returning id").fetchone()[0]
su.execute("insert into security.membership values (%s,%s,'operator'),(%s,%s,'reader')", (multi_id, O["A"], multi_id, O["B"]))
bad_none, bad_other = hashlib.sha256(b"multi-none").digest(), hashlib.sha256(b"multi-other").digest()
check("a multi-organization account must choose at sign-in", "choose an organization" in str(fails("select security.open_session(%s,%s,'test',null)", (multi_id, bad_none), conn=api)[1]) and su.execute("select count(*) from security.session where token_hash=%s", (bad_none,)).fetchone()[0] == 0)
check("an unknown organization is rejected with no session row", "no access" in str(fails("select security.open_session(%s,%s,'test',%s)", (multi_id, bad_other, O["X"]), conn=api)[1]) and su.execute("select count(*) from security.session where token_hash=%s", (bad_other,)).fetchone()[0] == 0)
th_multi = hashlib.sha256(b"multi-token").digest()
api.execute("select security.open_session(%s,%s,'test',%s)", (multi_id, th_multi, O["B"])); api.commit()
check("open_session stores the organization chosen at sign-in", su.execute("select org_id from security.session where token_hash=%s", (th_multi,)).fetchone()[0] == O["B"])
chosen = api.execute("select security.session_org(%s)", (th_multi,)).fetchone()[0]; api.commit()
check("session_org returns the organization chosen at sign-in", chosen == O["B"], str(chosen))
api.execute("select security.close_session(%s)", (th,)); api.commit()
check("close_session revokes the session at once", su.execute("select revoked_at is not null from security.session where token_hash=%s", (th,)).fetchone()[0])
check("a revoked session lists no organizations", api.execute("select count(*) from security.session_orgs(%s)", (th,)).fetchone()[0] == 0 and api.execute("select security.session_org(%s)", (th,)).fetchone()[0] is None)
check("closing a revoked session reports nothing closed", api.execute("select security.close_session(%s)", (th,)).fetchone()[0] is False)
api.commit()
aud = psycopg.connect(db.replace("user=postgres", "user=app_audit"))
check("the log role cannot call the sign-in functions", "permission denied" in str(fails("select * from security.login_account('ana@example.com')", conn=aud)[1]) and "permission denied" in str(fails("select security.close_session(%s)", (th,), conn=aud)[1]))
aud.close()

print("\n# Matrix: every table and every partition, with a request from A")
rel = su.execute("""select c.oid::regclass::text, c.relispartition, c.relrowsecurity and c.relforcerowsecurity, n.nspname,
    exists (select 1 from pg_attribute a where a.attrelid=c.oid and a.attname='org_id' and not attisdropped),
    array(select p from unnest(array['SELECT','INSERT','UPDATE','DELETE','TRUNCATE','REFERENCES','TRIGGER']) p where has_table_privilege('app_api',c.oid,p) or p in ('SELECT','INSERT','UPDATE') and has_any_column_privilege('app_api',c.oid,p))
  from pg_class c join pg_namespace n on n.oid=c.relnamespace where n.nspname in ('public','security') and c.relkind in ('r','p','v','m','f') order by 1""").fetchall()
ALLOWED = {"asset": ["SELECT", "INSERT", "UPDATE"], "asset_permission": ["SELECT", "INSERT", "UPDATE"], '"position"': ["SELECT"], "reading": ["SELECT"], "reading_state": ["SELECT"], "position_state": ["SELECT"], "rule": ["SELECT", "INSERT", "UPDATE"], "rule_state": ["SELECT"], "incident": ["SELECT"], "notice": ["SELECT", "UPDATE"]}
odd = {r[0]: r[5] for r in rel if r[5] and r[5] != ALLOWED.get(r[0])}
check(f"{len(rel)} tables and partitions: the API only has the permissions written here", not odd and set(ALLOWED) <= {r[0] for r in rel}, odd or "")
missing = [r[0] for r in rel if (r[5] or r[3] == "public") and not r[2]]; check("every customer table, partitions included, has forced RLS", not missing, missing or "")
partitions = [r[0] for r in rel if r[1]]; leak = []
for t, is_partition, _, _, has_org, _ in rel:
    for q in ([f"select * from {t} where org_id <> {O['A']}", f"update {t} set org_id = org_id where org_id <> {O['A']}", f"delete from {t} where org_id <> {O['A']}"] if has_org else [f"select * from {t}", f"delete from {t}"]):
        n, e = fails(q, as_user="A", action="admin.permission")
        if n or (is_partition and "permission denied" not in str(e)): leak.append((q, n, e))
check(f"reading, changing and deleting others' data: 0 rows or denied, also in {len(partitions)} partitions", partitions and not leak, leak[:2] or "")
for t in ("reading_2026_12", "position_2026_12"): su.execute(f"grant select on {t} to app_api")
check("even if someone grants a partition by mistake, it returns 0 rows", all(fails(f"select * from {t}", as_user="A", action="asset.history")[0] == 0 and su.execute(f"select count(*) from {t}").fetchone()[0] > 0 for t in ("reading_2026_12", "position_2026_12")))
for t in ("reading_2026_12", "position_2026_12"): su.execute(f"revoke select on {t} from app_api")
su.execute("set role app_owner; create function security.new_function() returns bigint language sql security definer set search_path = pg_catalog as 'select count(*) from security.session'; reset role")
check("a new function is not open to the API by default", "permission denied" in str(fails("select security.new_function()")[1])); su.execute("drop function security.new_function()")
ing = psycopg.connect(db.replace("user=postgres", "user=app_ingest"))
check("ingestion does not read sessions, users, permissions or the access log, and does not delete telemetry", all("permission denied" in str(fails(q, conn=ing)[1]) for q in ("select * from security.session", "select * from security.app_user", "select * from asset_permission", "select * from security.access_log", "delete from reading", "delete from security.raw_packet", "select * from reading_2026_12")))
ing_priv = {(t, p): su.execute("select has_table_privilege('app_ingest', %s, %s)", (t, p)).fetchone()[0] for t in ("rule", "rule_state", "incident", "notice") for p in ("SELECT", "INSERT", "UPDATE", "DELETE")}
check("ingestion reads rules and writes rule state, incidents and notices", ing_priv[("rule", "SELECT")] and not ing_priv[("rule", "INSERT")] and not ing_priv[("rule", "UPDATE")] and all(ing_priv[(t, p)] for t in ("rule_state", "incident", "notice") for p in ("SELECT", "INSERT", "UPDATE")) and not any(ing_priv[(t, "DELETE")] for t in ("rule", "rule_state", "incident", "notice")))
ing_ok, ing_err = False, ""
try:
    ing.execute("select count(*) from rule").fetchone()
    ing.execute("insert into rule_state(org_id,rule_id,sensor_id,cond) values (%s,%s,%s,'pending')", (O["A"], rule_ids["A"], extra_sensor))
    ing.execute("update rule_state set cond='active' where rule_id=%s and sensor_id=%s", (rule_ids["A"], rule_sensors["A"]))
    ing.execute("insert into incident(org_id,rule_id,asset_id,start,origin) values (%s,%s,%s,now(),'live')", (O["A"], rule_ids["A"], assets["A"]))
    ing.execute(NOTICE_INS, (O["A"], rule_ids["A"], assets["A"], None, "2026-12-20 11:00", "opened"))
    ing_ok = True
except psycopg.Error as e:
    ing_err = str(e).splitlines()[0]
ing.rollback()
check("ingestion writes rule state, incidents and notices", ing_ok, "" if ing_ok else ing_err)
tsk = psycopg.connect(db.replace("user=postgres", "user=app_tasks"))
check("app_tasks cannot read telemetry, sessions or the log", all("permission denied" in str(fails(q, conn=tsk)[1]) or "must be owner" in str(fails(q, conn=tsk)[1]) for q in ("select * from security.session", "select * from security.app_user", "select * from security.access_log", "select * from security.raw_packet", "select * from security.record", "select * from public.position", "select * from public.reading", "delete from security.raw_packet")))
def tsk_one(q):
    try:
        return tsk.execute(q).fetchone()[0], ""
    except psycopg.Error as e:
        return None, str(e).splitlines()[0]
created, e1 = tsk_one("select security.ensure_partitions('2030-01-15')")
retired, e2 = tsk_one("select count(*) from security.retire_raw('2030-01-15')")
check("app_tasks creates partitions and retires raw data", bool(created) and created > 0 and retired is not None, e1 + e2)
tsk.rollback()

print("\n# Partitions: without them there is no ACK")
with psycopg.connect(db) as c:
    c.execute("set role app_owner"); one = lambda q, a=(): c.execute(q, a).fetchone()[0]
    one("select security.ensure_partitions('2028-02-29')"); check("repeating it does nothing", one("select security.ensure_partitions('2028-02-29')") == 0)
    absent = []
    for t, days in {"security.raw_packet": (0, 60), "security.access_log": (0, 60), "security.record": (-180, 60), "position": (-180, 60), "reading": (-180, 60)}.items():
        for d in days:
            at = one("select ('2028-02-29 23:59:59+00'::timestamptz + make_interval(days => %s))::text", (d,))
            if not one("select exists (select 1 from pg_inherits i join pg_class c on c.oid=i.inhrelid where i.inhparent=%s::regclass and right(c.relname,7) = to_char(%s::timestamptz at time zone 'UTC','YYYY_MM'))", (t, at)): absent.append((t, at))
    check("covers from 180 days back to 60 days ahead", not absent, absent or "")
    check("partitions use UTC limits even when the server is in Algiers", (c.execute("set timezone = 'Africa/Algiers'"), one("select security.ensure_partitions('2029-06-15')"), c.execute("set timezone = 'UTC'"), one("select pg_get_expr(relpartbound, oid) from pg_class where relname = 'reading_2029_06'"))[3] == "FOR VALUES FROM ('2029-06-01 00:00:00+00') TO ('2029-07-01 00:00:00+00')")
    c.rollback()

print("\n# Links with dates")
device_id = su.execute("insert into security.device(imei) values ('356307042441013') returning id").fetchone()[0]
sensors = [su.execute("insert into security.sensor(mac,org_id) values (%s,%s) returning id", (m, O["Y"])).fetchone()[0] for m in ("7CD9F4000001", "7CD9F4000002")]
LINK = "insert into security.slot(device_id,slot,sensor_id,validity) values (%s,1,%s,tstzrange(%s,%s))"
su.execute(LINK, (device_id, sensors[0], "2026-12-01", "2026-12-20")); check("two sensors in the same slot at once, rejected", "exclusion" in str(fails(LINK, (device_id, sensors[1], "2026-12-10", None), conn=own)[1]))
check("sensor change with dates, accepted", fails(LINK, (device_id, sensors[1], "2026-12-20", None), conn=own)[0] == 1)

print("\n# Raw data: 90 days")
with psycopg.connect(db) as c:   # everything is rolled back at the end
    one = lambda q, a=(): c.execute(q, a).fetchone()
    RET = "select partition, pending, with_error, retired from security.retire_raw(%s)"
    packet = one("insert into security.raw_packet(received_at,device_id,codec,record_count,frame) values ('2026-12-31',%s,'8e',1,'x') returning id", (device_id,))[0]
    c.execute("insert into security.record values (%s,'2026-12-31','h',%s,'2026-12-31','live')", (device_id, packet)); c.execute("insert into security.unlinked_slot values (%s,2,'2026-12-30','2026-12-31',1)", (device_id,))
    check("at 89 days it is untouched", one(RET, ("2027-03-31",)) is None)
    check("at 90 days, a month with undecoded packets is kept and flagged", one(RET, ("2027-04-01",)) == ("raw_packet_2026_12", 1, 0, False))
    c.execute("update security.raw_packet set decoded_at=now(), error='codec 8 without decoder'"); check("with errors, it is kept too", one(RET, ("2027-04-01",))[2:] == (1, False))
    c.execute("update security.raw_packet set error=null"); hist = one("select count(*) from reading")[0]
    check("already decoded, it is retired", one(RET, ("2027-04-01",))[3]); check("history is untouched", hist > 0 and one("select count(*) from reading")[0] == hist)
    n = one("select security.recover_unlinked_slot(%s,2::smallint)", (device_id,))[0]
    check("without raw data it recovers nothing, and the duplicate-prevention key remains", n == 0 and one("select count(*) from security.record where packet_id=%s", (packet,))[0] == 1)
    c.rollback()

if os.environ.get("NO_COST"): print(f"\n{ok} OK, {bad} failures"); sys.exit(bad > 0)
print("\n# History and alerts (H1-14)")
h14_id = su.execute("insert into security.app_user(name,email,pass_hash) values ('h14','h14@example.com','h') returning id").fetchone()[0]
su.execute("insert into security.membership values (%s,%s,'operator')", (h14_id, O["A"]))
h14_tok = hashlib.sha256(b"h14-token").digest()
api.execute("select security.open_session(%s,%s,'test',%s)", (h14_id, h14_tok, O["A"])); api.commit()
check("session_user returns the signed-in account", api.execute("select security.session_user(%s)", (h14_tok,)).fetchone()[0] == h14_id)
api.commit()
with api.transaction():
    api.execute("select security.open_request(%s,%s,'alert.read')", (b"h14-token", O["A"]))
    org = api.execute("select security.alert_org()").fetchone()[0]
    seen = api.execute("select count(*) from notice where id=%s", (notice_ids["A"],)).fetchone()[0]
    hidden = api.execute("select count(*) from notice where id=%s", (notice_ids["B"],)).fetchone()[0]
    assets_seen = api.execute("select count(*) from asset").fetchone()[0]
check("alert.read opens alerts for its organization only", org == O["A"] and seen == 1 and hidden == 0 and assets_seen == 0, (org, seen, hidden, assets_seen))
with api.transaction():
    api.execute("select security.open_request(%s,%s,'write')", (b"h14-token", O["A"]))
    write_org = api.execute("select security.alert_org()").fetchone()[0]
check("alert.read is the only action that opens alerts", write_org is None, str(write_org))
api.execute("select security.close_session(%s)", (h14_tok,)); api.commit()
check("session_user returns nothing for a revoked session", api.execute("select security.session_user(%s)", (h14_tok,)).fetchone()[0] is None)
api.commit()
aud2 = psycopg.connect(db.replace("user=postgres", "user=app_audit"))
check("a log-only role cannot call the session helpers", "permission denied" in str(fails("select security.session_user(%s)", (h14_tok,), conn=aud2)[1]) and "permission denied" in str(fails("select security.alert_org()", conn=aud2)[1]))
aud2.close()

print("\n# Cost (2 CPU, local disk; indicative)")
su.execute("insert into security.org(parent_id,kind,name) select %s,'customer','c'||g from generate_series(1,2000) g", (O["platform"],))
su.execute("insert into reading select %s,%s,%s+1000+g%%50,'temperature','2026-12-01'::timestamptz + g*interval '2 s',false,now(),4.5,'valid',null,2 from generate_series(0,999999) g", (O["B"], assets["B"], assets["B"]))
su.execute("vacuum analyze reading"); su.execute("analyze security.access_log")
api.autocommit = True
def measure(f, n=300):
    v = []
    for _ in range(n): t = time.perf_counter(); f(); v.append((time.perf_counter() - t) * 1e3)
    v.sort(); return f"p50 {statistics.median(v):.2f} ms, p99 {v[int(n*.99)]:.2f} ms"
Q = "select observed_at, value from reading where asset_id=%s and observed_at >= '2026-12-20' and observed_at < '2026-12-21'"
sup = psycopg.connect(db, autocommit=True)
def base():
    with sup.transaction(): sup.execute(Q, (assets["A"],)).fetchall()
def with_request():
    with api.transaction(): api.execute("select security.open_request(%s,%s,'asset.history',%s)", (tok["A"], O["A"], assets["A"])); api.execute(Q, (assets["A"],)).fetchall()
def live_map():
    with api.transaction(): api.execute("select security.continue_request(%s,%s)", (tok["A"], pid2)); api.execute("select * from reading_state").fetchall()
base(); with_request(); print("     1,000 readings without RLS or access log:  ", measure(base)); print("     with session, access log and RLS:         ", measure(with_request))
with api.transaction(): pid2 = api.execute("select security.open_request(%s,%s,'asset.live')", (tok["A"], O["A"])).fetchone()[0]
print("     continuing the live map (without writing):", measure(live_map))
b = su.execute("select (select sum(pg_total_relation_size(t)) from (select distinct tableoid t from security.access_log) x)::float / count(*) from security.access_log").fetchone()[0]
print(f"     access log: {b:.0f} B per row with indexes")
with api.transaction():
    api.execute("select security.open_request(%s,%s,'asset.history',%s)", (tok["A"], O["A"], assets["A"])); print("     " + "\n     ".join(r[0] for r in api.execute("explain (analyze, costs off, timing off, summary off) " + Q, (assets["A"],)).fetchall()[:9]))
print(f"\n{ok} OK, {bad} failures"); sys.exit(bad > 0)

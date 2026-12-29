package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// dsnFor returns dsn with its dbname field replaced by dbname.
func dsnFor(t *testing.T, dsn, dbname string) string {
	t.Helper()
	fields := strings.Fields(dsn)
	out := make([]string, 0, len(fields)+1)
	replaced := false
	for _, f := range fields {
		if strings.HasPrefix(f, "dbname=") {
			out = append(out, "dbname="+dbname)
			replaced = true
			continue
		}
		out = append(out, f)
	}
	if !replaced {
		out = append(out, "dbname="+dbname)
	}
	return strings.Join(out, " ")
}

// contractsRoot locates contracts/ from this package directory (contracts/go/cmd/gps).
func contractsRoot(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// scratchDatabase creates an empty database on the test server and drops it when the test ends.
func scratchDatabase(t *testing.T, baseDSN string) string {
	t.Helper()
	ctx := context.Background()
	name := fmt.Sprintf("test_migrate_%d_%d", os.Getpid(), time.Now().UnixNano()%1e9)
	conn, err := pgx.Connect(ctx, dsnFor(t, baseDSN, "postgres"))
	if err != nil {
		t.Fatalf("connect to postgres: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), dsnFor(t, baseDSN, "postgres"))
		if err != nil {
			return
		}
		defer func() { _ = c.Close(context.Background()) }()
		if _, err := c.Exec(context.Background(), "drop database if exists "+name+" with (force)"); err != nil {
			t.Errorf("drop database %s: %v", name, err)
		}
	})
	return dsnFor(t, baseDSN, name)
}

// migrationsFixture writes sql/migrations/*.sql under a scratch working directory and returns its root.
func migrationsFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "sql", "migrations")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// migrateProcess builds the migrate command against dsn, run from workdir.
func migrateProcess(t *testing.T, bin, workdir, dsn string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(bin, "migrate")
	cmd.Dir = workdir
	cmd.Env = []string{"GPS_DB_MIGRATE=" + dsn}
	return cmd
}

func runMigrate(t *testing.T, bin, workdir, dsn string) (int, string) {
	t.Helper()
	cmd := migrateProcess(t, bin, workdir, dsn)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), string(out)
	}
	t.Fatalf("running gps migrate: %v\n%s", err, out)
	return -1, ""
}

func dbValue[T any](t *testing.T, dsn, sql string, args ...any) T {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var v T
	if err := conn.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func execSQL(t *testing.T, dsn, sql string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// TestMigrateEmptyDatabaseAndRepeat covers S2: an empty database gets the full schema and
// repeating the command changes nothing.
func TestMigrateEmptyDatabaseAndRepeat(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	work := contractsRoot(t)
	dsn := scratchDatabase(t, base)
	code, out := runMigrate(t, bin, work, dsn)
	if code != 0 {
		t.Fatalf("migrate on empty database: exit = %d, want 0; output: %s", code, out)
	}
	for _, rel := range []string{
		"asset", "asset_permission", "reading", "reading_state", "position", "position_state",
		"security.org", "security.session", "security.app_user", "security.access_log",
		"security.raw_packet", "security.record", "security.quarantine", "security.device",
		"rule", "rule_state", "incident", "notice",
	} {
		if got := dbValue[bool](t, dsn, "select to_regclass($1) is not null", rel); !got {
			t.Errorf("after migrate relation %s does not exist", rel)
		}
	}
	if got := dbValue[bool](t, dsn, "select to_regprocedure('security.open_request(bytea,bigint,text,bigint,timestamptz,timestamptz,text,inet)') is not null"); !got {
		t.Errorf("after migrate security.open_request is missing")
	}
	for _, col := range []string{"cursor_xid"} {
		if got := dbValue[bool](t, dsn, "select exists (select 1 from information_schema.columns where table_schema = 'public' and table_name = 'rule_state' and column_name = $1)", col); !got {
			t.Errorf("after migrate rule_state.%s is missing", col)
		}
	}
	for _, col := range []string{"email", "pass_hash"} {
		if got := dbValue[bool](t, dsn, "select exists (select 1 from information_schema.columns where table_schema = 'security' and table_name = 'app_user' and column_name = $1)", col); !got {
			t.Errorf("after migrate security.app_user.%s is missing", col)
		}
	}
	for _, fn := range []string{"security.login_account(text)", "security.open_session(bigint,bytea,text,bigint)", "security.session_org(bytea)"} {
		if got := dbValue[bool](t, dsn, "select to_regprocedure($1) is not null", fn); !got {
			t.Errorf("after migrate %s is missing", fn)
		}
	}
	month := dbValue[string](t, dsn, "select to_char(now() at time zone 'UTC', 'YYYY_MM')")
	if got := dbValue[bool](t, dsn, "select to_regclass('public.reading_"+month+"') is not null"); !got {
		t.Errorf("after migrate reading_%s partition is missing", month)
	}
	// Roles are created without a password (S6).
	for _, role := range []string{"app_api", "app_ingest", "app_audit", "app_tasks", "app_owner"} {
		var login, super, passwordNull bool
		err := func() error {
			ctx := context.Background()
			conn, err := pgx.Connect(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = conn.Close(ctx) }()
			return conn.QueryRow(ctx, `select r.rolcanlogin, r.rolsuper, a.rolpassword is null
				from pg_roles r join pg_authid a on a.oid = r.oid where r.rolname = $1`, role).Scan(&login, &super, &passwordNull)
		}()
		if err != nil {
			t.Fatalf("role %s: %v", role, err)
		}
		if role == "app_owner" {
			if login || !passwordNull {
				t.Errorf("role app_owner: login = %v, password null = %v; want nologin and no password", login, passwordNull)
			}
			continue
		}
		if !login || super || !passwordNull {
			t.Errorf("role %s: login = %v, super = %v, password null = %v; want login, not super, no password", role, login, super, passwordNull)
		}
	}
	tables := dbValue[int](t, dsn, "select count(*)::int from pg_tables where schemaname in ('public', 'security')")
	code, out = runMigrate(t, bin, work, dsn)
	if code != 0 {
		t.Fatalf("repeating migrate: exit = %d, want 0; output: %s", code, out)
	}
	if strings.Contains(out, "applied") {
		t.Errorf("repeating migrate applied something: %s", out)
	}
	if got := dbValue[int](t, dsn, "select count(*)::int from pg_tables where schemaname in ('public', 'security')"); got != tables {
		t.Errorf("repeating migrate changed table count from %d to %d", tables, got)
	}
	if got := dbValue[int](t, dsn, "select count(*)::int from schema_migration"); got != 7 {
		t.Errorf("schema_migration rows = %d, want 7", got)
	}
}

// TestMigrateWithExistingRoles covers S3: app_* roles are shared by all databases on the server.
func TestMigrateWithExistingRoles(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	work := contractsRoot(t)

	first := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, work, first); code != 0 {
		t.Fatalf("first database: exit = %d, output: %s", code, out)
	}
	second := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, work, second); code != 0 {
		t.Fatalf("second database with roles already present: exit = %d, output: %s", code, out)
	}
	if got := dbValue[bool](t, second, "select to_regclass('security.org') is not null"); !got {
		t.Errorf("second database did not get the full schema")
	}
}

// TestMigrateConcurrentRunsWait covers S4: two at once, one waits for the other.
func TestMigrateConcurrentRunsWait(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_slow.sql": "select pg_sleep(2);\ncreate table kept (id int);\n",
	})

	var outA, outB bytes.Buffer
	first := migrateProcess(t, bin, work, dsn)
	second := migrateProcess(t, bin, work, dsn)
	first.Stdout, first.Stderr = &outA, &outA
	second.Stdout, second.Stderr = &outB, &outB
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // let the first one take the lock
	if err := second.Start(); err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(); err != nil {
		t.Fatalf("first migrate failed: %v; output: %s", err, outA.String())
	}
	if err := second.Wait(); err != nil {
		t.Fatalf("second migrate failed: %v; output: %s", err, outB.String())
	}
	applied := 0
	for _, o := range []string{outA.String(), outB.String()} {
		if strings.Contains(o, "applied 0001_slow.sql") {
			applied++
		}
	}
	if applied != 1 {
		t.Errorf("concurrent runs reported %d applications, want 1; outputs: %q / %q", applied, outA.String(), outB.String())
	}
	if got := dbValue[int](t, dsn, "select count(*)::int from schema_migration"); got != 1 {
		t.Errorf("schema_migration rows = %d, want 1", got)
	}
	if got := dbValue[bool](t, dsn, "select to_regclass('kept') is not null"); !got {
		t.Errorf("table kept was not created")
	}
}

// TestMigrateFailureLeavesNothingHalfApplied covers S4: a failing file is rolled back completely.
func TestMigrateFailureLeavesNothingHalfApplied(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_ok.sql":      "create table kept (id int);\n",
		"0002_partial.sql": "create table half (id int);\nselect 1/0;\n",
	})
	code, out := runMigrate(t, bin, work, dsn)
	if code == 0 {
		t.Fatalf("migrate with a failing file exited 0; output: %s", out)
	}
	if got := dbValue[bool](t, dsn, "select to_regclass('kept') is not null"); !got {
		t.Errorf("the good file before the failure was not kept")
	}
	if got := dbValue[bool](t, dsn, "select to_regclass('half') is not null"); got {
		t.Errorf("the failing file left half-applied objects behind")
	}
	if got := dbValue[int](t, dsn, "select count(*)::int from schema_migration"); got != 1 {
		t.Errorf("schema_migration rows = %d, want 1", got)
	}
}

// TestMigrateDetectsModifiedFileByHash covers S5: an applied file changed afterwards stops startup.
func TestMigrateDetectsModifiedFileByHash(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_ok.sql": "create table kept (id int);\n",
	})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("initial migrate: exit = %d, output: %s", code, out)
	}
	path := filepath.Join(work, "sql", "migrations", "0001_ok.sql")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("-- modified after applying\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	code, out := runMigrate(t, bin, work, dsn)
	if code == 0 {
		t.Fatalf("migrate accepted a modified applied file; output: %s", out)
	}
	for _, want := range []string{"0001_ok.sql", "modified after it was applied"} {
		if !strings.Contains(out, want) {
			t.Errorf("output does not mention %q: %s", want, out)
		}
	}
	if got := dbValue[int](t, dsn, "select count(*)::int from schema_migration"); got != 1 {
		t.Errorf("schema_migration rows = %d, want 1", got)
	}
}

// passwordMentions scans dir/*.sql and returns how many files it read and which mention password.
func passwordMentions(dir string) (checked int, bad []string, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil {
		return 0, nil, err
	}
	for _, p := range files {
		body, err := os.ReadFile(p)
		if err != nil {
			return 0, nil, err
		}
		if strings.Contains(strings.ToLower(string(body)), "password") {
			bad = append(bad, filepath.Base(p))
		}
	}
	return len(files), bad, nil
}

// TestMigrateSQLContainsNoPasswords covers S6: no SQL file carries a password.
func TestMigrateSQLContainsNoPasswords(t *testing.T) {
	dir := filepath.Join(contractsRoot(t), "sql", "migrations")
	checked, bad, err := passwordMentions(dir)
	if err != nil || checked == 0 {
		t.Fatalf("no migration files in %s: %v", dir, err)
	}
	if len(bad) > 0 {
		t.Errorf("migrations mention password: %v", bad)
	}
}

// TestMigrateSQLPasswordScanRejectsComment covers S6 at the boundary: even a comment counts.
func TestMigrateSQLPasswordScanRejectsComment(t *testing.T) {
	work := migrationsFixture(t, map[string]string{"0001_init.sql": "-- password lives in the environment\nselect 1;\n"})
	_, bad, err := passwordMentions(filepath.Join(work, "sql", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) != 1 || bad[0] != "0001_init.sql" {
		t.Errorf("password scan = %v, want [0001_init.sql]", bad)
	}
}

// TestMigrateRefusesMissingAppliedFile covers S5: an applied migration removed from disk stops startup.
func TestMigrateRefusesMissingAppliedFile(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{
		"0001_ok.sql":    "create table kept (id int);\n",
		"0002_extra.sql": "select 1;\n",
	})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("initial migrate: exit = %d, output: %s", code, out)
	}
	if err := os.Remove(filepath.Join(work, "sql", "migrations", "0001_ok.sql")); err != nil {
		t.Fatal(err)
	}
	code, out := runMigrate(t, bin, work, dsn)
	if code == 0 {
		t.Fatalf("migrate accepted a missing applied file; output: %s", out)
	}
	if !strings.Contains(out, "missing from sql/migrations") {
		t.Errorf("output does not mention the missing file: %s", out)
	}
}

// TestMigrateRejectsInvalidVersions covers S8: versions are 0001-9999 numbered files.
func TestMigrateRejectsInvalidVersions(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	for _, name := range []string{"0000_zero.sql", "00001_five.sql"} {
		dsn := scratchDatabase(t, base)
		work := migrationsFixture(t, map[string]string{name: "select 1;\n"})
		code, out := runMigrate(t, bin, work, dsn)
		if code == 0 {
			t.Errorf("%s accepted; output: %s", name, out)
		}
		if !strings.Contains(out, "invalid migration") {
			t.Errorf("%s: output does not name the invalid migration: %s", name, out)
		}
	}
}

// TestMigrateRefusesLowerUnrecordedVersion covers S8: forward-only, a new file below an applied one is refused.
func TestMigrateRefusesLowerUnrecordedVersion(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	dsn := scratchDatabase(t, base)
	work := migrationsFixture(t, map[string]string{"0002_two.sql": "create table two (id int);\n"})
	if code, out := runMigrate(t, bin, work, dsn); code != 0 {
		t.Fatalf("initial migrate: exit = %d, output: %s", code, out)
	}
	if err := os.WriteFile(filepath.Join(work, "sql", "migrations", "0001_one.sql"), []byte("select 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runMigrate(t, bin, work, dsn)
	if code == 0 {
		t.Fatalf("migrate accepted a lower unrecorded version; output: %s", out)
	}
	if !strings.Contains(out, "sorts before already applied") {
		t.Errorf("output does not explain the ordering refusal: %s", out)
	}
}

// TestMigrateConsumersUseNewPath covers S1: schema.sql moved to sql/migrations and its consumers follow.
func TestMigrateConsumersUseNewPath(t *testing.T) {
	root := contractsRoot(t)
	if _, err := os.Stat(filepath.Join(root, "sql", "schema.sql")); err == nil {
		t.Errorf("sql/schema.sql still exists at the old path")
	}
	files, err := filepath.Glob(filepath.Join(root, "sql", "migrations", "0001_*.sql"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one 0001_*.sql migration, got %v (%v)", files, err)
	}
	oldPath := regexp.MustCompile(`(^|[^_])schema\.sql`)
	for _, name := range []string{"test.sh", "sql/test_permissions.py", "mutants.sh"} {
		body, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		s := string(body)
		if oldPath.MatchString(s) {
			t.Errorf("%s still references schema.sql at the old path", name)
		}
		if !strings.Contains(s, "migrations") {
			t.Errorf("%s does not reference migrations", name)
		}
	}
}

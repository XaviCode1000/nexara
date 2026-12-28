package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

const rulesCadence = 30 * time.Second

type rulesScenario struct {
	org, asset, device, sensor, rule int64
}

type ruleReading struct {
	at, received time.Time
	value        float64
}

// rulesDSTime is relative to today so the reading partitions always exist.
func rulesStartTime() time.Time {
	return time.Now().UTC().Truncate(time.Hour).Add(-24 * time.Hour)
}

func rulesDSN(dsn string) string {
	return strings.Replace(dsn, "user=postgres", "user=app_ingest", 1)
}

// newRulesDB creates an empty database migrated from sql/migrations.
func newRulesDB(t *testing.T, bin, base string) string {
	t.Helper()
	dsn := scratchDatabase(t, base)
	if code, out := runMigrate(t, bin, contractsRoot(t), dsn); code != 0 {
		t.Fatalf("migrate: exit = %d, output: %s", code, out)
	}
	return dsn
}

func seedRulesScenario(t *testing.T, dsn string) rulesScenario {
	t.Helper()
	execSQL(t, dsn, `insert into security.org(kind, name) values ('platform', 'PlatformRules');
		insert into security.org(kind, name, parent_id) select 'customer', 'OrgRules', id from security.org where name = 'PlatformRules';
		insert into asset(org_id, name, kind) select id, 'truck', 'truck' from security.org where name = 'OrgRules';
		insert into security.device(imei) values ('356307042441011');
		insert into security.sensor(mac, org_id) select '7CD9F4000101', id from security.org where name = 'OrgRules';
		insert into security.slot select (select id from security.device where imei = '356307042441011'), 1,
			(select id from security.sensor where mac = '7CD9F4000101'), tstzrange('2020-01-01', null);
		insert into security.sensor_installation select (select id from security.sensor where mac = '7CD9F4000101'),
			(select id from asset where name = 'truck'), tstzrange('2020-01-01', null);
		insert into rule(org_id, name, channel, min, max, hysteresis, enter_for, exit_for, max_gap, lost_after, remind, enabled)
			select id, 'cold', 'temperature', 2, 8, 0.5, '10 minutes', '10 minutes', '1 minute', '10 minutes', '0', true
			from security.org where name = 'OrgRules'`)
	var sc rulesScenario
	sc.org = dbValue[int64](t, dsn, `select id from security.org where name = 'OrgRules'`)
	sc.asset = dbValue[int64](t, dsn, `select id from asset where name = 'truck'`)
	sc.device = dbValue[int64](t, dsn, `select id from security.device where imei = '356307042441011'`)
	sc.sensor = dbValue[int64](t, dsn, `select id from security.sensor where mac = '7CD9F4000101'`)
	sc.rule = dbValue[int64](t, dsn, `select id from rule where name = 'cold'`)
	return sc
}

// rulesSeries builds readings every 30 s for the given duration.
func rulesSeries(from time.Time, d time.Duration, value func(i int) float64) []ruleReading {
	out := make([]ruleReading, 0, int(d/rulesCadence))
	for i := 0; i < int(d/rulesCadence); i++ {
		at := from.Add(time.Duration(i) * rulesCadence)
		out = append(out, ruleReading{at: at, received: at.Add(2 * time.Second), value: value(i)})
	}
	return out
}

func rulesConstant(v float64) func(int) float64 { return func(int) float64 { return v } }

func insertRuleReadings(t *testing.T, dsn string, sc rulesScenario, rs []ruleReading) {
	t.Helper()
	if len(rs) == 0 {
		return
	}
	var b strings.Builder
	b.WriteString(`insert into reading(org_id, asset_id, sensor_id, channel, observed_at, estimated_time, received_at, value, quality, error, device_id) values `)
	for i, r := range rs {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "(%d,%d,%d,'temperature','%s',false,'%s',%g,'valid',null,%d)",
			sc.org, sc.asset, sc.sensor, rulesTimestamp(r.at), rulesTimestamp(r.received), r.value, sc.device)
	}
	execSQL(t, dsn, b.String())
}

func rulesTimestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.999999+00")
}

type rulesProc struct {
	t       *testing.T
	cmd     *exec.Cmd
	done    chan error
	outPath string
	errPath string
	exited  bool
	exitErr error
}

func startRules(t *testing.T, bin, appDSN string) *rulesProc {
	t.Helper()
	dir := t.TempDir()
	p := &rulesProc{t: t, outPath: dir + "/out", errPath: dir + "/err"}
	outF, err := os.Create(p.outPath)
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.Create(p.errPath)
	if err != nil {
		t.Fatal(err)
	}
	p.cmd = exec.Command(bin, "rules")
	p.cmd.Env = []string{"GPS_DB_INGEST=" + appDSN}
	p.cmd.Stdout, p.cmd.Stderr = outF, errF
	if err := p.cmd.Start(); err != nil {
		_ = outF.Close()
		_ = errF.Close()
		t.Fatal(err)
	}
	p.done = make(chan error, 1)
	go func() {
		err := p.cmd.Wait()
		_ = outF.Close()
		_ = errF.Close()
		p.done <- err
	}()
	t.Cleanup(func() {
		if !p.exited {
			_ = p.cmd.Process.Kill()
			p.waitDone()
			p.exited = true
		}
	})
	return p
}

func (p *rulesProc) output() (string, string) {
	o, _ := os.ReadFile(p.outPath)
	e, _ := os.ReadFile(p.errPath)
	return string(o), string(e)
}

func (p *rulesProc) failedEarly(what string) bool {
	if p.exited {
		return true
	}
	select {
	case err := <-p.done:
		p.exited, p.exitErr = true, err
	default:
		return false
	}
	if p.exitErr == nil {
		p.t.Fatalf("rules exited before %s; output: %s", what, outputOf(p))
	}
	p.t.Fatalf("rules exited before %s: %v; output: %s", what, p.exitErr, outputOf(p))
	return true
}

func outputOf(p *rulesProc) string {
	o, e := p.output()
	return "stdout=" + o + " stderr=" + e
}

func (p *rulesProc) waitDone() {
	if err := <-p.done; err != nil && p.exitErr == nil {
		p.exitErr = err
	}
}

func (p *rulesProc) stop() {
	p.t.Helper()
	if p.exited {
		return
	}
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		p.t.Fatalf("signal rules: %v", err)
	}
	select {
	case err := <-p.done:
		p.exited, p.exitErr = true, err
		if err != nil {
			p.t.Fatalf("rules exit after SIGTERM: %v; %s", err, outputOf(p))
		}
	case <-time.After(commandTimeout):
		_ = p.cmd.Process.Kill()
		p.waitDone()
		p.exited = true
		p.t.Fatalf("rules did not stop within %v after SIGTERM; %s", commandTimeout, outputOf(p))
	}
}

func (p *rulesProc) kill() {
	p.t.Helper()
	if p.exited {
		return
	}
	_ = p.cmd.Process.Kill()
	p.waitDone()
	p.exited = true
}

// waitRules polls cond until it holds, failing fast if the process exits or times out.
func waitRules(t *testing.T, p *rulesProc, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(commandTimeout)
	for {
		if cond() {
			return
		}
		if p.failedEarly(what) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not happen within %v; %s", what, commandTimeout, outputOf(p))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitRuleLastAt(t *testing.T, dsn string, sc rulesScenario, p *rulesProc, at time.Time) {
	t.Helper()
	waitRules(t, p, "processing readings up to "+rulesTimestamp(at), func() bool {
		return dbValue[int](t, dsn, `select count(*)::int from rule_state
			where rule_id = $1 and sensor_id = $2 and last_at >= $3`, sc.rule, sc.sensor, at) == 1
	})
}

func noticeCounts(t *testing.T, dsn string, sc rulesScenario) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, k := range []string{"opened", "closed", "reminder", "data_lost", "data_back", "detected_later"} {
		n := dbValue[int](t, dsn, `select count(*)::int from notice where rule_id = $1 and sensor_id = $2 and kind = $3`,
			sc.rule, sc.sensor, k)
		if n > 0 {
			out[k] = n
		}
	}
	return out
}

func totalNotices(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

func TestRules(t *testing.T) {
	base := os.Getenv("PG_DSN")
	if base == "" {
		t.Skip("PG_DSN not set")
	}
	bin := buildGPS(t)
	t0 := rulesStartTime()

	t.Run("30 min out of range produces one notice", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		rs := rulesSeries(t0, 30*time.Minute, rulesConstant(12))
		insertRuleReadings(t, dsn, sc, rs)
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, rs[len(rs)-1].at)
		p.stop()
		if n := noticeCounts(t, dsn, sc); n["opened"] != 1 || totalNotices(n) != 1 {
			t.Fatalf("notices = %v, want one opened", n)
		}
	})

	t.Run("3 min out of range produces none", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		rs := rulesSeries(t0, 3*time.Minute, rulesConstant(12))
		insertRuleReadings(t, dsn, sc, rs)
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, rs[len(rs)-1].at)
		p.stop()
		if n := noticeCounts(t, dsn, sc); totalNotices(n) != 0 {
			t.Fatalf("notices = %v, want none", n)
		}
	})

	t.Run("oscillation at the boundary produces one notice", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		rs := rulesSeries(t0, 15*time.Minute, rulesConstant(8.2))
		rs = append(rs, rulesSeries(t0.Add(15*time.Minute), 2*time.Hour, func(i int) float64 {
			return 8 + []float64{0.2, -0.2}[i%2]
		})...)
		insertRuleReadings(t, dsn, sc, rs)
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, rs[len(rs)-1].at)
		p.stop()
		if n := noticeCounts(t, dsn, sc); n["opened"] != 1 || totalNotices(n) != 1 {
			t.Fatalf("notices = %v, want one opened", n)
		}
	})

	t.Run("a gap without data does not count as time out of range", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		first, second := t0, t0.Add(30*time.Minute)
		rs := []ruleReading{
			{at: first, received: first.Add(2 * time.Second), value: 12},
			{at: second, received: second.Add(2 * time.Second), value: 12},
		}
		insertRuleReadings(t, dsn, sc, rs)
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, second)
		p.stop()
		if n := noticeCounts(t, dsn, sc); totalNotices(n) != 0 {
			t.Fatalf("notices = %v, want none", n)
		}
		cond := dbValue[string](t, dsn, `select cond from rule_state where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		since := dbValue[time.Time](t, dsn, `select since from rule_state where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		if cond != "pending" || !since.Equal(second) {
			t.Fatalf("state = cond %q since %v, want pending since the second reading %v", cond, since, second)
		}
	})

	t.Run("a 2 h network break produces one detected later incident with its real end", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		before := rulesSeries(t0, 30*time.Minute, rulesConstant(5))
		back := rulesSeries(t0.Add(150*time.Minute), 20*time.Minute, rulesConstant(5))
		outage := rulesSeries(t0.Add(30*time.Minute), 120*time.Minute, func(i int) float64 {
			at := t0.Add(30 * time.Minute).Add(time.Duration(i) * rulesCadence)
			if !at.Before(t0.Add(70*time.Minute)) && at.Before(t0.Add(115*time.Minute)) {
				return 14
			}
			return 5
		})
		insertRuleReadings(t, dsn, sc, before)
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, before[len(before)-1].at)
		if n := noticeCounts(t, dsn, sc); totalNotices(n) != 0 {
			t.Fatalf("notices before late data = %v, want none", n)
		}
		// The device sends its archive newest first when the network returns, and the
		// current readings reach the database in the same poll: one detected later incident.
		late := make([]ruleReading, len(outage))
		for i := range outage {
			r := outage[len(outage)-1-i]
			r.received = t0.Add(171 * time.Minute)
			late[i] = r
		}
		insertRuleReadings(t, dsn, sc, append(back, late...))
		waitRules(t, p, "a notice for the late episode", func() bool {
			return dbValue[int](t, dsn, `select count(*)::int from notice where rule_id = $1 and sensor_id = $2`,
				sc.rule, sc.sensor) > 0
		})
		waitRuleLastAt(t, dsn, sc, p, back[len(back)-1].at)
		p.stop()
		if n := noticeCounts(t, dsn, sc); n["detected_later"] != 1 || totalNotices(n) != 1 {
			t.Fatalf("notices = %v, want one detected_later", n)
		}
		origin := dbValue[string](t, dsn, `select origin from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		start := dbValue[time.Time](t, dsn, `select start from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		end := dbValue[time.Time](t, dsn, `select end_at from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		wantStart, wantEnd := t0.Add(70*time.Minute), t0.Add(115*time.Minute)
		if origin != "detected_later" || !start.Equal(wantStart) || !end.Equal(wantEnd) {
			t.Fatalf("incident = origin %q start %v end %v, want detected_later %v %v", origin, start, end, wantStart, wantEnd)
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor); got != 1 {
			t.Fatalf("incidents = %d, want 1", got)
		}
	})

	t.Run("a reading committed after the cursor with an older received_at is not skipped", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		first := ruleReading{at: t0, received: t0.Add(5 * time.Second), value: 5}
		insertRuleReadings(t, dsn, sc, []ruleReading{first})
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, first.at)
		later := ruleReading{at: t0.Add(30 * time.Second), received: t0.Add(time.Second), value: 5}
		insertRuleReadings(t, dsn, sc, []ruleReading{later})
		waitRuleLastAt(t, dsn, sc, p, later.at)
		p.stop()
		if n := noticeCounts(t, dsn, sc); totalNotices(n) != 0 {
			t.Fatalf("notices = %v, want none", n)
		}
	})

	t.Run("a mixed batch with an archive reading opens no spurious alert", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		prompt := rulesSeries(t0, 9*time.Minute, rulesConstant(12))
		insertRuleReadings(t, dsn, sc, prompt)
		p := startRules(t, bin, rulesDSN(dsn))
		waitRuleLastAt(t, dsn, sc, p, prompt[len(prompt)-1].at)
		archive := ruleReading{at: t0.Add(5*time.Minute + 15*time.Second), received: t0.Add(30 * time.Minute), value: 5}
		live := ruleReading{at: t0.Add(10 * time.Minute), received: t0.Add(10*time.Minute + 2*time.Second), value: 12}
		insertRuleReadings(t, dsn, sc, []ruleReading{archive, live})
		waitRuleLastAt(t, dsn, sc, p, live.at)
		p.stop()
		if n := noticeCounts(t, dsn, sc); totalNotices(n) != 0 {
			t.Fatalf("notices = %v, want none: the archived reading clears the pending state", n)
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor); got != 0 {
			t.Fatalf("incidents = %d, want 0", got)
		}
	})

	t.Run("restarting midway duplicates and loses no notices", func(t *testing.T) {
		dsn := newRulesDB(t, bin, base)
		sc := seedRulesScenario(t, dsn)
		out := func(from time.Time, d time.Duration) []ruleReading {
			return rulesSeries(from, d, rulesConstant(12))
		}
		chunks := [][]ruleReading{
			out(t0, 5*time.Minute),
			out(t0.Add(5*time.Minute), 10*time.Minute),
			out(t0.Add(15*time.Minute), 10*time.Minute),
			rulesSeries(t0.Add(25*time.Minute), 20*time.Minute, rulesConstant(5)),
		}
		for i, chunk := range chunks {
			insertRuleReadings(t, dsn, sc, chunk)
			p := startRules(t, bin, rulesDSN(dsn))
			waitRuleLastAt(t, dsn, sc, p, chunk[len(chunk)-1].at)
			if i < len(chunks)-1 {
				p.kill()
			} else {
				p.stop()
			}
		}
		if n := noticeCounts(t, dsn, sc); n["opened"] != 1 || n["closed"] != 1 || totalNotices(n) != 2 {
			t.Fatalf("notices = %v, want one opened and one closed", n)
		}
		start := dbValue[time.Time](t, dsn, `select start from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		end := dbValue[time.Time](t, dsn, `select end_at from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor)
		if !start.Equal(t0) || !end.Equal(t0.Add(25*time.Minute)) {
			t.Fatalf("incident start %v end %v, want %v %v", start, end, t0, t0.Add(25*time.Minute))
		}
		if got := dbValue[int](t, dsn, `select count(*)::int from incident where rule_id = $1 and sensor_id = $2`, sc.rule, sc.sensor); got != 1 {
			t.Fatalf("incidents = %d, want 1", got)
		}
	})
}

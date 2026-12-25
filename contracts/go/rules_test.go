package contracts

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

const cadence = 30 * time.Second

func f(v float64) *float64 { return &v }

// Cold rule 2–8 °C as it would come from the factory.
var cold = Rule{ID: 1, Min: f(2), Max: f(8), Hysteresis: 0.5, EnterFor: 10 * time.Minute, ExitFor: 10 * time.Minute,
	MaxGap: 2 * cadence, LostAfter: 5 * time.Minute, Remind: 0}

func series(from time.Time, d time.Duration, v func(i int) float64) (out []Sample) {
	for i := 0; i < int(d/cadence); i++ {
		at := from.Add(time.Duration(i) * cadence)
		out = append(out, Sample{At: at, Received: at.Add(2 * time.Second), Value: v(i), Quality: Valid})
	}
	return
}
func constant(v float64) func(int) float64 { return func(int) float64 { return v } }

// live simulates the live path with one heartbeat per minute and counts the notices that go out.
func live(r Rule, s State, ms []Sample, h Health) (State, map[NoticeKind]int) {
	n := map[NoticeKind]int{}
	emit := func(ks []NoticeKind, now time.Time) {
		for _, k := range ks {
			var ok bool
			if s, ok = Notify(s, k, now); ok {
				n[k]++
			}
		}
	}
	for i, m := range ms {
		var ks []NoticeKind
		if i > 0 {
			for t := ms[i-1].Received; t.Before(m.Received); t = t.Add(time.Minute) {
				s, ks = r.Tick(s, t, h)
				emit(ks, t)
			}
		}
		s, ks = r.Step(s, m)
		emit(ks, m.Received)
	}
	return s, n
}

func total(n map[NoticeKind]int) (t int) {
	for _, v := range n {
		t += v
	}
	return
}

func TestDoorOpenThreeMinutesDoesNotNotify(t *testing.T) {
	ms := append(series(t0, 20*time.Minute, constant(5)), series(t0.Add(20*time.Minute), 3*time.Minute, constant(12))...)
	ms = append(ms, series(t0.Add(23*time.Minute), 20*time.Minute, constant(5))...)
	if _, n := live(cold, State{}, ms, Health{OK: true}); total(n) != 0 {
		t.Fatalf("notices: %v", n)
	}
}

func TestThreeHourExcursionTwoNotices(t *testing.T) {
	ms := append(series(t0, 20*time.Minute, constant(5)), series(t0.Add(20*time.Minute), 3*time.Hour, constant(12))...)
	ms = append(ms, series(t0.Add(200*time.Minute), 30*time.Minute, constant(5))...)
	outsideCount := 0
	for _, m := range ms {
		if m.Value > 8 {
			outsideCount++
		}
	}
	s, n := live(cold, State{}, ms, Health{OK: true})
	if n[Opened] != 1 || n[Closed] != 1 || total(n) != 2 {
		t.Fatalf("notices: %v", n)
	}
	if !s.Episode.Start.Equal(t0.Add(20*time.Minute)) || s.Episode.Extreme != 12 {
		t.Fatalf("episode: %+v", s.Episode)
	}
	t.Logf("%d out-of-range readings: 2 notices; with one notice per message there would be %d", outsideCount, outsideCount)
}

func TestOscillationAtBoundarySingleIncident(t *testing.T) {
	ms := append(series(t0, 15*time.Minute, constant(8.2)), series(t0.Add(15*time.Minute), 2*time.Hour, func(i int) float64 { return 8 + []float64{0.2, -0.2}[i%2] })...)
	if _, n := live(cold, State{}, ms, Health{OK: true}); n[Opened] != 1 || total(n) != 1 {
		t.Fatalf("notices: %v", n)
	}
}

// Slow cycle: 15 min at 8.2 °C and 15 min at 7.8 °C. ExitFor is not enough; hysteresis is needed.
func TestSlowCycleAroundBoundary(t *testing.T) {
	ms := series(t0, 4*time.Hour, func(i int) float64 { return 8 + []float64{0.2, -0.2}[i/30%2] })
	noHysteresis := cold
	noHysteresis.Hysteresis = 0
	_, a := live(noHysteresis, State{}, ms, Health{OK: true})
	_, b := live(cold, State{}, ms, Health{OK: true})
	if total(b) != 1 || total(a) <= 1 {
		t.Fatalf("without hysteresis %v, with hysteresis %v", a, b)
	}
	t.Logf("4 h around the boundary: %d notices without hysteresis, %d with it", total(a), total(b))
}

func TestGapDoesNotCountAsTimeOutside(t *testing.T) {
	ms := []Sample{{At: t0, Received: t0, Value: 12, Quality: Valid}, {At: t0.Add(30 * time.Minute), Received: t0.Add(30 * time.Minute), Value: 12, Quality: Valid}}
	s, n := live(cold, State{}, ms, Health{OK: true})
	if n[Opened] != 0 || s.Cond != Pending {
		t.Fatalf("two readings 30 min apart do not prove 30 min outside: %v %+v", n, s)
	}
}

func TestSensorErrorIsNotNormal(t *testing.T) {
	ms := series(t0, 10*time.Minute, constant(5))
	for _, m := range series(t0.Add(10*time.Minute), 10*time.Minute, constant(0)) {
		m.Quality = SensorError
		ms = append(ms, m)
	}
	s, n := live(cold, State{}, ms, Health{OK: true})
	if !s.NoData || s.LastBad != SensorError || n[DataLost] != 1 {
		t.Fatalf("%v %+v", n, s)
	}
}

// 2 h outage; the break starts and ends inside the outage. The device sends the newest first.
func TestBreakDuringOutageDetectedLater(t *testing.T) {
	before := series(t0, 30*time.Minute, constant(5))
	outage := append(series(t0.Add(30*time.Minute), 40*time.Minute, constant(5)), series(t0.Add(70*time.Minute), 45*time.Minute, constant(14))...)
	outage = append(outage, series(t0.Add(115*time.Minute), 35*time.Minute, constant(5))...)
	back := series(t0.Add(150*time.Minute), 20*time.Minute, constant(5))
	s, n := live(cold, State{}, append(append([]Sample{}, before...), back...), Health{OK: true})
	if n[Opened] != 0 || n[DataLost] != 1 || n[DataBack] != 1 {
		t.Fatalf("live: %v", n)
	}
	allSamples := append(append([]Sample{}, before...), back...)
	for i := len(outage) - 1; i >= 0; i-- { // reverse order
		m := outage[i]
		m.Received = t0.Add(151 * time.Minute)
		if Classify(m.At, m.Received, cadence) == Live {
			continue
		}
		if s2, ks := cold.Step(s, m); len(ks) != 0 || s2.Cond != s.Cond {
			t.Fatal("late data altered the live state")
		}
		allSamples = append(allSamples, m)
	}
	eps, _ := cold.Replay(allSamples)
	_, found := cold.Merge(nil, eps)
	if len(found) != 1 || found[0].Origin != FoundLater || !found[0].Start.Equal(t0.Add(70*time.Minute)) || !found[0].End.Equal(t0.Add(115*time.Minute)) {
		t.Fatalf("detected later: %+v", found)
	}
}

// The break continues when the network returns: the live incident is corrected, not duplicated.
func TestLateDataCorrectsStartWithoutRenotifying(t *testing.T) {
	before, outage := series(t0, 30*time.Minute, constant(5)), series(t0.Add(30*time.Minute), 90*time.Minute, constant(14))
	back := series(t0.Add(2*time.Hour), 15*time.Minute, constant(14))
	s, n := live(cold, State{}, append(append([]Sample{}, before...), back...), Health{OK: true})
	if n[Opened] != 1 || !s.Episode.Start.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("%v %+v", n, s.Episode)
	}
	eps, finalState := cold.Replay(append(append(append([]Sample{}, before...), back...), outage...))
	all, found := cold.Merge([]Episode{*s.Episode}, eps)
	if len(found) != 0 || len(all) != 1 || !all[0].Start.Equal(t0.Add(30*time.Minute)) || finalState.Cond != Active {
		t.Fatalf("all=%+v found=%+v final=%+v", all, found, finalState)
	}
}

func TestOwnOutageDoesNotNotifyCustomers(t *testing.T) {
	const devices = 1000
	outageStart, outageEnd := t0.Add(time.Minute), t0.Add(41*time.Minute)
	withHealth, withoutHealth := 0, 0
	for i := 0; i < devices; i++ {
		a := State{Cond: Normal, LastAt: t0, LastSeen: t0}
		b := a
		for now := outageStart; now.Before(outageEnd.Add(4 * time.Minute)); now = now.Add(time.Minute) {
			h := Health{}
			if !now.Before(outageEnd) {
				h = Health{OK: true, RecoveredAt: outageEnd}
			}
			var ks []NoticeKind
			a, ks = cold.Tick(a, now, h)
			withHealth += len(ks)
			b, ks = cold.Tick(b, now, Health{OK: true})
			withoutHealth += len(ks)
		}
	}
	if withHealth != 0 || withoutHealth != devices {
		t.Fatalf("with health %d, without health %d", withHealth, withoutHealth)
	}
	t.Logf("40 min of own outage, %d devices: %d false notices without this rule, %d with it", devices, withoutHealth, withHealth)
}

func TestGroupingByCause(t *testing.T) {
	var ps []Pendings
	for a := int64(1); a <= 25; a++ {
		for s := int64(0); s <= 4; s++ { // device + 4 sensors
			ps = append(ps, Pendings{OrgID: 1, AssetID: a, DeviceID: a, SensorID: s, Kind: DataLost, Episode: t0, Text: "x"})
		}
	}
	ps = append(ps, Pendings{OrgID: 2, AssetID: 99, DeviceID: 99, SensorID: 3, Kind: DataLost, Episode: t0, Text: "y"})
	n := Group(ps)
	if len(n) != 2 || len(n[0].Lines) != 25 || len(n[1].Lines) != 1 {
		t.Fatalf("%d notices", len(n))
	}
	t.Logf("%d signals → %d messages", len(ps), len(n))
}

func TestSilenceHoldsDeliveryNotDetection(t *testing.T) {
	ms := series(t0, 90*time.Minute, constant(12))
	s, n := live(cold, State{SilencedUntil: t0.Add(time.Hour)}, ms, Health{OK: true})
	if s.Episode == nil || !s.Episode.Start.Equal(t0) || n[Opened] != 0 || n[Reminder] != 1 || total(n) != 1 {
		t.Fatalf("%v %+v", n, s)
	}
}

func TestAcknowledgeStopsReminders(t *testing.T) {
	r := cold
	r.Remind = 30 * time.Minute
	_, unacked := live(r, State{}, series(t0, 3*time.Hour, constant(12)), Health{OK: true})
	s, _ := live(r, State{}, series(t0, 20*time.Minute, constant(12)), Health{OK: true})
	s.AckedBy = 7
	_, acked := live(r, s, series(t0.Add(20*time.Minute), 160*time.Minute, constant(12)), Health{OK: true})
	if unacked[Reminder] == 0 || acked[Reminder] != 0 {
		t.Fatalf("unacked %v, acked %v", unacked, acked)
	}
}

func TestClassification(t *testing.T) {
	for _, c := range []struct {
		lag     time.Duration
		cadence time.Duration
		want    Arrival
	}{
		{2 * time.Second, cadence, Live}, {-4 * time.Minute, cadence, Live}, {-6 * time.Minute, cadence, Quarantined},
		{6 * time.Minute, cadence, Late}, {20 * time.Minute, 10 * time.Minute, Live}, // parked device: slow cadence
		{140 * 24 * time.Hour, cadence, Late}, {19 * 365 * 24 * time.Hour, cadence, Quarantined}, // clock at 2007
	} {
		if got := Classify(t0, t0.Add(c.lag), c.cadence); got != c.want {
			t.Errorf("lag %v cadence %v: %v, expected %v", c.lag, c.cadence, got, c.want)
		}
	}
}

func TestFreshnessPerSample(t *testing.T) {
	fr := NewFreshness(t0, time.Minute)
	for d, want := range map[time.Duration]FreshState{time.Minute: UpToDate, 3 * time.Minute: Delayed, 6 * time.Minute: Lost} {
		if got := fr.At(t0.Add(d)); got != want {
			t.Errorf("at %v: %v", d, got)
		}
	}
}

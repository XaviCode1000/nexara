package contracts

import (
	"fmt"
	"sort"
	"time"
)

// Rule is configuration, not code. All durations are measured in device time,
// except LostAfter and Remind, which are measured in server time.
type Rule struct {
	ID         int64
	Min, Max   *float64
	Hysteresis float64       // how far it must return inside the range to count as recovered
	EnterFor   time.Duration // time outside before opening an incident
	ExitFor    time.Duration // time inside before closing it
	MaxGap     time.Duration // a larger gap breaks continuity
	LostAfter  time.Duration // no valid reading for this long = no data
	Remind     time.Duration // 0 = do not repeat
}

type Sample struct {
	At       time.Time // device time
	Received time.Time
	Value    float64
	Quality  Quality
}

type Condition string

const (
	Normal     Condition = "normal"
	Pending    Condition = "pending"    // out of range, not an incident yet
	Active     Condition = "active"     // incident open
	Recovering Condition = "recovering" // it has returned, not closed yet
)

type Origin string

const (
	SeenLive   Origin = "live"
	FoundLater Origin = "detected_later"
)

type Episode struct {
	Start   time.Time
	End     time.Time // zero = still open
	Extreme float64
	Origin  Origin
}

// State separates three things that are often mixed up: the measured condition, the lack of data
// and what a person has decided. "No data" never becomes "normal".
type State struct {
	Cond     Condition
	Since    time.Time // start of the current condition (device time)
	LastAt   time.Time // last valid reading
	LastSeen time.Time // reception of that reading
	LastBad  Quality   // reason if the last received sample was not valid
	NoData   bool
	Episode  *Episode

	AckedBy       int64
	SilencedUntil time.Time
	LastNotice    time.Time
	Held          bool // there was a notice that silence held back
}

type NoticeKind string

const (
	Opened    NoticeKind = "opened"
	Closed    NoticeKind = "closed"
	Reminder  NoticeKind = "reminder"
	DataLost  NoticeKind = "data_lost"
	DataBack  NoticeKind = "data_back"
	LaterFind NoticeKind = "detected_later"
)

func (r Rule) outside(v float64, recovering bool) bool {
	h := 0.0
	if recovering {
		h = r.Hysteresis
	}
	return r.Max != nil && v > *r.Max-h || r.Min != nil && v < *r.Min+h
}

func (r Rule) worse(a, b float64) float64 {
	if r.Max != nil && (a > *r.Max || b > *r.Max) {
		return max(a, b)
	}
	return min(a, b)
}

// Step applies a reading. It is pure: the live path and the late path use it the same way.
func (r Rule) Step(s State, m Sample) (State, []NoticeKind) {
	if s.Cond == "" {
		s.Cond = Normal
	}
	if m.Quality != Valid {
		s.LastBad = m.Quality // does not advance LastAt: the "no data" clock keeps running
		return s, nil
	}
	if !m.At.After(s.LastAt) {
		return s, nil // out of order: belongs to the late path
	}
	var out []NoticeKind
	if s.NoData {
		s.NoData = false
		out = append(out, DataBack)
	}
	if !s.LastAt.IsZero() && m.At.Sub(s.LastAt) > r.MaxGap {
		s.Since = m.At // what was not measured does not count as time outside or inside
	}
	s.LastAt, s.LastSeen, s.LastBad = m.At, m.Received, ""

	open := s.Cond == Active || s.Cond == Recovering
	if r.outside(m.Value, open) {
		switch s.Cond {
		case Normal:
			s.Cond, s.Since = Pending, m.At
		case Recovering:
			s.Cond = Active
		}
		if s.Cond == Pending && m.At.Sub(s.Since) >= r.EnterFor {
			s.Cond = Active
			s.Episode = &Episode{Start: s.Since, Extreme: m.Value, Origin: SeenLive}
			s.AckedBy, s.Held = 0, false
			out = append(out, Opened)
		}
		if s.Episode != nil && s.Cond == Active {
			e := *s.Episode
			e.Extreme = r.worse(e.Extreme, m.Value)
			s.Episode = &e
		}
		return s, out
	}
	switch s.Cond {
	case Pending:
		s.Cond = Normal
	case Active:
		s.Cond, s.Since = Recovering, m.At
	}
	if s.Cond == Recovering && m.At.Sub(s.Since) >= r.ExitFor {
		e := *s.Episode
		e.End = s.Since
		s.Cond, s.Episode = Normal, &e
		out = append(out, Closed)
	}
	return s, out
}

// Health tells whether our own ingestion is working. Without this, an outage of ours
// would look like every device in the fleet disconnecting at once.
type Health struct {
	OK          bool
	RecoveredAt time.Time
}

// Tick applies the passage of time. It is called with server time.
func (r Rule) Tick(s State, now time.Time, h Health) (State, []NoticeKind) {
	var out []NoticeKind
	if !h.OK {
		return s, nil
	}
	ref := s.LastSeen
	if h.RecoveredAt.After(ref) {
		ref = h.RecoveredAt // grace period for devices to reconnect
	}
	if !s.NoData && !s.LastSeen.IsZero() && now.Sub(ref) > r.LostAfter {
		s.NoData = true
		out = append(out, DataLost)
	}
	silenced := now.Before(s.SilencedUntil)
	if s.Cond == Active && !silenced && s.AckedBy == 0 {
		if s.Held || r.Remind > 0 && !s.LastNotice.IsZero() && now.Sub(s.LastNotice) >= r.Remind {
			out = append(out, Reminder)
			s.LastNotice, s.Held = now, false
		}
	}
	return s, out
}

// Notify decides whether a notice is sent now. Silence holds back delivery, never detection.
func Notify(s State, k NoticeKind, now time.Time) (State, bool) {
	if now.Before(s.SilencedUntil) {
		s.Held = s.Held || k == Opened
		return s, false
	}
	s.LastNotice = now
	return s, true
}

// Replay walks a complete range in measurement order and returns its episodes and the
// final state. It receives EVERYTHING stored for the range: late data and data that arrived live.
// Live state is a cache of this walk and can be replaced by its result.
func (r Rule) Replay(ms []Sample) ([]Episode, State) {
	ms = append([]Sample(nil), ms...)
	sort.SliceStable(ms, func(i, j int) bool { return ms[i].At.Before(ms[j].At) })
	var s State
	var eps []Episode
	for _, m := range ms {
		var ks []NoticeKind
		s, ks = r.Step(s, m)
		for _, k := range ks {
			if k == Closed {
				eps = append(eps, *s.Episode)
			}
		}
	}
	if s.Cond == Active || s.Cond == Recovering {
		eps = append(eps, *s.Episode)
	}
	return eps, s
}

// Merge reconciles what was recalculated with what has already been notified. Whatever overlaps an
// existing incident corrects it without notifying again; what nobody had seen comes out as "detected later".
func (r Rule) Merge(known, replayed []Episode) (all []Episode, found []Episode) {
	all = append([]Episode(nil), known...)
	for _, e := range replayed {
		i := r.findOverlap(all, e)
		if i < 0 {
			if !e.End.IsZero() {
				e.Origin = FoundLater // already finished: informs, does not urge
			}
			all, found = append(all, e), append(found, e)
			continue
		}
		all[i] = r.mergeEpisode(all[i], e)
	}
	return all, found
}

func (r Rule) findOverlap(all []Episode, e Episode) int {
	for i, k := range all {
		kEnd, eEnd := k.End, e.End
		if kEnd.IsZero() {
			kEnd = e.Start.Add(1 << 62)
		}
		if eEnd.IsZero() {
			eEnd = k.Start.Add(1 << 62)
		}
		if !e.Start.After(kEnd.Add(r.MaxGap)) && !k.Start.After(eEnd.Add(r.MaxGap)) {
			return i
		}
	}
	return -1
}

func (r Rule) mergeEpisode(k, e Episode) Episode {
	if e.Start.Before(k.Start) {
		k.Start = e.Start
	}
	if !k.End.IsZero() && e.End.After(k.End) {
		k.End = e.End
	}
	k.Extreme = r.worse(k.Extreme, e.Extreme)
	return k
}

// ---------- Notice grouping ----------

type Pendings struct {
	OrgID, AssetID, DeviceID, RuleID int64
	SensorID                         int64 // 0 = the device itself
	Kind                             NoticeKind
	Episode                          time.Time
	Text                             string
}

// Group turns the notices of a window into the messages a person receives.
//  1. If the device goes silent, its sensors do not notify separately.
//  2. Several assets of one organization with the same kind of notice are a single message.
func Group(ps []Pendings) []Notice {
	deviceDown := map[int64]bool{}
	for _, p := range ps {
		if p.Kind == DataLost && p.SensorID == 0 {
			deviceDown[p.DeviceID] = true
		}
	}
	type key struct {
		org  int64
		kind NoticeKind
	}
	idx := map[key]int{}
	var out []Notice
	for _, p := range ps {
		if p.Kind == DataLost && p.SensorID != 0 && deviceDown[p.DeviceID] {
			continue
		}
		k := key{p.OrgID, p.Kind}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, Notice{OrgID: p.OrgID, Kind: p.Kind})
		}
		out[i].Keys = append(out[i].Keys, fmt.Sprintf("%d/%d/%d/%d/%s", p.RuleID, p.AssetID, p.SensorID, p.Episode.Unix(), p.Kind))
		out[i].Lines = append(out[i].Lines, p.Text)
	}
	return out
}

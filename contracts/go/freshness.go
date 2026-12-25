package contracts

import "time"

// Arrival decides the path of a new record. Thresholds from docs/DECISIONS.md, CC-7.
type Arrival string

const (
	Live        Arrival = "live"
	Late        Arrival = "late"
	Quarantined Arrival = "quarantined" // impossible time: in the future or older than the device memory
)

const (
	clockTolerance = 5 * time.Minute
	maxAge         = 180 * 24 * time.Hour // an FMC130 stores about 146 days; older = broken clock
)

func Classify(deviceTime, received time.Time, cadence time.Duration) Arrival {
	lag := received.Sub(deviceTime)
	switch {
	case lag < -clockTolerance || lag > maxAge:
		return Quarantined
	case lag > max(clockTolerance, 3*cadence):
		return Late
	}
	return Live
}

// Freshness travels with every sample. The screen only compares these two times with the
// server time; it knows neither cadences nor thresholds, and it ages even without a network.
type Freshness struct {
	FreshUntil time.Time `json:"fresh_until"`
	LostAt     time.Time `json:"lost_at"`
}

type FreshState string

const (
	UpToDate FreshState = "up_to_date"
	Delayed  FreshState = "delayed"
	Lost     FreshState = "no_data"
)

func NewFreshness(observed time.Time, cadence time.Duration) Freshness {
	return Freshness{observed.Add(2 * cadence), observed.Add(max(clockTolerance, 3*cadence))}
}

func (f Freshness) At(serverNow time.Time) FreshState {
	switch {
	case serverNow.Before(f.FreshUntil):
		return UpToDate
	case serverNow.Before(f.LostAt):
		return Delayed
	}
	return Lost
}

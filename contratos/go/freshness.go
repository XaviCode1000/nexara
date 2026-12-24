package contratos

import "time"

// Arrival decide el camino de un registro nuevo. Umbrales de docs/DECISIONS.md, CC-7.
type Arrival string

const (
	Live        Arrival = "live"
	Late        Arrival = "late"
	Quarantined Arrival = "quarantined" // hora imposible: adelantada o más vieja que la memoria del equipo
)

const (
	clockTolerance = 5 * time.Minute
	maxAge         = 180 * 24 * time.Hour // un FMC130 guarda unos 146 días; más antiguo = reloj roto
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

// Freshness viaja con cada dato. La pantalla solo compara estas dos horas con la hora
// del servidor; no conoce cadencias ni umbrales, y envejece aunque no haya red.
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

package contratos

import (
	"fmt"
	"sort"
	"time"
)

// Rule es configuración, no código. Todas las duraciones se miden en hora del equipo,
// salvo LostAfter y Remind, que se miden en hora del servidor.
type Rule struct {
	ID         int64
	Min, Max   *float64
	Hysteresis float64       // cuánto hay que volver dentro del rango para darlo por recuperado
	EnterFor   time.Duration // tiempo fuera antes de abrir incidente
	ExitFor    time.Duration // tiempo dentro antes de cerrarlo
	MaxGap     time.Duration // un hueco mayor corta la continuidad
	LostAfter  time.Duration // sin lectura válida durante este tiempo = sin datos
	Remind     time.Duration // 0 = no repetir
}

type Sample struct {
	At       time.Time // hora del equipo
	Received time.Time
	Value    float64
	Quality  Quality
}

type Condition string

const (
	Normal     Condition = "normal"
	Pending    Condition = "pending"    // fuera de rango, aún no es incidente
	Active     Condition = "active"     // incidente abierto
	Recovering Condition = "recovering" // ha vuelto, aún no se cierra
)

type Origin string

const (
	SeenLive   Origin = "live"
	FoundLater Origin = "detected_later"
)

type Episode struct {
	Start   time.Time
	End     time.Time // cero = sigue abierto
	Extreme float64
	Origin  Origin
}

// State separa tres cosas que suelen mezclarse: la condición medida, la falta de datos
// y lo que ha decidido una persona. "Sin datos" nunca se convierte en "normal".
type State struct {
	Cond     Condition
	Since    time.Time // inicio de la condición actual (hora del equipo)
	LastAt   time.Time // última lectura válida
	LastSeen time.Time // recepción de esa lectura
	LastBad  Quality   // motivo si lo último recibido no era válido
	NoData   bool
	Episode  *Episode

	AckedBy       int64
	SilencedUntil time.Time
	LastNotice    time.Time
	Held          bool // hubo un aviso que el silencio retuvo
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

// Step aplica una lectura. Es pura: la usan igual el camino en vivo y el tardío.
func (r Rule) Step(s State, m Sample) (State, []NoticeKind) {
	if s.Cond == "" {
		s.Cond = Normal
	}
	if m.Quality != Valid {
		s.LastBad = m.Quality // no avanza LastAt: el reloj de "sin datos" sigue corriendo
		return s, nil
	}
	if !m.At.After(s.LastAt) {
		return s, nil // desordenada: pertenece al camino tardío
	}
	var out []NoticeKind
	if s.NoData {
		s.NoData = false
		out = append(out, DataBack)
	}
	if !s.LastAt.IsZero() && m.At.Sub(s.LastAt) > r.MaxGap {
		s.Since = m.At // lo que no se midió no cuenta como tiempo fuera ni dentro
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

// Health dice si nuestra propia ingestión funciona. Sin esto, una caída nuestra
// parecería la desconexión simultánea de toda la flota.
type Health struct {
	OK          bool
	RecoveredAt time.Time
}

// Tick aplica el paso del tiempo. Se llama con la hora del servidor.
func (r Rule) Tick(s State, now time.Time, h Health) (State, []NoticeKind) {
	var out []NoticeKind
	if !h.OK {
		return s, nil
	}
	ref := s.LastSeen
	if h.RecoveredAt.After(ref) {
		ref = h.RecoveredAt // margen para que los equipos reconecten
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

// Notify decide si un aviso sale ahora. El silencio retiene el envío, nunca la detección.
func Notify(s State, k NoticeKind, now time.Time) (State, bool) {
	if now.Before(s.SilencedUntil) {
		s.Held = s.Held || k == Opened
		return s, false
	}
	s.LastNotice = now
	return s, true
}

// Replay recorre un tramo ya completo en orden de medición y devuelve sus episodios y el
// estado final. Recibe TODO lo guardado del tramo: lo tardío y lo que llegó en vivo.
// El estado en vivo es una caché de este recorrido y se puede sustituir por su resultado.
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

// Merge concilia lo recalculado con lo ya avisado. Lo que solapa con un incidente existente
// lo corrige sin avisar otra vez; lo que nadie había visto sale como "detectado después".
func (r Rule) Merge(known, replayed []Episode) (all []Episode, found []Episode) {
	all = append([]Episode(nil), known...)
	for _, e := range replayed {
		hit := false
		for i, k := range all {
			kEnd, eEnd := k.End, e.End
			if kEnd.IsZero() {
				kEnd = e.Start.Add(1 << 62)
			}
			if eEnd.IsZero() {
				eEnd = k.Start.Add(1 << 62)
			}
			if !e.Start.After(kEnd.Add(r.MaxGap)) && !k.Start.After(eEnd.Add(r.MaxGap)) {
				if e.Start.Before(k.Start) {
					all[i].Start = e.Start
				}
				if !k.End.IsZero() && e.End.After(k.End) {
					all[i].End = e.End
				}
				all[i].Extreme = r.worse(k.Extreme, e.Extreme)
				hit = true
				break
			}
		}
		if !hit {
			if !e.End.IsZero() {
				e.Origin = FoundLater // ya terminó: informa, no urge
			}
			all, found = append(all, e), append(found, e)
		}
	}
	return all, found
}

// ---------- Agrupación de avisos ----------

type Pendings struct {
	OrgID, AssetID, DeviceID, RuleID int64
	SensorID                         int64 // 0 = el propio equipo
	Kind                             NoticeKind
	Episode                          time.Time
	Text                             string
}

// Group convierte los avisos de una ventana en los mensajes que recibe una persona.
//  1. Si calla el equipo, sus sensores no avisan por separado.
//  2. Varios activos de una organización con el mismo tipo de aviso son un solo mensaje.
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

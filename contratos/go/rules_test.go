package contratos

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

const cad = 30 * time.Second

func f(v float64) *float64 { return &v }

// Regla de frío 2–8 °C tal como saldría de fábrica.
var cold = Rule{ID: 1, Min: f(2), Max: f(8), Hysteresis: 0.5, EnterFor: 10 * time.Minute, ExitFor: 10 * time.Minute,
	MaxGap: 2 * cad, LostAfter: 5 * time.Minute, Remind: 0}

func series(from time.Time, d time.Duration, v func(i int) float64) (out []Sample) {
	for i := 0; i < int(d/cad); i++ {
		at := from.Add(time.Duration(i) * cad)
		out = append(out, Sample{At: at, Received: at.Add(2 * time.Second), Value: v(i), Quality: Valid})
	}
	return
}
func konst(v float64) func(int) float64 { return func(int) float64 { return v } }

// live simula el camino en vivo con un latido por minuto y cuenta los avisos que salen.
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

func TestPuertaAbiertaTresMinutosNoAvisa(t *testing.T) {
	ms := append(series(t0, 20*time.Minute, konst(5)), series(t0.Add(20*time.Minute), 3*time.Minute, konst(12))...)
	ms = append(ms, series(t0.Add(23*time.Minute), 20*time.Minute, konst(5))...)
	if _, n := live(cold, State{}, ms, Health{OK: true}); total(n) != 0 {
		t.Fatalf("avisos: %v", n)
	}
}

func TestExcursionDeTresHorasDosAvisos(t *testing.T) {
	ms := append(series(t0, 20*time.Minute, konst(5)), series(t0.Add(20*time.Minute), 3*time.Hour, konst(12))...)
	ms = append(ms, series(t0.Add(200*time.Minute), 30*time.Minute, konst(5))...)
	fuera := 0
	for _, m := range ms {
		if m.Value > 8 {
			fuera++
		}
	}
	s, n := live(cold, State{}, ms, Health{OK: true})
	if n[Opened] != 1 || n[Closed] != 1 || total(n) != 2 {
		t.Fatalf("avisos: %v", n)
	}
	if !s.Episode.Start.Equal(t0.Add(20*time.Minute)) || s.Episode.Extreme != 12 {
		t.Fatalf("episodio: %+v", s.Episode)
	}
	t.Logf("%d lecturas fuera de rango: 2 avisos; con un aviso por mensaje serían %d", fuera, fuera)
}

func TestOscilacionEnElLimiteUnSoloIncidente(t *testing.T) {
	ms := append(series(t0, 15*time.Minute, konst(8.2)), series(t0.Add(15*time.Minute), 2*time.Hour, func(i int) float64 { return 8 + []float64{0.2, -0.2}[i%2] })...)
	if _, n := live(cold, State{}, ms, Health{OK: true}); n[Opened] != 1 || total(n) != 1 {
		t.Fatalf("avisos: %v", n)
	}
}

// Ciclo lento: 15 min a 8,2 °C y 15 min a 7,8 °C. ExitFor no basta; hace falta histéresis.
func TestCicloLentoAlrededorDelLimite(t *testing.T) {
	ms := series(t0, 4*time.Hour, func(i int) float64 { return 8 + []float64{0.2, -0.2}[i/30%2] })
	sin := cold
	sin.Hysteresis = 0
	_, a := live(sin, State{}, ms, Health{OK: true})
	_, b := live(cold, State{}, ms, Health{OK: true})
	if total(b) != 1 || total(a) <= 1 {
		t.Fatalf("sin histéresis %v, con histéresis %v", a, b)
	}
	t.Logf("4 h alrededor del límite: %d avisos sin histéresis, %d con ella", total(a), total(b))
}

func TestHuecoNoCuentaComoTiempoFuera(t *testing.T) {
	ms := []Sample{{At: t0, Received: t0, Value: 12, Quality: Valid}, {At: t0.Add(30 * time.Minute), Received: t0.Add(30 * time.Minute), Value: 12, Quality: Valid}}
	s, n := live(cold, State{}, ms, Health{OK: true})
	if n[Opened] != 0 || s.Cond != Pending {
		t.Fatalf("dos lecturas separadas 30 min no prueban 30 min fuera: %v %+v", n, s)
	}
}

func TestErrorDelSensorNoEsNormal(t *testing.T) {
	ms := series(t0, 10*time.Minute, konst(5))
	for _, m := range series(t0.Add(10*time.Minute), 10*time.Minute, konst(0)) {
		m.Quality = SensorError
		ms = append(ms, m)
	}
	s, n := live(cold, State{}, ms, Health{OK: true})
	if !s.NoData || s.LastBad != SensorError || n[DataLost] != 1 {
		t.Fatalf("%v %+v", n, s)
	}
}

// Corte de 2 h; la rotura empieza y termina dentro del corte. El equipo envía primero lo más nuevo.
func TestRoturaDuranteElCorteSeDetectaDespues(t *testing.T) {
	antes := series(t0, 30*time.Minute, konst(5))
	corte := append(series(t0.Add(30*time.Minute), 40*time.Minute, konst(5)), series(t0.Add(70*time.Minute), 45*time.Minute, konst(14))...)
	corte = append(corte, series(t0.Add(115*time.Minute), 35*time.Minute, konst(5))...)
	vuelta := series(t0.Add(150*time.Minute), 20*time.Minute, konst(5))
	s, n := live(cold, State{}, append(append([]Sample{}, antes...), vuelta...), Health{OK: true})
	if n[Opened] != 0 || n[DataLost] != 1 || n[DataBack] != 1 {
		t.Fatalf("en vivo: %v", n)
	}
	todo := append(append([]Sample{}, antes...), vuelta...)
	for i := len(corte) - 1; i >= 0; i-- { // orden inverso
		m := corte[i]
		m.Received = t0.Add(151 * time.Minute)
		if Classify(m.At, m.Received, cad) == Live {
			continue
		}
		if s2, ks := cold.Step(s, m); len(ks) != 0 || s2.Cond != s.Cond {
			t.Fatal("un dato tardío alteró el estado en vivo")
		}
		todo = append(todo, m)
	}
	eps, _ := cold.Replay(todo)
	_, found := cold.Merge(nil, eps)
	if len(found) != 1 || found[0].Origin != FoundLater || !found[0].Start.Equal(t0.Add(70*time.Minute)) || !found[0].End.Equal(t0.Add(115*time.Minute)) {
		t.Fatalf("detectado después: %+v", found)
	}
}

// La rotura sigue cuando vuelve la red: el incidente en vivo se corrige, no se duplica.
func TestLoTardioCorrigeElInicioSinAvisarOtraVez(t *testing.T) {
	antes, corte := series(t0, 30*time.Minute, konst(5)), series(t0.Add(30*time.Minute), 90*time.Minute, konst(14))
	vuelta := series(t0.Add(2*time.Hour), 15*time.Minute, konst(14))
	s, n := live(cold, State{}, append(append([]Sample{}, antes...), vuelta...), Health{OK: true})
	if n[Opened] != 1 || !s.Episode.Start.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("%v %+v", n, s.Episode)
	}
	eps, fin := cold.Replay(append(append(append([]Sample{}, antes...), vuelta...), corte...))
	all, found := cold.Merge([]Episode{*s.Episode}, eps)
	if len(found) != 0 || len(all) != 1 || !all[0].Start.Equal(t0.Add(30*time.Minute)) || fin.Cond != Active {
		t.Fatalf("all=%+v found=%+v fin=%+v", all, found, fin)
	}
}

func TestCaidaPropiaNoAvisaALosClientes(t *testing.T) {
	const equipos = 1000
	caida, vuelta := t0.Add(time.Minute), t0.Add(41*time.Minute)
	conSalud, sinSalud := 0, 0
	for i := 0; i < equipos; i++ {
		a := State{Cond: Normal, LastAt: t0, LastSeen: t0}
		b := a
		for now := caida; now.Before(vuelta.Add(4 * time.Minute)); now = now.Add(time.Minute) {
			h := Health{}
			if !now.Before(vuelta) {
				h = Health{OK: true, RecoveredAt: vuelta}
			}
			var ks []NoticeKind
			a, ks = cold.Tick(a, now, h)
			conSalud += len(ks)
			b, ks = cold.Tick(b, now, Health{OK: true})
			sinSalud += len(ks)
		}
	}
	if conSalud != 0 || sinSalud != equipos {
		t.Fatalf("con salud %d, sin salud %d", conSalud, sinSalud)
	}
	t.Logf("40 min de caída propia, %d equipos: %d avisos falsos sin esta regla, %d con ella", equipos, sinSalud, conSalud)
}

func TestAgrupacionPorCausa(t *testing.T) {
	var ps []Pendings
	for a := int64(1); a <= 25; a++ {
		for s := int64(0); s <= 4; s++ { // equipo + 4 sensores
			ps = append(ps, Pendings{OrgID: 1, AssetID: a, DeviceID: a, SensorID: s, Kind: DataLost, Episode: t0, Text: "x"})
		}
	}
	ps = append(ps, Pendings{OrgID: 2, AssetID: 99, DeviceID: 99, SensorID: 3, Kind: DataLost, Episode: t0, Text: "y"})
	n := Group(ps)
	if len(n) != 2 || len(n[0].Lines) != 25 || len(n[1].Lines) != 1 {
		t.Fatalf("%d avisos", len(n))
	}
	t.Logf("%d señales → %d mensajes", len(ps), len(n))
}

func TestSilencioRetieneElEnvioNoLaDeteccion(t *testing.T) {
	ms := series(t0, 90*time.Minute, konst(12))
	s, n := live(cold, State{SilencedUntil: t0.Add(time.Hour)}, ms, Health{OK: true})
	if s.Episode == nil || !s.Episode.Start.Equal(t0) || n[Opened] != 0 || n[Reminder] != 1 || total(n) != 1 {
		t.Fatalf("%v %+v", n, s)
	}
}

func TestReconocerDetieneLosRecordatorios(t *testing.T) {
	r := cold
	r.Remind = 30 * time.Minute
	_, sin := live(r, State{}, series(t0, 3*time.Hour, konst(12)), Health{OK: true})
	s, _ := live(r, State{}, series(t0, 20*time.Minute, konst(12)), Health{OK: true})
	s.AckedBy = 7
	_, con := live(r, s, series(t0.Add(20*time.Minute), 160*time.Minute, konst(12)), Health{OK: true})
	if sin[Reminder] == 0 || con[Reminder] != 0 {
		t.Fatalf("sin reconocer %v, reconocido %v", sin, con)
	}
}

func TestClasificacion(t *testing.T) {
	for _, c := range []struct {
		lag  time.Duration
		cad  time.Duration
		want Arrival
	}{
		{2 * time.Second, cad, Live}, {-4 * time.Minute, cad, Live}, {-6 * time.Minute, cad, Quarantined},
		{6 * time.Minute, cad, Late}, {20 * time.Minute, 10 * time.Minute, Live}, // equipo aparcado: cadencia lenta
		{140 * 24 * time.Hour, cad, Late}, {19 * 365 * 24 * time.Hour, cad, Quarantined}, // reloj a 2007
	} {
		if got := Classify(t0, t0.Add(c.lag), c.cad); got != c.want {
			t.Errorf("lag %v cadencia %v: %v, se esperaba %v", c.lag, c.cad, got, c.want)
		}
	}
}

func TestFrescuraPorDato(t *testing.T) {
	fr := NewFreshness(t0, time.Minute)
	for d, want := range map[time.Duration]FreshState{time.Minute: UpToDate, 3 * time.Minute: Delayed, 6 * time.Minute: Lost} {
		if got := fr.At(t0.Add(d)); got != want {
			t.Errorf("a los %v: %v", d, got)
		}
	}
}

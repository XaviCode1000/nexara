package pg

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "contratos"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Simulador que se comporta como un GPS: si no recibe el ACK correcto, cierra,
// reconecta y reenvía los MISMOS bytes. Eso es lo que falta confirmar con hardware (S-06).
type gps struct {
	addr, imei string
	c          net.Conn
	acked      atomic.Int64
	resent     atomic.Int64
}

func crc(b []byte) (c uint16) {
	for _, x := range b {
		c ^= uint16(x)
		for i := 0; i < 8; i++ {
			if c&1 != 0 {
				c = c>>1 ^ 0xA001
			} else {
				c >>= 1
			}
		}
	}
	return
}

func record(at time.Time, tempCenti int16) []byte {
	b := binary.BigEndian.AppendUint64(nil, uint64(at.UnixMilli()))
	b = append(b, 0)
	b = binary.BigEndian.AppendUint32(b, 31852000)
	b = binary.BigEndian.AppendUint32(b, 367201000)
	b = append(b, 0, 100, 0, 90, 10, 0, 60, 0, 0, 0, 1, 0, 0, 0, 1) // …satélites 10, 60 km/h, 1 IO de 2 bytes
	b = binary.BigEndian.AppendUint16(b, 10800)
	b = binary.BigEndian.AppendUint16(b, uint16(tempCenti))
	return append(b, 0, 0, 0, 0, 0, 0)
}

func packet(rs ...[]byte) []byte {
	body := []byte{0x8E, byte(len(rs))}
	for _, r := range rs {
		body = append(body, r...)
	}
	body = append(body, byte(len(rs)))
	p := append(make([]byte, 4), binary.BigEndian.AppendUint32(nil, uint32(len(body)))...)
	p = append(p, body...)
	return binary.BigEndian.AppendUint32(p, uint32(crc(body)))
}

var errRejected = errors.New("0x00")

func (g *gps) login() error {
	c, err := net.DialTimeout("tcp", g.addr, time.Second)
	if err != nil {
		return err
	}
	c.Write(append([]byte{0, 15}, g.imei...))
	c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var r [1]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		c.Close()
		return err
	}
	if r[0] != 1 {
		c.Close()
		return errRejected
	}
	g.c = c
	return nil
}

func (g *gps) try(p []byte) bool {
	if g.c == nil && g.login() != nil {
		return false
	}
	g.c.Write(p)
	g.c.SetReadDeadline(time.Now().Add(3 * time.Second))
	var a [4]byte
	if _, err := io.ReadFull(g.c, a[:]); err != nil || int(binary.BigEndian.Uint32(a[:])) != int(p[9]) {
		g.c.Close()
		g.c = nil
		return false
	}
	g.acked.Add(int64(p[9]))
	return true
}

func (g *gps) send(t *testing.T, p []byte) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if g.try(p) {
			return
		}
		g.resent.Add(1)
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("sin ACK tras 200 intentos")
}

type clock struct{}

func (clock) Now() time.Time { return time.Now().UTC() }

type env struct {
	st   Store
	adm  *pgxpool.Pool // superusuario: prepara y comprueba; la ingestión usa app_ingest
	addr string
}

func setup(t *testing.T) *env {
	dsn := os.Getenv("PG_DSN")
	if dsn == "" {
		t.Skip("PG_DSN sin definir")
	}
	exec.Command("sh", "-c", os.Getenv("PG_CTL")+" status || "+os.Getenv("PG_CTL")+" start").Run() // un fallo anterior pudo dejarla parada
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	sql := `alter table seg.paquete_crudo drop constraint if exists rota;
		truncate seg.paquete_crudo, seg.registro, seg.cuarentena, seg.sin_vinculo, posicion, lectura, estado_lectura, estado_posicion, seg.imei_desconocido, seg.ranura, seg.montaje_equipo, seg.montaje_sensor;
		delete from seg.sensor; delete from seg.equipo;
		insert into seg.equipo(imei) select '35630704244' || lpad(g::text, 4, '0') from generate_series(1, 200) g;
		insert into seg.sensor(mac, org_id) select m, (select id from seg.org where nombre = 'Y') from unnest(array['7CD9F4000001', '7CD9F4000002']) m;
		insert into seg.montaje_equipo select e.id, a.id, tstzrange('2026-12-01', null) from seg.equipo e, activo a where e.imei = '356307042440001' and a.nombre = 'act-X';
		insert into seg.montaje_sensor select s.id, a.id, tstzrange('2026-12-01', null) from seg.sensor s, activo a where a.nombre = 'act-Y';`
	if _, err := pool.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	(&env{adm: pool}).particiones(t)
	ing, err := pgxpool.New(ctx, strings.Replace(dsn, "user=postgres", "user=app_ingest", 1))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{st: Store{ing}, adm: pool}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	e.addr = l.Addr().String()
	in := Ingest{Devices: e.st, Raw: e.st, Clock: clock{}, MaxFrame: 1300, SaveFor: 2 * time.Second, Idle: 30 * time.Second,
		OnEvent: func(string, string) {}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go in.Handle(ctx, c)
		}
	}()
	t.Cleanup(func() { l.Close(); pool.Close(); ing.Close() })
	return e
}

func (e *env) drain(t *testing.T) (r SaveResult) {
	t.Helper()
	for {
		ok, x, err := e.st.ProcessNext(context.Background(), Codec8E{})
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return r
		}
		r.New, r.Duplicate, r.Quarantined = r.New+x.New, r.Duplicate+x.Duplicate, r.Quarantined+x.Quarantined
	}
}

func (e *env) count(t *testing.T, q string, args ...any) (n int) {
	t.Helper()
	var err error
	for i := 0; i < 50; i++ {
		if err = e.adm.QueryRow(context.Background(), q, args...).Scan(&n); err == nil {
			return n
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(err)
	return
}

func (e *env) particiones(t *testing.T) {
	t.Helper()
	if _, err := e.adm.Exec(context.Background(), `set role app_owner; select seg.asegurar_particiones((now() at time zone 'UTC')::date); reset role`); err != nil {
		t.Fatal(err)
	}
}

func pgctl(t *testing.T, args string) {
	t.Helper()
	if out, err := exec.Command("sh", "-c", os.Getenv("PG_CTL")+" "+args).CombinedOutput(); err != nil {
		t.Fatalf("%s: %s", err, out)
	}
}

const imei1 = "356307042440001"

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

// Los dos fallos con los que Traccar confirmó datos que no guardó (evidencias/2026-12-23/resultados_pruebas.md).
func TestBaseParada(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	t1 := now().Add(-time.Minute)
	g.send(t, packet(record(t1, 450)))
	pgctl(t, "-m fast stop")
	done := make(chan bool)
	go func() { g.send(t, packet(record(t1.Add(10*time.Second), 460))); done <- true }()
	time.Sleep(3 * time.Second)
	if g.acked.Load() != 1 {
		t.Fatal("ACK con la base parada")
	}
	pgctl(t, "start")
	<-done
	g.send(t, packet(record(t1.Add(20*time.Second), 470)))
	r := e.drain(t)
	if r.New != 3 || g.acked.Load() != 3 {
		t.Fatalf("%+v, confirmados %d", r, g.acked.Load())
	}
	t.Logf("3 de 3 guardados y confirmados; %d reintentos durante la caída", g.resent.Load())
}

func TestBaseRechazaEscritura(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	g := &gps{addr: e.addr, imei: imei1}
	t1 := now().Add(-time.Minute)
	g.send(t, packet(record(t1, 450)))
	e.adm.Exec(ctx, `alter table seg.paquete_crudo add constraint rota check (false) not valid`)
	if g.try(packet(record(t1.Add(10*time.Second), 460))) {
		t.Fatal("ACK de un registro rechazado por la base")
	}
	e.adm.Exec(ctx, `alter table seg.paquete_crudo drop constraint rota`)
	g.send(t, packet(record(t1.Add(10*time.Second), 460)))
	g.send(t, packet(record(t1.Add(20*time.Second), 470)))
	if r := e.drain(t); r.New != 3 {
		t.Fatalf("%+v", r)
	}
}

func TestAckPerdidoNoDuplica(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	p := packet(record(now(), 450))
	if g.login() != nil {
		t.Fatal()
	}
	g.c.Write(p)
	g.c.Close() // no lee el ACK
	g.c = nil
	for e.count(t, `select count(*) from seg.paquete_crudo`) < 1 {
		time.Sleep(20 * time.Millisecond)
	}
	g.send(t, p)
	g.send(t, packet(record(now().Add(-10*time.Second), 440), p[10:len(p)-5])) // reagrupado en otra trama
	r := e.drain(t)
	if r.New != 2 || r.Duplicate != 2 || e.count(t, `select count(*) from seg.paquete_crudo`) != 3 {
		t.Fatalf("%+v", r)
	}
}

// Mata PostgreSQL con kill -9 mientras 60 equipos envían. Nada confirmado puede faltar.
func TestMuerteSubitaConCarga(t *testing.T) {
	e := setup(t)
	const devices, each = 60, 40
	base := now().Add(-time.Hour)
	var wg sync.WaitGroup
	gs := make([]*gps, devices)
	for i := range gs {
		gs[i] = &gps{addr: e.addr, imei: "35630704244" + strings.Repeat("0", 4-len(itoa(i+1))) + itoa(i+1)}
		wg.Add(1)
		go func(g *gps) {
			defer wg.Done()
			for k := 0; k < each; k++ {
				g.send(t, packet(record(base.Add(time.Duration(k)*30*time.Second), 450)))
				time.Sleep(20 * time.Millisecond)
			}
		}(gs[i])
	}
	time.Sleep(400 * time.Millisecond)
	pgctl(t, "-m immediate stop")
	time.Sleep(time.Second)
	pgctl(t, "start")
	wg.Wait()
	acked, resent := 0, 0
	for _, g := range gs {
		acked, resent = acked+int(g.acked.Load()), resent+int(g.resent.Load())
	}
	r := e.drain(t)
	n := e.count(t, `select count(*) from seg.registro`)
	if acked != devices*each || n != acked {
		t.Fatalf("confirmados %d, guardados %d", acked, n)
	}
	t.Logf("%d confirmados = %d guardados; %d reenvíos, %d duplicados descartados", acked, n, resent, r.Duplicate)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func TestImeiDesconocidoYBaseCaidaSonDistintos(t *testing.T) {
	e := setup(t)
	if err := (&gps{addr: e.addr, imei: "999999999999999"}).login(); !errors.Is(err, errRejected) {
		t.Fatal("desconocido debe recibir 0x00:", err)
	}
	if e.count(t, `select count(*) from seg.imei_desconocido`) != 1 || e.count(t, `select count(*) from seg.paquete_crudo`) != 0 {
		t.Fatal("solo se guarda el intento")
	}
	pgctl(t, "-m fast stop")
	err := (&gps{addr: e.addr, imei: imei1}).login()
	pgctl(t, "start")
	if err == nil || errors.Is(err, errRejected) {
		t.Fatal("con la base caída debe callar, no rechazar:", err)
	}
}

func TestTramaCorruptaSinAckYNoDecodificableConAck(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	p := packet(record(now(), 450))
	bad := append([]byte(nil), p...)
	bad[20] ^= 0xFF
	if g.try(bad) {
		t.Fatal("ACK de una trama con CRC incorrecto")
	}
	raro := append([]byte{0, 0, 0, 0, 0, 0, 0, 5}, 0x77, 1, 9, 9, 1)
	raro = binary.BigEndian.AppendUint32(raro, uint32(crc(raro[8:])))
	g.send(t, raro)
	g.send(t, p)
	if r := e.drain(t); r.New != 1 {
		t.Fatalf("un códec desconocido bloqueó lo demás: %+v", r)
	}
	if e.count(t, `select count(*) from seg.paquete_crudo where error is not null`) != 1 {
		t.Fatal("no quedó marcado para revisión")
	}
}

// Vuelve la red: primero llega lo nuevo, luego 2 h de histórico en orden inverso.
func TestLoViejoNoPisaElEstado(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.adm.Exec(ctx, `insert into seg.ranura select e.id, 1, s.id, tstzrange('2026-12-01', null) from seg.equipo e, seg.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1)
	g := &gps{addr: e.addr, imei: imei1}
	n := now()
	g.send(t, packet(record(n, 500)))
	for i := 1; i <= 24; i++ {
		var rs [][]byte
		for k := 0; k < 10; k++ {
			rs = append(rs, record(n.Add(-time.Duration((i-1)*10+k+1)*30*time.Second), 1400))
		}
		g.send(t, packet(rs...))
	}
	g.send(t, packet(record(n.Add(10*time.Minute), 9900))) // reloj adelantado
	g.send(t, packet(record(n.Add(time.Second), 25000)))   // el sensor falla después
	r := e.drain(t)
	if r.New != 242 || r.Quarantined != 1 {
		t.Fatalf("%+v", r)
	}
	if e.count(t, `select count(*) from estado_lectura where valor = 5 and hora = $1 and ultima_calidad = 'sensor_error' and ultimo_intento = $2`, n, n.Add(time.Second)) != 1 {
		t.Fatal("el estado debe conservar el último valor válido con su hora y, aparte, que ahora falla")
	}
	if e.count(t, `select count(*) from lectura`) != 242 || e.count(t, `select count(*) from seg.registro where llegada = 'late'`) == 0 {
		t.Fatal("histórico incompleto")
	}
}

// Ponerse al día tras una caída: 20.000 registros en tramas de 10, un solo proceso y 1 lectura por registro.
func TestRitmoDePuestaAlDia(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.adm.Exec(ctx, `insert into seg.ranura select e.id, 1, s.id, tstzrange('2026-12-01', null) from seg.equipo e, seg.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1)
	id, _ := e.st.Lookup(ctx, imei1)
	base := now().AddDate(0, 0, -8) // relativa: con fecha fija, la prueba caducaría a los 180 días
	t0 := time.Now()
	for i := 0; i < 2000; i++ {
		var rs [][]byte
		for k := 0; k < 10; k++ {
			rs = append(rs, record(base.Add(time.Duration(i*10+k)*30*time.Second), 450))
		}
		if _, err := e.st.SavePacket(ctx, RawPacket{DeviceID: id, Protocol: "codec8e", Records: 10, Bytes: packet(rs...), ReceivedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	t1 := time.Now()
	if r := e.drain(t); r.New != 20000 {
		t.Fatalf("%+v", r)
	}
	t.Logf("guardar crudo: %.0f registros/s; decodificar: %.0f registros/s", 20000/t1.Sub(t0).Seconds(), 20000/time.Since(t1).Seconds())
}

// Un reloj a 2007 (vuelta del contador GPS) o a 2040 no puede atascar la cola ni perder el resto de la trama.
func TestFechaAbsurdaNoBloqueaLaCola(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	g.send(t, packet(record(time.Date(2007, 5, 8, 0, 0, 0, 0, time.UTC), 450), record(now(), 460), record(time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC), 470)))
	g.send(t, packet(record(now().Add(-10*time.Second), 480)))
	r := e.drain(t)
	if r.New != 2 || r.Quarantined != 2 || e.count(t, `select count(*) from seg.cuarentena`) != 2 {
		t.Fatalf("%+v", r)
	}
	// Fallo permanente al guardar (falta la partición): se aparta el paquete y la cola sigue.
	viejo := now().AddDate(0, 0, -60)
	if _, err := e.adm.Exec(context.Background(), `drop table seg.registro_`+viejo.Format("2006_01")); err != nil {
		t.Fatal(err)
	}
	g.send(t, packet(record(viejo, 450)))
	g.send(t, packet(record(now().Add(-20*time.Second), 490)))
	if r = e.drain(t); r.New != 1 || e.count(t, `select count(*) from seg.paquete_crudo where error is not null`) != 1 {
		t.Fatalf("%+v", r)
	}
	// Creada la partición, el mismo paquete se recupera desde el crudo: apartado no es perdido.
	e.particiones(t)
	e.adm.Exec(context.Background(), `update seg.paquete_crudo set decodificado = null, error = null where error is not null`)
	if r = e.drain(t); r.New != 1 || e.count(t, `select count(*) from seg.registro where llegada = 'late' and hora < now() - interval '59 days'`) != 1 {
		t.Fatalf("un GPS que vuelve tras 60 días sin red: %+v", r)
	}
}

// Tractor y remolque aparcados juntos: dos GPS oyen el mismo sensor. Las dos lecturas quedan con su
// procedencia, hay un solo estado y la posición de cada camión no se mezcla con la del sensor.
func TestDosGpsOyenElMismoSensor(t *testing.T) {
	e := setup(t)
	const imei2 = "356307042440002"
	link := func(imei string) {
		if _, err := e.adm.Exec(context.Background(), `insert into seg.ranura select e.id, 1, s.id, tstzrange('2026-12-01', null) from seg.equipo e, seg.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei); err != nil {
			t.Fatal(err)
		}
	}
	link(imei1)
	link(imei2)
	h := now()
	(&gps{addr: e.addr, imei: imei2}).send(t, packet(record(h, 520)))
	(&gps{addr: e.addr, imei: imei1}).send(t, packet(record(h.Add(-10*time.Second), 480)))
	e.drain(t)
	if e.count(t, `select count(distinct equipo_id) from lectura`) != 2 || e.count(t, `select count(*) from estado_lectura`) != 1 ||
		e.count(t, `select count(*) from estado_lectura where valor = 5.2::real`) != 1 {
		t.Fatal("la segunda escucha borró la primera o duplicó el estado")
	}
}

// Un sensor instalado y no dado de alta: no se pierde ni se atribuye a nadie, y al vincularlo se recupera.
func TestRanuraSinVinculoSeRecupera(t *testing.T) {
	e := setup(t)
	g := &gps{addr: e.addr, imei: imei1}
	g.send(t, packet(record(now().Add(-time.Minute), 500), record(now(), 510)))
	e.drain(t)
	if e.count(t, `select count(*) from lectura`) != 0 || e.count(t, `select veces from seg.sin_vinculo where ranura = 1`) != 2 {
		t.Fatal("la lectura sin dueño se perdió en silencio o se atribuyó a alguien")
	}
	if _, err := e.adm.Exec(context.Background(), `insert into seg.ranura select e.id, 1, s.id, tstzrange('2026-12-01', null) from seg.equipo e, seg.sensor s where e.imei = $1 and s.mac = '7CD9F4000001'`, imei1); err != nil {
		t.Fatal(err)
	}
	e.count(t, `select seg.recuperar_sin_vinculo((select id from seg.equipo where imei = $1), 1::smallint)`, imei1)
	e.drain(t)
	if e.count(t, `select count(*) from lectura`) != 2 || e.count(t, `select count(*) from seg.sin_vinculo`) != 0 || e.count(t, `select count(*) from posicion`) != 2 {
		t.Fatal("no se recuperó desde el crudo")
	}
}

// Se cambia el sensor de la ranura 1 a mediodía. Lo que llegue tarde va al sensor de su hora.
func TestCambioDeSensorEnLaMismaRanura(t *testing.T) {
	e := setup(t)
	corte := now().Add(-time.Hour)
	for m, v := range map[string][2]any{"7CD9F4000001": {"2026-12-01", corte}, "7CD9F4000002": {corte, nil}} {
		if _, err := e.adm.Exec(context.Background(), `insert into seg.ranura select e.id, 1, s.id, tstzrange($3::timestamptz, $4::timestamptz) from seg.equipo e, seg.sensor s where e.imei = $1 and s.mac = $2`, imei1, m, ts(v[0]), ts(v[1])); err != nil {
			t.Fatal(err)
		}
	}
	g := &gps{addr: e.addr, imei: imei1}
	g.send(t, packet(record(now(), 500), record(corte.Add(-time.Minute), 1400)))
	e.drain(t)
	q := `select count(*) from lectura l join seg.sensor s on s.id = l.sensor_id where s.mac = $1 and l.valor = $2`
	if e.count(t, q, "7CD9F4000001", 14.0) != 1 || e.count(t, q, "7CD9F4000002", 5.0) != 1 || e.count(t, `select count(*) from lectura`) != 2 {
		t.Fatal("lectura atribuida al sensor equivocado")
	}
	if e.count(t, `select count(*) from posicion p join activo a on a.id = p.activo_id where a.nombre = 'act-Y'`) != 0 {
		t.Fatal("la posición del camión de X se filtró al remolque de Y")
	}
}

func ts(v any) *time.Time {
	switch x := v.(type) {
	case time.Time:
		return &x
	case string:
		p, _ := time.Parse(time.DateOnly, x)
		return &p
	}
	return nil
}

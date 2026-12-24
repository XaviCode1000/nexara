# /// script
# requires-python = ">=3.12"
# dependencies = ["psycopg[binary]>=3.2"]
# ///
"""Mide tamaño por fila, idempotencia, RLS y retención con tramas Codec 8E sintéticas.

Uso: uv run pg_medicion.py <dsn>. Máquina de prueba: 2 CPU, ~2 GB de RAM. Cifras orientativas.
"""
import functools, hashlib, json, random, sys, time
from datetime import datetime, timedelta, timezone
import psycopg
from teltonika_codec8e import packet, typical_record

print = functools.partial(print, flush=True)  # progreso visible
random.seed(7)
N_DEV, N_SENS, PER_PKT, STEP = 100, 4, 5, 60          # 100 equipos, 4 sensores, 5 registros/trama, 1/min
START = datetime(2026, 10, 5, tzinfo=timezone.utc); MINUTES = 2000
c = psycopg.connect(sys.argv[1], autocommit=True)
c.execute(open("pg_modelo.sql").read())


def rows():
    for dev in range(1, N_DEV + 1):
        lon, lat = 3 + dev / 100, 36 - dev / 50
        for m in range(0, MINUTES, PER_PKT):
            recs = []
            for k in range(PER_PKT):
                t = START + timedelta(minutes=m + k); lon += random.uniform(-.003, .003); lat += random.uniform(-.003, .003)
                recs.append((t, lon, lat, typical_record(int(t.timestamp() * 1000), lon, lat, N_SENS, speed=random.randint(0, 90), angle=random.randint(0, 359))))
            yield dev, recs


t0 = time.time(); pid = 0; pk = []; ps = []; ss = []
IO = json.dumps({"239": 1, "240": 1, "21": 4, "69": 1, "66": 13800, "67": 4100, "181": 12, "182": 8, "16": 123456789, "199": 1000})
rec_len = pkt_len = 0
for dev, recs in rows():
    pid += 1; frame = packet([r[3] for r in recs]); pkt_len = len(frame); rec_len = len(recs[0][3]); rx = recs[-1][0] + timedelta(seconds=2)
    pk.append((pid, rx, dev, 0x8E, len(recs), frame))
    for i, (t, lon, lat, b) in enumerate(recs):
        h = hashlib.sha256(b).digest()[:16]; org = dev % 10
        ps.append((org, dev, t, h, rx, pid, i, round(lon * 1e7), round(lat * 1e7), 50, 90, 10, IO))
        for s in range(N_SENS):
            ss.append((org, dev * 10 + s, t, dev, h, 450 + s, 55, False, 3000, False))
print(f"generado en {time.time()-t0:.0f} s; registro AVL = {rec_len} B; trama de {PER_PKT} = {pkt_len} B")


def copy(tabla, cols, data):
    t = time.time()
    with c.cursor() as cur, cur.copy(f"copy {tabla} ({cols}) from stdin") as cp:
        for r in data: cp.write_row(r)
    print(f"COPY {tabla}: {len(data)} filas, {len(data)/(time.time()-t):,.0f} filas/s")


c.execute("alter table paquete_crudo alter id drop identity")
copy("paquete_crudo", "id,recibido_en,dispositivo_id,codec,n_registros,trama", pk)
copy("posicion", "org_id,dispositivo_id,hora_dispositivo,huella,recibido_en,paquete_id,indice_registro,lon,lat,velocidad,rumbo,satelites,io", ps)
copy("lectura_sensor", "org_id,sensor_id,hora_medicion,dispositivo_id,huella,temp_centi,humedad,iman,bateria_mv,bateria_baja", ss)
c.execute("vacuum analyze")
print("\n-- Tamaño por fila (partición de octubre)")
for t in ("paquete_crudo", "posicion", "lectura_sensor"):
    n, heap, tot = c.execute(f"select count(*), pg_table_size('{t}_202610'), pg_total_relation_size('{t}_202610') from {t}_202610").fetchone()
    print(f"{t}: {n} filas; {heap/n:.0f} B datos; {(tot-heap)/n:.0f} B índices; {tot/n:.0f} B total/fila")

print("\n-- Idempotencia: reenvío completo de 20.000 registros ya guardados + 1 nuevo")
sub = ps[:20000]; nuevo = list(sub[0]); nuevo[3] = hashlib.sha256(b"otro").digest()[:16]
for nombre, lote in (("reenvio", sub), ("mismo instante, contenido distinto", [tuple(nuevo)])):
    t = time.time(); ins = 0
    for i in range(0, len(lote), 500):
        b = lote[i:i + 500]; cols = list(zip(*b))
        ins += c.execute("""insert into posicion (org_id,dispositivo_id,hora_dispositivo,huella,recibido_en,paquete_id,indice_registro,lon,lat,velocidad,rumbo,satelites,io)
          select * from unnest(%s::int[],%s::int[],%s::timestamptz[],%s::bytea[],%s::timestamptz[],%s::bigint[],%s::smallint[],%s::int[],%s::int[],%s::smallint[],%s::smallint[],%s::smallint[],%s::jsonb[])
          on conflict do nothing""", [list(x) for x in cols]).rowcount
    print(f"{nombre}: {len(lote)} enviados -> {ins} insertados, {len(lote)/(time.time()-t):,.0f} filas/s")

print("\n-- Posición actual: un dato viejo no pisa el nuevo")
up = """insert into estado_actual values (1,1,%s,%s,0) on conflict (dispositivo_id) do update
 set hora_dispositivo=excluded.hora_dispositivo, lon=excluded.lon where excluded.hora_dispositivo > estado_actual.hora_dispositivo"""
c.execute(up, (START + timedelta(hours=2), 222)); r = c.execute(up, (START, 111)).rowcount
print("filas tocadas por el dato viejo:", r, "| lon actual:", c.execute("select lon from estado_actual").fetchone()[0])

print("\n-- RLS")
c.execute("""create role app nologin; grant select, insert on all tables in schema public to app;
alter table posicion enable row level security; alter table posicion force row level security;
create policy org on posicion using (org_id = (select nullif(current_setting('app.org_id', true),'')::int));""")
q = "select count(*), max(velocidad) from posicion where dispositivo_id=%s and hora_dispositivo >= '2026-10-05' and hora_dispositivo < '2026-10-06'"


def med(role, org, dev, n=200):
    ts = []
    with c.transaction():
        if role: c.execute(f"set local role {role}")
        if org is not None: c.execute("select set_config('app.org_id', %s, true)", (str(org),))
        for _ in range(n):
            t = time.perf_counter(); res = c.execute(q, (dev,)).fetchone(); ts.append((time.perf_counter() - t) * 1000)
    ts.sort(); return res, f"p50 {ts[n//2]:.2f} ms, p95 {ts[int(n*.95)]:.2f} ms"


print("superusuario, sin RLS:          ", med(None, None, 13))
print("app, organización correcta (3): ", med("app", 3, 13))
print("app, organización ajena (4):    ", med("app", 4, 13))
print("app, sin organización:          ", med("app", None, 13))
with c.transaction():
    c.execute("set local role app"); c.execute("select set_config('app.org_id','4',true)")
    try:
        with c.transaction(): c.execute("insert into posicion (org_id,dispositivo_id,hora_dispositivo,huella,recibido_en,paquete_id,indice_registro,lon,lat) values (3,13,now(),'x',now(),1,0,0,0)")
        print("ESCRITURA AJENA ACEPTADA (mal)")
    except psycopg.Error as e: print("escritura en organización ajena:", str(e).splitlines()[0])


def particion(etq):
    try:
        with c.transaction():
            c.execute("set local role app"); c.execute("select set_config('app.org_id','4',true)")
            print(etq, c.execute("select count(*) from posicion_202610 where org_id<>4").fetchone()[0], "filas ajenas visibles")
    except psycopg.Error as e: print(etq, str(e).splitlines()[0])


print("\n-- RLS y acceso directo a una partición (app, org 4)")
particion("RLS solo en la tabla madre:         ")
c.execute("alter table posicion_202610 enable row level security; alter table posicion_202610 force row level security")
particion("RLS activado también en la partición:")
c.execute("alter table posicion_202610 disable row level security; revoke all on posicion_202610 from app")
particion("sin permiso sobre la partición:     ")
print("tabla madre tras el REVOKE:          ", med("app", 3, 13, 20)[0])

print("\n-- RLS e índice espacial (tipo nativo point; PostGIS no está instalado aquí)")
c.execute("create index geo on posicion using gist (point(lon, lat)); analyze posicion")
print("operador point <@ box marcado LEAKPROOF:", c.execute("select p.proleakproof from pg_operator o join pg_proc p on p.oid=o.oprcode where o.oprname='<@' and o.oprleft='point'::regtype and o.oprright='box'::regtype").fetchone()[0])
geo = "select count(*) from posicion where point(lon,lat) <@ box '((31000000,357000000),(31100000,357100000))'"
for role in (None, "app"):
    with c.transaction():
        if role: c.execute(f"set local role {role}"); c.execute("select set_config('app.org_id','3',true)")
        plan = [r[0] for r in c.execute("explain (analyze, costs off, timing off) " + geo).fetchall()]
        print("rol", role or "superusuario (sin RLS)"); [print("   ", l.strip()) for l in plan if any(k in l for k in ("Scan", "Cond", "Filter:", "Execution"))]

print("\n-- Confirmación por trama: 1 transacción (crudo) = 1 COMMIT con fsync")
ts = []
for i in range(500):
    t = time.perf_counter()
    c.execute("insert into paquete_crudo values (%s,%s,1,142,5,%s)", (10**7 + i, START, pk[i][5])); ts.append((time.perf_counter() - t) * 1000)
ts.sort(); print(f"p50 {ts[250]:.2f} ms, p95 {ts[475]:.2f} ms, p99 {ts[495]:.2f} ms")

print("\n-- Retención: borrar un mes")
n = c.execute("select count(*) from lectura_sensor_202610").fetchone()[0]
t = time.time()
with c.transaction(force_rollback=True): c.execute("delete from lectura_sensor where hora_medicion < '2026-11-01'")
print(f"DELETE de {n} filas: {time.time()-t:.2f} s (y deja hueco hasta VACUUM)")
t = time.time(); c.execute("drop table lectura_sensor_202610"); print(f"DROP de la partición: {time.time()-t:.3f} s")

# /// script
# requires-python = ">=3.12"
# dependencies = ["psycopg[binary]==3.3.2"]
# ///
"""Comprueba el contrato de permisos y del diario contra PostgreSQL real.
Uso: uv run prueba_permisos.py "host=/var/tmp port=5544 user=postgres"   (borra y crea la base prueba_permisos)"""
import os, pathlib, statistics, sys, time
import psycopg
dsn = sys.argv[1]
with psycopg.connect(dsn + " dbname=postgres", autocommit=True) as c:
    c.execute("drop database if exists prueba_permisos")
    for r in ("app_api", "app_ingest", "app_audit", "app_owner"):
        c.execute(f"drop role if exists {r}")
    c.execute("create database prueba_permisos")
db = dsn + " dbname=prueba_permisos"
su = psycopg.connect(db, autocommit=True)
su.execute(pathlib.Path(__file__).with_name("esquema.sql").read_text())
# El esquema crea las particiones de hoy. Las pruebas usan fechas fijas de diciembre de 2026: se piden aparte.
su.execute("set role app_owner; select seg.asegurar_particiones('2026-12-24'); reset role")
ok = mal = 0
def check(nombre, cond, extra=""):
    global ok, mal
    ok, mal = ok + bool(cond), mal + (not cond)
    print(("OK   " if cond else "FALLA"), nombre, extra)

org = {}
for n, t, p in [("plataforma", "plataforma", None), ("D1", "distribuidor", "plataforma"), ("S1", "subdistribuidor", "D1"), ("S2", "subdistribuidor", "D1"),
                ("A", "cliente", "S1"), ("B", "cliente", "S2"), ("X", "cliente", "plataforma"), ("Y", "cliente", "plataforma")]:
    org[n] = su.execute("insert into seg.org(padre_id,tipo,nombre) values (%s,%s,%s) returning id", (org.get(p), t, n)).fetchone()[0]
def usuario(o, rol):
    u = su.execute("insert into seg.usuario(nombre) values (%s) returning id", (o + "-" + rol,)).fetchone()[0]
    su.execute("insert into seg.pertenencia values (%s,%s,%s)", (u, org[o], rol)); tok = f"tok-{o}-{rol}".encode()
    su.execute("insert into seg.sesion(huella,usuario_id,dispositivo,doble_factor) values (sha256(%s),%s,'prueba',now())", (tok, u)); return tok
tok = {o: usuario(o, "soporte" if o == "plataforma" else "admin") for o in org}
tok_lector = usuario("A", "lector")
act = {}
for o in ("A", "B", "X", "Y"):
    act[o] = su.execute("insert into activo(org_id,nombre,tipo) values (%s,%s,'remolque') returning id", (org[o], "act-" + o)).fetchone()[0]
    su.execute("insert into lectura select %s,%s,%s,'temperature','2026-12-20'::timestamptz + g*interval '1 min',false,now(),4.5,'valid',null,1 from generate_series(0,999) g", (org[o], act[o], act[o]))
    su.execute("insert into estado_lectura values (%s,%s,%s,'temperature',4.5,now(),now(),now(),'valid')", (org[o], act[o], act[o]))
    su.execute("insert into posicion select %s,%s,1,'2026-12-20'::timestamptz + g*interval '1 min',now(),367201000,31852000,50 from generate_series(0,999) g", (org[o], act[o]))

api = psycopg.connect(db.replace("user=postgres", "user=app_api"))
def ver(o, tabla="lectura", token=None, motivo=None, accion="asset.history"):
    """Organizaciones cuyos datos ve la sesión de `o`."""
    try:
        with api.transaction():
            api.execute("select seg.abrir(%s,%s,%s,p_motivo=>%s)", (token or tok[o], org[o], accion, motivo))
            return {r[0] for r in api.execute(f"select distinct org_id from {tabla}").fetchall()}
    except psycopg.Error as e:
        return type(e).__name__ + ": " + str(e).split("\n")[0]
def falla(sql, args=(), conn=None, abrir=None, accion="write"):
    conn = conn or api
    try:
        with conn.transaction():
            if abrir: conn.execute("select seg.abrir(%s,%s,%s)", (tok[abrir], org[abrir], accion))
            return conn.execute(sql, args).rowcount, None
    except psycopg.Error as e:
        return None, str(e).split("\n")[0]
O = org
print("\n# Aislamiento y diario")
with api.transaction(): n = api.execute("select count(*) from lectura").fetchone()[0]
check("sin abrir petición, 0 filas", n == 0)
with api.transaction():
    api.execute("select set_config('app.peticion', gen_random_uuid()::text, true)"); n = api.execute("select count(*) from lectura").fetchone()[0]
check("petición inventada, 0 filas", n == 0)
check("cliente ve solo lo suyo", ver("A") == {O["A"]})
antes = su.execute("select count(*) from seg.acceso").fetchone()[0]; ver("A"); despues = su.execute("select count(*) from seg.acceso").fetchone()[0]
check("cada lectura deja 1 fila en el diario", despues - antes == 1)
with api.transaction(): pid = api.execute("select seg.abrir(%s,%s,'asset.history')", (tok["A"], O["A"])).fetchone()[0]
with api.transaction():
    api.execute("select set_config('app.peticion', %s, true)", (str(pid),)); n = api.execute("select count(*) from lectura").fetchone()[0]
check("una petición de histórico no se reutiliza en otra transacción", n == 0)
with api.transaction(): pid = api.execute("select seg.abrir(%s,%s,'asset.live')", (tok["A"], O["A"])).fetchone()[0]
with api.transaction():
    seg = api.execute("select seg.continuar(%s,%s)", (tok["A"], pid)).fetchone()[0]; n = api.execute("select count(distinct org_id) from estado_lectura").fetchone()[0]; h = api.execute("select count(*) from lectura").fetchone()[0]
check("el mapa en vivo sí se continúa, con la misma sesión", seg and n == 1)
check("una petición de mapa en vivo no puede leer el histórico", h == 0)
with api.transaction(): otra = api.execute("select seg.continuar(%s,%s)", (tok["B"], pid)).fetchone()[0]
check("otra sesión no puede continuarla", not otra)
su.execute("update seg.sesion set revocada=now() where huella=sha256(%s)", (tok["A"],))
with api.transaction():
    api.execute("select set_config('app.peticion', %s, true)", (str(pid),)); n = api.execute("select count(*) from estado_lectura").fetchone()[0]
check("sesión revocada corta también lo ya abierto", n == 0); check("sesión revocada no abre peticiones", "sesión no válida" in str(ver("A")))
su.execute("update seg.sesion set revocada=null where huella=sha256(%s)", (tok["A"],))
check("no puede abrir en una organización ajena", "sin acceso" in str(falla("select seg.abrir(%s,%s,'x')", (tok["A"], O["B"]))[1]))
check("la API no lee el paquete crudo", "permission denied" in str(falla("select * from seg.paquete_crudo")[1]))
check("la API no lee ni borra el diario", all("permission denied" in str(falla(q)[1]) for q in ("select * from seg.acceso", "delete from seg.acceso")))
own = psycopg.connect(db); own.execute("set role app_owner"); own.commit()
check("ni el dueño de las tablas modifica el diario", all("no se modifica" in str(falla(q, conn=own)[1]) for q in ("update seg.acceso set accion='x'", "delete from seg.acceso", "truncate seg.acceso")))
check("soporte sin motivo, rechazado", "motivo" in str(ver("plataforma"))); check("soporte con motivo ve los clientes", ver("plataforma", motivo="ticket 1234 sin temperatura") == {O[k] for k in "ABXY"})

print("\n# Sesión: 30 días sin uso, doble factor solo para administrar y exportar")
H = "where huella = sha256(%s)"
su.execute("update seg.sesion set doble_factor = null " + H, (tok["A"],))
check("sin segundo factor consulta con normalidad", ver("A") == {O["A"]})
check("sin segundo factor no exporta ni administra", all("segundo factor" in str(ver("A", accion=a)) for a in ("export", "admin.permiso")))
su.execute("update seg.sesion set doble_factor = now() - interval '13 hours' " + H, (tok["A"],)); check("segundo factor de hace 13 h, rechazado", "segundo factor" in str(ver("A", accion="export")))
su.execute("update seg.sesion set doble_factor = now() " + H, (tok["A"],)); check("con segundo factor exporta", ver("A", accion="export") == {O["A"]})
su.execute("update seg.sesion set vista = now() - interval '29 days', caduca = now() + interval '1 day' " + H, (tok["A"],)); ver("A")
check("usarla el día 29 la renueva otros 30", su.execute("select caduca > now() + interval '29 days' from seg.sesion " + H, (tok["A"],)).fetchone()[0])
su.execute("update seg.sesion set vista = now() - interval '31 days', caduca = now() - interval '1 day' " + H, (tok["A"],)); check("31 días sin uso, caducada", "sesión no válida" in str(ver("A")))
su.execute("update seg.sesion set vista = now(), caduca = now() + interval '30 days' " + H, (tok["A"],))
check("sesión de más de 30 días, rechazada", "check constraint" in str(falla("update seg.sesion set caduca = now() + interval '31 days'", conn=own)[1]))

print("\n# Jerarquía")
check("apagada: el distribuidor no ve a nadie", ver("D1") == set() and ver("S1") == set())
su.execute("update seg.interruptor set activo=true, cambiado_por='prueba' where nombre='jerarquia_distribuidor'")
check("encendida: distribuidor ve toda su rama", ver("D1") == {O["A"], O["B"]}); check("encendida: subdistribuidor ve solo la suya", ver("S1") == {O["A"]} and ver("S2") == {O["B"]})
check("encendida: el cliente sigue igual", ver("A") == {O["A"]}); check("encendida: X e Y, directos, no se ven desde D1", O["X"] not in ver("D1"))
check("ver hacia abajo no permite escribir", falla("update activo set nombre='robado' where id=%s", (act["A"],), abrir="D1")[0] == 0)
su.execute("update seg.interruptor set activo=false"); check("se apaga y vuelve a 0 sin migrar datos", ver("D1") == set())
check("jerarquía inválida, rechazada", "inválida" in str(falla("insert into seg.org(padre_id,tipo,nombre) values (%s,'distribuidor','z')", (O["A"],), conn=own)[1]))
check("mover de rama, rechazado", "migración" in str(falla("update seg.org set padre_id=%s where id=%s", (O["S2"], O["A"]), conn=own)[1]))

print("\n# Escritura y permisos entre empresas (CC-3)")
check("lector no escribe", falla("select 1") and (lambda: (api.execute("begin"), api.execute("select seg.abrir(%s,%s,'write')", (tok_lector, O["A"])), api.execute("update activo set nombre='n' where id=%s", (act["A"],)).rowcount, api.execute("rollback")))()[2] == 0)
check("insertar en otra organización, rechazado", "row-level security" in str(falla("insert into activo(org_id,nombre,tipo) values (%s,'x','camion')", (O["B"],), abrir="A")[1]))
check("X no ve la temperatura de Y sin permiso", ver("X") == {O["X"]})
check("X no puede concederse el activo de Y", "row-level security" in str(falla("insert into permiso_activo(org_id,a_org_id,activo_id,dato,desde) values (%s,%s,%s,'sensor',now())", (O["X"], O["X"], act["Y"]), abrir="X", accion="admin.permiso")[1]))
CONCEDE = "insert into permiso_activo(org_id,a_org_id,activo_id,dato,desde) values (%s,%s,%s,'sensor',now())"
check("conceder con una petición corriente, rechazado", "row-level security" in str(falla(CONCEDE, (O["Y"], O["X"], act["Y"]), abrir="Y")[1]))
check("Y concede su sensor", falla("insert into permiso_activo(org_id,a_org_id,activo_id,dato,desde) values (%s,%s,%s,'sensor',now())", (O["Y"], O["X"], act["Y"]), abrir="Y", accion="admin.permiso")[0] == 1)
check("X ve la temperatura de Y", ver("X") == {O["X"], O["Y"]}); check("pero no su posición", ver("X", "posicion") == {O["X"]}); check("y B sigue sin verla", ver("B") == {O["B"]})
check("X no puede revocar lo que es de Y", falla("update permiso_activo set revocado_en=now()", abrir="X")[0] == 0)
check("Y revoca y X deja de ver también el pasado", falla("update permiso_activo set revocado_en=now()", abrir="Y")[0] == 1 and ver("X") == {O["X"]})


print("\n# Revocar es de un solo sentido")
u_op = su.execute("insert into seg.usuario(nombre) values ('Y-operador') returning id").fetchone()[0]
su.execute("insert into seg.pertenencia values (%s,%s,'operador')", (u_op, O["Y"])); su.execute("insert into seg.sesion(huella,usuario_id,dispositivo) values (sha256('tok-op'),%s,'prueba')", (u_op,))
tok["Yop"], org["Yop"] = b"tok-op", O["Y"]
DES = "update permiso_activo set revocado_en = null"
check("un operador sin segundo factor no deshace una revocación", falla(DES, abrir="Yop")[0] != 1 and O["Y"] not in ver("X"))
check("ni el admin: para volver a compartir hay que conceder", falla(DES, abrir="Y", accion="admin.permiso")[0] != 1 and O["Y"] not in ver("X"))
check("ni se mueve la fecha de una revocación", falla("update permiso_activo set revocado_en = now() + interval '1 year'", abrir="Yop")[0] == 0)
falla(CONCEDE, (O["Y"], O["X"], act["Y"]), abrir="Y", accion="admin.permiso")
check("un operador sí puede revocar, sin segundo factor", ver("X") == {O["X"], O["Y"]} and falla("update permiso_activo set revocado_en=now()", abrir="Yop")[0] == 1 and ver("X") == {O["X"]})
check("una petición de lectura no escribe", falla("update activo set nombre='z' where id=%s", (act["A"],), abrir="A", accion="asset.history")[0] == 0)

print("\n# Quitar a alguien corta lo que ya tenía abierto")
def viva_tras(sql, deshacer):
    with api.transaction(): p = api.execute("select seg.abrir(%s,%s,'asset.live')", (tok["B"], O["B"])).fetchone()[0]
    su.execute(sql, (tok["B"],))
    with api.transaction(): api.execute("select seg.continuar(%s,%s)", (tok["B"], p)); n = api.execute("select count(*) from estado_lectura").fetchone()[0]
    su.execute(deshacer); return n
check("usuario desactivado: 0 filas en vivo", viva_tras("update seg.usuario set activo=false where id=(select usuario_id from seg.sesion where huella=sha256(%s))", "update seg.usuario set activo=true") == 0)
check("pertenencia retirada: 0 filas en vivo", viva_tras("delete from seg.pertenencia p using seg.sesion s where s.usuario_id=p.usuario_id and s.huella=sha256(%s)", f"insert into seg.pertenencia select usuario_id,{O['B']},'admin' from seg.sesion where huella=sha256('tok-B-admin')") == 0 and ver("B") == {O["B"]})

print("\n# Matriz: cada tabla y cada partición, con una petición de A")
rel = su.execute("""select c.oid::regclass::text, c.relispartition, c.relrowsecurity and c.relforcerowsecurity, n.nspname,
    exists (select 1 from pg_attribute a where a.attrelid=c.oid and a.attname='org_id' and not attisdropped),
    array(select p from unnest(array['SELECT','INSERT','UPDATE','DELETE','TRUNCATE','REFERENCES','TRIGGER']) p where has_table_privilege('app_api',c.oid,p) or p in ('SELECT','INSERT','UPDATE') and has_any_column_privilege('app_api',c.oid,p))
  from pg_class c join pg_namespace n on n.oid=c.relnamespace where n.nspname in ('public','seg') and c.relkind in ('r','p','v','m','f') order by 1""").fetchall()
DA = {"activo": ["SELECT", "INSERT", "UPDATE"], "permiso_activo": ["SELECT", "INSERT", "UPDATE"], "posicion": ["SELECT"], "lectura": ["SELECT"], "estado_lectura": ["SELECT"], "estado_posicion": ["SELECT"]}
raras = {r[0]: r[5] for r in rel if r[5] and r[5] != DA.get(r[0])}
check(f"{len(rel)} tablas y particiones: la API solo tiene los permisos escritos aquí", not raras and set(DA) <= {r[0] for r in rel}, raras or "")
sin = [r[0] for r in rel if (r[5] or r[3] == "public") and not r[2]]; check("toda tabla de clientes, partición incluida, lleva RLS forzada", not sin, sin or "")
part = [r[0] for r in rel if r[1]]; fuga = []
for t, es_part, _, _, con_org, _ in rel:
    for q in ([f"select * from {t} where org_id <> {O['A']}", f"update {t} set org_id = org_id where org_id <> {O['A']}", f"delete from {t} where org_id <> {O['A']}"] if con_org else [f"select * from {t}", f"delete from {t}"]):
        n, e = falla(q, abrir="A", accion="admin.matriz")
        if n or (es_part and "permission denied" not in str(e)): fuga.append((q, n, e))
check(f"leer, cambiar y borrar lo ajeno: 0 filas o denegado, también en {len(part)} particiones", part and not fuga, fuga[:2] or "")
for t in ("lectura_2026_12", "posicion_2026_12"): su.execute(f"grant select on {t} to app_api")
check("aunque alguien conceda una partición por error, da 0 filas", all(falla(f"select * from {t}", abrir="A")[0] == 0 and su.execute(f"select count(*) from {t}").fetchone()[0] > 0 for t in ("lectura_2026_12", "posicion_2026_12")))
for t in ("lectura_2026_12", "posicion_2026_12"): su.execute(f"revoke select on {t} from app_api")
su.execute("set role app_owner; create function seg.nueva() returns bigint language sql security definer set search_path = pg_catalog as 'select count(*) from seg.sesion'; reset role")
check("una función nueva no nace abierta a la API", "permission denied" in str(falla("select seg.nueva()")[1])); su.execute("drop function seg.nueva()")
ing = psycopg.connect(db.replace("user=postgres", "user=app_ingest"))
check("la ingestión no lee sesiones, usuarios, permisos ni diario, y no borra telemetría", all("permission denied" in str(falla(q, conn=ing)[1]) for q in ("select * from seg.sesion", "select * from seg.usuario", "select * from permiso_activo", "select * from seg.acceso", "delete from lectura", "delete from seg.paquete_crudo", "select * from lectura_2026_12")))

print("\n# Particiones: sin ellas no hay ACK")
with psycopg.connect(db) as c:
    c.execute("set role app_owner"); uno = lambda q, a=(): c.execute(q, a).fetchone()[0]
    uno("select seg.asegurar_particiones('2028-02-29')"); check("repetirla no hace nada", uno("select seg.asegurar_particiones('2028-02-29')") == 0)
    faltan = []
    for t, dias in {"seg.paquete_crudo": (0, 60), "seg.acceso": (0, 60), "seg.registro": (-180, 60), "posicion": (-180, 60), "lectura": (-180, 60)}.items():
        for d in dias:
            h = uno("select ('2028-02-29 23:59:59+00'::timestamptz + make_interval(days => %s))::text", (d,))
            if not uno("select exists (select 1 from pg_inherits i join pg_class c on c.oid=i.inhrelid where i.inhparent=%s::regclass and right(c.relname,7) = to_char(%s::timestamptz at time zone 'UTC','YYYY_MM'))", (t, h)): faltan.append((t, h))
    check("cubre de 180 días atrás a 60 días adelante", not faltan, faltan or "")
    check("los límites van en UTC aunque el servidor esté en Argel", (c.execute("set timezone = 'Africa/Algiers'"), uno("select seg.asegurar_particiones('2029-06-15')"), c.execute("set timezone = 'UTC'"), uno("select pg_get_expr(relpartbound, oid) from pg_class where relname = 'lectura_2029_06'"))[3] == "FOR VALUES FROM ('2029-06-01 00:00:00+00') TO ('2029-07-01 00:00:00+00')")
    c.rollback()

print("\n# Vínculos con fechas")
eq = su.execute("insert into seg.equipo(imei) values ('356307042441013') returning id").fetchone()[0]
se = [su.execute("insert into seg.sensor(mac,org_id) values (%s,%s) returning id", (m, O["Y"])).fetchone()[0] for m in ("7CD9F4000001", "7CD9F4000002")]
V = "insert into seg.ranura(equipo_id,ranura,sensor_id,vigencia) values (%s,1,%s,tstzrange(%s,%s))"
su.execute(V, (eq, se[0], "2026-12-01", "2026-12-20")); check("dos sensores en la misma ranura a la vez, rechazado", "exclusion" in str(falla(V, (eq, se[1], "2026-12-10", None), conn=own)[1]))
check("cambio de sensor con fecha, aceptado", falla(V, (eq, se[1], "2026-12-20", None), conn=own)[0] == 1)

print("\n# Datos crudos: 90 días")
with psycopg.connect(db) as c:   # todo se deshace al final
    uno = lambda q, a=(): c.execute(q, a).fetchone()
    RET = "select particion, pendientes, con_error, retirada from seg.retirar_crudo(%s)"
    paq = uno("insert into seg.paquete_crudo(recibido,equipo_id,codec,n_registros,trama) values ('2026-12-31',%s,'8e',1,'x') returning id", (eq,))[0]
    c.execute("insert into seg.registro values (%s,'2026-12-31','h',%s,'2026-12-31','live')", (eq, paq)); c.execute("insert into seg.sin_vinculo values (%s,2,'2026-12-30','2026-12-31',1)", (eq,))
    check("a los 89 días no se toca", uno(RET, ("2027-03-31",)) is None)
    check("a los 90, un mes con paquetes sin decodificar se conserva y avisa", uno(RET, ("2027-04-01",)) == ("paquete_crudo_2026_12", 1, 0, False))
    c.execute("update seg.paquete_crudo set decodificado=now(), error='codec 8 sin decodificador'"); check("con error, también se conserva", uno(RET, ("2027-04-01",))[2:] == (1, False))
    c.execute("update seg.paquete_crudo set error=null"); hist = uno("select count(*) from lectura")[0]
    check("ya decodificado, se retira", uno(RET, ("2027-04-01",))[3]); check("el histórico no se toca", hist > 0 and uno("select count(*) from lectura")[0] == hist)
    n = uno("select seg.recuperar_sin_vinculo(%s,2::smallint)", (eq,))[0]
    check("sin crudo no recupera nada, y la clave antiduplicados sigue", n == 0 and uno("select count(*) from seg.registro where paquete_id=%s", (paq,))[0] == 1)
    c.rollback()

if os.environ.get("SIN_COSTE"): print(f"\n{ok} OK, {mal} fallos"); sys.exit(mal > 0)
print("\n# Coste (2 CPU, disco local; orientativo)")
su.execute("insert into seg.org(padre_id,tipo,nombre) select %s,'cliente','c'||g from generate_series(1,2000) g", (O["plataforma"],))
su.execute("insert into lectura select %s,%s,%s+1000+g%%50,'temperature','2026-12-01'::timestamptz + g*interval '2 s',false,now(),4.5,'valid',null,2 from generate_series(0,999999) g", (O["B"], act["B"], act["B"]))
su.execute("vacuum analyze lectura"); su.execute("analyze seg.acceso")
api.autocommit = True
def mide(f, n=300):
    v = []
    for _ in range(n): t = time.perf_counter(); f(); v.append((time.perf_counter() - t) * 1e3)
    v.sort(); return f"p50 {statistics.median(v):.2f} ms, p99 {v[int(n*.99)]:.2f} ms"
Q = "select hora, valor from lectura where activo_id=%s and hora >= '2026-12-20' and hora < '2026-12-21'"
sup = psycopg.connect(db, autocommit=True)
def base():
    with sup.transaction(): sup.execute(Q, (act["A"],)).fetchall()
def con():
    with api.transaction(): api.execute("select seg.abrir(%s,%s,'asset.history',%s)", (tok["A"], O["A"], act["A"])); api.execute(Q, (act["A"],)).fetchall()
def viva():
    with api.transaction(): api.execute("select seg.continuar(%s,%s)", (tok["A"], pid2)); api.execute("select * from estado_lectura").fetchall()
base(); con(); print("     1.000 lecturas sin RLS ni diario:      ", mide(base)); print("     con sesión, diario y RLS:               ", mide(con))
with api.transaction(): pid2 = api.execute("select seg.abrir(%s,%s,'asset.live')", (tok["A"], O["A"])).fetchone()[0]
print("     continuando el mapa en vivo (sin escribir):", mide(viva))
b = su.execute("select (select sum(pg_total_relation_size(t)) from (select distinct tableoid t from seg.acceso) x)::float / count(*) from seg.acceso").fetchone()[0]
print(f"     diario: {b:.0f} B por fila con índices")
with api.transaction():
    api.execute("select seg.abrir(%s,%s,'asset.history',%s)", (tok["A"], O["A"], act["A"])); print("     " + "\n     ".join(r[0] for r in api.execute("explain (analyze, costs off, timing off, summary off) " + Q, (act["A"],)).fetchall()[:9]))
print(f"\n{ok} OK, {mal} fallos"); sys.exit(mal > 0)

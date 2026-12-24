# Ataques escritos aparte de la batería. Uso: uv run ataque.py "host=… port=… user=postgres" ../../contratos/sql/prueba_permisos.py
# /// script
# requires-python = ">=3.12"
# dependencies = ["psycopg[binary]==3.3.2"]
# ///
import sys, pathlib, runpy, io, contextlib, psycopg
dsn=sys.argv[1]; src=pathlib.Path(sys.argv[2]).read_text().split('print("\\n# Aislamiento y diario")')[0]
import types; m={'__file__':sys.argv[2],'__name__':'x'}; sys.argv=['x',dsn]; exec(compile(src,'prep','exec'),m)
su,api,tok,org,act,falla,ver,db=(m[k] for k in 'su api tok org act falla ver db'.split())
print(su.execute('show server_version').fetchone()[0])
# 1 particiones
parts=[r[0] for r in su.execute("select inhrelid::regclass::text from pg_inherits i join pg_class c on c.oid=inhrelid where c.relkind='r'")]
for p in parts:
    r=falla(f"select * from {p}",abrir="A"); print('  partición',p,'->',r)
print('  RLS por partición:',su.execute("select c.relname,relrowsecurity,relforcerowsecurity from pg_inherits i join pg_class c on c.oid=inhrelid where c.relkind='r' order by 1").fetchall())
su.execute("grant select on lectura_2026_12 to app_api")
with api.transaction(): print('  con un GRANT por error, filas ajenas legibles SIN petición:',api.execute("select count(*), count(distinct org_id) from lectura_2026_12").fetchone())
su.execute("revoke select on lectura_2026_12 from app_api")
# 2 des-revocar
C="insert into permiso_activo(org_id,a_org_id,activo_id,dato,desde) values (%s,%s,%s,'sensor',now())"
print('conceder',falla(C,(org['Y'],org['X'],act['Y']),abrir='Y',accion='admin.permiso'), 'X ve', ver('X')=={org['X'],org['Y']})
print('revocar',falla("update permiso_activo set revocado_en=now()",abrir='Y'),'X ve Y:',org['Y'] in ver('X'))
u=su.execute("insert into seg.usuario(nombre) values('Y-op') returning id").fetchone()[0]; su.execute("insert into seg.pertenencia values(%s,%s,'operador')",(u,org['Y'])); su.execute("insert into seg.sesion(huella,usuario_id,dispositivo) values(sha256('op'),%s,'p')",(u,)); tok['op']=b'op'; org['op']=org['Y']
print('OPERADOR sin 2FA des-revoca:',falla("update permiso_activo set revocado_en=null",abrir='op',accion='write'),'X vuelve a ver Y:',org['Y'] in ver('X'))
# 3 historico anterior al permiso
with api.transaction():
    api.execute("select seg.abrir(%s,%s,'asset.history')",(tok['X'],org['X'])); print('X lee de Y datos anteriores a "desde":',api.execute("select min(hora),count(*) from lectura l where org_id=%s and hora < (select now()-interval '1 hour')",(org['Y'],)).fetchone())
# 4 función nueva expuesta
su.execute("set role app_owner"); su.execute("create function seg.nueva() returns bigint language sql security definer set search_path=pg_catalog as 'select count(*) from seg.sesion'"); su.execute("reset role")
print('función SECURITY DEFINER nueva, sin revoke, llamable por la API:',falla("select seg.nueva()"))
# 5 escribir con una petición de lectura
print('petición asset.history que escribe:',falla("update activo set nombre='z' where id=%s",(act['A'],),abrir='A',accion='asset.history'))
print('petición sin activo declarado lee todos los de la org; acción libre "xyz":',ver('A',accion='xyz')=={org['A']})
# 6 rol soporte escribe? usuario inactivo
print('soporte escribe en A:',falla("select seg.abrir(%s,%s,'write',p_motivo=>'motivo bastante largo')",(tok['plataforma'],org['plataforma'])))
with api.transaction():
    api.execute("select seg.abrir(%s,%s,'write',p_motivo=>'motivo bastante largo')",(tok['plataforma'],org['plataforma'])); print('  filas',api.execute("update activo set nombre='q'").rowcount)
with api.transaction():
    pid=api.execute("select seg.abrir(%s,%s,'asset.live')",(tok['B'],org['B'])).fetchone()[0]
su.execute("update seg.usuario set activo=false where id=(select usuario_id from seg.sesion where huella=sha256(%s))",(tok['B'],))
with api.transaction(): print('usuario desactivado: continuar',api.execute("select seg.continuar(%s,%s)",(tok['B'],pid)).fetchone()[0],'filas en vivo',api.execute("select count(*) from estado_lectura").fetchone()[0], '| abrir:',ver('B'))
su.execute("update seg.usuario set activo=true"); su.execute("delete from seg.pertenencia p using seg.sesion s where s.usuario_id=p.usuario_id and s.huella=sha256(%s)",(tok['B'],))
with api.transaction(): print('pertenencia retirada: continuar',api.execute("select seg.continuar(%s,%s)",(tok['B'],pid)).fetchone()[0],'filas en vivo',api.execute("select count(*) from estado_lectura").fetchone()[0])
# 7 ON CONFLICT contra RLS
print('insert on conflict sobre id ajeno:',falla("insert into activo(org_id,nombre,tipo) values(%s,'x','c') on conflict (id) do update set nombre='x' returning *",(org['A'],),abrir='A'))
# 8 catálogo / settings
print('api ve sesiones/usuarios:',[falla(f"select * from seg.{t}")[1] for t in ('sesion','usuario','pertenencia','org','equipo','sensor','permiso_activo')][:4])
print('conexión: PUBLIC conecta a otra base:',su.execute("select has_database_privilege('app_api','postgres','connect'), has_schema_privilege('app_api','public','create'), has_table_privilege('app_ingest','seg.sesion','select')").fetchone())
# 9 ingest DELETE
ing=psycopg.connect(db.replace('user=postgres','user=app_ingest'))
print('app_ingest borra lecturas:',falla("delete from lectura",conn=ing),'| lee sesiones:',falla("select * from seg.sesion",conn=ing)[1],'| retirar_crudo:',falla("select * from seg.retirar_crudo('2030-01-01')",conn=ing)[1])
# 10 particiones futuras
for t,q in {'crudo':"insert into seg.paquete_crudo(recibido,equipo_id,codec,n_registros,trama) values ('2027-01-01 00:00:01+00',1,'8e',1,'x')",'lectura enero':"insert into lectura values(1,1,1,'t','2027-01-01 00:00:01+00',true,now(),1,'valid',null,1)",'lectura noviembre (GPS sin red)':"insert into lectura values(1,1,1,'t','2026-11-20',true,now(),1,'valid',null,1)",'diario febrero':"insert into seg.acceso(hora,usuario_id,org_id,sesion,accion) values('2027-02-01 00:00:01+00',1,1,'x','x')"}.items():
    try: su.execute(q); print(t,'ok')
    except psycopg.Error as e: print('SIN PARTICIÓN',t,e.sqlstate,str(e).split(chr(10))[0])
print('TZ',su.execute('show timezone').fetchone())

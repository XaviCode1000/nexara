-- Contrato de permisos, diario de accesos y separación de datos. Probado en PostgreSQL 17.12 y 18.7,
-- que son también las versiones mínimas: las anteriores tienen fallos de seguridad de RLS (docs/SEGURIDAD.md).
-- Idea central: una consulta solo ve filas si en ESTA transacción se abrió una petición,
-- y abrirla escribe el diario. Sin fila en el diario, 0 filas de datos.

do $$ declare v int := current_setting('server_version_num')::int; begin
  if v < 170012 or (v >= 180000 and v < 180007) then raise exception 'PostgreSQL % tiene fallos de seguridad de RLS: usa 17.12, 18.7 o posterior', current_setting('server_version'); end if;
end $$;

create role app_api login;        -- la API: solo lee por RLS y ejecuta funciones
create role app_ingest login;     -- la ingestión: escribe telemetría, no sirve a usuarios
create role app_audit login;      -- consulta del diario
create role app_owner nologin;    -- dueño de las tablas; NO es superusuario, así que RLS también le aplica
do $$ begin execute format('grant create on database %I to app_owner', current_database()); end $$;
grant create on schema public to app_owner;
set role app_owner;
create schema seg;                -- funciones y tablas de seguridad, fuera del alcance de la API
-- PostgreSQL deja que cualquiera ejecute una función nueva. Aquí no: cada una se concede a mano.
-- Tiene que ser global del rol; limitado a "in schema seg" no quita nada.
alter default privileges revoke execute on functions from public;

-- ========== Organizaciones y jerarquía ==========
create type seg.tipo_org as enum ('plataforma', 'distribuidor', 'subdistribuidor', 'cliente');
create table seg.org (
  id bigint generated always as identity primary key,
  padre_id bigint references seg.org(id),
  tipo seg.tipo_org not null, nombre text not null,
  check ((tipo = 'plataforma') = (padre_id is null)));
-- Ascendientes ya resueltos: la política no recorre el árbol en cada consulta.
create table seg.org_ascendiente (org_id bigint references seg.org(id), ascendiente_id bigint references seg.org(id), primary key (org_id, ascendiente_id));
create index on seg.org_ascendiente (ascendiente_id);
create function seg.org_validar() returns trigger language plpgsql as $$
declare p seg.tipo_org;
begin
  if tg_op = 'UPDATE' and (new.padre_id is distinct from old.padre_id or new.tipo <> old.tipo) then
    raise exception 'mover una organización exige una migración revisada';
  end if;
  if new.tipo <> 'plataforma' then
    select tipo into p from seg.org where id = new.padre_id;
    if p is null or p >= new.tipo then raise exception 'jerarquía inválida: % bajo %', new.tipo, p; end if;
  end if;
  return new;
end $$;
create trigger org_validar before insert or update on seg.org for each row execute function seg.org_validar();
create function seg.org_expandir() returns trigger language plpgsql as $$
begin
  insert into seg.org_ascendiente select new.id, new.id
    union all select new.id, ascendiente_id from seg.org_ascendiente where org_id = new.padre_id;
  return null;
end $$;
create trigger org_expandir after insert on seg.org for each row execute function seg.org_expandir();

-- Interruptores. Ausente o falso = apagado. En la v1 no hay ninguna fila encendida.
create table seg.interruptor (nombre text primary key, activo boolean not null default false, cambiado_por text not null, cambiado_en timestamptz not null default now());
insert into seg.interruptor values ('jerarquia_distribuidor', false, 'v1');

-- ========== Usuarios y sesiones ==========
create table seg.usuario (id bigint generated always as identity primary key, nombre text not null, activo boolean not null default true);
create table seg.pertenencia (usuario_id bigint references seg.usuario(id), org_id bigint references seg.org(id), rol text not null check (rol in ('admin', 'operador', 'lector', 'soporte')), primary key (usuario_id, org_id));
create table seg.sesion (
  huella bytea primary key,                 -- SHA-256 del token; el token no se guarda
  usuario_id bigint not null references seg.usuario(id), dispositivo text not null,
  creada timestamptz not null default now(), vista timestamptz not null default now(),
  caduca timestamptz not null default now() + interval '30 days',   -- 30 días SIN uso; usarla la renueva
  doble_factor timestamptz,                 -- último segundo factor superado en este dispositivo
  revocada timestamptz, check (caduca <= vista + interval '30 days'));

-- ========== Diario de accesos: solo añadir ==========
create table seg.acceso (
  id uuid not null default gen_random_uuid(), hora timestamptz not null default clock_timestamp(),
  usuario_id bigint not null, org_id bigint not null, sesion bytea not null,
  accion text not null, activo_id bigint, desde timestamptz, hasta timestamptz,
  motivo text, ip inet, txid xid8 not null default pg_current_xact_id(),
  primary key (hora, id)) partition by range (hora);
create index on seg.acceso (id);
create index on seg.acceso (org_id, hora);
create function seg.solo_anadir() returns trigger language plpgsql as $$ begin raise exception 'el diario de accesos no se modifica'; end $$;
create trigger solo_anadir before update or delete on seg.acceso for each row execute function seg.solo_anadir();
create trigger solo_anadir_t before truncate on seg.acceso for each statement execute function seg.solo_anadir();

-- Abre la petición. Es la única entrada de la API: valida sesión y pertenencia, y deja constancia.
create function seg.abrir(p_token bytea, p_org bigint, p_accion text, p_activo bigint default null, p_desde timestamptz default null, p_hasta timestamptz default null, p_motivo text default null, p_ip inet default null)
returns uuid language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
declare s seg.sesion; r text; t seg.tipo_org; i uuid;
begin
  select * into s from seg.sesion where huella = sha256(p_token) and revocada is null and caduca > now();
  if not found then raise exception 'sesión no válida' using errcode = '28000'; end if;
  select p.rol, o.tipo into r, t from seg.pertenencia p join seg.org o on o.id = p.org_id join seg.usuario u on u.id = p.usuario_id and u.activo
    where p.usuario_id = s.usuario_id and p.org_id = p_org;
  if not found then raise exception 'sin acceso a esa organización' using errcode = '42501'; end if;
  -- Solo administrar y exportar piden segundo factor, y vale 12 h. Consultar no lo pide nunca.
  if (p_accion = 'export' or p_accion like 'admin.%') and coalesce(s.doble_factor, '-infinity') < now() - interval '12 hours' then
    raise exception 'requiere segundo factor' using errcode = '42501'; end if;
  if s.vista < now() - interval '1 day' then update seg.sesion set vista = now(), caduca = now() + interval '30 days' where huella = s.huella; end if;
  if t = 'plataforma' and coalesce(length(trim(p_motivo)), 0) < 10 then raise exception 'soporte exige un motivo' using errcode = '42501'; end if;
  insert into seg.acceso (usuario_id, org_id, sesion, accion, activo_id, desde, hasta, motivo, ip)
    values (s.usuario_id, p_org, s.huella, p_accion, p_activo, p_desde, p_hasta, p_motivo, p_ip) returning id into i;
  perform set_config('app.peticion', i::text, true);
  return i;
end $$;

-- El mapa en vivo repite la misma lectura cada pocos segundos: una fila de diario cubre 5 minutos.
create function seg.continuar(p_token bytea, p_id uuid) returns boolean language plpgsql security definer set search_path = pg_catalog, pg_temp as $$
begin
  perform 1 from seg.acceso a where a.id = p_id and a.accion = 'asset.live' and a.sesion = sha256(p_token) and a.hora > now() - interval '5 minutes';
  if found then perform set_config('app.peticion', p_id::text, true); end if;
  return found;
end $$;

-- Organizaciones visibles en esta petición. Vacío si no hay petición válida.
-- p_vivo: las tablas de estado actual admiten 'asset.live'; el histórico no. Así una fila de
-- diario que dice "mapa en vivo" no puede esconder una lectura del histórico.
create function seg.visibles(p_vivo boolean) returns bigint[] language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  with p as (
    select a.org_id, o.tipo from seg.acceso a join seg.sesion s on s.huella = a.sesion and s.revocada is null and s.caduca > now()
      join seg.org o on o.id = a.org_id
      -- Quitar a alguien de la organización, o desactivarlo, corta también lo que ya tenía abierto.
      join seg.pertenencia pe on pe.usuario_id = a.usuario_id and pe.org_id = a.org_id join seg.usuario u on u.id = a.usuario_id and u.activo
    where a.id = nullif(current_setting('app.peticion', true), '')::uuid and a.hora > now() - interval '5 minutes'
      and case when a.accion = 'asset.live' then p_vivo else a.txid = pg_current_xact_id_if_assigned() end)
  select coalesce(array_agg(distinct v), '{}') from p, lateral (
    select p.org_id where p.tipo <> 'plataforma'
    union all select x.org_id from seg.org_ascendiente x where x.ascendiente_id = p.org_id
      and (p.tipo = 'plataforma' or p.tipo in ('distribuidor', 'subdistribuidor')
           and exists (select 1 from seg.interruptor where nombre = 'jerarquia_distribuidor' and activo))) q(v)
$$;
-- Escribir nunca se hereda: solo sobre la organización de la petición, y solo si el diario dice que se escribe.
create function seg.propia() returns bigint language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select a.org_id from seg.acceso a join seg.pertenencia p on p.usuario_id = a.usuario_id and p.org_id = a.org_id and p.rol in ('admin', 'operador')
  where a.id = nullif(current_setting('app.peticion', true), '')::uuid and a.txid = pg_current_xact_id_if_assigned() and (a.accion = 'write' or a.accion like 'admin.%') $$;

-- Conceder datos a otra empresa es administrar: rol admin y petición 'admin.*', que ya exigió segundo factor.
create function seg.propia_admin() returns bigint language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select a.org_id from seg.acceso a join seg.pertenencia p on p.usuario_id = a.usuario_id and p.org_id = a.org_id and p.rol = 'admin'
  where a.id = nullif(current_setting('app.peticion', true), '')::uuid and a.txid = pg_current_xact_id_if_assigned() and a.accion like 'admin.%' $$;

-- ========== Activos y permisos entre empresas ==========
create table activo (id bigint generated always as identity primary key, org_id bigint not null references seg.org(id), nombre text not null, tipo text not null);
create table permiso_activo (
  id bigint generated always as identity primary key, org_id bigint not null references seg.org(id),  -- quien concede (dueño)
  a_org_id bigint not null references seg.org(id), activo_id bigint not null references activo(id),
  dato text not null check (dato in ('sensor', 'posicion')), desde timestamptz not null, hasta timestamptz, revocado_en timestamptz);
create index on permiso_activo (a_org_id, dato) where revocado_en is null;

-- ========== Equipos, sensores y montajes con fechas ==========
-- En modo MAC la trama Teltonika NO lleva la MAC: solo la ranura (10800 = ranura 1). La MAC sale de
-- seg.ranura, que debe reflejar la configuración del GPS. Cada vínculo tiene vigencia y no se solapa.
create extension btree_gist;
create table seg.equipo (id bigint generated always as identity primary key, imei text not null unique check (imei ~ '^[0-9]{15}$'), modelo text, firmware text, cadencia interval not null default '30 s');
create table seg.sensor (id bigint generated always as identity primary key, mac text not null unique check (mac ~ '^[0-9A-F]{12}$'), org_id bigint not null references seg.org(id), etiqueta text);
create table seg.ranura (equipo_id bigint not null references seg.equipo(id), ranura smallint not null check (ranura between 1 and 4), sensor_id bigint not null references seg.sensor(id), vigencia tstzrange not null,
  verificada timestamptz,           -- última vez que se leyó la configuración real del GPS
  exclude using gist (equipo_id with =, ranura with =, vigencia with &&));
create table seg.montaje_equipo (equipo_id bigint not null references seg.equipo(id), activo_id bigint not null references activo(id), vigencia tstzrange not null, exclude using gist (equipo_id with =, vigencia with &&));
create table seg.montaje_sensor (sensor_id bigint not null references seg.sensor(id), activo_id bigint not null references activo(id), vigencia tstzrange not null, exclude using gist (sensor_id with =, vigencia with &&));
create table seg.imei_desconocido (imei text primary key, veces bigint not null default 1, primera timestamptz not null default now(), ultima timestamptz not null default now(), ip inet);

-- ========== Telemetría: crudo, histórico y estado actual, separados ==========
create table seg.paquete_crudo (   -- en seg: ningún cliente lo ve, mezcla datos de varias empresas
  id bigint generated always as identity, recibido timestamptz not null, equipo_id bigint not null, codec text not null,
  n_registros smallint not null, trama bytea not null, decodificado timestamptz, error text, primary key (recibido, id)) partition by range (recibido);
create index on seg.paquete_crudo (id) where decodificado is null;
create table seg.registro (        -- idempotencia: una fila por registro AVL
  equipo_id bigint not null, hora timestamptz not null, huella bytea not null, paquete_id bigint not null, recibido timestamptz not null,
  llegada text not null check (llegada in ('live', 'late')), primary key (equipo_id, hora, huella)) partition by range (hora);
-- Hora imposible: sin particiones por fecha, porque la fecha es justo lo que no es fiable.
create table seg.cuarentena (equipo_id bigint not null, hora timestamptz not null, huella bytea not null, paquete_id bigint not null, recibido timestamptz not null, primary key (equipo_id, hora, huella));
-- Lecturas válidas de una ranura que nadie ha dado de alta. Tras vincularla, se recuperan desde el crudo.
create table seg.sin_vinculo (equipo_id bigint not null references seg.equipo(id), ranura smallint not null, primera timestamptz not null, ultima timestamptz not null, veces bigint not null, primary key (equipo_id, ranura));
create function seg.recuperar_sin_vinculo(p_equipo bigint, p_ranura smallint) returns bigint language sql as $$
  with v as (delete from seg.sin_vinculo where equipo_id = p_equipo and ranura = p_ranura returning primera, ultima),
  -- Solo si el crudo sigue ahí: borrar la clave de un paquete ya retirado abriría la puerta a duplicados.
  r as (delete from seg.registro r using v where r.equipo_id = p_equipo and r.hora between v.primera and v.ultima
    and exists (select 1 from seg.paquete_crudo c where c.equipo_id = p_equipo and c.id = r.paquete_id) returning r.paquete_id),
  p as (update seg.paquete_crudo set decodificado = null where equipo_id = p_equipo and id in (select paquete_id from r) returning 1)
  select count(*) from p $$;
-- El crudo vive 90 días desde el fin de su mes (90 a 121 en total). Un mes con paquetes sin decodificar o
-- con error NO se borra solo: es justo el que hará falta reprocesar. Devuelve una fila por mes vencido.
create function seg.retirar_crudo(p_hoy date, p_forzar boolean default false) returns table (particion text, pendientes bigint, con_error bigint, retirada boolean) language plpgsql as $$
begin
  for particion in select c.relname from pg_inherits i join pg_class c on c.oid = i.inhrelid where i.inhparent = 'seg.paquete_crudo'::regclass
      and to_date(right(c.relname, 7), 'YYYY_MM') + interval '1 month 90 days' <= p_hoy order by 1 loop
    execute format('select count(*) filter (where decodificado is null), count(*) filter (where error is not null) from seg.%I', particion) into pendientes, con_error;
    retirada := p_forzar or pendientes + con_error = 0;
    if retirada then execute format('drop table seg.%I', particion); end if;
    return next;
  end loop;
end $$;
create table posicion (
  org_id bigint not null, activo_id bigint not null, equipo_id bigint not null, hora timestamptz not null, recibido timestamptz not null,
  lat int not null, lon int not null, velocidad smallint, primary key (activo_id, hora, equipo_id)) partition by range (hora);
create table lectura (
  org_id bigint not null, activo_id bigint not null, sensor_id bigint not null, canal text not null, hora timestamptz not null, hora_estimada boolean not null,
  recibido timestamptz not null, valor real, calidad text not null, error text, equipo_id bigint not null,
  primary key (sensor_id, canal, hora, equipo_id)) partition by range (hora);
create index on lectura (activo_id, hora);
create table estado_lectura (       -- última lectura válida Y último intento, por sensor
  org_id bigint not null, activo_id bigint not null, sensor_id bigint not null, canal text not null,
  valor real, hora timestamptz, recibido timestamptz, ultimo_intento timestamptz not null, ultima_calidad text not null,
  primary key (sensor_id, canal));
create table estado_posicion (org_id bigint not null, activo_id bigint primary key, hora timestamptz not null, recibido timestamptz not null, lat int not null, lon int not null);

-- ========== RLS ==========
do $$ declare t text; begin
  foreach t in array array['activo', 'permiso_activo', 'posicion', 'lectura', 'estado_lectura', 'estado_posicion'] loop
    execute format('alter table %I enable row level security; alter table %I force row level security', t, t);
    execute format('create policy ver on %I for select to app_api using (org_id = any ((select seg.visibles(%L))::bigint[]))', t, t not in ('posicion', 'lectura'));
  end loop;
end $$;
create policy escribir on activo for insert to app_api with check (org_id = (select seg.propia()));
create policy cambiar on activo for update to app_api using (org_id = (select seg.propia())) with check (org_id = (select seg.propia()));
create policy conceder on permiso_activo for insert to app_api with check (org_id = (select seg.propia_admin()) and exists (select 1 from activo a where a.id = activo_id and a.org_id = permiso_activo.org_id));
-- Revocar es de un solo sentido: deshacerlo sería conceder, y conceder exige rol admin y segundo factor.
create policy revocar on permiso_activo for update to app_api using (org_id = (select seg.propia()) and revocado_en is null) with check (org_id = (select seg.propia()) and revocado_en is not null);

-- Lo compartido entra por permiso vigente, activo a activo y dato a dato.
create function seg.compartidos(p_dato text, p_vivo boolean) returns bigint[] language sql stable security definer set search_path = pg_catalog, pg_temp as $$
  select coalesce(array_agg(activo_id), '{}') from public.permiso_activo
  where a_org_id = any (seg.visibles(p_vivo)) and dato = p_dato and revocado_en is null and desde <= now() and (hasta is null or hasta > now()) $$;
create policy compartida on lectura for select to app_api using (activo_id = any ((select seg.compartidos('sensor', false))::bigint[]));
create policy compartida on estado_lectura for select to app_api using (activo_id = any ((select seg.compartidos('sensor', true))::bigint[]));
create policy compartida on posicion for select to app_api using (activo_id = any ((select seg.compartidos('posicion', false))::bigint[]));
create policy compartida on estado_posicion for select to app_api using (activo_id = any ((select seg.compartidos('posicion', true))::bigint[]));

-- FORCE también frena al dueño: sin esta política, seg.compartidos() devolvería siempre vacío.
create policy interna on permiso_activo for select to app_owner using (true);
-- La ingestión escribe telemetría de todas las organizaciones, pero no toca activos ni permisos.
do $$ declare t text; begin
  foreach t in array array['posicion', 'lectura', 'estado_lectura', 'estado_posicion'] loop
    execute format('create policy ingesta on %I for all to app_ingest using (true) with check (true)', t);
    execute format('grant select, insert, update on %I to app_ingest', t);
  end loop;
end $$;

-- ========== Particiones ==========
-- Sin partición para hoy no se guarda, y sin guardar no hay ACK: hay que llamarla cada día, no solo al instalar.
-- El histórico cubre 7 meses hacia atrás porque un GPS sin red entrega datos de hasta 180 días (freshness.go).
create function seg.asegurar_particiones(p_hoy date) returns int language plpgsql set timezone = 'UTC' as $$
declare t record; m date; nombre text; n int := 0;
begin
  perform pg_advisory_xact_lock(hashtext('seg.asegurar_particiones'));
  for t in select * from (values ('seg.paquete_crudo', 0), ('seg.acceso', 0), ('seg.registro', 7), ('public.posicion', 7), ('public.lectura', 7)) v(tabla, atras) loop
    for m in select generate_series(date_trunc('month', p_hoy::timestamp) - make_interval(months => t.atras), date_trunc('month', p_hoy::timestamp) + interval '2 months', '1 month') loop
      nombre := t.tabla || to_char(m, '_YYYY_MM');
      continue when to_regclass(nombre) is not null;
      execute format('create table %s partition of %s for values from (%L) to (%L)', nombre, t.tabla, m, (m + interval '1 month')::date);
      -- La RLS de la tabla madre no protege a quien lee la partición: cada una lleva la suya, sin políticas = 0 filas.
      if t.tabla like 'public.%' then execute format('alter table %s enable row level security, force row level security', nombre); end if;
      n := n + 1;
    end loop;
  end loop;
  return n;
end $$;
select seg.asegurar_particiones((now() at time zone 'UTC')::date);

-- ========== Permisos ==========
revoke all on all functions in schema seg from public;
grant usage on schema seg to app_api, app_ingest, app_audit;
grant execute on function seg.abrir, seg.continuar, seg.visibles, seg.propia, seg.propia_admin, seg.compartidos to app_api;
grant select on activo, permiso_activo, posicion, lectura, estado_lectura, estado_posicion to app_api;   -- tablas madre; nunca particiones
grant insert (org_id, nombre, tipo), update (nombre, tipo) on activo to app_api;
grant insert (org_id, a_org_id, activo_id, dato, desde, hasta), update (revocado_en) on permiso_activo to app_api;
grant select on seg.acceso to app_audit;
grant select, insert, update on seg.paquete_crudo to app_ingest;
grant select, insert on seg.registro, seg.cuarentena to app_ingest;
grant select on seg.equipo, seg.sensor, seg.ranura, seg.montaje_equipo, seg.montaje_sensor to app_ingest;
grant select, insert, update on seg.imei_desconocido, seg.sin_vinculo to app_ingest;
create policy ingesta on activo for select to app_ingest using (true);
grant select on activo to app_ingest;
reset role;

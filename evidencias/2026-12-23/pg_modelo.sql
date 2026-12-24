-- Modelo mínimo para medir. NO es el esquema final (eso es Fase 3).
create extension if not exists pgcrypto;
create table paquete_crudo (
  id bigint generated always as identity, recibido_en timestamptz not null, dispositivo_id int not null,
  codec smallint not null, n_registros smallint not null, trama bytea not null,
  primary key (recibido_en, id)) partition by range (recibido_en);
create table posicion (
  org_id int not null, dispositivo_id int not null, hora_dispositivo timestamptz not null, huella bytea not null,
  recibido_en timestamptz not null, paquete_id bigint not null, indice_registro smallint not null,
  lon int not null, lat int not null, velocidad smallint, rumbo smallint, satelites smallint, io jsonb,
  primary key (dispositivo_id, hora_dispositivo, huella)) partition by range (hora_dispositivo);
create table lectura_sensor (
  org_id int not null, sensor_id int not null, hora_medicion timestamptz not null, dispositivo_id int not null,
  huella bytea not null, temp_centi smallint, humedad smallint, iman boolean, bateria_mv smallint, bateria_baja boolean,
  primary key (sensor_id, hora_medicion, huella)) partition by range (hora_medicion);
create table estado_actual (
  dispositivo_id int primary key, org_id int not null, hora_dispositivo timestamptz not null, lon int, lat int);
do $$ declare m date; begin
  for m in select generate_series(date '2026-10-01', date '2026-12-01', interval '1 month')::date loop
    execute format('create table paquete_crudo_%s partition of paquete_crudo for values from (%L) to (%L)', to_char(m,'YYYYMM'), m, m + interval '1 month');
    execute format('create table posicion_%s partition of posicion for values from (%L) to (%L)', to_char(m,'YYYYMM'), m, m + interval '1 month');
    execute format('create table lectura_sensor_%s partition of lectura_sensor for values from (%L) to (%L)', to_char(m,'YYYYMM'), m, m + interval '1 month');
  end loop; end $$;
create index on posicion (org_id, hora_dispositivo);
create index on lectura_sensor (org_id, hora_medicion);

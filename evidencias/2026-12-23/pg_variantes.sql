-- ¿Cuánto baja el almacenamiento si la idempotencia vive solo en `posicion`? (la lectura se inserta en la misma transacción)
\timing off
create table lectura_v2 (org_id int not null, sensor_id int not null, hora_medicion timestamptz not null, dispositivo_id int not null,
  temp_centi smallint, humedad smallint, bateria_mv smallint, iman boolean, bateria_baja boolean, primary key (sensor_id, hora_medicion, dispositivo_id));
insert into lectura_v2 select 1, d*10+s, timestamptz '2026-10-05' + m*interval '1 minute', d, 450, 55, 3000, false, false
  from generate_series(1,100) d, generate_series(0,1999) m, generate_series(0,3) s;
create table posicion_v2 as select org_id, dispositivo_id, hora_dispositivo, huella, recibido_en, paquete_id, indice_registro, lon, lat, velocidad, rumbo, satelites,
  true as contacto, true as movimiento, 13800::smallint as tension_mv, 4100::smallint as bateria_mv, 123456789::int as odometro_m from posicion_202610;
alter table posicion_v2 add primary key (dispositivo_id, hora_dispositivo, huella);
create index on posicion_v2 using brin (hora_dispositivo);
vacuum analyze lectura_v2; vacuum analyze posicion_v2;
select 'lectura v2' t, count(*) n, pg_table_size('lectura_v2')/count(*) b_datos, pg_total_relation_size('lectura_v2')/count(*) b_total from lectura_v2
union all select 'posicion v2 (columnas tipadas, sin jsonb)', count(*), pg_table_size('posicion_v2')/count(*), pg_total_relation_size('posicion_v2')/count(*) from posicion_v2;

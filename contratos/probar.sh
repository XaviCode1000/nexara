#!/bin/bash
# Repite todas las pruebas de los contratos, EN SERIE: comparten la base y a la vez dan fallos falsos.
# Crea un PostgreSQL desechable en el puerto 5544 y lo borra al terminar.
#   ./probar.sh          lo que bloquea un cambio (1–2 min)
#   ./probar.sh --todo   añade carreras de datos y las 27 roturas a propósito (2–4 min)
# Necesita Go 1.27.5, Node 26, pnpm, uv y PostgreSQL 18.7 o 17.12 (o posterior de esas ramas) con btree_gist. PG_BIN = carpeta de initdb y pg_ctl.
cd "$(dirname "$0")" || exit 2
PG_BIN=${PG_BIN:-$(pg_config --bindir 2>/dev/null)}
[ -x "$PG_BIN/initdb" ] || { echo "Falta PostgreSQL: define PG_BIN"; exit 2; }
for c in go node pnpm uv; do command -v $c >/dev/null || { echo "Falta $c en el PATH"; exit 2; }; done
T=$(mktemp -d /var/tmp/gps.XXXX); mal=0
export PG_DSN="host=$T port=5544 user=postgres dbname=prueba_permisos" PG_CTL="$PG_BIN/pg_ctl -D $T/pg -l $T/pg.log -w"
trap '$PG_CTL stop -m immediate >/dev/null 2>&1; rm -rf "$T"' EXIT
paso(){ local n=$1 t=$SECONDS; shift; if "$@" >"$T/s" 2>&1; then echo "OK    $n ($((SECONDS-t)) s)  $(tail -1 "$T/s" | cut -c1-90)"; else mal=1; echo "FALLA $n"; tail -25 "$T/s"; fi; }
"$PG_BIN/initdb" -D "$T/pg" -U postgres -E UTF8 --locale=C.UTF-8 -A trust >"$T/initdb.log" 2>&1 || { echo "FALLA initdb:"; cat "$T/initdb.log"; exit 2; }
printf "port=5544\nunix_socket_directories='$T'\nlisten_addresses=''\nshared_buffers=256MB\n" >> "$T/pg/postgresql.conf"
$PG_CTL start >/dev/null || { cat "$T/pg.log"; exit 2; }

paso "contrato JSON"              uv run -q json/validar_contrato.py
paso "dependencias de la interfaz" sh -c 'cd ui && pnpm install --frozen-lockfile --ignore-scripts'
paso "textos FR/AR/EN"            node ui/verificar_textos.mjs
paso "antigüedad y hash de paquetes" uv run -q suministro/verificar.py go ui suministro/bloqueo
paso "go mod verify"              sh -c 'cd go && go vet ./... && go mod verify'
paso "permisos, sesión, diario y crudo" uv run -q sql/prueba_permisos.py "host=$T port=5544 user=postgres"
paso "núcleo e ingestión"         sh -c 'cd go && go test -count=1 ./...'
if [ "$1" = --todo ]; then
  paso "carreras de datos"        sh -c 'cd go && go test -race -count=1 ./...'
  paso "27 roturas a propósito"   sh -c 'bash mutantes.sh | tee '"$T"'/m; ! grep -q SOBREVIVE '"$T"'/m && test $(grep -c "^detectado" '"$T"'/m) = 27 && echo "27 de 27 detectadas"'
fi
exit $mal

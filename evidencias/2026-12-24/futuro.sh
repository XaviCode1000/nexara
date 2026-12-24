#!/bin/bash
# Repite permisos y pruebas de Go con el reloj adelantado.  Uso: ./futuro.sh DIAS [carpeta contratos]
# Necesita PG_BIN, FAKETIME_LIB (libfaketime.so.1 de Debian) y GOCOPIA: una COPIA escribible de $(go env GOROOT).
# Go no usa el reloj de la librería de C, así que se modifica time.Now() en esa copia. Nunca en la instalación real.
set -e; D=$1; C=$(realpath "${2:-$(dirname "$0")/../../contratos}"); T=$(mktemp -d /var/tmp/futuro.XXXX); S=$((D*86400))
export GOROOT=$GOCOPIA GOTOOLCHAIN=local GOCACHE=$T/cache PATH=$GOCOPIA/bin:$PATH; N=$GOROOT/src/time/time.go
sed "0,/\tsec, nsec, mono := runtimeNow()/s//\tsec, nsec, mono := runtimeNow()\n\tsec += $S/" "$N" > $T/time.go; echo "{\"Replace\":{\"$N\":\"$T/time.go\"}}" > $T/o.json
F="env LD_PRELOAD=$FAKETIME_LIB DONT_FAKE_MONOTONIC=1 FAKETIME=+${D}d"
"$PG_BIN/initdb" -D $T/pg -U postgres -E UTF8 --locale=C.UTF-8 -A trust >/dev/null; printf "port=5563\nunix_socket_directories='$T'\n" >> $T/pg/postgresql.conf
export PG_DSN="host=127.0.0.1 port=5563 user=postgres dbname=prueba_permisos" PG_CTL="$F $PG_BIN/pg_ctl -D $T/pg -l $T/pg.log -w"
trap '$PG_CTL stop -m immediate >/dev/null; chmod -R u+w $T; rm -rf $T' EXIT
$PG_CTL start >/dev/null; echo "== +$D días. PostgreSQL dice: $("$PG_BIN/psql" -XAtc 'select now()' "host=127.0.0.1 port=5563 user=postgres dbname=postgres")"
SIN_COSTE=1 $F uv run -q "$C/sql/prueba_permisos.py" "host=127.0.0.1 port=5563 user=postgres" | grep -E '^FALLA|fallos$'
cd "$C/go"; go test -overlay $T/o.json -count=1 . ./pg

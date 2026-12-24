#!/bin/bash
# Rompe a propósito una regla cada vez y comprueba que alguna prueba se pone roja.
# Uso: lo llama probar.sh con --todo; necesita PG_DSN y PG_CTL
A=$(cd "$(dirname "$0")" && pwd); M=$(mktemp -d /var/tmp/mut.XXXX)
mut(){ rm -rf $M; cp -r "$A/go" $M; python3 - "$M/$2" "$3" "$4" <<'PY'
import sys; p,a,b=sys.argv[1:]; s=open(p).read(); assert a in s,a; open(p,'w').write(s.replace(a,b,1))
PY
 o=$(cd $M && timeout 45 go test -count=1 -vet=off -timeout 40s ${6:+-run $6} $5 2>&1); if echo "$o" | grep -qE '^--- FAIL|panic: test timed out'; then echo "detectado   $1  ← $(echo "$o" | grep -oE '^--- FAIL: \w+' | head -1 | cut -c11-)"; else echo "SOBREVIVE   $1  $(echo "$o" | tail -2 | tr '\n' ' ')"; fi; }
mut "sin histéresis" rules.go "h = r.Hysteresis" "h = 0" .
mut "un hueco cuenta como tiempo fuera" rules.go "m.At.Sub(s.LastAt) > r.MaxGap" "false" .
mut "no mira nuestra propia salud" rules.go "if !h.OK {" "if false {" .
mut "sin margen tras recuperar" rules.go "h.RecoveredAt.After(ref)" "false" .
mut "error del sensor cuenta como dato" rules.go "if m.Quality != Valid {" "if false {" .
mut "lo tardío entra en vivo" rules.go "if !m.At.After(s.LastAt) {" "if false {" .
mut "el silencio pierde el incidente" rules.go "s.Held = s.Held || k == Opened" "s.Held = false" .
mut "avisa sensor por sensor" rules.go "p.SensorID != 0 && deviceDown[p.DeviceID]" "false" .
mut "sin tiempo de entrada" rules.go "m.At.Sub(s.Since) >= r.EnterFor" "true" .
mut "temperatura sin signo" codec8e.go "float64(int16(v)) / 100" "float64(uint16(v)) / 100" .
mut "un ping corta la conexión" ingest.go "h[0] != 0xFF" "true" . TestPing
mut "ACK aunque falle guardar" ingest.go 'return // silencio: ni 0 ni ACK parcial' '' ./pg TestBase
mut "0x00 con la base caída" ingest.go "if errors.Is(err, ErrUnknownDevice) {" "if err != nil {" ./pg TestImei
mut "lo viejo pisa el estado" pg/store.go "where excluded.ultimo_intento > estado_lectura.ultimo_intento" "" ./pg TestLoViejo
mut "ignora la huella repetida" pg/store.go "tag.RowsAffected() == 0" "tag.RowsAffected() < 0" ./pg TestAck
mut "ranura sin vigencia" pg/store.go "and r.ranura = \$2 and r.vigencia @> \$3::timestamptz" "and r.ranura = \$2" ./pg TestCambio
mut "acepta reloj adelantado" freshness.go "lag < -clockTolerance || " "" ./pg TestLoViejo
mut "el error borra el último válido" pg/store.go "case when excluded.hora is null then estado_lectura.valor else excluded.valor end" "excluded.valor" ./pg TestLoViejo
mut "un paquete imposible bloquea la cola" pg/store.go "if !permanent(err) {" "if true {" ./pg TestFecha
mut "acepta fechas de hace años" freshness.go "|| lag > maxAge" "" ./pg TestFecha
mut "calla la ranura sin vínculo" pg/store.go "if linked == 0 && m.Quality == Valid {" "if false {" ./pg TestRanura
# Lo mismo con el SQL. Va al final porque recrea la base que usan las de arriba.
mutsql(){ rm -rf $M; cp -r "$A/sql" $M; python3 - "$M/esquema.sql" "$2" "$3" <<'PY'
import sys; p,a,b=sys.argv[1:]; s=open(p).read(); assert a in s,a; open(p,'w').write(s.replace(a,b,1))
PY
 o=$(SIN_COSTE=1 timeout 60 uv run -q $M/prueba_permisos.py "${PG_DSN% dbname=*}" 2>&1 | grep '^FALLA'); if [ -n "$o" ]; then echo "detectado   $1  ← $(echo "$o" | head -1 | cut -c7-90)"; else echo "SOBREVIVE   $1"; fi; }
mutsql "se puede deshacer una revocación" "and revocado_en is null) with check (org_id = (select seg.propia()) and revocado_en is not null)" ") with check (org_id = (select seg.propia()))"
mutsql "una lectura puede escribir" "and (a.accion = 'write' or a.accion like 'admin.%') \$\$" '$$'
mutsql "quien ya no pertenece sigue viendo" "join seg.pertenencia pe on pe.usuario_id = a.usuario_id and pe.org_id = a.org_id join seg.usuario u on u.id = a.usuario_id and u.activo" ""
mutsql "particiones sin RLS" "if t.tabla like 'public.%'" "if false"
mutsql "funciones nuevas abiertas a todos" "alter default privileges revoke execute on functions from public;" ""
mutsql "sin particiones hacia atrás" "make_interval(months => t.atras)" "make_interval(months => 0)"
rm -rf $M

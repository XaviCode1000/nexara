# Pruebas

24 de diciembre de 2026 · Últimos resultados: [VERIFICACION.md](VERIFICACION.md)

---

## 1. La batería

```bash
mise run probar        # antes de cada commit
mise run probar-todo   # antes de cerrar una tarea
```

`probar.sh` también se ejecuta a mano: `cd contratos && mise exec -- ./probar.sh --todo`. mise pone el stack y el `[env]` (`PG_BIN`, `PG_DSN`, `PG_CTL`).

| Paso | Qué demuestra | Tiempo |
|---|---|---:|
| Contrato JSON | 12 comprobaciones; 8 son errores que debe rechazar | 1 s |
| Textos FR/AR/EN | 583 comprobaciones: plurales, cifras, horas y aislamiento | 1 s |
| Paquetes | Antigüedad, hash y origen de 107 paquetes | 4 s; la primera vez, 26 s |
| Permisos | 67 pruebas de aislamiento, sesión, diario y retiro del crudo | 9–12 s |
| Núcleo e ingestión | ACK, cortes, duplicados, reglas y sensores, con PostgreSQL real | 31 s |
| Carreras de datos (`--todo`) | Lo anterior, con el detector de Go | 40 s |
| 27 roturas (`--todo`) | Las pruebas fallan cuando deben | 32 s |

Usa una base desechable en el puerto 5544. **Todo va en serie:** dos a la vez dan fallos falsos.

---

## 2. Base para desarrollar

`probar.sh` borra la suya al terminar. Para lanzar pruebas sueltas hace falta otra, en el puerto **5440**, que mise crea y arranca en `.gps-pg/` (ignorada por git) y exporta ya como `PG_DSN` y `PG_CTL`:

```bash
mise run base          # crea .gps-pg/ si no existe y la arranca
mise run base-parar    # la para
```

**Solo para desarrollar:** no tiene contraseña. Las pruebas la paran y la arrancan (`PG_CTL`), y borran la base `prueba_permisos`. No guardes nada en ella. La primera vez, la base nace vacía: [la sección 3](#3-lanzar-una-sola-parte) empieza por `prueba_permisos.py`, que aplica el esquema.

---

## 3. Lanzar una sola parte

Desde `contratos/`, con la base de la sección 2. Si el shell no está activado por mise, prefija cada comando con `mise exec --`.

| Parte | Comando |
|---|---|
| Permisos. **Va primero:** crea la base que usan las demás | `uv run sql/prueba_permisos.py "host=127.0.0.1 port=5440 user=postgres"` |
| Núcleo, sin base | `cd go && go test .` |
| Una prueba con base | `cd go && go test -count=1 -v -run TestBaseParada ./pg` |
| Medir el ritmo | `cd go && go test -count=1 -v -run 'TestRitmo\|TestVarios' ./pg` |
| Entradas al azar, 90 s | `cd go && go test -run '^$' -fuzz FuzzDecode -fuzztime 90s .` |
| Vulnerabilidades de Go | `cd go && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` |
| Vulnerabilidades de paquetes | `cd suministro/bloqueo && pnpm audit` |
| Textos | `node ui/verificar_textos.mjs` |

Con `SIN_COSTE=1`, la prueba de permisos se salta la medición de tiempos.

---

## 4. Escribir una prueba

1. **Primero la prueba, y que falle.** Si nace verde, no prueba nada.
2. El nombre dice la regla: `TestLoViejoNoPisaElEstado`, no `TestCaso3`.
3. **Ninguna fecha fija.** Se cuenta desde hoy. La batería anterior caducaba el 1-1-2027.
4. Se prueba contra PostgreSQL real, no contra uno simulado.
5. Los datos son inventados. IMEI: `35630704244` + 4 cifras. MAC: `7CD9F40000` + 2.
6. Si la regla protege datos o aislamiento, añade su rotura a `mutantes.sh` y sube el número en `probar.sh`.

**Casos obligatorios según lo que cambies**

| Cambio | Caso mínimo |
|---|---|
| Tabla con datos de clientes | Otra empresa lee, inserta, modifica y borra: 0 filas |
| Ruta HTTP | Id ajeno = id inexistente. Sesión revocada = 401 |
| Decodificador | Trama oficial, trama cortada, valor de error y `FuzzDecode` |
| Regla | Hueco, reinicio a mitad, dato tardío y oscilación en el límite |
| Texto | Los tres idiomas y los seis plurales del árabe |
| Tarea periódica | Dos veces seguidas y con el reloj adelantado |

---

## 5. Cuando una prueba falla

- **Nunca** se debilita la prueba. Se arregla el código o se explica por qué la prueba está mal.
- `FALLA antigüedad`: espera a que el paquete cumpla 7 días. Solo un parche de seguridad va a [excepciones.txt](../contratos/suministro/excepciones.txt), con motivo y caducidad. En Python la espera la aplica `UV_EXCLUDE_NEWER=7 days` de `mise.toml`.
- `AdminShutdown` o conexiones cortadas: otra batería está en marcha.
- Falla una vez y luego pasa: es un fallo, no mala suerte. Repítela con `-count=20` y `-race`.

---

## 6. El reloj en el futuro

Comprueba que nada caduca. Se hizo el 24-12-2026 con [futuro.sh](../evidencias/2026-12-24/futuro.sh): adelanta el reloj de PostgreSQL con `libfaketime` y el de Go con una copia modificada de su librería. Hay que repetirlo al cambiar particiones, retención o sesiones.

## 7. Con el GPS real

Las nueve pruebas y su orden están en [PREGUNTAS.md](PREGUNTAS.md#3-qué-falta-probar). Cada captura se guarda como caso permanente, **cambiando antes el IMEI, la MAC y las coordenadas**, y recalculando el CRC.

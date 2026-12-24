# Tareas

24 de diciembre de 2026 · Alcance: [PRD.md](PRD.md) · Reglas para programar: [AGENTS.md](../AGENTS.md)

**Cómo usarlo**
- De una en una y en orden. Una tarea está hecha cuando pasa su comprobación **y** `./probar.sh --todo`.
- Los comandos se ejecutan desde `contratos/`. Los que nombran algo que aún no existe describen lo que **debe existir al terminar**.
- Las pruebas de Go con base necesitan `PG_DSN` y `PG_CTL`: `mise run base` deja la base de desarrollo lista ([detalle](TESTING.md#2-base-para-desarrollar)).
- `gps` es el binario nuevo: `go/cmd/gps` (DL-32).

---

## Hito 1

| # | Tarea | Depende de |
|---|---|---|
| **A** | **Base** | |
| [H1-01](#h1-01--repositorio-en-marcha) | Repositorio en marcha | — |
| [H1-02](#h1-02--binario-gps-y-configuración) | Binario `gps` y configuración | 01 |
| [H1-03](#h1-03--migraciones-y-contraseñas-de-los-roles) | Migraciones y contraseñas de los roles | 02 |
| [H1-04](#h1-04--cerrar-lo-que-quedó-abierto-en-la-base) | Cerrar lo que quedó abierto en la base | 03 |
| **B** | **Entrada de datos** | |
| [H1-05](#h1-05--simulador) | Simulador | 02 |
| [H1-06](#h1-06--gps-ingestar) | `gps ingestar` | 03, 05 |
| [H1-07](#h1-07--límites-de-entrada) | Límites de entrada | 06 |
| [H1-08](#h1-08--gps-tareas) | `gps tareas`: particiones y retiro del crudo | 04 |
| [H1-09](#h1-09--gps-decodificar) | `gps decodificar` | 06 |
| **C** | **Regla** | |
| [H1-10](#h1-10--tablas-de-reglas-e-incidentes) | Tablas de reglas e incidentes | 04 |
| [H1-11](#h1-11--gps-reglas) | `gps reglas` | 09, 10 |
| **D** | **API** | |
| [H1-12](#h1-12--entrar-y-salir) | Entrar y salir | 04 |
| [H1-13](#h1-13--activos-en-vivo) | Activos en vivo | 09, 12 |
| [H1-14](#h1-14--histórico-y-alertas) | Histórico y alertas | 11, 13 |
| [H1-15](#h1-15--ataques-por-http) | Ataques por HTTP | 14 |
| **E** | **Interfaz** | |
| [H1-16](#h1-16--maqueta-en-navegadores-reales) | Maqueta en navegadores reales | 01 |
| [H1-17](#h1-17--react-entrar-y-lista) | React: entrar y lista | 13, 16 |
| [H1-18](#h1-18--ficha-y-alerta) | Ficha y alerta | 14, 17 |
| [H1-19](#h1-19--mapa) | Mapa | 17 |
| **F** | **Cierre** | |
| [H1-20](#h1-20--la-cadena-entera) | La cadena entera | todas |

---

### H1-01 · Repositorio en marcha
**Hacer:** instalar lo que pide el [README](../README.md) (`mise install`), pasar la batería en tu ordenador, `git init` y primer commit.
**Aceptación**
- Un clon recién hecho pasa la batería sin tocar nada.
- `.env` no se puede subir por error.
```bash
mise run probar-todo; echo "salida $?"                                        # salida 0
git clone -q . /var/tmp/clon && (cd /var/tmp/clon && mise run probar); echo "salida $?"
touch .env && git check-ignore .env                                           # imprime .env
```

### H1-02 · Binario `gps` y configuración
**Hacer:** `go/cmd/gps` con subórdenes. La configuración sale solo de variables de entorno, según [.env.example](../.env.example).
**Aceptación**
- Si falta una variable obligatoria, termina con código 2 y dice **cuál**, sin mostrar valores.
- Ningún registro ni error contiene una contraseña ni un DSN entero.
- El núcleo sigue sin dependencias.
```bash
cd go && go test ./cmd/... && go build -o /var/tmp/gps ./cmd/gps
env -i /var/tmp/gps ingestar; echo "salida $?"                         # salida 2 y el nombre de la variable
```

### H1-03 · Migraciones y contraseñas de los roles
**Hacer:** `gps migrar` aplica `sql/migraciones/0001_*.sql`, `0002_*.sql`… La 0001 es el `esquema.sql` actual, que pasa a esa carpeta (DL-33). Hay que actualizar su ruta en `probar.sh`, `prueba_permisos.py` y `mutantes.sh`.
**Aceptación**
- Base vacía → esquema completo. Repetirlo no cambia nada.
- Funciona también si los roles `app_*` ya existen: son comunes a todas las bases del servidor.
- Dos a la vez: una espera a la otra. Si un archivo falla, no queda a medias.
- Un archivo ya aplicado y modificado después se detecta por su hash y detiene el arranque.
- Ningún SQL contiene contraseñas. Un rol sin contraseña no puede entrar por red.
```bash
cd go && go test -run TestMigrar ./cmd/gps
```

### H1-04 · Cerrar lo que quedó abierto en la base
**Hacer:** una migración y dos arreglos en `go/pg/store.go`, para los defectos conocidos ([lista](VERIFICACION.md#4-defectos-conocidos-sin-corregir)).
**Aceptación**
- `seg.abrir` rechaza una acción que no esté en la lista: `asset.live`, `asset.history`, `write`, `export`, `admin.permiso`, `admin.sesion`.
- `app_api`, `app_ingest` y `app_audit` solo pueden conectarse a la base del proyecto.
- Falta de partición (SQLSTATE 23514) ya no se trata como «dato imposible»: el paquete queda pendiente.
- La posición guardada es idéntica a la recibida: se redondea, no se trunca.
- Cada punto tiene su prueba y su rotura en `mutantes.sh`.
```bash
./probar.sh --todo
```

### H1-05 · Simulador
**Hacer:** `go/cmd/simulador`. Reutiliza el GPS falso de `go/pg/acceptance_test.go`, que pasa a un paquete común.
**Aceptación**
- N equipos, con ruta y temperatura repetibles a partir de una semilla.
- Escenarios: normal, 2 h sin red, error de sensor (25000), reenvío repetido, ping `0xFF`, puerta abierta 3 min, rotura de 30 min.
- Al terminar imprime cuántos registros le han confirmado.
- Las pruebas actuales siguen pasando con ese mismo código.
```bash
cd go && go test ./internal/simgps ./pg && go run ./cmd/simulador --ayuda
```

### H1-06 · `gps ingestar`
**Hacer:** el proceso que escucha y usa `contratos.Ingest` con valores de producción: `MaxFrame` 1.300, `SaveFor` 5 s, `Idle` 360 s, 10 s para enviar el IMEI (DL-35).
**Aceptación**
- `kill -9` a mitad de carga: confirmados = guardados.
- Una parada normal termina de guardar lo que tiene en la mano y sale en menos de 10 s.
- Un equipo que solo manda pings cada 60 s durante 30 min sigue conectado. Hoy el ping no renueva el plazo.
- El mismo IMEI en una segunda conexión: gana la nueva y queda anotado (CC-8).
```bash
cd go && go test -run TestIngestar ./cmd/gps
```

### H1-07 · Límites de entrada
**Hacer:** tope de conexiones total y por IP, y tope a los IMEI desconocidos.
**Aceptación**
- 5.000 conexiones mudas desde una IP no impiden que un GPS bueno entre y reciba su ACK.
- 2.000 IMEI inventados no crean más de 100 filas por IP y hora.
- El tope por IP es configurable: varios GPS pueden salir por la misma IP de la operadora.
```bash
cd go && go test -run TestLimites ./cmd/gps
```

### H1-08 · `gps tareas`
**Hacer:** cada día, `seg.asegurar_particiones` y `seg.retirar_crudo`, con el rol nuevo `app_tareas` (DL-38).
**Aceptación**
- Con el reloj adelantado 40 días, la ingestión sigue guardando.
- `app_tareas` no puede leer telemetría, sesiones ni el diario.
- Quedan menos de 40 días de particiones, o un mes no se puede retirar → error visible en el registro.
- Ejecutarla dos veces no cambia nada.
```bash
cd go && go test -run TestTareas ./cmd/gps
```

### H1-09 · `gps decodificar`
**Hacer:** el bucle que llama a `Store.ProcessNext`.
**Aceptación**
- Matarlo a mitad no pierde ni repite registros.
- Con la base caída espera y sigue; no gasta CPU en vacío.
- Expone el atraso: paquetes pendientes y edad del más antiguo.
```bash
cd go && go test -run 'TestDecodificar|TestVariosDecodificadores' ./cmd/gps ./pg
```

### H1-10 · Tablas de reglas e incidentes
**Hacer:** migración con `regla`, `estado_regla`, `incidente` y `aviso`, todas con RLS.
**Aceptación**
- Un aviso tiene clave única: regla + activo + sensor + inicio + tipo.
- Otra empresa: 0 filas al leer y 0 al escribir. La matriz de `prueba_permisos.py` las incluye sola.
- Leer alertas queda en el diario.
```bash
uv run sql/prueba_permisos.py "host=127.0.0.1 port=5440 user=postgres"
```

### H1-11 · `gps reglas`
**Hacer:** ejecutar `Rule.Step` y `Replay` por sensor y en orden, guardando su estado. `Tick` («sin datos») es del piloto.
**Aceptación**
- 30 min fuera de rango: **una** alerta. 3 min: **ninguna**. Oscilación en el límite: una.
- Reiniciarlo en cualquier punto no duplica ni pierde avisos.
- Rotura durante 2 h sin red: un incidente «detectado después», con su hora real.
- Un hueco sin datos no cuenta como tiempo fuera de rango.
```bash
cd go && go test -run TestReglas ./cmd/gps && go test -run 'Test.*(Puerta|Excursion|Oscilacion|Hueco)' .
```

### H1-12 · Entrar y salir
**Hacer:** `gps api` con `POST /api/v1/sesion` y `DELETE /api/v1/sesion` (DL-34), y una orden para crear usuarios de prueba.
**Aceptación**
- Correo inexistente y contraseña mala: misma respuesta y tiempo parecido.
- 5 fallos en 15 min por cuenta frenan los intentos; también hay límite por IP.
- Cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Lax`. Un `POST` con otro `Origin` se rechaza.
- Salir invalida la sesión en la base al instante.
```bash
cd go && go test -run TestSesion ./cmd/gps
```

### H1-13 · Activos en vivo
**Hacer:** `GET /api/v1/activos`, con la forma de [live.ejemplo.json](../contratos/ui/live.ejemplo.json).
**Aceptación**
- Una petición = una transacción abierta con `seg.abrir` o `seg.continuar` (DL-37).
- Un `org_id` en la URL, el cuerpo o una cabecera se **rechaza con 400**. La organización sale de la sesión; si el usuario tiene varias, se elige al entrar.
- Sin permiso de posición: `position: null` y el motivo.
- 100 activos: p95 menor de 300 ms en local.
```bash
cd go && go test -run TestActivos ./cmd/gps
```

### H1-14 · Histórico y alertas
**Hacer:** `GET /activos/{id}/lecturas`, `GET /alertas` y `POST /alertas/{id}/me-ocupo`.
**Aceptación**
- 24 h como máximo por petición, con los huecos señalados.
- Cada consulta deja una fila en el diario, con activo e intervalo.
- «Me ocupo» guarda quién y cuándo, y no cierra la alerta. Un `lector` no puede usarlo.
```bash
cd go && go test -run 'TestHistorico|TestAlertas' ./cmd/gps
```

### H1-15 · Ataques por HTTP
**Hacer:** una prueba que recorre **todas** las rutas registradas con una sesión de otra empresa.
**Aceptación**
- Id ajeno e id inexistente dan la misma respuesta: 404.
- Sesión revocada, caducada, de un usuario desactivado o expulsado: 401 en la siguiente petición.
- Una ruta nueva sin caso en la prueba la pone en rojo.
- 200 peticiones a la vez de dos empresas: ninguna respuesta mezclada.
```bash
cd go && go test -race -run TestAtaques ./cmd/gps
```

### H1-16 · Maqueta en navegadores reales
**Hacer:** abrir [maqueta.html](../contratos/ui/maqueta.html) en árabe en Chrome, Firefox y Safari. **Es lo primero de la interfaz:** decide si se usa `<bdi>` o controles Unicode.
**Aceptación**
- «2–8 °C», «-18.4 °C», horas y matrículas se leen bien en los tres. Captura de cada uno en `evidencias/`.
- El resultado queda escrito en [DECISIONS.md](DECISIONS.md).
```bash
xdg-open ui/maqueta.html      # comprobación a ojo; en Safari hace falta un Mac o un iPhone
```

### H1-17 · React: entrar y lista
**Hacer:** `contratos/web`, con las versiones exactas de [suministro/bloqueo](../contratos/suministro/bloqueo/package.json). `gps api` sirve los archivos.
**Aceptación**
- La lista muestra nombre, matrícula, temperatura y frescura, sin esperar al mapa.
- Un dato vencido muestra «—» y la hora del último válido, también sin red.
- FR, AR y EN con `mensajes.json`; `lang` y `dir` cambian juntos.
- Código inicial de 150 KB comprimidos como máximo. CSP sin `unsafe-inline`.
- `probar.sh` incluye el paquete nuevo.
```bash
cd web && pnpm install --frozen-lockfile && pnpm run build && pnpm test
```

### H1-18 · Ficha y alerta
**Hacer:** ficha del activo con sus sensores uno a uno, histórico de 24 h y «Me ocupo».
**Aceptación:** dos toques desde la alerta hasta «Me ocupo». Se maneja solo con teclado. Los huecos se ven como huecos.
```bash
cd web && pnpm test && pnpm run e2e
```

### H1-19 · Mapa
**Hacer:** MapLibre con un archivo PMTiles de Argelia servido por `gps api`.
**Aceptación**
- Ninguna petición sale a otro dominio.
- Etiquetas en árabe legibles y bien unidas.
- Actualizar no mueve el mapa ni la selección. Si el mapa falla, la lista sigue.
- Atribución de OpenStreetMap visible.
```bash
cd web && pnpm run e2e -- mapa
```

### H1-20 · La cadena entera
**Hacer:** `demo.sh` arranca base, procesos y simulador, y comprueba los cuatro puntos de [«Está hecho cuando»](PRD.md#está-hecho-cuando).
**Aceptación:** sale con 0 en un clon recién hecho. Se repite tres veces seguidas sin fallos. Los tiempos de cada tramo quedan en `evidencias/`.
```bash
for i in 1 2 3; do ./demo.sh || break; done; echo "salida $?"
```

---

## Después del Hito 1, resumido

**Piloto** (necesita el GPS real)
1. Las nueve [pruebas de hardware](PREGUNTAS.md#3-qué-falta-probar). **Primero esto:** pueden cambiar el diseño.
2. Codec 8; humedad, batería, puerta y movimiento del EYE.
3. Alta de sensor con lectura real y corrección de vínculos equivocados.
4. Posición heredada para remolques sin GPS.
5. Correo con reintentos y agrupación. Regla «sin datos».
6. Segundo factor y pantalla de sesiones.
7. Alta de cliente con identidad verificada.
8. Segundo servidor, copia diaria, restauración ensayada y vigilancia externa.

**Vendible**
Viajes, geocercas (evaluadas fuera de SQL), informes PDF y Excel, exportación para ARPCE, perfil farmacia y calibraciones.

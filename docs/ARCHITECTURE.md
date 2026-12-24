# Arquitectura

24 de diciembre de 2026 · Decisiones: [DECISIONS.md](DECISIONS.md) · Qué se construye y en qué orden: [PRD.md](PRD.md) y [BACKLOG.md](BACKLOG.md) · Resultados de las pruebas: [VERIFICACION.md](VERIFICACION.md)

**La idea en una frase:** lo que dura es el dato crudo y los contratos; todo lo demás se cambia pieza a pieza sin tocar el núcleo.

**[P]** = probado el 24-12-2026 con GPS simulado. **[D]** = decidido, sin probar. **[H]** = necesita el GPS real.

1. [Qué existe](#1-qué-existe-y-qué-no) · 2. [Recorrido](#2-el-recorrido-de-un-dato) · 3. [Piezas](#3-las-piezas) · 4. [Capacidad](#4-hasta-dónde-llega-un-solo-proceso) · 5. [Fallos](#5-qué-pasa-cuando-algo-falla) · 6. [Permisos](#6-permisos-sesión-y-diario) · 7. [Datos](#7-cuánto-vive-cada-dato) · 8. [Interfaz](#8-contratos-de-interfaz) · 9. [Idiomas](#9-fr-ar-en-y-horas) · 10. [Dependencias](#10-dependencias-y-publicación) · 11. [Hasta 2050](#11-de-2026-a-2050)

---

## 1. Qué existe y qué no

| Existe y está probado | No existe todavía |
|---|---|
| Recepción TCP con ACK solo tras guardar | API HTTP |
| Decodificador de Codec 8 Extended | **Decodificador de Codec 8** (se guarda y confirma, no se interpreta) |
| Crudo, histórico y estado actual en PostgreSQL | Proceso que ejecuta las reglas y guarda su estado |
| Motor de reglas, como funciones puras | Envío real de avisos |
| Permisos por fila, sesión y diario de accesos | Interfaz React (hay una maqueta HTML) |
| Textos en FR, AR y EN | Mapa real, copias, segundo servidor, vigilancia |

**El GPS es simulado.** El código son contratos con pruebas, no un producto: [contratos/](../contratos/LEEME.md). Un comando lo repite todo en unos 2 minutos.

**No existe ningún programa ejecutable** (`main`). Hoy solo hay paquetes, esquema y pruebas. El producto crece dentro de `contratos/go`, en subcarpetas `cmd/` (DL-32).

---

## 2. El recorrido de un dato

```
GPS ──TCP──▶ Ingestión ──▶ paquete crudo ──▶ ACK al GPS
                                 │ (después, sin prisa)
                                 ▼
                           Decodificador ──▶ registro único (sin duplicados)
                                                 │
                       ┌─────────────────────────┼──────────────────┐
                       ▼                         ▼                  ▼
                   histórico               estado actual       motor de reglas ──▶ aviso
                       └────────────┬────────────┘
                                    ▼
                    permisos por fila + diario de lecturas
                                    ▼
                              API ──▶ interfaz FR/AR/EN
```

**Tres reglas que no se negocian**
1. **El ACK sale solo después de guardar en disco.** El decodificador nunca lo bloquea.
2. **El crudo no se modifica.** Si un decodificador tenía un fallo, se corrige y se vuelve a pasar.
3. **El núcleo solo usa la librería estándar de Go.** Una prueba falla si alguien importa otra cosa.

**Tres principios ante el fallo:** «no sé» nunca se convierte en «bien». Nada se descarta en silencio. Un fallo nuestro no se presenta como un fallo del cliente.

---

## 3. Las piezas

Cada pieza cumple un contrato ([ports.go](../contratos/go/ports.go), [esquema.sql](../contratos/sql/esquema.sql)) y se cambia sin tocar las demás. *Latente* = el contrato lo admite, pero no se construye.

| Pieza · contrato | Hito 1 y piloto | Latente | Qué justifica cambiar o escalar |
|---|---|---|---|
| **Ingestión** · `RawStore`, `DeviceRegistry` | Un proceso Go, TCP. Codec 8 y 8E se guardan y confirman | UDP, MQTT, TLS, varios nodos | ACK p99 > 2 s durante 10 min, o un cliente con equipos que no hablan TCP |
| **Decodificador** · `Decoder` | Teltonika 8E; Codec 8, en el piloto | Otros fabricantes, Codec 12/13/14/16 | Primer contrato con otro GPS. Añadir procesos si la puesta al día tras 2 h de corte pasa de 15 min |
| **Crudo** · `seg.paquete_crudo` | PostgreSQL, 90 días, partición mensual | Archivo barato en ficheros | Crudo > 40 % del disco |
| **Histórico** · `TelemetryStore` | PostgreSQL con particiones mensuales | Resúmenes por hora, ClickHouse | > 500 GB en uso, o p95 de «24 h de un sensor» > 500 ms |
| **Estado actual** · `estado_lectura`, `estado_posicion` | Una fila por sensor y por activo | Caché en memoria | p95 del mapa > 300 ms con índices revisados |
| **Reglas** · `Rule.Step`, `Tick`, `Replay` | Rango y tardío; «sin datos», en el piloto | Puerta, geocercas, combinadas | Retraso p95 > 30 s. **Se reparte por sensor; no se reescribe** |
| **Avisos** · `Notifier` | Aviso en la app; correo, en el piloto. Cola en PostgreSQL | SMS, WhatsApp, webhook firmado | > 1 % sin entregar en 10 min |
| **Cola** · tabla con `SKIP LOCKED` | La misma base | NATS JetStream | Más de un nodo de ingestión |
| **Permisos** · `AssetReader`, RLS | Plataforma → cliente, y entre empresas | Distribuidor y subdistribuidor, **escritos y apagados** | Primer distribuidor firmado |
| **Diario** · `seg.acceso` | Cada consulta de histórico; mapa en vivo cada 5 min | Copia externa firmada | Exigencia de un cliente o del regulador |
| **Mapa** · `MapSource` | MapLibre y PMTiles en servidor propio | Rutas, tráfico, satélite | Un cliente paga por direcciones exactas o tráfico |
| **Interfaz** · [JSON de `live`](../contratos/ui/live.ejemplo.json) | React + TanStack, adaptada a móvil | App nativa | > 30 % de usuarios diarios pierden avisos por no tener app |
| **Idiomas** · [mensajes.json](../contratos/ui/mensajes.json) | FR, AR, EN | Otros | Un país nuevo |

Los umbrales son propuestas mías, no medidas de clientes. Se ajustan en el piloto.

**No se construye ahora:** microservicios, Kafka, Kubernetes, ClickHouse, app nativa, multirregión, IA ni marca blanca. Añaden operación diaria sin resolver un problema del primer cliente.

---

## 4. Hasta dónde llega un solo proceso

Medido el 24-12-2026 en 2 CPU, 2 GB y disco local, PostgreSQL 18.7, con un sensor por trama [P]. Tres pasadas.

| Medida | Resultado |
|---|---|
| Guardar crudo | 28.994–31.687 registros/s |
| Decodificar, un proceso | 1.694–1.836 registros/s |
| Con dos | 3.105–3.365 registros/s |
| Con cuatro | 3.623–3.819 registros/s: las 2 CPU están llenas |

El límite es **recuperarse de un corte**, no el día a día. Cálculo con un registro cada 30 s, 2 h de corte, 1.700/s con un decodificador y 3.200/s con dos:

| Equipos | Carga normal | Puesta al día con uno | Con dos |
|---:|---:|---:|---:|
| 1.000 | 33/s | 2,4 min | 1,3 min |
| 5.600 | 187/s | **15 min: añadir el segundo** | 7,4 min |
| 10.600 | 353/s | 31 min | **15 min: más CPU o escritura por lotes** |

- Con varios decodificadores el resultado es idéntico: nada perdido ni repetido [P].
- **Sin medir:** tramas con cuatro sensores, que irán más lentas.
- **Transacciones largas:** pueden hinchar la tabla de la cola ([Brandur](https://brandur.org/postgres-queues)). Con una abierta 25 s medí 925 y 1.624/s, contra 1.468 y 1.551/s sin ella: **no concluyente** a esta escala. Regla: ninguna transacción de más de 30 s contra la base principal.

---

## 5. Qué pasa cuando algo falla

### Datos sin conexión o fuera de orden

| Situación | Regla | Estado |
|---|---|---|
| Llegan 2 h de datos juntos | Se guardan con su hora de medición y su hora de llegada | [P] |
| Un dato viejo llega después de uno nuevo | Entra en el histórico. **No cambia el estado actual** | [P] |
| En esas 2 h hubo una rotura de frío | Incidente «detectado después», con inicio y fin reales. Un solo aviso | [P] |
| Hueco sin mediciones | No cuenta como tiempo dentro ni fuera de rango | [P] |
| Registro repetido | Se reconoce por equipo, hora y huella. Se confirma y no se duplica | [P] |
| Hora adelantada más de 5 min, o de hace más de 180 días | Cuarentena: ni estado, ni histórico visible, ni alertas | [P] |

El tope de 180 días sale de la memoria declarada de un FMC130: unos 146 días a un registro cada 30 s.

### Sensores Bluetooth

| Situación | Regla | Estado |
|---|---|---|
| Dos GPS oyen el mismo sensor | Dos lecturas con su GPS de origen y **un solo estado**, el más reciente | [P] |
| Se cambia el sensor de una ranura | Cada lectura va al sensor vinculado **a esa hora** | [P] |
| Dos sensores en la misma ranura a la vez | La base lo rechaza | [P] |
| Sensor instalado y sin registrar | Se apunta en `seg.sin_vinculo`. Al registrarlo **se recupera desde el crudo, si no han pasado 90 días** | [P] |
| Error del sensor (25000/25001) | Se conserva la última lectura válida **con su hora**; empieza a contar «sin datos» | [P] |
| La ranura del GPS no coincide con la registrada | Se lee la configuración real al instalar y cada mes | [H] |

**Límite:** en modo MAC la trama trae la ranura (1 a 4), no la MAC. Si alguien reconfigura el GPS a mano, los datos no lo delatan. Por eso existe la columna `verificada`.

### GPS, red y servidor

| Situación | Regla | Estado |
|---|---|---|
| El GPS manda un byte `0xFF` entre tramas (*Network ping*) | Se ignora, hasta 64 seguidos. Antes rompía la trama siguiente y se perdía la conexión | [P] |
| No existe la partición del mes | Sin ACK y sin guardar. Se recupera al crearla | [P] |
| IMEI no registrado | Responde `0x00`, apunta el intento y no guarda telemetría | [P] |
| Base caída | **Silencio.** «No lo sé» no es «no te conozco» | [P] |
| La base rechaza la escritura | Sin ACK; el GPS conserva el dato | [P] |
| Corte brusco con 60 equipos | 2.400 confirmados = 2.400 guardados | [P] |
| Trama corrupta | Sin ACK. A la tercera seguida, cierre | [P] el ACK |
| Formato desconocido con CRC correcto | Se guarda y se confirma, para decodificarlo más adelante | [P] |
| Caída nuestra de 40 min con 1.000 equipos | **0** avisos de desconexión; sin esta regla, 1.000 falsos | [P] |
| El GPS reenvía si no recibe ACK, con los mismos bytes | **Es un supuesto (S-06). Todo lo anterior depende de él** | [H] |

### Dos servidores desde el primer cliente [D]

El ACK borra el dato del GPS. Si después se rompe el único disco, ese dato no existe en ningún sitio.

- Copia continua y **asíncrona** al segundo servidor, los dos en Argelia. Un segundo servidor caído no detiene los ACK.
- **Precio:** si el primero se pierde del todo, faltan los últimos segundos ya confirmados. Alarma si el retraso supera 60 s.
- El segundo no toma el mando solo: lo decide una persona. Dos servidores activos a la vez es peor que unos minutos de parada, porque el GPS guarda mientras tanto.
- La réplica **no sustituye a la copia de seguridad**: un borrado por error también se replica. Copia diaria aparte, y restauración ensayada cada mes.

**El IMEI no es una contraseña.** Está impreso en la etiqueta, y con solo conocerlo se puede guardar una posición falsa [P]. **Falta construir** (H1-07): límite de conexiones por IP e IMEI, y aviso si el mismo IMEI aparece en dos sitios. La solución fuerte es TLS o una red privada de la operadora [H].

---

## 6. Permisos, sesión y diario

Todo lo impone la base de datos, así que un error en la API no puede saltárselo. **67 de 67 pruebas** ([prueba](../contratos/sql/prueba_permisos.py)).

| Regla | Detalle |
|---|---|
| Sin declarar quién, qué y para qué | **0 filas** |
| Jerarquía | Plataforma → distribuidor → subdistribuidor → cliente. En la v1 solo actúan plataforma y cliente; el interruptor está apagado y cambiarlo no migra datos |
| Ver hacia abajo | No permite escribir hacia abajo |
| Entre empresas | Permiso por activo y por tipo de dato. El dueño del remolque ve la temperatura; la posición, solo si el dueño del camión la concede |
| **Sesión** | 30 días **sin uso** por dispositivo; usarla la renueva. Revocarla corta también lo ya abierto |
| **Doble factor** | Solo para administrar (incluye conceder permisos) y exportar. Vale 12 h |
| Diario | Una fila por consulta de histórico; mapa en vivo, una cada 5 min. Nadie lo modifica, ni el dueño de las tablas |
| Soporte | Exige escribir un motivo |
| Quitar a alguien de la organización, o desactivarlo | Corta también lo que ya tenía abierto |
| Conceder y revocar | Conceder exige administrar y segundo factor. **Una revocación no se deshace**: hay que volver a conceder |
| Particiones y funciones nuevas | Nacen cerradas: RLS sin políticas en cada partición, y ninguna función se puede ejecutar sin permiso explícito |

Leer 1.000 lecturas pasa de 1,5–1,8 ms a 2,5–3,6 ms (p50, tres medidas). El diario ocupa entre 659 y 847 bytes por fila: con el mapa abierto 8 h al día, unos 63–81 KB por usuario.

**Límites conocidos**
- Un superusuario de PostgreSQL sí puede alterar el diario. Nadie debe usar esa cuenta a diario.
- La acción es texto libre: `seg.abrir` acepta una inventada (H1-04).
- Un permiso entre empresas deja ver también lo anterior a su fecha de inicio. Decisión pendiente: [PREGUNTAS.md](PREGUNTAS.md).

---

## 7. Cuánto vive cada dato

| Dato | Plazo inicial | Nota |
|---|---|---|
| **Crudo** | 90 días | Se borra por meses completos: en la práctica, entre 90 y 121. **Un mes con paquetes sin decodificar o con error no se borra solo** y avisa [P] |
| Clave contra duplicados | 7 meses | Más que el crudo, a propósito: un GPS puede reenviar datos de hace 146 días |
| Posiciones | 12 meses | Por organización |
| Temperatura | 12 meses; **5 años en farmacia** | Interpretación de la norma, por confirmar |
| Diario de accesos | 1 año como mínimo | Exigido por el pliego |

**Consecuencia que conviene tener presente:** a partir de los 90 días ya no se puede corregir un dato mal decodificado ni recuperar un sensor sin registrar. Por eso ambas cosas deben avisar en días, no en meses.

**Tarea diaria, imprescindible:** `seg.asegurar_particiones(hoy)` crea las del mes en curso y los 2 siguientes. **Sin partición no se guarda, y sin guardar no hay ACK**: la ingestión se para entera. El esquema anterior las traía escritas hasta diciembre de 2026 y se habría detenido el 1-1-2027 ([prueba](VERIFICACION.md)). Falta el proceso que la llame (H1-08).

---

## 8. Contratos de interfaz

Maqueta sin servidor: [maqueta.html](../contratos/ui/maqueta.html). Los datos son inventados y el mapa es un dibujo.

### Flujos antes que pantallas

| Pregunta del usuario | Camino | Listo cuando |
|---|---|---|
| ¿Dónde está y a cuánto está? | Abrir → lista | 0 toques para ver la temperatura; 1 para el detalle |
| Me han avisado, ¿qué hago? | Aviso → ficha → «Me ocupo» o «Silencio 1 h» | 2 toques desde el aviso |
| No llega un dato, ¿de quién es el fallo? | Desconexiones | La causa se lee sin llamar a soporte |
| ¿Puedo demostrar qué pasó? | Ficha → periodo → descargar *(sin maqueta)* | El informe muestra también los huecos |
| He montado un sensor, ¿funciona? | Activo → añadir sensor *(sin maqueta)* | No se cierra el alta sin una lectura real |

### Frescura por sensor

Cada dato llega con `observed_at`, `received_at`, `fresh_until` y `lost_at`. **El servidor decide los umbrales; la pantalla solo compara horas.**

| Estado | Cuándo | Qué se ve |
|---|---|---|
| **Al día** | Hasta 2 veces la cadencia (60 s si mide cada 30 s) | Valor, `●` |
| **Con retraso** | Hasta 5 min o 3 cadencias, lo que sea mayor | Valor y hora, `◐` |
| **Sin datos** | A partir de ahí | **«—» en lugar del valor**; debajo, el último válido con su hora, `○` |
| **Nunca recibido** | Sin ninguna lectura | «—», sin hora inventada |

- Cada sensor tiene la suya. No existe una «última conexión» que los cubra a todos.
- El dato envejece aunque el móvil no tenga red: hora del servidor más el reloj interno, nunca la hora del teléfono.
- La hora es la del GPS, porque el EYE no envía la suya. La ficha lo dice.
- El estado nunca depende solo del color.

### Mapa y ficha

- **La lista aparece primero y funciona sin mapa.**
- Actualizar no mueve el mapa, ni el zoom, ni la selección. Si un filtro oculta activos, se lee «42 de 50».
- Sin permiso de posición no hay marcador, y la ficha dice quién no la comparte. La temperatura sigue visible.
- Un grupo de marcadores toma **el peor estado** que contiene *(sin maqueta)*.
- Orden de la ficha: nombre y matrícula → estado del GPS → alerta abierta → sensores, uno a uno.

### Alertas sin exceso

| Regla | Valor aceptado | Prueba |
|---|---|---|
| Tiempo fuera antes de avisar | **10 min** | Puerta abierta 3 min: 0 avisos |
| Tiempo dentro antes de cerrar | **10 min** | Excursión de 3 h: 360 lecturas fuera, **2 avisos** |
| Margen para volver | **0,5 °C** | Oscilación de 4 h: 16 avisos sin margen, **1 con él** |
| Causa común | Agrupados | 126 señales, **2 mensajes** |
| Silencio | 1 h | Retiene el envío; **la detección sigue** |

Tres grupos: **en curso**, **detectadas después** y **terminadas**. «Me ocupo» guarda quién y cuándo, pero no cierra la alerta: solo la cierra la temperatura.

### Desconexiones: una sola causa

Se busca en este orden y se muestra la primera que se cumple.

| Causa | Texto | A quién se avisa |
|---|---|---|
| 1. Nuestra plataforma | «Problema de nuestro lado desde las 11:21» | A nosotros. **Nunca a clientes** |
| 2. El teléfono sin red | «Está sin conexión. Datos de las 11:30» | A nadie |
| 3. El GPS no responde | «GPS sin señal desde las 09:12. Sus sensores también» | Un aviso por GPS, no uno por sensor |
| 4. Error del sensor | «Error del sensor. Última lectura válida…» | Cliente, si supera el tiempo sin datos |
| 5. Sensor no oído | «Sensor no detectado. El GPS sí responde» | Ídem |
| 6. Reloj del GPS incorrecto | «Datos apartados» | A nosotros |

### Presupuesto para mala cobertura

| Medida | Límite propuesto |
|---|---|
| Lista visible a 1 Mbit/s | 3 s |
| Código inicial, sin mapa | 150 KB comprimidos |
| Mapa, cargado aparte | 465 KB (MapLibre 6.22.0): unos 3,7 s a 1 Mbit/s |
| Actualización en vivo | Cada 15 s y solo cambios. Con la pestaña oculta, se detiene |
| Botones | 40 px de alto como mínimo |

---

## 9. FR, AR, EN y horas

Sin aislar, **7 de 8 textos de prueba se desordenan** en árabe: «2–8 °C» se lee «C° 8–2». Con aislamiento, ninguno [P].

| # | Regla | Cómo se comprueba |
|---:|---|---|
| 1 | `lang` y `dir` van en `<html>` y cambian juntos | 36 capturas |
| 2 | **Toda variable va aislada:** `<bdi dir="ltr">` para cifras, horas, rangos y matrículas; `<bdi>` para nombres | Falla si hay una cifra fuera |
| 3 | En correo, SMS y notificaciones: U+2066 o U+2068, y U+2069 al cerrar | [verificar_textos.mjs](../contratos/ui/verificar_textos.mjs) |
| 4 | Nadie escribe esos controles a mano en una traducción | Ídem |
| 5 | Solo propiedades lógicas de CSS (`inline-start`), salvo la posición en el mapa | Revisión automática |
| 6 | **El mapa no se refleja.** La flecha de «volver», sí | Captura |
| 7 | **Frases completas, nunca trozos pegados.** El árabe tiene seis plurales | Falta un plural = fallo |
| 8 | Cifras 0–9 forzadas (`numberingSystem: 'latn'`). `ar-MR` y `ar-EG` dan otras por defecto | Ídem |
| 9 | Hora de 24 h forzada (`hourCycle: 'h23'`). `fr-DZ` y `fr-TN` dan 12 h por defecto | Ídem |
| 10 | Rangos negativos con puntos: «-25…-15 °C» | Captura |
| 11 | **El desfase horario lo manda el servidor** (`time_zone` en el JSON), no el teléfono | Ídem |
| 12 | Etiquetas del mapa: `name:ar`, luego `name:fr`, luego `name`. [MapLibre](https://github.com/maplibre/maplibre-gl-js/blob/main/CHANGELOG.md) dibuja árabe sin plugin desde la 6.9.0 | **Falta probarlo** |

**Sobre la regla 11.** Marruecos pasó a UTC+0 permanente el 20-9-2026 ([IANA](https://data.iana.org/time-zones/tzdb/NEWS)). Un Node con la base horaria antigua todavía le suma una hora. En un historial de temperatura, eso es un dato falso.

**Sin comprobar**
- `<bdi>` en Chrome, Safari y Firefox. Obscura lo ignora, así que las capturas usan controles Unicode.
- El árabe lo he escrito yo: necesita revisión nativa.
- Lector de pantalla, teclado y contraste. Ningún usuario real ha visto la maqueta.

---

## 10. Dependencias y publicación

Caso de referencia: [TanStack, 2026](https://tanstack.com/blog/npm-supply-chain-compromise-postmortem) ([aviso](https://github.com/advisories/GHSA-g7cv-rxg3-hmpx)). Los paquetes maliciosos salieron del propio flujo de publicación del proyecto. **Una procedencia válida no basta; esperar unos días sí ayuda.**

| Regla | pnpm | Go | Python (`uv`) |
|---|---|---|---|
| Versión exacta y archivo de bloqueo | `saveExact`, `pnpm install --frozen-lockfile` | `go.mod`, `go.sum` | PEP 723 en cada script, versión exacta; **sin `uv.lock`** |
| Hash de cada paquete | `resolution.integrity` sha512 en `pnpm-lock.yaml` | `go mod verify` | **Sin hashes: hueco conocido** |
| Espera de 7 días | `minimumReleaseAge: 10080` + [verificar.py](../contratos/suministro/verificar.py) | [verificar.py](../contratos/suministro/verificar.py) | `UV_EXCLUDE_NEWER=7 days` en `mise.toml` |
| Sin scripts de instalación | `ignoreScripts`, `strictDepBuilds`, `allowBuilds` vacío | No existen | Preferir paquetes compilados |
| Solo del registro oficial | `blockExoticSubdeps`, registry en `.npmrc`, `verificar.py` | Proxy oficial | Un solo índice |

**Hueco comprobado:** con `--frozen-lockfile` no hay resolución, así que una versión recién publicada que ya esté en `pnpm-lock.yaml` se instala igual. `verificar.py` lo cubre.

**Hueco de Python:** cada script declara sus dependencias con PEP 723 (`# /// script`) y versión exacta, pero no hay `pyproject.toml` ni `uv.lock`, así que no hay hashes fijados. `verificar.py` revisa npm y Go, no Python; la espera de 7 días la aplica `UV_EXCLUDE_NEWER` de `mise.toml`.

| Momento | Control | Tiempo medido |
|---|---|---:|
| Al guardar | Formato y `go vet` | 0,2 s |
| Cada cambio, **bloquea** | Paquetes, hashes, núcleo y textos | < 5 s |
| | Aceptación con PostgreSQL real | 30–40 s |
| Cada noche, avisa | `govulncheck`, OSV, 27 roturas a propósito, carreras | unos 2 min |
| Una vez por semana | **Una sola** propuesta agrupada de actualizaciones | — |

- **Parche urgente:** no espera 7 días. Va a `excepciones.txt` con motivo y caducidad, y lo aprueba una segunda persona.
- Si se usa GitHub Actions: fijadas por SHA, sin `pull_request_target` y sin credenciales al compilar. Hoy no hay CI: se ejecuta `mise run probar` en local.
- Versiones fijadas (DL-36): **Go 1.27.5, Node 26.15.1, pnpm 12.30.1, PostgreSQL 18.7**, en `mise.toml` + `mise.lock` (DL-39). Node solo compila y prueba; no sirve la web.
- Cada versión guarda su lista de componentes (CycloneDX) y su hash.
- Dependencia nueva: qué evita escribir y quién la mantiene. **El núcleo admite cero.**

**Publicar sin romper [D].** 58 de 221 reseñas negativas culpan a una actualización.
1. Primero para la plataforma, luego un cliente, después todos.
2. Volver atrás es volver a la versión anterior, sin tocar la base. El esquema **añade primero y borra en otra versión**.
3. Ninguna función desaparece sin sustituto y aviso.
4. Una versión se detiene sola si suben los errores de carga o los cierres de sesión.

---

## 11. De 2026 a 2050

| Pieza | Dato comprobado | Qué hacemos |
|---|---|---|
| PostgreSQL | [5 años de soporte por versión](https://www.postgresql.org/support/versioning/); la 18 termina el 14-11-2030 | Subir como tarde cada 4 años: unas 6 veces hasta 2050 |
| Go | [Soporte hasta que salen dos versiones más](https://go.dev/doc/devel/release) | Subir cada 6–12 meses |
| MapLibre | 23 versiones menores en 5 meses | Fijar versión y subir una vez por trimestre |
| Contador de semanas GPS | Con 10 bits vuelve a cero el **21-11-2038** (cálculo propio) | Un equipo mal hecho mandará fechas de hace 19,6 años: van a cuarentena [P] |
| Reloj de 32 bits | Se agota el 19-1-2038 | Usamos 64 bits |
| Zonas horarias | 6 versiones de la base IANA en 2026 | Datos en UTC; actualizar la base horaria con cada versión publicada |
| Cifrado | [NIST prepara la transición poscuántica](https://csrc.nist.gov/pubs/ir/8547/ipd) (borrador) | El cifrado vive en el adaptador, nunca en el núcleo |

**Cinco reglas para llegar**
1. **Los contratos solo crecen.** Quitar un campo exige versión nueva y 12 meses de convivencia.
2. **Los identificadores son nuestros.** IMEI, MAC y ranura son atributos con fechas, no claves.
3. **Hora en UTC y unidades explícitas** en cada dato.
4. **Todo sale en formato abierto:** el crudo con su especificación, el resto en CSV y JSON con esquema.
5. **Ensayo anual de reemplazo.** Se cambia un adaptador en pruebas y deben pasar las mismas pruebas de aceptación. Una pieza que nunca se ha cambiado no es reemplazable.

Nadie puede prever la tecnología de 2050. Lo que sí se puede asegurar es que cambiar una pieza no obligue a cambiar las demás.

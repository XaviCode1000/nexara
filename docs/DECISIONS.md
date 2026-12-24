# Decisiones

24 de diciembre de 2026 · Sustituye al registro anterior ([versión 3](historico/DECISIONS_LOG.md)) · Lo que sigue abierto: [PREGUNTAS.md](PREGUNTAS.md) · Fuentes: [FUENTES.md](FUENTES.md)

**Estados**
- **Confirmada:** la dijiste tú. No se cambia sin ti.
- **Recomendada:** la propongo yo con argumentos. Rige hasta que la cambies.
- **Pendiente:** falta un dato tuyo, hardware o un tercero.

«Probada» significa que su prueba se ejecutó el 24-12-2026, siempre con GPS simulado: [VERIFICACION.md](VERIFICACION.md). Las cifras de otra fecha lo dicen.

**Qué cambió frente a la versión 3**
- **Ninguna decisión confirmada ha cambiado.** La sección 5 muestra la evidencia en contra de las más importantes.
- **Corregido en el código:** ocho defectos ([lista](VERIFICACION.md#3-defectos-encontrados-y-corregidos)).
- **Nuevas:** DL-32 a DL-38, lo que hacía falta fijar para empezar a programar.
- El contrato JSON sale de este documento a [archivos propios](../contratos/json/).

**Precedencia:** tus mensajes → [AGENTS.md](../AGENTS.md) → este documento → el resto. Todo lo de `historico/` es solo contexto.

---

## 1. Resumen: las 9 contradicciones

| CC | Decisión | Estado | Reversible |
|---|---|---|---|
| 1 | Ingestión propia en Go, un solo binario | **Confirmada** | Lenguaje: cara tras 3 meses |
| 2 | Primera entrega = una cadena vertical mínima | **Confirmada** | Sí |
| 3 | La lectura es del dueño del sensor. El resto entra por permiso revocable y auditable | **Confirmada**, incluida la posición del remolque | **Muy cara**: reescribe histórico |
| 4 | RLS obligatorio; el cliente nunca aporta la organización | **Recomendada**, probada | Cara |
| 5 | Contrato JSON v1 (sección 3) | **Recomendada**, probado | Sí, por versión |
| 6 | Clave: equipo + hora + huella de los bytes originales | **Recomendada**, probada | Cara |
| 7 | Bifurcar actual y tardío; umbral por equipo | **Recomendada**, probada. Umbrales de alerta **confirmados** (DL-27) | Sí, es configuración |
| 8 | ACK solo tras guardar el paquete crudo; IMEI desconocido → `00`; base caída → silencio y cierre | **Recomendada**, probada con GPS simulado · reacción del real **Pendiente** | Sí |
| 9 | Identidad por MAC. Modo MAC en el piloto | **Recomendada** · equipo **Pendiente** | Media |

---

## 2. Las 9 contradicciones, una a una

### CC-1 · Arquitectura e ingestión
**Decisión.** Servidor TCP y decodificador propios. Un binario con módulos separados. Traccar queda fuera de la ruta de datos: solo sirve para comparar resultados en pruebas.
**Por qué.** Confirmaste ingestión propia (D005–D007 y p. 42). La prueba lo respalda: Traccar 6.18.1 [confirmó registros que no guardó](../evidencias/2026-12-23/resultados_pruebas.md) en sus dos configuraciones (23-12-2026, no repetido hoy).
**Lenguaje: Go, confirmado.** Rust queda como reemplazo posible del decodificador, que es una función pura con capturas de prueba.
**Descartado.** NestJS + Traccar (p. 61–62). Su argumento a favor era real: un solo lenguaje para una persona. Lo sacrificamos por control del ACK y del parseo binario.

### CC-2 · Alcance
**Decisión.** Arquitectura avanzada, primera entrega pequeña, que ahora se llama **Hito 1**:
> simulador → ingestión con ACK tras persistencia → decodificador → base de datos → API aislada → mapa y sensor → una regla con su alerta

**Consecuencias.**
- Los 47 módulos "MVP" y las 167 casillas pasan a ser lista de ideas, sin fecha.
- La estimación de 13–23 semanas del PDF queda **anulada**: se calculó con Traccar.
- Esta entrega prueba el núcleo, pero **no es vendible sola**. Faltan geocercas, histórico e informes ([paridad](historico/MARKET_COMPETITORS_2026.md)).

### CC-3 · Tractor de X, remolque de Y
**Decisión confirmada.** La telemetría del sensor pertenece al dueño del sensor o activo. El operador del tractor solo la ve con permiso explícito, revocable y auditable.

| Dato | Propietario | Quién más lo ve |
|---|---|---|
| Temperatura, humedad, imán del sensor de Y | **Y** | X, solo con permiso de Y |
| Posición, velocidad, contacto del GPS de X | **X** | Y, solo con permiso de X **(confirmado)** |
| **Paquete crudo** (mezcla ambos) | **La plataforma, en custodia** | **Ningún cliente.** Solo soporte, con registro de acceso |
| Lectura captada por un GPS sin asignación vigente (remolque aparcado al lado) | Y, marcada "sin asociar" | Nadie más |

**Lo que se derivaba y nadie había visto**
1. **El paquete crudo contiene datos de dos empresas.** Entregárselo a X filtraría la temperatura de Y. Toda exportación sale de datos ya separados.
2. **La propiedad va en cada medición, no en el mensaje.** Un mismo registro puede tener dos dueños.
3. **La propiedad se fija al recibir** y se guarda en la fila. Vender el remolque no cede su pasado.
4. **Regla simétrica, confirmada:** ver la posición del remolque de Y equivale a ver el camión de X. Y necesita permiso de X; engancharlo no lo concede.
5. **Consecuencia para la interfaz:** sin ese permiso, Y ve su temperatura **sin mapa**. La pantalla debe explicarlo, o parecerá una avería.

**Modelo del permiso:** quién concede, a quién, qué activo, qué mediciones, desde, hasta, revocado por. Al revocar se pierde también el acceso al histórico visto, salvo que el contrato diga otra cosa.

### CC-4 · Aislamiento
**Decisión.** Dos barreras independientes: la aplicación filtra y PostgreSQL verifica con RLS. La organización sale **solo** de la sesión autenticada. Un `organization_id` enviado por el cliente, una herramienta de IA o un MCP se **rechaza con error**, no se ignora.

**Reglas, casi todas nacidas de las pruebas**
1. Sin organización fijada, 0 filas. Comprobado.
2. `ENABLE` y `FORCE ROW LEVEL SECURITY`. La aplicación no es dueña de las tablas ni superusuario.
3. **La aplicación no tiene permisos sobre particiones.** Con RLS solo en la tabla madre, un `GRANT` por error dejó leer **4.000 filas de 4 organizaciones**. Ahora cada partición lleva también su propia RLS, sin políticas: da 0 filas aunque se conceda.
4. La petición se abre con `seg.abrir(...)` **dentro de la transacción**: valida la sesión, escribe el diario y fija la organización. Sin ella, 0 filas ([esquema](../contratos/sql/esquema.sql)).
5. El proceso de ingestión usa otro rol, sin acceso desde la API.
6. La batería recorre todas las tablas que la API puede tocar: leer, insertar, modificar y borrar sobre una organización ajena. Una tabla nueva sin política la pone en rojo ([prueba](../contratos/sql/prueba_permisos.py)).
7. Ninguna función nueva se puede ejecutar sin permiso explícito. PostgreSQL las abre a todos por defecto.
8. Desactivar a un usuario, o quitarlo de la organización, corta también lo que ya tenía abierto.

**Coste medido:** leer 1.000 lecturas pasa de 1,5–1,8 ms a 2,5–3,6 ms (p50). **Riesgo:** RLS anula índices espaciales; las geocercas se evalúan en el motor de reglas.

### CC-5 · Contrato canónico
**Decisión.** Contrato v1 de la [sección 3](#3-contrato-json-v1). Qué corrige frente a p. 18–19:

| Faltaba en el PDF | Ahora |
|---|---|
| `processed_at` | `timestamps.processed_at` |
| Hora real de medición | `measurements[].observed_at` + `observed_at_source`. Para EYE vale `unknown`: **Teltonika no la envía** |
| Marca de recuperado | `delivery.class` y `delivery.lag_ms` |
| Enlace al original | `raw`: paquete, índice, posición y longitud en bytes, huella |
| Gateway que observó | `source.device_id` |
| **Ranura del sensor** | `subject.slot`. Si acompaña a `ble_mac`, la MAC se dedujo de la configuración registrada; no venía en la trama |
| Activo y organización | `context`, `null` al salir del decodificador y rellenado después |
| Firmware del equipo | `source.device_firmware`, opcional. Lo aporta el inventario, no la trama. Necesario para reprocesar bien EYE en modo Nombre |
| Campos fijos (`temperature_c`) | Lista de mediciones: canal, valor, unidad, sujeto, calidad |

### CC-6 · Idempotencia
**Decisión.** La clave de un registro es:

```
(dispositivo_id, hora_dispositivo, huella)
huella = primeros 16 bytes de SHA-256( bytes del registro AVL, de Timestamp al último IO )
```

**Por qué así**
- Sale de los **bytes**, no de los valores: corregir el decodificador no crea duplicados.
- Excluye cabecera, CRC y número de registros: un reenvío agrupado de otra forma sigue siendo el mismo registro.
- La hora está dentro de los bytes, así que un duplicado cae siempre en la misma partición y la restricción única funciona.
- Dos eventos distintos en el mismo instante **se conservan ambos**. El filtro por hora de Traccar perdería uno.

**Comprobado:** 20.000 reenvíos, 0 duplicados; mismo instante con otro contenido, 1 fila nueva.

**Duplicados por capa**

| Capa | Política |
|---|---|
| Paquete crudo | Se aceptan. Son prueba de lo recibido |
| Registro | Restricción única; se cuenta el descarte |
| Lectura de sensor | Se inserta en la misma transacción que su registro. No necesita huella propia (ahorra 50 B por lectura) |
| Reprocesamiento | Misma clave: **actualiza**, guarda versión del decodificador y valor anterior |
| Alertas y avisos | Clave propia: regla + activo + inicio del episodio |

**Límites conocidos.** Cambiar el equipo de Codec 8 a 8E con datos pendientes generaría bytes distintos y, por tanto, duplicados. Que un reenvío sea idéntico byte a byte es lo esperable, pero está `PENDIENTE DE VERIFICAR` con hardware.

### CC-7 · Actual frente a tardío
**Decisión.** Todo registro nuevo se guarda. Después se bifurca:

```
si hora_dispositivo > recibido + 5 min
   o hora_dispositivo < recibido − 180 días → cuarentena; no toca estado, histórico visible ni alertas
tardío = (recibido − hora_dispositivo) > umbral
umbral = max(5 min, 3 × cadencia esperada del equipo)

estado actual  : se actualiza solo si la hora es mayor que la guardada y hay posición válida
alerta en vivo : solo si no es tardío
tardío         : espera a que termine la descarga y evalúa el tramo completo en orden
                 → incidente "detectado después", un aviso agrupado, nunca una urgencia
```

**Detalles que evitan falsas alarmas**
- "Durante 5 minutos" se mide en **hora del equipo**.
- Un hueco mayor de 2 cadencias corta la continuidad: el resultado es **"sin datos"**, no "correcto".
- Los equipos Teltonika envían por defecto lo más nuevo primero. Evaluar lo tardío según llega daría resultados en orden inverso; por eso se espera al tramo completo.
- Una temperatura rota durante un corte **no se silencia**: se comunica con su hora real.
- La interfaz muestra siempre la hora de la medición y la de recepción si difieren.

Los 180 días superan la memoria declarada de un FMC130 (unos 146) y cubren el fallo de semanas GPS, que manda fechas de hace 19,6 años.

Los 5 minutos y los factores 3 y 2 son **hipótesis de partida**. Se ajustan con datos reales de cada operador.

### CC-8 · ACK, IMEI desconocido y base caída

**Regla única: el ACK significa "ya soy responsable de estos datos".**

```
recibir trama → validar longitud y CRC → INSERT del crudo → COMMIT → responder nº de registros
                                                              └→ decodificar aparte, en otra transacción
```

Decodificar fuera del ACK evita que un fallo del decodificador bloquee al equipo o pierda el dato. Coste de guardar y confirmar: p99 0,62 ms (23-12-2026, no repetido hoy).

**"Guardado" con precisión:** `fsync` y `synchronous_commit` activos. Eso sobrevive a un corte de luz, **pero no a la pérdida del disco**. Por eso hay un segundo servidor **en Argelia** con copia continua y **asíncrona desde el primer cliente** (DL-26): se exponen los últimos segundos, con alarma a los 60 s de retraso. Se descarta la síncrona: si el segundo servidor cae, detendría los ACK de todos.

#### Tramas problemáticas

| Trama | Respuesta | Motivo |
|---|---|---|
| CRC incorrecto o nº de registros incoherente | Sin ACK. A la tercera seguida, cierre | El equipo aún conserva el dato |
| CRC correcto, contenido no decodificable | **Guardar crudo y ACK**; marcar `decode_failed` | Sin ACK, el equipo la reenviaría sin fin y bloquearía lo demás |
| Longitud superior al tope configurado (1.300 B; el máximo oficial es 1.280) | Cierre | Protección de memoria |
| Byte `0xFF` entre tramas (*Network ping*) | Se ignora, hasta 64 seguidos | Es el mantenimiento de conexión de Teltonika |
| No existe la partición del mes | Sin ACK | No se ha guardado. Por eso DL-38 |
| Comandos (códec 12–14) | Fuera de la primera entrega | — |

#### IMEI no registrado

| Caso | Respuesta | Qué se guarda |
|---|---|---|
| Registrado y asignado | `01` | Todo |
| Registrado, en almacén | `01` | Bajo la plataforma. Al asignarlo, el cliente **no** hereda ese pasado |
| 15 dígitos, desconocido | **`00`** y cierre | Solo el intento: IMEI, IP, hora y contador. **Ninguna telemetría** |
| Formato inválido | Cierre sin respuesta | Contador por IP |
| Mismo IMEI en dos conexiones | Gana la nueva | Alerta si alternan: posible clon |
| Cliente suspendido | `01`, sin acceso al panel *(propuesta)* | Todo. El plazo es decisión comercial tuya |

- **Por qué no aceptar y poner en cuarentena:** confirmar haría que el equipo borre un dato sin dueño legal, y cualquiera podría llenarte el disco.
- **Para que casi nunca ocurra:** los IMEI se cargan por lote **antes** de instalar. Los intentos desconocidos aparecen en una pantalla con botón "registrar".
- **`PENDIENTE DE VERIFICAR`:** qué hace tu GPS tras un `00`: si conserva los registros, cuándo reintenta y si duerme. **Si los borrase, esta política cambia.**
- **Un IMEI no es un secreto.** Identifica, no autentica. Compensar con SIM en APN privado y detección de saltos imposibles. TLS depende de la autorización de cifrado.

#### PostgreSQL caído

| Paso | Acción |
|---|---|
| 1 | La transacción falla o supera `SaveFor`: **5 s** en producción. Las pruebas usan 2 s para ir más rápido |
| 2 | **Silencio.** Ni ACK parcial ni `0`: un número distinto provoca un reenvío inmediato |
| 3 | Cerrar conexiones y rechazar nuevas; probar la base cada 5 s |
| 4 | Aviso inmediato al operador por un canal que no dependa de la base |
| 5 | Al volver, admitir equipos por tandas. Tras 4 h, 1.000 equipos traen unos 480.000 registros |

**No habrá cola en disco local en la primera entrega.** El GPS ya es esa cola: un FMC130 declara 422.400 registros, unos **146 días** a uno cada 30 s. Una segunda copia local crearía otra fuente de verdad que respaldar y conciliar.
**Precio que pagamos:** durante la caída el mapa se congela y el reenvío gasta datos de la SIM.
**Cuándo se reconsidera:** un modelo que guarde menos de 72 h, o dos caídas de más de 1 h en un mes.
`PENDIENTE DE VERIFICAR`: la memoria de tu modelo.

**Prueba de aceptación.** Los escenarios que hicieron fallar a Traccar se ejecutan contra nuestra ingestión en cada batería. **Resultado con GPS simulado:** 2.400 confirmados = 2.400 guardados tras cortes bruscos con 60 equipos; con la base parada, 3 de 3 al reenviar ([pruebas](../contratos/LEEME.md)).

### CC-9 · GPS desconocido y modo de lectura EYE
**Decisión.** No bloquea el software: se avanza con simulador. **Sí bloquea** prometer temperatura a un cliente.
- **Identidad:** siempre la MAC. El nombre es solo una etiqueta. En modo MAC **la trama trae la ranura (1 a 4), no la MAC**: se deduce de `seg.ranura`, que guarda fechas y la última verificación.
- **Sensor instalado y sin registrar:** se apunta en `seg.sin_vinculo` y se recupera desde el crudo al darlo de alta, dentro de los 90 días.
- **Piloto:** modo MAC, hasta 4 sensores.
- **Más de 4:** modo Nombre **solo con el parámetro 15 (MAC) activo**.
- `Data Clear Period` ≠ 0. Con 0, un sensor muerto seguiría enviando su último valor.
- Una MAC no registrada nunca se asigna sola a una organización.
- **Firmware en el inventario.** En modo Nombre, la temperatura cambió de orden de bytes: *little endian* en 03.28.04.rev.203, *big endian* desde la rev.204. Sin esa versión, el dato puede leerse mal. El modo MAC no lleva este aviso en la documentación.
- **Alcance.** Teltonika da 80–100 m en campo abierto y **10–15 m fiables en remolques metálicos**. Un sensor al fondo puede no leerse desde la cabina: probar antes de prometer. Si falla, el GPS tendrá que ir en el remolque.
- **Batería no reemplazable.** De 1 a 5 años según la emisión (cada 1 s o cada 10 s, a 2 dBm). Cada sensor lleva fecha de alta, estado de batería y sustitución.

---

## 3. Contrato JSON v1

[Esquema](../contratos/json/telemetry.record.v1.schema.json) · [Ejemplo](../contratos/json/telemetry.record.v1.ejemplo.json) · [Comprobación](../contratos/json/validar_contrato.py)

- Un mensaje por registro AVL. Es interno: ningún cliente lo envía.
- El decodificador entrega `context: null` y el sensor como `ble_slot`, porque es lo único que hay en la trama. Después se completa el contexto y se resuelve la MAC, **conservando `slot`** para que se vea que es una deducción.
- El ejemplo sale de una trama con el formato oficial. Su segundo sensor devuelve 25000, que Teltonika documenta como error, y **no** se publica como 250 °C.

**Versionado.** Un campo opcional nuevo mantiene la versión. Quitar, renombrar o cambiar un significado crea la v2, y ambas conviven mientras dure la retención del crudo.

---

## 4. Otras decisiones

| ID | Decisión | Estado | Alternativa descartada | Qué la cambiaría | Reversible |
|---|---|---|---|---|---|
| DL-10 | PostgreSQL 18 + PostGIS, particiones mensuales nativas. PostGIS no hace falta en el Hito 1 | Recomendada; las particiones, probadas | TimescaleDB: su compresión choca con RLS | Que TimescaleDB lo admita, o superar 500 GB en caliente | Media |
| DL-11 | React + Vite + TanStack Query, Router y Table. Una sola página, sin SSR ni TanStack Start | **Confirmada** | Svelte 5: más ligero, menos RTL resuelto | — | Cara |
| DL-12 | MapLibre 6.22.0 + PMTiles en servidor propio. El árabe ya no necesita plugin | Recomendada | Google, Mapbox: divisas y datos fuera | Necesitar tráfico o direcciones exactas | Fácil |
| DL-13 | *Outbox* propio en PostgreSQL con `SKIP LOCKED`, sin intermediario ni librería | Recomendada. El mecanismo está probado en la ingestión; la cola de avisos no existe aún | River: otra dependencia para algo que ya funciona. NATS, Kafka | Más de un nodo de ingestión | Fácil |
| DL-14 | VictoriaMetrics, VictoriaLogs, Grafana; OpenTelemetry como contrato | Recomendada | Loki + Tempo + Mimir | Incrustar paneles en el producto | Fácil |
| DL-15 | Solo TCP con 8 y 8E. ACK del equipo en modo **AVL** (parámetro 1004 = 1). Con 0, el equipo da el dato por entregado sin esperar nuestro ACK | Recomendada | UDP desde el inicio | Un cliente con equipos solo UDP | Fácil |
| DL-16 | Alojamiento en Argelia, sin servicios gestionados extranjeros | Recomendada, **la exige el pliego** | Nube europea | Venta en otro país: otra instalación | Media |
| DL-17 | Retención **por organización y por tipo de dato**. Inicial: **crudo 90 días (confirmado)**, posiciones 12 meses, resúmenes 3 años. **Perfil farmacia: temperatura, humedad, calibraciones e informes, 5 años** | Crudo: **Confirmada**. Resto: recomendada, confirmar con asesor legal | Constante global | [Arrêté de 30-9-2025, art. 13 y 29](https://joradp.dz/FTP/jo-francais/2026/F2026018.pdf). Que el historial de temperatura sea "documento" es interpretación mía. El límite de 1 año en Marruecos está `PENDIENTE DE VERIFICAR` | Fácil de ampliar, **imposible recuperar lo borrado** |
| DL-18 | Sin vídeo ni micrófono | Recomendada, **lo prohíbe el pliego** | — | Otro país | Fácil |
| DL-19 | Corte de motor fuera de la primera entrega | Recomendada | Incluirlo ya, como los rivales locales | Roles, auditoría y doble confirmación terminados | Fácil |
| DL-20 | Un decodificador nuevo se compara con Traccar usando las mismas capturas | Recomendada | Confiar solo en la wiki, que tiene erratas | — | Fácil |
| DL-21 | Python solo con `uv` | **Confirmada** | `pip` | — | Fácil |
| DL-22 | **Diario de accesos no modificable, 1 año como mínimo.** Registra altas, cambios, **lecturas**, exportaciones y borrados. Con rol de consulta aparte | Recomendada, **la exigen el pliego (art. 23) y la Ley 25-11 (art. 41 bis 3)** | Registrar solo los cambios | El reglamento de la ley, que no encontré | **Cara:** lo no registrado no se recupera |
| DL-23 | Exportación para ARPCE (clientes, balizas, tarifas, equipos instalados, en stock y averiados) y alta de cliente con identidad verificada **antes** de activar el servicio | Recomendada, **la exige el pliego (art. 22 y 29)** | Prepararla cuando la pidan | — | Fácil |
| DL-24 | Dependencias de JavaScript: versión exacta, solo desde el archivo de bloqueo, sin scripts de instalación, 7 días de espera y compilación sin credenciales. `pnpm install --frozen-lockfile` no aplica la espera a lo ya bloqueado: lo cubre [verificar.py](../contratos/suministro/verificar.py) | Recomendada, probada | Actualización automática | — | Fácil |
| DL-25 | Web: solo Obscura, y toda fuente lleva fecha, tipo y vigencia en `FUENTES.md` | **Confirmada** | Citar extractos de buscador | — | Fácil |
| DL-26 | **Dos servidores desde el primer cliente**, copia continua asíncrona y restauración ensayada cada mes | **Confirmada** · sin montar | Un servidor: 246 DA menos por vehículo con 100, pero un disco roto pierde datos ya confirmados | — | Fácil |
| DL-27 | **Alertas iniciales:** 10 min para abrir, 10 min para cerrar, 0,5 °C de margen | **Confirmada** · probada | Avisar en cada lectura | Los datos del piloto | Fácil, es configuración |
| DL-28 | **Sesión de 30 días por dispositivo, revocable.** Doble factor solo para administrar y exportar | **Confirmada** · probada en la base | Caducidad diaria, la queja de 33 reseñas | Un robo de sesión real | Fácil |
| DL-29 | **Jerarquía de cuatro niveles escrita; en la v1 solo actúan plataforma y cliente.** Interruptor apagado por defecto | **Confirmada** · probada | Escribirla cuando llegue el primer distribuidor | Primer distribuidor. Antes, decidir si ve a sus clientes sin su permiso | Encenderla no migra datos |
| DL-30 | **El desfase horario lo manda el servidor**; hora de 24 h y cifras 0–9 forzadas | Recomendada, probada | Confiar en el navegador: en Marruecos da una hora de más desde el 20-9-2026 | — | Fácil |
| DL-31 | **Un mes de crudo con paquetes sin decodificar o con error no se borra solo.** La clave contra duplicados vive más que el crudo | Recomendada, probada | Borrar por fecha sin mirar | Falta de disco | Fácil |
| DL-32 | **El producto crece dentro de `contratos/go`**, en `cmd/`. Un solo módulo y un solo binario, `gps`, con subórdenes: `ingestar`, `decodificar`, `reglas`, `tareas`, `api`, `migrar` | Recomendada, sin probar | Repositorio nuevo: habría que duplicar o publicar los contratos, y `go mod verify` falla con un `replace` local | Que moleste el nombre de la carpeta | Fácil |
| DL-33 | **Migraciones numeradas en SQL, solo hacia delante.** `esquema.sql` es la primera. Las aplica `gps migrar`, con bloqueo y tabla de versiones | Recomendada, sin probar | Herramienta externa: una dependencia para unas 40 líneas. Migración automática del ORM: no hay ORM | Más de una persona cambiando el esquema a la vez | Fácil |
| DL-34 | **Contraseña con Argon2id** (19 MiB, 2 pasadas, 1 hilo) y cookie `__Host-`, `HttpOnly`, `Secure`, `SameSite=Lax`. El token es aleatorio y la base guarda solo su SHA-256 | Recomendada. La parte de la base está probada; el resto no existe | JWT: no se puede revocar al momento, y DL-28 lo exige | Entrada con cuenta de empresa (SSO) | Media |
| DL-35 | **Cierre por inactividad del servidor: 360 s**, más que el *Open link timeout* de fábrica (300 s). Quien no envíe su IMEI en 10 s se cierra | Recomendada, sin probar | 30 s, lo que usan las pruebas: cortaría a equipos sanos | Medir con el GPS real | Fácil, es configuración |
| DL-36 | **Versiones fijadas:** Go 1.27.5, Node 26.15.1 (LTS activa «Lithium»), PostgreSQL 18.7 (mínimo 17.12), pgx 5.13.0, psycopg 3.3.2, pnpm 12.30.1 | Recomendada, probada | Node 24 quedó en mantenimiento LTS: la 26 es la LTS activa hasta el 30-4-2029. Go 1.27.0: 21 avisos de seguridad en su librería estándar. PostgreSQL 19: salió hace 5 semanas | Un aviso de seguridad | Fácil |
| DL-37 | **Una petición HTTP = una transacción**, abierta con `seg.abrir`. Nunca se fija la identidad en la conexión | Recomendada, probada en la base | Fijarla por sesión: con un agrupador de conexiones, la siguiente petición hereda la identidad anterior | — | Cara |
| DL-38 | **Las tareas diarias usan un rol propio, `app_tareas`**, que solo puede crear particiones y retirar crudo. Alarma si quedan menos de 40 días de particiones | Recomendada, sin probar | Que las haga la ingestión: tendría permiso para borrar meses enteros | — | Fácil |
| DL-39 | **mise es el gestor de entornos y tareas del desarrollo**: `mise.toml` + `mise.lock` fijan Go 1.27.5, Node 26.15.1, pnpm 12.30.1, Python 3.14, uv 0.14.0 y PostgreSQL 18.7 (conda-forge); `[env]` exporta `PG_BIN`, `PG_DSN`, `PG_CTL` y `UV_EXCLUDE_NEWER=7 days`; las tareas `probar`, `probar-todo`, `rapido`, `maqueta`, `base` y `base-parar` son la entrada. Se programa en **Fedora 45 (Linux)**, lo que responde P-2 | **Confirmada** · probada en Fedora 45 | Instalar Go, Node, uv y PostgreSQL a mano (apt/curl) | Otro gestor de entornos | Fácil |
| DL-40 | **Gestor de paquetes de la interfaz: pnpm 12.30.1** en lugar de npm. La política vive en `pnpm-workspace.yaml` (`saveExact`, `engineStrict`, `ignoreScripts`, `strictDepBuilds`, `allowBuilds` vacío, `minimumReleaseAge: 10080`, `minimumReleaseAgeStrict`, `trustPolicy: no-downgrade`, `blockExoticSubdeps`) y el `.npmrc` solo lleva registro. `verificar.py` lee `pnpm-lock.yaml` | **Confirmada** · probada | npm 11 con `package-lock.json`; Bun 1.5; aube 2.13.0 (8 meses de vida) | Que pnpm rompa la puerta de suministro o que H1-17 no lo justifique | Fácil |

**Sobre DL-17.** Tres efectos en el diseño: las lecturas de sensor y las posiciones van en **tablas separadas**, para borrarlas a ritmos distintos; el certificado de calibración de cada sensor se guarda con sus fechas; y el tamaño es asumible, del orden de 1 GB por vehículo en 5 años con 4 sensores `[I]`.

**Sobre DL-22.** Anotar cada lectura fila a fila hundiría el rendimiento. Se registra **la petición**: quién, qué organización, qué activo, qué intervalo, cuándo y desde dónde. Lo escribe la base al abrirla (`seg.abrir`), así que la API no puede olvidarlo. El mapa en vivo deja una fila cada 5 minutos.

---

## 5. Evidencia en contra

Lo que encontré **contra** cada decisión importante, y por qué se mantiene. «Medido» es del 24-12-2026.

| Decisión | En contra | Qué hacemos |
|---|---|---|
| **CC-1** Ingestión propia | Teltonika tiene erratas y códigos especiales que Traccar ya conoce. Hoy apareció uno: el byte `0xFF` rompía nuestra trama (medido) | Se mantiene. DL-20: comparar cada decodificador con Traccar usando las mismas capturas |
| **CC-4** RLS | Con RLS, [un índice no se usa si su operador no es `LEAKPROOF`](https://www.postgresql.org/docs/18/rules-privileges.html). Las claves ajenas [siempre se la saltan](https://www.postgresql.org/docs/18/ddl-rowsecurity.html). Ha tenido fallos en 2026, como [CVE-2026-120154](https://www.postgresql.org/support/security/CVE-2026-120154/). Leer cuesta entre 1,6 y 2,3 veces más (medido) | Se mantiene. Versión mínima exigida por el propio esquema, geocercas fuera de SQL y API sin acceso a particiones |
| **CC-6** Huella de los bytes | Nadie ha comprobado que el GPS reenvíe bytes idénticos | Se mantiene. Primera prueba con hardware |
| **CC-8** ACK tras guardar | El [parámetro 1004](https://wiki.teltonika-gps.com/view/FMC130_Parameter_list) en 0 anula nuestra garantía: basta el ACK de TCP. Con servidor *Duplicate*, borra solo si confirman los dos | Se mantiene. 1004 = 1 y sin *Duplicate*, comprobado en cada instalación |
| **CC-9** Modo MAC | Máximo 4 sensores, y la trama no trae la MAC. Hay [firmware de EYE](https://wiki.teltonika-gps.com/view/BTS_firmware_errata) con un fallo que puede dejarlo mudo | Se mantiene para el piloto. Anotar el firmware de cada sensor |
| **DL-10** Particiones mensuales | Si falta una, **se para toda la ingestión** (medido con el reloj en 1-1-2027) | Se mantiene, con DL-38 |
| **DL-11, DL-24** React y pnpm | [Ataque a TanStack en 2026](https://tanstack.com/blog/npm-supply-chain-compromise-postmortem) desde su propio flujo de publicación (leído el 23-12) | Se mantiene. 7 días de espera y sin scripts. `pnpm audit`: 0 avisos hoy |
| **DL-13** Cola en PostgreSQL | Una transacción larga [degrada la cola](https://brandur.org/postgres-queues). A nuestra escala no fue concluyente (medido) | Se mantiene. Ninguna transacción de más de 30 s |
| **DL-26** Copia asíncrona | PostgreSQL avisa de que [puede perder lo último confirmado](https://www.postgresql.org/docs/18/warm-standby.html), y el GPS ya lo habrá borrado | Se mantiene: es lo que aceptaste. Alarma a los 60 s de retraso |
| **DL-28** Sesión de 30 días | NIST recomienda [30 días como máximo **en total**](https://pages.nist.gov/800-63-4/sp800-63b.html) con un solo factor. OWASP pide [un límite absoluto y justificarlo](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/en/0x16-V7-Session-Management.md) (7.1.1 y 7.3.2). La nuestra se renueva sin fin | Se mantiene. **Te toca decidir** si añadimos un tope: [PREGUNTAS.md](PREGUNTAS.md) |

---

## 6. Los 12 puntos heredados

**Etiqueta de todos: `HIPÓTESIS NO VERIFICADAS CONTRA FUENTE PRIMARIA`.**
Critican `Dossier_Teltonika_EYE_GPS.pdf`, que no está disponible. Los uso como lista de riesgos: valen por su lógica, no porque haya comprobado que el dossier dijera eso.

| ID | Punto heredado (págs. del PDF) | Qué hacemos | ¿Hay respaldo independiente? |
|---|---|---|---|
| HD-01 | Varios "MVP" incompatibles (51) | CC-2 | Sí: se repite dentro del propio PDF |
| HD-02 | Modelo centrado en el GPS, no en el activo (51–52) | CC-3, CC-5: activo con asignaciones históricas | No hace falta: es criterio de diseño |
| HD-03 | Dos sensores con el mismo nombre (52–53) | CC-9: MAC | **Sí**, wiki de Teltonika. Matiz nuevo: el modo Nombre **puede** llevar la MAC |
| HD-04 | Deduplicar por hora pierde datos (53–54) | CC-6 | **Sí**, prueba propia |
| HD-05 | ACK antes de guardar (54) | CC-8 | **Sí**, reproducido en Traccar |
| HD-06 | "95 % online" mal definido (54–55) | Silencio respecto a la cadencia de cada equipo | No |
| HD-07 | Dato offline tratado como actual (55–56) | CC-7 | **Sí**: Teltonika envía por defecto lo nuevo primero |
| HD-08 | Alertas sin estados (56–57) | **Resuelto en el motor:** en curso, terminada, sin datos, silenciada y detectada después. Falta el proceso que lo ejecuta | **Sí**, prueba propia |
| HD-09 | Aislamiento solo en la aplicación (57) | CC-4 | **Sí**, prueba propia, y con fugas incluso usando RLS |
| HD-10 | EN 12830 simplificado (58) | Fuera de la primera entrega. No usar esa etiqueta comercialmente. La ley argelina leída pide equipo "qualifié et étalonné", sin citar esa norma | **Parcial**: Teltonika lo reserva para otra variante. No leí la norma |
| HD-11 | Latencia mal calculada (58–59) | Medir por tramos: equipo, red, servidor, pantalla | No. Requiere hardware |
| HD-12 | Vacío en UX (59) | **Resuelto en contrato y maqueta:** cinco flujos, tres de ellos dibujados. Sin probar con usuarios | Sí: el PDF tiene dos navegaciones distintas |

---

## 7. Supuestos vigentes

| ID | Supuesto | Si es falso |
|---|---|---|
| S-01 | Las p. 1–42 prevalecen sobre las p. 42–72 | Cambia poco: las decisiones ya están aquí |
| S-02 | Donde `AGENTS.md` y el PDF chocan, manda `AGENTS.md`. El original no estaba entre los archivos: el de hoy es nuevo | — |
| S-03 | "Vehículos" incluye remolques | CC-3 pierde urgencia, no validez |
| ~~S-04~~ | Jerarquía distribuidor → subdistribuidor → cliente | **Cerrado:** ver DL-29 |
| S-05 | El diagnóstico sobre el dossier es correcto | Se revisa si aportas el archivo |
| S-06 | Un equipo que no recibe ACK conserva y reenvía el registro. **La documentación de Teltonika lo apoya**; falta el equipo real | **Cae la política de CC-8.** Primera prueba con hardware |
| S-07 | 4 sensores por remolque como máximo en el piloto | Obliga al modo Nombre |
| S-08 | Los 30 días de sesión cuentan **sin uso**; usarla la renueva | Un cambio en una función |
| S-09 | El segundo factor vale 12 h en ese dispositivo | Ídem |
| S-10 | Los umbrales de DL-27 sirven igual en farmacia y alimentación | Valores por tipo de carga |

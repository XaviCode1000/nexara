# Qué se ha comprobado

24 de diciembre de 2026 · Salidas completas: [evidencias/2026-12-24](../evidencias/2026-12-24/)

**Conclusión:** la base técnica funciona en PostgreSQL 17.12 y 18.7, y con el reloj hasta enero de 2028. Todo es **con GPS simulado**. No hay producto que probar todavía.

**Etiquetas.** **Probado:** se ejecutó este día. **No reproducido:** se midió antes, no hoy. **Decidido sin probar**, **Requiere hardware** y **Requiere tercero** están en [PREGUNTAS.md](PREGUNTAS.md#3-qué-falta-probar).

**Máquina:** Debian 13, 2 CPU, 2 GB. Go 1.27.5, Node 24.24.0, uv 0.14.0, Python 3.13, pgx 5.13.0, psycopg 3.3.2.

---

## 1. La batería

`./probar.sh --todo`

| Código | PostgreSQL | Zona horaria | Permisos | Roturas | Salida |
|---|---|---|---|---|---|
| Recibido | 17.12 | Africa/Algiers | 52 de 52 | 20 de 20 | 0 |
| Recibido | 18.7 | UTC | 52 de 52 | 20 de 20 | 0 |
| **Corregido** | 17.12 | Africa/Algiers | **67 de 67** | **27 de 27** | **0** |
| **Corregido** | 18.7 | UTC | **67 de 67** | **27 de 27** | **0** |
| **Esta entrega**, en un entorno limpio | 18.7 | UTC | **67 de 67** | **27 de 27** | **0** |
| **Esta entrega** | 17.12 | Africa/Algiers | **67 de 67** | **27 de 27** | **0** |

**Entorno limpio:** carpeta personal vacía y sin variables heredadas. Se siguieron solo el README, `AGENTS.md`, H1-01 y [TESTING.md](TESTING.md): batería, clon nuevo del repositorio, base de desarrollo y pruebas sueltas. Todo salió con 0 ([registro](../evidencias/2026-12-24/entorno_limpio.log)). **Lo que no se probó:** los comandos con `sudo`, por falta de permisos de administrador. PostgreSQL 18.7 se extrajo de los paquetes oficiales, y Go y Node fueron a una carpeta personal. `git`, `gcc` y `curl` ya estaban en el sistema.

**Re-verificado en Fedora 45 (24-12-2026):** con el stack de `mise.toml` (Go 1.27.5, Node 26.15.1, pnpm 12.30.1, Python 3.14.11, uv 0.14.0, PostgreSQL 18.7 de conda-forge) y `mise run probar-todo`: 67 de 67 permisos, 27 de 27 roturas, salida 0 en 2m 25s ([registro](../evidencias/2026-12-24/mise_probar_todo_pnpm_node26.log)). Antes, con Node 24.24.0 y npm, el mismo comando dio salida 0 en 2m 27s ([registro](../evidencias/2026-12-24/mise_probar_todo.log)). La base de desarrollo (`mise run base`) también se probó con `prueba_permisos.py` y `go test ./pg`.

El código recibido pasaba **sus** pruebas y aun así tenía ocho defectos. Aparecieron con ataques escritos aparte y al leer la documentación oficial. Los siete primeros tienen ya su prueba; el octavo es una línea fija en `go.mod`.

---

## 2. Comprobaciones fuera de la batería

| Qué | Comando o archivo | Resultado |
|---|---|---|
| Reloj en el 1-1-2027, código recibido | [futuro.sh](../evidencias/2026-12-24/futuro.sh) `8` | **Falla:** «sin ACK tras 200 intentos». Permisos 52 de 52: la batería no lo veía |
| Reloj en 1-1-2027, 2-2-2027, 31-8-2027 y 28-1-2028, código corregido | `futuro.sh 8`, `40`, `250`, `400` | Permisos 67 de 67 y todas las pruebas de Go, las cuatro veces. Repetido con esta entrega en `8` y `400` ([registro](../evidencias/2026-12-24/entrega_final_futuro.log)) |
| Ataques al aislamiento, 17.12 y 18.7 | [ataque.py](../evidencias/2026-12-24/ataque.py) | Seis entraban en el código recibido. Ninguno en el corregido |
| PostgreSQL 18.6, demasiado antiguo | `psql -f sql/esquema.sql` | Rechazado, con su mensaje |
| Entradas al azar al decodificador | `go test -fuzz FuzzDecode -fuzztime 90s` | 1.942.746, 0 caídas |
| Vulnerabilidades de Go | `govulncheck` 1.11.0 | 0 |
| Vulnerabilidades de paquetes | `pnpm audit` en `ui` y `suministro/bloqueo` | 0 |
| Textos con Node 24 y 26 | `verificar_textos.mjs` | 583 de 583 |
| Maqueta, 36 pantallas | `capturar.mjs`, con Obscura | 295 de 295. **No es un navegador real** |
| Texto en árabe sin aislar | `bidi.mjs` | 7 de 8 se desordenan; aislados, ninguno |

**Medidas** (varias pasadas; cambian según la máquina)

| Medida | Resultado |
|---|---|
| Guardar crudo | 28.994–31.687 registros/s |
| Decodificar con uno, dos y cuatro procesos | unos 1.700–1.800, 3.100–3.400 y 3.600–3.800 registros/s |
| Leer 1.000 lecturas, sin control → con permisos y diario | 1,56 → 3,56 ms (17.12); 1,54 → 2,53 y 1,81 → 3,15 ms (18.7) |
| 5.000 conexiones mudas desde una IP | Todas aceptadas, unos 7 KB cada una |
| 2.000 IMEI inventados | 2.000 filas en 1,09 s |

---

## 3. Defectos encontrados y corregidos

| # | Defecto | Efecto | Ahora |
|---|---|---|---|
| 1 | **Particiones escritas a mano hasta diciembre de 2026** | La recepción se paraba el 1-1-2027 | `seg.asegurar_particiones`. Falta quien la llame cada día: H1-08 |
| 2 | **El byte `0xFF` de mantenimiento rompía la trama siguiente** | Conexión cortada y datos sin guardar, en cada ping | Se ignora, con tope |
| 3 | Un operador sin segundo factor podía deshacer una revocación | Otra empresa recuperaba el acceso | Revocar es definitivo |
| 4 | Desactivar o expulsar a alguien no cortaba lo que tenía abierto | Seguía viendo el mapa hasta 5 min | Se corta al momento |
| 5 | Una petición de solo lectura podía escribir | El diario decía una cosa y pasaba otra | Solo `write` y `admin.*` escriben |
| 6 | Cualquier función nueva quedaba abierta a la API | Un olvido habría expuesto datos | Nacen cerradas |
| 7 | Las particiones no tenían RLS propia | Un `GRANT` por error dejó leer 4.000 filas de 4 empresas | RLS en cada una |
| 8 | `go.mod` no fijaba el parche de Go | Un Go antiguo descargaba la 1.27.0, con 21 avisos | `toolchain go1.27.5` |

También: las pruebas usaban fechas fijas y caducaban; `probar.sh` no decía por qué fallaba `initdb`; el esquema no exigía una versión mínima de PostgreSQL.

---

## 4. Defectos conocidos, sin corregir

Son parte del Hito 1. **Ninguno impide empezar.**

| Defecto | Tarea |
|---|---|
| La acción de `seg.abrir` es texto libre | H1-04 |
| `app_api` puede conectarse a la base `postgres` | H1-04 |
| Falta de partición tratada como «dato imposible» al decodificar | H1-04 |
| La posición se trunca en lugar de redondear | H1-04 |
| Los roles `app_*` no tienen contraseña | H1-03 |
| Los plazos de producción no están en ningún sitio; los de las pruebas cortarían a un GPS sano | H1-06 |
| El ping no renueva el plazo de la conexión | H1-06 |
| Sin tope de conexiones ni de IMEI desconocidos | H1-07 |
| Quien conoce un IMEI puede guardar posiciones falsas | Piloto, con la operadora |
| Los accesos rechazados no quedan en el diario | H1-12 |
| Un permiso entre empresas enseña también lo anterior a su inicio | [P-6](PREGUNTAS.md) |
| Codec 8 se guarda y se confirma, pero no se decodifica. Su mes de crudo no se borra | Piloto |
| La maqueta fija la zona horaria de Argel en lugar de usar la del servidor | H1-17 |

---

## 5. No reproducido hoy

| Afirmación anterior | Dónde |
|---|---|
| Traccar 6.18.1 confirmó registros que no guardó | [resultados_pruebas.md](../evidencias/2026-12-23/resultados_pruebas.md) |
| Guardar y confirmar: p99 0,62 ms | Ídem |
| TimescaleDB 2.32.3 rechaza su compresión con RLS | [Fuentes anteriores](historico/FUENTES.md) |
| Tamaños del mapa, precios y análisis de reseñas | [Mercado](historico/MARKET_COMPETITORS_2026.md) |

El efecto de una transacción larga sobre la cola se midió hoy y **no es concluyente**.

---

## 6. Contradicciones corregidas entre documentos

| Decía | Dice ahora |
|---|---|
| Sin partición, «el paquete se aparta y la cola sigue» | No hay ACK: se para la recepción |
| 52 pruebas de permisos y 20 roturas | 67 y 27 |
| Producción con PostgreSQL 18, probado solo en 17 | Probado en las dos |
| Node 20 o superior | Node 26 (LTS activa). La 20 está sin soporte desde abril |
| Plazo de guardado de 5 s; las pruebas, 2 s | 5 s en producción; 2 s solo en pruebas |
| Dos decodificadores: 4.070–4.500 registros/s | 3.105–3.365 |
| «CI genera una matriz» | No hay CI. La matriz existe y la ejecuta `probar.sh` |
| El contrato JSON, dentro de un documento | En [archivos propios](../contratos/json/) |

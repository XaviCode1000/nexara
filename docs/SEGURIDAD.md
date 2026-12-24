# Seguridad

24 de diciembre de 2026 · Pruebas: [VERIFICACION.md](VERIFICACION.md) · Tareas: [BACKLOG.md](BACKLOG.md)

**Estados**
- **Probado:** se ejecutó el 24-12-2026, con GPS simulado.
- **Pendiente:** no existe. Lleva la tarea que lo construye.
- **Requiere:** GPS real, un tercero o una decisión tuya.

**Conclusión:** la base de datos está bien defendida y probada. La entrada TCP, la API y la operación **todavía no lo están**. No se debe exponer nada a internet antes de cerrar H1-07, H1-12 y H1-15.

Las pruebas `Test…` están en [contratos/go](../contratos/go/) y se lanzan con `./probar.sh`. «Permisos» es [prueba_permisos.py](../contratos/sql/prueba_permisos.py).

---

## 1. Amenazas

| # | Quién y qué | Daño | Defensa principal | Situación |
|---|---|---|---|---|
| 1 | Un cliente intenta ver datos de otro | Fin de la confianza | RLS en la base | **Probado** |
| 2 | Un error nuestro en la API abre datos ajenos | Igual | La base decide, no la API | **Probado** en la base; H1-15 en la API |
| 3 | **Alguien que conoce un IMEI envía posiciones falsas** | Historial falso | Red privada de la operadora o TLS | **Abierto.** Comprobado que funciona |
| 4 | **Miles de conexiones o IMEI inventados** | Sin servicio | Topes por IP | **Abierto.** H1-07 |
| 5 | Sesión robada | Lectura de una empresa; de **todas**, si es soporte | Revocable, segundo factor para exportar | Parcial. [Decisión pendiente](PREGUNTAS.md) |
| 6 | Paquete de npm/pnpm malicioso | Control de la web o del ordenador | 7 días de espera, sin scripts | **Probado** |
| 7 | Se rompe el disco | Datos ya borrados del GPS | Segundo servidor y copias | **Pendiente**, piloto |
| 8 | Nosotros mismos: un mes sin partición | Se para la recepción | Tarea diaria con alarma | Función probada; H1-08 |

---

## 2. Entrada TCP

| Control | Estado | Prueba o tarea |
|---|---|---|
| ACK solo después de guardar en disco | Probado | `TestMuerteSubitaConCarga`: 2.400 confirmados = 2.400 guardados |
| Base caída: silencio, nunca «no te conozco» | Probado | `TestBaseParada`, `TestImeiDesconocidoYBaseCaidaSonDistintos` |
| Tope de tamaño de trama y CRC | Probado | `TestTramaCorruptaSinAckYNoDecodificableConAck` |
| El decodificador no se cae con basura | Probado | `FuzzDecode`: 1,9 millones de entradas en 90 s, 0 caídas |
| Pings `0xFF` admitidos y limitados | Probado | `TestPingNoRompeLaTrama` |
| Hora absurda → cuarentena | Probado | `TestFechaAbsurdaNoBloqueaLaCola` |
| Tope de conexiones, total y por IP | **Pendiente** | H1-07. Hoy acepta 5.000 mudas desde una IP |
| Tope a los IMEI desconocidos | **Pendiente** | H1-07. Hoy 2.000 inventados crean 2.000 filas |
| Mismo IMEI en dos sitios | **Pendiente** | H1-06; el aviso, en el piloto |
| Autenticar al GPS (APN privado o TLS) | **Requiere tercero** | Operadora. El cifrado necesita autorización previa (pliego, art. 10) |
| Que el GPS espere nuestro ACK | **Requiere hardware** | Parámetro 1004 = 1 en cada instalación |

---

## 3. Sesiones y cuentas

| Control | Estado | Prueba o tarea |
|---|---|---|
| La base guarda el SHA-256 del token, nunca el token | Probado | Permisos |
| 30 días sin uso; revocar corta también lo abierto | Probado | Permisos |
| Desactivar o expulsar a alguien corta lo abierto | Probado | Permisos. Corregido el 24-12 |
| Segundo factor para `export` y `admin.*`, vale 12 h | Probado en la base | Permisos. La pantalla, en el piloto |
| Soporte exige un motivo y solo lee | Probado | Permisos |
| Contraseña con Argon2id, 19 MiB, 2 pasadas ([OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)) | **Pendiente** | H1-12 |
| Límite de intentos y respuesta uniforme | **Pendiente** | H1-12 |
| Cookie `__Host-`, `Secure`, `HttpOnly`, y control de `Origin` | **Pendiente** | H1-12 |
| Lista cerrada de acciones | **Pendiente** | H1-04 |
| Dejar constancia de los accesos rechazados | **Pendiente** | H1-12. Hoy el rechazo deshace la transacción y no queda fila |
| Tope absoluto de la sesión | **Requiere decisión** | [PREGUNTAS.md](PREGUNTAS.md) |
| Segundo factor siempre para soporte | **Requiere decisión** | [PREGUNTAS.md](PREGUNTAS.md) |

---

## 4. Aislamiento entre empresas

| Control | Estado | Prueba o tarea |
|---|---|---|
| Sin petición abierta, 0 filas | Probado | Permisos |
| Cada tabla × leer, insertar, modificar y borrar sobre otra empresa | Probado | Permisos, matriz automática |
| **Particiones:** sin permiso, y con RLS propia por si alguien lo concede por error | Probado | Permisos. Corregido el 24-12 |
| Ver hacia abajo no permite escribir hacia abajo | Probado | Permisos |
| Permiso por activo y tipo de dato; revocar es definitivo | Probado | Permisos. Corregido el 24-12 |
| Una lectura (`asset.history`) no puede escribir | Probado | Permisos. Corregido el 24-12 |
| Funciones nuevas cerradas a todos | Probado | Permisos. Corregido el 24-12 |
| Diario que nadie modifica, ni el dueño de las tablas | Probado | Permisos |
| Versión mínima de PostgreSQL (17.12 o 18.7) | Probado | El esquema se niega a instalarse en una anterior: comprobado con 18.6 |
| `app_api` solo entra en su base | **Pendiente** | H1-04. Hoy puede conectarse a la base `postgres` |
| Aislamiento por HTTP | **Pendiente** | H1-15 |
| Un permiso no enseña lo anterior a su inicio | **Requiere decisión** | [PREGUNTAS.md](PREGUNTAS.md). Hoy sí lo enseña |

**Las pruebas muerden:** `mutantes.sh` rompe 27 cosas a propósito y las 27 se detectan.

**Lo que RLS no cubre:** un superusuario, las comprobaciones de claves ajenas y cualquier caché que se añada delante. Si algún día hay caché, su clave lleva organización, usuario y permiso.

---

## 5. Secretos

| Regla | Estado |
|---|---|
| Ningún secreto en el repositorio. Solo [.env.example](../.env.example), sin valores | Revisado en esta entrega. Regla en `.gitignore` |
| Los roles `app_*` se crean sin contraseña | **Pendiente** ponerla fuera del SQL: H1-03 |
| Un DSN o un token no aparece en registros ni errores | **Pendiente**: H1-02 |
| Contraseñas distintas por rol y por instalación | **Pendiente**: H1-03 |
| Claves de copia guardadas fuera de los dos servidores | **Pendiente**: piloto |
| Superusuario de PostgreSQL: solo para instalar | Regla. Sin control automático |

`probar.sh` usa una base desechable **sin contraseña**, solo en `127.0.0.1`. La base de desarrollo de `mise run base` (`.gps-pg/`, puerto 5440) es igual. Nunca copies esa configuración a un servidor.

---

## 6. Dependencias y copias

| Control | Estado | Prueba o tarea |
|---|---|---|
| Versión exacta, archivo de bloqueo y hash | Probado en pnpm y Go | `verificar.py`: 107 paquetes. Python: PEP 723 y `UV_EXCLUDE_NEWER`; sin hashes todavía |
| 7 días de espera, sin scripts, solo registro oficial | Probado | `verificar.py`, `pnpm-workspace.yaml` y `UV_EXCLUDE_NEWER` de `mise.toml` |
| Vulnerabilidades conocidas | Probado: 0 | `govulncheck` 1.11.0 y `pnpm audit` |
| Go con parches | Probado | `toolchain go1.27.5` en `go.mod`. Sin esa línea, un Go antiguo descargaba la 1.27.0, con 21 avisos |
| El núcleo no tiene dependencias | Probado | `TestElNucleoSoloUsaLaLibreriaEstandar` |
| Copia continua al segundo servidor, alarma a los 60 s | **Pendiente** | Piloto |
| Copia diaria aparte, cifrada | **Pendiente** | Piloto |
| **Restauración ensayada cada mes** | **Pendiente** | Piloto. Una copia no restaurada no cuenta como copia |

**Repetir cada semana:** `govulncheck`, `pnpm audit` y [avisos de PostgreSQL](https://www.postgresql.org/support/security/).

---

## 7. Datos personales y obligaciones en Argelia

Leído en el texto oficial el 24-12-2026. **No es asesoría legal:** debe confirmarlo un profesional argelino.

| Obligación | Fuente | Efecto en el sistema | Estado |
|---|---|---|---|
| Plataforma alojada en Argelia; sin vídeo ni micrófono | [Pliego](https://www.arpce.dz/fr/file/b8e6g3), art. 20 | DL-16 y DL-18 | Decidido |
| Cifrado con autorización previa | Pliego, art. 10 | TLS del GPS y de la web | **Requiere tercero** |
| Identificar al cliente **antes** de dar servicio | Pliego, art. 22; [ARPCE 03/2026](https://www.arpce.dz/en/file/a4j7c7), art. 3–8 | Contrato firmado, documento, NIN y poder del representante. **Base separada por servicio** | **Pendiente**, piloto |
| Diario de accesos durante 1 año | Pliego, art. 23 | `seg.acceso` | Probado; borrar al cumplir el plazo, **pendiente** |
| Fichas de clientes, vehículos y equipos para ARPCE | Pliego, art. 29 | Exportación | **Pendiente**, vendible |
| Diario que incluye **consultas**, con motivo y destinatario | [Ley 25-11](https://www.joradp.dz/FTP/JO-FRANCAIS/2025/F2025048.pdf), art. 41 bis 3 | Quién, qué, cuándo y desde dónde: sí. **Motivo:** hoy solo el de soporte | Parcial. No encontré el reglamento |
| Registro de tratamientos y delegado de datos | Ley 25-11, art. 41 bis y 41 bis 2 | Documento y persona | **Requiere decisión** |
| Avisar de una violación en 5 días | Ley 25-11, art. 45 bis 8 | Procedimiento escrito | **Pendiente**, piloto |
| Sacar datos del país solo con autorización | [Ley 18-07](https://www.joradp.dz/FTP/JO-FRANCAIS/2018/F2018034.pdf), art. 44 | Ningún servicio extranjero recibe datos: ni mapas, ni correo, ni errores | Decidido |
| Temperatura continua; documentos 5 años (farmacia mayorista) | [Arrêté 30-9-2025](https://joradp.dz/FTP/jo-francais/2026/F2026018.pdf), art. 13 y 29 | Retención por organización | Decidido |

**Datos personales que tratará el sistema:** nombre y correo del usuario, su IP, y la posición de un vehículo, que puede identificar a su conductor.

**En pruebas y ejemplos solo hay datos inventados** o ejemplos públicos de la documentación de Teltonika. Los identificadores reales no entran en el repositorio, ni en capturas.

---

## 8. Antes de abrir un puerto a internet

- [ ] H1-03, H1-04, H1-07, H1-12 y H1-15 cerradas
- [ ] La base solo escucha en local o en la red privada, con contraseña
- [ ] Copia y restauración ensayadas
- [ ] Autorización de cifrado resuelta
- [ ] Decidido el segundo factor de soporte
- [ ] Procedimiento de violación escrito

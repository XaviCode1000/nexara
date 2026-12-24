# Fuentes

Abiertas y leídas el **24 de diciembre de 2026** con Obscura 0.2.9, salvo que se diga otra cosa. Las de mercado y las anteriores: [historico/FUENTES.md](historico/FUENTES.md).

**Reglas:** se abre el documento, no se cita un buscador. La fuente oficial sustituye al blog. Lo que caduca se revisa antes de cada fase.

---

## Teltonika

| Fuente | Se usa para |
|---|---|
| [Protocolo de envío de datos](https://wiki.teltonika-gps.com/view/Teltonika_Data_Sending_Protocols) | IMEI, trama, CRC, ACK. Paquete máximo: 1.280 B |
| [Lista de parámetros del FMC130](https://wiki.teltonika-gps.com/view/FMC130_Parameter_list) y [del FMB120](https://wiki.teltonika-gps.com/view/FMB120_Parameter_list) | Valores de fábrica: 1000 = 300 s, 1001 = 30 s, 1002 = primero lo más nuevo, 1003 = sin ping, 1004 = ACK de AVL |
| [Ajustes GPRS del FMC130](https://wiki.teltonika-gps.com/view/FMC130_GPRS_settings) | El ping es un byte `0xFF`. Servidor de respaldo y *Duplicate* |
| [Identificadores AVL del FMC130](https://wiki.teltonika-gps.com/view/FMC130_Teltonika_Data_Sending_Parameters_ID) | 10800–10803 temperatura, 10804–10807 humedad, 10808 imán, 10820 batería |
| [EYE BTSMP1](https://wiki.teltonika-gps.com/view/EYE_SENSOR_/_BTSMP1) · [preguntas frecuentes](https://wiki.teltonika-gps.com/view/EYE_FAQ) | Errores 25000 y 25001, firmware mínimo, alcance, 4 sensores en modo MAC |
| [Correcciones del firmware del EYE](https://wiki.teltonika-gps.com/view/BTS_firmware_errata) | Un fallo que puede dejar el sensor sin anunciar |
| [Traccar 6.18.1, lectura de tramas](https://raw.githubusercontent.com/traccar/traccar/v6.18.1/src/main/java/org/traccar/protocol/TeltonikaFrameDecoder.java) | Confirma que el `0xFF` llega suelto entre tramas |

La wiki no muestra fecha de revisión. Tiene erratas: se contrasta con capturas.

## PostgreSQL

| Fuente | Se usa para |
|---|---|
| [Seguridad](https://www.postgresql.org/support/security/) · [CVE-2026-120154](https://www.postgresql.org/support/security/CVE-2026-120154/) · [CVE-2026-14666](https://www.postgresql.org/support/security/CVE-2026-14666/) | Versiones mínimas: 17.12 y 18.7 |
| [Versiones](https://www.postgresql.org/support/versioning/) | La 18 acaba el 14-11-2030. La 19 salió el 19-11-2026 |
| [RLS](https://www.postgresql.org/docs/18/ddl-rowsecurity.html) · [reglas y privilegios](https://www.postgresql.org/docs/18/rules-privileges.html) | Qué cubre y qué no; índices y `LEAKPROOF` |
| [CREATE FUNCTION](https://www.postgresql.org/docs/18/sql-createfunction.html) · [permisos por defecto](https://www.postgresql.org/docs/18/sql-alterdefaultprivileges.html) | Una función nueva la puede ejecutar cualquiera |
| [Particiones](https://www.postgresql.org/docs/18/ddl-partitioning.html) | Creación y retiro por meses |
| [Réplica](https://www.postgresql.org/docs/18/warm-standby.html) · [copia continua](https://www.postgresql.org/docs/18/continuous-archiving.html) | La asíncrona puede perder lo último confirmado |
| [mise](https://mise.jdx.dev) · [PostgreSQL en conda-forge](https://anaconda.org/conda-forge/postgresql) | Stack y entorno de desarrollo (DL-39); PostgreSQL lo instala mise |
| [Colas en Postgres, Brandur](https://brandur.org/postgres-queues) 🟡 blog | Transacciones largas y colas |

## Lenguajes y paquetes

| Fuente | Se usa para |
|---|---|
| [Go, versiones](https://go.dev/doc/devel/release) · [instalación](https://go.dev/doc/install) · [toolchain](https://go.dev/doc/toolchain) | 1.27.5 vigente. Base de avisos: [vuln.go.dev](https://vuln.go.dev) y [OSV](https://api.osv.dev/v1/query) |
| [Node, calendario](https://nodejs.org/en/about/previous-releases) · [versiones](https://nodejs.org/dist/index.json) | La 24 quedó en mantenimiento el 20-10-2026 (hasta el 30-4-2028). La 26 «Lithium» es la LTS activa hasta el 30-4-2029 |
| [pgx, cambios](https://raw.githubusercontent.com/jackc/pgx/master/CHANGELOG.md) | 5.13.0 es la última |
| Avisos de [React](https://github.com/facebook/react/security/advisories), [Vite](https://github.com/vitejs/vite/security/advisories), [TanStack Router](https://github.com/TanStack/router/security/advisories) y [MapLibre](https://github.com/maplibre/maplibre-gl-js/security/advisories) | Ninguno afecta a las versiones bloqueadas (`pnpm audit`: 0) |
| [pnpm, seguridad de suministro](https://pnpm.io/supply-chain-security) · [ajustes](https://pnpm.io/settings) · [formato del bloqueo](https://pnpm.io/lockfile-format) | Gestor de paquetes y puerta de suministro (DL-40) |
| [uv, instalación](https://docs.astral.sh/uv/getting-started/installation/) | Stack vía mise (DL-39) |

## Seguridad

| Fuente | Se usa para |
|---|---|
| [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html) | 30 días en total con un factor; 24 h con dos |
| [OWASP ASVS 5.0, sesiones](https://raw.githubusercontent.com/OWASP/ASVS/v5.0.0/5.0/en/0x16-V7-Session-Management.md) | Tope absoluto; cerrar todo al desactivar |
| OWASP: [contraseñas](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html) · [sesiones](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html) · [varias empresas](https://cheatsheetseries.owasp.org/cheatsheets/Multi_Tenant_Security_Cheat_Sheet.html) · [registros](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html) | Argon2id, cookies, contexto por transacción |

## Argelia, texto oficial

| Texto | Se usa para |
|---|---|
| [Pliego de geolocalización](https://www.arpce.dz/fr/file/b8e6g3), 2022, anexo D | Alojamiento, cifrado, diario, identidad, fichas |
| [Expediente de ARPCE](https://www.arpce.dz/fr/service/gps) | Documentos de la autorización. Pide la arquitectura y las marcas de los equipos |
| [ARPCE, decisión 03/2026](https://www.arpce.dz/en/file/a4j7c7), 22-1-2026 | Identificación de abonados |
| [ARPCE, decisión 06/2026](https://www.arpce.dz/fr/file/a3y6u1) | Leído el encabezado: telefonía móvil y satélite. No es nuestro caso |
| [Ley 25-11](https://www.joradp.dz/FTP/JO-FRANCAIS/2025/F2025048.pdf) y [Ley 18-07](https://www.joradp.dz/FTP/JO-FRANCAIS/2018/F2018034.pdf) | Datos personales |
| [Arrêté de 30-9-2025](https://joradp.dz/FTP/jo-francais/2026/F2026018.pdf) | Temperatura en la distribución farmacéutica |

## No encontrado o no abierto

| Qué | Efecto |
|---|---|
| Web de la ANPDP (autoridad de datos) | No responde |
| Reglamento del diario de accesos (Ley 25-11, art. 41 bis 3) | No localizado. El diario puede necesitar más campos |
| Texto vigente de homologación de equipos | Busqué en el [Journal officiel n.º 10 de 2026](https://www.joradp.dz/FTP/JO-FRANCAIS/2026/F2026010.pdf) y no está ahí. Preguntar a ARPCE |
| Guía farmacéutica de 2026 | El ministerio no responde |

# Contratos

Código que fija cómo debe comportarse el sistema, con sus pruebas. El producto crece aquí dentro (DL-32). Instalación y uso: [README](../README.md). Cómo probar una sola parte: [TESTING](../docs/TESTING.md).

| Carpeta | Contenido |
|---|---|
| `go/` | Núcleo sin dependencias: puertos, recepción TCP, decodificador 8E, frescura y reglas |
| `go/pg/` | Adaptador de PostgreSQL y pruebas de aceptación con GPS simulado |
| `sql/` | [esquema.sql](sql/esquema.sql): permisos, sesión, diario, telemetría y retiro del crudo. [prueba_permisos.py](sql/prueba_permisos.py): 67 pruebas |
| `json/` | Contrato JSON v1: esquema, ejemplo y comprobación |
| `ui/` | Textos FR/AR/EN, JSON del mapa en vivo y maqueta. Se edita `maqueta.src.html`; `maqueta.html` se genera |
| `suministro/` | Control de antigüedad y hash. `bloqueo/` es el conjunto de versiones de la interfaz ya revisado |
| `probar.sh`, `mutantes.sh` | La batería y las 27 roturas a propósito |

Atajos con mise desde la raíz: `mise run probar`, `mise run probar-todo`, `mise run rapido`, `mise run maqueta`, `mise run base` y `mise run base-parar`. `mise.toml` fija el stack y exporta `PG_BIN`, `PG_DSN`, `PG_CTL` y `UV_EXCLUDE_NEWER`.

**Capturas de la maqueta** (opcional, necesita [Obscura](https://github.com/h4ckf0r0day/obscura)): `node --experimental-websocket ui/capturar.mjs salida/`, con `OBSCURA` definido. Usan controles Unicode porque Obscura ignora `<bdi>`; por eso alguna línea larga se sale del borde.

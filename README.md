# Nexara — Telemetría GPS y temperatura

Plataforma para ver dónde están los vehículos y a qué temperatura va la carga. GPS Teltonika y sensores EYE. Primer mercado: Argelia.

> **Estado, 24-12-2026: base probada, producto sin empezar.**
> Existen la recepción de datos, el decodificador, el esquema de la base, las reglas y los textos, con sus pruebas. **No existe** ningún programa que arrancar, ni API, ni interfaz real, ni envío de avisos. El GPS es simulado.

---

## 1. Instalar

Todo el stack sale de [mise](https://mise.jdx.dev), el gestor de entornos del proyecto, y está fijado en `mise.toml` + `mise.lock`: Go 1.27.5, Node 26.15.1, pnpm 12.30.1, Python 3.14, uv 0.14.0 y PostgreSQL 18.7 (conda-forge, precompilado, con `btree_gist`). Probado en **Fedora 45, 64 bits**; en Debian 13 también pasaba la batería. En Windows usa WSL2.

1. Instala mise una sola vez: sigue su [documentación](https://mise.jdx.dev/getting-started.html) (o `curl https://mise.run | sh`, tu gestor de paquetes o el binario de la release).
2. Dentro del repositorio:

```bash
mise install        # baja las versiones fijadas en mise.lock; la primera vez necesita internet
mise ls --current   # ninguna versión debe aparecer como (missing)
```

`mise.toml` exporta las variables del entorno de desarrollo: `PG_BIN`, `PG_DSN`, `PG_CTL` y `UV_EXCLUDE_NEWER=7 days` (los scripts de Python esperan 7 días, igual que pnpm y Go). No hay que configurar PostgreSQL a mano ni crear `.env` para la batería.

| Programa | Versión | Para qué |
|---|---|---|
| PostgreSQL | **18.7** o posterior de la 18 (vale 17.12) | Base de datos, por conda con mise |
| Go | **1.27.5** | Servidor |
| Node | **26.15.1** (LTS activa «Lithium») | Compilar y probar la interfaz |
| pnpm | **12.30.1** | Instalar y probar la interfaz |
| Python + uv | **3.14** + **0.14.0** | Pruebas en Python |
| git, bash, gcc | Los del sistema | `gcc`, solo para las carreras de datos |

---

## 2. Ejecutar lo que existe

```bash
mise run probar        # 1–2 minutos
mise run probar-todo   # 2–4 minutos: añade carreras de datos y 27 roturas a propósito
```

Debe terminar sin ninguna línea `FALLA`. La última línea de `--todo` es `27 de 27 detectadas`.

- Crea una base desechable en el puerto 5544 y la borra al acabar. No toca otras bases.
- **No lances dos a la vez.**

Tareas de mise:

| Tarea | Para qué |
|---|---|
| `mise run probar` | Antes de cada commit |
| `mise run probar-todo` | Antes de cerrar una tarea |
| `mise run rapido` | Núcleo sin base: `go vet` y `go test` |
| `mise run base` / `mise run base-parar` | Base de desarrollo en el puerto 5440 (`.gps-pg/`, ignorada por git) |
| `mise run maqueta` | Regenera `maqueta.html` desde `maqueta.src.html` |

`mise tasks ls` las lista todas. Los comandos de siempre también valen dentro de `mise exec --` (por ejemplo `mise exec -- bash -c 'cd contratos && ./probar.sh'`).

**Ver la maqueta:** abre [contratos/ui/maqueta.html](contratos/ui/maqueta.html) en el navegador. Los datos son inventados y el mapa es un dibujo.

---

## 3. Si algo falla

| Mensaje | Solución |
|---|---|
| `Falta PostgreSQL: define PG_BIN` | `mise install`; comprueba `mise ls --current`. Si sigue: `mise env --json` debe mostrar `PG_BIN` |
| `Falta go en el PATH` (o `node`, `pnpm`, `uv`) | `mise install`, o ejecuta con `mise exec -- <comando>` |
| `PostgreSQL … tiene fallos de seguridad de RLS` | Usa 18.7 o 17.12: `mise use conda:postgresql@18.7` y `mise lock -p linux-x64` |
| `FALLA antigüedad y hash de paquetes` | Un paquete tiene menos de 7 días. No lo saltes: [regla](docs/TESTING.md#5-cuando-una-prueba-falla) |
| `address already in use` | Otra batería está en marcha, o `mise run base-parar` si quedó la base de desarrollo |

---

## 4. Qué leer

| Quiero… | Documento |
|---|---|
| **Empezar a programar** | [AGENTS.md](AGENTS.md) y después [docs/BACKLOG.md](docs/BACKLOG.md) |
| Saber qué se construye | [docs/PRD.md](docs/PRD.md) |
| Entender cómo funciona | [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) |
| Saber por qué se decidió algo | [docs/DECISIONS.md](docs/DECISIONS.md) |
| Revisar la seguridad | [docs/SEGURIDAD.md](docs/SEGURIDAD.md) |
| Escribir o lanzar pruebas | [docs/TESTING.md](docs/TESTING.md) |
| Ver qué se ha probado de verdad | [docs/VERIFICACION.md](docs/VERIFICACION.md) |
| **Decidir lo que falta** | [docs/PREGUNTAS.md](docs/PREGUNTAS.md) |
| Consultar las fuentes | [docs/FUENTES.md](docs/FUENTES.md) |

| Carpeta | Contenido |
|---|---|
| [contratos/](contratos/LEEME.md) | El código que manda, con sus pruebas |
| `evidencias/` | Salidas y capturas de las pruebas |
| `docs/historico/` | Documentos anteriores. **Solo contexto: no los sigas** |

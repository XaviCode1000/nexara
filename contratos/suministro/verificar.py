# /// script
# requires-python = ">=3.12"
# dependencies = ["pyyaml==6.0.5"]
# ///
"""Puerta de dependencias. Igual en el portátil y en cualquier CI, sin credenciales.
Uso: uv run verificar.py <dir con pnpm-lock.yaml | go.mod> ...
Falla si: falta integridad sha512, el origen no es el registro oficial, hay scripts sin aprobar,
la política de pnpm no está activa, o una versión tiene menos de 7 días y no figura en excepciones.txt
(formato: nombre@version  AAAA-MM-DD  motivo)."""
import concurrent.futures as cf, datetime as dt, json, pathlib, subprocess, sys, urllib.parse, urllib.request
import yaml

ESPERA = dt.timedelta(days=7); AHORA = dt.datetime.now(dt.timezone.utc)
exc = {}
p = pathlib.Path(__file__).with_name("excepciones.txt")
for l in p.read_text().splitlines() if p.exists() else []:
    if l.strip() and not l.startswith("#"):
        n, caduca, motivo = l.split(None, 2)
        if dt.date.fromisoformat(caduca) >= AHORA.date(): exc[n] = motivo
fallos = []
def fecha(s): return dt.datetime.fromisoformat(s.replace("Z", "+00:00"))
def nombre_version(clave):
    # En pnpm-lock.yaml las claves de packages son "nombre@versión" o "@scope/nombre@versión".
    i = clave.rfind("@")
    if i <= 0:
        fallos.append(f"{clave}: clave de paquete inesperada en pnpm-lock.yaml"); return None, None
    return clave[:i], clave[i + 1:]
def pnpm(d):
    L = yaml.safe_load((d / "pnpm-lock.yaml").read_text()) or {}
    pol = yaml.safe_load((d / "pnpm-workspace.yaml").read_text()) or {}
    if pol.get("strictDepBuilds") is not True: fallos.append("pnpm-workspace.yaml: falta strictDepBuilds: true")
    if not isinstance(pol.get("allowBuilds"), dict): fallos.append("pnpm-workspace.yaml: falta allowBuilds")
    if (pol.get("minimumReleaseAge") or 0) < ESPERA.days * 1440: fallos.append("pnpm-workspace.yaml: minimumReleaseAge menor de 7 días")
    if pol.get("blockExoticSubdeps") is not True: fallos.append("pnpm-workspace.yaml: falta blockExoticSubdeps: true")
    permitidos = {k for k, v in (pol.get("allowBuilds") or {}).items() if v is True}
    # Las dependencias opcionales (p. ej. fsevents, solo macOS) no se instalan en Linux.
    opcionales = {k for k, v in (L.get("snapshots") or {}).items() if (v or {}).get("optional")}
    pk = {}
    for clave, meta in (L.get("packages") or {}).items():
        n, v = nombre_version(clave)
        if n is None: continue
        pk[(n, v)] = meta
        res = (meta or {}).get("resolution") or {}
        if not str(res.get("integrity", "")).startswith("sha512-"): fallos.append(f"{n}@{v}: sin integridad sha512")
        tar = res.get("tarball")
        if tar and not tar.startswith("https://registry.npmjs.org/"): fallos.append(f"{n}@{v}: origen {tar}")
        if "repo" in res or "directory" in res: fallos.append(f"{n}@{v}: origen no registral {res}")
    def revisar(nv):
        j = json.load(urllib.request.urlopen("https://registry.npmjs.org/" + urllib.parse.quote(nv[0], safe="@"), timeout=30))
        ver = (j.get("versions") or {}).get(nv[1], {})
        scripts = ver.get("scripts") or {}
        con_scripts = bool(ver.get("hasInstallScript")) or any(k in scripts for k in ("preinstall", "install", "postinstall"))
        return nv, fecha(j["time"][nv[1]]), con_scripts
    with cf.ThreadPoolExecutor(8) as ex: return list(ex.map(revisar, pk)), permitidos, opcionales
def go(d):
    for c in (["go", "mod", "verify"], ["go", "build", "-mod=readonly", "./..."]):
        r = subprocess.run(c, cwd=d, capture_output=True, text=True)
        if r.returncode: fallos.append(f"{' '.join(c)}: {(r.stderr or r.stdout).strip()[:200]}")
    r = subprocess.run(["go", "list", "-m", "-json", "all"], cwd=d, capture_output=True, text=True)
    if r.returncode:
        fallos.append(f"go list -m: {(r.stderr or r.stdout).strip()[:200]}"); return [], set(), set()
    r = r.stdout
    dec, i, out = json.JSONDecoder(), 0, []
    while i < len(r):
        m, i = dec.raw_decode(r, i); i += len(r[i:]) - len(r[i:].lstrip())
        if m.get("Time") and not m.get("Main") and not m.get("Replace"): out.append(((m["Path"], m["Version"]), fecha(m["Time"]), False))
    return out, set(), set()
for a in sys.argv[1:]:
    d = pathlib.Path(a)
    if (d / "pnpm-lock.yaml").exists():
        vs, permitidos, opcionales = pnpm(d)
    elif (d / "go.mod").exists():
        vs, permitidos, opcionales = go(d)
    elif (d / "pnpm-workspace.yaml").exists() or (d / "package.json").exists():
        fallos.append(f"{d}: falta pnpm-lock.yaml"); continue
    else:
        fallos.append(f"{d}: no es un paquete reconocido (esperaba pnpm-lock.yaml o go.mod)"); continue
    for (n, v), t, con_scripts in vs:
        if con_scripts and n not in permitidos and f"{n}@{v}" not in opcionales:
            fallos.append(f"{n}@{v}: script de instalación sin aprobar en allowBuilds")
        if AHORA - t < ESPERA:
            if f"{n}@{v}" in exc: print(f"excepción  {n}@{v}: {exc[f'{n}@{v}']}")
            else: fallos.append(f"{n}@{v}: publicada hace {(AHORA - t).total_seconds() / 86400:.1f} días")
    print(f"{d}: {len(vs)} paquetes revisados")
for f in fallos: print("FALLA", f)
sys.exit(bool(fallos))

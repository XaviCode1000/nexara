# /// script
# requires-python = ">=3.12"
# dependencies = ["pyyaml==6.0.5"]
# ///
"""Dependency gate. Same on the laptop and in any CI, without credentials.
Usage: uv run verify.py <dir with pnpm-lock.yaml | go.mod> ...
Fails if: sha512 integrity is missing, the origin is not the official registry, there are unapproved scripts,
the pnpm policy is not active, or a version is less than 7 days old and is not listed in exceptions.txt
(format: name@version  YYYY-MM-DD  reason)."""
import concurrent.futures as cf, datetime as dt, json, pathlib, subprocess, sys, urllib.parse, urllib.request
import yaml

WAIT = dt.timedelta(days=7); NOW = dt.datetime.now(dt.timezone.utc)
exceptions = {}
path = pathlib.Path(__file__).with_name("exceptions.txt")
for line in path.read_text().splitlines() if path.exists() else []:
    if line.strip() and not line.startswith("#"):
        name, expires, reason = line.split(None, 2)
        if dt.date.fromisoformat(expires) >= NOW.date(): exceptions[name] = reason
failures = []
def parse_date(s): return dt.datetime.fromisoformat(s.replace("Z", "+00:00"))
def name_version(key):
    # In pnpm-lock.yaml package keys are "name@version" or "@scope/name@version".
    i = key.rfind("@")
    if i <= 0:
        failures.append(f"{key}: unexpected package key in pnpm-lock.yaml"); return None, None
    return key[:i], key[i + 1:]
def pnpm(d):
    L = yaml.safe_load((d / "pnpm-lock.yaml").read_text()) or {}
    policy = yaml.safe_load((d / "pnpm-workspace.yaml").read_text()) or {}
    if policy.get("strictDepBuilds") is not True: failures.append("pnpm-workspace.yaml: missing strictDepBuilds: true")
    if not isinstance(policy.get("allowBuilds"), dict): failures.append("pnpm-workspace.yaml: missing allowBuilds")
    if (policy.get("minimumReleaseAge") or 0) < WAIT.days * 1440: failures.append("pnpm-workspace.yaml: minimumReleaseAge less than 7 days")
    if policy.get("blockExoticSubdeps") is not True: failures.append("pnpm-workspace.yaml: missing blockExoticSubdeps: true")
    allowed = {k for k, v in (policy.get("allowBuilds") or {}).items() if v is True}
    # Optional dependencies (e.g. fsevents, macOS only) are not installed on Linux.
    optional = {k for k, v in (L.get("snapshots") or {}).items() if (v or {}).get("optional")}
    pk = {}
    for key, meta in (L.get("packages") or {}).items():
        n, v = name_version(key)
        if n is None: continue
        pk[(n, v)] = meta
        res = (meta or {}).get("resolution") or {}
        if not str(res.get("integrity", "")).startswith("sha512-"): failures.append(f"{n}@{v}: missing sha512 integrity")
        tar = res.get("tarball")
        if tar and not tar.startswith("https://registry.npmjs.org/"): failures.append(f"{n}@{v}: origin {tar}")
        if "repo" in res or "directory" in res: failures.append(f"{n}@{v}: non-registry origin {res}")
    def check(nv):
        j = json.load(urllib.request.urlopen("https://registry.npmjs.org/" + urllib.parse.quote(nv[0], safe="@"), timeout=30))
        version_meta = (j.get("versions") or {}).get(nv[1], {})
        scripts = version_meta.get("scripts") or {}
        has_scripts = bool(version_meta.get("hasInstallScript")) or any(k in scripts for k in ("preinstall", "install", "postinstall"))
        return nv, parse_date(j["time"][nv[1]]), has_scripts
    with cf.ThreadPoolExecutor(8) as ex: return list(ex.map(check, pk)), allowed, optional
def go(d):
    for c in (["go", "mod", "verify"], ["go", "build", "-mod=readonly", "./..."]):
        r = subprocess.run(c, cwd=d, capture_output=True, text=True)
        if r.returncode: failures.append(f"{' '.join(c)}: {(r.stderr or r.stdout).strip()[:200]}")
    r = subprocess.run(["go", "list", "-m", "-json", "all"], cwd=d, capture_output=True, text=True)
    if r.returncode:
        failures.append(f"go list -m: {(r.stderr or r.stdout).strip()[:200]}"); return [], set(), set()
    r = r.stdout
    dec, i, out = json.JSONDecoder(), 0, []
    while i < len(r):
        m, i = dec.raw_decode(r, i); i += len(r[i:]) - len(r[i:].lstrip())
        if m.get("Time") and not m.get("Main") and not m.get("Replace"): out.append(((m["Path"], m["Version"]), parse_date(m["Time"]), False))
    return out, set(), set()
for arg in sys.argv[1:]:
    d = pathlib.Path(arg)
    if (d / "pnpm-lock.yaml").exists():
        vs, allowed, optional = pnpm(d)
    elif (d / "go.mod").exists():
        vs, allowed, optional = go(d)
    elif (d / "pnpm-workspace.yaml").exists() or (d / "package.json").exists():
        failures.append(f"{d}: missing pnpm-lock.yaml"); continue
    else:
        failures.append(f"{d}: not a recognized package (expected pnpm-lock.yaml or go.mod)"); continue
    for (n, v), t, has_scripts in vs:
        if has_scripts and n not in allowed and f"{n}@{v}" not in optional:
            failures.append(f"{n}@{v}: installation script not approved in allowBuilds")
        if NOW - t < WAIT:
            if f"{n}@{v}" in exceptions: print(f"exception  {n}@{v}: {exceptions[f'{n}@{v}']}")
            else: failures.append(f"{n}@{v}: published {(NOW - t).total_seconds() / 86400:.1f} days ago")
    print(f"{d}: {len(vs)} packages checked")
for f in failures: print("FAIL", f)
sys.exit(bool(failures))

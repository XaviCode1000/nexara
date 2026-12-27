#!/usr/bin/env bash
# Tier-2 development simulator setup (DL-45, docs/DEV_SIMULATOR.md).
# Idempotent: downloads and clones only what is missing, only under tools/devsim/
# (git-ignored). It never touches the product stack (mise.toml) or contracts/.
set -euo pipefail

cd "$(dirname "$0")"
MB_COMMIT=8071931381d9e60f9bf8870adf2fd16d28705a8a
GH_VERSION=11.1
PBF_URL=https://download.geofabrik.de/africa/algeria-latest.osm.pbf
GH_JAR_URL="https://github.com/graphhopper/graphhopper/releases/download/${GH_VERSION}/graphhopper-web-${GH_VERSION}.jar"
GH_CONFIG_URL=https://raw.githubusercontent.com/graphhopper/graphhopper/11.x/config-example.yml
MB_REPO=https://github.com/ffbmarcinbrodowski/mb_gps_emulator.git

for tool in git curl uv java; do
  command -v "$tool" >/dev/null || { echo "missing prerequisite: $tool (see docs/DEV_SIMULATOR.md)"; exit 1; }
done
java -version 2>&1 | head -1

mkdir -p data vendor

echo "==> Algeria roads (Geofabrik, ODbL) -> data/algeria-latest.osm.pbf"
[ -f data/algeria-latest.osm.pbf ] || curl -L --fail -C - -o data/algeria-latest.osm.pbf "$PBF_URL"

echo "==> GraphHopper ${GH_VERSION} -> data/"
[ -f "data/graphhopper-web-${GH_VERSION}.jar" ] || curl -L --fail -o "data/graphhopper-web-${GH_VERSION}.jar" "$GH_JAR_URL"
[ -f data/config-example.yml ] || curl -L --fail -o data/config-example.yml "$GH_CONFIG_URL"

echo "==> mb_gps_emulator @ ${MB_COMMIT}"
[ -d vendor/mb_gps_emulator/.git ] || git clone "$MB_REPO" vendor/mb_gps_emulator
git -C vendor/mb_gps_emulator checkout --quiet "$MB_COMMIT"

echo "==> Nexara devsim patch (EYE thermal R02 + FMC130 fidelity R34) -> patches/mb-eye-fmc.patch"
PATCH=patches/mb-eye-fmc.patch
if git -C vendor/mb_gps_emulator apply --check "$PATCH" 2>/dev/null; then
  git -C vendor/mb_gps_emulator apply "$PATCH" && echo "patch applied"
elif git -C vendor/mb_gps_emulator apply --reverse --check "$PATCH" 2>/dev/null; then
  echo "patch already applied"
else
  echo "ERROR: $PATCH does not apply to ${MB_COMMIT} (upstream drift?)" >&2; exit 1
fi

echo "==> Python environment (uv, DL-21)"
[ -x vendor/.venv/bin/python ] || uv venv vendor/.venv
uv pip install --python vendor/.venv/bin/python --requirement vendor/mb_gps_emulator/requirements.txt

cat <<'EOF'

Done. Next:
  tools/devsim/run-graphhopper.sh                      # routing on :8989 (first import is slow)
  docker compose -f tools/devsim/compose.yaml up -d    # optional network impairment
  cd tools/devsim/vendor/mb_gps_emulator && GRAPHHOPPER_ROUTE_URL=http://127.0.0.1:8989/route ../.venv/bin/python -m web
EOF

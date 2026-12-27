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
GPSLINT_VERSION=0.3.9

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

echo "==> gpslint ${GPSLINT_VERSION} (capture check/redact) -> vendor/gpslint/"
case "$(uname -s)/$(uname -m)" in
  Linux/x86_64)         GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_linux_amd64.tar.gz" ;;
  Linux/aarch64|Linux/arm64) GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_linux_arm64.tar.gz" ;;
  Darwin/x86_64)        GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_darwin_amd64.tar.gz" ;;
  Darwin/arm64)         GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_darwin_arm64.tar.gz" ;;
  *) echo "no gpslint ${GPSLINT_VERSION} binary for $(uname -s)/$(uname -m); use: go install github.com/dnoe/gpslint/cmd/gpslint@v${GPSLINT_VERSION}" >&2
     GPSLINT_ASSET="" ;;
esac
if [ -n "$GPSLINT_ASSET" ] && [ ! -x vendor/gpslint/gpslint ]; then
  GPSLINT_BASE="https://github.com/dnoe/gpslint/releases/download/v${GPSLINT_VERSION}"
  curl -L --fail -o "data/${GPSLINT_ASSET}" "${GPSLINT_BASE}/${GPSLINT_ASSET}"
  curl -L --fail -o data/gpslint-checksums.txt "${GPSLINT_BASE}/checksums.txt"
  if command -v sha256sum >/dev/null; then
    (cd data && grep " ${GPSLINT_ASSET}\$" gpslint-checksums.txt | sha256sum -c -)
  else
    (cd data && grep " ${GPSLINT_ASSET}\$" gpslint-checksums.txt | shasum -a 256 -c -)
  fi
  mkdir -p vendor/gpslint
  tar -xzf "data/${GPSLINT_ASSET}" -C vendor/gpslint
fi

echo "==> Python environment (uv, DL-21)"
[ -x vendor/.venv/bin/python ] || uv venv vendor/.venv
uv pip install --python vendor/.venv/bin/python --requirement vendor/mb_gps_emulator/requirements.txt

cat <<'EOF'

Done. Next:
  tools/devsim/run-graphhopper.sh                      # routing on :8989 (first import is slow)
  docker compose -f tools/devsim/compose.yaml up -d    # optional network impairment
  cd tools/devsim/vendor/mb_gps_emulator && GRAPHHOPPER_ROUTE_URL=http://127.0.0.1:8989/route ../.venv/bin/python -m web
  tools/devsim/setup-sumo.sh                       # optional SUMO traffic scenarios (Phase 4)
  # Captures: gpslint check/redact per packet (see docs/DEV_SIMULATOR.md, Phase 4)
EOF

#!/usr/bin/env bash
# Tier-2 development simulator setup (DL-45, docs/DEV_SIMULATOR.md).
# Idempotent: downloads and clones only what is missing. Everything lands in
# $NEXARA_DEVTOOLS (default: ../nexara-devtools next to the repo), OUTSIDE the
# tree, so the quality gates (DL-43) never scan third-party code or data. It
# never touches the product stack (mise.toml) or contracts/.
set -euo pipefail

cd "$(dirname "$0")"
DEVTOOLS="${NEXARA_DEVTOOLS:-$PWD/../../nexara-devtools}"
MB_COMMIT=8071931381d9e60f9bf8870adf2fd16d28705a8a
GH_VERSION=11.1
# Fill after the first download (sha256sum of the release jar); verified when set.
GH_JAR_SHA256=""
PBF_URL=https://download.geofabrik.de/africa/algeria-latest.osm.pbf
GH_JAR_URL="https://github.com/graphhopper/graphhopper/releases/download/${GH_VERSION}/graphhopper-web-${GH_VERSION}.jar"
GH_CONFIG_URL=https://raw.githubusercontent.com/graphhopper/graphhopper/${GH_VERSION}/config-example.yml
MB_REPO=https://github.com/ffbmarcinbrodowski/mb_gps_emulator.git
GPSLINT_VERSION=0.3.9

for tool in git curl uv java; do
  command -v "$tool" >/dev/null || { echo "missing prerequisite: $tool (see docs/DEV_SIMULATOR.md)"; exit 1; }
done
java -version 2>&1 | head -1

mkdir -p "$DEVTOOLS/data" "$DEVTOOLS/gpslint"

echo "==> Algeria roads (Geofabrik, ODbL) -> $DEVTOOLS/data/algeria-latest.osm.pbf"
[ -f "$DEVTOOLS/data/algeria-latest.osm.pbf" ] || curl -L --fail -C - -o "$DEVTOOLS/data/algeria-latest.osm.pbf" "$PBF_URL"
# 'latest' is a moving snapshot (not byte-reproducible across days): verify the
# published md5 when reachable and record what was fetched.
if command -v md5sum >/dev/null && curl -fsSL -o "$DEVTOOLS/data/algeria-latest.osm.pbf.md5" "${PBF_URL}.md5" 2>/dev/null; then
  (cd "$DEVTOOLS/data" && md5sum -c algeria-latest.osm.pbf.md5)
else
  echo "note: PBF md5 not verified (unreachable or no md5sum); size: $(wc -c < "$DEVTOOLS/data/algeria-latest.osm.pbf") bytes"
fi

echo "==> GraphHopper ${GH_VERSION} -> $DEVTOOLS/data/"
[ -f "$DEVTOOLS/data/graphhopper-web-${GH_VERSION}.jar" ] || curl -L --fail -o "$DEVTOOLS/data/graphhopper-web-${GH_VERSION}.jar" "$GH_JAR_URL"
[ -f "$DEVTOOLS/data/config-example.yml" ] || curl -L --fail -o "$DEVTOOLS/data/config-example.yml" "$GH_CONFIG_URL"
if [ -n "$GH_JAR_SHA256" ]; then
  if command -v sha256sum >/dev/null; then
    echo "${GH_JAR_SHA256}  $DEVTOOLS/data/graphhopper-web-${GH_VERSION}.jar" | sha256sum -c -
  else
    echo "${GH_JAR_SHA256}  $DEVTOOLS/data/graphhopper-web-${GH_VERSION}.jar" | shasum -a 256 -c -
  fi
fi

echo "==> mb_gps_emulator @ ${MB_COMMIT}"
[ -d "$DEVTOOLS/mb_gps_emulator/.git" ] || git clone "$MB_REPO" "$DEVTOOLS/mb_gps_emulator"
git -C "$DEVTOOLS/mb_gps_emulator" checkout --quiet "$MB_COMMIT"

echo "==> Nexara devsim patch (EYE thermal R02 + FMC130 fidelity R34) -> patches/mb-eye-fmc.patch"
PATCH="$PWD/patches/mb-eye-fmc.patch"
if git -C "$DEVTOOLS/mb_gps_emulator" apply --check "$PATCH" 2>/dev/null; then
  git -C "$DEVTOOLS/mb_gps_emulator" apply "$PATCH" && echo "patch applied"
elif git -C "$DEVTOOLS/mb_gps_emulator" apply --reverse --check "$PATCH" 2>/dev/null; then
  echo "patch already applied"
else
  echo "ERROR: $PATCH does not apply to ${MB_COMMIT} (upstream drift?)" >&2; exit 1
fi

echo "==> gpslint ${GPSLINT_VERSION} (capture check/redact) -> $DEVTOOLS/gpslint/"
case "$(uname -s)/$(uname -m)" in
  Linux/x86_64)         GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_linux_amd64.tar.gz" ;;
  Linux/aarch64|Linux/arm64) GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_linux_arm64.tar.gz" ;;
  Darwin/x86_64)        GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_darwin_amd64.tar.gz" ;;
  Darwin/arm64)         GPSLINT_ASSET="gpslint_${GPSLINT_VERSION}_darwin_arm64.tar.gz" ;;
  *) echo "no gpslint ${GPSLINT_VERSION} binary for $(uname -s)/$(uname -m); use: go install github.com/dnoe/gpslint/cmd/gpslint@v${GPSLINT_VERSION}" >&2
     GPSLINT_ASSET="" ;;
esac
if [ -n "$GPSLINT_ASSET" ] && [ -z "$(find "$DEVTOOLS/gpslint" -name gpslint -type f 2>/dev/null)" ]; then
  GPSLINT_BASE="https://github.com/dnoe/gpslint/releases/download/v${GPSLINT_VERSION}"
  curl -L --fail -o "$DEVTOOLS/data/${GPSLINT_ASSET}" "${GPSLINT_BASE}/${GPSLINT_ASSET}"
  curl -L --fail -o "$DEVTOOLS/data/gpslint-checksums.txt" "${GPSLINT_BASE}/checksums.txt"
  if command -v sha256sum >/dev/null; then
    (cd "$DEVTOOLS/data" && grep " ${GPSLINT_ASSET}\$" gpslint-checksums.txt | sha256sum -c -)
  else
    (cd "$DEVTOOLS/data" && grep " ${GPSLINT_ASSET}\$" gpslint-checksums.txt | shasum -a 256 -c -)
  fi
  tar -xzf "$DEVTOOLS/data/${GPSLINT_ASSET}" -C "$DEVTOOLS/gpslint"
fi
echo "    gpslint binary: $(find "$DEVTOOLS/gpslint" -name gpslint -type f 2>/dev/null | head -1)"

echo "==> Python environment (uv, DL-21)"
[ -x "$DEVTOOLS/.venv/bin/python" ] || uv venv "$DEVTOOLS/.venv"
if [ -f "$PWD/mb-requirements.lock" ]; then
  uv pip install --python "$DEVTOOLS/.venv/bin/python" --require-hashes --requirement "$PWD/mb-requirements.lock"
else
  uv pip install --python "$DEVTOOLS/.venv/bin/python" --requirement "$DEVTOOLS/mb_gps_emulator/requirements.txt"
fi

cat <<EOF

Done. Next:
  tools/devsim/run-graphhopper.sh                      # routing on :8989 (first import is slow)
  docker compose -f tools/devsim/compose.yaml up -d    # optional network impairment
  cd "$DEVTOOLS/mb_gps_emulator" && GRAPHHOPPER_ROUTE_URL=http://127.0.0.1:8989/route "$DEVTOOLS/.venv/bin/python" -m web
  tools/devsim/setup-sumo.sh                       # optional SUMO traffic scenarios (Phase 4)
  # Captures: gpslint check/redact per packet (see docs/DEV_SIMULATOR.md, Phase 4)
EOF

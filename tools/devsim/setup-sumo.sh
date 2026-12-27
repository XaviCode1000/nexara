#!/usr/bin/env bash
# Optional SUMO traffic generator for the tier-2 devsim (DL-45, Phase 4).
# Installs the pinned Eclipse SUMO PyPI wheel into tools/devsim/vendor/.venv-sumo
# (git-ignored). SUMO is EPL-2.0; see docs/SOURCES.md. Idempotent.
set -euo pipefail

cd "$(dirname "$0")"
SUMO_PYPI_VERSION=1.29.0.1

[ -x vendor/.venv-sumo/bin/python ] || python3 -m venv vendor/.venv-sumo
vendor/.venv-sumo/bin/pip install --quiet "eclipse-sumo==${SUMO_PYPI_VERSION}"

SP=$(vendor/.venv-sumo/bin/python -c "import site; print(site.getsitepackages()[0])")
SUMO_HOME="$SP/sumo"
export SUMO_HOME
if ! "$SUMO_HOME/bin/sumo" --version >/dev/null 2>&1; then
  echo "ERROR: the sumo binary does not run yet. On minimal images install the system" >&2
  echo "libraries it links against (Debian/Ubuntu: apt install libxrender1 libgl1)." >&2
  exit 1
fi

cat <<EOF

SUMO ready: SUMO_HOME=$SUMO_HOME
  $("$SUMO_HOME/bin/sumo" --version 2>/dev/null | head -1)

Bundled scenario (east leg, 90-degree turn, north leg; deterministic sigma=0):
  export SUMO_HOME=$SUMO_HOME
  \$SUMO_HOME/bin/netconvert --node-files tools/devsim/sumo-scenario/nodes.xml \\
    --edge-files tools/devsim/sumo-scenario/edges.xml -o /tmp/net.net.xml
  \$SUMO_HOME/bin/sumo -n /tmp/net.net.xml -r tools/devsim/sumo-scenario/rou.xml \\
    --fcd-output /tmp/fcd.xml --begin 0 --end 75
  python3 tools/devsim/fcd_to_codec8e.py /tmp/fcd.xml --every 5 \\
    --hex-out tools/devsim/data/capture.hex --send 127.0.0.1:5027
EOF

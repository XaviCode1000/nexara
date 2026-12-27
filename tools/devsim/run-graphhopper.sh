#!/usr/bin/env bash
# GraphHopper routing server for tier-2 development (DL-45).
# First start imports $DEVTOOLS/data/algeria-latest.osm.pbf (slow, ~2 GB RAM);
# later starts load the cache. Listens on 127.0.0.1:8989 by default config —
# keep it that way (development machine only). Runs from the data directory so
# config-relative paths (graph cache) also stay outside the repo.
set -euo pipefail

cd "$(dirname "$0")"
DEVTOOLS="${NEXARA_DEVTOOLS:-$PWD/../../nexara-devtools}"
cd "$DEVTOOLS/data"
exec java -Xmx2g \
  -Ddw.graphhopper.datareader.file=algeria-latest.osm.pbf \
  -jar graphhopper-web-11.1.jar \
  server config-example.yml

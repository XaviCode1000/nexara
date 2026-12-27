#!/usr/bin/env bash
# GraphHopper routing server for tier-2 development (DL-45).
# First start imports data/algeria-latest.osm.pbf into data/graph-cache (slow,
# ~2 GB RAM); later starts load the cache. Listens on 127.0.0.1:8989 by default
# config - keep it that way (development machine only).
set -euo pipefail

cd "$(dirname "$0")"
exec java -Xmx2g \
  -Ddw.graphhopper.datareader.file=data/algeria-latest.osm.pbf \
  -jar data/graphhopper-web-11.1.jar \
  server data/config-example.yml

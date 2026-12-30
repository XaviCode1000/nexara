# Map data (not committed)

`algeria.pmtiles` is a local data file and is git-ignored (`*.pmtiles`). `gps api` serves it at
`/map/algeria.pmtiles`; without it the map tab shows an error and the asset list keeps working.

Source: Protomaps daily build of OpenStreetMap (`https://build.protomaps.com/20261230.pmtiles`),
extract of Algeria, zoom 0–14, MVT, gzip, bounds `-8.68 18.95 12.0 37.1`.

```bash
# needs the protomaps CLI (go-pmtiles v1.31.2)
pmtiles extract https://build.protomaps.com/20261230.pmtiles map/algeria.pmtiles \
  --bbox=-8.68,18.95,12.0,37.1 --maxzoom=14
sha256sum map/algeria.pmtiles
# expected: 6ecdc20e128de48883324e799498606ce838920bf42d763101e388dab5c3b38f  (543 703 998 bytes)
```

Licence and attribution: OpenStreetMap contributors (ODbL); the map always shows
"© OpenStreetMap contributors". Protomaps basemap tiles are BSD-3-Clause.

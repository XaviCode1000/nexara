#!/usr/bin/env python3
"""SUMO FCD -> Teltonika Codec 8E converter for the tier-2 devsim (DL-45, Phase 4).

Eclipse SUMO simulates road traffic offline (EPL-2.0) and exports FCD: vehicle
positions in metres per time step. This script anchors the network origin
(0, 0) at a lat/lon, turns each sampled step into an AVL record (patched
mb_gps_emulator RecordBuilder, Codec 8E) and either:

  * writes a hex capture (one packet per line: the IMEI login packet first,
    then one AVL packet per record), to validate/redact with gpslint, or
  * streams the records over TCP to a Nexara listener (IMEI handshake + ACK).

Captures must stay pure hex, one packet per line: gpslint checks/redacts
single packets (CRC-16/IBM, IMEI Luhn, coordinate masking). See
docs/DEV_SIMULATOR.md.

Examples (after tools/devsim/setup.sh and tools/devsim/setup-sumo.sh):
    $SUMO_HOME/bin/sumo -n net.net.xml -r rou.xml --fcd-output fcd.xml
    python3 tools/devsim/fcd_to_codec8e.py fcd.xml --hex-out capture.hex --every 5
    python3 tools/devsim/fcd_to_codec8e.py fcd.xml --send 127.0.0.1:5027 --every 5
"""
import argparse
import math
import os
import random
import sys
import xml.etree.ElementTree as ET
from pathlib import Path

def _load_mb():
    """Import the emulator modules (clone installed by setup.sh under
    $NEXARA_DEVTOOLS, default ../nexara-devtools). Deferred so the pure
    helpers (IMEI, FCD, coordinates) stay unit-testable without the clone
    (fcd_to_codec8e_test.py runs in contracts/test.sh)."""
    vendor = Path(os.environ.get(
        "NEXARA_DEVTOOLS",
        Path(__file__).resolve().parents[2].parent / "nexara-devtools")) / "mb_gps_emulator"
    if not vendor.is_dir():
        sys.exit(f"{vendor} missing: run tools/devsim/setup.sh first")
    sys.path.insert(0, str(vendor))
    from core.recorder import RecordBuilder
    from core.tcp_client import TeltonikaClient
    from core.teltonika import CODEC_8_EXT, encode_avl_packet, encode_imei
    return RecordBuilder, TeltonikaClient, CODEC_8_EXT, encode_avl_packet, encode_imei

M_PER_DEG = 111320.0
CHUNK = 50  # records per packet when sending (the emulator's SEND_BATCH)


def luhn_digit(first14):
    """Luhn check digit for a 14-digit IMEI base (gpslint validates it)."""
    total = 0
    for i, ch in enumerate(reversed(first14)):
        d = int(ch) * (2 if i % 2 == 0 else 1)
        total += d // 10 + d % 10
    return str((10 - total % 10) % 10)


def imei_for(index, base12):
    """15-digit Luhn-valid IMEI: 12-digit base + 2-digit sequence + check digit."""
    if not 0 <= index <= 99:
        raise ValueError(
            f"vehicle index {index} does not fit the 2-digit IMEI sequence "
            "(max 100 vehicles per run)")
    return base12 + f"{index:02d}" + luhn_digit(base12 + f"{index:02d}")


def read_fcd(path):
    """Vehicle id -> [(t_s, x_m, y_m, angle_deg, speed_mps)] from a SUMO FCD file."""
    vehicles = {}
    for _, ts in ET.iterparse(path, events=("end",)):
        if ts.tag != "timestep":
            continue
        t = float(ts.get("time"))
        for v in ts.findall("vehicle"):
            vehicles.setdefault(v.get("id"), []).append(
                (t, float(v.get("x")), float(v.get("y")),
                 float(v.get("angle")), float(v.get("speed"))))
        ts.clear()
    return vehicles


def to_fix(samples, i, lat0, lon0, altitude):
    """AVL fix for sample i: metres -> degrees (equirectangular), heading from
    the movement to the next kept step when moving, FCD angle otherwise."""
    _, x, y, angle, speed = samples[i]
    heading = angle
    if i + 1 < len(samples):
        dx = samples[i + 1][1] - x
        dy = samples[i + 1][2] - y
        if dx or dy:
            heading = math.degrees(math.atan2(dx, dy)) % 360
    return {
        "lat": lat0 + y / M_PER_DEG,
        "lon": lon0 + x / (M_PER_DEG * math.cos(math.radians(lat0))),
        "altitude": altitude,
        "heading": round(heading) % 360,
        "speed_kmh": speed * 3.6,
        "satellites": 10, "pdop": 1.2, "hdop": 0.8,
        "ignition": True,
        "moving": speed > 0.5,
    }


def main(argv=None):
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("fcd", help="SUMO FCD output file (sumo --fcd-output)")
    p.add_argument("--every", type=int, default=1, help="keep every Nth step (default 1)")
    p.add_argument("--lat0", type=float, default=36.7201, help="latitude of the SUMO origin (0,0)")
    p.add_argument("--lon0", type=float, default=3.1852, help="longitude of the SUMO origin (0,0)")
    p.add_argument("--altitude", type=int, default=100, help="altitude sent in every record")
    p.add_argument("--epoch-ms", type=int, default=1767225600000,
                   help="timestamp_ms of FCD t=0 (default 2026-01-01T00:00:00Z)")
    p.add_argument("--imei-base", default="356307042440",
                   help="first 12 IMEI digits; sequence + Luhn digit are appended")
    p.add_argument("--hex-out", help="write a one-packet-per-line hex capture for gpslint")
    p.add_argument("--send", metavar="HOST:PORT",
                   help="stream records over TCP (Codec 8E, IMEI handshake + ACK)")
    args = p.parse_args(argv)
    if not (args.hex_out or args.send):
        p.error("nothing to do: pass --hex-out and/or --send")
    if len(args.imei_base) != 12 or not args.imei_base.isdigit():
        p.error("--imei-base must be exactly 12 digits")
    if args.every < 1:
        p.error("--every must be >= 1")

    RecordBuilder, TeltonikaClient, CODEC_8_EXT, encode_avl_packet, encode_imei = _load_mb()
    builder = RecordBuilder(False, random.Random(42))
    vehicles = read_fcd(args.fcd)
    if not vehicles:
        sys.exit(f"no vehicles found in {args.fcd}")

    lines, total = [], 0
    for index, vid in enumerate(sorted(vehicles), start=1):
        imei = imei_for(index, args.imei_base)
        samples = vehicles[vid][:: args.every]
        records, odometer, prev = [], 0.0, None
        for i, s in enumerate(samples):
            if prev is not None:
                odometer += math.hypot(s[1] - prev[1], s[2] - prev[2])
            prev = s
            fix = to_fix(samples, i, args.lat0, args.lon0, args.altitude)
            records.append(builder.build(fix, args.epoch_ms + round(s[0] * 1000),
                                         round(odometer), round(odometer)))
        total += len(records)
        if args.hex_out:
            lines.append(encode_imei(imei).hex())
            lines += [encode_avl_packet([r], codec=CODEC_8_EXT).hex() for r in records]
        if args.send and records:
            host, port = args.send.rsplit(":", 1)
            client = TeltonikaClient(host, int(port), imei, timeout=10, codec=CODEC_8_EXT)
            for k in range(0, len(records), CHUNK):
                client.send(records[k:k + CHUNK])
            client.close()
        print(f"{vid} imei={imei} records={len(records)}")

    if args.hex_out:
        out = Path(args.hex_out)
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text("\n".join(lines) + "\n")
        print(f"wrote {len(lines)} packets to {out}")
    print(f"total records={total} vehicles={len(vehicles)}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

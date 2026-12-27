#!/usr/bin/env python3
"""Phase 4 end-to-end test (DL-45): SUMO FCD -> Codec 8E -> strict listener.

Runs netconvert+sumo on tools/devsim/sumo-scenario/ when the binaries are
available (tools/devsim/setup-sumo.sh), otherwise uses the bundled
example-fcd.xml. Converts with fcd_to_codec8e.py (--hex-out and --send) into
a strict listener that checks the IMEI handshake, IMEI Luhn and CRC16-IBM
(contracts/json) before ACKing. Verifies the hex capture decodes to the same
records, and runs gpslint check/redact when the pinned binary installed by
setup.sh is present (documented skip otherwise).

Run with the mb venv from setup.sh:
    $NEXARA_DEVTOOLS/.venv/bin/python tools/devsim/phase4_smoke_test.py
SUMO is located via $SUMO_HOME, $NEXARA_DEVTOOLS/.venv-sumo, or PATH.
"""
import glob
import os
import re
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
DEVSIM = REPO / "tools" / "devsim"
DEVTOOLS = Path(os.environ.get("NEXARA_DEVTOOLS", REPO.parent / "nexara-devtools"))
VENDOR = DEVTOOLS / "mb_gps_emulator"
PORT = 15028
EXPECTED_VEHICLES = 2

sys.path.insert(0, str(VENDOR))
sys.path.insert(0, str(REPO / "contracts/json"))
sys.path.insert(0, str(DEVSIM))
import teltonika_codec8e as nx
from core.teltonika import decode_avl_packet
from fcd_to_codec8e import luhn_digit

received = []  # (imei, [decoded record, ...]) per connection, in arrival order


def listener():
    srv = socket.socket()
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind(("127.0.0.1", PORT))
    srv.listen(4)
    srv.settimeout(30)
    for _ in range(EXPECTED_VEHICLES):
        conn, _ = srv.accept()
        conn.settimeout(30)

        def exact(n):
            buf = b""
            while len(buf) < n:
                chunk = conn.recv(n - len(buf))
                if not chunk:
                    raise EOFError
                buf += chunk
            return buf

        try:
            imei_len = struct.unpack(">H", exact(2))[0]
            imei = exact(imei_len).decode()
            assert imei_len == 15 and imei[-1] == luhn_digit(imei[:14]), f"bad IMEI {imei}"
            conn.sendall(b"\x01")
            records = []
            while True:
                try:
                    head = exact(8)
                except EOFError:
                    break
                assert head[:4] == b"\x00\x00\x00\x00", "bad preamble"
                blen = struct.unpack(">I", head[4:])[0]
                body = exact(blen)
                crc = struct.unpack(">I", exact(4))[0]
                assert nx.crc16_ibm(body) == crc, "CRC mismatch vs Nexara"
                records += decode_avl_packet(head + body + struct.pack(">I", crc))
                conn.sendall(struct.pack(">I", body[1]))  # ACK num1 (Codec 8E)
            received.append((imei, records))
        finally:
            conn.close()
    srv.close()


def find_sumo_bin():
    candidates = []
    if os.environ.get("SUMO_HOME"):
        candidates.append(Path(os.environ["SUMO_HOME"]) / "bin")
    candidates += [Path(p) for p in glob.glob(
        str(DEVTOOLS / ".venv-sumo" / "lib" / "python*" / "site-packages" / "sumo" / "bin"))]
    if shutil.which("sumo"):
        candidates.append(Path(shutil.which("sumo")).parent)
    for d in candidates:
        if (d / "sumo").exists() and (d / "netconvert").exists():
            return d
    return None


def make_fcd(workdir):
    scen = DEVSIM / "sumo-scenario"
    bindir = find_sumo_bin()
    if bindir is None:
        print("SUMO binaries not found: using bundled sumo-scenario/example-fcd.xml "
              "(install with tools/devsim/setup-sumo.sh)")
        return scen / "example-fcd.xml"
    for name in ("nodes.xml", "edges.xml", "rou.xml"):
        shutil.copy(scen / name, workdir / name)
    env = dict(os.environ)
    env["SUMO_HOME"] = str(bindir.parent)

    def run_tool(cmd, expect):
        # SUMO binaries in the devsim sandbox link stub X11/GL libraries and can
        # die on exit after writing their output; trust the artifact, not rc.
        proc = subprocess.run(cmd, cwd=workdir, env=env, capture_output=True, text=True)
        if proc.returncode != 0:
            print(f"note: {Path(cmd[0]).name} exited {proc.returncode} (output checked instead)")
        if not expect.exists() or expect.stat().st_size == 0:
            raise RuntimeError(f"{cmd[0]} produced no {expect.name}: {proc.stderr[-400:]}")

    run_tool([str(bindir / "netconvert"), "--node-files", "nodes.xml",
              "--edge-files", "edges.xml", "-o", "net.net.xml"], workdir / "net.net.xml")
    run_tool([str(bindir / "sumo"), "-n", "net.net.xml", "-r", "rou.xml",
              "--fcd-output", "fcd.xml", "--begin", "0", "--end", "75",
              "--step-length", "1"], workdir / "fcd.xml")
    print(f"SUMO generated FCD with {bindir / 'sumo'}")
    return workdir / "fcd.xml"


def find_gpslint():
    candidates = [os.environ.get("GPSLINT_BIN"), shutil.which("gpslint"),
                  str(DEVTOOLS / "gpslint" / "gpslint")]
    candidates += glob.glob(str(DEVTOOLS / "gpslint" / "**" / "gpslint"), recursive=True)
    for c in candidates:
        if c and Path(c).exists():
            return c
    return None


def gpslint_section(capture_lines, workdir):
    binary = find_gpslint()
    avl = [ln for ln in capture_lines if not ln.startswith("000f")][0]
    if binary is None:
        print("gpslint binary not installed (setup.sh fetches v0.3.9 where GitHub "
              "release assets are reachable); capture format already validated via "
              "mb decoder + Nexara CRC + IMEI Luhn above")
        return
    one = workdir / "one.hex"
    one.write_text(avl + "\n")
    chk = subprocess.run([binary, "check", str(one)], capture_output=True, text=True)
    assert chk.returncode == 0 and "PASS" in chk.stdout, (chk.stdout, chk.stderr)
    red = subprocess.run([binary, "redact", str(one)], capture_output=True, text=True)
    assert red.returncode == 0, red.stderr
    red_hex = workdir / "one.redacted.hex"
    red_hex.write_text(red.stdout)
    chk2 = subprocess.run([binary, "check", str(red_hex)], capture_output=True, text=True)
    assert chk2.returncode == 0 and "PASS" in chk2.stdout, (chk2.stdout, chk2.stderr)
    orig = decode_avl_packet(bytes.fromhex(avl))[0]
    masked = decode_avl_packet(bytes.fromhex(red.stdout.strip()))[0]
    assert (masked["lat"], masked["lon"]) != (orig["lat"], orig["lon"]), "redact kept coords"
    print(f"gpslint check PASS (crc_ok) | redact masks coords ({orig['lat']:.4f},"
          f"{orig['lon']:.4f}) -> ({masked['lat']:.4f},{masked['lon']:.4f}) and re-checks PASS")


def main():
    if not VENDOR.is_dir():
        sys.exit(f"{VENDOR} missing: run tools/devsim/setup.sh first")
    workdir = Path(tempfile.mkdtemp(prefix="phase4-"))
    print(f"workdir: {workdir}")
    fcd = make_fcd(workdir)
    hex_out = workdir / "capture.hex"

    thread = threading.Thread(target=listener, daemon=True)
    thread.start()
    time.sleep(0.3)
    proc = subprocess.run(
        [sys.executable, str(DEVSIM / "fcd_to_codec8e.py"), str(fcd), "--every", "5",
         "--hex-out", str(hex_out), "--send", f"127.0.0.1:{PORT}"],
        cwd=REPO, capture_output=True, text=True, timeout=120)
    print(proc.stdout, end="")
    assert proc.returncode == 0, proc.stderr
    thread.join(timeout=20)
    assert len(received) == EXPECTED_VEHICLES, f"connections received: {len(received)}"

    stats = re.findall(r"(veh\d+) imei=(\d{15}) records=(\d+)", proc.stdout)
    assert len(stats) == EXPECTED_VEHICLES, stats
    by_imei = dict(received)
    veh_records = {}
    for vid, imei, count in stats:
        assert imei in by_imei, f"{vid}: no connection for {imei}"
        assert len(by_imei[imei]) == int(count), f"{vid}: ACKed {len(by_imei[imei])} != {count}"
        veh_records[vid] = by_imei[imei]

    veh0 = veh_records["veh0"]
    assert veh0[0]["angle"] == 90 and veh0[0]["speed_kmh"] >= 45, veh0[0]
    assert any(r["angle"] == 0 for r in veh0), "no northbound record after the turn"
    assert max(r["lon"] for r in veh0) - min(r["lon"] for r in veh0) > 0.004, "no eastbound leg"
    assert veh0[-1]["lat"] - veh0[0]["lat"] > 0.001, "no northbound leg"
    print(f"veh0: east leg (angle=90, {veh0[0]['speed_kmh']} km/h) -> turn -> north leg (angle=0), "
          f"lon span {max(r['lon'] for r in veh0) - min(r['lon'] for r in veh0):.4f} deg")

    lines = hex_out.read_text().splitlines()
    logins = [ln for ln in lines if ln.startswith("000f")]
    from_hex = []
    for ln in lines:
        if not ln.startswith("000f"):
            from_hex += decode_avl_packet(bytes.fromhex(ln))
    assert len(logins) == EXPECTED_VEHICLES, logins
    assert len(from_hex) == sum(len(r) for r in veh_records.values()), "capture record count"
    assert abs(from_hex[0]["lat"] - veh0[0]["lat"]) < 1e-7
    assert abs(from_hex[0]["lon"] - veh0[0]["lon"]) < 1e-7
    print(f"capture.hex: {len(logins)} login + {len(from_hex)} AVL packets, decodes to the "
          f"same records as TCP (Nexara CRC ok on the wire)")

    gpslint_section(lines, workdir)
    print("PHASE4 SMOKE: PASS (SUMO FCD -> Codec 8E TCP + hex capture, Nexara CRC ok)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

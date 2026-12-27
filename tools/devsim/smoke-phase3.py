"""Tier-2 Phase 3 smoke (DL-45, R02+R34): patched emulator EYE thermal model
+ FMC130 sleep suppression over TCP, validated against the strict Nexara
listener (CRC16-IBM from contracts/json/teltonika_codec8e.py) and the
emulator's own Codec 8E decoder.

Run after tools/devsim/setup.sh:
    $NEXARA_DEVTOOLS/.venv/bin/python tools/devsim/smoke-phase3.py
"""
import os, random, socket, struct, sys, threading, time
from pathlib import Path
REPO = Path(__file__).resolve().parents[2]
DEVTOOLS = Path(os.environ.get("NEXARA_DEVTOOLS", REPO.parent / "nexara-devtools"))
sys.path.insert(0, str(DEVTOOLS / "mb_gps_emulator"))
sys.path.insert(0, str(REPO / "contracts/json"))
os.environ["EMULATOR_EYE_COUNT"] = "2"
import teltonika_codec8e as nx
from core.eye import EyeUnit
from core.recorder import RecordBuilder, RecordPolicy
from core.tcp_client import TeltonikaClient
from core.teltonika import CODEC_8_EXT, decode_avl_packet

eye = EyeUnit.from_device({"eye_enabled": 0, "eye_count": 1, "eye_ambient_c": 38.0}, random.Random(7))
print(f"env fallback EMULATOR_EYE_COUNT -> EyeUnit count={eye.count}")
builder = RecordBuilder(True, random.Random(3))
T0 = 1767225600000
def fix(ignition, moving, speed): return {"lat":36.7201,"lon":3.1852,"altitude":100,"heading":90,"speed_kmh":speed,"satellites":10,"pdop":1.2,"hdop":0.8,"ignition":ignition,"moving":moving}
records, labels = [], []
# 1) reefer on 30 min
for _ in range(1800): eye.step(1.0, {"ignition": True})
records.append(builder.build(fix(True,True,60), T0, 10000, 5000, extra_io=eye.record_io())); labels.append("reefer-on")
# 2) door open 30 min
eye.set_door(True)
for _ in range(1800): eye.step(1.0, {"ignition": True})
records.append(builder.build(fix(True,False,0), T0+1800000, 10000, 5000, extra_io=eye.record_io())); labels.append("door-open")
print(f"thermal: slot1 reefer={records[0].io_2b[10800]/100:.2f}C door-open={records[1].io_2b[10800]/100:.2f}C magnet={records[1].io_1b[10808]}")
# 3) deep-sleep record via policy tracking (stationary, ignition off, t jumps)
eye.set_door(False)
policy = RecordPolicy(30, True, stop_period_s=3600)
parked = fix(False, False, 0)
policy.check(parked, 0.0); policy.saved(parked, 0.0)
is_sleep = policy.sleeping(parked, 3600.0)
for _ in range(600): eye.step(1.0, {"ignition": False})
records.append(builder.build(parked, T0+3600000, 10000, 5000, extra_io=eye.record_io(), sleep=is_sleep)); labels.append("deep-sleep")
print(f"deep-sleep flag={is_sleep} io1b={sorted(records[2].io_1b)} io4b={sorted(records[2].io_4b)}")

frames = []
def listener(port):
    srv = socket.socket(); srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind(("127.0.0.1", port)); srv.listen(3); srv.settimeout(30)
    conn, _ = srv.accept(); conn.settimeout(30)
    def exact(n):
        b = b""
        while len(b) < n: b += conn.recv(n - len(b))
        return b
    ln = struct.unpack(">H", exact(2))[0]; assert exact(ln) == b"356307042440001", "IMEI mismatch"
    conn.sendall(b"\x01")
    for _ in labels:
        head = exact(8); blen = struct.unpack(">I", head[4:])[0]
        body = exact(blen); crc = exact(4)
        assert nx.crc16_ibm(body) == struct.unpack(">I", crc)[0], "CRC mismatch vs Nexara"
        frames.append(head + body + crc)
        conn.sendall(struct.pack(">I", body[1]))
    conn.close(); srv.close()
t=threading.Thread(target=listener,args=(15027,),daemon=True); t.start(); time.sleep(0.3)
client = TeltonikaClient("127.0.0.1",15027,"356307042440001",timeout=10,codec=CODEC_8_EXT)
for rec,lab in zip(records,labels):
    acc = client.send([rec]); print(f"{lab}: ACK accepted={acc}")
client.close(); t.join(timeout=10)
assert len(frames)==3
d=[decode_avl_packet(f)[0]["io"] for f in frames]
assert d[0][10800] < 800 and d[0][10808]==0, d[0]
assert d[1][10800] > d[0][10800] and d[1][10808]==1, d[1]
assert 181 not in d[2] and 182 not in d[2] and 16 not in d[2] and 199 not in d[2] and 21 not in d[2] and 69 not in d[2], d[2]
assert 10800 in d[2] and d[2][10800] > 2000, d[2]  # EYE still reported (warm box after door phase)
print(f"decoded slot1 temps: reefer={d[0][10800]/100:.2f}C door={d[1][10800]/100:.2f}C sleep={d[2][10800]/100:.2f}C humidity={d[0][10804]}%")
print("PHASE3 SMOKE: PASS (thermal excursion + door magnet + deep-sleep IO suppression, Nexara CRC ok)")

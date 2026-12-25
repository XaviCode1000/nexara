# /// script
# requires-python = ">=3.12"
# dependencies = ["jsonschema==4.26.0"]
# ///
"""Reads the schema and example in this folder and checks that the contract accepts and rejects what it should."""
import copy, hashlib, json, pathlib, struct
from datetime import datetime
from jsonschema import Draft202012Validator
from teltonika_codec8e import avl_record, packet

here = pathlib.Path(__file__).parent
example, schema = (json.loads((here / f"telemetry.record.v1.{n}.json").read_text()) for n in ("example", "schema"))
Draft202012Validator.check_schema(schema); v = Draft202012Validator(schema)
assert not list(v.iter_errors(example)), [e.message for e in v.iter_errors(example)]
print("OK   example valid")

# The example genuinely corresponds to a Codec 8E frame
t = datetime.fromisoformat(example["timestamps"]["device_time"]); p = example["position"]
frame = packet([avl_record(round(t.timestamp() * 1000), p["lon"], p["lat"], speed=72, alt=120, angle=215, sats=12,
                           io1={239: 1, 10804: 68, 10808: 1}, io2={66: 24600, 10800: 480, 10801: 25000})])
r = example["raw"]; slice = frame[r["byte_offset"]:r["byte_offset"] + r["byte_length"]]
assert hashlib.sha256(slice).hexdigest()[:32] == r["record_hash"] and len(frame) == r["byte_offset"] + r["byte_length"] + 5
assert struct.unpack(">Q", slice[:8])[0] == round(t.timestamp() * 1000)
rx = datetime.fromisoformat(example["timestamps"]["received_at"]); assert round((rx - t).total_seconds() * 1000) == example["delivery"]["lag_ms"]
print("OK   hash, byte offset, time and lag match the frame")


def rejects(name, change):
    m = copy.deepcopy(example); change(m); assert list(v.iter_errors(m)), f"ACCEPTED BY MISTAKE: {name}"; print("OK   rejects:", name)


rejects("organization added at root (tenant_id)", lambda m: m.update(tenant_id="org_Z"))
rejects("no link to the raw packet", lambda m: m.pop("raw"))
rejects("no processed_at", lambda m: m["timestamps"].pop("processed_at"))
rejects("sensor error published with a value", lambda m: m["measurements"][2].update(value=250.0))
rejects("invented BLE time", lambda m: m["measurements"][1].update(observed_at="2026-12-23T10:30:00Z"))
rejects("time without UTC", lambda m: m["timestamps"].update(device_time="2026-12-23T11:30:00+01:00"))
s = copy.deepcopy(example); s["context"] = None
for x in s["measurements"]:
    x["context"] = None
    if "slot" in x["subject"]: x["subject"].update(scheme="ble_slot", id=f'dev_001/{x["subject"]["slot"]}')
assert not list(v.iter_errors(s)); print("OK   accepts decoder output: null context and slot only, no MAC")
rejects("slot 5, which does not exist", lambda m: m["measurements"][1]["subject"].update(slot=5))
rejects("ble_slot without stating which slot", lambda m: (m["measurements"][1]["subject"].update(scheme="ble_slot"), m["measurements"][1]["subject"].pop("slot")))
# The example slot is the one stated by the AVL: 10800 = 1, 10801 = 2
assert all(int(x["source_ref"][4:]) - 10799 == x["subject"]["slot"] for x in example["measurements"] if "slot" in x["subject"]); print("OK   slot matches the source AVL")

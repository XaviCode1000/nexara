# /// script
# requires-python = ">=3.12"
# dependencies = ["jsonschema==4.26.0"]
# ///
"""Lee el esquema y el ejemplo de esta carpeta y comprueba que el contrato acepta y rechaza lo que debe."""
import copy, hashlib, json, pathlib, struct
from datetime import datetime
from jsonschema import Draft202012Validator
from teltonika_codec8e import avl_record, packet

aqui = pathlib.Path(__file__).parent
ej, esquema = (json.loads((aqui / f"telemetry.record.v1.{n}.json").read_text()) for n in ("ejemplo", "schema"))
Draft202012Validator.check_schema(esquema); v = Draft202012Validator(esquema)
assert not list(v.iter_errors(ej)), [e.message for e in v.iter_errors(ej)]
print("OK   ejemplo válido")

# El ejemplo corresponde de verdad a una trama Codec 8E
t = datetime.fromisoformat(ej["timestamps"]["device_time"]); p = ej["position"]
trama = packet([avl_record(round(t.timestamp() * 1000), p["lon"], p["lat"], speed=72, alt=120, angle=215, sats=12,
                           io1={239: 1, 10804: 68, 10808: 1}, io2={66: 24600, 10800: 480, 10801: 25000})])
r = ej["raw"]; trozo = trama[r["byte_offset"]:r["byte_offset"] + r["byte_length"]]
assert hashlib.sha256(trozo).hexdigest()[:32] == r["record_hash"] and len(trama) == r["byte_offset"] + r["byte_length"] + 5
assert struct.unpack(">Q", trozo[:8])[0] == round(t.timestamp() * 1000)
rx = datetime.fromisoformat(ej["timestamps"]["received_at"]); assert round((rx - t).total_seconds() * 1000) == ej["delivery"]["lag_ms"]
print("OK   huella, posición en bytes, hora y retraso coinciden con la trama")


def rechaza(nombre, cambio):
    m = copy.deepcopy(ej); cambio(m); assert list(v.iter_errors(m)), f"ACEPTADO POR ERROR: {nombre}"; print("OK   rechaza:", nombre)


rechaza("organización añadida en la raíz (tenant_id)", lambda m: m.update(tenant_id="org_Z"))
rechaza("sin enlace al paquete crudo", lambda m: m.pop("raw"))
rechaza("sin processed_at", lambda m: m["timestamps"].pop("processed_at"))
rechaza("error de sensor publicado con valor", lambda m: m["measurements"][2].update(value=250.0))
rechaza("hora BLE inventada", lambda m: m["measurements"][1].update(observed_at="2026-12-23T10:30:00Z"))
rechaza("hora sin UTC", lambda m: m["timestamps"].update(device_time="2026-12-23T11:30:00+01:00"))
s = copy.deepcopy(ej); s["context"] = None
for x in s["measurements"]:
    x["context"] = None
    if "slot" in x["subject"]: x["subject"].update(scheme="ble_slot", id=f'dev_001/{x["subject"]["slot"]}')
assert not list(v.iter_errors(s)); print("OK   acepta la salida del decodificador: context null y solo la ranura, sin MAC")
rechaza("ranura 5, que no existe", lambda m: m["measurements"][1]["subject"].update(slot=5))
rechaza("ble_slot sin decir qué ranura", lambda m: (m["measurements"][1]["subject"].update(scheme="ble_slot"), m["measurements"][1]["subject"].pop("slot")))
# La ranura del ejemplo es la que dice el AVL: 10800 = 1, 10801 = 2
assert all(int(x["source_ref"][4:]) - 10799 == x["subject"]["slot"] for x in ej["measurements"] if "slot" in x["subject"]); print("OK   la ranura coincide con el AVL de origen")

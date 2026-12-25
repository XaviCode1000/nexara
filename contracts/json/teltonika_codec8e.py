"""Minimal Teltonika Codec 8 Extended (0x8E) frame generator for tests.

Format source: wiki.teltonika-gps.com/view/Teltonika_Data_Sending_Protocols
This is an evidence tool, not production code.
"""
import struct


def crc16_ibm(data: bytes) -> int:
    crc = 0
    for b in data:
        crc ^= b
        for _ in range(8):
            crc = (crc >> 1) ^ 0xA001 if crc & 1 else crc >> 1
    return crc


def avl_record(ts_ms, lon, lat, speed=60, alt=50, angle=90, sats=10, io1=None, io2=None, io4=None, io8=None, prio=0, event=0):
    """An AVL record. These bytes are the ones hashed for idempotency."""
    io1, io2, io4, io8 = io1 or {}, io2 or {}, io4 or {}, io8 or {}
    out = struct.pack(">QBiiHHBH", ts_ms, prio, round(lon * 1e7), round(lat * 1e7), alt, angle, sats, speed)
    out += struct.pack(">HH", event, len(io1) + len(io2) + len(io4) + len(io8))
    out += struct.pack(">H", len(io1)) + b"".join(struct.pack(">HB", k, v & 0xFF) for k, v in io1.items())
    out += struct.pack(">H", len(io2)) + b"".join(struct.pack(">HH", k, v & 0xFFFF) for k, v in io2.items())
    out += struct.pack(">H", len(io4)) + b"".join(struct.pack(">HI", k, v) for k, v in io4.items())
    out += struct.pack(">H", len(io8)) + b"".join(struct.pack(">HQ", k, v) for k, v in io8.items())
    out += struct.pack(">H", 0)  # NX
    return out


def packet(records):
    body = bytes([0x8E, len(records)]) + b"".join(records) + bytes([len(records)])
    return struct.pack(">II", 0, len(body)) + body + struct.pack(">I", crc16_ibm(body))


def login(imei: str):
    return struct.pack(">H", len(imei)) + imei.encode()


def typical_record(ts_ms, lon, lat, sensors=4, **kw):
    """'Typical' ASSUMED record: 10 vehicle IO + 5 IO per EYE sensor in MAC mode."""
    io1 = {239: 1, 240: 1, 21: 4, 69: 1}
    io2 = {66: 13800, 67: 4100, 181: 12, 182: 8}
    io4 = {16: 123456789, 199: 1000}
    for i in range(sensors):
        io2[10800 + i] = 450 + i   # temperature x0.01 °C
        io1[10804 + i] = 55        # humidity %
        io1[10808 + i] = 0         # magnet
        io1[10820 + i] = 0         # low battery
        io2[10824 + i] = 3000      # voltage
    return avl_record(ts_ms, lon, lat, io1=io1, io2=io2, io4=io4, **kw)


if __name__ == "__main__":  # uv run teltonika_codec8e.py
    official = bytes.fromhex("000000000000004A8E010000016B412CEE000100000000000000000000000000000000010005000100010100010011001D"
                            "00010010015E2C880002000B000000003544C87A000E000000001DD7E06A00000100002994")
    mine = packet([avl_record(0x16B412CEE00, 0, 0, speed=0, alt=0, angle=0, sats=0, prio=1, event=1, io1={1: 1}, io2={17: 0x1D},
                             io4={16: 0x15E2C88}, io8={11: 0x3544C87A, 14: 0x1DD7E06A})])
    assert mine == official, (mine.hex(), official.hex())
    c8 = bytes.fromhex("000000000000003608010000016B40D8EA30010000000000000000000000000000000105021503010101425E0F01F10000601A014E0000000000000000010000C7CF")
    assert crc16_ibm(c8[8:-4]) == struct.unpack(">I", c8[-4:])[0]
    print("OK: 8E frame byte-for-byte identical to the official example and Codec 8 example CRC correct")

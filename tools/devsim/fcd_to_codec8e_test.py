#!/usr/bin/env python3
"""Unit tests for the pure helpers of fcd_to_codec8e (tier-2 devsim, DL-45).

Runs in the product suite (contracts/test.sh) WITHOUT the emulator clone:
fcd_to_codec8e imports mb lazily, so only IMEI/FCD/coordinate helpers are
exercised here. Packet-level behaviour stays covered by phase4_smoke_test.py
(needs the clone) and by the tier-1 simgps acceptance tests.
"""
import importlib.util
import subprocess
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location(
    "fcd_to_codec8e", HERE / "fcd_to_codec8e.py")
fcd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fcd)


def canonical_luhn_digit(first14):
    """Independent IMEI Luhn check digit (from the specification)."""
    total = 0
    for i, ch in enumerate(reversed(first14)):
        d = int(ch)
        if i % 2 == 0:
            d *= 2
        total += d // 10 + d % 10
    return str((10 - total % 10) % 10)


class TestImei(unittest.TestCase):
    def test_known_vector(self):
        # Phase-4 evidence vehicle (evidencias/2026-12-27/devsim-phase4.log).
        self.assertEqual(fcd.imei_for(1, "356307042440"), "356307042440015")

    def test_luhn_digit_matches_canonical(self):
        for base in ("35630704244000", "35630704244099", "12345678901234"):
            self.assertEqual(fcd.luhn_digit(base), canonical_luhn_digit(base))

    def test_sequence_bounds(self):
        self.assertEqual(len(fcd.imei_for(99, "356307042440")), 15)
        for bad in (100, -1):
            with self.assertRaises(ValueError):
                fcd.imei_for(bad, "356307042440")


class TestConversion(unittest.TestCase):
    def test_to_fix_meters_to_degrees(self):
        samples = [(0.0, 0.0, 0.0, 0.0, 10.0), (1.0, 100.0, 0.0, 0.0, 10.0)]
        fix = fcd.to_fix(samples, 0, 36.7201, 3.1852, 100)
        self.assertAlmostEqual(fix["lat"], 36.7201)
        self.assertAlmostEqual(fix["lon"], 3.1852)  # origin sample (0 m, 0 m)
        self.assertAlmostEqual(fix["speed_kmh"], 36.0)
        self.assertEqual(fix["heading"], 90)  # eastbound movement to next sample
        fix1 = fcd.to_fix(samples, 1, 36.7201, 3.1852, 100)
        self.assertGreater(fix1["lon"], 3.1852)  # +100 m east

    def test_read_fcd_example(self):
        vehicles = fcd.read_fcd(HERE / "sumo-scenario" / "example-fcd.xml")
        self.assertEqual(len(vehicles), 2)
        for samples in vehicles.values():
            self.assertTrue(samples)
            times = [s[0] for s in samples]
            self.assertEqual(times, sorted(times))


class TestCliValidation(unittest.TestCase):
    def test_every_must_be_positive(self):
        proc = subprocess.run(
            [sys.executable, str(HERE / "fcd_to_codec8e.py"), "unused.xml",
             "--every", "0", "--hex-out", "/tmp/unused.hex"],
            capture_output=True, text=True)
        self.assertEqual(proc.returncode, 2)
        self.assertIn("--every", proc.stderr)


if __name__ == "__main__":
    unittest.main()

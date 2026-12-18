#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-or-later
"""Tests for loops.py on synthetic sound: python3 -m unittest test_loops"""
import json
import os
import subprocess
import tempfile
import unittest

import numpy as np
from scipy import signal

import loops
import pack

R = loops.RATE


def rain(seconds, seed=1):
    """Steady, rain-like noise: white noise, low-passed, slowly varying."""
    rng = np.random.default_rng(seed)
    n = int(seconds * R)
    x = rng.standard_normal((n, 2)).astype(np.float32)
    sos = signal.butter(2, 6000, "lowpass", fs=R, output="sos")
    x = signal.sosfilt(sos, x, axis=0)
    swell = 1 + 0.2 * np.sin(np.arange(n) / R * 2 * np.pi / 37)[:, None]
    return (0.05 * x * swell).astype(np.float32)


def bark(x, at, db=25, length=0.3):
    """A loud short burst (a bark, a door) at s."""
    i, n = int(at * R), int(length * R)
    tone = np.sin(2 * np.pi * 700 * np.arange(n) / R) * np.hanning(n)
    level = np.sqrt(np.mean(x ** 2)) * 10 ** (db / 20)
    x[i:i + n] += (level * tone)[:, None].astype(np.float32)


class Loops(unittest.TestCase):
    def test_events_found(self):
        x = rain(120)
        for t in (20, 61.5, 100):
            bark(x, t)
        evs = loops.events(x)
        found = [s for s, _, k, _ in evs if k == "transient"]
        self.assertEqual(len(found), 3, evs)
        for t, s in zip((20, 61.5, 100), found):
            self.assertLess(abs(s - t), 0.2)
        self.assertEqual(loops.events(rain(120, 2)), [])

    def test_spike(self):
        x = rain(120)
        x[int(50 * R):int(58 * R)] *= 3  # a gust: 8 s nearly 10 dB up
        kinds = {k for _, _, k, _ in loops.events(x)}
        self.assertIn("spike", kinds)

    def test_steady_stretches(self):
        x = rain(200)
        bark(x, 50)
        bark(x, 60)  # 9 s apart: too short to keep
        st = loops.steady(x, loops.events(x))
        self.assertEqual(len(st), 2)
        self.assertAlmostEqual(st[0][0], 61.3, delta=0.5)  # the longest first
        self.assertAlmostEqual(st[1][1], 49, delta=0.5)

    def test_loop(self):
        x = rain(200)
        bark(x, 70)  # the material is joined around it
        loop, rep = loops.process(x, target_s=120, target_lufs=-30)
        self.assertEqual(rep["transients"], 1)
        self.assertEqual(len(rep["used"]), 2)
        self.assertEqual(rep["events_left_in_loop"], 0)
        self.assertGreaterEqual(rep["loop_s"], 119)
        self.assertLess(abs(rep["lufs"] - -30), 0.5)
        # the seam is like any other moment
        self.assertLessEqual(rep["seam_db"], rep["inside_p95_db"], rep)
        self.assertLess(abs(rep["seam_level_step_db"]), 1.0, rep)
        # played twice, the join has no jump
        wrap = np.abs(loop[0] - loop[-1]).max()
        self.assertLess(wrap, 6 * np.abs(np.diff(loop, axis=0)).mean() + 1e-3)

    def test_short_source(self):
        loop, rep = loops.process(rain(60), target_s=600, target_lufs=-30)
        self.assertGreater(rep["loop_s"], 45)  # about as long as it allows
        self.assertLess(rep["loop_s"], 60)

    def test_limit(self):
        x = rain(30)
        for t in (0.001, 10, 29.9):  # the first and last by the seam
            bark(x, t, db=40, length=0.05)
        y, n = loops.limit(x)
        self.assertGreater(n, 0)
        _, peak = loops.loudness(np.concatenate([y, y]))  # the seam too
        self.assertLessEqual(peak, -1.0)
        quiet = slice(int(5 * R), int(9 * R))  # away from the peaks, untouched
        np.testing.assert_array_equal(y[quiet], x[quiet])

    def test_crackles_left_quieter(self):
        x = rain(200)
        for t in range(10, 190, 7):
            bark(x, t, db=40, length=0.02)  # sharp, loud crackles
        with self.assertRaises(ValueError):  # with rain's limits, nothing is steady
            loops.process(x, target_s=120, target_lufs=-20)
        loop, rep = loops.process(x, target_s=120, target_lufs=-20, transient_db=60, spike_db=30)
        self.assertLess(rep["lufs"], -21)  # quieter rather than squashed
        self.assertLessEqual(rep["true_peak_dbtp"], -1.0)

    def test_equal_power(self):
        fin, fout = loops.equal_power(1000)
        np.testing.assert_allclose(fin ** 2 + fout ** 2, 1, atol=1e-9)


class Skip(unittest.TestCase):
    def test_pasted_clip_found(self):
        self.assertLess(loops.repeats(rain(120))[0], 0.15)
        again, after = loops.repeats(np.tile(rain(25), (5, 1)))
        self.assertGreater(again, 0.8)
        self.assertAlmostEqual(after % 25, 0, delta=0.05)

    def test_drift_taken_out(self):
        x = rain(120)
        t = np.arange(len(x)) / len(x)
        y, drift = loops.level_drift(x * (10 ** (-8 * t / 20))[:, None].astype(np.float32))
        self.assertAlmostEqual(drift, -8, delta=0.8)
        db = loops.levels(y)
        self.assertLess(abs(np.mean(db[:740]) - np.mean(db[-740:])), 0.5)  # 37 s, one swell of rain()

    def test_skipped_stretch_left_out(self):
        x = rain(200)
        loop, rep = loops.process(x, target_s=300, target_lufs=-20, skip=[(60, 80)])
        self.assertEqual([k["kind"] for k in rep["events"]], ["skip"])
        for s, e in rep["used"]:
            self.assertTrue(e <= 60 or s >= 80, rep["used"])


class Encode(unittest.TestCase):
    def test_format_tags_and_exact_length(self):
        args = pack.load(pack.PACK, None)["format"]["ffmpeg"].split()
        x = rain(3)
        with tempfile.TemporaryDirectory() as d:
            p = os.path.join(d, "a.flac")
            loops.encode(x, p, args, tags={"TITLE": "Light rain", "ARTIST": "Sounds"})
            y = loops.decode(p)
            out = subprocess.run(
                ["ffprobe", "-v", "error", "-of", "json", "-show_entries",
                 "stream=codec_name,sample_rate,channels,sample_fmt:format_tags", p],
                check=True, capture_output=True, text=True).stdout
        self.assertEqual(len(y), len(x))  # no padding: it loops
        self.assertLess(np.abs(y - x).max(), 2 / 32768)
        info = json.loads(out)
        self.assertEqual(info["streams"], [{"codec_name": "flac", "sample_fmt": "s16", "sample_rate": "44100", "channels": 2}])
        self.assertEqual({k.upper(): v for k, v in info["format"]["tags"].items()}, {"TITLE": "Light rain", "ARTIST": "Sounds"})


class Licences(unittest.TestCase):
    def test_only_cc0_and_cc_by(self):
        ok = {"http://creativecommons.org/publicdomain/zero/1.0/": "CC0 1.0",
              "https://creativecommons.org/licenses/by/4.0/": "CC BY 4.0",
              "http://creativecommons.org/licenses/by/3.0/": "CC BY 3.0"}
        for url, name in ok.items():
            self.assertEqual(pack.licence(url), name)
        for url in ("https://creativecommons.org/licenses/by-nc/4.0/", "http://creativecommons.org/licenses/by-nc/3.0/",
                    "http://creativecommons.org/licenses/sampling+/1.0/", "https://example.com/licenses/by/4.0/", ""):
            self.assertIsNone(pack.licence(url), url)


if __name__ == "__main__":
    unittest.main()

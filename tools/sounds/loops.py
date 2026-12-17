#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-or-later
"""Seamless nature loops from field recordings (SFS-T03).

The processing for the nature pack, step by step (docs/quaver/DESIGN.md,
"Sounds: the nature pack"):

  1. decode to 44.1 kHz stereo float, and high-pass gently (rumble, handling);
  2. find the one-off events (a bark, a voice, a car, a door, a wind bump):
     short-term level jumping well above the level around it (transients),
     or a few seconds well above the whole recording's (loudness spikes);
  3. keep the steady stretches between them, and join them (crossfaded) to
     at least the loop's length, or as long as the source allows;
  4. close the loop with an equal-power crossfade at a quiet point whose
     sound matches the loop's start;
  5. bring it to the pack's loudness, and encode it.

Everything it decides is reported in numbers (agents can't listen): the
events found, the stretches kept, the loudness and peak, and the seam's
spectral difference next to the loop's own from second to second.

Needs numpy, scipy and ffmpeg. The functions work on arrays, so the tests
(test_loops.py) run on synthetic sound.
"""
import json
import math
import subprocess

import numpy as np
from scipy import ndimage, signal

RATE = 44100  # the player's format: 44.1 kHz 16-bit FLAC
FRAME = 0.050  # s: the short-term level's window
AROUND = 3.0  # s: the level around a frame, a median
TRANSIENT_DB = 10.0  # a frame this far above its surroundings is an event
SPIKE_WINDOW = 3.0  # s
SPIKE_DB = 6.0  # a window this far above the recording's median is an event
GUARD = 1.0  # s kept clear on each side of an event
MIN_PIECE = 20.0  # s: a shorter steady stretch isn't used
JOIN = 2.0  # s: the crossfade between stretches
SEAM = 4.0  # s: the loop's crossfade
SEARCH = 30.0  # s: how far back from the end the loop point is looked for
HIGHPASS_HZ = 40.0
CEILING_DB = -1.5  # the limiter's true-peak ceiling (the pack's is -1 dBTP)
LIMIT_S = 0.005  # its look-ahead and release, each way
MAX_LIMIT_DB = 3.0  # it turns peaks down at most this much: past that, the loop is left quieter


# ---- reading and writing ----

def decode(path, rate=RATE):
    """A file as float32 (n, 2) at rate, through ffmpeg."""
    out = subprocess.run(
        ["ffmpeg", "-v", "error", "-i", path, "-f", "f32le", "-ac", "2", "-ar", str(rate), "-"],
        check=True, capture_output=True).stdout
    return np.frombuffer(out, dtype="<f4").reshape(-1, 2).copy()


def encode(x, path, args, rate=RATE, tags=None):
    """Writes x with ffmpeg's output args (the player's format) and tags."""
    args = [*args, *(w for k, v in (tags or {}).items() for w in ("-metadata", f"{k}={v}"))]
    subprocess.run(
        ["ffmpeg", "-v", "error", "-y", "-f", "f32le", "-ac", "2", "-ar", str(rate), "-i", "-", *args, path],
        input=np.ascontiguousarray(x, dtype="<f4").tobytes(), check=True)


def loudness(x, rate=RATE):
    """Integrated loudness (LUFS) and true peak (dBTP), by ffmpeg's EBU R128 meter."""
    r = subprocess.run(
        ["ffmpeg", "-hide_banner", "-nostats", "-f", "f32le", "-ac", "2", "-ar", str(rate), "-i", "-",
         "-af", "ebur128=peak=true", "-f", "null", "-"],
        input=np.ascontiguousarray(x, dtype="<f4").tobytes(), check=True, capture_output=True)
    text = r.stderr.decode(errors="replace")
    summary = text[text.rfind("Summary:"):]
    lufs = peak = None
    for line in summary.splitlines():
        line = line.strip()
        if line.startswith("I:"):
            lufs = float(line.split()[1])
        elif line.startswith("Peak:"):
            peak = float(line.split()[1])
    return lufs, peak


# ---- the steps ----

def highpass(x, hz=HIGHPASS_HZ, rate=RATE):
    """A gentle (12 dB/octave), zero-phase high-pass."""
    sos = signal.butter(2, hz, "highpass", fs=rate, output="sos")
    return signal.sosfiltfilt(sos, x, axis=0).astype(np.float32)


def levels(x, frame=FRAME, rate=RATE):
    """Each frame's RMS level, in dB."""
    mono = x.mean(axis=1) if x.ndim == 2 else x
    n = int(frame * rate)
    k = len(mono) // n
    if k == 0:
        return np.zeros(0)
    rms = np.sqrt(np.mean(mono[:k * n].reshape(k, n) ** 2, axis=1))
    return 20 * np.log10(rms + 1e-9)


def events(x, rate=RATE, transient_db=TRANSIENT_DB, spike_db=SPIKE_DB):
    """The one-off events: (start s, end s, kind, dB above) each.

    A transient is a frame transient_db above the median level of the
    AROUND seconds around it; a spike is SPIKE_WINDOW seconds spike_db above
    the recording's median level. A sound made of events (a fire's crackles,
    waves, birdsong) needs higher limits than rain: pack.json sets them.
    """
    out = []
    db = levels(x, rate=rate)
    if len(db) == 0:
        return out
    w = int(AROUND / FRAME) | 1
    around = signal.medfilt(db, w) if len(db) >= w else np.full_like(db, np.median(db))
    over = db - around
    for s, e in runs(over > transient_db):
        out.append((s * FRAME, e * FRAME, "transient", float(over[s:e].max())))
    sw = int(SPIKE_WINDOW / FRAME)
    if len(db) >= sw:
        # sustained: a transient alone doesn't lift a window
        power = 10 ** (np.minimum(db, around + transient_db / 2) / 10)
        win = 10 * np.log10(np.convolve(power, np.ones(sw) / sw, "valid") + 1e-12)
        over = win - np.median(db)
        for s, e in runs(over > spike_db):
            out.append((s * FRAME, (e + sw) * FRAME, "spike", float(over[s:e].max())))
    out.sort()
    return out


def repeats(x, rate=RATE):
    """How much the recording repeats itself: the best match of its treble's
    ups and downs with themselves 10 s or more later, 0 to 1, and how much
    later (s). A field recording stays under about 0.15; a short clip
    pasted end to end is near 1."""
    mono = x.mean(axis=1) if x.ndim == 2 else x
    sos = signal.butter(4, 3000, "highpass", fs=rate, output="sos")
    n = rate // 100
    mono = signal.sosfilt(sos, mono)[:len(mono) // n * n]
    e = np.log(np.sqrt(np.mean(mono.reshape(-1, n) ** 2, axis=1)) + 1e-7)
    e = np.clip(e - signal.medfilt(e, 301), -2, 2)
    e -= e.mean()
    k = len(e)
    if k < 4000:
        return 0.0, 0.0
    ac = np.fft.irfft(np.abs(np.fft.rfft(e, 2 * k)) ** 2)[:k]
    ac = ac / (ac[0] + 1e-12) * k / (k - np.arange(k))
    at = 1000 + int(np.argmax(ac[1000:int(k * 0.8)]))
    return float(ac[at]), at / 100


def level_drift(x, rate=RATE):
    """x with its slow drift (the straight line through its level, in dB,
    over its whole length) taken out: rain that eases off over ten minutes
    would otherwise jump back at the loop point. Returns it and the drift (dB)."""
    db = levels(x, 1.0, rate)
    slope, _ = np.polyfit(np.arange(len(db)), db, 1)
    t = np.arange(len(x)) / rate
    t -= t[-1] / 2
    return (x * 10 ** (-slope * t / 20)[:, None]).astype(np.float32), float(slope * len(x) / rate)


def runs(mask):
    """The [start, end) runs of True in mask."""
    m = np.concatenate([[False], np.asarray(mask, bool), [False]])
    d = np.diff(m.astype(np.int8))
    return list(zip(np.flatnonzero(d == 1), np.flatnonzero(d == -1)))


def steady(x, evs, rate=RATE, min_piece=MIN_PIECE, guard=GUARD):
    """The stretches between events, longest first: (start s, end s)."""
    length = len(x) / rate
    bad = sorted((max(0.0, s - guard), min(length, e + guard)) for s, e, _, _ in evs)
    out, t = [], 0.0
    for s, e in bad:
        if s - t >= min_piece:
            out.append((t, s))
        t = max(t, e)
    if length - t >= min_piece:
        out.append((t, length))
    return sorted(out, key=lambda p: p[0] - p[1])


def equal_power(n):
    """The fade-in and fade-out of an equal-power crossfade of n samples."""
    t = (np.arange(n) + 0.5) / n
    return np.sin(t * math.pi / 2)[:, None], np.cos(t * math.pi / 2)[:, None]


def join(pieces, rate=RATE, fade=JOIN):
    """Pieces one after another, each crossfaded into the next."""
    n = int(fade * rate)
    out = pieces[0]
    for p in pieces[1:]:
        if len(out) < n or len(p) < n:
            out = np.concatenate([out, p])
            continue
        fin, fout = equal_power(n)
        out = np.concatenate([out[:-n], out[-n:] * fout + p[:n] * fin, p[n:]])
    return out.astype(np.float32)


def material(x, evs, target, rate=RATE):
    """At least target s + the seam of steady sound (or all there is), from
    the longest stretches, in the recording's order. Returns it and the
    stretches used."""
    want = target + 2 * SEAM + SEARCH
    chosen = []
    for s, e in steady(x, evs, rate):
        chosen.append((s, e))
        if sum(b - a for a, b in chosen) - JOIN * (len(chosen) - 1) >= want:
            break
    chosen.sort()
    if not chosen:
        raise ValueError(f"no steady stretch of {MIN_PIECE:.0f} s between {len(evs)} events")
    # past what's needed, the last stretch is cut short
    pieces = [x[int(s * rate):int(e * rate)] for s, e in chosen]
    y = join(pieces, rate)
    keep = int(want * rate)
    if len(y) > keep:
        y = y[:keep]
    return y, chosen


def spectrum(x, rate=RATE):
    """A window's power spectrum in dB, in 1/3-octave bands from 50 Hz."""
    mono = x.mean(axis=1) if x.ndim == 2 else x
    f, p = signal.welch(mono, fs=rate, nperseg=min(4096, len(mono)))
    edges = 50 * 2 ** (np.arange(0, 28) / 3)
    edges = edges[edges < rate / 2]
    bands = [p[(f >= lo) & (f < hi)].mean() for lo, hi in zip(edges[:-1], edges[1:]) if ((f >= lo) & (f < hi)).any()]
    return 10 * np.log10(np.asarray(bands) + 1e-20)


def distance(a, b, rate=RATE):
    """The RMS difference (dB) between two windows' spectra."""
    return float(np.sqrt(np.mean((spectrum(a, rate) - spectrum(b, rate)) ** 2)))


def close_loop(y, rate=RATE, seam=SEAM, search=SEARCH):
    """A seamless loop from y: it starts seam s in, and its last seam s are
    an equal-power crossfade from y's sound there into y's first seam s, so
    that the end flows into the start. The end is chosen in the last search
    s (every 0.5 s) for a quiet point whose sound matches the start's.
    Returns the loop and where it ended in y (s)."""
    n = int(seam * rate)
    head = y[:n]
    hlevel = float(np.sqrt(np.mean(head ** 2)) + 1e-12)
    last = len(y) - n  # the end can be up to here: y[end:end+n] fades out
    search = min(search, 0.1 * len(y) / rate)  # a short source keeps most of itself
    first = max(2 * n, last - int(search * rate))
    best, best_score = last, None
    for end in range(last, first - 1, -int(0.5 * rate)):
        tail = y[end:end + n]
        level = float(np.sqrt(np.mean(tail ** 2)) + 1e-12)
        score = distance(tail, head, rate) + 0.5 * abs(20 * math.log10(level / hlevel)) + 0.1 * 20 * math.log10(level / hlevel)
        if best_score is None or score < best_score:
            best, best_score = end, score
    fin, fout = equal_power(n)
    loop = np.concatenate([y[n:best], y[best:best + n] * fout + head * fin])
    return loop.astype(np.float32), best / rate


def seam_report(loop, rate=RATE, window=1.0):
    """The seam's spectral difference (the second before the loop point
    against the second after) next to the loop's own between neighbouring
    seconds (median and 95th percentile): a seam within them sounds like
    any other moment."""
    n = int(window * rate)
    seam = distance(loop[-n:], loop[:n], rate)
    step = max(n, len(loop) // 200)
    inside = [distance(loop[i - n:i], loop[i:i + n], rate) for i in range(n, len(loop) - n, step)]
    level = lambda w: 20 * math.log10(float(np.sqrt(np.mean(w ** 2))) + 1e-12)
    return {
        "seam_db": round(seam, 2),
        "inside_median_db": round(float(np.median(inside)), 2) if inside else None,
        "inside_p95_db": round(float(np.percentile(inside, 95)), 2) if inside else None,
        "seam_level_step_db": round(level(loop[:n]) - level(loop[-n:]), 2),
    }


def gain_to(x, lufs, target):
    return (x * 10 ** ((target - lufs) / 20)).astype(np.float32)


def limit(loop, ceiling_db=CEILING_DB, rate=RATE, width=LIMIT_S):
    """A look-ahead peak limiter that treats the loop as a circle (so the
    seam stays seamless). The peaks it sees are 4x oversampled (true peak).
    The gain at a peak is never above what brings it to the ceiling: it's
    the minimum gain over a window, smoothed by an average over a window no
    wider. Returns the loop and how many samples it turned down."""
    c = 10 ** (ceiling_db / 20)
    up = signal.resample_poly(np.concatenate([loop[-64:], loop, loop[:64]]), 4, 1, axis=0)[256:-256]
    peak = np.abs(up).max(axis=1).reshape(-1, 4).max(axis=1)
    peak = np.maximum(peak, np.abs(loop).max(axis=1))
    g = np.minimum(1.0, c / np.maximum(peak, 1e-12))
    if g.min() >= 1.0:
        return loop, 0
    w = 2 * int(width * rate) + 1
    g = ndimage.minimum_filter1d(g, w, mode="wrap")
    g = ndimage.uniform_filter1d(g, w, mode="wrap")
    return (loop * g[:, None]).astype(np.float32), int((g < 0.999).sum())


def process(x, target_s, target_lufs, rate=RATE, transient_db=TRANSIENT_DB, spike_db=SPIKE_DB,
            highpass_hz=HIGHPASS_HZ, skip=(), even=False,
            max_limit_db=MAX_LIMIT_DB):
    """Steps 1 to 5 on decoded sound (without the encoding): the loop and
    the report. skip: (start s, end s) stretches of x to leave out, found by
    looking at the recording (a plane, a car: too gradual to be an event). even: take out the level's slow drift."""
    x = highpass(x, highpass_hz, rate=rate)
    again, after = repeats(x, rate)
    drift = None
    if even:
        x, drift = level_drift(x, rate)
    evs = events(x, rate, transient_db, spike_db)
    evs = sorted(evs + [(s, e, "skip", 0.0) for s, e in skip])
    y, used = material(x, evs, target_s, rate)
    loop, end = close_loop(y, rate)
    lufs, _ = loudness(loop, rate)
    loop = gain_to(loop, lufs, target_lufs)
    over = 20 * math.log10(float(np.abs(loop).max()) + 1e-12) - CEILING_DB - max_limit_db
    if over > 0:  # crackles too loud to limit: quieter, not squashed
        loop = (loop * 10 ** (-over / 20)).astype(np.float32)
    loop, limited = limit(loop, rate=rate)
    lufs, peak = loudness(loop, rate)
    left = events(loop, rate, transient_db, spike_db)
    report = {
        "source_s": round(len(x) / rate, 1),
        "repeats": round(again, 2),
        "repeats_after_s": after,
        "drift_removed_db": None if drift is None else round(drift, 1),
        "events": [{"at": round(s, 1), "to": round(e, 1), "kind": k, "db": round(d, 1)} for s, e, k, d in evs],
        "limits": {"transient_db": transient_db, "spike_db": spike_db, "highpass_hz": highpass_hz,
                   "max_limit_db": max_limit_db},
        "transients": sum(1 for e in evs if e[2] == "transient"),
        "spikes": sum(1 for e in evs if e[2] == "spike"),
        "used": [[round(s, 1), round(e, 1)] for s, e in used],
        "loop_s": round(len(loop) / rate, 1),
        "loop_end_in_material_s": round(end, 1),
        "lufs": lufs,
        "true_peak_dbtp": peak,
        "limited_ms": round(1000 * limited / rate),
        "events_left_in_loop": len(left),
        **seam_report(loop, rate),
    }
    return loop, report


if __name__ == "__main__":
    import argparse
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("inputs", nargs="+", help="source files, joined in this order")
    ap.add_argument("-o", "--out", required=True)
    ap.add_argument("--minutes", type=float, default=10)
    ap.add_argument("--lufs", type=float, default=-20)
    ap.add_argument("--codec", default="-c:a flac -sample_fmt s16", help="ffmpeg output args")
    a = ap.parse_args()
    x = join([decode(p) for p in a.inputs])
    loop, report = process(x, a.minutes * 60, a.lufs)
    encode(loop, a.out, a.codec.split())
    print(json.dumps(report, indent=1))

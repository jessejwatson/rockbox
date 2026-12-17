#!/usr/bin/env python3
# Quaver (SFS-T01): check that a sound loops without a gap or click.
#
# Make a looping test tone, a whole number of cycles long, e.g.
#   ffmpeg -f lavfi -i sine=frequency=441:sample_rate=44100:duration=10 -ac 2 tone.flac
# put it in /Sounds on the simulator's card, and run the simulator with SDL's
# disk audio driver, which writes what it plays (s16 stereo) to a file:
#   SDL_AUDIODRIVER=disk SDL_DISKAUDIOFILE=/tmp/cap.raw ./rockboxui
# Play the sound for a few loops, then:
#   tools/quaver-loopcheck.py /tmp/cap.raw [rate] [freq]
# (rate 44100, or 48000 for Opus; freq 441). It reports every point where the
# waveform isn't the continuing sine, as the residual of the sine recurrence
# x[n] - 2cos(w)x[n-1] + x[n-2] over 1% of the amplitude, and any silence.
# The stop at the end shows as one or two points. Needs numpy.
# SPDX-License-Identifier: GPL-2.0-or-later
import sys, numpy as np
f = sys.argv[1]; rate = int(sys.argv[2]) if len(sys.argv) > 2 else 44100
freq = float(sys.argv[3]) if len(sys.argv) > 3 else 441
x = np.fromfile(f, dtype='<i2').reshape(-1, 2)[:, 0].astype(float)
active = np.flatnonzero(np.abs(x) > 50)
if not len(active): sys.exit("no signal")
a, b = active[0], active[-1]
# skip the first and last 0.2 s (start and stop of playback)
a += rate // 5; b -= rate // 5
seg = x[a:b]
w = 2 * np.pi * freq / rate
r = seg[2:] - 2 * np.cos(w) * seg[1:-1] + seg[:-2]
amp = np.percentile(np.abs(seg), 99.5)
thr = max(20, amp * 0.01)
bad = np.flatnonzero(np.abs(r) > thr)
# group spikes closer than 10 ms
events = []
for i in bad:
    if not events or i - events[-1][1] > rate // 100:
        events.append([i, i, abs(r[i])])
    else:
        events[-1][1] = i; events[-1][2] = max(events[-1][2], abs(r[i]))
# silent runs (a gap) inside the span
z = np.abs(seg) < 2
runs = []
i = 0
zi = np.flatnonzero(np.diff(np.concatenate([[0], z.astype(int), [0]])))
for s, e in zip(zi[::2], zi[1::2]):
    if e - s > 3: runs.append((s, e - s))
print(f"{f}: {len(seg)/rate:.1f} s checked, amplitude {amp:.0f}, residual threshold {thr:.0f}")
print(f"  quiet residual: median {np.median(np.abs(r)):.2f}, 99.9% {np.percentile(np.abs(r), 99.9):.2f}")
print(f"  discontinuities: {len(events)}" + "".join(f"\n    at {(e[0]+a)/rate:.3f} s, peak residual {e[2]:.0f}" for e in events[:10]))
print(f"  silent runs over 3 samples: {len(runs)}" + "".join(f"\n    at {(s+a)/rate:.3f} s, {n} samples" for s, n in runs[:10]))

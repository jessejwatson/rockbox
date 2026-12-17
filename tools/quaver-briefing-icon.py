#!/usr/bin/env python3
"""Quaver: draw the Daily Briefing's icon, a sun, in the generated icon
strips (DB-T16). The Tango strips they come from have no sun, so it takes
the place of Icon_Remote_Display_menu (apps/gui/icon.h), which only players
with a remote's screen use. It's drawn on a 24-unit grid with its edges
anti-aliased, in each strip's own colour:

  icons/quaver_line_<mode>.16x16.bmp    run by tools/quaver-icons.sh
  wps/quaver-line-<mode>/titles.bmp     run by tools/quaver-theme-bitmaps.sh

Orbit's icons are made from Line's (tools/quaver-orbit-rings.sh). Only that
frame changes, and a second run changes nothing.

Usage: tools/quaver-briefing-icon.py [strip.bmp ...]   (all of Line's without)
Python 3 standard library only.
SPDX-License-Identifier: GPL-2.0-or-later
"""
import math
import os
import struct
import sys

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..')
FRAME = 27          # Icon_Remote_Display_menu
FINE = 8            # samples a pixel, each way

# on the 24-unit grid
DISC = 4.9          # the sun's radius
RAYS = 8
RAY_FROM, RAY_TO = 7.9, 10.4
RAY_W = 2.3         # with round ends


def sun(x, y):
    """True inside the icon."""
    x, y = x - 12, y - 12
    if math.hypot(x, y) <= DISC:
        return True
    step = 2 * math.pi / RAYS
    a = round(math.atan2(y, x) / step) * step
    along = x * math.cos(a) + y * math.sin(a)
    across = -x * math.sin(a) + y * math.cos(a)
    end = min(max(along, RAY_FROM), RAY_TO)
    return math.hypot(along - end, across) <= RAY_W / 2


def draw(size, shape=sun):
    """The alpha of each pixel, 0 to 255, top row first."""
    u = 24.0 / size
    at = [(i + 0.5) / FINE for i in range(FINE)]
    return [[round(255 * sum(shape((i + a) * u, (j + b) * u) for a in at for b in at)
                   / FINE ** 2) for i in range(size)] for j in range(size)]


def patch(path, shape=sun):
    with open(path, 'rb') as f:
        b = bytearray(f.read())
    start, = struct.unpack_from('<I', b, 10)
    w, h, _, bits = struct.unpack_from('<iiHH', b, 18)
    rows = abs(h)
    if b[:2] != b'BM' or bits != 32 or rows < (FRAME + 1) * w:
        sys.exit('%s: not a 32-bit icon strip' % path)

    def offset(x, y):
        return start + 4 * ((rows - 1 - y if h > 0 else y) * w + x)

    # the strip is one colour: that of its most opaque pixel
    best = max((offset(x, y) for y in range(FRAME * w) for x in range(w)),
               key=lambda o: b[o + 3])
    colour = bytes(b[best:best + 3])
    for y, row in enumerate(draw(w, shape)):
        for x, a in enumerate(row):
            o = offset(x, FRAME * w + y)
            b[o:o + 4] = colour + bytes([a])
    with open(path, 'wb') as f:
        f.write(b)


if __name__ == '__main__':
    strips = sys.argv[1:] or [
        os.path.join(ROOT, p % mode) for mode in ('light', 'dark')
        for p in ('icons/quaver_line_%s.16x16.bmp', 'wps/quaver-line-%s/titles.bmp')]
    for p in strips:
        patch(p)
        print(os.path.relpath(p, ROOT))

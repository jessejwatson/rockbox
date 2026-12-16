#!/usr/bin/env python3
# Quaver: the no-art placeholder for rounded album art.
#
# Album art itself is rounded by the firmware since B1-T66 (%Cd%Qu(radius):
# the page colour blended over the art's corners, anti-aliased against the
# real pixels; docs/quaver/DESIGN.md, "Rounded album art"). This script used
# to write corner images (artc-*.bmp, artmask.bmp) for that; they could only
# step between the art and the page colour, so their curve looked cut off.
# What's left is artnone.bmp: an accent-tinted rounded tile with a note in
# the accent colour, on a known page colour, so it is anti-aliased here.
# Orbit's comes through tools/quaver-orbit-rings.py, which loads this file
# as a module; Line's no-art tile is noart.bmp (tools/quaver-theme-bitmaps.sh).
# Pure Python, no dependencies, so a re-run is byte-identical.
#
# Usage: tools/quaver-art-corners.py --out DIR --size N --radius N \
#            --bg RRGGBB --accent RRGGBB        writes DIR/artnone.bmp
# SPDX-License-Identifier: GPL-2.0-or-later
import argparse
import os
import struct

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
SS = 8  # supersampling per axis

def rgb(h):
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4))


def m565(c):
    """The 8-bit value whose RGB565 conversion by the bitmap loader,
    (31*v + v/8 + 127) / 256, gives the same 565 value as a %Vb() colour
    tag, which truncates (v / 8). Same as m565 in quaver-theme-bitmaps.sh."""
    out = []
    for i, v in enumerate(c):
        m, d = (63, 4) if i == 1 else (31, 8)
        want = v // d
        best, bd = v, 256
        for x in range(256):
            if (m * x + x // d + 127) // 256 == want and abs(x - v) < bd:
                best, bd = x, abs(x - v)
        out.append(best)
    return tuple(out)


def mix(a, b, t):
    return tuple(int(round(x + (y - x) * t)) for x, y in zip(a, b))


def write_bmp(path, w, h, pixel):
    """24-bit BMP, bottom-up; pixel(x, y) -> (r, g, b)."""
    row = (w * 3 + 3) & ~3
    data = bytearray()
    for y in range(h - 1, -1, -1):
        line = bytearray()
        for x in range(w):
            r, g, b = pixel(x, y)
            line += bytes((b, g, r))
        data += line + bytes(row - len(line))
    head = struct.pack("<2sIHHI", b"BM", 54 + len(data), 0, 0, 54)
    info = struct.pack("<IiiHHIIiiII", 40, w, h, 1, 24, 0, len(data), 2835, 2835, 0, 0)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as f:
        f.write(head + info + data)


def coverage(inside, x, y):
    n = 0
    for i in range(SS):
        for j in range(SS):
            if inside(x + (i + 0.5) / SS, y + (j + 0.5) / SS):
                n += 1
    return n / (SS * SS)


def in_round_rect(w, h, r):
    def f(px, py):
        cx = min(max(px, r), w - r)
        cy = min(max(py, r), h - r)
        return (px - cx) ** 2 + (py - cy) ** 2 <= r * r
    return f


def note(px, py, s):
    """A quaver (eighth note) in a s x s box: head, stem, flag."""
    hx, hy, hr = 0.40 * s, 0.70 * s, 0.12 * s
    if ((px - hx) / (hr * 1.25)) ** 2 + ((py - hy) / hr) ** 2 <= 1:
        return True
    sx = hx + hr * 1.25 - 0.045 * s
    if sx <= px <= sx + 0.06 * s and 0.26 * s <= py <= hy:
        return True
    fx, fy = sx + 0.03 * s, 0.26 * s  # flag: a band curving down to the right
    t = (px - fx) / (0.20 * s)
    if 0 <= t <= 1:
        top = fy + 0.16 * s * t * t
        return top <= py <= top + 0.08 * s
    return False


def placeholder(d, size, r, page, accent):
    """Rounded tile tinted with the accent, a note in the accent."""
    page_c = m565(page)
    tint = m565(mix(page, accent, 0.16))
    tile = in_round_rect(size, size, r)
    icon = 0.5 * size  # note box, centred

    def px(x, y):
        c_tile = coverage(tile, x, y)
        base = mix(page_c, tint, c_tile)
        ix, iy = x - (size - icon) / 2, y - (size - icon) / 2
        c_note = coverage(lambda a, b: note(a, b, icon), ix, iy) if -1 <= ix <= icon and -1 <= iy <= icon else 0
        return mix(base, accent, c_note)
    write_bmp(os.path.join(d, "artnone.bmp"), size, size, px)


def main():
    ap = argparse.ArgumentParser(description="The rounded no-art placeholder for a Rockbox skin")
    ap.add_argument("--out", required=True, help="output directory")
    ap.add_argument("--size", type=int, required=True, help="art box size in px (square)")
    ap.add_argument("--radius", type=int, required=True, help="corner radius in px")
    ap.add_argument("--bg", required=True, help="page colour around the tile, RRGGBB")
    ap.add_argument("--accent", required=True, help="tint and note colour, RRGGBB")
    a = ap.parse_args()
    if not 0 < a.radius <= a.size // 2:
        ap.error("--radius must be 1 to size/2")
    placeholder(a.out, a.size, a.radius, rgb(a.bg.lstrip("#")), rgb(a.accent.lstrip("#")))


if __name__ == "__main__":
    main()

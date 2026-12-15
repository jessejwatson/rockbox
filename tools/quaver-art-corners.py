#!/usr/bin/env python3
# Quaver: rounded corners for album art, and the Tiles no-art placeholder.
#
# Rockbox draws album art (%Cd) as a rectangle, first in its viewport, then
# the viewport's images (%xd) over it. A skin image with an alpha channel
# blends with the viewport's colour, not with the art under it, so it can't
# round the art. An image without alpha is drawn with magenta (FF00FF) as
# "transparent": those pixels are skipped and the art shows. So each corner
# is a small 24-bit BMP: the page colour outside the rounded corner, magenta
# inside. Edge pixels can't blend with the (unknown) art: a pixel less than
# half inside the curve is the page colour mixed towards the art box's
# surface colour by its coverage, one more than half inside is magenta.
# The art viewport's %Vb is that surface colour, so letterbox bands around
# non-square art are a neutral card with the same rounded corners.
# See docs/quaver/DESIGN.md, "Rounded album art".
#
# Writes, for each theme and mode, into wps/quaver-<theme>-<mode>/:
#   artc-tl.bmp, artc-tr.bmp, artc-bl.bmp, artc-br.bmp   r x r corners
#   artnone.bmp (Tiles)  the no-art placeholder: an accent-tinted rounded
#                        tile with a note in the accent colour
# and, for each accent variant (tools/quaver-accents.py), the Tiles
# placeholder in wps/quaver-tiles-<mode>-<accent>/ (the corners don't
# depend on the accent: variants load the base theme's).
# Pure Python, no dependencies, so a re-run is byte-identical.
#
# Usage: tools/quaver-art-corners.py         all the themes in THEMES below
#        tools/quaver-art-corners.py --out DIR --size N --radius N \
#            --bg RRGGBB --surface RRGGBB [--accent RRGGBB]
#                                            one art box, e.g. for Orbit;
#                                            --accent adds artnone.bmp
# SPDX-License-Identifier: GPL-2.0-or-later
import argparse
import os
import struct

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..")
SS = 8  # supersampling per axis
MAGENTA = (255, 0, 255)

# theme: art box size, corner radius, and per mode the page colour (the
# skin's %Vb), the art box surface (the art viewport's %Vb), the accent
THEMES = {
    # Line: 78 px art on Now Playing (B1-T28, the Tiles player's size),
    # radius 7 like its noart.bmp (quaver-theme-bitmaps.sh)
    "line": {"size": 78, "radius": 7, "placeholder": False,
             "light": ("F4F4F1", "DADAD4", "FF6A2B"),
             "dark": ("0F0F10", "2C2C2F", "FF6A2B")},
    # Tiles: a 78 px art tile, radius 10 (the tiles' 12 % rounding)
    "tiles": {"size": 78, "radius": 10, "placeholder": True,
              "light": ("F6F5F2", "E7E5E0", "3D5AFE"),
              "dark": ("101010", "232323", "3D5AFE")},
}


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


def corners(d, size, r, page, surface):
    """The four corners of a size x size box with radius r."""
    inside = in_round_rect(size, size, r)
    page, surface = m565(page), m565(surface)
    for name, ox, oy in (("tl", 0, 0), ("tr", size - r, 0), ("bl", 0, size - r), ("br", size - r, size - r)):
        def px(x, y, ox=ox, oy=oy):
            c = coverage(inside, ox + x, oy + y)
            return MAGENTA if c >= 0.5 else mix(page, surface, c)
        write_bmp(os.path.join(d, "artc-%s.bmp" % name), r, r, px)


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
    ap = argparse.ArgumentParser(description="Rounded album art corners for a Rockbox skin")
    ap.add_argument("--out", help="output directory (one art box; else all THEMES)")
    ap.add_argument("--size", type=int, help="art box size in px (square)")
    ap.add_argument("--radius", type=int, help="corner radius in px")
    ap.add_argument("--bg", help="page colour around the art: the skin's %%Vb, RRGGBB")
    ap.add_argument("--surface", help="art viewport's %%Vb (letterbox bands), RRGGBB; default --bg")
    ap.add_argument("--accent", help="also write artnone.bmp tinted with this, RRGGBB")
    a = ap.parse_args()
    if a.out:
        if not (a.size and a.radius and a.bg) or not 0 < a.radius <= a.size // 2:
            ap.error("--out needs --size, --radius (1 to size/2) and --bg")
        page = rgb(a.bg.lstrip("#"))
        corners(a.out, a.size, a.radius, page, rgb((a.surface or a.bg).lstrip("#")))
        if a.accent:
            placeholder(a.out, a.size, a.radius, page, rgb(a.accent.lstrip("#")))
        return
    for theme, t in THEMES.items():
        for mode in ("light", "dark"):
            page, surface, accent = (rgb(h) for h in t[mode])
            d = os.path.join(ROOT, "wps", "quaver-%s-%s" % (theme, mode))
            corners(d, t["size"], t["radius"], page, surface)
            if t["placeholder"]:
                placeholder(d, t["size"], t["radius"], page, accent)
            print("wps/quaver-%s-%s: artc-{tl,tr,bl,br}.bmp%s" % (theme, mode, ", artnone.bmp" if t["placeholder"] else ""))
    acc = accents()
    for style, mode, name in acc.variants():
        t = THEMES.get(style)
        if not t or not t["placeholder"]:
            continue
        d = os.path.join(ROOT, "wps", "quaver-%s-%s-%s" % (style, mode, name))
        placeholder(d, t["size"], t["radius"], rgb(t[mode][0]), rgb(acc.accent(style, mode, name)[0]))
    print("wps/quaver-tiles-<mode>-<accent>: artnone.bmp")


def accents():
    """tools/quaver-accents.py, loaded as a module."""
    import importlib.util
    spec = importlib.util.spec_from_file_location(
        "quaver_accents", os.path.join(ROOT, "tools", "quaver-accents.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


if __name__ == "__main__":
    main()

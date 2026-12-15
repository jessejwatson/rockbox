#!/usr/bin/env python3
# Quaver boot screen logo (B1-T25): the quaver mark and the "Quaver"
# wordmark, written to apps/bitmaps/native/quaverlogo.<w>x<h>x16.bmp.
#
# The bitmap is a mask, not a picture: apps/quaver_boot.c draws it in the
# theme's colours, so one bitmap serves every theme, mode and accent.
#   red   = coverage of the mark     (drawn in the accent)
#   green = coverage of the wordmark (drawn in the theme's text colour)
#   blue  = 0
# bmp2rb converts it to RGB565 (5 and 6 bits a channel), and quaver_boot.c
# turns each channel into the 4-bit alpha lcd_alpha_bitmap_part() takes.
# bmp2rb puts it in INITDATA (like rockboxlogo), so it's freed after boot.
#
# The wordmark is Inter Display SemiBold (fonts/Inter-OFL.txt), rasterised
# from the outlines with kerning; the mark is drawn here. Needs python3 with
# fontTools and the Inter OTF files, as tools/quaver-fonts.sh does
# (Debian/Ubuntu: fonts-inter python3-fonttools).
#
# Usage: tools/quaver-boot-logo.py [inter-font-dir]          write the bitmap
#        tools/quaver-boot-logo.py check [inter-font-dir]    exit 1 if out of date
#        tools/quaver-boot-logo.py preview OUT.ppm [dir]     the mask on Line Dark
# A re-run is byte-identical.
# SPDX-License-Identifier: GPL-2.0-or-later
import glob
import math
import os
import struct
import sys

from fontTools.pens.basePen import BasePen
from fontTools.ttLib import TTFont

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
NATIVE = os.path.join(ROOT, 'apps', 'bitmaps', 'native')
FONT = 'InterDisplay-SemiBold.otf'
TEXT = 'Quaver'

SS = 4            # supersampling per axis: 16 levels, the alpha's 4 bits
EM = 50           # wordmark size in px (cap height about 36)
TRACK = -0.6      # px between letters, on top of the kerning
PAD = 1           # clear border, px
GAP = 11          # mark to wordmark, px


# --- outlines --------------------------------------------------------------

class FlatPen(BasePen):
    """Glyph outline -> closed polygons (curves flattened), font units."""

    def __init__(self, glyphset):
        super().__init__(glyphset)
        self.polys = []
        self.cur = None

    def _moveTo(self, p):
        self.cur = [p]
        self.polys.append(self.cur)

    def _lineTo(self, p):
        self.cur.append(p)

    def _curveToOne(self, p1, p2, p3):
        p0 = self.cur[-1]
        for i in range(1, 17):
            t = i / 16
            u = 1 - t
            self.cur.append((u * u * u * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t * t * t * p3[0],
                             u * u * u * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t * t * t * p3[1]))

    def _qCurveToOne(self, p1, p2):
        p0 = self.cur[-1]
        for i in range(1, 13):
            t = i / 12
            u = 1 - t
            self.cur.append((u * u * p0[0] + 2 * u * t * p1[0] + t * t * p2[0],
                             u * u * p0[1] + 2 * u * t * p1[1] + t * t * p2[1]))

    def _closePath(self):
        self.cur = None

    _endPath = _closePath


def kerning(font):
    """{(left glyph, right glyph): x advance change} from GPOS 'kern'."""
    pairs = {}
    gpos = font['GPOS'].table
    idx = set()
    for fr in gpos.FeatureList.FeatureRecord:
        if fr.FeatureTag == 'kern':
            idx.update(fr.Feature.LookupListIndex)
    for i in sorted(idx):
        lookup = gpos.LookupList.Lookup[i]
        for st in lookup.SubTable:
            if lookup.LookupType == 9:          # extension: the real subtable
                if st.ExtensionLookupType != 2:
                    continue
                st = st.ExtSubTable
            elif lookup.LookupType != 2:        # pair adjustment only
                continue
            cov = st.Coverage.glyphs
            if st.Format == 1:
                for g1, ps in zip(cov, st.PairSet):
                    for pv in ps.PairValueRecord:
                        v = getattr(pv.Value1, 'XAdvance', 0) or 0
                        pairs.setdefault((g1, pv.SecondGlyph), v)
            elif st.Format == 2:
                c1 = st.ClassDef1.classDefs if st.ClassDef1 else {}
                c2 = st.ClassDef2.classDefs if st.ClassDef2 else {}
                for g1 in cov:
                    rec = st.Class1Record[c1.get(g1, 0)]
                    for g2 in font.getGlyphOrder():
                        v = getattr(rec.Class2Record[c2.get(g2, 0)].Value1, 'XAdvance', 0) or 0
                        if v:
                            pairs.setdefault((g1, g2), v)
    return pairs


def wordmark(path):
    """The wordmark's polygons in px (y down, baseline at 0), its width,
    cap height and the sizes used."""
    font = TTFont(path)
    gs = font.getGlyphSet()
    cmap = font.getBestCmap()
    upm = font['head'].unitsPerEm
    cap = font['OS/2'].sCapHeight
    scale = EM / upm
    kern = kerning(font)
    names = [cmap[ord(c)] for c in TEXT]
    polys, x = [], 0.0
    for i, n in enumerate(names):
        pen = FlatPen(gs)
        gs[n].draw(pen)
        for p in pen.polys:
            polys.append([(x + px * scale, -py * scale) for px, py in p])
        x += gs[n].width * scale
        if i + 1 < len(names):
            x += kern.get((n, names[i + 1]), 0) * scale + TRACK
    # the ink's extent, not the advance (no side bearings either side)
    xs = [px for p in polys for px, _ in p]
    x0 = min(xs)
    polys = [[(px - x0, py) for px, py in p] for p in polys]
    return polys, max(xs) - x0, cap * scale


# --- the mark ----------------------------------------------------------------

def ellipse(cx, cy, rx, ry, rot, n=48):
    c, s = math.cos(rot), math.sin(rot)
    pts = []
    for i in range(n):
        a = 2 * math.pi * i / n
        x, y = rx * math.cos(a), ry * math.sin(a)
        pts.append((cx + x * c - y * s, cy + x * s + y * c))
    return pts


def bezier(p0, p1, p2, p3, n=24):
    out = []
    for i in range(n + 1):
        t = i / n
        u = 1 - t
        out.append((u * u * u * p0[0] + 3 * u * u * t * p1[0] + 3 * u * t * t * p2[0] + t * t * t * p3[0],
                    u * u * u * p0[1] + 3 * u * u * t * p1[1] + 3 * u * t * t * p2[1] + t * t * t * p3[1]))
    return out


def mark(cap):
    """A quaver (eighth note): a tilted oval head sitting on the baseline, a
    stem up from its right side to above the cap height, and a flag that
    sweeps out and down. Polygons in px (y down, baseline at 0)."""
    h = cap * 1.22                    # top of the stem above the baseline
    rx, ry = cap * 0.255, cap * 0.185  # the head
    rot = math.radians(-22)
    cx, cy = rx + 0.6, -ry * 0.98
    head = ellipse(cx, cy, rx, ry, rot)
    sw = max(3.6, cap * 0.105)       # stem width
    # the stem's right edge meets the head's rightmost point
    xr = max(p[0] for p in head) - 0.2
    xl = xr - sw
    ys = -h
    stem = [(xl, cy), (xr, cy), (xr, ys), (xl, ys)]
    # flag: outer edge from the stem top, out right and down, then the
    # inner edge back up to the stem a little lower
    fw, fh = cap * 0.52, cap * 0.78
    outer = bezier((xl, ys), (xr + fw * 0.15, ys + fh * 0.30),
                   (xr + fw * 1.05, ys + fh * 0.42), (xr + fw * 0.62, ys + fh))
    inner = bezier((xr + fw * 0.62, ys + fh), (xr + fw * 0.80, ys + fh * 0.62),
                   (xr + fw * 0.18, ys + fh * 0.52), (xr - 0.3, ys + fh * 0.40))
    flag = outer + inner[1:]
    return [head, stem, flag]


# --- rasteriser ----------------------------------------------------------------

def raster(polys, w, h, ox, oy):
    """Nonzero-winding fill of the polygons (px, offset ox, oy) at SS x SS
    samples a pixel: rows of 0/1 bytes, w*SS wide, h*SS high."""
    W, H = w * SS, h * SS
    edges = []
    for p in polys:
        for i in range(len(p)):
            x0, y0 = p[i]
            x1, y1 = p[(i + 1) % len(p)]
            x0, y0 = (x0 + ox) * SS, (y0 + oy) * SS
            x1, y1 = (x1 + ox) * SS, (y1 + oy) * SS
            if y0 == y1:
                continue
            d = 1
            if y0 > y1:
                x0, y0, x1, y1, d = x1, y1, x0, y0, -1
            edges.append((y0, y1, x0, (x1 - x0) / (y1 - y0), d))
    rows = []
    for j in range(H):
        y = j + 0.5
        xs = sorted((x0 + (y - y0) * k, d) for y0, y1, x0, k, d in edges if y0 <= y < y1)
        row = bytearray(W)
        wind = 0
        for i in range(len(xs) - 1):
            wind += xs[i][1]
            if wind:
                a = max(0, int(math.ceil(xs[i][0] - 0.5)))
                b = min(W, int(math.ceil(xs[i + 1][0] - 0.5)))
                for x in range(a, b):
                    row[x] = 1
        rows.append(row)
    return rows


def union(*layers):
    return [bytearray(max(v) for v in zip(*rs)) for rs in zip(*layers)]


def coverage(rows, w, h):
    """Supersampled rows -> 0..255 a pixel."""
    out = []
    for j in range(h):
        line = []
        for i in range(w):
            n = 0
            for sy in range(SS):
                r = rows[j * SS + sy]
                n += sum(r[i * SS:(i + 1) * SS])
            line.append((n * 255 + SS * SS // 2) // (SS * SS))
        out.append(line)
    return out


def render(fontdir):
    path = os.path.join(fontdir, FONT)
    if not os.path.isfile(path):
        sys.exit('%s not found: give the Inter font folder (see the header)' % path)
    wpolys, ww, cap = wordmark(path)
    mpolys = mark(cap)
    mx1 = max(x for p in mpolys for x, _ in p)
    mtop = min(y for p in mpolys for _, y in p)
    wtop = min(y for p in wpolys for _, y in p)
    wbot = max(y for p in wpolys for _, y in p)   # Q's tail
    mbot = max(y for p in mpolys for _, y in p)
    top = min(mtop, wtop)
    bot = max(wbot, mbot)
    wx = mx1 + GAP
    w = int(math.ceil(wx + ww)) + 2 * PAD
    h = int(math.ceil(bot - top)) + 2 * PAD
    ox, oy = PAD, PAD - top
    m = coverage(union(*[raster([p], w, h, ox, oy) for p in mpolys]), w, h)
    t = coverage(raster([[(x + wx, y) for x, y in p] for p in wpolys], w, h, ox, oy), w, h)
    return w, h, m, t


def bmp(w, h, m, t):
    stride = (w * 3 + 3) & ~3
    data = bytearray()
    for j in range(h - 1, -1, -1):
        row = bytearray()
        for i in range(w):
            row += bytes((0, t[j][i], m[j][i]))   # B, G, R
        data += row + bytes(stride - len(row))
    hdr = struct.pack('<2sIHHI', b'BM', 54 + len(data), 0, 0, 54)
    info = struct.pack('<IiiHHIIiiII', 40, w, h, 1, 24, 0, len(data), 2835, 2835, 0, 0)
    return hdr + info + bytes(data)


def preview(w, h, m, t, out):
    """The mask drawn as Line Dark would (bg, accent, text), 3x."""
    bg, acc, fg = (0x0f, 0x0f, 0x10), (0xff, 0x6a, 0x2b), (0xf2, 0xf2, 0xee)
    Z = 3
    pix = bytearray()
    for j in range(h * Z):
        for i in range(w * Z):
            a, b = m[j // Z][i // Z] / 255, t[j // Z][i // Z] / 255
            c = [bg[k] * (1 - a) + acc[k] * a for k in range(3)]
            c = [c[k] * (1 - b) + fg[k] * b for k in range(3)]
            pix += bytes(int(v + 0.5) for v in c)
    with open(out, 'wb') as f:
        f.write(b'P6\n%d %d\n255\n' % (w * Z, h * Z) + pix)


def main():
    args = sys.argv[1:]
    mode = 'write'
    if args and args[0] in ('check', 'preview'):
        mode = args.pop(0)
    out = args.pop(0) if mode == 'preview' else None
    fontdir = args[0] if args else '/usr/share/fonts/opentype/inter'
    w, h, m, t = render(fontdir)
    if mode == 'preview':
        preview(w, h, m, t, out)
        return
    name = os.path.join(NATIVE, 'quaverlogo.%dx%dx16.bmp' % (w, h))
    data = bmp(w, h, m, t)
    old = sorted(glob.glob(os.path.join(NATIVE, 'quaverlogo.*.bmp')))
    if mode == 'check':
        same = old == [name] and open(name, 'rb').read() == data
        print('%s is %s' % (os.path.relpath(name, ROOT), 'up to date' if same else 'out of date'))
        sys.exit(0 if same else 1)
    for o in old:
        if o != name:
            os.remove(o)
    with open(name, 'wb') as f:
        f.write(data)
    print('%s (%d x %d)' % (os.path.relpath(name, ROOT), w, h))


if __name__ == '__main__':
    main()

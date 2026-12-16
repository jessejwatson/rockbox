#!/usr/bin/env python3
# Quaver Orbit theme: generate the skins and bitmaps for both modes.
#
#   wps/quaver-orbit-<mode>.320x240x16.{sbs,wps}
#   wps/quaver-orbit-<mode>/*.bmp
#   the same per accent variant, quaver-orbit-<mode>-<accent>
#   (tools/quaver-accents.py: the swatches; it then drops the variant
#   bitmaps that equal the base theme's)
#
# Design: docs/quaver/design-concepts/Orbit.dc.html (+ Guide-Orbit-1/2).
# Notes and compromises: docs/quaver/DESIGN.md ("Orbit").
#
# The skin language cannot draw arcs, so the Now Playing ring is cut into
# small tiles. Each tile is a bitmap strip with one frame per look it can
# have. The .wps picks the frames from %px (track progress, per mille) or
# %pv (volume, 1..61). Tiles are cropped and must not overlap the centre
# text: images are redrawn on every refresh.
#
# Every %px is read afresh while the skin renders, and playback moves on in
# between. So the progress frames come from ONE %px: a 200-way %?px<...>
# (one branch per 5 per mille) sets every tile that can change near that
# position. Other tiles use a two-frame fallback that can't change within
# WINDOW steps of it. Separate %px per tile (as before) could mix two
# positions in one refresh and leave the knob or arc cut at tile borders.
#
# Every progress test uses 200 steps (%?px with 200 branches, and %if with
# scale "20"), never 1000: the firmware computes limit * elapsed (ms) in an
# unsigned long, which is 32 bits on the player. At 1000 that wraps 71.6
# minutes into a track, at 200 after 5.96 hours. The simulator is 64-bit and
# never wraps, so only the player showed the breaks this caused (tiles on a
# wrapped %if fell back to the start of the track while %?px was right).
#
# Album art sits at the top of the ring's centre (the design has no art
# slot), rounded by corner images from tools/quaver-art-corners.py (UTL-T10,
# loaded as a module), with its no-art placeholder: artc-*.bmp, artnone.bmp.
#
# Python 3 standard library only, plus ImageMagick (convert or magick) to
# read the Line icon strips. Usage: tools/quaver-orbit-rings.py
# Usually run through tools/quaver-orbit-rings.sh (fonts and icons too).
# SPDX-License-Identifier: GPL-2.0-or-later

import math
import os
import shutil
import struct
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def _load_art_corners():
    """tools/quaver-art-corners.py (UTL-T10): the album art corners and the
    no-art placeholder, shared with Line."""
    import importlib.util
    spec = importlib.util.spec_from_file_location(
        'quaver_art_corners', os.path.join(ROOT, 'tools', 'quaver-art-corners.py'))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


ART_CORNERS = _load_art_corners()

# Colour tokens from renderVals() in Orbit.dc.html
MODES = {
    'light': dict(bg='EEF0F3', fg='121418', mute='5B606B', line='D3D7DE',
                  surf='E0E3E9', acc='0A7F6B', ink='FFFFFF'),
    'dark':  dict(bg='0B0C10', fg='F1F2F5', mute='8E929C', line='262932',
                  surf='1B1D24', acc='3BE3C4', ink='0D0E12'),
}

FONT_MONO = '14-JetBrainsMono-Medium.fnt'   # counts, times, status
FONT_DISP = '23-InterDisplay-SemiBold.fnt'  # centre label, title
FONT_TEXT = '15-Inter.fnt'                  # artist, hints
FONT_BIG = '58-InterDisplay-Medium.fnt'     # volume number (digits only)

SS = 4  # supersampling per axis


def exact565(h):
    """The nearest colour RGB565 shows exactly. The skin parser truncates
    hex colours to 16 bits but the BMP loader rounds, so a colour like
    F0 green ends up different in %Vb and in a bitmap; exact values match."""
    def near(v, bits):
        ex = [(n << (8 - bits)) | (n >> (2 * bits - 8)) for n in range(1 << bits)]
        return min(ex, key=lambda e: abs(e - v))
    r, g, b = (int(h[i:i + 2], 16) for i in (0, 2, 4))
    return '%02X%02X%02X' % (near(r, 5), near(g, 6), near(b, 5))


def rgb(h):
    return (int(h[0:2], 16), int(h[2:4], 16), int(h[4:6], 16))


def mix(a, b, t):
    return tuple(a[i] + (b[i] - a[i]) * t for i in range(3))


def write_bmp(path, w, frames):
    """frames: list of h x w lists of (r,g,b); stacked vertically."""
    rows = [row for f in frames for row in f]
    h = len(rows)
    pad = (4 - (w * 3) % 4) % 4
    data = bytearray()
    for row in reversed(rows):
        for (r, g, b) in row:
            data += bytes((int(round(b)), int(round(g)), int(round(r))))
        data += b'\0' * pad
    hdr = struct.pack('<2sIHHI', b'BM', 54 + len(data), 0, 0, 54)
    info = struct.pack('<IiiHHIIiiII', 40, w, h, 1, 24, 0, len(data),
                       2835, 2835, 0, 0)
    with open(path, 'wb') as f:
        f.write(hdr + info + data)


def render(w, h, fn, x0=0, y0=0):
    """Average fn(x, y) -> (r,g,b) over SS*SS samples per pixel."""
    img = []
    n = SS * SS
    for j in range(h):
        row = []
        for i in range(w):
            acc = [0.0, 0.0, 0.0]
            for sj in range(SS):
                for si in range(SS):
                    c = fn(x0 + i + (si + 0.5) / SS, y0 + j + (sj + 0.5) / SS)
                    acc[0] += c[0]
                    acc[1] += c[1]
                    acc[2] += c[2]
            row.append((acc[0] / n, acc[1] / n, acc[2] / n))
        img.append(row)
    return img


def frame_key(img):
    return tuple(tuple(int(round(v)) for c in row for v in c) for row in img)


# The hint under the selected item. "OK to open" everywhere but the Now
# Playing menu (apps/quaver_nowplaying.c, USA-T10, titled "Now Playing"):
# there OK changes a value in place (its value rows have the setting icon,
# Icon_Menu_setting = 17) or likes / unlikes the song. %if compares text,
# ignoring case, and "Liked" isn't "Like".
ICON_MENU_SETTING = 17
HINT = ('%?if(%Lt,=,Now Playing)<'
        '%?if(%LT,=,Like)<OK to like|'
        '%?if(%LT,=,Liked)<OK to unlike|'
        '%?if(%LI,=,{})<OK to change|OK to open>>>'
        '|OK to open>').format(ICON_MENU_SETTING)
# Podcasts (B1-T43): a podcast row's detail line (%Qd: "2026-03-03 · 12 min
# left", "3 new") replaces "N · hint"; it is empty in every other list
# The resume card (B1-T58), list coordinates: between neighbours -1 and
# +1, right of the selected node, centred on it
CARD_X, CARD_Y, CARD_W, CARD_H = 84, 78, 228, 60
CARD_ART = 44                  # CARD_ART in apps/quaver.h
CARD_TEXT_X = CARD_X + 8 + CARD_ART + 10
HINT_LINE = '%?Qd<%Qd|%LN · {hint}>'.format(hint=HINT)

# A podcast show page (B1-T60): %Qi is 1 when its description item (item
# 0) is selected, 2 when the newest episode (item 1) is, else empty. Then
# the neighbours above the selection give way to the show's cover (%Qv, if
# %Qk) and its description cut to 4 lines (%Qe), above the selected label.
NO_HEADER = '%if(%Qi,<,1)'
HEADER = '%if(%Qi,>,0)'
HDR_X, HDR_Y = 84, 8         # list area coordinates
COVER = 64                   # = ART: album art's corner images fit it (B1-T64)
DESC_LINES, DESC_PITCH, DESC_H = 4, 16, 15


def show_header(c):
    s = ('#\n# A show page\'s header (B1-T60): the cover, and the description\n'
         '# beside it or (no cover) across\n'
         '# (B1-T64: corners rounded by album art\'s corner images, the art\n'
         '# surface around a cover that isn\'t square)\n'
         '%%Vl(i,%d,%d,%d,%d,-)%%Vb(%s)%%Vf(%s)\n'
         '%%?and(%s,%%Qk)<%%Qv%%xd(cvtl)%%xd(cvtr)%%xd(cvbl)%%xd(cvbr)>\n'
         % (HDR_X, HDR_Y, COVER, COVER, c['bg'], c['surf'], HEADER))
    for cover, x in ((True, HDR_X + COVER + 10), (False, HDR_X)):
        for i in range(DESC_LINES):
            tag = '%%Qe(%d,%d)' % (i + 1, DESC_LINES)
            s += ('%%Vl(i,%d,%d,%d,%d,4)%%Vb(%s)%%Vf(%s)\n%%?and(%s,%s,%s)<%s>\n'
                  % (x, HDR_Y + i * DESC_PITCH, 312 - x, DESC_H, c['bg'], c['mute'],
                     HEADER, '%Qk' if cover else '%if(%Qk,<,1)', tag, tag))
    return s

# ---------------------------------------------------------------- icons

def icon_alphas():
    """Alpha of every 16x16 icon: the main strip, then the viewers strip
    (list icon numbers run on: Icon_Last_Themeable + viewer index)."""
    im = shutil.which('magick') or shutil.which('convert')
    if not im:
        sys.exit('needs ImageMagick (magick or convert)')
    out = []
    for name in ('quaver_line_light.16x16.bmp',
                 'quaver_line_viewers_light.16x16.bmp'):
        raw = subprocess.run(
            [im, os.path.join(ROOT, 'icons', name), '-alpha', 'extract',
             '-depth', '8', 'gray:-'], check=True, capture_output=True).stdout
        count = len(raw) // 256
        for k in range(count):
            out.append([[raw[k * 256 + j * 16 + i] / 255.0 for i in range(16)]
                        for j in range(16)])
    return out


def node_strip(size, fill, ink, under, icons, x0, y0):
    """Frame 1: an empty node. Frame k+1: icon k on the node. Last frame:
    no node, only what's under it. under(x, y) is the list background at
    list-area coordinates (the arc); the node sits at x0, y0. The frames
    cover the node's whole viewport, so drawing one (or clearing the
    viewport for one) never leaves a gap in the arc."""
    r = size / 2.0
    disc = render(size, size, lambda x, y:
                  fill if (x - x0 - r) ** 2 + (y - y0 - r) ** 2 <= r * r
                  else under(x, y), x0, y0)
    frames = [disc]
    o = (size - 16) // 2
    for a in icons:
        f = [list(row) for row in disc]
        for j in range(16):
            for i in range(16):
                f[o + j][o + i] = mix(f[o + j][o + i], ink, a[j][i])
        frames.append(f)
    frames.append(render(size, size, under, x0, y0))
    return frames


# ---------------------------------------------------------------- lists

# The list is one item tall, so the selection never moves: it sits on the
# ring at 9 o'clock with its neighbours above and below (offsets -2..2).
UI_Y = 24                  # list area: 0,24 320x216 (item box = whole area)
ARC_CX, ARC_CY, ARC_R = -114.0, 108.0, 170.0
ROW_DY = 40


def arc_x(dy):
    return ARC_CX + math.sqrt(ARC_R ** 2 - dy ** 2)


def arc_fn(c):
    """The list background at list-area coordinates: the arc on bg."""
    bg, line = rgb(c['bg']), rgb(c['line'])

    def fn(x, y):
        d = math.hypot(x - ARC_CX, y - ARC_CY)
        return line if abs(d - ARC_R) <= 1.0 else bg
    return fn


def arc_image(c):
    return render(64, 216, arc_fn(c))


def node_spots():
    """(label, file, x, y, size, list offset) of the nodes: the selection at
    9 o'clock and its neighbours. Each spot has its own strip, drawn over
    its own piece of the arc."""
    spots = [('S', 'nodesel.bmp', int(round(arc_x(0))) - 20, int(ARC_CY) - 20, 40, 0)]
    for k in (-2, -1, 1, 2):
        dy = k * ROW_DY
        name = ('m%d' if k < 0 else 'p%d') % abs(k)
        spots.append(('N' + name, 'node%s.bmp' % name,
                      int(round(arc_x(dy))) - 16, int(round(ARC_CY + dy)) - 16, 32, k))
    return spots


# ---------------------------------------------------------------- now playing

CX, CY, R = 160.0, 131.0, 100.0
PROG_W, KNOB_R = 6.0, 8.0          # progress stroke, knob radius
VOL_IN, VOL_OUT = 93.0, 107.0      # volume tick band (stroke 14)
TICKS, TICK_LEN = 60, 2.0          # 60 ticks, 2 px long at r = 100
TILE = 14
P_STEP = 5                         # progress resolution, per mille
P_STATES = 1000 // P_STEP          # %?px<...> branches (0, 5, ... 995)
WINDOW = 2                         # steps of slack around the %?px sample

# Centre boxes (x, y, w, h). Tiles must not touch them. Album art sits at
# the top of the ring's centre (the design has no art slot), the play
# state is a small dot at the bottom.
ART, ART_R = 64, 12                # album art box and its corner radius
BOX_ART = (int(CX) - ART // 2, 52, ART, ART)
BOX_TITLE = (92, 122, 136, 24)
BOX_ARTIST = (90, 148, 140, 16)
BOX_TIME = (96, 167, 128, 14)
HUB = 16                           # play state dot
BOX_HUB = (int(CX) - HUB // 2, 186, HUB, HUB)
BOX_VOL = (100, 80, 120, 58)
BOX_VOLLBL = (100, 144, 120, 14)
# Indicators in the bottom corners, outside the ring (UTL-T30): like on the
# left, shuffle and repeat on the right, lined up with the top line's
# playlist position and battery. Not buttons: MENU opens the Now Playing
# menu, which changes them.
IND, IND_ICON = 24, 16             # disc and icon size
BOX_LIKE = (12, 208, IND, IND)
BOX_SHUF = (260, 208, IND, IND)
BOX_REP = (288, 208, IND, IND)
# The sleep timer's time left right of the heart (B1-T27, %Qs), in the
# status font: "1h 15min" is 48 px, the room left of the ring's tiles
# (x 90 in these rows). Its 14 px line is centred on the heart.
BOX_SLEEP = (41, 214, 49, 14)
# The playback speed (B1-T50, %Qx: "1.5x", empty at 1x) in the accent, in
# the status font, right-aligned above shuffle and repeat: beside them the
# ring's tiles leave no room for "2.25x" (40 px). Clear of the ring's tiles
# (to x 253 at this height; main() checks).
BOX_SPEED = (256, 190, 56, 14)
BOXES = (BOX_ART, BOX_HUB, BOX_TITLE, BOX_ARTIST, BOX_TIME, BOX_VOL, BOX_VOLLBL,
         BOX_LIKE, BOX_SHUF, BOX_REP, BOX_SLEEP, BOX_SPEED)


def polar(x, y):
    dx, dy = x - CX, y - CY
    phi = math.atan2(dx, -dy)          # clockwise from 12 o'clock
    if phi < 0:
        phi += 2 * math.pi
    return math.hypot(dx, dy), phi


def ring_point(theta):
    return CX + R * math.sin(theta), CY - R * math.cos(theta)


def progress_fn(c, permille):
    bg, line, acc, fg = rgb(c['bg']), rgb(c['line']), rgb(c['acc']), rgb(c['fg'])
    theta = 2 * math.pi * permille / 1000.0
    ex, ey = ring_point(theta)
    sx, sy = ring_point(0.0)
    hw = PROG_W / 2

    def fn(x, y):
        if (x - ex) ** 2 + (y - ey) ** 2 <= KNOB_R ** 2:
            return fg
        r, phi = polar(x, y)
        if permille > 0:
            if abs(r - R) <= hw and phi <= theta:
                return acc
            if (x - sx) ** 2 + (y - sy) ** 2 <= hw * hw:
                return acc
        if abs(r - R) <= hw:
            return line
        return bg
    return fn


def volume_fn(c, lit):
    bg, line, acc = rgb(c['bg']), rgb(c['line']), rgb(c['acc'])
    step = 2 * math.pi / TICKS
    width = TICK_LEN / R

    def fn(x, y):
        r, phi = polar(x, y)
        if VOL_IN <= r <= VOL_OUT:
            i = int(phi // step)
            if phi - i * step <= width:
                return acc if i < lit else line
        return bg
    return fn


def tile_rects():
    """Grid tiles that can show anything, cropped to where they can."""
    rects = []
    x0, y0 = int(CX - 112), int(CY - 112)
    # the knob's anti-aliased edge reaches half a pixel past R +- KNOB_R
    reach_in, reach_out = R - KNOB_R - 1, max(R + KNOB_R, VOL_OUT) + 1
    for ty in range(y0, 240, TILE):
        for tx in range(x0, int(CX + 112), TILE):
            xs = [x for x in range(tx, tx + TILE)]
            ys = [y for y in range(ty, min(ty + TILE, 240))]
            used = [(x, y) for y in ys for x in xs
                    if reach_in <= math.hypot(x + .5 - CX, y + .5 - CY) <= reach_out]
            if not used:
                continue
            ux = [p[0] for p in used]
            uy = [p[1] for p in used]
            rects.append((min(ux), min(uy), max(ux) - min(ux) + 1,
                          max(uy) - min(uy) + 1))
    return rects


def overlaps(a, b):
    return a[0] < b[0] + b[2] and b[0] < a[0] + a[2] and \
        a[1] < b[1] + b[3] and b[1] < a[1] + a[3]


def tile_frames(c, rect):
    """Return (frames, progress thresholds, volume thresholds)."""
    x, y, w, h = rect
    corners = [polar(px, py) for px in (x, x + w) for py in (y, y + h)]
    phis = [p[1] for p in corners]
    wraps = max(phis) - min(phis) > math.pi or min(phis) < 0.25 or \
        max(phis) > 2 * math.pi - 0.25
    margin = 0.14
    lo, hi = min(phis) - margin, max(phis) + margin

    cache = {}

    def img_at(fn_key, fn):
        if fn_key not in cache:
            cache[fn_key] = render(w, h, fn, x, y)
        return cache[fn_key]

    # progress
    seq = []
    lo_p = max(0, int(lo / (2 * math.pi) * 1000) // P_STEP * P_STEP - P_STEP)
    hi_p = min(1000, (int(hi / (2 * math.pi) * 1000) // P_STEP + 2) * P_STEP)
    for p in range(0, 1001, P_STEP):
        q = p if wraps else min(max(p, lo_p), hi_p)
        if not wraps and 0 < p < lo_p:
            q = lo_p
        seq.append((p, img_at(('p', q), progress_fn(c, q))))
    # volume
    step = 2 * math.pi / TICKS
    lo_n = 0 if wraps else max(0, int(lo // step))
    hi_n = TICKS if wraps else min(TICKS, int(hi // step) + 2)
    vseq = []
    for n in range(0, TICKS + 1):
        q = min(max(n, lo_n), hi_n)
        vseq.append((n, img_at(('v', q), volume_fn(c, q))))

    frames, pth, vth = [], [], []
    for out, s in ((pth, seq), (vth, vseq)):
        last = None
        for t, im in s:
            k = frame_key(im)
            if k != last:
                frames.append(im)
                out.append((t, len(frames)))   # 1-based frame number
                last = k
    return frames, pth, vth


def chain(tag, limit, label, th):
    """Nested %if: the highest threshold reached picks the frame.
    %if's 4th parameter (the scale) is a decimal, which the skin parser
    stores x10: "100" scales %px to 1000 (per mille + 1) and "6.1" scales
    %pv to 61 (1 = mute .. 61), so "> t" means "value - 1 >= t"."""
    s = '%%xd(%s,%d)' % (label, th[0][1])
    for t, f in th[1:]:
        s = '%%?if(%s,>,%d,%s)<%%xd(%s,%d)|%s>' % (tag, t, limit, label, f, s)
    return s


def frame_at(th, v):
    """The frame a threshold list shows at value v."""
    f = th[0][1]
    for t, k in th:
        if v >= t:
            f = k
    return f


def progress_line(tiles):
    """Track progress for all tiles from one %px sample (see the top).

    %?px<b0|...|b199> takes branch k for per mille 5k .. 5k+4, the same
    state the frames were drawn for. Each tile first gets a fallback,
    "%?if(%px,>,i,20)<B|A>" (B from branch i on; scale "20" is stored x10,
    so %px counts 1..201 like the branches), chosen so it shows the tile's
    frame for every state at least WINDOW steps away from its changes;
    branch k then sets the tiles whose frame or fallback isn't constant
    within WINDOW steps of k (later %xd win). 1000 (the very end) isn't a
    branch: a last %if sets the few tiles that differ there."""
    states = [k * P_STEP for k in range(P_STATES + 1)]   # .. 1000
    fb, branches = [], [[] for _ in range(P_STATES)]
    end = []
    for n, t in enumerate(tiles):
        f = [frame_at(t[2], q) for q in states]
        best = None
        for i in range(len(states) + 1):          # fallback: A below m, B from m
            a, b = f[0], f[-1]
            fbv = [a] * i + [b] * (len(states) - i)
            bad = [j for j in range(len(states)) if fbv[j] != f[j]]
            if best is None or len(bad) < best[0]:
                best = (len(bad), i, a, b, fbv)
        _, i, a, b, fbv = best
        label = 'T%02d' % n
        if a == b or i == 0 or i > P_STATES:
            fb.append('%%xd(%s,%d)' % (label, a if i > P_STATES else b))
        else:
            fb.append('%%?if(%%px,>,%d,20)<%%xd(%s,%d)|%%xd(%s,%d)>' %
                      (i, label, b, label, a))
        for k in range(P_STATES):
            near = range(max(0, k - WINDOW), min(len(states), k + WINDOW + 1))
            if len({f[j] for j in near} | {fbv[j] for j in near}) > 1:
                branches[k].append('%%xd(%s,%d)' % (label, f[k]))
        if f[-1] != f[-2]:
            end.append('%%xd(%s,%d)' % (label, f[-1]))
    s = ''.join(fb)
    s += '%?px<' + '|'.join(''.join(b) for b in branches) + '>'
    if end:
        s += '%%?if(%%px,>,%d,20)<%s|>' % (P_STATES, ''.join(end))
    return s


# ---------------------------------------------------------------- skins

HEAD = """\
# Quaver Orbit {Mode} - {what} (320x240)
# Part of Quaver, GPL-2.0-or-later. Design: docs/quaver/design-concepts/Orbit.dc.html
# GENERATED by tools/quaver-orbit-rings.py - edit the script, not this file.
#
"""


def battery(c):
    return """\
%V(286,7,26,11,-)%Vb({bg})%Vf({mute})
%dr(0,0,22,11,{mute})
%dr(1,1,20,9,{bg})
%dr(22,3,2,5,{mute})
%?bp<%Vf({acc})|>
%bl(2,2,18,7,-,noborder)
""".format(**c)


def sbs(mode, c):
    rows = []
    for k in (-2, -1, 1, 2):
        dy = k * ROW_DY
        cy = ARC_CY + dy
        nx = int(round(arc_x(dy))) - 16
        ny = int(round(cy)) - 16
        tx = nx + 32 + 12
        rows.append((k, nx, ny, tx, int(round(cy)) - 10))
    s = HEAD.format(Mode=mode, what='status bar and lists')
    s += """\
%Fl(2,{mono})
%Fl(3,{disp})
%Fl(4,{text})
%xl(A,arc.bmp,0,0)
# A show page's cover's rounded corners (B1-T64): album art's (ART = COVER)
%xl(cvtl,artc-tl.bmp,0,0)
%xl(cvtr,artc-tr.bmp,{co},0)
%xl(cvbl,artc-bl.bmp,0,{co})
%xl(cvbr,artc-br.bmp,{co},{co})
{nodes}#
# Lists: one item fills the list area, so the selection stays on the
# ring at 9 o'clock and %LT/%LI(offset) draw its neighbours around it.
%Vi(-,0,{uiy},320,216,1)
%Lb(i,320,216)
#
# Status bar: list title, clock, battery
%V(0,0,320,{uiy},2)%Vb({bg})%Vf({mute})
%V(12,5,200,15,2)%Vb({bg})%Vf({mute})
%s%?Lt<%Lt|>
%V(214,5,64,15,2)%Vb({bg})%Vf({fg})
%ar%?cc<%?St(time format)<%cH|%cl>:%cM|>
""".format(mono=FONT_MONO, disp=FONT_DISP, text=FONT_TEXT, uiy=UI_Y, co=COVER - ART_R,
           nodes=''.join('%%xl(%s,%s,0,0,%d)\n' % (lab, f, len(ICONS) + 2)
                         for lab, f, _, _, _, _ in node_spots()), **c)
    s += battery(c)
    s += """\
#
# Ring. The node viewports below overlap it and are cleared on redraw,
# so every node bitmap carries its piece of the arc, and a missing
# neighbour (top or bottom of a list) shows that piece alone.
%Vl(i,0,0,64,216,-)%Vb({bg})
%xd(A)
#
# The resume card (B1-T58), the first item of Music and Podcasts when
# there is something to resume (apps/quaver_card.c), selected: a panel
# right of the node with a rounded border in the accent (%Qo), the cover
# (%Qw; without one, a tile in the surface colour), the title, a second
# line (%Qd: "Album · Artist", "Show · 23 min left") and the progress
# (%Qp, on a track in the viewport's background colour). Away from the selection it is a neighbour like any other
# (its title). One-branch conditionals: a false one clears nothing.
%Vl(i,{cx},{cy},{cw},{ch},-)%Vb({bg})%Vf({acc})
%?Qc<%Qo>
%Vl(i,{ax},{ay},{ca},{ca},-)%Vb({bg})%Vf({surf})
%?Qc<%Qw>
%Vl(i,{tx},{ty},{tw},24,3)%Vb({bg})%Vf({fg})
%?Qc<%LT>
%Vl(i,{tx},{dy},{tw},18,4)%Vb({bg})%Vf({mute})
%?and(%Qc,%Qd)<%Qd>
%Vl(i,{tx},{py},{tw},3,-)%Vb({line})%Vf({acc})
%?Qc<%Qp>
#
# Selected item: accent node, label, hint (not on the card)
%Vl(i,{sx},{sy},40,40,-)%Vb({bg})
%xd(S,%LI,2)
%Vl(i,90,84,222,24,3)%Vb({bg})%Vf({fg})
%?if(%Qc,<,1)<%s%LT>
%Vl(i,90,110,222,16,4)%Vb({bg})%Vf({mute})
%?if(%Qc,<,1)<{hint}>
""".format(sx=node_spots()[0][2], sy=node_spots()[0][3], hint=HINT_LINE,
           cx=CARD_X, cy=CARD_Y, cw=CARD_W, ch=CARD_H, ca=CARD_ART,
           ax=CARD_X + 8, ay=CARD_Y + (CARD_H - CARD_ART) // 2,
           tx=CARD_TEXT_X, tw=CARD_X + CARD_W - 10 - CARD_TEXT_X,
           ty=CARD_Y + 5, dy=CARD_Y + 29, py=CARD_Y + CARD_H - 11, **c)
    labels = {sp[5]: sp[0] for sp in node_spots()}
    for k, nx, ny, tx, ty in rows:
        col = c['fg'] if abs(k) == 1 else c['mute']
        # above the selection: not under a show page's header (B1-T60)
        cond = ('and(%%LT(%d,nowrap),%s)' % (k, NO_HEADER) if k < 0
                else 'LT(%d,nowrap)' % k)
        s += """\
#
# Neighbour {k:+d}
%Vl(i,{nx},{ny},32,32,-)%Vb({bg})
%?{cond}<%xd({lab},%LI({k},nowrap),2)|%xd({lab},{arc})>
%Vl(i,{tx},{ty},{tw},20,1)%Vb({bg})%Vf({col})
%?{cond}<%LT({k},nowrap)|>
""".format(k=k, nx=nx, ny=ny, tx=tx, ty=ty, tw=312 - tx, col=col, cond=cond,
           lab=labels[k], arc=len(ICONS) + 2, **c)
    s += show_header(c)
    return s


def wps(mode, c, tiles):
    s = HEAD.format(Mode=mode, what='Now Playing')
    s += """\
# Own status line (no .sbs bar)
%wd
%Fl(2,{mono})
%Fl(3,{disp})
%Fl(4,{text})
%Fl(5,{big})
%xl(H,hub.bmp,0,0,5)
# Indicators, one strip each: like (%Qf: liked, not), shuffle (%ps: on,
# off), repeat (%mm: off, all, one, shuffle, A-B)
%xl(L,like.bmp,0,0,2)
%xl(S,shuffle.bmp,0,0,2)
%xl(R,repeat.bmp,0,0,5)
# Album art, rounded by four corner images (tools/quaver-art-corners.py,
# docs/quaver/DESIGN.md "Rounded album art"), or the placeholder
%xl(W,artc-tl.bmp,0,0)
%xl(X,artc-tr.bmp,{o},0)
%xl(Y,artc-bl.bmp,0,{o})
%xl(Z,artc-br.bmp,{o},{o})
%xl(N,artnone.bmp,0,0)
%Cl(0,0,{a},{a},c,c)
""".format(mono=FONT_MONO, disp=FONT_DISP, text=FONT_TEXT, big=FONT_BIG,
           a=ART, o=ART - ART_R)
    ox, oy = int(CX - 112), int(CY - 112)
    for n, (rect, frames, pth, vth) in enumerate(tiles):
        s += '%%xl(T%02d,ring%02d.bmp,%d,%d,%d)\n' % (
            n, n, rect[0] - ox, rect[1] - oy, len(frames))
    s += """\
#
# Ring: track progress, or volume while it changes. One line on purpose:
# every line of a viewport clears a text row.
%V({ox},{oy},224,{vh},2)%Vb({bg})
""".format(ox=ox, oy=oy, vh=240 - oy, **c)
    prog = progress_line(tiles)
    vol = ''.join(chain('%pv', '6.1', 'T%02d' % n, t[3]) for n, t in enumerate(tiles))
    s += '%%?mv(2)<%s|%s>\n' % (vol, prog)
    s += """\
#
# Position in the playlist, battery
%V(12,5,60,15,2)%Vb({bg})%Vf({mute})
%pp/%pe
""".format(**c)
    s += battery(c)
    box = lambda b: '%d,%d,%d,%d' % b
    s += """\
#
# Like, the sleep timer's time left (%Qs, empty when off), shuffle and
# repeat, and the speed. After the ring's viewport, whose box the shuffle one overlaps
# (not its tiles): a full redraw clears the ring's box first.
%V({like},-)%Vb({bg})
%xd(L,%Qf)
%V({sleep},2)%Vb({bg})%Vf({mute})
%Qs
%V({shuf},-)%Vb({bg})
%xd(S,%ps)
%V({rep},-)%Vb({bg})
%xd(R,%mm)
# The playback speed (%Qx, empty at 1x)
%V({speed},2)%Vb({bg})%Vf({acc})
%ar%Qx
""".format(like=box(BOX_LIKE), shuf=box(BOX_SHUF), rep=box(BOX_REP),
           sleep=box(BOX_SLEEP), speed=box(BOX_SPEED), **c)
    s += """\
#
# Centre: art, track and play state, or the volume while it changes. Under
# the title, the artist, or the podcast chapter playing (%Qy, B1-T62).
# The art viewport's %Vb is the surface colour: bands around non-square
# art are a rounded card. No viewport that refreshes overlaps it.
%?mv(2)<%Vd(v)|%Vd(c)%?C<%Vd(a)|%Vd(n)>>
%Vl(a,{art},-)%Vb({surf})
%Cd%xd(W)%xd(X)%xd(Y)%xd(Z)
%Vl(n,{art},-)%Vb({bg})
%xd(N)
%Vl(c,{hub},-)%Vb({bg})
%xd(H,%mp)
%Vl(c,{title},3)%Vb({bg})%Vf({fg})
%ac%s%?it<%it|%fn>
%Vl(c,{artist},4)%Vb({bg})%Vf({mute})
%ac%s%?Qy<%Qy|%?ia<%ia|%?iA<%iA|>>>
%Vl(c,{time},2)%Vb({bg})%Vf({mute})
%ac%pc / %pt
# Hidden, the art viewport is cleared to its own %Vb (the surface): during
# the volume this one paints the art box back to the page colour.
%Vl(v,{art},-)%Vb({bg})

%Vl(v,{vol},5)%Vb({bg})%Vf({fg})
%ac%pv
%Vl(v,{vollbl},2)%Vb({bg})%Vf({mute})
%acVOLUME dB
""".format(art=box(BOX_ART), hub=box(BOX_HUB), title=box(BOX_TITLE), artist=box(BOX_ARTIST),
           time=box(BOX_TIME), vol=box(BOX_VOL), vollbl=box(BOX_VOLLBL), **c)
    return s


def hub_strip(c):
    """Play state, frames in %mp order: stop, play, pause, ffwd, rewind.
    The 36 px design's glyphs, scaled to HUB px."""
    bg, acc = rgb(c['bg']), rgb(c['acc'])
    r = HUB / 2.0
    k = 18.0 / r                       # design units per pixel

    def disc(inner):
        def fn(x, y):
            if (x - r) ** 2 + (y - r) ** 2 > r * r:
                return bg
            return bg if inner((x - r) * k, (y - r) * k) else acc
        return render(HUB, HUB, fn)
    stop = disc(lambda x, y: abs(x) <= 5 and abs(y) <= 5)
    play = disc(lambda x, y: x * x + y * y <= 36)
    pause = disc(lambda x, y: abs(y) <= 6 and 2 <= abs(x) <= 5)
    return [stop, play, pause, play, play]


# ---------------------------------------------------------------- indicators

def _arc(cx, cy, r, a0, a1, n=16):
    """Points on a circle, degrees, y down (0 = right, 90 = down)."""
    return [(cx + r * math.cos(math.radians(a0 + (a1 - a0) * k / n)),
             cy + r * math.sin(math.radians(a0 + (a1 - a0) * k / n)))
            for k in range(n + 1)]


# Stroke icons on a 24-unit grid (the Line set's shuffle and repeat, from
# tools/quaver-theme-bitmaps.sh modes.bmp, as polylines), stroke 2, round
# ends. Repeat One is one loop with a "1" (a "1" between the rails of the
# repeat icon doesn't read at 16 px). Repeat Shuffle and A-B are set in Settings >
# Advanced (the menu cycles Off, All, One): Shuffle shows the shuffle icon
# (a mark inside the loop doesn't read either), A-B two bars and an arrow.
_REPEAT = [
    [(17, 2), (21, 6), (17, 10)],
    [(3, 11), (3, 10)] + _arc(7, 10, 4, 180, 270) + [(21, 6)],
    [(7, 22), (3, 18), (7, 14)],
    [(21, 13), (21, 14)] + _arc(17, 14, 4, 0, 90) + [(3, 18)],
]
def _loop_one():
    """Repeat One: one loop, clockwise from the top right round to the top
    left, an arrowhead at its end, and a "1" inside."""
    a1 = 240
    tip = (12 + 8 * math.cos(math.radians(a1)), 12 + 8 * math.sin(math.radians(a1)))
    t = math.radians(a1)
    dx, dy = -math.sin(t), math.cos(t)         # clockwise direction at the end
    head = []
    for turn in (135, -135):
        r = math.radians(turn)
        hx = dx * math.cos(r) - dy * math.sin(r)
        hy = dx * math.sin(r) + dy * math.cos(r)
        head.append((tip[0] + 4 * hx, tip[1] + 4 * hy))
    return [_arc(12, 12, 8, -60, a1, 40), [head[0], tip, head[1]],
            [(10, 10), (12.5, 8), (12.5, 16)]]


ICON_STROKES = {
    'shuffle': [[(16, 3), (21, 3), (21, 8)], [(4, 20), (21, 3)],
                [(21, 16), (21, 21), (16, 21)], [(15, 15), (21, 21)],
                [(4, 4), (9, 9)]],
    'repeat': _REPEAT,
    'repeat1': _loop_one(),
    'ab': [[(4, 7), (4, 17)], [(20, 7), (20, 17)], [(8, 12), (16, 12)],
           [(11, 9), (8, 12), (11, 15)]],
}
ICON_STROKE = 2.0


def _seg_dist(px, py, a, b):
    ax, ay = a
    dx, dy = b[0] - ax, b[1] - ay
    t = 0.0 if dx == dy == 0 else max(0.0, min(1.0, ((px - ax) * dx + (py - ay) * dy)
                                         / (dx * dx + dy * dy)))
    return math.hypot(px - ax - t * dx, py - ay - t * dy)


def _strokes_in(lines):
    segs = [(l[i], l[i + 1]) for l in lines for i in range(len(l) - 1)]
    return lambda x, y: min(_seg_dist(x, y, a, b) for a, b in segs) <= ICON_STROKE / 2


def _heart_sdf():
    """Signed distance to a heart (24-unit grid, like the Line set's):
    two r=5 lobes and the tangents to a point at (12, 21)."""
    lobes = ((7.0, 8.5), (17.0, 8.5))
    r, tip = 5.0, (12.0, 21.0)

    def tangent(c, side):
        d = math.hypot(tip[0] - c[0], tip[1] - c[1])
        base = math.atan2(c[1] - tip[1], c[0] - tip[0])
        a = base + side * math.asin(r / d)
        t = math.sqrt(d * d - r * r)
        return (tip[0] + t * math.cos(a), tip[1] + t * math.sin(a))
    poly = [tangent(lobes[0], -1), lobes[0], lobes[1], tangent(lobes[1], 1), tip]

    def inside(x, y):
        n = len(poly)
        sign = None
        for i in range(n):
            (ax, ay), (bx, by) = poly[i], poly[(i + 1) % n]
            cr = (bx - ax) * (y - ay) - (by - ay) * (x - ax)
            if cr != 0:
                if sign is None:
                    sign = cr > 0
                elif (cr > 0) != sign:
                    return False
        return True

    def sdf(x, y):
        d = min(math.hypot(x - cx, y - cy) - r for cx, cy in lobes)
        n = len(poly)
        e = min(_seg_dist(x, y, poly[i], poly[(i + 1) % n]) for i in range(n))
        return min(d, -e if inside(x, y) else e)
    return sdf


def indicator(c, on, mark):
    """One IND px disc: the accent with the icon in the ink when on, the
    node colour with it in the secondary colour when off (like the ring
    menu's nodes). mark(u, v) is true where the icon is, on its 24-unit
    grid."""
    bg = rgb(c['bg'])
    fill, ink = (rgb(c['acc']), rgb(c['ink'])) if on else (rgb(c['surf']), rgb(c['mute']))
    r = IND / 2.0
    k = 24.0 / IND_ICON
    o = (IND - IND_ICON) / 2.0

    def fn(x, y):
        if (x - r) ** 2 + (y - r) ** 2 > r * r:
            return bg
        return ink if mark((x - o) * k, (y - o) * k) else fill
    return render(IND, IND, fn)


def indicator_strips(c):
    """like.bmp, shuffle.bmp, repeat.bmp: frames in the order %xd picks
    them (a tag that is set or not gives frame 1 when set)."""
    heart = _heart_sdf()
    w = ICON_STROKE / 2
    outline = lambda u, v: abs(heart(u, v)) <= w
    filled = lambda u, v: heart(u, v) <= w
    st = {k: _strokes_in(v) for k, v in ICON_STROKES.items()}
    return {
        'like.bmp': [indicator(c, True, filled), indicator(c, False, outline)],
        'shuffle.bmp': [indicator(c, True, st['shuffle']),
                        indicator(c, False, st['shuffle'])],
        'repeat.bmp': [indicator(c, False, st['repeat']),
                       indicator(c, True, st['repeat']),
                       indicator(c, True, st['repeat1']),
                       indicator(c, True, st['shuffle']),
                       indicator(c, True, st['ab'])],
    }


# ---------------------------------------------------------------- main

ICONS = []


def main():
    for c in MODES.values():
        for k in c:
            c[k] = exact565(c[k])
    ICONS.extend(icon_alphas())
    rects = tile_rects()
    for t in rects:
        for b in BOXES:
            if overlaps(t, b):
                sys.exit('ring tile %r overlaps box %r' % (t, b))
    acc = _load_accents()
    for mode, c in MODES.items():
        build(mode, '', c, rects)
    for style, mode, name in acc.variants():
        if style != 'orbit':
            continue
        a, ink = acc.accent(style, mode, name)
        c = dict(MODES[mode], acc=exact565(a), ink=exact565(ink))
        build(mode, name, c, rects)


def build(mode, accent, c, rects):
    """One theme: quaver-orbit-<mode>[-<accent>]. A variant writes every
    bitmap too; tools/quaver-accents.py drops the ones equal to the base's."""
    name = 'quaver-orbit-' + mode + ('-' + accent if accent else '')
    label = mode.title() + (' (%s accent)' % accent if accent else '')
    d = os.path.join(ROOT, 'wps', name)
    if os.path.isdir(d):
        shutil.rmtree(d)
    os.makedirs(d)
    cc = {k: rgb(v) for k, v in c.items()}
    write_bmp(os.path.join(d, 'arc.bmp'), 64, [arc_image(c)])
    under = arc_fn(c)
    for lab, f, x, y, size, k in node_spots():
        fill, ink = (cc['acc'], cc['ink']) if k == 0 else (cc['surf'], cc['mute'])
        write_bmp(os.path.join(d, f), size, node_strip(size, fill, ink, under, ICONS, x, y))
    write_bmp(os.path.join(d, 'hub.bmp'), HUB, hub_strip(c))
    for f, frames in indicator_strips(c).items():
        write_bmp(os.path.join(d, f), IND, frames)
    ART_CORNERS.corners(d, ART, ART_R, cc['bg'], cc['surf'])
    ART_CORNERS.placeholder(d, ART, ART_R, cc['bg'], cc['acc'])
    tiles = []
    for n, rect in enumerate(rects):
        frames, pth, vth = tile_frames(c, rect)
        write_bmp(os.path.join(d, 'ring%02d.bmp' % n), rect[2], frames)
        tiles.append((rect, frames, pth, vth))
    base = os.path.join(ROOT, 'wps', name + '.320x240x16')
    with open(base + '.sbs', 'w') as f:
        f.write(sbs(label, c))
    with open(base + '.wps', 'w') as f:
        f.write(wps(label, c, tiles))
    nf = sum(len(t[1]) for t in tiles)
    print('wps/%s: %d ring tiles, %d frames' % (name, len(tiles), nf))


def _load_accents():
    """tools/quaver-accents.py: the accent swatches (Appearance > Colours)."""
    import importlib.util
    spec = importlib.util.spec_from_file_location(
        'quaver_accents', os.path.join(ROOT, 'tools', 'quaver-accents.py'))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod

if __name__ == '__main__':
    main()

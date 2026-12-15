#!/usr/bin/env python3
# Quaver: write Line's status bar and list skins, light and dark:
#   wps/quaver-line-<mode>.320x240x16.sbs
# The accent variants are made from these by tools/quaver-accents.py, the
# bitmaps they load by tools/quaver-theme-bitmaps.sh.
#
# Lists (B1-T34, docs/quaver/DESIGN.md "Line lists"): the selection stays in
# the middle of the screen and the list moves past it. As in Orbit, the list
# area holds one item (%Lb the size of the area), and %LT(offset) draws its
# neighbours above and below. The selected item is bigger, in the accent; no
# bar. Above the first item: the list title, large, with its icon. Below the
# last: "Jump to top". The jump buttons are B1-T33's (%Qj: 0 an item is
# selected, 1 "Jump to top", 2 "Jump to bottom"). Track lists: %Qn(offset) is
# the track number, drawn small and grey, %Qm(offset) the rest.
#
# Why every list viewport is a one-branch %?and(...)<...>: the list draws all
# its viewports in turn, and many overlap (each row exists once per %Qj
# state, plus the title and the buttons). A viewport whose text is drawn
# clears its line first, and so does one whose two-branch conditional
# changes value and lands on an empty branch: it would wipe a neighbour drawn
# before it. A one-branch conditional that is false draws nothing and clears
# nothing. The images are drawn first: hiding one clears its rectangle.
#
# Usage: tools/quaver-line-lists.py      (standard library only, so a re-run
#                                         is byte-identical)
# SPDX-License-Identifier: GPL-2.0-or-later
import os
import struct

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# Line's palette (DESIGN.md): page, text, secondary, accent. tools/quaver-skins.sh
# has the same light -> dark swap.
MODES = {
    'light': dict(bg='F4F4F1', fg='121212', mute='66665F'),
    'dark':  dict(bg='0F0F10', fg='F2F2EE', mute='9A9A94'),
}
ACC = 'FF6A2B'   # the original accent; quaver-accents.py swaps %Vf(FF6A2B)

FONTS = {2: '13-Inter-MediumCaps', 3: '23-Inter-SemiBold', 4: '17-Inter',
         5: '15-Inter', 6: '29-Inter-Bold'}

# %Qj as a number: get_token_value() gives numeric tags starting at 1
QJ_ITEM, QJ_TOP, QJ_BOTTOM = 1, 2, 3

LIST_Y = 30          # the list area: under the header, to the bottom
X, W = 16, 288       # Line's margins, as on Now Playing
NUM_W = 26           # track number column (right-aligned), text after a gap
TEXT_X = X + NUM_W + 6

MID_Y = 108          # the selected row (23 px font): centred on y 120
# Neighbours (17 px font): row -> top y, colour
ROWS = {-2: (42, 'mute'), -1: (76, 'fg'), 1: (148, 'fg'), 2: (182, 'mute'),
        3: (216, 'mute')}
# Which item each row shows, per %Qj state (offset from the selected item).
# Jump to top selected: the selection stays on the last item, one row up.
# Jump to bottom selected: it stays on the first item, one row down.
SHOW = {QJ_ITEM: {-2: -2, -1: -1, 1: 1, 2: 2, 3: 3},
        QJ_TOP: {-2: -1, -1: 0},
        QJ_BOTTOM: {1: 0, 2: 1, 3: 2}}

TITLE_Y = 50         # the big title (29 px), above the first item
TITLE_UP_Y = 34      # one item down: the title has moved up into row -2
JUMP_Y = 177         # "Jump to top" under the last item when it is selected
PITCH = 36           # ... and one item further down when the last is in row +1

TOP, BOTTOM = 'Jump to top', 'Jump to bottom'


def font_width(name, text):
    """Width of text in a Rockbox .fnt (firmware/font.c's layout)."""
    d = open(os.path.join(ROOT, 'fonts', name + '.fnt'), 'rb').read()
    maxw, height, ascent, depth, first, default, size, bits, noff, nwid = \
        struct.unpack('<4HIIIIII', d[4:36])
    pos = 36 + bits
    if bits < 0xFFDB:
        pos = (pos + 1) & ~1
        pos += noff * 2
    else:
        pos = (pos + 3) & ~3
        pos += noff * 4
    widths = d[pos:pos + nwid]
    w = 0
    for ch in text:
        c = ord(ch) - first
        w += widths[c] if nwid and 0 <= c < size else maxw
    return w


def qj(v):
    return '%%if(%%Qj,=,%d)' % v


def empty(tag):
    # true when tag gives nothing (a number below 1 or no text)
    return '%%if(%s,<,1)' % tag


def lt(o, tag='LT'):
    return '%%%s(%d,nowrap)' % (tag, o) if o else '%%%s' % tag


def vp(x, y, w, h, font, c, col, cond, body):
    """A list item viewport, y on the screen."""
    return ('%%Vl(i,%d,%d,%d,%d,%s)%%Vb(%s)%%Vf(%s)\n%%?and(%s)<%s>\n'
            % (x, y - LIST_Y, w, h, font, c['bg'], col, ','.join(cond), body))


def row(c, state, o, y, col, sel):
    """The item at offset o in a row: (the track number, the text). The text
    is the item, or a track's title without its number (%Qm)."""
    font, nfont, h, nh, ny = (3, 4, 23, 17, y + 5) if sel else (4, 5, 17, 15, y + 1)
    s = '%s' if sel else ''
    return (vp(X, ny, NUM_W, nh, nfont, c, c['mute'], [qj(state), lt(o, 'Qn')],
               '%ar' + lt(o, 'Qn')),
            vp(TEXT_X, y, W - (TEXT_X - X), h, font, c, col, [qj(state), lt(o)],
               '%s%%?%s<%s|%s>' % (s, lt(o, 'Qn')[1:], lt(o, 'Qm'), lt(o))))


def button(c, y, text, font, col, frame, cond, h):
    """An arrow and a label, centred on the screen."""
    tw = font_width(FONTS[font], text)
    x = 160 - (16 + 8 + tw) // 2
    iy = y + (h - 16) // 2 + 1
    return ('%%Vl(i,%d,%d,16,16,-)%%Vb(%s)\n%%?and(%s)<%%xd(J,%d)>\n'
            % (x, iy - LIST_Y, c['bg'], ','.join(cond), frame + 1),
            vp(x + 24, y, tw + 4, h, font, c, col, cond, text))


def sbs(mode):
    c = MODES[mode]
    c['acc'] = ACC
    out = ['''\
# Quaver Line %s - status bar and lists (320x240)
# Part of Quaver, GPL-2.0-or-later. Design: docs/quaver/DESIGN.md "Line lists"
# GENERATED by tools/quaver-line-lists.py - edit the script, not this file.
#
''' % mode.title()]
    out += ['%%Fl(%d,%s.fnt)\n' % (k, v) for k, v in sorted(FONTS.items())]
    out.append('''\
%xl(B,battery.bmp,0,0)
# Jump buttons: to top (secondary), to top (accent), to bottom (accent)
%xl(J,jump.bmp,0,0,3)
# The list title's icon (%Li), one 24 px frame per Rockbox icon
%xl(T,titles.bmp,0,0,32)
#
# Lists: one item fills the list area, so the selection stays in the middle
# and %LT(offset) draws its neighbours (tools/quaver-line-lists.py says why
# every viewport below is a one-branch conditional)
''')
    out.append('%%Vi(-,0,%d,320,%d,1)\n%%Lb(i,320,%d)\n' % (LIST_Y, 240 - LIST_Y, 240 - LIST_Y))
    title_big = 'or(%s,%%and(%s,%s))' % (qj(QJ_BOTTOM), qj(QJ_ITEM), empty(lt(-1)))
    title_up = 'and(%s,%s,%s)' % (qj(QJ_ITEM), lt(-1), empty(lt(-2)))
    out.append('''\
#
# Header, as on Now Playing: the list title in small capitals once the big
# title has scrolled away, the clock, the battery
%%V(16,8,200,17,2)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%?or(%%%(big)s,%%%(up)s)<|%%s%%Lt>
%%V(216,8,56,17,2)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%ar%%?cc<%%?St(time format)<%%cH|%%cl>:%%cM|>
%%V(278,10,26,13,-)%%Vb(%(bg)s)
%%xd(B)
%%V(281,13,16,7,-)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%bl(0,0,16,7,-,noborder)
''' % dict(big=title_big, up=title_up, **c))

    # Images first: hiding one clears its rectangle
    tb = button(c, MID_Y, TOP, 3, ACC, 1, [qj(QJ_TOP)], 23)
    bb = button(c, MID_Y, BOTTOM, 3, ACC, 2, [qj(QJ_BOTTOM)], 23)
    # "Jump to top" under the last item, only where the firmware has the
    # button: 3 items or more (one two up), and list wraparound off: %LT(k)
    # without "nowrap" wraps as the list does, so it is empty past the end
    near = [qj(QJ_ITEM), lt(-2), empty('%LT(1)')]
    far = [qj(QJ_ITEM), lt(-1), lt(1), empty('%LT(2)')]
    jn = button(c, JUMP_Y, TOP, 4, c['mute'], 0, near, 17)
    jf = button(c, JUMP_Y + PITCH, TOP, 4, c['mute'], 0, far, 17)
    out.append('#\n# Images: the title icon and the jump arrows\n')
    out.append('%%Vl(i,%d,%d,24,24,-)%%Vb(%s)\n%%?%s<%%xd(T,%%Li)>\n'
               % (X, TITLE_Y + 4 - LIST_Y, c['bg'], title_big))
    out.append('%%Vl(i,%d,%d,24,24,-)%%Vb(%s)\n%%?%s<%%xd(T,%%Li)>\n'
               % (X, TITLE_UP_Y + 4 - LIST_Y, c['bg'], title_up))
    out += [tb[0], bb[0], jn[0], jf[0]]

    for state, name in ((QJ_ITEM, 'an item is selected'),
                        (QJ_TOP, '"Jump to top" is selected'),
                        (QJ_BOTTOM, '"Jump to bottom" is selected')):
        out.append('#\n# Neighbours when %s\n' % name)
        for r, o in sorted(SHOW[state].items()):
            y, col = ROWS[r]
            out.append(''.join(row(c, state, o, y, c[col], False)))

    out.append('#\n# The jump buttons: selected in the middle, or "Jump to top"\n'
               '# under the last item\n')
    out += [tb[1], bb[1], jn[1], jf[1]]
    out.append('#\n# The list title, large, above the first item; one item down\n'
               '# it has moved up a row. It doesn\'t scroll: see the selected item.\n')
    for y, cond in ((TITLE_Y, title_big), (TITLE_UP_Y, title_up)):
        out.append('%%Vl(i,%d,%d,%d,29,6)%%Vb(%s)%%Vf(%s)\n%%?%s<%%Lt>\n'
                   % (TEXT_X, y - LIST_Y, W - (TEXT_X - X), c['bg'], c['fg'], cond))
    num, text = row(c, QJ_ITEM, 0, MID_Y, ACC, True)
    out.append('#\n'
               '# The selected item: bigger, in the accent, no bar. Last, because\n'
               '# only the last viewport can scroll: the list draws every viewport\n'
               '# of the selected item through one copy (selected_item_vp in\n'
               '# apps/gui/bitmap/list-skinned.c), and a scrolling line keeps a\n'
               '# pointer to it, so it holds the last one.\n')
    out += [num, text]
    return ''.join(out)


for mode in MODES:
    p = os.path.join(ROOT, 'wps', 'quaver-line-%s.320x240x16.sbs' % mode)
    with open(p, 'w') as fh:
        fh.write(sbs(mode))
    print('wps/quaver-line-%s.320x240x16.sbs' % mode)

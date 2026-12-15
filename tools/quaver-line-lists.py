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
# Podcasts (B1-T43): %Qd(offset) is a row's detail line ("2026-03-03 · 12 min
# left", "3 new"), drawn in the small capitals under the title, in the
# gap between rows; %Qg(offset) greys a played episode's title (not the
# selected one's). Both are empty in every other list, where the viewports
# that use them draw nothing.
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
    'light': dict(bg='F4F4F1', fg='121212', mute='66665F', div='DADAD4'),
    'dark':  dict(bg='0F0F10', fg='F2F2EE', mute='9A9A94', div='2C2C2F'),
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


# Home (the root menu, B1-T35) is drawn by the status bar's own viewports
# (see home()); the list viewports draw nothing there. Its title is Quaver's
# name (QUAVER_NAME in apps/quaver.h).
HOME = '%if(%Lt,=,Quaver)'
NOT_HOME = '%if(%Lt,!=,Quaver)'


def qj(v, home=True):
    # the %Qj state, and (for a list viewport) not on Home
    return ('%%if(%%Qj,=,%d)' % v) + (',' + NOT_HOME if home else '')


def empty(tag):
    # true when tag gives nothing (a number below 1 or no text)
    return '%%if(%s,<,1)' % tag


def lt(o, tag='LT'):
    return '%%%s(%d,nowrap)' % (tag, o) if o else '%%%s' % tag


def vp(x, y, w, h, font, c, col, cond, body):
    """A list item viewport, y on the screen."""
    return ('%%Vl(i,%d,%d,%d,%d,%s)%%Vb(%s)%%Vf(%s)\n%%?and(%s)<%s>\n'
            % (x, y - LIST_Y, w, h, font, c['bg'], col, ','.join(cond), body))


DETAIL_H = 13        # %Qd: the small capitals (font 2), under the title


def row(c, state, o, y, col, sel):
    """The item at offset o in a row: (the track number, the text, the
    podcast detail line). The text is the item, or a track's title without
    its number (%Qm); a played episode's is grey (%Qg), unless selected."""
    font, nfont, h, nh, ny = (3, 4, 23, 17, y + 5) if sel else (4, 5, 17, 15, y + 1)
    s = '%s' if sel else ''
    text = '%s%%?%s<%s|%s>' % (s, lt(o, 'Qn')[1:], lt(o, 'Qm'), lt(o))
    tw = W - (TEXT_X - X)
    cond = [qj(state), lt(o)]
    if sel or col == c['mute']:
        texts = vp(TEXT_X, y, tw, h, font, c, col, cond, text)
    else:
        texts = (vp(TEXT_X, y, tw, h, font, c, col, cond + [empty(lt(o, 'Qg'))], text)
                 + vp(TEXT_X, y, tw, h, font, c, c['mute'], cond + [lt(o, 'Qg')], text))
    dy = y + h + 1
    # the bottom row's would be off the screen: none
    detail = '' if dy + DETAIL_H > 240 else vp(
        TEXT_X, dy, tw, DETAIL_H, 2, c, c['mute'], [qj(state), lt(o, 'Qd')], lt(o, 'Qd'))
    return (vp(X, ny, NUM_W, nh, nfont, c, c['mute'], [qj(state), lt(o, 'Qn')],
               '%ar' + lt(o, 'Qn')),
            texts, detail)


def button(c, y, text, font, col, frame, cond, h):
    """An arrow and a label, centred on the screen."""
    tw = font_width(FONTS[font], text)
    x = 160 - (16 + 8 + tw) // 2
    iy = y + (h - 16) // 2 + 1
    return ('%%Vl(i,%d,%d,16,16,-)%%Vb(%s)\n%%?and(%s)<%%xd(J,%d)>\n'
            % (x, iy - LIST_Y, c['bg'], ','.join(cond), frame + 1),
            vp(x + 24, y, tw + 4, h, font, c, col, cond, text))


# Every list redraw clears the list area, Home's card included, and the
# status bar's next update then redraws only what changed: images and
# dynamic tags, not text or %it. An empty dynamic tag at the end of each of
# Home's text lines makes the update redraw it (a scrolling line carries on).
REDRAW = '%ss(0,0,%Lt)'


def home_list(c):
    """Home's list viewports (B1-T35): the borders and the card's art. Both
    change only when the list is redrawn (the selection, a new song: a full
    status bar update draws the list again), and they are images, which the
    status bar's partial updates don't repaint after a list redraw clears
    the list area: %Cd draws only on a full refresh, and a status bar image
    as big as the card clears it all when it changes frame."""
    first, last = empty(lt(-1))[1:], empty(lt(1))[1:]
    rows = ((30, 112, first), (148, 42, 'and(%s,%s)' % (lt(-1), lt(1))),
            (196, 42, last))
    out = ["#\n# Home (B1-T35): the borders of the card and the rows, in the\n"
           "# accent on the selected one; then the card's cover or the no-art\n"
           "# tile, with Now Playing's rounded corners\n"]
    for y, h, sel in rows:
        out.append('%%Vl(i,16,%d,288,%d,-)%%Vb(%s)\n%%?%s<%%?%s<%%x9(G)|%%x9(F)>>\n'
                   % (y - LIST_Y, h, c['bg'], HOME[1:], sel))
    out.append('%%Vl(i,29,%d,78,78,-)%%Vb(%s)\n%%?%s<%%?C<%%Cd%%xd(M)|%%xd(N)>>\n'
               % (38 - LIST_Y, c['bg'], HOME[1:]))
    return ''.join(out)


def home(c):
    """Home (B1-T35): the Player item as a now-playing card in the top 3/5,
    Library and Settings as rows in the last two fifths. The selected one has
    a bold accent border. The text, the icons and the progress are the
    status bar's own viewports (group h, shown only on Home), not list
    items: list items only redraw on a button, and the card follows
    playback. They don't overlap the art or the borders (home_list()). The
    other list viewports draw nothing on Home (NOT_HOME)."""
    return """#
# Home (B1-T35): the card's text, by whether a song is loaded (%%it, else the
# file name; %%?mp stopped), and its progress: Now Playing's segments cut to
# 19 (262 px), so the card has 13 px margins; all empty when stopped. The
# rows' icons and names. Shown by the control viewport above. The borders
# and the art are list viewports (above).
%%Vl(h,117,38,175,27,3)%%Vb(%(bg)s)%%Vf(%(fg)s)
%%s%%?mp<Nothing playing|%%?it<%%it|%%fn>>%(redraw)s
%%Vl(h,117,68,175,20,4)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%s%%?mp<Pick some music in|%%?ia<%%ia|%%?iA<%%iA|>>>%(redraw)s
%%Vl(h,117,90,175,18,5)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%s%%?mp<the Library|%%?id<%%id|>>%(redraw)s
%%Vl(h,29,124,262,10,-)%%Vb(%(bg)s)
%%?mp<%%pb(0,0,262,10,nobar,backdrop,O)|%%pb(0,0,262,10,image,S,backdrop,O)>
#
# Library and Settings: a row each, with an icon (Line's, in the text
# colour: the note, Icon_Audio, and the gear, Icon_System_menu) and the name
%%Vl(h,30,157,24,24,-)%%Vb(%(bg)s)
%%xd(T,1)
%%Vl(h,30,205,24,24,-)%%Vb(%(bg)s)
%%xd(T,25)
%%Vl(h,66,158,220,23,3)%%Vb(%(bg)s)%%Vf(%(fg)s)
Library%(redraw)s
%%Vl(h,66,206,220,23,3)%%Vb(%(bg)s)%%Vf(%(fg)s)
Settings%(redraw)s
""" % dict(redraw=REDRAW, **c)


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
# Home (B1-T35): the border of the card and the rows (9-segment images,
# stretched to the viewport: divider; accent, selected), the art's rounded
# corners in one image (magenta inside), and Now Playing's no-art tile and
# segments
%xl(F,frame.bmp,0,0)
%xl(G,framesel.bmp,0,0)
%xl(M,artmask.bmp,0,0)
%xl(N,noart.bmp,0,0)
%Cl(0,0,78,78,c,c)
%xl(S,segon.bmp,0,0)
%xl(O,segoff.bmp,0,0)
#
# Lists: one item fills the list area, so the selection stays in the middle
# and %LT(offset) draws its neighbours (tools/quaver-line-lists.py says why
# every viewport below is a one-branch conditional)
''')
    out.append('%%Vi(-,0,%d,320,%d,1)\n%%Lb(i,320,%d)\n' % (LIST_Y, 240 - LIST_Y, 240 - LIST_Y))
    title_big = 'and(%s,%%or(%s,%%and(%s,%s)))' % (NOT_HOME, qj(QJ_BOTTOM, False),
                                                   qj(QJ_ITEM, False), empty(lt(-1)))
    title_up = 'and(%s,%s,%s)' % (qj(QJ_ITEM), lt(-1), empty(lt(-2)))
    out.append('''\
#
# Header, as on Now Playing: the list title in small capitals once the big
# title has scrolled away (always on Home), the clock, the battery
%%V(16,8,200,17,2)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%?or(%%%(big)s,%%%(up)s)<|%%s%%Lt>
%%V(216,8,56,17,2)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%ar%%?cc<%%?St(time format)<%%cH|%%cl>:%%cM|>
%%V(278,10,26,13,-)%%Vb(%(bg)s)
%%xd(B)
%%V(281,13,16,7,-)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%bl(0,0,16,7,-,noborder)
#
# Home (B1-T35): its viewports
%%V(319,0,1,1,-)%%Vb(%(bg)s)
%%?%(home)s<%%Vd(h)>
''' % dict(home=HOME[1:], big=title_big, up=title_up, **c))

    # Images first: hiding one clears its rectangle. Home's first of all: they
    # are hidden as Home closes, before the next list draws.
    out.append(home_list(c))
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
    out.append(home(c))
    num, text, detail = row(c, QJ_ITEM, 0, MID_Y, ACC, True)
    out.append('#\n# The selected item\'s podcast detail line (B1-T43)\n')
    out.append(detail)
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

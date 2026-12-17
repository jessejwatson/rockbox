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
# A show page (B1-T60): %Qi is 1 when its description item (item 0) is
# selected, 2 when the newest episode (item 1) is, else empty. Then the
# show's cover (%Qv, if %Qk) and its description cut to 4 lines (%Qe) take
# the place of the big title and the rows above the selection.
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


# Home (the root menu, B1-T35, B1-T51) is drawn by its own viewports: list
# viewports for the borders, the art and the rows (home_list()), status bar
# viewports for the card's text and progress (home()); the other list
# viewports draw nothing there. Its title is Quaver's name (QUAVER_NAME in
# apps/quaver.h).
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


NO_HEADER = '%if(%Qi,<,1)'   # not a show page's header (B1-T60)


def row(c, state, o, y, col, sel, extra=()):
    """The item at offset o in a row: (the track number, the text, the
    podcast detail line). The text is the item, or a track's title without
    its number (%Qm); a played episode's is grey (%Qg), unless selected.
    extra: more conditions (where the resume card is, B1-T58)."""
    font, nfont, h, nh, ny = (3, 4, 23, 17, y + 5) if sel else (4, 5, 17, 15, y + 1)
    s = '%s' if sel else ''
    text = '%s%%?%s<%s|%s>' % (s, lt(o, 'Qn')[1:], lt(o, 'Qm'), lt(o))
    tw = W - (TEXT_X - X)
    cond = [qj(state), lt(o)] + list(extra)
    if sel or col == c['mute']:
        texts = vp(TEXT_X, y, tw, h, font, c, col, cond, text)
    else:
        texts = (vp(TEXT_X, y, tw, h, font, c, col, cond + [empty(lt(o, 'Qg'))], text)
                 + vp(TEXT_X, y, tw, h, font, c, c['mute'], cond + [lt(o, 'Qg')], text))
    dy = y + h + 1
    # the bottom row's would be off the screen: none
    detail = '' if dy + DETAIL_H > 240 else vp(
        TEXT_X, dy, tw, DETAIL_H, 2, c, c['mute'], [qj(state), lt(o, 'Qd')] + list(extra),
        lt(o, 'Qd'))
    return (vp(X, ny, NUM_W, nh, nfont, c, c['mute'], [qj(state), lt(o, 'Qn')] + list(extra),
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


# The resume card (B1-T58), the first item of Music and Podcasts when there
# is something to resume (apps/quaver_card.c): Home's card (B1-T35) scaled
# down, its border in the accent when selected, a cover (or Now Playing's
# tile with the page's icon), the title, a second line (%Qd: "Album ·
# Artist", "Show · 23 min left") and a thin progress line (%Qp; the
# viewport's background is its track).
# It takes CARD_H where a row would be, so the rows next to it move:
#   selected (%Qc): under the big title, centred like a selected row, the
#     rows under it CARD_SHIFT lower (the third one gone);
#   the item above the selected one (%Qc(-1)): under the header, where the
#     big title would have moved to, which gives it room;
#   "Jump to bottom" selected: the card under the button, the next item
#     under it.
# Two items up it is a row like any other (its title, and %Qd under it).
CARD = '%Qc'
CARD_ABOVE = '%Qc(-1,nowrap)'
CARD_H = 60
CARD_SEL_Y, CARD_ABOVE_Y, CARD_BOTTOM_Y = 90, 38, 140
CARD_SHIFT = 12           # the rows under a selected card
CARD_ART = 44             # CARD_ART in apps/quaver.h
CARD_TEXT_X = X + 8 + CARD_ART + 12


def card(c, top, cond, o, sel):
    """The card's viewports, its top at y top (on the screen)."""
    a = ','.join(cond)

    def lvp(x, y, w, h, extra='', font='-'):
        return '%%Vl(i,%d,%d,%d,%d,%s)%%Vb(%s)%s\n' % (x, y - LIST_Y, w, h, font, c['bg'], extra)

    tw = X + W - 12 - CARD_TEXT_X
    out = [lvp(X, top, W, CARD_H) + '%%?and(%s)<%%x9(%s)>\n' % (a, 'G' if sel else 'F'),
           lvp(X + 8, top + 8, CARD_ART, CARD_ART, '%%Vf(%s)' % c['div'])
           + '%%?and(%s)<%%Qw>\n' % a,
           # no cover: the page's icon on the tile (Home's rows' icons)
           ''.join('%%Vl(i,%d,%d,24,24,-)%%Vb(%s)\n%%?and(%s,%s,%%if(%%Lt,%s,%s))<%%xd(T,%d)>\n'
                   % (X + 8 + (CARD_ART - 24) // 2, top + 8 + (CARD_ART - 24) // 2 - LIST_Y,
                      c['div'], a, empty('%Qa'), op, 'Podcasts', icon)
                   for op, icon in (('!=', ICON_MUSIC), ('=', ICON_PODCASTS))),
           vp(CARD_TEXT_X, top + 7, tw, 20, 4, c, c['fg'], cond + [lt(o)], lt(o)),
           vp(CARD_TEXT_X, top + 28, tw, 17, 5, c, c['mute'], cond + [lt(o, 'Qd')],
              lt(o, 'Qd')),
           '%%Vl(i,%d,%d,%d,3,-)%%Vb(%s)%%Vf(%s)\n%%?and(%s)<%%Qp>\n'
           % (CARD_TEXT_X, top + 49 - LIST_Y, tw, c['div'], ACC, a)]
    return ''.join(out)


def cards(c):
    out = ['#\n# The resume card (B1-T58): selected, above the selected item, and\n'
           '# under "Jump to bottom"\n']
    out.append(card(c, CARD_SEL_Y, [qj(QJ_ITEM), CARD], 0, True))
    out.append(card(c, CARD_ABOVE_Y, [qj(QJ_ITEM), CARD_ABOVE], -1, False))
    out.append(card(c, CARD_BOTTOM_Y, [qj(QJ_BOTTOM), CARD], 0, False))
    return ''.join(out)


# Every list redraw clears the list area, Home's card included, and the
# status bar's next update then redraws only what changed: images and
# dynamic tags, not text or %it. An empty dynamic tag at the end of each of
# the card's text lines makes the update redraw it (a scrolling line carries
# on).
REDRAW = '%ss(0,0,%Lt)'

# Home (B1-T51; KM-T02 made it any rows): %Qh, what it shows
# (QUAVER_HOME_* in apps/quaver.h): the card selected (1), a row selected
# (2), the rows sliding (3). The rows are drawn by position: 11 places for
# a row's top, 112 to 232 px, 12 px apart (QH_POS0, QH_STEP); %QH(n) is
# the name of the row there, %Qq(n) its look (1 bordered, 2 that selected,
# 3 no border, 4 that selected: its name in the accent), %Qz(n) its icon's
# frame in titles.bmp. At rest the rows are at 148 and 196 (positions 3
# and 7); in a slide's frames anywhere, cut off at the card's edge or the
# bottom of the screen.
QH_CARD, QH_ROWS, QH_SLIDE = 1, 2, 3
QH_POS0, QH_STEP, QH_POSITIONS = 112, 12, 11
QH_FRAMES = 3         # QUAVER_HOME_FRAMES: a slide's offsets are 12 px apart
SLIDE = 48            # the rows' pitch
CARD_END = 142        # the card's lower edge: the slide is cut off there
FADE_H = 18           # fade.bmp
ROW1, ROW2 = 148, 196  # the rows' tops at rest
SCREEN_H = 240
# Line's icons (titles.bmp, 1-based frames) for the resume card's no-art
# tile: the note (Icon_Audio), the broadcast mast (Icon_Radio_screen)
ICON_MUSIC, ICON_PODCASTS = 1, 29


def qh(op, v):
    return '%%if(%%Qh,%s,%d)' % (op, v)


def pos_top(p):
    return QH_POS0 + QH_STEP * p


def cut_label(top):
    """The frame number of the row.bmp / titles.bmp labels (home_images())
    that cut off a row whose top is at top at the card's edge."""
    k = (ROW1 - top) // QH_STEP
    if top >= CARD_END or not 1 <= k <= QH_FRAMES or ROW1 - QH_STEP * k != top:
        raise ValueError('no cut images for a row at %d' % top)
    return k


def home_list(c):
    """Home's list viewports (B1-T35, B1-T51, KM-T02): borders, the card's
    art, the rows' icons and names, and the slide's frames. They are all
    drawn by a list draw, in this order, so the later ones are on top. The
    card's own text and progress follow playback and are the status bar's
    (home()).

    The card stays put; under it, two rows at a time (positions 3 and 7),
    the firmware's (apps/quaver_list.c): Music and Podcasts, then the hidden
    part (Daily Briefing, Kids Mode, Settings; or Leave Kids Mode), which
    the wheel's extra travel past the last row uncovers by sliding the rows
    up. The hidden part's last row has no border: its name is in the accent
    instead. A slide is drawn in three frames (%Qh 3), every row moving
    together: those under the card's edge are row.bmp and titles.bmp cut
    off there (an image drawn at a negative y in a viewport that starts
    there), under the fade (fade.bmp); those at the bottom are cut off by
    the viewport's height. A name is drawn only whole.

    KM-T06: the selected row stays selected through a slide (rowsel.bmp,
    the plain row's name in the accent), so its border doesn't blink off
    and on; and the fade is drawn over the places above the card's edge
    only, before the rows from 148 px down: a row there looks as it does
    at rest, its top border not faded for a frame."""
    a = HOME[1:]
    out = ["#\n# Home (B1-T35, B1-T51): the borders of the card and the rows, in\n"
           "# the accent on the selected one; then the card's cover or the\n"
           "# no-art tile, with Now Playing's rounded corners\n"]
    # the card
    out.append('%%Vl(i,16,%d,288,112,-)%%Vb(%s)\n%%?%s<%%?%s<%%x9(G)|%%x9(F)>>\n'
               % (30 - LIST_Y, c['bg'], a, qh('=', QH_CARD)[1:]))

    def qq(p, op, v):
        return '%%if(%%Qq(%d),%s,%d)' % (p, op, v)

    # the rows at rest: a border unless the row is the plain one
    for top in (ROW1, ROW2):
        p = (top - QH_POS0) // QH_STEP
        out.append('%%Vl(i,16,%d,288,42,-)%%Vb(%s)\n'
                   '%%?and(%s,%s,%s,%s)<%%?%s<%%x9(G)|%%x9(F)>>\n'
                   % (top - LIST_Y, c['bg'], HOME, qh('<', QH_SLIDE),
                      qq(p, '>', 0), qq(p, '<', 3), qq(p, '=', 2)[1:]))
    # the art, rounded by %Qu (B1-T66): the page colour (%Vf) blended
    # over its corners each time it's drawn
    out.append('%%Vl(i,29,%d,78,78,-)%%Vb(%s)%%Vf(%s)\n%%?%s<%%?C<%%Cd%%Qu(%d)|%%xd(N)>>\n'
               % (38 - LIST_Y, c['bg'], c['bg'], a, ART_R))

    def icon(y, p, cond, label='T', h=24):
        return ('%%Vl(i,30,%d,24,%d,-)%%Vb(%s)\n%%?and(%s,%s,%s)<%%xd(%s,%%Qz(%d))>\n'
                % (y - LIST_Y, h, c['bg'], HOME, cond, qq(p, '>', 0), label, p))

    def name(y, p, col, cond):
        return ('%%Vl(i,66,%d,220,23,3)%%Vb(%s)%%Vf(%s)\n%%?and(%s,%s)<%%QH(%d)>\n'
                % (y - LIST_Y, c['bg'], col, HOME, cond, p))

    out.append('#\n# The rows at rest (%Qh 1-2): their icons, in the text colour,\n'
               '# and names, the plain row\'s in the accent when it\'s selected\n')
    rest = qh('<', QH_SLIDE)
    for top in (ROW1, ROW2):
        p = (top - QH_POS0) // QH_STEP
        out.append(icon(top + 9, p, rest))
        out.append(name(top + 10, p, c['fg'],
                        '%s,%s,%s' % (rest, qq(p, '>', 0), qq(p, '<', 4))))
        out.append(name(top + 10, p, ACC, '%s,%s' % (rest, qq(p, '=', 4))))

    out.append('#\n# The slide\'s frames (%Qh 3): the rows wherever they are, cut off\n'
               '# at the card\'s edge (the fade on top) or the bottom of the screen,\n'
               '# the selected one in the accent\n')
    f = qh('=', QH_SLIDE)

    def names(y, p):
        # only where there's a row: an empty name line would still clear
        # its line, over the row above it
        return (name(y, p, c['fg'], '%s,%s,%s' % (f, qq(p, '>', 0), qq(p, '<', 4)))
                + name(y, p, ACC, '%s,%s' % (f, qq(p, '=', 4))))

    def border(p, label):
        # bordered (1, 2 selected); the plain row (3, 4) has none
        return ('%%?and(%s,%s,%s,%s)<%%?%s<%%xd(%ssel)|%%xd(%s)>>\n'
                % (HOME, f, qq(p, '>', 0), qq(p, '<', 3), qq(p, '=', 2)[1:], label, label))

    faded = False
    for p in range(QH_POSITIONS):
        top = pos_top(p)
        if top + 42 <= CARD_END or top >= SCREEN_H:
            continue
        if top >= ROW1 and not faded:
            # the fade, over the rows sliding under the card only (KM-T06)
            out.append('%%Vl(i,16,%d,288,%d,-)%%Vb(%s)\n%%?and(%s,%s)<%%xd(fade)>\n'
                       % (CARD_END - LIST_Y, FADE_H, c['bg'], HOME, f))
            faded = True
        out.append('# %d px\n' % top)
        if top < CARD_END:
            k = cut_label(top)
            out.append('%%Vl(i,16,%d,288,%d,-)%%Vb(%s)\n'
                       % (CARD_END - LIST_Y, top + 42 - CARD_END, c['bg']))
            out.append(border(p, 'row%d' % k))
            if top + 9 + 24 > CARD_END:
                if top + 9 < CARD_END:
                    out.append(icon(CARD_END, p, f, 'icon%d' % k, top + 9 + 24 - CARD_END))
                else:
                    out.append(icon(top + 9, p, f))
            if top + 10 >= CARD_END:
                out.append(names(top + 10, p))
            continue
        out.append('%%Vl(i,16,%d,288,%d,-)%%Vb(%s)\n'
                   % (top - LIST_Y, min(42, SCREEN_H - top), c['bg']))
        out.append(border(p, 'row'))
        if top + 9 < SCREEN_H:
            out.append(icon(top + 9, p, f, h=min(24, SCREEN_H - top - 9)))
        if top + 10 + 23 <= SCREEN_H:
            out.append(names(top + 10, p))
    return ''.join(out)


def home_images():
    """The %xl lines for the slide: row.bmp and titles.bmp again at the
    offsets that cut them off at the card's edge (the skin engine loads a
    file once, however many labels use it). Labels of one or two letters
    would be read as %xd(Aa), image A's subimage a."""
    out = ['%xl(row,row.bmp,0,0)\n', '%xl(rowsel,rowsel.bmp,0,0)\n']
    for k in range(1, QH_FRAMES + 1):
        top = ROW1 - QH_STEP * k
        out.append('%%xl(row%d,row.bmp,0,%d)\n' % (k, top - CARD_END))
        out.append('%%xl(row%dsel,rowsel.bmp,0,%d)\n' % (k, top - CARD_END))
        out.append('%%xl(icon%d,titles.bmp,0,%d,32)\n' % (k, top + 9 - CARD_END))
    out.append('%xl(fade,fade.bmp,0,0)\n')
    return ''.join(out)


def home(c):
    """Home's card (B1-T35): the Player item as a now-playing card in the
    top 3/5. Its text and progress are the status bar's own viewports
    (group h, shown only on Home), not list items: list items only redraw
    on a button, and the card follows playback. They don't overlap the art
    or the borders (home_list()). The other list viewports draw nothing on
    Home (NOT_HOME)."""
    return """#
# Home (B1-T35): the card's text, by whether a song is loaded (%%it, else the
# file name; %%?mp stopped), and its progress: Now Playing's segments cut to
# 19 (262 px), so the card has 13 px margins; all empty when stopped. Shown
# by the control viewport above. The borders, the art and the rows are list
# viewports (above).
%%Vl(h,117,38,175,27,3)%%Vb(%(bg)s)%%Vf(%(fg)s)
%%s%%?mp<%%?if(%%QK,=,2)<Nothing here yet|Nothing playing>|%%?it<%%it|%%fn>>%(redraw)s
%%Vl(h,117,68,175,20,4)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%s%%?mp<%%?if(%%QK,=,2)<Ask a grown-up|Pick something in>|%%?ia<%%ia|%%?iA<%%iA|>>>%(redraw)s
%%Vl(h,117,90,175,18,5)%%Vb(%(bg)s)%%Vf(%(mute)s)
%%s%%?mp<%%?if(%%QK,=,2)<|Music or Podcasts>|%%?id<%%id|>>%(redraw)s
%%Vl(h,29,124,262,10,-)%%Vb(%(bg)s)
%%?mp<%%pb(0,0,262,10,nobar,backdrop,O)|%%pb(0,0,262,10,image,S,backdrop,O)>
""" % dict(redraw=REDRAW, **c)


# A show page's header (B1-T60): above the selection, under the status
# bar's title (the show's name, in small capitals). The cover, 64 px, at
# the left; the description in 4 lines of 15 px beside it, or across the
# page without a cover, "…" ending the 4th if there's more.
HDR_Y = 36           # the header's top, on the screen
COVER = 64
DESC_LINES, DESC_PITCH, DESC_FONT, DESC_H = 4, 16, 5, 15
HEADER = '%if(%Qi,>,0)'


# Its corners are rounded to COVER_R px by %Qv(radius) itself, which blends
# the page colour over the cover's corners (B1-T65; B1-T64's corner images
# couldn't blend with the cover, so the curve was a hard step that looked
# cut off); %Vf is the art surface for a cover that isn't square (centred
# on it, like %Cl(...,c,c)).
COVER_R = 8
ART_R = 7    # Home's 78 px art, as Now Playing's (%Qu, B1-T66)


def show_cover(c):
    return ('#\n# A show page\'s cover (B1-T60), with rounded corners (B1-T64, B1-T65)\n'
            '%%Vl(i,%d,%d,%d,%d,-)%%Vb(%s)%%Vf(%s)\n'
            '%%?and(%s,%%Qk)<%%Qv(%d)>\n'
            % (X, HDR_Y - LIST_Y, COVER, COVER, c['bg'], c['div'], HEADER, COVER_R))


def show_header(c):
    out = ['#\n# A show page\'s description, beside its cover or across the\n'
           '# page (B1-T60)\n']
    for cover, x in ((True, X + COVER + 12), (False, X)):
        w = X + W - x
        for i in range(DESC_LINES):
            tag = '%%Qe(%d,%d)' % (i + 1, DESC_LINES)
            cond = [HEADER, '%Qk' if cover else empty('%Qk'), tag]
            out.append(vp(x, HDR_Y + i * DESC_PITCH, w, DESC_H, DESC_FONT, c,
                          c['mute'], cond, tag))
    return ''.join(out)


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
    out.append(('''\
%xl(B,battery.bmp,0,0)
# Jump buttons: to top (secondary), to top (accent), to bottom (accent)
%xl(J,jump.bmp,0,0,3)
# The list title's icon (%Li), one 24 px frame per Rockbox icon
%xl(T,titles.bmp,0,0,32)
# Home (B1-T35): the border of the card and the rows (9-segment images,
# stretched to the viewport: divider; accent, selected), and Now Playing's
# no-art tile and segments
%xl(F,frame.bmp,0,0)
%xl(G,framesel.bmp,0,0)
%xl(N,noart.bmp,0,0)
%Cl(0,0,78,78,c,c)
%xl(S,segon.bmp,0,0)
%xl(O,segoff.bmp,0,0)
# Home's slide to Settings (B1-T51): a row and its icon cut off at the
# card's edge in each frame, and the fade under the card
%s#
# Lists: one item fills the list area, so the selection stays in the middle
# and %LT(offset) draws its neighbours (tools/quaver-line-lists.py says why
# every viewport below is a one-branch conditional)
''').replace('%s#', home_images() + '#'))
    out.append('%%Vi(-,0,%d,320,%d,1)\n%%Lb(i,320,%d)\n' % (LIST_Y, 240 - LIST_Y, 240 - LIST_Y))
    title_big = 'and(%s,%%or(%s,%%and(%s,%s,%s)))' % (
        NOT_HOME, qj(QJ_BOTTOM, False), qj(QJ_ITEM, False), empty(lt(-1)), NO_HEADER)
    title_up = 'and(%s,%s,%s,%s,%s)' % (qj(QJ_ITEM), lt(-1), empty(lt(-2)),
                                         empty(CARD_ABOVE), NO_HEADER)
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
    out.append(cards(c))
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
    out.append(show_cover(c))

    for state, name in ((QJ_ITEM, 'an item is selected'),
                        (QJ_TOP, '"Jump to top" is selected'),
                        (QJ_BOTTOM, '"Jump to bottom" is selected')):
        out.append('#\n# Neighbours when %s\n' % name)
        for r, o in sorted(SHOW[state].items()):
            y, col = ROWS[r]
            # the resume card's place (B1-T58)
            extra = []
            if state == QJ_ITEM and o == -1:
                extra = [empty(CARD_ABOVE)]
            elif (state == QJ_ITEM and o > 0) or state == QJ_BOTTOM:
                extra = [empty(CARD)]
            # above the selection: not under a show page's header (B1-T60)
            if state == QJ_ITEM and r < 0:
                extra.append(NO_HEADER)
            out.append(''.join(row(c, state, o, y, c[col], False, extra)))
        # the rows under the card, moved down
        if state == QJ_ITEM:
            for r in (1, 2):
                y, col = ROWS[r]
                out.append(''.join(row(c, state, r, y + CARD_SHIFT, c[col], False,
                                       [CARD])))
        if state == QJ_BOTTOM:
            out.append(''.join(row(c, state, 1, CARD_BOTTOM_Y + CARD_H + 6, c['fg'],
                                   False, [CARD])))

    out.append('#\n# The jump buttons: selected in the middle, or "Jump to top"\n'
               '# under the last item\n')
    out += [tb[1], bb[1], jn[1], jf[1]]
    out.append('#\n# The list title, large, above the first item; one item down\n'
               '# it has moved up a row. It doesn\'t scroll: see the selected item.\n')
    for y, cond in ((TITLE_Y, title_big), (TITLE_UP_Y, title_up)):
        out.append('%%Vl(i,%d,%d,%d,29,6)%%Vb(%s)%%Vf(%s)\n%%?%s<%%Lt>\n'
                   % (TEXT_X, y - LIST_Y, W - (TEXT_X - X), c['bg'], c['fg'], cond))
    out.append(show_header(c))
    out.append(home(c))
    num, text, detail = row(c, QJ_ITEM, 0, MID_Y, ACC, True, [empty(CARD)])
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

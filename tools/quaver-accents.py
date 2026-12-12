#!/usr/bin/env python3
# Quaver accent colours (Appearance > Colours): the palette, and the theme
# variants for the accents.
#
# Every theme has an accent baked in (skin colours, the list selector in its
# .cfg, bitmaps). Swatch 1, "original", is the theme's own accent: it uses the
# existing themes quaver-<style>-<mode>, so the defaults don't change. Every
# other swatch is a theme variant quaver-<style>-<mode>-<accent>:
#   wps/quaver-<style>-<mode>-<accent>.320x240x16.{sbs,wps}
#   wps/quaver-<style>-<mode>-<accent>/   only the bitmaps the accent changes
#   wps/WPSLIST                           the variant's .cfg (selector colours)
# A bitmap the accent doesn't change is loaded from the base theme's folder
# by its absolute path (/.rockbox/wps/quaver-<style>-<mode>/<file>.bmp), so
# the zip holds it once (wps/wpsbuild.pl skips absolute paths).
#
# Ink is the colour of text and marks drawn ON the accent (Line's selector
# text and chevron, Tiles' section text and icon, Orbit's selected node):
# the theme's white or near-black, whichever contrasts more with the accent.
# That rule reproduces every theme's original ink.
#
# Who draws what (run in this order; tools/quaver-accents.sh runs them all):
#   tools/quaver-theme-bitmaps.sh   Line/Tiles bitmaps, base and variants
#   tools/quaver-art-corners.py     art corners, the Tiles no-art tile
#   tools/quaver-orbit-rings.sh     Orbit: skins and bitmaps, base and variants
#   tools/quaver-accents.py         Line/Tiles variant skins (from the base
#                                   skins), links to shared bitmaps, WPSLIST,
#                                   the swatch table in apps/quaver.h
#
# Usage: tools/quaver-accents.py            generate (see above)
#        tools/quaver-accents.py report     contrast table (Markdown)
#        tools/quaver-accents.py shell      "style mode accent colour ink" lines
#                                           for the shell generators
# Python 3 standard library only, so a re-run is byte-identical.
# SPDX-License-Identifier: GPL-2.0-or-later
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
WPS = os.path.join(ROOT, 'wps')

STYLES = ('line', 'orbit', 'tiles')
MODES = ('light', 'dark')

# Swatches 2-6, cfg value: (label, light-mode value, dark-mode value).
# Light-mode values are deep (white ink, at least 4.5:1 against every
# theme's light page); dark-mode values are bright (dark ink, at least
# 4.5:1 against every dark page). Order = the Colours list and the cfg.
SWATCHES = [
    ('original', 'Original', None, None),   # the theme's own accent
    ('red',      'Red',      'C8102E', 'FF6B6B'),
    ('amber',    'Amber',    'A15C00', 'FFB224'),
    ('green',    'Green',    '13773A', '3DD37A'),
    ('violet',   'Violet',   '7A3FE0', 'B197FC'),
    ('pink',     'Pink',     'C0267A', 'FF7EB6'),
]
ACCENTS = [s[0] for s in SWATCHES]

# Per theme and mode: the page colour, the original accent and its ink, and
# the theme's near-black ink (white is FFFFFF everywhere). Values as in the
# themes' own generators (quaver-theme-bitmaps.sh, quaver-orbit-rings.py).
THEMES = {
    'line':  {'light': dict(bg='F4F4F1', acc='FF6A2B', ink='111111'),
              'dark':  dict(bg='0F0F10', acc='FF6A2B', ink='111111'),
              'black': '111111'},
    'tiles': {'light': dict(bg='F6F5F2', acc='3D5AFE', ink='FFFFFF'),
              'dark':  dict(bg='101010', acc='3D5AFE', ink='FFFFFF'),
              'black': '111111'},
    'orbit': {'light': dict(bg='EEF0F3', acc='0A7F6B', ink='FFFFFF'),
              'dark':  dict(bg='0B0C10', acc='3BE3C4', ink='0D0E12'),
              'black': '0D0E12'},
}


def _lin(v):
    v /= 255.0
    return v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055) ** 2.4


def luminance(h):
    r, g, b = (int(h[i:i + 2], 16) for i in (0, 2, 4))
    return 0.2126 * _lin(r) + 0.7152 * _lin(g) + 0.0722 * _lin(b)


def contrast(a, b):
    x, y = sorted((luminance(a), luminance(b)), reverse=True)
    return (x + 0.05) / (y + 0.05)


def accent(style, mode, name):
    """(accent, ink) for a theme, mode and swatch name."""
    if name == 'original':
        t = THEMES[style][mode]
        return t['acc'], t['ink']
    i = ACCENTS.index(name)
    acc = SWATCHES[i][2] if mode == 'light' else SWATCHES[i][3]
    black = THEMES[style]['black']
    ink = max(('FFFFFF', black), key=lambda k: contrast(k, acc))
    return acc, ink


def variants():
    """(style, mode, accent name) of every generated variant."""
    return [(s, m, a) for s in STYLES for m in MODES for a in ACCENTS[1:]]


def name(style, mode, acc):
    return 'quaver-%s-%s' % (style, mode) + ('' if acc == 'original' else '-' + acc)


# ------------------------------------------------------------ the checks

def check_palette():
    for style in STYLES:
        for mode in MODES:
            bg = THEMES[style][mode]['bg']
            for a in ACCENTS:
                acc, ink = accent(style, mode, a)
                if a == 'original':
                    if ink != THEMES[style][mode]['ink']:
                        sys.exit('%s %s: the ink rule gives %s, not the original %s'
                                 % (style, mode, ink, THEMES[style][mode]['ink']))
                    continue
                for what, c in (('ink', ink), ('page', bg)):
                    if contrast(acc, c) < 4.5:
                        sys.exit('%s %s %s: %.2f:1 against the %s, below 4.5'
                                 % (style, mode, a, contrast(acc, c), what))


def report():
    print('| Swatch | Mode | Accent | Ink | Ink on accent | Line page | Tiles page | Orbit page |')
    print('|---|---|---|---|---|---|---|---|')
    for a, label, _, _ in SWATCHES:
        for mode in MODES:
            if a == 'original':
                cells = []
                for s in ('line', 'tiles', 'orbit'):
                    acc, ink = accent(s, mode, a)
                    cells.append('%s %s/%s %.2f, page %.2f' % (
                        s.title(), acc, ink, contrast(acc, ink),
                        contrast(acc, THEMES[s][mode]['bg'])))
                print('| %s | %s | (per theme) | | %s | | | |' % (label, mode, '; '.join(cells)))
                continue
            acc, ink = accent('line', mode, a)
            pages = ' | '.join('%.2f' % contrast(acc, THEMES[s][mode]['bg'])
                               for s in ('line', 'tiles', 'orbit'))
            print('| %s | %s | `%s` | `%s` | %.2f | %s |' % (
                label, mode, acc, ink, contrast(acc, ink), pages))


# ------------------------------------------------------ the theme files

def line_tiles_skin(style, mode, a, text):
    """A Line/Tiles variant skin from the base skin: the accent, and the
    ink right after it (%Vg(acc,acc,ink) in Line, %Vb(acc)%Vf(ink) in Tiles)."""
    base_acc, base_ink = accent(style, mode, 'original')
    acc, ink = accent(style, mode, a)
    t = text
    t = t.replace('%%Vg(%s,%s,%s)' % (base_acc, base_acc, base_ink),
                  '%%Vg(%s,%s,%s)' % (acc, acc, ink))
    t = t.replace('%%Vb(%s)%%Vf(%s)' % (base_acc, base_ink), '%%Vb(%s)%%Vf(%s)' % (acc, ink))
    if base_acc in t:
        sys.exit('%s %s: the accent %s is used in a way this tool does not know'
                 % (style, mode, base_acc))
    t = re.sub(r'(# Quaver \w+ \w+)', r'\1 (%s accent, tools/quaver-accents.py)' % a, t, count=1)
    return t


XL = re.compile(r'(%xl\([^,]+,)([^,)]+\.bmp)([,)])')


def link(style, mode, a):
    """Point the variant skins' bitmaps at the base theme's folder unless the
    variant has its own copy, and drop own copies identical to the base's."""
    base, var = name(style, mode, 'original'), name(style, mode, a)
    bdir, vdir = os.path.join(WPS, base), os.path.join(WPS, var)
    if os.path.isdir(vdir):
        for f in sorted(os.listdir(vdir)):
            b = os.path.join(bdir, f)
            if os.path.exists(b) and open(b, 'rb').read() == open(os.path.join(vdir, f), 'rb').read():
                os.remove(os.path.join(vdir, f))
        if not os.listdir(vdir):
            os.rmdir(vdir)

    def fix(m):
        f = m.group(2)
        if f.startswith('/'):
            return m.group(0)
        if os.path.exists(os.path.join(vdir, f)):
            return m.group(0)
        if not os.path.exists(os.path.join(bdir, f)):
            sys.exit('%s: %s is in neither %s/ nor %s/' % (var, f, var, base))
        return m.group(1) + '/.rockbox/wps/%s/%s' % (base, f) + m.group(3)

    for ext in ('sbs', 'wps'):
        p = os.path.join(WPS, '%s.320x240x16.%s' % (var, ext))
        with open(p) as fh:
            t = fh.read()
        t2 = XL.sub(fix, t)
        if t2 != t:
            with open(p, 'w') as fh:
                fh.write(t2)


BEGIN = '# BEGIN quaver accents (tools/quaver-accents.py)\n'
END = '# END quaver accents\n'


def wpslist():
    p = os.path.join(WPS, 'WPSLIST')
    with open(p) as fh:
        text = fh.read()
    if BEGIN in text:
        text = text[:text.index(BEGIN)] + text[text.index(END) + len(END):]
    out = [BEGIN]
    for style, mode, a in variants():
        base = name(style, mode, 'original')
        m = re.search(r'<theme>\nName: %s\n.*?</theme>\n' % re.escape(base), text, re.S)
        if not m:
            sys.exit('WPSLIST has no %s' % base)
        e = m.group(0).replace('Name: %s\n' % base, 'Name: %s\n' % name(style, mode, a))
        e = e.replace(': %s.320x240x16.' % base, ': %s.320x240x16.' % name(style, mode, a))
        base_acc, base_ink = accent(style, mode, 'original')
        acc, ink = accent(style, mode, a)
        sel = re.search(r'line selector start color: (\w+)', e).group(1)
        if sel.upper() == base_acc:   # Line, Tiles: the selector is the accent
            e = re.sub(r'(line selector (start|end) color: )\w+', r'\g<1>' + acc, e)
            e = re.sub(r'(line selector text color: )\w+', r'\g<1>' + ink, e)
        out.append(e + '\n')
    out.append(END)
    # the block goes at the end, after the last theme
    text = text.rstrip('\n') + '\n\n' + ''.join(out)
    with open(p, 'w') as fh:
        fh.write(text)


HBEGIN = '/* BEGIN quaver accents (tools/quaver-accents.py) */\n'
HEND = '/* END quaver accents */\n'


def header():
    """The swatch names and enum in apps/quaver.h."""
    p = os.path.join(ROOT, 'apps', 'quaver.h')
    with open(p) as fh:
        text = fh.read()
    s = [HBEGIN,
         '#define QUAVER_ACCENTS "%s" /* cfg values, enum order */\n' % ','.join(ACCENTS),
         'enum quaver_accent {\n']
    s += ['    QUAVER_ACCENT_%s,\n' % a.upper() for a in ACCENTS]
    s += ['    QUAVER_ACCENT_COUNT\n', '};\n',
          '#define QUAVER_ACCENT_NAMES { %s }\n' % ', '.join('"%s"' % a for a in ACCENTS),
          HEND]
    block = ''.join(s)
    if HBEGIN not in text:
        sys.exit('apps/quaver.h has no "%s" marker' % HBEGIN.strip())
    text = text[:text.index(HBEGIN)] + block + text[text.index(HEND) + len(HEND):]
    with open(p, 'w') as fh:
        fh.write(text)


def generate():
    check_palette()
    for style, mode, a in variants():
        if style == 'orbit':
            continue   # tools/quaver-orbit-rings.py writes Orbit's skins
        for ext in ('sbs', 'wps'):
            src = os.path.join(WPS, '%s.320x240x16.%s' % (name(style, mode, 'original'), ext))
            with open(src) as fh:
                t = line_tiles_skin(style, mode, a, fh.read())
            with open(os.path.join(WPS, '%s.320x240x16.%s' % (name(style, mode, a), ext)), 'w') as fh:
                fh.write(t)
    for style, mode, a in variants():
        link(style, mode, a)
    wpslist()
    header()
    print('%d variants: %s' % (len(variants()), ', '.join(ACCENTS[1:])))


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else ''
    if cmd == 'report':
        report()
    elif cmd == 'shell':
        check_palette()
        for style, mode, a in variants():
            acc, ink = accent(style, mode, a)
            print(style, mode, a, '#' + acc, '#' + ink)
    elif cmd == '':
        generate()
    else:
        sys.exit(__doc__ if __doc__ else 'usage: tools/quaver-accents.py [report|shell]')


if __name__ == '__main__':
    main()

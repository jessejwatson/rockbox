#!/bin/sh
# Quaver: rebuild the Inter .fnt files in fonts/ with tools/convttf.c.
# Needs a C compiler, FreeType (pkg-config freetype2) and the Inter OTF
# files (Debian/Ubuntu: fonts-inter, macOS: brew install --cask font-inter).
# The Line capitals and Tiles tabular-digit fonts also need python3 with fontTools
# (Debian/Ubuntu: python3-fonttools, or pip install fonttools).
#
# Usage: tools/quaver-fonts.sh [inter-font-dir]
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
INTER=${1:-/usr/share/fonts/opentype/inter}
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# shellcheck disable=SC2046
cc -O2 -o "$TMP/convttf" "$ROOT/tools/convttf.c" $(pkg-config --cflags --libs freetype2)

# -p: pixel size, -l 8250: up to U+203A (Latin, Greek, Cyrillic, punctuation)
# Output names use the line height, as Rockbox fonts do.
mk() { # size weight name [convttf options]
    src="$INTER/Inter-$2.otf"
    [ -f "$TMP/Inter-$2.otf" ] && src="$TMP/Inter-$2.otf"
    # $4 replaces the default -l 8250 (Latin, Greek, Cyrillic, punctuation)
    "$TMP/convttf" -p "$1" ${4:--l 8250} -o "$ROOT/fonts/$3.fnt" "$src" >/dev/null
    echo "fonts/$3.fnt"
}

# Line theme header: Inter Medium with every lowercase letter mapped to its
# capital, so list titles from the firmware ("Music") show as "MUSIC" (the
# skin language can't change case). Written as Inter-MediumCaps.otf.
python3 -I - "$INTER/Inter-Medium.otf" "$TMP/Inter-MediumCaps.otf" <<'PY'
import sys
from fontTools.ttLib import TTFont
f = TTFont(sys.argv[1])
for t in f["cmap"].tables:
    if t.isUnicode():
        m = t.cmap
        for cp in list(m):
            u = chr(cp).upper()
            if len(u) == 1 and ord(u) != cp and ord(u) in m:
                m[cp] = m[ord(u)]
f.save(sys.argv[2])
PY

# Tiles' Now Playing time: Inter SemiBold with tabular (equal-width) digits,
# so the length after the elapsed time doesn't move as the seconds tick.
# Written as Inter-SemiBoldTab.otf.
python3 -I - "$INTER/Inter-SemiBold.otf" "$TMP/Inter-SemiBoldTab.otf" <<'PY'
import sys
from fontTools.ttLib import TTFont
f = TTFont(sys.argv[1])
names = ["zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"]
for t in f["cmap"].tables:
    if t.isUnicode():
        for i, n in enumerate(names):
            t.cmap[0x30 + i] = n + ".tf"
f.save(sys.argv[2])
PY
mk 14 Regular  15-Inter           # secondary text, status bar
mk 18 Regular  19-Inter           # lists (UI font)
mk 24 SemiBold 25-Inter-SemiBold  # titles (Now Playing)
# Line theme (sizes are the design's x1.23, from its 260 px screen to 320 px)
mk 12 MediumCaps 13-Inter-MediumCaps "-c 1 -l 8250"  # header: section title, clock (tracked)
mk 16 Regular    17-Inter                    # Now Playing artist
mk 22 SemiBold   23-Inter-SemiBold           # Now Playing title
# Tiles theme
mk 28 Bold       29-Inter-Bold               # tile names, Now Playing title
mk 62 SemiBoldTab 64-Inter-SemiBold-Digits "-s 32 -l 58"  # Now Playing time: space to colon, tabular
# Fast-spin jump letter (apps/quaver.c): space to Z only, which covers '#', the
# digits and the capitals (the firmware capitalises the letter). Shipped by
# tools/buildzip.pl, since no theme names it.
mk 46 SemiBold   48-Inter-SemiBold-Caps "-s 32 -l 90"

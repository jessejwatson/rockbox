#!/bin/sh
# Quaver: rebuild the Inter .fnt files in fonts/ with tools/convttf.c.
# Needs a C compiler, FreeType (pkg-config freetype2) and the Inter OTF
# files (Debian/Ubuntu: fonts-inter, macOS: brew install --cask font-inter).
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
mk() { # size weight name
    "$TMP/convttf" -p "$1" -l 8250 -o "$ROOT/fonts/$3.fnt" "$INTER/Inter-$2.otf" >/dev/null
    echo "fonts/$3.fnt"
}
mk 14 Regular  15-Inter           # secondary text, status bar
mk 18 Regular  19-Inter           # lists (UI font)
mk 24 SemiBold 25-Inter-SemiBold  # titles (Now Playing)

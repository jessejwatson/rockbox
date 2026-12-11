#!/bin/sh
# Quaver: draw the theme bitmaps in wps/quaver-{light,dark}/ with ImageMagick.
#   playstate.bmp  12x36 strip: stop, play, pause (32-bit with alpha)
#   noart.bmp      144x144 fallback album art: accent tile with a quaver note
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
IM=$(command -v magick || command -v convert)

mk() { # mode fg accent tile-glyph
    d="$ROOT/wps/quaver-$1"
    mkdir -p "$d"
    "$IM" -size 12x36 xc:none -fill "$2" \
        -draw "rectangle 2,2 9,9" \
        -draw "polygon 3,13 3,22 10,17.5" \
        -draw "rectangle 2,26 4,33" -draw "rectangle 7,26 9,33" \
        "BMP:$d/playstate.bmp"
    "$IM" -size 144x144 "xc:$3" -fill "$4" \
        -draw "ellipse 60,100 17,12 0,360" \
        -draw "rectangle 70,36 77,100" \
        -draw "polygon 77,36 77,52 100,70 102,60 96,50" \
        -type truecolor "BMP3:$d/noart.bmp"
    echo "wps/quaver-$1/"
}
mk light "#6E6E73" "#2F6FEB" "#F7F7F5"
mk dark  "#9A9AA0" "#5B8CFF" "#111113"

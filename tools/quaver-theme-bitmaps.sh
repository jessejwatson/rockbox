#!/bin/sh
# Quaver: draw the theme bitmaps in wps/quaver-<style>-<mode>/ with ImageMagick,
# for all six themes (style = line|orbit|tiles, mode = light|dark):
#   playstate.bmp  12x36 strip: stop, play, pause (32-bit with alpha)
#   noart.bmp      144x144 fallback album art: accent tile with a quaver note
# Orbit and Tiles are placeholders that reuse the Line skins, so for now they
# get the Line bitmaps (wpsbuild.pl copies bitmaps from wps/<theme name>/, so
# every theme needs its own folder). Give a style its own drawing in draw().
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
IM=$(command -v magick || command -v convert)

line() { # dir fg accent tile-glyph
    "$IM" -size 12x36 xc:none -fill "$2" \
        -draw "rectangle 2,2 9,9" \
        -draw "polygon 3,13 3,22 10,17.5" \
        -draw "rectangle 2,26 4,33" -draw "rectangle 7,26 9,33" \
        "BMP:$1/playstate.bmp"
    "$IM" -size 144x144 "xc:$3" -fill "$4" \
        -draw "ellipse 60,100 17,12 0,360" \
        -draw "rectangle 70,36 77,100" \
        -draw "polygon 77,36 77,52 100,70 102,60 96,50" \
        -type truecolor "BMP3:$1/noart.bmp"
}

draw() { # style mode dir
    case "$1-$2" in
        *-light) line "$3" "#6E6E73" "#2F6FEB" "#F7F7F5" ;;   # Line colours (placeholders too)
        *-dark)  line "$3" "#9A9AA0" "#5B8CFF" "#111113" ;;
    esac
}

for style in line orbit tiles; do
    for mode in light dark; do
        d="$ROOT/wps/quaver-$style-$mode"
        mkdir -p "$d"
        draw "$style" "$mode" "$d"
        echo "wps/quaver-$style-$mode/"
    done
done

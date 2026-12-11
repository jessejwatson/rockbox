#!/bin/sh
# Quaver: draw the theme bitmaps in wps/quaver-<style>-<mode>/ for all six
# themes (style = line|orbit|tiles, mode = light|dark). wpsbuild.pl copies
# bitmaps from wps/<theme name>/, so every theme needs its own folder; Orbit
# and Tiles are placeholders that reuse the Line skins, so for now they get
# the Line bitmaps. Give a style its own drawing in draw().
#
# Line (docs/quaver/design-concepts/Main.dc.html): shapes come from the
# design's SVG, scaled from its 260 px screen to the H2's 320 px width (x1.23):
#   select.bmp   296x34  list highlight: accent, radius 10, chevron in #111111
#   noart.bmp    116x116 fallback album art: the design's accent tile, radius 7
#   battery.bmp  26x13   battery outline (the level is a %bl bar inside it)
#   modes.bmp    16x32   shuffle, repeat icons (secondary text colour)
#
# Needs ImageMagick (magick or convert) and rsvg-convert (librsvg2-bin,
# macOS: brew install librsvg).
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
IM=$(command -v magick || command -v convert)

svg() { # out.bmp width height svg-body
    printf '<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s">%s</svg>' "$2" "$3" "$4" |
        rsvg-convert -f png | "$IM" png:- -define bmp:format=bmp4 "BMP:$1"
}

line() { # dir mute
    a="#FF6A2B" k="#111111"
    svg "$1/select.bmp" 296 34 "<rect width='296' height='34' rx='10' fill='$a'/>\
<path d='M276 9.5 282.5 17 276 24.5' fill='none' stroke='$k' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'/>"
    svg "$1/noart.bmp" 116 116 "<rect width='116' height='116' rx='7' fill='$a'/>\
<circle cx='88.2' cy='58' r='37.1' fill='$k'/><rect x='13.9' y='97.4' width='88.2' height='2.3' fill='$k'/>"
    svg "$1/battery.bmp" 26 13 "<g transform='scale(1.18)'><rect x='0.5' y='0.5' width='18' height='10' rx='2.5' fill='none' stroke='$2'/>\
<rect x='19.5' y='3.5' width='2' height='4' rx='1' fill='$2'/></g>"
    svg "$1/modes.bmp" 16 32 "<g fill='none' stroke='$2' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'>\
<svg width='16' height='16' viewBox='0 0 24 24'><path d='M16 3h5v5M4 20 21 3M21 16v5h-5M15 15l6 6M4 4l5 5'/></svg>\
<svg y='16' width='16' height='16' viewBox='0 0 24 24'><path d='m17 2 4 4-4 4'/><path d='M3 11V10a4 4 0 0 1 4-4h14'/>\
<path d='m7 22-4-4 4-4'/><path d='M21 13v1a4 4 0 0 1-4 4H3'/></svg></g>"
}

draw() { # style mode dir
    case "$1-$2" in
        *-light) line "$3" "#66665F" ;;   # Line (placeholders too)
        *-dark)  line "$3" "#9A9A94" ;;
    esac
}

for style in line orbit tiles; do
    for mode in light dark; do
        d="$ROOT/wps/quaver-$style-$mode"
        rm -f "$d"/*.bmp
        mkdir -p "$d"
        draw "$style" "$mode" "$d"
        echo "wps/quaver-$style-$mode/"
    done
done

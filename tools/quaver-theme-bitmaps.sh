#!/bin/sh
# Quaver: draw the theme bitmaps in wps/quaver-<style>-<mode>/ for the Line
# and Tiles themes (style = line|tiles, mode = light|dark). wpsbuild.pl copies
# bitmaps from wps/<theme name>/, so every theme needs its own folder. Give a
# style its own drawing in draw(). Orbit's bitmaps come from
# tools/quaver-orbit-rings.sh (this script would delete them: rm -f *.bmp).
#
# Accent variants (tools/quaver-accents.py): every bitmap again, with the
# swatch's accent and ink, into wps/quaver-<style>-<mode>-<accent>/.
# tools/quaver-accents.py then deletes the ones identical to the base theme's
# (the variant's skins load those from the base folder).
#
# Line (docs/quaver/design-concepts/Main.dc.html): shapes come from the
# design's SVG, scaled from its 260 px screen to the H2's 320 px width (x1.23):
#   select.bmp   296x34  list highlight: accent, radius 10, chevron in the ink
#   noart.bmp    78x78   fallback album art: the design's accent tile (its
#                        116 px drawing scaled to Now Playing's 78 px art), radius 7
# (accent #FF6A2B and ink #111111 unless a variant says otherwise)
#   battery.bmp  26x13   battery outline (the level is a %bl bar inside it)
# Now Playing (B1-T28, the Tiles player in Line's look):
#   segon.bmp, segoff.bmp  276x10  20 segments (10x10, radius 2.5, 4 px gap):
#                filled in the accent, empty in the divider; progress and volume
#   like.bmp     16x32   x2  heart: filled in the accent (liked), outline in the
#                            secondary colour (not)
#   shuffle.bmp  16x32   x2  shuffle: accent (on), secondary (off)
#   repeat.bmp   16x80   x5  repeat: off (secondary), all, one (a loop and a 1),
#                            shuffle (the shuffle arrows), A-B (two bars and an
#                            arrow), the last four in the accent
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

# Line's icons, 24-unit paths drawn at 16 px with a 2-unit stroke
I_SHUF="<path d='M16 3h5v5M4 20 21 3M21 16v5h-5M15 15l6 6M4 4l5 5'/>"
I_REP="<path d='m17 2 4 4-4 4'/><path d='M3 11V10a4 4 0 0 1 4-4h14'/><path d='m7 22-4-4 4-4'/><path d='M21 13v1a4 4 0 0 1-4 4H3'/>"
I_REP1="$I_REP<path d='M11 10h1v4'/>"
I_AB="<path d='M4 5v14M20 5v14M8 12h8M13 9l3 3-3 3'/>"
I_HEART="<path d='M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z'/>"
icons() { # out.bmp "colour fill body" ...: one 16 px frame each, top to bottom
    out=$1; shift
    body="" y=0
    for f in "$@"; do
        c=${f%%|*}; rest=${f#*|}; fill=${rest%%|*}; b=${rest#*|}
        body="$body<svg y='$y' width='16' height='16' viewBox='0 0 24 24'><g fill='$fill' stroke='$c' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'>$b</g></svg>"
        y=$((y + 16))
    done
    svg "$out" 16 "$y" "$body"
}

line() { # dir mute divider [accent ink]
    a=${4:-#FF6A2B} k=${5:-#111111}
    svg "$1/select.bmp" 296 34 "<rect width='296' height='34' rx='10' fill='$a'/>\
<path d='M276 9.5 282.5 17 276 24.5' fill='none' stroke='$k' stroke-width='2.2' stroke-linecap='round' stroke-linejoin='round'/>"
    svg "$1/noart.bmp" 78 78 "<rect width='78' height='78' rx='7' fill='$a'/><g transform='scale(0.672414)'>\
<circle cx='88.2' cy='58' r='37.1' fill='$k'/><rect x='13.9' y='97.4' width='88.2' height='2.3' fill='$k'/></g>"
    svg "$1/battery.bmp" 26 13 "<g transform='scale(1.18)'><rect x='0.5' y='0.5' width='18' height='10' rx='2.5' fill='none' stroke='$2'/>\
<rect x='19.5' y='3.5' width='2' height='4' rx='1' fill='$2'/></g>"
    on="" off=""
    for i in $(seq 0 19); do
        x=$((i * 14))
        on="$on<rect x='$x' width='10' height='10' rx='2.5' fill='$a'/>"
        off="$off<rect x='$x' width='10' height='10' rx='2.5' fill='$3'/>"
    done
    svg "$1/segon.bmp" 276 10 "$on"
    svg "$1/segoff.bmp" 276 10 "$off"
    icons "$1/like.bmp" "$a|$a|$I_HEART" "$2|none|$I_HEART"
    icons "$1/shuffle.bmp" "$a|none|$I_SHUF" "$2|none|$I_SHUF"
    icons "$1/repeat.bmp" "$2|none|$I_REP" "$a|none|$I_REP" "$a|none|$I_REP1" "$a|none|$I_SHUF" "$a|none|$I_AB"
}

# Tiles (docs/quaver/design-concepts/Tiles.dc.html): one big tile at a time,
# coloured by section. The strips hold one subimage per section colour, in
# this order: a Albums/Music #3D5AFE, b Artists #FF7A1A, c Songs #1DB36B
# (all three from the design), d Playlists #E5427E (added), e anything else
# (surface; the active one gets the design's 2 px outline).
#   tile.bmp    176x176 x5   active tile, radius 21
#   peekl.bmp    40x146 x5   right edge of the previous tile, peeking in
#   peekr.bmp    40x146 x5   left edge of the next tile
#   icons.bmp    32x32  x4   section icons in white (disc, person, note, list);
#                            the first in the accent's ink
#   segon.bmp, segoff.bmp  276x10  20-segment progress, filled and empty
#   posbar.bmp, postrack.bmp  48x6  list position bar (text colour) on its
#                track (divider), under the tile
#   dot.bmp      10x10       section dot on Now Playing
#   battery.bmp  26x13       battery outline (secondary colour)
TILE_ACCENT="#3D5AFE"   # the first section colour is the accent
TILE_COLOURS="#FF7A1A #1DB36B #E5427E"
# m565 #RRGGBB: the colour to put in a bitmap so that it shows exactly like
# the same colour in a skin's %Vb(). The bitmap loader rounds to RGB565 as
# (31*v + v/8 + 127) / 256 but colour tags truncate (v / 8), so a bitmap tile
# under a text viewport of "the same" colour can differ by a step and show
# a box. (Green 1DB36B and the surfaces do.)
m565() {
    echo "$1" | awk '{
        out = "#"
        for (i = 0; i < 3; i++) {
            v = 0
            for (k = 1; k <= 2; k++)
                v = v * 16 + index("0123456789ABCDEF", toupper(substr($1, 1 + i * 2 + k, 1))) - 1
            m = (i == 1) ? 63 : 31; d = (i == 1) ? 4 : 8; want = int(v / d)
            best = v; bd = 256
            for (c = 0; c < 256; c++)
                if (int((m * c + int(c / d) + 127) / 256) == want) {
                    dist = (c > v) ? c - v : v - c
                    if (dist < bd) { bd = dist; best = c }
                }
            out = out sprintf("%02X", best)
        }
        print out
    }'
}
strip() { # out.bmp: renders the SVG on stdin
    rsvg-convert -f png | "$IM" png:- -define bmp:format=bmp4 "BMP:$1"
}
tiles() { # dir fg surface mute divider [accent ink]
    acc=${6:-$TILE_ACCENT} ink=${7:-#FFFFFF}
    n=0 t="" l="" r=""
    for c in $acc $TILE_COLOURS $3; do
        c=$(m565 "$c")
        y=$((n * 176)) py=$((n * 146))
        t="$t<rect y='$y' width='176' height='176' rx='21' fill='$c'/>"
        l="$l<rect x='-106' y='$py' width='146' height='146' rx='19' fill='$c'/>"
        r="$r<rect y='$py' width='146' height='146' rx='19' fill='$c'/>"
        n=$((n + 1))
    done
    t="$t<rect x='1.25' y='705.25' width='173.5' height='173.5' rx='19.75' fill='none' stroke='$2' stroke-width='2.5'/>"
    printf "<svg xmlns='http://www.w3.org/2000/svg' width='176' height='880'>%s</svg>" "$t" | strip "$1/tile.bmp"
    printf "<svg xmlns='http://www.w3.org/2000/svg' width='40' height='730'>%s</svg>" "$l" | strip "$1/peekl.bmp"
    printf "<svg xmlns='http://www.w3.org/2000/svg' width='40' height='730'>%s</svg>" "$r" | strip "$1/peekr.bmp"
    svg "$1/icons.bmp" 32 128 "<g fill='none' stroke='#FFFFFF' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'>\
<svg width='32' height='32' viewBox='0 0 24 24' stroke='$ink'><circle cx='12' cy='12' r='9'/><circle cx='12' cy='12' r='2.5'/></svg>\
<svg y='32' width='32' height='32' viewBox='0 0 24 24'><circle cx='12' cy='8' r='4'/><path d='M4 21a8 8 0 0 1 16 0'/></svg>\
<svg y='64' width='32' height='32' viewBox='0 0 24 24'><path d='M9 18V5l11-2v13'/><circle cx='6' cy='18' r='3'/><circle cx='17' cy='16' r='3'/></svg>\
<svg y='96' width='32' height='32' viewBox='0 0 24 24'><path d='M4 6h16M4 12h16M4 18h10'/></svg></g>"
    on="" off=""
    for i in $(seq 0 19); do
        x=$((i * 14))
        on="$on<rect x='$x' width='10' height='10' rx='2.5' fill='$acc'/>"
        off="$off<rect x='$x' width='10' height='10' rx='2.5' fill='$3'/>"
    done
    svg "$1/segon.bmp" 276 10 "$on"
    svg "$1/segoff.bmp" 276 10 "$off"
    svg "$1/posbar.bmp" 48 6 "<rect width='48' height='6' rx='3' fill='$(m565 "$2")'/>"
    svg "$1/postrack.bmp" 48 6 "<rect width='48' height='6' rx='3' fill='$(m565 "$5")'/>"
    svg "$1/dot.bmp" 10 10 "<rect width='10' height='10' rx='2.5' fill='$acc'/>"
    svg "$1/battery.bmp" 26 13 "<g transform='scale(1.18)'><rect x='0.5' y='0.5' width='18' height='10' rx='2.5' fill='none' stroke='$4'/>\
<rect x='19.5' y='3.5' width='2' height='4' rx='1' fill='$4'/></g>"
}

draw() { # style mode dir [accent ink]
    case "$1-$2" in
        tiles-light) tiles "$3" "#141414" "#E7E5E0" "#66645F" "#D6D4CF" ${4:+"$4" "$5"} ;;
        tiles-dark)  tiles "$3" "#F5F5F2" "#232323" "#A3A19C" "#3A3A3A" ${4:+"$4" "$5"} ;;
        *-light) line "$3" "#66665F" "#DADAD4" ${4:+"$4" "$5"} ;;   # Line
        *-dark)  line "$3" "#9A9A94" "#2C2C2F" ${4:+"$4" "$5"} ;;
    esac
}

for style in line tiles; do
    for mode in light dark; do
        d="$ROOT/wps/quaver-$style-$mode"
        rm -f "$d"/*.bmp
        mkdir -p "$d"
        draw "$style" "$mode" "$d"
        echo "wps/quaver-$style-$mode/"
    done
done
python3 "$ROOT/tools/quaver-accents.py" shell | while read -r style mode accent acc ink; do
    case "$style" in line|tiles) ;; *) continue ;; esac
    d="$ROOT/wps/quaver-$style-$mode-$accent"
    rm -rf "$d"
    mkdir -p "$d"
    draw "$style" "$mode" "$d" "$acc" "$ink"
done
echo "wps/quaver-{line,tiles}-{light,dark}-<accent>/ (tools/quaver-accents.py keeps the ones that differ)"

#!/bin/sh
# Quaver: draw the theme bitmaps in wps/quaver-line-<mode>/ for the Line
# theme (mode = light|dark). wpsbuild.pl copies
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
#   noart.bmp    78x78   fallback album art: the design's accent tile (its
#                        116 px drawing scaled to Now Playing's 78 px art), radius 7
# (accent #FF6A2B and ink #111111 unless a variant says otherwise)
#   battery.bmp  26x13   battery outline (the level is a %bl bar inside it)
# Now Playing (B1-T28):
#   segon.bmp, segoff.bmp  276x10  20 segments (10x10, radius 2.5, 4 px gap):
#                filled in the accent, empty in the divider; progress and volume
#   like.bmp     16x32   x2  heart: filled in the accent (liked), outline in the
#                            secondary colour (not)
#   shuffle.bmp  16x32   x2  shuffle: accent (on), secondary (off)
#   repeat.bmp   16x80   x5  repeat: off (secondary), all, one (a loop and a 1),
#                            shuffle (the shuffle arrows), A-B (two bars and an
#                            arrow), the last four in the accent
# Lists (B1-T34):
#   jump.bmp     16x48   x3  the jump buttons' arrows: to top (secondary), to
#                            top (accent, selected), to bottom (accent, selected)
#   titles.bmp   24x768  x32 the list title's icon (%Li): the Tango 24 px strip
#                            as line art in the text colour, and the Daily
#                            Briefing's sun (tools/quaver-briefing-icon.py)
# Home (B1-T35):
#   frame.bmp    36x36   the card's and the rows' border, a 9-segment image
#                        (%x9, stretched to its viewport; radius 12): 1.5 px
#                        in the divider colour
#   framesel.bmp 36x36   the same, 3 px in the accent: the selected one
# Home's slide to Settings (B1-T51), neither in the accent:
#   row.bmp      288x42  a row's border (as frame.bmp at the row's size),
#                        filled with the page colour: the rows that slide
#                        under the card hide Settings behind them
#   rowsel.bmp   288x42  the selected row (KM-T06): as framesel.bmp at the
#                        row's size, in the accent
#   fade.bmp     288x18  the page colour, opaque at the top to clear at the
#                        bottom: drawn under the card's lower edge over the
#                        rows sliding under it
# Both use the page colour as the screen shows it (RGB565, 0F0F10 -> 080C10,
# F4F4F1 -> F7F7F7): the skin's %Vb colours are truncated to 565 and
# bitmaps rounded, so 0F0F10 itself would be a step lighter than the page.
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
I_TOP="<path d='M5 3h14M18 13l-6-6-6 6M12 7v14'/>"
I_BOTTOM="<path d='M12 17V3M6 11l6 6 6-6M19 21H5'/>"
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

line() { # dir mute divider text page [accent ink]
    a=${6:-#FF6A2B} k=${7:-#111111}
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
    icons "$1/jump.bmp" "$2|none|$I_TOP" "$a|none|$I_TOP" "$a|none|$I_BOTTOM"
    # Home (B1-T35): the border of the card and the rows, drawn by %x9 as a
    # 9-segment image stretched to its viewport: corners radius 12, a 12 px
    # edge and an empty middle. 1.5 px in the divider colour; 3 px in the
    # accent (selected)
    svg "$1/frame.bmp" 36 36 "<rect x='0.75' y='0.75' width='34.5' height='34.5' rx='12' fill='none' stroke='$3' stroke-width='1.5'/>"
    svg "$1/framesel.bmp" 36 36 "<rect x='1.5' y='1.5' width='33' height='33' rx='12' fill='none' stroke='$a' stroke-width='3'/>"
    # Home's slide (B1-T51): a row, filled; and the fade under the card
    svg "$1/row.bmp" 288 42 "<rect x='0.75' y='0.75' width='286.5' height='40.5' rx='12' fill='$5' stroke='$3' stroke-width='1.5'/>"
    # KM-T06: the selected row in a slide's frames, as framesel.bmp at the
    # row's size
    svg "$1/rowsel.bmp" 288 42 "<rect x='1.5' y='1.5' width='285' height='39' rx='12' fill='$5' stroke='$a' stroke-width='3'/>"
    svg "$1/fade.bmp" 288 18 "<defs><linearGradient id='f' x1='0' y1='0' x2='0' y2='1'>\
<stop offset='0' stop-color='$5' stop-opacity='1'/><stop offset='1' stop-color='$5' stop-opacity='0'/></linearGradient></defs>\
<rect width='288' height='18' fill='url(#f)'/>"
    # The list title's icon: the Tango 24 px strip as monochrome line art in
    # the text colour, as tools/quaver-icons.sh does at 16 px
    "$IM" "$ROOT/icons/tango_icons.24x24.bmp" -alpha on \
        -channel A -fx "a*min(1,(1-luma)*1.8)" +channel \
        -fill "$4" -colorize 100 -define bmp:format=bmp4 "BMP:$1/titles.bmp"
    python3 "$ROOT/tools/quaver-briefing-icon.py" "$1/titles.bmp" >/dev/null
}

draw() { # style mode dir [accent ink]
    case "$1-$2" in
        *-light) line "$3" "#66665F" "#DADAD4" "#121212" "#F7F7F7" ${4:+"$4" "$5"} ;;   # Line
        *-dark)  line "$3" "#9A9A94" "#2C2C2F" "#F2F2EE" "#080C10" ${4:+"$4" "$5"} ;;
    esac
}

for style in line; do
    for mode in light dark; do
        d="$ROOT/wps/quaver-$style-$mode"
        rm -f "$d"/*.bmp
        mkdir -p "$d"
        draw "$style" "$mode" "$d"
        echo "wps/quaver-$style-$mode/"
    done
done
python3 "$ROOT/tools/quaver-accents.py" shell | while read -r style mode accent acc ink; do
    [ "$style" = line ] || continue
    d="$ROOT/wps/quaver-$style-$mode-$accent"
    rm -rf "$d"
    mkdir -p "$d"
    draw "$style" "$mode" "$d" "$acc" "$ink"
done
echo "wps/quaver-line-{light,dark}-<accent>/ (tools/quaver-accents.py keeps the ones that differ)"

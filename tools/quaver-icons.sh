#!/bin/sh
# Quaver: build the monochrome 16 px Line icon strips (light and dark) from the
# Tango 16x16 strips (public domain) in icons/. The strips are 32-bit with
# an alpha channel. Dark strokes keep their alpha and light fills fade out
# (alpha * (1 - luma) * 1.8), then every pixel takes the theme's secondary
# text colour, so the icons become anti-aliased monochrome line art.
# Needs ImageMagick (convert or magick).
#
# Usage: tools/quaver-icons.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
IM=$(command -v magick || command -v convert)

tint() { # src dst colour
    "$IM" "$ROOT/icons/$1" -alpha on \
        -channel A -fx "a*min(1,(1-luma)*1.8)" +channel \
        -fill "$3" -colorize 100 "BMP:$ROOT/icons/$2"
    echo "icons/$2"
}

# Line icons, in Line's secondary text colour: icons/quaver_<style>_<mode>.16x16.bmp and quaver_<style>_viewers_<mode>.16x16.bmp
# (docs/quaver/DESIGN.md "Naming contract"). Orbit and Tiles reuse these until
# they get their own (wps/WPSLIST).
tint tango_icons.16x16.bmp         quaver_line_light.16x16.bmp         "#66665F"
tint tango_icons_viewers.16x16.bmp quaver_line_viewers_light.16x16.bmp "#66665F"
tint tango_icons.16x16.bmp         quaver_line_dark.16x16.bmp          "#9A9A94"
tint tango_icons_viewers.16x16.bmp quaver_line_viewers_dark.16x16.bmp  "#9A9A94"
# Tiles icons, in Tiles' secondary text colour (for screens that draw
# Rockbox's standard list, such as plugins; Tiles' own tiles use wps bitmaps)
tint tango_icons.16x16.bmp         quaver_tiles_light.16x16.bmp         "#66645F"
tint tango_icons_viewers.16x16.bmp quaver_tiles_viewers_light.16x16.bmp "#66645F"
tint tango_icons.16x16.bmp         quaver_tiles_dark.16x16.bmp          "#A3A19C"
tint tango_icons_viewers.16x16.bmp quaver_tiles_viewers_dark.16x16.bmp  "#A3A19C"

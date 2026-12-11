#!/bin/sh
# Quaver Orbit theme: build everything Orbit needs that is generated.
#   fonts/14-JetBrainsMono-Medium.fnt, 23-InterDisplay-SemiBold.fnt,
#   58-InterDisplay-Medium.fnt (digits only, the volume number)
#   icons/quaver_orbit_<mode>.16x16.bmp, quaver_orbit_viewers_<mode>.16x16.bmp
#   wps/quaver-orbit-<mode>.320x240x16.{sbs,wps} and wps/quaver-orbit-<mode>/
#     (tools/quaver-orbit-rings.py)
# Needs a C compiler, FreeType (pkg-config freetype2), ImageMagick, Python 3,
# Inter (fonts-inter) and JetBrains Mono (fonts-jetbrains-mono).
#
# Usage: tools/quaver-orbit-rings.sh [--no-fonts]
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
INTER=${INTER:-/usr/share/fonts/opentype/inter}
JBM=${JBM:-/usr/share/fonts/truetype/jetbrains-mono}
IM=$(command -v magick || command -v convert)

if [ "${1:-}" != "--no-fonts" ]; then
    TMP=$(mktemp -d)
    trap 'rm -rf "$TMP"' EXIT
    # shellcheck disable=SC2046
    cc -O2 -o "$TMP/convttf" "$ROOT/tools/convttf.c" $(pkg-config --cflags --libs freetype2)
    # Names use the line height, as Rockbox fonts do.
    "$TMP/convttf" -p 12 -l 8250 -o "$ROOT/fonts/14-JetBrainsMono-Medium.fnt" \
        "$JBM/JetBrainsMono-Medium.ttf" >/dev/null
    "$TMP/convttf" -p 22 -l 8250 -o "$ROOT/fonts/23-InterDisplay-SemiBold.fnt" \
        "$INTER/InterDisplay-SemiBold.otf" >/dev/null
    "$TMP/convttf" -p 56 -s 32 -l 57 -o "$ROOT/fonts/58-InterDisplay-Medium.fnt" \
        "$INTER/InterDisplay-Medium.otf" >/dev/null
    echo "fonts: 14-JetBrainsMono-Medium 23-InterDisplay-SemiBold 58-InterDisplay-Medium"
fi

# Icons: the Line line-art strips in Orbit's secondary colour
for m in light:#5B606B dark:#8E929C; do
    mode=${m%%:*} col=${m#*:}
    for s in "" viewers_; do
        "$IM" "$ROOT/icons/quaver_line_${s}light.16x16.bmp" -alpha on \
            -fill "$col" -colorize 100 "BMP:$ROOT/icons/quaver_orbit_${s}${mode}.16x16.bmp"
    done
done
echo "icons: quaver_orbit_{,viewers_}{light,dark}.16x16.bmp"

python3 "$ROOT/tools/quaver-orbit-rings.py"

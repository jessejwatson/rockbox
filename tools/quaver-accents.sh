#!/bin/sh
# Quaver: regenerate every theme and its accent variants (Appearance >
# Colours), in the order the generators need. See tools/quaver-accents.py.
# Fonts and icons are not rebuilt here (tools/quaver-orbit-rings.sh,
# tools/quaver-icons.sh): the accent doesn't change them.
# A re-run is byte-identical: check with git status after running it.
#
# Usage: tools/quaver-accents.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu
ROOT=$(cd "$(dirname "$0")/.." && pwd)
"$ROOT/tools/quaver-skins.sh"
python3 "$ROOT/tools/quaver-line-lists.py"
"$ROOT/tools/quaver-theme-bitmaps.sh"
python3 "$ROOT/tools/quaver-art-corners.py"
python3 "$ROOT/tools/quaver-orbit-rings.py"
python3 "$ROOT/tools/quaver-accents.py"

#!/bin/sh
# Quaver: generate the dark skins from the light ones by swapping colours.
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu
cd "$(dirname "$0")/../wps"
for ext in sbs wps; do
    sed -e 's/Quaver Light/Quaver Dark/' \
        -e 's/F7F7F5/111113/g' -e 's/1C1C1E/F2F2F4/g' \
        -e 's/6E6E73/9A9AA0/g' -e 's/2F6FEB/5B8CFF/g' \
        -e 's/E4E4E2/2A2A2E/g' \
        "quaver-light.320x240x16.$ext" > "quaver-dark.320x240x16.$ext"
    echo "wps/quaver-dark.320x240x16.$ext"
done

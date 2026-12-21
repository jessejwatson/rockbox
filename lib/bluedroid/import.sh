#!/bin/sh
# quaver (B-T03): re-import lib/bluedroid/idf from Espressif's ESP-IDF.
#
#   lib/bluedroid/import.sh ESP_IDF_DIR
#
# ESP_IDF_DIR: a checkout of https://github.com/espressif/esp-idf (the
# official repository, never a fork) at the pinned release below. Replaces
# idf/ with exactly the files in MANIFEST, unmodified, then applies
# patches/*.patch, our only changes, in order. To move to a newer release:
# check it out, change TAG and COMMIT, run this, fix what no longer applies
# or builds, and update MANIFEST (README says how) and README's version.
#
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

TAG=v6.1.1
COMMIT=051e4c4eb20346e043cdd47bc388fde75ff8af63

here=$(cd "$(dirname "$0")" && pwd)
src=${1:?usage: $0 ESP_IDF_DIR}

head=$(git -C "$src" rev-parse HEAD)
if [ "$head" != "$COMMIT" ]; then
    echo "error: $src is at $head, not $TAG ($COMMIT)" >&2
    exit 1
fi

rm -rf "$here/idf"
grep -v '^#' "$here/MANIFEST" | grep -v '^$' | while read -r f; do
    if [ ! -f "$src/$f" ]; then
        echo "error: $f isn't in $TAG" >&2
        exit 1
    fi
    mkdir -p "$here/idf/$(dirname "$f")"
    cp "$src/$f" "$here/idf/$f"
done
cp "$src/LICENSE" "$here/LICENSE"

for p in "$here"/patches/*.patch; do
    echo "applying $(basename "$p")"
    patch -s -d "$here/idf" -p1 < "$p"
done
echo "idf/: $(grep -cv '^#' "$here/MANIFEST") files from ESP-IDF $TAG"

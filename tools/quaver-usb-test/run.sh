#!/bin/sh
# Host test for apps/quaver_usb.c (UTL-T13): the USB status block reader
# against the sample shared with the companion (usb-status-sample.bin), and
# the FAT walk that finds the block's sector on FAT32 and FAT16 card images:
# with and without a partition offset, directories over several clusters,
# decoy names, a fragmented block and directory, and cards where the block is
# missing or the wrong size (the screen then shows "Connected").
# Needs a C compiler, mkfs.fat (dosfstools) and mtools.
# Usage: tools/quaver-usb-test/run.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -e
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export MTOOLS_SKIP_CHECK=1
cc -std=gnu99 -Wall -Wextra -Werror -O1 -o "$tmp/test" "$here/test.c"
"$tmp/test" sample "$here/usb-status-sample.bin"

: > "$tmp/empty"
head -c 512 /dev/zero > "$tmp/one"
head -c 4096 /dev/zero > "$tmp/block"
dd if="$here/usb-status-sample.bin" of="$tmp/block" conv=notrunc status=none

# A sparse card image with a FAT volume at a sector offset (FAT32 needs 65525
# clusters or more, like the firmware's own fat.c), the usual folders, and
# lots of long names in / and /.quaver so both span several clusters.
# Sets $o, the mtools image option. Args: image fat-type sectors-per-cluster
# offset size-MB
card() {
    truncate -s "$5"M "$1"
    mkfs.fat -F "$2" -s "$3" --offset "$4" -n QUAVER "$1" >/dev/null 2>&1
    o="-i $1@@$(($4 * 512))"
    mmd $o ::/.rockbox ::/.quaver ::/Music
    for i in $(seq 1 60); do mcopy $o "$tmp/empty" "::/Some long file name number $i.txt"; done
    for i in $(seq 1 40); do mcopy $o "$tmp/empty" "::/.quaver/a long state file number $i.json"; done
    mcopy $o "$tmp/empty" ::/.quaver/usb-status.bin.old
    mcopy $o "$tmp/empty" ::/usb-status.bin
    mmd $o ::/.quaver/usb-status.bin.d
}

# The usual card, in four shapes
plain() { # image fat-type sectors-per-cluster offset size-MB
    card "$@"
    mcopy $o "$tmp/block" ::/.quaver/usb-status.bin
    "$tmp/test" locate "$1" "$4" "$here/usb-status-sample.bin"
}
plain "$tmp/fat32.img" 32 1 0 64
plain "$tmp/fat32-part.img" 32 8 2048 400
plain "$tmp/fat16.img" 16 4 0 32
plain "$tmp/fat16-part.img" 16 2 63 32

# Fragmented: 512-byte clusters, the volume filled up except for holes of
# one cluster, so /.quaver's new clusters and the block's 8 are spread over
# the holes
frag() { # image fat-type offset size-MB
    card "$1" "$2" 1 "$3" "$4"
    for i in $(seq 1 40); do mcopy $o "$tmp/one" "::/f$i"; done
    free=$(mdir $o ::/ | sed -n 's/^ *\([0-9][0-9 ]*\) bytes free.*/\1/p' | tr -d ' ')
    truncate -s "$free" "$tmp/filler"
    mcopy $o "$tmp/filler" ::/filler
    for i in $(seq 1 2 40); do mdel $o "::/f$i"; done
    for i in $(seq 41 60); do mcopy $o "$tmp/empty" "::/.quaver/a long state file number $i.json"; done
    mcopy $o "$tmp/block" ::/.quaver/usb-status.bin
    chain=$(mshowfat $o ::/.quaver/usb-status.bin)
    runs=$(printf '%s' "$chain" | tr -cd '<' | wc -c)
    if [ "$runs" -lt 2 ]; then echo "not fragmented: $chain"; exit 1; fi
    echo "  $chain"
    dir=$(mshowfat $o ::/.quaver)
    runs=$(printf '%s' "$dir" | tr -cd '<' | wc -c)
    if [ "$runs" -lt 2 ]; then echo "directory not fragmented: $dir"; exit 1; fi
    echo "  $dir"
    "$tmp/test" locate "$1" "$3" "$here/usb-status-sample.bin"
}
frag "$tmp/fat32-frag.img" 32 2048 64
frag "$tmp/fat16-frag.img" 16 0 32

# No usable block: missing, or the wrong size
card "$tmp/missing.img" 32 1 0 64
"$tmp/test" absent "$tmp/missing.img" 0
card "$tmp/small.img" 16 4 0 32
mcopy $o "$tmp/one" ::/.quaver/usb-status.bin
"$tmp/test" absent "$tmp/small.img" 0
card "$tmp/noquaver.img" 32 1 0 64
mdeltree $o ::/.quaver
"$tmp/test" absent "$tmp/noquaver.img" 0
echo "all ok"

#!/bin/sh
# Host test for part 1 of apps/quaver_mixes.c (SM-T02): mixes.cfg's lines,
# escaping and parsing. Needs a C compiler.
# Usage: tools/quaver-mixes-test/run.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -e
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# the layers' most, from the contract (it may change once measured)
layers=$(sed -n 's/^#define QUAVER_MIX_MAX_LAYERS *\([0-9]*\).*/\1/p' "$here/../../apps/quaver.h")
[ -n "$layers" ] || { echo "QUAVER_MIX_MAX_LAYERS not found in apps/quaver.h"; exit 1; }
cc -DQUAVER_MIX_MAX_LAYERS="$layers" -std=gnu99 -Wall -Wextra -Werror -O1 -fsanitize=address,undefined -o "$tmp/test" "$here/test.c"
"$tmp/test"

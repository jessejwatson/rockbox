#!/bin/sh
# Host test for apps/quaver_kids.c (KM-T01): the Kids Mode files, the PIN
# hash and the limits. Needs a C compiler and Python 3.
# Usage: tools/quaver-kids-test/run.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -e
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
python3 "$here/../quaver-kids-pin.py" --check
cc -std=gnu99 -Wall -Wextra -Werror -O1 -fsanitize=address,undefined -o "$tmp/test" "$here/test.c"
"$tmp/test"

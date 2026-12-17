#!/bin/sh
# Host test for apps/quaver_battery.c (DB-T09): when Battery Care stops and
# starts charging, with a battery whose reading is high while it charges.
# Needs a C compiler. Usage: tools/quaver-battery-test/run.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -e
here=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cc -std=gnu99 -Wall -Wextra -Werror -O1 -fsanitize=undefined -o "$tmp/test" "$here/test.c"
"$tmp/test"

#!/bin/sh
# quaver (B-T07): build and run the Bluetooth device manager's tests
# (apps/quaver_bt_devices.c's core) on this machine. No Rockbox build needed.
# V=1 shows the manager's log.
set -e
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/quaver-bt-test.XXXXXX")
trap 'rm -rf "${WORK:?}"' EXIT
# quaver.h's Bluetooth block, so the test uses the same API
# (the QUAVER_BLUETOOTH block that holds struct quaver_bt_event: quaver.h
# has others)
awk '/^#ifdef QUAVER_BLUETOOTH$/ && !on { on = 1; depth = 0; buf = ""; next }
     !on { next }
     /^#endif/ && depth == 0 { on = 0; if (buf ~ /struct quaver_bt_event \{/) { printf "%s", buf; exit } next }
     /^#if/ { depth++ }
     /^#endif/ { depth-- }
     { buf = buf $0 "\n" }' "$ROOT/apps/quaver.h" > "$WORK/quaver_bt_api.h"
grep -q "struct quaver_bt_event" "$WORK/quaver_bt_api.h" \
    || { echo "no Bluetooth API in apps/quaver.h" >&2; exit 1; }
mkdir "$WORK/card"
${CC:-cc} -std=gnu99 -Wall -Wextra -Wno-unused-function -Werror -g \
    -fsanitize=address,undefined -DQUAVER_BT_DM_TEST \
    -I"$HERE" -I"$WORK" -o "$WORK/test" "$HERE/test.c"
"$WORK/test" "$WORK/card"

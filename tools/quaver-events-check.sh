#!/bin/sh
# quaver (B-T19): firmware/events.c has 28 slots, and playback takes more
# of them while it plays. Quaver registers one handler per playback event,
# in apps/quaver.c (quaver_init()); a module's handler is a function those
# call (docs/quaver/DESIGN.md, "No new event handlers"). This fails if:
#  - an apps/quaver*.c file other than apps/quaver.c registers a
#    PLAYBACK_EVENT_* with add_event() or add_event_ex();
#  - apps/quaver.c registers one playback event more than once.
# Usage: tools/quaver-events-check.sh [root]   (root: the source tree, .)
#        tools/quaver-events-check.sh --self-test
set -eu

check() {
    root=$1 bad=0
    for f in "$root"/apps/quaver*.c; do
        [ -e "$f" ] || continue
        [ "$(basename "$f")" = quaver.c ] && continue
        if grep -nE 'add_event(_ex)?[[:space:]]*\([[:space:]]*PLAYBACK_EVENT_' "$f"; then
            echo "$f: registers a playback event: call it from apps/quaver.c's handler instead (B-T19)" >&2
            bad=1
        fi
    done
    dups=$(grep -oE 'add_event(_ex)?[[:space:]]*\([[:space:]]*PLAYBACK_EVENT_[A-Z0-9_]+' "$root/apps/quaver.c" |
           sed -E 's/.*(PLAYBACK_EVENT_[A-Z0-9_]+)/\1/' | sort | uniq -d)
    if [ -n "$dups" ]; then
        echo "apps/quaver.c: more than one handler for: $dups (one per event, B-T19)" >&2
        bad=1
    fi
    return $bad
}

self_test() {
    t=$(mktemp -d)
    trap 'rm -rf "$t"' EXIT
    mkdir "$t/apps"
    printf 'add_event(PLAYBACK_EVENT_TRACK_CHANGE, a);\nadd_event(PLAYBACK_EVENT_TRACK_FINISH, b);\n' > "$t/apps/quaver.c"
    printf 'add_event(GUI_EVENT_ACTIONUPDATE, c);\n' > "$t/apps/quaver_x.c"
    check "$t" 2>/dev/null || { echo "self-test: a good tree failed" >&2; exit 1; }
    printf '    add_event (PLAYBACK_EVENT_TRACK_CHANGE, d);\n' > "$t/apps/quaver_y.c"
    check "$t" >/dev/null 2>&1 && { echo "self-test: a module's handler passed" >&2; exit 1; }
    rm "$t/apps/quaver_y.c"
    printf 'add_event_ex( PLAYBACK_EVENT_TRACK_SKIP, false, e, 0);\n' > "$t/apps/quaver_z.c"
    check "$t" >/dev/null 2>&1 && { echo "self-test: add_event_ex passed" >&2; exit 1; }
    rm "$t/apps/quaver_z.c"
    printf 'add_event(PLAYBACK_EVENT_TRACK_CHANGE, f);\n' >> "$t/apps/quaver.c"
    check "$t" >/dev/null 2>&1 && { echo "self-test: two handlers in quaver.c passed" >&2; exit 1; }
    echo "self-test: ok"
}

case "${1:-}" in
--self-test) self_test ;;
*) check "${1:-.}" && echo "quaver events: one handler per playback event, in apps/quaver.c" ;;
esac

#!/bin/sh
# Quaver: the simulator test for USA-T12, the newest change wins between the
# player and a computer, with the companion's own code (internal/known)
# between the simulator's USB connections:
#   1. A change made on the player just before USB is plugged in is on the
#      card when the computer mounts it (Quaver's flush on connect).
#   2. A setting queued on the computer while the card was unplugged, and
#      changed on the player since, keeps the player's value.
#   3. The reverse: queued after the computer saw the player's value, the
#      computer's change is written, and the player applies it.
# The setting is the volume (in .resume.cfg, the one the firmware would
# otherwise write only every 15 minutes); PageUp is volume up.
# Needs Xvfb, xdotool, Go, and a simulator build (BUILDING.md).
#
# Usage: tools/quaver-settings-newest-test.sh <build-sim dir>
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BUILD=$(cd "$1" && pwd)
DISK=$BUILD/simdisk
TMP=$(mktemp -d)
export QUAVER_SIM_CARD="$DISK" QUAVER_SIM_CARDS="$TMP/cards.yaml"
(cd "$ROOT/companion" && go test -c -o "$TMP/known.test" ./internal/known)
rm -f "$DISK/.quaver/pending-settings.cfg" "$DISK/.quaver/settings-applied.json"

export DISPLAY=:95
Xvfb "$DISPLAY" -screen 0 800x600x24 >/dev/null 2>&1 &
XVFB=$!
SIM=
trap 'kill $SIM $XVFB 2>/dev/null; wait 2>/dev/null; rm -rf "$TMP"' EXIT
sleep 1
cd "$BUILD"
SDL_AUDIODRIVER=dummy ./rockboxui --nobackground >/dev/null 2>&1 &
SIM=$!
WIN=
for _ in $(seq 60); do
    WIN=$(xdotool search --name '.*' 2>/dev/null | tail -1)
    [ -n "$WIN" ] && [ "$WIN" -gt 1000 ] && break
    sleep 1
done
[ -n "$WIN" ] || { echo "simulator window not found" >&2; exit 1; }
sleep 8

k() { # keys...
    for key in "$@"; do
        xdotool windowfocus "$WIN" keydown "$key"
        sleep 0.15
        xdotool keyup "$key"
        sleep 0.8
    done
}
usb() { k u; sleep 3; } # plug in, or unplug
# the player's saved volume: the .new file until its next boot (apps/settings.c)
volume() {
    f=$DISK/.rockbox/.resume.cfg
    [ -f "$f.new" ] && f=$f.new
    sed -n 's/^volume: //p' "$f" | tr -d '\r'
}
companion() { # step...
    QUAVER_SIM_STEP="$*" "$TMP/known.test" -test.run '^TestSimCard$' | sed -n 's/^NOTE: //p'
}
pending() { cat "$DISK/.quaver/pending-settings.cfg" 2>/dev/null || true; }
fail() { echo "FAIL: $*" >&2; exit 1; }

echo "1+2. The player's change, made after the computer's, is kept"
usb
v0=$(volume)
other() { if [ "$1" = -60 ]; then echo -50; else echo -60; fi; } # another volume
t=$(other "$v0")
companion queue volume "$t" # unplugged: what the computer saw is $v0
usb
k Prior Prior Prior # on the player: volume up, then straight into USB
usb
v1=$(volume)
echo "  volume: $v0 when the computer queued $t; $v1 at the next connect"
[ "$v1" != "$v0" ] || fail "the player's change before USB isn't on the card"
note=$(companion apply)
echo "  companion: $note"
case $note in *"Kept the player's newer"*) ;; *) fail "not kept" ;; esac
pending | grep -q '^volume' && fail "the older change was queued: $(pending)"
usb
k Down
sleep 2
usb
[ "$(volume)" = "$v1" ] || fail "the player's volume changed: $(volume)"
echo "  ok: the player kept $v1"

echo "3. The computer's change, made after it saw the player's, is written"
t=$(other "$v1")
companion queue volume "$t" # the computer saw $v1
usb
usb # unplugged and back, nothing changed on the player
note=$(companion apply)
echo "  companion: $note"
case $note in *"Kept"*) fail "kept the player's" ;; esac
pending | grep -q "^volume: $t" || fail "not queued: $(pending)"
usb
k Down # the player applies it at the next action after USB
sleep 3
[ -f "$DISK/.quaver/pending-settings.cfg" ] && fail "not applied after USB"
usb
v=$(volume)
[ "$v" = "$t" ] || fail "not applied: [$v] want [$t]"
grep -q '"volume"' "$DISK/.quaver/settings-applied.json" || fail "not in settings-applied.json"
echo "  ok: the player has $t"
usb
echo PASS

#!/bin/sh
# Quaver: take the DESIGN.md screenshots with the SDL simulator, headless.
# Needs Xvfb, xdotool, ImageMagick and python3, and a simulator build
# (tools/configure --target=erosqnative --type=s; make; make install).
#
# Usage: tools/quaver-screenshots.sh <build-sim dir> [out dir]
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BUILD=$(cd "$1" && pwd)
OUT=${2:-$ROOT/docs/quaver/screenshots}
DISK=$BUILD/simdisk
STEP=${STEP:-1.2}
mkdir -p "$OUT"

# fresh card: defaults only, a small tagged library and one cover
rm -rf "$DISK/Music" "$DISK/Playlists" "$DISK"/dump*.bmp
rm -f "$DISK/.rockbox/config.cfg" "$DISK/.rockbox/shortcuts.txt" \
      "$DISK"/.rockbox/*.tcd "$DISK"/.rockbox/playback*.log
python3 "$ROOT/tools/quaver-testmedia.py" "$DISK" >/dev/null
IM=$(command -v magick || command -v convert)
"$IM" -size 240x240 gradient:"#E8A87C"-"#41B3A3" -interlace none \
    "$DISK/Music/Aurora Lane/Northern Lights (2019)/cover.jpg"

export DISPLAY=:97
Xvfb "$DISPLAY" -screen 0 800x600x24 >/dev/null 2>&1 &
XVFB=$!
sleep 1
cd "$BUILD"
SIM=
trap 'kill $SIM $XVFB 2>/dev/null; wait 2>/dev/null; true' EXIT

boot() {
    SDL_AUDIODRIVER=dummy ./rockboxui --nobackground >/dev/null 2>&1 &
    SIM=$!
    WIN=
    for _ in $(seq 60); do
        WIN=$(xdotool search --name '.*' 2>/dev/null | tail -1)
        [ -n "$WIN" ] && [ "$WIN" -gt 1000 ] && break
        sleep 1
    done
    [ -n "$WIN" ] || { echo "simulator window not found" >&2; exit 1; }
}

# First boot builds the database. The simulator has no dircache, so the
# commit waits for the next boot (a device commits right away).
boot
sleep 15
kill "$SIM"; wait "$SIM" 2>/dev/null || true
rm -f "$DISK/.rockbox/config.cfg"
boot
sleep 8

k() { # keys...
    for key in "$@"; do
        # hold briefly: many actions fire on release after a press
        xdotool windowfocus "$WIN" keydown "$key"
        sleep 0.15
        xdotool keyup "$key"
        sleep "$STEP"
    done
}
shot() { # name
    before=$(ls "$DISK"/dump*.bmp 2>/dev/null | wc -l)
    xdotool windowfocus "$WIN" key F5
    sleep 1
    f=$(ls -t "$DISK"/dump*.bmp | head -1)
    [ "$(ls "$DISK"/dump*.bmp | wc -l)" -gt "$before" ] || { echo "no dump for $1" >&2; return; }
    "$IM" "$f" "$OUT/$1.png" && rm -f "$f"
    echo "$OUT/$1.png"
}

# Root menu: Resume/Now Playing, Music, Playlists, Shortcuts, Settings.
# Each tour starts with the cursor on the first item.
tour() { # mode
    shot "main-menu-$1"
    k Down Return         # Music
    shot "music-$1"
    k Down Return         # Recently Added
    shot "recently-added-$1"
    k BackSpace Down Return  # Artists
    shot "artists-$1"
    k Down Down Return    # first artist (past [All tracks], [Random]): albums by year
    shot "artist-albums-$1"
    k Down Down Down Return  # first album (past [By album], [All tracks], [Random])
    shot "album-$1"
    k Return              # play the first row
    sleep 2
    shot "now-playing-$1"
    k BackSpace BackSpace BackSpace BackSpace BackSpace BackSpace
    k Up Up Return        # Settings (Music -> Resume -> Settings)
    shot "settings-$1"
    k BackSpace
    k u                   # simulated USB plug
    sleep 2
    shot "usb-$1"
    k u
    sleep 4
}

tour light
# Settings > Appearance > Appearance > Dark
k Return Return Return Down Return
shot "appearance-dark"
k BackSpace BackSpace BackSpace
k Down                    # Settings -> first item
tour dark

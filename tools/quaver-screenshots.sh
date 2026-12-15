#!/bin/sh
# Quaver: take the DESIGN.md screenshots with the SDL simulator, headless,
# for all four themes, into <out dir>/<style>/<mode>/ (style = line|orbit,
# mode = light|dark).
#   1. Switching, one session on a fresh card: the compiled defaults must give
#      Orbit Dark (<style>/<mode>/first-boot.png), then every other theme is
#      chosen through Settings > Appearance, one setting at a time
#      (appearance.png, then switched.png: the main menu in the new theme).
#   2. Tours, a fresh session per theme (the simulator only saves settings on
#      a clean shutdown, so config.cfg = the theme's cfg + the two settings):
#      main menu, Music, lists, an album, Now Playing, Settings, USB (and a
#      firmware install on it).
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
rm -f "$DISK/.rockbox/config.cfg" "$DISK/.rockbox/shortcuts.txt" "$DISK"/.rockbox/.resume.cfg* \
      "$DISK"/.rockbox/*.tcd "$DISK"/.rockbox/playback*.log
# themes from before the Line/Orbit names, left by older installs
rm -rf "$DISK"/.rockbox/themes/quaver-light.cfg "$DISK"/.rockbox/themes/quaver-dark.cfg \
       "$DISK"/.rockbox/wps/quaver-light* "$DISK"/.rockbox/wps/quaver-dark*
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
shot() { # name (relative to $OUT, may include a folder)
    mkdir -p "$(dirname "$OUT/$1")"
    before=$(ls "$DISK"/dump*.bmp 2>/dev/null | wc -l)
    xdotool windowfocus "$WIN" key F5
    sleep 1
    f=$(ls -t "$DISK"/dump*.bmp | head -1)
    [ "$(ls "$DISK"/dump*.bmp | wc -l)" -gt "$before" ] || { echo "no dump for $1" >&2; return; }
    "$IM" "$f" "$OUT/$1.png" && rm -f "$f"
    echo "$OUT/$1.png"
}

# Root menu: Resume/Now Playing, Music, Playlists, Shortcuts, Settings.
# A tour starts on a fresh boot with the cursor on the first item.
tour() { # dir (style/mode)
    shot "$1/main-menu"
    k Down Return         # Music
    shot "$1/music"
    k Down Return         # Recently Added
    shot "$1/recently-added"
    k BackSpace Down Return  # Artists
    shot "$1/artists"
    k Down Down Return    # first artist (past [All tracks], [Random]): albums by year
    shot "$1/artist-albums"
    k Down Down Down Return  # first album (past [By album], [All tracks], [Random])
    shot "$1/album"
    k Return              # play the first row
    sleep 2
    shot "$1/now-playing"
    k BackSpace BackSpace BackSpace BackSpace BackSpace BackSpace
    k Up Up Return        # Settings (Music -> Resume -> Settings)
    shot "$1/settings"
    k BackSpace
    k u                   # simulated USB plug
    sleep 2
    shot "$1/usb"
    # B1-T53: a firmware install, as the companion writes it (B1-T56: the
    # title starts "Updating firmware: " for firmware that heads it "Syncing")
    python3 "$ROOT/tools/quaver-usb-block.py" "$DISK/.quaver/usb-status.bin" 1 4213 1 \
        "Updating firmware: Copying 412 of 980 files" "Updating firmware"
    sleep 2
    shot "$1/usb-firmware"
    k u
    sleep 4
}

# Settings > Appearance: Light / Dark (Light, Dark, Scheduled), Colours, Theme
# (Line, Orbit). A choice list opens on the current value. Up/Down move one
# item; in Orbit, Natural scrolling turns them round (Down goes up), so the
# keys below are per theme. Lists wrap.
# Starts and ends with the cursor on Settings in the root menu.
pick() { # "keys to the item" "key in the value list" dir
    k Return Return       # Settings, Appearance (cursor on Light / Dark)
    [ -n "$1" ] && k $1
    k Return "$2" Return  # open the list, move, select (loads the theme)
    sleep 2
    shot "$3/appearance"
    k BackSpace BackSpace # Settings, root menu (cursor on Settings)
    shot "$3/switched"
}

# 1. Switching (fresh card from above: no config.cfg)
shot orbit/dark/first-boot         # compiled defaults: must be Orbit Dark
k Down                             # Orbit: Player -> Settings (wraps)
pick ""   Down orbit/light         # Light / Dark: Dark -> Light
pick Down Down line/light          # Theme (wraps up to it): Orbit -> Line
pick ""   Down line/dark           # Line, Standard: Light -> Dark
kill "$SIM"; wait "$SIM" 2>/dev/null || true

# 2. Tours
for style in line orbit; do
    for mode in light dark; do
        { cat "$DISK/.rockbox/themes/quaver-$style-$mode.cfg"
          echo "appearance theme: $style"
          echo "appearance: $mode"; } > "$DISK/.rockbox/config.cfg"
        boot
        sleep 8
        tour "$style/$mode"
        kill "$SIM"; wait "$SIM" 2>/dev/null || true
    done
done

echo "screenshots in $OUT"
exit 0

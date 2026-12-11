#!/bin/sh
# Quaver: generate each style's dark skins from its light skins by swapping
# colours: wps/quaver-<style>-light.320x240x16.<ext> -> quaver-<style>-dark...
# A style without its own light skins (a placeholder that reuses Line in
# wps/WPSLIST) is skipped. Give a style its own colour swap in swap().
#
# Usage: tools/quaver-skins.sh [style...]      (default: line orbit tiles)
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu
cd "$(dirname "$0")/../wps"

swap() { # style: sed program, light colour -> dark colour
    case "$1" in
        line) echo 's/Quaver Line Light/Quaver Line Dark/;s/Quaver Light/Quaver Dark/;s/F7F7F5/111113/g;s/1C1C1E/F2F2F4/g;s/6E6E73/9A9AA0/g;s/2F6FEB/5B8CFF/g;s/E4E4E2/2A2A2E/g' ;;
        *)    echo "" ;;
    esac
}

for style in ${*:-line orbit tiles}; do
    made=0
    for ext in sbs wps fms; do
        src="quaver-$style-light.320x240x16.$ext"
        [ -f "$src" ] || continue
        prog=$(swap "$style")
        [ -n "$prog" ] || { echo "no colour swap for $style in tools/quaver-skins.sh" >&2; exit 1; }
        sed -e "$prog" "$src" > "quaver-$style-dark.320x240x16.$ext"
        echo "wps/quaver-$style-dark.320x240x16.$ext"
        made=1
    done
    [ "$made" = 1 ] || echo "$style: no own skins yet (placeholder reusing Line in wps/WPSLIST)"
done

#!/bin/sh
# Quaver: build the release assets into dist/
#   quaver-<version>-erosq.zip         .rockbox/ only, includes .rockbox/quaver.version
#   quaver-companion-<version>.tar.gz  companion/ only (go.mod one directory down)
#   SHA256SUMS                         "<sha256>  <filename>" for both
#
# Usage: tools/quaver-release.sh <version>      e.g. 0.1.0 (a leading "v" is dropped)
#        tools/quaver-release.sh --firmware-only  only compile the firmware (CI's compiler cache
#                                                 warm-up): no zip, nothing in dist/
# Env:   BUILD_DIR  erosqnative build directory (default build-erosq, configured if missing)
#        DIST_DIR   output directory (default dist)
#        JOBS       make -j (default: number of CPUs)
# Needs the mipsel-elf toolchain on PATH (docs/quaver/BUILDING.md), zip, unzip, git.
# With ccache on PATH, configure compiles through it (CI keeps its cache, docs/quaver/RELEASING.md).
# The version is never compiled in: make zip writes .rockbox/quaver.version on every run, so a
# cached compile can't carry an old one.
# SPDX-License-Identifier: GPL-2.0-or-later
set -eu

[ $# -eq 1 ] || { echo "usage: $0 <version> | --firmware-only" >&2; exit 2; }
FW_ONLY=0
if [ "$1" = --firmware-only ]; then
    FW_ONLY=1
    V=0.0.0
else
    V=${1#v}
fi
echo "$V" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$' \
    || { echo "version must be semver, got '$V'" >&2; exit 2; }

ROOT=$(cd "$(dirname "$0")/.." && pwd)
BUILD=${BUILD_DIR:-$ROOT/build-erosq}
DIST=${DIST_DIR:-$ROOT/dist}
JOBS=${JOBS:-$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 2)}
FW=quaver-$V-erosq.zip
CO=quaver-companion-$V.tar.gz

command -v mipsel-elf-gcc >/dev/null \
    || { echo "mipsel-elf-gcc not on PATH, see docs/quaver/BUILDING.md" >&2; exit 1; }
mkdir -p "$BUILD"
BUILD=$(cd "$BUILD" && pwd)
if [ "$FW_ONLY" = 0 ]; then
    mkdir -p "$DIST"
    DIST=$(cd "$DIST" && pwd)
    rm -f "$DIST/$FW" "$DIST/$CO" "$DIST/SHA256SUMS"
fi

# 1. Firmware
cd "$BUILD"
if [ ! -f Makefile ]; then
    "$ROOT/tools/configure" --target=erosqnative --type=n >/dev/null
fi
grep -q 'erosqnative' Makefile || { echo "$BUILD is not an erosqnative build" >&2; exit 1; }
# Extra defines (B-T01): QUAVER_EXTRA_DEFINES (CI sets -DQUAVER_BLUETOOTH
# for every branch but the stable one, B-T12), and the file
# tools/quaver-build-defines, which only a test/* branch carries: both,
# each added to the build directory's EXTRA_DEFINES once.
EXTRA=${QUAVER_EXTRA_DEFINES:-}
if [ -f "$ROOT/tools/quaver-build-defines" ]; then
    EXTRA="$EXTRA $(grep -v '^#' "$ROOT/tools/quaver-build-defines" | tr '\n' ' ')"
fi
for d in $EXTRA; do
    case "$d" in -D[A-Za-z_]*) ;; *) echo "bad define '$d'" >&2; exit 1 ;; esac
    grep -q -- "^export EXTRA_DEFINES=.*$d\( \|\$\)" Makefile \
        || sed -i.bak "s/^export EXTRA_DEFINES=\(.*\)\$/export EXTRA_DEFINES=\1 $d/" Makefile
    echo "extra define: $d"
done
start=$(date +%s)
make -j"$JOBS"
echo "firmware compiled in $(( $(date +%s) - start )) s"
if [ "$FW_ONLY" = 1 ]; then
    exit 0
fi
rm -f rockbox.zip
# 2. buildzip.pl writes .rockbox/quaver.version = "<version>+<git short hash>"
QUAVER_VERSION=$V make zip

# 3. Check and name the firmware zip: only .rockbox/ paths, with quaver.version
names=$(unzip -Z1 rockbox.zip)
bad=$(printf '%s\n' "$names" | grep -v '^\.rockbox/' || true)
[ -z "$bad" ] || { echo "rockbox.zip has paths outside .rockbox/:" >&2; echo "$bad" >&2; exit 1; }
themes=""
for style in line orbit; do for mode in light dark; do   # all four themes (DESIGN.md)
    themes="$themes .rockbox/themes/quaver-$style-$mode.cfg"
done; done
# and every accent variant (Appearance > Colours, tools/quaver-accents.py)
for v in $(python3 "$ROOT/tools/quaver-accents.py" shell | awk '{print "quaver-" $1 "-" $2 "-" $3}'); do
    themes="$themes .rockbox/themes/$v.cfg .rockbox/wps/$v.wps .rockbox/wps/$v.sbs"
done
for f in .rockbox/quaver.version .rockbox/rockbox.erosq $themes .rockbox/fonts/19-Inter.fnt \
         .rockbox/icons/quaver_line_dark.16x16.bmp .rockbox/icons/quaver_line_light.16x16.bmp \
         .rockbox/tagnavi.config; do
    printf '%s\n' "$names" | grep -qx "$f" || { echo "rockbox.zip is missing $f" >&2; exit 1; }
done
# a build with Bluetooth (betas, B-T12) ships the controller's patch and its licence
if grep -q '^export EXTRA_DEFINES=.*-DQUAVER_BLUETOOTH' Makefile; then
    for f in .rockbox/bluetooth/BCM43430A1.hcd .rockbox/bluetooth/LICENCE.cypress.txt; do
        printf '%s\n' "$names" | grep -qx "$f" || { echo "rockbox.zip is missing $f (a Bluetooth build)" >&2; exit 1; }
    done
    echo "Bluetooth: on (.rockbox/bluetooth/ in the zip)"
fi
unzip -p rockbox.zip .rockbox/tagnavi.config | grep -q "Quaver database views" \
    || { echo "rockbox.zip has the upstream tagnavi.config, not Quaver's" >&2; exit 1; }
echo "quaver.version: $(unzip -p rockbox.zip .rockbox/quaver.version)"
cp rockbox.zip "$DIST/$FW"

# 4. Companion source (committed files only)
cd "$ROOT"
git cat-file -e HEAD:companion/go.mod 2>/dev/null \
    || { echo "companion/go.mod is not committed" >&2; exit 1; }
git archive --format=tar --prefix="quaver-companion-$V/" HEAD:companion | gzip -n -9 > "$DIST/$CO"

# 5. Checksums
cd "$DIST"
if command -v sha256sum >/dev/null; then
    sha256sum "$FW" "$CO" > SHA256SUMS
else
    shasum -a 256 "$FW" "$CO" > SHA256SUMS
fi
cat SHA256SUMS
echo "Release assets in $DIST"

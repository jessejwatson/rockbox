#!/bin/bash
# Quaver: the mipsel toolchain's source tarballs, from a copy we control.
#
# tools/rockboxdev.sh downloads binutils, gcc, gmp, mpfr, mpc and isl from
# mirrors.kernel.org and gcc.gnu.org, and a CI run dies when one is down. It
# skips any file already in its download dir ($RBDEV_DOWNLOAD), so CI fills
# that dir first with this script. The files, their SHA256s and their upstream
# URLs are in tools/quaver-toolchain-sources.txt; the copy is the assets of
# this repo's `toolchain-sources` release (a prerelease, so it's never
# "latest" and never offered as an update).
#
#   fetch DIR    put every file in DIR: the release copy first, then upstream.
#                Every file is checked against its SHA256; a mismatch stops
#                with an error (whatever its source). Says where each came from.
#   check        the manifest still matches what rockboxdev.sh --target=i
#                downloads (versions and file names)
#   publish      (re)create the release from upstream: fetch with
#                --upstream-only, then upload with gh (needs push rights)
#
# Env: QUAVER_SOURCES_REPO  owner/repo of the release (default $GITHUB_REPOSITORY,
#                           else jessejwatson/rockbox)
#      QUAVER_SOURCES_TAG   release tag (default toolchain-sources)
#      QUAVER_SOURCES_URL   where the copy is (default the release's download
#                           URL; a file:// URL works, for testing)
# SPDX-License-Identifier: GPL-2.0-or-later
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
manifest="$here/quaver-toolchain-sources.txt"
repo=${QUAVER_SOURCES_REPO:-${GITHUB_REPOSITORY:-jessejwatson/rockbox}}
tag=${QUAVER_SOURCES_TAG:-toolchain-sources}
release_url=${QUAVER_SOURCES_URL:-https://github.com/$repo/releases/download/$tag}

err() {
    # a GitHub Actions error annotation, and plain text elsewhere
    if [ -n "${GITHUB_ACTIONS:-}" ]; then echo "::error::$*"; else echo "error: $*"; fi >&2
}

entries() { grep -v '^\s*#' "$manifest" | grep -v '^\s*$'; }

sha_of() { sha256sum "$1" | cut -d' ' -f1; }

# get URL OUT: download to OUT, 3 tries, 60 s connect timeout; 0 on success
get() {
    curl -fsSL --retry 2 --retry-delay 5 --connect-timeout 60 --max-time 1800 -o "$2" "$1"
}

fetch() {
    local dir=$1 upstream_only=${2:-} sha file urls src ok got
    mkdir -p "$dir"
    while read -r sha file urls; do
        local out="$dir/$file"
        if [ -f "$out" ] && [ "$(sha_of "$out")" = "$sha" ]; then
            echo "$file: already there, SHA256 ok"
            continue
        fi
        rm -f "$out"
        ok=
        local sources=()
        [ -n "$upstream_only" ] || sources+=("$release_url")
        # shellcheck disable=SC2206 # the URLs are space-separated on purpose
        sources+=($urls)
        for src in "${sources[@]}"; do
            if get "$src/$file" "$out.part"; then
                got=$(sha_of "$out.part")
                if [ "$got" != "$sha" ]; then
                    err "$file from $src has SHA256 $got, expected $sha. Not using it; check tools/quaver-toolchain-sources.txt and the $tag release."
                    rm -f "$out.part"
                    exit 1
                fi
                mv "$out.part" "$out"
                if [ "$src" = "$release_url" ]; then
                    echo "$file: from the pinned copy ($repo release $tag), SHA256 ok"
                else
                    echo "$file: from upstream $src, SHA256 ok"
                    [ -n "$upstream_only" ] || echo "  (not in the $tag release: run tools/quaver-toolchain-sources.sh publish)"
                fi
                ok=1
                break
            fi
            rm -f "$out.part"
            echo "$file: not available from $src, trying the next source"
        done
        if [ -z "$ok" ]; then
            err "$file: no source worked (the $tag release and every upstream URL)."
            exit 1
        fi
    done < <(entries)
}

check() {
    local rb="$here/rockboxdev.sh" bad=0 want line
    # target i: build "binutils" "mipsel-elf" "<ver>" ... and build "gcc" "mipsel-elf" "<ver>"
    for tool in binutils gcc; do
        line=$(grep -E "^\s*build \"$tool\" \"mipsel-elf\"" "$rb" | head -1)
        ver=$(echo "$line" | awk -F'"' '{print $6}')
        [ -n "$ver" ] || { err "can't find the $tool version for mipsel-elf in rockboxdev.sh"; exit 1; }
        if ! entries | awk '{print $2}' | grep -qx "$tool-$ver.tar.\(xz\|bz2\|gz\)"; then
            err "rockboxdev.sh builds $tool $ver for mipsel-elf, but the manifest has $(entries | awk '{print $2}' | grep "^$tool-" | tr '\n' ' ')"
            bad=1
        fi
    done
    # the libraries it unpacks into the gcc tree: getfile "<name>" ...
    while read -r want; do
        if ! entries | awk '{print $2}' | grep -qx "$want"; then
            err "rockboxdev.sh downloads $want, which isn't in the manifest"
            bad=1
        fi
    done < <(grep -oE 'getfile "(gmp|mpfr|mpc|isl)-[^"]+"' "$rb" | cut -d'"' -f2)
    [ "$bad" = 0 ] && echo "The manifest matches what rockboxdev.sh --target=i downloads."
    return "$bad"
}

publish() {
    command -v gh >/dev/null || { err "publish needs the gh CLI"; exit 1; }
    check
    pubdir=$(mktemp -d)
    trap 'rm -rf "$pubdir"' EXIT
    local dir=$pubdir
    fetch "$dir" upstream-only
    local files=()
    while read -r _ file _; do files+=("$dir/$file"); done < <(entries)
    (cd "$dir" && sha256sum -- * > SHA256SUMS)
    files+=("$dir/SHA256SUMS")
    local notes="Source tarballs for the mipsel-elf toolchain (tools/rockboxdev.sh --target=i), so CI doesn't depend on one mirror. Made by tools/quaver-toolchain-sources.sh publish; SHA256s in tools/quaver-toolchain-sources.txt. Not a Quaver release."
    if gh release view "$tag" --repo "$repo" >/dev/null 2>&1; then
        gh release upload "$tag" "${files[@]}" --repo "$repo" --clobber
    else
        gh release create "$tag" "${files[@]}" --repo "$repo" --prerelease --latest=false \
            --title "Toolchain sources (not a Quaver release)" --notes "$notes"
    fi
    echo "Published ${#files[@]} files to $repo release $tag."
}

case "${1:-}" in
    fetch)   [ $# -eq 2 ] || { echo "usage: $0 fetch DIR" >&2; exit 2; }; fetch "$2" ;;
    check)   check ;;
    publish) publish ;;
    *) sed -n '2,25p' "$0" | sed 's/^# \{0,1\}//'; exit 2 ;;
esac

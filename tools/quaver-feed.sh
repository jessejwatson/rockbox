#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# BRA-T12: the companion's static update feeds, feed-beta.json and
# feed-stable.json, made from the repo's releases. CI uploads them to the
# fixed release "feed", so the companion reads them from GitHub's CDN
# (https://github.com/<owner>/<repo>/releases/download/feed/feed-<channel>.json)
# instead of the REST API, which allows 60 requests an hour per address.
#
#   tools/quaver-feed.sh RELEASES.json OUTDIR   write OUTDIR/feed-{beta,stable}.json
#   tools/quaver-feed.sh --self-test
#
# RELEASES.json is the releases API's answer, one or more pages as given by
# `gh api --paginate repos/<owner>/<repo>/releases?per_page=100` (arrays
# back to back). Each feed is rebuilt from every release, never from the one
# just published, so a late run of an older build can't move a feed back:
#   beta:   the newest by version of every non-draft release (stable or beta)
#   stable: the newest by version of the non-draft, non-prerelease ones
# A release counts only with quaver-<version>-erosq.zip and SHA256SUMS. The
# format is the companion's staticFeed (companion/internal/firmware/feed.go,
# FeedSchema); a channel with no release has "tag": "".
# Needs jq.
set -euo pipefail

feeds() { # RELEASES.json OUTDIR
    local in=$1 out=$2
    mkdir -p "$out"
    local ch
    for ch in beta stable; do
        jq -s --arg ch "$ch" '
          def key: .tag_name | capture("^v(?<a>[0-9]+)\\.(?<b>[0-9]+)\\.(?<c>[0-9]+)(-beta\\.(?<n>[0-9]+))?$")
                   | [(.a|tonumber), (.b|tonumber), (.c|tonumber), (if .n then 0 else 1 end), ((.n // "0")|tonumber)];
          def asset($name): [.assets[]? | select(.name == $name) | .browser_download_url][0];
          def entry: (.tag_name | ltrimstr("v")) as $v
                   | {tag: .tag_name, version: $v, zip_name: ("quaver-" + $v + "-erosq.zip"),
                      zip_url: asset("quaver-" + $v + "-erosq.zip"), sums_url: asset("SHA256SUMS"),
                      notes_url: .html_url, prerelease: (.prerelease == true)};
          [ add // [] | .[]
            | select(.draft != true)
            | select(.tag_name | test("^v[0-9]+\\.[0-9]+\\.[0-9]+(-beta\\.[0-9]+)?$"))
            | select(.prerelease == true or (.tag_name | test("-beta\\.") | not))
            | {k: key, e: entry}
            | select(.e.zip_url != null and .e.sums_url != null) ]
          | sort_by(.k) | map(.e) as $all
          | ($all | last) as $newest
          | (if $ch == "beta" then $newest else ($all | map(select(.prerelease | not)) | last) end) as $r
          | {schema: 1, channel: $ch, newest: ($newest.tag // "")}
            + (if $r then ($r | del(.prerelease)) else {tag: ""} end)
        ' "$in" > "$out/feed-$ch.json.tmp"
        mv "$out/feed-$ch.json.tmp" "$out/feed-$ch.json"
    done
}

self_test() {
    local d
    d=$(mktemp -d)
    trap 'rm -rf "$d"' RETURN
    rel() { # tag prerelease draft [noassets]
        local v=${1#v} a
        a='[{"name":"quaver-'$v'-erosq.zip","browser_download_url":"https://x/d/'$1'/quaver-'$v'-erosq.zip"},{"name":"SHA256SUMS","browser_download_url":"https://x/d/'$1'/SHA256SUMS"}]'
        [ "${4:-}" = noassets ] && a='[{"name":"SHA256SUMS","browser_download_url":"https://x/s"}]'
        printf '{"tag_name":"%s","prerelease":%s,"draft":%s,"html_url":"https://x/t/%s","assets":%s}' "$1" "$2" "$3" "$1" "$a"
    }
    fails=0
    check() { # what file jq-filter want
        local got
        got=$(jq -r "$3" "$2")
        if [ "$got" != "$4" ]; then
            echo "FAIL $1: $3 = $got, want $4"
            fails=$((fails + 1))
        fi
    }
    # two pages; beta.10 > beta.9 (by number, not text); a draft, an
    # unfinished upload and the "feed" release itself skipped
    {
        printf '[%s,%s,%s]' "$(rel v0.2.0-beta.9 true false)" "$(rel v0.2.0-beta.10 true false)" "$(rel v0.2.0-beta.11 true true)"
        printf '[%s,%s,%s]' "$(rel v0.2.0-beta.12 true false noassets)" "$(rel v0.1.9 false false)" "$(rel feed true false)"
    } > "$d/a.json"
    feeds "$d/a.json" "$d/a"
    check "betas by number" "$d/a/feed-beta.json" .tag v0.2.0-beta.10
    check "beta zip" "$d/a/feed-beta.json" .zip_url "https://x/d/v0.2.0-beta.10/quaver-0.2.0-beta.10-erosq.zip"
    check "beta sums" "$d/a/feed-beta.json" .sums_url "https://x/d/v0.2.0-beta.10/SHA256SUMS"
    check "beta version" "$d/a/feed-beta.json" .version 0.2.0-beta.10
    check "schema" "$d/a/feed-beta.json" .schema 1
    check "stable" "$d/a/feed-stable.json" .tag v0.1.9
    check "stable newest" "$d/a/feed-stable.json" .newest v0.2.0-beta.10
    # a stable outranks its own betas, and is the beta channel's newest too
    printf '[%s,%s]' "$(rel v0.2.0-beta.50 true false)" "$(rel v0.2.0 false false)" > "$d/b.json"
    feeds "$d/b.json" "$d/b"
    check "stable > its betas (beta feed)" "$d/b/feed-beta.json" .tag v0.2.0
    check "stable > its betas (stable feed)" "$d/b/feed-stable.json" .tag v0.2.0
    # no stable yet: tag "", the newest named
    printf '[%s]' "$(rel v0.2.0-beta.20 true false)" > "$d/c.json"
    feeds "$d/c.json" "$d/c"
    check "no stable" "$d/c/feed-stable.json" .tag ""
    check "no stable: newest" "$d/c/feed-stable.json" .newest v0.2.0-beta.20
    # nothing at all
    printf '[]' > "$d/e.json"
    feeds "$d/e.json" "$d/e"
    check "empty beta" "$d/e/feed-beta.json" .tag ""
    if [ "$fails" -ne 0 ]; then
        echo "quaver-feed.sh self-test: $fails failed"
        return 1
    fi
    echo "quaver-feed.sh self-test: ok"
}

case "${1:-}" in
--self-test) self_test ;;
"" | -h | --help)
    sed -n '3,22p' "$0" | sed 's/^# \{0,1\}//'
    [ -n "${1:-}" ]
    ;;
*)
    [ $# -eq 2 ] || { echo "usage: $0 RELEASES.json OUTDIR | --self-test" >&2; exit 2; }
    feeds "$1" "$2"
    ;;
esac

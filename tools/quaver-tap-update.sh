#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Render the Quaver companion Homebrew formula for a release and push it to
# the tap.
#
#   tools/quaver-tap-update.sh <beta|stable> <version> <sha256> <url_base> [--dry-run]
#   tools/quaver-tap-update.sh --self-test
#
#   beta|stable  which formula: packaging/homebrew/quaver-beta.rb -> Formula/quaver-beta.rb,
#                or packaging/homebrew/quaver.rb -> Formula/quaver.rb
#   version      release version without the leading "v", e.g. 0.2.0-beta.1
#   sha256       sha256 of quaver-companion-<version>.tar.gz
#   url_base     release download dir, e.g.
#                https://github.com/jessejwatson/rockbox/releases/download/v0.2.0-beta.1
#                (the formula downloads <url_base>/quaver-companion-<version>.tar.gz)
#   --dry-run    print the rendered formula and change nothing (no token needed);
#                if the tap can be cloned, also say whether it would push or skip
#   --self-test  run the version-order and tap tests against a local git repo
#
# The tap never goes backwards: the formula is pushed only when <version> is
# strictly newer (semver: beta.10 > beta.9, 1.0.0 > 1.0.0-beta.N) than the
# version already in Formula/<name>.rb. Older or equal versions are skipped
# with a log line. A push that loses a race (non-fast-forward) is retried
# from the tap's new state, up to 5 times.
#
# Environment:
#   TAP_TOKEN    GitHub token with contents:write on the tap (required unless --dry-run)
#   TAP_REPO     tap repository (default jessejwatson/homebrew-tap)
#   TAP_REMOTE   clone URL override, for testing (default https://github.com/$TAP_REPO.git)
#   UPDATE_FEED  firmware feed baked into the binary (default
#                https://api.github.com/repos/$GITHUB_REPOSITORY/releases/latest,
#                with GITHUB_REPOSITORY defaulting to jessejwatson/rockbox)
#   HOMEPAGE     formula homepage (default https://github.com/$GITHUB_REPOSITORY)
#   GIT_AUTHOR_NAME / GIT_AUTHOR_EMAIL  commit author (default quaver-release-bot)
#
# Exit status: 0 pushed or skipped (not newer), 1 failure, 2 usage error.
set -euo pipefail

# semver_cmp A B: prints -1, 0 or 1. A leading v and build metadata (+...)
# are ignored; prerelease identifiers compare per semver section 11
# (numeric ones numerically, so beta.10 > beta.9; a release > its betas).
semver_cmp() {
	local a=${1#v} b=${2#v}
	a=${a%%+*} b=${b%%+*}
	local ac=${a%%-*} bc=${b%%-*} ap="" bp=""
	[[ $a == *-* ]] && ap=${a#*-}
	[[ $b == *-* ]] && bp=${b#*-}
	local IFS=.
	local -a x y u w
	read -r -a x <<<"$ac"
	read -r -a y <<<"$bc"
	local i p q
	for i in 0 1 2; do
		p=$((10#${x[i]:-0})) q=$((10#${y[i]:-0}))
		((p < q)) && { echo -1; return; }
		((p > q)) && { echo 1; return; }
	done
	if [ -z "$ap" ] && [ -z "$bp" ]; then echo 0; return; fi
	if [ -z "$ap" ]; then echo 1; return; fi
	if [ -z "$bp" ]; then echo -1; return; fi
	read -r -a u <<<"$ap"
	read -r -a w <<<"$bp"
	local n=${#u[@]} s t
	((${#w[@]} < n)) && n=${#w[@]}
	for ((i = 0; i < n; i++)); do
		s=${u[i]} t=${w[i]}
		if [[ $s =~ ^[0-9]+$ && $t =~ ^[0-9]+$ ]]; then
			((10#$s < 10#$t)) && { echo -1; return; }
			((10#$s > 10#$t)) && { echo 1; return; }
		elif [[ $s =~ ^[0-9]+$ ]]; then echo -1; return
		elif [[ $t =~ ^[0-9]+$ ]]; then echo 1; return
		elif [[ $s < $t ]]; then echo -1; return
		elif [[ $s > $t ]]; then echo 1; return
		fi
	done
	((${#u[@]} < ${#w[@]})) && { echo -1; return; }
	((${#u[@]} > ${#w[@]})) && { echo 1; return; }
	echo 0
}

# formula_version FILE: the `version "..."` in a formula, or nothing.
formula_version() {
	[ -f "$1" ] || return 0
	sed -n 's/^  version "\([^"]*\)".*/\1/p' "$1" | head -1
}

# --self-test: version order, and the tap update against a local bare repo.
self_test() {
	local fail=0 me=$0 t c out v sha url
	t=$(mktemp -d)
	check() { # want got what
		if [ "$1" = "$2" ]; then echo "ok   $3"; else echo "FAIL $3: got '$2', want '$1'"; fail=1; fi
	}
	tapver() { git -C "$t/tap.git" show "HEAD:Formula/$1.rb" | sed -n 's/^  version "\(.*\)"/\1/p'; }
	for c in "0.2.0-beta.10 0.2.0-beta.9 1" "0.2.0-beta.9 0.2.0-beta.10 -1" "0.2.0-beta.15 0.2.0-beta.18 -1" \
		"0.2.0-beta.18 0.2.0-beta.18 0" "0.2.0 0.2.0-beta.20 1" "0.2.0-beta.1 0.2.0 -1" "0.2.1-beta.1 0.2.0 1" \
		"0.10.0 0.9.0 1" "1.0.0 1.0.0 0" "v0.2.0-beta.2+abc 0.2.0-beta.2 0" "0.2.0-alpha.1 0.2.0-beta.1 -1" \
		"0.2.0-beta 0.2.0-beta.1 -1" "0.2.0-1 0.2.0-beta -1"; do
		# shellcheck disable=SC2086
		set -- $c
		check "$3" "$(semver_cmp "$1" "$2")" "semver_cmp $1 $2"
	done
	# a local bare tap with quaver-beta at 0.2.0-beta.18
	git init -q --bare "$t/tap.git"
	git clone -q "$t/tap.git" "$t/seed" 2>/dev/null
	mkdir -p "$t/seed/Formula"
	printf 'class QuaverBeta < Formula\n  version "0.2.0-beta.18"\nend\n' >"$t/seed/Formula/quaver-beta.rb"
	git -C "$t/seed" add -A
	git -C "$t/seed" -c user.name=t -c user.email=t@t commit -q -m seed
	git -C "$t/seed" push -q origin HEAD 2>/dev/null
	sha=$(printf '%064d' 0) url=https://example.invalid/releases/download/v
	export TAP_REMOTE="$t/tap.git" TAP_TOKEN=test QUAVER_TAP_RETRY_SLEEP=0
	for v in 0.2.0-beta.15 0.2.0-beta.18; do
		out=$("$me" beta "$v" "$sha" "$url$v" --dry-run 2>&1 | tail -1)
		check "would skip: Formula/quaver-beta.rb has 0.2.0-beta.18, $v is not newer" "$out" "dry-run, older/equal $v"
		out=$("$me" beta "$v" "$sha" "$url$v" 2>&1 | tail -1)
		check "skipped: Formula/quaver-beta.rb has 0.2.0-beta.18, $v is not newer" "$out" "push, older/equal $v"
	done
	check 0.2.0-beta.18 "$(tapver quaver-beta)" "tap unchanged after older/equal"
	out=$("$me" beta 0.2.0-beta.20 "$sha" "${url}0.2.0-beta.20" --dry-run 2>&1 | tail -1)
	check "would push: Formula/quaver-beta.rb 0.2.0-beta.18 -> 0.2.0-beta.20" "$out" "dry-run, newer 0.2.0-beta.20"
	check 0.2.0-beta.18 "$(tapver quaver-beta)" "dry-run changed nothing"
	out=$("$me" beta 0.2.0-beta.20 "$sha" "${url}0.2.0-beta.20" 2>&1 | tail -1)
	check "pushed: Formula/quaver-beta.rb 0.2.0-beta.20" "$out" "push, newer 0.2.0-beta.20"
	check 0.2.0-beta.20 "$(tapver quaver-beta)" "tap at 0.2.0-beta.20"
	out=$("$me" beta 0.2.0-beta.19 "$sha" "${url}0.2.0-beta.19" 2>&1 | tail -1)
	check "skipped: Formula/quaver-beta.rb has 0.2.0-beta.20, 0.2.0-beta.19 is not newer" "$out" "late older run after a newer one"
	check 0.2.0-beta.20 "$(tapver quaver-beta)" "tap stays at 0.2.0-beta.20"
	# stable: a new formula, then an older stable is refused
	out=$("$me" stable 0.2.0 "$sha" "${url}0.2.0" 2>&1 | tail -1)
	check "pushed: Formula/quaver.rb 0.2.0" "$out" "stable 0.2.0, new formula"
	out=$("$me" stable 0.1.9 "$sha" "${url}0.1.9" 2>&1 | tail -1)
	check "skipped: Formula/quaver.rb has 0.2.0, 0.1.9 is not newer" "$out" "stable 0.1.9 after 0.2.0"
	# a race: another run pushes between our clone and our push
	out=$(QUAVER_TAP_TEST_RACE=0.2.0-beta.21 "$me" beta 0.2.0-beta.22 "$sha" "${url}0.2.0-beta.22" 2>&1)
	check "pushed: Formula/quaver-beta.rb 0.2.0-beta.22" "$(tail -1 <<<"$out")" "race lost, retried, newer still pushed"
	grep -q "retrying (1)" <<<"$out" || { echo "FAIL race: no retry logged"; fail=1; }
	out=$(QUAVER_TAP_TEST_RACE=0.2.0-beta.30 "$me" beta 0.2.0-beta.23 "$sha" "${url}0.2.0-beta.23" 2>&1 | tail -1)
	check "skipped: Formula/quaver-beta.rb has 0.2.0-beta.30, 0.2.0-beta.23 is not newer" "$out" "race lost to a newer version: skipped"
	check 0.2.0-beta.30 "$(tapver quaver-beta)" "tap stays at the racer's 0.2.0-beta.30"
	rm -rf "$t"
	if [ "$fail" -eq 0 ]; then echo "all tap-update tests passed"; fi
	return "$fail"
}

usage() {
	sed -n '7,16p' "$0" | sed 's/^# \{0,1\}//' >&2
	exit 2
}

if [ "${1:-}" = "--self-test" ]; then
	self_test
	exit $?
fi

dry_run=0
args=()
for a in "$@"; do
	case "$a" in
	--dry-run) dry_run=1 ;;
	-h | --help) usage ;;
	-*) echo "unknown option: $a" >&2; usage ;;
	*) args+=("$a") ;;
	esac
done
[ "${#args[@]}" -eq 4 ] || usage
channel=${args[0]} version=${args[1]} sha=${args[2]} url_base=${args[3]%/}

case "$channel" in
stable) name=quaver ;;
beta) name=quaver-beta ;;
*) echo "channel must be beta or stable, not '$channel'" >&2; exit 2 ;;
esac
# Validate everything that goes into the formula, so sed needs no escaping.
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] ||
	{ echo "version must look like 1.2.3 or 1.2.3-beta.1 (no leading v): '$version'" >&2; exit 2; }
[[ $sha =~ ^[0-9a-f]{64}$ ]] || { echo "sha256 must be 64 lowercase hex characters" >&2; exit 2; }
safe_url='^https://[A-Za-z0-9._~:/?#@!$&()*+,;=%-]+$'
[[ $url_base =~ $safe_url ]] || { echo "url_base must be an https URL: '$url_base'" >&2; exit 2; }

repo=${TAP_REPO:-jessejwatson/homebrew-tap}
src_repo=${GITHUB_REPOSITORY:-jessejwatson/rockbox}
feed=${UPDATE_FEED:-https://api.github.com/repos/$src_repo/releases/latest}
homepage=${HOMEPAGE:-https://github.com/$src_repo}
for v in "$feed" "$homepage"; do
	[[ $v =~ $safe_url ]] || { echo "not an https URL: '$v'" >&2; exit 2; }
done

root=$(cd "$(dirname "$0")/.." && pwd)
template="$root/packaging/homebrew/$name.rb"
[ -f "$template" ] || { echo "missing template $template" >&2; exit 1; }

# Render: drop the template's header comment (up to the class line) and
# fill in the placeholders.
render() {
	sed -n '/^class /,$p' "$template" | sed \
		-e "s|@VERSION@|$version|g" \
		-e "s|@URL_BASE@|$url_base|g" \
		-e "s|@SHA256@|$sha|g" \
		-e "s|@UPDATE_FEED@|$feed|g" \
		-e "s|@HOMEPAGE@|$homepage|g"
}
formula=$(render)
if grep -q '@[A-Z_]*@' <<<"$formula"; then
	echo "unfilled placeholder in rendered formula" >&2
	exit 1
fi
if command -v ruby >/dev/null 2>&1; then
	ruby -c - <<<"$formula" >/dev/null || { echo "rendered formula is not valid Ruby" >&2; exit 1; }
fi

if [ "$dry_run" -eq 1 ]; then
	printf '%s\n' "$formula"
fi
if [ "$dry_run" -eq 0 ]; then
	[ -n "${TAP_TOKEN:-}" ] || { echo "TAP_TOKEN is not set" >&2; exit 1; }
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
# The token reaches git through GIT_ASKPASS, so it is never in argv, the
# remote URL, .git/config or the log.
cat >"$work/askpass" <<'EOF'
#!/bin/sh
case "$1" in
Username*) echo x-access-token ;;
*) echo "$TAP_TOKEN" ;;
esac
EOF
chmod 700 "$work/askpass"
export GIT_ASKPASS="$work/askpass" GIT_TERMINAL_PROMPT=0
export TAP_TOKEN=${TAP_TOKEN:-}

remote=${TAP_REMOTE:-https://github.com/$repo.git}
if ! git clone --quiet --depth 1 "$remote" "$work/tap" 2>"$work/clone.err"; then
	if [ "$dry_run" -eq 1 ]; then
		echo "(could not clone $repo, so no version check: $(head -1 "$work/clone.err"))"
		exit 0
	fi
	cat "$work/clone.err" >&2
	exit 1
fi
cd "$work/tap"
export GIT_AUTHOR_NAME=${GIT_AUTHOR_NAME:-quaver-release-bot}
export GIT_AUTHOR_EMAIL=${GIT_AUTHOR_EMAIL:-quaver-release-bot@users.noreply.github.com}
export GIT_COMMITTER_NAME=${GIT_COMMITTER_NAME:-$GIT_AUTHOR_NAME}
export GIT_COMMITTER_EMAIL=${GIT_COMMITTER_EMAIL:-$GIT_AUTHOR_EMAIL}
dest="Formula/$name.rb"

for attempt in 1 2 3 4 5; do
	cur=$(formula_version "$dest")
	if [ -n "$cur" ] && [ "$(semver_cmp "$version" "$cur")" -le 0 ]; then
		if [ "$dry_run" -eq 1 ]; then
			echo "would skip: $dest has $cur, $version is not newer"
		else
			echo "skipped: $dest has $cur, $version is not newer"
		fi
		exit 0
	fi
	if [ "$dry_run" -eq 1 ]; then
		echo "would push: $dest ${cur:-(none)} -> $version"
		exit 0
	fi
	mkdir -p Formula
	printf '%s\n' "$formula" >"$dest"
	git add "$dest"
	git commit --quiet -m "$name $version"
	if [ -n "${QUAVER_TAP_TEST_RACE:-}" ] && [ "$attempt" -eq 1 ]; then
		# --self-test only: another run pushes QUAVER_TAP_TEST_RACE first
		git clone -q "$remote" "$work/other" 2>/dev/null
		mkdir -p "$work/other/Formula"
		printf 'class X < Formula\n  version "%s"\nend\n' "$QUAVER_TAP_TEST_RACE" >"$work/other/$dest"
		git -C "$work/other" add -A
		git -C "$work/other" commit -q -m race
		git -C "$work/other" push -q origin HEAD 2>/dev/null
	fi
	if git push --quiet origin HEAD 2>"$work/push.err"; then
		echo "pushed: $dest $version"
		exit 0
	fi
	echo "push rejected (another run updated the tap?), retrying ($attempt): $(head -1 "$work/push.err")"
	sleep "${QUAVER_TAP_RETRY_SLEEP:-$attempt}"
	git fetch --quiet --depth 1 origin
	git reset --quiet --hard FETCH_HEAD
done
echo "could not push $dest after 5 attempts" >&2
exit 1

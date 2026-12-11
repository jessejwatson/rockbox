#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Render the Quaver companion Homebrew formula for a release and push it to
# the tap.
#
#   tools/quaver-tap-update.sh <beta|stable> <version> <sha256> <url_base> [--dry-run]
#
#   beta|stable  which formula: packaging/homebrew/quaver-beta.rb -> Formula/quaver-beta.rb,
#                or packaging/homebrew/quaver.rb -> Formula/quaver.rb
#   version      release version without the leading "v", e.g. 0.2.0-beta.1
#   sha256       sha256 of quaver-companion-<version>.tar.gz
#   url_base     release download dir, e.g.
#                https://github.com/jessejwatson/rockbox/releases/download/v0.2.0-beta.1
#                (the formula downloads <url_base>/quaver-companion-<version>.tar.gz)
#   --dry-run    print the rendered formula and change nothing (no token needed)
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
# Exit status: 0 pushed or unchanged, 1 failure, 2 usage error.
set -euo pipefail

usage() {
	sed -n '7,16p' "$0" | sed 's/^# \{0,1\}//' >&2
	exit 2
}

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
	exit 0
fi

[ -n "${TAP_TOKEN:-}" ] || { echo "TAP_TOKEN is not set" >&2; exit 1; }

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
export TAP_TOKEN

remote=${TAP_REMOTE:-https://github.com/$repo.git}
git clone --quiet --depth 1 "$remote" "$work/tap"
mkdir -p "$work/tap/Formula"
dest="$work/tap/Formula/$name.rb"
printf '%s\n' "$formula" >"$dest.new"
if [ -f "$dest" ] && cmp -s "$dest" "$dest.new"; then
	rm "$dest.new"
	echo "unchanged: $repo Formula/$name.rb is already $version"
	exit 0
fi
mv "$dest.new" "$dest"

cd "$work/tap"
export GIT_AUTHOR_NAME=${GIT_AUTHOR_NAME:-quaver-release-bot}
export GIT_AUTHOR_EMAIL=${GIT_AUTHOR_EMAIL:-quaver-release-bot@users.noreply.github.com}
export GIT_COMMITTER_NAME=${GIT_COMMITTER_NAME:-$GIT_AUTHOR_NAME}
export GIT_COMMITTER_EMAIL=${GIT_COMMITTER_EMAIL:-$GIT_AUTHOR_EMAIL}
git add "Formula/$name.rb"
git commit --quiet -m "$name $version"
git push --quiet origin HEAD
echo "pushed: $repo Formula/$name.rb $version"

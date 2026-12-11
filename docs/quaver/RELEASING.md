# Releasing Quaver

Releases are built and published by GitHub Actions (`.github/workflows/release.yaml`). Nobody needs to build anything
locally.

| You do | You get |
|--------|---------|
| Push to any branch except `master` / `main` | A **beta** prerelease `v<QUAVER_VERSION>-beta.<run number>`, for example `v0.2.0-beta.17` |
| Push a tag `vX.Y.Z` that matches `QUAVER_VERSION` | A **stable** release `vX.Y.Z` |
| Nothing (weekly schedule), or *Run workflow* by hand | No release. The run warms the toolchain cache and lists the betas pruning would delete (dry run). |

Every release has three assets:

- `quaver-<v>-erosq.zip`: the firmware. Extract it to the card root (see [INSTALL.md](INSTALL.md)).
- `quaver-companion-<v>.tar.gz`: the companion source, which Homebrew builds.
- `SHA256SUMS`: one `<sha256>  <file>` line for each of the two files above.

The firmware's `.rockbox/quaver.version` reads `<v>+<git short hash>`.

## What a run does

1. Works out the version from `QUAVER_VERSION` (base `X.Y.Z`). A beta is `X.Y.Z-beta.<github.run_number>`. The run
   number grows with every run of the workflow on any branch, so beta numbers are unique and increasing. A tag must
   equal `vX.Y.Z` with the same `X.Y.Z` as `QUAVER_VERSION`, or the run fails.
2. Restores the mipsel-elf toolchain from the Actions cache. On a miss, it builds the toolchain with
   `tools/rockboxdev.sh --target=i` (about 20 minutes) and saves it straight away. The cache key is the hash of
   `tools/rockboxdev.sh` and `tools/toolchain-patches/`.
3. Runs `go vet ./...` and `go test ./...` in `companion/`.
4. Runs `tools/quaver-release.sh <version>`, which builds `erosqnative`, checks the zip contents and writes `dist/`,
   then checks `SHA256SUMS`.
5. Publishes the GitHub release. A beta is a **prerelease** targeting the pushed commit, and its notes give the
   branch, the short SHA and the commit subject. A stable release is a normal release on the tag, with generated notes.
   If anything in steps 1–4 fails, nothing is published.
6. Updates the Homebrew tap with `tools/quaver-tap-update.sh <beta|stable> <version> <tarball sha256> <url_base>`.
   The script renders `packaging/homebrew/quaver-beta.rb` (betas) or `quaver.rb` (stables) and pushes it as
   `Formula/quaver-beta.rb` or `Formula/quaver.rb` to the tap (`jessejwatson/homebrew-tap` by default, override with
   `TAP_REPO`). If the formula is unchanged, it does nothing. If the `HOMEBREW_TAP_TOKEN` secret isn't set, the step
   runs the script with `--dry-run` (renders the formula and prints it, without touching the tap), shows a warning,
   and the release is still published.
7. Prunes betas: it keeps the **10 newest** beta prereleases and deletes older ones together with their tags. Stable
   releases, drafts and other prereleases are never touched.

Runs on the same branch or tag cancel each other (`concurrency`), so only the newest push on a branch is built.
Tags that the workflow creates for betas don't start new runs (GitHub doesn't trigger workflows from its own token).

## Secret

| Secret | What | Needed for |
|--------|------|------------|
| `HOMEBREW_TAP_TOKEN` | A fine-grained personal access token with **Contents: read and write** on the tap repository (`jessejwatson/homebrew-tap`) only | Step 6 (tap update). Optional; without it the tap isn't updated. |

Add it under the repo's *Settings → Secrets and variables → Actions → New repository secret*. The workflow's own
`GITHUB_TOKEN` only has `contents: write` on this repository. That's enough to create releases and tags and to delete
old betas.

## Installing a beta

- **Firmware:** download `quaver-<v>-erosq.zip` from the prerelease and extract it to the card root, or use the
  companion.
- **Companion:** `brew install jessejwatson/tap/quaver-beta`, then `brew upgrade quaver-beta` for each new beta. A beta
  companion updates firmware to the newest release by version, including betas. A stable companion uses
  `/releases/latest`, which only returns stable releases. A newer stable release also wins over older betas.
- `quaver` and `quaver-beta` conflict, because both install the `quaver` command. To switch, run
  `brew uninstall quaver` and then `brew install jessejwatson/tap/quaver-beta`, or the other way round. To change only
  which firmware updates the companion offers, set `channel: stable` or `channel: beta` in
  `~/.config/quaver/config.yaml`.

## Cutting a stable release

1. On the branch that will become the release, set `QUAVER_VERSION` to the new version (for example `0.2.0`) and get
   it merged.
2. Tag the merged commit and push the tag:

   ```sh
   git checkout master && git pull
   cat QUAVER_VERSION            # 0.2.0
   git tag -a v0.2.0 -m "Quaver 0.2.0"
   git push origin v0.2.0
   ```

3. Watch the run under *Actions → release*. It publishes `v0.2.0` with the three assets and updates the `quaver`
   formula.
4. Bump `QUAVER_VERSION` to the next version (for example `0.3.0`), so later betas are `0.3.0-beta.N`.

To redo a failed stable release, fix the problem and re-run the workflow for the tag. An existing release gets its
assets replaced.

## Cache and first runs

GitHub caches are per branch. A new branch can read the default branch's caches but not other branches'. The weekly
scheduled run (on `master`, once this workflow is there) builds the toolchain on the default branch and keeps the
cache from being evicted after 7 days unused. New branches then start with a cache hit. Until then, the first push to
a new branch builds the toolchain once (about 20 minutes), and later pushes to that branch hit the cache.

## Building locally

`tools/quaver-release.sh <version>` produces the same `dist/` on any machine with the toolchain (see
[BUILDING.md](BUILDING.md)). `tools/quaver-version.txt` is only the fallback version for a plain `make zip`. CI always
passes the version explicitly.

# Releasing Quaver

Releases are built and published by GitHub Actions (`.github/workflows/release.yaml`). Nobody needs to build anything
locally.

Branches: **`quaver`** is Quaver's main line, and feature branches are merged into it by pull request. `master` stays
plain upstream Rockbox, and `new-rockbox` is the old base that `quaver` was created from.

## What triggers a build

Actions runs on this fork on the condition that it doesn't build pointlessly.

| You do | What runs |
|--------|-----------|
| Push to any branch except `quaver`, `master`, `main` and `new-rockbox` | A full build and a **beta** prerelease `v<QUAVER_VERSION>-beta.<run number>`, for example `v0.2.0-beta.17` |
| …a push that only changes `docs/**` or `*.md` files (screenshots included) | Nothing |
| A new push to a branch whose run is still going | The older run is cancelled; only the newest push builds. Not on `quaver`: there the running warm-up finishes first (it seeds the compiler cache), then the newest merge runs |
| Push a tag `vX.Y.Z` that matches `QUAVER_VERSION` | A **stable** release `vX.Y.Z` (tags always build, whatever changed) |
| Merge or push to `quaver`, the weekly schedule, or *Run workflow* by hand | No release, no tap update. If `quaver` already has the toolchain cache and the compiler cache for this firmware tree, the run ends in seconds. Otherwise it builds and saves what's missing (the firmware is compiled to seed the compiler cache, see [Compiler cache and skipped checks](#compiler-cache-and-skipped-checks)) and lists the betas pruning would delete (dry run). |
| *Run workflow* by hand with **beta** ticked, on a branch | A **beta** from that branch, exactly as if you had pushed it: `v<QUAVER_VERSION>-beta.<run number>`, the release, the tap update and pruning. A tag ref with beta fails |

**Publishing a beta from `quaver`** (after merges, for example):

```sh
gh workflow run release.yaml --ref quaver -f beta=true
gh run watch "$(gh run list --workflow release.yaml --event workflow_dispatch --limit 1 --json databaseId -q '.[0].databaseId')"
```

Pushing a `beta/*` branch at the same commit as `quaver` doesn't do this: the push changes no files, so the
`paths-ignore` filter skips it and no run starts. The manual beta run has its own concurrency group, so a merge to
`quaver` while it builds doesn't cancel it. Without `-f beta=true`, a manual run is still only a cache warm-up.

Team rule: push a branch when it's ready for review or needs CI, not for every work-in-progress commit. Squash or
batch commits locally first.

Every release has three assets:

- `quaver-<v>-erosq.zip`: the firmware. Extract it to the card root (see [INSTALL.md](INSTALL.md)).
- `quaver-companion-<v>.tar.gz`: the companion source, which Homebrew builds.
- `SHA256SUMS`: one `<sha256>  <file>` line for each of the two files above.

The firmware's `.rockbox/quaver.version` reads `<v>+<git short hash>`.

## What a run does

1. Works out the version from `QUAVER_VERSION` (base `X.Y.Z`). A beta is `X.Y.Z-beta.<github.run_number>`. The run
   number grows with every run of the workflow on any branch, so beta numbers are unique and increasing. A tag must
   equal `vX.Y.Z` with the same `X.Y.Z` as `QUAVER_VERSION`, or the run fails.
2. Restores the mipsel-elf toolchain from the Actions cache and checks that `mipsel-elf-gcc` runs.
   - **Logged result:** the run log and the run summary say which happened: "Toolchain: restored from the cache …" or
     "cache miss … building it from the pinned sources".
   - **On a miss, or a broken cache:** the run fetches the source tarballs (see
     [Toolchain cache and sources](#toolchain-cache-and-sources)), then builds with
     `tools/rockboxdev.sh --target=i`. That takes about 20 minutes, with up to 3 attempts.
   - **Saving:** the toolchain is saved straight away, and only a working compiler is ever cached.
   - **Key:** `rbdev-mipsel-v2-…` plus the hash of `tools/rockboxdev.sh` and `tools/toolchain-patches/`. Change `v2` in
     the workflow to throw every cached toolchain away.
3. Runs `go vet ./...` and `go test ./...` in `companion/`, unless the branch changes no file under `companion/`
   (see [Compiler cache and skipped checks](#compiler-cache-and-skipped-checks)).
4. Restores the compiler cache, then runs `tools/quaver-release.sh <version>`, which builds `erosqnative` through
   ccache, checks the zip contents and writes `dist/`, then checks `SHA256SUMS`. The run summary shows the cache's
   hits and misses. The compiler cache is then saved for this firmware tree.
5. Publishes the GitHub release. A beta is a **prerelease** targeting the pushed commit, and its notes give the
   branch, the short SHA and the commit subject. A stable release is a normal release on the tag, with generated notes.
   If anything in steps 1–4 fails, nothing is published.
6. Updates the Homebrew tap with `tools/quaver-tap-update.sh <beta|stable> <version> <tarball sha256> <url_base>`.
   The script renders `packaging/homebrew/quaver-beta.rb` (betas) or `quaver.rb` (stables) and pushes it as
   `Formula/quaver-beta.rb` or `Formula/quaver.rb` to the tap (`jessejwatson/homebrew-tap` by default, override with
   `TAP_REPO`). The tap never goes backwards: the script reads the version in the tap's formula and only pushes if
   the new version is strictly newer by semver (`0.2.0-beta.10` > `0.2.0-beta.9`, `0.2.0` > `0.2.0-beta.N`).
   Otherwise it logs `skipped: … is not newer` (a notice on the run) and succeeds. If its push loses a race with
   another run, it fetches the tap again and re-checks, up to 5 times. If the `HOMEBREW_TAP_TOKEN` secret isn't set,
   the step runs the script with `--dry-run` (prints the formula and whether it would push or skip, without touching
   the tap), shows a warning, and the release is still published.
   The tap update runs in its own job, `tap`, in a concurrency group per channel (`quaver-homebrew-tap-beta`,
   `quaver-homebrew-tap-stable`) shared by all branches and never cancelled while running. So tap pushes from
   overlapping runs on different branches take turns. If several wait, GitHub keeps only the newest waiting one.
7. Prunes betas: it keeps the **10 highest-versioned** beta prereleases (by version, not by date, so a late run of an
   older beta can't push the newest out of the firmware feed) and deletes the rest together with their tags. Stable
   releases, drafts and other prereleases are never touched.
8. Stable releases only: bumps `QUAVER_VERSION` on `quaver` to the next patch (see [Versions](#versions)).

Runs on the same branch or tag cancel each other (`concurrency`), so only the newest push on a branch is built. Runs
on different branches build in parallel; only their tap updates are serialised (step 6).

`quaver` is the exception (BRA-T10): its warm-up runs seed the compiler cache that every branch restores, and a merge
that cancelled a compiling seed run left the next branches with a cold cache. So on `quaver` a running run always
finishes, and a newer merge waits for it (about a minute with a warm cache, ~4 with a cold one). GitHub keeps only one
waiting run per group: if a third merge lands, it replaces the waiting one, never the running one, so at most two
run back to back and the newest tree is seeded. A branch pushed while `quaver`'s seed is still running restores the
previous entry (one merge behind, still mostly hits). The workflow writes `refs/heads/quaver` out in
`cancel-in-progress` (workflow-level `concurrency` can't read `env`); keep it equal to `MAIN_BRANCH`.

To test the tap script: `tools/quaver-tap-update.sh --self-test` (version order, older/equal/newer, a lost push race,
against a local git repo; no network or token).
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

## Versions

Quaver uses semantic versions `MAJOR.MINOR.PATCH`, starting at **0.2.0**. `QUAVER_VERSION` on `quaver` always holds
the **next** stable version. Betas are built as `<QUAVER_VERSION>-beta.<n>`.

| Bump | When | How |
|------|------|-----|
| **PATCH** (0.2.0 → 0.2.1) | The normal case: every stable release | **Automatic.** After `vX.Y.Z` is published, the workflow commits `QUAVER_VERSION` = `X.Y.(Z+1)` to `quaver`. |
| **MINOR** (0.2.3 → 0.3.0) | Big or breaking changes only, for example a card layout (`.quaver/`, `.rockbox/`) or `config.yaml` change that needs the card or the companion set up again | By hand: a pull request into `quaver` that sets `QUAVER_VERSION` to `X.(Y+1).0`. |
| **MAJOR** (0.x → 1.0.0) | When Quaver becomes a public product | By hand, the same way: `QUAVER_VERSION` = `1.0.0`. |

Nobody edits the version for a normal release. You only edit `QUAVER_VERSION` for a minor or major bump, and only in a
pull request:

```sh
git checkout -b version-0.3.0 origin/quaver
echo 0.3.0 > QUAVER_VERSION
git commit -am "quaver: QUAVER_VERSION 0.3.0 (new card layout)"
git push -u origin version-0.3.0      # this push also builds a 0.3.0-beta.N
gh pr create --base quaver --fill
```

After it's merged, betas are `0.3.0-beta.N` and the next stable tag is `v0.3.0`.

The automatic patch bump is careful:
- It only changes `QUAVER_VERSION` if `quaver` still says the version that was just released. A minor or major bump
  merged in the meantime is never overwritten.
- It only runs if the tag's commit is on `quaver`. Otherwise it warns, and you bump by hand.
- The commit (`quaver: QUAVER_VERSION X.Y.(Z+1) after vX.Y.Z [skip ci]`, by `github-actions[bot]`) doesn't start a
  run: pushes to `quaver` are ignored, pushes made with the workflow's own token never trigger workflows, and it
  carries `[skip ci]`.
- If the push loses a race with another commit, it retries up to 3 times. If it still fails, the run fails with an
  error telling you to set the version by hand. The release itself is already published by then.

## Cutting a stable release

1. Make sure `quaver` has what you want to release, and check `QUAVER_VERSION` on `quaver`. It's already the right
   version (for example `0.2.0`), unless you're making a minor or major bump (see [Versions](#versions)).
2. Tag the tip of `quaver` and push the tag:

   ```sh
   git checkout quaver && git pull
   cat QUAVER_VERSION            # 0.2.0
   git tag -a v0.2.0 -m "Quaver 0.2.0"
   git push origin v0.2.0
   ```

3. Watch the run under *Actions → release*. It publishes `v0.2.0` with the three assets, updates the `quaver`
   formula, and bumps `QUAVER_VERSION` on `quaver` to `0.2.1`. Run `git pull` afterwards.

A tag that doesn't match `QUAVER_VERSION` fails the run before anything is built. To redo a failed stable release, fix
the problem and re-run the workflow for the tag. An existing release gets its assets replaced. The patch bump only
happens once, because a re-run sees that `QUAVER_VERSION` has already moved on.

## Compiler cache and skipped checks

Compiling the whole firmware took about 4.5 of a run's 6 minutes. BRA-T09 cut that down in two ways.

**Compiler cache.** The firmware is compiled through [ccache](https://ccache.dev). `tools/configure` uses ccache
whenever it's on `PATH`, and the run installs it. The ccache directory (`~/.ccache`, at most 300 MB; one full build is
about 25 MB) is kept in an Actions cache.
- **Key:** `ccache-erosq-v1-<toolchain hash>-<firmware tree>`. The firmware tree is a hash of every top-level entry
  of the commit except `companion/` and `docs/`, so a companion-only change keeps the key. Change `v1` in the
  workflow to throw every compiler cache away.
- **Restore:** the exact key, or else the newest entry with the same prefix: this branch's own first, then
  `quaver`'s (restore-keys).
- **Save:** under the run's key, unless exactly that key was restored. A branch's entry speeds up its own later
  pushes. `quaver`'s entry speeds up every new branch.
- **Seeded on `quaver`:** a merge to `quaver` runs in warm-up mode. If `quaver` has no compiler cache for its new
  firmware tree, it compiles the firmware (`tools/quaver-release.sh --firmware-only`: no zip, nothing published)
  and saves it. If the tree's entry is already there (a docs or companion merge), and so is the toolchain, it ends in
  seconds. The weekly schedule restores it, like the toolchain, so it isn't evicted.
- **Cold cache:** no entry at all (a new toolchain, eviction, `v1` bumped) only means a full compile, as before. It
  is saved at the end of the run.
- **Correct, not stale:** ccache compares each compile's preprocessed input, compiler and flags, so a changed source
  or header always compiles again. No version is compiled into the firmware. `make zip` writes
  `.rockbox/quaver.version` (`<version>+<git short hash>`) fresh on every run, and the companion asset is a
  `git archive` of the commit. So a cached build can't carry an old version.

**Skipped companion checks.** The run compares the pushed commit with `quaver` from where the branch forked (the
GitHub compare API, `quaver...<sha>`):
- **Skip:** if no changed or renamed file is under `companion/`, `go vet` and `go test` (and the Go setup) are
  skipped.
- **Run:** tags, manual runs, a compare that fails, or one listing 300 files (its limit) run them.
- **Logged:** the summary says which, and why.

**The firmware is never skipped.** Every published beta must hold a firmware zip and a companion built from that
exact commit, labelled with its version. So a companion-only branch still builds the firmware. With its tree
unchanged, that's all cache hits and a relink.

**Timings** (GitHub's runners, push to done; the BRA-T09 measurement runs):

| Run | Compiler cache | Companion checks | Firmware compile | Build release assets | Whole run |
|-----|----------------|------------------|------------------|----------------------|-----------|
| Before (UTL-T13, B1-T17, B1-T15 branches) | none | run, ~30 s | | 198–273 s | 288–378 s |
| CI change only, cold cache | nothing restored (7 of 1676 hits) | skipped | 195 s | 202 s | 252 s |
| Firmware-only change, warm (the branch's own cache) | 1670 of 1676 hits | skipped | 46 s | 56 s | 106 s |
| Companion-only change (firmware tree unchanged) | 1670 of 1676 hits | run, 29 s | 46 s | 56 s | 136 s |

The 46 s left in a fully cached build is what ccache can't skip: generating headers, converting bitmaps and
language files, linking the firmware and the plugins, and the zip. A merge to `quaver` that changes the firmware
costs about the same in warm-up mode, without the zip. A merge that changes only docs or the companion costs
nothing beyond the lookups.

## Toolchain cache and sources

**Where the cache lives.** GitHub caches are per branch. A run can restore its own branch's caches and the **default
branch's** (`quaver`), but no others.
- **Saved on `quaver`:** the toolchain cache must exist on `quaver`, or every new branch builds the toolchain again,
  in about 20 minutes. Merges and pushes to `quaver` run the workflow in warm-up mode: it restores the toolchain, or
  builds and saves it on a miss. It publishes nothing and doesn't touch the tap.
- **Kept fresh:** GitHub evicts a cache that hasn't been used for 7 days. Every branch run that restores it counts as
  a use, and the weekly schedule restores it too. *Actions → release → Run workflow* on `quaver` rebuilds it if it
  has gone.
- **Cheap when warm:** warm-up runs first check for the cache without downloading it (`lookup-only`), and stop there
  when it exists.
- **Restored everywhere:** every other branch then restores the same key from `quaver`.
- **Schedules in a fork:** this repository is a fork, and GitHub keeps scheduled workflows off in forks until
  someone enables them in the *Actions* tab. Without that, only pushes to `quaver` and manual runs warm the cache.
- **Check:** `gh cache list` should show an `rbdev-mipsel-v2-…` entry for `refs/heads/quaver`.

**Sources without one mirror.** `tools/rockboxdev.sh` downloads binutils, gcc, gmp, mpfr, mpc and isl from
`mirrors.kernel.org` and `gcc.gnu.org`, and the build dies when they're down. So on a cache miss, CI first runs
`tools/quaver-toolchain-sources.sh fetch`.
- **Where from:** it fills `$RBDEV_DOWNLOAD` from this repo's **`toolchain-sources`** release first, then from the
  upstream URLs as a fallback. `rockboxdev.sh` skips files that are already there, so it downloads nothing.
- **Checked:** every file is checked against its SHA256 in `tools/quaver-toolchain-sources.txt`. A mismatch, from
  any source, stops the run with an error naming the file and both hashes.
- **Logged:** the log and the run summary say where each file came from.
- **Kept in step:** `tools/quaver-toolchain-sources.sh check`, also run in CI, fails if `rockboxdev.sh`'s versions
  no longer match the list.
- **Not a Quaver release:** `toolchain-sources` is a prerelease, so it's never "latest". The companion's beta
  channel ignores it because its tag isn't a version, and the beta pruning doesn't match it either.

**Refreshing the sources release** (only when the toolchain versions in `rockboxdev.sh` change, or the release is
lost):

1. Update `tools/quaver-toolchain-sources.txt`: each file name, its upstream URLs and its SHA256. Check each new
   tarball first: verify its `.sig` against the GNU keyring (`gpgv --keyring gnu-keyring.gpg file.sig file`), or
   for gcc, its `sha512.sum`.
2. Run `tools/quaver-toolchain-sources.sh check`.
3. Run `tools/quaver-toolchain-sources.sh publish`. It needs `gh`, logged in with push rights. It downloads every
   file from upstream, checks the SHA256s, and creates the release or replaces its assets.
4. Commit the manifest. The cache key changes with `rockboxdev.sh`, so the next push to `quaver` builds and caches
   the new toolchain.

## Building locally

`tools/quaver-release.sh <version>` produces the same `dist/` on any machine with the toolchain (see
[BUILDING.md](BUILDING.md)). `tools/quaver-version.txt` is only the fallback version for a plain `make zip`. CI always
passes the version explicitly.

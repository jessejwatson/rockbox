# Releasing Quaver

Releases are built and published by GitHub Actions (`.github/workflows/release.yaml`). Nobody needs to build anything
locally.

There are two release branches (BRA-T11):
- **`quaver-beta`** is where work lands. Every team pull request targets it, and it's the repo's default branch.
  Every push to it, including each merge, publishes a **beta**.
- **`quaver`** is the stable branch. You promote by merging `quaver-beta` into it, and every push to it publishes a
  **stable** release.
- **Every other branch** (feature and PR branches) is only built and tested. It never publishes anything, so the
  newest beta is always built from `quaver-beta` and holds everything merged so far.

`master` stays plain upstream Rockbox, and `new-rockbox` is the old base that `quaver` was created from.

## What triggers a build

Actions runs on this fork on the condition that it doesn't build pointlessly.

| You do | What runs |
|--------|-----------|
| Push to a feature or PR branch | **Build and test only:** the companion checks (if the branch changes `companion/`), the firmware and the release zip, checked and then thrown away. Nothing is published, and the tap isn't touched |
| Merge or push to `quaver-beta` | A **beta** prerelease `v<QUAVER_VERSION>-beta.<run number>` (for example `v0.2.1-beta.250`), the `quaver-beta` formula and the beta firmware feed |
| Merge `quaver-beta` into `quaver` (or push to `quaver`), once stable releases are [turned on](#turning-stable-releases-on) | A **stable** release `v<QUAVER_VERSION>` (for example `v0.2.1`), the `quaver` formula and the stable feed (`/releases/latest`). Then `QUAVER_VERSION` on `quaver` goes to the next patch, and `quaver` is merged back into `quaver-beta` (see [Versions](#versions)) |
| A push that only changes `docs/**` or `*.md` files (screenshots included) | Nothing, on any branch. A docs-only merge to `quaver-beta` publishes no beta, and a docs-only promotion publishes no stable. The next release carries the docs, or publish one by hand (next row) |
| *Run workflow* by hand with **publish** ticked | On `quaver-beta` a beta, on `quaver` a stable, exactly as if you had pushed. Any other branch is refused |
| The weekly schedule, or *Run workflow* without **publish** | A cache warm-up: no release, no tap update. If the toolchain cache and the compiler cache for this firmware tree are there, it ends in seconds; otherwise it builds and saves what's missing |
| Push to `quaver` while stable releases are off (the repo variable `QUAVER_STABLE_RELEASES` isn't `true`) | **Build and test only**, like a feature branch |
| Push a commit whose message has `[skip release]` to `quaver-beta` or `quaver` | **Build and test only**: no beta, no stable. Only the head commit of the push counts |
| Push a tag by hand | Nothing. The workflow makes the tags |
| Several pushes to one branch close together (merging a few PRs at once) | Each newer push cancels the build still going, so only the newest commit builds and publishes, and it holds them all. A release that is already publishing always finishes (see [Cancelling](#cancelling)) |

**Publishing a beta by hand** (after a docs-only merge, for example):

```sh
gh workflow run release.yaml --ref quaver-beta -f publish=true
gh run watch "$(gh run list --workflow release.yaml --event workflow_dispatch --limit 1 --json databaseId -q '.[0].databaseId')"
```

With `--ref quaver` the same command publishes a stable of `QUAVER_VERSION`.

Team rule: open pull requests against `quaver-beta`. Push a branch when it's ready for review or needs CI, not for
every work-in-progress commit; squash or batch commits locally first.

Every release has three assets:

- `quaver-<v>-erosq.zip`: the firmware. Extract it to the card root (see [INSTALL.md](INSTALL.md)).
- `quaver-companion-<v>.tar.gz`: the companion source, which Homebrew builds.
- `SHA256SUMS`: one `<sha256>  <file>` line for each of the two files above.

The firmware's `.rockbox/quaver.version` reads `<v>+<git short hash>`.

**Bluetooth (B-T12).** Betas, and the build of every other branch, are built with `-DQUAVER_BLUETOOTH`. The workflow
sets `QUAVER_EXTRA_DEFINES` for every branch except `quaver`, so a feature branch tests what a beta ships. Their zip
then also has `.rockbox/bluetooth/`: the controller's `.hcd` patch, its licence and a README. On the player it's off
until turned on (*Settings → Bluetooth*). Stables don't have it yet. Once the device test has passed, removing the
condition on `env.STABLE_BRANCH` in the two `QUAVER_EXTRA_DEFINES` lines of `release.yaml` turns it on there too. A
`test/*` branch's `tools/quaver-build-defines` adds its own defines on top.

## What a run does

A run has four jobs: **build**, then **publish**, then **tap** and (stable only) **bump**.

1. **build** works out the version from `QUAVER_VERSION` (base `X.Y.Z`):
   - On `quaver-beta` a beta is `X.Y.Z-beta.<github.run_number>`. The run number grows with every run of the
     workflow, so beta numbers are unique and increasing.
   - On `quaver` a stable is `X.Y.Z`. If `vX.Y.Z` was already released from another commit (two promotions so close
     together that the second didn't have the first one's patch bump yet), it takes the next free patch, which is
     what `QUAVER_VERSION` on `quaver` says by then. A re-run of the same commit keeps its version.
   - A push to `quaver` only builds and tests unless stable releases are on (see
     [Turning stable releases on](#turning-stable-releases-on)), and `quaver-beta` exists. `[skip release]` in the
     head commit's message makes a push to either release branch build and test only.
   - On any other branch the build is labelled `X.Y.Z-ci.<run number>` and never leaves the run.
2. **build** restores the mipsel-elf toolchain from the Actions cache and checks that `mipsel-elf-gcc` runs.
   - **Logged result:** the run log and the run summary say which happened: "Toolchain: restored from the cache …" or
     "cache miss … building it from the pinned sources".
   - **On a miss, or a broken cache:** the run fetches the source tarballs (see
     [Toolchain cache and sources](#toolchain-cache-and-sources)), then builds with
     `tools/rockboxdev.sh --target=i`. That takes about 20 minutes, with up to 3 attempts.
   - **Saving:** the toolchain is saved straight away, and only a working compiler is ever cached.
   - **Key:** `rbdev-mipsel-v2-…` plus the hash of `tools/rockboxdev.sh` and `tools/toolchain-patches/`. Change `v2` in
     the workflow to throw every cached toolchain away.
3. **build** runs `go vet ./...` and `go test ./...` in `companion/`: always on `quaver-beta`, `quaver` and manual
   runs, and on a feature branch that changes a file under `companion/` (see
   [Compiler cache and skipped checks](#compiler-cache-and-skipped-checks)).
4. **build** restores the compiler cache, then runs `tools/quaver-release.sh <version>`, which builds `erosqnative`
   through ccache, checks the zip contents and writes `dist/`, then checks `SHA256SUMS`. The run summary shows the
   cache's hits and misses. The compiler cache is then saved for this firmware tree. On `quaver-beta` and `quaver`,
   `dist/` is kept as a run artifact for the next job. Every run also keeps the build's `rockbox.map` and `rockbox.elf` as the
   artifact `quaver-<version>-erosq-map` (90 days for a beta or a stable, 7 days otherwise), for
   [Mapping a crash address](#mapping-a-crash-address). If anything in steps 1–4 fails, or the build is cancelled,
   nothing is published.
5. **publish** creates the GitHub release:
   - **A beta** is a prerelease targeting the pushed commit. Its notes give the branch, the short SHA and the commit
     subject.
   - **A stable** is a normal release on a new tag at the pushed commit. Its notes are generated from the previous
     stable. It's marked *latest* (the stable feed) unless a higher stable exists.
   - **A re-run of the same commit** replaces the assets.
   - **A clash:** if another run published the same version from a different commit meanwhile, the job fails before
     touching anything. Re-run the workflow and it takes the next free version.
   - **Pruning:** it then prunes betas, keeping the **10 highest-versioned** beta prereleases (by version, not by
     date, so a late run of an older beta can't push the newest out of the firmware feed) and deleting the rest
     together with their tags. Stable releases, drafts and other prereleases are never touched.
6. **feed** (BRA-T12) rewrites the companion's update feeds, `feed-beta.json` and `feed-stable.json`, on the fixed
   prerelease **`feed`** (created the first time; don't delete it). `tools/quaver-feed.sh` makes them from every
   release, not the one just published: the beta feed is the newest by version of every non-draft release with
   firmware, the stable feed the newest non-prerelease (`"tag": ""` when there's none, with `newest` for the
   companion's message). So they never go backwards either. The companion reads them from GitHub's CDN,
   `https://github.com/<owner>/<repo>/releases/download/feed/feed-<channel>.json`, and only falls back to the REST
   API, which allows 60 requests an hour per address, when it can't (see `docs/quaver/DESIGN.md`, *Companion: update
   checks without GitHub's rate limit*). `--self-test` runs first. In a dry run the feeds are printed, not uploaded.
   The `feed` release is a prerelease, never *latest*, with a tag that isn't a version, so the stable channel's
   `/releases/latest`, the API fallback and the pruning all skip it.
7. **tap** updates the Homebrew tap with `tools/quaver-tap-update.sh <beta|stable> <version> <tarball sha256> <url_base>`.
   - **The formula:** the script renders `packaging/homebrew/quaver-beta.rb` (betas) or `quaver.rb` (stables) and
     pushes it as `Formula/quaver-beta.rb` or `Formula/quaver.rb` to the tap (`jessejwatson/homebrew-tap` by default,
     override with `TAP_REPO`).
   - **Never backwards:** the script reads the version in the tap's formula and only pushes if the new version is
     strictly newer by semver (`0.2.0-beta.10` > `0.2.0-beta.9`, `0.2.0` > `0.2.0-beta.N`). Otherwise it logs
     `skipped: … is not newer` (a notice on the run) and succeeds.
   - **A lost race:** if its push loses a race with another run, it fetches the tap again and re-checks, up to 5
     times.
   - **No token:** if the `HOMEBREW_TAP_TOKEN` secret isn't set, the step runs the script with `--dry-run` (it prints
     the formula and whether it would push or skip, without touching the tap) and shows a warning. The release is
     still published.
8. **bump** (stable only) moves `QUAVER_VERSION` on `quaver` to the next patch and merges `quaver` back into
   `quaver-beta` (see [Versions](#versions)).

### Cancelling

Each job has its own `concurrency` group:

| Job | Group | A newer run… |
|-----|-------|--------------|
| build | one per branch (`build-<ref>`), cache warm-ups separately | cancels it (`cancel-in-progress`) |
| publish | one per channel (`quaver-publish-beta`, `quaver-publish-stable`) | waits; never cancels a running one |
| feed | `quaver-feed` (both channels: both files are rewritten) | waits; never cancels a running one |
| tap | one per channel (`quaver-homebrew-tap-beta`, `-stable`) | waits; never cancels a running one |
| bump | `quaver-version-bump` | waits; never cancels a running one |

So when several PRs are merged within a few minutes, each merge cancels the previous merge's build. Only the newest
commit is built and published, and it holds all of them. Once a build has finished, its publish, tap and bump always
run to the end: there's never a half-made release or tap. If several publishes wait in a group, GitHub keeps only the
newest waiting one, and it holds everything the others did. The tap script and the pruning go by version, so the tap
and the feed never go backwards, whatever order runs finish in (BRA-T06).

A cancelled build costs nothing but the minutes it ran. The newest run saves the compiler cache for its tree.

To test the tap script: `tools/quaver-tap-update.sh --self-test` (version order, older/equal/newer, a lost push race,
against a local git repo; no network or token).
Tags and branch pushes made by the workflow itself (the release tags, the bump, the merge-back) don't start new runs:
GitHub never triggers workflows from the workflow's own token.

### Testing the workflow

The workflow names its branches in `env` (`BETA_BRANCH`, `STABLE_BRANCH`) and has a `DRY_RUN` switch. To try a
change without releasing anything:
1. On a throwaway commit, set the two branches to throwaway names (for example `ci-test/beta` and `ci-test/stable`)
   and `DRY_RUN: "1"`, then push it to those branches.
2. With `DRY_RUN` on:
   - Releases are **drafts** tagged `dryrun-v<version>`: not in any feed, invisible to the companion, and never
     pruned.
   - The tap runs `--dry-run`, and pruning only lists what it would delete.
   - The bump and the merge-back really push, but only to the throwaway branches.
3. Afterwards, delete the drafts, the branches and their caches (`gh cache list --ref refs/heads/ci-test/beta`).

BRA-T11's own test runs are listed in its pull request.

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

## Mapping a crash address

A crash screen on the player gives addresses (for example `pc 0x80059568`). They only mean something with that exact
build's link map, which every CI run keeps for you (B1-T84), so no rebuild is needed.

1. **The version:** the card's `.rockbox/quaver.version` says it, e.g. `0.2.0-beta.513+1a2b3c4` (the part after `+`
   is the commit). The player's boot screen shows it too.
2. **The run:** the number after `beta.` (or `ci.`) is the run number. Open the repository's *Actions* tab, workflow
   *release*, and find run #513, or search the runs for the commit. A stable `X.Y.Z` is the run on `quaver` for that
   commit: the release's tag points at it.
3. **The map:** on the run's summary page, under *Artifacts*, download `quaver-<version>-erosq-map` and unzip it:
   `rockbox.map` and `rockbox.elf`. Or from a terminal:
   `gh run download <run id> -R jessejwatson/rockbox -n quaver-<version>-erosq-map`.
   Kept 90 days for a beta or a stable and 7 days for any other branch.
4. **The function:**
   - With the ELF, `nm -n rockbox.elf` lists every symbol, static functions included, in address order: the pc is in
     the last one at or below it. macOS's `nm` (LLVM) reads the MIPS ELF as it is; on Linux use `llvm-nm` or the
     toolchain's `mipsel-elf-nm`.
   - From the map alone (global symbols only, so a static function shows as the global before it plus an offset):
     ```sh
     python3 -c "import re,sys;pc=int(sys.argv[2],16);best=max(((int(a,16),n) for a,n in re.findall(r'^\s+0x([0-9a-f]+)\s+([A-Za-z_]\w*)\s*$',open(sys.argv[1]).read(),re.M) if int(a,16)<=pc),default=None);print(best and '%s+0x%x'%(best[1],pc-best[0]))" rockbox.map 0x80059568
     ```
     It prints the function and the offset into it, e.g. `quaver_mix_stop+0x10`.
   - `addr2line -f -e rockbox.elf 0x80059568` (binutils, or `llvm-addr2line`) prints the function too. Not the file
     and line: the firmware is built without `-g`, so that part is `??:?`.

A pc in a codec or a plugin (they're loaded at run time) isn't in `rockbox.map`; the crash screen's address then falls
in the codec or plugin buffer.

## Versions

Quaver uses semantic versions `MAJOR.MINOR.PATCH`, starting at **0.2.0**. `QUAVER_VERSION` always holds the **next**
stable version. `quaver-beta` and `quaver` normally say the same, and betas are built as `<QUAVER_VERSION>-beta.<n>`.

| Bump | When | How |
|------|------|-----|
| **PATCH** (0.2.0 → 0.2.1) | The normal case: every stable release | **Automatic.** After `vX.Y.Z` is published, the workflow commits `QUAVER_VERSION` = `X.Y.(Z+1)` to `quaver` and merges `quaver` into `quaver-beta`. |
| **MINOR** (0.2.3 → 0.3.0) | Big or breaking changes only, for example a card layout (`.quaver/`, `.rockbox/`) or `config.yaml` change that needs the card or the companion set up again | By hand: a pull request into `quaver-beta` that sets `QUAVER_VERSION` to `X.(Y+1).0`. |
| **MAJOR** (0.x → 1.0.0) | When Quaver becomes a public product | By hand, the same way: `QUAVER_VERSION` = `1.0.0`. |

Nobody edits the version for a normal release. You only edit `QUAVER_VERSION` for a minor or major bump, and only in a
pull request:

```sh
git checkout -b version-0.3.0 origin/quaver-beta
echo 0.3.0 > QUAVER_VERSION
git commit -am "quaver: QUAVER_VERSION 0.3.0 (new card layout)"
git push -u origin version-0.3.0      # builds and tests; publishes nothing
gh pr create --base quaver-beta --fill
```

After it's merged, betas are `0.3.0-beta.N`, and the next promotion to `quaver` releases `v0.3.0`.

The automatic patch bump (the **bump** job) is careful:
- It only changes `QUAVER_VERSION` if `quaver` still says the version that was just released. A minor or major bump
  that reached `quaver` in the meantime is never overwritten.
- It only runs if the released commit is on `quaver`. Otherwise it warns, and you bump by hand.
- It doesn't release again. The commit (`quaver: QUAVER_VERSION X.Y.(Z+1) after vX.Y.Z [skip ci]`, by
  `github-actions[bot]`) is pushed with the workflow's own token, which never triggers workflows, and it carries
  `[skip ci]`.
- If the push loses a race with another commit, it retries up to 3 times. If it still fails, the job fails with an
  error telling you to set the version by hand. The release itself is already published by then.

Then it merges `quaver` into `quaver-beta` (`Merge quaver into quaver-beta after the release [skip ci]`), so the
branches don't diverge and the next betas are `X.Y.(Z+1)-beta.N`:
- That push doesn't start a run either, so it publishes no beta of its own. The next merge's beta has the new version.
- If both branches changed `QUAVER_VERSION` (a minor bump already merged into `quaver-beta`), `quaver-beta` keeps its
  own.
- Any other conflict, from something committed to `quaver` alone, stops the job with an error and pushes nothing.
  Then merge `quaver` into `quaver-beta` by hand.

## Turning stable releases on

Stable releases are **off** until the user turns them on. While they're off, a push to `quaver` builds and tests like
any branch and publishes nothing. That made it safe to merge the BRA-T11 workflow into `quaver`, and to bring
`quaver` up to `quaver-beta`'s state, without cutting a release nobody asked for.

To turn them on (repo admin), set the repository variable:

```sh
gh variable set QUAVER_STABLE_RELEASES --body true      # or Settings → Secrets and variables → Actions → Variables
```

It's read when a run starts, so it applies from the next push to `quaver`. Setting it doesn't publish anything by
itself: either promote (below), or publish what's already on `quaver` with
`gh workflow run release.yaml --ref quaver -f publish=true`. To turn them off again, run
`gh variable delete QUAVER_STABLE_RELEASES`.

**The first stable** will be `v0.2.0` (the `QUAVER_VERSION` in the repo now) with everything on `quaver-beta`
when you promote. It's marked *latest*, so stable companions (`brew install quaver`, `channel: stable`) offer it.
The `quaver` formula moves to it, and `QUAVER_VERSION` then becomes `0.2.1` on both branches. Beta users see it too:
`0.2.0` is newer than every `0.2.0-beta.N`, until the next beta, `0.2.1-beta.N`.

To push to `quaver` once without releasing, put `[skip release]` in the message of the last commit you push (for
example the merge commit).

## Promoting to stable

1. Make sure `quaver-beta` has what you want to release, and a beta of it has been tried. `QUAVER_VERSION` on
   `quaver-beta` is already the right version (for example `0.2.1`), unless you're making a minor or major bump (see
   [Versions](#versions)).
2. Merge `quaver-beta` into `quaver`, with a pull request (`gh pr create --base quaver --head quaver-beta`) or
   directly:

   ```sh
   git fetch origin
   git checkout quaver && git merge --ff-only origin/quaver
   git merge origin/quaver-beta
   git push origin quaver
   ```

3. Watch the run under *Actions → release*. It publishes `v0.2.1` with the three assets, updates the `quaver`
   formula, bumps `QUAVER_VERSION` on `quaver` to `0.2.2` and merges that back into `quaver-beta`. Run `git pull`
   on both branches afterwards.

To redo a failed stable release, fix the problem and re-run the workflow for that commit. An existing release gets
its assets replaced. The patch bump only happens once, because a re-run sees that `QUAVER_VERSION` has already moved
on.

## Compiler cache and skipped checks

Compiling the whole firmware took about 4.5 of a run's 6 minutes. BRA-T09 cut that down in two ways.

**Compiler cache.** The firmware is compiled through [ccache](https://ccache.dev). `tools/configure` uses ccache
whenever it's on `PATH`, and the run installs it. The ccache directory (`~/.ccache`, at most 300 MB; one full build is
about 25 MB) is kept in an Actions cache.
- **Key:** `ccache-erosq-v1-<toolchain hash>-<firmware tree>`. The firmware tree is a hash of every top-level entry
  of the commit except `companion/` and `docs/`, so a companion-only change keeps the key. Change `v1` in the
  workflow to throw every compiler cache away.
- **Restore:** the exact key, or else the newest entry with the same prefix: this branch's own first, then the
  default branch's, `quaver-beta` (restore-keys).
- **Save:** under the run's key, unless exactly that key was restored. A branch's entry speeds up its own later
  pushes. `quaver-beta`'s entry speeds up every other branch.
- **Seeded on `quaver-beta`:** every beta saves the compiler cache for its firmware tree on the default branch. Before
  BRA-T11, merges to `quaver` ran in a warm-up mode that only did this, and were never cancelled (BRA-T10). Now the
  newest of several quick merges completes and saves its tree. A cancelled one saved nothing, and the next branches
  restore the newest entry, which is still mostly hits. The weekly schedule restores it, like the toolchain, so it
  isn't evicted.
- **Cold cache:** no entry at all (a new toolchain, eviction, `v1` bumped) only means a full compile, as before. It
  is saved at the end of the run.
- **Correct, not stale:** ccache compares each compile's preprocessed input, compiler and flags, so a changed source
  or header always compiles again. No version is compiled into the firmware. `make zip` writes
  `.rockbox/quaver.version` (`<version>+<git short hash>`) fresh on every run, and the companion asset is a
  `git archive` of the commit. So a cached build can't carry an old version.

**Skipped companion checks.** On a feature branch, the run compares the pushed commit with `quaver-beta` from where
the branch forked (the GitHub compare API, `quaver-beta...<sha>`):
- **Skip:** if no changed or renamed file is under `companion/`, `go vet` and `go test` (and the Go setup) are
  skipped.
- **Run:** `quaver-beta`, `quaver`, manual runs, a compare that fails, or one listing 300 files (its limit) run
  them.
- **Logged:** the summary says which, and why.

**The firmware is never skipped.** Every published release must hold a firmware zip and a companion built from that
exact commit, labelled with its version, and every feature branch must show that it builds. So a companion-only
branch still builds the firmware. With its tree
unchanged, that's all cache hits and a relink.

**Timings** (GitHub's runners, push to done; the BRA-T09 measurement runs):

| Run | Compiler cache | Companion checks | Firmware compile | Build release assets | Whole run |
|-----|----------------|------------------|------------------|----------------------|-----------|
| Before (UTL-T13, B1-T17, B1-T15 branches) | none | run, ~30 s | | 198–273 s | 288–378 s |
| CI change only, cold cache | nothing restored (7 of 1676 hits) | skipped | 195 s | 202 s | 252 s |
| Firmware-only change, warm (the branch's own cache) | 1670 of 1676 hits | skipped | 46 s | 56 s | 106 s |
| Companion-only change (firmware tree unchanged) | 1670 of 1676 hits | run, 29 s | 46 s | 56 s | 136 s |

The 46 s left in a fully cached build is what ccache can't skip: generating headers, converting bitmaps and
language files, linking the firmware and the plugins, and the zip. A merge to `quaver` that changed the firmware
cost about the same in the old warm-up mode, without the zip. A merge that changes only docs or the companion costs
nothing beyond the lookups. (These were measured before BRA-T11; a beta from `quaver-beta` now costs what a branch
build costs.)

## Toolchain cache and sources

**Where the cache lives.** GitHub caches are per branch. A run can restore its own branch's caches and the **default
branch's** (`quaver-beta`), but no others.
- **Saved on `quaver-beta`:** the toolchain cache must exist on the default branch, or every new branch builds the
  toolchain again, in about 20 minutes. Every beta restores it, or builds and saves it on a miss. `quaver` restores
  it from `quaver-beta` too.
- **Kept fresh:** GitHub evicts a cache that hasn't been used for 7 days. Every branch run that restores it counts as
  a use, and the weekly schedule restores it too. *Actions → release → Run workflow* on `quaver-beta` (without
  **publish**) rebuilds it if it has gone.
- **Cheap when warm:** warm-up runs first check for the cache without downloading it (`lookup-only`), and stop there
  when it exists.
- **Restored everywhere:** every other branch then restores the same key from `quaver-beta`.
- **Schedules in a fork:** this repository is a fork, and GitHub keeps scheduled workflows off in forks until
  someone enables them in the *Actions* tab. Without that, only betas and manual runs warm the cache.
- **Check:** `gh cache list` should show an `rbdev-mipsel-v2-…` entry for `refs/heads/quaver-beta`.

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
4. Commit the manifest. The cache key changes with `rockboxdev.sh`, so the next beta (or the PR's own build) builds
   and caches the new toolchain.

## Building locally

`tools/quaver-release.sh <version>` produces the same `dist/` on any machine with the toolchain (see
[BUILDING.md](BUILDING.md)). For a beta's firmware, with Bluetooth, run it as
`QUAVER_EXTRA_DEFINES=-DQUAVER_BLUETOOTH tools/quaver-release.sh <version>`. `tools/quaver-version.txt` is only the fallback version for a plain `make zip`. CI always
passes the version explicitly.

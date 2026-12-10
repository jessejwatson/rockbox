# Quaver v1 — Plan

> **Quaver** is a working name. Rename it everywhere with one find-and-replace before release if needed.

Quaver is a fork of Rockbox for the **HiFi Walker H2** (the same hardware as the AIGO Eros Q, AGPTEK H3 and Surfans F20, Rockbox target `erosqnative`). It has two parts:

1. **Firmware.** Rockbox with a clean, modern light and dark theme, simpler menus and sensible defaults. You install it by copying files to the SD card.
2. **Companion app (`quaver`).** A Go command-line tool with a full-screen terminal UI, installed with Homebrew. When the player is plugged in, it syncs the chosen Navidrome libraries and playlists, favourites and play history.

This whole plan is built in **one PR**, as a series of commits, one or more per phase.

---

## 0. Working rules (for Claude Code)

- **Git:** pull the latest `main`, branch to `feature/v1`, commit per phase, push, and open one PR on Forgejo. Keep pushing to the same branch and PR until it's merged. Never push to `main`.
- **Never leave a long-running process running** (simulator, agent, servers) when you finish. Put the commands Jesse should run to test in the PR description.
- **Keep upstream changes small and easy to find.** Every change to an upstream Rockbox file gets a `/* quaver: <reason> */` comment and an entry in `docs/quaver/UPSTREAM-CHANGES.md` (file, what changed, why). This keeps future rebases on upstream Rockbox manageable.
- **Few dependencies.** The companion may use only the modules listed in §5.2. Any new one must be justified in the PR description.
- **Verify before relying.** §1 lists the assumptions to check first. Record what you find in `docs/quaver/FINDINGS.md`. If an assumption is wrong, take the closest working approach and note the change in the PR.
- **File conventions:** YAML files use `.yaml`, never `.yml`. Every UI (device theme and terminal UI) has a light and a dark mode.
- **Licence:** GPL-2.0-or-later throughout, to match Rockbox.

---

## 1. Assumptions to check first (Phase 0)

Check each one in the source tree or on a test build, then record the answer in `FINDINGS.md`:

| # | Assumption | Where to look |
|---|------------|---------------|
| A1 | Target name is `erosqnative` and it builds with the MIPS toolchain from `tools/rockboxdev.sh` | `tools/configure`, `tools/rockboxdev.sh` |
| A2 | LCD resolution and orientation (expected 320×240) | `firmware/export/config/erosqnative.h` (`LCD_WIDTH`, `LCD_HEIGHT`) |
| A3 | Whether the target has an RTC (`HAVE_RTC*`) | same config header |
| A4 | Filesystem support: FAT32 yes; exFAT expected **no** | `firmware/common/` FAT code |
| A5 | How scrobbling works in the current tree (core setting or `lastfm_scrobbler` plugin), the log path and the format (Audioscrobbler 1.1 `.scrobbler.log`) | `apps/plugins/`, `apps/settings_list.c` |
| A6 | How themes are built into `make zip` (`wps/WPSLIST`, `fonts/`, icon sets) | `wps/`, `fonts/`, `tools/` |
| A7 | Album art lookup order (`cover.jpg` in the track's folder is expected to work) and that progressive JPEGs are unsupported | `apps/recorder/albumart.c`, `apps/recorder/jpeg_load.c` |
| A8 | `tagnavi` custom file name and syntax, and whether the `mtime` tag can sort views | `apps/tagnavi.config`, `apps/tagtree.c` |
| A9 | Settings for the root menu order, database auto-update and directory cache | `apps/settings_list.c` |
| A10 | Main firmware file name loaded by the upstream bootloader (so the stock bootloader loads our build unchanged) | `bootloader/`, the target's boot code |
| A11 | Whether an SDL simulator builds for this target (used for theme screenshots) | `tools/configure` simulator option |
| A12 | Which hardware revisions upstream supports | upstream docs and `FINDINGS.md` |

---

## 2. Repository layout (additions)

```
companion/                  Go module for the `quaver` CLI and terminal UI
  cmd/quaver/main.go
  internal/config/          computer and device config (YAML)
  internal/keychain/        credential storage
  internal/subsonic/        Subsonic/OpenSubsonic client
  internal/device/          card detection, state file, locking, eject
  internal/sync/            planner and executor
  internal/scrobble/        .scrobbler.log parser and submitter
  internal/playlist/        m3u8 writer, favourites merge
  internal/art/             cover fetch and baseline re-encode
  internal/firmware/        install and update of the .rockbox folder
  internal/agent/           background watcher
  internal/tui/             Bubble Tea screens
  testdata/
docs/quaver/
  BUILDING.md  INSTALL.md  USING.md  FINDINGS.md  UPSTREAM-CHANGES.md  DESIGN.md
packaging/homebrew/quaver.rb    formula template (the real one lives in the tap)
tools/quaver-release.sh         builds the firmware zip and companion source tarball
.forgejo/workflows/release.yaml optional, runs on tags only
wps/quaver-light.* wps/quaver-dark.*   theme sources
fonts/ (Inter-based .bdf/.fnt at the chosen sizes)
icons/ (Quaver icon set)
```

---

## 3. Firmware

### 3.1 Install model (meets the copy-to-card criterion)

- **Bootloader:** use the **upstream Rockbox bootloader, unchanged**. It's installed once with Rockbox Utility or the upstream manual method. Quaver ships no bootloader and **never redistributes the stock firmware**.
- **Firmware:** the release zip holds a `.rockbox/` folder. Extract it to the card root and you're done. Updates work the same way, or through the companion app.
- Fresh installs boot straight into the Quaver theme because the **compiled defaults** are changed (§3.3), not a shipped `config.cfg`. That way updates never overwrite the user's settings.
- Add a version file at `.rockbox/quaver.version` (one line, semver plus git short hash), generated at build time.

### 3.2 Visual design

Write `docs/quaver/DESIGN.md` with the final values and simulator screenshots of each screen in both modes.

**Principles:** large readable type, generous spacing, one accent colour, album art as the hero image, minimal chrome, no visible scrollbars, at most two lines per list item.

**Font:** Inter (OFL), converted with Rockbox's font tools to anti-aliased `.fnt` files at three sizes (list, secondary and title). Pick the exact sizes for the resolution found in A2; around 14/18/24 px is expected for 320×240.

**Palettes:**

| Token | Light | Dark |
|-------|-------|------|
| background | `#F7F7F5` | `#111113` |
| foreground | `#1C1C1E` | `#F2F2F4` |
| secondary text | `#6E6E73` | `#9A9AA0` |
| accent | `#2F6FEB` | `#5B8CFF` |
| selection bar | accent at about 15% on background (solid colour) | accent at about 25% on background |

**Screens:**

- **Status bar (SBS):** thin. Play state on the left, time in the centre (if A3 confirms an RTC), battery % and icon on the right. Nothing else.
- **Lists:** solid-colour selection bar, a 16 px monochrome icon set in matching light and dark versions, and secondary text in the secondary colour.
- **Now Playing (WPS):** large square album art (about 60% of the height, left side in landscape). Title (large), artist and album (secondary) beside it. Thin progress bar with elapsed and remaining time along the bottom. A small "next track" line if it fits. Fallback art is a flat accent-coloured tile with a note glyph.
- **USB screen:** "Connected — syncing from your computer", in the theme style.
- **Lyrics:** if `lrcplayer` is available, style it to match.

**Appearance setting:** one setting, **Light / Dark / Auto**. Each option loads `quaver-light.cfg` or `quaver-dark.cfg`. *Auto* switches at configurable times (default 07:00 and 19:00) and appears only if A3 confirms an RTC; otherwise the option is hidden. This is a small C change in the settings code (document it in UPSTREAM-CHANGES).

### 3.3 Defaults and menus

Change only the **compiled defaults** for these settings:

- Theme: Quaver Light (WPS, SBS, font, colours, icon set, list selector style).
- Root menu order: **Now Playing → Music (database) → Playlists → Shortcuts → Settings**. Files, Plugins and System stay reachable under Settings → Advanced, or wherever upstream allows with the least change.
- Database: auto-update on boot **on**, directory cache **on**, scan limited to `/Music` and `/Playlists` if A9 allows.
- Scrobbling log **on** (whichever mechanism A5 finds).
- Default Shortcuts: Favourites (playlist), Recently Added (database view), Shuffle All.

**Database views** (custom tagnavi):

- **Artists** (album artist) → Albums (by year) → Tracks
- **Albums** (A–Z by album artist)
- **Songs** (A–Z)
- **Recently Added**: albums sorted by `mtime`, newest first. The companion sets each file's mtime to the Navidrome `created` date (§5.6), so this matches the server's order.
- **Most Played** and **Recently Played** (from the database's built-in play stats)

### 3.4 Build and release

- `docs/quaver/BUILDING.md` covers the toolchain install, configuring `erosqnative`, `make`, `make zip` and running the simulator.
- `tools/quaver-release.sh <version>`:
  1. Builds `erosqnative` and runs `make zip`.
  2. Injects `quaver.version`.
  3. Produces `quaver-<version>-erosq.zip`.
  4. Produces `quaver-companion-<version>.tar.gz` (the `companion/` folder only, so Homebrew doesn't download the whole Rockbox tree).
  5. Writes `SHA256SUMS`.
- `.forgejo/workflows/release.yaml` runs on `v*` tags, caches the toolchain, runs the script and uploads the assets to the Forgejo release. If the runner can't build the toolchain in a reasonable time, leave the workflow in but document the manual release steps in the PR.

---

## 4. On-card layout (owned by the companion)

```
/.rockbox/                 firmware (managed by the install and update steps)
/.quaver/
  device.yaml              this device's sync settings (user-editable, also edited by the terminal UI)
  state.json               sync manifest (companion-managed)
  sync.lock                present only during a sync
  tmp/                     partial downloads
  scrobbles/archive/       submitted scrobble logs
/Music/                    managed music (companion owns only the files in state.json)
/Playlists/                managed .m3u8 files, plus Favourites.m3u8
```

**Safety rule:** the companion only deletes files it has recorded in `state.json`. Anything else on the card is left alone.

### 4.1 `device.yaml`

```yaml
id: 3b0d6c1e-...           # generated on first setup
name: Jesse's H2
server: https://music.example.com   # must match a server profile on the computer
username: jesse
libraries: [1, 3]          # Navidrome music folder ids
playlists:
  mode: selected           # all | selected | none
  include: ["Gym", "Road Trip"]
favourites: true           # two-way sync with Navidrome stars
transcode:
  format: original         # original | opus | mp3
  bitrate: 160             # kbps, ignored for original
  lossless_only: true      # transcode only FLAC/ALAC/WAV sources
fill:
  enabled: false
  source: recent           # recent | random
  max_gb: 20
art_size: 240              # px, set to the WPS art size from §3.2
lyrics: true
reserve_mb: 500            # always keep this much free
eject_when_done: true
```

### 4.2 `state.json`

```json
{
  "version": 1,
  "device_id": "...",
  "server": "https://music.example.com",
  "last_sync": "2026-12-11T09:00:00Z",
  "transcode_profile": "original",
  "songs": {
    "<navidromeSongId>": {
      "path": "Music/Artist/Album (2019)/01-02 Title.flac",
      "size": 23456789, "suffix": "flac",
      "artist": "...", "album": "...", "title": "...",
      "album_id": "...", "source": "library|playlist|fill"
    }
  },
  "albums_art": { "<albumId>": "Music/Artist/Album (2019)/cover.jpg" },
  "favourites_base": ["<songId>", "..."]
}
```

Always write it atomically: write to a temp file, fsync, then rename.

---

## 5. Companion app

### 5.1 Commands

```
quaver                      full-screen terminal UI
quaver sync [--device PATH] [--dry-run] [--yes]
quaver agent                background watcher (run by `brew services`)
quaver install PATH         copy or update firmware onto a mounted card
quaver status               list detected devices and the last sync
quaver version
```

### 5.2 Allowed dependencies

`github.com/charmbracelet/bubbletea`, `bubbles` and `lipgloss` (terminal UI), `gopkg.in/yaml.v3` and `github.com/zalando/go-keyring`. Use the standard library for everything else (HTTP, JSON, MD5, image/jpeg, archive/zip, crypto/sha256).

### 5.3 Computer config

`~/.config/quaver/config.yaml` (on macOS too, for consistency):

```yaml
servers:
  - name: Home
    url: https://music.example.com
    username: jesse
update_feed: https://git.example.com/api/v1/repos/<owner>/<repo>/releases/latest  # default set by ldflags at build
agent:
  auto_sync: true
  notify: true
  watch_paths: []           # extra mount roots
```

**Credentials** go in the OS keychain (service `quaver`, account `<username>@<url>`), never on the card. If the server advertises the OpenSubsonic `apiKeyAuthentication` extension, prefer an API key. Otherwise use Subsonic token auth (`t = md5(password + salt)`), with the password stored in the keychain.

### 5.4 Subsonic client

Use these endpoints: `ping`, `getOpenSubsonicExtensions`, `getMusicFolders`, `search3` (empty query, paged with `musicFolderId`, to list all songs; fall back to `getAlbumList2` + `getAlbum`), `getPlaylists`, `getPlaylist`, `getStarred2`, `star`, `unstar`, `scrobble` (with `time` and `submission=true`), `download`, `stream` (with `format` and `maxBitRate` for transcoding), `getCoverArt` (with `size`), and `getLyricsBySongId` (only if the extension is present).

The client needs request timeouts, retries with backoff on 5xx and network errors, clear errors for bad credentials, and at most 4 parallel downloads.

### 5.5 Device detection

- **macOS:** watch `/Volumes/*`.
- **Linux:** watch `/run/media/$USER/*`, `/media/$USER/*` and `/media/*`, plus `watch_paths`.
- A device is a mount that contains `.quaver/device.yaml`. A mount with `.rockbox/` but no `.quaver/` is offered for setup in the terminal UI and never auto-synced.
- Check the filesystem. If it's exFAT or NTFS, warn that Rockbox needs FAT32 (subject to A4) and show the right format command for the OS. **Never format automatically.**

### 5.6 Sync algorithm

1. **Lock:** create `.quaver/sync.lock` (pid, host, time). Treat a lock older than 1 hour as stale.
2. **Load** `device.yaml` and `state.json`, sign in, and check the server is reachable.
3. **Upload first:**
   1. Parse the scrobble log and match each entry to a song id using `state.json` (artist + album + title, with search as a fallback). Submit only `L` (listened) entries. If the device clock looks wrong (a time in the future or before 2020), submit without a timestamp and log a warning. On success, archive the log and truncate it.
   2. Merge favourites three ways: the base is `favourites_base`, the device side is `Playlists/Favourites.m3u8`, the server side is `getStarred2`. Apply device adds and removes with `star` and `unstar`. If both sides changed the same song, the server wins.
4. **Plan:** build the wanted set = songs in the selected libraries + songs in the selected playlists + favourites + fill picks. Diff it with `state.json` to get add, remove and replace lists. A song is replaced if its size or suffix changed, or the transcode profile changed. Estimate transcoded sizes from bitrate × duration × 1.05.
5. **Space check:** free space − reserve must cover adds − removes. If it doesn't, drop fill picks first; if it still doesn't fit, stop with a clear message before changing anything.
6. **Remove** the managed files that are no longer wanted, and any folders that become empty.
7. **Download** each file to `.quaver/tmp/<id>.part`, fsync, then rename to its final path.
   - **Path:** `Music/<AlbumArtist>/<Album> (<Year>)/<Disc>-<Track> <Title>.<ext>`. Clean names for FAT32: strip `<>:"/\|?*` and control characters, trim trailing dots and spaces, and keep each part ≤ 100 characters and the full path ≤ 240.
   - **mtime:** set to Navidrome's `created` date (this drives Recently Added).
   - **Tags:** after a transcoded download, check the file still has artist, album and title tags. If Navidrome's transcoding dropped them, write them with a minimal built-in OpusTags/ID3v2 writer, and record this in FINDINGS.
8. **Album art:** for each album, call `getCoverArt` at `art_size`, re-encode as a **baseline** JPEG with the standard library, and write `cover.jpg` in the album folder.
9. **Lyrics:** if enabled and available, write `<track>.lrc` next to the track.
10. **Playlists:** write `Playlists/<name>.m3u8` with **relative** paths (`../Music/...`), UTF-8, and `#EXTM3U` / `#EXTINF` lines. Rewrite `Favourites.m3u8` from the merged set. Remove the managed playlists that are no longer selected.
11. **Commit:** write `state.json` atomically and update `favourites_base`.
12. **Finish:** remove the lock, send a notification (macOS: `osascript display notification`; Linux: `notify-send` if present) and eject if set (macOS: `diskutil eject`; Linux: `udisksctl unmount` then `power-off`, falling back to `gio mount -u`).

**Rules:**

- Each step can be interrupted safely and a re-run resumes it.
- `--dry-run` prints the plan without changing anything.
- Everything is logged to `~/Library/Logs/quaver/` (macOS) or `~/.local/state/quaver/` (Linux).

**Fill:** pick whole albums (recent = by `created`, newest first; random = shuffled) from the selected libraries until `max_gb` or the space limit is reached. Mark them `source: fill` and swap them out on each sync. Never remove songs the user explicitly selected.

### 5.7 Agent

- `quaver agent` polls the mount roots every 3 seconds. When a device appears, it waits 2 seconds, then runs one sync per mount (it won't re-sync until the card is removed and reconnected).
- It respects `agent.auto_sync`. Syncs started from the terminal UI or the agent can't run at the same time, thanks to the lock.
- Homebrew formula: `service do run [opt_bin/"quaver", "agent"]; keep_alive true; log_path ...`.

### 5.8 Terminal UI

Use full-screen Bubble Tea with **light and dark colours that adapt** to the terminal background (lipgloss `AdaptiveColor`), using the same palette as §3.2. Navigation is keyboard-first (arrow keys or `j`/`k`, `enter`, `esc`, `?` for help) with mouse support where it's easy.

**Screens:**

1. **Home:** detected devices (name, mount, last sync, free space, firmware version), servers, agent status.
2. **Servers:** add (URL, username, password or API key) → test → save; edit; sign out (removes the keychain entry).
3. **Device settings:** pick the server, a library checklist with sizes, a playlist checklist, favourites on/off, transcode, fill, lyrics, art size, reserve, eject. Saves to `device.yaml`.
4. **Set up a new card:** offered for a card with `.rockbox/` but no `.quaver/`. It checks the filesystem, offers to install or update the firmware (§5.9), creates `device.yaml`, then opens Device settings.
5. **Sync:** shows the plan summary (adds, removes, sizes) → confirm → progress (overall bar, current file, speed) → result, with the log viewable.
6. **Updates:** card firmware version vs the latest release → update. Also shows the companion version (updates through `brew upgrade`).

### 5.9 Firmware install and update

1. Fetch `update_feed` and download the `quaver-*-erosq.zip` asset.
2. Check it against `SHA256SUMS`.
3. Extract to `.quaver/tmp/fw/`, then **overwrite only the files in the zip**, keeping the user's files in `.rockbox` (config, database `.tcd` files, bookmarks).
4. Write `quaver.version` last.

The firmware is never touched during a library sync unless the user asks.

---

## 6. Packaging

- `packaging/homebrew/quaver.rb` is a template for the existing Homebrew tap:
  - source URL = the `quaver-companion-<version>.tar.gz` release asset, plus sha256
  - `depends_on "go" => :build`
  - `go build` with ldflags for the version and the default `update_feed`
  - the `service` block from §5.7
  - a `test do` that runs `quaver version`
- Building from source avoids Gatekeeper quarantine problems on macOS.
- Supported platforms: macOS (Apple Silicon and Intel) and Linux via Homebrew. Windows is out of scope for v1.

---

## 7. Testing

**Companion (`go test ./...`, no network):**

- A fake Subsonic server (`httptest`) with fixtures covering folders, search paging, playlists, stars, scrobble capture, download/stream with sizes, cover art (including a *progressive* JPEG input) and lyrics.
- Sync tests against a temp directory acting as the card: a fresh sync, an incremental sync, removal, transcode profile change, an interrupted sync resuming, not enough space, unmanaged files left alone, and fill rotation.
- Unit tests: path cleaning (Unicode, reserved characters, length limits), m3u8 writer (relative paths), scrobble log parser (header variants, bad lines), the three-way favourites merge, and state file round trips.
- A terminal UI smoke test: models start and render in both light and dark profiles without panics.

**Firmware:**

- `erosqnative` builds cleanly and `make zip` contains the theme, fonts, icons and `quaver.version`.
- If A11 holds, the simulator builds; capture screenshots of the main menu, lists, Now Playing, the USB screen and settings, in light and dark, into `docs/quaver/screenshots/`.

**Manual on-device checklist** (in `docs/quaver/USING.md`, for Jesse):

1. Clean install: boots straight into the theme.
2. Appearance switching works.
3. The database builds after a sync.
4. Recently Added order matches Navidrome.
5. Album art shows.
6. Playlists play.
7. Favouriting on the device reaches Navidrome after the next sync.
8. Scrobbles appear in Navidrome.
9. A firmware update keeps the user's settings.

---

## 8. Phases (one PR, a commit series)

| Phase | Work | Done when |
|-------|------|-----------|
| 0 | Toolchain, first upstream build, verify A1–A12, write `FINDINGS.md` and `BUILDING.md` | Clean upstream `erosqnative` build, findings recorded |
| 1 | Branding, version file, compiled defaults, root menu, tagnavi views | Builds; defaults visible in the simulator or a settings dump |
| 2 | Fonts, icons, light and dark themes, USB screen, `DESIGN.md` | Screenshots in both modes |
| 3 | Appearance setting (C) | Switching works in the simulator; change logged in UPSTREAM-CHANGES |
| 4 | Companion skeleton: config, keychain, Subsonic client, CLI | Client tests pass against the fake server |
| 5 | Sync core: plan, space check, download, paths, mtime, state, lock | Sync tests pass |
| 6 | Playlists, favourites, scrobbles, art, lyrics, fill, tag check | Feature tests pass |
| 7 | Agent, notifications, eject | Agent detects a fake mount in tests |
| 8 | Terminal UI (all screens) | Smoke tests pass; manual run instructions in the PR |
| 9 | Firmware install and update in the companion | Tests using a local zip and checksum |
| 10 | Release script, Forgejo workflow, Homebrew template | Script produces all assets locally |
| 11 | Docs (`INSTALL`, `USING`), final checks, PR description | Everything in §9 is met |

---

## 9. Definition of done (v1)

- A user can: install the upstream bootloader once → extract the Quaver zip to a FAT32 card → `brew install` → run `quaver`, add their Navidrome server and set up the card → plug the card in and have it sync with no further input.
- The device boots into a clean light or dark theme with simple menus and working library views, including Recently Added.
- Sync covers the selected libraries, playlists, two-way favourites, scrobbles, art, lyrics and optional fill. It's safe to interrupt and never touches unmanaged files.
- Firmware updates through the companion keep user settings.
- All tests pass. `FINDINGS.md`, `UPSTREAM-CHANGES.md`, `BUILDING.md`, `INSTALL.md`, `USING.md` and `DESIGN.md` are complete.
- The PR description lists: any changed assumptions, the commands for Jesse to test locally, and the manual device checklist.

---

## 10. Out of scope for v1 (later ideas)

Windows support · Bluetooth audio · two-way ratings sync · uploading playlists made on the device · podcasts and internet radio · more than one server per card · auto-switching appearance on devices without an RTC · a GUI companion · signed macOS binaries outside Homebrew.

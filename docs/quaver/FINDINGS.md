# Quaver — Findings (Phase 0)

These are the answers to the assumptions in plan.md §1, checked against this source tree (branched from upstream
`81703b36b2`). If an answer changed the plan, the **Plan impact** line says how.

| # | Assumption | Result |
|---|------------|--------|
| A1 | Target `erosqnative`, MIPS toolchain | **Confirmed.** `tools/configure` target 247 `erosqnative` (`EROS_QN`, 32 MB RAM, output `rockbox.erosq`). It needs `mipsel-elf-gcc` **9.5.0** + binutils 2.38, built with `tools/rockboxdev.sh --target=i` (`m` is m68k; an earlier version of this file said `m`). |
| A2 | LCD 320×240 | **Confirmed.** `LCD_WIDTH 320`, `LCD_HEIGHT 240`, `LCD_DEPTH 16` (RGB565), landscape. |
| A3 | RTC | **Yes.** `CONFIG_RTC RTC_X1000`. So the clock in the status bar and Appearance *Auto* are both available. |
| A4 | FAT32 yes, exFAT no | **Confirmed.** `firmware/common/fat.c` is the only filesystem driver: FAT32, plus FAT16 (`HAVE_FAT16SUPPORT`). There is no exFAT driver (the only `exfat` string is in the hosted Hiby USB code, which this target doesn't use). Cards over 32 GB must be formatted FAT32 by hand. |
| A5 | Scrobbling | **Changed.** Scrobbling is the core setting **`play log`** (`global_settings.playback_log`, *Settings → Playback → Logging*), off upstream. When it's on, the firmware appends one line per track to **`/.rockbox/playback.log`**: `<unix_ts>:<elapsed_ms>:<length_ms>:<full path>`. Lines starting with `#` are comments. Above ~512 KB the file rotates to `/.rockbox/playback_0001.log`, `_0002`, and so on. Tracks under 500 ms aren't logged. The `lastfm_scrobbler` plugin only *converts* that log to an Audioscrobbler 1.1 `/.scrobbler.log` when the user runs it by hand. **Plan impact:** Quaver turns `play log` on by default, and the companion should read `playback*.log` (matching by path against `state.json`) and accept `.scrobbler.log` as a fallback. Jim has been told. |
| A6 | How themes get into `make zip` | `tools/buildzip.pl` runs `wps/wpsbuild.pl` over `wps/WPSLIST`. Each `<theme>` section produces `.rockbox/themes/<name>.cfg` and copies `<name>.wps/.sbs` and the `wps/<name>/*.bmp` images. Theme fonts and the fonts named in `%Fl(...)` are converted from `fonts/<name>.bdf` with `convbdf`. The full font pack (`fonts/*.bdf`) is only in `make fullzip`/`fontzip`; plain `make zip` ships just the fonts the themes use. Iconsets are copied from `icons/`. **Plan impact:** Inter is shipped as anti-aliased `.fnt` files made with `tools/convttf` (BDF is 1-bit only), so `copythemefont()` now copies a ready-made `fonts/<name>.fnt` when one exists (a small `quaver:` change). |
| A7 | Album art | `cover.jpg` in the track's folder **works**. The order (`apps/recorder/albumart.c`) is `<track>.jpg`, `<album>.jpg`, `cover.{jpeg,jpg,bmp}`, `folder.jpg`, then `../`, then `/.rockbox/albumart/`. **Progressive JPEG:** this tree *does* decode progressive JPEGs, but at reduced quality (DC plus first AC scans, at 1/8 to 1/2 scale, and refinement scans are skipped), so **baseline is still the right choice**, as the plan says. |
| A8 | tagnavi | Upstream ships `/.rockbox/tagnavi.config`. `/.rockbox/tagnavi_user.config` replaces it completely if present, and `tagnavi.config` also `%include`s `/.rockbox/tagnavi_custom.config`. `mtime` exists as a numeric database tag (`tag_mtime`) but **was not exposed** to tagnavi. **Plan impact:** a one-line `quaver:` change in `apps/tagtree.c` adds `mtime` to the tag table, so formats can sort by it. Quaver ships its views as the built-in `tagnavi.config` (so the "Edit Menus"/custom file still works for users). |
| A9 | Root menu, DB auto-update, dircache, scan paths | `root menu order` is a custom setting (`apps/root_menu.c`, `menu_table[]`, default = table order). `tagcache_autoupdate` (default off), `dircache` (default **on** already), `database scan paths` (`DEFAULT_TAGCACHE_SCAN_PATHS`, default `/`, colon-separated) all exist. **Plan impact:** none. Scan paths default to `/Music:/Playlists`. |
| A10 | File loaded by the bootloader | `bootloader/x1000/boot.c` loads `BOOTFILE` = **`/.rockbox/rockbox.erosq`**. Quaver keeps the same name and output, so the stock upstream bootloader loads it unchanged. |
| A11 | SDL simulator | **Yes.** `tools/configure --target=erosqnative --type=s` builds with host gcc + SDL2 (checked: clean build in about 3 minutes on 10 cores). Screenshots are taken headless with Xvfb + xdotool (see BUILDING.md). |
| A12 | Hardware revisions | Upstream supports **HW1–HW5**: the AXP192 PMU on HW1–HW3 and a different PMU on later units, chosen at runtime (`eros_qn_pmu_type`). The LCD init code covers the original panel, the "new display" (Eros Q 2.1 / **HiFi Walker 1.7+** / Surfans v3.2) and Surfans v3.6 (colour inversion). One build covers all of them, and Quaver changes none of this code. |

## Other notes

- **Shortcuts (§3.3):** upstream shortcut types are `setting`, `apply`, `debug`, `browse`, `playlist menu`, `separator`,
  `shutdown`, `reboot`, `time` and `file`. None of them can open a database view or start "shuffle all". **Plan impact:**
  the Quaver default shortcuts (written to `/.rockbox/shortcuts.txt` on first boot only, if the file is missing) are
  *Favourites* (`file: /Playlists/Favourites.m3u8`), *Playlists* (`browse: /Playlists/`) and *Music folder*
  (`browse: /Music/`). *Recently Added* and *Shuffle All* are the first two entries of the **Music** database menu
  instead.
- **Database formats on album levels (found in phase 2):** numeric tags (`year`, `mtime`) in a tagnavi format on an
  album or artist level read -2, so "Album (Year)" sorting and Recently Added came out in the wrong order. The cause is
  in `apps/tagcache.c` `get_next()`: on a filtered search it replaced the matching track's index with the unique-tag
  entry's index, which isn't valid. It's fixed behind `QUAVER`, and the fix is an upstream candidate. A related upstream
  quirk is still there: `[All tracks]` on a formatted level shows tracks with that level's format.
- **Toolchain and real build:** once `mirrors.kernel.org` and `gcc.gnu.org` were reachable, `rockboxdev.sh --target=i`
  built mipsel-elf gcc 9.5.0 (Debian also needs `libtool-bin`, not just `libtool`). `erosqnative` then builds with no
  new warnings, and `tools/quaver-release.sh 0.1.0` produces all three assets in about 2 minutes on 10 cores.
- **`make zip` model name:** `buildzip.pl` receives `-m "erosqnative"` with the quotes included, so the phase 1
  `eq "erosqnative"` checks never matched, and the zip had upstream's `tagnavi.config` and no `quaver.version`. They now
  use `=~ /erosqnative/` like upstream's own checks, and the release script checks both files.
- **Forge:** the plan says Forgejo, but the remote is **GitHub**, so the workflow is `.github/workflows/release.yaml`
  (GitHub Actions + `gh release upload`).

- **Theme picker (UTL-T01):** each theme needs its own bitmap folder (`wps/quaver-<style>-<mode>/`), even a placeholder
  that reuses another theme's skins. `wpsbuild.pl` installs the skins as `<theme name>.<ext>` and copies the bitmaps
  they name from `wps/<theme name>/`. The skins themselves can be shared, so the Orbit and Tiles `WPSLIST` entries
  point at the Line skins.
- **Renamed themes on updated cards:** `config.cfg` only stores settings that differ from their defaults
  (`SETTINGS_SAVE_CHANGED`).
  - A card updated from 0.1.x that was left on the defaults (Light) has no theme or Appearance lines saved, so it
    boots into the new compiled defaults: **Line Dark**.
  - A card switched to Dark or Auto keeps `appearance:` and its old `wps: …/quaver-dark.wps`, colours and icons.
    It goes on showing the old theme (its files are still on the card, because updates only overwrite) until the user
    changes Theme or Mode.
  - The old `themes/quaver-light.cfg`, `quaver-dark.cfg` and `wps/quaver-light*`/`quaver-dark*` files are harmless
    leftovers, and the companion could delete them later.
- **Simulator settings:** the SDL simulator writes `config.cfg` only on a clean shutdown, and closing the window
  doesn't count. So `tools/quaver-screenshots.sh` writes each theme's `config.cfg` itself for the tours. Theme
  switching is shown in one live session (`first-boot`, `appearance`, `switched` shots).
- **Controls (UTL-T05):** the H2's centre button is `BUTTON_PLAY`, so "OK" in the designs is PLAY: OK = `PLAY|REL`,
  hold OK = `PLAY|REPEAT`. Before UTL-T05, hold OK in lists was the list/tree hotkey (off by default, so it did
  nothing), and on Now Playing it was already the Quickscreen. The wheel on Now Playing ran the WPS hotkey (*View
  Playlist*). Hold BACK → Now Playing (`ACTION_TREE_WPS`) was already mapped for lists, the tree and every menu
  (the main menu falls through to the tree and list contexts), but not inside a setting's value screen.
  - erosqnative has no `HAVE_WHEEL_ACCELERATION`, and a wheel step is a plain `SCROLL_FWD`/`SCROLL_BACK` event (no
    REPEAT), so "spinning fast" is measured: 4 steps in a row, each within 1/12 s of the last.
  - The Quickscreen's bottom item always steps backwards (`gui_quickscreen_do_button()`, `previous = true`), so the
    sleep timer sits at the top, where a press adds 15 minutes, and the on/off EQ at the bottom.
  - A `struct viewport` on the stack must be zeroed before `viewport_set_fullscreen()`: `lcd_init_viewport()`
    dereferences a non-NULL `vp->buffer`.
  - Fonts reach the release zip only when a theme names them (`wpsbuild.pl`), so the jump letter's
    `48-Inter-SemiBold-Caps.fnt` is copied by `tools/buildzip.pl`'s Quaver block. It holds space to Z only (`#`,
    digits, capitals); other first letters, and a card without the file, use the UI font.

## Companion (from Jim, B1-T02)

- **Scrobbles:** the core play log has no listened/skipped flag, so the companion counts a play when
  `elapsed ≥ min(length / 2, 4 min)`, which is the Last.fm rule. After a successful submit it archives the logs to
  `.quaver/scrobbles/archive/<UTC stamp>-<name>`, truncates `playback.log` and `.scrobbler.log`, and deletes the rotated
  `playback_NNNN.log` files.
- **Tags after transcoding:** if a transcoded download is missing artist, album or title, the built-in OpusTags/ID3v2
  writer fills them in. **Unverified:** whether Navidrome actually drops tags when transcoding. This was only tested
  against the fake Subsonic server.
- **Not yet verified against a real Navidrome:** OpenSubsonic API-key auth and `getLyricsBySongId`.
- **Platforms:** only tested on Linux in the sandbox. Untested on macOS: the keychain, `/Volumes` detection, `osascript`
  notifications and `diskutil eject`. Linux eject (`udisksctl`/`gio`) and `notify-send` are untested on real
  hardware. On Linux, `go-keyring` needs a Secret Service (gnome-keyring or KWallet over D-Bus). Without one, for
  example on a headless machine, saving credentials fails, and there is no file fallback.

## Podcasts on companion-made cards (B1-T48)

A robustness pass over the B1-T43 player code (`apps/quaver_podcasts.c`), in the simulator, with `/Podcasts` and
`/.quaver` on a FAT32 image (mounted with `fusefat`, case-insensitive like the card, with FAT's long-name limits) and
a tree made by the companion's own rules (`CleanPart`, `EpisodePath`, `withSuffix`), no user input.

| Case | Result |
|------|--------|
| `&`, `'`, quotes and `\|` in names | The companion drops `"` and `\|`; `&` and `'` list and play. |
| Emoji, Japanese, Korean, Arabic, Greek, Cyrillic | List, play and keep their state. Greek and Cyrillic show; **emoji, CJK, Korean and Arabic draw nothing**: Quaver's Inter fonts stop at U+203A (see below). |
| Names cut at `MaxPath` (240) | A 240-character Latin path lists and plays. |
| Names over 255 UTF-8 bytes | FAT's long name is skipped and the 8.3 name shows (`______~1`, `2026-0~1`): stock `fat.c` limits a long name to 255 UTF-8 bytes, the companion counts 100 characters (300 bytes in CJK). See below. |
| Key suffix ` [1a2b3c]` | **Fixed:** shown in the title before; now hidden. |
| `0000-00-00` | **Fixed:** shown as the date before; now none ("New"), and sorted last. |
| Show without `cover.jpg` | Now Playing shows the no-art tile. |
| Empty show folder | "No episodes yet", then back to the shows. |
| Stray `notes.txt`, `._*.mp3`, `.DS_Store`, `*.mp3.part`, `*.part` | None listed or counted (the companion's own `.part` files are in `/.quaver/tmp`, not `/Podcasts`). |
| Two episodes the same day | Both listed, by title Z to A. |
| 50 episodes; 20 shows; 22 × 50 = 1100 episodes | Listed in order, with *Jump to top* at the end. |
| State file missing / empty | Everything *New*; an empty file gets the header at boot. |
| CRLF, BOM, garbage lines, a cut-off last line | Skipped (the cut-off line, which has its length, is kept as not played). |
| Duplicate paths | The last line wins (as the companion reads it). **Fixed:** the prune kept every copy; now it writes one, with the last line's values. |
| Path without the leading `/`, with `\`, or in another case | **Fixed:** such lines were dropped, or didn't match their file (and a save added a second line); now they match, as in the companion, and a save replaces them. |
| A 2000- and a 5000-character line | **Fixed:** the line was read in pieces; now skipped whole (the next line is read). |
| 1100 lines (more than the 1024 cached) | **Fixed:** past 1024 an episode showed *New* and started from 0. Now 2048 are cached, and past that a path is looked up in the file (right, but slower). |
| Sync over USB removes the playing episode | Its position is saved as USB stops playback, its line goes at the prune after USB, *Player* finds nothing to resume; no crash. |
| Resume across music and a power off, with 1100 lines | Resumed where it stopped each time. |
| Memory | No allocation: static buffers only, and `playlist_create(NULL, NULL)` takes no buffer. |

Also changed: if a rename can't replace the state file (FUSE FAT in these tests; Rockbox's FAT does replace it),
the file is removed and the rename tried again; the temp file is removed before it's written.

**Not fixed here (other owners):**

- **Companion, long names:** `CleanPart` / `EpisodePath` limit names in characters (100 a part, 240 a path), but
  Rockbox's FAT reads a long name only up to 255 UTF-8 bytes and opens paths up to 259 bytes (`MAX_PATH`). A part
  of 100 CJK characters (300 bytes) lists as its 8.3 short name; a long path in a multi-byte script can't be
  opened (the firmware leaves it out). The limits should count UTF-8 bytes: a part ≤ 255, the path ≤ 259 with the
  leading `/`.
- **Fonts:** the theme fonts (Inter, to U+203A) have no emoji, CJK, Hangul or Arabic glyphs, so such titles draw
  nothing (the date line still shows). This is the same for songs.

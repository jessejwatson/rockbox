# Using Quaver

## Companion

The companion is the `quaver` command on your computer. It copies music from a
Navidrome (Subsonic) server onto the player's card, and sends plays and
favourites back to the server.

### Install

macOS (Apple Silicon or Intel) and Linux, through Homebrew:

```sh
brew install <owner>/<tap>/quaver
brew services start quaver     # optional: sync whenever the card is plugged in
```

To build it yourself instead, you need Go:

```sh
cd companion && go build -o quaver ./cmd/quaver
```

### Commands

```
quaver                      full-screen terminal UI
quaver sync [--device PATH] [--dry-run] [--yes]
quaver agent                background watcher (run by brew services)
quaver install PATH         copy or update firmware onto a mounted card
quaver status               list detected devices and the last sync
quaver version
```

### First run

1. Run `quaver`. Open **Servers**, add your server URL, username and password
   (or API key), then test and save. The password or API key goes in the OS
   keychain (service `quaver`), never on the card.
2. Plug in the card. A card with `.rockbox/` but no `.quaver/` shows up as a
   new card. Choose **Set up a new card** to install or update the firmware and
   create `.quaver/device.yaml`.
3. In **Device settings**, choose the server, libraries, playlists, favourites,
   transcoding, fill, lyrics, art size, reserve space and eject when done.
4. Choose **Sync**. It shows the plan (adds, removes, sizes) and asks before it
   changes anything.

Use `quaver sync --dry-run` to see the plan from the command line without
changing anything.

### What a sync does

- **Uploads first.** It sends songs you listened to (from the player's
  playback logs) to the server as scrobbles, then merges favourites both ways.
  If you changed the same song on both sides, the server wins.
- **Copies music** to `Music/<Album Artist>/<Album> (<Year>)/`, with
  `cover.jpg` in each album folder and `.lrc` lyrics if you turned them on.
  Each file's date is set to when it was added to Navidrome, so the player's
  Recently Added matches the server.
- **Writes playlists** to `Playlists/*.m3u8`, including `Favourites.m3u8`.
- **Removes** music and playlists it manages that you no longer selected. It
  never touches files it didn't put there.
- **Checks space first.** If everything won't fit, it drops fill albums first.
  If it still won't fit, it stops before changing anything.

A sync can be interrupted (unplugging the card, Ctrl-C) and the next run picks
up where it stopped. Only one sync runs at a time per card.

### Favourites on the player

`Playlists/Favourites.m3u8` on the card is your favourites list. Add or remove
songs on the player, and the next sync stars or unstars them on the server.

### Fill

Fill tops up the card with whole albums from your selected libraries, either
the most recently added or a random pick, up to `max_gb`. Fill albums are
swapped for new ones on each sync. Songs you selected yourself are never
removed to make room.

### Background sync

`brew services start quaver` runs `quaver agent`. It watches for the card and
syncs once each time it's plugged in (if `auto_sync` is on), then notifies you
and ejects the card if you asked it to. Turn it off with
`brew services stop quaver`.

### Firmware updates

The **Updates** screen compares the card's firmware with the latest release
and installs it. You can also run `quaver install /path/to/card`. It checks
the download against `SHA256SUMS` and only overwrites the files in the
release, so your settings, database and bookmarks are kept. A library sync
never changes the firmware.

Update the companion itself with `brew upgrade quaver`.

### Card format

Rockbox needs the card formatted as FAT32. If the card is exFAT or NTFS, the
companion warns you and shows the command to reformat it. It never formats
anything itself.

### Files

| What | Where |
| --- | --- |
| Computer settings | `~/.config/quaver/config.yaml` |
| Passwords and API keys | OS keychain, service `quaver` |
| Card settings | `.quaver/device.yaml` on the card |
| Sync state | `.quaver/state.json` on the card |
| Logs (macOS) | `~/Library/Logs/quaver/` |
| Logs (Linux) | `~/.local/state/quaver/` |

Example `config.yaml`:

```yaml
servers:
  - name: Home
    url: https://music.example.com
    username: jesse
agent:
  auto_sync: true
  notify: true
  watch_paths: []     # extra folders where cards get mounted
```

`update_feed` is set when the companion is built and normally doesn't need
changing.

### Troubleshooting

- **"server rejected the username, password or API key"**: edit the server in **Servers** and enter the password
  or API key again.
- **Card not detected**: the companion looks in `/Volumes` (macOS) and
  `/run/media/$USER`, `/media/$USER` and `/media` (Linux). Add other mount
  folders to `watch_paths`, or pass `--device PATH`.
- **"another sync is running on this card"**: another sync holds `.quaver/sync.lock`. A lock
  older than an hour is ignored.
- **Not enough space**: lower fill `max_gb`, turn on transcoding, or select
  fewer libraries or playlists.

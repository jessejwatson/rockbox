# Installing Quaver on the HiFi Walker H2

Quaver is Rockbox with a new look and defaults. It runs on the Rockbox `erosqnative` target: HiFi Walker H2, AIGO
Eros Q / Eros K, AGPTEK H3 and Surfans F20, all hardware revisions that upstream Rockbox supports.

You install the **upstream Rockbox bootloader** once. After that, installing or updating Quaver just means copying a
`.rockbox/` folder onto the card. Quaver ships no bootloader and no stock firmware.

## 1. Card

Use a microSD card formatted as **FAT32**. Rockbox can't read exFAT or NTFS, and most cards over 32 GB come as exFAT.

- macOS: `diskutil list`, then `sudo diskutil eraseDisk FAT32 QUAVER MBRFormat /dev/diskN` (this erases the card).
- Linux: `sudo mkfs.vfat -F 32 -n QUAVER /dev/sdX1` (this erases the partition).
- Windows can't format cards over 32 GB as FAT32 from Explorer. Use a tool such as *guiformat*.

The companion (`quaver`) checks the format and shows how to reformat the card. It never formats anything itself.

## 2. Bootloader (once)

Install the upstream Rockbox bootloader for the Eros Q family. You can do it either way:

- **Rockbox Utility** (easiest): choose the *AIGO Eros Q / Eros K (native)* device, which also covers the HiFi Walker
  H2, AGPTEK H3 and Surfans F20, and install only the **Bootloader**.
- **By hand:** follow the upstream manual for the Eros Q native port (patch the original firmware update file with the
  Rockbox bootloader and flash it through the player's own update menu).

The bootloader keeps the original firmware. It loads `/.rockbox/rockbox.erosq` from the card. The upstream manual
explains how to start the original firmware instead.

## 3. Firmware

1. Download `quaver-<version>-erosq.zip` from the latest release (and `SHA256SUMS` if you want to check it:
   `shasum -a 256 -c SHA256SUMS --ignore-missing`).
2. Extract it to the **root of the card**. You get a `.rockbox/` folder next to your music. (On macOS the folder is
   hidden in Finder; press ⌘⇧. to show it.)
3. Eject the card, put it in the player and power on.

On a card without settings, Quaver starts straight in the **Line Dark** theme with the Quaver menus. You don't
need to copy a `config.cfg`.

Alternatively, `quaver install /path/to/card` from the companion downloads, checks and installs the latest release
for you.

To install a zip you downloaded yourself: `quaver install /path/to/card --zip ~/Downloads/quaver-<version>-erosq.zip`.
It checks the zip against a `SHA256SUMS` next to it that lists it (an older one, or a browser's `SHA256SUMS (1)`, can
be there too). If none does, it downloads that release's own `SHA256SUMS`. If that fails as well, the error gives the
exact URL to download it from.

**"GitHub is limiting update checks from this network".** The companion reads its update feed from GitHub's download
servers, which don't limit it. Only if those can't be reached does it ask GitHub's API, which allows 60 requests an
hour per network address, shared by everyone behind it (a school, an office). Then it says when to try again. Meanwhile
use the zip as above, or give the companion a GitHub token: it uses `GITHUB_TOKEN` (or `QUAVER_GITHUB_TOKEN`) if set,
else the GitHub CLI's login (`gh auth token`), for 5,000 requests an hour. It's never stored or logged.

## 4. Music

Quaver's database only scans **`/Music`** and **`/Playlists`**, the folders the companion fills. Let the companion
sync your library (see [USING.md](USING.md#companion)), or copy tagged music into `/Music` yourself. The database
builds by itself on the next boot. You don't need *Initialize Now*.

## Updating

Use the companion (**Updates** screen, or `quaver install /path/to/card`), or extract a newer release zip over the card
root. Both overwrite only the files in the zip, so your settings (`config.cfg`), database (`*.tcd`), bookmarks and
playback logs are kept. `.rockbox/quaver.version` shows the installed version (`<version>+<git hash>`).
The companion can update the firmware while it's syncing the card. The sync pauses within a second or two for the
install, then carries on where it was (see [USING.md](USING.md#firmware-updates)).

## Linux server (headless)

The companion runs on a Linux computer without a desktop, such as a home server you reach over SSH, with the player
plugged into it. The agent then syncs it whenever it's plugged in, as on a desktop. Three things are different
without a desktop, and the companion handles each:

- **Nothing mounts the card.** The agent mounts it with udisks when it's plugged in (the player by its USB id,
  `c502:0023`, or any FAT volume labelled `QUAVER`; another USB disk is mounted to look and unmounted again unless
  it has `.rockbox/` or `.quaver/`). When the agent isn't running, `quaver` (the terminal UI), `quaver sync` and
  `quaver cards` mount it the same way. A card that something else already mounted is used where it is.
- **There's no keyring** to keep the server password in. The companion stores it in
  `~/.config/quaver/credentials.json`, readable only by you (mode 0600), and says so once when you save the server.
  On a computer with a keyring nothing changes.
- **No one is logged in** to start the agent. `quaver agent install` runs it as a systemd user service with
  lingering on, so it starts at boot and keeps running after you log out.

Notifications are skipped without a desktop. The agent's log has everything.

When a sync is done (and *Eject when done* is on, the default) the companion unmounts the card and ejects it
(`udisksctl unmount`, then udisks' `Drive.Eject` with `busctl`, part of systemd), as `diskutil eject` does on a Mac.
The drive isn't powered off: the player stays on its USB screen, *Sync complete*, *Safe to unplug*, until you unplug
it. `quaver eject --power-off` powers it off too, if you want that; the player then goes back to Home.

### Steps

Over SSH, as the user that will run the agent (not root):

1. Install the companion: `brew install jessejwatson/tap/quaver` ([Homebrew on Linux](https://docs.brew.sh/Homebrew-on-Linux)),
   or put a release's `quaver` binary in `~/.local/bin`.
2. Install udisks: `sudo apt install udisks2` (Debian/Ubuntu) or `sudo dnf install udisks2` (Fedora).
3. Let your user mount USB disks without a desktop session. udisks asks for the admin password otherwise, and the
   companion can't type it. This needs no checkout of the repository (it fetches the rule from GitHub):

   ```sh
   curl -fsSL https://raw.githubusercontent.com/jessejwatson/rockbox/quaver-beta/packaging/linux/50-quaver.rules | sed "s/@USER@/$USER/" | sudo tee /etc/polkit-1/rules.d/50-quaver.rules
   ```

   (From a checkout: `sed "s/@USER@/$USER/" packaging/linux/50-quaver.rules | sudo tee /etc/polkit-1/rules.d/50-quaver.rules`.)
   This allows mounting, unmounting, ejecting and powering off **USB** drives for your user only (a sync unmounts
   and ejects; only `quaver eject --power-off` powers off). polkit reads it at once.
4. `quaver agent install`. It writes `~/.config/systemd/user/quaver-agent.service` (or uses brew services if
   quaver came from Homebrew), turns lingering on (`loginctl enable-linger`), starts the agent and checks that it's
   running. If it can't turn lingering on, it prints the `sudo loginctl enable-linger <you>` to run.
5. Run `quaver`, add your Navidrome server, and plug in the player (with *USB mode* on the player, or the card in a
   reader). The card is mounted at `/media/<you>/QUAVER` (or `/run/media/<you>/QUAVER`) and shows on Home: set it up
   as on a desktop. A card without Quaver on it yet (formatted, labelled `QUAVER`) shows once the firmware is on it:
   `quaver install /media/<you>/QUAVER`. If no card shows, Home says why under *Devices*: for example udisks isn't
   installed (step 2) or polkit refused the mount (step 3).
6. `quaver agent status` shows the agent, the service, lingering, auto-mount and where the password is kept, and the
   USB disks plugged in, each with why it isn't used as a card and what to do.

Steps 4 and 5 work in either order: when the agent isn't running, `quaver` mounts the card itself.

To check it works, unplug the player, plug it in again and watch the log:
`journalctl --user -u quaver-agent -f` (or `-u homebrew.quaver` with brew services), and the agent's log in
`~/.local/state/quaver/`.

After `brew upgrade quaver`, the agent restarts itself as the new version, as on macOS. With a binary in
`~/.local/bin`, replace the file and the agent notices within 5 minutes.

`quaver agent uninstall` stops the agent and removes the unit. It leaves lingering on
(`loginctl disable-linger` turns it off).

### A fresh briefing each morning

If the player charges overnight plugged into the server, the agent can make the Daily Briefing at a set time and
put it on the card:

```sh
quaver briefing enable
quaver briefing schedule 05:30 --days mon-fri
quaver agent status        # "Scheduled briefing: 05:30 on mon, …; next Fri 18 Dec 05:30"
```

- **Overnight.** Because a run is due within a day, the evening sync unmounts the card (written, safe to unplug)
  without ejecting it, and the player says *Synced. Safe to unplug. Briefing at 05:30*. At 05:30 the agent mounts it
  again with udisks (`udisksctl mount`, allowed by the polkit rule in step 3), writes the briefing (no music sync)
  and ejects it, and the player shows *Safe to unplug*.
- **A server that was off or suspended at 05:30** makes the briefing when it's back, if that's within two hours.
- **The player not plugged in at 05:30:** the briefing is kept for the first card synced that day.

The log says each step: `journalctl --user -u quaver-agent -f`.

### Passwords for a service

Instead of the file, a service manager can give the password: `QUAVER_PASSWORD_FILE=/path/to/file` (the file holds
the password, or `apikey:<key>` for an API key), or `QUAVER_PASSWORD` itself. Either is used for every server and
overrides the keyring and the file. `quaver agent install` copies `QUAVER_PASSWORD_FILE` into the unit when it's set.

### Without udisks

If you can't use udisks, a udev rule can mount the card at `/media/<you>/QUAVER` when it's plugged in, where the
agent looks for it:

```sh
curl -fsSL https://raw.githubusercontent.com/jessejwatson/rockbox/quaver-beta/packaging/linux/99-quaver-automount.rules |
  sed -e "s/@USER@/$USER/g" -e "s/@UID@/$(id -u)/g" -e "s/@GID@/$(id -g)/g" |
  sudo tee /etc/udev/rules.d/99-quaver-automount.rules
sudo udevadm control --reload
```

Then turn the agent's own mounting off: `auto_mount: false` under `agent:` in `~/.config/quaver/config.yaml`.
Ejecting from the companion needs udisks; without it, `sudo umount /media/<you>/QUAVER`, and the player says
*Eject on your computer, then unplug* (it's safe to unplug all the same).

### Troubleshooting

- **The card isn't mounted.** `quaver agent status` lists the USB disks plugged in and why each isn't used, with
  the fix (`quaver`'s Home, `quaver sync` and `quaver cards` say the same when they find no card). The agent's log says
  `udisks refused to mount the card` when the polkit rule is missing or names another user (step 3), and
  `udisksctl not found` without udisks2. `lsblk -o NAME,LABEL,FSTYPE,TRAN` should show the card as `vfat` on `usb`.
  A card that isn't FAT32 isn't mounted (see [1. Card](#1-card)). A blank card in a reader that isn't labelled `QUAVER`
  is unmounted again: label it (`sudo fatlabel /dev/sdX1 QUAVER`) or mount it yourself (`udisksctl mount -b /dev/sdX1`).
- **The agent stops when you log out**, or doesn't start at boot: lingering is off. `loginctl show-user $USER
  --property=Linger` should say `yes`; else `sudo loginctl enable-linger $USER`.
- **`systemctl --user` fails over SSH** with `Failed to connect to bus`: your SSH session has no user manager
  (`su` or `sudo -u` doesn't start one). Log in as the user directly over SSH, or turn lingering on first.
- **A keyring appears later** (a desktop installed on the server): the password in the file is still used. It moves
  to the keyring the next time you save the server.

## Going back to upstream Rockbox

Install a normal Rockbox build for the same target over `.rockbox/` (for example with Rockbox Utility). To get
upstream's defaults back as well, delete `.rockbox/config.cfg`, `.rockbox/tagnavi.config` and `.rockbox/quaver.version`.

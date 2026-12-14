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

## Going back to upstream Rockbox

Install a normal Rockbox build for the same target over `.rockbox/` (for example with Rockbox Utility). To get
upstream's defaults back as well, delete `.rockbox/config.cfg`, `.rockbox/tagnavi.config` and `.rockbox/quaver.version`.

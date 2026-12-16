# Building Quaver firmware

Quaver is upstream Rockbox with a small set of changes (see `UPSTREAM-CHANGES.md`). It builds the same way as upstream
Rockbox for the `erosqnative` target (HiFi Walker H2 / AIGO Eros Q / AGPTEK H3 / Surfans F20).

## 1. Host packages

Debian/Ubuntu:

```sh
sudo apt-get install build-essential git perl zip unzip wget texinfo bison flex libtool-bin \
  libgmp-dev libmpfr-dev libmpc-dev libsdl2-dev libfreetype-dev fonts-inter
```

macOS (Homebrew): `brew install gmp mpfr libmpc sdl2 freetype wget` plus the Xcode command-line tools.

`libsdl2-dev` is only needed for the simulator. `libfreetype-dev`, `fonts-inter` and `python3-fonttools` are only
needed to regenerate the fonts (`tools/quaver-fonts.sh`; fontTools makes the capitals and tabular-digit variants).
`librsvg2-bin` (`rsvg-convert`) and ImageMagick are only needed to regenerate the theme bitmaps
(`tools/quaver-theme-bitmaps.sh`). On macOS: `brew install librsvg imagemagick` and `pip3 install fonttools`.

## 2. Cross toolchain (once)

```sh
cd tools
sudo ./rockboxdev.sh --target=i --prefix=/usr/local   # mipsel-elf gcc 9.5.0 + binutils 2.38
```

This downloads the GCC sources from `mirrors.kernel.org` and `gcc.gnu.org` and takes 10–30 minutes. If a mirror is
down, fetch them from this repo's `toolchain-sources` release first (SHA256-checked), and the script uses them:
`tools/quaver-toolchain-sources.sh fetch /tmp/rbdev-dl` (the script's default download dir), or any dir with
`RBDEV_DOWNLOAD=<dir>`. See [RELEASING.md](RELEASING.md#toolchain-cache-and-sources). Afterwards
`mipsel-elf-gcc --version` must work (add the prefix's `bin/` to `PATH` if needed).

## 3. Firmware build

```sh
mkdir build-erosq && cd build-erosq
../tools/configure --target=erosqnative --type=n
make -j"$(nproc)"
make zip            # -> rockbox.zip containing .rockbox/ (theme, fonts, icons, quaver.version)
```

`.rockbox/rockbox.erosq` is the file the stock upstream bootloader loads.

Releases are built by GitHub Actions. Every push to `quaver-beta` (where pull requests are merged) publishes a beta,
and every push to `quaver` (`quaver-beta` merged in) publishes a stable release. Any other branch is only built and
tested. See [RELEASING.md](RELEASING.md). To build the same assets locally (zip,
companion tarball and `SHA256SUMS` in `dist/`), run:

```sh
tools/quaver-release.sh 0.2.0
```

## 4. Simulator

```sh
mkdir build-sim && cd build-sim
../tools/configure --target=erosqnative --type=s
make -j"$(nproc)" && make install    # installs into build-sim/simdisk/.rockbox
./rockboxui                          # keys: arrows, Enter = select, Backspace/Esc = back, F5 = screenshot
```

Screenshots go into `simdisk/` (`dump_*.bmp`). For headless screenshots (CI or a sandbox):

```sh
Xvfb :99 -screen 0 800x600x24 & export DISPLAY=:99
./rockboxui &  sleep 5
xdotool search --name rockbox windowfocus key Return
import -window root shot.png
kill %2 %1
```

`tools/quaver-screenshots.sh <build-sim dir>` automates this for the screenshots in `DESIGN.md`.

## 5. Regenerating assets

- **Fonts:** `tools/quaver-fonts.sh` rebuilds `fonts/15-Inter.fnt`, `fonts/19-Inter.fnt`,
  `fonts/25-Inter-SemiBold.fnt` and the jump letter's `fonts/48-Inter-SemiBold-Caps.fnt` from Inter (OFL) with
  `tools/convttf.c` (4-bit anti-aliased).
- **Orbit theme:** `tools/quaver-orbit-rings.sh` rebuilds Orbit's fonts (`fonts/14-JetBrainsMono-Medium.fnt` from
  JetBrains Mono, `fonts/23-InterDisplay-SemiBold.fnt` and `fonts/58-InterDisplay-Medium.fnt` from Inter Display, all
  OFL; licences in `fonts/JetBrainsMono-OFL.txt` and `fonts/Inter-OFL.txt`) and its icons, then runs
  `tools/quaver-orbit-rings.py` for the skins and ring bitmaps. Needs `fonts-inter`, `fonts-jetbrains-mono`, FreeType,
  ImageMagick and Python 3.
- **Icons:** `tools/quaver-icons.sh` rebuilds `icons/quaver_icons_{light,dark}.16x16.bmp` and the matching viewer strips
  from the Tango 16×16 set (public domain) with ImageMagick.

## 6. Checks before a release

Run these from the repository root. All of them should pass.

```sh
# Firmware zip, companion tarball, SHA256SUMS. The script also checks that the zip holds
# only .rockbox/ paths, plus quaver.version, both themes, the fonts, the icons and Quaver's tagnavi.config.
tools/quaver-release.sh 0.2.0

# Companion unit tests (Go 1.24+, no network)
(cd companion && go test ./...)

# Install the real release zip onto a temp card that already has user files
# (config.cfg, .tcd, .bmark, playback.log, tagnavi_user.config, an old quaver.version)
(cd companion && QUAVER_RELEASE_DIR="$PWD/../dist" go test ./internal/firmware -run RealRelease -v)

# The same through the CLI, on any folder standing in for a card
(cd companion && go build -o /tmp/quaver ./cmd/quaver)
mkdir -p /tmp/card/.rockbox && echo "appearance: dark" > /tmp/card/.rockbox/config.cfg
/tmp/quaver install /tmp/card --zip dist/quaver-0.2.0-erosq.zip --sums dist/SHA256SUMS
cat /tmp/card/.rockbox/config.cfg /tmp/card/.rockbox/quaver.version   # setting kept, new version

# Simulator and screenshots (light and dark)
(cd build-sim && make -j"$(nproc)" && make install)
tools/quaver-screenshots.sh build-sim
```

The CLI prints a FAT32 warning for a folder that isn't on a FAT32 card. That's expected here.

For the Daily Briefing, also run the simulator checks in [TESTING.md](TESTING.md#in-the-simulator-by-hand).

Then run the device checklist in [USING.md](USING.md#device-checklist) on a real player.

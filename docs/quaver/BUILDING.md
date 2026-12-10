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

`libsdl2-dev` is only needed for the simulator. `libfreetype-dev` and `fonts-inter` are only needed to regenerate the
fonts (`tools/quaver-fonts.sh`).

## 2. Cross toolchain (once)

```sh
cd tools
sudo ./rockboxdev.sh --target=i --prefix=/usr/local   # mipsel-elf gcc 9.5.0 + binutils 2.38
```

This downloads the GCC sources from `mirrors.kernel.org` and `gcc.gnu.org` and takes 10–30 minutes. Afterwards
`mipsel-elf-gcc --version` must work (add the prefix's `bin/` to `PATH` if needed).

## 3. Firmware build

```sh
mkdir build-erosq && cd build-erosq
../tools/configure --target=erosqnative --type=n
make -j"$(nproc)"
make zip            # -> rockbox.zip containing .rockbox/ (theme, fonts, icons, quaver.version)
```

`.rockbox/rockbox.erosq` is the file the stock upstream bootloader loads.

To make a release (zip, companion tarball and `SHA256SUMS` in `dist/`), use:

```sh
tools/quaver-release.sh 0.1.0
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

- **Fonts:** `tools/quaver-fonts.sh` rebuilds `fonts/15-Inter.fnt`, `fonts/19-Inter.fnt` and
  `fonts/25-Inter-SemiBold.fnt` from Inter (OFL) with `tools/convttf.c` (4-bit anti-aliased).
- **Icons:** `tools/quaver-icons.sh` rebuilds `icons/quaver_icons_{light,dark}.16x16.bmp` and the matching viewer strips
  from the Tango 16×16 set (public domain) with ImageMagick.

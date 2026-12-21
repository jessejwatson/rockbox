# Quaver's licences

**The firmware is distributed under the GNU General Public License, version 3** (GPL-3.0-or-later). The user decided
this in December 2026 (B-T05), so that Apache-2.0 code, chiefly the Bluetooth stack (ESP-IDF's Bluedroid, see
`BLUETOOTH.md`), can be part of it. Apache-2.0 is compatible with GPLv3 but not with GPLv2.

Rockbox, which Quaver is built on, is "GPL version 2, or (at your option) any later version". Quaver takes that option,
which the GPL allows only if every part of the firmware allows it too. Section 2 lists the parts that don't yet.

| What | Licence | Text |
|---|---|---|
| The firmware zip: `rockbox.erosq`, the codecs, the plugins, Quaver's own code (`apps/quaver*`) | GPL-3.0-or-later as a whole; each file keeps its own header ("version 2 or later" is unchanged) | [`LICENSES/GPL-3.0-or-later.txt`](../../LICENSES/GPL-3.0-or-later.txt) |
| Third-party code in it under other licences (BSD, MIT, LGPL, zlib…) | as `docs/LICENSES` lists them | `docs/LICENSES`, shipped as `.rockbox/docs/LICENSES.txt` |
| Apache-2.0 parts (none yet; the Bluetooth stack when it lands) | Apache-2.0, with their NOTICE | [`LICENSES/Apache-2.0.txt`](../../LICENSES/Apache-2.0.txt), [`LICENSES/NOTICE.md`](../../LICENSES/NOTICE.md) |
| Bluetooth chip firmware (`.hcd`) | its vendor's licence, once B-T01 adds the file | to be added to [`LICENSES/NOTICE.md`](../../LICENSES/NOTICE.md) |
| Fonts (Inter, JetBrains Mono) | SIL Open Font License | `fonts/Inter-OFL.txt`, `fonts/JetBrainsMono-OFL.txt` |
| The companion (`companion/`), a separate program | GPL-2.0-or-later (its SPDX headers), unchanged | [`LICENSES/GPL-2.0-or-later.txt`](../../LICENSES/GPL-2.0-or-later.txt) |
| Sounds in `/Sounds` | each its own (Freesound's CC licences), in `/Sounds/credits.txt` | `tools/sounds/` |

New Quaver files can keep `SPDX-License-Identifier: GPL-2.0-or-later`: that is compatible with the whole being GPLv3,
and keeps the file usable upstream.

## 1. How the firmware was audited

A fresh erosqnative build of quaver-beta (78dc4ddfea, 22 Dec 2026): every file in the repository that its dependency
files (`*.d`) name, the sources and the headers, of the core, every codec and every plugin that `make zip` ships.
That's 2,832 files, plus 156 generated ones from the build directory (language, fonts, bitmaps). A script sorted each
by its licence header; every file it couldn't settle (about 790: no header, or a licence it didn't recognise) was read
by hand, with its library's licence file where the header points to one.

The bootloader isn't in the zip and wasn't audited. The script is easy to run again before a Bluetooth release:
collect the `.d` files' paths, then read the headers.

## 2. What blocks GPLv3 or isn't GPL-compatible

**GPLv2-only, in the core firmware.** These are the only ones in `rockbox.erosq` itself:

| File | What | Licence | Options |
|---|---|---|---|
| `firmware/libc/strtol.c`, `strtoul.c` | the C library's `strtol()` / `strtoul()`, used across the firmware | dietlibc 0.31: "GPL version 2" | Replace with a permissive implementation (newlib's BSD, musl's MIT): about 60 lines, same behaviour |
| `firmware/export/mipsregs.h` | MIPS CP0 register macros, included by the x1000 target | Linux kernel: GPLv2 only | Replace with a header written from the MIPS32 manual, or FreeBSD's BSD-licensed `cpuregs.h`, keeping only the macros used |

Leaving them out of a `QUAVER_BLUETOOTH` build isn't possible: they're core. **Done (B-T06), in every build:**
- `strtol()` / `strtoul()` were rewritten from the C standard (GPL-2.0-or-later, `firmware/libc/strtox.h`, the scanner
  both share). `tools/quaver-strtol-test/run.sh` checks them against the C library (value, `errno`, `endptr`) at 32 bits
  (the players' `long`) and 64. The same test showed dietlibc's were wrong at the edges:
  - exact `LONG_MAX` / `LONG_MIN` set `ERANGE`;
  - some negative values came back positive (`-2147483647` in base 2);
  - no digits set `EINVAL`, which C doesn't ask for. The only callers that read `errno` after them, the track-number
    parsers, skip empty strings first, so nothing else changes.
- `mipsregs.h` was written anew from the MIPS32 manual's CP0 register map, with only what Rockbox uses, under the same
  names. The erosqnative objects that include it compile to the same instructions.

**Not GPL-compatible under any version: shipped plugins.** These were already a problem under GPLv2, not caused by the
move:

| Plugin | Files | Licence | Note |
|---|---|---|---|
| `duke3d.rock` | `apps/plugins/sdl/progs/duke3d/Engine/src` (11) | Ken Silverman's Build licence (`BUILDLIC.TXT`, not in the tree): non-commercial | 5 more files say only "Copyright 2012 fabien sanglard. All rights reserved." |
| the SDL games' MIDI (`SDL_mixer/timidity`, 25 files) | TiMidity | Perl Artistic License 1.0 (FSF: GPL-incompatible) | linked into the SDL plugins |
| `xrick.rock` | `apps/plugins/xrick` | none: "in the spirit of the GNU GPL" | game data is Core Design's |
| `chessbox.rock` | `apps/plugins/chessbox/gnuchess.c` | 1988 "CHESS General Public License" | pre-GPL FSF licence; GPLv3 compatibility unclear |

**Done (B-T06):** not built for Quaver (`#ifndef QUAVER` in `apps/plugins/SUBDIRS` and `SOURCES`), so not in the zip:
`sdl` (duke3d, quake and wolf3d, which all three link TiMidity), `chessbox` and `xrick`. They're upstream Rockbox games,
not Quaver features. Quake and Wolf3D themselves are GPL-2.0-or-later; they go only because of TiMidity.

## 3. Everything else: fine for GPLv3

- **Rockbox and Quaver files**: "version 2 of the License, or (at your option) any later version", or SPDX
  `GPL-2.0-or-later`. About 20 Rockbox files only say "subject to the GNU General Public License, see COPYING", with
  no version (`firmware/usbstack/usb_audio*`, `usb_hid_def.h`, `apps/plugins/clix.c`…). GPLv2 section 9 lets you use
  any version when none is named.
- **GPL-2.0-or-later libraries**: libmad, libfaad, liba52, libasap, libdemac, libpcm, librm, Quake, Wolf3D (with
  MAME's `fmopl`, "GPL-2.0+"), Duke3D's game code.
- **LGPL-2.1(-or-later)**: libgme, the ffmpeg-derived WMA, WMA Pro, Cook, ATRAC and FLAC decoders, parts of libmusepack,
  MikMod. LGPL 2.1 section 3 allows GPLv2 or later.
- **Permissive**: BSD (Opus, Speex, Tremor, TTA, WavPack, PDa in `pdbox`, Musepack), MIT (Lua, Puzzles, ALAC, ayumi),
  WTFPL (cRSID), X11 (the built-in font, Schumacher Clean), public domain (a few).
- **Notices missing, low risk**: ayumi (`lib/rbcodec/codecs/libayumi`) is MIT upstream but has no notice in the tree.
  PDa's `d_mayer_fft.c` has only an old provenance note (Ron Mayer's FFT). Worth adding both to `docs/LICENSES`.

## 4. What ships with the zip

`make zip` puts `docs/COPYING` (GPLv2's text) in `.rockbox/docs/COPYING.txt`, and `docs/LICENSES` in
`.rockbox/docs/LICENSES.txt`. Since B-T06, Quaver's zip also carries GPLv3's text, `.rockbox/docs/COPYING-GPLv3.txt`
(GPLv3 sections 4 and 6), and `NOTICE.md` as `.rockbox/docs/NOTICE.txt`, the Apache-2.0 parts' notices once there are
any (Apache-2.0 section 4(d)).

**Audit after B-T06** (the same script, a clean erosqnative build, 2,279 files): no GPLv2-only or GPL-incompatible
file. The files with no notice or an unusual one are all among those reviewed above.

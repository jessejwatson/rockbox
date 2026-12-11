# Quaver design

Quaver's look on the 320×240 screen of the HiFi Walker H2 (Rockbox target `erosqnative`): a calm, list-first UI with
one accent colour, the Inter typeface and monochrome line icons. There are three theme **styles**, **Line**, **Orbit**
and **Tiles** (design references in [design-concepts/](design-concepts/)), each in a **light** and a **dark** mode: six
Rockbox themes in all. *Settings → Appearance* chooses the style (*Theme*) and the mode (*Mode*). A new card starts in
**Line Dark**.

Status: Line is the theme described below. Orbit and Tiles are placeholders that reuse the Line skins and icons until
their own themes land (UTL-T03 and UTL-T04).

## Palette (Line)

From the Line design ([design-concepts/Main.dc.html](design-concepts/Main.dc.html), `renderVals()`): pure
typography, one list, one highlight, nothing else on screen.

| Role                                   | Light     | Dark      |
|----------------------------------------|-----------|-----------|
| Background                             | `#F4F4F1` | `#0F0F10` |
| Text: titles, list rows                | `#121212` | `#F2F2EE` |
| Secondary: header, artist, times, icons| `#66665F` | `#9A9A94` |
| Divider: progress track                | `#DADAD4` | `#2C2C2F` |
| Accent: highlight bar, fallback art    | `#FF6A2B` | `#FF6A2B` |
| Text on the accent                     | `#111111` | `#111111` |

The dark values are also compiled in (`apps/quaver.h`, `QUAVER_DARK_*`), so a card without `config.cfg` boots
straight into Line Dark.

## Type

Inter (SIL OFL 1.1, `fonts/Inter-OFL.txt`) converted with `tools/convttf.c` by `tools/quaver-fonts.sh`. The design's
sizes are for a 260 px screen; Line scales them by 320/260 ≈ 1.23. Inter stands in for the design's Space Grotesk
(titles) and JetBrains Mono (header, times).

| Font                        | Used for                                                    |
|-----------------------------|-------------------------------------------------------------|
| `19-Inter.fnt`              | UI font: list rows (design: Inter 15 px)                    |
| `13-Inter-MediumCaps.fnt`   | Header: section title and clock (design: mono 10 px, capitals, tracked) |
| `23-Inter-SemiBold.fnt`     | Now Playing title (design: Space Grotesk 600, 18 px)        |
| `17-Inter.fnt`              | Now Playing artist (13 px)                                  |
| `15-Inter.fnt`              | Now Playing album, times, "4 of 12" (11–12 px)              |
| `25-Inter-SemiBold.fnt`     | not used by Line (kept for the other styles)                |

`13-Inter-MediumCaps` is Inter Medium with every lowercase letter mapped to its capital and 1 px of tracking. The
skin language can't change case, so this is how list titles from the firmware ("Music") show as "MUSIC".

## Layout (Line)

- **Header** (`.sbs`, top 30 px): the section title (`%Lt`) on the left and the clock on the right, in the secondary
  colour.
- **Lists**: drawn by the skin (`%Lb`), 296 px wide with 12 px side margins, six 34 px rows, words only (no icons).
  The selected row sits on a rounded accent bar (radius 10, chevron on the right, `select.bmp`) with `#111111` text.
  The text uses the line gradient style (`%Vs(gradient)`, start = end = accent), so it sits on the bar without a
  background box.
- **Now Playing** (`.wps`, its own header instead of the status bar): "NOW PLAYING" and a battery outline with the
  level inside, 116 px album art (or the design's accent tile, `noart.bmp`) on the left, title, artist and album on
  the right; at the bottom a 4 px progress bar (divider track, text-coloured fill), elapsed and remaining time, the
  playlist position ("1 of 3") and the shuffle and repeat icons when they're on.
- **USB**: "Connected / Syncing from your computer" in the theme font (`apps/gui/usb_screen.c`), under the header.
- **Settings and other lists** use the same list style.

### Not doable in the skin language

| Design | Why | Line does |
|--------|-----|-----------|
| Fast-spin jump letter | Skins can't see wheel speed or show an overlay on lists | covered by UTL-T05 (controls) |
| Wheel sets volume on Now Playing | Key mapping is firmware (keymap), not skin | covered by UTL-T05 (controls) |
| Semibold (600) text on the highlight | A list row's font is fixed per viewport, and a second viewport would clear the first | regular weight |
| Rounded corners on real album art | Skin images blend with the viewport colour, not what's beneath (`DRMODE_SOLID`), so no mask can round the art | square art; the fallback tile is rounded |
| Item count in the list header ("ARTISTS 132") | No skin tag for a list's length | the clock, as on the main menu |
| "Settings" in the secondary colour on the main menu | Skins can't style one particular item | all rows in the text colour |
| Chevron only on items that open something | Skins can't tell a folder from a track | the chevron on every highlighted row |
| Space Grotesk and JetBrains Mono | Quaver ships only Inter | Inter at matching sizes |

### Line next to the design

The design (left, 260 px) and the simulator (right, 320×240):

| | Light | Dark |
|---|---|---|
| Main menu | ![](screenshots/line/compare/main-menu-light.png) | ![](screenshots/line/compare/main-menu-dark.png) |
| A list | ![](screenshots/line/compare/list-light.png) | ![](screenshots/line/compare/list-dark.png) |
| Now Playing | ![](screenshots/line/compare/now-playing-light.png) | ![](screenshots/line/compare/now-playing-dark.png) |

## Icons

`icons/quaver_line_{light,dark}.16x16.bmp` and the matching `quaver_line_viewers_{light,dark}` strips are generated
from the public-domain Tango 16×16 strips by `tools/quaver-icons.sh`. Strokes keep their alpha and light fills fade
out, and everything takes Line's secondary text colour. Line's skinned lists show no icons; the strips are for
screens that draw Rockbox's standard list instead, such as plugins.

## Naming contract

Every theme is identified by **style** and **mode**, and all of its files follow these names exactly. The firmware's
loader (`apps/quaver.c`), `wps/WPSLIST`, the `tools/quaver-*.sh` scripts and the release check rely on them.

| Part | Name | Notes |
|------|------|-------|
| style | `line`, `orbit`, `tiles` | Setting `appearance theme` (`enum quaver_theme`, in this order) |
| mode | `light`, `dark` | From setting `appearance` (`light`, `dark`, `auto` → by time) |
| Theme cfg (built) | `themes/quaver-<style>-<mode>.cfg` | Made by `wps/WPSLIST` entry `Name: quaver-<style>-<mode>`. This is what the loader loads. |
| Skins | `wps/quaver-<style>-<mode>.320x240x16.sbs`, `.wps` (and `.fms` if a target has FM radio; the H2 doesn't) | Installed as `/.rockbox/wps/quaver-<style>-<mode>.<ext>` |
| Skin bitmaps | `wps/quaver-<style>-<mode>/*.bmp` | One folder per theme. `wpsbuild.pl` copies bitmaps from the folder named after the theme. |
| Icons | `icons/quaver_<style>_<mode>.16x16.bmp`, `icons/quaver_<style>_viewers_<mode>.16x16.bmp` | Named in the theme's `WPSLIST` entry |
| Screenshots | `docs/quaver/screenshots/<style>/<mode>/*.png` | `tools/quaver-screenshots.sh` |

Fonts are shared (`fonts/*Inter*.fnt`). A theme names its fonts in `WPSLIST` (`Font:`) and in its skins (`%Fl`).

**Adding a style's real files** (UTL-T02/T03/T04): put its light skins in `wps/quaver-<style>-light.320x240x16.*`, add
its colour swap to `swap()` in `tools/quaver-skins.sh` (which makes the dark skins), give it its own drawing in `draw()`
in `tools/quaver-theme-bitmaps.sh`, add its icons, and point its two `WPSLIST` entries at its own files instead of
Line's.

**Compiled defaults:** a card without `config.cfg` boots into `quaver-line-dark`. The skins, Line icons, `19-Inter`
font and Line Dark colours are built in (`apps/quaver.h`, `QUAVER_DEFAULT_*` and `QUAVER_DARK_*`). The settings
default to Theme **Line** and Mode **Dark**.

## Files

| File | Made by |
|------|---------|
| `wps/quaver-line-light.320x240x16.{wps,sbs}` | by hand, from the Line design |
| `wps/quaver-line-dark.320x240x16.{wps,sbs}` | `tools/quaver-skins.sh` (colour swap of the light files) |
| `wps/quaver-<style>-<mode>/*.bmp` (all six) | `tools/quaver-theme-bitmaps.sh` (needs `rsvg-convert`) |
| `wps/WPSLIST` (six `quaver-<style>-<mode>` entries) | by hand, becomes `themes/quaver-*.cfg` |
| `fonts/*Inter*.fnt` | `tools/quaver-fonts.sh` |
| `icons/quaver_line_*` | `tools/quaver-icons.sh` |
| `docs/quaver/screenshots/<style>/<mode>/*.png` | `tools/quaver-screenshots.sh build-sim` |
| `docs/quaver/screenshots/line/compare/*.png` | design render next to the simulator screenshot |

Edit the light skins, then run `tools/quaver-skins.sh` to regenerate the dark ones.

## Appearance

*Settings → Appearance* is the first Settings item:

- **Theme:** **Line** (default), **Orbit** or **Tiles**.
- **Mode:** **Dark** (default), **Light** or **Auto**. Auto uses the RTC: light from *Light from* (default 07:00)
  and dark from *Dark from* (default 19:00), in 30-minute steps.

Changing Theme, Mode or either time loads `/.rockbox/themes/quaver-<style>-<mode>.cfg` at once. In Auto, the firmware
checks at most every 30 seconds, on UI activity, and switches the theme when the time crosses a boundary
(`apps/quaver.c`). The settings are saved as `appearance theme`, `appearance`, `appearance light from` and
`appearance dark from` in `config.cfg`. Loading a theme cfg sets the normal Rockbox theme settings (skins, font,
icons, colours), so *Theme Settings* still works. Changing Theme or Mode loads a Quaver theme again.

## Screenshots

From the simulator (`tools/quaver-screenshots.sh build-sim`), in `screenshots/<style>/<mode>/`. Orbit and Tiles still
show the Line placeholder.

**Switching** (one session on a fresh card): `line/dark/first-boot.png` shows the compiled defaults. Each other theme
has `appearance.png` (the menu after choosing it) and `switched.png` (the main menu in the new theme).

| First boot | → Line Light | → Orbit Light | → Orbit Dark | → Tiles Dark | → Tiles Light |
|---|---|---|---|---|---|
| ![](screenshots/line/dark/first-boot.png) | ![](screenshots/line/light/switched.png) | ![](screenshots/orbit/light/switched.png) | ![](screenshots/orbit/dark/switched.png) | ![](screenshots/tiles/dark/switched.png) | ![](screenshots/tiles/light/switched.png) |

**Tours** (a fresh session per theme):

| Screen | Line Light | Line Dark | Orbit Light | Orbit Dark | Tiles Light | Tiles Dark |
|---|---|---|---|---|---|---|
| main-menu | ![](screenshots/line/light/main-menu.png) | ![](screenshots/line/dark/main-menu.png) | ![](screenshots/orbit/light/main-menu.png) | ![](screenshots/orbit/dark/main-menu.png) | ![](screenshots/tiles/light/main-menu.png) | ![](screenshots/tiles/dark/main-menu.png) |
| music | ![](screenshots/line/light/music.png) | ![](screenshots/line/dark/music.png) | ![](screenshots/orbit/light/music.png) | ![](screenshots/orbit/dark/music.png) | ![](screenshots/tiles/light/music.png) | ![](screenshots/tiles/dark/music.png) |
| recently-added | ![](screenshots/line/light/recently-added.png) | ![](screenshots/line/dark/recently-added.png) | ![](screenshots/orbit/light/recently-added.png) | ![](screenshots/orbit/dark/recently-added.png) | ![](screenshots/tiles/light/recently-added.png) | ![](screenshots/tiles/dark/recently-added.png) |
| artists | ![](screenshots/line/light/artists.png) | ![](screenshots/line/dark/artists.png) | ![](screenshots/orbit/light/artists.png) | ![](screenshots/orbit/dark/artists.png) | ![](screenshots/tiles/light/artists.png) | ![](screenshots/tiles/dark/artists.png) |
| artist-albums | ![](screenshots/line/light/artist-albums.png) | ![](screenshots/line/dark/artist-albums.png) | ![](screenshots/orbit/light/artist-albums.png) | ![](screenshots/orbit/dark/artist-albums.png) | ![](screenshots/tiles/light/artist-albums.png) | ![](screenshots/tiles/dark/artist-albums.png) |
| album | ![](screenshots/line/light/album.png) | ![](screenshots/line/dark/album.png) | ![](screenshots/orbit/light/album.png) | ![](screenshots/orbit/dark/album.png) | ![](screenshots/tiles/light/album.png) | ![](screenshots/tiles/dark/album.png) |
| now-playing | ![](screenshots/line/light/now-playing.png) | ![](screenshots/line/dark/now-playing.png) | ![](screenshots/orbit/light/now-playing.png) | ![](screenshots/orbit/dark/now-playing.png) | ![](screenshots/tiles/light/now-playing.png) | ![](screenshots/tiles/dark/now-playing.png) |
| settings | ![](screenshots/line/light/settings.png) | ![](screenshots/line/dark/settings.png) | ![](screenshots/orbit/light/settings.png) | ![](screenshots/orbit/dark/settings.png) | ![](screenshots/tiles/light/settings.png) | ![](screenshots/tiles/dark/settings.png) |
| usb | ![](screenshots/line/light/usb.png) | ![](screenshots/line/dark/usb.png) | ![](screenshots/orbit/light/usb.png) | ![](screenshots/orbit/dark/usb.png) | ![](screenshots/tiles/light/usb.png) | ![](screenshots/tiles/dark/usb.png) |

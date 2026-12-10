# Quaver design

Quaver's look on the 320×240 screen of the HiFi Walker H2 (Rockbox target `erosqnative`): a calm, list-first UI with
one accent colour, the Inter typeface and monochrome line icons. It comes as two Rockbox themes, **Quaver Light**
(default) and **Quaver Dark**, and the *Settings → Appearance* setting switches between them.

## Palette

| Role                     | Light     | Dark      |
|--------------------------|-----------|-----------|
| Background               | `#F7F7F5` | `#111113` |
| Primary text             | `#1C1C1E` | `#F2F2F4` |
| Secondary text, icons    | `#6E6E73` | `#9A9AA0` |
| Accent (progress, charge)| `#2F6FEB` | `#5B8CFF` |
| Selection bar            | `#D9E3F3` | `#24304E` |
| Separator, progress track| `#E4E4E2` | `#2A2A2E` |

The light values are also compiled in (`apps/quaver.h`, `QUAVER_LIGHT_*`), so a card without `config.cfg` boots
straight into Quaver Light.

## Type

Inter (SIL OFL 1.1, `fonts/Inter-OFL.txt`) converted with `tools/convttf.c` by `tools/quaver-fonts.sh`:

| Font                     | Used for                                  |
|--------------------------|-------------------------------------------|
| `19-Inter.fnt`           | UI font: lists, menus                     |
| `15-Inter.fnt`           | Status bar, artist/album, times           |
| `25-Inter-SemiBold.fnt`  | Track title on Now Playing                |

## Layout

- **Status bar** (`.sbs`, 24 px): play state on the left, clock in the centre (the H2 has an RTC), battery
  percentage and icon on the right. Lists sit below it with 8 px side margins.
- **Lists**: no scrollbar (`scrollbar: off` is the compiled default), a flat selection bar in the selection colour.
- **Now Playing** (`.wps`): 144 px album art (or a fallback accent tile with a quaver note) on the left, title, artist
  and album on the right, "Next:" below, then a thin progress bar and the elapsed and remaining times.
- **USB**: the main screen shows "Connected / Syncing from your computer" in the theme font instead of the USB logo
  (`apps/gui/usb_screen.c`).

## Icons

`icons/quaver_icons_{light,dark}.16x16.bmp` and the matching `_viewers_` strips are generated from the public-domain
Tango 16×16 strips by `tools/quaver-icons.sh`. Strokes keep their alpha and light fills fade out, and everything takes
the secondary text colour. The result is anti-aliased monochrome line art in Rockbox's standard icon order, so every
menu keeps its icon.

## Files

| File                                       | Made by                         |
|--------------------------------------------|---------------------------------|
| `wps/quaver-light.320x240x16.{wps,sbs}`    | by hand                         |
| `wps/quaver-dark.320x240x16.{wps,sbs}`     | `tools/quaver-skins.sh` (colour swap of the light files) |
| `wps/quaver-{light,dark}/*.bmp`            | `tools/quaver-theme-bitmaps.sh` |
| `wps/WPSLIST` (quaver-light, quaver-dark)  | by hand, becomes `themes/quaver-*.cfg` |
| `fonts/*Inter*.fnt`                        | `tools/quaver-fonts.sh`         |
| `icons/quaver_*`                           | `tools/quaver-icons.sh`         |
| `docs/quaver/screenshots/*.png`            | `tools/quaver-screenshots.sh build-sim` |

Edit the light skins, then run `tools/quaver-skins.sh` to regenerate the dark ones.

## Appearance

*Settings → Appearance* (first item) has **Light**, **Dark** and **Auto**. Auto uses the RTC: light from *Light from*
(default 07:00) and dark from *Dark from* (default 19:00), in 30-minute steps. Choosing a mode loads
`/.rockbox/themes/quaver-{light,dark}.cfg`. In Auto, the firmware checks at most every 30 seconds, on UI activity, and
switches the theme when the time crosses a boundary (`apps/quaver.c`). The settings are saved as `appearance`,
`appearance light from` and `appearance dark from` in `config.cfg`.

## Screenshots

From the simulator (`tools/quaver-screenshots.sh`), in `screenshots/`:

| Light | Dark |
|-------|------|
| ![](screenshots/main-menu-light.png) | ![](screenshots/main-menu-dark.png) |
| ![](screenshots/music-light.png) | ![](screenshots/music-dark.png) |
| ![](screenshots/artists-light.png) | ![](screenshots/artists-dark.png) |
| ![](screenshots/artist-albums-light.png) | ![](screenshots/artist-albums-dark.png) |
| ![](screenshots/album-light.png) | ![](screenshots/album-dark.png) |
| ![](screenshots/recently-added-light.png) | ![](screenshots/recently-added-dark.png) |
| ![](screenshots/now-playing-light.png) | ![](screenshots/now-playing-dark.png) |
| ![](screenshots/settings-light.png) | ![](screenshots/settings-dark.png) |
| ![](screenshots/usb-light.png) | ![](screenshots/usb-dark.png) |
| | ![](screenshots/appearance-dark.png) |

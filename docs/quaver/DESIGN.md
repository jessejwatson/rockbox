# Quaver design

Quaver's look on the 320×240 screen of the HiFi Walker H2 (Rockbox target `erosqnative`): a calm, list-first UI with
one accent colour, the Inter typeface and monochrome line icons. There are three theme **styles**, **Line**, **Orbit**
and **Tiles** (design references in [design-concepts/](design-concepts/)), each in a **light** and a **dark** mode: six
Rockbox themes in all. *Settings → Appearance* chooses the style (*Theme*) and the mode (*Mode*). A new card starts in
**Line Dark**.

Status: Line, Orbit and Tiles each have their own theme, described below (Orbit: see [Orbit](#orbit)).

## Palette (Line)

From the Line design ([design-concepts/Main.dc.html](design-concepts/Main.dc.html), `renderVals()`): pure
typography, one list, one highlight, nothing else on screen.

| Role                                   | Light     | Dark      |
|----------------------------------------|-----------|-----------|
| Background                             | `#F4F4F1` | `#0F0F10` |
| Text: titles, list rows                | `#121212` | `#F2F2EE` |
| Secondary: header, artist, times, icons off | `#66665F` | `#9A9A94` |
| Divider: empty progress segments, art card | `#DADAD4` | `#2C2C2F` |
| Accent: highlight bar, fallback art, filled segments, icons on | `#FF6A2B` | `#FF6A2B` |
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
| `15-Inter.fnt`              | Now Playing album, the next song, the sleep timer's time left (11–12 px) |
| `25-Inter-SemiBold.fnt`     | Line and Tiles: the track length after the big time ("/ 4:19"), "dB" after the volume |
| `29-Inter-Bold.fnt`         | Tiles: tile names, Now Playing title (design: Space Grotesk 700, 26–28 px) |
| `64-Inter-SemiBold-Digits.fnt` | Line and Tiles: the big elapsed time (design: 600, 56 px), and Line's volume. Only space to colon, tabular digits |

`13-Inter-MediumCaps` is Inter Medium with every lowercase letter mapped to its capital and 1 px of tracking. The
skin language can't change case, so this is how list titles from the firmware ("Music") show as "MUSIC".
`64-Inter-SemiBold-Digits` maps the digits to Inter's tabular forms so the length after it doesn't shift as the
seconds tick.

## Layout (Line)

- **Header** (`.sbs`, top 30 px): the section title (`%Lt`) on the left and the clock on the right, in the secondary
  colour.
- **Lists**: drawn by the skin (`%Lb`), 296 px wide with 12 px side margins, six 34 px rows, words only (no icons).
  The selected row sits on a rounded accent bar (radius 10, chevron on the right, `select.bmp`) with `#111111` text.
  The text uses the line gradient style (`%Vs(gradient)`, start = end = accent), so it sits on the bar without a
  background box.
- **Now Playing** (`.wps`, its own header instead of the status bar): the Tiles player in Line's look (B1-T28), see
  [Line Now Playing](#line-now-playing).
- **USB**: the themed USB screen, see [USB screen](#usb-screen) (UTL-T13).
- **Settings and other lists** use the same list style.

### Line Now Playing

B1-T28, a user decision: the Tiles player (its big time and segmented progress bar), in Line's colours, fonts and
margins, with Orbit's indicators. It replaced Line's own player (116 px art, a 4 px bar, the times under it). The
light skin `wps/quaver-line-light.320x240x16.wps` is written by hand; the dark one and the accent variants are
generated (see [Files](#files)).

| y | Left (x 16) | Right (to x 304) |
|---|---|---|
| 8 | "NOW PLAYING · 3/12" (`13-Inter-MediumCaps`, secondary) | battery |
| 34 | 78 px art, radius 7, or the accent tile `noart.bmp` | title (`23-Inter-SemiBold`, text), artist (`17-Inter`), album (`15-Inter`) at x 106, each scrolling |
| 116 | elapsed time, `64-Inter-SemiBold-Digits` (text) | "/ length", `25-Inter-SemiBold` (secondary), after M:SS, MM:SS or H:MM:SS (Tiles' three layouts) |
| 192 | 20 progress segments, x 22 to 298 | |
| 216 | heart, then the sleep timer's time left (`%Qs`, `15-Inter`, secondary) | "Next · <title>" centred (x 98 to 254), shuffle (266), repeat (288) |

- **Segments** (`segon.bmp`, `segoff.bmp`, 276 × 10, `tools/quaver-theme-bitmaps.sh`): 20 segments, each 10 × 10 px
  with radius 2.5 and a 4 px gap (14 px pitch), centred at x 22. Filled ones are the accent, empty ones the divider
  colour (`#DADAD4` light, `#2C2C2F` dark). `%pb(…,image,S,backdrop,O)` draws the part played, so the segment the
  song is in fills partly. The same geometry is offered to the Line sleep timer picker.
- **Volume**: while it changes (`%mv(2)`), the time and the progress give way to the volume: the value in dB in the
  big digits, right-aligned to x 196, "dB" after it, and the same 20 segments filled up to the volume
  (`%pv(…,image,S,backdrop,O)`, the volume's range). Line's equivalent of Orbit's volume ticks. An empty viewport
  first clears the band each way, so nothing of the other is left behind.
- **Indicators**, one strip each, 16 px icons in Line's stroke style: `like.bmp` (`%Qf`: liked, filled in the accent;
  not, an outline in the secondary colour), `shuffle.bmp` (`%ps`: on in the accent, off in the secondary colour),
  `repeat.bmp` (`%mm`: off, then All, One (a 1 in the loop), Repeat Shuffle (the shuffle arrows) and A-B (two bars
  and an arrow) in the accent). They always show, as in Orbit (the old player showed shuffle and repeat only when on).
  The sleep timer's time left (`%Qs`, see Orbit) is text, empty when the timer is off.
- **Memory** (Line Dark, simulator): buflib handles 25 → 31. The WPS's own go 8 → 12 (the two segment bitmaps and
  the three strips, instead of `modes.bmp`), and its two extra fonts (the big digits and the length) are the other
  two. Parse tree 16,968 → 28,592 bytes. Tiles' player was 34.

| | Playing, part-way | Volume | Indicators on, sleep timer | Repeat One | Art, all off |
|---|---|---|---|---|---|
| Dark | ![](screenshots/line/now-playing/dark-progress.png) | ![](screenshots/line/now-playing/dark-volume.png) | ![](screenshots/line/now-playing/dark-on.png) | ![](screenshots/line/now-playing/dark-one.png) | ![](screenshots/line/now-playing/dark-art.png) |
| Light | ![](screenshots/line/now-playing/light-progress.png) | ![](screenshots/line/now-playing/light-volume.png) | ![](screenshots/line/now-playing/light-on.png) | ![](screenshots/line/now-playing/light-one.png) | ![](screenshots/line/now-playing/light-art.png) |
| Dark, green | ![](screenshots/line/now-playing/dark-green-progress.png) | ![](screenshots/line/now-playing/dark-green-volume.png) | ![](screenshots/line/now-playing/dark-green-on.png) | ![](screenshots/line/now-playing/dark-green-one.png) | ![](screenshots/line/now-playing/dark-green-art.png) |
| Light, pink | ![](screenshots/line/now-playing/light-pink-progress.png) | ![](screenshots/line/now-playing/light-pink-volume.png) | ![](screenshots/line/now-playing/light-pink-on.png) | ![](screenshots/line/now-playing/light-pink-one.png) | ![](screenshots/line/now-playing/light-pink-art.png) |

The long title (*An Extremely Long Song Title That Keeps Going*) scrolls; the first three columns have no album art
(the accent tile). Simulator; the sleep timer set at boot.

### Not doable in the skin language

| Design | Why | Line does |
|--------|-----|-----------|
| Fast-spin jump letter | Skins can't see wheel speed or show an overlay on lists | covered by UTL-T05 (controls) |
| Wheel sets volume on Now Playing | Key mapping is firmware (keymap), not skin | covered by UTL-T05 (controls) |
| Semibold (600) text on the highlight | A list row's font is fixed per viewport, and a second viewport would clear the first | regular weight |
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
| Now Playing (Line's earlier player, before B1-T28) | ![](screenshots/line/compare/now-playing-light.png) | ![](screenshots/line/compare/now-playing-dark.png) |

## Tiles

From [design-concepts/Tiles.dc.html](design-concepts/Tiles.dc.html) and its guides: one big tile at a time, and colour
tells you where you are before you read.

### Palette (Tiles)

| Role                                   | Light     | Dark      |
|----------------------------------------|-----------|-----------|
| Background                             | `#F6F5F2` | `#101010` |
| Text                                   | `#141414` | `#F5F5F2` |
| Secondary: header, artist, length, "Next" | `#66645F` | `#A3A19C` |
| Surface: neutral tiles, empty segments | `#E7E5E0` | `#232323` |
| Divider: list position track           | `#D6D4CF` | `#3A3A3A` |

Section colours, the same in both modes, with white text on them:

| Section | Colour | |
|---|---|---|
| Music, Albums | `#3D5AFE` | design |
| Artists | `#FF7A1A` | design |
| Songs | `#1DB36B` | design |
| Playlists | `#E5427E` | added: the design defines only three |
| anything else (Resume Playback, Shortcuts, Settings, …) | surface, 2 px text-colour outline | the design's outlined tile |

The WPSLIST entries use the Albums blue as the selector colour, for screens that draw Rockbox's standard list.

### Layout (Tiles)

- **Lists are a carousel** (`.sbs`): the ui viewport is exactly one 176 px item tall, so the list shows one item, the
  selected one, as a 176×176 tile (radius 21) centred on the screen. The wheel moves one tile per notch. On it: the
  section icon (top left, white), the item's position in the list (top right) and the name in Inter Bold (bottom
  left, scrolling when it's longer than the tile). The previous and next items peek in at the sides (`%LT(-1)`,
  `%LT(1)`), in their own section colours. A short bar under the tile shows where you are in the list.
- **Section colour**: from the item's own text (so the main menu's Music tile is blue and Playlists pink), else from
  the list title (everything under Artists is orange). Matched with `%if(…,=,…)`, which is case-insensitive.
- **Header**: section title and clock in `13-Inter-MediumCaps`, as in Line.
- **Now Playing** (`.wps`, own header): a section dot, "NOW PLAYING · 4/12" and the battery; a 78 px album art tile
  top left (radius 10, [rounded](#rounded-album-art); the design has no art, so it's added there with the title,
  artist and album beside it, each scrolling when long), or a placeholder (`artnone.bmp`: the Albums blue tinted into
  the background, a note in the blue); the elapsed time as the biggest thing on screen (64 px) with "/ length" after it; a 20-segment progress
  bar (`segon.bmp` over `segoff.bmp`); "Next · <next title>".
- **USB, Settings**: USB's two lines sit in the tile's place (the ui viewport is 288 wide so they fit); Settings is a
  carousel of neutral tiles.

### Not doable, or changed (Tiles)

| Design | Why | Tiles does |
|--------|-----|-----------|
| Quick settings tiles (Shuffle, Repeat, EQ, Sleep) on hold OK | Rockbox's quick screen isn't skinnable | the [Now Playing menu](#now-playing-menu), a list: one tile per item, "Shuffle: On" on the tile; EQ stays in *Settings → Sound* |
| Count on the tile ("214") | No skin tag for a list's length | the item's position in the list |
| Dots under the carousel (one per item) | No list length, so no dot count | a short rounded position bar (`%LB`, `posbar.bmp` on `postrack.bmp`), shown only under a list title |
| "ALBUMS · 4/12" on Now Playing | The WPS can't know which section playback started from | "NOW PLAYING · 4/12", the dot always blue |
| Colour carries through every level ("BACK: the colour carries through") | Skins see only the current item and list title, not the path | one level: an item's own name, or its list's title (Artists → artist list is orange; one artist's albums are neutral) |
| Section colours for Settings and the rest | The design defines three colours | Playlists pink added; the rest neutral outlined tiles |
| Per-section progress colour | Bitmaps can't be recoloured per section, and see above | always the Albums blue |
| Icons for every tile | Skins can't tell what an item is beyond its text | four icons (Music/Albums, Artists, Songs, Playlists); neutral tiles have none |
| Rounded segments filling one at a time | `%pb` with an image fills by pixels, so the current segment fills partly | segments fill smoothly |
| Space Grotesk, JetBrains Mono | Quaver ships only Inter | Inter Bold / SemiBold |

Bitmap colours go through `m565()` in `tools/quaver-theme-bitmaps.sh`: the bitmap loader rounds to RGB565 differently
from colour tags, so without it a tile and the text viewport on it can differ by one step and show a box.

### Tiles next to the design

The design (left, 260 px) and the simulator (right, 320×240):

| | Light | Dark |
|---|---|---|
| Main menu | ![](screenshots/tiles/compare/main-menu-light.png) | ![](screenshots/tiles/compare/main-menu-dark.png) |
| A list | ![](screenshots/tiles/compare/list-light.png) | ![](screenshots/tiles/compare/list-dark.png) |
| Now Playing | ![](screenshots/tiles/compare/now-playing-light.png) | ![](screenshots/tiles/compare/now-playing-dark.png) |

## Rounded album art

Line, Tiles and Orbit round their album art. Orbit's comes from its own generator, `tools/quaver-orbit-rings.py`, which loads `tools/quaver-art-corners.py` as a module (see [Orbit](#orbit)).

**Why corner images.** Rockbox draws album art (`%Cd`) as a plain rectangle and has no clip or mask. A skin image
with an alpha channel blends with the viewport's background colour (`lcd_alpha_bitmap_part_mix`, `DRMODE_SOLID`),
not with the art already on screen, so an anti-aliased PNG-style mask can't work. But an image *without* alpha is
drawn by `lcd_bitmap_transparent_part`, which skips magenta (`#FF00FF`) pixels. So:

- four r×r 24-bit BMPs, one per corner: the **page colour outside** the rounded corner and **magenta inside**;
- in the art viewport, `%Cd` first, then the four corners over it: `%Cd%xd(W)%xd(X)%xd(Y)%xd(Z)`, with the corners
  loaded at `(0,0)`, `(size−r,0)`, `(0,size−r)`, `(size−r,size−r)`;
- the edge: a pixel can't blend with art it doesn't know, so a pixel at least half inside the curve is magenta (the
  art shows) and one less than half inside is the page colour mixed towards the art viewport's surface colour by its
  coverage (8×8 supersampling). That keeps the curve smooth without a fringe of any one colour.
- the art viewport's `%Vb` is the theme's surface colour (Line: divider `#DADAD4`/`#2C2C2F`, Tiles: surface
  `#E7E5E0`/`#232323`), so non-square art (centred, `%Cl(…,c,c)`) sits on a neutral rounded card, not a hole.
- every colour goes through `m565()` (as in `tools/quaver-theme-bitmaps.sh`), so the corner's page colour lands on
  exactly the same RGB565 value as the skin's `%Vb` and doesn't show as a box.
- no art: `%?C<%Vd(a)|%Vd(n)>` shows a second viewport with a rounded placeholder image instead.

Image labels are single letters (`W X Y Z`): `%xd(Ka)` would mean image `K`, subimage `a`.

**The generator**, `tools/quaver-art-corners.py` (pure Python, no dependencies, re-runs byte-identically):

- with no arguments it writes Line's and Tiles' corners, light and dark (`artc-{tl,tr,bl,br}.bmp`), and Tiles'
  `artnone.bmp`, from the table at the top of the script;
- for another skin: `tools/quaver-art-corners.py --out wps/quaver-orbit-dark --size 96 --radius 12 --bg 080C10
  [--surface RRGGBB] [--accent RRGGBB]` writes the four corners for that art box and page colour (`--accent` adds a
  placeholder).

**Limits.** The corners are fixed to one page colour and one art box size, so the art viewport must sit on a plain
background of that colour, and a skin whose background is an image (not a flat `%Vb`) would need corners cut from
that image instead. Viewports that refresh (a clock, the time) must not overlap the art viewport, or their clear
wipes the corners until the next full redraw: Tiles' art ends at y 112, above the time.

| | Square, long tags | Non-square | No art | An hour in |
|---|---|---|---|---|
| Line Light | ![](screenshots/art/line-light-long.png) | ![](screenshots/art/line-light-wide.png) | ![](screenshots/art/line-light-none.png) | ![](screenshots/art/line-light-hour.png) |
| Line Dark | ![](screenshots/art/line-dark-long.png) | ![](screenshots/art/line-dark-wide.png) | ![](screenshots/art/line-dark-none.png) | ![](screenshots/art/line-dark-hour.png) |
| Tiles Light | ![](screenshots/art/tiles-light-long.png) | ![](screenshots/art/tiles-light-wide.png) | ![](screenshots/art/tiles-light-none.png) | ![](screenshots/art/tiles-light-hour.png) |
| Tiles Dark | ![](screenshots/art/tiles-dark-long.png) | ![](screenshots/art/tiles-dark-wide.png) | ![](screenshots/art/tiles-dark-none.png) | ![](screenshots/art/tiles-dark-hour.png) |
| Orbit Light | ![](screenshots/art/orbit-light-long.png) | ![](screenshots/art/orbit-light-wide.png) ![](screenshots/art/orbit-light-tall.png) | ![](screenshots/art/orbit-light-none.png) | ![](screenshots/art/orbit-light-progress-mid.png) |
| Orbit Dark | ![](screenshots/art/orbit-dark-long.png) | ![](screenshots/art/orbit-dark-wide.png) ![](screenshots/art/orbit-dark-tall.png) | ![](screenshots/art/orbit-dark-none.png) | ![](screenshots/art/orbit-dark-progress-mid.png) |

For Orbit, the last column is halfway through a 33-minute track (the ring is the point there); `orbit-<mode>-square.png`,
`-progress-late.png` are 1 % and 99 % in, `-long-playing.png` is the long tags scrolling.
`screenshots/art/<style>-<mode>-square.png` is the same track just after it starts. Corners at 6×:
![](screenshots/art/zoom-line-light-corner.png) ![](screenshots/art/zoom-tiles-dark-wide-corner.png)
![](screenshots/art/zoom-orbit-corners.png) (Orbit: square dark, wide light, tall dark)

## Icons

`icons/quaver_line_{light,dark}.16x16.bmp` and the matching `quaver_line_viewers_{light,dark}` strips are generated
from the public-domain Tango 16×16 strips by `tools/quaver-icons.sh`. Strokes keep their alpha and light fills fade
out, and everything takes Line's secondary text colour. Line's skinned lists show no icons; the strips are for
screens that draw Rockbox's standard list instead, such as plugins. `icons/quaver_tiles_*` are the same in Tiles'
secondary colour; Tiles' own tile icons are skin bitmaps (`icons.bmp`).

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
| accent | `original`, `red`, `amber`, `green`, `violet`, `pink` | Setting `appearance accent` (`enum quaver_accent`). `original` is the theme above, unchanged; every other accent is a variant `quaver-<style>-<mode>-<accent>` with its own cfg, skins and folder ([Accent colours](#accent-colours)). |

Fonts are shared (`fonts/*Inter*.fnt`). A theme names its fonts in `WPSLIST` (`Font:`) and in its skins (`%Fl`).

**Adding a style's real files** (UTL-T02/T03/T04): put its light skins in `wps/quaver-<style>-light.320x240x16.*`, add
its colour swap to `swap()` in `tools/quaver-skins.sh` (which makes the dark skins), give it its own drawing in `draw()`
in `tools/quaver-theme-bitmaps.sh`, add its icons, and point its two `WPSLIST` entries at its own files instead of
Line's.

**Compiled defaults:** a card without `config.cfg` boots into `quaver-line-dark`. The skins, Line icons, `19-Inter`
font and Line Dark colours are built in (`apps/quaver.h`, `QUAVER_DEFAULT_*` and `QUAVER_DARK_*`). The settings
default to Theme **Line** and Mode **Dark**.

## Orbit

From [design-concepts/Orbit.dc.html](design-concepts/Orbit.dc.html) and the two Orbit guides: *the screen mirrors the
wheel*. Everything is generated by `tools/quaver-orbit-rings.sh` (fonts, icons) and `tools/quaver-orbit-rings.py`
(skins and bitmaps for both modes). Edit the script, not the generated `.sbs`/`.wps`.

| Token | Light | Dark | Used for |
|-------|-------|------|----------|
| Background | `#EEF0F3` | `#0B0C10` | Screen |
| Text | `#121418` | `#F1F2F5` | Centre label, title, knob |
| Secondary | `#5B606B` | `#8E929C` | Counts, artist, hints, icons |
| Ring track | `#D3D7DE` | `#262932` | Unfilled ring, menu ring |
| Node | `#E0E3E9` | `#1B1D24` | Unselected item |
| Accent | `#0A7F6B` | `#3BE3C4` | Selection, progress, volume (ink `#FFFFFF` / `#0D0E12`) |

These are the design's values. The theme uses the nearest colour the 16-bit (RGB565) screen shows exactly (for
example `#EEF0F3` → `#EFEFEF`): the skin parser truncates `%Vb` colours but the BMP loader rounds, so other values
come out slightly different in text areas and in bitmaps and show as faint boxes.

Type: Inter Display SemiBold 22 px (`23-InterDisplay-SemiBold`) for the centre label and title, Inter 14 px
(`15-Inter`) for artist and hints, JetBrains Mono Medium 12 px (`14-JetBrainsMono-Medium`) for counts, times and the
status line, and Inter Display Medium 56 px digits (`58-InterDisplay-Medium`) for the volume.

**Now Playing.** A ring of radius 100 centred at (160, 131): the track (6 px) fills clockwise from 12 o'clock with a
knob at the end. While the volume changes (`%mv`), the same ring shows 60 volume ticks (14 px) and the centre shows the
volume. The centre has, from the top: the album art, title, artist, `elapsed / length` and the play-state hub (a
16 px accent disc: dot = playing, bars = paused, square = stopped). The top line shows the playlist position and the
battery.

**Indicators** (UTL-T30, a user request; the design has none). Like at the bottom left and Shuffle and Repeat at the
bottom right, lined up under the playlist position and the battery: 24 px discs at (12, 208), (260, 208) and
(288, 208), outside the ring. Off is the node colour with the icon in the secondary colour, on is the accent with the
icon in the ink, like the ring menu's nodes. They only show state; MENU still opens the
[Now Playing menu](#now-playing-menu), which changes them.

- **One strip per indicator**, all states as frames (`%xl` with a frame count), so they cost 3 bitmaps and 3 buflib
  handles: `like.bmp` (`%Qf`: liked, not), `shuffle.bmp` (`%ps`: on, off), `repeat.bmp` (`%mm`: off, All, One,
  Repeat Shuffle, A-B).
- **Icons** are drawn by the generator as strokes on a 24-unit grid, 16 px, from the Line set's shuffle and repeat
  (`modes.bmp`) and a heart (an outline when not liked, filled when liked). Repeat One is a single loop with a "1" (a
  "1" between the rails of the repeat icon doesn't read at 16 px), Repeat Shuffle shows the shuffle arrows and A-B two
  bars and an arrow. Only Off, All and One come from the menu; the other two from *Settings → Advanced*.
- **`%Qf`** is a Quaver skin tag (`lib/skin_parser/tag_table.c`, `apps/gui/skin_engine/skin_tokens.c`): the playing
  song is in `/Playlists/Favourites.m3u8`. `quaver_liked()` (`apps/quaver_nowplaying.c`) reads the file once per song
  and keeps the answer, so a redraw never reads it. The menu's Like / Liked updates it (the heart changes as soon as
  the menu closes), opening the menu reads the file again, and USB unplug forgets it (a sync may have changed the
  file).
- **Memory** (Orbit Dark, simulator): buflib handles 133 → 136, the WPS's images 391,216 → 401,584 bytes (+10 KB) and
  its parse tree 516,272 → 519,464 bytes.
- The shuffle viewport overlaps the ring viewport's box, not its tiles. It comes after it in the skin, so a full
  redraw clears the ring's box first.

**Sleep timer** (B1-T27, a user request). While the sleep timer runs, the time left shows to the right of the heart:

- **Format:** *1h 15min*, *1h*, *5min*, and *45s* under a minute. The minutes round up, as a countdown reads: it shows
  *5min* until 4:00 is left. From 10 hours it shows hours only. Nothing shows when the timer is off.
- **Box:** a 49 × 14 viewport at (41, 214), its line centred on the heart. The text is in the status font (JetBrains
  Mono 14, the playlist position's) and the secondary colour, like the top line.
- **Fit:** *1h 15min* is 48 px wide. In these rows the ring's nearest tiles start at x 90, so the box ends at 89 (the
  generator's overlap check includes it).
- **`%Qs`** is a Quaver skin tag: `quaver_sleep_left()` (`apps/quaver.c`) formats stock `get_sleep_timer()` (seconds
  left), and returns nothing when `get_sleep_timer_active()` is false. It's a dynamic tag, refreshed with the elapsed
  time (`%pc`); no extra full redraws.
- **Memory:** text only, no glyph, so no new bitmap. Buflib handles 136 → 136, parse tree 519,464 → 520,144 bytes
  (Orbit Dark, simulator).

Simulator, timer set at boot (`set_sleeptimer_duration()`), about 25 s before each shot:

| | Off | 1h 15min | 5min | Under a minute |
|---|---|---|---|---|
| Dark | ![](screenshots/orbit/sleep/dark-off.png) | ![](screenshots/orbit/sleep/dark-75.png) | ![](screenshots/orbit/sleep/dark-5.png) | ![](screenshots/orbit/sleep/dark-1.png) |
| Light | ![](screenshots/orbit/sleep/light-off.png) | ![](screenshots/orbit/sleep/light-75.png) | ![](screenshots/orbit/sleep/light-5.png) | ![](screenshots/orbit/sleep/light-1.png) |
| Dark, amber | ![](screenshots/orbit/sleep/dark-amber-off.png) | ![](screenshots/orbit/sleep/dark-amber-75.png) | ![](screenshots/orbit/sleep/dark-amber-5.png) | ![](screenshots/orbit/sleep/dark-amber-1.png) |
| Light, pink | ![](screenshots/orbit/sleep/light-pink-off.png) | ![](screenshots/orbit/sleep/light-pink-75.png) | ![](screenshots/orbit/sleep/light-pink-5.png) | ![](screenshots/orbit/sleep/light-pink-1.png) |

Simulator, a long title playing: all off and not liked; shuffle on with Repeat All; Repeat One; liked (straight after
*Like* in the menu). [MENU still opens the menu](screenshots/orbit/indicators/dark-menu.png).

| | Off | Shuffle, Repeat All | Repeat One | Liked |
|---|---|---|---|---|
| Dark | ![](screenshots/orbit/indicators/dark-off.png) | ![](screenshots/orbit/indicators/dark-shuffle-repeat-all.png) | ![](screenshots/orbit/indicators/dark-shuffle-repeat-one.png) | ![](screenshots/orbit/indicators/dark-liked.png) |
| Light | ![](screenshots/orbit/indicators/light-off.png) | ![](screenshots/orbit/indicators/light-shuffle-repeat-all.png) | ![](screenshots/orbit/indicators/light-shuffle-repeat-one.png) | ![](screenshots/orbit/indicators/light-liked.png) |
| Dark, amber | ![](screenshots/orbit/indicators/dark-amber-off.png) | ![](screenshots/orbit/indicators/dark-amber-shuffle-repeat-all.png) | ![](screenshots/orbit/indicators/dark-amber-shuffle-repeat-one.png) | ![](screenshots/orbit/indicators/dark-amber-liked.png) |
| Light, pink | ![](screenshots/orbit/indicators/light-pink-off.png) | ![](screenshots/orbit/indicators/light-pink-shuffle-repeat-all.png) | ![](screenshots/orbit/indicators/light-pink-shuffle-repeat-one.png) | ![](screenshots/orbit/indicators/light-pink-liked.png) |

Every frame (liked, not; shuffle on, off; repeat off, All, One, Shuffle, A-B), 3×:

![](screenshots/orbit/indicators/strips-dark.png)
![](screenshots/orbit/indicators/strips-light.png)

**Album art.** The design has no slot for art, so it sits at the top of the ring's centre:
- **Size and corners:** a 64 px square at (128, 52) with radius-12 corners, made as in
  [Rounded album art](#rounded-album-art). The art viewport's surface is `#E0E3E9` (light) or `#1B1D24` (dark), so
  non-square art sits on a rounded card.
- **No art:** the accent placeholder with a note (`artnone.bmp`).
- **Volume display:** while the volume shows, a blank page-coloured viewport covers the art box. Hidden, the art
  viewport is cleared to its own surface colour and would otherwise show as a block above the dB value.
- **Fit:** the art and text boxes stay inside the ring, and the generator's tile overlap check covers them.

The skin language has no arcs, so the ring is **cut into 104 tiles** (up to 14×14 px, cropped to the ring). Each tile is
a bitmap strip with one frame per look it can have (1,324 frames in all, about 0.5 MB in RAM). The `.wps` picks each
tile's frame with a nested `%if` on `%px` (progress in per mille, 0.5 % steps) or `%pv` (volume). Things to know:

- `%if(tag, >, n, scale)`: the fourth parameter is a decimal and the parser stores it ×10, so `100` gives a scale of
  1000 and `6.1` a scale of 61.
- Skin images are drawn opaque (alpha blends with the viewport's background colour), so tiles can't overlap; they are
  cropped instead, and the script refuses to build if a tile touches a centre text box (images are redrawn on every
  refresh and would erase the text).
- The tiles sit on one long skin line, because every line of a viewport clears a text row.

**Lists (the ring menu).** The list area holds **one item**, so the selection never moves: it sits on an arc of the ring
at 9 o'clock as a 40 px accent node with its icon, its label and "*n* · OK to open". `%LT(offset)`/`%LI(offset)` draw the
two items before and after it on the arc as 32 px nodes (the nearer ones in the text colour, the outer ones in the
secondary colour). This applies to every list (menus, the database, settings, the file browser). The node images are
strips indexed by list icon number (`%xd(N, %LI(k), 2)`: frame 0 is an empty node for items without an icon).

**Compromises** (what the skin engine can't do without core changes, which UTL-T03 rules out):

- The menu is not a full ring that turns: lists can't be laid out around a circle, and the screen is 320×240, not
  square. The selection stays fixed and the list moves past it on an arc, with the neighbours above and below.
- The centre shows the item's position, not its count ("214 albums"): skins can't see how many entries a menu item
  leads to.
- "Six items per ring, more page to a new ring" doesn't apply: lists scroll.
- Space Grotesk isn't packaged; Inter Display (same family as the UI font) stands in.
- Icons are the Line set (Tango line art) recoloured, not the design's simple stroke icons.
- The volume shows Rockbox's dB value (`-20`), not a 0-100 number: skins can't do arithmetic.
- Progress moves in 0.5 % steps (about 1 s on a 3-4 minute track).

**Design and simulator.** The design screens are redrawn from the HTML as SVG (`design-*.png`, node icons simplified);
the rest are from the simulator.

| | Design | Simulator |
|---|---|---|
| Now Playing (light) | ![](screenshots/orbit/light/design-now-playing.png) | ![](screenshots/orbit/light/progress-start.png) ![](screenshots/orbit/light/progress-mid.png) ![](screenshots/orbit/light/progress-late.png) |
| Now Playing (dark) | ![](screenshots/orbit/dark/design-now-playing.png) | ![](screenshots/orbit/dark/progress-start.png) ![](screenshots/orbit/dark/progress-mid.png) ![](screenshots/orbit/dark/progress-late.png) |
| Ring menu (light) | ![](screenshots/orbit/light/design-ring-menu.png) | ![](screenshots/orbit/light/main-menu.png) ![](screenshots/orbit/light/artists.png) ![](screenshots/orbit/light/settings.png) |
| Ring menu (dark) | ![](screenshots/orbit/dark/design-ring-menu.png) | ![](screenshots/orbit/dark/main-menu.png) ![](screenshots/orbit/dark/artists.png) ![](screenshots/orbit/dark/settings.png) |
| Volume (light) | ![](screenshots/orbit/light/design-volume.png) | ![](screenshots/orbit/light/volume.png) |
| Volume (dark) | ![](screenshots/orbit/dark/design-volume.png) | ![](screenshots/orbit/dark/volume.png) |

## Files

| File | Made by |
|------|---------|
| `wps/quaver-line-light.320x240x16.{wps,sbs}` | by hand, from the Line design |
| `wps/quaver-tiles-light.320x240x16.{wps,sbs}` | by hand, from the Tiles design |
| `wps/quaver-{line,tiles}-dark.320x240x16.{wps,sbs}` | `tools/quaver-skins.sh` (colour swap of the light files) |
| `wps/quaver-{line,tiles}-<mode>/*.bmp` | `tools/quaver-theme-bitmaps.sh` (needs `rsvg-convert`) |
| `wps/quaver-{line,tiles}-<mode>/artc-*.bmp`, `wps/quaver-tiles-<mode>/artnone.bmp` | `tools/quaver-art-corners.py` (Orbit's are made by `tools/quaver-orbit-rings.py`, which calls it) |
| `wps/quaver-orbit-<mode>.320x240x16.{wps,sbs}`, `wps/quaver-orbit-<mode>/*.bmp` | `tools/quaver-orbit-rings.py` (both modes) |
| `fonts/14-JetBrainsMono-Medium.fnt`, `fonts/23-InterDisplay-SemiBold.fnt`, `fonts/58-InterDisplay-Medium.fnt`, `icons/quaver_orbit_*` | `tools/quaver-orbit-rings.sh` (also runs the `.py`) |
| `wps/WPSLIST` (six `quaver-<style>-<mode>` entries) | by hand, becomes `themes/quaver-*.cfg` |
| accent variants: `wps/quaver-<style>-<mode>-<accent>.320x240x16.{wps,sbs}`, `wps/quaver-<style>-<mode>-<accent>/`, the `WPSLIST` block between the `quaver accents` markers, the accent enum in `apps/quaver.h` | `tools/quaver-accents.sh` (all of the generators above, then `tools/quaver-accents.py`) |
| `fonts/*Inter*.fnt` | `tools/quaver-fonts.sh` |
| `icons/quaver_line_*`, `icons/quaver_tiles_*` | `tools/quaver-icons.sh` |
| `apps/bitmaps/native/quaverlogo.*.bmp` (the boot screen's logo mask) | `tools/quaver-boot-logo.py` (needs `fonts-inter` and `python3-fonttools`) |
| `docs/quaver/screenshots/<style>/<mode>/*.png` | `tools/quaver-screenshots.sh build-sim` |
| `docs/quaver/screenshots/{line,tiles}/compare/*.png` | design render next to the simulator screenshot |

Edit the light skins, then run `tools/quaver-skins.sh` to regenerate the dark ones.

## Appearance

*Settings → Appearance* is the first Settings item:

- **Colours:** the accent ([Accent colours](#accent-colours)).
- **Theme:** **Line** (default), **Orbit** or **Tiles**.
- **Mode:** **Dark** (default), **Light** or **Auto**. Auto uses the RTC: light from *Light from* (default 07:00)
  and dark from *Dark from* (default 19:00), in 30-minute steps.

Changing Theme, Mode or either time loads `/.rockbox/themes/quaver-<style>-<mode>.cfg` at once. In Auto, the firmware
checks at most every 30 seconds, on UI activity, and switches the theme when the time crosses a boundary
(`apps/quaver.c`). The settings are saved as `appearance theme`, `appearance`, `appearance light from` and
`appearance dark from` in `config.cfg`. Loading a theme cfg sets the normal Rockbox theme settings (skins, font,
icons, colours), so *Theme Settings* still works. Changing Theme or Mode loads a Quaver theme again.

## Settings from the companion

The companion (`quaver settings`, and *Player settings* in its terminal UI) changes the player's settings from the
computer. This is the contract between the companion and the firmware (USA-T05 implements the firmware side).

**The companion never writes `/.rockbox/config.cfg`.** The player keeps its settings in RAM and writes them back to
that file, so an edit made over USB would be lost or overwritten. Instead:

1. **Pending file.** The companion writes `/.quaver/pending-settings.cfg` in plain Rockbox `.cfg` syntax: one
   `name: value` per line, `#` comments, names as in `config.cfg` (`appearance theme: orbit`). Values are written
   the way the firmware writes them (`appearance light from: 450`, minutes; `jump letter: off`). Each name appears
   once, and no line is longer than 127 characters (the firmware's line buffer). The file is replaced atomically
   (temp file, then rename), and removed when nothing is pending.
2. **Firmware applies it** on its next boot, or when USB is unplugged:
   - It reads the file with the normal `.cfg` parser.
   - It applies each setting it knows with a valid value, then saves the settings. A theme or mode change loads
     the Quaver theme as if chosen in the menu.
   - It deletes the pending file.
   - **EQ preset:** `quaver eq preset` only records the last preset picked. A plain `.cfg` load doesn't apply it, so
     when the pending file sets it, the import calls `quaver_eq_apply_preset()` (`apps/quaver.h`). That sets
     `eq enabled`, `eq precut` and the `eq filter` gains, the same as picking the preset on the player. The companion
     only sends `flat`, `bass`, `treble` or `vocal`. `custom` is set on the player, by tuning the equalizer.
3. **Result file.** The firmware writes `/.quaver/settings-applied.json`:

   ```json
   {"time": "2026-12-12T09:30:00Z", "applied": ["appearance theme", "shuffle"],
    "rejected": [{"name": "volume", "reason": "out of range"}]}
   ```

   - `time` is RFC 3339, or the player's Unix seconds (USA-T05 writes these), or `null` without a clock. The player's
     clock is local time with no zone, as in the play log, so its seconds are local wall-clock seconds. The companion
     shifts them by the computer's zone, as it does for the play log.
   - `applied` lists the names set.
   - `rejected` lists names it didn't know, or values it refused, with a short reason for a person to read.
   - Each apply replaces the file.

**Reading.** The companion shows `config.cfg` with the sound settings the firmware keeps in `/.rockbox/.resume.cfg`
(`volume`, `pitch`, `speed`), and the pending file over both. A row from the pending file is marked *pending* until
the player applies it. After the next connect, Home and *Player settings* show the result file: applied count, time
and each rejection.

**Validation, before anything is written:**
- **Quaver settings, exactly:**
  - `appearance theme`: line, orbit or tiles.
  - `appearance`: light, dark or auto.
  - `appearance light from` / `appearance dark from`: 0–1410, in steps of 30.
  - `jump letter`: on or off.
  - `quaver eq preset`: flat, bass, treble or vocal from the Mac; `custom` is shown but not sent.
  - `quaver sleep timer`: 0–43200 (seconds, B1-T26; it was minutes, 0–120).
- **Stock Rockbox settings by name**, with their values where the source lists them: choices, ranges and colours.
  The list is `companion/internal/devsettings/stock_gen.go`. `tools/quaver-settings-list.py [build dir]` generates
  it from `apps/settings_list.c`, run through the erosqnative build's preprocessor so its `#if`s match the H2.
  Re-run it after changing settings, and `go test ./internal/devsettings` checks the companion's Settings screen
  against it.
- **Sound ranges:** the H2's sound ranges (Volume −74 to −2 dB in steps of 2, Bass and Treble ±24, Balance ±100)
  come from `firmware/export/eros_qn_codec.h` and `audiohw.h`. They are kept in `devsettings/spec.go`.

**The Settings screen** mirrors the player's Settings menu (USA-T02): Appearance, Behaviour, Sound, About and
Advanced, with the same labels. It is one table, `Items` in `companion/internal/devsettings/spec.go`. Each entry
holds a label, a section, the cfg name, the choices or range, and an optional "show only when" condition: *Light
from* and *Dark from* show when Light / Dark is Scheduled. Adding a setting, such as Colours in USA-T03, is one entry.
The menu's labels map to the cfg values the firmware writes; for example *Scheduled* is `appearance: auto`. A
Settings-screen choice list can offer fewer values than the firmware accepts (ReplayGain: Off, Track and Album). An
import still keeps any value the firmware takes. Quaver settings and the H2's number ranges are exact.

**Not covered.**
- **Not persistent:** the player's Sleep timer resets to Off at boot (`quaver sleep timer`), and Date & time is the
  RTC, not a `.cfg` setting, so neither is on the screen. The sleep timer name is still accepted from a `.cfg`, but
  setting it does nothing lasting.
- **Nothing to set:** About.
- **Resume state:** `.resume.cfg` entries such as `IDX` and `CRC` aren't settings and are never written.

## Accent colours

*Settings → Appearance → Colours* picks one of six swatches. **Original** is each theme's own accent (Line orange,
Orbit teal, Tiles blue), so nothing changes until a user picks another. The list shows the names: Quaver's lists are
drawn by the skins, which can't colour one row differently from another. Moving the cursor changes nothing. **Select**
applies and saves (`appearance accent` in `config.cfg`), and **Back** leaves the accent as it was.

**What the accent is**, per theme:

- **Line:** the list selection bar (`%Vg` in the `.sbs`, the selector colours in the cfg), `select.bmp`, the
  no-art tile `noart.bmp`, and on Now Playing the filled segments and the indicators when on.
- **Tiles:** the first section colour: the Library, Music and Albums tiles, the list selector, the progress segments
  and the section dot, and the no-art placeholder. The other sections (Artists orange, Songs green, Playlists pink)
  keep their colours, so Green and Pink look like one of them.
- **Orbit:** the selected node, the hub, the progress and volume arc, the battery when charging, and the no-art note.

**Ink** is what's drawn *on* the accent: Line's selection text and chevron, Tiles' section text and icon, Orbit's
selected node icon. It is the theme's white or its near-black, whichever contrasts more with the accent. That rule
gives back every theme's original ink.

**Palette** (`tools/quaver-accents.py`, which also checks it): light-mode values are deep, with white ink; dark-mode
values are bright, with dark ink. Every new swatch has at least 4.5:1 against its ink and against every theme's page
in its mode. Contrast is WCAG 2.

| Swatch | Mode | Accent | Ink | Ink on accent | Line page | Tiles page | Orbit page |
|---|---|---|---|---|---|---|---|
| Original | light | (per theme) | | Line FF6A2B/111111 6.61, page 2.59; Tiles 3D5AFE/FFFFFF 5.13, page 4.71; Orbit 0A7F6B/FFFFFF 4.93, page 4.32 | | | |
| Original | dark | (per theme) | | Line FF6A2B/111111 6.61, page 6.70; Tiles 3D5AFE/FFFFFF 5.13, page 3.71; Orbit 3BE3C4/0D0E12 11.91, page 12.07 | | | |
| Red | light | `C8102E` | `FFFFFF` | 5.88 | 5.34 | 5.40 | 5.15 |
| Red | dark | `FF6B6B` | `111111` | 6.80 | 6.90 | 6.86 | 7.04 |
| Amber | light | `A15C00` | `FFFFFF` | 5.19 | 4.71 | 4.76 | 4.55 |
| Amber | dark | `FFB224` | `111111` | 10.47 | 10.62 | 10.55 | 10.84 |
| Green | light | `13773A` | `FFFFFF` | 5.63 | 5.11 | 5.17 | 4.93 |
| Green | dark | `3DD37A` | `111111` | 9.71 | 9.85 | 9.78 | 10.05 |
| Violet | light | `7A3FE0` | `FFFFFF` | 5.81 | 5.27 | 5.33 | 5.09 |
| Violet | dark | `B197FC` | `111111` | 7.82 | 7.94 | 7.88 | 8.10 |
| Pink | light | `C0267A` | `FFFFFF` | 5.53 | 5.02 | 5.07 | 4.84 |
| Pink | dark | `FF7EB6` | `111111` | 8.01 | 8.13 | 8.08 | 8.30 |

**Files.** Each variant is a theme of its own (`themes/quaver-<style>-<mode>-<accent>.cfg`), so the loader just
appends `-<accent>` to the name, and falls back to the base theme if a variant cfg is missing. A variant folder keeps
only the bitmaps the accent changes. Its skins load every other bitmap from the base theme by absolute path
(`/.rockbox/wps/quaver-<style>-<mode>/<file>.bmp`), and `wpsbuild.pl` doesn't copy absolute paths. So the zip holds
each shared bitmap once:

| Variant folder | Keeps |
|---|---|
| Line | `select.bmp`, `noart.bmp`, `segon.bmp`, `like.bmp`, `shuffle.bmp`, `repeat.bmp` |
| Tiles | the tile strips, the segments, the dot, `artnone.bmp`, and `icons.bmp` when the ink differs from white (dark mode) |
| Orbit | `nodesel.bmp`, `hub.bmp`, `artnone.bmp`, `like.bmp`, `shuffle.bmp`, `repeat.bmp` and 92 of the 104 ring tiles (every one the arc crosses) |

The release zip grew from 10.8 MB to 12.1 MB with the 30 variants. Unpacked, the themes on the card grew from 5.4 MB
to 24.0 MB, mostly Orbit's ring tiles.

**Regenerating:** `tools/quaver-accents.sh` runs every theme generator in order. A re-run is byte-identical. To
change a swatch, edit `SWATCHES` in `tools/quaver-accents.py` and run it.

| Home | Now Playing |
|---|---|
| ![](screenshots/accents/home.png) | ![](screenshots/accents/now-playing.png) |

## Now Playing menu

The design's quick settings, and the song actions from the context menu, as one menu (USA-T10,
`apps/quaver_nowplaying.c`): Shuffle, Repeat, Like / Liked, Add to Playlist, Sleep Timer and Playing Next. Like, Add
to Playlist and Playing Next only show while a song plays or is paused.

- **A simplelist, not the Quickscreen.** Rockbox's quick screen draws itself and isn't skinnable. A simplelist is
  drawn by the theme's `%Lb` list like every other menu, so it's Orbit's arc, a Tiles carousel or Line's rows, in
  light and dark, with nothing per theme. OK steps a value and shows the list again on the same row.
- **The value is part of the row's text** ("Shuffle: On"). Each skin draws a row with one `%LT`, so a row can't hold
  a second, right-aligned value without a change to every skin.
- **Shorter words in Tiles.** A Tiles tile's text is 148 px wide in 29 px Inter Bold, and a longer name scrolls. "Add
  to Playlist" (156 px), "New Playlist…" (153) and "Sleep Timer: 30min" (203) don't fit, so in Tiles they're "Add to
  List", "New Playlist" and "Sleep: 30min". Tiles also writes hours and minutes as "1h15m": the longest, "Sleep:
  11h45m", is 146 px ("Sleep: 11h 45min" would be 170). Every other row fits as it is. Line and Orbit keep the full
  words and "1h 15min".
- **One way in.** Under `QUAVER`, `quickscreen_show()` opens this menu, so every screen that opened the Quickscreen
  (lists, the file browser, menus, the playlist viewer, Now Playing) opens the menu and nothing on erosq reaches the
  old Quickscreen. The keymap does the rest: MENU (`MENU|REL`) is `ACTION_STD_QUICKSCREEN` and
  `ACTION_WPS_QUICKSCREEN`, hold MENU is `ACTION_STD_MENU` and `ACTION_WPS_MENU` (Home), and hold OK in lists is
  `ACTION_STD_CONTEXT` (the item's context menu). Hold OK on Now Playing stays `ACTION_WPS_QUICKSCREEN`.
- **Hold MENU at Home.** The root menu returns `GO_TO_PREVIOUS` on `ACTION_STD_MENU`. `root_menu.c` keeps Home open
  instead, so hold MENU always ends at Home.
- **Hold MENU and hold BACK inside the menu** close it and leave a request, like `quaver_hold_back_request()`, that the
  screen it returns to acts on: `quaver_home_take()` (Home) and `quaver_hold_back_take()` (Now Playing) in `tree.c`,
  `wps.c`, `menu.c` and simplelists.
- **Simplelists** (Colours, Scrolling, About, Rockbox Info, the playlist picker, …) don't go through
  `quickscreen_show()`'s callers, so `simplelist_show_list()` handles the two buttons itself: MENU opens the menu and
  shows the list again; hold MENU closes the list like BACK and asks for Home, which the menu it returns to
  (`do_menu()`) acts on.
- **Value lists** (`option_select.c`) cancel on MENU and hold MENU, without changing the setting, and leave a
  request for `do_menu()`: the Now Playing menu (`quaver_np_menu_take()`) or Home.
- **Icons**, for themes that draw them (Orbit's nodes): the closest stock types, `Icon_Menu_setting` on Shuffle, Repeat
  and Sleep Timer, `Icon_Audio` (a note) on Like, `Icon_Playlist` on Add to Playlist, Playing Next and the playlist
  picker. No new bitmaps.
- **Orbit's hint** under the selected item comes from `tools/quaver-orbit-rings.py` (`HINT`): in the list titled
  "Now Playing" it's *OK to change* on rows with `Icon_Menu_setting` (17), *OK to like* / *OK to unlike* on Like /
  Liked, and *OK to open* on the rest. Every other list keeps *OK to open*, including settings rows with the same icon.
- **No nesting.** In the menu's own list, MENU closes it and hold MENU goes Home. In a screen opened from it (Playing
  Next, the playlist picker), MENU does nothing: `quaver_now_playing_menu()` returns at once while it's open.
- **Like** appends to or removes from `/Playlists/Favourites.m3u8` in the companion's format (`#EXTINF:<s>,<artist> -
  <title>`, then `../Music/...`). A line matches the song whichever way it's written: relative, absolute or with
  backslashes, CRLF or LF. Removing a song rewrites the file without its line and the `#EXTINF` before it (through
  `Favourites.m3u8.tmp`). The companion merges the file with the server's stars at the next sync
  (`companion/internal/playlist` `Merge`).
- **Add to Playlist** lists `/Playlists/*.m3u8` and `*.m3u` except Favourites, A–Z, after *New Playlist…*
  (`kbd_input()`, saved as `<name>.m3u8`), and appends the song the same way, unless it's there already.

| | Line Light | Line Dark | Orbit Light | Orbit Dark | Tiles Light | Tiles Dark |
|---|---|---|---|---|---|---|
| Menu | ![](screenshots/now-playing-menu/line-light-menu.png) | ![](screenshots/now-playing-menu/line-dark-menu.png) | ![](screenshots/now-playing-menu/orbit-light-menu.png) | ![](screenshots/now-playing-menu/orbit-dark-menu.png) | ![](screenshots/now-playing-menu/tiles-light-menu.png) | ![](screenshots/now-playing-menu/tiles-dark-menu.png) |
| OK on Shuffle | ![](screenshots/now-playing-menu/line-light-shuffle-on.png) | ![](screenshots/now-playing-menu/line-dark-shuffle-on.png) | ![](screenshots/now-playing-menu/orbit-light-shuffle-on.png) | ![](screenshots/now-playing-menu/orbit-dark-shuffle-on.png) | ![](screenshots/now-playing-menu/tiles-light-shuffle-on.png) | ![](screenshots/now-playing-menu/tiles-dark-shuffle-on.png) |
| Add to Playlist | ![](screenshots/now-playing-menu/line-light-picker.png) | ![](screenshots/now-playing-menu/line-dark-picker.png) | ![](screenshots/now-playing-menu/orbit-light-picker.png) | ![](screenshots/now-playing-menu/orbit-dark-picker.png) | ![](screenshots/now-playing-menu/tiles-light-picker.png) | ![](screenshots/now-playing-menu/tiles-dark-picker.png) |

Orbit's hint and icons: the menu (*OK to change*), Like before and after liking (*OK to like*, *OK to unlike*), and a
Library list and *Settings → Behaviour* (a setting row with the same icon as Shuffle), which still say *OK to open*:

| | Menu | Like | Liked | Library | Behaviour |
|---|---|---|---|---|---|
| Light | ![](screenshots/now-playing-menu/orbit-light-menu.png) | ![](screenshots/now-playing-menu/orbit-light-like.png) | ![](screenshots/now-playing-menu/orbit-light-liked.png) | ![](screenshots/now-playing-menu/orbit-light-library.png) | ![](screenshots/now-playing-menu/orbit-light-behaviour.png) |
| Dark | ![](screenshots/now-playing-menu/orbit-dark-menu.png) | ![](screenshots/now-playing-menu/orbit-dark-like.png) | ![](screenshots/now-playing-menu/orbit-dark-liked.png) | ![](screenshots/now-playing-menu/orbit-dark-library.png) | ![](screenshots/now-playing-menu/orbit-dark-behaviour.png) |

Every row in Tiles (Light, then Dark), with Repeat on One and the longest Sleep Timer value before B1-T26
(*Sleep: 1:45 hr*; now it's *Sleep: 11h45m*, below):

| Tiles Light | Tiles Dark |
|---|---|
| ![](screenshots/now-playing-menu/tiles-light-rows.png) | ![](screenshots/now-playing-menu/tiles-dark-rows.png) |

### Sleep timer picker (B1-T26, B1-T29)

OK on the menu's Sleep Timer row, or on *Settings → Behaviour → Sleep Timer*, opens the picker
(`apps/quaver_sleep.c`). It's drawn in C in each theme's colours and accent, with one layout per theme:

- **Orbit: full screen, like Orbit's Now Playing volume display** (B1-T29). Everything under the status bar is
  cleared to the page colour, so no list shows round it. Orbit's volume ring: 60 ticks, 14 px long (radius 86 to
  100), round (160, 131). Ticks fill clockwise from 12 o'clock in the accent, the rest are the track colour. The fill
  is the value's place on the ladder (step × 60 / 61), not its length in time, so 5 minutes doesn't round to an
  empty ring. The time is in the middle: digits in `58-InterDisplay-Medium` (the volume's font, digits only) and the
  units (`s`, `min`, `h`, *Off*) in `23-InterDisplay-SemiBold` (Orbit's title font), on one baseline, with *SLEEP
  TIMER* under it in `14-JetBrainsMono-Medium`, secondary colour, the font and colour of *VOLUME dB* (B1-T31; B1-T29
  had `29-Inter-Bold` and `13-Inter-MediumCaps`, which Orbit's skins don't load).
- **Line: full screen, a segmented bar** (B1-T29), the look of Tiles' Now Playing progress bar (`segon.bmp` /
  `segoff.bmp`), the same geometry as Line's Now Playing bar: 20 segments, 10 × 10 px, 4 px apart (14 px pitch), corner
  radius 2.5, 276 px wide from x 22, top at y 172. Filled segments are the accent, empty ones Line's divider colour
  (`#DADAD4` light, `#2C2C2F` dark), filled by the place on the ladder (step × 20 / 61, at least
  one for 30s). Above the bar, centred: the time with its digits in `64-Inter-SemiBold-Digits` (Tiles' big time) and
  its units in `23-Inter-SemiBold` (Line's title font), baseline y 132, then *SLEEP TIMER* in `13-Inter-MediumCaps`.
  The geometry and colours are the `SEG_*` constants.
- **Tiles** (to be removed) keeps B1-T26's round window over the list: the same ring on a page-coloured disc of radius
  106 with a 1.5 px edge in the track colour.
- **Fonts: nothing is loaded when the picker opens** (B1-T31). It takes fonts that are already in memory, found by
  path with `font_filename_matches_loaded_id()`. That means no file access, no allocation and no reference taken:
  - Every font it uses is one of the theme's own skin fonts (`%Fl`), loaded with the theme. Orbit uses its
    `.wps`/`.sbs` 58 px digits, 23 px Display SemiBold and JetBrains Mono. Line uses its `.wps`
    `64-Inter-SemiBold-Digits` and `23-Inter-SemiBold` (since B1-T28's player) and its `.sbs`
    `13-Inter-MediumCaps`. Tiles uses its `.wps` 64 px digits and `.sbs` `29-Inter-Bold` and `13-Inter-MediumCaps`.
    So it costs no memory and no handle.
  - A font that isn't there (a card without the file) falls back to the UI font.

  **Why:** B1-T26/T29 called `font_load()` on every open and `font_unload()` on close, and that made music stutter.
  The audio buffer holds all free memory (`core_alloc_maximum()`), so a font allocation while playing made buflib
  shrink it. Playback's `shrink_callback()` stops the codec, moves the buffer and starts again, and that's the
  stutter. The sim, logging `shrink_callback()` and `font_load_ex()`, opening the picker 10 times while playing:

  | | Before | After |
  |---|---|---|
  | Orbit, first open | `29-Inter-Bold` 145,152 B and `13-Inter-MediumCaps` 32,512 B allocated. Two buffer shrinks, the first with playback on, then "Codec: cleaning up" and a restart | nothing |
  | Line, first open | `64-Inter-SemiBold-Digits` 21,333 B, then `23-Inter-SemiBold` and `13-Inter-MediumCaps` reloaded larger. Three shrinks and a codec restart | nothing |
  | Every open | each file opened again (disk I/O), and the skin's own font reloaded (`font_load()` asks for the whole file, more than the skin's glyph cache) | nothing |
  | 10 opens / closes | 2 (Orbit) / 3 (Line) shrinks | 0 allocations, 0 shrinks, no codec restart |

  Before B1-T28, no Line skin loaded the 64 px digits, so that version of this fix loaded them once at startup and
  kept them. Line's `.wps` now has them, so nothing is kept.

  Keeping Orbit's B1-T29 fonts was the other way to fix it. That would hold 177 KB for good, and `29-Inter-Bold` is
  larger than the font buffer cap, so it would read glyphs from the card while drawing.
- **Colours:** the theme's text and page colours (`fg_color`, `bg_color`) and its accent, worked out from the theme
  name as the USB screen does (`quaver_usb_accent` in `apps/bitmaps/quaver_usb_art.h`). Secondary is 58 % text on
  the page and the track 18 %, as on the USB screen.
- **Drawing:** anti-aliased shapes (4 × 4 samples a pixel, `lcd_alpha_bitmap_part()`), the same code as the USB
  screen's. Each step clears the screen under the status bar (Tiles: the inside of the disc) and redraws the ticks or
  segments, each in its own small box, and the text.
- **Status bar:** off while the picker shows (`viewportmanager_theme_enable(false)`), so it stays as it was when the
  picker opened (the clock doesn't tick). Orbit's and Tiles' lists are drawn by the status-bar skin, and its next
  update drew the list over the picker. The area under it is the UI viewport, read before the status bar goes off.
  When the picker closes, the theme comes back with a full redraw.
- **Ladder:** Off, 30s, 1, 2, 3, 4, 5min, every 5 min to 1h, then every 15 min to 12h: 62 steps. It doesn't wrap. It
  opens at the time left, rounded up to the next step (Off if no timer is running).
- **Buttons:** it reads `CONTEXT_SETTINGS`, so Natural scrolling doesn't turn the wheel round: clockwise is always
  longer, like the volume. PREV / NEXT step too, and the volume buttons change the volume. OK sets the time, BACK and
  MENU close, hold MENU goes Home. Hold OK (`ACTION_STD_CONTEXT`) sets Off. On the H2, OK is the Play button.
- **The setting:** `quaver_sleep` is now in seconds, 0–43200, step 30. It was minutes, 0–120 in steps of 15. It
  still resets at boot, so an old value in `config.cfg` never shows. 30s needs seconds: `quaver_set_sleep_timer_seconds()`
  (a `QUAVER` wrapper round stock's static `set_sleep_timer()`), and whole minutes go through
  `set_sleeptimer_duration()`.
- **Quickscreen:** `qs top` is still `quaver_sleep`, but on erosq nothing opens Rockbox's Quickscreen (it's the Now
  Playing menu). On a target that did, the top item would step the setting by 30 s and start the timer.

| | Off | 30s | 45min | 1h 15min | 12h |
|---|---|---|---|---|---|
| Orbit Dark | ![](screenshots/sleep-timer/orbit-dark-off.png) | ![](screenshots/sleep-timer/orbit-dark-30s.png) | ![](screenshots/sleep-timer/orbit-dark-45min.png) | ![](screenshots/sleep-timer/orbit-dark-1h15min.png) | ![](screenshots/sleep-timer/orbit-dark-12h.png) |
| Orbit Light | ![](screenshots/sleep-timer/orbit-light-off.png) | ![](screenshots/sleep-timer/orbit-light-30s.png) | ![](screenshots/sleep-timer/orbit-light-45min.png) | ![](screenshots/sleep-timer/orbit-light-1h15min.png) | ![](screenshots/sleep-timer/orbit-light-12h.png) |
| Line Dark | ![](screenshots/sleep-timer/line-dark-off.png) | ![](screenshots/sleep-timer/line-dark-30s.png) | ![](screenshots/sleep-timer/line-dark-45min.png) | ![](screenshots/sleep-timer/line-dark-1h15min.png) | ![](screenshots/sleep-timer/line-dark-12h.png) |
| Line Light | ![](screenshots/sleep-timer/line-light-off.png) | ![](screenshots/sleep-timer/line-light-30s.png) | ![](screenshots/sleep-timer/line-light-45min.png) | ![](screenshots/sleep-timer/line-light-1h15min.png) | ![](screenshots/sleep-timer/line-light-12h.png) |
| Tiles Dark (B1-T26) | ![](screenshots/sleep-timer/tiles-dark-off.png) | ![](screenshots/sleep-timer/tiles-dark-30s.png) | ![](screenshots/sleep-timer/tiles-dark-45min.png) | ![](screenshots/sleep-timer/tiles-dark-1h15min.png) | ![](screenshots/sleep-timer/tiles-dark-12h.png) |

Line Dark, the buttons: 45min, OK (the row), reopened at 45min, turned to 1h, BACK (still 45min), then hold OK (Off):

![](screenshots/sleep-timer/line-dark-buttons.png)

Tiles at 11h 45min, then the row, then hold OK (Off):

![](screenshots/sleep-timer/tiles-dark-row.png)

## USB screen

While the player is connected over USB (UTL-T13, `apps/quaver_usb.c`) it shows a screen in the theme's style, mode
and accent. The screen shows a USB-C plug, whether a sync is running, its progress, and a check mark when it's done.
The companion reports the sync in a status block on the card, because the firmware can't use the filesystem while
the computer owns the card.

### States

| State (block) | Art | Heading | Under it |
|---|---|---|---|
| none, or no block | plug | Connected | To your computer; *Transferring* and three dots while the computer writes |
| none, or no block, host ejected | plug | Ejected | *Safe to unplug* |
| planning, syncing | plug | Syncing | The song (*Artist – Title*), else the message, else *Getting ready…*; files done of total; the progress |
| paused | pause | Paused | The message (e.g. *Paused for firmware install*); files; the progress, greyed |
| done | check mark | Sync complete | *Eject on your computer, then unplug*; the companion's message (a summary) |
| done, host ejected | check mark | Sync complete | *Safe to unplug*; the companion's message |
| error | ! | Sync stopped | The companion's message (its short cause), up to three lines |

- **Ejected** (UTL-T17). `quaver_usb_msc_ejected()` in `firmware/usbstack/usb_storage.c` (a `QUAVER` block) is true
  once the host has ejected the card (SCSI START STOP UNIT with eject). The companion ejects it after a sync by default
  (*Eject when done*), so *Sync complete* usually ends on *Safe to unplug*. The sim fakes it with
  `/.quaver/usb-sim-ejected`.
- **Stale.** Planning and syncing show as *Connected* again when `seq` hasn't changed for 30 s (the companion
  stopped without saying so). Done and error stay until unplug or a new sync.
- **Transferring.** `firmware/usbstack/usb_storage.c` counts the host's SCSI writes (`quaver_usb_msc_writes`, in a
  `QUAVER` block). *Connected* says *Transferring* for 2 s after the last one. The companion's own block writes count
  too, but they're only seen while a sync shows.

### Looks

Everything is drawn in code as anti-aliased shapes: 4 × 4 samples a pixel, drawn with the font renderer's alpha blit
(`lcd_alpha_bitmap_part()`) in any colour. So every accent is covered with no bitmaps and no skin edits. The colours are
the theme's foreground and background, and the accent and its ink from `apps/bitmaps/quaver_usb_art.h`. That header
is generated by `tools/quaver-usb-art.py` from `tools/quaver-accents.py`; re-run it after a palette change
(`tools/quaver-usb-art.py check` says if it's out of date). The theme comes from the loaded skin's name
(`quaver-<style>-<mode>[-<accent>]`). The screen uses the whole screen under the status bar.

- **Line:** the 92 px accent square of Now Playing with the art in its ink; heading (23 px SemiBold), the line under
  it and the files on the right; at the bottom the 3 px progress bar (accent on the divider colour) and the
  percentage.
- **Orbit:** Now Playing's ring. The track is the divider colour, the progress is an accent arc clockwise from 12 with
  round ends and the white knob at its head. The art sits in a tinted tile inside the ring, and the text is centred
  and fitted to the ring's width at each line. Done: the whole ring in the accent.
- **Tiles:** one tile (the menu's tile colour, radius 18) with the art in an accent tile in its corner, the
  percentage top right (29 px Bold), the heading under the art, and Now Playing's 20-dot segmented bar inside the
  tile.

Fonts: Line and Orbit's heading is `23-Inter-SemiBold`, Tiles' `29-Inter-Bold`, the small text `15-Inter`; the rest is
the UI font. They're loaded before USB and unloaded as soon as it ends, before `gui_usb_screen_run()` restores the
settings and reloads the playlist, so they don't add to that memory peak. The screen's other buffers are static (512
bytes for the sector and 2.5 KB for the shapes), and it allocates nothing during or after USB. While USB runs the font files are closed, so only cached
glyphs draw. Before USB the screen caches printable ASCII, the Latin-1 letters and `– — … ‘ ’ “ ” · •`. A title in
another script can show missing glyphs.

### The status block (contract with the companion, B1-T16)

`/.quaver/usb-status.bin`, exactly 4096 bytes. The first 512 bytes, little-endian, then zeros:

| Offset | Type | Field |
|---|---|---|
| 0 | char[4] | magic `QVUS` |
| 4 | u8 | version, 1 |
| 5 | u8 | state: 0 none, 1 planning, 2 syncing, 3 paused, 4 done, 5 error |
| 6 | u16 | percent × 100 (0..10000; more reads as 10000) |
| 8 | u32 | seq, a new value every write (the companion continues from the block's old seq + 1) |
| 12 | u32 | files done |
| 16 | u32 | files total |
| 20 | u64 | bytes done |
| 28 | u64 | bytes total |
| 36 | char[120] | title, UTF-8, NUL-padded (the companion writes at most 119 bytes, cut on a character) |
| 156 | char[120] | message, UTF-8, NUL-padded |

A block with another magic, another version or a state over 5 counts as no block (*Connected*).
`tools/quaver-usb-test/usb-status-sample.bin` is the sample both sides test against: syncing, 40.00%, seq 7, 48 of
120 files, 1234567890 of 3086419725 bytes, title *Sigur Rós – Hoppípolla*, message *Syncing 48 of 120*.

**The firmware side.**
1. **At boot** (`quaver_init()`) and **after USB** (`quaver_usb_screen_leave()`, right after `SYS_USB_DISCONNECTED`,
   by which time `usb.c` has mounted the card again; not after an early USB), it creates the
   file zero-filled if it's missing or the wrong size, and otherwise zeros its first 512 bytes if they aren't
   already. So an old *done* never shows on the next connect.
2. **Before USB** (`quaver_usb_screen_enter()`, before `usb_acknowledge()`, with the filesystem still the player's), it
   writes the header (magic, version 1, state 0, a new seq) through the filesystem and commits it (`fsync()`, which
   also commits the FAT's cached sectors, then `close()`). It then finds the file's first
   sector by reading the FAT itself, read only: the partition from `disk_partinfo()`, the boot sector, then `/`,
   `.quaver` and `usb-status.bin` by their long names, and the first cluster. It reads that raw sector back and keeps
   it only if it holds the header just written. If anything doesn't check out, the screen shows *Connected* without
   sync status. There's no firmware call that maps a file to its sector, and reading the FAT here keeps
   `firmware/common` unchanged. FAT16 and FAT32, like `fat.c` (FAT32 needs 65525 clusters or more).
3. **While USB runs** it reads that one sector every 500 ms with `storage_read_sectors()`, and never writes. The SD
   driver serialises it with the USB transfers (`sdmmc_host.c` locks around each request).
4. An early USB (the card failed to mount at boot) shows *Connected* only.

**The companion side** (B1-T16) writes in place. It opens the existing file read/write, writes the 512 bytes at
offset 0 and doesn't truncate, rename, replace or recreate it, because the player reads the sector it found before
USB. It flushes after each write (`F_FULLFSYNC` on macOS). If the file is missing or not 4096 bytes it skips the
status. While planning or syncing it writes at least every 10 s, so the block doesn't go stale.

**Tests.** `tools/quaver-usb-test/run.sh` builds part 1 of `apps/quaver_usb.c` (the reader and the FAT walk) on the
host:
- The reader against the sample, field by field.
- Blocks that aren't blocks (magic, version, state, all zeros), a full 120-byte title, and a percent over 100%.
- The FAT walk on FAT32 and FAT16 images made with `mkfs.fat` and `mtools`, with and without a partition offset.
  Both directories span several clusters and there are decoy names (`usb-status.bin.old`, a `usb-status.bin` in `/`,
  a directory `usb-status.bin.d`). The sector found must hold the sample.
- Fragmented cards: the volume is filled except for one-cluster holes, so the block's clusters and `/.quaver`'s are
  spread out. The script checks that with `mshowfat`.
- No usable block: the file missing, the wrong size, or no `/.quaver`. The walk finds nothing, and the screen
  shows *Connected*.

**The sim** reads the file through the filesystem instead of the sector, so a test can write blocks from the host
(`simdisk/.quaver/usb-status.bin`, in place). While `simdisk/.quaver/usb-sim-transfer` exists it counts a host write
every 500 ms (*Transferring*). Press `u` for USB.

### Screenshots

Every state in every theme and mode (sim; the song, message and numbers come from a test block):

| | Line Light | Line Dark | Orbit Light | Orbit Dark | Tiles Light | Tiles Dark |
|---|---|---|---|---|---|---|
| Connected | ![](screenshots/usb-screen/line-light-1-connected.png) | ![](screenshots/usb-screen/line-dark-1-connected.png) | ![](screenshots/usb-screen/orbit-light-1-connected.png) | ![](screenshots/usb-screen/orbit-dark-1-connected.png) | ![](screenshots/usb-screen/tiles-light-1-connected.png) | ![](screenshots/usb-screen/tiles-dark-1-connected.png) |
| Transferring | ![](screenshots/usb-screen/line-light-2-transferring.png) | ![](screenshots/usb-screen/line-dark-2-transferring.png) | ![](screenshots/usb-screen/orbit-light-2-transferring.png) | ![](screenshots/usb-screen/orbit-dark-2-transferring.png) | ![](screenshots/usb-screen/tiles-light-2-transferring.png) | ![](screenshots/usb-screen/tiles-dark-2-transferring.png) |
| Syncing (40%) | ![](screenshots/usb-screen/line-light-3-syncing.png) | ![](screenshots/usb-screen/line-dark-3-syncing.png) | ![](screenshots/usb-screen/orbit-light-3-syncing.png) | ![](screenshots/usb-screen/orbit-dark-3-syncing.png) | ![](screenshots/usb-screen/tiles-light-3-syncing.png) | ![](screenshots/usb-screen/tiles-dark-3-syncing.png) |
| Paused | ![](screenshots/usb-screen/line-light-4-paused.png) | ![](screenshots/usb-screen/line-dark-4-paused.png) | ![](screenshots/usb-screen/orbit-light-4-paused.png) | ![](screenshots/usb-screen/orbit-dark-4-paused.png) | ![](screenshots/usb-screen/tiles-light-4-paused.png) | ![](screenshots/usb-screen/tiles-dark-4-paused.png) |
| Done, not ejected | ![](screenshots/usb-screen/line-light-5-done.png) | ![](screenshots/usb-screen/line-dark-5-done.png) | ![](screenshots/usb-screen/orbit-light-5-done.png) | ![](screenshots/usb-screen/orbit-dark-5-done.png) | ![](screenshots/usb-screen/tiles-light-5-done.png) | ![](screenshots/usb-screen/tiles-dark-5-done.png) |
| Done, ejected | ![](screenshots/usb-screen/line-light-5-done-ejected.png) | ![](screenshots/usb-screen/line-dark-5-done-ejected.png) | ![](screenshots/usb-screen/orbit-light-5-done-ejected.png) | ![](screenshots/usb-screen/orbit-dark-5-done-ejected.png) | ![](screenshots/usb-screen/tiles-light-5-done-ejected.png) | ![](screenshots/usb-screen/tiles-dark-5-done-ejected.png) |
| Ejected | ![](screenshots/usb-screen/line-light-7-ejected.png) | ![](screenshots/usb-screen/line-dark-7-ejected.png) | ![](screenshots/usb-screen/orbit-light-7-ejected.png) | ![](screenshots/usb-screen/orbit-dark-7-ejected.png) | ![](screenshots/usb-screen/tiles-light-7-ejected.png) | ![](screenshots/usb-screen/tiles-dark-7-ejected.png) |
| Error | ![](screenshots/usb-screen/line-light-6-error.png) | ![](screenshots/usb-screen/line-dark-6-error.png) | ![](screenshots/usb-screen/orbit-light-6-error.png) | ![](screenshots/usb-screen/orbit-dark-6-error.png) | ![](screenshots/usb-screen/tiles-light-6-error.png) | ![](screenshots/usb-screen/tiles-dark-6-error.png) |

With other accents:

| | Orbit Dark Red | Line Light Violet | Tiles Dark Green |
|---|---|---|---|
| Connected | ![](screenshots/usb-screen/orbit-dark-red-1-connected.png) | ![](screenshots/usb-screen/line-light-violet-1-connected.png) | ![](screenshots/usb-screen/tiles-dark-green-1-connected.png) |
| Transferring | ![](screenshots/usb-screen/orbit-dark-red-2-transferring.png) | ![](screenshots/usb-screen/line-light-violet-2-transferring.png) | ![](screenshots/usb-screen/tiles-dark-green-2-transferring.png) |
| Syncing (40%) | ![](screenshots/usb-screen/orbit-dark-red-3-syncing.png) | ![](screenshots/usb-screen/line-light-violet-3-syncing.png) | ![](screenshots/usb-screen/tiles-dark-green-3-syncing.png) |
| Paused | ![](screenshots/usb-screen/orbit-dark-red-4-paused.png) | ![](screenshots/usb-screen/line-light-violet-4-paused.png) | ![](screenshots/usb-screen/tiles-dark-green-4-paused.png) |
| Done | ![](screenshots/usb-screen/orbit-dark-red-5-done.png) | ![](screenshots/usb-screen/line-light-violet-5-done.png) | ![](screenshots/usb-screen/tiles-dark-green-5-done.png) |
| Error | ![](screenshots/usb-screen/orbit-dark-red-6-error.png) | ![](screenshots/usb-screen/line-light-violet-6-error.png) | ![](screenshots/usb-screen/tiles-dark-green-6-error.png) |

## Boot screen

B1-T25. While Rockbox starts, the H2 shows the Quaver logo instead of the Rockbox one (`apps/quaver_boot.c`, called
from `show_logo_boot()` in `apps/main.c`):

- **Logo:** the quaver mark in the accent, and *Quaver* in Inter Display SemiBold in the theme's text colour, 204 × 50,
  centred, its top at y 82.
- **Version:** *Quaver 0.2.0-beta.N* in small grey text 16 px under it. It comes from `/.rockbox/quaver.version`
  (without the `+hash`), or reads *Rockbox &lt;build&gt;* when that file is missing.
- **Credit:** *Built with Rockbox* in small grey text, 12 px above the bottom.
- **Small text:** SYSFIXED, because the theme's fonts load later, in `settings_apply()`. The grey is half the text
  colour, half the page.

**Two draws.** The first comes right after the LCD starts, before the settings load. It uses Line Dark, the
compiled-in default look (`QUAVER_DARK_*`), and has no version line, because the disk isn't mounted yet. Right after
`settings_load()`, before the dircache and database start, `quaver_boot_settings_loaded()` redraws it:

- the page and text colours are the user's (`background color`, `foreground color`);
- the accent comes from the theme's name `quaver-<style>-<mode>[-<accent>]`, as the USB screen reads it (the
  `quaver_usb_accent` table);
- the version line is added.

A default or Line Dark user sees no change between the two draws, apart from the version appearing. A light theme
switches from dark to light once, as soon as the settings are read: stock init isn't reordered to read them sooner.

**Later redraws.** Stock also calls `show_logo_boot()` after the boot-time database commit's progress screen. That
redraw is in the user's look too.

**Mask.** The logo is one 16-bit bitmap, `apps/bitmaps/native/quaverlogo.204x50x16.bmp`, made by
`tools/quaver-boot-logo.py`:

- red is the mark's coverage and green is the wordmark's;
- `quaver_boot.c` turns each channel into the 4-bit alpha that `lcd_alpha_bitmap_part()` takes, 8 rows at a time, and
  blends it in its colour;
- one bitmap serves every theme, mode and accent.

**Memory.** The bitmap is drawn only at boot. `bmp2rb` puts it in INITDATA, like `rockboxlogo`, and the code is
INIT_ATTR, so both are freed after boot. Nothing references the stock `rockboxlogo` on erosqnative now, so the linker
drops it (62,744 bytes).

**Bootloader.** It shows nothing before this screen on a normal boot. The x1000 bootloader (`bootloader/x1000/`, not
installed by the companion) only lights the LCD for its recovery menu and for errors (no SD card, Rockbox not found).

| Default (before the settings load) | Line Dark | Line Light, green | Orbit Dark, amber |
|---|---|---|---|
| ![](screenshots/boot/default.png) | ![](screenshots/boot/line-dark.png) | ![](screenshots/boot/line-light-green.png) | ![](screenshots/boot/orbit-dark-amber.png) |

| Orbit Light | Tiles Light, pink | Tiles Dark, violet |
|---|---|---|
| ![](screenshots/boot/orbit-light.png) | ![](screenshots/boot/tiles-light-pink.png) | ![](screenshots/boot/tiles-dark-violet.png) |

## Screenshots

From the simulator (`tools/quaver-screenshots.sh build-sim`), in `screenshots/<style>/<mode>/`.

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

## Settings from the companion: the firmware side

How the player applies `/.quaver/pending-settings.cfg` (USA-T05). The contract itself is under *Settings from the
companion*. The code is `quaver_pending_settings()` in `apps/quaver.c`.

**When.**
- **At boot:** at the end of `init()` in `apps/main.c`, once the settings, the skins and the audio are up.
- **When USB is unplugged:** `gui_usb_screen_run()` only sets a flag. The settings are applied at the next UI
  action (`GUI_EVENT_ACTIONUPDATE`), where the Appearance switcher also reloads themes. The USB screen runs inside
  whatever screen was open, while the system is still being restored. The open screen then gets a `BUTTON_REDRAW`,
  because it was drawn with the old theme.
- An early USB connection (plugged in while booting) is handled by the boot step.

**Steps.**
1. Rename the file to `/.quaver/pending-settings.applying`, so it's never applied twice. If the player stops
   part-way, the next boot finds the `.applying` file, deletes it without applying it, and reports it in `rejected`
   as `(earlier file)`.
2. **First pass:** each line that names a setting with an acceptable value is set with `string_to_cfg()`, the
   `.cfg` loader's own setter, and listed in `applied`.
3. **Second pass:** every other line is listed in `rejected` with a reason. Checking a line depends only on its
   text, so both passes agree, and the result file is written as the passes run, with no list kept in RAM.
4. If `quaver eq preset` was set, set the preset's EQ settings, the same values `quaver_eq_apply_preset()` sets.
   The next step applies them.
5. **Apply once.** If Theme, Light / Dark or a schedule time now calls for another Quaver theme, load its cfg as the
   Appearance menu does. That one call applies the settings, saves them and reloads the skins. Otherwise call
   `settings_apply(true)` and `settings_save()`, and reload the skins if another theme setting changed (a colour,
   a skin file). A theme load resets the theme's own settings, so a colour in the same file as a Theme change is
   overwritten, as it would be in the menu.
6. Delete the `.applying` file.

**Why once.** Each `settings_apply()` posts about five messages (brightness, the timeouts) to the backlight
thread's 16-entry queue. After USB, the USB screen has just called it too. An early version applied the settings and
then loaded the theme, which applied them again. Three calls back to back overflowed the queue (a `queue_post ovf`
panic in the sim). With one call, a USB cycle plus an import with a theme change posts 12 messages, counted in the
sim with a 30-setting file. That fits even if the backlight thread doesn't run in between, so the result doesn't
depend on the player's speed.

**Checks.** They're stricter than the `.cfg` loader, which quietly clamps a number or falls back to the default:

| Line | Rejected as |
|------|-------------|
| No `name: value` | `not "name: value"` (named `line N`) |
| Over 127 characters | `line too long (over 127 characters)` (named `line N`); long comments are skipped |
| A name the firmware doesn't have | `unknown setting` |
| A choice that isn't one of the cfg values | `not one of: <values>` |
| A number outside the range | `out of range (<min> to <max>)` (int settings, sound settings, Volume Limit) |
| A number off the step | `not a step of <n> from <min>` (for example `appearance dark from: 455`) |
| Not a number where one is needed | `not a number` |
| A colour that isn't `RRGGBB` | `not a colour (RRGGBB)` |
| A file name too long for the setting | `too long` |

- Table settings with `F_ALLOW_ARBITRARY_VALS`, such as `backlight timeout`, take any number, as the loader does.
- Custom settings other than Volume Limit (the `eq filter` lines, for example) use their own parser.
- A name that appears twice is applied twice, so the later line wins.

**Result file.** It's written to `settings-applied.json.tmp`, then renamed. `time` is Unix seconds of the player's
clock, which is local time with no zone, as in the play log, so the companion should treat it as local wall-clock
time. Without a clock, `time` is `null`. Names are copied from the file, so a byte that isn't UTF-8 is written as
U+FFFD and the JSON stays valid.

**A broken file never stops the player booting.** Random data gives a long `rejected` list and nothing else.

## Companion: one sync owner (B1-T09, B1-T10)

One process on the computer runs every sync: the **owner**. Everyone else is a client of it.

**Who owns.** The agent (`quaver agent`, run by `brew services`) when it runs. Without an agent, the first quaver
that needs a sync (`quaver sync`, or the terminal UI's Sync screen) becomes the owner in-process and serves the
control socket while it has a sync, so a second terminal UI or an install always finds exactly one owner. An agent
that starts while a terminal UI owns a sync waits for it to finish, then takes over.

**Control socket.** `control.sock` in the config folder (`~/.config/quaver`), mode 0600, guarded by an flock on
`control.sock.lock`. If that path is too long for a unix socket, it's `quaver-<uid>-<hash>.sock` in the temp folder.
Clients refuse a socket owned by another user. The protocol is one JSON request per connection and one JSON reply.
`sync` and `watch` then stream frames, one JSON object per line, until the sync ends:

| Request | What it does |
|---|---|
| `hello` | the owner's version, pid, kind (`agent`, `tui`, `cli`) and instance id |
| `sync {mount, confirm}` | starts a sync on the card, or follows the one in progress (`started` says which), and streams its frames. With `confirm`, a sync it starts waits at its plan; if the client that started it leaves there, it's cancelled. |
| `watch {mount}` | streams the frames of the card's sync |
| `confirm`, `cancel {mount}` | answers a sync waiting at its plan (any client may) |
| `pause`, `resume {mount, why}` | `why` is the holder: `""` for the user, `firmware update` for an install. The reply comes once the sync has paused. |
| `stop {mount}` | ends the sync cleanly (progress saved) |
| `runs` | the cards with a sync in progress |
| `shutdown` | the agent only: stop the syncs cleanly and exit (brew services starts the installed version) |

A frame is `{status, await_confirm, locked, end}`. `status` is the same `sync.Status` the status file carries, so the
terminal UI and `quaver sync` draw an owner's sync exactly as their own. `locked` means a sync the owner doesn't run
holds the card's lock (an older quaver, another computer); clients then watch it through its status file, as before.

**Version.** A client of another version that reaches an agent asks it to `shutdown` and waits up to 20 s for the
one launchd's KeepAlive starts. If none comes, the client owns its sync and says to run `brew services restart`.
Agents from before B1-T10 have no socket: they're found through `agent.pid`/`agent.json` and sent SIGTERM (B1-T09).

**Fallbacks.** The file channels of B1-T08/T09 still work, so older owners are reached too. An install claims
`pause-<device id>.json`, which also guards the end-of-sync eject, and `quaver sync pause|resume|stop` write
`control-<device id>.json`. Every session watches both. `quaver install` and the Updates screen pause through the
socket first, then claim the pause file.

**Pausing and stopping** (B1-T09). Every phase of a sync runs as a cancellable step. A pause or stop cancels its
requests, downloads and transcodes at once and deletes their partial files. The interrupted step is redone after the
resume, skipping finished work. A pause has holders (user, firmware install); the sync carries on when the last one
lets go.

**Card lock and partial files** (B1-T09).
- `.quaver/sync.lock` held by a live process on this computer is never taken over. Its holder refreshes it every
  5 minutes; another computer's lock is stale only after an hour without a refresh.
- Each sync downloads into `.quaver/tmp/<host>-<pid>-<start>/` and removes only its own folder, plus folders of
  dead processes on this computer.
- Downloads have no total time limit: they fail after 2 minutes with no data.

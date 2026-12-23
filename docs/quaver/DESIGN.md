# Quaver design

Quaver's look on the 320×240 screen of the HiFi Walker H2 (Rockbox target `erosqnative`): a calm, list-first UI with
one accent colour, the Inter typeface and monochrome line icons. There are two theme **styles**, **Line** and
**Orbit** (design references in [design-concepts/](design-concepts/)), each in a **light** and a **dark** mode: four
Rockbox themes in all. *Settings → Appearance* chooses the style (*Theme*) and the mode (*Mode*). A new card starts in
**Line Dark** (B1-T32; Orbit Dark from B1-T30, when a third style, Tiles, was removed).

Status: Line and Orbit each have their own theme, described below (Orbit: see [Orbit](#orbit)).

## Palette (Line)

From the Line design ([design-concepts/Main.dc.html](design-concepts/Main.dc.html), `renderVals()`): pure
typography, one list, one highlight, nothing else on screen.

| Role                                   | Light     | Dark      |
|----------------------------------------|-----------|-----------|
| Background                             | `#F4F4F1` | `#0F0F10` |
| Text: titles, list rows                | `#121212` | `#F2F2EE` |
| Secondary: header, artist, times, icons off | `#66665F` | `#9A9A94` |
| Divider: empty progress segments, art card | `#DADAD4` | `#2C2C2F` |
| Accent: the selected list item, fallback art, filled segments, icons on | `#FF6A2B` | `#FF6A2B` |
| Text on the accent (the fallback art's disc) | `#111111` | `#111111` |

A card without `config.cfg` boots into Line Dark, whose colours are the compiled defaults (see
[Naming contract](#naming-contract)).

## Type

Inter (SIL OFL 1.1, `fonts/Inter-OFL.txt`) converted with `tools/convttf.c` by `tools/quaver-fonts.sh`. The design's
sizes are for a 260 px screen; Line scales them by 320/260 ≈ 1.23. Inter stands in for the design's Space Grotesk
(titles) and JetBrains Mono (header, times).

| Font                        | Used for                                                    |
|-----------------------------|-------------------------------------------------------------|
| `19-Inter.fnt`              | UI font: screens Rockbox draws itself (value lists, plugins); the skinned lists use the fonts below |
| `13-Inter-MediumCaps.fnt`   | Header: section title and clock (design: mono 10 px, capitals, tracked) |
| `23-Inter-SemiBold.fnt`     | Now Playing title (design: Space Grotesk 600, 18 px), the selected list item |
| `29-Inter-Bold.fnt`         | Line: the list title above the first item                    |
| `17-Inter.fnt`              | Now Playing artist (13 px), list items next to the selected one, the selected item's track number |
| `15-Inter.fnt`              | Now Playing album, the next song, the sleep timer's time left (11–12 px), track numbers in lists |
| `25-Inter-SemiBold.fnt`     | Line: the track length after the big time ("/ 4:19"), "dB" after the volume |
| `64-Inter-SemiBold-Digits.fnt` | Line: the big elapsed time (design: 600, 56 px), and Line's volume. Only space to colon, tabular digits |

`13-Inter-MediumCaps` is Inter Medium with every lowercase letter mapped to its capital and 1 px of tracking. The
skin language can't change case, so this is how list titles from the firmware ("Music") show as "MUSIC".
`64-Inter-SemiBold-Digits` maps the digits to Inter's tabular forms so the length after it doesn't shift as the
seconds tick.

## Layout (Line)

- **Header** (`.sbs`, top 30 px), as on Now Playing: the list title (`%Lt`) on the left once the large title has
  scrolled away, the clock, and the battery at x 278, in the secondary colour.
  - **One centre line** (B1-T89): the title, the Pomodoro time and the clock are `13-Inter-MediumCaps` in viewports at
    y 8, so their capitals and digits ink y 10–17 (centre 13.5). The battery (`battery.bmp`, 26×13) is at y 8, so it
    spans 8–20 (centre 14), with its level bar at (281, 11). It was at y 10 (centre 16, 2.5 px low). An exact match
    isn't possible: 8 px of digits have a half-pixel centre, 13 px of battery a whole one. The same numbers are in
    Now Playing's header (`.wps`), the USB screen and every accent variant: the `.sbs` from
    `tools/quaver-line-lists.py`, the `.wps` from the light one by `tools/quaver-skins.sh` and
    `tools/quaver-accents.py`. Before and after, zoomed: `screenshots/header-align/` (Home, the Pomodoro, Now
    Playing, a list and USB, each with the Pomodoro time in the middle where it runs).

    | | Line Dark | Line Light |
    |---|---|---|
    | Before / after | ![](screenshots/header-align/line-dark-zoom.png) | ![](screenshots/header-align/line-light-zoom.png) |
  - **Bluetooth** (B1-T91, only built with `QUAVER_BLUETOOTH`): the Bluetooth rune (`bluetooth.bmp`, 10×13, two
    frames) at (263, 8), 5 px left of the battery and on its centre line. Off, nothing (and the clock where it was);
    on, including turning on, searching and connecting, the rune in the secondary colour; a device connected, in the
    accent. While it shows, the status bar's clock moves into a viewport from x 216, 41 px wide (the widest time,
    *00:00*, is 34 px), so the clock ends 6 px short of the rune and never reaches the title, which ends at 216.
    Now Playing's header text ends at 256, so only the rune is added there. The skins read `%QW` (1 on,
    2 connected, empty off or in builds without Bluetooth, from `quaver_bt_status()` in `apps/quaver_bt_ui.c`), and a
    1×1 viewport picks the clock and rune viewports before they draw, as for the title (the one hidden is cleared
    then, not over the one shown). Every Bluetooth event except a numeric comparison asks the status bar for a full
    update and wakes the screen's loop (`do_sbs_update_callback()`), so the rune changes in the next frame, on any
    screen with the status bar (Home, the lists, Kids Mode, the Sounds player) and on Now Playing; in the sim it
    followed power changes within one screenshot (0.07–0.3 s). Screenshots: `screenshots/bt-statusicon/`.

    | | Line Dark | Line Light |
    |---|---|---|
    | Off / on / connected | ![](screenshots/bt-statusicon/line-dark-zoom.png) | ![](screenshots/bt-statusicon/line-light-zoom.png) |
- **Lists** (B1-T34): the selection stays in the middle of the screen and the list moves past it, with the list's
  title large above the first item and jump buttons at the ends. See [Line lists](#line-lists).
- **Now Playing** (`.wps`, its own header instead of the status bar): the big-time player (B1-T28), see
  [Line Now Playing](#line-now-playing).
- **USB**: the themed USB screen, see [USB screen](#usb-screen) (UTL-T13).
- **Home** (the root menu): a now-playing card for *Player*, and rows for *Music* and *Podcasts*, with *Settings*
  uncovered by scrolling past the end, see [Line Home](#line-home) (B1-T35, B1-T51).
- **Settings and every other list** use the list style, see [Line lists](#line-lists).

### Line lists

The `.sbs` is written by `tools/quaver-line-lists.py`, light and dark. Its comments and this section say why it's
built the way it is.

**One item, neighbours by offset.** As in Orbit, the list area (`%Vi(-,0,30,320,210,1)`) holds one item
(`%Lb(i,320,210)`), so the selected item never moves. `%LT(offset,nowrap)` draws the items around it. `nowrap`
leaves a row empty past either end of the list.

| Row | y (top) | Font | Colour |
|---|---|---|---|
| two above | 42 | `17-Inter` | secondary |
| one above | 76 | `17-Inter` | text |
| **selected** | 108 (centred on 120, the middle of the screen) | `23-Inter-SemiBold` | **accent**, no bar or background; scrolls when long |
| one below | 148 | `17-Inter` | text |
| two and three below | 182, 216 | `17-Inter` | secondary |

Text starts at x 48 in every list. To its left is a 26 px column (x 16 to 42, right-aligned) for **track numbers**:
`%Qn(offset)` is a track's number and `%Qm(offset)` the rest of its name (B1-T33). The number is in the secondary
colour: `15-Inter` beside a neighbour, `17-Inter` beside the selected item, on the same baseline as the title. Where
there's no number (`%Qn` empty), the row shows `%LT` and the column stays empty. The title's icon sits in the same
column, so the list's text and the title line up.

**Title.** With the first item selected, the list title (`%Lt`, `29-Inter-Bold`, text colour) is above it, at
y 50, with its icon on the left: `%Li` as a frame of `titles.bmp` (24 px, below). One item down, it moves up into the
row two above (y 34). One more, it's gone, and the header shows the title in small capitals instead. The title doesn't
scroll; a long one is cut at the right margin (see *Scrolling* below).

**Jump buttons** (firmware B1-T33, `%Qj`: 0 an item is selected, 1 *Jump to top*, 2 *Jump to bottom*). Each has a 16 px
arrow (`jump.bmp`, Line's 24-unit stroke icons as on Now Playing) left of its label, centred on the screen.

- **Jump to top**, with the last item selected: under it, in the secondary colour, centred between the middle of
  the screen and the bottom (label at y 177). With the last item one row up, it's one row further down (y 213).
  Only where the firmware has the button: 3 items or more (`%LT(-2,nowrap)` set at the last item) and list
  wraparound off (`%LT(1)` without `nowrap` wraps as the list does, so it's empty past the end).
- **Jump to top** selected (`%Qj` = 1): in the middle, like a selected item (`23-Inter-SemiBold`, accent, accent
  arrow). The selection stays on the last item, so `%LT` is the last item, drawn one row up, and the row above it is
  `%LT(-1)`.
- **Jump to bottom** selected (`%Qj` = 2): in the middle, the same way, with the list title above it and the first
  items below it (`%LT`, `%LT(1)`, `%LT(2)`). It isn't drawn at any other time.

**Why every viewport is a one-branch `%?and(...)<…>`.** The list draws all its viewports in turn, and they overlap:
each row exists once per `%Qj` state, and the title and the buttons share rows with items. A viewport whose text is
drawn clears its line first, and so does one whose two-branch conditional (`%?x<a|>`) changes value and lands on the
empty branch, wiping whatever was drawn there before it. A false one-branch conditional draws nothing and clears
nothing. The conditions are built from `%and`, `%or` and `%if`. An empty tag is tested as `%if(tag,<,1)`, which is true
for an empty value: a non-number is 1 when set, and a track number is at least 1. `%Qj` is compared as a number,
counting from 1 like every numeric tag (`%if(%Qj,=,1)` is an item, 2 *Jump to top*, 3 *Jump to bottom*). Images are
drawn before the text, because hiding an image clears its rectangle.

**Scrolling.** Only the selected item scrolls, and its viewport is the last one in the file. The list draws every
viewport of the selected item through one copy (`selected_item_vp` in `apps/gui/bitmap/list-skinned.c`). A
scrolling line keeps a pointer to that copy, so it is drawn with the last viewport's position. With the title
scrolling too, both lines were drawn in the same place. A per-viewport copy in the firmware would let the title
scroll.

**Accent.** The selected text is `%Vf(<accent>)`. `tools/quaver-accents.py` swaps it for each variant. With the
original orange in Light the selected text has 2.59:1 against the page (WCAG asks 3:1 for large text). It is bold and
larger than its neighbours, and the other swatches all have at least 4.5:1.

**Memory** (Line Dark, simulator, both skins loaded, measured with a temporary print in `skin_load`):

| | before (bar list) | after |
|---|---:|---:|
| core buflib handles | 31 | 34 |
| `.sbs` skin handles | 2 | 4 |
| `.sbs` parse tree | 5,424 B | 59,648 B |
| `.sbs` images | 25,160 B | 48,845 B |

The three new handles are `jump.bmp`, `titles.bmp` and the `29-Inter-Bold` font. `select.bmp` is gone. The other
fonts are shared with Now Playing. The tree is larger because the skin has 45 small viewports (six rows times
three `%Qj` states, plus the numbers, the title and the buttons). It's buflib memory, not a fixed buffer.

**Screens** (simulator with B1-T33's buttons, list wraparound off; the wheel turned three steps past an end to reach a button):

| | Top of a list | Middle | Last item | Jump to top | Jump to bottom | An album | Settings |
|---|---|---|---|---|---|---|---|
| Dark | ![](screenshots/line/lists/dark-top.png) | ![](screenshots/line/lists/dark-middle.png) | ![](screenshots/line/lists/dark-last.png) | ![](screenshots/line/lists/dark-jumptop.png) | ![](screenshots/line/lists/dark-jumpbottom.png) | ![](screenshots/line/lists/dark-tracks.png) | ![](screenshots/line/lists/dark-settings.png) |
| Light | ![](screenshots/line/lists/light-top.png) | ![](screenshots/line/lists/light-middle.png) | ![](screenshots/line/lists/light-last.png) | ![](screenshots/line/lists/light-jumptop.png) | ![](screenshots/line/lists/light-jumpbottom.png) | ![](screenshots/line/lists/light-tracks.png) | ![](screenshots/line/lists/light-settings.png) |
| Dark, green | ![](screenshots/line/lists/dark-green-top.png) | ![](screenshots/line/lists/dark-green-middle.png) | ![](screenshots/line/lists/dark-green-last.png) | ![](screenshots/line/lists/dark-green-jumptop.png) | ![](screenshots/line/lists/dark-green-jumpbottom.png) | ![](screenshots/line/lists/dark-green-tracks.png) | ![](screenshots/line/lists/dark-green-settings.png) |
| Light, pink | ![](screenshots/line/lists/light-pink-top.png) | ![](screenshots/line/lists/light-pink-middle.png) | ![](screenshots/line/lists/light-pink-last.png) | ![](screenshots/line/lists/light-pink-jumptop.png) | ![](screenshots/line/lists/light-pink-jumpbottom.png) | ![](screenshots/line/lists/light-pink-tracks.png) | ![](screenshots/line/lists/light-pink-settings.png) |

### Line Home

*Since KM-T07 the firmware draws Home's card and rows, and the card shrinks while the hidden part is shown: see
[Line's Home: the small card](#lines-home-the-small-card-km-t07). The layout at rest below is unchanged.*

*Home's order now (PT-T02): `QUAVER_ROOT_MENU` is `wps, database, podcasts, briefing, pomodoro, sounds, kids,
settings`. The page shows *Player*, *Music* and *Podcasts*; the hidden part is *Daily Briefing* (with a briefing on the
card), *Pomodoro*, *Sounds* (with sounds), *Kids Mode* and *Settings*. See
[Pomodoro on Home, and back to it](#player-pomodoro-on-home-and-back-to-it-pt-t02).*

Home is the root menu: four items, *Player*, *Music*, *Podcasts* and *Settings* (`QUAVER_ROOT_MENU`; *Library*
became *Music* and *Podcasts* moved out of it to Home in B1-T51), in a list titled "Quaver". Line draws it in the `.sbs`, from the same generator as the lists (`tools/quaver-line-lists.py`,
`home_list()` and `home()`), when the list title is "Quaver" (`QUAVER_NAME`). Every other list viewport has
`%if(%Lt,!=,Quaver)` in its condition, so it draws nothing on Home.

| Part | Where (x, y, w × h) | What |
|---|---|---|
| Header | as on the lists | "QUAVER" in small capitals, the clock, the battery |
| **Card** (*Player*) | 16, 30, 288 × 112: the top 3/5 under the header | the art (78 px at 29, 38), and to its right the title (`23-Inter-SemiBold`), artist (`17-Inter`) and album (`15-Inter`), each scrolling when long. Under them, 19 of Now Playing's segments (262 px at 29, 124), filled in the accent as the song plays |
| **Music** row | 16, 148, 288 × 42 | the note icon (`Icon_Audio`) and "Music" (`23-Inter-SemiBold`) |
| **Podcasts** row | 16, 196, 288 × 42 | the broadcast mast (`Icon_Radio_screen`) and "Podcasts" |
| **Settings** (slid up) | 16, 196, 288 × 42, no border | the gear icon (`Icon_System_menu`) and "Settings" in the accent; *Podcasts* is then at 148 and *Music* under the card |

- **Selection:** the selected one of the card, *Music* and *Podcasts* has a 3 px border in the accent. The others have a 1.5 px border
  in the divider colour, and nothing else changes. Both are 9-segment images (`%x9`, 36 × 36, radius 12,
  `framesel.bmp` and `frame.bmp`), stretched to the card's or row's viewport.
- **Icons:** frames of `titles.bmp`, the list titles' 24 px strip (Line's icons in the text colour).
- **Art:** the cover with its corners rounded by `%Cd%Qu(7)` (B1-T66; it was `artmask.bmp`, see
  [Rounded album art](#rounded-album-art)). Without art, Now Playing's tile (`noart.bmp`).
- **Stopped, with something to resume** (B1-T74: after a restart, a stop, a sleep timer): what *Player*
  resumes, with its cover, title, artist, album and the segments at its saved position. See
  [Home's card while nothing plays](#homes-card-while-nothing-plays-b1-t74).
- **Nothing playing** (nothing to resume: a new card, a cleared or finished playlist, the file gone): the tile,
  "Nothing playing", "Pick something in / Music or Podcasts", and the segments empty. *Player* opens Music
  (`root_menu.c`).
- **Paused:** the song, as when playing.
- **OK** is unchanged: *Player* opens Now Playing (or resumes, or opens Music), *Music*, *Podcasts* and
  *Settings* open them. *Podcasts* is `GO_TO_QUAVER_PODCASTS`, a root screen of its own (`root_menu.c`, appended
  to the `GO_TO_*` list so the stock numbers don't move): BACK there, or no shows, goes Home on *Podcasts*, and
  BACK on Now Playing after an episode returns to it (`wps_from`), on the show last opened.

**The slide to Settings (B1-T51, the user's design).** The page doesn't scroll at first: the selection moves over
the card, *Music* and *Podcasts*. At *Podcasts* it stops, with the extra wheel travel of the lists' *Jump to top*
(B1-T33: a fast spin stops there; after a pause, `QUAVER_JUMP_DETENTS` slow steps). Then *Music* and *Podcasts*
slide up one row (48 px) under the card, which stays, uncovering *Settings*, which the firmware then selects;
one step back slides them down and selects *Podcasts*. `apps/quaver_list.c` (`home_wheel()`) does it for Line's
Home only (`line_home()`: Line, Home's own list, four items): one item per step whatever the acceleration, no
wrapping, and the slide as three frames of 12 px, each a list draw plus the status bar's update that pushes it
(`send_event(GUI_EVENT_ACTIONUPDATE)`, as a wheel step), `QUAVER_HOME_FRAME_TICKS` (HZ / 30) apart: about 0.1 s.
The skin draws every layout and frame from `%Qh` (`quaver_home_layout()`, set as the list draws): 1-3 the card,
*Music* or *Podcasts* selected, 4-6 the frames, 7 slid up. Nothing is allocated and no pixel is computed while it
moves; the frames are viewports of the `.sbs` that exist all the time:

- **The rows** are the list's own viewports now, not the status bar's (B1-T35 had their icons and names in the
  status bar): in a frame they must be drawn over and under each other in one list draw. Drawn in order:
  *Settings* (its gear and accent name), then *Podcasts* over it, then *Music*, then the fade.
- **Cut off at the card's lower edge (y 142):** *Music* in a frame is `row.bmp` (a row's border at full size,
  filled with the page colour so it hides *Settings* behind it) in a viewport that starts at y 142, drawn at a
  negative y (`%xl(row1,row.bmp,0,-6)`): the viewport clips it. Its icon the same, from `titles.bmp`. A name
  can't be drawn partly, so *Music*'s shows only while it is whole (the first frame). The skin engine loads a
  file once however many `%xl` labels use it (`load_skin_bitmaps()`), so the eight labels cost one copy each of
  `row.bmp` and `titles.bmp`. Labels of one or two letters would be read as `%xd(Aa)`, image A's subimage a.
- **The fade:** `fade.bmp` (288 × 18), the page colour from opaque to clear, drawn over the rows just under the
  card's edge: they thin out as they pass under it instead of being cut in a hard line through their borders. A
  32-bit BMP with alpha, which the skin engine blends (`lcd_alpha_bitmap_part_mix()`). Pre-rendered per mode
  (`tools/quaver-theme-bitmaps.sh`); the accent doesn't change it, so the variants load the base's.
- **The page colour in bitmaps:** `row.bmp` and `fade.bmp` use the page colour as the screen shows it (080C10,
  F7F7F7), not the theme's (0F0F10, F4F4F1): `%Vb()` colours are truncated to RGB565 and bitmaps rounded, so
  0F0F10 in a bitmap is a step lighter than the page, and the row's inside showed as a grey box behind the
  name.
- **Settings** has no border: its name is in the accent (a `%Vf(FF6A2B)` that `tools/quaver-accents.py` swaps
  per variant); its gear stays in the text colour.
- **Scrolling:** the B1-T38 rule is unchanged: clockwise moves the selection down on Line's Home, with either
  setting. Orbit's Home is its ring list, now with four items, and no slide.

**How it's drawn.** Home's parts come from three places, because of when each is redrawn:

- **The list redraws only on a button** (and after a full status bar update), and clears the list area first.
  The borders and the art are images that change only then (the selection, a new song), and the rows' icons
  and names (B1-T51) never change by themselves. So they are list viewports, first in the list (`home_list()`). `%Cd` draws only on a full refresh, which a list draw is. A new
  song brings a full status bar update, and the list draws again after it.
- **The card's text and progress** follow playback, so they are status bar viewports (group
  `h`, shown by a 1 × 1 control viewport when the title is "Quaver"). After a list redraw has cleared them, the
  status bar's next update is a partial one, which repaints images and dynamic tags but not text. So each of
  Home's text lines ends in `%ss(0,0,%Lt)`, an empty dynamic tag that makes the update redraw the line. A
  scrolling title carries on.
- **A full status bar refresh** (a new song, a screen closing over Home) ends with `GUI_EVENT_NEED_UI_UPDATE`,
  and the list draws again, clearing the status bar's text and progress with its area. The status bar
  then draws its dynamic parts again at once (`skin_render()`, B1-T37), before the screen is pushed. Without
  that they waited for the status bar's next update, at the next tick of the button loop, and Home's loop waits a
  second for a button.
- **Hidden images aren't cleared in a list draw** (B1-T37). Hiding an image clears its rectangle, as the skin
  engine does for any skin. In a list draw that can only cut into what an earlier viewport of the same draw put
  there, because `skinlist_draw()` has just cleared the whole list area. The first draw of Home after another
  list hid that list's title icon, which cut a 24 px corner out of the art; leaving Home, Home's hidden images
  clipped the next list's icon.

**Opening Home draws it once** (B1-T37), at boot and from *Music*, *Podcasts*, *Settings* or Now Playing: one list draw,
and the status bar's parts in the same screen update. B1-T35 had fixed the art's corner with a second draw
instead. `root_menu.c` asked for a full status bar refresh on the button loop's first tick, and the list drew
again after it, clearing the text. The status bar drew it back only on the next tick, a second later. On the
device: Home shown, then blank for a second, then shown again. A temporary log of the simulator's screen updates
(how much of the art, text and rows each one shows) had, for returning from *Library*:

| tick | before | after |
|---|---|---|
| +0 | list draw; pushed: art with a corner cut, text, rows | list draw; pushed: art, text, rows |
| +21 | the hook's full refresh, list draw; pushed: art, **no text, no row icons or labels** | |
| +121 | next button-loop tick: text and rows back | |

The same at boot, from *Settings* and from Now Playing (Dark and Light), and for 150 ms when a new song started
at Home. After: one push each time, with everything drawn, and a new song at Home redraws in one push too.
- **No jump buttons** on Home: see [Line lists: jump buttons](#line-lists-jump-buttons-and-track-numbers-b1-t33).

**Memory** (Line Dark, simulator, both skins loaded, temporary print in `skin_load`):

| | before (Home as a list) | after |
|---|---:|---:|
| core buflib handles | 34 | 40 |
| `.sbs` skin handles | 4 | 10 |
| `.sbs` parse tree | 59,648 B | 88,272 B |
| `.sbs` images | 48,845 B | 96,503 B |

The six new handles are `frame.bmp`, `framesel.bmp`, `artmask.bmp` (gone since B1-T66: `%Qu` rounds the art), `noart.bmp`, `segon.bmp` and `segoff.bmp`. The
status bar loads its own copies; the `.wps` has the same files. The album art buffer is the status bar's own
slot (`%Cl`). The first try, with whole-size border bitmaps and the four corner images, cost 43 handles and
300 KB of images.

**Screens** (simulator):

| | Nothing playing | A song: the card | *Music* | *Podcasts* | *Settings* (slid up) |
|---|---|---|---|---|---|
| Dark | ![](screenshots/line/home/dark-empty-card.png) | ![](screenshots/line/home/dark-art-card.png) | ![](screenshots/line/home/dark-art-music.png) | ![](screenshots/line/home/dark-art-podcasts.png) | ![](screenshots/line/home/dark-art-settings.png) |
| Light | ![](screenshots/line/home/light-empty-card.png) | ![](screenshots/line/home/light-art-card.png) | ![](screenshots/line/home/light-art-music.png) | ![](screenshots/line/home/light-art-podcasts.png) | ![](screenshots/line/home/light-art-settings.png) |
| Dark, green | ![](screenshots/line/home/dark-green-empty-card.png) | ![](screenshots/line/home/dark-green-art-card.png) | ![](screenshots/line/home/dark-green-art-music.png) | ![](screenshots/line/home/dark-green-art-podcasts.png) | ![](screenshots/line/home/dark-green-art-settings.png) |
| Light, pink | ![](screenshots/line/home/light-pink-empty-card.png) | ![](screenshots/line/home/light-pink-art-card.png) | ![](screenshots/line/home/light-pink-art-music.png) | ![](screenshots/line/home/light-pink-art-podcasts.png) | ![](screenshots/line/home/light-pink-art-settings.png) |

The slide's three frames (the simulator with `QUAVER_HOME_FRAME_TICKS` at 2 s, to catch them):

| | 12 px | 24 px | 36 px |
|---|---|---|---|
| Dark | ![](screenshots/line/home/dark-slide-1.png) | ![](screenshots/line/home/dark-slide-2.png) | ![](screenshots/line/home/dark-slide-3.png) |
| Light | ![](screenshots/line/home/light-slide-1.png) | ![](screenshots/line/home/light-slide-2.png) | ![](screenshots/line/home/light-slide-3.png) |

### Line Now Playing

B1-T28, a user decision: the player of the former Tiles theme (its big time and segmented progress bar), in Line's
colours, fonts and margins, with Orbit's indicators. It replaced Line's own player (116 px art, a 4 px bar, the times under it). The
light skin `wps/quaver-line-light.320x240x16.wps` is written by hand; the dark one and the accent variants are
generated (see [Files](#files)).

| y | Left (x 16) | Right (to x 304) |
|---|---|---|
| 8 | "NOW PLAYING · 3/12" (`13-Inter-MediumCaps`, secondary) | battery |
| 34 | 78 px art, radius 7, or the accent tile `noart.bmp` | title (`23-Inter-SemiBold`, text), artist (`17-Inter`), album (`15-Inter`) at x 106, each scrolling |
| 116 | elapsed time, `64-Inter-SemiBold-Digits` (text) | "/ length", `25-Inter-SemiBold` (secondary), after M:SS, MM:SS or H:MM:SS (three layouts) |
| 192 | 20 progress segments, x 22 to 298 | |
| 216 | heart, then the sleep timer's time left (`%Qs`, `15-Inter`, secondary) | "Next · <title>" centred (x 98 to 254, or 98 to 214 when the speed shows), the speed (`%Qx`, right-aligned to x 260, accent), shuffle (266), repeat (288) |

- **Segments** (`segon.bmp`, `segoff.bmp`, 276 × 10, `tools/quaver-theme-bitmaps.sh`): 20 segments, each 10 × 10 px
  with radius 2.5 and a 4 px gap (14 px pitch), centred at x 22. Filled ones are the accent, empty ones the divider
  colour (`#DADAD4` light, `#2C2C2F` dark). `%pb(…,image,S,backdrop,O)` draws the part played, so the segment the
  song is in fills partly. The Line sleep timer picker and the Line USB screen draw the same segments in code (`QUAVER_LINE_*` in `apps/quaver.h`).
- **Volume**: while it changes (`%mv(2)`), the time and the progress give way to the volume: the value in dB in the
  big digits, right-aligned to x 196, "dB" after it, and the same 20 segments filled up to the volume
  (`%pv(…,image,S,backdrop,O)`, the volume's range). Line's equivalent of Orbit's volume ticks. An empty viewport
  first clears the band each way, so nothing of the other is left behind.
- **Indicators**, one strip each, 16 px icons in Line's stroke style: `like.bmp` (`%Qf`: liked, filled in the accent;
  not, an outline in the secondary colour), `shuffle.bmp` (`%ps`: on in the accent, off in the secondary colour),
  `repeat.bmp` (`%mm`: off, then All, One (a 1 in the loop), Repeat Shuffle (the shuffle arrows) and A-B (two bars
  and an arrow) in the accent). They always show, as in Orbit (the old player showed shuffle and repeat only when on).
  The sleep timer's time left (`%Qs`, see Orbit) is text, empty when the timer is off.
- **Speed** (`%Qx`, B1-T50) is text in the accent, `15-Inter`, right-aligned in a 44 px box ending at x 260, just
  left of shuffle; nothing at 1x. "Next · <title>" narrows to x 98–214 to make room. Which of the two layouts shows
  is chosen in its own 1×1 viewport (`%?Qx<%Vd(x)|%Vd(m)>` at 318, 239), as the time's layouts are, so the choice
  never repaints a line with text in it.
- **Memory** (Line Dark, simulator): buflib handles 25 → 31. The WPS's own go 8 → 12 (the two segment bitmaps and
  the three strips, instead of `modes.bmp`), and its two extra fonts (the big digits and the length) are the other
  two. Parse tree 16,968 → 28,592 bytes.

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
| Item count in the list header ("ARTISTS 132") | No skin tag for a list's length | the clock, as on the main menu |
| "Settings" in the secondary colour on the main menu | Skins can't style one particular item | rows by distance from the selection |
| A long list title that scrolls | Only one viewport of the selected list item can scroll ([Line lists](#line-lists)) | the selected item scrolls; the title is cut |
| Space Grotesk and JetBrains Mono | Quaver ships only Inter | Inter at matching sizes |

### Line next to the design

The design (left, 260 px) and the simulator (right, 320×240):

| | Light | Dark |
|---|---|---|
| Main menu | ![](screenshots/line/compare/main-menu-light.png) | ![](screenshots/line/compare/main-menu-dark.png) |
| A list (Line's earlier lists, before B1-T34) | ![](screenshots/line/compare/list-light.png) | ![](screenshots/line/compare/list-dark.png) |
| Now Playing (Line's earlier player, before B1-T28) | ![](screenshots/line/compare/now-playing-light.png) | ![](screenshots/line/compare/now-playing-dark.png) |

## Rounded album art

Line and Orbit round their album art, and every other rounded image uses the same anti-aliased corner fill
(B1-T66): Now Playing's art (`%Cd%Qu(r)`), Line's Home card art (`%Cd%Qu(r)`), a podcast show's cover (`%Qv(r)`,
B1-T65) and the resume cards' covers (`%Qw`, B1-T58).

**How.** Rockbox draws album art (`%Cd`) as a plain rectangle and has no clip or mask, and a skin image with an
alpha channel blends with the viewport's background colour, not with the art already on screen. So the firmware
rounds the art itself, after drawing it: `quaver_round_corners()` (`apps/quaver_card.c`, the resume card's
`fill_corners()`) fills the part of the box outside a rounded rectangle with the page colour, with 4 × 4 supersampled
alpha (`lcd_alpha_bitmap_part`), so each edge pixel is the page colour blended over the art pixel that's really there.

- `%Cd%Qu(radius)` in the art viewport: `%Qu` marks the viewport, and `wps_display_images()` rounds right after
  `draw_album_art()` draws the art, each time it does (so a partial redraw that doesn't redraw the art doesn't
  touch the corners either; nothing extra is redrawn). The page colour is the viewport's `%Vf` (an art viewport has
  no text).
- if the viewport's `%Vb` is another colour (Now Playing's surface: Line's divider `#DADAD4`/`#2C2C2F`, Orbit's
  `surf`), non-square art (centred, `%Cl(…,c,c)`) sits on that surface and the whole box is rounded: a neutral
  rounded card. If `%Vb` is the page colour (Line's Home card), the art itself is rounded, wherever it was drawn.
- radii: Line 7 px (78 px art, Now Playing and Home), Orbit 12 px (64 px); show covers Line 8, Orbit 12 (64 px);
  resume cards 5 (44 px). 0–15 px, at most half the art's short side.
- no art: `%?C<%Vd(a)|%Vd(n)>` shows a second viewport with a rounded placeholder image instead (Line's `noart.bmp`,
  Orbit's `artnone.bmp` from `tools/quaver-art-corners.py`, anti-aliased against the page colour it's made for).
- nothing is allocated (one 128-byte static alpha buffer).

**Before B1-T66** the corners were 24-bit corner images (`artc-*.bmp`, Line's Home `artmask.bmp`): page colour outside
the curve, magenta (skipped, so the art shows) inside. They couldn't blend with art they didn't know, so a pixel was
either the art or the page (mixed towards the surface): a hard 4-2-1-1 px step at a 7 px radius, which looked cut off
rather than round (B1-T65). Removing them also saves 5 image handles on Line's Now Playing and Home and 4 on Orbit's.

**Limits.** The page colour is one flat colour (`%Vf`), so the art viewport must sit on a plain background of that
colour. Viewports that refresh (a clock, the time) must not overlap the art viewport, or their clear wipes the art
until the next full redraw: Line's art ends at y 112, above the time.

| | Square, long tags | Non-square | No art | An hour in |
|---|---|---|---|---|
| Line Light | ![](screenshots/art/line-light-long.png) | ![](screenshots/art/line-light-wide.png) | ![](screenshots/art/line-light-none.png) | ![](screenshots/art/line-light-hour.png) |
| Line Dark | ![](screenshots/art/line-dark-long.png) | ![](screenshots/art/line-dark-wide.png) | ![](screenshots/art/line-dark-none.png) | ![](screenshots/art/line-dark-hour.png) |
| Orbit Light | ![](screenshots/art/orbit-light-long.png) | ![](screenshots/art/orbit-light-wide.png) ![](screenshots/art/orbit-light-tall.png) | ![](screenshots/art/orbit-light-none.png) | ![](screenshots/art/orbit-light-progress-mid.png) |
| Orbit Dark | ![](screenshots/art/orbit-dark-long.png) | ![](screenshots/art/orbit-dark-wide.png) ![](screenshots/art/orbit-dark-tall.png) | ![](screenshots/art/orbit-dark-none.png) | ![](screenshots/art/orbit-dark-progress-mid.png) |

For Orbit, the last column is halfway through a 33-minute track (the ring is the point there); `orbit-<mode>-square.png`,
`-progress-late.png` are 1 % and 99 % in, `-long-playing.png` is the long tags scrolling.
`screenshots/art/<style>-<mode>-square.png` is the same track just after it starts. Corners at 6×:
![](screenshots/art/zoom-line-light-corner.png)
![](screenshots/art/zoom-orbit-corners.png) (Orbit: square dark, wide light, tall dark)

## Podcast show page (B1-T60)

A show's page (its episode list, `apps/quaver_podcasts.c`) has a header: the show's cover and the start of its
description, from the companion's `show.txt` and `cover.jpg` next to the episodes. The description is also list
item 0, *About this show* (hint *OK to read it all*), so turning back from the first episode selects it, and OK
opens it in full. The page opens on the newest episode (item 1). Episode notes (`<episode>.txt`, `.txt` in place
of the audio extension) open from hold OK's *Show Notes* and the Now Playing menu's.

**Skin tags.** The header is the skins' own viewports, from the list generators
(`tools/quaver-line-lists.py`, `tools/quaver-orbit-rings.py`):

| Tag | Gives |
|---|---|
| `%Qi` | 1 when the description item is selected, 2 when the newest episode is (the header shows in both), else nothing (also on the jump buttons) |
| `%Qk` | the show has a cover |
| `%Qv(r)` | draws the cover (64 × 64 at most, aspect kept), centred in the viewport on its `%Vf` colour if it isn't square; after the viewport's text, as `%Cd` (B1-T64); its corners rounded to *r* px (0–15), anti-aliased over it in the viewport's `%Vb` (B1-T65) |
| `%Qe(n,lines)` | line *n* of the description, wrapped in C to the viewport's width in its font; line *lines* ends in "…" if there's more |

The wrapping is the firmware's (`quaver_wrap_line()`, at spaces, or inside a word longer than the line), as the
skin language can't measure text. In `%Qi` states the big list title and the rows above the selection aren't drawn
(an extra `%if(%Qi,<,1)` in their one-branch conditionals); the small-caps header shows the show's name.

- **Line:** the cover at 16, 36; four lines of `15-Inter` in the secondary colour at x 92 (w 212), y 36, 52, 68, 84,
  or at x 16 (w 288) without a cover. The selected row stays at 108.
- **Orbit:** the neighbours above the selection show the bare arc; the cover at 84, 32 (screen), the description
  beside it at x 158 or from x 84 without a cover, in `15-Inter`.

**Cover (B1-T64, B1-T65).** `%Qv(r)` rounds the cover itself: after drawing it, it fills the part of the box outside a
rounded rectangle of radius *r* with the page colour (the viewport's `%Vb`), with 4 × 4 supersampled alpha
(`lcd_alpha_bitmap_part`), so each edge pixel is the page colour blended over the cover pixel that's actually there.
It is the resume card's corner code (`fill_corners()` in `apps/quaver_card.c`, B1-T58), shared as
`quaver_round_corners()`. Line uses `%Qv(8)` (about the resume card's 5 px at 44 px, at 64 px), Orbit `%Qv(12)`,
its album art's radius for the same 64 px box. `%Vf` is the art surface (Line `div`, Orbit `surf`), so a wide or tall
cover sits centred on a rounded card, as album art does with `%Cl(…,c,c)`. The companion scales a feed's cover to fit
`art_size` with its aspect kept (it doesn't crop), and the firmware scales that to fit 64 × 64
(`FORMAT_RESIZE | FORMAT_KEEP_ASPECT`, up or down), so the whole cover is always shown.

*Why B1-T64's corners looked cut off.* B1-T64 put album art's corner images (since removed, B1-T66) over the cover. Those can't blend with
the art (see [Rounded album art](#rounded-album-art)): a pixel at least half inside the curve is magenta, so the cover
shows at full strength, and one outside is the page colour mixed towards the art *surface*, not towards the cover. On
a cover the edge was therefore a hard step, and at a 7 px radius the step is 4, 2, 1, 1 px: a diagonal notch, not a
curve (Orbit's 12 px gave a longer staircase). Blending over the real pixels makes the same radius read as round.
The resume cards always blended this way, so they weren't affected.

*Why the top was sometimes cut off.* `%Qv` used to draw the bitmap while its viewport's tags were being rendered,
before the viewport's text. The skin engine then wrote the viewport's first line, which clears the line's height (in
the viewport's background colour) first, and that wiped the top ~19 px of the cover. Later partial refreshes don't
clear that line, so scrolling to *About this show* and back showed the whole cover; it was cut only on a full redraw
(opening the page, coming back from the text viewer or Now Playing). Not a scroll offset: the header is fixed skin
viewports, which the list's scrolling doesn't move. Now `%Qv` only marks its viewport
(`quaver_podcasts_cover_mark()`), and `wps_display_images()` draws the cover after the text and before the images,
where `%Cd` is drawn, so the corners go over it.

**Memory (B1-T31).** Nothing is allocated. `show.txt` (≤ 4000 bytes of description) and the notes (≤ 16000) go
into static buffers when the page or the notes open; the cover is decoded once when the page opens, in the plugin
buffer (free outside plugins; the playlist viewer and bookmarks use it the same way) and copied into a static 64 × 64
RGB565 bitmap (8 KB). The skin draws from that bitmap, so redraws read nothing from the card.

**Text viewer** (`apps/quaver_textview.c`). The whole screen, with the theme switched off while it shows (as the
Sleep Timer picker does: the status bar skin would draw the list over it), in the theme's colours and its already
loaded fonts: the title in the title font (up to three lines, "…" ending the third), the date and duration in the
small font (Line's caps, Orbit's mono) in the secondary colour, then the text in Line's `17-Inter` or Orbit's
`15-Inter`. A blank line in the text is half a line of space; a long word (a link) breaks where the line ends. The
wheel scrolls one line a click (three when held), in `CONTEXT_TREE` so *Scrolling* turns it round as in lists; a
3 px bar at the right edge shows where you are. The rows are pointers into the text in a static table (1024 rows).

| | The page | *About this show* | The description | Hold OK | Notes | Now Playing menu |
|---|---|---|---|---|---|---|
| Line Dark | ![](screenshots/podcasts/line-dark-page.png) | ![](screenshots/podcasts/line-dark-about.png) | ![](screenshots/podcasts/line-dark-description.png) | ![](screenshots/podcasts/line-dark-menu.png) | ![](screenshots/podcasts/line-dark-notes.png) | ![](screenshots/podcasts/line-dark-np-menu.png) |
| Line Light | ![](screenshots/podcasts/line-light-page.png) | ![](screenshots/podcasts/line-light-about.png) | ![](screenshots/podcasts/line-light-description.png) | ![](screenshots/podcasts/line-light-menu.png) | ![](screenshots/podcasts/line-light-notes.png) | ![](screenshots/podcasts/line-light-np-menu.png) |
| Orbit Dark | ![](screenshots/podcasts/orbit-dark-page.png) | ![](screenshots/podcasts/orbit-dark-about.png) | ![](screenshots/podcasts/orbit-dark-description.png) | ![](screenshots/podcasts/orbit-dark-menu.png) | ![](screenshots/podcasts/orbit-dark-notes.png) | ![](screenshots/podcasts/orbit-dark-np-menu.png) |
| Orbit Light | ![](screenshots/podcasts/orbit-light-page.png) | ![](screenshots/podcasts/orbit-light-about.png) | ![](screenshots/podcasts/orbit-light-description.png) | ![](screenshots/podcasts/orbit-light-menu.png) | ![](screenshots/podcasts/orbit-light-notes.png) | ![](screenshots/podcasts/orbit-light-np-menu.png) |

| | Line Dark, green | Orbit Light, pink |
|---|---|---|
| The page | ![](screenshots/podcasts/line-dark-green-page.png) | ![](screenshots/podcasts/orbit-light-pink-page.png) |
| Notes | ![](screenshots/podcasts/line-dark-green-notes.png) | ![](screenshots/podcasts/orbit-light-pink-notes.png) |

| | Cover, no description | Description, no cover |
|---|---|---|
| Line Dark | ![](screenshots/podcasts/line-dark-cover-only.png) | ![](screenshots/podcasts/line-dark-description-only.png) |
| Orbit Light | ![](screenshots/podcasts/orbit-light-cover-only.png) | ![](screenshots/podcasts/orbit-light-description-only.png) |

## Podcast chapters (B1-T62)

`apps/quaver_chapters.c` reads the playing episode's `.chapters` (the companion's, B1-T61: `<start_ms>\t<title>`
lines, `.chapters` in place of the audio extension) once per episode, in the UI thread, the first time something
asks: `%Qy` on Now Playing, or the Now Playing menu. It's kept in static tables: 500 starts, and the titles in a
24 KB pool (each title at most 208 bytes; past the pool, a chapter keeps its place with no title). Nothing is allocated. Lines that don't parse, or that are out of order,
are left out, and the first chapter starts at 0.

- **Prev / Next** on Now Playing: `apps/gui/wps.c` asks `quaver_chapter_skip()` before its own skip (as stock does
  for cuesheets). Prev more than 3 s into a chapter goes to its start, otherwise to the previous chapter. Next in the
  last chapter, and both without chapters, fall through to stock. A seek is stock: `audio_pre_ff_rewind()` then
  `audio_ff_rewind()`, as Prev's restart does, so the episode's saved place (B1-T43) and speed (B1-T52) work as for
  any seek. Elapsed catches up a moment after a seek, so the target counts as the position for a second, and two
  quick Nexts skip two chapters.
- **`%Qy`**: the title of the chapter playing, or nothing. Line shows it at the bottom, in the place of *Next · …*
  (an episode plays alone, so it has no next song). Orbit shows it under the title, in the place of the artist.
- **Chapters** in the Now Playing menu, after *Show Notes*: a list in the theme's look (*12:34 Topic*, *1:02:03* past
  an hour), opened on the chapter playing. That chapter has `%Qd` *Playing* (the podcast rows' detail line) and
  Orbit's note icon; the others have the bookmark. OK seeks to it and goes to Now Playing.
- **`%if` and list items:** Line's skin finds a missing row with `%if(%LT(n),<,1)`. `%if` read text starting with a
  digit as a number, so *0:30 Topic* (or an album called *00 Hits*) counted as no item. A list item's text is now
  always text there (`get_lif_token_value()`, under `QUAVER`).

| | Now Playing (after Next) | The Now Playing menu | Chapters |
|---|---|---|---|
| Line Dark | ![](screenshots/chapters/line-dark-now-playing.png) | ![](screenshots/chapters/line-dark-menu.png) | ![](screenshots/chapters/line-dark-list.png) |
| Line Light | ![](screenshots/chapters/line-light-now-playing.png) | ![](screenshots/chapters/line-light-menu.png) | ![](screenshots/chapters/line-light-list.png) |
| Orbit Dark | ![](screenshots/chapters/orbit-dark-now-playing.png) | ![](screenshots/chapters/orbit-dark-menu.png) | ![](screenshots/chapters/orbit-dark-list.png) |
| Orbit Light | ![](screenshots/chapters/orbit-light-now-playing.png) | ![](screenshots/chapters/orbit-light-menu.png) | ![](screenshots/chapters/orbit-light-list.png) |

## Icons

`icons/quaver_line_{light,dark}.16x16.bmp` and the matching `quaver_line_viewers_{light,dark}` strips are generated
from the public-domain Tango 16×16 strips by `tools/quaver-icons.sh`. Strokes keep their alpha and light fills fade
out, and everything takes Line's secondary text colour. Line's skinned lists show no icons next to items; the strips are
for screens that draw Rockbox's standard list instead, such as plugins. The list title's icon is
`wps/quaver-line-<mode>/titles.bmp`: the Tango 24×24 strip treated the same way in the text colour, drawn by
`tools/quaver-theme-bitmaps.sh`.

**The Daily Briefing's sun** (DB-T16) is drawn, as Tango's strip has none: `tools/quaver-briefing-icon.py`, run by both
scripts, puts it in every strip at `Icon_Remote_Display_menu`, which only players with a remote's screen use. It's a
disc and eight rays on a 24-unit grid, anti-aliased, in the strip's colour. Orbit's nodes get it from Line's strip, in
the ink on the accent when selected. It was stock's `Icon_Voice` before, a face with an open mouth; that one is still
the stock Voice menu's. A theme that isn't Quaver's shows its own icon for a remote's screen there.

![The sun and the calendar it was chosen over, in Line and Orbit, at 1x and 4x: the sun above, the calendar below](screenshots/briefing-home/icon.png)

## Naming contract

Every theme is identified by **style** and **mode**, and all of its files follow these names exactly. The firmware's
loader (`apps/quaver.c`), `wps/WPSLIST`, the `tools/quaver-*.sh` scripts and the release check rely on them.

| Part | Name | Notes |
|------|------|-------|
| style | `line`, `orbit` | Setting `appearance theme` (`enum quaver_theme`, in this order) |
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

**Compiled defaults:** a card without `config.cfg` boots into `quaver-line-dark` (B1-T32; `quaver-orbit-dark` in
B1-T30). The skins, Line icons, `19-Inter` font and Line Dark colours are built in (`apps/quaver.h`,
`QUAVER_DEFAULT_*` and `QUAVER_DARK_*`; the boot screen takes Line's accent `QUAVER_DARK_ACC` until the settings
load). The settings default to Theme **Line** and Mode **Dark** (Dark was already the Mode default, so Line Dark
matches Orbit Dark's mode). A `config.cfg` that still says `appearance theme: tiles` isn't a valid value, so it falls
back to the default, Line.

**Behaviour defaults** (B1-T32): *Scrolling* is Standard in both themes (B1-T76: the hidden `theme` value, the
default, means Standard; it was Natural from B1-T32, so a card where none was picked moves to Standard), and *List Wraparound* (stock `list wraparound`, shown in Behaviour as
Off / On) is Off, so the wheel stops at a list's first and last item.

**Line's Home scrolls standard** (B1-T38). On Line's Home (B1-T35) the selection moves over a card and two buttons
that stay put, so the content doesn't move and Natural would read backwards: clockwise moves the selection down there
(Player → Library → Settings; since B1-T51 Player → Music → Podcasts, then the slide to Settings) with either setting. With Natural picked, every list, including the menus opened from Home,
and Orbit's Home (a ring that turns) go by it. `apps/action.c` turns the wheel round when `quaver_wheel_natural()`
(`apps/quaver.c`) says so: Natural, unless the theme is Line, Home is open and the list drawn last is Home's own
(`quaver_list_home_shown()`, a flag `gui_synclist_draw()` sets through `quaver_list_drawing()` with #82's
`quaver_home_list()`). A flag, not the list: menu lists live on the stack.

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

**Speed** (B1-T50). A speed other than 1x shows above Shuffle and Repeat, in the accent and the status font (JetBrains
Mono 14), right-aligned in a 56 × 14 box at (256, 190), which ends with the repeat disc at x 312: *2.25x*, the
longest, is 40 px. Beside the discs the ring's tiles leave about 28 px, too little; at y 190 the nearest tile ends at
x 253, and the generator's overlap check includes the box. Nothing shows at 1x. Text only: no bitmap or buflib handle.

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

## Line lists: jump buttons and track numbers (B1-T33)

Firmware for Line's list skin (B1-T34). Code in `apps/quaver_list.c`, hooks in `apps/gui/list.c` (all under
`QUAVER`). Orbit's lists are unchanged.

**Jump buttons.** With `list wraparound` off, a Line list of 3 or more items has two buttons that aren't list items
(callers and item counts don't change):

- **Jump to top**, after the last item. From the last item, turning on down reaches it; OK selects the first item.
- **Jump to bottom**, before the first item. From the first item, turning on up reaches it; OK selects the last item.
- **Extra travel:** a button is `QUAVER_JUMP_DETENTS` (3) wheel steps past the end item, where items are one step
  apart. A step that comes less than ¼ s after the last one, with nothing counted yet, is the rest of a spin and
  doesn't count; nor do held-button repeats or accelerated steps. So a fast spin stops on the end item, and three
  deliberate detents reach the button. The count resets after 1 s without a step or on a step back.
- **Off a button:** one step back selects the end item again. Further steps on stay on the button (no wrap).
- **While a button is selected** the list's selection stays on the end item, so `%LT`, `%Lc` and the item viewports
  don't change; the skin draws the button from `%Qj`. OK goes to the other end, hold OK (context menu) does nothing,
  BACK and MENU work as usual. The fast-spin jump letter doesn't show on a button.
- **Lists of 1 or 2 items** have no buttons: the other end is a step away, and a step past the end stops as stock.
- **Home** has no buttons either (B1-T35): its skin, a card and two rows, has nowhere to draw them (B1-T51 gives
  Line's Home its own end stop at *Podcasts*, then the slide to *Settings*: see [Line Home](#line-home)). `root_menu.c`
  calls `quaver_home_open(true)` as Home opens and `(false)` as it closes, and `jump_enabled()` asks
  `quaver_home_list()`, true for a list titled "Quaver" while Home is open. So a list opened over Home (the Now
  Playing menu) keeps its buttons, and Music, Settings and every other list have them again once Home closes.
  Lists that select several lines at once (`selected_size` > 1) keep stock behaviour.
- With `list wraparound` on, there are no buttons and the wheel wraps as stock.

**Skin tags** (contract with the Line skin, B1-T34):

| Tag | Value |
|---|---|
| `%Qj` | The jump button selected in the list drawn last: empty (an item), `1` (Jump to top, after the last item), `2` (Jump to bottom, before the first). `%?Qj<item\|top\|bottom>`. A global, so a control viewport outside `%Lb` can use it; meaningful on list screens |
| `%Qn(offset)` | The track number at the start of the item at `offset` (same forms as `%LT`: `(k)`, `(k,wrap)`, `(k,nowrap)`): `03 Song` / `3. Song` / `03 - Song` → `03` / `3` / `03`; `01-04 Song` (disc-track) → `01-04`. Empty when the item has none, so `%?Qn(k)<…>` is false |
| `%Qm(offset)` | The rest: `Song`. The whole text when the item has no track number |

- **The split rule:** digits (optionally `-` and more digits), then `" "`, `"."`, `". "` or `" - "`, then a non-empty
  title. *1979* (no separator, no title) stays whole.
- **Track lists only:** the firmware can't tell a list's kind from the skin, so the split also needs the item's
  neighbour (the next item, or the one before at the end) to start with a number. Database track lists (`%02d %s`),
  folders of numbered files and playlists split; Songs (*title - artist*), Albums, Artists and Settings don't, so
  *99 Luftballons - Nena* in Songs stays whole. A list where two neighbours happen to start with a number and a space
  would split; in a numbered playlist view (*1. 01-01 Polaris*) the number is the position.
- **`%LT(k)` / `%LI(k)`** with no `wrap`/`nowrap` now wrap only if `list wraparound` is on (stock wraps always), so
  with it off they're empty past the first/last item and the skin can tell an end of the list is in view. An explicit
  `wrap` / `nowrap` behaves as stock (Orbit uses `nowrap`).

## Line lists: hold OK's options (B1-T83)

A faint mark shows that hold OK opens options for the selected item, so they can be found without being pushed at the
user. Code and tests in `apps/quaver_list.c` and the Quaver screens; hooks in `apps/gui/list.c` and one line each in
`apps/tree.c`, `menu.c`, `playlist_viewer.c`, `bookmark.c` and `shortcuts.c` (see UPSTREAM-CHANGES.md). Line only.

**The mark.** Three 2 px dots, one above the other, 2 px apart, at x 311–312, centred on y 120. Colour `5E5E5A` on dark
and `B2B2AC` on light, fainter than the muted text (`9A9A94` / `66665F`). They sit in the selected row's right margin.
The row's text box runs from x 48 to 304 and scrolls inside it, so the margin is never drawn in: the mark can't push
the text or make it scroll. The selection always sits in the middle of the list (`MID_Y` 108 with a 23 px line, and
the selected resume card is centred there too). There's no mark on a jump button, on Home (its rows are
`apps/quaver_home.c`'s), or where hold OK does nothing. No toast, text or motion.

The brief suggested a horizontal ⋯ at the row's right edge. That would need about 12 px of the text box: a name that
fits now would then scroll, or the dots would sit on scrolling text. The vertical ⋮ is the same convention ("more")
and fits in the margin.

**Which items.** A list is bound to a test, `has(list, item, data)`, true when hold OK on that item opens something.
The test mirrors that screen's own hold-OK handler, and every test is in Quaver's files.
`quaver_list_options_bind(list, has, data)` binds a list. With no list, `data` is a simplelist's action callback, and
`simplelist_show_list()` binds the list it sets up with that callback. `gui_synclist_init()` unbinds every list first,
because list structs on the stack are reused at the same address. After `skinlist_draw()` has drawn on the main
screen, `gui_synclist_draw()` calls `quaver_list_options_mark()`. The list area is cleared on each draw, so a
selection without options leaves no mark behind.

| Screen | Marked | Not marked | Test |
|--------|--------|------------|------|
| Files, Music (`apps/tree.c`) | Every file and folder; Music's levels and entries | Music's resume card, *Shuffle All* / *Shuffle songs* (hold OK shuffles, as OK does), *Playlists*, *Favourites* and a playlist's songs there (Quaver opens them in place); a browser without context menus | `quaver_options_tree()` |
| Menus (`apps/menu.c`) | A setting (*Reset Setting*, the shortcuts) | Submenus and screens (hold OK opens nothing); a list of choices; Home | `quaver_options_menu()` |
| Playing Next (`apps/playlist_viewer.c`) | Every track | Everything in Kids Mode | `quaver_options_playlist()` |
| Recent Bookmarks (`apps/bookmark.c`), Shortcuts (`apps/shortcuts.c`) | Every item | | `quaver_options_every()` |
| Sounds | A mix (its menu), a sound (*Add to Kids Mode*, Kids Mode off) | *New mix*, *Timer* | `row_has_options()` |
| A mix's sounds | Every sound (*Remove*) | | `ed_has_options()` |
| Podcasts | A show (Kids Mode off), an episode | The resume card, a show's description | `show_has_options()`, `ep_has_options()` |

There's no mark where hold OK does something other than open options: a setting's list of values (it moves to the
default), the Pomodoro and Sleep Timer pickers, Now Playing. Home's rows are drawn by `apps/quaver_home.c`, not by the
list, so its hold OK (a menu for some items) has no mark.

`quaver_options_menu()` counts the menu's rows itself, skipping the items its callbacks hide, as `init_menu_lists()`
does. `menu.c`'s own row map is shared by every menu open, so after a setting's context menu it describes that menu,
not the one under it.

## Podcasts (B1-T43)

Podcasts, the firmware half of podcasts (the companion fills `/Podcasts`, B1-T40). Code in
`apps/quaver_podcasts.c`. It was a Library row, a third Quaver tagnavi kind (`%podcasts`, `apps/tagtree.c`), until
B1-T51 made it a Home item of its own (`GO_TO_QUAVER_PODCASTS` in `apps/root_menu.c`; see
[Line Home](#line-home)) and removed the row and the kind. It opens on the show it was last left on (kept by
name, as a sync can add or remove shows).

**Card contract** (shared with B1-T40, not to change): `/Podcasts/<Show>/<YYYY-MM-DD> <Title>.<ext>`,
`/Podcasts/<Show>/cover.jpg`, and `/.quaver/podcasts.state`, written only by the firmware: UTF-8, one line per
episode, `<path>\t<position_ms>\t<length_ms>\t<played 0|1>`, the path from the card root
(`/Podcasts/<Show>/<file>`), `#` lines comments (the firmware writes one header). No line = new. Written to
`podcasts.state.tmp` and renamed over the file (a rename replaces it at once; a temp file left by a power cut is
taken as the state at boot). Lines for files that are gone are dropped at boot and after USB.

**Reading the state** (B1-T48, as the companion's `podcast.ParseState` reads it): paths compare without case (FAT
names don't have one) and may lack the leading `/` or use `\`; a BOM, CRLF and blank, comment and garbage lines are
skipped; a line cut short after its length is taken as not played; the last line of a path wins. A line longer than
the line buffer (a path can't be) is skipped whole, not read as pieces. The prune at boot and after USB rewrites
the file with one line per path, each with a leading `/`.

**Lists:** stock simplelists, so the skins draw them (Line's B1-T34 look, Orbit's ring), with the jump buttons,
BACK, hold BACK, MENU and the scrolling direction of every list. Shows by name, with `%Qd` = *N new* (episodes not played).
Episodes newest first (file names in reverse: the date leads; on the same day, by title, Z to A), the title
without date, extension and the companion's ` [1a2b3c]` key (it adds one to a name another file has), `%Qd` =
*date · New / N min left / Played* (no date for the companion's `0000-00-00`: none in the feed) and `%Qg` set for
played. Listed: audio files only; not hidden ones (`.` first: macOS `._` files, `.DS_Store`), not `.part`, and not
a path longer than `MAX_PATH` (it would be cut to another path). Hold OK (`ACTION_STD_CONTEXT`) opens a one-row list,
*Mark as played* or *Mark as unplayed*. No database: `/Podcasts` isn't in the scan paths (`/Music:/Playlists`).

**Playing:** OK makes a one-track playlist (`playlist_create()`, `playlist_insert_track()`, `playlist_start()` at
the saved position; codecs resume by time). The music's playlist is replaced, as any play from Music: stock's
*Erase dynamic playlist?* warning applies, and *Player* then resumes the episode. Kept alone:

- Stock's *Keep current track when replacing playlist* (on by default) would keep a playing episode and put new
  music after it: when an episode that played alone gets company, the firmware skips on to the music.
- With Repeat One / All a one-track playlist starts again: an episode that ended alone is stopped instead.
- An episode that starts from elsewhere (stock's resume at power on, Files) is moved to its own position when
  that is later than where it started: stock's resume point is saved before the final stop at power off.

**Saving the position:** `PLAYBACK_EVENT_TRACK_FINISH` (stop, skip, end, and the `audio_stop()` of a power off; in
the audio thread, as stock's playback log), the action update (every 30 s while an episode plays, and as it
pauses). Within 30 s of the end, or at the end, the episode is played and its position goes back to 0. A mutex
guards the file and its cache (the audio thread writes too).

**Memory:** nothing is allocated when the lists open or an episode plays (an allocation while music plays shrinks
the audio buffer, which restarts playback, B1-T31). Static: the names pool 24 KB (128 shows, 512 episodes a show),
the state cache 33 KB (2048 episodes, by path checksum, plus 64 lookup slots). Past 2048 paths (40 shows of the
companion's 50 episodes) it stays right but gets slower: a path not cached is looked up in the file, and the paths
read from the file keep their slots, so lookups can't push each other out into reading the file at every row.

## Podcast descriptions on the card (B1-T59)

The companion writes each show's description and each episode's show notes as plain text, for the player's show
page and episode notes (B1-T60). Code in `companion/internal/podcast/notes.go` (the text) and
`companion/internal/sync/podnotes.go` (the files).

**The show:** `/Podcasts/<Show>/show.txt`

```
<show title>
<author, may be empty: the line is then empty>

<description paragraphs, a blank line between>
```

The description is the longest of the channel's `itunes:summary`, `description` and `content:encoded` (Atom: the
feed's `subtitle`); a tie goes to that order. With no description the file is the first two lines only. At most
4000 bytes.

**Each episode:** a sidecar named as the episode's file, with `.txt` for its audio extension, e.g.
`/Podcasts/<Show>/2026-12-14 Title.txt`:

```
<episode title>
<YYYY-MM-DD> · <duration>
                                (blank)
<show notes paragraphs, a blank line between>
```

The second line is the date as in the file name (`0000-00-00` when the feed gives none), then ` · ` and the
duration (`2 h 14 min`, `2 h`, `45 min`), only when the feed gives one. The notes are the longest of the item's
`content:encoded`, `description` and `itunes:summary` (Atom: `content`, `summary`). An episode with no notes has no
file. At most 16000 bytes.

**Both** (the contract with the player; not to change):

- **Encoding:** UTF-8, LF line endings, a final line break.
- **Lines:** the title and author on one line each, their whitespace collapsed.
- **Too long:** a file over its size is cut at a word boundary (at a character for a very long word) and ends in
  `…`.
- **HTML to text:**
  - `<p>`, headings, `<div>`, `<blockquote>`, lists and tables are paragraphs;
  - `<br>` is a line break (two of them a paragraph break);
  - a list item is a `• ` line;
  - a link is its text (a bare URL stays as written);
  - entities are decoded, whitespace within a paragraph collapses;
  - comments, scripts and styles go with their content, other tags are dropped;
  - timestamps (`12:34 Topic`) stay as written.
- **Plain text** (no tags) keeps its own line breaks and blank lines.
- **Where the HTML comes from:** a feed's HTML can be escaped, in CDATA, or put in as elements. The parser
  (`markup()` in `feed.go`) writes the elements back as tags, so all three read the same.

**Quaver's files:**

- **Recorded:** state.json records them (`podcast_text` by show folder; `notes` and `notes_sum` on an
  episode), with a checksum of what was written.
- **Rewritten** only when the text changes, or when the file is missing from the card.
- **Removed** with their episode, or with their show (as its `cover.jpg` is). Notes the feed no longer has are
  removed.
- **Failed feed:** if a show's feed can't be read this time, its files stay as they are.
- **Never replaced:** a file there that Quaver didn't write, unless it already has the same text (a sync that
  stopped before recording it).
- **Name clash:** if two episodes would share a sidecar (`A.mp3` and `A.m4a`), the first keeps it.
- **Fits the path limits:** a sidecar's name always fits B1-T49's byte limits, since an episode's extension is
  at least as long as `.txt`.
- **Progress:** they're counted quietly, as the covers are: a `notes` progress phase, *Show notes* on the
  player's USB screen, and no line in the plan.

## Episode chapters on the card (B1-T61)

Groundwork for the player's chapter navigation (B1-T62). Each sync writes an episode's chapters next to it,
when it has any:

```
/Podcasts/<Show>/<YYYY-MM-DD> <Title>.chapters
```

The name is the episode's file name with the audio extension **replaced** by `.chapters`, next to the audio and
its B1-T59 `.txt`.

**Format (a contract with B1-T62; don't change it):** UTF-8 with LF line endings, one chapter a line, sorted by
start:

```
<start_ms>\t<title>
```

- **Starts at 0:** the first chapter starts at 0. If the source's first starts later, a
  `Start` chapter at 0 is added.
- **At most 500 chapters;** the rest are left out.
- **Titles** are on one line with no tabs (runs of white space become one space), trimmed to 200 bytes at a
  character boundary. A chapter with no title is `Chapter <n>`.
- **Two at the same start:** the first is kept.
- **No chapters:** no file.

**Sources, in priority order** (the first that gives chapters is used):

1. **Podcasting 2.0 JSON chapters**: the item's `<podcast:chapters url=…>` (type `application/json+chapters`,
   or plain `application/json` as Buzzsprout gives it). `chapters[].startTime` in seconds and `title`; entries
   with `toc: false` are left out. It's fetched with the episodes' HTTP client and User-Agent, retried like a
   download when the host times out, breaks off or answers 429/5xx. A failure is a warning in the log, not an
   error: the next source is used, or, if the file already came from JSON, it stays as it is. Read every sync
   (publishers correct chapters in place).
2. **ID3v2 CHAP frames** in the downloaded file (v2.3 and v2.4; the CHAP's start time and its `TIT2`
   sub-frame). If a top-level `CTOC` lists chapters, only those are used. Read once after each download of
   the episode (`chapters_id3` in the state), so a re-download after ad insertion reads them again.
3. **Timestamps in the show notes**, at the start of a line: `00:12:34 Topic`, `12:34 – Topic`,
   `(1:02:03) Topic`, `[12:34] Topic`. Used only when there are at least 3, each later than the last, and all
   inside the episode's duration (when the feed gives one).

**Quaver's files,** as the B1-T59 text files are:

- **Recorded:** state.json records them on the episode (`chapters`, `chapters_sum`, and the source in
  `chapters_from`: `json <url>`, `id3` or `notes`).
- **Rewritten** only when the chapters change, or when the file is missing from the card.
- **Removed** with their episode (and so with their show), or when their source no longer gives any.
- **Never replaced:** a file there that Quaver didn't write.
- **Name clash:** if two episodes would share a sidecar, the first keeps it.
- **Progress:** a quiet `chapters` phase, *Chapters* on the player's USB screen.

## Resume state (B1-T57)

The last music and the last podcast episode, kept apart for the resume cards (B1-T58). Code in
`apps/quaver_resume.c`; the API, `quaver_resume_{music,podcast}_{get,play}()` and `quaver_resume_generation()`, in
`apps/quaver.h`. Stock resume keeps one playlist, the current one, and an episode (it plays alone) replaces the
music's; Home → Player stays stock's and resumes whichever played last.

**Files** (firmware only; each written to a `.tmp` and renamed over the old one):

- `/.quaver/last-music.control`: a copy of stock's playlist control file (`/.rockbox/.playlist_control`), taken
  while music plays. It's the whole playlist as stock keeps it (where it came from, the songs inserted with their
  paths, the shuffles with their seeds, the deletions), so stock's `playlist_resume()` gives the same order back,
  shuffle included. (A `last-music.m3u8` of the paths in play order was the other way; it loses the shuffle
  state, and stock's control file already has the playlist.) Copied when the playlist changes (its
  `created_tick` or the control file's size), once it's been still for 2 s, or at once before an episode starts.
  A copy must read every byte, hold no NUL and end with a line; if it doesn't, the last good copy stays.
- `/.quaver/last-music.state`: `key: value` lines, `#` comments:
  - `index`, `crc`: the track's playlist index and file-name checksum (stock's `resume_index`, `resume_crc32`);
  - `display`, `count`: track N of M;
  - `elapsed`, `offset`, `length`: ms, bytes, ms;
  - `label`: the card's caption;
  - `track`: the track's path;
  - up to 8 `next: <index>\t<crc>\t<path>`: the tracks after it in play order.

  Written when the track changes, as it pauses, every 30 s while music plays, and when a song stops:
  `PLAYBACK_EVENT_TRACK_FINISH` (stop, power off, USB, an episode starting) in the audio thread, under a mutex. The
  UI thread doesn't hold the mutex while it asks the playlist (it takes the playlist's lock).
- `/.quaver/last-episode`: the episode's path. Written when an episode starts (from Podcasts, stock's resume or
  Files). Its position is `podcasts.state`'s.

**Label.** A new playlist (a copy that isn't the saved one, nor the saved one grown) takes a new caption; the same
playlist resumed (by stock at boot, or by the card) keeps its own. The caption comes from:

- a playlist file's name, as *Playlist: Road Trip* (no extension; Favourites stays *Favourites*), or a folder's (a
  pick in Files);
- else the database list the user was in: its title (an album's, an artist's, *Songs*), or the menu row's name for
  a row that plays from the menu itself (*Shuffle All*, `quaver_tagtree_menu_row()` in `apps/tagtree.c`);
- else *Music*.

The database's list is noted at every action while the user browses: by the time a new playlist is seen, the
browser has returned to Now Playing and `rockbox_browse()` has taken its context with it. A caption that holds the
track's album name (*Artist - Album* in Albums, *Album (year)* under an artist) becomes *Album · Artist*.

**Restore** (`quaver_resume_music_play()`): music that's already current carries on. Otherwise stock's *Erase
dynamic playlist?* applies, playback stops, the current playlist is closed (`playlist_close()` removes its control
file), the copy goes in its place, and stock's `playlist_resume()` + `playlist_resume_track()` run on it, as Home →
Player does (with the UTL-T22 wait when a database commit holds the memory). The playlist and playback code are
unchanged. The podcast card plays the episode as OK in Podcasts does, from its saved position.

**Missing files** fail safe. At boot and after USB, a saved track that's gone moves on to the next `next:` track
that's still there, from its start. None left, or no copy: the music card has nothing (`has` false). A song
playing that isn't there (stock's resume skipping through deleted files) is never saved. An episode that's gone:
the podcast card has nothing. A fresh card has neither.

**Memory:** static (the state and its snapshot about 2.5 KB each, two infos about 1 KB each, a 2 × 2 KB copy buffer, one `mp3entry`
for the card's tags, read once per track); nothing is allocated while audio plays (B1-T31).

**Testing in the simulator:** a hook, in simulator builds only, reads `/.quaver/resume-test.cmd` at the next
action and appends both infos, what plays and the playlist's order to `/.quaver/resume-test.out`. The commands:

- `dump`;
- `music`, `podcast`: the play calls;
- `folder <dir>\t<index>\t<ms>\t<seed>`: a folder from a track, shuffled if `seed` isn't 0;
- `playlist <dir>\t<file>`: a playlist file;
- `episode <path>`.

## Resume cards (B1-T58)

Music and Podcasts each start with a **resume card**, under the page's big title: Home's Now Playing card
([Line Home](#line-home)) made shorter. It shows what that page played last, from B1-T57's resume state
(`quaver_resume_music_get()` / `quaver_resume_podcast_get()` in `apps/quaver.h`, `struct quaver_resume_info`):
the cover, the title, a second line (its `label`) and a thin progress line (`elapsed` of `length`, live while it
plays: the card reads them again each time the list draws). For music the second line is where it played from (*Album · Artist*, *Playlist: Road
Trip*, *Shuffle All*); for an episode, the show and the time left (*Test Show · 23 min left*). OK resumes it
(`quaver_resume_music_play()`: the same song in the same list, from its place; `_podcast_play()`: the episode from
its place) and the list returns what it gives: `GO_TO_WPS` opens Now Playing, `GO_TO_ROOT` (USB) goes Home, and
`GO_TO_PREVIOUS` (it couldn't) reloads the page, whose card is then gone. Code in `apps/quaver_card.c`.

| Line Dark | Line Light (green accent) | Orbit Dark | Orbit Light |
|---|---|---|---|
| ![](screenshots/resume-cards/line-dark-music.png) | ![](screenshots/resume-cards/line-light-green-music.png) | ![](screenshots/resume-cards/orbit-dark-music.png) | ![](screenshots/resume-cards/orbit-light-music.png) |
| ![](screenshots/resume-cards/line-dark-podcasts.png) | ![](screenshots/resume-cards/line-light-green-podcasts.png) | ![](screenshots/resume-cards/orbit-dark-podcasts.png) | ![](screenshots/resume-cards/orbit-light-podcasts.png) |

Line, one item down: the card above the selection, under the header (which shows the title):
![](screenshots/resume-cards/line-dark-music-above.png)

**An item, the first.** The card is the first item of the page's list, so the list behaves as before around it:
the jump buttons, the middle-fixed selection (B1-T34), the big title scrolling away, BACK, hold BACK, MENU and both
scrolling directions. Music: `load_root()` (`apps/tagtree.c`) puts it before the tagnavi rows at Music's own root,
with custom action `QUAVER_CUSTOMACTION_RESUME`; OK goes through `quaver_tagtree_open()` (as Playlists and
Favourites), and hold OK has no context menu. Podcasts: the shows list's item 0 (`show_card` in
`apps/quaver_podcasts.c`). When there's nothing to resume (a new card, or the file is gone) there's no item and the
page is as before. Each page opens with the card selected (`browser()` in `apps/root_menu.c` for Music at its root,
`quaver_podcasts_screen()`), so one OK resumes; back from a show's episodes the selection stays on the show.

**Skin tags** (all list tags; `lib/skin_parser/tag_table.c`, `apps/gui/skin_engine/skin_tokens.c`,
`skin_render.c`):

| Tag | Gives |
|---|---|
| `%Qc(offset)` | the item at offset (as `%LT`) is the card |
| `%LT`, `%Qd` | on the card: the title, the second line |
| `%Qa` | the card has a cover |
| `%Qw` | draws the cover, corners rounded (5 px) on the viewport's background; without one, a tile in its foreground colour |
| `%Qo` | draws a 2 px rounded border (10 px) in the foreground colour (Orbit) |
| `%Qp` | draws the progress line: the track in the viewport's background colour, the part played in its foreground colour |

The three drawing tags draw when the viewport's lines have been written (writing a line clears its row, which
would wipe a drawing made before it), as album art is drawn after the text.

**Line** (`tools/quaver-line-lists.py`): a 288 x 60 card with Home's 9-segment border (`framesel.bmp`, the accent,
when selected; `frame.bmp` otherwise), a 44 px cover (or Now Playing's tile colour with the item's icon), the title
in the 17 px font, the second line in the 15 px one, both in the text colours (selection is the border, not
accent-coloured text), and a 3 px line in the accent on the divider colour. Where it is:

- **selected:** under the big title, centred where a selected row is; the rows under it 12 px lower (the third one
  goes);
- **the item above the selected one:** under the header, where the big title would have moved up to (the header
  shows the title in small capitals instead);
- ***Jump to bottom* selected:** under the button, the next item under it;
- two items up it is a row like the others: its title, with `%Qd` under it.

**Orbit** (`tools/quaver-orbit-rings.py`): when selected, a 228 x 60 panel to the right of the selected node, in
place of the label and hint: a rounded border in the accent (`%Qo`), the cover (or a tile in the surface colour),
the title in the 23 px font, the second line in the 15 px one, and the progress in the accent on the ring's line
colour. Its node has the item's icon (a note for music, the mast for podcasts; Line's tile shows the same icon without a cover). Away from the selection it is a
neighbour on the ring like any other, named after the song or episode.

**Covers** follow the album art's paths and limits (playback's `audio_load_albumart()`): the image file B1-T57 found
next to it (`cover`: as stock's album art search finds one; an episode's show's `cover.jpg`) and the file's embedded
JPEG (from `path`), in the order the *Album Art* setting prefers (none when it is off). Decoded with
`FORMAT_RESIZE | FORMAT_KEEP_ASPECT` to fit 44 x 44 (a square cover fills the tile, another is centred on it), into
a static buffer per card (3.9 KB each), and kept while the card's file stays the same. The decoder's buffer (the
cover, plus `JPEG_DECODE_OVERHEAD`, as `bufopen()` gives the album art) is allocated only while nothing plays and
freed at once: an allocation while music plays shrinks the audio buffer, which restarts playback (B1-T31). While
something plays, a card for the playing song takes its cover from playback's album art (already decoded at a skin's
size), averaged down to 44 px; another card shows the tile until playback stops and the page opens again.

## Files

| File | Made by |
|------|---------|
| `wps/quaver-line-light.320x240x16.wps` | by hand, from the Line design |
| `wps/quaver-line-dark.320x240x16.wps` | `tools/quaver-skins.sh` (colour swap of the light file) |
| `wps/quaver-line-<mode>.320x240x16.sbs` | `tools/quaver-line-lists.py` (both modes) |
| `wps/quaver-line-<mode>/*.bmp` | `tools/quaver-theme-bitmaps.sh` (needs `rsvg-convert`) |
| `wps/quaver-orbit-<mode>/artnone.bmp` | `tools/quaver-orbit-rings.py`, through `tools/quaver-art-corners.py` (the corner images it used to write are gone since B1-T66) |
| `wps/quaver-orbit-<mode>.320x240x16.{wps,sbs}`, `wps/quaver-orbit-<mode>/*.bmp` | `tools/quaver-orbit-rings.py` (both modes) |
| `fonts/14-JetBrainsMono-Medium.fnt`, `fonts/23-InterDisplay-SemiBold.fnt`, `fonts/58-InterDisplay-Medium.fnt`, `icons/quaver_orbit_*` | `tools/quaver-orbit-rings.sh` (also runs the `.py`) |
| `wps/WPSLIST` (four `quaver-<style>-<mode>` entries) | by hand, becomes `themes/quaver-*.cfg` |
| accent variants: `wps/quaver-<style>-<mode>-<accent>.320x240x16.{wps,sbs}`, `wps/quaver-<style>-<mode>-<accent>/`, the `WPSLIST` block between the `quaver accents` markers, the accent enum in `apps/quaver.h` | `tools/quaver-accents.sh` (all of the generators above, then `tools/quaver-accents.py`) |
| `fonts/*Inter*.fnt` | `tools/quaver-fonts.sh` |
| `icons/quaver_line_*` | `tools/quaver-icons.sh` |
| `apps/bitmaps/native/quaverlogo.*.bmp` (the boot screen's logo mask) | `tools/quaver-boot-logo.py` (needs `fonts-inter` and `python3-fonttools`) |
| `docs/quaver/screenshots/<style>/<mode>/*.png` | `tools/quaver-screenshots.sh build-sim` |
| `docs/quaver/screenshots/line/compare/*.png` | design render next to the simulator screenshot |

Edit the light `.wps`, then run `tools/quaver-skins.sh` to regenerate the dark one. Line's `.sbs` comes from `tools/quaver-line-lists.py`.

## Appearance

*Settings → Appearance* is the first Settings item:

- **Colours:** the accent ([Accent colours](#accent-colours)).
- **Theme:** **Line** (default) or **Orbit**.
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
(`volume`, `pitch`, `speed`), and the pending file over both. Where `config.cfg.new` or `.resume.cfg.new` exists, it's
read instead: the firmware saves to those and renames them only at its next boot (USA-T12). A row from the pending file is marked *pending* until
the player applies it. After the next connect, Home and *Player settings* show the result file: applied count, time
and each rejection.

**The newest change wins.** A change made on a computer while the card was unplugged is written here at the next
sync only if the player hasn't changed the same setting since the computer last saw it; otherwise the player's is
kept, and the sync says so. See *The newest change wins (USA-T12)* under the known cards.

**Validation, before anything is written:**
- **Quaver settings, exactly:**
  - `appearance theme`: line or orbit.
  - `appearance`: light, dark or auto.
  - `appearance light from` / `appearance dark from`: 0–1410, in steps of 30.
  - `jump letter`: on or off.
  - `bluetooth`: on or off (B-T12; in a firmware with Bluetooth, betas for now; one without it refuses it as unknown).
    Only the switch: pairing keys (`/.quaver/bluetooth/`) never leave the player, and no sync reads or copies them.
  - `quaver eq preset`: flat, bass, treble or vocal from the Mac; `custom` is shown but not sent.
  - `quaver sleep timer`: 0–43200 (seconds, B1-T26; it was minutes, 0–120).
- **Stock Rockbox settings by name**, with their values where the source lists them: choices, ranges and colours.
  The list is `companion/internal/devsettings/stock_gen.go`. `tools/quaver-settings-list.py [build dir]` generates
  it from `apps/settings_list.c`, run through the erosqnative build's preprocessor so its `#if`s match the H2. That
  build has to be configured with Bluetooth (`--quaver-bluetooth`, as betas are, B-T12), or the list loses
  `bluetooth`.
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
Orbit teal), so nothing changes until a user picks another. The list shows the names: Quaver's lists are
drawn by the skins, which can't colour one row differently from another. Moving the cursor changes nothing. **Select**
applies and saves (`appearance accent` in `config.cfg`), and **Back** leaves the accent as it was.

**What the accent is**, per theme:

- **Line:** the selected list item's text (`%Vf` in the `.sbs`) and the selected jump button's arrow (`jump.bmp`),
  the no-art tile `noart.bmp`, and on Now Playing the filled segments and the indicators when on. The cfg's
  selector colours are only for screens Rockbox draws itself.
- **Orbit:** the selected node, the hub, the progress and volume arc, the battery when charging, and the no-art note.

**Ink** is what's drawn *on* the accent: Line's selection text and chevron, Orbit's
selected node icon. It is the theme's white or its near-black, whichever contrasts more with the accent. That rule
gives back every theme's original ink.

**Palette** (`tools/quaver-accents.py`, which also checks it): light-mode values are deep, with white ink; dark-mode
values are bright, with dark ink. Every new swatch has at least 4.5:1 against its ink and against every theme's page
in its mode. Contrast is WCAG 2.

| Swatch | Mode | Accent | Ink | Ink on accent | Line page | Orbit page |
|---|---|---|---|---|---|---|
| Original | light | (per theme) | | Line FF6A2B/111111 6.61, page 2.59; Orbit 0A7F6B/FFFFFF 4.93, page 4.32 | | |
| Original | dark | (per theme) | | Line FF6A2B/111111 6.61, page 6.70; Orbit 3BE3C4/0D0E12 11.91, page 12.07 | | |
| Red | light | `C8102E` | `FFFFFF` | 5.88 | 5.34 | 5.15 |
| Red | dark | `FF6B6B` | `111111` | 6.80 | 6.90 | 7.04 |
| Amber | light | `A15C00` | `FFFFFF` | 5.19 | 4.71 | 4.55 |
| Amber | dark | `FFB224` | `111111` | 10.47 | 10.62 | 10.84 |
| Green | light | `13773A` | `FFFFFF` | 5.63 | 5.11 | 4.93 |
| Green | dark | `3DD37A` | `111111` | 9.71 | 9.85 | 10.05 |
| Violet | light | `7A3FE0` | `FFFFFF` | 5.81 | 5.27 | 5.09 |
| Violet | dark | `B197FC` | `111111` | 7.82 | 7.94 | 8.10 |
| Pink | light | `C0267A` | `FFFFFF` | 5.53 | 5.02 | 4.84 |
| Pink | dark | `FF7EB6` | `111111` | 8.01 | 8.13 | 8.30 |

**Files.** Each variant is a theme of its own (`themes/quaver-<style>-<mode>-<accent>.cfg`), so the loader just
appends `-<accent>` to the name, and falls back to the base theme if a variant cfg is missing. A variant folder keeps
only the bitmaps the accent changes. Its skins load every other bitmap from the base theme by absolute path
(`/.rockbox/wps/quaver-<style>-<mode>/<file>.bmp`), and `wpsbuild.pl` doesn't copy absolute paths. So the zip holds
each shared bitmap once:

| Variant folder | Keeps |
|---|---|
| Line | `jump.bmp`, `noart.bmp`, `segon.bmp`, `like.bmp`, `shuffle.bmp`, `repeat.bmp` |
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
`apps/quaver_nowplaying.c`): Shuffle, Repeat, Speed, Like / Liked, Add to Playlist, Sleep Timer and Playing Next. Like, Add
to Playlist and Playing Next only show while a song plays or is paused.

- **A simplelist, not the Quickscreen.** Rockbox's quick screen draws itself and isn't skinnable. A simplelist is
  drawn by the theme's `%Lb` list like every other menu, so it's Orbit's arc or Line's rows, in
  light and dark, with nothing per theme. OK steps a value and shows the list again on the same row.
- **The value is part of the row's text** ("Shuffle: On"). Each skin draws a row with one `%LT`, so a row can't hold
  a second, right-aligned value without a change to every skin.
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

### Speed (B1-T50)

*Speed: 1x* below Repeat opens the speed picker: 0.5x, 0.75x … 2.5x (inside stock time-stretch's 35–250 %, in 0.25
steps). Stock Rockbox throughout; the DSP and playback code are unchanged.

- **The picker is the Sleep Timer's** (`quaver_picker()` in `apps/quaver_sleep.c`, made shared for this): full
  screen, the value large in the middle in the theme's big digits (`.` is in their range, so *1.25* is one run and
  the *x* is in the unit font, as *min* is), *SPEED* (`LANG_SPEED`) under it, over Orbit's 60-tick ring or above
  Line's 20 segments. The ticks and segments light (step + 1) / 9 of the way, so 0.5x lights a few and 2.5x all; the
  Sleep Timer keeps none at Off (`zero_off`). Same keys: the wheel and PREV/NEXT step it, clockwise faster, clamped
  at both ends; OK sets, hold OK sets 1x, BACK and MENU cancel, hold MENU goes Home, the volume buttons work. It
  loads no font and allocates nothing (B1-T31), so opening it while music plays doesn't stutter. It opens at the
  nearest step to the speed now.

- **The pitch stays.** `dsp_set_timestretch()` (`lib/rbcodec/dsp/tdspeed.c`) changes the tempo only; the pitch is
  stock's separate `sound_set_pitch()`, left alone (100 % unless the pitch screen changed it).
- **Its buffers are taken once, at boot.** Time-stretch needs 56 KB from the core allocator (two 12 KB overlap and two
  16 KB output buffers). Quaver's default for *Timestretch* (`timestretch enabled`) is on (`settings_list.c`), so
  `settings_apply()` takes them in `main()` before `audio_init()` sizes the audio buffer, and changing the speed
  never allocates. Taking them while a song plays would shrink the audio buffer, which stops and restarts playback
  (B1-T31), so the menu never does: if *Timestretch* was turned off, Speed turns it back on, enabling it at once with
  nothing playing, else *Please reboot to enable* (the setting is saved on). The cost is 56 KB less audio buffer.
- **At 1x it does nothing.** `tdspeed_update()` deactivates the stage at 100 %, so 1x costs no CPU.
- **A change mid-song** is a `TIMESTRETCH_SET_FACTOR` message: the stage rebuilds its steps at the DSP's next format
  update and starts its overlap again. No rebuffering, no silence; the splice is one discontinuity in the waveform.
- **One speed, kept.** The speed is stock's `global_status.resume_speed` (`speed:` in `.rockbox/.resume.cfg`), which
  `dsp_set_timestretch()` sets; the menu's `settings_save()` and shutdown write it. Stock applies it only when Now
  Playing opens with nothing playing (`root_menu.c`), so `quaver_speed_init()` (from `quaver_init()`, after
  `settings_apply()`) applies it at boot for every way playback starts. Bookmarks and the pitch screen can set it too;
  a speed between steps (*1.37x*) shows as is on the row, and the picker opens at the nearest step.
- **Two speeds** (B1-T52): one for podcast episodes (`quaver_is_episode()`: a path under `/Podcasts/`), one for
  music (everything else). Both are in `.rockbox/.resume.cfg`: music's is stock's `speed:` (`resume_speed`), so a
  speed saved before is music's; the podcast one is Quaver's `podcast speed:` (`quaver_podcast_speed`, default 1x),
  and `speed podcast:` says which kind played last (`quaver_speed_podcast`). `dsp_set_timestretch()` writes
  `resume_speed` with whatever it sets, so `apps/quaver_nowplaying.c` keeps both in `speed[]` and puts music's back
  after each call. The picker edits the kind playing (else the one that played last) and says which: *MUSIC SPEED*
  or *PODCAST SPEED* (`LANG_QUAVER_MUSIC_SPEED`, `_PODCAST_SPEED`); the row shows that kind's speed, and `%Qx` the
  speed in effect.
- **A third, the briefing's** (DB-T14): see [the Daily Briefing on Home](#player-the-daily-briefing-on-home-and-its-speed-db-t14).
- **Switching at the track, before it's decoded.** The DSP speed applies to audio as it's decoded, and the PCM
  buffer holds about 2 s ahead, so setting it when a track starts to be heard (`TRACK_CHANGE`) would play its first
  seconds at the other kind's speed. Stock events say earlier, without a hook in the playback core: at a cold start
  `START_PLAYBACK` comes before the first track is buffered, and at a manual change (a song or an episode picked while
  another plays, which is how the two meet: an episode plays alone) `TRACK_FINISH` comes after decoding has stopped
  and the playlist is on the new track. Both peek at the playlist's track (`playlist_peek()`) and set its kind.
  Each UI action update (`quaver_speed_tick()`) checks the track heard and corrects anything else: in a playlist
  mixing songs and episodes, an automatic change plays the next track's first ~2 s at the last one's speed.
- **No new event handlers.** `firmware/events.c` has 28 slots and playback adds its own as it starts; three more
  (B1-T52's first try) ended in the panic *event line full* at the second playback. So quaver.c's existing
  `START_PLAYBACK` and `TRACK_FINISH` handlers call `quaver_speed_playback_start()` and `quaver_speed_track_finish()`.
  This holds for every module (B-T19). **The slot budget:** Quaver takes five slots, four of them in
  `quaver_init()`, one per event: `GUI_EVENT_ACTIONUPDATE` (`quaver_action_update()`), `START_PLAYBACK`
  (`short_play_start()`), `TRACK_FINISH` (`short_play_track_finish()`) and `TRACK_CHANGE` (`quaver_track_change()`),
  and playlist.c's `SYS_EVENT_USB_EXTRACTED`. A module's handler is a function one of those calls, in a set order
  (`TRACK_CHANGE`: the briefing log first, before Sounds changes the playlist, then Sounds, Mixes, AVRCP), never
  an `add_event()` of its own: `tools/quaver-events-check.sh` fails the build if one is added (CI runs it).
  Stock takes the rest, and more while music plays (playback's buffer events, a storage idle callback, Now
  Playing's track events once it has opened). Measured with a logging `events.c` in the simulator (Line and
  Orbit, music playing, 220 track changes, 20 trips Home ⇄ Now Playing, B-T16's AAP test starting a sound): the
  most in use was 24 to 25 of 28, steady over the track changes. Before, Sounds, Mixes, the briefing log, AVRCP
  and Podcasts each had a handler of their own (eight Quaver slots, nine once a mix had played): the same steps
  reached 28 of 28, and one more registration at such a moment was Kevin's panic *event line full*. Nothing
  leaked: each handler was registered once.
- **At boot** `quaver_speed_init()` sets the kind that played last; the resume then sets the resumed track's (the
  `START_PLAYBACK` above).
- **`%Qx`** (`SKIN_TOKEN_QUAVER_SPEED`): the speed as text (*1.5x*, *0.75x*, `quaver_speed_format()`), empty at 1x.
  Dynamic, refreshed with the time. Line and Orbit draw it in the accent (above).
- **Elapsed time and positions** follow the song, not the clock: at 1.5x the time and a podcast's saved position
  advance 1.5 s a second (the codec reports them; `pcmbuf.c` stamps each chunk).

Simulator, SDL `disk` audio driver (the output written to a file), a test file of tones that step 300 → 1200 Hz every
second of the song: each tone keeps its frequency at every speed, and lasts 1 / speed seconds.

| Speed | Each 1 s tone lasts | Frequencies |
|---|---|---|
| 0.5x | 2.00 s | 300–1200 Hz, unchanged |
| 1x | 1.00 s | unchanged |
| 1.5x | 0.65–0.70 s | unchanged |
| 2.5x | 0.35–0.45 s | unchanged |

Mid-song, through the picker (open, 1x → 1.5x, OK; open, → 2.5x, OK; open, hold OK → 1x), recorded the same way:
26 s of output with no silent 2 ms window and no "No Data" from the audio callback; the tones last 1.00, then
0.65–0.70, then 0.40, then 1.00 s. (Stepping in place, before the picker, was tested the same way: nine changes
1.2 s apart, no gap.)

Two speeds (B1-T52), recorded the same way, with a music file of tones stepping 1300 → 2200 Hz to tell them apart;
music 1x, podcasts 1.5x:

| Played | Each 1 s tone lasts |
|---|---|
| a song | 1.00 s |
| then an episode, picked while the song plays | 0.65–0.70 s from its first tone |
| then the song again, picked while the episode plays | 1.00 s from its first tone |

Switching the speed adds no gap: with both kinds at 1x there's no silence at either change. A manual change
while time-stretch is on leaves 0–50 ms of silence, varying from run to run, whether the speed changes or not (46 ms
with both at 1.5x, where nothing here acts). That's stock time-stretch at a track picked by hand. Set in the picker (podcasts 1.5x, music 0.75x), then a restart: with
nothing playing the row says 1.5x and the picker *PODCAST SPEED* (an episode played last); the resumed episode plays
at 0.65–0.70 s a tone. With a song last, the resumed song plays at 1.30–1.35 s a tone (0.75x).

| Picker, an episode (or one last) | Picker, a song |
|---|---|
| ![](screenshots/speed/line-dark-picker-podcast.png) | ![](screenshots/speed/line-dark-picker-music.png) |

| | Line Light | Line Dark | Orbit Light | Orbit Dark |
|---|---|---|---|---|
| Picker, 1.25x | ![](screenshots/speed/line-light-picker.png) | ![](screenshots/speed/line-dark-picker.png) | ![](screenshots/speed/orbit-light-picker.png) | ![](screenshots/speed/orbit-dark-picker.png) |
| Picker, 2.5x | ![](screenshots/speed/line-light-picker-max.png) | ![](screenshots/speed/line-dark-picker-max.png) | ![](screenshots/speed/orbit-light-picker-max.png) | ![](screenshots/speed/orbit-dark-picker-max.png) |
| Menu | ![](screenshots/speed/line-light-menu.png) | ![](screenshots/speed/line-dark-menu.png) | ![](screenshots/speed/orbit-light-menu.png) | ![](screenshots/speed/orbit-dark-menu.png) |
| 1.75x | ![](screenshots/speed/line-light-wps.png) | ![](screenshots/speed/line-dark-wps.png) | ![](screenshots/speed/orbit-light-wps.png) | ![](screenshots/speed/orbit-dark-wps.png) |

| | Line Light | Line Dark | Orbit Light | Orbit Dark |
|---|---|---|---|---|
| Menu | ![](screenshots/now-playing-menu/line-light-menu.png) | ![](screenshots/now-playing-menu/line-dark-menu.png) | ![](screenshots/now-playing-menu/orbit-light-menu.png) | ![](screenshots/now-playing-menu/orbit-dark-menu.png) |
| OK on Shuffle | ![](screenshots/now-playing-menu/line-light-shuffle-on.png) | ![](screenshots/now-playing-menu/line-dark-shuffle-on.png) | ![](screenshots/now-playing-menu/orbit-light-shuffle-on.png) | ![](screenshots/now-playing-menu/orbit-dark-shuffle-on.png) |
| Add to Playlist | ![](screenshots/now-playing-menu/line-light-picker.png) | ![](screenshots/now-playing-menu/line-dark-picker.png) | ![](screenshots/now-playing-menu/orbit-light-picker.png) | ![](screenshots/now-playing-menu/orbit-dark-picker.png) |

Orbit's hint and icons: the menu (*OK to change*), Like before and after liking (*OK to like*, *OK to unlike*), and a
Library list and *Settings → Behaviour* (a setting row with the same icon as Shuffle), which still say *OK to open*:

| | Menu | Like | Liked | Library | Behaviour |
|---|---|---|---|---|---|
| Light | ![](screenshots/now-playing-menu/orbit-light-menu.png) | ![](screenshots/now-playing-menu/orbit-light-like.png) | ![](screenshots/now-playing-menu/orbit-light-liked.png) | ![](screenshots/now-playing-menu/orbit-light-library.png) | ![](screenshots/now-playing-menu/orbit-light-behaviour.png) |
| Dark | ![](screenshots/now-playing-menu/orbit-dark-menu.png) | ![](screenshots/now-playing-menu/orbit-dark-like.png) | ![](screenshots/now-playing-menu/orbit-dark-liked.png) | ![](screenshots/now-playing-menu/orbit-dark-library.png) | ![](screenshots/now-playing-menu/orbit-dark-behaviour.png) |

### A volume for each section (B1-T75)

Music, podcasts, the Daily Briefing and Sounds each have a volume: the speed's kinds (`quaver_speed_kind_of()`), in
`global_status.quaver_volume[]` (`music volume:`, `podcast volume:`, `briefing volume:`, `sounds volume:` in
`.resume.cfg`). `apps/quaver_volume.c`.

- **No hook in the callers.** The wheel, buttons, menus, screens and accessories all set `global_status.volume`, and
  still do. It's the volume of the kind playing, or played last. The module remembers the value it last put there; a
  different one, at the next action update, before a change of kind or before a save, is the user's, for that kind.
- **First run.** The settings' default is *unset* (`QUAVER_VOLUME_UNSET`), which takes the volume there is. The same
  after *Reset Settings*. At boot the kind that played last (`speed podcast:`) is put.
- **The limit isn't a change.** The saved volume is the one asked for, and `sound_set_volume()` holds the one put to
  Volume Limit or Kids Mode's cap. A value brought down to a limit lowered since isn't taken as the user's. When the
  limit changes (`quaver_volume_limit_changed()`, or the tick sees it), the kind's own volume is put again within it.
- **Temporary volumes.** Sounds' fade holds the module off (`quaver_volume_hold()`); ending it puts Sounds' own volume
  back, unless another kind has taken over, which ends the hold. The volume buttons in the fade do change Sounds'
  volume. An accessory's mute leaves `global_status.volume` alone, and a change of kind while muted stays muted. While
  the player is a USB sound card nothing is kept, and the kind's volume comes back after.
- **When it changes.** Speed is applied before a track is decoded; volume acts on what's heard, so the old track must be
  gone first. From quaver.c's existing handlers (no new event slot, as for speed):
  - `START_PLAYBACK`, from stopped: the kind of the playlist's track. The briefing's next tracks start this way.
  - `TRACK_FINISH` of a pick: stock drops the old track's queued audio (up to 2 s) just after this event. It's dropped
    here, then 50 ms for what the mixer has already taken (12 ms on the H2, 46 ms in the simulator), then the volume.
    So a crossfade doesn't cross from one kind to another on a pick.
  - `TRACK_FINISH` of Next / Prev: the playlist hasn't moved yet, so the new track isn't known. If a track next to this
    one is of another kind, the quietest of their volumes stands in until the tick sees the new track playing: the
    playlist's current track and the one shown are the same only once the skip is done.
  - `TRACK_FINISH` of an automatic change, only in a playlist that mixes kinds: sent as the new track starts. Its kind
    is looked up in the old one's last 10 s, so no card read delays it.
  - The tick puts right anything these missed.

Simulator, SDL `disk` audio driver, a tone of its own for each kind (1, 2, 3, 4 kHz) and volumes -20, -35, -12 and
-45 dB. Each 5 ms of the recording was checked for its tone and level: "too loud" is over 3 dB above that kind's own.

| Change | Result |
|---|---|
| 36 picks among the four, some after a stop | 0 too loud (without the 50 ms: about 20 ms of the old track at the new volume) |
| Next / Prev in a playlist of all four, single and in quick bursts | 0 too loud |
| The briefing, then `briefing-next.m3u8`: an episode; a song with `#QUAVER-KIND:podcast` | 0 too loud; both at the podcast volume |
| Automatic, music → podcast and briefing → podcast in one playlist | the first 20–75 ms at the old volume, varying from run to run (the simulator's output goes in 23 ms blocks, the H2's in 6 ms ones; not measured there) |
| Sounds' fade: switched, stopped, changed, turned off in the middle, and to its end | Sounds' own volume every time after |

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
- **Line: full screen, a segmented bar** (B1-T29), the look of Line's Now Playing progress bar (`segon.bmp` /
  `segoff.bmp`), the same geometry: 20 segments, 10 × 10 px, 4 px apart (14 px pitch), corner
  radius 2.5, 276 px wide from x 22, top at y 172. Filled segments are the accent, empty ones Line's divider colour
  (`#DADAD4` light, `#2C2C2F` dark), filled by the place on the ladder (step × 20 / 61, at least
  one for 30s). Above the bar, centred: the time with its digits in `64-Inter-SemiBold-Digits` (Now Playing's big time) and
  its units in `23-Inter-SemiBold` (Line's title font), baseline y 132, then *SLEEP TIMER* in `13-Inter-MediumCaps`.
  The geometry and colours are `QUAVER_LINE_*` in `apps/quaver.h` (shared with the USB screen since B1-T36).
- **Fonts: nothing is loaded when the picker opens** (B1-T31). It takes fonts that are already in memory, found by
  path with `font_filename_matches_loaded_id()`. That means no file access, no allocation and no reference taken:
  - Every font it uses is one of the theme's own skin fonts (`%Fl`), loaded with the theme. Orbit uses its
    `.wps`/`.sbs` 58 px digits, 23 px Display SemiBold and JetBrains Mono. Line uses its `.wps`
    `64-Inter-SemiBold-Digits` and `23-Inter-SemiBold` (since B1-T28's player) and its `.sbs`
    `13-Inter-MediumCaps`. So it costs no memory and no handle.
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
  screen's. Each step clears the screen under the status bar and redraws the ticks or
  segments, each in its own small box, and the text.
- **Status bar:** off while the picker shows (`viewportmanager_theme_enable(false)`), so it stays as it was when the
  picker opened (the clock doesn't tick). Orbit's list is drawn by the status-bar skin, and its next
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

Line Dark, the buttons: 45min, OK (the row), reopened at 45min, turned to 1h, BACK (still 45min), then hold OK (Off):

![](screenshots/sleep-timer/line-dark-buttons.png)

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
| held | check mark | Synced | *Safe to unplug. Briefing at 05:30*; *Battery care: holding at 80%* while it holds (DB-T09) |
| error | ! | Sync stopped | The companion's message (its short cause), up to three lines |
| planning, syncing; kind firmware | plug | Updating firmware | The step: the title without its *Updating firmware:* (*Copying 412 of 980 files*), else *Getting ready…*; the progress from 0 % |
| done; kind firmware | check mark | Firmware installed | As a sync's: *Eject on your computer, then unplug* or *Safe to unplug*; the companion's message (*Reboot when asked (firmware 0.3.0)*) |
| error; kind firmware | ! | Update failed | The companion's message (*Firmware not installed: …*) |

The automatic update before a sync (B1-T56), left to right: the check (a sync's block: *Syncing*), the download and
the copy (*Updating firmware* and the step), the same block on firmware from before the block's kind (B1-T53: it
heads every block *Syncing*, so the title says *Updating firmware:* before the step, and firmware that knows the
kind drops it), then the sync proper (*Syncing*). Line light and dark, Orbit light and dark:

![The USB screen during an automatic update](screenshots/usb-auto-update.png)

- **Ejected** (UTL-T17). `quaver_usb_msc_ejected()` in `firmware/usbstack/usb_storage.c` (a `QUAVER` block) is true
  once the host has ejected the card (SCSI START STOP UNIT with eject). The companion ejects it after a sync by default
  (*Eject when done*), so *Sync complete* usually ends on *Safe to unplug*. The sim fakes it with
  `/.quaver/usb-sim-ejected`.
- **Stale.** Planning and syncing show as *Connected* again when `seq` hasn't changed for 30 s (the companion
  stopped without saying so). Done and error stay until unplug or a new sync.
- **Firmware installs** (B1-T53). `quaver install`, the TUI's Updates and the automatic update before a sync write
  the block's byte 276, *kind*, as 1: the progress is a firmware install's, and the title is its step (*Downloading
  7 of 18 MB*, *Checking the download*, *Extracting*, *Copying 412 of 980 files*, *Verifying 412 of 980 files*). It
  draws as a sync does in each theme, with its own headings. The install runs on the firmware the player has, so a
  player from before B1-T53 reads the kind as zero and shows the same block as *Syncing*, with the step and the
  bar. The block's file counts stay 0 for an install: the step says them. A sync paused for an install stops
  writing the block until it carries on, so the installer's progress isn't overwritten. The headings' glyphs are
  cached when the screen starts, as the others are: the fonts can't be read while the computer has the card.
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

- **Line** (B1-T36: laid out like [Line Now Playing](#line-now-playing), screen coordinates):
  - **Art:** the accent tile at 16, 34, 78 × 78 with corner radius 7, as Now Playing's art, anti-aliased; the
    glyph in its ink (the text-on-accent colour).
  - **Text** at x 106, where Now Playing's title, artist and album are: the heading in `23-Inter-SemiBold` (text
    colour) at y 34; the line under it in `17-Inter` at y 64 (up to two lines when done, three for an error); the
    files or the companion's note in `15-Inter` at y 86 (or one line further down). Both in Line's secondary colour
    (`#66665F` / `#9A9A94`).
  - **The percentage** while planning, syncing or paused: the number in Now Playing's big time digits
    (`64-Inter-SemiBold-Digits`, text colour) at 16, 116 and "%" after it in `25-Inter-SemiBold` (secondary), on the
    same baseline, as the length follows the time. Not when done: the check mark and the full bar say it.
  - **The progress:** Now Playing's 20 segments at y 192 (10 × 10 px, radius 2.5, 4 px apart, 276 px from x 22),
    filled in the accent, the rest in Line's divider colour (`#DADAD4` / `#2C2C2F`). The segment the sync is in fills
    partly, as `%pb` does on Now Playing. Paused: filled in the secondary colour. The geometry and the two colours
    are `QUAVER_LINE_*` in `apps/quaver.h`, shared with the Line sleep timer picker.
  - Before B1-T36: a square-cornered 92 px tile, the UI font under the heading, and a 3 px bar with the percentage
    under it in small text.
  - The header above (clock, battery) is the theme's status bar, as on every screen. It has no title on this
    screen: Now Playing's "NOW PLAYING · 3/12" is its own skin header, and the `.sbs` isn't changed here.
- **Orbit:** Now Playing's ring. The track is the divider colour, the progress is an accent arc clockwise from 12 with
  round ends and the white knob at its head. The art sits in a tinted tile inside the ring, and the text is centred
  and fitted to the ring's width at each line. Done: the whole ring in the accent.

Fonts: the heading is `23-Inter-SemiBold`, the small text `15-Inter`; Line also uses `17-Inter`,
`64-Inter-SemiBold-Digits` and `25-Inter-SemiBold` (B1-T36), which its skins have loaded already, so `font_load()`
only counts them again (the same font ids, no new memory; checked in the sim); Orbit's other text is the UI font.
They're loaded before USB and unloaded as soon as it ends, before `gui_usb_screen_run()` restores the
settings and reloads the playlist, so they don't add to that memory peak. The screen's other buffers are static (512
bytes for the sector and 2.5 KB for the shapes), and it allocates nothing during or after USB. While USB runs the font files are closed, so only cached
glyphs draw. Before USB the screen caches printable ASCII, the Latin-1 letters and `– — … ‘ ’ “ ” · •` (in the
big digits only `0`–`9`, and `%` in the length's font). A title in
another script can show missing glyphs.

### The status block (contract with the companion, B1-T16)

`/.quaver/usb-status.bin`, exactly 4096 bytes. The first 512 bytes, little-endian, then zeros:

| Offset | Type | Field |
|---|---|---|
| 0 | char[4] | magic `QVUS` |
| 4 | u8 | version, 1 |
| 5 | u8 | state: 0 none, 1 planning, 2 syncing, 3 paused, 4 done, 5 error, 6 held (DB-T07) |
| 6 | u16 | percent × 100 (0..10000; more reads as 10000) |
| 8 | u32 | seq, a new value every write (the companion continues from the block's old seq + 1) |
| 12 | u32 | files done |
| 16 | u32 | files total |
| 20 | u64 | bytes done |
| 28 | u64 | bytes total |
| 36 | char[120] | title, UTF-8, NUL-padded (the companion writes at most 119 bytes, cut on a character) |
| 156 | char[120] | message, UTF-8, NUL-padded |
| 276 | u8 | kind: 0 a sync, 1 a firmware install (B1-T53) |
| 280 | u32 | seconds from this write to the next scheduled briefing (DB-T09): 0 doesn't say (the player keeps what it knew), 0xFFFFFFFF none, or over 30 days: none. See [Battery care](#battery-care-db-t09) |

A block with another magic, another version or a state over 6 counts as no block (*Connected*).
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

**Held** (DB-T07). A sync with a scheduled briefing due leaves the card unmounted but not ejected, so the computer can
take it again at the time. It's safe to unplug, so the screen says so without waiting for the eject. The time is read
from the block's message (it starts *Briefing at 05:30*), as the computer wrote it, so the player's clock doesn't matter. Like
*done* it doesn't go stale, and it doesn't keep the screen on. Firmware from before this shows *Connected*.

**Battery care** (DB-T09). While it holds the charge, *Battery care: holding at 80%* (Orbit: *holding at 80%*) is the small line: under
*Connected*, and under *Sync complete* once the companion's own message has had a minute. Never during a sync, and not
in place of an error.

### Screenshots

Every state in every theme and mode (sim; the song, message and numbers come from a test block). Line's were retaken
for B1-T36, Orbit's are unchanged (Orbit didn't change: the sim draws the same pixels under the status bar before
and after).

| | Line Dark | Line Light | Line Dark, green | Line Light, violet |
|---|---|---|---|---|
| Connected | ![](screenshots/usb-screen/line-dark-1-connected.png) | ![](screenshots/usb-screen/line-light-1-connected.png) | ![](screenshots/usb-screen/line-dark-green-1-connected.png) | ![](screenshots/usb-screen/line-light-violet-1-connected.png) |
| Transferring | ![](screenshots/usb-screen/line-dark-2-transferring.png) | ![](screenshots/usb-screen/line-light-2-transferring.png) | ![](screenshots/usb-screen/line-dark-green-2-transferring.png) | ![](screenshots/usb-screen/line-light-violet-2-transferring.png) |
| Planning | ![](screenshots/usb-screen/line-dark-3-planning.png) | ![](screenshots/usb-screen/line-light-3-planning.png) | ![](screenshots/usb-screen/line-dark-green-3-planning.png) | ![](screenshots/usb-screen/line-light-violet-3-planning.png) |
| Syncing (40%) | ![](screenshots/usb-screen/line-dark-3-syncing.png) | ![](screenshots/usb-screen/line-light-3-syncing.png) | ![](screenshots/usb-screen/line-dark-green-3-syncing.png) | ![](screenshots/usb-screen/line-light-violet-3-syncing.png) |
| Syncing (97.5%, a long title) | ![](screenshots/usb-screen/line-dark-3-syncing-late.png) | ![](screenshots/usb-screen/line-light-3-syncing-late.png) | ![](screenshots/usb-screen/line-dark-green-3-syncing-late.png) | ![](screenshots/usb-screen/line-light-violet-3-syncing-late.png) |
| Paused | ![](screenshots/usb-screen/line-dark-4-paused.png) | ![](screenshots/usb-screen/line-light-4-paused.png) | ![](screenshots/usb-screen/line-dark-green-4-paused.png) | ![](screenshots/usb-screen/line-light-violet-4-paused.png) |
| Done, not ejected | ![](screenshots/usb-screen/line-dark-5-done.png) | ![](screenshots/usb-screen/line-light-5-done.png) | ![](screenshots/usb-screen/line-dark-green-5-done.png) | ![](screenshots/usb-screen/line-light-violet-5-done.png) |
| Done, ejected | ![](screenshots/usb-screen/line-dark-5-done-ejected.png) | ![](screenshots/usb-screen/line-light-5-done-ejected.png) | ![](screenshots/usb-screen/line-dark-green-5-done-ejected.png) | ![](screenshots/usb-screen/line-light-violet-5-done-ejected.png) |
| Error | ![](screenshots/usb-screen/line-dark-6-error.png) | ![](screenshots/usb-screen/line-light-6-error.png) | ![](screenshots/usb-screen/line-dark-green-6-error.png) | ![](screenshots/usb-screen/line-light-violet-6-error.png) |
| Ejected | ![](screenshots/usb-screen/line-dark-7-ejected.png) | ![](screenshots/usb-screen/line-light-7-ejected.png) | ![](screenshots/usb-screen/line-dark-green-7-ejected.png) | ![](screenshots/usb-screen/line-light-violet-7-ejected.png) |

| | Orbit Light | Orbit Dark | Orbit Dark Red |
|---|---|---|---|
| Connected | ![](screenshots/usb-screen/orbit-light-1-connected.png) | ![](screenshots/usb-screen/orbit-dark-1-connected.png) | ![](screenshots/usb-screen/orbit-dark-red-1-connected.png) |
| Transferring | ![](screenshots/usb-screen/orbit-light-2-transferring.png) | ![](screenshots/usb-screen/orbit-dark-2-transferring.png) | ![](screenshots/usb-screen/orbit-dark-red-2-transferring.png) |
| Syncing (40%) | ![](screenshots/usb-screen/orbit-light-3-syncing.png) | ![](screenshots/usb-screen/orbit-dark-3-syncing.png) | ![](screenshots/usb-screen/orbit-dark-red-3-syncing.png) |
| Paused | ![](screenshots/usb-screen/orbit-light-4-paused.png) | ![](screenshots/usb-screen/orbit-dark-4-paused.png) | ![](screenshots/usb-screen/orbit-dark-red-4-paused.png) |
| Done, not ejected | ![](screenshots/usb-screen/orbit-light-5-done.png) | ![](screenshots/usb-screen/orbit-dark-5-done.png) | ![](screenshots/usb-screen/orbit-dark-red-5-done.png) |
| Done, ejected | ![](screenshots/usb-screen/orbit-light-5-done-ejected.png) | ![](screenshots/usb-screen/orbit-dark-5-done-ejected.png) |  |
| Ejected | ![](screenshots/usb-screen/orbit-light-7-ejected.png) | ![](screenshots/usb-screen/orbit-dark-7-ejected.png) |  |
| Error | ![](screenshots/usb-screen/orbit-light-6-error.png) | ![](screenshots/usb-screen/orbit-dark-6-error.png) | ![](screenshots/usb-screen/orbit-dark-red-6-error.png) |

### The connect: every thread acknowledges (B-T22)

The computer gets the card only once every thread whose queue is in USB's broadcast list (`queue_init(&q, true)`)
has acknowledged `SYS_USB_CONNECTED` (`firmware/usb.c`). On the player that wait has no time limit, and pulling the
cable out and back in doesn't clear it: a thread that never acks keeps the card from the computer until a reboot.
The UI's ack comes last, after `system_flush()` (`apps/misc.c`: Kids Mode's time, then Bluetooth's suspend) and
`quaver_usb_screen_enter()`.

**The bug.** The beta's Mac was slow to see the player, and sometimes didn't until a reboot. Three Quaver threads
put their queues in the list and never acked:

- **The mix thread** (`apps/quaver_mix.c`, SM-T01). It starts with the first mix and runs until the player is off,
  so once any mix had played, no USB connect completed.
- **Bluetooth's device manager** (`apps/quaver_bt_devices.c`, B-T07), whenever Bluetooth was on. Its suspend then
  stopped the thread and deleted the queue, but USB had already counted it.
- **The simulator's GAP stand-in** (`apps/quaver_bt_fakegap.c`), the same.

Neither the mix nor Bluetooth is on the stable branch, which is why only the beta had it.

**The fix.**

- **The mix thread** ends the mix and closes its layers' files, then acks and waits for the disconnect
  (`usb_wait_for_disconnect()`), as Rockbox's own threads do. Its files are closed before the card is the computer's.
- **The device manager and the GAP stand-in** ack at once. Bluetooth's suspend stops them before the UI's own ack,
  so they touch no file once the computer has the card.
- **A queue being deleted** answers any connect still in it (`quaver_usb_ack_left()`, `apps/quaver_usb.c`), for a
  connect that arrives just behind the stop.

**Bluetooth's off stays before the UI's ack.** Bluedroid's disable flushes its config to the card
(`btc_config_shut_down()` → `lib/bluedroid/port/nvs.c`), so it must finish while the card is still the player's. B-T21
made it fast: links close before A2DP, and any left are dropped before the disable, waiting at most 1 s.

**Measured** in the simulator with `/.quaver/usb-test.txt` (TESTING.md), 20 plugs each. *Every ack* is from the plug
to the sim's "All threads have acknowledged the connect":

| | Stable | Beta before | Beta after (with B-T21) |
|---|---|---|---|
| Bluetooth off | 20 of 20, 22 ms | 20 of 20, 23 ms | 20 of 20, 25 ms |
| A mix playing | (no mixes) | **0 of 20** | 20 of 20, 36 ms (the first 367 ms: playback stops) |
| Bluetooth on, idle | (no Bluetooth) | **0 of 20**; the UI's ack after 265 ms | 20 of 20, 294 ms |
| Bluetooth on, headphones connected | (no Bluetooth) | **0 of 20**; the UI's ack after 5.07 s | 20 of 20, 319 ms |

The sim gives up on missing acks after 5 s, at the next plug; the player never does. That's why the sim still
reached its USB screen while the player didn't. With Bluetooth on, the few hundred ms left is its off, before the
UI's ack.

## Battery care (DB-T09)

`apps/quaver_battery.c`. *Settings → Behaviour → Battery Care → Charge Limit* (`battery care`: off, 60, 70, 80, 90;
off by default) stops charging at the limit while the player is plugged in, and starts again 5% under it.

**Not measured on a player yet.** That the bit stops charging, how far the reading drops once it does, and whether the
bit outlives a power off all come from documentation and other drivers, or are unknown. The device checklist has the
test.

**How.** Stock can only lower the charge current (to 100 mA), so this writes the PMU's charger-enable bit with
`i2c_reg_setbit1()`, by `eros_qn_pmu_type`, and reads it back:

| PMU | Register | Bit | Source |
|---|---|---|---|
| AXP192 | 0x33 (`AXP192_REG_CHARGECONTROL1`) | 7 | Linux `AXP20X_CHRG_CTRL1_ENABLE` |
| AXP2101 | 0x18 (`AXP2101_REG_PERIPHERALCTRL`) | 1 | XPowersLib `disableCellbatteryCharge()` |

Nothing in `firmware/` changes. Stock's current setting writes only the low four bits of its register, so the two don't
undo each other. Any other PMU is never written.

**Charging is turned back on**, at once and whatever the limit says:
- at every boot (`quaver_battery_boot()`, as the boot screen draws, before the settings load), with the setting on or
  off. Whether the bit outlives a restart is unknown, so it's taken that it does;
- when the cable is pulled, when USB mode ends, when the setting is turned off, and at power off and reboot;
- under 30% or 3600 mV, or when the reading is missing or makes no sense (under 3000 or over 4400 mV);
- when the PMU doesn't take the bit, or still charges with it off: it gives up until the next unplug.

It keeps holding through USB mode. When USB mode ends with the player still plugged in, it charges for 10 minutes before
it can pause again.

**What can go wrong.** If the player crashes or its battery is cut while holding, and the bit does outlive that, it
doesn't charge until Quaver boots once. Holding doesn't discharge the battery: a player plugged in at 95% stays near
95%.

**The rules** (`qvbc_step()`). Most readings come from the battery's voltage, which is higher while it charges, so a
reading taken then isn't trusted:

| State | Charger | Goes to |
|---|---|---|
| Charging | on | *Paused* at the limit, if the last switch was 10 minutes ago or more (at once when just plugged in) |
| Paused to measure | off | After 10 minutes: *Holding* if it still reads within 2% of the limit, else *Charging* |
| Holding | off | *Charging* at 5% under the limit |

So there are at least 10 minutes between two switches, unless one of the reasons above turns charging on. Near the
limit a charge is at least 10 minutes, about 6% at 450 mA, so the battery can go that far over it.

**Before the briefing** the limit lifts, so the player is full when you take it: 90 minutes before, for 80% and 90%;
120 for 70% and 150 for 60%, which have further to go. It comes back an hour after the briefing's time, unless a new
time came. The time is the status block's field at 280, in seconds from the write, so the player's clock doesn't
matter. The companion fills it in from `usbstatus.NextBriefing`, which `briefingOnCard()` sets to DB-T07's schedule as the
program starts. The player only learns it when a sync writes the block, and forgets it when it restarts.

**The thread.** It runs only while the setting is on, looks every 5 s (every second while the charger is off), and
answers USB's broadcast as every thread with a queue must. It never touches the card while the computer has it.

**Status and log.** *Battery Care → Status* is a live readout: the state, the charger bit as the PMU has it, the charge
current, the battery's mV and %, the PMU, the discharge current and the next briefing. The AXP2101 can't measure
current (*not measured*). It can be read on a wall charger, or with *USB Mode* on charging only; the USB screen covers
it otherwise. `/.quaver/battery-care.log` has each change with its reason, and a reading every 15 minutes while plugged
in. It becomes `battery-care.old.log` past 16 KB. Lines from USB mode wait in memory (64 at most) until it ends.

**Tests.** `tools/quaver-battery-test/run.sh` runs the rules on the host, over made-up nights: each limit, readings up
to 15% high while charging, some drain. In the sim, `/.quaver/battery-sim` is the battery (`PLUGGED LEVEL MILLIVOLTS`,
such as `1 90 4020`), and the 10 minutes are 10 seconds. `tools/quaver-usb-block.py`'s last argument is the seconds to
the next briefing.

## Settings → Bluetooth (B-T02)

The screen for Bluetooth, ready for when the stack is (docs/quaver/BLUETOOTH.md). It's built only with the compile-time
flag `QUAVER_BLUETOOTH`, passed in `EXTRA_DEFINES` (the convention for all Bluetooth work). Normal builds and betas
don't have it, so no page does nothing; theirs differ only by one unused string, `LANG_QUAVER_BLUETOOTH`, since
english.lang can't be switched by a flag.

**Settings:** a *Bluetooth* row between Sound and About (`apps/menus/main_menu.c`, one `MENUITEM_FUNCTION_DYNTEXT`).
It reads *Bluetooth: Off*, *On*, or *Connected to <name>* (`quaver_bt_menu_text()`).

**The screen** (`apps/quaver_bt_ui.c`) is a Line list (a simplelist), refreshed four times a second:

| Row | OK | Hold OK |
|---|---|---|
| *Bluetooth: Off / On* (selected on open; *Turning on…* between) | Turns it on or off | |
| *Uses more battery while on* (off only; a note the wheel skips) | | |
| MY DEVICES (a heading the wheel skips) | | |
| *AirPods Pro: Connected / Not connected / Connecting… / Disconnecting…* | Connects or disconnects | *Forget AirPods Pro?* (yes/no). B1-T83's faint mark shows it |
| *None yet* (no remembered device; a note) | | |
| OTHER DEVICES · SEARCHING… (a heading; the dots move while it searches) | | |
| *JBL Flip 5* (found; *Pairing…* while it pairs) | Pairs, then connects | |
| *None found* (a note), *Search again* (once a search has ended) | Searches again | |

- **Off by default:** it uses more battery. On or off is the setting `bluetooth` (`global_settings.quaver_bluetooth`,
  `OFFON_SETTING`, also only in the flagged build), saved as it's switched.
- **The search** runs while the screen shows and Bluetooth is on, including when it's turned on there. It stops when
  the screen closes.
- **Pairing:** numeric comparison asks *Does JBL Flip 5 show 482 913?* on Quaver's yes/no panel (B1-T80), with the
  six digits in two threes as phones show them. Yes pairs and connects; No leaves it unpaired.
- **Messages:** a toast for *Connected to …* and *Disconnected from …*. *Couldn't connect to …* is a panel, because
  B1-T79's message styling treats it as an error. It's only for a connection the user asked for (B-T07): an automatic
  reconnect that gives up says nothing more, since its *Disconnected* already showed, and the player stays
  connectable for the headphones to come back.
- **The selection** stays on its device as rows come and go: from Other devices to My devices after pairing, and back
  after Forget. If its row is gone, it moves to the nearest row that can be selected.
- **BACK** leaves; hold BACK opens Now Playing; hold MENU goes Home; USB closes it, as in other lists.

**The API** (`quaver.h`, under `QUAVER_BLUETOOTH`), so the stack can come in behind the screen unchanged:
- **The stack's side:** `quaver_bt_power()` (also sets and saves the setting) and `quaver_bt_power_state()`,
  `quaver_bt_devices()` (remembered ones first, then those found; `struct quaver_bt_device`: address, name, paired,
  link), `quaver_bt_search()` and `quaver_bt_searching()`, and `quaver_bt_connect()`, `disconnect()`, `forget()`,
  `pair()`, `confirm()` by address. Results come back as events and through the devices' links.
- **The UI's side:** `quaver_bt_post()` takes an event from any thread (a queue of eight): changed, connected,
  disconnected, failed, or a numeric comparison with its passkey. The screen shows them while it's open.
- **Until the stack:** with `QUAVER_BT_STACK` undefined, `quaver_bt_ui.c` has a fake of the stack's side for the
  simulator. Two remembered devices: *AirPods Pro* connects and *Car Audio*'s connection fails. A 12 s search finds
  *JBL Flip 5*, *Sony WH-1000XM4* and *Bose SoundLink* one after another. Pairing compares 482 913. One device
  connects at a time. Turning on takes 1.2 s.
- **The real stack side** is B-T07's device manager, `apps/quaver_bt_devices.c` (pairing, remembered devices, the
  reconnect policy: BLUETOOTH.md, *B-T07*), with on and off in Pam's `apps/quaver_bt.c`. `quaver.h` defines
  `QUAVER_BT_STACK` with the Bluedroid port on the player, or with `QUAVER_BT_SIM_STACK` in the simulator (a simulated
  stack behind the real manager), and the fake drops out.
- **Off at shutdown and USB** (B-T21): links closed before A2DP, any left dropped before the stack's disable, so
  shutdown with headphones connected takes as long as with Bluetooth off. BLUETOOTH.md's lifecycle, *Off*.
- **Off without a panic** (B-T23): the controller is quiet before the stack is torn down, and a Bluedroid thread
  that doesn't end keeps its memory. BLUETOOTH.md's lifecycle, *Off*; the sim's `toggle <n> chatter` test (TESTING.md).

**Follow-ups, with the task that ships the stack:**
- the companion's settings mirror (`companion/internal/devsettings`) gets `bluetooth` once the setting is in every
  build; until then the flag-only setting would fail its check against the firmware's list, and a companion toggle
  would do nothing;
- messages while the screen is closed (a toast when headphones reconnect from anywhere); the queue is ready for it,
  but only the screen takes events now;
- turning the stack on at boot when the setting is on.

**Checked in the simulator** (`build-sim-bt`, the sim build with `-DQUAVER_BLUETOOTH` added to `EXTRA_DEFINES`):
- the row sits between Sound and About; off by default; the setting persisted across a restart (*Bluetooth: On*);
- every state below, in dark and light. Pairing JBL Flip 5 moved it to My devices and connected it; connecting AirPods
  Pro disconnected JBL first; Car Audio's failure showed its panel; Forget with Yes moved Car Audio to Other devices
  (light, `screenshots/bluetooth/line-light-forgotten.png`);
- the normal build (no flag) has no Bluetooth code at all (`quaver_bt_ui.o` isn't built).

| State | Line Dark | Line Light |
|---|---|---|
| Settings' row, off | ![](screenshots/bluetooth/line-dark-settings-off.png) | ![](screenshots/bluetooth/line-light-settings-off.png) |
| Off | ![](screenshots/bluetooth/line-dark-off.png) | ![](screenshots/bluetooth/line-light-off.png) |
| Turning on | ![](screenshots/bluetooth/line-dark-turning-on.png) | ![](screenshots/bluetooth/line-light-turning-on.png) |
| On, searching | ![](screenshots/bluetooth/line-dark-searching.png) | ![](screenshots/bluetooth/line-light-searching.png) |
| Pairing | ![](screenshots/bluetooth/line-dark-pairing.png) | ![](screenshots/bluetooth/line-light-pairing.png) |
| Numeric comparison | ![](screenshots/bluetooth/line-dark-pair-confirm.png) | ![](screenshots/bluetooth/line-light-pair-confirm.png) |
| Connected (toast) | ![](screenshots/bluetooth/line-dark-toast-connected.png) | ![](screenshots/bluetooth/line-light-toast-connected.png) |
| Connected | ![](screenshots/bluetooth/line-dark-connected.png) | ![](screenshots/bluetooth/line-light-connected.png) |
| Connecting | ![](screenshots/bluetooth/line-dark-connecting.png) | ![](screenshots/bluetooth/line-light-connecting.png) |
| Couldn't connect (panel) | ![](screenshots/bluetooth/line-dark-toast-failed.png) | ![](screenshots/bluetooth/line-light-toast-failed.png) |
| Hold OK: Forget | ![](screenshots/bluetooth/line-dark-forget.png) | ![](screenshots/bluetooth/line-light-forget.png) |
| Settings' row, connected | ![](screenshots/bluetooth/line-dark-settings-connected.png) | ![](screenshots/bluetooth/line-light-settings-connected.png) |
| Disconnected (toast) | ![](screenshots/bluetooth/line-dark-toast-disconnected.png) | ![](screenshots/bluetooth/line-light-toast-disconnected.png) |

## Bluetooth: headphone controls (B-T08)

The AVRCP target, in `apps/quaver_bt_avrcp.c`, built only with `QUAVER_BLUETOOTH`: the headphones' buttons into
playback, absolute volume, and what plays for the headphones' display. It sits behind a small interface of its own
(`quaver.h`, "B-T08"), so the Bluedroid binding (Jim's stack, B-T03) is a thin layer that calls it.

**Buttons** (AVRCP passthrough; a press acts, its release doesn't):

| Headphones | Quaver |
|---|---|
| Play | Resumes when paused; starts what Home would resume when stopped. Nothing while playing: headphones send Play as they connect, some twice |
| Pause, Stop | Pause (Stop too: Quaver keeps the place) |
| Next | As Now Playing's: the next chapter of an episode with chapters, else the next track |
| Prev | As Now Playing's: the chapter's start or the one before; else the track's start after 3 s, the previous track before |
| Fast-forward, Rewind | 10 s on or back a press; past the end, the next track |
| Volume up, down | The player's volume a step, for headphones without absolute volume |

The binding calls `quaver_bt_avrcp_key()` from the stack's thread. It queues (16 at most), and one `SYS_QUAVER_BT` on
the button queue has the UI thread act in whatever screen is open (`default_event_handler()`, as `SYS_QUAVER_KIDS`).
Next and Prev need the UI thread: chapters are read there. If a screen loses the event (one that doesn't call
`default_event_handler()`), the next command posts it again after a second.

**Absolute volume:** when the headphones support it (they registered for its notification) and the stream goes to
them, the player's volume is theirs.
- **Mapping:** the player's volume steps map linearly onto AVRCP's 0–127, minimum to 0 and maximum to 127.
- **The player's buttons** set the headphones' volume. `setvol()` calls `quaver_bt_on_volume()` (apps/misc.c, next to
  `iap_on_volume()`).
- **The headphones' own buttons** set the player's volume, and Now Playing shows it. A change heard from the
  headphones isn't sent back to them.
- **The Bluetooth sink** plays at unity while the headphones have the volume, so the sound isn't turned down twice.
  It's told with B-T04's `pcm_bt_set_absvol()` (firmware can't call into apps), then `setvol()` runs again.
  `quaver_bt_absvol_active()` says the same for apps.
- **When the stream starts,** the headphones take the player's volume. When it stops, or the headphones go, it's the
  sink's software volume again.
- **Without absolute volume,** it's the software volume, as now.

**What plays:** `quaver_bt_avrcp_now()` gives the status, the position and length, the track in the playlist, and the
title (else the file's name), artist and album. `quaver_bt_avrcp_poll()`, from the stack's timer, notifies the
headphones when the status or the track changes (playback's track-change event; the status by comparison).

**Checked in the simulator** (`build-sim-bt`), with a stand-in for the stack: a thread in the binding's place, started
as the fake Bluetooth comes on. It reads commands from `/.quaver/bt-sim-avrcp`: `play`, `pause`, `stop`, `next`,
`prev`, `ffwd`, `rew`, `volup`, `voldown`, `absvol N`, `peer absvol on|off`, `stream on|off` and `now`. It logs what
would go to the headphones in `/.quaver/bt-sim.log`. Results, playing *Static* (track 1 of 10):
- **Pause and Play:** paused and resumed, notifying *paused* and *playing*.
- **Next:** track 2, notified with its title and artist.
- **Prev:** 5 s in, the track's start; Prev again at once, track 1.
- **Fast-forward and Rewind:** 10 s on, then back.
- **Volume up and down:** a step each.
- **Absolute volume:**
  - With the headphones taking it and the stream on, they were sent 120 (the player at −6 dB of −74 to −2).
  - Heard 64 set the player to −38.
  - The player's VOL+ and VOL− sent 67 and 64, and nothing was echoed back.
  - Heard 127 and 0 gave the maximum and minimum.
  - With the stream off, a heard volume was ignored and the software volume was back. Stream on again sent 92 for
    −22.

## Bluetooth: A2DP audio (B-T08)

The glue between the Bluetooth sink (B-T04, `firmware/pcm_sink_bt.c`, the mixer's output paced by a microsecond clock)
and the stack's A2DP data path (B-T03): `apps/quaver_bt_a2dp.c`, built only with `QUAVER_BLUETOOTH`. Like the AVRCP
side, it has a small interface (`quaver.h`, "A2DP source, the glue") for the Bluedroid binding to call.

**The ring.** The sink's encoder hook writes 16-bit stereo at 44.1 kHz into a ring (8192 frames, 186 ms), and the
stack's media task reads it out (`quaver_bt_a2dp_read()`), to SBC-encode.
- **Pacing:** the hook's `room()` is the ring's free space up to 150 ms, so the link paces the mixer, and nothing is
  dropped when it holds up.
- **Priming:** reading waits until there's 75 ms in the ring, at the start and after the ring ran dry, so one gap
  gives the slack back instead of many.
- **A short read** is padded with silence and counted.

**Where the sound goes:**

| The stack says | Quaver does |
|---|---|
| A2DP opened (the headphones connected) | The sink becomes Bluetooth's: everything plays to them (`quaver_bt_route(true)`) |
| | Playback starts on the sink: asks the stream to start (AVDTP START). Until it has, the ring fills and the sink holds playback back |
| Stream started | The media task reads; absolute volume may take over (B-T08's AVRCP side) |
| | 3 s after playback stopped: asks the stream to suspend, so the headphones may sleep. Playing again starts it again |
| Stream suspended by the headphones while playing | Asks to start again |
| A2DP closed | Back to the socket |
| The link lost | `quaver_bt_disconnected()`: paused first (B-T04's policy), then the socket |

The route changes run in the UI thread, through the same `SYS_QUAVER_BT` as the buttons, since the stack's calls come
from its own thread and a switch waits for a pause's fade. `ops->start` and `ops->suspend` are called from the sink's
pacer, so the binding only posts them to the stack's thread.

**SBC** (44.1 kHz, joint stereo, 16 blocks, 8 subbands, loudness, bitpool up to 53 as negotiated) is the stack's:
ESP-IDF's A2DP source has its own SBC encoder (B-T03). It pulls PCM through its data callback on its own timer,
encodes, and sends. The glue only hands it PCM.

**`ops->start` and `ops->suspend`** are called from `quaver_bt_a2dp_poll()`, a thread, never from the sink's
interrupt. The sink's `started()` only sets flags. The poll asks within 200 ms of playback starting, and again each
second until the stream has started.

## Bluetooth: the binding (B-T08)

`apps/quaver_bt_av.c` puts the two sides above on ESP-IDF's public A2DP and AVRCP API (Bluedroid, `lib/bluedroid`,
B-T03).

| ESP-IDF | Quaver |
|---|---|
| A2DP connection: connected | `quaver_bt_a2dp_open()` (the sink to Bluetooth); `quaver_bt_devices_a2dp_state(addr, true)` (B-T07) |
| A2DP connection: disconnected (any reason) | `quaver_bt_a2dp_close(true)`: paused, then the socket; `quaver_bt_devices_a2dp_state(addr, false)` |
| A2DP audio: started / suspended | `quaver_bt_a2dp_started()` / `suspended()` |
| The data callback (`esp_a2d_source_register_data_callback`) | `quaver_bt_a2dp_read()`; the rest of the buffer is silence |
| `ops->start` / `suspend` | `esp_a2d_media_ctrl(START / SUSPEND)` |
| AVRCP target: passthrough | `quaver_bt_avrcp_key()`: play, pause, stop, forward, backward, fast-forward, rewind, volume up and down (the filter accepts these) |
| AVRCP target: register notification (play status, track) | INTERIM at once, from what plays; CHANGED when it changes (`quaver_bt_avrcp_poll()`), then the headphones register again |
| AVRCP controller: connected | `quaver_bt_avrcp_bind()`, then asks the headphones' notification capabilities |
| AVRCP controller: their capabilities | with VOLUME_CHANGE they take absolute volume (`quaver_bt_avrcp_absvol_peer(true)`, as ESP-IDF's own example decides), and it's registered for; without, `false` |
| AVRCP controller: their volume changed | `quaver_bt_avrcp_absvol()`, and registered again. ESP-IDF passes on only CHANGED, not the interim answer to registering, so the headphones start at the player's volume |
| `set_absvol` | `esp_avrc_ct_send_set_absolute_volume_cmd()` |

- **The device manager** (B-T07) calls `quaver_bt_a2dp_connect()` and `quaver_bt_a2dp_disconnect()`. It decides when
  to connect, so the binding never reconnects or retries itself. A connect or disconnect the stack refuses outright
  is reported to it as down at once.
- **"Connected"** for the user is A2DP up.
- **Track info:** titles aren't sent. ESP-IDF's target answers no GetElementAttributes, so the headphones get the
  play status and a "track changed" (a track is selected, or none) but not the title.
- **Up and down:** `quaver_bt_av_up()` after `quaver_bt_stack_on()` (ESP-IDF refuses the callbacks before Bluedroid is
  enabled) registers them, sets the target's filter and its notification capabilities, and starts a 200 ms timer
  (the glue's and the target's polls). `quaver_bt_av_down()` before `quaver_bt_stack_off()`. B-T04's
  `quaver_bt_power()` worker calls both: on, the stack, the binding, then the device manager
  (`quaver_bt_devices_start()`); off, the binding, the manager, then the stack. A connect or disconnect the manager
  asks for after the binding is down is reported to it as down at once.
- **Absolute volume** uses the AVRCP controller role, which B-T03's `quaver_bt_stack_on()` starts (`esp_avrc_ct_init()`
  before the target and A2DP). Headphones without it send volume up and down as passthrough (software volume).
- **Threads:** the callbacks run on Bluedroid's BTC thread and only call Quaver's any-thread functions, which queue.

**Checked in the simulator.** Nothing connects there (the fake controller answers init only), so the stand-in drives
the binding's callbacks with ESP-IDF's own event structures (`esp ...` lines). What would go to the stack is logged
instead (`esp > ...`), and the headphones accept a start 100 ms after it's asked:
- **Connect:** A2DP connected routed to Bluetooth, and told the device manager (as on disconnect).
- **Notifications:** registered status and track answered INTERIM *stopped* and *none*.
- **Absolute volume:**
  - With the controller connected and the capabilities including volume, the binding took them as a taker, sent them
    the player's volume (the stream had started), and registered for their changes.
  - Volume +1 on the player sent one step more; their change to 30 set the player to −56 dB, and was registered again.
  - Their own suspend and restart sent the player's volume again; disconnecting turned absolute volume off.
- **Buttons:** Forward went to the next track. Backward 4 s in restarted it.
- **Rate:** 44,099.9 to 44,100.0 Hz through the data callback.
- **The headphones' own suspend** while playing: started again.
- **Disconnect:** paused (CHANGED *paused*), back to the socket, and absolute volume off.
- **Headphones without VOLUME_CHANGE** (the controller reconnected with none): absolute volume off, the player's own.
- **Play just as the quiet stream suspends** (3 s after a pause): the suspend goes, the start follows, and the sink
  plays 13 ms of silence at the resume.
- **erosqnative:** builds and links with the flag (with B-T04's `dsp-util.h` include added locally).

**Checked in the simulator** (`build-sim-bt`), with the same stand-in as the buttons. `a2dp open` / `close` / `lost` /
`suspend` / `stats` / `file on|off` are commands in `/.quaver/bt-sim-avrcp`. The headphones' stand-in accepts a start
or a suspend after 100 ms. A reader thread in the media task's place reads what's due at 44.1 kHz, 10 ms at a time, by
the microsecond clock, and writes it to `/.quaver/bt-a2dp.raw` when asked.
- **Open** while playing routed to Bluetooth and asked to start. The stream started 0.3 s after open, and nothing
  played meanwhile was lost.
- **Rate:** 44,099.8 to 44,100.2 Hz in each 5 s, over 90 s.
- **Gaps:** none in the PCM read (no zero run over 2 ms); no short reads; the ring steady at about 5,565 frames.
- **Pause, play:** Pause suspended the stream; Play started it again.
- **The headphones' own suspend** while playing: started again.
- **Lost:** paused, then back to the socket.
- **Builds:** for erosqnative with the flag (with B-T04's missing `dsp-util.h` include added locally, reported to Pam),
  and the normal erosqnative build is unchanged.

## Bluetooth: AirPods' ear detection (B-T16)

Taking an AirPod out pauses; putting it back resumes, if the pause was ours (BLUETOOTH.md, *B-T16*, has the protocol
and the tests).

- **Two halves.** `lib/bluedroid/port/aap.c` is the stack's side: the SDP Device ID, and an L2CAP channel to Apple's AAP
  (PSM `0x1001`), on Bluedroid's internal API and its BTU thread (`port/include/qbt_aap.h`). `apps/quaver_bt_aap.c` is
  Quaver's: the protocol's bytes, the debounce, the pause and resume rule, and the sim's stand-in. Apps files only see
  the stack's public API, so the internal calls live under `lib/bluedroid`.
- **Only Apple's.** The channel is tried only when the Device ID's vendor is Apple's (`0x004C`, source Bluetooth SIG).
  The device manager keeps that (`apple`), and the UI shows the setting only for those devices.
- **When.** The binding (`quaver_bt_av.c`) calls `quaver_bt_aap_link_up()` on A2DP connected, and the query follows
  1 s later from the binding's 200 ms timer. `quaver_bt_aap_link_down()` on disconnected, and `quaver_bt_aap_up()` /
  `_down()` with the binding.
- **The rule** runs on the UI thread (`quaver_bt_avrcp_ear()` → `SYS_QUAVER_BT` → `quaver_bt_aap_ear()`). It pauses with
  `pause_action()` and resumes with `unpause_action()`, as the headphones' buttons do. It resumes only when the count
  is back to where it was, nothing else changed playback (B-T08's change counter, `quaver_bt_avrcp_changes()`),
  within 5 minutes, still routed to Bluetooth, and with the sleep timer and Kids Mode's limit not run out. A link or
  stack going forgets everything.
- **The setting** is per device: `quaver_bt_set_ear_pause()` / `quaver_bt_ear_pause()` (B-T07's manager, `noear` in
  `devices.txt`, saved when the manager's thread is idle). The device's hold-OK menu in *Settings → Bluetooth*
  shows *Pause when an AirPod is removed: On/Off* and *Forget…* for Apple devices.
- **Sim:** the fake controller (`quaver_bt_fakehci.c`) plays AirPods (`quaver_bt_fake_apple()`, `_ear()`), and
  `quaver_bt_test.c`'s `aap` runs the rules over the real stack. The stand-in sim takes `esp aap ...` lines.

**Never a screen that isn't showing (B-T17).** The ear rule and the headphones' Play and Pause (B-T08) call
`pause_action(false)` / `unpause_action(false)`: they pause and resume, but don't refresh the WPS.
- **Why.** They run in whatever screen is open (`SYS_QUAVER_BT`). `wps_do_action()`'s refresh goes by the activity, and
  Pomodoro opened over the player (hold BACK in Now Playing, or the 30 s return) runs inside the WPS's loop, so the
  activity is still `ACTIVITY_WPS`. With `true`, taking a bud out drew the player's skin over the timer.
- **Who draws instead.** Each screen repaints itself after the event. The WPS's loop gets `SYS_QUAVER_BT` in its
  default case, which sets `update`, so its play/pause icon changes at once (the Orbit theme's shows it). Other screens
  and the status bar repaint at their next action.
- **The same pattern** is in `quaver.c`'s `double_play_pause()` (the power button's double press), which wasn't part of
  B-T17.
- **In the sim:** `quaver_bt_test.c` takes `connect [<sound>]`, `ear <p> <s>`, `key play|pause|stop|next|prev` and
  `disconnect` one at a time, for trying a screen by hand (TESTING.md, *Bluetooth*).

## Kids Mode (KM-T01)

Only the music and podcasts a parent allowed, with a volume cap, a daily time limit and a bedtime. Turning it on is
free; leaving it needs a 4-digit PIN, which is set in the companion or on the player. The player core is `apps/quaver_kids.c` (the API is
in `apps/quaver.h`); Home and the quick add are KM-T02, the companion is KM-T03.

### The files on the card

All three are UTF-8 text with one item per line, `\n` line ends (`\r\n` is read too), up to 600 bytes a line. Blank
lines, lines starting with `#` and lines with an unknown first word are skipped, so either side can add to them. Names
are compared ignoring the case of A to Z. A tab or a line end inside a tag is written as a space, and the player
compares its own tags the same way.

**`/.quaver/kids.cfg`**: the companion writes it (to a temporary file, then renamed), the player only reads it.

```
quaver-kids 1
generation 12
pin 0123456789abcdef 9e9bcfa3f86b647d
volume_max -20
daily_minutes 90
bedtime 19:30 06:30
allow playlist /Playlists/Bedtime Songs.m3u8
allow album The Wiggles<TAB>Hot Potato
allow artist Justine Clarke
allow podcast Story Time
allow sound Brown noise
allow sounds
```

| Line | Meaning | Missing or malformed |
|---|---|---|
| `quaver-kids 1` | The first line; the number changes only if old firmware would misread the file | The whole file is ignored, as if it weren't there |
| `generation <n>` | The companion's number for this file (see "Companion: Kids Mode's settings") | Edits are written without one |
| `pin <salt> <hash>` | 16 hex digits each, see below | No PIN, unless `kids.state` has the player's own: it's set before Kids Mode is turned on, and Kids Mode can be left without one |
| `volume_max <dB>` or `off` | The cap, a whole number of dB (the H2: -74 to 0) | No cap |
| `daily_minutes <n>` | Playing time a day, 1 to 1440; `0` is no limit | No limit |
| `bedtime HH:MM HH:MM` or `off` | No playback from the first time to the second, over midnight if it's the earlier one; the same time twice is off | Off |
| `allow playlist <path>` | The absolute path on the card; every track in it may play | |
| `allow album <album artist><TAB><album>` | The album artist tag, or the artist tag on a track without one | |
| `allow artist <name>` | Tracks whose artist or album artist it is | |
| `allow podcast <folder>` | The show's folder name in `/Podcasts` | |
| `allow sound <name>` | The name the player shows for a file in `/Sounds`: without the number in front and the extension. Files that share it are all allowed (SFS-T04) | |
| `allow sounds` | Every sound, also those added later | |

The player keeps up to 1,000 allowed items and 48 KB of names (each with its end, so a name counts one byte more). Items past that aren't allowed.

**`/.quaver/kids.state`**: the player's own (written to `kids.state.tmp`, then renamed). The companion may read it, and
must not write or delete it: deleting it turns Kids Mode off, and the cap then stays as the Volume Limit.

```
quaver-kids-state 1
on 1
volume_limit 0
date 2026-12-17
used 3120
extra 15
bedtime_ok 2026-12-17
tries 0
pin 0123456789abcdef 7b6de6d1a99dafd2
pin_was 0123456789abcdef 9e9bcfa3f86b647d
```

| Line | Meaning |
|---|---|
| `on 0\|1` | Kids Mode is on |
| `volume_limit <dB>` | The user's own Volume Limit, put back when Kids Mode is left |
| `date`, `used`, `extra` | The day, the seconds played on it and the minutes the PIN added; a new day starts both at 0 |
| `bedtime_ok` | The evening (the date bedtime started on) the PIN allowed, `-` for none |
| `tries` | Wrong PINs in a row, so a restart doesn't give five new ones |
| `pin`, `pin_was` | Only while a PIN set on the player isn't in `kids.cfg` yet: that PIN, and the one `kids.cfg` had (`-` for none) |

It's saved at once when Kids Mode or an allowance changes or a PIN is wrong, as playback pauses or stops, and at most
every 60 s while it plays.

**`/.quaver/kids-edits.txt`**: the parent's quick adds and removes on the player, and a PIN changed there (KM-T05), appended in order. There is no header.
The player counts them on top of `kids.cfg` straight away.

```
1765962000 12 + allow podcast Story Time
1765962030 12 - allow album The Wiggles<TAB>Hot Potato
1765962060 12 pin 0123456789abcdef 9e9bcfa3f86b647d
```

The first number is the player's Unix time, which is local wall-clock seconds as in the play log. The second is the
`generation` of the `kids.cfg` the player had, left out if it had none (`1765962000 + allow …`); the player reads
both forms. The companion applies the
lines in order to its own list, writes the new `kids.cfg`, then deletes the file. Applying a line twice changes
nothing, so a sync stopped between the two is harmless.

A `pin` line is `<salt> <hash>` as in `kids.cfg`. It's only for the companion: the player's own copy is in
`kids.state`.

### On the player

**On and off.** The way in and out is a *Kids Mode* row in the hidden part of Home, above *Settings* (KM-T02), which
calls `quaver_kids_screen()`. While off it lists *Turn On* and *Change PIN* (*Set PIN* with none). *Turn On* has a PIN
set first if there's none, then asks to confirm, with how many of each kind are allowed. While on it asks for the PIN,
then lists *Leave Kids Mode* and *Change PIN*. Turning it on or off goes Home. `quaver_kids_set()` saves `kids.state`
first and changes nothing if that fails, so a restart never undoes it.

**The PIN dial** (`apps/quaver_kidspin.c`) stands for the wheel: 0 to 9 round Orbit's ring (round 160, 131, radius
100), a solid band with finger holes in Orbit, two 1.5 px circles in Line. Turning the wheel moves the accent disc a
digit at a time, clockwise for clockwise whatever *Scrolling* says, and round past 9 to 0. OK enters the digit, BACK
takes one back or leaves, and the fourth is checked at once. A wrong PIN shakes the dots. After five in a row it waits
a minute; a restart starts the minute again. It's drawn like the Sleep Timer's picker (shapes in
`apps/quaver_shapes.h`, the theme's loaded fonts), so it's safe while music plays. A turn redraws two digits only.

**Changing the PIN** (KM-T05) is the same dial: the current PIN (with the wait after five wrong ones; not asked again
just after it was entered to leave), then the new one twice. If the two differ it starts again at the new one. The
player uses the new PIN at once. The salt comes from when the buttons were pressed and the clock, never from which. If
`kids.state` can't be written, the old PIN stays.

The player's own PIN counts over `kids.cfg`'s until the file has the same one (it arrived), or one that is neither it
nor the one it replaced (a computer changed it since, or reset a forgotten one). A companion from before KM-T05 deletes
the `pin` line unread and writes the replaced PIN again, perhaps in a new generation: the player keeps its own, and
adds the line again for the next sync. That's why it goes by the replaced PIN and not by the generation.

**What may play.** `playlist_start()` asks first, so nothing that isn't allowed starts, including the resume at power
on. A track reached another way (further on in a playlist, or playing as Kids Mode is turned on) is stopped at the
next action update, so a moment of it (under a second) may be heard. A track is allowed by its show's folder, its
tags, or an allowed playlist with it in; the last answer is kept.

**The limits.** The volume cap goes into stock's Volume Limit, if it's lower than the user's. Playing time is counted
by the tick, against the player's clock's date. At a limit the UI thread pauses playback and posts `SYS_QUAVER_KIDS`;
whatever screen is open hands it to `default_event_handler()`, as it does USB, and the message shows over it. The screen
isn't lit for it. OK and the PIN add 15, 30 or 60 minutes, or allow the rest of the night, and what was paused goes on.
BACK leaves it paused. With the clock not set, bedtime is off and the time played isn't started again each day.

**No editing.** `onplay()` (hold OK on a list) and the playlist viewer's own menu do nothing. The first also stops *Shuffle All*: stock runs it through
that menu. The Now Playing menu has no *Like*, *Add to Playlist* or *Playing Next*.

![The PIN dial in each theme, the wait, and the two limits](screenshots/kids/player.png)

![The Kids Mode list, the dial for the current PIN and the new one, and the list after the PIN in Kids Mode](screenshots/kids/change-pin.png)

Checks: `tools/quaver-kids-test/run.sh` (the files, the hash, the limits).

### The PIN hash

Rockbox's core has no SHA-256, so this is 64-bit FNV-1a, iterated. It keeps the PIN from being read in a text
editor, no more: with 10,000 PINs to try, a computer finds it from any hash, and anyone who can edit the card can
remove the files.

```
fnv1a(bytes):  h = 0xcbf29ce484222325
               for each byte b:  h = ((h XOR b) * 0x100000001b3) mod 2^64
text = salt + ":" + pin           ASCII; the salt as its 16 lowercase hex digits, the PIN as its 4 digits
h = fnv1a(text)
repeat 10000 times:  h = fnv1a(h as 8 bytes, little-endian, then text)
hash = h as 16 lowercase hex digits
```

The salt is 8 random bytes, new each time the PIN is set. Test vectors (`tools/quaver-kids-pin.py --check`; with a PIN
it prints a `pin` line):

| Salt | PIN | Hash |
|---|---|---|
| `0123456789abcdef` | `1234` | `9e9bcfa3f86b647d` |
| `0123456789abcdef` | `0000` | `7b6de6d1a99dafd2` |
| `00000000deadbeef` | `9075` | `1e4d6a83c580307f` |

## Kids Mode on the player: Home and the quick add (KM-T02)

KM-T01's core decides what may play; this is what a child sees and how a parent adds things on the player.
`apps/quaver_kids_ui.c`, with the Home items in `apps/root_menu.c` and the database parts in `apps/tagtree.c`.

**Home's items.** `QUAVER_ROOT_MENU` is `wps, database, podcasts, briefing, kids, settings`: *Kids Mode* is in Home's
hidden part between *Daily Briefing* and *Settings* (not in Settings). OK on it is `quaver_kids_screen()`: *Turn On* asks (with the counts) and turns
Kids Mode on, and Home is rebuilt. While Kids Mode is on, `quaver_home_items()` swaps Home's items for its own list:

| Item | Shows | Hidden while |
|---|---|---|
| *Player* | The now-playing card; a track Kids Mode doesn't allow isn't on it (`quaver_card_load()`) | never |
| *Music* | `GO_TO_QUAVER_KIDS_MUSIC`: the allowed playlists, albums and artists in one list, A to Z | none are allowed |
| *Podcasts* | The usual Podcasts, with only the allowed shows (`load_shows()`) | none are allowed |
| *Leave Kids Mode* | The hidden part's only row: `quaver_kids_screen()` asks for the PIN, then to leave or change it | never |

The swap is of the root menu's `submenus` pointer and item count, so nothing is allocated. With nothing allowed at all,
Line's card says *Nothing here yet* / *Ask a grown-up* (`%QK` = 2) and the page has no rows; *Leave Kids Mode* is
still under it.

**Music.** `load_rows()` gathers the three kinds (up to 256 rows), keeps a playlist whose file exists and an album or
artist that's in the database (one tagcache pass per kind, after a commit), and sorts them by title. `%Qd` gives the
kind (*Playlist*, *Album · artist*, *Artist*). A playlist opens in the playlist viewer. An album or an artist opens in the
database browser placed at Music → Artists → the artist (→ the album) by `quaver_tagtree_kids_open()`, which fills in
the browser's history as `tagtree_enter()` would; BACK at that level (`quaver_tagtree_kids_floor()`, asked by
`tree.c`) returns to the kids list, so the rest of the database can't be reached. "Nothing here yet. Ask a grown-up."
is the splash for an empty list (the rows were allowed but aren't on the card).

**Hidden while Kids Mode is on:** the Library, Settings, the Briefing and the Bible are simply not Home items; the
context menu (hold OK) is KM-T01's `onplay()` block, and Now Playing's rows are KM-T01's.

**The quick add.** In adult mode the context menu of a database artist or album row, a playlist file and a show in
Podcasts starts with *Add to Kids Mode* or *Remove from Kids Mode* (`quaver_kids_target_*()`, the label from
`quaver_kids_listed()`). It calls `quaver_kids_edit()`, which changes the allowed items at once and appends the line
to `kids-edits.txt`. A database row's kind comes from the browser's level (`quaver_tagtree_kids_row()`): the artist
and album of its first song (album artist, or artist when that's empty).

| Kids Home, Line | Music | Leave, Line dark | Orbit | Orbit dark | Nothing allowed | Adult hidden part | Quick add |
|---|---|---|---|---|---|---|---|
| ![](screenshots/kids/kids-home-line-light.png) | ![](screenshots/kids/kids-music-line-light.png) | ![](screenshots/kids/kids-leave-line-dark.png) | ![](screenshots/kids/kids-home-orbit-light.png) | ![](screenshots/kids/kids-home-orbit-dark.png) | ![](screenshots/kids/kids-empty-line-light.png) | ![](screenshots/kids/adult-hidden-line-light.png) | ![](screenshots/kids/quick-add-line-light.png) |

### Line's Home with any rows

B1-T51's Home had four items and DB-T14's five, and each layout was literal in the skin (`%Qh` 1–12). Kids Mode adds
*Kids Mode* to the adult hidden part and gives the kids Home two to four items, so the layout is now the firmware's
and the skin draws whatever row is at each place:

- **The rows** after the card are 48 px apart. The page's own rows are *Music* and *Podcasts* (either may be missing
  in Kids Mode); the rest are the hidden part. A two-row window shows them: at rest, the rows at y 148 and 196.
- **The wheel** (`home_wheel()`): past the page's last row, the extra travel (as before) slides the rows up so the
  window shows the hidden part's first two rows (with one hidden row, the page's last row and it), and selects the
  first. Moving on past the window's second row slides everything up one row; moving back past its first, down one
  row. One step back from the first hidden row slides all the way down. Each slide is three frames, 12 px apart
  for a one-row move (`QUAVER_HOME_FRAMES`, `QUAVER_HOME_FRAME_TICKS`), every row moving together.
- **The skin's places** (until KM-T07, which draws the rows in the firmware): 11 row tops, 112 to 232 px, 12 px apart (`QUAVER_HOME_POSITIONS`); every row in every frame
  is at one of them. For each, `%QH(n)` is the row's name, `%Qq(n)` its look (1 bordered, 2 bordered and selected, 3 no
  border, 4 that selected: the hidden part's last row, *Settings* or *Leave Kids Mode*, has no border and its name
  in the accent when selected), `%Qz(n)` its icon's frame in `titles.bmp` (the menu item's icon + 1), all empty where
  there's no row. `%Qh` is now 1 the card selected, 2 a row selected, 3 a slide's frame.
- **Cut off** as before: rows above the card's edge (y 142) are `row.bmp` / `titles.bmp` at negative offsets
  (`row1`–`row3`, `icon1`–`icon3`) under the fade, rows at the bottom by their viewport's height, and a name is drawn
  only whole.
- **An empty line in a list draw writes nothing** (`skin_render.c`): the list area is already clear, and the name
  viewports of neighbouring places overlap (12 px apart, 23 px tall), so an empty one would clear the bottom of the
  name above it.
- **A clean slide (KM-T06).** Every frame is a whole list draw, so a slide's frames have to look exactly like the rest
  layouts on either side of them. Two things didn't:
  - **The selection.** It blinked off for the slide and came back on the new row. Now `home_wheel()` selects the row it
    moves to *before* the slide, and the frames draw the selected row as at rest: `rowsel.bmp`, the 9-segment
    `framesel.bmp` at the row's size, with `row1sel`–`row3sel` for the card's edge. The plain row's name is in the
    accent. So the selection moves at once and slides into place with its row.
  - **The fade.** It was drawn last, over 142–160 px, so a row at 148 px (where a row sits at rest) lost its top
    border for that frame. Now the fade is drawn after the places above the card's edge (112–136 px) and before the
    rest, so it fades only the rows that pass under the card.

  A row's name is still drawn only when its whole line fits. So the plain last row (*Settings*, *Leave Kids Mode*)
  shows only its icon below 196 px while it slides in. `docs/quaver/screenshots/home/slide-*` are the frames before
  and after. KM-T07 moved the rows into the firmware's drawing, and `row.bmp`, `rowsel.bmp` and the cut labels went.

The names and icons come from the menu (`callback_get_item_name`, `callback_get_item_icon`), so a new Home item needs
no skin change. Kids Mode's icon is the footprints (`Icon_Preset`), *Leave Kids Mode*'s the arrow back
(`Icon_Reverse_Cursor`). Orbit's Home is its ring of the same items, with no skin change.

### Line's Home: the small card (KM-T07)

The user's request: while the hidden part is shown, the card takes half its height, keeping its art and title, so
more of the hidden rows fit; it grows back as the hidden part closes, in one smooth motion with the rows.

**What fits.** At Home's row pitch (rows 42 px tall, 48 px apart, 6 px under the card), four hidden rows can't fit
under any useful card. With the card at 56 px (half of 112), the rows start at 92 px and **three** fit (92, 140,
188). So the hidden part's window is three rows. Kids Mode's Home (*Music*, *Podcasts*, *Leave Kids Mode*) shows
all of it at once: opening only shrinks the card and slides *Leave Kids Mode* in. The adult hidden part (*Daily
Briefing*, *Sounds*, *Kids Mode*, *Settings*) shows three, and *Settings* is one slide further.

**The layout states** (`%Qh`, `quaver_home_layout()`):

| `%Qh` | State | Card | Rows | Card text drawn by |
|---|---|---|---|---|
| 1 | the card selected | whole: 16, 30, 288 × 112, the accent border | *Music*, *Podcasts* at 148, 196 | the skin, group `h` |
| 2 | a page row selected | whole | the same | the skin, group `h` |
| 3 | a slide's frame | anywhere between whole and small | anywhere, cut off at the card's edge | the firmware |
| 4 | the hidden part shown | small: 16, 30, 288 × 56 | a window of three, from 92 | the skin, group `c` (something plays) or `e` (nothing) |

| Part | Whole card | Small card |
|---|---|---|
| Card | 288 × 112, edge at 142 | 288 × 56, edge at 86 |
| Art | 78 px at 29, 38, radius 7 | 40 px at 29, 38, radius 3.6 (in proportion) |
| Title | 117, 38, `23-Inter-SemiBold` | 81, 38; alone (nothing plays) 81, 47, centred on the art |
| Line 2 | 117, 68, the artist (`17-Inter`) | 81, 61, the artist; nothing when nothing plays |
| Line 3, progress | 117, 90; 29, 124 | gone |
| First row | 148 | 92 |

With nothing playing, the small card is the no-art tile and *Nothing playing* (in Kids Mode with nothing allowed,
*Nothing here yet*) centred on it: *Pick something in / Music or Podcasts* refers to rows that are then out of sight.
`docs/quaver/screenshots/home/compact-*.png` show them.

**The motion.** One parameter, the card's shrink *k* (0 whole to `QUAVER_HOME_K`), moves everything: the card's edge,
the art's size and corner radius, the text's x (and line 2's y, or the lone title's), and the rows' top, all in
proportion. The rows' offset (the window) moves with it. Line 3 and the progress are wiped up a little ahead of the
card's edge, so they're gone by the time it reaches the artist's line; when nothing plays, line 2 too. `home_slide()`
eases both over 200 ms (`HOME_SLIDE_MS`, ease-out cubic: it answers the wheel at once and settles softly). It is
time-based: each frame is drawn for the time it will be on screen (a `sleep(1)`, then the eased position for the
tick now), so a slow frame makes the motion coarser, never longer. The same slide moves the window within the
hidden part (the card stays small) and closes it (the card grows back, the rows slide down).

**Drawn by the firmware.** A skin's viewports are fixed, so a card that changes size smoothly can't be viewports.
`apps/quaver_home.c` draws Home's list layer instead: the card's border, the art, the rows (border, icon, name) and
the fade, from `quaver_home_scene()` (`apps/quaver_list.c`: *k*, the card's selection, and each row's top, look,
icon and name). It does this in every state, at rest too, so the frames on either side of a slide are exactly the
layouts at rest (B1-T51 and KM-T02's skin drew rest and frames with different viewports, KM-T06's subject). The
skin's list layer for Home is now three viewports (`home_list()`): `%QD(1)` and `%QD(2)` give the firmware the muted
text colour and the accent (their viewport's `%Vf`, so `tools/quaver-accents.py` swaps the accent as for any
text), and `%QD(0)` draws, in its viewport's `%Vf` (text) and `%Vb` (page). It uses the skin's own images, found by
label (`F` frame.bmp, `G` framesel.bmp, `N` noart.bmp, `T` titles.bmp, `S`/`O` the segments, `fade`), its fonts (by
file, `quaver_loaded_font()`) and the album art at the skin's `%Cl` size. At rest the whole layer draws
pixel-identically to KM-T06's skin (compared in the sim: 0 pixels differ in the list area).

- **The card's border** is `frame.bmp` / `framesel.bmp` as a 9-segment image at the card's current height, as `%x9`
  draws it.
- **The art:** at 78 px, the cover as `%Cd` draws it, rounded as `%Qu(7)`. Smaller, it is averaged down (a box filter,
  at most 78 × 78 source pixels) into a static buffer and rounded in proportion (`quaver_round_corners()`). The
  no-art tile has an alpha channel (its rounded corners); it is blended on the page colour first. Nothing is
  allocated.
- **The rows** are cut off at the card's current edge (a viewport from there down), so a name can be cut too: the
  plain last row shows its name as it slides in (KM-T06's skin drew names only whole). The fade is drawn over the
  rows that have slid under the card (top above the edge + 6 px), not over a row at rest (KM-T06). The selected row
  is drawn selected through the slide (KM-T06).
- **The card's text at rest** is the status bar's, as before, because it follows playback and a long title scrolls.
  Group `h` (the whole card's text and progress) shows at `%Qh` 1–2; groups `c` (the small card's title and artist)
  and `e` (its lone title) at 4. In a slide's frames (`%Qh` 3) none shows, and the firmware draws the text where it
  moves: the same fonts, colours and lines (`card_lines()`: the title or the file's name, the artist or album
  artist, the album; or *Nothing playing* / *Nothing here yet*), clipped, not scrolled, and the progress from the
  segments. A title that was scrolling starts again from its beginning when the slide ends.
- **Hiding a group in a frame** (`skin_render.c`): a `%Vd` group that stops showing is cleared, which in a slide's
  first frame erased the text the firmware had just drawn there. In a Home slide's frame it isn't cleared (the list
  draw drew the whole frame just before), and its scrolling lines are stopped, or they went on drawing the old
  title over the frames and the small card's. Outside a slide (playback stopping or starting while the card is
  small, `c` ↔ `e`), the stock clear applies.
- **Back on Home** (KM-T08): until Home's list has drawn, `%Qh` is 0 (the last list drawn was the screen left, such
  as Settings), so the control line shows no card group then. It used to show the whole card's (`h`, for `%Qh` below
  3, 0 included). Coming back to a small card, that first render laid out `h`'s viewports, the list then drew the
  small card, and the next render hid `h`. The stock clear wiped its rectangles over the small card's edge and the
  first row (a box towards the top right, until a scroll redrew the list). With `%Qh` 0 no group shows, and the list
  draw that follows sets the right one before the screen is updated, so the first frame back is whole.

**Frame time.** Each frame is one list draw (the list area cleared and its viewports drawn, the firmware's layer
among them) and the status bar's update that pushes it to the screen, as a wheel step already did. What the slide
adds is the art's scaling (under 6,100 source pixels, a few hundred thousand instructions) and the corner rounding.
In the sim (this host), a frame takes 1.1–3 ms on average, 4 ms at most (one outlier of 16 ms with a playing
cover), and a 200 ms slide shows 8–9 frames, at the sim's tick. On the H2 the clock ticks every 10 ms, so a
slide has up to 19 frames if a frame takes under 10 ms, and about 10 if it takes 15 ms: the motion keeps its length
either way. The H2's numbers are measured by the player itself: *System > Debug (Keep Out) > Quaver: Home slide
frames* shows the last slide's frame count and draw time (average and worst, µs, from the X1000's OS timer) and the
same since boot (`quaver_home_frames_line()`). KM-T07 was built without an H2 at hand, so these are still to be
read on one.

**Orbit** has no card on Home (*Player* is an item of the ring like the rest), so nothing crowds its ring: KM-T07
leaves it unchanged. (B1-T74: while nothing plays, *Player* is drawn as a resume card when there's something to
resume.)

## Home's card while nothing plays (B1-T74)

The player starts on Home, silent: stock's `start in screen` defaults to `root` (*Resume on Power On* Off) instead of
USA-T01's `wps`. `config.cfg` only holds values that differ from the default, so a card that never changed it moves
to Off, and one that turned it On by hand keeps On. The companion's default (`resume`, `devsettings/spec.go`) is the
same.

**What the card shows** is exactly what OK on *Player* does (`wpsscrn()`, `root_menu.c`), from
`quaver_resume_last()` (`apps/quaver_resume.c`):

1. A sound played last (`quaver_sounds_was_last()`, and Sounds can open, as in `wpsscrn()`): the sound, by its name,
   with "Sounds" under it and no progress. OK opens Sounds.
2. Stock's resume point (`global_status.resume_index` not -1): its track at `resume_elapsed`. Stock keeps only
   the track's checksum (`resume_crc32`, a CRC-32 of its path), and its playlist isn't read until it's resumed. So the
   path is the one kept by Quaver whose checksum it is:
   - `/.quaver/last-played`, new: the path of whatever last played (a song, an episode, the briefing, a sound),
     written when it changes (the action update);
   - the episode (`/.quaver/last-episode`);
   - the music (`last-music.state`): its song, or the song kept after it, `next`.

   A song removed since: `music_check_files()` moves the music on to the next one that's still there, and stock does
   the same when it resumes, at the same position. `last-music.state` now keeps the removed song's checksum
   (`was: <crc>`), so the card shows that next song. If none of them is there any more, the card says "Nothing
   playing".
   An episode: `quaver_podcasts_tick()` moves it on to its own saved position if that's more than 2 s later
   (`podcasts.state`), so the card shows that position too.
3. Otherwise nothing: "Nothing playing".

Kids Mode: only what `quaver_kids_allows_track()` allows, else "Nothing playing".

**Cheap to draw.** The skin asks at each update. The answer is kept, and worked out again (tags read, files checked)
only when what it depends on changes: B1-T57's generation (a save, a play, USB), the resume point, Kids Mode, and
whether a sound played last. It's `NULL` while something plays: the card then shows playback's own track.

**The cover** (`apps/quaver_card.c`, `QUAVER_CARD_LAST`): kept from playback's album art while the track plays
(scaled to 78 px, no allocation), so it's there as soon as playback stops. After a restart it's read from the
card once Home is on the screen: the cover file next to it, else its embedded art, at 78 px into a static buffer,
through a `core_alloc()` taken only while nothing plays. If a database commit holds the memory, it tries again a
second later. Then Home is drawn again (`BUTTON_REDRAW`), so the first Home after power on doesn't wait for it.
While the screen is off, this waits until it's on. Orbit's 44 px card makes it smaller.

**Skins.** `%QP(1)`, `%QP(2)`, `%QP(3)` give its title, artist and album, and nothing when there's nothing to resume
or something plays. Line's group h (the card) and group c (the small card, the hidden part shown) show them in the
`%?mp` stopped branch, and `%QD(3)` draws the segments at its position. The art is Home's own
(`quaver_home_draw_skin()`, as when playing), so the slide's frames get it too. Orbit's Home: `quaver_card_kind()`
makes *Player* (item 0) a resume card while nothing plays and there's something to resume, and its title is
`%QP(1)` (the card's `%LT` would be "Player"). OK still goes through *Player*.

**While playback is stopped without a restart** (a sleep timer, USB, the end of a stop): the same. After USB, the
files are read again (`quaver_resume_after_usb()`), so a song removed by a sync is skipped, and the cover read again.

**Why it used to play, then go to Home** (with *Resume on Power On* On): with *Light / Dark* Scheduled and a
boundary passed while the player was off, it booted in the saved theme, started playing in Now Playing, then the
first action update switched the theme (`quaver_appearance_tick()`). Loading a theme stops playback (stock's
`settings_apply_skins()`), and Now Playing, with nothing playing, returned to Home. Reproduced in the simulator.
The same happened at the boundary while you listened. Now the boot's switch is made in
`quaver_pending_settings()`, before the first screen, and a switch while something plays starts it again at the same
place (paused if it was). That wasn't the user's cause (they use Dark only): B1-T78 found it, below.

### Playback stopped by the database's commit (B1-T78)

**The cause.** With *auto-update* on (Quaver's default), the tagcache thread scans the card a few seconds after power
on, and again after USB. If a sync added or changed files, it commits them (`commit()`, `apps/tagcache.c`). On the
H2 (`HAVE_DIRCACHE`) the commit frees dircache's buffer and takes all free memory with `core_alloc_maximum()`, which
asks every allocation to shrink with both position hints. Playback's `shrink_callback()` then gives up: it stops
playback and frees its whole buffer, and nothing starts it again. Now Playing sees nothing playing and closes to
Home; the card shows the song, stopped. So after a sync, with *Resume on Power On* On, it played for the seconds
the scan took (longer with a bigger library), then went to Home. The same could happen to music started soon after
a sync. The simulator has no dircache, and its commit is put off to the next boot for want of a buffer, so it never
showed this.

**Reproduced** in a simulator build changed (only for the test, not committed) to take the buffer as the H2 does:
Dark only, *Resume on Power On* On, a song playing at power off, songs added to `/Music` while off. At power on it
played from 0:32, and within 4 s it was on Home, stopped.

**The fix** (`apps/quaver.c`, stock unchanged). An ordinary stop (`audio_stop()`: Stop, the end of the playlist,
Kids Mode, USB) keeps playback's buffer (`Q_AUDIO_STOP` doesn't free it). A stop that took it leaves
`audio_buffer_size()` (stock) at 0. So
at each action update `taken_tick()` notes a stop, and if within a second the buffer is gone too, and no plugin is
open (a plugin may take the buffer itself), the music was stopped for the memory. Then UTL-T22's resume is started
in the background: when there's memory again (the commit has ended), the same track at the saved position, paused
if it was. If Now Playing closed for it, `wpsscrn()` (`quaver_resume_after_commit()`) shows the UTL-T22/T29 wait
(*Committing database* with its steps, BACK to browse while it finishes in the background), then opens Now Playing
again. Each such stop adds a line to `/.quaver/playback-stops.log` (8 KB, then it starts again): the time, seconds
since power on, the free memory then, the track and the position.

Checked in the changed simulator, each with the fix:

| Case | Result |
|---|---|
| Power on after a sync, *Resume on Power On* On | Stays in Now Playing, carries on from where it stopped, one log line |
| The same, paused just before the commit | Stays paused at the same position |
| Playing on Home when the commit comes (a long scan, 8 s added to the probe) | Carries on from where it stopped, one log line |
| The playlist ends by itself | Stays stopped, no log line |
| USB while playing (USB stops it, then the commit runs) | Stays stopped, no log line |
| The unchanged simulator, songs added | Plays on, no log line |

**Other candidates looked at**, with *Dark* only and *Resume on Power On* On, none of them stopping playback soon after
boot:
- The first run of each `quaver_*_tick()` at the action update. Pending settings and the theme are applied in
  `quaver_pending_settings()`, before Home, so before anything plays; after USB nothing plays.
  `quaver_kids_tick()` stops only in Kids Mode, for a track it doesn't allow or a limit.
  `quaver_sounds_tick()` only for a sound's timer. `quaver_podcasts_tick()` seeks; it stops only an episode played
  to its end with Repeat on. `quaver_speed_tick()` sets the speed. `quaver_volume_tick()` (#165) only sets the
  volume. `quaver_briefing_tick()` starts the next part only after the briefing ends. The short-plays check (UTL-T18)
  stops only after a whole pass of tracks that end at once, with a splash.
- Other `core_alloc_maximum()` callers: `initialize_tagtree()` runs at boot before anything plays, a plugin's
  audio buffer is the user's choice, and `playlist.c`'s `alloc_tempbuf()` only falls back to it when 32 KB can't be
  had. Dircache's own build and other ordinary allocations shrink playback from the front, which keeps it playing.
- `audio_hard_stop()`: only before a reboot into new firmware (`misc.c`, `filetree.c`).
- USB and charging at boot: USB stops playback (stock), and a charger does nothing to it.

### Starting playback while the commit holds the memory (B1-T81)

On the player: OK or a scroll on Home in the first seconds after power on panicked, every time; waiting a while first
was fine. The cause is the commit above. With auto-update on, power on after new or changed files runs one, and on the
H2 it frees dircache and takes all it can with `core_alloc_maximum()` for seconds. It doesn't leave nothing, though:
fragments between blocks that can't move stay free (200 KB, say). Playback started then has its buffer taken again by
stock's `audio_reset_buffer()`, which needs the PCM buffer (3 s, 515 KB) and its scratch. With less, it `panicf()`s:
"audio_reset_buffer(): OOM!", or "audio_reset_buffer_noalloc(): EOM (526848 > 204760)". Two ways in:

- **OK on Player** (`wpsscrn()`): `playlist_resume()` fits in a fragment, so UTL-T22's out-of-memory wait never came,
  and starting playback panicked.
- **A scroll** after playback had started at power on: the commit stops it (B1-T78), and the resume in the background
  retries at each action update, which Home's slide frames send. Its gate was 64 KB allocatable (`RESUME_MIN_FREE`,
  "a commit leaves nothing"), which the fragments pass.

`quaver_playback_room()` (`apps/quaver.c`) says whether playback can start: its buffer is still there
(`audio_reset_buffer()` frees it before taking it again), or the PCM buffer plus 1 MB is allocatable. The resumes use it
in place of 64 KB (`resume_try()`, so the background resume and `quaver_resume_wait()`). Player's resume and Music's
resume card (`wpsscrn()`, `quaver_resume_music_play()`) check it before `playlist_resume()` and without room go to
UTL-T22's wait ("Committing database" with its bar; BACK leaves it and the resume finishes in the background). Sounds
(and mixes) and episodes (Podcasts, the podcast card) wait first with `quaver_playback_wait()`, the same screen.
Playback started from the stock Files or database browser isn't covered: that would be a core change (stock
`audio_reset_buffer()` failing instead of panicking).

The simulator has no dircache, so its commit takes no memory. To reproduce it there, a temporary test change (not kept)
made `commit()` take all memory as the H2's does, leave a 200 KB fragment and hold it for 10 s. OK on Home then
panicked with EOM, and so did the scroll with the old 64 KB gate. With the fix, OK and scrolling from the first frame
show the wait, and playback starts or resumes as the commit lets go.

### The list's skin settings after a commit (B1-T86)

On the player: OK or a scroll on Home in the first seconds after power on crashed with *Address Error (Load or
Ifetch)*, pc 0x80059568, sp 0x800023e8, every time. Mapped with a build of the same commit (ba3505d) that is byte for
byte the release's `rockbox.erosq`, the pc is in `skinlist_draw()` (`apps/gui/bitmap/list-skinned.c`). It's a load in a
`jal`'s delay slot: `listcfg[screen]->data`'s first word, through `get_skin_buffer()`. The sp is in the main (UI)
thread's stack (`stackbegin` 0x800008c8 to `stackend` 0x800026c8), not the interrupt stack.

`skinlist_set_cfg()`, called as the status bar's skin renders (`%Lb`, `SKIN_TOKEN_LIST_ITEM_CFG`), kept the list's
`struct listitem_viewport_cfg` as a raw pointer. That struct is in the skin's buffer, a plain `core_alloc()` that buflib
may move. The database commit at power on (auto-update after new files) takes everything with `core_alloc_maximum()`,
which compacts the heap and moves it. The next list draw before the status bar renders again (any input on Home redraws
the list) reads through the old address: garbage, an unaligned load, the exception. Once the status bar has rendered
again (the clock, the battery), the pointer is new, so waiting was fine.

The fix is in stock code and is upstreamable: the cfg is kept as its skin's `wps_data` (in `skins[][]`, static) and an
offset into that skin's buffer (`OFFSETTYPE`, `PTRTOSKINOFFSET()`), and found again at each use (`get_listcfg()`). That's
how the skin engine keeps everything in that buffer. Checked in the simulator with temporary test changes (not kept):
a 2 MB block allocated at boot below the skins and freed just before a commit that takes all memory, as the H2's does.
With the old code, the status bar's skin buffer moved 2 MB and a list draw 40 ms later used the old address. With the
fix, the same move is followed (the cfg found at the same offset, 0x1360, in the new buffer), with no stale use. Input
from the first frame works throughout. The playback panic in the same window is B1-T81's (`quaver_playback_room()`).

## Turning off with the screen off (B1-T77)

**The report.** In the simulator, with the screen off (by POWER or by *Screen Timeout*), `kill <pid>` left the main
thread in `get_action()`: the simulator never exited and the resume point wasn't saved. The worry was that on an
H2, *Auto Power Off* or holding POWER with the screen off might lose the position and never turn off.

**The cause: the simulator's SDL event loop, not the player.** SDL turns SIGTERM (and SIGINT) into an `SDL_QUIT`
event only when its event thread pumps events. The simulator's `gui_message_loop()`
(`firmware/target/hosted/sdl/button-sdl.c`, stock) waits in `SDL_WaitEvent()` with no timeout. While the screen is
on, each LCD update wakes it, so the quit is seen within a second or so and goes on through `sdl_sys_quit()` →
`sys_poweroff()`. With the screen dark nothing is drawn, nothing wakes that thread, and the signal waits there.
A gdb trace shows `sys_poweroff()` never called after the SIGTERM. Moving the mouse over the window, or closing the
window (a real `WM_DELETE_WINDOW`), wakes it, and it then turns off normally and saves. It's the same on
quaver-beta with nothing ever played.

Nothing in Quaver's screen-off code is involved. `action_poll_button()` (stock) hands `SYS_` events straight to
the caller before the USA-T09 power button (`quaver_power_button()` in `do_softlock()`) and UTL-T25's first press
(`quaver_wake_only()`) run, and `do_backlight()`'s `quaver_dark` return only skips the backlight. On the player,
every way of turning off is `sys_poweroff()` → `queue_broadcast(SYS_POWEROFF)`, which reaches the UI thread's queue
with the screen on or off. Each Quaver screen with its own loop (the pickers, Sounds, the Kids Mode PIN, the text
viewer, the resume wait of UTL-T22/B1-T78) passes what it doesn't use to `default_event_handler()`, and battery
care's thread answers `SYS_POWEROFF` itself. So there's no code change. The simulator's loop is stock and only
the simulator has it, so it isn't changed either.

**Testing in the simulator:** to turn the simulator off with the screen off, **close its window, don't kill it**:
hold POWER (Escape) for 4 s, or send the window a close (`WM_DELETE_WINDOW`; under Xvfb with no window manager,
`xdotool windowclose` and `wmctrl -c` don't send one, but a few lines of python-xlib do), or move the mouse over the
window before `kill`. Each of those shuts down cleanly and writes `.resume.cfg.new`. A scripted run that edits
`config.cfg` between boots should edit `config.cfg.new` too: a clean shutdown leaves the settings there, and
`settings.c` swaps that in at the next boot over the edit. Likewise don't delete `.resume.cfg.new` between
boots: it holds the point just saved, and without it the next boot resumes from the older `.resume.cfg`.

**Checked in the simulator** (a test hook, not committed, started what plays). Each way of turning off, with the
screen on and with it gone off after *Screen Timeout* (5 s), turned off and saved the resume point (the same
position at the next boot), playing and paused:

| Way of turning off | Song | Episode | Daily Briefing | Sound |
|---|---|---|---|---|
| Hold POWER | ✓ playing | ✓ paused | | |
| Sleep timer | ✓ playing | | ✓ paused | |
| Sounds' timer ending (fade, then off) | | | | ✓ playing |
| *Auto Power Off* (1 min) | ✓ paused | ✓ stopped | ✓ paused | ✓ paused |
| Low battery (shutoff level raised past the simulated battery) | ✓ paused | ✓ playing | | |

A sound isn't resumed at power on (SFS-T01); Home's card shows it as the last thing played (B1-T74).

**With a taken-playback resume pending (B1-T78).** The test hook took all free memory as the database's commit
does, so playback stopped and `taken_tick()` started the background resume, which then waited. Turning off then
(hold POWER with the screen on and off, the sleep timer, *Auto Power Off*), playing or paused, saved the position
where it stopped (the same as `playback-stops.log`'s line). Freed first, the music carried on, and turning off saved
the later position.

**Home's card after power on (B1-T74)**, through the menus with no test hook: a song carried on from Home, paused at
1:52, the screen gone off by itself, *Auto Power Off* (1 min) turned it off 54 s later; on again, Home's card showed
the song at 1:52. Playing, the screen gone off, holding POWER turned it off within 5 s; on again, the card showed it
at 2:01 and *Player* carried on from there.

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
compiled-in default look (`QUAVER_DARK_*`, the accent `QUAVER_DARK_ACC`; Orbit Dark between B1-T30 and B1-T32), and has no version line, because the disk isn't mounted yet. Right after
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

| Orbit Light |
|---|
| ![](screenshots/boot/orbit-light.png) |


## Messages: toast and panel (B1-T79)

Every Rockbox message (`splash()`, `splashf()`, `splash_progress()`) is drawn by `apps/quaver_splash.c` in the theme's
look instead of stock's box. A small hook in `apps/gui/splash.c` asks it first. Callers aren't changed: they keep
their texts and times, and no message waits longer than its caller asked.

### Which one

| Message | Shown as |
|---|---|
| Timed (`splash(ticks > 0, …)`) information, e.g. *Liked*, *Added to Favourites*, *Settings Saved*, *Kids Mode is on* | **Toast** |
| `splash(0, …)`: busy, the work goes on behind it | **Panel** |
| Any `splash_progress()` | **Panel** with a progress bar |
| Timed, but with a line ending in `...` or `…` (*Loading...*, *Shutting down...*, *Deleting...* with a file name under it; any line since B1-T80) | **Panel** |
| Timed, with a word from the list below: errors, warnings, *Please reboot* | **Panel** |
| Anything while USB is connected | **Panel** |

The list (`panel_words[]`, matched case-blind; the ones with a leading space only as a whole word): *error*, *err*,
*fail*, *invalid*, *not found*, *not supported*, *unsupported*, *OOM*, *memory*, *full*, *can't*, *cannot*,
*couldn't*, *could not*, *unable*, *denied*, *corrupt*, *warning*, *not saved*, *not on this player*, *reboot*. A
message that asks the user to do something is a panel too, hence *reboot* (*Please reboot to enable*). Matching is on the English text that
is shown, so a translated build falls back to "timed = toast" for its errors.

Notices that say why nothing happened (*Nothing here yet. Ask a grown-up.*, *No podcasts — subscribe in the Quaver
app*, *Set a PIN first*, *Database is not ready*) are short information, so they're toasts.

### Toast

- A card at the bottom, centred, as wide as its text (up to the screen less 12 px each side): the accent dot, then
  the text in 17 Inter (Line) or 15 Inter (Orbit). Two lines at most; the second is cut with *…*.
- It slides up in 150 ms (eased), stays, and slides back down in 150 ms, all within the caller's time. For a short
  time the slides take a quarter of it each.
- The strip behind it (the bottom 80 rows) is kept in a buffer and put back each frame, and once more at the end.
  Nothing is redrawn by the screen below and nothing is marked dirty, so there's no blank frame or flash. If the
  screen behind changes while the toast is up (the clock, the progress bar on Now Playing), the change is taken in
  and put back with it.

### Panel

- A card in the middle of the area under the status bar, 160–280 px wide. The first line of the message is the
  title in 23 Inter SemiBold (Line) or 23 Inter Display SemiBold (Orbit), if it fits. The rest is wrapped in the
  body font, up to as many lines as fit; the last is cut with *…*. A progress bar in the accent sits at the bottom,
  on a track of the text colour at 18 %.
- The screen behind is dimmed: towards black in Dark (to 37.5 %), half way to white in Light. A panel drawn again
  (a progress, at most every 50 ms by stock's own limit) dims the saved screen again rather than the screen, so it
  never gets darker. It only grows while it's up, so it doesn't jitter as the text changes.
- When it ends, the screen's viewport is marked dirty, as stock does, so the screen behind draws itself again.
  A progress panel does this only at its last step.
- **Dim, not blur.** Nobody can measure on an H2 yet. Each panel draw already makes three passes over the screen
  (taking in what changed, dimming it back, keeping what's shown). A separable box blur adds two more passes, with
  each pixel split into its three channels and summed over the radius. That's about 76,800 px × 2 passes × ~40
  cycles: ~6 M cycles, ~6 ms at 1008 MHz if the framebuffer were in cache. It isn't (320 × 240 × 2 = 150 KB), so
  memory makes it several times that, near the 30 ms limit, and that cost comes on every progress step in the
  thread doing the work (a database scan, a playlist load). Dimming is one shift and mask per pixel. Worth trying
  once it can be timed on the player.

### Look

- Colours from `quaver_get_look()`: Line or Orbit, Light or Dark, the accent. Surface: the text colour at 9 % over
  the background in Dark; in Light, the background mixed 75 % towards white, so the card stands out from the paled
  page. A 1 px border of the text colour at 16 % (Dark) or 24 % (Light). Corners 12 px, like Home's cards,
  anti-aliased.
- Fonts: only the theme's own, already loaded by its skins (`quaver_loaded_font()`, as the Sleep Timer picker does).
  It never calls `font_load()`: while music plays that shrinks the audio buffer (B1-T31). Without them (a non-Quaver
  theme) the UI font is used. The UI font setting isn't changed.

### When it's the stock box

`quaver_splash()` returns false and stock draws its box as before: with the screen off (`lcd_active()`), while
another message is up (a second thread), on a build that isn't 16-bit colour with one screen, or when a toast
wouldn't fit in its strip with a very large font. It never blocks: a toast sleeps only for its caller's time, and a
panel draws and returns. It allocates nothing: its buffers (410 KB, two full-screen copies for the panel and two
80-row strips for the toast) are static, so low memory can't make it fail.

### For other screens (B1-T80)

The panel's parts are kept apart from splash's arguments: `draw_panel(text, parts)`, where `parts` has the progress
bar (`current`, `total`) and an optional `footer` line in the accent under the text (for a yes/no screen's two
choices). The dimming (`layer_*`), colours (`get_colours()`), fonts (`font_of()`) and text (`text_clean()`,
`text_layout()`) are separate functions, so a yes/no screen can use them without a `va_list`.

A third form, `quaver_choices()` (BSA-T07), puts up to four options in a row of pills, with the selected one in the
accent and **BACK** with its label under them. The wheel moves the selection and OK picks it. It runs its own input
loop and turns the skinned status bar off while it's up. The briefing's clothing question uses it; see "Briefing:
the clothing question (BSA-T07)".

### Yes/no questions (B1-T80)

Every yes/no question (`gui_syncyesno_run()`, `_w_title()`, `_w_tmo()`, `yesno_pop()`, `yesno_pop_confirm()`) is the
same panel, with the two choices under the text. A hook in `apps/gui/yesno.c` hands over the drawing
(`quaver_yesno()`) and the message after the answer (`quaver_yesno_result()`). The input, the timeout, the voice and
the result stay stock.

- **Text:** the question's lines, one under the other. The first is the title if it fits on one line in the title
  font (*Delete?*, *Database is not ready*). The rest wraps in the body font, a long file name too (broken mid-word
  when it has no spaces). The panel grows up to the area under the status bar; past that, the last line is cut
  with *…*.
- **Choices:** a line, then **OK Yes** and **BACK No**: the button's name in a small chip (13 Inter Medium Caps in
  Line, 14 JetBrains Mono in Orbit), then what it does. Yes has an accent chip and its label in the accent. No has
  a chip in the track colour and its label in the text colour. They say what stock says (*PLAY = Yes*, *Any Other
  = No*): on the H2, PLAY is the OK button (`keymap-erosq.c`, `ACTION_YESNO_ACCEPT`), and any other button answers
  no.
- **A timed question** (`_w_tmo` with a default) shows the seconds left after the choice it falls to, in a muted
  colour (*Yes 8s*). Room for them is kept, so the panel doesn't move as they count down.
- **Drawn again every half second** by yesno.c (for the time left and the status bar). Each draw takes in only
  what changed under the panel since it last drew, so the status bar and a track change underneath cause no
  flicker. The screen's viewport is marked dirty as stock does, so it's drawn again when the question goes.
- **After the answer**, stock shows the caller's message for a second (*Deleted*, *Kept*). Information is a
  toast over the screen as it was, no longer dimmed. It's shown at once, without the slide, because yesno.c's
  own second is its time and sliding would make it longer. Anything else is a panel (same rule as messages):
  *Deleting…* with the path under it is a panel, since its first line ends in *…*.
- **Fallback:** another thread's message or question up at the same time gets the stock drawing. With the LCD
  asleep nothing is drawn; it's drawn again within half a second of waking (drawing stock's box then would put it
  behind the panel). It uses the same buffers as messages, with no new memory.
- When a question starts on a screen without the theme's status bar (a full-screen skin), stock's
  `viewportmanager_theme_enable()` clears that screen first, so the panel sits over the plain background. That's
  what stock shows too.

Screenshots (`screenshots/yesno/`): a short question, a long one with a path that wraps, a timed one, the busy
result after OK (*Deleting…*, a panel) and the toasts after OK and BACK (*Deleted*, *Kept*; the short question's
results are test messages).

| | Short | Long | Timed | After OK: busy | After OK | After BACK |
|---|---|---|---|---|---|---|
| Line Dark | ![](screenshots/yesno/line-dark-short.png) | ![](screenshots/yesno/line-dark-long.png) | ![](screenshots/yesno/line-dark-timed.png) | ![](screenshots/yesno/line-dark-result-busy.png) | ![](screenshots/yesno/line-dark-result-yes.png) | ![](screenshots/yesno/line-dark-result-no.png) |
| Line Light | ![](screenshots/yesno/line-light-short.png) | ![](screenshots/yesno/line-light-long.png) | ![](screenshots/yesno/line-light-timed.png) | ![](screenshots/yesno/line-light-result-busy.png) | ![](screenshots/yesno/line-light-result-yes.png) | ![](screenshots/yesno/line-light-result-no.png) |
| Orbit Dark | ![](screenshots/yesno/orbit-dark-short.png) | ![](screenshots/yesno/orbit-dark-long.png) | ![](screenshots/yesno/orbit-dark-timed.png) | ![](screenshots/yesno/orbit-dark-result-busy.png) | ![](screenshots/yesno/orbit-dark-result-yes.png) | ![](screenshots/yesno/orbit-dark-result-no.png) |
| Orbit Light | ![](screenshots/yesno/orbit-light-short.png) | ![](screenshots/yesno/orbit-light-long.png) | ![](screenshots/yesno/orbit-light-timed.png) | ![](screenshots/yesno/orbit-light-result-busy.png) | ![](screenshots/yesno/orbit-light-result-yes.png) | ![](screenshots/yesno/orbit-light-result-no.png) |

Every changed frame of a timed question while tracks change underneath (simulator, Line Dark): only the time left
and, once, the status bar change; the *Timeout* toast slides over it and away; then the default answer runs.
![](screenshots/yesno/timed-frames.png)

### Screenshots

Toast over Home, a list and Now Playing; a busy panel (*Shutting down*); an error panel with a title; a progress
panel; a long toast cut at two lines. In `screenshots/messages/`.

| | Home | List | Now Playing | Busy | Error | Progress | Long |
|---|---|---|---|---|---|---|---|
| Line Dark | ![](screenshots/messages/line-dark-toast-home.png) | ![](screenshots/messages/line-dark-toast-list.png) | ![](screenshots/messages/line-dark-toast-nowplaying.png) | ![](screenshots/messages/line-dark-panel.png) | ![](screenshots/messages/line-dark-error.png) | ![](screenshots/messages/line-dark-progress.png) | ![](screenshots/messages/line-dark-long.png) |
| Line Light | ![](screenshots/messages/line-light-toast-home.png) | ![](screenshots/messages/line-light-toast-list.png) | ![](screenshots/messages/line-light-toast-nowplaying.png) | ![](screenshots/messages/line-light-panel.png) | ![](screenshots/messages/line-light-error.png) | ![](screenshots/messages/line-light-progress.png) | ![](screenshots/messages/line-light-long.png) |
| Orbit Dark | ![](screenshots/messages/orbit-dark-toast-home.png) | ![](screenshots/messages/orbit-dark-toast-list.png) | ![](screenshots/messages/orbit-dark-toast-nowplaying.png) | ![](screenshots/messages/orbit-dark-panel.png) | ![](screenshots/messages/orbit-dark-error.png) | ![](screenshots/messages/orbit-dark-progress.png) | ![](screenshots/messages/orbit-dark-long.png) |
| Orbit Light | ![](screenshots/messages/orbit-light-toast-home.png) | ![](screenshots/messages/orbit-light-toast-list.png) | ![](screenshots/messages/orbit-light-toast-nowplaying.png) | ![](screenshots/messages/orbit-light-panel.png) | ![](screenshots/messages/orbit-light-error.png) | ![](screenshots/messages/orbit-light-progress.png) | ![](screenshots/messages/orbit-light-long.png) |
| Orbit Dark, pink | ![](screenshots/messages/orbit-dark-pink-toast-home.png) | ![](screenshots/messages/orbit-dark-pink-toast-list.png) | ![](screenshots/messages/orbit-dark-pink-toast-nowplaying.png) | ![](screenshots/messages/orbit-dark-pink-panel.png) | ![](screenshots/messages/orbit-dark-pink-error.png) | ![](screenshots/messages/orbit-dark-pink-progress.png) | ![](screenshots/messages/orbit-dark-pink-long.png) |

The stock box, for comparison: ![](screenshots/messages/stock.png). A toast's frames over a list as it slides in and
out, from the simulator: ![](screenshots/messages/toast-frames.png).

## Keyboard: the ring (B1-T82)

Wherever text is typed (a mix's name, a new playlist, a search, renaming a file, a plugin's text box), Quaver's own
keyboard replaces Rockbox's grid. It's drawn by `apps/quaver_keyboard.c`. A one-block hook at the top of
`kbd_input()` (`apps/recorder/keyboard.c`) hands over every call with no caller-supplied layout. A caller with its
own layout (some plugins) still gets the stock keyboard. Callers aren't changed: the result is stock's (0 accepted,
-1 cancelled, with the same *Cancelled* message).

The characters sit round a circle in the Pomodoro and Sleep picker's place, under the status bar. Space is at 12
o'clock in every mode, the rest clockwise. The selected character sits in an accent disc. On the thin track outside
the characters, an accent arc marks its slot, as a lit dash does on the Pomodoro's ring. The middle shows the mode,
the text with an accent cursor, and *HOLD OK FOR DONE*.

| Button | Does |
|---|---|
| Wheel | Moves round the ring, clockwise forward (the wheel alone does) |
| OK | Types the selected character at the cursor |
| Hold OK | Done: the text as it is |
| MENU | The next mode: **abc** → **ABC** → **123** → **#+=** → abc. The selection stays at the same angle, so space stays space. In ABC once a capital is typed there, straight back to abc (B1-T87) |
| BACK | Deletes the character before the cursor; held, it keeps deleting. With the text empty, a fresh press cancels (a hold that empties it doesn't) |
| PREV / NEXT (rewind / skip) | Moves the cursor left / right; held, it repeats (B1-T85) |
| VOL +/- | The volume, as everywhere else (B1-T85) |
| POWER | Cancels, as stock's keyboard (its keymap, `CONTEXT_KEYBOARD`, maps it on the press) |

- **The modes:** a–z, A–Z, 0–9, and all 32 printable ASCII symbols, in the order of `ring_chars[]`: the common
  ones first (`. , - _ ' ! ? @ # $ % & *`), then brackets and the rest. That covers names, searches and passwords.
  The mode's name shows in the accent above the text.
- **Starting mode:** an empty field opens in ABC for one letter, then switches to abc (a name's capital; a search is
  case-insensitive anyway). A field with text opens in abc. MENU ends the one-letter capital.
- **ABC as a shift (B1-T87):** after a capital is typed in ABC, MENU goes straight back to abc rather than on to 123.
  With none typed since ABC came, MENU carries on to 123, so digits and symbols are still two or three presses away.
  Several capitals in a row stay in ABC until MENU (`upper_typed`, cleared on every mode change). The empty field's
  one-letter capital already drops to abc by itself after its letter, so the two don't meet; a MENU before that
  letter goes on to 123 as before. A capital deleted again still counts as typed. Space doesn't count.
- **Wheel direction:** clockwise is forward whatever *Scrolling* is set to (USA-T08). Natural scrolling turns the
  wheel round where the content moves under a fixed selection. Here the selection moves round a ring that stays
  still, as on Line's Home, which B1-T38 left clockwise for the same reason.
- **Long text:** in Line's 23 px font while it fits inside the ring, then in the 17 px one. Too wide for that too,
  it shows the part round the cursor, as much as fits before it, with "…" where some is hidden.
- **UTF-8:** the ring types ASCII. A delete or a cursor step takes a whole character, so *é* and other non-ASCII
  characters already in the text stay as they were. Nothing typed goes past `buflen - 1` bytes; a full text ignores OK.
- **The cursor and volume buttons (B1-T85):** stock's keymap (`CONTEXT_KEYBOARD`) has PREV/NEXT as
  `ACTION_KBD_UP`/`DOWN`, with repeats, and VOL+/- as `ACTION_KBD_CURSOR_LEFT`/`RIGHT`. The keyboard takes the first
  pair as the cursor and the second as `adjust_volume(±1)`, as the Pomodoro screen, the Sleep picker and the text
  viewer do (B1-T75 keeps it as the playing kind's volume), so the keymap isn't changed. That keymap maps only a
  volume button's press, so a held one's repeats arrive as `ACTION_UNKNOWN`; the keyboard reads their button
  (`get_action_statuscode()`) and keeps stepping, as in lists. Nothing on screen shows the volume, as in those screens.
- **Buttons don't leak:** the rest of a hold OK, and the release of the BACK that cancelled, are eaten
  (`action_wait_for_release()`), so the screen under it doesn't take them as its own hold OK or BACK.
- **The status bar:** turned on and drawn first, whatever the caller had (as PT-T15 does for the Pomodoro screen), then
  off while the keyboard shows. A screen over it (the Pomodoro's return) redraws it on `ACTION_REDRAW`.
- **Fonts and colours:** Line's, already in memory (`quaver_loaded_font()`): 17 px Inter on the ring and for the mode,
  23 px Inter SemiBold for the text, 13 px Inter Medium Caps for the hint. Line's accent whatever the theme (as the
  Pomodoro screen), its divider colour for the track, dark and light.
- **Not done:** voice (stock spells each character with *Voice menus* on), morse input, and Hangul composition.

Checked in the simulator: renaming a mix (*a|b:c\d #1 Café*: BACK took *é* whole, a digit typed after it saved as
*…Café2*), *New Playlist…* from the Now Playing menu (empty, ABC then abc: *Road* made `/Playlists/Road.m3u8`), and a
database search (*Win* found *Open Window*; Quaver's Music menu has no *Search*, so for this test only the sim's
`tagnavi.config` had stock's *Search by… → Title* added). Holding BACK emptied a name without cancelling, then one
press cancelled. 16 letters typed onto an 18-byte name in a 32-byte buffer stopped at 31 bytes. Each mode in dark and
light, an empty field, and long text, in `screenshots/keyboard/`:

| | abc | ABC | 123 | #+= |
|---|---|---|---|---|
| Line Dark | ![](screenshots/keyboard/line-dark-abc.png) | ![](screenshots/keyboard/line-dark-upper.png) | ![](screenshots/keyboard/line-dark-digits.png) | ![](screenshots/keyboard/line-dark-symbols.png) |
| Line Light | ![](screenshots/keyboard/line-light-abc.png) | ![](screenshots/keyboard/line-light-upper.png) | ![](screenshots/keyboard/line-light-digits.png) | ![](screenshots/keyboard/line-light-symbols.png) |

An empty field (ABC for its first letter): ![](screenshots/keyboard/line-dark-empty.png). Long text, in the smaller
font with "…": ![](screenshots/keyboard/line-dark-long.png).

## Screenshots

From the simulator (`tools/quaver-screenshots.sh build-sim`), in `screenshots/<style>/<mode>/`.

**Switching** (one session on a fresh card): `orbit/dark/first-boot.png` shows the compiled defaults as they were in
B1-T30 (Orbit Dark; since B1-T32 a fresh card starts in Line Dark, and these were not retaken). Each other theme has `appearance.png` (the menu after choosing it) and `switched.png` (the main menu in the
new theme).

| First boot | → Orbit Light | → Line Light | → Line Dark |
|---|---|---|---|
| ![](screenshots/orbit/dark/first-boot.png) | ![](screenshots/orbit/light/switched.png) | ![](screenshots/line/light/switched.png) | ![](screenshots/line/dark/switched.png) |

**Tours** (a fresh session per theme):

| Screen | Line Light | Line Dark | Orbit Light | Orbit Dark |
|---|---|---|---|---|
| main-menu | ![](screenshots/line/light/main-menu.png) | ![](screenshots/line/dark/main-menu.png) | ![](screenshots/orbit/light/main-menu.png) | ![](screenshots/orbit/dark/main-menu.png) |
| music | ![](screenshots/line/light/music.png) | ![](screenshots/line/dark/music.png) | ![](screenshots/orbit/light/music.png) | ![](screenshots/orbit/dark/music.png) |
| recently-added | ![](screenshots/line/light/recently-added.png) | ![](screenshots/line/dark/recently-added.png) | ![](screenshots/orbit/light/recently-added.png) | ![](screenshots/orbit/dark/recently-added.png) |
| artists | ![](screenshots/line/light/artists.png) | ![](screenshots/line/dark/artists.png) | ![](screenshots/orbit/light/artists.png) | ![](screenshots/orbit/dark/artists.png) |
| artist-albums | ![](screenshots/line/light/artist-albums.png) | ![](screenshots/line/dark/artist-albums.png) | ![](screenshots/orbit/light/artist-albums.png) | ![](screenshots/orbit/dark/artist-albums.png) |
| album | ![](screenshots/line/light/album.png) | ![](screenshots/line/dark/album.png) | ![](screenshots/orbit/light/album.png) | ![](screenshots/orbit/dark/album.png) |
| now-playing | ![](screenshots/line/light/now-playing.png) | ![](screenshots/line/dark/now-playing.png) | ![](screenshots/orbit/light/now-playing.png) | ![](screenshots/orbit/dark/now-playing.png) |
| settings | ![](screenshots/line/light/settings.png) | ![](screenshots/line/dark/settings.png) | ![](screenshots/orbit/light/settings.png) | ![](screenshots/orbit/dark/settings.png) |
| usb | ![](screenshots/line/light/usb.png) | ![](screenshots/line/dark/usb.png) | ![](screenshots/orbit/light/usb.png) | ![](screenshots/orbit/dark/usb.png) |
| usb-firmware | ![](screenshots/line/light/usb-firmware.png) | ![](screenshots/line/dark/usb-firmware.png) | ![](screenshots/orbit/light/usb-firmware.png) | ![](screenshots/orbit/dark/usb-firmware.png) |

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

## Companion: known cards and settings for the next sync (B1-T54)

The companion keeps a list of every card it has seen in `cards.yaml` in its config folder
(`companion/internal/known`). An entry is keyed by the card's `device.yaml` id and holds:

- the name, the last mount path, first and last seen, the firmware version;
- the last sync's time and a one-line result (`sync.Summary`: *added 12, removed 3*, *failed: server*), and whether
  it failed;
- copies of `device.yaml` and of the player settings (`config.cfg` with the `.resume.cfg` sound settings, and the
  card's own `pending-settings.cfg`), so both can be shown and edited while it's unplugged;
- `pending`: changes made on this computer while it was unplugged. `pending.device` is the whole edited
  `device.yaml`, and `pending.fields` the yaml paths that differ from the copy (`transcode.format`,
  `podcasts.keep`; a list such as `libraries` is one field). `pending.player` is player settings, validated as
  `quaver settings set` validates them, each with `seen`: the player's value as this computer last saw it
  (USA-T12, below);
- `kept`: the player settings the last write dropped because the player's were newer (USA-T12).

**Who writes it.** Every writer takes an `flock` on `cards.yaml.lock` and replaces the file atomically:
- the agent, as it detects a card (`agent.Agent.Seen`) and loses one;
- the terminal UI, as Home scans;
- the CLI, when it picks a card (`--device`, `--card`, or the only one plugged in), in `quaver status` and
  `quaver cards`;
- every sync, at the end (`Session.Finish`), or when it fails to start. A dry run records nothing.

A card that's plugged in and unchanged has its last-seen time rewritten at most once a minute.

**Applying.** Pending changes are written to the card as soon as it's seen (`Registry.Observe`, unless a sync holds
its lock) and, failing that, by the sync itself, after it takes the lock and before it reads `state.json` and plans
(`sync.Open` → `applySaved`). Device changes are merged one field at a time (`known.Merge`): the card's current
`device.yaml`, with each edited field set from the edit. If the card's `device.yaml` differs from the copy (another
computer saved it), the edited fields still win, the rest stays as on the card, and the log notes it. Player
changes go into the card's `pending-settings.cfg` through `devsettings.Queue`, so the player applies them as in
*Settings from the companion*, except those the player changed since (*The newest change wins*, below). After both
are written, `pending` is cleared and the copies refreshed. A dry run
plans with the merged `device.yaml` in memory and writes nothing.

**Settings screens.** `known.PlayerSettings` is the player settings of a mounted card (`OnCard`: the card's files)
or of an unplugged one (`Unplugged`: the copy, with `pending.player` shown as pending). The terminal UI's *Player
settings* and `quaver settings` use either, so every command works on both. Saving to a card that has gone (its
`device.yaml` missing) falls back to `Unplugged`, if this computer knows the card.

**Live Home.** Home looks at the mount folders once a second while it's on top: a `device.Detect` of the roots,
reduced to a signature (mount, managed, firmware). Only a changed signature runs the full scan (names, state,
free space, the list of cards). Cards that were connected at the last scan and are gone are marked last seen now.
The poll messages go to Home even under another screen, and Home ignores them there; it rescans when it's back on
top. The agent's control socket was the other choice, but it only carries sync runs, and the terminal UI often
runs without an agent. A poll works the same either way, and a `readdir` of two or three folders a second costs
nothing. `Env.Poll` sets the interval, and tests switch it off and probe by hand.

**Remove** (`d` on Home for an unplugged card, `quaver cards remove`) deletes the entry and its pending changes.
It never touches the card, and the card is listed again the next time it's plugged in.

### The newest change wins (USA-T12)

A player setting changed on a computer while the card is unplugged waits in `cards.yaml` for the card's next sync.
The player may change the same setting meanwhile, and its change is then the newer one. Writing the computer's into
`pending-settings.cfg` would undo it, so the companion compares values, not times: the player's clock may be wrong,
and the computer's isn't the player's.

- **What the computer saw.** `QueuePlayer` records each change with `seen`, the setting's value in the copy (the
  player's settings with the card's own pending file over them; `set: false` when it isn't in them, its default).
  Changing the same setting again keeps the first `seen`, since the copy is the same until the card is seen.
- **At the write** (`Registry.Apply`, from a sync or as soon as the card is seen), each queued change is compared
  with the card's settings now, the same way (`devsettings.Read`, with any pending file still on the card over
  them):
  - **unchanged** since `seen`: the computer's is the newer change, and it's queued;
  - **changed**: the player's (or another computer's, already written to the card) is newer, so it's kept, and the
    computer's is dropped;
  - **the same value** as the computer's: nothing to do, and nothing is said.
- **Said.** `Applied.Kept` lists the dropped changes. The sync's result has `PlayerKept` (*Kept the player's newer
  Theme (Orbit)*), which `quaver sync`, the terminal UI's sync screen and the notification show. The card's entry
  keeps them in `kept` for *Player settings*, until a setting is next changed on this computer.
- **No firmware step.** Once a change is in `pending-settings.cfg`, the player applies it at the unplug or the next
  boot, before anyone can change a setting on it, so the check at the write is the last that matters.
- **The card's settings are current when it mounts.** A setting accepted on the player is saved at the next storage
  idle, which `system_flush()` forces when USB connects. The sound settings in `.resume.cfg` (volume, pitch, speed)
  are written only every 15 minutes unless a settings save is due, so `quaver_usb_screen_enter()` asks for one and
  runs it, still before the USB acknowledge: `config.cfg` is written if a setting changed, and `.resume.cfg` always.
  That's Quaver code, not a core change.
- **`.new` files.** The firmware writes `config.cfg.new` and `.resume.cfg.new`, and renames them over `config.cfg`
  and `.resume.cfg` only at its next boot (`settings_load()`). `devsettings.Read` reads a `.new` file when there is
  one: it's the newer, and it's whole.
- **Between computers.** Queued changes don't travel in `settings.json`: each computer's reach the card only through
  its own sync, and the card's settings are what they're compared with. A change another computer wrote first is
  newer than what this computer saw, so it's kept.
- **Known limit.** If the player changes a setting and then back to the value the computer saw (A→B→A), the change
  can't be seen, and the computer's applies. A change queued before USA-T12 (no `seen`) applies as before.
- **Tests.** `internal/known/newest_test.go` (both orders, defaults, two computers, the limit, with the computer's
  clock in 1971) and `TestSyncKeepsPlayersNewerSetting`. `tools/quaver-settings-newest-test.sh` runs the simulator
  with the companion's code between its USB connections: a volume change on the player just before USB is on the
  card, kept over a change queued earlier on the computer; and the computer's change, queued after it saw the
  player's, is applied. Without the flush on connect, its first check fails.

## Companion: settings on the card (DB-T08)

The companion's settings travel on the card, so a change made on one computer reaches the others without a
network (`companion/internal/cardsettings`). Each setting is an item of its own with the time of its last change.
When a computer and a card meet, the newer change of each item wins, and both get the result.

**Files.** `.quaver/settings.json` on the card (written as `state.json` is: flushed, atomic, the copy before as
`.bak`), and `settings-sync.json` in the config folder (mode 0600), which has this computer's id, its copy of the
document, its settings as they were when last looked at (`seen`), and the last merge with each card. `config.yaml`
and `briefing.yaml` stay what the rest of the companion reads and writes.

```json
{
 "version": 1,
 "items": {
  "podcast/https://example.com/feed.xml": {
   "value": {"feed_url": "https://example.com/feed.xml", "title": "Example"},
   "updated_at": "2026-12-17T05:30:00.123Z",
   "updated_by": "<computer id>",
   "created": "<computer id>@<time>"
  },
  "setting/channel": {"deleted": true, "updated_at": "…", "updated_by": "…"}
 },
 "computers": {"<computer id>": "<host name>"}
}
```

| Key | Item |
| --- | --- |
| `server/<url>\|<username>` | a server: name, URL, username |
| `podcast/<feed URL>` | a subscription |
| `setting/<name>` | `channel`, `auto_update_firmware`, `update_check`, `podcasts.cache` |
| `briefing-section/<id>` | a briefing section |
| `briefing/order` | the sections' ids, in order; a section not in it goes last |
| `briefing/<name>`, `briefing/<part>/<name>` | the rest of `briefing.yaml`, one field each (`briefing/profile/about`, `briefing/writer/model`) |
| `kids/item/<kind>:<path>` | a Kids Mode item a child may play (KM-T03); its time is when it was allowed or removed |
| `kids/volume_max`, `kids/daily_minutes`, `kids/bedtime`, `kids/pin` | Kids Mode's limits, and the PIN's salt and hash |

An item that isn't there is the setting's default. Putting a setting back to its default is therefore a delete, and
deletes are tombstones, kept for 90 days. A computer or card that stays away longer can bring a deleted item back.

**Merge rules** (`doc.go`; the order of merges makes no difference):
- the later `updated_at` wins; at the same time, the higher computer id; from one id, the greater value;
- a change always gets a time after the one the item had, even if this computer's clock is behind, so an edit of
  something you've seen wins over it. The bump is per item: a computer with its clock in 2099 doesn't drag every
  other item there. Times more than 5 minutes ahead are logged;
- an item of a kind this version doesn't know is carried along. A file with a higher `version` is left alone.
  A briefing section of an unknown kind waits on the card for an upgrade, and a briefing that wouldn't pass
  `briefing.Config.Validate` isn't written here.

**When a change gets its time.** `config.Save` calls `config.OnSave`, which compares the files with `seen` and
stamps what differs. An edit nothing stamped (an older companion, an editor) is stamped when a new companion next
looks, with the time its file was last saved. That is closer to the truth than "now", which would make a
week-old edit beat yesterday's on another computer. If the file was saved again since for something else, the edit gets that later
time. A file that's missing or blank deletes nothing: the computer is new, or was reset. A file that can't be
parsed stops the merge before anything is written. Code that writes `briefing.yaml` calls `config.Saved()`
afterwards.

**When it merges.** Before every sync, ahead of the server's client and the plan, so the sync uses the result
(`ownerConfig.Open`, the terminal UI's `connect`, `quaver sync`); when the agent sees a card; and every couple of
seconds while the terminal UI is open, for each card that isn't being synced. A dry run doesn't merge. Nothing is
written when nothing changed. This computer's files are written first, then the card: a merge that stops halfway
is finished by the next one. A failure never stops a sync; it's in the log.

**Several programs, one file.** The terminal UI may have loaded `config.yaml` an hour before a card changed it.
Saving that old copy would undo the card's changes and stamp the undoing as new. So `config.Save` writes only what
changed since the load onto the file as it is now, under a lock (`settings.lock`), and the terminal UI reloads
(`config.Reload`), except under a form or a question, which are about a list's index.

**What isn't in `settings.json`** (`private.go`), checked by `share` on everything written to a card *and* everything
read from one. The first two kinds travel in the card's vault once there is one (SET-T01, below), and the rest only
in this computer's profile there (SET-T02, below):
- passwords and API keys: they're in the keychain, never in these files. In `briefing.yaml`, any field with a word
  such as `key`, `token`, `secret`, `password`, `auth` or `headers` in its name, at any depth;
- private links: URLs with a user, password or token-like parameter in them, calendars' (ICS) URLs, and Instapaper's feed.
  The rest of the item travels, with the names of the missing fields in `held`, so the other computer can ask.
  A `url` section's
  `headers` travel only as a list of names (their values are in the keychain);
- this machine's, which are in its profile (below, SET-T02): `auto_sync`, `notify` (a server and a laptop differ), the briefing's `schedule` (made by the computer the card is left plugged into, DB-T07), `watch_paths`, `auto_mount`, `update_feed`, and fields named `path`, `dir`, `cache`, `command`,
  `script`, `binary` and the like; outside sections also `url`, `endpoint`, `host`, `port` (the local Ollama);
- `command` sections, whole.

The names are a rule for new settings too: a private one needs one of those words in its name (and a test). Because
the rule also covers what's read, `settings.json` can't bring a command to run, a firmware feed, or an address to
send a briefing to. A merge keeps this computer's private fields of an item it takes from the card.

**Servers are removed one computer at a time.** Signing out of a server, or removing it, makes no tombstone: the
others keep it, so it stays on the card. The computer remembers it in `settings-sync.json` (`removed`) and doesn't
take it back from a card, by a merge or a pull, until the user adds it again there. A server tombstone found on a
card is ignored. A server's URL and username are its key, so changing either on one computer adds the new one to
the others, which keep the old one too. Removing a server from every computer is a separate action, believed only from
the vault (SET-T04, below).

**Two sections, one id.** Section ids are numbered (`news-2`), so two computers can each add a different section
with the same id. `created` tells them apart: if they were made apart and read different URLs, the computer that
meets the card second renames its own.

**Card settings.** `device.yaml` is already on the card, without the logins in its URLs (SET-T01), and edits to an unplugged card wait in `cards.yaml` (see
above). Those stay as they are.

## Companion: the vault (SET-T01)

Secrets travel between computers too, in one encrypted file on the card, `.quaver/vault.json`, once the user has
chosen a passphrase (`quaver vault create`). The passphrase is typed once on each computer. Without one, nothing
changes: secrets stay off the card, and nothing asks the keychain for them.

**Two packages.** `internal/vault` has the file, the keys and the passphrase, and doesn't know what's inside.
`internal/cardsettings` decides which settings go there and merges them: `secrets.go` (the items) and `vault.go`
(the merge and the commands). Callers use `cardsettings.Store`: `CreateVault`, `UnlockVault`,
`ChangeVaultPassphrase`, `ResetVault`, `RepairVault` and `VaultStatus`; `Merge` does the rest. `Report.Vault` is the
state (`vault.None`, `Locked`, `Open`, `Damaged`, `Newer`).

**The file.**

```json
{
 "format": "quaver-vault", "version": 1, "id": "<vault id>",
 "kdf": {"name": "argon2id", "time": 3, "memory_kib": 65536, "threads": 4, "salt": "<16 bytes>"},
 "nonce": "<24 bytes>",
 "ciphertext": "<base64>"
}
```

- The key is Argon2id of the passphrase (NFC, so é is the same from every keyboard), with RFC 9106's second
  recommended parameters. The parameters are read from the card, so they're bounded (8 to 256 MiB, 1 to 16 passes and
  threads): a bad file can't exhaust a server's memory.
- The cipher is XChaCha20-Poly1305 (`golang.org/x/crypto`) with a new random nonce for each write. Everything before
  `ciphertext` is authenticated with it. A field this version doesn't know makes the file damaged, because it
  wouldn't be authenticated.
- Inside: `{"set": <when the passphrase was chosen>, "data": <document>}`, padded with spaces to a multiple of 4 KiB.
  The document is `settings.json`'s: items, times, tombstones, the same `merge`.
- It's written as `settings.json` is (`config.WriteBackup`), and only when its contents changed. A damaged file
  whose backup opens is put right from it, and the user is told.

**The items.**

| Key | Item |
| --- | --- |
| `secret/server/<url>\|<username>` | a server's password or API key |
| `secret/<keychain account>` | a `url` section's header value, the AI writer's key, a cloud voice's key |
| `private/<a settings.json key>` | the private fields that item leaves out, in its shape (`secretsOf`): calendar and Instapaper links, a section's URL with a token |
| `removed/server/<url>\|<username>` | a server that was removed everywhere (SET-T04); its value is the server |
| `podcast/…`, `server/…`, `briefing/…` | an item whose own key is private: a feed or server with a login in its URL, an `api_key` typed into `briefing.yaml` |

An item of a kind this version doesn't know is carried along. What's one computer's own (`localWords`,
`addressWords`, `command` sections) isn't taken from these items, even in a vault: only from a profile that was
enabled on this computer (SET-T02). The AI writer's address is one of those, so its key arrives, and is used once
the same address is set there.

**The keys.** Each computer keeps the derived key in its keychain (`vault:<id>`), or in the 0600 `credentials.json`
where there's no keyring. The passphrase is never stored, logged or accepted as an argument. The last four keys of a
vault are kept: after a change of passphrase, a second card may still have the old one, and a computer that has both
keys rewrites it under the new one. `set` says which is newer, so a computer never goes back to the old passphrase.

**This computer's copy** is `vault.json` in the config folder: the document and what was last seen, as
`settings-sync.json` has for the other settings, encrypted with a random key of its own (`vault:local`). It can be
read while the card's vault is locked, so a change made then still gets its time and travels later.

**When a secret changed.** The keyring doesn't say. `keychain.Auto` notes the time of each `Set` and `Delete` in
`secret-times.json` beside it, with no hash of the value: a short password could be guessed from one. *That* it changed
is seen by comparing it with the encrypted copy. A change without a time (an older quaver, the keychain app) counts as
made when it's seen. A password with no time that meets a vault for the first time gives way to the vault's. A secret
that's missing without a noted removal isn't a delete: the keychain is new or was reset, and it's put back.

**States.**
- *Locked* (no key, or the passphrase was changed): the other settings sync, the vault isn't touched, and the user is
  told once what to do (`Report.Notes`; `told` in `settings-sync.json`). Nothing ever waits for a passphrase.
- *Damaged*, with no good backup, or *Newer*: left alone. `quaver vault repair` rewrites a damaged one from a computer that has its key.
- *Another id* than this computer's: locked until that card's passphrase is given. Then the two are merged through this
  computer, and each card keeps its own id and passphrase.
- *A card without a vault* gets this computer's, as it gets its settings.
- *Reset* makes a new id, salt and key, filled from this computer (and the old vault, if it was open).

**Servers.** Signing out of a server, or removing it, stays one computer's own (above), and so does removing its
password: the vault keeps it for the others.

**Removing a server everywhere** (SET-T04, `removed.go`) is `quaver vault remove-server`, or
`Store.RemoveServerEverywhere`. It puts a `removed/server/…` item in the vault, and takes the server and its password
out of both documents, this computer and the keychain. Each computer that opens the vault does the same.
- It needs an open vault: `vault.ErrNone`, `ErrLocked`, `ErrDamaged` or `ErrNewer` otherwise, and nothing changes. In
  `settings.json` such an item, like a server's tombstone, is dropped: anyone could write one.
- The item stays live while the removal stands, so a second card or an older companion that still has the server
  doesn't bring it back. Older companions carry the item along without acting on it: they keep the server.
- It's undone (the item becomes a tombstone) when the server is added again on a computer that had dropped it, or was
  added or given another password elsewhere after the removal. The computers that dropped it because of the
  removal (`dropped`) take it back. One whose user had signed out of it stays signed out.
- That write leaves no `vault.json.bak`, and no `settings.json.bak`: they'd still have the server.

**What's left off the card** (SET-T04). Without an open vault, an item with a secret in it stays on this computer.
`Report.LeftOff` and `VaultStatus.LeftOff` name each one and say why, never with the address: a podcast without a
title is named by its host. `Report.Notes` says it once for each (`told_left` in `settings-sync.json`), and again
after they've all been on the card. Passwords and header values in the keychain aren't listed: they never were on a
card without a vault. On a card whose passphrase was changed, only what changed since this computer last exchanged
something with it (`met`) is listed.

**Secrets and addresses.** `settings.json` can be edited by anyone with the card, so no secret may go to an address
that's read from it. A section's whole URL is in the vault if it has a token; header values are stored under their
host (`briefing.HeaderAccount`); a password under its server's URL; the AI writer's address doesn't travel; and Azure's region can't
change the domain its key goes to. A new section field that's secret by itself has to be tied to its URL's host in the same
way: `TestTamperedAddress` fails for one that's named like a secret.

**`briefing.yaml`** is 0600 once it has a private link or a login, or this computer has a vault (`briefing.Config.Save`),
and stays so.

**Logins in URLs.** A paid podcast's feed or a server's URL can have a login in it. `config.HideLogin` puts `***` in
its place in everything but `config.yaml` and the vault: `device.yaml`, `state.json`, `cards.yaml`, the sync's status
and the log (`sync.NewLogger` passes every line through `HideLogins`). `config.SameFeed` matches a hidden URL with the
real one. The next sync takes out what an older quaver wrote. An older companion can't match a hidden feed in
`podcasts.selected`, so for it a paid show that was chosen by name isn't selected.

**The terminal UI** merges every two seconds. With a vault that would read every secret from the keychain each time,
so a merge is skipped while the files are as the last one left them, for up to a minute (`wasQuiet`).

### Threat model

Protected: someone who finds, borrows or copies the card, then or later. They can read `settings.json` as before. Of
the vault they see that there is one, its id, when it was last written and its rough size, not which services are in
it. They can try passphrases offline, each costing 64 MiB and three passes. Hence at least 12 characters, and
generated ones of 6 words from 2048 (66 bits).

Someone who can write to the card can delete or damage the vault, or put an older copy back. They can't read it, change
it or add to it. An old copy doesn't undo anything on a computer that has the newer one, but a computer new to the
card would take the old values. Nor does it bring an old passphrase back.

Not protected:
- someone with the user's account on a computer: the keychain has the key and the secrets themselves, and
  `config.yaml` and `briefing.yaml` have the links;
- a secret after a passphrase change: whoever opened an older copy of the file has what was in it. Change the
  passwords too;
- `state.json`'s episode ids are SHA-1 of the feed's URL and the episode's id (B1-T39). A weak password in a feed's URL could
  be guessed from them; a token can't;
- files deleted from a card may be recoverable, `vault.json`'s earlier versions included. They're encrypted under the
  passphrase they had then.

## Companion: profiles (SET-T02)

A computer's own settings are a profile in the vault (SET-T01), which another computer can enable. The rules are in
`companion/internal/profile`, which touches no files. `cardsettings/profiles.go` reads and writes them, and
`quaver profile` is `cmd/quaver/profile.go`.

**Items.** Each setting is an item, so the newer change wins per setting, as in `settings.json`:

| Key | Item |
| --- | --- |
| `profile/<id>/name` | the name. A profile without a live one doesn't exist |
| `profile/<id>/setting/<name>` | a value: `agent/auto_sync`, `sounds/extra_dir`, `update_feed`, `briefing/schedule`, `briefing/<part>/<field>` |
| `profile/<id>/setting/section/<id>` | a program section, whole, with the id of the section it follows (`after`) |
| `profile/<id>/used-by/<computer id>` | the name of a computer that uses it: for the list, it enables nothing |

Which of the briefing's fields are a profile's is `private.go`'s rule: what `share` holds back, less the secrets. A
new setting with a local word in its name (`path`, `command`, `url`, …) is in the profile without more code. A value
a profile doesn't have isn't known to it, so the computer's own stays; a section it doesn't have is removed.

**On the computer**, `profile.json` (mode 0600) has the enabled profile's id and name, the values last applied
(`seen`), and what waits for an OK (`held`). It never travels, so no card can enable a profile.

**When they meet** (`Meet`, in `exchange` once the two vaults are merged, so at every sync and look at the card), what differs from `seen` is an edit made here, with its file's time, and goes to the
profile. If another computer changed the same value since, the later edit wins; if nobody did, this one counts even
with a slow clock. Then the profile's values come here. A computer without a profile gets one with its settings, so
the update changes nothing. One whose profile was deleted (a tombstone on the name) gets a new one the same way.
A profile the card just doesn't have (another card) is put there.

**Enabling** (`Offer`, then `Enable`) first meets, so the old profile has the latest. `Enable` refuses if the
profile's values aren't the ones that were shown. `profile.json` is written first without `seen`, then the
settings files, this computer's copy of the vault, `profile.json`, and the card. If it stops in between, the next meeting applies the profile again rather
than taking the old files for edits to it. The profile a computer leaves stays, even with
only defaults in it: it's the way back.

**Only from the vault.** `share` refuses a `profile/` key, so one put in `settings.json` by someone with the card isn't
read or carried along. The vault takes them as they are, since nothing is used before it's enabled. `quaver settings
pull` and `push` leave profiles to the ordinary merge. While the vault is locked, edits go to this computer's copy
and reach the card once it's open. With no vault, nothing is kept and nothing changes.

**What needs an OK on each computer** (`Asks`): `update_feed`, since it decides what's installed on the player and
here, and the two `cloud_consent`s. Another computer's change to one waits in `held`, and the computer keeps its own
update address, or no consent. Enabling the profile again agrees. Changing the setting here decides it, and that goes
to the profile.

**Programs ask too** (`programs.go`), for part of what can change in a section: a new one, one turned on, and any
change besides `quietFields` (`title`, `instruction`, `relevant_only`, `max_items`) and its place. So a field added later
asks until it's listed there, and the preview shows every field that asks. Meanwhile `held` has the section as it is
here: this computer's program, with the other's title and place, and off if the other turned it off. Retitling, moving
or turning it on or off here while it waits is done to the profile's section and the program goes on waiting;
otherwise a section that only moved down a place would send the old program back. Changing the program here, or removing the section,
decides it. A computer that lost `seen`, or stopped while enabling, no longer knows what was agreed, and asks again.

**A consent is for one provider.** Its value is the provider and address it was given for (`{"for": "azure
australiaeast"}`), and it's only applied when the briefing uses that. The provider itself travels in the open, in
`settings.json`, so `Moved` turns a consent off when a merge changes the provider or address, and the merge's notes say how to
agree again. `Settle` marks a consent that wasn't applied as held, so that its absence isn't taken for a withdrawal
and sent to the others.

**A shared schedule.** Each computer makes the briefing at its time, and the once-a-day rule (DB-T17) puts only the
first on a card. Another computer's later one for the same day doesn't replace it, as both were made that morning. The
cost is the work done twice, so the preview says so.

**No setting is local by accident.** `TestEveryFieldHasAClass` goes through every field of `config.yaml`,
`briefing.yaml` and `kids.yaml`. Each must be classed as shared, secret, in a profile, or here only with a reason. It
then changes each in turn and checks that it changes `settings.json`, the vault's secrets or the profile, as classed,
and that nothing private changes `settings.json`. The fields that stay
here: `sync_settings_to_card` and `sync_about_to_card`, which say what may travel. Kids Mode's `at` times and its
removed items travel as the items' own times and tombstones.

## Companion TUI: Sync to player (SET-T03)

The terminal UI's side of the vault and profiles (`internal/tui/player.go`, `passphrase.go`, `profiles.go`). It
calls `cardsettings.Store` as the commands do, with the UI's keychain (`Env.store`).

- **Sync to player** (`v` on Home, and Home's last line) says what's on the player and what isn't: the settings, the
  passwords and private links (the vault's state), and `VaultStatus.LeftOff`. Its actions follow the state: create
  (no vault), enter the passphrase or start again (locked), change it or open Profiles (open), write it again or
  start again (damaged).
- **Locked.** `mergeCards`, the UI's look at the cards every two seconds, keeps each card's `Report.Vault` in
  `Model.cards`. Home shows one line under a locked card (`v` enter the passphrase, `x` not now). `x` is kept in
  `Model.notNow` until quaver closes, or until the vault is open here (a later change of passphrase is news).
  Nothing pops up. `v` on such a card opens the prompt over Sync to player.
- **The passphrase** is typed into a masked field and lives in the prompt only until `enter`: then the field
  and the first copy are cleared before the work starts (a `tea.Cmd`, since a key takes a moment to make).
  `passphraseMsg` carries only the error. A generated one (`vault.Generate`) is shown on the prompt until it's
  used or replaced, and never again. Errors say what happened, never what was typed.
- **Unplugged**, every action runs on `Store.Unplugged`: an empty folder in the temp directory stands in for the
  card, and gets this computer's copies as a new card does (`cardsettings/status.go`). What changes there is in
  this computer's copies, and the next merge takes it to the real player. Afterwards it removes what the merge
  noted about the stand-in (`last`, `told`, `told_left`, and when the vault was `met`), so a real card is still
  told and listed as before. Entering a player's passphrase needs the player: its key comes from the salt in its file.
- **Messages** from the packages name commands (`quaver vault unlock`); `inTUI` puts "press v on Home" in their
  place.
- **Servers**: `d` signs out here only, as before (DB-T08). `x` is `RemoveServerEverywhere`, offered only with an
  open vault, otherwise the screen says why. Its question names the other computers (`Store.Computers`: the names
  in `settings.json`).
- **Profiles** lists them (this computer's marked ●, and who uses each), and `enter` shows one with
  `Store.Offer`: what's in it, then what enabling it changes here, by kind, the serious first. `y` is
  `Store.Enable`, which is refused if the profile changed since it was shown; on the one in use it agrees to
  what waits. `n`, `c`, `r` and `d` are `NewProfile`, `CopyProfile`, `RenameProfile` and `DeleteProfile`.

## Companion: mounting the card on a Linux server (B1-T70)

On a server nothing mounts the player: the agent does it with udisks (B1-T55). Someone following the install
steps may run `quaver` before the agent is installed, so the terminal UI, `quaver sync` and `quaver cards` mount
the card too (`device.LocalMount`, the agent's `Mounter`). They do it only when `agent.auto_mount` is on and the
agent isn't running, so two mounters don't race. A race can still happen while the agent starts: a mount that gets
udisks' `AlreadyMounted` uses the card where it is, and an unmount that gets `NotMounted` (another quaver looked at
the same stick and unmounted it first) isn't an error. Home mounts when it looks for cards: at the start and once a
second while it shows.

When no card is found, `Mounter.Disks` lists the filesystems on USB and removable disks with why each isn't a card
here, and the message gives the fix for that reason: udisksctl missing (install udisks2), polkit refusing (the
`50-quaver.rules` one-liner, fetched from GitHub so it works without a checkout), a stick without Quaver on it
(label it `QUAVER`), not FAT32, or auto-mount off. `watch_paths` is suggested only for a card mounted outside the
folders quaver looks in. `quaver agent status` lists the same, mounting first when the agent isn't running so the
reason is udisks' own.

## Companion: a damaged state.json (B1-T71)

A card unplugged without ejecting can lose the last write: on Linux the kernel reports a broken FAT cluster
chain and remounts read-only, and after `fsck.vfat` the file Quaver was writing is cut short. For `state.json`
that stopped every sync ("unexpected end of JSON input", reported as a Quaver bug).

- **Durable writes.** `config.WriteAtomic` writes a temp file beside the target, flushes it (`fsync`; Go uses
  `F_FULLFSYNC` on macOS, which a plain fsync isn't), renames it into place, then flushes the folder so the rename
  reaches the card too. Linux's vfat implements fsync on folders. A folder that can't be flushed (Windows,
  some FUSE or older exFAT drivers) doesn't fail a write that succeeded: the file itself is already flushed.
- **A backup.** `state.json` and `device.yaml` keep the copy before each save as `.bak` (`config.WriteBackup`:
  the current file is renamed to `.bak`, then the new one written). Whenever the write stops, one of the two is
  whole. `device.yaml` is only kept as the backup when it parses and has its id. `state.json` isn't read
  again at each save (it can be megabytes): the sync loaded it, or moved a damaged one aside first.
- **Loading.** `device.LoadStateFrom` reads `state.json`, else the backup (also when `state.json` is missing: a
  save stopped between its two renames). `config.LoadDeviceFrom` does the same for `device.yaml`, where empty,
  NUL-filled, not YAML, or without an id (every file Quaver writes has one) counts as damaged. The sync moves
  a damaged file aside as `<name>.broken-<time>` (never in a dry run) and writes `device.yaml` back from its
  backup.
- **Rebuild.** With both state files damaged, the sync starts from an empty state and adopts the card's files
  instead of downloading them again: each wanted song at its planned path (the server's size for an original;
  any size for a transcode, whose planned extension is the transcode's), with its `.lrc` and the album's
  `cover.jpg`; each wanted episode at its planned path. The firmware's `podcasts.state` gives which were played
  (`played=1`), including those a sync removed, which are remembered so they aren't downloaded again. Songs are
  adopted before the playlist and favourites merges, which map card paths to songs. The plays are uploaded
  after the plan, once the episodes are adopted, because the state is what tells a podcast's play from a song's.
  Playlists and favourites have no base, as on the first sync after B1-T13. The result warns of a *Player
  card problem*. `Classify` gives that cause to a damaged state or `device.yaml` wherever else it surfaces.
- **The USB status block** (`usb-status.bin`) needs none of this. The firmware creates it, and the companion
  writes the 4096 bytes in place and flushes them. A garbled block (bad magic or version) is overwritten by the
  next write, and a file of another size is skipped. A sync never fails on it.

## Companion: ejecting without powering off (B1-T72)

After a sync the player's USB screen says *Sync complete*. The line under it is *Safe to unplug* once the host has
ejected the media, and *Eject on your computer, then unplug* until then. The firmware knows the media is ejected
from SCSI START STOP UNIT with the eject bit (`usb_storage.c`, `quaver_usb_msc_ejected`), which also flushes
the storage. macOS's `diskutil eject` sends that and leaves the device on the bus.

On Linux the companion used to unmount and then `udisksctl power-off` the drive. Power-off detaches it from the
USB bus, which the firmware can't tell from the cable coming out, so the player left the USB screen for Home. Now
`device.Eject` unmounts (`udisksctl unmount --no-user-interaction`, else `gio mount -u`) and then ejects the drive
with udisks' `Drive.Eject`. `udisksctl` has no eject command, so this goes over D-Bus with `busctl` (part of
systemd): it reads the drive object from the block device's `Drive` property, then calls `Eject`, and udisks runs
util-linux `eject` as root, which sends START STOP UNIT. polkit's action is `eject-media`, which
`50-quaver.rules` already allows for USB drives. If the eject fails or there's no udisks, the card is still
unmounted (`ErrNotEjected`, logged): it's safe to unplug, and the player asks to eject on the computer.
Power-off is only done for `quaver eject --power-off`.

The final USB status block ("done") is written, flushed and the file closed in `finishStatus`, and the card's
lock is released, before `Finish` ejects. A test checks both at the moment of the eject.

## Companion: the Daily Briefing core (DB-T01)

Package `internal/briefing` makes the briefing in this order:

```
briefing.yaml → Gather (sources, at once) → Facts → Writer → Script → Produce (voice, episode: DB-T03)
```

**Contracts** (`briefing.go`), which the other DB tasks build on:

| Type | What it is |
| --- | --- |
| `Facts` | `Generated` (when it was fetched) and `Covers` (the day, at midnight in `Location`). Also `Place`, `Sections []Section`, and `Warnings` (the sources left out; never spoken) |
| `Section` | `ID` and `Kind` from the config, plus `Title`, `Instruction` (the user's rule), `RelevantOnly`, `Mode` (headlines, one-sentence or summary) and `Items` |
| `Item` | `Text` (the fact as the template says it), `Time`/`End`, `URL`, `Fields` (the exact values, by name, for a writer's fact check) and `Detail` (an article's text in summary mode) |
| `Profile` | `About` ("About me"), `Name`, `Commute`, `CommuteTime`, `WorkHours`, `Clothing` |
| `Writer` | `Write(ctx, Facts, Profile, Options) (Script, error)`. `Options` holds `Now`, `MaxWords` and `Writer` (the writer's config) |
| `Script` | `Sections []ScriptSection{ID, Title, Text}` (one chapter each, plus `intro` and `outro`; a news section's stories one each, BSA-T03), `Notes` (show notes with links) and `Writer` (which wrote it) |
| `Voice` | `Speak(ctx, text, voiceID) (path, duration, error)` (DB-T03) |
| `Source` | `Fetch(ctx, SectionConfig, *Env, covers) (Section, error)`. `Sources` maps each kind to its source |

The `Fields` names are part of the contract and are listed in each source's
doc comment:

- **weather:** `max_c`, `min_c`, `rain_max_pct`, `wettest_hour` and so on.
- **calendar:** `title`, `start`, `end`, `all_day`, `location`.
- **news:** `title`, `source`, `published`, `sentence`.
- **new-on-card:** `show`/`episode` for an episode, `artist`/`album`/`songs` for an album.

**Config.** The briefing has its own file, `~/.config/quaver/briefing.yaml`
(`briefing.Load`, `Save` via `config.WriteAtomic`), so that settings on the
card (DB-T08) can sync it.

- **Section ids.** Every section has a stable, unique `id`: its kind for the
  first, then `kind-2`, `kind-3` (`Config.NewID`). Ids don't change when a
  section is moved or renamed.
- **Kind-specific fields.** They sit beside the common ones (`id`, `kind`,
  `enabled`, `title`, `instruction`) and are omitted when unused.
- **Settings maps.** The `writer:` and `voice:` settings (beyond `kind`/`id`)
  and `after:`/`schedule:` are `Settings` maps, inline in the YAML. Their tasks
  decode them into their own types (`Settings.Decode`/`Encode`), so this
  package doesn't need to know their shapes.

**The day.** `CoversDay(now, loc, cutoff)` is tomorrow from `cutoff_hour`
(default 18) and today before it. It uses midnight in the config's time zone
(`timezone`, else local).

Without `timezone`, `Config.Location` uses the computer's zone by its IANA name (`SystemZone`). It looks at `$TZ`
first, then where `/etc/localtime` links to (`…/zoneinfo/<name>` on macOS and Linux), then `timedatectl`. Only if
none gives a name does it use Go's `time.Local`, whose name is just "Local". In that case Open-Meteo is asked for
`timezone=auto` (the zone at the forecast's coordinates); it rejects "Local" with HTTP 400.

**Sources** (each with an HTTP client, a time zone and the base URLs from
`Env`; tests point them at fake servers):

- **weather:** Open-Meteo. Geocoding by name, where "Name, Country" picks among
  the matches; or `lat`/`lon`. Then one forecast call for the day: the daily
  values and every hour, listed at 6, 9, 12, 15, 18 and 21.
- **calendar:** a small iCalendar reader written for this.
  - Folded lines; `TZID` as an IANA name, as a longer id ending in one
    (Mozilla's), or as Outlook's Windows names; UTC and floating times.
  - `DTEND` or `DURATION`.
  - `RRULE`: DAILY, WEEKLY, MONTHLY and YEARLY, with INTERVAL, COUNT, UNTIL,
    BYDAY (including ordinals), BYMONTHDAY, BYMONTH and BYSETPOS. Plus
    `EXDATE`, `RDATE`, `RECURRENCE-ID` overrides and `STATUS:CANCELLED`.
  - Occurrences are made in the event's own zone, so a 9:00 series stays at
    9:00 across daylight saving.
  - With several calendars, one that fails is logged and the others are used.
- **news / instapaper:** RSS 2.0, RSS 1.0 and Atom (`ParseFeed`).
  `FeedSection(ctx, sc, env, body)` applies the mode, `skip` and `max_items`
  to bytes that have already been fetched, so other feed readers (DB-T06) use
  it too.
  - In summary mode each article is fetched, four at a time, and
    `ExtractText` takes its text with no HTML parser: scripts, navigation,
    asides, figures and comments are removed, then it reads the `<article>`
    (else `<main>`, else the page), then its paragraphs of a sentence or more,
    up to 12 kB. A page that can't be read falls back to the feed's
    description.
- **new-on-card:** the sync passes what it added (`Env.NewOnCard`): episodes it
  wrote, and albums with how many of their songs.

`Gather` runs the enabled sources at once, each with a 45-second timeout. A
source that fails or panics is left out, with a warning in `Facts.Warnings`
and the log, and the rest of the briefing goes on. A section with no items is
kept, so the writer can say "nothing in your calendar".

**Writers.**

- **`TemplateWriter`** needs no AI. It writes an intro (greeting and day), then
  each section's items. It adds the rainy hours to the weather, counts the
  calendar's events, and in summary mode reads the article's first three
  sentences. Then an outro. An empty new-on-card section is left out. It
  ignores instructions and `relevant_only`.
- **`WriterFor(cfg, kind)`** gives the configured writer. The AI writer
  (DB-T02) registers through the `NewAIWriter` hook, to avoid an import cycle,
  and is wrapped so that when it fails the template's script is used, with
  `Script.Writer` saying why.

**At sync.** `Deps.Briefing` is the config when it's on (`briefingForSync` in
the cmd). `Session.makeBriefing` runs after the podcast steps (art, notes and
chapters) and before lyrics. It calls `briefing.Run`, which gathers the facts,
writes the script and hands both to the `Produce` hook (DB-T03: voice, chapters
and episode on the card). While no `Produce` is registered, the script is
logged. It runs once per sync, again after a pause that interrupted it, and
never fails the sync.

**CLI.** `quaver briefing`:

- `enable` / `disable`; `add KIND` with kind flags; `remove`; `move`;
  `set ID FIELD VALUE` (also `profile`, `timezone`, `cutoff_hour`, `once-per-day`, `writer`).
- `make [--force]` and `remake` (DB-T17).
- `about` (`$VISUAL`/`$EDITOR`, with `#` lines removed).
- `preview [--writer] [--at] [--json]`, which prints the facts, the script and
  the notes, and writes nothing.

## Companion: the Daily Briefing's `url` and `command` sections (DB-T06)

- **`url`** (`source_url.go`): the body decides. One that starts with `<` is a feed and goes to `FeedSection`;
  anything else must be JSON, whose values `pickItems` (`jsonpath.go`) takes. 15 s and 8 MB at most by default.
- **Paths:** fields are grouped by the innermost list (`[]`) in their path, one item per element. A field whose list
  is an outer one of that list joins its items; fields in no list make an item of their own. Numbers are kept as the
  source wrote them (`json.Number`), so `Item.Fields` matches what's said.
- **Header values are secrets.** `briefing.yaml` has the header names; the values are in the keychain under
  `briefing:ID:HEADER@ORIGIN` (`HeaderAccount`). The origin is in the account so that a section pointed at another host,
  by an edit or by settings from a card (DB-T8), can't send it the token. Redirects to another origin drop the headers
  (`net/http` only drops `Authorization` and cookies). Values are read with `keychain.Auto.Stored`, not `Get`: `Get`
  answers every account with `QUAVER_PASSWORD` when it's set, which would send the music server's password.
- **Errors name the host only,** never the address: it may have a key in its query.
- **`command`** (`source_command.go`): argv as given, or `/bin/sh -c` with `shell: true`, in the home folder and its own
  process group, which a timeout kills. stdout is capped at 1 MB. `QUAVER_PASSWORD` and `QUAVER_PASSWORD_FILE` are taken
  out of its environment.
- **Command sections are local only** (`SectionConfig.LocalOnly`). They mustn't be written to a card, nor taken from
  one: whoever edits the card could then run programs on the computer.
- `Gather` gives a section its own `timeout` when that's longer than `SourceTimeout`.

## Companion: the briefing's voice and episode (DB-T03)

Package `internal/briefing/voice` speaks the script, and `internal/sync`
(`briefingepisode.go`) puts the episode on the card. The sync sets
`briefing.Env.Produce` to `Session.produceBriefing`. That way the episode is
recorded in the card's own state and shows in its progress. With two cards
syncing at once, each has its own.

**The engine: Kokoro, run by sherpa-onnx.** Both candidates were tried on the
same text on a 2-core Linux arm64 machine, through sherpa-onnx v1.13.8:

| | Kokoro-82M v1.0 (int8) | Piper (VITS, `en_US-lessac-medium`) |
| --- | --- | --- |
| Sound | natural; near the top of public listening comparisons (TTS Arena) | clear but flatter; well below Kokoro there |
| Speed (12 s of speech) | 10 s (real-time factor ~0.8) | 1.6 s (~0.13) |
| Download | 132 MB (one model, 28 English voices) | ~67 MB a voice |
| Runs on | CPU: macOS arm64/x64, Linux x64/arm64 | the same |

The briefing is made once a day and the sync waits for it. Kokoro's slower
speed costs a minute or two at worst, and how natural it sounds is the point
of the feature. So Kokoro is the default and Piper is the fast option.

Both run through sherpa-onnx's `sherpa-onnx-offline-tts` command-line tool,
not cgo, so the quaver release still cross-compiles with `CGO_ENABLED=0`.
`voice setup` downloads one engine for both models, so Python and pip are
never needed.

The tool is pinned to **v1.13.8**, the last release with the espeak-ng
phonemizer built in. From 2.0 the caller has to phonemize. The *shared* CPU
builds are used: 20–28 MB, of which only `bin/sherpa-onnx-offline-tts` and
`lib/` are kept. The static builds are 250–400 MB because they bundle every
tool. The binary finds its libraries through `$ORIGIN/../lib` on Linux and
`@loader_path/../lib` on macOS.

**Fallbacks:** `say` on macOS and `espeak-ng` on Linux. `voice.Choose` picks
the configured engine if it is ready and the voice is installed. Otherwise
it picks the fallback, with a warning in the sync log. If the fallback can't
speak either, the briefing fails, which is a warning and never fails the
sync.

**Downloads** (`voice.Setup`) come from sherpa-onnx's GitHub releases, each
checked against a pinned SHA-256:

- the tool: `v1.13.8/sherpa-onnx-v1.13.8-{osx-arm64,osx-x64,linux-x64}-shared.tar.bz2`
  or `linux-aarch64-shared-cpu`;
- the models: `tts-models/kokoro-int8-multi-lang-v1_0.tar.bz2` and
  `tts-models/vits-piper-<voice>.tar.bz2`.

The archives are tar.bz2 and are read with Go's standard library. Paths or
links that would leave the folder are refused. Each archive is extracted
beside its destination and then renamed into place, so a failed setup leaves
what was there. Only the English front end of Kokoro's archive is kept
(lexicons and `espeak-ng-data/`; not the Chinese `dict/`).

```
~/.local/share/quaver/tts/          ($QUAVER_DATA_DIR/tts, else $XDG_DATA_HOME/quaver/tts)
  runtime/bin/sherpa-onnx-offline-tts, runtime/lib/…
  kokoro/model.int8.onnx, voices.bin, tokens.txt, lexicon-{us,gb}-en.txt, espeak-ng-data/
  piper/<voice>/<voice>.onnx, tokens.txt, espeak-ng-data/
```

A `sherpa-onnx-offline-tts` on the `PATH` is used if none was downloaded.

**How each engine is called** (one call per section, writing a WAV):

- **Kokoro:** `--kokoro-model/voices/tokens/data-dir`, plus
  `--kokoro-lexicon` (US, or GB for the `bf_`/`bm_` voices), `--kokoro-lang=en`,
  `--sid=<the voice's index>` and `--kokoro-length-scale=1/rate`.
- **Piper:** the `--vits-*` equivalents.
- **Both:** the text on one line after `--`, so text starting with `-` isn't
  read as an option.
- **say:** `-o x.wav --data-format=LEI16@24000 -r 175×rate -f text`.
- **espeak-ng:** `-w x.wav -s 175×rate -f text`.

Kokoro's speaker indexes are the order of the model's `speaker2id` metadata
(0 `af_alloy` … 27 `bm_lewis`).

**Config** (`briefing.yaml`, the `voice:` settings map):

- `engine`: kokoro (the default), piper, say or espeak-ng;
- `id`: the voice; "" means the engine's default (`af_heart`,
  `en_US-lessac-medium`, the system voice, `en-us`);
- `rate`: 0.5–2, 1 when unset.

**Spoken clean-up (BSA-T02).** Before any voice speaks a section, local
(Kokoro, Piper, macOS `say`, espeak-ng) or cloud (Azure, Google), its text goes
through `voice.Speakable` (`companion/internal/briefing/voice/speak.go`). It is
applied in `voice.Sections`, which the episode speaks, and in `Speaker.Speak`,
for samples and the TUI. The show notes (`Script.Notes`) are read, not spoken,
and keep the text as written. It writes out what voices read badly, the
Australian way:

- **Times:** 24-hour times with a two-digit hour: `15:00` is "3 pm", `15:30`
  "3:30 pm", `12:00` "noon", `00:00` "midnight". A range, `15:00–17:00`, is "3
  to 5 pm". Times that already have am or pm, or seconds, are left, and so is a
  one-digit hour ("John 3:16").
- **Dates:** `2026-12-23` is "Wednesday the twenty-third of December". The
  year isn't said, since a briefing's dates are near.
- **Ordinals:** 1st–99th are written in words.
- **Measures and symbols:**
  - `°C` and `°` are "degrees" ("minus 3 degrees" for a minus sign or dash
    before the number), and `°F` is "degrees Fahrenheit";
  - `%` is "percent";
  - a small `units` table: km/h, mm, cm, km, kg, hPa, in full after a number,
    singular for 1;
  - `&` is "and", a dashed number range `15–20` is "15 to 20", and `#1` is
    "number 1".
- **Acronyms:** a small `acronyms` table: ABC, NSW, AFL, NRL, UV, BOM and so
  on said as letters, QLD as "Queensland", NE as "north-east". It matches whole
  words, case as written. To add one, add an entry to the table.
- **Markdown and links:** heading #s, bullets, numbered-list markers,
  `**`/`*`/`_` emphasis and backticks go, and the text stays. A
  `[text](link)` keeps its text, and a bare URL goes. A heading or bullet line
  gets a full stop if it lacks one, for the pause.

It works line by line and is idempotent. Prose with none of these is left
exactly as it was; `speak_test.go` checks every rule, idempotence and plain
prose. The episode's checksum covers the spoken text, so a briefing made
before this change is spoken again once.

**The audio.**

- **Each section:** its WAV is read (PCM 8/16/24/32-bit or float, any
  channels, mixed down to mono). It is resampled to 24 kHz, with a
  windowed-sinc low-pass when going down. The silence at each end is cut to
  0.15 s.
- **Joining:** the sections are joined with 0.9 s of silence between them.
- **Encoding:** MP3, MPEG-2 Layer III, mono, 24 kHz, CBR 64 kbit/s (~29 MB an
  hour), after an ID3v2.4 tag (UTF-8: title `Daily Briefing <date>`, artist
  Quaver, album Daily Briefing, date, genre Podcast).
- **The encoder:** shine (`github.com/braheezy/shine-mp3`, a pure-Go port of
  the fixed-point shine encoder, LGPL-2), so ffmpeg and lame aren't needed.
  Shine's constructor fixes 128 kbit/s; `setBitrate` re-derives its frame
  sizes for 64. Measured against LAME at the same rate, the SNR is 17.7 dB
  against 19.2 dB, which is fine for speech.

**Why MP3:** of the formats the task allows, it is the cheapest for Rockbox to
decode on the player: libmad, with ARM assembly. Opus costs much more CPU, and
Vorbis (Tremor) more than MP3. Every seek and resume path handles
MP3. Constant bitrate makes the player's length and seek estimates exact
without a Xing header.

**Chapters** start where each section's audio starts. Section *i* starts after
the lengths of the sections before it plus a 0.9 s pause for each
(`voice.ChapterStarts`, the same arithmetic as `voice.Join`), and the first
starts at 0. The encoder delay (~44 ms) falls in the 0.15 s of silence before
each section's speech.

**On the card:**

```
/Podcasts/Daily Briefing/cover.jpg                              drawn by voice.Cover (sunrise and sound waves), art_size, baseline
/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.mp3        the day it covers (Facts.Covers)
/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.chapters   B1-T61 format, one chapter a spoken section (title, else id)
/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.txt        B1-T59 format: "Daily Briefing", "<date> · <duration>", blank, Script.Notes
/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.stories.json  the chapters that are news stories (BSA-T03, below)
```

`state.json` records it as `briefing` (`device.BriefingState`):

```json
"briefing": {"path": "Podcasts/Daily Briefing/2026-12-17 Daily Briefing.mp3", "size": 2417331,
  "covers": "2026-12-17", "made": "…", "sum": "…", "notes": "….txt", "chapters": "….chapters",
  "cover": "Podcasts/Daily Briefing/cover.jpg", "engine": "kokoro", "voice": "af_heart"}
```

It is kept apart from `podcasts`, so the podcast plan never treats it as an
episode of a feed to keep or remove.

**Replacing a briefing:**

- **The order:** the new audio is written to the session's `.quaver/tmp`
  folder and renamed into place. Then its sidecars are written and it is
  recorded. Only then are the previous briefing's files removed, so a failure
  part-way leaves yesterday's.
- **The same day** (only with once per day off, DB-T17): the file has the same name and is replaced, unless `sum`
  (a checksum of the engine, voice, rate, section titles and texts,
  notes, and the stories sidecar's content if there are stories) is unchanged. Then it isn't spoken again.
- **Files Quaver didn't write:** a file there that isn't recorded as
  Quaver's, the audio or `cover.jpg`, is never replaced. A `cover.jpg` that a
  subscribed show's art wrote to the same folder is left to it.

**Progress:** phase `briefing`. File is `writing…` while the facts are
gathered and the script written, then `speaking…` with Done/Total over the
sections. The CLI, the terminal UI and `quaver status` show it as
`Briefing: writing…` / `Briefing: speaking… 2/5`. The player's USB screen
shows "Daily Briefing".

**Entry points:**

- **At a sync:** `Session.makeBriefing` (DB-T01) sets `Env.Produce` to the
  session's `produceBriefing`.
- **Outside a sync:** `sync.MakeBriefing(ctx, mount, cfg, deps, env, force)` is
  `quaver briefing make` and the TUI's *Make again now* (DB-T17). It locks the card as a sync does, reads its
  `state.json`, gathers, writes and produces the briefing, saves the state,
  and removes its tmp folder. A card whose state is damaged is refused: sync
  it first.
- **Ahead of time (DB-T07), in two steps:** the hooks `briefing.Prepare`
  and `briefing.Deliver` are set in the sync package's `init`, and are nil
  if no voice is linked.
  - `Prepare(ctx, f, s, cfg, dir, log)` speaks the script into `dir`, off
    the card. It writes `briefing.mp3`, then `briefing.chapters`,
    `briefing.txt` and `briefing.stories.json` if they have anything in them, then `prepared.json`
    (`briefing.Prepared`: `covers`, `made`, `sum`, `engine`, `voice`,
    `duration_ms`). `prepared.json` is written last: a dir is ready only
    once it's there. Preparing the dir again removes it first, so a failed
    prepare leaves the dir not ready.
  - `Deliver(ctx, mount, dir, cfg, log)` takes the card's lock itself and
    returns `device.ErrLocked` while a sync runs, so try again later. It
    then does what a sync does: the same folder, names, sidecars and cover,
    the same rule against overwriting a file Quaver didn't write, records
    the briefing in `state.json`, and removes the one before. If the same
    briefing (the same `sum`) is already on the card, it isn't copied again.
    `briefing.ReadPrepared(dir)` reads the record.
  - At a sync, `Deps.BriefingReady(covers)` (`covers` is `YYYY-MM-DD`, the
    day it would cover, in the briefing's zone) may return a prepared dir.
    The sync then delivers that dir and doesn't make a briefing. If that
    fails, or the dir isn't ready, the sync makes one as usual, with a
    warning.
  - A briefing that comes from the sync takes the same steps (plan, then
    prepare into a work folder, then deliver). Before it speaks, it checks
    whether the same briefing is already on the card.
- **The TUI (DB-T04):** the hooks `briefing.NewVoice` (the configured voice
  as a `briefing.Voice`, with no fallback, so a sample is of the voice
  chosen) and `briefing.Voices` (the configured engine's voices, labelled)
  are set in the voice package's `init`.

**`quaver briefing setup`** runs every registered `briefingSetupStep{Name,
Order, Run(ctx, w)}` (`cmd/quaver/briefing.go`), lowest `Order` first.

- **The voice** is Order 10. It downloads the configured Kokoro or Piper
  voice, or checks that `say` or `espeak-ng` is there.
- **The writer** (DB-T02) is Order 20.
- **A step that fails** doesn't stop the rest. A summary ends the output,
  and the command fails if any step did.

None of the voice's options is specific to one computer (`engine`, `id`,
`rate`). The downloads live in the data folder, not the config, so the
settings can go on the card (DB-T08) as they are.

**CLI:**

- `quaver briefing voices [--engine]`: each engine, whether it's ready, and
  its voices.
- `quaver briefing voice`: the voice used, and whether it is ready.
- `quaver briefing voice setup [--engine kokoro|piper] [--voice ID] [--force]`.
- `quaver briefing voice set ENGINE [ID] [--rate R]`.
- `quaver briefing voice sample [ID] [--engine] [--out FILE.mp3|.wav]
  [--text]`. It plays the sample with afplay, or on Linux with
  paplay/pw-play/aplay/ffplay, or writes it to a file when there is no player.
  A sample doesn't fall back to another voice.

**Tests:**

- `voice.Fake` is an engine that "says" each word as a tone of a set length.
  The sync tests use it to check the files, the chapter times, the notes,
  the progress, the next day replacing the previous, the fallback, a failure
  leaving the card as it was, and other people's files.
- The voice tests cover WAV reading, resampling, trimming, chapter timing,
  the MP3's frame headers, the engine choice, parsing `say -v ?` and
  `espeak-ng --voices`, and setup against archive fixtures (including unsafe
  paths and links, a checksum mismatch, and no build for the platform).
- `QUAVER_TEST_TTS=1` (with `QUAVER_TEST_TTS_DIR` for Kokoro and Piper) also
  runs the real engines.

## Player: after the Daily Briefing (DB-T10)

This is the player's half of DB-T05. When the briefing plays to its end, the
player continues into the tracks the companion chose. Code:
`apps/quaver_briefing_next.c`.

**The contract: `/.quaver/briefing-next.m3u8`.** The companion writes it at
each sync, and removes it when there's no pick.

- UTF-8, one absolute card path per line, starting with `/`, in play order.
- A UTF-8 BOM, surrounding spaces and CR are tolerated.
- An optional first line, `#QUAVER-KIND:music` or `#QUAVER-KIND:podcast`,
  sets the speed (B1-T52) for every track of the playlist made from the
  file. Without it, each track's folder decides, as everywhere (`/Podcasts/`
  is the podcast speed).
- Other lines starting with `#`, and blank lines, are ignored.
- A path that isn't on the card is skipped. At most 200 tracks are taken.
- If the file is missing or has no playable path, nothing happens: playback
  stops at the end of the briefing as before.

**The trigger.** The briefing is any track in `/Podcasts/Daily Briefing/`.
It must end on its own:

- **What counts.** quaver.c's `PLAYBACK_EVENT_TRACK_FINISH` handler (the
  audio thread) sees the briefing's track finish with `TEF_AUTO_SKIP` and not
  `TEF_REWIND`. That includes the end of its playlist (an episode plays
  alone).
- **What doesn't.** A manual skip, Stop, or a new selection carries no
  `TEF_AUTO_SKIP`. A held Next that seeks to the end does set
  `TEF_AUTO_SKIP`, so the UI tick records when it last saw the briefing
  fast-forwarding (`status_get_ffmode()`); an end within 2 s of that is a
  seek, not a play-out.

**Acting on it** happens in the UI thread, and two paths handle it:

- **In Now Playing:** `apps/gui/wps.c` checks before it leaves because
  playback stopped. `quaver_briefing_continue()` starts the list, and Now
  Playing stays open on the new track. The finish event comes before
  `audio_stop_playback()` sets the stopped state, and `audio_play()` returns
  once playback has started.
- **Elsewhere** (Home, lists, and Repeat, which would start the briefing
  again): `quaver_briefing_tick()`, on each action update.

**Starting the list.**

- `playlist_create()` replaces the current playlist, as picking an episode
  does, and each playable line is inserted in order.
- `playlist_start(0, pos)` starts it. If the first track is an episode,
  `pos` is its `podcasts.state` position (`quaver_podcasts_resume_pos()`:
  zero if it was played). An episode later in the list is seeked to its
  saved place when it starts, as any episode is (B1-T43).
- Home's player card and the resume cards follow the playing track, as for
  any track.

**The kind's speed.**

- `quaver_speed_kind_of(path)` replaces `quaver_is_episode()` in the speed
  code (`apps/quaver_nowplaying.c`). For a track of the list made from the
  file, the answer is the file's kind; otherwise it's by folder.
- The list is kept as case-folded CRC-32s of its paths.
- The kind ends as soon as something else plays.

**Constraints.** It's all Quaver-side, with no core playback changes. Nothing
is allocated: the line buffer and the 200 checksums are static.
`apps/gui/wps.c` gets the one-line check above.

**Not done:** an "Up next" toast (optional in the task).


## Player: the Daily Briefing on Home, and its speed (DB-T14)

The briefing is out of *Podcasts* and has a Home item of its own. The card is unchanged: the companion still writes
`/Podcasts/Daily Briefing/<YYYY-MM-DD> Daily Briefing.mp3` (DB-T03), so there's no contract change, and the firmware
skips that folder where it lists shows. The music database doesn't see it either: its scan paths are
`/Music:/Playlists`.

**The Home item.** `QUAVER_ROOT_MENU` is `wps, database, podcasts, briefing, settings`. `briefing` is a new
`menu_table` entry in `apps/root_menu.c`, `GO_TO_QUAVER_BRIEFING` (after `GO_TO_QUAVER_PODCASTS`, so stock's screen
numbers don't move), named *Daily Briefing* with a sun (DB-T16, see "Icons"). The root menu's `item_callback` hides it (`ACTION_EXIT_MENUITEM`) unless `quaver_briefing_available()`,
as stock hides Recent Bookmarks. A saved root menu order (only written when someone changed it) wouldn't have it;
Quaver's default isn't written.

- **Cheap and cached** (`apps/quaver_briefing_next.c`): the folder is read once (one `opendir`, audio files only)
  and the latest kept: the file whose name sorts last, since the companion names them by date (the same order as
  Podcasts' newest first). It's read again after USB (`quaver_pending_settings_after_usb()`: a sync is the only thing
  that changes the folder) and at each OK.
- **No list.** OK runs `briefing_screen()`: `quaver_briefing_play()` plays the latest alone with
  `quaver_podcasts_play()` (as OK on an episode in Podcasts: from its saved position in `podcasts.state`, from the
  start if it's played or new, not restarted if it's already playing; the music it replaces is kept for Music's
  resume card), and returns `GO_TO_WPS`. If the file is gone (deleted in Files) it returns `GO_TO_ROOT`, and the item
  is gone too. BACK on Now Playing (`GO_TO_PREVIOUS_BROWSER` with `wps_from == GO_TO_QUAVER_BRIEFING`) goes Home with
  *Daily Briefing* selected: there's no list to go back to.
- **Stopping goes Home too (B-T20).** When Now Playing closes because playback stopped (held POWER, or the briefing or
  its after-briefing list played out), it returns `GO_TO_PREVIOUS` (`apps/gui/wps.c`), and the root menu goes back
  to the screen Now Playing was opened from (`do_menu()`'s `last_screen`, `apps/root_menu.c`): `briefing_screen()`.
  That used to play the briefing again from its start. Now `quaver_briefing_play()` remembers it opened Now Playing
  (`from_briefing`, forgotten when Home builds its list: Home calls `quaver_briefing_available()` for the item), and
  if it's called again before Home with nothing playing, it returns `GO_TO_ROOT`: Home, *Daily Briefing* selected,
  as for BACK. Playback stays stopped, and Home's card resumes what stopped (the list, or the briefing at its
  position). OK on *Daily Briefing* plays the briefing as before.
- **Everything else as before:** the briefing is still an episode to `quaver_is_episode()`, so its position is saved,
  and chapters, Show Notes and the after-briefing (DB-T10) work as they did.

**Line's Home** (`apps/quaver_list.c`, `tools/quaver-line-lists.py`). Home has 4 items, or 5 with the briefing; the
hidden part is everything after Podcasts. With 5, the slide moves Music and Podcasts both under the card (96 px,
two rows) and brings up Daily Briefing and Settings together, selecting Daily Briefing: it's "the same slide" that
reveals Settings, and both hidden items fit on the page. The wheel then moves between the two without moving the page;
one step back from Daily Briefing slides down to Podcasts. New `%Qh` values:

| `%Qh` | Shows |
|-------|-------|
| 8 | slid up with the briefing: Daily Briefing (accent border) and Settings (text colour) |
| 9 | the same, Settings selected: Daily Briefing with the divider border, Settings's name in the accent |
| 10–12 | that slide's frames, 24 px apart |

Without a briefing, 1–7 are unchanged. Line's slide (4–6) keeps Settings still and slides the rows off it; with two
rows to reveal, Daily Briefing would have to sit still under Music and Podcasts, and its name showed through the
6 px gap between them. So frames 10–12 scroll all four rows together: Music and Podcasts go under the card (cut at its
edge with the existing `row2` / `icon2` images, the fade on top), Daily Briefing and Settings come up from the bottom
of the screen (cut by their viewports' height). A name is drawn only whole, as before. The skins grow by about 60
viewports (one-branch conditionals, so a false one draws nothing).

**Orbit's Home** is its ring list: the item is on the ring between Podcasts and Settings, with no skin change.

**Out of Podcasts** (`apps/quaver_podcasts.c`, `apps/quaver_resume.c`):

- `load_shows()` skips the folder (`QUAVER_BRIEFING_SHOW`, case-insensitive).
- The podcast resume card's last episode (`/.quaver/last-episode`) isn't set when the briefing starts, and a briefing
  an older version saved there is ignored, so the card shows the last real episode.
- Music's resume card already ignores episodes, the briefing included. Home's player card shows what plays (the
  briefing too, while it plays), as for any track.

**Its own speed.** A third kind beside music and podcasts: `QUAVER_SPEED_MUSIC` 0, `_PODCAST` 1, `_BRIEFING` 2
(`apps/quaver.h`). `quaver_speed_kind_of()` returns `_BRIEFING` for a path in the folder (after the after-briefing
list's own kind, which never holds the briefing). The speed is `briefing speed:` in `.resume.cfg`
(`global_status.quaver_briefing_speed`, default 1x), and `speed podcast:` (`quaver_speed_podcast`, which kind played
last) can now be 2; a value out of range is music. The Now Playing menu's Speed row edits it while a briefing plays
(or after one, with nothing playing), captioned *BRIEFING SPEED* (`LANG_QUAVER_BRIEFING_SPEED`). There's no speed menu
in Settings to add a row to: all three speeds are set from Now Playing, each for what plays. The companion doesn't
send speeds (`/.quaver/pending-settings.cfg` has none), so it's firmware only.

**Constraints.** Quaver-side code only; the marked touches to `apps/root_menu.c`, `apps/root_menu.h`,
`apps/settings.h` and `apps/settings_list.c` are in [UPSTREAM-CHANGES.md](UPSTREAM-CHANGES.md). Nothing is allocated:
the path is a static buffer, and the folder is read only from the UI thread (Home's menu and OK).


## Player: the briefing log (BSA-T04)

The player records what the user does with the Daily Briefing's chapters and with the after-briefing playlist, so the
companion can learn from it (BSA-T05 reads the file). The user allowed learning **only** from those two, and (BSA-T17,
the user's later decision) from leaving the after-briefing pick for other music and the first music chosen right after
the briefing. Nothing else from the day is looked at or written, and stock's `/.rockbox/playback.log` is neither read
nor changed.

**The contract, as fixed by Michael for the companion's reader (BSA-T05), word for word, with the time amended as
he decided:**

> File /.quaver/briefing-log.txt, UTF-8, one event per line, fields separated by a single TAB, "\n" line ends. "#" lines
> are comments; line 1 "# quaver briefing log 1". Times are local wall-clock seconds (integer), the same as the core
> play log; durations are integer ms.
>
> ```
> chapter	<unix ts>	<episode file name, no folder>	<chapter index, 0-based>	<listened ms>	<chapter length ms>	<end|skip|back|stop>
> ```
> e.g. `chapter	1766436612	2026-12-23 Daily Briefing.mp3	4	2310	41870	skip`
>
> ```
> track	<unix ts>	<absolute card path>	<played ms>	<length ms>	<end|skip|stop>   (only tracks from /.quaver/briefing-next.m3u8)
> ```
> e.g. `track	1766437020	/Music/Big Thief/Dragon New Warm Mountain/03 Change.flac	213400	213900	end`
>
> ```
> clothing	<unix ts>	<YYYY-MM-DD>	<too-warm|right|too-cold>   (BSA-T07 writes it; just document it)
> ```
>
> The ts is when the line is written. Cap at ~64 KiB by dropping the oldest half; after a cut, rewrite the header line.

**BSA-T17's additions, as Michael fixed them for the companion (Kevin builds the reader against exactly this):**

> - track lines get a new reason "left": an after-briefing track that finished because something NOT from
>   /.quaver/briefing-next.m3u8 started within 3 s (today that's "stop"). "skip" (the next is from the list), "end" and
>   "stop" (nothing started) are unchanged.
> - New kind: `chose<TAB><unix ts><TAB><absolute card path><TAB><played ms><TAB><length ms><TAB><end|skip|stop>`
>   The first music track the user starts within 2 minutes after the briefing episode stops or ends, or after they
>   leave the after-briefing playlist ("left"). At most ONE chose line per briefing (per episode file). Written when
>   that track finishes, with how long it played. Only music: not /Podcasts, not the Daily Briefing, not Sounds or
>   Mixes, not Bible, not the after-briefing playlist's own tracks.
> - ts is local wall-clock seconds, as now. Same cap, header and no-allocation rules.

So the `track` reasons are now `<end|skip|left|stop>`, and a reader that knows only version 1's kinds skips `chose`
lines (the header stays `# quaver briefing log 1`: lines are only added).

**The ts:** local wall-clock seconds, the same as the core play log (`/.rockbox/playback.log`). The player has no time
zone: its clock holds local time, and the ts is `mktime()` of it, i.e. the local date and time counted as if they were
UTC. The companion converts it as it does the play log's: `scrobble.Time(ts, false, now)` shifts it by the computer's
zone offset. (Michael's first text said UTC; changed to this because the player can't know its offset.)

**The details below** say exactly what the player writes, within that contract.

**The file:** `/.quaver/briefing-log.txt`.
- UTF-8 text. Lines end with `\n`, and fields are separated by a tab. Names and paths have any tab or line end replaced
  by a space.
- Lines starting with `#` are comments. The first line is `# quaver briefing log 1`; the number is the format's version.
- The player creates the file on its first write. It also writes the header again when it finds the file empty, which
  is how the companion empties it after reading (truncate it, or delete it).
- The player only appends. Readers should skip lines of an unknown kind or with too few fields.
- `<ts>` is Unix time in seconds, from the player's clock, which the companion sets at each sync.
- Times and lengths are milliseconds of the audio. At 1.5x, a minute of listening is 90,000 ms.

| Kind | Fields after the kind | Written when |
| --- | --- | --- |
| `chapter` | `<ts>` `<episode file name>` `<chapter index>` `<listened ms>` `<chapter length ms>` `<reason>` | A chapter of an episode in `/Podcasts/Daily Briefing/` is left |
| `track` | `<ts>` `<card path>` `<played ms>` `<length ms>` `<reason>` | A track of the after-briefing playlist (`/.quaver/briefing-next.m3u8`) is left, in that session |
| `chose` | `<ts>` `<card path>` `<played ms>` `<length ms>` `<end\|skip\|stop>` | The first music chosen right after the briefing (BSA-T17) finishes |
| `clothing` | `<ts>` `<YYYY-MM-DD>` `<too-warm\|right\|too-cold>` | The clothing question's answer (BSA-T07), written through `quaver_briefing_log_clothing(date, answer)` |

Examples:
```
# quaver briefing log 1
chapter	1797974867	2026-12-17 Daily Briefing.mp3	0	3073	6699	skip
chapter	1797974884	2026-12-17 Daily Briefing.mp3	0	6699	6699	end
track	1797975474	/Music/Aurora Lane/First Light (2015)/01-01 Dawn.mp3	3096	199534	skip
track	1797985259	/Music/Marlow Fields/Paper Boats (2008)/01-01 Riverbend.mp3	27442	199534	left
chose	1797985275	/Music/Aurora Lane/First Light (2015)/01-01 Dawn.mp3	9940	199534	stop
```

**Chapters:**
- **The episode file name** is the name alone, e.g. `2026-12-17 Daily Briefing.mp3`.
- **The index** counts from 0, in the episode's `.chapters` order. An episode without chapters is one chapter, 0, as
  long as the episode.
- **Listened ms** is the audio heard in that chapter while playing: seeks, fast-forward and pauses don't count. It is
  at most the chapter's length. A chapter heard twice (after going back to it) gets a line each time.
- **The chapter's length** is the next chapter's start minus its own, or the episode's end minus its start for the
  last.
- **The reason**, how the chapter was left:
  - `end`: it played into the next chapter, or to the episode's end.
  - `skip`: a forward seek (Next, the Chapters list, a held fast-forward), or Next at the last chapter that moved on to
    another track.
  - `back`: a backward seek out of it (Prev within 3 s of its start, the Chapters list, a rewind). Prev that restarts
    the chapter it's in isn't leaving it, so it writes nothing.
  - `stop`: the episode stopped while in this chapter, something else was started, or the player was switched off.
    Pausing alone writes nothing; the chapter goes on when it resumes.

**Tracks:**
- **The path** is the card path, as in the `.m3u8` (`/Music/...`).
- **Played ms** is counted as a chapter's listened ms.
- **The reason:**
  - `end`: it played out (on to the next track, or the list's end).
  - `skip`: the next track started within 3 s and is one of the list's too (Next, Prev, a pick in the playlist).
  - `left` (BSA-T17): the next track started within 3 s and isn't one of the list's: the user chose something else
    (an album, Shuffle All, a podcast, a sound). The Daily Briefing starting again isn't leaving, so that stays `stop`.
  - `stop`: anything else (stopped with nothing started, switched off).
- **The session** runs from the briefing's end, when the list starts, until any of these:
  - something not in the list plays;
  - the playlist changes (replaced, even with the current track kept, or added to);
  - playback stops.
  After that, those tracks are ordinary music again and write nothing. The track playing as the session ends still
  gets its line when it's left.

**Chose (BSA-T17):**
- **The window:** 2 minutes, from the briefing episode finishing (played out, stopped, Next at its last chapter or
  something else started), or from a `track` line becoming `left`. The window remembers which briefing it's for: the
  episode's file name, or for `left` the briefing that last finished.
- **The track:** the first music track that starts in the window. Starting it may have closed the list (the album
  picked that made the `left`), and then that track is the one. Music here means not the briefing, not one of the
  list's tracks, and not under `/Podcasts/`, `/Sounds/` (Mixes play Sounds' files) or `/Bible/` (B1-T67's layout). A
  podcast or a sound in the window doesn't close it: music started after it, still in the window, is the one chosen.
  A track that starts after the window writes nothing.
- **One per briefing:** once a track is chosen for an episode file, nothing more is chosen for it, however often it's
  played again, until the player restarts. The next track of the chosen album, or a second choice, writes nothing.
- **Played ms** is counted as a track's, and the line is written when the chosen track finishes. The reason:
  - `end`: it played out;
  - `skip`: another track started within 3 s (Next, or a new pick);
  - `stop`: anything else.
- **What else is noticed:** nothing. Before the window, after it, and once the one chosen track has its line, what
  plays isn't looked at.

**The cap:** at most 64 KiB. Before a line would take the file past that, the older half is dropped, from the next
line's start, and the header is written again. Readers see the newest lines.

**How the player does it** (`apps/quaver_briefing_log.c`, `apps/quaver_briefing_log.h`):
- **No new hooks in `quaver.c`.** `quaver_briefing_next.c`'s action update and track finish call the log's.
- **Chapters:** at each action update, the UI thread follows the chapter playing and counts forward movement of
  `elapsed` while playing. A step of more than 2 s isn't listening.
  - `quaver_chapters.c` tells the log of each chapter seek it makes, with where from and to, and of Next at the last
    chapter. So a skip is told from a chapter played to its end.
  - Until `elapsed` catches up with a seek (it lags, then jumps), the seek's target is taken as the position.
- **Leaving an episode or a track** is its track-finish event, in the audio thread, as for podcasts' saved positions.
  That event comes for a stop, a skip, the end and power off; the end has `TEF_AUTO_SKIP`.
  - A track line is written as `stop`. If the next track change is listed and within 3 s, its `stop` is overwritten in
    place with `skip`.
  - After a skip, the next track is current before the last one's finish comes, so the log keeps the one before too.
- **The session** is `quaver_briefing_next.c`'s: `quaver_briefing_next_listed()`. Its list's speed kind (DB-T10) now
  ends with the session.
- **Memory:** nothing is allocated; the buffers are static. Writes from the two threads take a mutex.
- **Other writers:** `quaver_briefing_log_clothing()` is the only other way in (BSA-T07). It checks its arguments and
  writes through the same writer, so the file has one writer: header, cap and mutex included.

## Player: Sleep & Focus Sounds (SFS-T01)

Sounds that loop for as long as you want, from Home's hidden part, with a timer that fades them out. The player side
is `apps/quaver_sounds.c`; the companion writes the card (SFS-T02 the generated noises, SFS-T03 the nature pack).

**The card contract.**

```
/Sounds/<NN ><Name>.<ext>   one file per sound, directly in /Sounds (no subfolders). "NN " (exactly two digits
                            and a space, once, after the extension is cut: sounds.DisplayName()) sorts it and isn't
                            shown: "50 01 Sea.wav" is "01 Sea", "7 Up.flac" stays "7 Up". Sorted by the whole file
                            name, case-insensitive: two files can share a number. The companion's own: 01-04 the
                            generated noises, 10 and up the nature pack, 50 the person's own files.
/Sounds/credits.txt         B1-T59's text format: a title line, a second line (may be empty), a blank line, then the
                            text (UTF-8, one line a sound). The list's last row, About; no row without it.
/.quaver/sounds.state       the player's: "sound: <file>" (the last one played), "timer: <0-7>" (the Timer row's
                            choice), "active: 1" while the playlist is a sound's, and "volume: <dB>" only while the
                            timer's fade has the volume down (see below).
```

Any audio file Rockbox plays is listed (`FILE_ATTR_AUDIO`), up to 64 sounds and 4 KB of names. No index or metadata
file: the list's names come from the file names. The companion's noises carry Vorbis comments for Line's Home card (which
shows the playing track's tags, else its file name): `TITLE` the name, `ARTIST` `Sounds`. `database.ignore` isn't needed (the database's scan paths are `/Music:/Playlists`) but
does no harm.

**The format: FLAC.** Measured in the simulator: a 10 s 441 Hz sine (a whole number of cycles, so a perfect loop in
the source), played on repeat, with SDL's disk audio driver capturing the output; `tools/quaver-loopcheck.py` flags a
discontinuity where the sine's second difference jumps (residual `x[n] - 2cos(w)x[n-1] + x[n-2]` over 1% of the
amplitude).

| Format | At each loop point | Why |
|--------|--------------------|-----|
| FLAC 16-bit | nothing (residual 2.6 at most, as anywhere in the tone) | lossless, and Rockbox's FLAC decoder is sample-exact |
| Ogg Vorbis q5 | residual 50 | the encoder's own: ffmpeg's decode of the file, looped, steps too (63) |
| MP3 LAME 192k | residual 51, the loop 10.046 s long | the same (41), even with LAME's gapless header |
| Opus 128k | residual 1741, the loop 6.5 ms short: a click | Rockbox's Opus decoder trims too much at the start |

So the companion writes FLAC: 44.1 kHz, 16-bit, mono or stereo, at least 30 s (1-5 min), the loop made in the source
(the end flows into the start, no silence or fade at either end), about -20 LUFS as heard. No tags are needed. Lossy
files people add play, with a small step at each loop.

**Looping without touching Repeat.** Repeat One loops gaplessly too (the same measurement), but it's
`global_settings.repeat_mode`, and any `settings_save()` while a sound plays would write it to `config.cfg`. Instead
a sound plays as a playlist of the same file three times; as each copy starts, when fewer than two copies are left
after it, one is added at the end (`playlist_insert_track()`, then one `playlist_sync()`). That's an ordinary gapless
track change to the playback engine, and the playlist change (a flush and reload of the tracks after the current one)
comes right after a copy starts, long before the next change. Measured as above: no discontinuity over 6 loops. The
playlist grows by one entry a loop: a 3 min sound over 8 h is 160 entries.

**Only for a file longer than 3 s (SFS-T13).** The flush keeps the track playing and drops and re-buffers everything
after it. Stock says "precisely removing what it already decoded for the next track is not possible". The PCM buffer
holds 3 s (`MIN_BUFFER_SIZE`, more than 4 MB of RAM), in 8192-byte chunks: 2048 stereo frames. A copy shorter than
that is already behind the decoder when it starts playing, so the decoder is into the next copy when the flush comes.
That copy's first chunk or two, already in the PCM buffer, play, and then it starts again from the top. The result is
a jump on a 2048-frame boundary at every loop (a 2 s tone: loops 90112 or 92160 frames apart instead of 88200), the
same before and after SFS-T07. The 10 s tone above was too long to show it. A 20 s tone loops cleanly, and the same
2 s file as an ordinary playlist (no flush) does too, so playback's gapless change and the FLAC are fine. The
companion's noises (3 min) and the nature pack (minutes) aren't affected. The player isn't changed: a person's own
file that short is made long enough by the companion instead (see "Short files" under SFS-T02).

The copies are added in playback's `PLAYBACK_EVENT_TRACK_CHANGE` handler (`quaver_sounds_track_change()`, called by
quaver.c's one handler of that event, B-T19), in
the audio thread, which changes the playlist there as stock's `playlist_next()` does (the same lock). It used to be
`quaver_sounds_tick()` at the UI's action update (SFS-T01), which runs only while a screen asks for buttons: a copy
that starts without one leaves no new copy, and after the three queued at the start the sound stops (SFS-T07, two
or three plays on the player). The handler only adds copies while `playlist_peek(0)` is the sound in the event, so a
playlist `play_sound()` is replacing gets no copy of the old sound. The timer's fade stays at the action update.

- **Not a short play:** a sound shorter than 2 s, or one the user skipped, would trip UTL-T18's short-play guard;
  `short_play_track_finish()` skips paths under `/Sounds`.
- **Not resumed at power on:** with `active: 1`, Home's *Player* opens *Sounds* instead of resuming (`wpsscrn()`).
  While a sound plays, *Player* (and hold BACK) open Sounds' own Now Playing (`quaver_sounds_now_playing()`), not the
  theme's: every way into Now Playing, see [Sounds' Now Playing from everywhere](#player-sounds-now-playing-from-everywhere-sfs-t12).

**The timer** is the stock sleep timer, so what happens at 0 is stock's (`handle_sleep_timer()`: off on battery;
with a charger or USB, pause and backlight off). `quaver_sleep_set()` (`apps/quaver_sleep.c`) sets it as the Now
Playing menu's Sleep Timer does, so that menu shows the same timer. The Timer row's choice is kept in `sounds.state`
and starts the timer when a sound starts with no timer running; changed while a sound plays, it restarts from now.
*Until 07:00* is the seconds to the next 07:00 by the clock, up to 24 h (over the Sleep Timer setting's 12 h, the
setting says Off and the timer still runs).

**The fade.** Over the timer's last 60 s, while a sound plays, `quaver_sounds_tick()` lowers the volume linearly in
dB from the volume set to the lowest (`sound_set_volume()`), and pauses at 2 s left, before the stock timer acts.
`sound_set_volume()` also stores what it's given as `global_status.volume`, the volume to save, so the fade keeps the
volume it started from and puts it back: a second after the pause (a pause fades out on its own, and the full volume
would be heard in its tail), or at once if the timer is cancelled while playing. The volume buttons in the fade move
the volume it fades from. If the player turns off in the fade, `sounds.state`'s `volume:` brings it back at the next
start (`quaver_sounds_init()`). Measured: about 1 dB a second from -20 dB, silence at the end, no step.

**Sounds' Now Playing** is drawn by `quaver_sounds.c` in the theme's look (`quaver_get_look()`, the skin fonts
already loaded, as the picker): *SOUNDS*, the name, the timer, *Playing* / *Paused*. The WPS context's actions: play,
PREV / NEXT change sound (a new playlist), the wheel and volume buttons the volume, seeks ignored, BACK and MENU back
to the list, hold MENU Home. Opened from elsewhere (Home's card, hold BACK), BACK and MENU go back there instead
(SFS-T12).

**Not music.** Paths under `/Sounds` (`quaver_is_sound()`):

- Music's resume card and the music to resume (`apps/quaver_resume.c`) ignore them, as episodes; playing a sound
  saves the music it replaces first (`quaver_resume_music_save()`).
- SFS-T11: kept apart whatever the path, in `apps/quaver_resume.c`:
  - The music is followed only while the playlist's current track is the file playing (`playlist_is_playing()`).
    This closes the moment when a new playlist (a Sound's, an episode's) is in place but playback hasn't moved to it
    yet, or the other way round. The check is cached, and looked at again only when the file, the playlist or its
    place changes, because `playlist_peek()` may read the control file.
  - The next tracks kept with the song stop at a Sound, and a deleted song never gives way to one.
  - At boot, a Sound kept as the music (`track:`) means no Music card until music plays again, and a Sound in
    `next:` or in `last-episode` is dropped. A Sound is never recorded as the last episode.
  - Mixes (SM board): layer 0 plays through playback as a `/Sounds` file, so these checks cover it, as long as
    `quaver_mix_play()` calls `quaver_resume_music_save()` before it replaces the playlist, as `play_sound()` does.
  - The simulator's resume test hook can play a Sound and drive the transport: `sound <file>`, `pause`, `resume`,
    `stop`.
- Speed: a fourth kind, `QUAVER_SPEED_SOUND`, always 1x, never saved (`quaver_speed_kind_of()`); the Now Playing
  menu has no *Speed*, *Like* or *Add to playlist* for it.
- Scrobbles: Rockbox's core writes every track to `playback.log`, so the companion drops `/Sounds` as it drops
  `/Podcasts` (SFS-T02/T03).
- Podcasts and the database never see `/Sounds`.

**The Home item.** `sounds` in `QUAVER_ROOT_MENU` between `briefing` and `kids` (`wps, database, podcasts,
briefing, sounds, kids, settings`), `GO_TO_QUAVER_SOUNDS`, *Sounds* with `Icon_EQ` (the strips' waveform, and its
frame in Line's `titles.bmp`; no new art). `item_callback` hides it unless `quaver_sounds_available()`: one `opendir`
that stops at the first sound, cached, read again after USB (`quaver_pending_settings_after_usb()`). BACK from the
theme's Now Playing opened from it goes back to Sounds (`wps_from`). No skin change: Line's Home takes its hidden rows
from the menu (KM-T02, "Line's Home with any rows"), so it's a row between *Daily Briefing* and *Kids Mode*; Orbit's
ring shows it the same way. It isn't on the kids Home, and in Kids Mode *Player* doesn't open Sounds.

**Home's card** (Line) shows the skins' track, `get_wps_state()->id3`, which the theme's Now Playing sets from track
events it registers the first time it opens. Sounds don't open it, so `play_sound()` points it at the playing slot
(`audio_current_track()`, which stays the one playing through the loop's track changes) and asks for a redraw.

**Kids Mode (SFS-T05).** kids.cfg and kids-edits.txt (SFS-T04) have two more kinds: `allow sound <name>` (the
display name, compared ignoring the case of A to Z) and `allow sounds` (all of them, nothing after it; `allow sounds
Rain` isn't a line). `apps/quaver_kids.c` keeps them in its list as `QUAVER_KIDS_SOUND` and `QUAVER_KIDS_SOUNDS` (name
""). A path in `/Sounds` may play in Kids Mode if its display name is listed or all are
(`quaver_kids_sound_allowed()`), and an allowed sound is outside the limits: it starts and plays at bedtime and past
the daily time, and `quaver_kids_tick()` doesn't count its time. The kids Home has *Sounds* after *Podcasts* (the same
menu item; `quaver_sounds_available()` then means an allowed sound on the card, cached by Kids Mode's list generation),
and Line's Home counts it as one of the page's rows there (`home_visible()`), so it takes a place *Music* or
*Podcasts* leaves. The Sounds screen lists only the allowed sounds and no *About*. With Kids Mode off, hold OK on a
sound is the parent's quick add (`quaver_kids_menu()`). A sound counts as in while all are; removing one then writes
`- allow sounds` and `+ allow sound <name>` for each other sound on the card (`quaver_sounds_kids_remove()`), as the
companion's own screen does.

**Constraints.** Quaver-side code only; the marked touches to `apps/root_menu.c` and `apps/root_menu.h` are in
[UPSTREAM-CHANGES.md](UPSTREAM-CHANGES.md). Nothing is allocated: the names, the credits (8 KB) and the state are
static, and everything runs on the UI thread.


## Player: Sounds' Now Playing from everywhere (SFS-T12)

The user's request: while a Sound plays, "the player should just point to the playing sound page instead of the
player". Every way into Now Playing already reached one function, `wpsscrn()` in `apps/root_menu.c` (`GO_TO_WPS`,
and `GO_TO_PREVIOUS_MUSIC`, which is `GO_TO_WPS` here). SFS-T01 had made it open Sounds' Now Playing for a Sound,
and nothing else calls `gui_wps_show()`. What didn't match Line's Now Playing was BACK: it went to the Sounds list
from wherever Sounds' Now Playing had been opened.

- `quaver_open_now_playing()` (`root_menu.c`) is the one choice: Sounds' Now Playing for a Sound
  (`sounds_now_playing()`: a Sound plays, and in Kids Mode only with sounds on the kids Home, SFS-T05), the WPS
  otherwise. A mix (the SM board) will be a second test there, `quaver_mix_current()`, once the engine is in.
  `wpsscrn()` calls it for a Sound, and in the B1-T74 / B1-T78 return after a database commit took playback's
  memory, so a Sound that comes back there gets its own screen. The early return keeps a Sound's screen out of
  `ACTIVITY_WPS`, which the Pomodoro return (PT-T02) and the skins look for.
- `quaver_sounds_now_playing()` returns `GO_TO_PREVIOUS_BROWSER` on BACK, MENU, stop and the timer's end, as the WPS
  does, so `wps_from` (USA-T07) takes it back where it was opened from: Home, Settings, a Music list, a podcast list,
  Sounds. hold MENU is still Home. From the Sounds list's own rows (OK on a sound, hold BACK in it) Sounds' Now
  Playing is opened inside the list, and BACK there is the list, as before.

The paths, checked in the simulator with *Fire* playing, then with music playing (the WPS, as before):

| Way in | A Sound | Music |
|---|---|---|
| OK on Home's card | Sounds' NP, BACK → Home | WPS, BACK → Home |
| hold BACK on Home | Sounds' NP, BACK → Home | WPS (not checked again) |
| hold BACK in a Music list (*Artists*) | Sounds' NP, BACK → the list | WPS, BACK → the list |
| hold BACK in Settings and in a submenu (*Appearance*) | Sounds' NP, BACK → Settings | WPS, BACK → Settings |
| hold BACK in a setting's values (*Resume on Power On*) | Sounds' NP, BACK → Settings | (the same code) |
| MENU (the Now Playing menu) in Settings, then hold BACK | Sounds' NP, BACK → Settings | (the same code) |
| MENU in a Music list (*Recently Added*), then hold BACK (`tree.c`) | Sounds' NP, BACK → the list | (the same code) |
| USB in and out | Home: USB stops it, *Resume after unplug* is off | the same |
| hold BACK in the parents' *Kids Mode* menu | (the same code) | WPS, BACK → the *Kids Mode* menu |
| hold BACK on the Pomodoro screen (below) | Sounds' NP | WPS |

**Pomodoro and the player page: hold BACK toggles** (the user's addition). On the Pomodoro screen hold BACK opens the
player page (`quaver_open_now_playing()`'s choice); on either player page, while a timer exists (running or paused,
`quaver_pomodoro_running()`), hold BACK opens the Pomodoro screen; with no timer hold BACK there does nothing, as
before. BACK (short) is as it was everywhere.

- Neither page's context maps hold BACK (the WPS's and the Pomodoro screen's `CONTEXT_SETTINGS` have nothing for
  `BUTTON_BACK|BUTTON_REPEAT`), so `get_action()` returns `ACTION_UNKNOWN` for its first repeat and
  `quaver_hold_back_held()` (`apps/quaver.c`) checks the button (`get_action_statuscode()`). It eats the rest of the
  hold (`action_wait_for_release()`), and a page opened by a hold eats what's left of it on entry
  (`quaver_hold_back_eat()`: `gui_wps_show()`, Sounds' Now Playing), so one hold is one toggle however long.
- Never stacked: from a player page (`quaver_pomodoro_wanted()`, then `quaver_pomodoro_over_player()`) the Pomodoro
  screen opens over it, and hold BACK there just closes it, back to the page under it; BACK closes it too. The WPS
  leaves its theme first (`gwps_leave_wps()`) and enters it again after, as for its other screens; Sounds' Now Playing
  has the status bar off, and `quaver_pomodoro_open()` turns it on while the screen is open (PT-T15; else the
  screen would size itself with no header). The PT-T02 return over Now Playing is the same case.
- From Home's *Pomodoro* row, hold BACK closes it and `pomodoro_screen()` returns `GO_TO_WPS`: the player page, as
  a root screen, and BACK on it returns to the Pomodoro screen (`GO_TO_QUAVER_POMODORO` in `wps_from`'s list), whose
  BACK is Home.
- Opened by the PT-T02 return over a list, hold BACK closes it and that list gets `ACTION_TREE_WPS` from the same
  `get_action()` (`quaver_tree_wps_take()`, in `apps/action.c`), its own hold BACK: Now Playing, BACK back to the
  list.
- PT-T15's return over Sounds' Now Playing (`quaver_pomodoro_may_return()`, which makes it wait as a list) counts as
  over a player page (`player_waiting`): hold BACK just closes it. Back from the screen opened by hold BACK, Sounds'
  Now Playing posts `BUTTON_REDRAW` and redraws in PT-T15's `ACTION_REDRAW` (the status bar's pixels, then the page).
  PT-T15 turns the status bar on for every open in `quaver_pomodoro_open()`, which a page opened over needs.

Checked in the simulator, with music, then with *Fire*: Pomodoro → hold → player page → hold → Pomodoro → hold →
player page → hold → Pomodoro, one step a hold, a 3 s hold one step; BACK on a player page opened from Pomodoro →
Pomodoro → Home; BACK on the Pomodoro screen opened over a player page → that page; the PT-T02 return over a Music
list → hold → WPS → BACK → the list; with the timer stopped, hold BACK on the WPS and on Sounds' Now Playing does
nothing.

Found on the way:
- With *Resume after unplug* on, a stopped Sound's playlist isn't resumed (SFS-T01): Sounds opens, not Now Playing.
- At power on a Sound isn't resumed (SFS-T01); *Player* opens Sounds.
- The Pomodoro return (PT-T02) opens over a list or the WPS only, not over Sounds' Now Playing, as before.
- Kids Mode uses the same path: with sounds on the kids Home, a Sound's Now Playing now goes back to the kids Home on
  BACK, not the Sounds list.
- hold BACK in the parents' *Kids Mode* menu (Home → *Kids Mode*) went Home, with music too:
  `quaver_kids_screen()` turned the menu's `GO_TO_PREVIOUS_MUSIC` into 0 and `kids_screen()` returned
  `GO_TO_ROOT`. Now it's passed on and `kids_screen()` returns `GO_TO_WPS`; BACK on Now Playing returns to the menu
  (`GO_TO_QUAVER_KIDS` in `wps_from`'s list).
- Over a player page the Pomodoro screen's header has no *QUAVER* title: the WPS sets the status bar's title to none.

## Player: Pomodoro (PT-T01)

A focus timer, `apps/quaver_pomodoro.c`. Its screen fills the space under the status bar in Line's colours and accent,
whatever the theme (Orbit is going, so there's no Orbit look): a ring of Line's broken line, filled clockwise from 12
in the accent, empty dashes in Line's divider colour. In the middle is the time in
`64-Inter-SemiBold-Digits` (*25:00*). From an hour, *h:mm* is in those digits and *:ss* in `29-Inter-Bold` on the same
baseline, because *1:30:00* in the big digits is wider than the ring. *POMODORO* goes under it in
`13-Inter-MediumCaps`, or *PAUSED* in the accent. Fonts are found loaded, as the picker's are (B1-T31). **Setting:**
the wheel and PREV/NEXT step 5 min, from 5 min to the maximum, and the ring shows the time's place in that range. The
maximum is *Settings → Behaviour → Pomodoro → Maximum* (B1-T90; *Pomodoro maximum* before) (PT-T06, `pomodoro maximum`, minutes: 30 min to 6 h in 30 min
steps, 2 h at first (PT-T11; 2 h 30 min before); `quaver_pomodoro_max_mins()`). Choosing it lower than the last time started lowers that
time to it (the setting's callback, on OK). Like any setting at its default it isn't written to `config.cfg`, so a
player that never changed it gets the new default; a last time started over it opens at the maximum. It opens at
the last time started (`pomodoro minutes`, 25 at first). Hold OK goes back to 25. **Running:** OK starts it. The time
left counts down each second and the ring empties with it. OK pauses and resumes, hold OK asks *Stop the timer?*, and
BACK leaves the screen with the timer still running. The timer is `current_tick`'s, in RAM: it survives leaving the
screen, not a restart.

**The ring (PT-T03).** On the device the first ring (30 rotated pills from `SH_SEG`) looked blotchy: each dash was a
straight capsule at a different angle, sampled 4 × 4, so their edges and lengths wobbled. Each bounding box was also
cleared before it was drawn, which cut into the next dash's soft edge. It's now drawn by its own rasteriser,
`draw_ring()`:

- **24 dashes**, each a true annular sector: constant thickness 8 px (a touch under Line's 10 px segments), radial
  ends with Line's 2.5 px corner radius, and equal angles with a 6 px gap on the centre line. A dash is about 20 px
  long, so it reads as a line broken up, not as a row of dots. 30 or 36 gave pills hardly longer than they were wide.
- **Anti-aliased from a distance field.** For each pixel near the ring, `dash_dist()` gives the exact signed distance
  to a dash: a rounded box in (distance across the ring, distance past the radial end). Coverage is half a pixel
  either side of the edge, so every edge has the same softness. Fixed point (Q8 px, Q14 directions) and an integer
  square root, no floats, about 7,600 pixels. It's drawn only when the number lit changes.
- **Exactly symmetric.** The centre sits between pixels 159 and 160 and on the middle of the space under the status
  bar. Each pixel is folded into one quadrant (24 is a multiple of 4), its dash found there and mapped back to its
  place clockwise from 12. Mirrored left/right and top/bottom, the ring is the same to the pixel (checked on
  screenshots).
- **Room for the digits.** The radius is as large as the space allows, 3 px from its top and bottom: 102 px to the
  outside on the 320 × 240 screen, 94 px inside, against 89 px before.
- **The time and caption centred as one** on the ring's centre: from the big digits' visible top to the caption's
  baseline (capitals, so its visible bottom), not the fonts' line boxes. The digits' ink starts some rows below their
  line box's top. `ink_top()` finds how many by drawing a "0" as the screen opens, before the first update, and
  reading it back. In the simulator the ink runs from row 105 to 164, centred on 135.0, the ring's centre. Before,
  the time alone was centred and the caption hung below it, so the group sat 13 px low.
- No partly lit dash at the leading edge. While running, a dash goes out once its whole share of the time has gone,
  which reads cleaner than a dash half in each colour.

3× crops of the top right, before and after (dark before, dark after, light before, light after): 5 min, 25 min, the
maximum (6 h before, 2 h 30 after), and halfway through a 5-min run.

![](screenshots/pomodoro/ring-3x-5min.png)
![](screenshots/pomodoro/ring-3x-25min.png)
![](screenshots/pomodoro/ring-3x-max.png)
![](screenshots/pomodoro/ring-3x-midrun.png)

**The end.** `quaver_pomodoro_tick()` runs it from `quaver_action_update()` on the UI thread. That update only runs
when `get_action()` is called, and Now Playing waits in `get_action(TIMEOUT_BLOCK)`. So a tick task (`tick_add_task`,
interrupt context, does nothing but compare ticks) posts an empty `BUTTON_NONE` to the button queue once the time
is up, and every 200 ms while the end runs. `get_action()` returns `ACTION_NONE`, the next call sends the update, and
the end runs on time with the screen off and nothing pressed. In the simulator it was 0–1 ticks late. What happens
is *Settings → Behaviour → Pomodoro → End* (B1-T90; *Pomodoro end* before) (`pomodoro end`):

- **Chime and fade music** (the default): the chime over the music ducked, then once it has rung (3.2 s), the fade
  from there.
- **Chime only**: the chime over the music ducked, then the music back up and on.
- **Fade music only**: the fade, at once.

The **chime** is made in code: A5 then E5 450 ms later, each a sine with a quieter octave over it, a 6 ms rise and
an exponential fall (about 0.75 s time constant), peaks around −17 dBFS on its own (−9 over music, see below). It plays on the mixer's beep channel
(`PCM_MIXER_CHAN_BEEP`), a 512-frame block at a time from a 1024-entry sine table, so it's heard over the music or on
its own.

**Heard over the music (PT-T12).** On the device, with Now Playing open, the chime went unheard. In the simulator
the end ran on time on every screen: Line's Now Playing, Sounds' Now Playing, Home, a list and the Sleep Timer
picker, screen on or off. The mixer pulled every block of the chime. The cause was level: at the player, music
plays, and the chime (then peaking around −20 dBFS) sat about 9 dB under music at −16 dBFS RMS. The default mode's fade only
starts after the chime, so the music was at full volume all the while it rang. With loud test audio its notes
were 18–23 dB over the music in their own bands for about a second, then gone in it. Now what plays is
**ducked 12 dB** while the chime rings, with stock's soft mode (`pcmbuf_soft_mode()`, as for seeking), which lowers
only the playback channel and lives with pcmbuf's own fades. The chime is also louder, but only over music:
+3 dB in its table, and ×2.5 (+8 dB) more while something plays (`ch.gain`), so it peaks around −9 dBFS. On its own
it stays at about −17. The user's track was AAC (M4A) and its fade did run. In the simulator, AAC at 44.1 kHz and at
48 kHz (the mixer switching rate; the chime follows `sampr_changed`) chimed on time at the right pitch. Over a hot
AAC track (about −11 dBFS RMS, as commercial music is mastered) its notes now stand 32–38 dB over the ducked music,
and they carry the overall level for about 2 s. With *Chime only* the music comes back up after the chime. With *Chime and
fade* the fade starts from the ducked level, and the duck is let go with the fade's hold (`fade_done()`), on every
way out. The screen wake (PT-T07) was already happening; with the player open and lit there's just nothing for it
to change. The **fade** applies to whatever plays (music, a podcast, a Sound) and is Sounds' timer fade
(SFS-T01): the volume held (PT-T05: `quaver_volume_hold_by()`, its own hold), then the volume set down in its dB
steps to the lowest over 10 s. The volume
buttons move what it fades from. Then `audio_pause()`, and a second later letting go of the hold puts the
kind's volume back. Paused or stopped during the fade, the volume comes back at once. Nothing playing: chime only.

**The screen lights at the end** (PT-T07), in all three modes: `end_begin()` calls `quaver_screen_wake()`
(`apps/action.c`), then the normal backlight timeout applies. With *Screen off and lock* the buttons **stay locked**:
the backlight's ignore is lifted for that one `backlight_on()` and set again. It is only checked in `backlight_on()`,
so the timeout still turns the screen off, and button presses still don't light it. The volume buttons work and POWER
unlocks, as before. The wake counts as the screen having been lit for the next press. A press within the timeout then
acts instead of only lighting the screen (UTL-T25), and POWER turns the screen off instead of just lighting it.

**"Pomodoro done"** (PT-T13): a visible sign of the end even when the screen is already on. It's Quaver's info toast
from the bottom (B1-T79, `splashf()` → `quaver_splash()`), not a new one, on whatever screen is open: Line's and
Sounds' Now Playing, Home, a list (any screen waiting in `get_action()`). On the Pomodoro screen too, which has no done state of its
own (it shows the ring emptied at *0:00*, then goes back to the time set), so the toast is the sign there as well.
`quaver_pomodoro_tick()` shows it (`toast_step()`) once `end_begin()` has started the rest: wake, chime, duck and
fade setup. The toast runs on the UI thread for its usual 2 s, because B1-T79's toast slides in and sleeps there.
Keys pressed meanwhile wait in the queue and are handled after it, and nothing is lost. The chime and the duck play
on their own. The default mode's fade starts 3.2 s after the end, after the toast. *Fade only*'s fade begins with the
end, so its clock (`end_since`) is moved on by the toast's time: it goes on from where it was, smoothly, instead of
jumping 2 s ahead. From screen off the wake may light the LCD a moment later (`lcd_active()`), so the toast waits
up to a second for it, with the tick task keeping the UI thread awake; in the simulator it was 0.19 s. Dwight's
status-bar time (PT-T04) still reads *0:00* under the toast and goes once it's gone.

| Now Playing | Home | Sounds' Now Playing | The Pomodoro screen |
| --- | --- | --- | --- |
| ![](screenshots/pomodoro/done-toast-now-playing.png) | ![](screenshots/pomodoro/done-toast-home.png) | ![](screenshots/pomodoro/done-toast-sounds.png) | ![](screenshots/pomodoro/done-toast-pomodoro.png) |

`apps/quaver.h` has the contract for Home's row and the way back to the screen (POM-T02): `quaver_pomodoro_screen()`,
`quaver_pomodoro_running()`, `quaver_pomodoro_tick()`. PT-T02 put it on Home and
removed the temporary *Settings → Behaviour → Pomodoro* row; *Pomodoro end* stays there.

| Set (25 min) | Set (1 h 30) | Running | Paused | Stop? |
| --- | --- | --- | --- | --- |
| ![](screenshots/pomodoro/line-dark-set.png) | ![](screenshots/pomodoro/line-dark-set-hours.png) | ![](screenshots/pomodoro/line-dark-running.png) | ![](screenshots/pomodoro/line-dark-paused.png) | ![](screenshots/pomodoro/line-dark-stop.png) |
| ![](screenshots/pomodoro/line-light-set.png) | ![](screenshots/pomodoro/line-light-set-hours.png) | ![](screenshots/pomodoro/line-light-running.png) | ![](screenshots/pomodoro/line-light-paused.png) | ![](screenshots/pomodoro/line-light-stop.png) |


## Player: Pomodoro, the volume after its fade and the fade back in (PT-T05)

Testing on the player: the fade left the volume down, and a new timer should bring what it paused back in.

**The cause.** The volume's per-kind memory (B1-T75, `apps/quaver_volume.c`) had one hold, a `bool`, shared by
Sounds' timer fade and the Pomodoro's. `switch_to()`, a change of kind, cleared it. So when another kind played
during the Pomodoro's fade (a sound fading and music started, say), the hold was gone. The fade went on stepping the
new music down, and with nothing held each step was kept as that kind's volume. At the end `quaver_volume_hold(false)`
did nothing, because nothing was held, so the music stayed at the lowest volume, remembered as Music's, also after a
power off. Measured in the simulator with the volume logged: a sound fading from −41 dB with music started 4 s in,
and Music's remembered volume ended at −72 dB, paused. One fade's end could also let go of the other's hold
(Sounds' timer and the Pomodoro at once), with the same effect. Fading one kind to the end and then playing anything
did restore correctly in every way tried (a Sound on its own Now Playing, music on the theme's, Home idle, the
screen reopened by PT-T02, the screen off and locked).

**The fix.**

- `quaver_volume_hold_by(who, hold)`: each fade has its own hold (`QUAVER_VOLUME_BY_SOUNDS`, `_POMODORO`; the
  old `quaver_volume_hold()` is Sounds'), and the kind's volume comes back when the last one lets go.
- A change of kind no longer ends a hold. Its owner does: the Pomodoro's fade notes the kind it fades and ends at
  once, putting the new kind's own volume in place, if something of another kind plays (or it's paused or stopped).
  Sounds' fade already ended when something else played.
- Each source's remembered volume isn't touched by a fade, so it's right after a power off too (`quaver_volume_init()`
  puts it back).

**The fade back in.** When the end's fade pauses, the Pomodoro remembers the file it paused. If that's still paused
when a timer next starts (the same file, not played, stopped or replaced: checked at each update), the start resumes
it from the lowest volume and fades it in to the volume over 5 s (`FADE_IN_S`; the fade out is 10 s), held as the fade
out is. A volume button in it ends it at the volume chosen, which is then that kind's. Paused, stopped or another
kind played meanwhile: the kind's volume back at once. Nothing faded (*Chime only*, or nothing playing at the end),
or already played again: a new timer doesn't touch playback.

## Player: one sound tile in place of the cover (SFS-T08)

A sound has no album art, so where Line shows a cover it showed the no-art tile, the same as a song without one.
Now a sound gets its own tile everywhere Line shows a cover: `noart.bmp`'s rounded tile in the accent, with a
waveform in the ink (the colour drawn on the accent: the theme's near-black or white, as `quaver_get_look()` gives
it), drawn in code. No bitmap per variant, so it works in every Line theme (light/dark × the six accents).

**The tile.** `quaver_sound_tile(bg, x, y, s, r_x8)` (`apps/quaver_card.c`), s × s px in the current viewport: the
box in `bg` (the page), then the tile as `SH_RRECT` in the accent and five bars as `SH_SEG` (round ends) in the ink,
all anti-aliased with `quaver_fill_shape()` (`apps/quaver_shapes.h`). Everything is in proportion to `s`, so it reads
the same at every size: the bars 9 % of the tile wide, 14 % apart, 24 / 48 / 70 / 48 / 24 % tall, centred. The radius
is the cover's at that size.

| Where | Size, radius | Who draws it |
|-------|--------------|--------------|
| Home's card, whole (and Kids Mode's Home: the same card) | 78 px, 7 | `draw_art()`, `apps/quaver_home.c` |
| Home's card, small (the hidden part shown) | 40 px, 3.6 | the same |
| Home's card in a slide's frames | 78 → 40, in proportion | the same |
| Home's card while nothing plays, for what OK resumes (B1-T74) | as above | the same: `quaver_resume_last()`'s path |
| Sounds' own Now Playing (where a playing sound is seen) | 78 px, 7, centred above the name | `np_draw()`, `apps/quaver_sounds.c` |
| Line's Now Playing | 78 px, 7 | the skin's viewport `o` with `%Qu(7)`, `apps/quaver_card.c` |

**Home.** The firmware draws the card's art in every state (KM-T07), so `draw_art()` checks the card's item (the
playing track, else what OK resumes) with `quaver_is_sound()` and draws the tile instead of the art or `noart.bmp`.
No skin change.

**Sounds' Now Playing.** While a sound plays, *Player* opens Sounds' own Now Playing (SFS-T01). In Line it has the
tile at the top, under *SOUNDS* (`top` + 8), from `top` + 30, then the name (`top` + 120), the timer and *Playing* /
*Paused*. Orbit's layout is as it was.

**Now Playing.** So the theme's Now Playing is only seen with a sound in odd cases. It's covered anyway, without new skin tags: the skin picks a third
viewport over the art for a sound, with stock tags (a file right in `/Sounds`: `%d(1)` is `Sounds` and there's no
`%d(2)`):

```
%?and(%if(%d(1),=,Sounds),%if(%d(2),<,1))<%Vd(o)|%?C<%Vd(a)|%Vd(n)>>
%Vl(o,16,34,78,78,-)%Vb(<page>)%Vf(<page>)
%Qu(7)
```

`%Qu` marks the viewport as it does for art (B1-T66). When `wps_display_images()` is done with it
(`quaver_art_round_done()`) and no art was drawn there, the viewport is on the page (`%Vb` = `%Vf`: not an art card,
whose art may just not have been redrawn on this pass) and a sound plays (`quaver_is_sound()`), it draws the tile over
the whole viewport at `%Qu`'s radius. Orbit's and Line's art viewports have a surface `%Vb`, so they never get it.

**Not changed.** Music shows its cover or `noart.bmp` as before. Orbit (being discontinued) is unchanged. The resume
cards on Music and Podcasts never hold a sound.

## Player: a sound's name on Home's card and Now Playing (SFS-T09)

Line's Home card and Now Playing show a track's title tag, else its file name (`%?it<%it|%fn>`). So an untagged sound
read "02 Ocean waves" where the Sounds screen and the card while nothing plays (B1-T74) say "Ocean waves". Now a
playing sound shows its name everywhere as the Sounds screen does (`quaver_sound_name()`, `apps/quaver_sounds.c`:
the extension and an "NN " prefix go), with *Sounds* under it, tagged or not. The skin can't strip a prefix from a
file name, so the firmware draws the name, and the skins hide their own text for a sound with the stock-tag test from
SFS-T08 (a file right in `/Sounds`: `%d(1)` is `Sounds`, no `%d(2)`).

- **Home's card** (`apps/quaver_home.c`, also Kids Mode's Home): `card_lines()` gives a sound its name and
  *Sounds* (no line 3), and while one plays `quaver_home_draw()` draws the text at rest too (as in a slide's frames,
  KM-T07), at the same places, fonts and colours as the skin's, the title "…"-ended if it's too long (the skin's would
  scroll). The `.sbs` (`tools/quaver-line-lists.py`) then shows group `g`, the whole card's progress alone, for the
  whole card, and nothing for the small one; the progress stays the skin's, which follows playback.
- **Line's Now Playing:** the title line is empty for a sound and the artist line says *Sounds* (the skin's own font
  and colour). The firmware draws the title with the tile (`quaver_art_round_done()`, `apps/quaver_card.c`): beside
  the art viewport, 12 px right of it to 16 px from the edge, in `23-Inter-SemiBold` and the theme's text colour,
  over the page each pass. The art viewports now come after the text's in the `.wps`, so the empty title line is
  drawn first.
- **Not this way:** setting the title in the playing track's `mp3entry` (one place, no skin change) doesn't hold:
  playback copies the entry from the buffer again during the track (`id3_write(PLAYING_ID3, bufgetid3(…))`), and
  setting it there would be a core change.

Music is as before: its tags, else its file name, from the skin.

## Companion: the scheduled briefing (DB-T07)

**Config.** `schedule:` in `briefing.yaml` (`Config.ScheduleOf`, `SetSchedule`) holds `at: "HH:MM"` (in the
briefing's zone; empty or `off` means no schedule) and `days: [mon, …]` (left out means every day). Any other keys
under `schedule:` are kept as they are.
- `Schedule.Next(t)` is the first run after t.
- `Schedule.Due(now, last)` is the latest run at or before now, if it's after the last one made and no more than
  `CatchUp` (2 h) ago.
- On a day when daylight saving skips the time, the run is at the moment after the jump.
- Both use the wall clock (`Round(0)`), never the monotonic clock, so time the computer spent asleep counts as
  passed.

**The scheduler** (`briefing.Scheduler`) has no timers of its own. The agent calls `Tick(ctx, idle)` on every look
for cards (every 3 s), one call at a time, alongside any sync. A sleep, a suspend or a clock change just makes the
next Tick see a different time. Each Tick:

1. **Makes a due run.** `MakeFor` uses the run's own day as covers. The scheduler writes `facts.json`,
   `script.json` and `script.txt` into `briefing/ready/<day>-<unix>/` under the config folder, then calls the
   `Prepare` hook (DB-T03), which writes the audio, chapters and notes, and `prepared.json` last. The folder is
   ready only once `prepared.json` is there. If the run fails, it's tried again every `RetryEvery` (5 min) while
   it's still due.
2. **Records it** in `briefing/schedule.json`: `last_run`, a failed run with its error, `ready` (the day, the
   folder, the writer, and the cards it was delivered to, by device id), and `held` (below).
3. **Delivers a ready briefing** that's still current (its day is today or later):
   - to each held card, mounted again (below);
   - to each idle card that doesn't have it.

   It calls the `Deliver` hook (DB-T03), which takes the card's lock itself: `device.ErrLocked` (a sync) means
   try again on the next Tick. It then writes a Done block to the card's USB status block (*Daily Briefing for
   … added*) and ejects the card if its *Eject when done* is on.
4. **Removes ready folders** for days that have passed, and held cards older than `HoldFor` + `CatchUp`.

`idle` are the cards the agent has synced since they were plugged in, with no sync running or waiting to retry.
So a card just plugged in gets its sync first, and the scheduler never touches a card during one.

**At a sync.** `Deps.BriefingSchedule` and `Deps.BriefingReady` are set for the syncs the agent or `quaver sync`
runs (not a dry run).
- **A ready briefing.** `BriefingReady(covers)` gives the folder of a scheduled briefing for the day the sync's
  briefing covers. DB-T03's `makeBriefing` delivers that one rather than making another.
- **Holding the card overnight.** The firmware takes SCSI START STOP UNIT's eject (`ejected[lun]`) but not its
  load, so an ejected card can't be written again until it's plugged in again. It's stock Rockbox, so this isn't
  changed. Nor is the card left mounted overnight: unplugging a mounted card is how cards get corrupted. Instead,
  when a sync ends (with *Eject when done* on) and a run is due within `HoldFor` (24 h):
  1. The sync rewrites its final status block with state `Held` (6), the message *Briefing at 05:30. Done: …* (the time first, as the player takes the first HH:MM and a long message is cut at the end), and the
     seconds to the run at offset 280 (DB-T09's field).
  2. It unmounts the card with `device.Unmount` (Linux `udisksctl unmount`, macOS `diskutil unmount`), which
     flushes it but doesn't eject it.
  3. It records the card with `Scheduler.Hold(id, dev)`.

  If the unmount fails (no udisks), the sync ejects the card as usual, and the card gets the briefing at its next
  sync.
- **At the run**, the scheduler mounts each held card again (`device.MountAgain`: `udisksctl mount -b`, or
  `diskutil mount` then `diskutil info` for the mount point).
  - It checks the device id, so another card on the same device node is unmounted again.
  - It delivers the briefing, writes the Done block and ejects the card.
  - Meanwhile `Scheduler.Quiet(mount)` tells the agent not to sync the card (`Agent.Quiet`).
  - If the delivery fails, the card is unmounted again and tried again after `RetryEvery`.
  - A device that's gone (unplugged) is forgotten.
  - A held card plugged in again is released at its sync (`Release`).
  - On Linux, the agent's auto-mount doesn't mount an unmounted card again until it's plugged in again
    (`WhyEjected`), so only the scheduler mounts it.

**The next run on the card (DB-T09, battery care).** The player learns the next run from the USB status block,
not a file. Offset 280 holds a u32 little-endian: the seconds from that block's write to the next run. 0 means the
block doesn't say (the player keeps what it knew), and 0xFFFFFFFF means none scheduled. Relative seconds mean the
player's clock doesn't matter. Kevin's `usbstatus.NextBriefing` hook fills it on every block write. It's set to
`Scheduler.NextSeen`, the next run as the last Tick saw it, so the hook does no I/O. The player gets it whenever a
block is written: at a sync, the Held block, and the Done block after a delivery.

**USB status states.** `Held` (6) is final, like Done. It means safe to unplug, but no SCSI eject has come. The
player shows *Synced. Safe to unplug. Briefing at HH:MM* (DB-T09's screen).

**CLI.** `quaver briefing schedule HH:MM [--days mon-fri] | off`, and with no arguments its status
(`Scheduler.Status`), which `quaver agent status` also prints. The status gives the next run, a briefing waiting
for a card, held cards, a failed run, and "no voice in this version" while `Deliver` isn't set.

## Companion: voices by accent, and an Australian man (DB-T13)

The user syncs from an Ubuntu server and wants a male voice, Australian if
possible. In order of priority:

1. a local British man that runs on the server;
2. macOS's Australian Lee for Mac users;
3. an opt-in cloud Australian man.

**No local Australian man.** We checked every model sherpa-onnx can run:

- Piper has no en_AU voice.
- MeloTTS's English model has an Australian speaker, but she's a woman.
- Coqui's VCTK VITS has two Australian men (p326, p374). It ships no speaker
  map, and the map Coqui publishes doesn't match the speakers' pitch (53 of
  109 disagree), so we can't name them. Its quality is also below Kokoro's.

So the local choice is a British man.

**Accent and gender.** Each voice now has an `Accent` (a BCP-47 tag: en-GB,
en-AU) and a `Gender`. They come from:

- Kokoro: its id prefix;
- Piper: a table;
- `say`: its locale column, with genders from a table of macOS's English
  voice names (`say -v '?'` doesn't give them);
- espeak-ng: its Age/Gender column;
- the cloud: the provider's voice list.

`voices --accent/--gender` filters on them. The TUI's picker lists every
engine's voices, not only the configured engine's (`briefing.VoiceChoice`
gained Engine, Accent, Gender and Cloud), and choosing a voice sets its
engine. Piper's `en_GB-northern_english_male-medium` joins `alan` as a
second British man.

**Cloud engines** (`voice/cloud.go`): `azure` (Speech REST, SSML,
`riff-24khz-16bit-mono-pcm`) and `google` (`text:synthesize`, LINEAR16).
They're engines like the others, so per-section rendering and chapters are
unchanged.

- **Ready** needs three things: `cloud_consent: true` in the voice settings,
  a key in the keychain (`briefing:voice:<provider>`, never in YAML), and for
  Azure a region.
- **Consent is in the computer's profile** (SET-T02), not in `settings.json`:
  "consent" is in cardsettings' `localWords`. A Mac's Lee and a server's
  cloud voice are separate decisions, and it counts for one provider.
- **Text is sent in pieces.** It goes in whole sentences of at most 4,000
  bytes (Google takes 5,000), and a 429 or 5xx is retried once.
- **Errors never contain the key.** The key goes in a header, never the
  URL, and URL errors are unwrapped so the address isn't printed.

**Fallback.**

- *Cloud or `say` can't speak at choice time:* Choose picks the best local
  voice instead: Kokoro, then Piper, then the system's. It matches the
  configured voice's gender, so an Australian man becomes Kokoro's
  `bm_george`.
- *A cloud voice fails partway through:* Render speaks the whole briefing
  again with `Choice.Fallback` and puts a warning in `Episode.Warning`. One
  voice throughout keeps the chapters consistent, rather than switching
  voices mid-episode.
- *Other engines:* they keep DB-T03's system fallback.

## Companion: Daily Briefing AI writer (DB-T02)

`internal/briefing/ai` implements `briefing.Writer` with a language model. Its `init` sets `briefing.NewAIWriter`,
so `briefing.WriterFor(cfg, "ai")` (and `quaver briefing preview --writer ai`) gets it wrapped in the template
fallback. Settings are the `writer:` map, decoded with `Settings.Decode` (`ai.Settings`).

**Providers** (`ai.Provider`: `Generate(ctx, Request) (Result, error)`, `Cloud()`):

- `Ollama`: `POST /api/chat`, `stream: false`. `format` is the reply's JSON schema (Ollama ≥ 0.5 constrains the
  output to it), and the options are `num_ctx` 8192, `num_predict`, `temperature` 0.3 and `keep_alive` 5m. The
  keep-alive stops the article summaries and the briefing from reloading the model between calls. Setup uses
  `/api/version`, `/api/tags` and `/api/pull` (streamed progress).
- `OpenAICompatible`: `POST {base}/chat/completions` with `response_format: json_object`. That's the mode every
  compatible server has, so the prompt describes the shape (its ids listed, BSA-T15). A loopback base URL isn't cloud.
- `Anthropic`: the official Go SDK (`anthropic-sdk-go/v2`, which is why `go.mod` is `go 1.25`). It calls
  `Beta.Messages.New` with `output_config.format` set to the schema (structured outputs) and `effort: low`, since
  a briefing is a short, well-specified job. The default model is `claude-haiku-5-5` (cheap and fast), and
  `claude-sonnet-5-5` is the documented "better writing" choice. On models that support it (Sonnet 5.5, Opus,
  Fable; not Haiku), it also sets the server-side refusal fallback (`fallbacks: "default"`, beta
  `server-side-fallback-2026-07-01`), so a classifier false positive is re-served instead of losing the briefing.
  The OpenAI-compatible provider stays on plain `net/http`.

A provider returns `ErrUnavailable` (wrapped, with the reason) when it can't be used at all: nothing listening,
the model not pulled (Ollama's 404 *not found*), a missing or refused key, or a cloud provider without
`cloud_consent`. `Write` returns that error, and the `WriterFor` wrapper uses the template with
`Script.Writer = "template (the AI writer failed: …)"`, the one-line warning. A timeout (`timeout`, 5 min local
and 90 s cloud, over the whole briefing) does the same.

**The prompt** (`prompt.go`). The system prompt sets the voice: spoken, no preamble, filler or sign-off fluff,
and only as long as the information takes. Then come the rules, in capitals so a 3B model keeps them:
- **Facts are the only source:** no invented, estimated or calculated numbers, times, names or events.
- **About me is context, not facts:** it's used for relevance, and never reported as news.
- **Advice is worked out for you:** say every piece of a section's advice in that section, with its times and
  numbers; don't invent other advice, and don't read the weather out hour by hour. (Until BSA-T01 the model was
  asked to combine sections itself. `phi4-mini`, a 3.8B model on a CPU, did that badly, so Go does it now; see
  *Advice* below.)
- **Say every event:** each calendar event by its title and time, with its advice; advice as well as the events,
  never instead of them (BSA-T10).
- **Sections:** follow each section's instruction, drop a section with nothing worth saying, honour
  `relevant_only`, and the news modes (headlines, one sentence, or a summary from the item's summary).

The user message is JSON: the day, `made_at`, the place, the profile (About me, name, commute, leave time, work
hours, clothing rule), the sections (id, kind, title, instruction, relevant_only, mode, and items with text,
fields and summary, and the section's `advice`, its sentences). The weather section's hourly items are left out:
`phi4-mini` read them out as a list, and its advice says what matters of them; they stay facts for the fact check.
It never includes URLs, so the model can't read one out. The show notes add the facts' links
afterwards. The reply's shape and schema are built per briefing from the facts (BSA-T15, below). Only ids from the
facts, plus `intro` and `outro`, are kept, in the facts' order, with the facts' titles, so the chapters line up. A
news section's entries are per story (BSA-T03, below).

**The reply's schema** (BSA-T15, `ai/schema.go`). The schema was fixed (`{"sections":[{"id","text"}]}`), and the
story ids were only in a prompt sentence. A 3.8B model (`phi4-mini`) then wrote a news section as one `news` entry,
twice, so every story fell back to the template. Now `replySchema(f, shape)` lists the exact ids:

- **Ids, in the order said** (`entries`): `intro`; each section's id; for a news section with stories, its id (the
  optional lead-in), then each story's `<section>#<n>`; `outro`.
- **Shape:** one object whose properties are those ids, each a string, with `additionalProperties: false`. The
  properties are written in order (`orderedProps`, since a Go map would sort them), so a constrained model writes them
  in the order they're said.
- **Required:** `intro`, `outro`, every section with items, and every story of a news section that isn't
  `relevant_only` or instructed: what `missing()` checks. A `relevant_only` or instructed section's stories are
  optional (it may leave some out; `missing()` asks only if it leaves out all of them, which a schema can't say). A
  lead-in is always optional, and one over 20 words is still dropped.
- **Providers:** Ollama gets it as `format` and Anthropic as `output_config.format`; both constrain the reply to it.
  The OpenAI-compatible provider (`json_object`, no schema) has only the prompt: the user message ends with the same
  ids in order, the optional ones marked (`replyShapeText`). Every provider gets that line.
- **Reading back** (`replyTexts`): the object; or the shape asked for before, `{"sections":[{id,text}]}`, which a
  model without the schema may still send. Values that aren't strings are passed over.

An array of `{id,text}` with `id` an `enum` of the ids was tried too. On `phi4-mini` (Dwight's runs, 4 threads)
both shapes gave 0 story fallbacks, but with the array one run read each story's fields out ("Source: … Title: …"),
and another run's retry hit Ollama's token repeat limit. So there's one shape, the object. `TestRealOllama` counts the
template's sections and stories from the fallback's log line, which names them by id (`sections`).

**Advice** (BSA-T01, `briefing.Advise(f, p, comfort, now) []Advice`, `advice.go`). Each `Advice` is a finished
spoken sentence, the id of the section it's said with, its kind and its values (`Fields`). Both writers use it: the
AI writer gets it in the prompt, and the template writer reads each section's advice after its items (and lists it
in the show notes). The kinds:

| Kind | From | Says |
|------|------|------|
| `rain` | the hours | when the chance first reaches `RainPct` (40%), the peak and its hour, and when it drops below again ("for the rest of the day" if it doesn't) |
| `commute` | `commute_time`, the end of `work_hours` | the temperature and rain chance at the hour they leave, and heading home; a rain jacket at `RainPct`, else a jacket under `JacketBelowC`. Only with a leave time. `commute` is named when it's one word (*by bike*, *on foot*). |
| `clothing` | the hours from the leave time (else 7am) to 9pm | layers when the coldest and warmest are `LayersSwingC` apart (with a jacket if the coldest is under `JacketBelowC`), else a jacket, else *dress light* from `HotAtC`. The overnight low doesn't count. |
| `event` | each timed event's hours | rain from `RainPct` (an umbrella), heat from `HotAtC` (water), UV from `UVHighAt` (sunscreen), in one sentence. Not for an event at Zoom, Teams or a link. |
| `free` | the first timed event | *You're free until 11am* when it starts at 10am or later, unless the briefing is made after 10 that morning |
| `clash` | consecutive timed events | one that runs straight into the next, or overlaps it |
| `sunset` | the weather's `sunset` | an event starting from 3 hours before sunset to an hour after that ends after it |

`Comfort` holds the thresholds: `JacketBelowC` 18, `LayersSwingC` 10, `HotAtC` 30, `UVHighAt` 6 and `RainPct` 40
(`DefaultComfort`; a zero field is its default). It comes in `Options.Comfort`, zero for now; the BL clothing
question will fill it from learning. A temperature in the profile's clothing text (*a jacket if under 15*) wins over
`JacketBelowC`. Hours and events already past are left out when the briefing is for today, and all-day events are
ignored.

The weather source now fetches all 24 hours into `Section.Hours` as well as the six key hours in `Items`. The hours
are only for `Advise`: they aren't in the prompt (the advice is) or said. Facts without `Hours` (older ones, the
sample) use the items, and an event or leave time between them takes the hour before, up to 3 hours.

The advice's text and fields are added to the fact check's sources (`factTexts`), so its numbers ("13 degrees at
7am", worked out from hours the model never saw) are facts, not "calculated".

**Advice inside its section** (BSA-T10). With the advice in one list beside the sections (BSA-T01), the real
`phi4-mini` run ignored it and read the hourly weather items out as a list. With each section's advice inside it and
no hourly items, it said the advice. But at first it said only the advice in the calendar section, dropping the events,
and it left the rain window out. So the rain window and the commute are `Required`, with `Says` the values that show
they were said (the rain's start time and peak percent, the leave or home time). The writer's `unsaid` check finds,
in each section the reply does say:

- **a calendar event not yet over whose title isn't said** (`KindEvent`). A clear part of the title counts: at least
  half its words of three letters or more, one of them not a common word like *meeting* or *call*, ignoring case,
  plurals and *'s*. So *Soccer* names *Soccer training*, but *the meeting* doesn't name *Staff meeting*. A calendar
  section with an instruction or `relevant_only` may choose its events.
- **required advice whose values aren't all in the text** (`KindAdvice`). A time counts however it's written
  (*3 pm*, *15:00*, a bare *3*), and a number as a number.

Each is a problem like a wrong fact. The retry lists them ("These were left out. Say each in its section: - calendar:
Staff meeting"), and a section still leaving one out takes the template's text, which says every event and the
advice.

**Article summaries.** Each item with `Detail` in a `summary`-mode section gets its own call, with a summary
prompt and 200 tokens, up to `max_articles` per briefing (3 local, 8 cloud). Each summary is fact-checked against
its own article, and one that fails is dropped. The briefing then gets the summary in place of the article, so
the prompt stays small on a CPU.

**A story said briefly** (BSA-T12). The real `phi4-mini` run on #242 read most of an article out: about 110 of 193
words. Its "summary" of a four-sentence article was the article. That passes the fact check against itself, and it
went to the main prompt as the item's summary. Summary calls weren't logged when they succeeded, so the log showed
none. Now:

- **Summary length:** a summary is cut to its first `briefing.SummarySentences` (3) sentences and `SummaryWords` (60)
  words, whole sentences, at least the first (`brief`). Each call is logged at debug level, with the words kept.
- **Without a summary:** an item past `max_articles`, or one whose summary failed, gets its article's first sentences
  the same way (`brief(Detail)`), not just its headline. The full article never goes to the main prompt; `Detail`
  is only in the summary call and the fact check's sources.
- **Headlines mode:** items lose their `sentence` field, so a headline is all there is to say.
- **The length check** (`shapeProblems`, `KindLong`): a story says at most one sentence in `headlines` and
  `one-sentence` modes, and the summary's three plus the headline in `summary` mode, as the template says it.
  Longer is a problem: the retry, then a fallback. A story that falls back is its headline and its checked summary
  when there is one (shorter than the article's sentences), else the template's. The template says a summary-mode
  story as its headline and the article's first two sentences: `SummarySentences` (3) in all.
- **A preview run** (`phi4-mini`, before T10 was in the branch) logged the summaries cut to 39 and 32 words. It still
  wrote the news in one entry rather than per story twice, so both stories fell back. That's why the fallback uses
  the summary.

**Filling in what's left out** (BSA-T16). After T12 and T15 the stories came through. But in run after run, phi4-mini
left the commute advice out of the weather twice, so the whole weather section went to the template. It also often
dropped the soccer umbrella (not required then) and sometimes said a summary-mode story as its headline alone. So a
piece the model leaves out no longer costs it the section. Each "left out" problem carries its own `Fill`, text
that's already a fact:

| Problem | Fill |
|---------|------|
| `KindAdvice`: required advice not said (the rain window, the commute, and now an event's weather) | the advice's own sentence (`Advice.Text`) |
| `KindEvent`: a calendar event not named | the event's item text ("Staff meeting, 08:30 to 09:15, Library.") |
| `KindShort`: a summary-mode story that's only its headline (`onlyHeadline`: one sentence naming the title, at most two words more) | its checked summary, else the article's first sentences (`brief`) |

They're still asked for by name in the retry. After the retry, a section with only these problems keeps the model's
text, with each `Fill` added once, in order, as sentences after it (`fill`). It's logged as "filled in what the model
left out", with each section and kind. Only a section with a problem without a fill (a wrong fact, a story too long,
a travel word or advice in the intro or outro), or one left out entirely, takes the template's. Event-weather advice
is now `Required`. Its `Says` are what to take, in any of its words (`umbrella|jacket|raincoat…`, `water|drink`,
`sunscreen|…|hat`; `saysValue` takes `a|b` as either). It isn't required in a calendar section that may choose its
events. `TestRealOllama`'s table has a *filled* column.

Two more checks on a story (BSA-T16). The first runs after the fill-ins showed both. **A story is checked
against its own item only** (`storySources`: its text, article, fields, times and checked summary, plus the
place, the date, the listener and About me). phi4-mini once said the heatwave's summary under the light-rail
headline. The whole-briefing check passed it, since those facts are in the briefing, but the listener can't
tell it's wrong. Now it's a wrong fact in that story: the retry, then the headline and checked summary.
**A story is at most `StoryWords` (60) words**, headline included (`KindLong`, "N words"). A whole article
squeezed into two long sentences was within the sentence limit.

**Intro and outro.** The same run ended "Drive safely home, Sam." to someone who bikes. The prompt now says the intro
and outro are only a greeting and a goodbye: no advice, and nothing about how they travel or how their day will go.
The check (`KindTravel`) finds a word for a way of travelling (*drive, traffic, bike, train, bus, tram, ferry,
walk…*) that the profile's `commute` doesn't name. When the profile has no commute, any travel at all counts,
*commute* and *ride* included. Advice wording there (*don't forget*, *remember to*, *stay hydrated*, *take a…*) is a problem too
(`KindGreetingAdvice`), since the sections say the advice. ("Light rail" isn't a travel word; it's news.) Each is a
problem like the others: asked again. If it's still there, only those sentences are dropped (`trimGreeting`), and the
greeting or goodbye is kept. In the T16 runs, phi4-mini twice ended "That's your briefing… take a rain jacket": now it
says "That's your briefing…". The template's intro or outro is used only when nothing is left ("Drive safely home,
Sam.") or when there's another problem, such as a wrong date. The drop is logged.

**The fact check** (`factcheck.go`). `Sources` indexes every fact string: the items' text, fields and detail,
their times as `15:04`, the section titles and instructions, the place, the date, the profile, and About me.
`Check` extracts these from each section's text:

| Kind | Matches |
|------|---------|
| time | `3 pm`, `3pm`, `3:30 p.m.`, `15:00`, a bare hour after *at/from/until/by/before/after/around*, and the first hour of a range (`4 to 5:30`), as minutes since midnight. A time with no am/pm matches either half of the day. ISO stamps in the facts count. |
| temperature | `18°`, `18 °C`, `18 degrees` |
| percent | `40%`, `40 percent`, `40 per cent` |
| number | any other number. Rounding is allowed (24.6 → 25, 24.4 → 24), as is a 0.05 difference. |
| name | runs of capitalised words that don't start a sentence. Each word must be in the sources (case-insensitive, `'s` dropped). Days, months, *I* and *today/tomorrow* are exempt. |

Spans are claimed in that order, so a time's digits aren't checked again as a number. If anything fails, or the
script is over `max_words`, the model is asked once more. The retry adds the problems ("time "2 pm" isn't in the
facts (in weather)"), the length and its first reply to the same prompt. A section with facts that the reply leaves out
is a problem too (`KindMissing`), asked for by id in the retry. Sections still failing or missing take the template
writer's text for that section, in their place. A script still too long is cut at the last whole sentence under the cap. An
unparseable reply is retried once and is then an error. The log records each step and how long it took.

**Choosing the default model.** `TestRealOllama` (`QUAVER_TEST_OLLAMA_MODELS=a,b go test ./internal/briefing/ai -run
RealOllama -v`) writes `ai.SampleFacts`' briefing with each model, cold (loaded first) then warm, and keeps the
scripts (`QUAVER_TEST_OLLAMA_OUT`). It was run CPU-only with Ollama 0.40.22 on 4 threads
(`QUAVER_TEST_OLLAMA_THREADS=4`) of an ARM64 server with 12 GB, standing in for a 16 GB home server. All models are
Q4. The tokens are the main script's, written to the JSON schema, which is slower than free text (about 5 against 15
tokens/s for `qwen2.5:3b`). The times include the two article summaries.

| Model | Size | Cold | Warm | Tokens/s (warm) | Words | Fact check | The script |
|-------|------|------|------|-----------------|-------|------------|------------|
| `qwen2.5:3b` | 1.9 GB | 85 s | 44 s | 5.3 | 91 | passed; one summary rejected (it wrote "2. 1 km", "4, 000") | natural; one slip ("drop to 17 degrees by evening": 17 is the overnight low) |
| `llama3.2:3b` | 2.0 GB | 84 s | 39 s | 7.2 | 115 | passed | garbled weather ("a high of 19 degrees at 07:00"); the 80% rain left out |
| **`phi4-mini`** | 2.5 GB | 99 s | 47 s | 6.0 | 99 | passed | every fact right, all sections, the About me rule applied; reads a little like a list (the hourly forecast in full) |
| `gemma3:4b` | 3.3 GB | 118 s | 53 s | 0.6 | 6 | passed | the introduction only: it ignores the schema's other sections (now caught: `KindMissing`) |
| `qwen2.5:7b` | 4.7 GB | 218 s | 59 s | 4.1 | 72 | passed | the best writing: short, every fact right, About me applied ("a jacket or umbrella for soccer", "wet for your ride in"); no greeting |
| `llama3.1:8b` | 4.9 GB | – | – | – | – | – | not timed: the sandbox ran short of memory |

**`phi4-mini` is the default** (`DefaultLocalModel`). It was the only small model with no wrong or garbled facts, it
wrote every section, and its cold run is well inside the timeout. The fact check can't catch a true number in a false
sentence ("a high of 19 at 07:00"), so faithfulness counts for more than style. `qwen2.5:7b` writes best, and USING.md
offers it as the better choice on a 16 GB computer. Its cold load is the slow part (218 s here), so the local `timeout`
default is now 5 minutes, which leaves room for either model's cold run on a slower CPU. One sample day is a small
test. Rerunning `TestRealOllama` on real hardware (the Mac timings, a home server) is how to revisit the choice.

**CLI** (`cmd/quaver/briefing_ai.go`):
- `briefingWriterSetupStep(ctx, w)` is the writer's step for the full `quaver briefing setup`, registered in DB-T03's
  `briefingSetupSteps` (Order 20, after the voice's 10).
  It runs the writer setup unless the template or a cloud writer is chosen, in which case it says which.
- `quaver briefing writer setup`: Ollama's version, or the install steps for the OS. Then the model (pulled with
  progress), a test briefing of `ai.SampleFacts` with its timing, and the config is saved.
- `quaver briefing writer …`: sets `writer:` (`setWriter` encodes `ai.Settings`). The cloud choices print
  `ai.PrivacyNotice` and ask y/N (or `--yes`), then set `cloud_consent`. The key goes in `keychain.Default` as
  `briefing@<url>`, read without echo on a terminal.
- The TUI (`internal/tui/briefing.go`, DB-T04) does the same for a cloud writer (`ai.Settings.Cloud()`): it shows
  `ai.PrivacyNotice` with `Settings.Where()`, and a *Sending it* row that asks y/N before setting `cloud_consent`.
  Changing the provider or the address deletes `cloud_consent` from the edited config, so the three-way save
  writes that as the user's edit.

## Companion: one chapter per news story (BSA-T03)

A skip on the player should say which story was skipped, so each news story is its own chapter of the briefing.

**Story ids.** A news section with items (`briefing.HasStories`: `Kind == news`) is said story by story. Each story's
script id is `briefing.StoryID(section, i)`: `"<section id>#<i>"`, where `i` is the item's 0-based index in the facts.
`ParseStoryID` reads one back, and `Facts.Story(id)` finds its section and item. Other kinds, an empty news section,
Instapaper and `url` feeds stay one part each.

**The script.** A news section is an optional short **lead-in** with the section's own id, then one `ScriptSection`
per story with its `StoryID`. The story's title is `briefing.StoryTitle`: the headline, cut at a word to 60 bytes
with "…".
- **Template writer:** the lead-in is the section's title ("Local news."), and each story is what the section used to
  say for that item (the headline; the headline and sentence; or the headline and the article's first sentences).
  Said in a row, it's the same speech as before.
- **AI writer:** each news item in the prompt carries its `id`. The SECTIONS paragraph of the system prompt says: one
  entry per story kept, with its id, in the items' order, optionally after a short lead-in with the section's id.
  `parseReply` keeps the stories in the facts' order (unknown indices are dropped). A lead-in over 20 words
  (`maxLeadIn`) is taken to be the whole section in one entry and is dropped, so its stories count as missing.
- **Per-story checks.** The fact check runs on each script part, so a story's problems name the story
  (`(in news#1)`). `missing` asks for each story by id ("the story news#1 is missing"). The exception is a section
  that lets the model choose: with `relevant_only` or an instruction, some stories may be left out, but not all of
  them. After the retry, each story still wrong or missing takes the **template's text for that story only**. The
  section's other stories and the lead-in stay the model's. If all of a section's stories are the template's and the
  model gave no lead-in, the template's lead-in is used too.
- **Show notes:** each story's part lists its own link.

**Chapters.** `voice.SectionsWithIDs` (and `voice.Sections`) join a lead-in to the story after it: the lead-in's text
is said at the start of the first story's chapter, so there is no chapter for a section title alone. A lead-in with
no story after it stays a chapter of its own. `voice.Episode.ChapterSections` gives each chapter's index in the
sections spoken (a part with no text has no chapter). So two news sections of three stories are six chapters, each
titled by its headline.

**The stories sidecar** (`sync/briefingepisode.go`): `<YYYY-MM-DD> Daily Briefing.stories.json` beside the episode
(`sync.StoriesPath`). It is written only when there are stories, and is a JSON array of `sync.BriefingStory`, one for
each chapter that is a story:

```json
[{"chapter": 3, "section": "news", "feed": "https://example.com/news.rss", "source": "Hunter News",
  "title": "Bridge reopens after repairs", "url": "https://example.com/a/bridge",
  "categories": ["Transport"], "published": "2026-12-16T09:00:00Z"}]
```

- **`chapter`:** the chapter's 0-based index, the line number in the `.chapters` file, counted from 0.
- **`section`:** the briefing section's id.
- **`feed`:** the feed's URL (`Section.Feed`, set for news sections only).
- **`source`:** the feed's title.
- **`title`:** the headline, uncut.
- **`url`:** the article.
- **`categories`:** the item's RSS `<category>` values, plus Dublin Core `<dc:subject>`; for Atom, the category's
  `term`, else its `label`. HTML is cleaned out and repeats dropped (`FeedItem.Categories`, `Item.Categories`).
- **`published`:** RFC 3339, if the feed gives a date.

News learning (later tasks) reads it with the player's log: a skip in chapter N is a skip of that story.

**Moving and removing it.** It moves like the `.chapters` and `.txt` sidecars: prepared into the work folder as
`briefing.stories.json`, removed first when a folder is prepared again, and copied beside the audio on delivery. It
isn't recorded in `state.json`: its path follows from the audio's, so `device.BriefingState` is unchanged. When the
next briefing is delivered, the previous briefing's sidecar is removed with its audio. A briefing made again for the
same day without stories removes that day's old sidecar. The stories go into `sum` (only when there are any, so a
briefing without news keeps the sum it had), so the same words about other articles are a new briefing.

## Companion: after the briefing (DB-T05)

**The file contract** (with the firmware, DB-T10): `/.quaver/briefing-next.m3u8`. It's UTF-8 with one absolute card
path per line, in play order. Lines starting with `#` are ignored, except that an optional first line,
`#QUAVER-KIND:music` or `#QUAVER-KIND:podcast`, says which speed to use and whether to resume a saved position.
Each sync writes it fresh with `config.WriteAtomic`. A missing or empty file means "do nothing after the
briefing", and the companion removes the file rather than leaving it empty.

```
#QUAVER-KIND:music
/Music/Khruangbin/Mordechai/01 First Class.mp3
/Music/Khruangbin/Mordechai/02 Time (You and I).mp3
```

**Where it runs.** `briefing.Env.AfterWrite` is called by `briefing.Run` once the script is written and before the
episode is made. The sync (`makeBriefing`) and `sync.MakeBriefing` (a briefing outside a sync, without the plan's
metadata) set it to `Session.briefingAfter`. It loads `after.Settings` (the `after:` map), builds the
candidates, calls `after.Choose`, writes the file, and appends `Up next: <label>` to `Script.Notes`, which become
the episode's notes sidecar. A dry run only logs the pick. When the briefing is off or missing (`makeBriefing`),
or `mode: none`, the file is removed. A failure is a warning, and the briefing goes ahead without a pick.

**A briefing prepared ahead of time** (DB-T07: `briefing.Prepare`, then `Deliver` or a sync's `BriefingReady`) is
picked for once it's on the card (`Session.afterDelivered`), when the card's contents are known. Its facts
aren't kept, so the pick knows only the day. Its `Up next` line replaces any in the notes on the card, so a
briefing delivered twice says it once.

**Candidates** (`afterCandidates`), only what's on the card:
- **Songs:** `state.json`'s songs, with this sync's plan metadata: genre, year, disc and track, duration, and
  OpenSubsonic's `played` and `playCount`. `subsonic.Song` and `Album` gained those fields. The album artist keeps
  an album's songs together.
- **Episodes:** `State.Podcasts` whose files exist, with `podcasts.state`'s played flag, position and length.
- **Playlists:** each `/Playlists/*.m3u8` as the player has it (`playlist.Read`), keeping only entries whose files
  exist.

**The pick** (`internal/briefing/after`):
- **`mode: none`:** nothing is picked.
- **`playlist`:** always by rule, cut to `length` if one is given.
- **`music` and `podcast`:** go to the AI writer's provider when the writer is `ai` and `pick` isn't `rules`. The
  `quaver briefing after podcast` command sets `pick: rules` unless `--pick ai` is given; the newest unplayed
  episode is what most people want.
- **The AI is shown a compact numbered list:**
  - albums `a1… | artist — album | year | genre | N songs, M min | last played …`, at most 200;
  - songs `s1…`, at most 250, used when the length is in songs;
  - episodes `e1… | show — title | published | length, position`, at most 40, unplayed, never the briefing's own
    show.
- **A big library is sampled:** 60% are the least recently played, and the rest is a per-day spread.
- **The rest of the prompt:** the rules, About me, the day (date and part of day), and the briefing's weather and
  calendar lines.
- **The reply** is `{"ids":[…],"reason":…}`, with a JSON schema. `validate` keeps known ids once each and cuts to
  the length. Ids not in the list are dropped, so the model can never name a path. If the reply isn't JSON, has no
  known id, or the model is unavailable, `RulePick` is used instead.
- **`RulePick`:**
  - Music: albums by least recently played (never first), with ties ordered by a per-day hash, so the pick varies
    by day but is the same if a sync runs twice. Christmas, Xmas and holiday albums are skipped outside December.
    The length then decides how much: albums (whole albums, to about the minutes), or songs (shuffled by day,
    leaving out songs played in the last 7 days).
  - Podcast: the newest unplayed episode. With a length in minutes, enough episodes to fill it (one of unknown
    length counts as 30 minutes).
- **`length`:** "one album" by default; also "N albums", "N songs", "N minutes", "an hour" or a Go duration.

## Companion: the Briefing screen's After the briefing and schedule (DB-T12)

The TUI's Briefing screen (`internal/tui/briefing_after.go`) edits DB-T05's `after:` and DB-T07's `schedule:`. It
uses the same config API as the CLI: `after.Settings` encoded into `cfg.After`, and `cfg.SetSchedule()` /
`ScheduleOf()`. It saves through #122's reload and three-way merge, so a change made meanwhile (in a terminal, or
from a card) is kept.

**After the briefing.**
- The settings are decoded without `after.Load`'s checks, because a playlist mode may have no playlist yet while
  it's being edited. `after.Load` checks them at the sync.
- Choosing podcast with no `pick` sets `pick: rules`, as `quaver briefing after podcast` does. Choosing *none*
  leaves out `mode`, and keeps the rest for next time.
- **Preview pick** calls `sync.PreviewAfter(ctx, mount, cfg, now)`:
  - It reads the first managed card plugged in, with no lock: `state.json` is only read.
  - It runs `after.Choose` with the screen's settings, as a briefing made outside a sync would: the card's
    songs, episodes and playlists, without the server's play counts or the day's facts.
  - It returns the pick, the model asked, and why the rules picked when the AI would have: the writer isn't AI,
    the AI isn't set up, or its answer wasn't usable. The cause comes from `after.Choose`'s warning, caught
    with a `slog` handler.
  - Nothing is written.
- `sync.CardPlaylists(mount)` lists the playlists for the *Playlist* chooser, the same ones the pick can use.

**Schedule.**
- *Next run* is `Schedule.Next(now, cfg.Location())`, or *none* while the briefing is off, because
  `Scheduler.Tick` makes none then.
- Turning it off keeps the days on the screen, so on again restores them.
- The screen says the schedule is local (it's in `cardsettings`' private list), and warns when
  `Env.AgentRunning()` is false.

## Companion: one briefing a day (DB-T17)

`once_per_day` in `briefing.yaml` (`Config.Once`, missing means true) makes one briefing for each day it covers. It
travels with the card's settings as `briefing/once_per_day`. The code is in `internal/sync/briefingonce.go`.

**What counts as made** (`briefingOnCard`): `State.Briefing` in the card's `state.json` covers that day, and its file is
there with the recorded size. Every computer reads the same record. The audio is renamed into place only when whole, and
a file that's cut short or gone doesn't count. `briefingSame` has the same check, so the same script doesn't leave a
damaged file there.

**At a sync**, `briefingToday` gives the day, whether it's made, and a prepared briefing to put on the card. When it's
made:
- The log says *Daily Briefing: already made for Fri 18 Dec*. There are no progress events, so nothing on the player, and
  the estimate has no share for it.
- What plays after it (DB-T05) is picked again only if its settings changed (`BriefingState.After`, a checksum of them) or
  the list has a file that's gone from the card.

**A prepared briefing** (DB-T07) counts as made: it's copied, not made again. If the card has one for that day already,
the card's stays, with one exception (`morningRun`): one made before the day began, by a sync the evening before, is
replaced by one prepared on the day. Otherwise the schedule would do nothing for anyone who syncs in the evening. Two
computers with a schedule don't replace each other's: `Deliver` returns `briefing.ErrMade`, which the scheduler takes as
delivered.

**Asked for** (`MakeBriefing` with `force`: `quaver briefing make --force`, `remake`, the TUI's *Make again now*), a new
one is always made. It gets a new name, `<day> Daily Briefing 2.mp3`, then 3, and the one before is removed. The player
keeps its place in an episode by the file's path, in `podcasts.state`, which only the firmware writes. A new path has no
line there, so it starts from the beginning, and the firmware drops the old line after USB. The player finds the briefing
as the last name in the folder, so it needs no change. Numbers aren't used again that day: the old line may still be
there.

## Briefing: learning

*BSA-T05: the base the learning tasks build on. News (BSA-T06), comfort (BSA-T07) and music (BSA-T08) each add a learner
to it; none of them edits the sync.* Package `companion/internal/briefing/learn`.

**The briefing log** (`/.quaver/briefing-log.txt`, written by the player, BSA-T04). It's UTF-8 and starts with
`# quaver briefing log 1`, then one line per event, its fields separated by a tab. Times are when the
line was written, as the player's clock read: unix-style seconds of **local wall-clock time**, as in the core play
log, because the player's clock has no time zone (BSA-T11, decided with the player side on BSA-T04). Durations are
whole milliseconds.

**Reading the times.** `ReadLog` reads a time as the clock's reading (the seconds taken as UTC, giving the date and time
of day) and places that reading in the computer's zone (`learn.Zone`, `time.Local`) with `time.Date`. So the offset
is the zone's at that local time, DST included. A time a DST change skips or repeats gets one of its readings.
`scrobble.Time` instead takes the offset at the seconds read as UTC, which is an hour out in the 10 or 11 hours before
a change in a zone ahead of UTC (the evening before Sydney's April change, for one). The log doesn't copy that. A
`#TZ/UTC` line anywhere in the file, as in the play log, says the times are UTC. The player doesn't write one yet,
and `Consume` puts it back after the header so the lines it keeps still read right. The tests use fixed zones
(Sydney both sides of both changes, New York, UTC).

| Kind | Fields after the kind | How it was left |
| --- | --- | --- |
| `chapter` (a Daily Briefing chapter) | time, episode file name (no folder), chapter index from 0, listened ms, chapter length ms, how | `end`, `skip`, `back`, `stop` |
| `track` (from `/.quaver/briefing-next.m3u8`) | time, card path from the root (`/Music/…`), played ms, length ms, how | `end`, `skip`, `stop` |
| `clothing` (BSA-T07's question) | time, the day the advice was for (`YYYY-MM-DD`), answer | `too-warm`, `right`, `too-cold` |

For example: `chapter⇥1766436612⇥2026-12-23 Daily Briefing.mp3⇥4⇥2310⇥41870⇥skip`. Fields after the known ones are
passed over, so a later player can add some. The player keeps the file under about 64 KiB by dropping its oldest
half, so after a cut it may start without its header; that's read as usual.
- `ReadLog(mount)` reads it.
  - No file is an empty log.
  - Blank lines and `#` comments are passed over.
  - A line of an unknown kind, or one its kind can't parse, is skipped and counted. A newer companion's kinds don't
    stop an older one.
  - Only whole lines are read: a last line without its newline is one the player was cut off writing, and it waits.
  - A header with a newer version (`# quaver briefing log 2`) reads nothing and is left alone.
- `Log.Mount` is the card it was read from, for a learner's own lookups (the episode's stories, the after pick's tags).
- `Consume(mount, log, kinds…)` takes out the lines of the kinds learned from, after learning.
  - Those lines go, bad ones of those kinds too, along with blank lines and comments.
  - Every other line stays for a learner still to come: a kind no learner reads yet, or one a later player added. So
    when the player starts logging before a learner exists, those first days aren't lost.
  - Anything written after the read is kept, and the header is put back first.
  - It writes safely (a temporary file, then a rename).

**The preferences** (`/.quaver/preferences.json`). They're on the card, because the player is the master copy: every
computer that syncs it learns into the same file.

```json
{
  "version": 1,
  "news":    {"scores": {"science": {"value": 2.4, "n": 5, "updated": "2026-12-20T07:12:00Z", "reason": "listened to the end"}}},
  "comfort": {"jacket_below_c": {"value": 14, "n": 3, "updated": "…", "reason": "too cold at 15"},
              "layers_swing_c": {"value": 8, "n": 1, "updated": "…"}},
  "music":   {"scores": {"…": {"value": 1, "n": 1, "updated": "…"}}},
  "seen_stories": ["…"]
}
```

- **A score** is `{value, n, updated, reason, manual}`: what was learned, how many times, when, and the last reason (for
  the TUI's "What Quaver has learned", BSA-T09).
- **Bump(key, delta, reason, now)** learns a liking. The old value fades first, halving every `HalfLife` (30 days) since
  it was updated; then the delta is added.
- **Set(key, value, reason, now)** learns a value that doesn't fade towards zero, such as a comfort temperature.
- **Manual(key, value, now)** is the person's own choice. Learning never changes it (Bump and Set leave it and return
  false), and it doesn't fade. Unset forgets one key.
- **Reset(section)**: `news`, `comfort`, `music`, `seen_stories` or `all`, manual values included.
- **Fields a newer companion added** are kept when an older one saves.
- **A damaged file** (not JSON, wrong types, no version) is kept as `preferences.json.bak`, and learning starts afresh.
  The sync logs a warning.
- **A newer version** is never written over: learning skips that sync.

**The hook.** A learner is `func(log *Log, p *Preferences, now time.Time) error`. It's registered with
`learn.Register(name, fn, kinds…)`, from its package's `init`, with the kinds of line it reads (`learn.KindChapter`,
`KindTrack`, `KindClothing`); learners run in name order. The sync runs `learn.Run` once
per sync, at the start of the Daily Briefing's step (`sync/briefinglearn.go`), so the next briefing is made from what
was just learned. It isn't run in a dry run, and a resumed sync doesn't run it again (`Session.learned`). The order
makes a sync cut short learn each entry once and lose none:
1. read the log and the preferences;
2. run every learner. An error or a panic is logged, and the others still run;
3. save the preferences;
4. only then, take the lines of the kinds the learners read out of the log.

- **No learner registered:** nothing is read or emptied, and the log waits for the first one.
- **A kind no learner reads:** its lines stay in the log until one does.
- **The save fails:** the log is kept, to learn from at the next sync.
- **It never fails the sync:** a problem is a warning in the sync's log.

## Briefing: learning the music after it (BSA-T08)

*The music played after the briefing teaches the after pick (DB-T05) what's liked: from that playlist only.*

**What it learns from.** Only the briefing log's `track` lines (`learn/music.go`). The player writes them only for
tracks it played from `/.quaver/briefing-next.m3u8`, so music played at any other time never counts. The player's play
history (`/.rockbox/playback.log`, the scrobbler's) is never read. Each track scores three keys in `preferences.json`'s
`music` section: `artist:…`, `album:…` and `genre:…` (one with an empty tag is left out).
It registers for `track` lines only, so once learned from, those leave the log and every other kind waits for its own
learner.

| How the track was left | Change |
| --- | --- |
| played to the end (`end`) | +1 |
| skipped in its first 30 s | −2: a strong no |
| skipped later | −0.5 |
| stopped (`stop`) | none: it says nothing of the music |

- Scores fade with the store's 30-day half-life, so an old dislike comes back into play in time.
- A manual score is never changed.
- The reason is what this sync's log showed, for the TUI: "skipped 4 of 5 after-briefing tracks by Big Thief", or
  "played 3 of 4 … to the end".

**Where the tags come from.** A track line has only the path, and the genre comes from the server, not the card. So when
the sync writes the pick, it also writes the companion's own `/.quaver/briefing-next.tags`: one line per song (path,
artist, album, genre, tab-separated), with the album artist as the artist, the way the pick groups albums. The player
never reads this file. Learning runs before the next pick is written, so the tags are those of the playlist the player
logged. A path missing from the file is looked up in `state.json`, which gives the artist and album but no genre; a
path found in neither is passed over. A podcast pick, an empty one, or the after pick turned off removes the file.

**How the pick uses it** (`after/`). The sync loads the music scores into `Candidates.Music`.
- **The rules** rank albums (and, for a length in songs, songs) by their liking:
  1. a manual like first;
  2. then the sum of the artist, album and genre scores, faded to today;
  3. then, as before, least recently played and the day's spread.

  Anything with a manual score below zero is left out, unless that's all there is.
- **Variety:** about one place in five (`VarietyEvery`, which place it is varies by day) goes to the next album that's
  unscored or scored low, so a few likes don't become all that plays. "Low" means between −1 and +1; an album skipped
  hard waits for its score to fade.
- **With nothing learned** the order is exactly as before.
- **The AI pick** never sees music marked not wanted. Its prompt adds, after About me:
  - "Likes after the briefing:" and "Tends to skip after the briefing:", each naming up to five keys (manual ones
    first, faint scores left out);
  - the variety rule: about one pick in five should be something not named there.

  A podcast pick gets none of this.

### Leaving the pick, and the music chosen instead (BSA-T18)

Two more of the log's lines teach the same scores (the player side is BSA-T17; its lines are as in *Player: the briefing
log*):
- **A track line `left`:** the user left the AI's pick for other music. It counts against the track's artist, album
  and genre as a skip does: −2 in its first 60 s (`LeftEarly`), −0.5 after. Reason: "left 3 of 4 after-briefing picks
  by X" when leaving is most of what happened to that key.
- **`chose`** `<ts>` `<card path>` `<played ms>` `<length ms>` `<end|skip|stop>`: the first music the user started
  right after the briefing. It counts for its artist, album and genre, +1, when it played 30 s (`ChoseMin`) or to its
  end. A quick skip or stop of the user's own choice counts nothing. Reason: "chosen after the briefing once", "…
  twice", "… 3 times", after the tracks' part when a key has both ("played 1 of 1 … to the end; chosen after the
  briefing twice").
- **One a day** (BSA-T20): only the earliest `chose` line of a local day (in the computer's zone) counts. The player
  writes one per briefing but forgets it did when it restarts, so a reboot can write a second for the same briefing.
  The later ones are passed over and still leave the log. The first counts as it is: if it was a quick skip, the day
  counts nothing.
- **Tags:** a chosen song isn't in `briefing-next.tags`. The learner looks a path up there first, then in the sync's
  library, then in `state.json` (artist and album only). The library is `learn.Run`'s optional `Lookup`: the sync
  passes `learnLibrary()` (`sync/briefingafter.go`), `state.json`'s songs with the plan's genre and album artist,
  the same tags `afterCandidates` gives the pick, so the keys learned are the keys ranked (`sync/briefinglearn.go`
  passes it). A sync without a plan (briefing-only, scheduled) still finds the song by `state.json`'s artist and
  album, with no genre; with no state at all, the learner reads `state.json` itself.
- The music learner is registered for `track` and `chose`, so `Consume` takes both out of the log.
- The scores are used as before: the rules' ranking and the AI pick's summary.

## Briefing: what Quaver has learned (BSA-T09)

*Seeing, changing and resetting the card's `preferences.json` (BSA-T05): the TUI's "What Quaver has learned", reached
from the Briefing screen (`tui/learned.go`), and `quaver briefing learned` (`cmd/quaver/briefing_learned.go`).*

**In plain words** (`learn/describe.go`, shared by both).
- `Preferences.Lines(section, now, view)` is one section as lines: name, value, feeling, reason, and whether it's
  manual or a default. The `View` carries what the names need from `briefing.yaml`.
- **News and music:** every key, most liked first.
  - **News keys (BSA-T06):** in `NewsKey.Label`'s words, the same as the learner's reasons (BSA-T14:
    `learn.NewsKeyLabel` words a key through `NewsKeys` itself). `feed:<url>` reads "stories from" the feed's title in
    `briefing.yaml` (the section with that `url`), else its host: "stories from ABC News", "stories from
    theguardian.com". `cat:<category>` reads "crypto stories", and `word:<word>` "stories with “budget” in the
    headline".
  - **Music keys (BSA-T08):** "Big Thief (artist)", "… (album)", "… (genre)".
  - **Any other key:** `kind:value` reads "value (kind)", and a key without a kind is shown as it is.
  - A score of +0.5 or more (faded to now) is *liked*, −0.5 or less *skipped*, and between them *neutral*.
- **Comfort:** the five keys of the briefing's `Comfort` (`jacket_below_c`, `layers_swing_c`, `hot_at_c`,
  `uv_high_at`, `rain_pct`), each with a label and unit. A key not learned or set shows `briefing.DefaultComfort`'s
  value, marked "(the default)". The caller passes the defaults (and the feeds' titles), so `learn` doesn't import
`briefing`. Keys the companion
  doesn't know are listed after.

**The screen.**
- **The name column** (BSA-T14) is as wide as the longest name shown, 34 to 48. On a narrow terminal the whole column
  gives way first, back to 34, so the rows stay lined up; then each row's reason is cut. It goes below 34 (down to
  16) only to keep what's liked or skipped whole, which is never cut. When the row under the cursor is cut, it's shown
  whole under the list. `quaver briefing learned` sizes its column the same way and never cuts.
- **What it lists:** in each group, the eight most liked, every manual line, then the eight most skipped (the most
  skipped first). A count says how many neutral or further-down lines aren't shown; the CLI lists all.
- **Setting a line:** `l`, `n` and `d` store `Manual` with `ManualLike` (+5), `ManualNeutral` (0) or `ManualDislike`
  (−5). Learning never changes a manual line, and T08's pick leaves out any manual dislike.
- **Comfort:** `enter` types a temperature, and `←`/`→` change it by one; both store it as manual.
- **Clearing:** `c` removes a manual line (`Unset`), so learning starts on it afresh; a comfort temperature shows the
  default until then.
- **Resetting:** `r` resets the cursor's group and `R` everything, each only after a `y`. Seen stories aren't touched
  by a News reset: they keep old stories from being repeated.
- **Saving:** each change is saved to the card at once. With no card, a newer `preferences.json` (left alone), or an
  unreadable one, the screen says so and changes nothing. A damaged one is noted (it was kept as `.bak`).

**The CLI.** `quaver briefing learned` lists, and `reset news|clothing|music|all` resets a group; `all` needs `--yes`.
Both take `--device` or `--card`. Changing single lines is left to the screen.

## Briefing: news learns what you listen to (BSA-T06)

*The news learner, the news ranking, and the `news_all_new` option.* The learner is `learn/news.go`. The choosing is
in `briefing/news.go` (`chooseNews`), run from `GatherFor` (`make.go`).

**Learning** (`learn.LearnNews`, registered as `news` for `chapter` lines). Each `chapter` line of the briefing log is looked up in its
episode's stories sidecar: `Podcasts/Daily Briefing/<episode name>.stories.json` (BSA-T03). The line's index is the
sidecar's `chapter`, and the card is `Log.Mount`. A chapter that isn't a story (the intro, the weather) is passed over,
as is one whose sidecar is gone. The story's keys in `news.scores`:
- `feed:<feed URL>`;
- `cat:<category>`, lower case, one for each of the item's RSS categories;
- `word:<word>`: up to 4 significant headline words (`TitleWords`). Stop words, numbers and words under 3 letters are
  left out, and the longest are kept, in the headline's order.

Each key is moved by the same amount (`ChapterDelta`, then `Scores.Bump`, so older learning fades by `HalfLife`):

| The chapter | Delta |
| --- | --- |
| `end`, or a `skip` after 85% of it | +1 (heard) |
| `skip` within its first 20%, or under 8 s | −1 |
| `back` (gone back to: replayed) | +2 |
| `stop` (the listener just stopped), or a `skip` between 20% and 85% | 0: not learned from |

**Reasons.** Each key's reason is its running tally, written so that the next sync can continue it:
- "skipped 9 of 10 crypto stories";
- "skipped 0 of 3 stories from Hunter News, gone back to 1";
- "skipped 2 of 2 stories with “bitcoin” in the headline".

A manual score (the person's) is never learned over (`Bump` leaves it).

**Told stories** (`seen_stories`). After scoring, the learner reads every `*.stories.json` in the briefing's folder.
The learner runs before the sync makes the next briefing, so these are the briefings on the card, already told. Each
story is recorded twice, as `"<YYYY-MM-DD> link:<url>"` and `"<YYYY-MM-DD> title:<normalised headline>"` (`MarkTold`).
Entries older than 7 days are forgotten (`PruneTold`, `SeenDays`). Because the told stories come from the card, the
sync needs no change for them.

**Which preferences a briefing uses** (`loadNews`):
- **With the card** (`Env.Mount`, set by `Run`): the card's `preferences.json`. Each time it's read, it's also saved
  as this computer's copy, `~/.config/quaver/briefing-preferences.json` (`learn.CopyPath`).
- **Away from the card** (a briefing scheduled ahead, a preview) **or when the card's can't be read:** that copy.
- **Without either:** nothing learned and nothing told, so the feeds' own order is used.
- `Env.News` overrides all of these (tests).

**Choosing the stories** (`chooseNews`). A news section's source fetches its whole feed, without the topics in
`skip`, and doesn't cut it to `max_items`. Once every source is in, `GatherFor` chooses each news section's stories,
in the sections' order, then reads the articles (summary mode) for only the stories kept. Before either mode applies:
- **Already told:** a story whose link or normalised headline is in `seen_stories` is dropped.
- **The same story twice:** a story that is the same as one kept earlier, from this feed or an earlier news section,
  is dropped. Same means the same normalised headline, or sharing at least 3 significant headline words that make
  up 60% of the shorter headline's (`learn.SameStory`).

Then, by default (`news_all_new` off):
- **Score:** each story's score is its keys' decayed values summed, with an unknown key counting 0
  (`NewsView.Score`). If any of its keys is manual, only the manual keys count: what the person set wins.
- **Pick:** the section keeps `max_items` (5), best first, ties in the feed's order. About one in five of them
  (`VarietyOf`: `max_items/5` rounded down, at least 1 when `max_items` ≥ 4, none below 4) are taken from the lower-scored rest: the least
  known ones, with the fewest learned keys. So what's told doesn't narrow to what's been liked. With nothing learned,
  every score is 0 and it's the feed's first `max_items`, as before.
- **Hint:** each kept story's score goes in `Item.Interest`. The AI writer's prompt gives it on that item as
  `"listener_interest"` (rounded to 0.1, left out when 0), outside `fields`. The system prompt says in one line that it's
  for choosing and weighing stories (`relevant_only`), never to be said. It isn't in `factTexts`, so a score said aloud
  fails the fact check as an unknown number.

**`news_all_new`** (`briefing.yaml`, off by default; `quaver briefing set news-all-new on|off`; the TUI's *All new
stories* row under Sections). When it's on:
- **Which stories:** every news section keeps every story that's new since the last briefing. That means published on
  or after the day a story was last told (`NewsView.LastTold`), or in the last 24 hours if none is remembered.
  Undated stories are new too.
- **Order:** by feed (the sections' order), then published order, oldest first. Undated ones come last, in the feed's
  order.
- **Nothing cut:** there is no ranking, no variety rule and no `max_items`. `relevant_only` is turned off for the
  section.
- **Still dropped:** duplicates across feeds, and stories already told.
- **Length:** `Facts.AllNew` tells the AI writer that the news stories (and their lead-ins) don't count towards
  `max_words` and are never cut for length. The prompt says so, the reply gets room for about 60 words a story, and
  the length check and `capWords` pass over them. The briefing grows with the news; the TUI row says so.

Learning still records skips while it's on, so turning it off later uses them.

**Gaps:**
- **Two briefings between syncs:** a briefing scheduled ahead uses the copy as it was at the last sync. Its told
  stories are recorded when its sidecar is on the card at the next sync, so two scheduled briefings with no sync
  between them could repeat a story.
- **Delivery before the learner:** a briefing delivered (DB-T07) before the next sync learns replaces the previous
  sidecar. The previous briefing's log lines then find no stories and are passed over.

## Briefing: the clothing question (BSA-T07)

After a day whose briefing gave clothing advice, the player asks once whether it was right: *Too warm*, *Right* or
*Too cold*. The answers tune the temperatures the advice is worked out from (`briefing.Comfort`).

**The question file** (`/.quaver/briefing-ask.txt`, `sync.AskPath`) is one line, its fields separated by a tab:
`clothing⇥2026-12-23⇥Take a jacket: it's 13 degrees at 7am.`, the day the advice was for and its sentence
(`briefing.ClothingAdvice`, the clothing advice `Advise` gave). The sync writes it, and the player removes it.
- **The sync writes it** when all three are true: the briefing gave clothing advice, the briefing is on, and
  `clothing_question` is on. Otherwise it makes sure there's none: a briefing with no clothing advice, the briefing
  off (`Enabled` false or no briefing.yaml), or the question off. A briefing made at the sync tells it through
  `Env.Advised`. For one prepared ahead (DB-T07), the advice is worked out again from its `facts.json`, as of when
  they were fetched.
- **A question still waiting about an earlier day is kept**, even when the new briefing has no advice, so an answer
  is always about a day that was lived. A question more than `AskStaleDays` (2) days older than the new briefing gives
  way. One about the same day (an earlier briefing for it) is replaced. Nothing is written in a dry run.
- **The player** asks only when the file is there, and only once its day is over: the first time it's used on a
  later day, or before a briefing for a later day plays. The answer is a `clothing` line in the briefing log
  (`clothing⇥<time>⇥<day>⇥too-warm|right|too-cold`). Answered or dismissed, the file is removed, so the question
  isn't asked again. Details in "The player's question" below.

**The player's question** (`apps/quaver_briefing_ask.c`):
- **When:** at Home (`quaver_briefing_ask_tick()`, from quaver.c's action update), once after start and once after
  each USB connection, since a sync may have written a new file. It's also asked at the top of
  `quaver_briefing_play()`, so Home's *Daily Briefing* asks about yesterday before today's plays. The file isn't read
  at other times. A question that has to wait (its day isn't over, Kids Mode is on, the clock isn't set, another
  message is up) is looked at again after 10 minutes at Home, so a player left on overnight asks in the morning.
  Kids Mode waits because a child holding the player shouldn't answer for a grown-up.
- **What:** B1-T80's panel through `quaver_choices()` (`apps/quaver_splash.c`), a generic form of the yes/no
  question. The title is *Yesterday's clothing advice was…*, or *The clothing advice on 20 Dec was…* for an older
  day, with the advice under it. Under a line come three options in pills, *Too warm · Right · Too cold*, with
  *Right* selected at first and the selected one filled in the accent. Under them is **BACK Not now**, in the
  yes/no's chip style. The wheel (or PREV and NEXT) moves the selection, OK picks it, and BACK dismisses.
- **The skinned status bar is off while it's up**, as for the Sleep Timer picker, because Home's card is drawn by
  the status-bar skin and would draw over the panel. It comes back with a full redraw, and the screen under the panel
  is put back at once.
- **The answer** goes through BSA-T04's writer, `quaver_briefing_log_clothing(day, answer)`, then the file is
  removed. If the write fails (a full card), the file is kept and the question isn't asked again until the next USB
  connection, so the answer isn't lost.
- **Not this theme:** `quaver_choices()` returns `QUAVER_CHOICES_STOCK` on another theme, another screen type, or
  with another thread's message up. The file then stays for later; nothing is asked in stock's look.

Screenshots (`screenshots/clothing-question/`): the question in each look, *Too cold* selected, Home after the
answer, an older day's wording, the question before the Daily Briefing plays, and the TUI's Briefing screen (`tui-briefing.txt`).

| Line Light | Line Dark | Orbit Light | Orbit Dark |
|---|---|---|---|
| ![](screenshots/clothing-question/line-light.png) | ![](screenshots/clothing-question/line-dark.png) | ![](screenshots/clothing-question/orbit-light.png) | ![](screenshots/clothing-question/orbit-dark.png) |

| *Too cold* selected | After OK | An older day |
|---|---|---|
| ![](screenshots/clothing-question/line-light-too-cold.png) | ![](screenshots/clothing-question/line-light-after.png) | ![](screenshots/clothing-question/line-light-earlier-day.png) |

Before the briefing: with the file written after start (so Home had nothing to ask), OK on *Daily Briefing* asks
first. *Right* was logged, the file removed, then the briefing played.

| OK on Daily Briefing | After *Right* |
|---|---|
| ![](screenshots/clothing-question/line-light-before-briefing.png) | ![](screenshots/clothing-question/line-light-briefing-plays.png) |

**The setting:** `clothing_question` in briefing.yaml, on when unset (`Config.AskClothing`). It's set with `quaver
briefing set clothing_question on|off` and the TUI's *Ask about clothing* (under Learning, next to *What Quaver has learned*). Both show it only while
the briefing is on. It's a shared card setting, like the rest of briefing.yaml.

**The learner** (`learn/comfort.go`, registered as `comfort` for `KindClothing`) works from each day's last answer,
oldest first:

| Answer | `jacket_below_c` | `hot_at_c` |
| --- | --- | --- |
| `too-cold`: dressed too lightly | +1 (a jacket from a warmer day) | +1 (dress light only when hotter) |
| `too-warm` | −1 | −1 |
| `right` | unchanged, counted (`n`, for confidence) | unchanged, counted |

- **Bounds:** `jacket_below_c` stays within 10–26 °C and `hot_at_c` within 22–38 °C. Dressing light always starts at
  least 6 °C above the jacket temperature.
- **No fading:** the values are kept with `Scores.Set`, so they don't fade.
- **Manual values win:** a value the person set (`Scores.Manual`) is never changed, and is used as set, even outside
  the bounds. The profile's own *a jacket if under 15* still wins over both in `Advise`.

**Where Advise gets it:** `briefing.LearnedComfort` reads `preferences.json` on the card (`learn.ComfortOf`, whose
`learn.Comfort` converts to `briefing.Comfort`). `briefing.Run` uses it for a briefing made at a sync. A briefing
prepared when the player isn't plugged in (`MakeFor`, from the scheduler) uses this computer's copy of the last card's
preferences (BSA-T06's `briefing-preferences.json`, saved by `loadNews`), as does a card whose file can't be read.
`Env.Comfort`, if set, comes first. `learn` doesn't import `briefing`, so the learner starts from its own copies of
the defaults (`learn.DefaultJacketC`, `DefaultHotC`), which a test checks against `DefaultComfort`. The other three
keys, `layers_swing_c`, `uv_high_at` and `rain_pct` (BSA-T09's screen can set them), are read too and used as they
are. Nothing learns them.

## Companion: the sync's progress (DB-T15)

Before DB-T15 the player's percentage was the downloads' bytes, so it sat at 100% through the Daily Briefing, which
can take minutes (a local AI writer, Kokoro on the CPU). Now one percentage covers the whole sync. It's
`Status.Percent` (×100), worked out in `internal/sync/progress.go`. The player's USB block, the TUI's bar and
`quaver sync`'s line (`Event.Overall`) all show the same number.

**Weights: expected time.** As the sync starts running (`Execute`), `Session.estimate` sets `Status.Estimate`, in
seconds:
- **Downloads:** the plan's bytes (`AddBytes`) over this computer's recent download rate. That's the median of the
  last 5 syncs that downloaded at least 8 MB for at least 5 s, or 3 MB/s before any. Without sizes it's 3 s a file.
- **The briefing:** the sum of its stages' estimates (below), or 0 when it's off, already made this sync, or
  kept because the card has the day's (DB-T17).
- **Sleep & Focus Sounds** (SFS-T02, copied after the briefing): 5 s for each sound to add.
- **The rest:** cover art, notes and chapters before the briefing, lyrics and playlists after. It's 4% of the
  others, at least 2 s, half before the briefing and half after.

The percentage is each part's share times how far along it is. Downloads go by bytes (or files). Art, notes and
chapters go by their counts. The briefing uses its own fraction (`Event.Percent` on `PhaseBriefing` events). Sounds
go by their count. Lyrics
go by count, up to 80% of their half. The percentage never goes down: a resume, or an event from an earlier step,
leaves it where it was. It stays at most 99% (`RunningMax`) until the final status, which alone says 100%.

**The briefing's stages,** in order, with their first-run defaults:

| Stage | Measured by | Default |
|---|---|---|
| `sources` | sources fetched, n of N (`briefing.Env.Stage`) | 5 s |
| `writing` | time (one call) | AI 90 s (a local model), template 1 s |
| `after` | time (DB-T05's pick) | 2 s |
| `voice` | sections spoken, n of N (`voice.Render`'s progress) | Kokoro 120 s, Piper 30 s, say / espeak-ng 15 s, a cloud voice 60 s |
| `encode` | time (joining and the MP3) | 10 s |
| `copy` | time (onto the card) | 3 s |

A briefing prepared ahead of time (DB-T07) has only `copy` then `after`.

Each run that finishes records how long each stage took in `config.LogDir()/timings.json`, keeping the last 10.
The download rates are kept there too. An estimate is the median of the latest 5 runs that have that stage. For
`writing`, only runs with the same writer count. For `voice` and `encode`, only runs with the same engine count.
The file is best-effort: if it's missing or damaged, the defaults are used.

**Always moving.** `briefingTracker` follows the stages. A stage with steps (sources, sections) moves by its steps.
Between steps, and in a stage without any, it moves by elapsed time against the estimate (`fill`): straight up to
90% of the stage's share at 90% of its estimate, then closer and closer to 99%, but never the stage's end until it
really ends. A ticker publishes every second (`TrackerEvery`), so the percentage keeps creeping during one long AI
call. While the tracker runs, `Session.Progress` is locked, because the ticker and the sync's own events must not
overlap; it gets its plain self back when the briefing ends.

**What the screens say.** The player shows `Making your Daily Briefing: <stage>` in the message, e.g.
*gathering 2 of 5*, *writing…*, *choosing what plays after…*, *voice 3 of 7*, *encoding…* or
*copying to the player…*. The title is cleared, because `get_sync_view()` shows a title before the message and the
title would be the last song downloaded. The player needed no change. Held blocks (DB-T07, the time first) aren't
touched. The TUI and the CLI show `Briefing: <stage>` with the same percentage.

**Why the briefing isn't made in parallel with the downloads.** What the briefing says depends on them. The
`new-on-card` section reads what this sync added, which is only known once the downloads have succeeded. DB-T05's
pick of what plays after looks at what's on the card. So only the `sources` stage could overlap, a few seconds.
It would add a second goroutine to the step machine that pauses and resumes for firmware installs (B1-T53), and
competition for the CPU and the network with the transcoding downloads. The way to take the briefing out of the
sync is DB-T07's Prepare: a briefing made ahead of time is only copied.

**Tests** (`progress_test.go`):
- The estimate follows the recorded runs: medians by writer and engine, defaults before any, and copy only when
  prepared.
- The tracker on a fake clock: steps, time against the estimate, a stage that overruns still moving and never
  reaching its end, and the times recorded.
- The whole percentage: never down, the shares by the estimate, the USB block's stage text with no title, and 100%
  only at the end.
- A whole sync with a briefing: the blocks the player reads only go up, say every stage, and reach 100% only in the
  final Done block.

## Companion: Kids Mode's settings (KM-T03)

Kids Mode's settings are made on the computer (`companion/internal/kids`, `quaver kids`, the TUI's Kids Mode
screen) and written to the card at each sync as `kids.cfg`. The player's own changes ("Add to Kids Mode") come back
in `kids-edits.txt` and are merged in. The card's files and the PIN's hash are the player's contract: see "Kids Mode
(KM-T01)".

**On the computer**: `kids.yaml` in the config folder (mode 0600):

```yaml
allowed:                       # in the order they were added
  - {kind: album, name: "The Beatles\tAbbey Road", at: 2026-12-17T09:00:00Z}
  - {kind: playlist, name: /Playlists/Car songs.m3u8, at: 2026-12-17T09:01:00Z}
removed:                       # taken out, with when: an older add doesn't bring one back (90 days)
  - {kind: artist, name: The Wiggles, at: 2026-12-17T10:00:00Z}
volume_max: -20                # dB, -74 to 0; left out for none
daily_minutes: 90              # 1 to 1440; left out for none
bedtime: {from: "19:30", to: "06:30"}   # over midnight when "to" is earlier; left out for none
pin: {salt: <16 hex>, hash: <16 hex>, at: 2026-12-17T09:00:00Z}   # at: when it was set
```

An item is named as the player finds it: a playlist by its path on the card, an album by `<album artist>\t<album>`
(the songs' artist where they have no album artist), an artist by name, a podcast by its show's folder in
`/Podcasts`. Names are cleaned as the player compares them (a tab or a line end is a space) and compared ignoring the
case of A to Z, so `kids.yaml` has one item for "Abbey Road" and "ABBEY ROAD". An item may be allowed before it's on
the card. `kids.Available` lists what's on a card: its playlists, its shows, and the albums and artists of the songs
in `state.json` (with the sounds in `/Sounds`, below), which now keeps each song's album artist (filled in at the next sync for songs synced before).
Programs change `kids.yaml` with `kids.Update`, which loads, edits and saves under `config.Lock`, then stamps the
change for the card (`config.OnSave`).

**Sounds (SFS-T04)** are the fifth kind, `sound`, named as the player shows them (`sounds.DisplayName`, "Brown
noise"), so a file's number or format can change without losing the permission, and files that share a name are one
item. `allow sounds` is kept as the item `{kind: sound, name: "*"}`: no file on a FAT card can have that name, and the
merging, the tombstones and the travelling are those of any item. It's written to `kids.cfg` whatever is on the card.
It and the sounds allowed by name are separate items: taking `allow sounds` out leaves the others. In the TUI's
picker, unticking one sound while all are allowed takes `allow sounds` out and allows the others by name. Firmware
from before SFS-T05 skips both lines. A companion from before SFS-T04 takes the sounds out of the card's settings and
`kids.cfg` when it syncs; nothing is lost, as a newer one that has them puts them back at its next sync.

**The PIN** is 4 digits, never stored, logged or printed. Only its salt (8 random bytes, new each time) and the
iterated FNV-1a hash are kept, so `quaver kids pin set` is also the reset: the player takes the new hash at the next
sync. Kevin's test vectors are in `kids_test.go`. A PIN changed on the player comes back as a `pin` line and is weighed
as an item's edit is (below): it wins unless a computer set another PIN after that generation was written. If Kids
Mode was set up on the player only (edits on the card, no `kids.cfg`), the sync sets it up on the computer from them.

**Generations.** `kids.cfg` has a `generation N` line after `quaver-kids 1`. N goes up by one each time a computer
writes a `kids.cfg` that differs from the card's, carrying on from the card's (another computer's) number. The
player writes the generation of the `kids.cfg` it had loaded on each edit line, and leaves it out if that had none
(or there was no `kids.cfg`), so a companion that can't read the generation still reads the line:

```
<seconds> <generation> + allow <kind> <name>
<seconds> <generation> - allow <kind> <name>
<seconds> <generation> + allow sounds          (or -)
```

The companion keeps when each generation was written (its own clock) in `/.quaver/kids-generations.txt`,
`<generation> <RFC 3339 time>` lines, the last 100; the player doesn't read it. It's written before `kids.cfg`, so an
edit made on a generation always finds its time. A line without the generation (`<seconds> + allow …`) is read as an
unknown generation.

**At each sync**, as its last step after the playlists (`sync.Session.kidsMode`, `kids.Sync`):
1. the player's edits are merged into `kids.yaml`;
2. the settings are exchanged with the card's `settings.json` (`cardsettings.Merge`, as at the sync's start), so the
   player's edits are there before their file goes, and another computer that sees the card next has them;
3. `kids.cfg` is written atomically (a temporary file, flushed, renamed) in the next generation, only if it differs.
   Items not on the card now are left out of it, but stay in `kids.yaml`, and return when they're synced again. Past
   the player's 1,000 items or 48 KB of names, the rest are left out and logged;
4. only then is `kids-edits.txt` deleted. If `kids.cfg` can't be written, the edits stay for the next sync.

The edits are merged only there, once a sync: not at the other times the settings are exchanged (the agent seeing a
card, the terminal UI every few seconds). `kids.state` is only read (`quaver kids status`). A computer where Kids Mode
isn't set up (no `kids.yaml`) leaves the card's files alone: another computer may have set it up with settings sync
off. Kids Mode's step never fails a sync: a problem is logged, and the player keeps the `kids.cfg` it has.

**Merging the player's edits.** The player's clock isn't used: it may be unset, or years off. An edit wins unless a
computer changed its item after the generation the player had was written: the player didn't know of that change,
and the computer's wins. An edit without a generation (the player had no `kids.cfg` with one), or on a generation
whose time isn't known, loses to any change a computer made to the item, and goes in for an item no computer has changed. Of an item's
edits that win, the last in the file decides. An applied edit counts as made when its generation was written (a new
item's, at the merge), so the same edits merged again change nothing, and a parent's change made since still wins
over them. Lines that can't be read (one cut short when the player was switched off, or of a kind this version
doesn't know) are left out and logged.

**Between computers** each item travels as its own `kids/item/<kind>:<name in lower case>` in `settings.json`
(DB-T08), stamped with its `at` rather than the file's time. A removal is a tombstone. Arriving items are applied with
the winning time (`kids.Settings.Adopt`). A card's Kids Mode items are checked like the rest: a name the player
couldn't use, a volume out of range or a PIN that isn't a salt and a hash is dropped. The PIN's hash travels, so any
computer can reset it.
## Companion: Sleep & Focus Sounds (SFS-T02)

`companion/internal/sounds` has the sounds and their files; `internal/sync/sounds.go` puts them on the card.

**The format** is the player's (SFS-T01, measured in the simulator): FLAC, 44.1 kHz, 16-bit, the whole file one loop.
FLAC repeats bit for bit. MP3 and Vorbis leave a small step at the loop point, from the encoding itself, and Opus
clicks.

**Short files (SFS-T13).** The player can't loop a file shorter than its 3 s PCM buffer smoothly (see SFS-T01's
*Only for a file longer than 3 s*). So a person's own FLAC or WAV shorter than `ShortLoop` (4 s, read from its
header: `Duration()` in `shortloop.go`) goes to the card repeated, in whole copies, to at least `LongLoop` (30 s). It's
made once into the cache (`<cache>/sounds/yours/`), and its `Version` gets `-x<copies>` so a card with the file as it
was is given this one. Sample for sample it's the same loop:

- **WAV**: the data chunk *n* times, the other chunks as they were, the RIFF and data sizes new.
- **FLAC**: not decoded. The frames are copied *n* times into one stream with a variable block size: each frame's
  header has the blocking bit set and numbers its first sample, and its CRC-8 and CRC-16 are computed again. In the
  stream info, the total is *n* times as many samples, the block and frame sizes cover the whole, and the MD5 is zero
  (unknown, as the format allows). The seek table, which no longer fits, and padding are left out; tags and pictures
  stay. Frames are found by their sync code, where the header's CRC-8 and the frame's CRC-16 both check. Rockbox's
  decoder reads variable block size streams (`libffmpegFLAC/decoder.c`). Any rate, depth or channel count works.
- **Other kinds** shorter than 4 s (MP3, Ogg, Opus, M4A, AAC, AIFF; their length read from their headers) get the
  note *too short to loop smoothly on the player: convert it to FLAC or WAV, or make it at least 4 s*, in the CLI and
  the TUI like the other notes. WavPack, APE and Musepack aren't read, so get no note.

If it can't be repeated (a file it can't read), the file goes to the card as it is. Tested in
`shortloop_test.go`: the samples, with ffmpeg where there is one, are the file's *n* times, for mono 16-bit and stereo
24-bit with a seek table. In the simulator, a 1 s tone repeated by the companion as FLAC and as WAV plays 36 s with
no discontinuity across its 30 s copy change. As it was, it jumps at every loop (45056 frames apart).

**The noises** (`noise.go`) are 3-minute mono loops from a fixed seed, so each is the same every time:

| Noise | Made from | File |
| --- | --- | --- |
| Brown | white noise, -6 dB an octave above 20 Hz | 10.2 MB |
| Pink | white noise through Paul Kellet's filter (-3 dB an octave) | 11.9 MB |
| White | Gaussian noise | 12.1 MB |
| Fan | pink noise, low-passed at 350 Hz and 1.4 kHz, with two swells of about 5% every 7 and 11 s | 6.7 MB |

- **The loop point.** 2 s more than the loop is made, and that tail is faded into the start, so the loop's last sample
  and its first are ones that were next to each other. The fade is equal-power (sine and cosine), because the two parts
  are unrelated and it's their power that adds up: a linear fade would dip by 3 dB. The fan's swells fit a whole number
  of times in the loop.
- **Loudness** is -23 LUFS measured as a mono file (`loudness.go`: ITU-R BS.1770 with EBU R 128's gating). Played on
  both sides, a stereo meter reads -20. Peaks must stay under -1 dBFS: a noise that would clip is an error, never
  limited.
- **The encoder** (`flac.go`) is pure Go: fixed blocks of 4096, linear predictors of order 1, 2, 4 and 8, Rice
  partitions. The tests decode its files with a separate decoder, and with the reference `flac` where it's installed.
- **The cache** is `<user cache>/quaver/sounds/generated/<id>-<version>.flac`. `noiseVersion` goes up when the noises
  change; the caches and the cards then get the new ones.
- **The tags** are `TITLE=<display name>` and `ARTIST=Sounds`, which Line's Home card shows. Version 1's artist was
  `Quaver`, so scrobbling still knows plays by that one too.

**A sound** (`sounds.Sound`) has an id, a name, its size and version, its credit, and `File`, which makes or downloads
the file only when it's asked for. `sounds.Pack` lists the nature pack (SFS-T03, below) without the
network.

**Settings.** The choice is the card's, in `device.yaml`, so it travels with the card, and an edit made while the card
is unplugged merges field by field (see "known cards"):

```yaml
sounds:
  enabled: false
  items: []        # ids: brown, pink, white, fan; "yours" (all of the folder); "yours:<file name>" (just that one)
```

Turned on with nothing chosen, it takes the four noises and `yours`. Off keeps the choice. The folder is
`sounds.extra_dir` in `config.yaml`: a path means nothing on another computer, so it never travels.

**On the card** a file is `/Sounds/<NN Name>.<ext>`; the player hides the number. Noises are 01 to 04, the nature pack
from 10, and the person's own all 50, so they sort by name after the rest. The numbers don't depend on what's chosen,
so a change never renames a file. `credits.txt` is in the format of a podcast's `.txt` (B1-T59): `About Sounds`,
`Quaver`, a blank line, then a line for each sound (`Brown noise: Made by Quaver`). The music database only scans
`/Music` and `/Playlists`, so the sounds aren't in it.

**Scrobbling.** The player's play log has every track, so `internal/scrobble` drops plays from `/Sounds`, as it does
`/Podcasts`. The Audioscrobbler log has no paths: there a play is a sound if it has a sound's title and isn't a song on
the card. One of Quaver's noises must have its artist, `Quaver`, too, so that a song called "White noise" still counts.

**At each sync**
1. The plan counts the sounds' sizes with the music's, so a card without the room is said before anything is changed.
2. Sounds no longer chosen are removed before the downloads, which may need the room.
3. After the briefing, missing or changed sounds are made or downloaded, copied to a temporary file, flushed and
   renamed. One that can't be had is a warning, and the rest of the sync goes on.

What Quaver put there is in `state.json` (`sounds`, `sounds_files`), and other files in `/Sounds` aren't touched. Each of
the person's own sounds also records the computer it came from. Only that computer replaces it when the file changes,
or removes it when it's gone from a folder that can be read: otherwise two computers with different folders would take
each other's sounds off at every sync. A chosen sound this computer doesn't have stays.

### Sounds: the nature pack

Recordings from [Freesound](https://freesound.org) made into seamless loops (SFS-T03). Only CC0 and CC BY sources are
used, never CC BY-NC or Sampling+. Both allow the changed files to be passed on; CC BY asks for a credit that says
they were changed.

| File | What it is |
|---|---|
| `tools/sounds/pack.json` | The choice: each sound's source, the part used, the stretches left out, its limits, and why it was chosen. `alternates` are second choices; they aren't in the pack, and `fetch` takes them only with `--alternates` |
| `tools/sounds/sources.lock.json` | Each source as fetched: page, author, licence, SHA-256, and whether it's the original or a preview |
| `tools/sounds/pack.py` | `fetch`, `build` and `search` |
| `tools/sounds/loops.py` | The processing; `test_loops.py` tests it on synthetic sound |
| `companion/internal/sounds/nature.json` | The companion's built-in list, written by `build`: release, id, title, file, size, SHA-256, credit |

**Fetching.** `pack.py fetch` asks Freesound's API for each sound's licence; one that isn't allowed is an error and isn't
downloaded. A file comes in about eight pieces that are kept, so an interrupted fetch goes on where it stopped, and an
original is checked by Freesound's MD5. One that's here already needs no request. Fetching needs `FREESOUND_API_KEY`,
and for the originals an OAuth2 token, `FREESOUND_OAUTH_TOKEN`, which lasts 24 hours. Without the token it takes the
previews, and the lock says so: `build` refuses those unless `--previews` is given, to try a sound. A file that isn't
the one in the lock is an error; `--update` asks again for every source, and takes the ones that changed.

**Getting the OAuth2 token.** Freesound requires PKCE (S256) for new tokens. The app's client ID and secret are on
its page at freesound.org/apiv2/apply.

1. Make a verifier, a random string of 43 to 128 characters, and its challenge:
   `V=$(openssl rand -hex 32); C=$(printf %s "$V" | openssl dgst -sha256 -binary | openssl base64 -A | tr '+/' '-_' | tr -d '=')`
2. In a browser that's signed in to Freesound, open
   `https://freesound.org/apiv2/oauth2/authorize/?client_id=ID&response_type=code&code_challenge=C&code_challenge_method=S256`
   (with the challenge's value for `C`), allow the app, and copy the code it shows. The code works once, for a few minutes.
3. In the same shell, POST to `https://freesound.org/apiv2/oauth2/access_token/` with `client_id`, `client_secret`,
   `grant_type=authorization_code`, `code`, and `code_verifier` (the verifier, not the challenge). The answer's
   `access_token` is `FREESOUND_OAUTH_TOKEN`. Keep it, the secret and the verifier out of git and logs.

**The request budget.** Freesound allows a user 500 requests a day with downloads, counted over the last 24 hours (not
from midnight). Each range is one, and so are the API's lookups. `pack.py` writes every request, also retries and
redirects, to `tools/sounds/.requests` (not in git) before sending it, and stops at 150 in any 24 hours and slows down at
20 a minute. A 429 ends the run at once, with no retry. `pack.py budget` shows the count.

**Processing**, for each sound:

1. Decode to 44.1 kHz stereo. High-pass gently (12 dB an octave, zero phase; 40 Hz unless `pack.json` says otherwise).
2. Find one-off events: a 50 ms frame 10 dB above the 3 s around it (a *transient*), or 3 s at 6 dB above the whole
   recording (a *spike*). Fire, birds and thunder are made of events, so `pack.json` gives them higher limits. Planes
   and engines come up too slowly to be found this way: they're listed by hand in `skip`.
3. Join the longest stretches between events, with 2 s crossfades, to 10 minutes, or as long as the source allows.
4. Close the loop: the end is the point in the last 30 s that is quiet and sounds most like the start, and 4 s of it
   are crossfaded into the start at equal power.
5. Bring it to -20 LUFS, the same as the noises played on both sides. A limiter that treats the loop as a circle keeps
   peaks under -1.5 dBTP. Where that would take more than 3 dB (or the sound's `max_limit_db`), the loop is left quieter.
6. Encode as FLAC, 44.1 kHz, 16-bit, stereo, with `TITLE` and `ARTIST=Sounds`.

The build reports each loop's loudness, peak, events and seam in `manifest.json`. The seam's number is how far the
spectrum of the second before the loop point is from that of the second after it, next to the same number between
neighbouring seconds inside the loop.

**Publishing.** The files, `manifest.json` and `credits.txt` are the assets of the `sounds-v1` release. Like
`toolchain-sources` it's a prerelease, so it's never "latest" and never offered as an update. It starts as a draft: the
person who publishes it has listened to it first. A published release's files never change, since companions check them
against their built-in SHA-256s; a changed pack is a new release (`sounds-v2`) and a new `nature.json`.

**In the companion** (`pack.go`), `Pack` lists `nature.json`, so it needs no network. A sound is downloaded when a sync
or a preview first needs it, checked by size and SHA-256, and kept in
`<user cache>/quaver/sounds/nature/<id>-<hash>.flac`. A file that doesn't match is never kept.

## Player: Pomodoro on Home, and back to it (PT-T02)

The second half of the Pomodoro feature. PT-T01 has the screen and the timer (`quaver_pomodoro_screen()`,
`quaver_pomodoro_running()`); this puts it on Home and brings the player back to it while a timer runs. Line only
(Orbit is being discontinued).

**The Home item.** `pomodoro` in `QUAVER_ROOT_MENU` between `briefing` and `sounds` (`wps, database, podcasts,
briefing, pomodoro, sounds, kids, settings`), `GO_TO_QUAVER_POMODORO`, *Pomodoro* (`QUAVER_POMODORO_NAME`) with
`Icon_Recording`, the strips' filled dot (no H2 records, so nothing else uses it; a timer or tomato in the strips is
for later). Always shown. `pomodoro_screen()` (`apps/root_menu.c`) runs `quaver_pomodoro_open()` and goes back to
Home, on the row. It is the only way in: PT-T01's temporary *Settings → Behaviour → Pomodoro* row is gone
(*Pomodoro end* stays). No skin change: Line's Home takes its hidden rows from the menu. Not on the kids Home
(`kids_home[]`). Home's rows have one line, so the row doesn't show the time left: that would need a second line on
every hidden row (`quaver_home_draw()`), which isn't cheap.

**Back to the screen.** While a timer runs, `QUAVER_POMODORO_RETURN` (30) seconds with no button on any screen other
than Pomodoro's opens it again, the way Kids Mode's limits open their screen over whatever is open: from Quaver's
action update (`pomodoro_tick()` in `apps/quaver.c`, last, after `taken_tick()` / `resume_tick()`), in
`get_action()`, so from any screen, with no change to the screens themselves. Over it, as for `quaver_kids_event()`,
the screen under it is drawn again after (`lcd_clear_display()`, a forced action update, `BUTTON_REDRAW`).

- *When.* No button since `quaver_action_last_tick()` + 30 s (`action_last.tick`, `apps/action.c`'s only change: a
  read-only getter). The press that only wakes the screen counts as a button. The backlight doesn't matter: with the
  screen off it still goes back, so waking the player shows the countdown.
- *Where.* Only a screen waiting on a plain list or on Now Playing: a list waiting in `list_do_action()` (menus,
  Home, the Library, Settings, a setting's values, the Now Playing menu) asks `quaver_jump_letter_timeout()` just
  before its `get_action()`, which marks the wait (`list_waiting`); Now Playing is `ACTIVITY_WPS`. A yes/no, a text
  entry, the USB screen, a plugin and the Quickscreen don't wait there, so they're never interrupted: it goes back
  once they've closed and 30 s more pass on the list under them. Now Playing itself opens none: its only way to one,
  the WPS hotkey, isn't mapped in Quaver (the wheel is the volume), and its menu is a list.
- *Not.* While Pomodoro's screen is open (`pomodoro_shown`, also stopping a second one opening over it), with no timer
  running (`quaver_pomodoro_running()`: a paused timer counts), or in Kids Mode. The screen waits in its own
  `get_action()`, not a list, so it is never opened over itself however it was opened.

Checked in the simulator, on PT-T01's screen: the hidden part reads *Daily Briefing,
Pomodoro, Sounds, Kids Mode, Settings*; *Pomodoro* opens the screen; with a timer running, Music left alone is still
Music at 15 s and Pomodoro's screen at 33 s, with the screen already off (the 15 s default); BACK there shows Music
again, whole. The same from Now Playing. *Reset Settings*' yes/no and the New Playlist keyboard stayed for 40 s;
after No, Pomodoro's screen came 33 s later.

## Player: the Pomodoro's time in every header (PT-T04)

The user's request: "in other screens, show the remaining time of the pomodoro in the centre top, in the same format as
the clock". While a Pomodoro timer runs or is paused, every Line screen but the Pomodoro screen shows its time left in the
middle of the header row: the clock's font (`13-Inter-MediumCaps`, font 2), colour (the secondary, `9A9A94` dark,
`66665F` light) and baseline (y 8). *24:56* under an hour, *1:24:56* from one, counting down each second; paused, it
stands still (no dimmer colour: Now Playing's dark skin is made from the light one by a fixed colour swap,
`tools/quaver-skins.sh`, that has no such colour). No timer: nothing, and the header is as before. Line only.

| | Home | A list (a long title) | Now Playing | Sounds' Now Playing |
|---|---|---|---|---|
| Dark | ![](screenshots/pomodoro/status-dark-home.png) | ![](screenshots/pomodoro/status-dark-list.png) | ![](screenshots/pomodoro/status-dark-now-playing.png) | ![](screenshots/pomodoro/status-dark-sounds.png) |
| Light | ![](screenshots/pomodoro/status-light-home.png) | ![](screenshots/pomodoro/status-light-list.png) | ![](screenshots/pomodoro/status-light-now-playing.png) | ![](screenshots/pomodoro/status-light-sounds.png) |

**The tag.** `%QF` (`SKIN_TOKEN_QUAVER_POMODORO`, `quaver_pomodoro_left()` in `apps/quaver.c`): the time as above, NULL
with no timer and while the Pomodoro screen is open (`pomodoro_shown`, PT-T02); as a number, 1 running, 2 paused. It reads
PT-T01's `quaver_pomodoro_remaining()` (seconds, rounded up as the screen shows them, -1 with no timer) and
`quaver_pomodoro_paused()`, at the end of `apps/quaver_pomodoro.c`.

**Where.** The time's viewport is 48 px wide, its widest text (*4:44:44*: the timer goes to 6 h, and 4 is the widest
digit), centred: x 136
(`POM_X` / `POM_W` in `tools/quaver-line-lists.py`). The header's title viewport (x 16, 200 wide; Now Playing's 240)
would run into it, so there are two, chosen by a 1×1 viewport before them (`%?QF<%Vd(u)|%Vd(u)|%Vd(t)>`): `t` the whole
width, `u` stopping 10 px short of the time's left edge (110 wide; PT-T10, below: one per format), where a long title scrolls. The skin can't end it on a
whole letter: a line longer than its viewport is cut at the edge, and a scrolling one moves through it. One or the other, chosen before either
draws: two plain viewports drew both, and the empty one, drawn after, cleared the other.
- The status bar (`.sbs`, generated by `tools/quaver-line-lists.py`): Home, the lists, menus, Settings, and the screens
  that keep it (Kids Mode's).
- Now Playing (`.wps`, its own header, `NOW PLAYING · 3/3`): the same, by hand in the light skin; the dark skin and the
  accent variants are generated (`tools/quaver-skins.sh`, `tools/quaver-accents.py`).
- The firmware screens that turn the status bar off and draw their own top: Sounds' Now Playing and the Sleep Timer
  picker call `quaver_pomodoro_header()` (`apps/quaver.c`), which clears the same 48 px at y 8 and draws the time centred
  in the caps font and muted colour; it clears it once the timer has gone.
- The Pomodoro screen keeps the status bar's pixels but turns it off: `quaver_pomodoro_open()` draws the status bar once
  more, without the time, as it opens (`sb_skin_update(…, true)`), so no stale time stays above the ring. That draw is
  only in the frame buffer: turning the status bar off (`viewportmanager_theme_enable(…, false, …)`) drops its dirty
  flag before the LCD is updated, and the screen updates only below the header, so the LCD kept the header of the
  screen under it, time and all (PT-T09, the user's test: left paused, then opened again from Home). Each full draw of
  the screen (`draw(…, true)`: opening, a state change, after the stop question, a redraw) now updates the whole LCD.
  Before and after, paused and opened again: ![](screenshots/pomodoro/status-dark-pomodoro-paused-before.png)
  ![](screenshots/pomodoro/status-dark-pomodoro-paused.png)

**Each second.** The status bar is drawn again at each action update (no more than every `HZ/7`), but a list waits up to
half a second, Home a second, so seconds would be skipped. While a timer runs, a tick task (`pomodoro_header_wake()`,
added and taken away by `pomodoro_header_tick()` in the action update) posts an empty button when the second left
changes and the screen is on: `get_action()` returns and the header is drawn. Nothing while paused, stopped, or with
the screen off. When the timer goes, the status bar is redrawn (`sb_skin_force_next_update()`).

**The title's room (PT-T10).** Stopping the title short of *4:44:44* always took 6 to 10 px it didn't need under an hour,
and *NOW PLAYING · 3/12* (114 px) scrolled beside *24:56*. Now the title stops 10 px short of the widest text of the
format the time is in: three narrowed viewports, `u` *4:44:44* (48 px: the box's left edge, 136; title 110 wide), `w`
*44:44* (36 px: 142; 116), `k` *4:44* (28 px: 146; 120) (`POM_FORMATS`, `pom_title_w()`). The format is where the colon
is: `%if(%ss(4,1,%QF),=,:)` for h:mm:ss, `%if(%ss(2,1,%QF),=,:)` for mm:ss, else m:ss (`pom_choice()`). `%if`, not a bare
`%?ss(…,%QF)`: `%QF`'s number (1 running, 2 paused) passes up through `%ss` (and `%and`, `%or`) to the conditional, which
would choose by it. So the title's width changes only as the time crosses 1:00:00 and 10:00, never each second, and a
title that fits sits still. One that doesn't, scrolls as before, as a long list title does: the time stays centred and
the header keeps *NOW PLAYING ·*. In 13-Inter-MediumCaps *NOW PLAYING · 3/3* is 109 px, *· 3/12* 114 (fits under an
hour; scrolls from one), *· 12/120* 126 (needs the time's left edge at 152 or more, which no centred time has, so a queue
of 100 or more always scrolls while the time shows).

| | Now Playing, mm:ss | Now Playing, m:ss | Now Playing, h:mm:ss (scrolls: 114 > 110) | A list, h:mm:ss | A list, mm:ss |
|---|---|---|---|---|---|
| Dark | ![](screenshots/pomodoro/room-dark-np-mmss.png) | ![](screenshots/pomodoro/room-dark-np-mss.png) | ![](screenshots/pomodoro/room-dark-np-hours.png) | ![](screenshots/pomodoro/room-dark-list-hours.png) | ![](screenshots/pomodoro/room-dark-list-mmss.png) |
| Light | ![](screenshots/pomodoro/room-light-np-mmss.png) | ![](screenshots/pomodoro/room-light-np-mss.png) | ![](screenshots/pomodoro/room-light-np-hours.png) | ![](screenshots/pomodoro/room-light-list-hours.png) | |

Checked in the simulator, dark and light, a 12-track queue at 3: *NOW PLAYING · 3/12* sits still under an hour (24:4x)
and under ten minutes (4:4x), counting down, and paused (dark); it scrolls at 1:04:50; *Playback Settings* still clips and scrolls 10 px or more before
the time, at 1:04 and (dark) 24:19.

Checked in the simulator, dark and light: Home, a list with a long title (*Playback Settings*, which scrolls in the
narrowed title), Settings, Now Playing, Sounds' Now Playing and the Sleep Timer picker show it, counting down (Kids
Mode's PIN screen shows it too); not the Pomodoro screen (![](screenshots/pomodoro/status-dark-pomodoro-screen.png)); paused, it stands
still; stopped, it's gone, and Now Playing's header is whole again.
PT-T09, in the simulator: the Pomodoro screen shows no time in its header set, running, paused, opened again from Home
while running or paused, at the stop question and after it, at the end (back to the setting), and woken from the screen
off while paused; Home still shows it.


## Player: the Pomodoro screen's status bar, however it opens (PT-T15)

User testing: opened by PT-T02's 30 s return, the Pomodoro screen had no status bar, no clock or battery; from Home's
row it had them. Now every way in draws the same: Home's row, the return over a list, Line's Now Playing or Sounds' Now
Playing, and SFS-T12's hold-Back (all `quaver_pomodoro_open()`).

| | Home's row | Return over a list | Return over Now Playing | Back to Now Playing | Return over Sounds' NP | Back to Sounds' NP |
|---|---|---|---|---|---|---|
| Dark | ![](screenshots/pomodoro/return-dark-home.png) | ![](screenshots/pomodoro/return-dark-list.png) | ![](screenshots/pomodoro/return-dark-now-playing.png) | ![](screenshots/pomodoro/return-dark-now-playing-back.png) | ![](screenshots/pomodoro/return-dark-sounds.png) | ![](screenshots/pomodoro/return-dark-sounds-back.png) |

| | Woken after the return in the dark, before | After | *Stop the timer?* Yes |
|---|---|---|---|
| Dark | ![](screenshots/pomodoro/return-dark-wake-before.png) | ![](screenshots/pomodoro/return-dark-wake-after.png) | ![](screenshots/pomodoro/return-dark-stopped.png) |

The screen turns the theme off and keeps the status bar's pixels (PT-T01), and since PT-T09 a full draw pushes the
whole frame buffer, header included. So the header is right only if the status bar was drawn into the frame buffer
while the screen is open. Three ways it wasn't:
- **Over a screen without the status bar.** Line's Now Playing has its own header (the `.wps`'s `%wd`), and Sounds'
  Now Playing and the pickers turn the theme off. The screen took its top from `viewport_set_defaults()` (0 there) and
  `sb_skin_update()` drew nothing: the whole screen, no clock or battery. `quaver_pomodoro_open()` now turns the theme
  on (`viewportmanager_theme_enable(SCREEN_MAIN, true, NULL)`) before the screen and puts the caller's state back after
  (`theme_undo(SCREEN_MAIN, false)`); the caller redraws itself, as before.
- **In the dark.** The return opens the screen with the backlight off too (PT-T02), and `sb_skin_update()` draws
  nothing while the display is off: on waking, the header was what the screen under it left (a stale time, or blank).
  The screen's loop now watches `lcd_active()`, and when it comes on it draws the status bar (`header_again()`) and
  then all of the screen.
- **After *Stop the timer?*.** `theme_undo(…, true)` only queues the status bar's redraw, and the `theme_enable(false)`
  straight after meant it was never done: a blank header. `header_again()` draws it in between. (Angela found the last
  two, with SFS-T12.)

`header_again()`: `theme_undo`, `sb_skin_update(SCREEN_MAIN, true)`, `theme_enable(false)`. With
`quaver_pomodoro_open()`'s wrap under the screen's own `enable(false)`, the undo is "on" whoever opened it.

**Sounds' Now Playing takes part.** It isn't a list or `ACTIVITY_WPS`, so the return never opened over it.
`quaver_pomodoro_may_return()` (`apps/quaver.c`), called just before its `get_action()`, sets the flag lists set. As
it runs with the theme off, on the `ACTION_REDRAW` the return posts after it, it draws the status bar the same way and
then all of itself (`lcd_update()`).

The header's title: none on this screen (no list), so it's the clock and battery however it opens. From Home's row it
showed *QUAVER*, Home's pixels left there, until the first full draw.

Checked in the simulator (dark), with a 25 min timer: Home's row; the return over Settings, over Line's Now Playing
(the user's case: no status bar before, the clock and battery now) and over Sounds' Now Playing; BACK from each gives
the screen under it whole (Now Playing, the list, Sounds' Now Playing with its header and the time). In the dark: the
screen off with POWER on a list, the return after 30 s (the window black), then woken: before, the header showed the
list's frozen time (*24:49* over a ring at 24:10); now the clock and battery. *Stop the timer?* Yes: the clock and
battery.

## Player: keep the screen on during a Pomodoro (PT-T16)

User: *"allow the user to configure no display sleep while a pomodoro is running and while on the pomodoro screen - off
by default."* Settings → Behaviour → *Keep screen on during Pomodoro*, after *Pomodoro maximum*: No (the default) or
Yes (`OFFON_SETTING quaver_pomodoro_keep_on`, `"pomodoro keep screen on"` in `config.cfg`; the companion's
`pomodoro-screen-on`).

**When.** Only while both: a timer runs (not paused, not stopped, not ended) and the Pomodoro screen is open.
`keep_screen_on()` (`apps/quaver_pomodoro.c`), in the screen's loop, restarts the backlight's timeout once a second.
The user's *Screen Timeout* itself is never changed, so nothing needs putting back: leave the screen, pause, stop, or
let the timer end, and the timeout runs from the last restart, at most a second earlier. The end still lights the
screen as before (PT-T07).

**Through `quaver_screen_wake()`, not `backlight_on()` alone.** UTL-T25's screen-off logic (`quaver_screen_was_off()`
in `apps/action.c`) takes the screen as off once the timeout has passed since the last button or the last
`quaver_screen_wake()`, so that first press only wakes it. With `backlight_on()` alone, OK 5 s after the last button
was eaten as a wake (seen in the simulator: the timer didn't pause). `quaver_screen_wake()` records the wake as well.

**Not against the user.** It does nothing if the backlight is off (`is_backlight_on(true)`): a screen turned off with
POWER (*Screen Off*), the screen opened dark by the 30 s return (PT-T02), or *Screen Timeout* Never. It also does
nothing while the keys are locked (*Screen Off and Lock*, `is_keys_locked()`), where `quaver_screen_wake()` would light
the screen through the lock. Without that check, the screen lit again within seconds of POWER in the simulator.

**Checked** in the simulator, *Screen Timeout* 5 s:
- Off (the default): a running timer's screen goes dark after 5 s.
- On:
  - Running: still lit at 12 and 22 s, and OK then pauses at once.
  - Paused: dark within 8 s.
  - Resumed: lit at 12 s.
  - BACK to Home: dark within 8 s.
  - POWER with *Screen Off and Lock*: dark, and still dark 15 s later. POWER again: lit, kept on again, and OK pauses.
  - POWER with *Screen Off*: dark, and still dark 15 s later.
  - A 5 min timer: lit 4 min in. After the end, the timer is idle (5:00) and the screen dark, on the usual timeout.
- The menu row, its No / Yes (No by default). The companion: `go test ./...` (the setting's labels, values, order).

## Player: Mixes, several Sounds at once (SM-T01)

A mix plays any number of Sounds at once (up to `QUAVER_MIX_MAX_LAYERS`), each at its own level (0–100), mixed live
on the player (not pre-rendered by the companion). The engine is `apps/quaver_mix.c`; storage (SM-T02) and the UI
(SM-T03) build on its contract in `apps/quaver.h`.

**The first layer is a Sound.** It plays through playback exactly as a Sound does (`quaver_sounds_play_file()`): its
looping playlist, Sounds' Now Playing, the volume, pause, the timer and its fade, the per-kind volume (a mix is Sounds'
kind). Everything that works for a Sound works for a mix. Its level is the playback channel's mixer level
(`mixer_channel_set_level()`), a factor kept apart from the amplitude that pcmbuf sets for its fades.

**The other layers are the engine's.** One thread (*quaver mix*, at the codec's priority) streams each from disk
(24 KB reads), decodes it (FLAC with the stock libffmpegFLAC decoder, built in unchanged; WAV, 16 or 24 bit), scales it
by its level (gain = (level/100)², ramped over a chunk so a live change doesn't click), sums them in 32 bits, clips and
fills a ring of 4 chunks of 2048 frames (about 190 ms). `PCM_MIXER_CHAN_QUAVER`'s callback only hands out the next
chunk: nothing decodes in interrupt context; a chunk not ready is silence (counted as an underrun). Each layer loops
on its own: at its end the read goes on from its first frame (FLAC) or the start of its data (WAV) into the same
buffer, so a file made to loop decodes across its end without a gap. Mono is played on both channels. They must be
44.1 kHz (there's no resampler; the packs are) with 1 or 2 channels: `quaver_mix_layer_ok()` reads the header, and
the UI offers only those after the first. While playback's own rate isn't 44.1 kHz they're silent.

**It follows playback.** Every 10 ms while a mix plays (asleep otherwise) the thread reads `audio_status()`: paused,
the channel ramps down over 100 ms and pauses; playing, it resumes and ramps up. So PLAY, the timer's fade and its
pause, the Pomodoro's fade, its pause and its fade-in's resume act on the whole mix. The volume is applied after the
mixer (software volume), so every volume change, fade and hold covers all layers with no code here. The mix ends,
its channel stopped and the first layer's level back to full, when playback stops (STOP, the stock sleep timer's
end) or plays another file (playback's track change event: music, another Sound, PREV / NEXT in Sounds' Now
Playing), or a Sound is picked alone, even the mix's first (`quaver_mix_stop()`: it plays on alone, at its full
level). `quaver_mix_current()` is then NULL.

**The Pomodoro's chime** (PT-T12) ducks what plays 12 dB with pcmbuf's soft mode, which lowers only the playback
channel. The same `duck()` in `apps/quaver_pomodoro.c` lowers the mix's channel by as much (`quaver_mix_duck()`, its
mixer level; the pause ramp is its amplitude), and lets both go on every path that ends the duck.

**Memory.** Static, about 62 KB a layer (the decoder's two 4608-sample channels, a 24 KB read buffer) and 32 KB
shared: about 340 KB at 6 layers. Not `core_alloc()`: that takes from playback's buffer while it plays.

**Core changes:** one mixer channel, the mixer level, one build line (`UPSTREAM-CHANGES.md`).

**The cap** is `QUAVER_MIX_MAX_LAYERS`, 6 until it's measured on the player. A test build (`QUAVER_MIX_TEST`, never a
release) raises it to 12: with `/.quaver/mix-test.txt` on the card (empty is fine), a Sound picked in the list plays a
test mix of it and the card's other layer files, repeated to 12 layers. It mixes 2 layers for a minute, then 3, up to
12 (11 minutes), and appends a line for each to `/.quaver/mix-stats.txt`: the thread's time per second of audio (its
CPU share), the part in `read()`, the slowest chunk against a chunk's length (46 ms), and the underruns. The cap is
the most layers with no underrun and under 25% CPU, halved for a margin, and at least 4.

Tested in the simulator (SDL's disk audio driver, the output analysed): four layers (FLAC stereo 16 bit, WAV 16 bit,
FLAC mono 24 bit, WAV 24 bit; test tones whose loops are a whole number of cycles) play at their levels (measured:
1, 1, 0.25, 0.49 for 100, 100, 50, 70), a level changed live (to 0, and the first layer to 30: 0.09) takes effect
without a click, layers 2–4 loop with no discontinuity, pause and resume act on all of them, the volume buttons
scale all of them alike, PREV in Now Playing, STOP and the first layer picked alone end the mix, and no chunk was
late.

## Player: Sound Mixes, the saved mixes (SM-T02)

Sound Mixes are made and played on the player: any number of sounds from `/Sounds` (up to `QUAVER_MIX_MAX_LAYERS`),
each at its own level. The engine and the structs are SM-T01's (`apps/quaver_mix.c`). This section is the saved mixes: `apps/quaver_mixes.c`, with the
API in `apps/quaver.h`. The player holds the master copy, `/.quaver/mixes.cfg` (under the sync-everything decision),
so a later companion sync reads it and writes it back the same way.

**The file.** UTF-8 text, one mix per line, in the order the player keeps them:

```
# Quaver mixes: name|file:level|file:level... (docs/quaver/DESIGN.md)
Rainy Cabin|01 Fire.flac:60|Gone rain.flac:80
a\|b\:c\\d \#1 Café|01 Fire.flac:100
```

- `<file>` is a name in `/Sounds`, not a path. `<level>` is a number from 0 to 100. A level above
  that reads as the most.
- In a name or a file, `\` `|` `:` `#` are written `\\` `\|` `\:` `\#`, a line break as `\n` and a carriage return as
  `\r`. Any other `\x` reads as `x`. So any name a player keyboard can type round-trips, including one that starts with
  `#`.
- Lines starting with `#` are comments; the player writes only the header. Blank lines are skipped, and so is a line
  with no name. A line with a name and no layers is a mix with none. A UTF-8 BOM and CRLF line endings, from an editor
  on the computer, are fine.
- A layer field that isn't `<file>:<level>` (no `:`, an empty file, a level that isn't digits) is skipped, and the rest
  of the line is kept. So is a layer past the most allowed.
- For later (the companion's sync, more per-layer values): a layer field may have more `:` parts after the level, and a
  line may have more `|` fields without a `:`. This player ignores both and drops them when it writes the file, so a
  new field must be safe to lose on an older player.
- One such: `volume=<n>` after the name, the mix's own volume of SM-T05 (#202), which SM-T07 took out. A line with it
  loads as any other (the field skipped), and it isn't written again.
- Too long, as written by hand: a name or file longer than its field is cut on a whole UTF-8 character (a cut file then
  shows as missing). A line longer than the longest one the player can write is skipped whole.

**A missing sound.** `quaver_mixes_layer_missing()` reports a layer whose file isn't in `/Sounds` (now; it checks the
card each time). The layer is kept, in memory and in the file. Whatever plays or edits the mix shows it as missing and
skips it, and the mix is whole again if the file comes back.

**Writing.** Each save or delete writes the whole file at once: to `mixes.cfg.tmp`, closed, then renamed over
`mixes.cfg`. If writing fails, the temp file is removed and the mixes in memory go back to how they were (`save` returns
-1, `delete` false). A rename that won't replace a file (the sim on some hosts) gets the old file removed first. A power
cut there leaves only the temp file, which is whole and which loading then takes as `mixes.cfg`. `/.quaver` is made if
it's missing.

**Memory.** Nothing is allocated, because the engine may be playing. A static array holds up to `QUAVER_MIXES_MAX`
(32) mixes. A file with more keeps its first 32, and a 33rd save is refused. The file is read at first use and again
after USB (`quaver_mixes_forget()`, in `quaver_pending_settings_after_usb()`), since a sync may have written a new one.
A mutex guards the array, so any thread may call the API.

**Names.** A mix's name must not be empty or already taken. Taken ignores ASCII case (`quaver_mixes_name_taken(name,
except)`, `except` being the mix being edited, so renaming *Rain* to *RAIN* is allowed). `save` refuses a taken name as
well, so the file never has two mixes with one name unless they were written by hand. `save` also refuses a layer
after the first that the engine can't play as one (`quaver_mix_layer_ok()`: FLAC or WAV); loading keeps such a layer,
as written.

**Tested.** `tools/quaver-mixes-test/run.sh` compiles the parsing (part 1 of `apps/quaver_mixes.c`) on the computer and
checks:
- the format and the escapes;
- round trips of odd names (`a|b`, `\`, `#hash`, `::||::`, a line break, *Café ☕*), and of the longest name and file
  with every byte escaped;
- comments, a BOM, CRLF, a nameless line, a mix with no layers;
- bad layer fields skipped and the rest kept, future parts ignored, levels clamped, layers past the most;
- cutting on whole characters, and names' case.

In the simulator, with a temporary boot-time driver (not committed):
- Boot one, from no file: three mixes added (one with a file not in `/Sounds`, one named `a|b:c\d #1 Café`, one named
  `#To delete`). Adding *RAINY CABIN* is refused, editing the first (its level, and its name to *Rainy Cabin*) works,
  and deleting the third works. Deleting index 9 and saving a nameless mix are refused. The file reads as above, and
  *Gone rain.mp3* is reported missing. Again after rebasing on SM-T01: a second layer in MP3 is refused, *Gone rain.flac* is saved and reported missing, and it reloads after a reboot.
- Boot two, after adding by hand a garbage line, a nameless line, an over-long line and a line with future fields: the
  same two mixes and levels, the missing layer still there and still reported, the garbage line as a mix with no
  layers, the over-long line skipped, and the future line read without its extras.
- Boot three, with only `mixes.cfg.tmp` (a power cut): the same four mixes, and the temp file is now `mixes.cfg`.

## Player: Sound Mixes, the UI (SM-T03)

Making, editing, playing and deleting mixes on the player, in Sounds (`apps/quaver_sounds.c`), on SM-T01's engine
contract (`quaver_mix_play`, `_set_level`, `_current`, `_layer_ok`, `QUAVER_MIX_MAX_LAYERS`) and SM-T02's saved mixes
(`quaver_mixes_*`). Line only; not in Kids Mode (no mix rows there).

| | Sounds | The editor | Add a sound | Now Playing | Hold OK | Home, playing |
|---|---|---|---|---|---|---|
| Dark | ![](screenshots/mixes/dark-list.png) | ![](screenshots/mixes/dark-editor.png) | ![](screenshots/mixes/dark-first-only.png) | ![](screenshots/mixes/dark-np.png) | ![](screenshots/mixes/dark-menu.png) | ![](screenshots/mixes/dark-home-playing.png) |
| Light | ![](screenshots/mixes/light-list.png) | ![](screenshots/mixes/light-editor.png) | ![](screenshots/mixes/light-first-only.png) | ![](screenshots/mixes/light-np.png) | ![](screenshots/mixes/light-menu.png) | ![](screenshots/mixes/light-home-playing.png) |

More: the cap (![](screenshots/mixes/dark-cap.png)), removing a sound (![](screenshots/mixes/dark-remove.png)), *Save
this mix?* (![](screenshots/mixes/dark-save-q.png)), *Delete* (![](screenshots/mixes/dark-delete-q.png),
![](screenshots/mixes/light-delete-q.png)), a missing sound (![](screenshots/mixes/dark-missing.png)), Home's small
card (![](screenshots/mixes/dark-home-small.png), ![](screenshots/mixes/light-home-small.png)) and the last-played card
after a restart (![](screenshots/mixes/dark-home-last.png)).

**The list.** The saved mixes in their saved order, then *New mix*, then the sounds, *Timer* and *About* as before
(`mix_rows()`, `list_base`). There's no group heading: Line's list rows have no section headers, and a detail line
(`%Qd`) would need `apps/gui/bitmap/list-skinned.c`. OK on a mix plays it (`mix_play()`) and opens Now Playing. Hold OK
opens a menu titled with the mix's name: *Edit*, *Rename*, *Delete* (a yes/no first). Hold OK on a sound is still Kids
Mode's menu. Opening Sounds selects the mix that plays, or the one that played last, else the sound, as before.

**The editor** (`mix_edit()`, *New mix* or *Edit*). A list titled *New mix* or the mix's name:
- Each sound, `Ocean waves · 80%` (`· missing` if its file has gone; SM-T02 keeps it). OK sets the level on the Sleep
  Timer's picker (`quaver_picker()`, Line's segmented bar, caption *LEVEL*, 0–100% in 5% steps; hold OK there resets it
  to 50%). Hold OK removes the sound, after a yes/no, and the selection stays on a sound.
- *Add a sound*: the sounds, and then the level picker for the one picked (a new sound starts at 50%). At
  `QUAVER_MIX_MAX_LAYERS` it's a toast (*A mix has 6 sounds at most*), the number from the `#define`. Once the mix has a
  first sound, a sound that `quaver_mix_layer_ok()` refuses is listed as *Brown noise (first sound only)* and picking it
  says so; a sound already in the mix says that. Any sound can be the first.
- *Name: Mix 1*: the keyboard (`kbd_input()`, as Quaver's *New playlist* uses; the ring since B1-T82). A new mix is the first free
  *Mix N*. Spaces at the ends go; an empty name changes nothing; another mix's name (`quaver_mixes_name_taken()`,
  case ignored) is a toast.
- *Save* (*Add a sound first* with no sounds). BACK with changes asks *Save this mix?*; No leaves it as it was.
- Saving or renaming the mix that's playing: it plays as saved (`replay_if_playing()`): just its levels set live if
  only they changed, else it starts again (another name or other sounds: the engine's copy has the old ones).

**Playing.** `mix_play()` plays the saved mix without its missing sounds and says which is gone (*Gone is missing from
Sounds: the rest plays*); with none left, it doesn't play. Layer 0 starts as a sound does (SM-T01's
`quaver_sounds_play_file()`), so the playlist, the timer, the state and Home's card are the same code as a sound's.
Picking a sound alone while a mix plays ends the mix first (`quaver_mix_stop()` in `play_sound()`, SM-T01), even if
it's the mix's first sound.

**Now Playing, for a mix** (`np_draw_mix()`, while `quaver_mix_current()` isn't NULL). The sound tile (48 px) with
the mix's name beside it, *PLAYING* or *PAUSED* and the timer under the name, then a row per sound: its name (the
accent for the selected one), its level and a 10-segment bar (each 10%, 8 px, the accent for the selected one, else the
secondary colour, empty segments the divider). No *SOUNDS* caption: six rows need the room (since SM-T07, the player's
*Volume* first at 60 px under the top, then a rule and the sounds, 20 px apart). PREV and NEXT choose the sound; the wheel steps its level by 5% (`quaver_mix_set_level()`, at
once). The wheel and the volume buttons are the same actions on Now Playing (`ACTION_WPS_VOLUP`/`_VOLDOWN`), so
`from_wheel()` looks at the button (`get_action_statuscode()`): the volume buttons still set the volume. The levels are
saved back to the mix (`levels_save()`, by file, so an edit since that moved its sounds doesn't matter) two seconds
after the last turn and on leaving. The timer, its fade and PLAY are a sound's.

**The cards.** While a mix plays, Home's card (`quaver_home.c`) and the main Now Playing's sound title
(`quaver_card.c`) show its name. For the last-played card, which outlives playback and a restart, `sounds.state` has
`mix: <name>` while the playlist is a mix's (set in `quaver_sounds_tick()` from `quaver_mix_current()`, emptied when a
sound plays alone). `quaver_sounds_last_mix()` gives it while the playlist is still a sound's and the mix is still
saved, and `quaver_resume.c` shows it as the card's title (*Night*, *Sounds*). The card's cache key has the name, so a
rename or a delete while nothing plays is seen.

Checked in the simulator, dark and light, first with a local stub of the engine (layer 0 only, not committed), then again with SM-T01's engine, and 7 test WAVs:
- Made *Night*: Ocean waves 80%, Stream 50%, Rain 30%, named with the keyboard. The cap's toast showed at 6, *Brown
  noise* (MP3) was marked and refused as a second sound, and removing worked.
- Saved, played: Now Playing as above. NEXT chose Stream, and three wheel steps set it to 65%, saved two seconds
  later (`mixes.cfg`).
- Edit (Rain to 40%, BACK, *Save this mix?*, Yes) and Rename (*Nights*, while playing: Now Playing showed the new name).
  Delete: No kept it, Yes deleted it.
- The cards: Home's large and small cards while it played, and the last-played card after a restart, show *Night* /
  *Sounds* with the tile, and OK there opens Sounds on it.
- A hand-written mix with a missing second sound: the toast, the rest played (an MP3 first), and the editor shows it
  as missing.

## Player: Sound Mixes, the player's volume on a mix's Now Playing (SM-T07)

User, after SM-T05 (#202): *"The sound mix master volume isn't as I wanted. Replace it with an indicator of the
player's volume."* So SM-T05 is gone: there's no volume of a mix's own, no *Mix volume* row on Now Playing or in the
editor, and no `quaver_mix_set_master()`. Each sound plays at its own level alone again (`gain_of(level)`, as SM-T01).
In its place, at the top of a mix's Now Playing, is the player's volume.

| | Now Playing | Six sounds | The editor (no volume) |
|---|---|---|---|
| Dark | ![](screenshots/mixes/dark-np-indicator.png) | ![](screenshots/mixes/dark-np-six.png) | ![](screenshots/mixes/dark-editor-sounds.png) |
| Light | ![](screenshots/mixes/light-np-indicator.png) | ![](screenshots/mixes/light-np-six.png) | ![](screenshots/mixes/light-editor-sounds.png) |

**The indicator** (`np_volume()`, `apps/quaver_sounds.c`). *Volume*, the value and Line's segmented bar, then a rule,
then the sounds. It's the volume the volume buttons set: `global_status.volume`, which is Sounds' remembered volume
while a sound plays (B1-T75). It shows as Line's Now Playing shows it:
- the value in dB, formatted as the skin's `%pv` (`format_sound_value_ex(…, true)`, then " dB"). It's drawn in Line's
  15 px Inter (the album's font), because the caps font the sounds' *80%* use has no lowercase *b*;
- the bar filled over the volume's range, as `%pv`'s bar fills (`skin_display.c`: `to_normalized_volume()` with
  perceptual volume, else `(vol - min) / (max - min)`).

It was an indicator, not a row: all in the secondary colour, and PREV, NEXT and the wheel never chose it (SM-T08
made it a row, below). The volume buttons set the volume as before (`adjust_volume()`), and
Now Playing draws each time round its loop, so the bar moves as they're pressed.

**Not in the editor.** The player's volume isn't part of a mix. The editor's rows are SM-T03's again.

**Saved mixes.** `mixes.cfg` lines that SM-T05 wrote with `|volume=<n>` load as any other: a field with no `:`, which
SM-T02's parser skips, so SM-T07 needed no parser change. The next save writes the whole file without it.
`tools/quaver-mixes-test`: `old_volume()` checks such a line loads with its layers, is written without the field, and
a file called `volume=….flac` is still a layer.

**Checked** in the simulator, dark and light:
- A `mixes.cfg` with two of #202's lines (`volume=70`, `volume=35`): both mixes load and play.
- Turning a sound's level saved the file, and both lines were written without `volume=`.
- Night's Now Playing shows *Volume -2 dB*. Six presses of volume down took it to -14 dB, and three of volume up to
  -8 dB, with the bar following each step. After a restart it's still -14 dB, Sounds' volume remembered.
- The selection starts on Ocean waves; the wheel set its level only; NEXT went to Stream.
- A six-sound mix: *Volume* and the six rows fit.
- The editor: the sounds, *Add a sound*, the name, *Save*; no volume row.
- The host test: all passed.

## Player: Sound Mixes, the Volume row turned by the wheel (SM-T08)

User, on SM-T07 (#208): *"The mix volume should be adjustable via the scroll, not just volume buttons. Have it as the
first selected item to adjust."* SM-T07's *Volume* indicator is now a row like the sounds': the first, chosen when the
page opens, and turned by the wheel.

| | Volume chosen (as it opens) | A sound chosen |
|---|---|---|
| Dark | ![](screenshots/mixes/dark-np-volume-row.png) | ![](screenshots/mixes/dark-np-sound-row.png) |
| Light | ![](screenshots/mixes/light-np-volume-row.png) | ![](screenshots/mixes/light-np-sound-row.png) |

- **Chosen** (`np_layer`, `MIX_SEL_VOL` = -1 for Volume, else a sound): Volume each time a mix's Now Playing opens,
  and when a mix starts. PREV and NEXT go round Volume and the sounds. Chosen, it's in the accent, its label, value and
  bar, as a chosen sound is; otherwise its label is the text colour and its bar the secondary, as the sounds'.
- **The wheel on Volume** calls `adjust_volume(±1)`, what the volume buttons call on this page: the same step (2 dB
  in the sim, a notch a press), the same limits, and B1-T75's remembered volume, which `quaver_volume_tick()` takes
  from `global_status.volume` whichever changed it. It's the player's volume, not the mix's: nothing is saved to
  `mixes.cfg`. On a sound, the wheel sets its level as before (`from_wheel()` tells the wheel from the volume buttons,
  which are the same actions).
- **The volume buttons** still set the volume on any row; *Volume* shows it each time the page draws.
- **Not in the editor**, as SM-T07.

**Checked** in the simulator, dark and light. Night's page opens on Volume (-8 dB). Five turns down: -18 dB. Two
presses of volume down: -22 dB, Volume still chosen. NEXT: Ocean waves; the wheel took it to 90% (saved), the volume
unchanged. BACK and OK on Night again: Volume chosen. After a restart, Sounds' volume was still -22 dB. Light: three
turns up, -22 to -16 dB.

## Player: a mix left with one sound (SM-T06)

**The report.** A mix of four built-in sounds, Light rain first, screen off, no timer: after 10 minutes or more only
Light rain played, and Sounds showed Light rain's own page, not the mix's. So the mix had ended (`quaver_mix_current()`
was `NULL`), while the first layer, which is ordinary playback, carried on.

**The cause.** The engine ended a mix whenever playback stopped, since that is how STOP and the sleep timer end
one. A database commit also stops playback. With *auto-update*, the commit runs after a scan finds
new or changed files: at power on after a sync or an update (one that adds the built-in sounds counts), or after
USB. It takes all the memory it can, and playback gives up its buffer (B1-T78). Quaver then resumes playback in the
background once there is room again (B1-T78, B1-T81). That resume brings back the playlist only, which is the first
layer: so one sound, on its own page. A big library's commit can run for minutes, so a mix started soon after power
on loses its layers part way through.

**Reproduced** in the simulator with a temporary hook (not committed) in the engine's thread that takes all
free memory for 3 s as the commit does (`core_alloc_maximum()`), 12 s into a four-tone mix. Playback stopped,
`audio_buffer_size()` went to 0, the mix ended, and when the memory came back only the first tone played again.

**The fix** (`apps/quaver_mix.c`):
- A stop that took playback's buffer (`audio_buffer_size()` 0, as B1-T78 tells it) doesn't end the mix. The extra
  layers go quiet and wait as long as the background resume tries (10 minutes), then carry on when playback plays
  again. Any other stop still ends the mix, a second later.
- The mixer channel, if anything else stops it, is started again.
- A layer's decode that fails (a read error, a damaged frame, bytes after the last frame) no longer ends that layer:
  the next frame is looked for, and after 20 failures in a row the file is opened again from its start. A file that
  can't be opened is tried again.
- The first layer's track change matches its file case aside and after a volume's prefix, so a copy change isn't
  taken for another track.

**Checked** in the simulator, with SDL's disk audio driver and the output analysed per second at each tone's
frequency. The mix was four test tones: a 150 s WAV first, so its copy changes came often, then 2 s and 1 s
loops in FLAC and WAV, 16 and 24 bit. It ran for 66 minutes of audio (100 minutes of the simulator's clock),
with a key pressed every 2.5 minutes, to turn the
screen off and on. The temporary hook took all free memory for 3 s every 5 minutes,
20 times in all. Each time, all four tones stopped together and came back together 2 to 3 s later. Between
those times all four played at full level throughout, across about 26 of the first layer's copy changes and
thousands of the others' loops. Without the fix, the same hook left the first tone alone and ended the mix. An
ordinary stop (`audio_stop()`) still ends the mix: all four tones go silent and Sounds goes back to its list.

## Player: a mix taken for music after a while (SM-T09)

**The report** (beta.563, with SM-T06): a mix keeps playing, all its layers, but after a while the title becomes its
first sound's name, the volume becomes Music's remembered one (B1-T75), and the sound is saved in Music's resume card
(B1-T57).

**The cause.** Every check of what kind of track plays asks `quaver_is_sound()`: the kind and so the volume
(`quaver_speed_kind_of()`), Music's resume card (`music_follow()`), Home's and Now Playing's text, and Sounds' own
loop. It looked for a path that starts with `/Sounds/`. The Eros Q is built with `HAVE_MULTIVOLUME` and with
dircache, and once dircache is built (a while after power on) the playlist spells its tracks from it, with the
volume's name first: `/<microSD0>/Sounds/Light rain.flac`. From the next copy change on, the first layer's track was
no Sound any more, so it got the Music volume, it was saved as the last music (over the music that was there), its own
tag became the title, and Sounds stopped adding copies, so the loop would have run out three copies later. The mix
itself carried on: its engine's own test of the first layer's file already allowed a volume's prefix (SM-T06). The
Line skins have the same test of their own (`%d(1)` is `Sounds` and there's no `%d(2)`), and with the prefix `%d(2)`
is `<microSD0>`.

The simulator has no dircache, so it never spells a path this way.

**The fix.** One test, `quaver_is_sound()`, looks past a volume's prefix (`quaver_path_unvolumed()`), and so does
everything that compares a Sound's paths: the engine's first layer, Sounds' loop and "this sound already plays".
Everything that asks what kind plays asks that one function, so it holds however the playlist spells the path.
Podcasts and the Daily Briefing had the same test by folder and the same fault (an episode taken for music, its
position kept under a second name): `quaver_is_episode()`, `quaver_is_briefing()`, the `#QUAVER-KIND` list's match,
the episodes' positions and the podcast card's last episode now look past the prefix too, so a position is kept
under the one name whichever way it was spelt. The Line skins' `SOUND` test (`tools/quaver-line-lists.py`, and by
hand in the two base `.wps`; the accent variants regenerated by `tools/quaver-accents.py`) also takes a `%d(2)`
that is a volume's name (it starts with `<`).

A sound already saved as the last music this way isn't shown in Music's card (`music_load()` drops a Sound, SFS-T11),
and the next music that plays takes the card. The music that was there before it can't be brought back.

**Checked** in the simulator, with a temporary hook (not committed) that adds Sounds' copies under the prefixed
spelling, as dircache does, and a mix whose first layer is a 1 s tone, so its copy changes come every second:
- Without the fix, the first copy so spelt was taken for music (`quaver_speed_kind_of()` Music), Sounds let go of
  it and stopped adding copies, it was saved in `last-music.state`, and Home showed the file's name.
- With it, 780 copy changes over 20 minutes, the screen off: still a Sound and the mix, Home's card "Test mix /
  Sounds", Music's card its song as before, and no second of silence in the output.
- A podcast and the briefing played from a playlist that spells them with the prefix: a podcast (speed kind 1) and
  the briefing (2), their positions saved under `/Podcasts/...`, Music's card untouched.

## CI: test builds (SM-T04)

A branch named `test/<name>` builds exactly as any other branch (the *check* mode of `.github/workflows/release.yaml`,
version `<QUAVER_VERSION>-ci.<run number>`), and its run keeps the firmware zip and its `SHA256SUMS` as a workflow
artifact, `quaver-<version>-erosq`, for 7 days. Nothing is published: no release, tag, feed entry, tap or bump, so a
test build never reaches a beta or a stable, and test-only code stays on its branch. It's for builds a person puts on
the player by hand, such as the mix measurement (SM-T01).

To install one: download the artifact from the run's page (Summary, *Artifacts*; GitHub hands it out as a zip),
unzip it, and install the zip inside with the companion, the `SHA256SUMS` next to it:
`quaver install <card> --zip quaver-<version>-erosq.zip`. The check is the same as for a release, so no flag is
needed. Back to the beta afterwards: `quaver install <card> --force`. A `-ci` version sorts after the same version's
betas (*ci* after *beta*), so without `--force` the companion says the card already has a newer one, and an
automatic update doesn't replace it either.

## Companion: update checks without GitHub's rate limit (BRA-T12)

A user's firmware update failed with `update feed https://api.github.com/repos/jessejwatson/rockbox/releases?per_page=30:
HTTP 403: API rate limit exceeded`. GitHub's REST API allows 60 unauthenticated requests an hour per address, shared by
everything behind it: the agent's checks, the TUI, the CLI, and everyone else on a school's or an office's one public
address.

**The normal path: a static feed on the CDN.** CI's `feed` job (`tools/quaver-feed.sh`, `docs/quaver/RELEASING.md`)
uploads `feed-beta.json` and `feed-stable.json` to the fixed prerelease `feed` after every publish. They're served like
any download, from `https://github.com/<owner>/<repo>/releases/download/feed/feed-<channel>.json`, with no API limit.
Each file is one release, in the companion's `staticFeed` (`internal/firmware/feed.go`):

```json
{"schema": 1, "channel": "beta", "newest": "v0.2.0-beta.574", "tag": "v0.2.0-beta.574",
 "version": "0.2.0-beta.574", "zip_name": "quaver-0.2.0-beta.574-erosq.zip",
 "zip_url": "https://github.com/…/releases/download/v0.2.0-beta.574/quaver-0.2.0-beta.574-erosq.zip",
 "sums_url": "https://github.com/…/releases/download/v0.2.0-beta.574/SHA256SUMS", "notes_url": "…"}
```

- **Rebuilt from every release** each time, so a feed never goes backwards (as BRA-T06's tap and pruning).
- **No stable release yet:** `"tag": ""` with `newest`. The companion says so without asking the API.
- **The URL comes from `update_feed`**, which `config.NormalizeFeed` already turns into the API's
  `…/repos/<o>/<r>/releases/latest` from any form. `api.github.com` becomes `github.com`; Forgejo and Gitea keep their
  host, as they serve the same download path. Existing configs move to it with nothing changed.
- **`TestFeedScriptContract`** runs the CI script and reads its output, so the two can't drift.

**The API, only as a fallback.** When the static feed can't be read (not published yet, a 404, a bad schema, a
network error), `ForChannel` asks the API as before, now with:
- **a token** when there is one: `QUAVER_GITHUB_TOKEN`, `GITHUB_TOKEN`, `GH_TOKEN`, `HOMEBREW_GITHUB_API_TOKEN`, else
  `gh auth token` (asked once per process). It's sent only to the API's `/repos/` URLs, never to downloads. It's
  never required, stored or logged (5,000 requests an hour).
- **conditional requests:** the last answer for each URL and its ETag, in `feed-cache.json` in the config folder.
  `If-None-Match` is sent, and a 304, which GitHub doesn't count against the limit, is that answer.
- **a rate-limit refusal** (403 or 429 with no requests left, or GitHub's "rate limit" message): the cached answer if
  there is one. Otherwise a `RateLimitError`: *"GitHub is limiting update checks from this network; try again after
  HH:MM, or install a downloaded zip with quaver install --zip"*, from `X-RateLimit-Reset` (or `Retry-After`).

**Polling, bounded.**
- **The agent's newer-companion check** wakes hourly plus up to 15 minutes of jitter, but asks the feed at most once a
  day (`SelfCheckEvery`), an hour after a failure, and never before a rate limit's reset (`RetryAt` in
  `update-check.json`).
- **The automatic firmware update before a sync** asks at every plug-in (B1-T24: betas come out several times an
  hour). With the CDN feed that costs no API request. After a failure it waits 5 minutes, or until the rate limit's
  reset if that's later (`firmware-check.json`).

**`quaver install --zip`.** The user's next attempt failed because an old `SHA256SUMS` (beta.105) sat next to the new
zip in Downloads. Without `--sums`, `firmware.LocalSums` takes:
1. of the `SHA256SUMS*` next to the zip (a browser saves a second as `SHA256SUMS (1)`), the newest that lists it;
2. else that release's own `SHA256SUMS`, downloaded from `…/releases/download/v<version>/SHA256SUMS`, with the version
   taken from the zip's name, not the API.

Only if neither works does it fail. The error says which release the file next to the zip belongs to and gives the
exact URL to download. A browser's `(1)` in the zip's own name is ignored when it's looked up in the sums
(`ReleaseName`).

## Settings: Behaviour in groups (B1-T90)

User: *"I've noticed a lot of settings in Behaviour. I'd like to group these better. For example, all Pomodoro settings
go in Behaviour > Pomodoro."* Behaviour had grown to 14 rows. Now it has 7:

| Behaviour | Inside |
|---|---|
| Resume on Power On | |
| Sleep Timer | |
| **Pomodoro** ▸ | End · Maximum · Keep screen on |
| **Screen** ▸ | Brightness · Timeout |
| **Power & battery** ▸ | Auto Power Off · Power Button · Battery Care ▸ (Charge Limit · Status, unchanged) |
| **Lists & scrolling** ▸ | Scrolling · List Wraparound · Jump Letter |
| Date & Time | |

- **Sub-menus** are `MAKE_MENU`s in `apps/menus/main_menu.c`, like Battery Care already was. A sub-menu row looks like
  any other row: Quaver's Line lists have no chevron (Settings' own Appearance, Behaviour… have none).
- **The settings are unchanged:** their ids, values, defaults and config names. Only where their rows are, and five
  labels: inside a group an item drops the group's word (*End*, not *Pomodoro end*; *Timeout*, not *Screen Timeout*).
  Those five strings (`LANG_QUAVER_POMODORO_END`, `_MAX`, `_KEEP_ON`, `LANG_QUAVER_SCREEN_BRIGHTNESS`, `_TIMEOUT`) are
  used only by these rows, so their text changed in place. Three titles are new (`LANG_QUAVER_SCREEN`,
  `_POWER_BATTERY`, `_LISTS_SCROLLING`); Pomodoro reuses Home's `LANG_QUAVER_POMODORO`.
- **Hold OK's hint** (B1-T83) is unchanged: it marks setting rows (`MT_SETTING`), so the rows inside the groups that
  had it still do (*End*, *Charge Limit*…). The group rows, like any sub-menu, have none.

| | Behaviour | Pomodoro | Screen | Power & battery | Lists & scrolling |
|---|---|---|---|---|---|
| Dark | ![](screenshots/behaviour/dark-behaviour.png) | ![](screenshots/behaviour/dark-pomodoro.png) | ![](screenshots/behaviour/dark-screen.png) | ![](screenshots/behaviour/dark-power.png) | ![](screenshots/behaviour/dark-lists.png) |
| Light | ![](screenshots/behaviour/light-behaviour.png) | ![](screenshots/behaviour/light-pomodoro.png) | ![](screenshots/behaviour/light-screen.png) | ![](screenshots/behaviour/light-power.png) | ![](screenshots/behaviour/light-lists.png) |

**The companion** (`internal/devsettings/spec.go`) lists the same groups in the same order: sections *Behaviour*
(Resume on Power On), *Behaviour › Pomodoro*, *› Screen*, *› Power & battery*, *› Lists & scrolling*, with the
player's short labels, in the terminal UI's Player settings and `quaver settings`. Where a label stands alone (a
`quaver settings set` confirmation, a validation error, "kept the player's newer …"), `Item.Title()` adds its group:
*Pomodoro › Maximum: 1h*. Keys and config names are unchanged, so `quaver settings set pomodoro-max 1h` still works.
`TestBehaviourGroups` holds the order.

**Checked** in the simulator, dark and light:
- Behaviour shows the seven rows, and each group its items.
- *End* opens its three choices, and *Timeout* its list.
- *Battery Care* opens from inside Power & battery.
- Jump Letter changed from its new place is kept after a restart.


## Kids Mode: Sound Mixes (SM-T10)

User: *"I'd like to be able to provide sound mixes to Kids Mode."* Saved mixes (SM-T02) can now be allowed one by one or
all at once, as sounds are (SFS-T04/T05).

**The files.** Two new kinds, in kids.cfg and kids-edits.txt alike:

```
allow mix Rainy Cabin        one mix, by its saved name (ignoring A-Z's case)
allow mixes                  all of them, also those saved later
```

On the player they're `QUAVER_KIDS_MIX` and `QUAVER_KIDS_MIXES` (`kind_words` "mix", "mixes"). `kind_all()` covers
"sounds" and "mixes": no name follows either. In the companion they're `kids.Mix`, with `AllMixes` ("*", like
`AllSounds`) and `Item.All()` for either kind's "all". `kids.MixNames()` reads the names from the card's
`/.quaver/mixes.cfg`: the name field only, with its escapes. So `Available` lists the saved mixes, `quaver kids allow
mix` matches against them, and kids.cfg leaves out a mix that isn't saved (`OnCard`). That's how a deleted or renamed
mix drops out without an error. The companion keeps it, so it comes back if the name does. The CLI also takes `allow
mixes` / `remove mixes`. The terminal UI's Kids Mode screen has an *Allowed mixes* row, with *All mixes*
and the mixes saved on the plugged-in cards. It uses the same picker as *Sounds* (`allPicker`), without this
computer's own sounds. Mixes sync both ways like every other item (`cardsettings`, by key `mix:<name>`).

**Playing.** A mix's first layer plays through playback as a Sound does, and its other layers play on the mix channel,
which Kids Mode never sees. So Kids Mode only needs to allow the first layer's track:
- **The track check.** `quaver_kids_allows_track()` allows a `/Sounds` track if its sound is allowed, or if it's the
  first layer of an allowed mix that plays or is starting. `quaver_mix_of(path)` finds that mix with SM-T09's path rule
  (`is_layer0()`), not by guessing from the path. "Starting" matters because `quaver_mix_play()` starts the first layer
  (`playlist_start()` → `quaver_kids_may_start()`) before the mix becomes current. `starting` covers that moment.
- **No cache for Sounds.** The answer for a `/Sounds` path now depends on the playing mix, so it isn't kept in the
  one-track cache. It needs no tags, so that's cheap.
- **Through bedtime and the daily limit.** The first layer is in `/Sounds`, so the existing `quaver_is_sound()` checks
  (SFS-T05) let it play through both without counting its time. A mix's sounds needn't be allowed one by one.
- **When the mix ends.** Only picking a sound alone ends a mix while its first sound plays on (`play_sound()`, which then
  starts the new sound). If that start failed and the first sound isn't allowed itself, the next tick stops it.

**The kids' Sounds list.** The allowed mixes come first, then the allowed sounds. There's no *New mix*, no hold-OK menu
and no ⋮. The list maps its rows to the saved mixes (`mix_n`, `mix_at[]`); for a grown-up that's every mix in order, as
before. `quaver_sounds_available()` also counts an allowed mix, so Kids Home shows *Sounds* when only mixes are allowed.
That applies both when Home asks and after the list has been opened (`load_sounds()`; the sim showed the row vanishing
without the second).

**Kids can't change a mix.** In Kids Mode a mix's Now Playing stays on *Volume*: NEXT and PREV don't pick a sound, and
the wheel sets the volume, which is capped by Kids Mode. `levels_save()` never saves during Kids Mode either.

**The parent's quick add.** A mix's hold-OK menu (*Edit*, *Rename*, *Delete*) gains a fourth row while Kids Mode is off:
*Add to Kids Mode* or *Remove from Kids Mode*, through the same `quaver_kids_target_*` as a sound's. The wording is the
player's existing one, rather than "Allow in Kids Mode". With all mixes allowed, removing one turns "all" off and
allows each other saved mix by name, as for sounds.

**The question** before Kids Mode turns on says *Sounds: N, Mixes: N* (*all* for either). It counts the saved mixes
that are allowed, so a deleted one isn't counted.

| | Kids Home, a mix playing | Sounds | A mix at bedtime | Turn on? | Hold OK on a mix (Kids Mode off) |
|---|---|---|---|---|---|
| Dark | ![](screenshots/kids-mixes/dark-kids-home.png) | ![](screenshots/kids-mixes/dark-kids-sounds.png) | ![](screenshots/kids-mixes/dark-kids-mix-bedtime.png) | ![](screenshots/kids-mixes/dark-kids-confirm.png) | ![](screenshots/kids-mixes/dark-quick-add.png) |
| Light | ![](screenshots/kids-mixes/light-kids-home.png) | ![](screenshots/kids-mixes/light-kids-sounds.png) | ![](screenshots/kids-mixes/light-kids-mix-bedtime.png) | ![](screenshots/kids-mixes/light-kids-confirm.png) | ![](screenshots/kids-mixes/light-quick-add.png) |

**Checked in the simulator.** The card had three mixes and kids.cfg written by the companion: *allow mix Rainy Cabin*,
a bedtime around now, and no sounds allowed.
- **Quick add.** *Add to Kids Mode* on *Night Train* wrote `+ allow mix Night Train`. The question then said *Sounds: 0,
  Mixes: 2*.
- **Kids Home.** It showed *Sounds*, which listed only the two allowed mixes. Hold OK did nothing.
- **Bedtime.** Both mixes played during bedtime and kept playing. NEXT didn't pick a sound, and the wheel moved only the
  volume. The same key picks *Rain* for a grown-up.
- **Daily limit.** With the limit used up, a mix played and the used time stayed the same.
- **Deleted mix.** After *Night Train* was deleted, the question said *Mixes: 1* and the list had only *Rainy Cabin*.
- **Companion tests:** `TestMixNames`, `TestMixesAvailableAndCfg`, `TestMixesEdits`, `TestMixesOnTheCard`,
  `TestKidsMixesTravel`, `TestKidsMixesCommand` and `TestKidsMixes` (the terminal UI).

## Controls: power button double-press (B1-T92)

The ask: *"Is it possible for double click of the power button to be a custom action? Default it to show Bluetooth
settings, but have it configurable in Behaviour."* *Settings → Behaviour → Power & battery → Power Button
Double-Press*, after *Power Button*: Bluetooth Settings (default), Turn Bluetooth On/Off, Play/Pause, Sleep Timer,
Pomodoro, Sounds, Home, Nothing. Built without Bluetooth, the two Bluetooth choices aren't compiled in and Nothing
is the default (`enum quaver_power_double` and the setting's value list have an `#ifdef QUAVER_BLUETOOTH` each; the
config file has words, so a card moves between builds; a Bluetooth word on a plain build is ignored and the default
stays).

- **What a double press is.** POWER's short-press release (`ACTION_STD_KEYLOCK`, as the Power Button uses) opens a
  window of `QUAVER_POWER_DOUBLE_WINDOW`, 0.35 s; POWER going down again inside it makes the second press, and its
  release is the double press. Measured to the second press going down, so a slow release of the second press still
  counts. A hold on the second press (`BUTTON_REPEAT`) is a hold: nothing of the double press happens.
- **The single press waits only when it must.** A first press that would act (turn the screen off, lock it) waits
  out the window: it is eaten, a tick task posts `BUTTON_NONE` as the window ends so `get_action()` comes back, and
  `quaver_power_replay()` runs the same press through `do_softlock()`, so *Lock Buttons*, *Turn Off Screen* and
  *Screen Off and Lock* are exactly as before, just 0.35 s later. A first press that only lights or unlocks the
  screen goes at once (there's nothing a double press would want to undo), and a quick second press after it still
  makes a double press: two presses from a dark, locked player open Bluetooth. With *Nothing*, nothing waits.
- **Where it runs.** `apps/action.c` only sees the presses. *Home* is done there: the next `get_action()` returns
  what hold MENU maps to in the caller's context (`ACTION_STD_MENU` in lists, `ACTION_WPS_MENU` on Now Playing), so
  every screen goes Home its own way, as with the button. The rest are queued (`quaver_power_double_request()`) for
  the action update in `apps/quaver.c`, the UI thread at the next `get_action()`, like the Pomodoro's way back
  (PT-T02): Play/Pause and Bluetooth on/off at once; a screen opens over a list that waits for a button (a menu,
  the Library, Home, Settings, Sounds) or Now Playing (Sounds' too), not over a plugin, the USB screen, a picker, a
  yes/no or the keyboard (the request is dropped after a second). The screen under it is redrawn after. A screen it
  opened going Home (hold MENU) has the screen under it go Home (hold MENU again); hold BACK has a list under it go
  to Now Playing. Not over a screen it opened itself.
- **Play/Pause doesn't draw Now Playing (B-T18).** `double_play_pause()` calls `pause_action(false)` and
  `unpause_action(false)`, as B-T17 does for the AirPods' and AVRCP's. With `true`, `wps_do_action()` refreshed the
  WPS skin whenever the activity was the WPS's, which it stays under the Pomodoro screen opened over the player (its
  30 s return). That drew Now Playing into the frame buffer under the timer. `redraw_under()` cleared it before it
  reached the screen, so in the simulator nothing showed (a 60 fps recording has no frame of it), but the drawing went
  on all the same. Now only the open screen draws: `redraw_under()` has it draw all of itself, Now Playing included
  when that's the open screen.
  - **Pomodoro's status bar.** The Pomodoro screen turns the status bar off and keeps its pixels, so after
    `redraw_under()`'s clear its top row stayed empty, with no clock or battery, until the screen was left. Its
    `ACTION_REDRAW` now draws the header again (`header_again(false)`) along with the rest.
  - **The other callers.** `pause_action(true)` and `unpause_action(true)` outside the WPS were only in
    `quaver_bt_aap.c` and `quaver_bt_avrcp.c`, which B-T17 (#253) fixes. No other `apps/quaver*.c` calls them.
  - **Tested in the simulator**, a plain build with *Play/Pause*. Two presses on each of these screens redraw only that
    screen, status bar included, and pause or play: Pomodoro opened from Home, Pomodoro over Now Playing, Pomodoro over
    Home, Sounds, Settings and Now Playing. Each screen was recorded at 60 fps through the double press: no frame shows
    another screen. The play state was checked on Now Playing afterwards (the time held still when paused, then ran
    again).

| | Pomodoro from Home | Pomodoro over the player |
|---|---|---|
| Before (no status bar) | ![](screenshots/power-double-redraw/before-pomodoro-from-home.png) | ![](screenshots/power-double-redraw/before-pomodoro-over-player.png) |
| After | ![](screenshots/power-double-redraw/after-pomodoro-from-home.png) | ![](screenshots/power-double-redraw/after-pomodoro-over-player.png) |

| After: over the player, then BACK (paused) | Sounds | Settings | On Now Playing (paused) |
|---|---|---|---|
| ![](screenshots/power-double-redraw/after-over-player-paused.png) | ![](screenshots/power-double-redraw/after-sounds.png) | ![](screenshots/power-double-redraw/after-settings.png) | ![](screenshots/power-double-redraw/after-now-playing-paused.png) |

- **Kids Mode.** Only Play/Pause is honoured (`quaver_power_double_action()` is Nothing otherwise, so the single
  press doesn't wait either). With nothing playing, Play/Pause plays what played last, through `playlist_start()`
  and so Kids Mode's own check.
- **Hold POWER** (power off; on Now Playing, stop first) is the button driver's and the keymap's, unchanged.
- **Companion:** `power-double-press` (`power button double press`), *Behaviour › Power & battery*, after *Power
  Button*, on the terminal UI's Player settings too. `stock_gen.go` regenerated from a Bluetooth build.

Tested in the simulator (a Bluetooth build, and a plain one for the menu without Bluetooth):

- Two quick presses on Home, in *Music*, on Sounds' Now Playing and on the music Now Playing open the chosen screen;
  BACK comes back to the same screen, drawn again; hold MENU in the Sleep Timer picker goes Home.
- One press: the screen stays lit for about 0.4 s, then goes off (measured from the window's brightness). With
  *Nothing*: it starts going off at once. Two presses 0.5 s apart: two single presses.
- Screen off and locked, two presses: the screen comes on and Bluetooth opens.
- Turn Bluetooth On/Off: *Bluetooth: On*, then *Off*, alternately. Play/Pause: plays the last sound with nothing
  playing, then pauses and plays.
- Home from two levels down in *Music*: Home.
- Hold POWER on Now Playing: the song stops and nothing opens; on Home the player turns off.
- Kids Mode with Sounds set: two presses open nothing, and a single press acts at once. With Play/Pause: pauses and
  plays the kids' sound on its Now Playing.
- Companion: `TestPowerDoublePress`, the Behaviour order test, and the terminal UI's Player settings test.

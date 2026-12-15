# Changes to upstream Rockbox files

Quaver is upstream Rockbox (branch `new-rockbox`) plus the changes below. Every edit to an upstream file is marked
with a `quaver:` comment, and almost all of them sit behind `#ifdef QUAVER`. `QUAVER` is defined only in
`firmware/export/config/erosqnative.h`, so every other target builds exactly as upstream. To find them all:

```sh
git grep -n "quaver:" -- apps firmware tools wps
```

To rebase onto a newer upstream, rebase `feature/v1` and resolve conflicts at these markers. Most hunks are small and
self-contained.

## New files (no upstream conflict possible)

| File | What |
|------|------|
| `tools/quaver-orbit-rings.py` (USA-T10) | Orbit's hint under the selected item: *OK to change* / *OK to like* / *OK to unlike* in the Now Playing menu, *OK to open* elsewhere (`HINT`); `wps/quaver-orbit-*.sbs` regenerated |
| `apps/quaver.h`, `apps/quaver.c` | `QV(upstream, quaver)` default macro, palette, root menu order, scan paths, default shortcuts, Appearance logic, the sleep timer at boot (the rest is in `quaver_sleep.c`, B1-T26), fast-spin jump letter, `quaver_setting_screen()` (a stock setting under a plainer name), EQ presets (`quaver_eq_apply_preset()`) |
| `apps/quaver_nowplaying.c` | The Now Playing menu (USA-T10): `quaver_now_playing_menu()`, the playlist writers (`quaver_playlist_has()`, `_add()`, `_remove()`) and the hold-MENU request (`quaver_home_request()`, `_take()`). UTL-T30: `quaver_liked()`, the cached liked state behind the skins' `%Qf`. B1-T26: Sleep Timer opens the picker (it stepped +15 min per OK) |
| `apps/quaver_usb.c` | The themed USB screen and the sync status block (UTL-T13, UTL-T17). UTL-T27: while a sync is planning, syncing or paused (until its block goes stale, 30 s without a new seq), or the host has written in the last 30 s (a firmware install, a Finder copy), each 500 ms tick calls stock's `backlight_on()`, so the screen stays on. Not after the host ejects the card, or once the sync is done or failed; no backlight setting changes |
| `apps/quaver_sleep.c` | The Sleep Timer (B1-T26): the picker (`quaver_sleep_picker()`), drawn in C in the theme's colours and accent. B1-T29: full screen under the status bar, Orbit's volume ring in Orbit and Line's 20-segment bar in Line; B1-T31: loads no font when it opens (a `font_load()` while playing shrank the audio buffer, which stops and restarts playback). It uses only the theme's own skin fonts, already in memory, found by path; its ladder (Off, 30s … 12h), the setting's formatter and callback (`quaver_sleep_format()`, `quaver_sleep_changed()`, moved from `quaver.c`) and `quaver_sleep_value()` |
| `apps/quaver_list.c` | Line's lists (B1-T33): the jump buttons (`quaver_list_wheel()`, `quaver_list_action()`, `quaver_list_reset()`, `quaver_list_drawing()`, `quaver_list_jump()` behind `%Qj`) and the track-number split behind `%Qn` / `%Qm` (`quaver_list_split()`) |
| `apps/quaver_boot.c` | The boot screen (B1-T25): the Quaver logo in the theme's colours and accent, the version, *Built with Rockbox*. INIT_ATTR |
| `tools/quaver-boot-logo.py`, `apps/bitmaps/native/quaverlogo.204x50x16.bmp` | The boot logo's mask (B1-T25): red is the mark, green the wordmark (Inter Display SemiBold) |
| `apps/quaver-tagnavi.config` | Quaver database views, installed as `/.rockbox/tagnavi.config` |
| `tools/quaver-version.txt` | Version written into `.rockbox/quaver.version` |
| `tools/quaver-*.sh`, `tools/quaver-testmedia.py` | Font, icon, skin, bitmap, screenshot, test-media and release scripts |
| `fonts/*Inter*.fnt`, `fonts/Inter-OFL.txt` | Inter fonts (SIL OFL 1.1), including Inter Display for Orbit (UTL-T03) |
| `fonts/14-JetBrainsMono-Medium.fnt`, `fonts/JetBrainsMono-OFL.txt` | JetBrains Mono (SIL OFL 1.1), Orbit theme (UTL-T03) |
| `icons/quaver_*.16x16.bmp` | Monochrome icon strips (from public-domain Tango) |
| `wps/quaver-{light,dark}.320x240x16.{wps,sbs}`, `wps/quaver-{light,dark}/` | The two themes |
| `docs/quaver/*` | These docs |

## Edited upstream files

| File | Phase | Change |
|------|-------|--------|
| `firmware/export/config/erosqnative.h` | 1 | `#define QUAVER` |
| `apps/SOURCES` | 1 | Build `quaver.c` when `QUAVER` |
| `apps/settings_list.c` | 1 | Default theme (Quaver Light, from UTL-T01 Line Dark; Inter, Quaver icons, palette, no backdrop); solid selector bar; runtime data, database auto-update and `play log` on; scan paths `/Music:/Playlists` |
| `apps/settings_list.c` | 2 | Scrollbar off by default |
| `apps/settings_list.c` | 3 | `appearance`, `appearance light from`, `appearance dark from` settings with an `HH:MM` formatter |
| `apps/settings.h` | 3 | `quaver_appearance`, `quaver_light_from`, `quaver_dark_from` in `user_settings` |
| `apps/settings_list.c` | UTL-T01 | Compiled theme defaults are now **Line Dark** (`quaver-line-dark`, `QUAVER_DARK_*`, Line icons). New `appearance theme` setting (line/orbit/tiles, default line). `appearance` defaults to **dark** and is labelled *Mode*. |
| `apps/settings.h` | UTL-T01 | `quaver_theme` in `user_settings` |
| `apps/menus/main_menu.c` | UTL-T01 | *Settings → Appearance* is now a menu on every target: Theme, Mode (+ Light from / Dark from with an RTC) |
| `apps/menus/main_menu.c` | UTL-T05 | *Jump Letter* (`quaver_jump_letter`) as the last *Settings → Appearance* item |
| `apps/lang/english.lang` | UTL-T01 | `LANG_QUAVER_THEME`, `_THEME_LINE`, `_THEME_ORBIT`, `_THEME_TILES`, `LANG_QUAVER_MODE` (appended, `*: none` for other targets) |
| `wps/WPSLIST` | UTL-T01 | Six `quaver-<style>-<mode>` entries replace `quaver-light`/`quaver-dark`. Orbit and Tiles reuse the Line skins and icons for now. |
| `apps/keymaps/keymap-erosq.c` | UTL-T05 | Hold OK (PLAY\|REPEAT) → `ACTION_STD_QUICKSCREEN` in lists, the tree and menus (was the list/tree hotkey, off by default); the wheel on Now Playing → `ACTION_WPS_VOLUP`/`VOLDOWN` (was `ACTION_WPS_HOTKEY`, View Playlist). Hold BACK → Now Playing was already mapped. |
| `apps/gui/list.c` | UTL-T05 | Two hooks for the fast-spin jump letter: `quaver_jump_letter_step()` after each wheel step, `quaver_jump_letter_timeout()` in `list_do_action_timeout()` (wakes the list loop to hide it). The logic and drawing are in `apps/quaver.c`. |
| `apps/settings_list.c` | UTL-T05 | `jump letter` (on) and `quaver sleep timer` (0–120 min, starts/stops the sleep timer) settings; Quickscreen defaults top = sleep timer, bottom = EQ on/off (left Shuffle and right Repeat are upstream's) |
| `apps/settings.h` | UTL-T05 | `quaver_jump_letter`, `quaver_sleep` in `user_settings` |
| `apps/lang/english.lang` | UTL-T05 | `LANG_QUAVER_JUMP_LETTER` (appended, `*: none` for other targets) |
| `apps/root_menu.c` | 1 | Title "Quaver"; default root menu order `QUAVER_ROOT_MENU`; root screens reachable from Settings → Advanced |
| `apps/root_menu.c` | 2 | Database entry titled "Music" (USA-T01: "Library") |
| `apps/menus/main_menu.c` | 1 | Settings → Advanced (Files, Plugins, System, Recent Bookmarks, upstream Settings list) |
| `apps/menus/main_menu.c` | 3 | Settings → Appearance as the first Settings item |
| `apps/shortcuts.c` | 1 | Write default shortcuts on first boot |
| `apps/main.c` | 3 | `quaver_init()` (Auto appearance check) in both init paths |
| `apps/lang/english.lang` | 3 | `LANG_QUAVER_APPEARANCE`, `_LIGHT`, `_DARK`, `_LIGHT_FROM`, `_DARK_FROM` (appended, `*: none` for other targets) |
| `apps/tagtree.c` | 1 | `mtime` usable in tagnavi formats and clauses (Recently Added) |
| `apps/tagtree.c` | 2 | **Bug fix:** `%strip` skipped the special rows' offset and crashed on levels with `[All tracks]` (their names are language ids). Upstream candidate. |
| `apps/tagcache.c` | 2 | **Bug fix:** on filtered searches, `get_next()` overwrote the matching track's index with the unique-tag entry's index. That made numeric tags in formats read -2 on album and artist levels, which broke "Album (Year)" and Recently Added sorting. Upstream candidate. |
| `apps/gui/usb_screen.c` | 2 | Themed "Connected / Syncing from your computer" text instead of the USB logo |
| `apps/gui/skin_engine/skin_tokens.c` | UTL-T09 | **Bug fix:** `%px`, `%?px`, `%if(%px,…)` and the playlist percentage (`%pX`) computed `limit * elapsed_ms / length` in an `unsigned long`, which wraps on 32-bit players. At limit 1000 that's 71.6 minutes into a track, for a 200-way `%?px` 5.96 hours, and for the plain percentage 11.9 hours. Progress-driven skins then showed garbage (Orbit's ring broke) late in long tracks. The 64-bit simulator never showed it. Now computed in 64 bits (`scale_ms()`). Upstream candidate. |
| `lib/skin_parser/tag_table.h`, `lib/skin_parser/tag_table.c` | UTL-T30 | `%Qf`, the playing song is in Favourites (`SKIN_TOKEN_QUAVER_LIKED`): one enum value, last so stock token numbers don't move, and one `TAG()` row. Not behind `QUAVER`: the tag table doesn't include `config.h` (checkwps and the theme editor build it without a target), so every target knows the name; only erosq gives it a value |
| `apps/gui/skin_engine/skin_tokens.c` | UTL-T30 | `SKIN_TOKEN_QUAVER_LIKED` returns `quaver_liked()` for the playing song (`apps/quaver_nowplaying.c`: read from Favourites once per song, updated by the Now Playing menu's Like, forgotten after USB). Orbit's Now Playing shows it as a heart |
| `lib/skin_parser/tag_table.h`, `lib/skin_parser/tag_table.c` | B1-T27 | `%Qs`, the sleep timer's time left (`SKIN_TOKEN_QUAVER_SLEEP_LEFT`): one enum value after `SKIN_TOKEN_QUAVER_LIKED` (last, so stock token numbers don't move) and one `TAG()` row. Not behind `QUAVER`, as `%Qf` |
| `apps/gui/skin_engine/skin_tokens.c` | B1-T27 | `SKIN_TOKEN_QUAVER_SLEEP_LEFT` returns `quaver_sleep_left()` (`apps/quaver.c`: stock `get_sleep_timer()` formatted as *1h 15min* / *5min* / *45s*, NULL when off), under `#ifdef QUAVER`. The sleep timer itself isn't changed |
| `tools/buildzip.pl` | 1 | Install `quaver-tagnavi.config` as `tagnavi.config`; write `.rockbox/quaver.version` (`QUAVER_VERSION` or `tools/quaver-version.txt`, plus the git short hash) |
| `tools/buildzip.pl` | 2 | Also install `*.version` files |
| `tools/buildzip.pl` | UTL-T05 | In the Quaver block, also copy `fonts/48-Inter-SemiBold-Caps.fnt` (the jump letter's font, which no theme names) to `.rockbox/fonts/`, so `make zip` and `make install` include it |
| `tools/buildzip.pl` | 10 | Match the model name with `=~ /erosqnative/` (the `-m` value arrives quoted, so `eq` never matched) |
| `wps/wpsbuild.pl` | 1 | Copy a theme's prebuilt `.fnt` (the anti-aliased Inter files) as is, instead of converting a `.bdf` |
| `wps/WPSLIST` | 2 | `quaver-light` and `quaver-dark` theme entries (320×240 only) |
| `apps/root_menu.c` | USA-T01 | Home = Player / Library / Settings (`QUAVER_ROOT_MENU`); the root items are named "Player" and "Library"; Player with nothing to resume opens the Library (no "Nothing to resume" splash or replay prompt); `GO_TO_SHORTCUTMENU` passes through Settings menus |
| `apps/settings_list.c` | USA-T01 | `start in screen` defaults to `wps` (Resume Playback), so a power cycle resumes in Now Playing |
| `apps/tagtree.c` | USA-T01 | Two tagnavi row kinds for the Library: `%playlists` (the playlist catalogue) and `%playlist "<path>"` (one playlist, hidden while the file is missing). They load as root rows with custom actions `QUAVER_CUSTOMACTION_PLAYLISTS`/`_PLAYLIST`; `quaver_tagtree_open()` opens them |
| `apps/tree.c` | USA-T01 | OK on those rows calls `quaver_tagtree_open()` inside the database browser (so BACK returns to the same Library row); no context menu on them |
| `apps/menus/main_menu.c` | USA-T02 | Settings = Appearance / Behaviour / Sound / About / Advanced. Appearance: Light / Dark, Light from / Dark from (only while Scheduled), a hidden Colours placeholder, Theme. Behaviour: Resume on Power On (`start in screen` wps/root), Screen Brightness, Screen Timeout, Auto Power Off, Sleep Timer, Date & Time, Jump Letter. About screen. Advanced: the stock Settings menu (the `!QUAVER` `main_menu_`), then Files, Plugins, Recent Bookmarks, Shortcuts (opened in place) and System. Upstream's menu is unchanged without `QUAVER` |
| `apps/menus/sound_menu.c` | USA-T02 | `quaver_sound_menu` (Volume Limit, EQ Preset, Balance, ReplayGain, Crossfade). The stock volume-limit screen is split out of `volume_limit_callback()` into `volume_limit_screen(title)`, same behaviour |
| `apps/menus/exported_menus.h` | USA-T02 | Declares `quaver_sound_menu` |
| `apps/settings_list.c` | USA-T02 | `appearance` shows `auto` as *Scheduled*; new `quaver eq preset` (flat/bass/treble/vocal/custom) |
| `apps/settings.h` | USA-T02 | `quaver_eq_preset` in `user_settings` |
| `apps/lang/english.lang` | USA-T02 | `LANG_QUAVER_MODE` reads "Light / Dark"; appended `LANG_QUAVER_SCHEDULED`, `_COLOURS`, `_BEHAVIOUR`, `_SOUND`, `_ABOUT`, `_ADVANCED`, `_RESUME_ON_POWER_ON`, `_SCREEN_BRIGHTNESS`, `_SCREEN_TIMEOUT`, `_AUTO_POWER_OFF`, `_DATE_TIME`, `_VOLUME_LIMIT`, `_EQ_PRESET`, `_EQ_FLAT`, `_EQ_VOCAL`, `_EQ_CUSTOM`, `_REPLAYGAIN`, `_CROSSFADE`, `_STORAGE`, `_USED_FREE`, `_MODEL` (`*: none` for other targets) |
| `apps/main.c` | USA-T05 | `quaver_pending_settings()` at the end of both `init()` paths, after the skins: settings queued by the companion |
| `apps/gui/usb_screen.c` | USA-T05 | `quaver_pending_settings_after_usb()` at the end of `gui_usb_screen_run()` (not after an early USB), so the queued settings apply at the next UI action |
| `apps/gui/list.c` | USA-T06 | `gui_synclist_draw()`: after a theme change (the list is dirty), sets the status bar's list title again. `toggle_theme()` clears it on a theme reload, and a skinned list (`skinlist_draw()`) never sets it again on a draw, where `list_draw()` does. Fixes the title missing after the Scheduled switch or a settings import while a list is open |
| `apps/settings_list.c`, `apps/settings.h` | USA-T03 | `appearance accent` setting (`quaver_accent`: original, red, amber, green, violet, pink; default original), which reloads the theme like `appearance theme` |
| `apps/menus/main_menu.c` | USA-T03 | *Settings → Appearance → Colours* opens `quaver_colours_screen()` (it was a hidden placeholder) |
| `apps/lang/english.lang` | USA-T03 | `LANG_QUAVER_COLOURS` is now used; appended `LANG_QUAVER_ACCENT_ORIGINAL`, `_RED`, `_AMBER`, `_GREEN`, `_VIOLET`, `_PINK` (`*: none` for other targets) |
| `wps/wpsbuild.pl` | USA-T03 | `copywps()` doesn't copy a skin bitmap given by absolute path: an accent variant loads the bitmaps it shares with its base theme from `/.rockbox/wps/<base>/`, which the base theme ships |
| `apps/root_menu.c` | USA-T07 | `get_selection()` looks only at the Home items that are filled in (`MENU_GET_COUNT`): BACK to Home from any screen that isn't on Home (the Playlists screen, Files, Plugins, …) read the empty `root_menu__[]` slots and crashed. `wps_from`: BACK on Now Playing (`GO_TO_PREVIOUS_BROWSER`) returns to the screen it was opened from (Home, a browser, Settings), not the last browser used. `quaver_open_root_screen()` runs Files, Plugins, Recent Bookmarks and System inside *Settings → Advanced*, and a plugin chosen there, then opens the screen again |
| `apps/menus/main_menu.c` | USA-T07 | *Advanced → Files*, *Plugins*, *Recent Bookmarks* and *System* open in place (`quaver_open_root_screen()`), so BACK at their top returns to *Advanced* |
| `apps/gui/option_select.c` | USA-T07 | Hold BACK (`ACTION_TREE_WPS`) in a value list cancels like BACK and asks the menu for Now Playing (`quaver_hold_back_request()`) |
| `apps/menu.c` | USA-T07 | `do_menu()` turns a pending hold-BACK request into `ACTION_TREE_WPS` (Now Playing). A value list's or info screen's hold doesn't reach the menu, which waits for the button release |
| `apps/gui/list.c` | USA-T07 | `simplelist_show_list()`: hold BACK also asks the menu for Now Playing (*About*, *Rockbox Info*), where callers treated it as BACK |
| `apps/gui/wps.c` | USA-T07 | `gui_wps_show()` drops a pending hold-BACK request |
| `apps/action.c` | USA-T08 | `quaver_scroll_direction()` after `button_flip_horizontally()`: with Natural scrolling, swaps `BUTTON_SCROLL_BACK` and `BUTTON_SCROLL_FWD` in `CONTEXT_STD`, `_TREE`, `_LIST` and `_MAINMENU` (lists, menus, value lists). Other contexts (Now Playing volume, Quickscreen, keyboard, plugins' own) are unchanged |
| `apps/settings_list.c`, `apps/settings.h` | USA-T08 | `scrolling` setting (`quaver_scrolling`): `theme` (default, follows the theme), `natural`, `standard` |
| `apps/menus/main_menu.c` | USA-T08 | *Settings → Behaviour → Scrolling* (`quaver_scrolling_screen()`, Natural / Standard), before *Jump Letter* |
| `apps/lang/english.lang` | USA-T08 | Appended `LANG_QUAVER_SCROLLING`, `LANG_QUAVER_SCROLL_NATURAL`, `LANG_QUAVER_SCROLL_STANDARD` (`*: none` for other targets) |
| `apps/action.c` | USA-T09 | Power button (`quaver_power_button()`, called first in `do_softlock()`): a short press of POWER (`ACTION_STD_KEYLOCK`) does what `power button` says. *Lock* is the stock keylock. *Screen off* turns the backlight off. *Screen off and lock* turns it off, holds it off (`backlight_on_ignore(true, 0)`, the first-keypress filter off) and locks the buttons. While locked, `BUTTON_VOL_UP`/`DOWN` call `adjust_volume()` in every context, and the raw POWER release unlocks it, as some contexts don't map `ACTION_STD_KEYLOCK`. `do_backlight()` (selective backlight) leaves it off. `quaver_power_wake()` unlocks it from outside |
| `apps/action.c` | UTL-T25 | First press when the screen is off (`quaver_wake_only()`, in the power-button `QUAVER` block, called in `get_action_worker()` before `do_softlock()`): a press made while the screen was off (`quaver_screen_was_off()`) gives `ACTION_NONE`, with its repeats and release, in every context but `CONTEXT_WPS` and the USB HID ones. Not the volume buttons, POWER, the stock keylock or *Screen Off and Lock*. One wheel tick (no release). Stock's *First Keypress Enables Backlight Only* (`button.c`, every screen) is unchanged and still off by default. |
| `apps/misc.c` | USA-T09 | `default_event_handler_ex()`: `SYS_USB_CONNECTED`, `SYS_POWEROFF` and `SYS_REBOOT` call `quaver_power_wake()`, so the USB screen and the shutdown message show (sleep timer, auto power off, hold POWER, low battery) |
| `apps/settings_list.c`, `apps/settings.h` | USA-T09 | `power button` setting (`quaver_power_button`: lock, screen off, screen off and lock; default screen off and lock) |
| `apps/menus/main_menu.c` | USA-T09 | *Settings → Behaviour → Power Button*, after *Jump Letter* |
| `apps/lang/english.lang` | USA-T09 | Appended `LANG_QUAVER_POWER_BUTTON`, `_POWER_LOCK`, `_POWER_SCREEN_OFF`, `_POWER_SCREEN_OFF_LOCK` (`*: none` for other targets) |
| `apps/SOURCES` | USA-T10 | Build `quaver_nowplaying.c` when `QUAVER` |
| `apps/gui/quickscreen.c` | USA-T10 | `quickscreen_show()` opens the Now Playing menu (`quaver_now_playing_menu()`) instead of the Quickscreen, so every caller opens the menu |
| `apps/keymaps/keymap-erosq.c` | USA-T10 | Standard context: MENU (`MENU\|REL`) → `ACTION_STD_QUICKSCREEN` (the Now Playing menu), hold MENU → `ACTION_STD_MENU` (Home), hold OK → `ACTION_STD_CONTEXT` (was MENU the main menu, hold MENU the context menu, hold OK the hotkey). The list and tree contexts drop their hold-OK Quickscreen and MENU entries for these. Now Playing: MENU → `ACTION_WPS_QUICKSCREEN`, hold MENU → `ACTION_WPS_MENU` (was MENU Home, hold MENU the context menu); hold OK stays `ACTION_WPS_QUICKSCREEN` |
| `apps/root_menu.c` | USA-T10 | `GO_TO_PREVIOUS` from Home's menu (hold MENU, `ACTION_STD_MENU`) stays at Home |
| `apps/tree.c` | USA-T10 | After `quickscreen_show()`: a hold-MENU request (`quaver_home_take()`) goes Home, a hold-BACK request Now Playing |
| `apps/gui/wps.c` | USA-T10 | After `quickscreen_show()`: a hold-MENU request goes Home; a hold-BACK request is dropped (already on Now Playing) |
| `apps/menu.c` | USA-T10 | `do_menu()` turns a pending hold-MENU request (`quaver_home_take()`) into `ACTION_STD_MENU` (Home) and a pending MENU request from a value list (`quaver_np_menu_take()`) into `ACTION_STD_QUICKSCREEN` (the Now Playing menu), next to the hold-BACK one |
| `apps/gui/option_select.c` | USA-T10 | MENU (`ACTION_STD_QUICKSCREEN`) cancels a value list like BACK, then asks the menu for the Now Playing menu (`quaver_np_menu_request()`); hold MENU (`ACTION_STD_MENU`, already a cancel upstream) also asks it for Home (`quaver_home_request()`) |
| `apps/gui/list.c` | USA-T10 | `simplelist_show_list()`: MENU (`ACTION_STD_QUICKSCREEN`) opens the Now Playing menu and shows the list again; hold MENU (`ACTION_STD_MENU`) closes it like BACK with a hold-MENU request. Hold MENU / hold BACK inside the menu close the list with their request |
| `apps/lang/english.lang` | USA-T10 | Appended `LANG_QUAVER_LIKE`, `_LIKED`, `_UNLIKED`, `_ADD_TO_PLAYLIST`, `_NEW_PLAYLIST`, `_ADDED_TO`, `_ALREADY_IN`, `_PLAYING_NEXT`, and the Tiles words `_SLEEP_SHORT`, `_ADD_TO_LIST`, `_NEW_PLAYLIST_SHORT` (`*: none` for other targets) |
| `apps/gui/usb_screen.c` | UTL-T13 | The main screen's USB screen is `quaver_usb_screen_draw()` (the themed USB screen with sync status, replacing the release-2 text). `quaver_usb_screen_enter()` before `font_disable_all()` and the USB acknowledge (finds the status block's sector, loads and caches the fonts); `quaver_usb_screen_tick()` every 500 ms in `handle_usb_events()`; `quaver_usb_screen_leave()` right after `handle_usb_events()` returns (unloads the fonts before the settings and playlist reload, resets the block) |
| `firmware/usbstack/usb_storage.c` | UTL-T13 | Counts the host's successful SCSI writes in `quaver_usb_msc_writes` (in `QUAVER` blocks), for the USB screen's *Transferring* |
| `firmware/usbstack/usb_storage.c` | UTL-T17 | `quaver_usb_msc_ejected()` (a `QUAVER` block): true once the host has ejected every drive (SCSI START STOP UNIT with eject, the `ejected[]` it already keeps). The USB screen says *Safe to unplug* then |
| `firmware/core_alloc.c`, `firmware/include/core_alloc.h` | UTL-T14 | `core_snapshot()`: a read-only walk of the core allocator (sizes, free, handle table and the gap before it, each block's handle and movable/shrinkable/locked/pinned flags), for the report below. No allocation, no yield |
| `apps/playlist.c` | UTL-T14 | "playlist_resume(): OOM" after a sync: if its allocation fails, it appends the time since USB unplug (`SYS_EVENT_USB_EXTRACTED`), the heap before and after, USB, dircache and tagcache state and the block list to `/.rockbox/quaver-oom.txt`; the splash stays. (Its wait for a database commit was removed in UTL-T21) |
| `firmware/usbstack/usb_core.c` | UTL-T16 | A USB serial number for SD targets (in `QUAVER` blocks): upstream gives them none (`iSerialNumber = 0`), so macOS asked "Allow accessory to connect?" again on most connections. The serial is the card's CID, 32 hex digits (all zeros without a card), and its first character, upstream the set of enabled interfaces, is always `0`, so charging-only, mass storage and HID or USB audio on or off all show the same serial |
| `apps/SOURCES` | UTL-T13 | Build `quaver_usb.c` when `QUAVER` |
| `apps/lang/english.lang` | UTL-T13 | Appended `LANG_QUAVER_USB_CONNECTED`, `_PLUGGED`, `_TRANSFERRING`, `_SYNCING`, `_PLANNING`, `_FILES`, `_PAUSED`, `_DONE`, `_SAFE`, `_ERROR` (`*: none` for other targets) |
| `apps/playlist_viewer.c` | UTL-T15 | OK on a song of the current playlist plays it and, while the Now Playing menu's *Playing Next* has the viewer open (`quaver_np_viewer_open`), closes the viewer with `PLAYLIST_VIEWER_OK`, as hold BACK does. Opened from anywhere else the viewer stays open, as upstream |
| `apps/keymaps/keymap-erosq.c` | UTL-T15 | *Set Time/Date* (`button_context_settings_time`): hold BACK (`BACK\|REPEAT`) → `ACTION_STD_CANCEL` too (only the release was mapped, and the release after a hold doesn't match) |
| `apps/menus/time_menu.c` | UTL-T15 | `timedate_set()`: a cancel with BACK still down (hold BACK) asks the menu for Now Playing (`quaver_hold_back_request()`) |
| `apps/menus/main_menu.c` | UTL-T15 | *Behaviour → Sleep Timer* syncs `quaver_sleep` with the timer when shown: Off once it's gone off or been cancelled (*Advanced*), the time left rounded up to 15 minutes if it was started there |
| `apps/lang/english.lang` | UTL-T15 | `LANG_QUAVER_USB_SAFE` is "Eject on your computer, then unplug" (was "Safe to unplug") |
| `apps/lang/english.lang` | UTL-T17 | Appended `LANG_QUAVER_USB_EJECTED` ("Ejected") and `LANG_QUAVER_USB_UNPLUG` ("Safe to unplug"), `*: none` for other targets |
| `apps/menu.c` | UTL-T15 | Hold OK on a setting: *Reset Setting*, *Add Current to Shortcuts* and *Add to Shortcuts* only (no "Set as … Quickscreen Item", nothing opens the Quickscreen); the shortcuts still take only what the Quickscreen took. Upstream's menu is kept under `#ifndef QUAVER` |
| `apps/gui/usb_screen.c` | UTL-T15 | `draw_usb_keypad_mode()` draws nothing: the USB HID keypad mode label ("Presentation", …) no longer covers the themed USB screen, at the start or after a mode switch |
| `apps/quaver.h`, `apps/quaver.c` | UTL-T18 | The playback loop guard: a whole pass (at least two) of tracks that end on their own almost at once (under 2 s, or a quarter of their length; `PLAYBACK_EVENT_TRACK_FINISH` with `TEF_AUTO_SKIP`) stops playback with a splash, instead of flicking between them forever with Repeat on |
| `apps/lang/english.lang` | UTL-T18 | Appended `LANG_QUAVER_SHORT_PLAYS`, `*: none` for other targets |
| `apps/tagcache.c`, `apps/tagcache.h` | UTL-T21 | **Stock again.** Quaver's database changes are reverted (phase 2's build of a missing database at boot, UTL-T14's `quaver_tagcache_holds_memory()`, UTL-T19/T20's rebuild of a broken database, commit progress splash, audio-buffer handling and `quaver-db.txt`). `tagcache.h` is upstream's; `tagcache.c` differs only by phase 2's `get_next()` fix above, which changes what a search reads, not what is built or written. A missing database is built with *Initialize Now*; with auto-update on (Quaver's default), each boot and USB unplug adds new files, as upstream |
| `apps/root_menu.c`, `apps/tagtree.c`, `apps/tree.c`, `apps/quaver.c` | UTL-T23 | **Stock Library wait.** UTL-T18's database handling is reverted: Library no longer opens without a usable database, the refused-search and Shuffle All hooks and `quaver_db_splash()` / `quaver_db_updating()` are gone (with `LANG_QUAVER_DB_UPDATING`), and Quaver code never calls `tagcache_rebuild()`. `GO_TO_DBBROWSER` (`browser()` in `root_menu.c`) is upstream's: *Database is not ready / Initialize now?* once, then progress until it's built. UTL-T18's playback loop guard stays |
| `apps/playlist.c` | UTL-T22 | `playlist_resume()` that can't allocate shows no "playlist_resume(): OOM" splash (upstream's stays under `#ifndef QUAVER`); `quaver_playlist_resume_oom()` says it ran out, for the caller to retry. A database commit holds all free memory until it ends, and after a sync one runs at power on or USB unplug, just as the player resumes. The UTL-T14 report is written only if a retry runs out too, though memory was free |
| `apps/quaver.h`, `apps/quaver.c` | UTL-T22 | `quaver_resume_wait()`: "Resuming… / BACK to browse meanwhile" while the resume waits for memory (it tries every 0.1 s once 64 KB is allocatable, then `playlist_resume_track()`); BACK leaves it, and `resume_tick()` (at `GUI_EVENT_ACTIONUPDATE`) finishes it in the background unless something else plays first. Given up after 10 minutes. Only `playlist_resume()` and stock allocator calls: no change to the database or its timing |
| `apps/root_menu.c` | UTL-T22 | `wpsscrn()`: a resume that ran out of memory waits in `quaver_resume_wait()`, then opens Now Playing (upstream: the OOM splash, then Quaver's Library fallback) |
| `apps/lang/english.lang` | UTL-T22 | Appended `LANG_QUAVER_RESUMING` ("Resuming…"), `LANG_QUAVER_RESUME_BROWSE` ("BACK to browse meanwhile"), `*: none` for other targets |
| `apps/quaver.h`, `apps/quaver.c` | UTL-T26 | `quaver_db_wait()`: while a database commit runs (stock `tagcache_get_commit_step() > 0`, or a `tagcache_search()` still refused for up to 1 s at either end of it), waits; past the first second it shows one steady stock *Committing database* (`LANG_TAGCACHE_INIT`) with a progress bar, redrawn only when the bar moves and never full, for at least 1.5 s (UTL-T28); returns false on BACK. Read-only: `tagcache_get_commit_step()`, `tagcache_is_usable()` and a probe `tagcache_search()`/`tagcache_search_finish()`; it never starts a scan or rebuild |
| `apps/root_menu.c` | UTL-T26 | `GO_TO_DBBROWSER`: upstream opens *Library* during the boot auto-update's commit (ready stays true), and then every row says *Database is not ready* until it ends. After upstream's own wait, a running commit is waited out in `quaver_db_wait()`; BACK returns Home |
| `apps/tagtree.c` | UTL-T26 | A search refused during a commit waits in `quaver_db_wait()` and is tried again, instead of upstream's 1 s *Database is not ready* splash: `tagtree_load()` (opening a row), `tagtree_insert_selection()` and `tagtree_entries_iterate()`. On BACK, upstream's handling follows (the splash, then the Library root) |
| `apps/quaver.h`, `apps/quaver.c` | UTL-T29 | `quaver_resume_wait()` (UTL-T22) uses `quaver_db_wait()`'s screen, now shared (`wait_screen_init()`, `_update()`, `_may_end()`): nothing for the first second, then one steady *Committing database* box with the commit's bar (or *Resuming…* if no commit holds the memory), drawn with `splash_progress()` only when the bar moves, up for at least 1.5 s, then Now Playing. UTL-T22 redrew `splashf()` "Resuming… / BACK to browse meanwhile" every 0.1 s; `splashf()` marks the screen dirty, so the status bar's next update cleared it, and it flashed with a blank frame about 5 times a second. `quaver_resume_pending()`: BACK left the wait. Read-only tagcache calls only (`tagcache_get_commit_step()`, `_max_commit_step()`) |
| `apps/root_menu.c` | UTL-T29 | `wpsscrn()`: BACK in the resume's wait returns to Home (`GO_TO_ROOT`); the resume finishes in the background |
| `apps/playlist.c` | UTL-T29 | `playlist_resume()`'s "Loading…" splash (`LANG_WAIT`) is skipped when it will run out of memory (under 1 KB allocatable, as while a commit holds it all) and for Quaver's retries: it marked the screen dirty, a blank frame before the wait, and a blip over Home after BACK |
| `apps/lang/english.lang` | UTL-T29 | Removed `LANG_QUAVER_RESUME_BROWSE` (UTL-T22), no longer shown |
| `apps/main.c` | B1-T25 | `show_logo_boot()`: under `#ifdef QUAVER` it calls `quaver_boot_show()`, and upstream's body (the Rockbox logo and "Ver. x") is kept under `#else`, unchanged; the simulator's 1 s pause stays for both. `quaver_boot_settings_loaded()` right after `settings_load()` in both `init()` paths (native and hosted), which redraws the boot screen in the user's theme. Nothing reordered |
| `apps/SOURCES` | B1-T25 | Build `quaver_boot.c` when `QUAVER` |
| `apps/bitmaps/native/SOURCES` | B1-T25 | `quaverlogo.204x50x16.bmp` when `QUAVER` (not the bootloader). `rockboxlogo` stays listed (`apps/recorder/icons.h` includes its header); nothing references it on erosqnative, so the linker drops it |
| `tools/bmp2rb.c` | B1-T25 | The id `quaverlogo` gets `INITDATA_ATTR`, as `rockboxlogo` does. Not behind `QUAVER` (a host tool), but no other target has a bitmap of that name, so their output is unchanged |
| `apps/settings_list.c`, `apps/settings.h` | B1-T26 | `quaver sleep timer` (`quaver_sleep`) is in seconds, 0–43200 in steps of 30 (was minutes, 0–120 in steps of 15), with Quaver's formatter ("1h 15min") and no `F_TIME_SETTING` |
| `apps/menus/main_menu.c` | B1-T26 | *Behaviour → Sleep Timer* opens the picker (`quaver_sleep_screen()`), a function item instead of the setting's value list; UTL-T15's sync callback is gone (the picker opens at the timer as it is) |
| `apps/SOURCES` | B1-T26 | Build `quaver_sleep.c` when `QUAVER` |
| `firmware/powermgmt.c`, `firmware/export/powermgmt.h` | B1-T26 | `quaver_set_sleep_timer_seconds()`, under `#ifdef QUAVER`: an exported wrapper that calls stock's `static set_sleep_timer()`, for the picker's 30s step. Purely additive: no existing line changes |
| `apps/settings_list.c` | B1-T30 | The Tiles theme is gone: `appearance theme` is line/orbit, default **orbit**. The compiled theme defaults are now **Orbit Dark** (`quaver-orbit-dark`, Orbit icons, `QUAVER_DARK_*` = Orbit Dark's colours). A `config.cfg` saying `tiles` falls back to the default |
| `apps/lang/english.lang` | B1-T30 | Removed `LANG_QUAVER_THEME_TILES` and the Tiles words `LANG_QUAVER_SLEEP_SHORT`, `_ADD_TO_LIST`, `_NEW_PLAYLIST_SHORT` (USA-T10) |
| `wps/WPSLIST` | B1-T30 | The Tiles entries (`quaver-tiles-<mode>` and their accent variants) removed: four `quaver-<style>-<mode>` themes |
| `apps/settings_list.c` | B1-T32 | `appearance theme` defaults to **line** again, and the compiled theme defaults are **Line Dark** (`quaver-line-dark`, Line icons, `QUAVER_DARK_*` = Line Dark's colours). `list wraparound` is Off on Quaver and shown as Off / On (`BOOL_SETTING` with `LANG_OFF`/`LANG_ON`, still saved as `off`/`on`); upstream's `OFFON_SETTING` (On) stays under `#else` |
| `apps/menus/main_menu.c` | B1-T32 | *Settings → Behaviour → List Wraparound* (stock `list_wraparound`), after *Scrolling* |
| `apps/SOURCES` | B1-T33 | Build `quaver_list.c` when `QUAVER` |
| `apps/gui/list.h` | B1-T33 | `struct gui_synclist`: three fields under `#ifdef QUAVER` (`quaver_jump`, `quaver_travel`, `quaver_step_tick`) for Line's jump buttons |
| `apps/gui/list.c` | B1-T33 | Line's jump buttons, all under `#ifdef QUAVER`, logic in `apps/quaver_list.c`: `gui_synclist_do_button()` asks `quaver_list_action()` first (OK on a button) and `quaver_list_wheel()` before a PREV/NEXT step moves the selection (a step onto, on or off a button doesn't move it); `gui_synclist_init()`, `_set_nb_items()` and `_select_item()` (when the item changes) clear the button; `gui_synclist_draw()` records the state for `%Qj`. With `list wraparound` on, or in Orbit, nothing changes |
| `lib/skin_parser/tag_table.h`, `lib/skin_parser/tag_table.c` | B1-T33 | `%Qj`, `%Qn(offset)`, `%Qm(offset)` (`SKIN_TOKEN_QUAVER_LIST_JUMP`, `_TRACK_NUMBER`, `_TRACK_TITLE`): three enum values after `SKIN_TOKEN_QUAVER_SLEEP_LEFT` (last, so stock token numbers don't move) and three `TAG()` rows. Not behind `QUAVER`, as `%Qf`. `%Qn`/`%Qm` take `%LT`'s parameters (`\|IS`) |
| `apps/gui/skin_engine/skin_parser.c`, `apps/gui/skin_engine/wps_internals.h` | B1-T33 | `%Qn`/`%Qm` parse with `parse_listitem()` (two `case` labels under `#ifdef QUAVER`). `struct listitem` gains `quaver_list_wrap` (under `QUAVER`): set when the tag gives no `wrap`/`nowrap`, so it wraps as the list does |
| `apps/gui/skin_engine/skin_tokens.c` | B1-T33 | Under `#ifdef QUAVER`: `%Qj` returns `quaver_list_jump()` (empty, `1`, `2`; enum value 1–3 for `%?Qj<\|top\|bottom>`); `%Qn`/`%Qm` split the item's text with `quaver_list_split()` (`quaver_track_split()`). `%LT(k)`/`%LI(k)` with no `wrap`/`nowrap` now wrap only if `list wraparound` is on (stock: always), so with it off they're empty past the first/last item; an explicit `wrap`/`nowrap` behaves as stock |
| `apps/root_menu.c` | B1-T35 | `quaver_home_open(true)` / `(false)` around the root menu's `do_menu()`: Home has no jump buttons (`quaver_home_list()` in `apps/quaver.c`, asked by `jump_enabled()`) |
| `apps/gui/skin_engine/skin_render.c` | B1-T37 | Under `#ifdef QUAVER`: (1) in a skinned-list draw (`skin_render_viewport()` called from `skinlist_draw()`, not from `skin_render()`), a hidden or changed image's rectangle isn't cleared: the list area was just cleared, so it could only cut into the same draw (Line's Home: the art). (2) After a full status bar refresh has sent `GUI_EVENT_NEED_UI_UPDATE`, the status bar renders its dynamic parts again at once, since the list's redraw cleared what it draws over the list area; stock waited for the next update, up to a second at the root menu. Upstream candidates |

## Known issues

- **A status bar skin that can't load can overflow the stack** (upstream code, not changed). If the `.sbs` fails to
  load for lack of memory, `skin_get_gwps()` → `skin_load()` → `viewportmanager_theme_undo()` → `sb_get_backdrop()`
  → `skin_get_gwps()` recurses until it crashes. It has only been seen in the simulator, with a database commit
  taking all memory before startup had loaded the skins, an order the H2 doesn't use. On the H2 it would show as a
  crash when switching theme or Appearance during a database update. A fix (a reentry guard in `skin_get_gwps()`)
  and the gdb trace are kept on the local branch `local/skin-sbs-recursion` (UTL-T22).

## Known upstream limitations (not changed)

- In a level with a format (for example Artists → album), **`[All tracks]`** lists the tracks with that level's format,
  so they show as "Album (Year)" rather than titles. This is upstream behaviour in `tagtree.c` `retrieve_entries()`.
  Use the album rows instead.

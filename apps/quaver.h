/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: compiled defaults and small helpers shared by the few upstream
 * files Quaver changes. Every user of this header is listed in
 * docs/quaver/UPSTREAM-CHANGES.md.
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 *
 * This software is distributed on an "AS IS" basis, WITHOUT WARRANTY OF ANY
 * KIND, either express or implied.
 *
 ****************************************************************************/
#ifndef _QUAVER_H_
#define _QUAVER_H_

#include "config.h"
#include <stdint.h>
#include <stddef.h>
#include <stdbool.h>
#include "fs_defines.h" /* MAX_PATH (the resume cards) */

/* QV(upstream, quaver): pick the Quaver default when QUAVER is defined in
 * the target config (firmware/export/config/erosqnative.h). */
#ifdef QUAVER
#define QV(upstream, quaver) (quaver)
#else
#define QV(upstream, quaver) (upstream)
#endif

#ifdef QUAVER

#define QUAVER_NAME "Quaver"

/* Themes (docs/quaver/DESIGN.md, "Naming contract"): one per style and
 * mode, built by wps/WPSLIST into /.rockbox/themes/quaver-<style>-<mode>.cfg
 * with skins wps/quaver-<style>-<mode>.320x240x16.{sbs,wps}, bitmaps in
 * wps/quaver-<style>-<mode>/ and icons
 * icons/quaver_<style>_<mode>.16x16.bmp, icons/quaver_<style>_viewers_<mode>.16x16.bmp
 * style = line|orbit (enum quaver_theme), mode = light|dark */
#define QUAVER_THEME_STYLES "line,orbit" /* cfg values, enum order */

/* Compiled-in default theme (a card without config.cfg): Line Dark (B1-T32;
 * Orbit Dark in B1-T30) */
#define QUAVER_DEFAULT_THEME   "quaver-line-dark"
#define QUAVER_DEFAULT_ICONS   "quaver_line_dark.16x16"
#define QUAVER_DEFAULT_VIEWERS "quaver_line_viewers_dark.16x16"

/* Line Dark palette, the compiled defaults (docs/quaver/DESIGN.md): the
 * colours of themes/quaver-line-dark.cfg (wps/WPSLIST) and Line's accent */
#define QUAVER_DARK_BG      LCD_RGBPACK(0x0f, 0x0f, 0x10)
#define QUAVER_DARK_FG      LCD_RGBPACK(0xf2, 0xf2, 0xee)
#define QUAVER_DARK_SEL     LCD_RGBPACK(0xff, 0x6a, 0x2b) /* list selector */
#define QUAVER_DARK_SEP     LCD_RGBPACK(0x2c, 0x2c, 0x2f)
#define QUAVER_DARK_ACC     LCD_RGBPACK(0xff, 0x6a, 0x2b) /* accent */

/* Line's screens drawn in code (the USB screen, the sleep timer picker)
 * match its Now Playing (docs/quaver/DESIGN.md, "Line Now Playing"):
 * - the progress: 20 segments, each 10 x 10 px with corner radius 2.5,
 *   4 px apart, 276 px from x 22 (segon.bmp / segoff.bmp); filled ones
 *   in the accent, empty ones in the divider colour;
 * - the secondary text and the divider of Line's palette */
#define QUAVER_LINE_SEGS        20
#define QUAVER_LINE_SEG_W       10
#define QUAVER_LINE_SEG_H       10
#define QUAVER_LINE_SEG_GAP     4
#define QUAVER_LINE_SEG_R_X2    5   /* corner radius x 2: 2.5 px */
#define QUAVER_LINE_SEG_X \
    ((LCD_WIDTH - (QUAVER_LINE_SEGS * QUAVER_LINE_SEG_W + \
                   (QUAVER_LINE_SEGS - 1) * QUAVER_LINE_SEG_GAP)) / 2)
#define QUAVER_LINE_DIVIDER(dark) \
    ((dark) ? LCD_RGBPACK(0x2c, 0x2c, 0x2f) : LCD_RGBPACK(0xda, 0xda, 0xd4))
#define QUAVER_LINE_SECONDARY(dark) \
    ((dark) ? LCD_RGBPACK(0x9a, 0x9a, 0x94) : LCD_RGBPACK(0x66, 0x66, 0x5f))

/* Home (root menu, B1-T51): Player (Line's Now Playing card), Music (the
 * database), Podcasts (apps/quaver_podcasts.c), Settings. DB-T14: Daily
 * Briefing above Settings, only when one is on the card
 * (apps/quaver_briefing_next.c); "briefing" is GO_TO_QUAVER_BRIEFING.
 * SFS-T01: Sounds after it, only with sounds (apps/quaver_sounds.c);
 * "sounds" is GO_TO_QUAVER_SOUNDS. Playlists and
 * Favourites are in Music (apps/quaver-tagnavi.config); Files, Plugins,
 * System and Shortcuts live in Settings > Advanced. "podcasts" is
 * root_menu.c's own menu_table entry, GO_TO_QUAVER_PODCASTS. KM-T02:
 * "kids", Kids Mode, between Sounds and Settings (GO_TO_QUAVER_KIDS);
 * while Kids Mode is on, root_menu.c swaps in the kids Home's own items.
 * PT-T02: "pomodoro", Pomodoro, between Daily Briefing and Sounds
 * (GO_TO_QUAVER_POMODORO), not on the kids Home. */
#define QUAVER_ROOT_MENU "wps, database, podcasts, briefing, pomodoro, sounds, kids, settings"
#define QUAVER_PLAYER_NAME   "Player"
#define QUAVER_MUSIC_NAME    "Music"
#define QUAVER_PODCASTS_NAME "Podcasts"
#define QUAVER_BRIEFING_NAME "Daily Briefing"
#define QUAVER_SOUNDS_NAME "Sounds"   /* SFS-T01 */
#define QUAVER_POMODORO_NAME "Pomodoro" /* PT-T02 */

/* Music rows that aren't database views (apps/quaver-tagnavi.config):
 *   "Playlists"  %playlists            the playlist catalogue (/Playlists)
 *   "Favourites" %playlist "<path>"    one playlist's songs; hidden when the
 *                                      file is missing
 * apps/tagtree.c tags them with these custom actions, apps/tree.c opens
 * them with quaver_tagtree_open() inside the database browser, so BACK
 * returns to the same Music row. */
#define QUAVER_CUSTOMACTION_PLAYLISTS 0x70
#define QUAVER_CUSTOMACTION_PLAYLIST  0x71
#ifdef HAVE_TAGCACHE
struct tree_context;
/* returns GO_TO_WPS (something plays), GO_TO_ROOT (USB, menu) or
 * GO_TO_PREVIOUS (back to Music) */
int quaver_tagtree_open(struct tree_context *c);
/* B1-T58: c is Music's own list, its first row the resume card */
bool quaver_tagtree_card(struct tree_context *c);
/* While the database update commits, stock refuses every search
 * (UTL-T26). Waits for the commit; past the first second it shows one
 * steady "Committing database" screen with a progress bar, for at least
 * 1.5 s (UTL-T28). Returns true once a search would work, or at once when
 * no commit is running (the caller's stock handling then applies), and
 * false if the user pressed BACK. Read-only: never starts a scan. */
bool quaver_db_wait(void);
#endif

/* A stock setting under a plainer name: Rockbox names a setting's menu row
 * by the setting's own label, so these rows are functions
 * (MENUITEM_FUNCTION_W_PARAM with quaver_setting_screen) that open the same
 * setting's screen titled lang_id, then call apply (if any). */
struct quaver_named_setting {
    const void *var;    /* &global_settings.<setting> */
    int lang_id;
    void (*apply)(void);
};
int quaver_setting_screen(void *param);

/* Database: only the folders the companion manages */
#define QUAVER_SCAN_PATHS "/Music:/Playlists"

/* Written to /.rockbox/shortcuts.txt on first boot when it is missing */
#define QUAVER_DEFAULT_SHORTCUTS \
    "[shortcut]\ntype: file\ndata: /Playlists/Favourites.m3u8\nname: Favourites\n\n" \
    "[shortcut]\ntype: browse\ndata: /Playlists/\nname: Playlists folder\n\n" \
    "[shortcut]\ntype: browse\ndata: /Music/\nname: Music folder\n"

/* Theme style (Settings > Appearance > Theme), apps/quaver.c */
enum quaver_theme {
    QUAVER_THEME_LINE = 0,
    QUAVER_THEME_ORBIT,
    QUAVER_THEME_COUNT
};

/* Settings > Behaviour > Lists & scrolling > Scrolling (USA-T08). Natural
 * turns the wheel's direction round in lists and menus (apps/action.c).
 * "theme", the default and never offered in the menu, was "follow the theme" (Natural for
 * Orbit, Standard for Line), then Natural in every theme (B1-T32); since
 * B1-T76 it means Standard in every theme. Picking a value keeps it. */
#define QUAVER_SCROLLINGS "theme,natural,standard" /* cfg values, enum order */
enum quaver_scrolling {
    QUAVER_SCROLL_THEME = 0,
    QUAVER_SCROLL_NATURAL,
    QUAVER_SCROLL_STANDARD,
    QUAVER_SCROLL_COUNT
};
bool quaver_natural_scrolling(void);
/* The wheel turns round (apps/action.c): natural scrolling, except on
 * Line's Home (B1-T38), where the selection moves and the page doesn't, so
 * clockwise goes down as in standard. Orbit's Home (a moving ring) and
 * every list keep natural. */
bool quaver_wheel_natural(void);
int quaver_scrolling_screen(void);

/* Accent (Settings > Appearance > Colours), apps/quaver.c. Swatch 1 is the
 * theme's own accent (the themes quaver-<style>-<mode>); every other swatch
 * loads the variant quaver-<style>-<mode>-<accent> */
/* BEGIN quaver accents (tools/quaver-accents.py) */
#define QUAVER_ACCENTS "original,red,amber,green,violet,pink" /* cfg values, enum order */
enum quaver_accent {
    QUAVER_ACCENT_ORIGINAL,
    QUAVER_ACCENT_RED,
    QUAVER_ACCENT_AMBER,
    QUAVER_ACCENT_GREEN,
    QUAVER_ACCENT_VIOLET,
    QUAVER_ACCENT_PINK,
    QUAVER_ACCENT_COUNT
};
#define QUAVER_ACCENT_NAMES { "original", "red", "amber", "green", "violet", "pink" }
/* END quaver accents */

/* Appearance mode (light / dark / auto), apps/quaver.c */
/* start in screen: "wps" (Resume Playback) in the setting's choice list
 * (previous, root, files, db, wps, ...; db needs HAVE_TAGCACHE). Behaviour >
 * Resume on Power On switches between this and root (Home). */
#define QUAVER_START_ROOT 1
#define QUAVER_START_WPS  4

/* Sound > EQ Preset ("quaver eq preset"): the presets set the equalizer's
 * band gains (apps/menus/sound_menu.c); Custom opens the equalizer */
enum quaver_eq_preset {
    QUAVER_EQ_FLAT = 0,
    QUAVER_EQ_BASS,
    QUAVER_EQ_TREBLE,
    QUAVER_EQ_VOCAL,
    QUAVER_EQ_CUSTOM,
    QUAVER_EQ_COUNT
};
/* Sets the equalizer for a preset (band gains, precut, on/off), records it
 * in quaver_eq_preset and applies it; doesn't save. Custom only turns the
 * equalizer on and keeps the bands. For the menu and for settings set from
 * outside (the companion's pending settings, USA-T05). */
void quaver_eq_apply_preset(int preset);

enum quaver_appearance {
    QUAVER_APPEARANCE_LIGHT = 0,
    QUAVER_APPEARANCE_DARK,
#if CONFIG_RTC
    QUAVER_APPEARANCE_AUTO,
#endif
    QUAVER_APPEARANCE_COUNT
};

/* Load themes/quaver-<style>-<mode>.cfg for the Theme and Appearance
 * settings. With force=false only loads it if the wanted mode differs from
 * the one last applied (used by the Auto mode's periodic check). */
void quaver_appearance_apply(bool force);
/* Called on UI actions (checks at most every 30 s) to drive Auto. */
void quaver_appearance_tick(void);
/* Setting flags for the Appearance settings: the callback runs only when a
 * different value is confirmed with SELECT (no live preview, nothing on BACK) */
#define QUAVER_APPLY_ON_SELECT (F_CB_ON_SELECT_ONLY|F_CB_ONLY_IF_CHANGED)
/* Settings callback (Theme, Appearance, Light from, Dark from) */
void quaver_appearance_changed(int value);

/* Settings > Appearance > Colours: the accent swatches by name; SELECT
 * applies (and saves), BACK leaves the accent as it was */
int quaver_colours_screen(void);

/* The boot screen (B1-T25), apps/quaver_boot.c: the Quaver logo in the
 * theme's colours. show_logo_boot() (main.c) calls quaver_boot_show(); it
 * draws in Line Dark, the default look, until main.c calls
 * quaver_boot_settings_loaded() after settings_load(), which redraws in the
 * user's theme and accent. Both INIT_ATTR: only while main() runs. */
void quaver_boot_show(void) INIT_ATTR;
void quaver_boot_settings_loaded(void) INIT_ATTR;

/* Register the Auto appearance check; called once from main.c */
void quaver_init(void);

/* Write QUAVER_DEFAULT_SHORTCUTS if the shortcuts file doesn't exist */
void quaver_default_shortcuts(const char *path);

/* Controls (docs/quaver/USING.md, "Controls") */

/* quaver: power button (USA-T09). Settings > Behaviour > Power & battery >
 * Power Button, what a short press of POWER does ("power button" in
 * config.cfg). Holding POWER powers off whatever it is. apps/action.c. */
enum quaver_power_button {
    QUAVER_POWER_LOCK = 0,          /* lock the buttons (stock keylock) */
    QUAVER_POWER_SCREEN_OFF,        /* screen off, any button lights it */
    QUAVER_POWER_SCREEN_OFF_LOCK,   /* screen off and buttons locked, except
                                       volume; POWER unlocks (default) */
    QUAVER_POWER_COUNT
};
/* quaver: power button double-press (B1-T92). Settings > Behaviour >
 * Power & battery > Power Button Double-Press ("power button double press"
 * in config.cfg): two short presses of POWER, the second pressed within
 * QUAVER_POWER_DOUBLE_WINDOW of the first's release. While it isn't
 * Nothing, a single short press waits that long before it does what Power
 * Button says (a press that only lights or unlocks the screen doesn't
 * wait). In Kids Mode only Play/Pause is done. Without QUAVER_BLUETOOTH the
 * Bluetooth choices aren't there and Nothing is the default. apps/action.c
 * sees the presses; Home goes as hold MENU does, the rest run in the action
 * update (apps/quaver.c), over whatever screen waits for a button. */
#define QUAVER_POWER_DOUBLE_WINDOW (HZ * 35 / 100)
enum quaver_power_double {
#ifdef QUAVER_BLUETOOTH
    QUAVER_DOUBLE_BT_SETTINGS = 0,  /* Settings > Bluetooth (default) */
    QUAVER_DOUBLE_BT_TOGGLE,        /* Bluetooth on or off, with a splash */
    QUAVER_DOUBLE_PLAY_PAUSE,
#else
    QUAVER_DOUBLE_PLAY_PAUSE = 0,
#endif
    QUAVER_DOUBLE_SLEEP,            /* the Sleep Timer picker */
    QUAVER_DOUBLE_POMODORO,         /* the Pomodoro screen */
    QUAVER_DOUBLE_SOUNDS,           /* Sounds */
    QUAVER_DOUBLE_HOME,             /* as hold MENU */
    QUAVER_DOUBLE_NOTHING,          /* default without Bluetooth */
    QUAVER_DOUBLE_COUNT
};
#ifdef QUAVER_BLUETOOTH
#define QUAVER_DOUBLE_DEFAULT QUAVER_DOUBLE_BT_SETTINGS
#else
#define QUAVER_DOUBLE_DEFAULT QUAVER_DOUBLE_NOTHING
#endif
/* the setting as it applies now: Nothing in Kids Mode but Play/Pause */
int quaver_power_double_action(void);
/* apps/quaver.c: a double press asked for this (not Home), done in the
 * next action update; UI thread */
void quaver_power_double_request(int what);
/* apps/action.c: the next get_action() gets what hold MENU gives in its
 * context (Home), as a screen the double press opened went Home */
void quaver_action_hold_menu(void);

/* Unlock and light the screen if POWER turned it off (USB, power off,
 * reboot: apps/misc.c) */
void quaver_power_wake(void);
/* Light the screen without a button (the Pomodoro's end, PT-T07), then
 * the backlight timeout as usual; Screen off and lock stays locked. UI
 * thread. apps/action.c. */
void quaver_screen_wake(void);

/* Sleep Timer (B1-T26), apps/quaver_sleep.c. quaver_sleep is in seconds
 * and shows the timer as it is: quaver_sleep_value() is 0 (Off) when no
 * timer runs, so it reads Off after the timer has gone off. The picker
 * (full screen: Orbit's volume ring, or Line's segmented bar, B1-T29; the
 * Now Playing menu's Sleep Timer and Settings > Behaviour > Sleep Timer)
 * steps through Off, 30s,
 * 1-5min, every 5 min to 1h, then every 15 min to 12h. OK starts the timer
 * from now (Off stops it), BACK leaves it, hold OK sets Off. */
void quaver_sleep_changed(int seconds);    /* the setting's callback */
void quaver_sleep_set(int seconds);  /* SFS-T01: starts (0 stops) and saves it */
int quaver_sleep_value(void);
const char *quaver_sleep_format(char *buf, size_t size, int seconds,
                                const char *unit);  /* "1h 15min" */
bool quaver_sleep_picker(void);            /* true if USB was plugged in */
/* The full-screen picker the Sleep Timer and Speed (B1-T50) share
 * (apps/quaver_sleep.c): format(idx) is step idx as text ("1h 15min",
 * "1.25x"), drawn large with its caption (lang) over Orbit's ring of ticks
 * or above Line's segments, which fill as idx rises (with zero_off, none
 * at step 0). It opens at idx; the result says how it closed, and idx is
 * the step it was on. Hold MENU also asks for Home (quaver_home_request).*/
enum { QUAVER_PICK_CANCEL, QUAVER_PICK_SET, QUAVER_PICK_RESET, QUAVER_PICK_USB };
struct quaver_picker {
    int lang;
    int count;
    int idx;
    bool zero_off;
    const char *(*format)(int idx, char *buf, size_t size);
};
int quaver_picker(struct quaver_picker *p);
int quaver_sleep_screen(void);             /* the menu item's function */
/* PT-T01, apps/quaver_pomodoro.c: the Pomodoro timer. screen: its full
 * screen (set, start, pause, stop); returns when the user leaves, the
 * timer still running. running: a timer is running or paused. tick: from
 * quaver_action_update(), runs its end (the chime, the fade; Settings >
 * Behaviour > Pomodoro > End). A tick task wakes the UI thread for the end
 * with nothing pressed. */
enum quaver_pomodoro_end {
    QUAVER_POMODORO_END_CHIME_FADE = 0, /* default */
    QUAVER_POMODORO_END_CHIME,
    QUAVER_POMODORO_END_FADE,
    QUAVER_POMODORO_END_COUNT
};
void quaver_pomodoro_screen(void);   /* opens the screen; returns when the user leaves */
bool quaver_pomodoro_running(void);  /* a timer is running or paused */
void quaver_pomodoro_tick(void);     /* call from quaver_action_update(); handles the end */
/* PT-T06: the dial's maximum in minutes (Settings > Behaviour > Pomodoro >
 * Maximum, 30..360 in 30s, 120 by default); the dial runs 5 min to it */
int quaver_pomodoro_max_mins(void);
/* the setting's formatter ("2h 30min") and callback (the time last started
 * clamped to it) */
const char *quaver_pomodoro_max_format(char *buf, size_t size, int mins,
                                       const char *unit);
void quaver_pomodoro_max_changed(int mins);
/* The sleep timer's time left for the skins' %Qs (B1-T27): "1h 15min",
 * "1h", "5min" (minutes rounded up), "45s" under a minute; hours only from
 * 10 h. NULL when the timer is off. Reads stock get_sleep_timer_active()
 * and get_sleep_timer() (seconds left). */
const char *quaver_sleep_left(char *buf, size_t size);

/* Home (the root menu's list) opening or closing: root_menu.c calls this
 * around do_menu(). Line's Home (B1-T35) has no jump buttons, and the
 * wheel turns as standard there (quaver_wheel_natural(), B1-T38). */
void quaver_home_open(bool open);
/* True for Home's own list while it is open (between the two calls above),
 * not for a list opened over it, such as the Now Playing menu: Line's Home
 * has no jump buttons (apps/quaver_list.c). */
struct gui_synclist;
bool quaver_home_list(const struct gui_synclist *l);

/* Now Playing menu (USA-T10), apps/quaver_nowplaying.c: Shuffle, Repeat,
 * Like, Add to playlist, Sleep Timer and Playing Next, as a themed list.
 * It replaces the Quickscreen: quickscreen_show() opens it, so MENU (any
 * list, menu or Now Playing) and hold OK on Now Playing open it
 * (apps/keymaps/keymap-erosq.c). Returns QUICKSCREEN_OK or
 * QUICKSCREEN_IN_USB. */
int quaver_now_playing_menu(void);
/* true while the Now Playing menu's Playing Next viewer is open: OK on a song
 * plays it and closes the viewer with PLAYLIST_VIEWER_OK, as hold BACK does
 * (apps/playlist_viewer.c) */
extern bool quaver_np_viewer_open;

/* Playlists the player writes, in the companion's format: "#EXTINF:" and
 * the path relative to /Playlists ("../Music/..."), see
 * companion/internal/playlist. The companion merges Favourites two-way with
 * the server's stars. */
#define QUAVER_PLAYLISTS_DIR   "/Playlists"
#define QUAVER_FAVOURITES_NAME "Favourites.m3u8"
#define QUAVER_FAVOURITES      QUAVER_PLAYLISTS_DIR "/" QUAVER_FAVOURITES_NAME
/* track: an absolute path. Lines match whichever way they're written. */
bool quaver_playlist_has(const char *playlist, const char *track);
/* appends id3's song unless it's there; 0 added, 1 already there, <0 error */
struct mp3entry;
int quaver_playlist_add(const char *playlist, const struct mp3entry *id3);
/* removes the song's lines; returns how many, <0 on error */
int quaver_playlist_remove(const char *playlist, const char *track);
/* The skins' %Qf (UTL-T30): whether track (an absolute path) is in
 * Favourites. Read once per song and kept; the Now Playing menu updates it
 * when it likes or unlikes, and USB (a sync can change the file) forgets
 * it. */
bool quaver_liked(const char *track);
void quaver_liked_forget(void);

/* Speed (B1-T50, apps/quaver_nowplaying.c): stock time-stretch, the pitch
 * kept. quaver_speed() is the speed now, in PITCH_SPEED_100 units (1x when
 * Timestretch is off); quaver_speed_format() writes it as "1.25x", the
 * Now Playing menu's row and the skins' %Qx. quaver_speed_init() sets the
 * saved speed at boot, after settings_apply(). */
int32_t quaver_speed(void);
void quaver_speed_format(char *buf, size_t size, int32_t speed);
void quaver_speed_init(void);
/* B1-T52: a speed for podcast episodes and one for music, applied as the
 * player moves to a track: from quaver.c's START_PLAYBACK and TRACK_FINISH
 * handlers, and each action update */
struct track_event;
void quaver_speed_playback_start(void);
void quaver_speed_track_finish(const struct track_event *ev);
void quaver_speed_tick(void);

/* B1-T75, apps/quaver_volume.c: a volume for each of the same kinds
 * (QUAVER_SPEED_*, Sounds too), kept in global_status.quaver_volume[].
 * global_status.volume is the volume now, of the kind playing or played
 * last; any change of it is that kind's. playback_start, track_finish,
 * tick, init: as speed's. hold: Sounds' fade has the volume (nothing it
 * sets is kept) until it's false, when the kind's own comes back (the kind
 * playing then: a change of kind doesn't end a hold, PT-T05); held_set:
 * the volume to come back to.
 * limit_changed: call after changing the volume limit (Kids Mode's cap):
 * the kind's own volume within it. flush: before a save (power off, USB). */
#define QUAVER_VOLUME_UNSET (-32768)    /* none yet: the volume there is */
void quaver_volume_init(void);
void quaver_volume_playback_start(void);
void quaver_volume_track_finish(const struct track_event *ev);
void quaver_volume_tick(void);
void quaver_volume_hold(bool hold);
void quaver_volume_held_set(int v);
/* PT-T05: hold is Sounds' (QUAVER_VOLUME_BY_SOUNDS); each fade holds the
 * volume on its own, and the kind's comes back when the last lets go */
#define QUAVER_VOLUME_BY_SOUNDS   1u
#define QUAVER_VOLUME_BY_POMODORO 2u
void quaver_volume_hold_by(unsigned who, bool hold);
void quaver_volume_limit_changed(void);
void quaver_volume_flush(void);

/* Hold MENU goes Home. In the Now Playing menu (and screens opened from it)
 * the menu closes and the screen it returns to goes Home: apps/gui/wps.c,
 * apps/tree.c, apps/menu.c. A simplelist (apps/gui/list.c) closes like BACK
 * with the same request. Like quaver_hold_back_request(), the request lasts
 * a second. */
void quaver_home_request(void);
bool quaver_home_take(void);
/* MENU in a setting's value list (apps/gui/option_select.c) cancels it and
 * asks the menu it returns to for the Now Playing menu (apps/menu.c) */
void quaver_np_menu_request(void);
bool quaver_np_menu_take(void);

/* Fast-spin jump letter: while the wheel spins a long list fast, the
 * selected item's first letter is shown large in the middle of the screen,
 * on the theme's selector colour, until the wheel has been still for
 * QUAVER_JUMP_LETTER_HIDE. apps/gui/list.c calls quaver_jump_letter_step()
 * after every wheel step and quaver_jump_letter_timeout() before waiting
 * for a button. */
#define QUAVER_JUMP_LETTER_FONT  FONT_DIR "/48-Inter-SemiBold-Caps.fnt" /* space to Z */
#define QUAVER_JUMP_LETTER_SIZE  72        /* px, the square */
#define QUAVER_JUMP_LETTER_ITEMS 30        /* only in lists at least this long */
#define QUAVER_JUMP_LETTER_FAST  (HZ / 12) /* steps closer than this are fast */
#define QUAVER_JUMP_LETTER_STEPS 4         /* this many fast steps in a row */
#define QUAVER_JUMP_LETTER_HIDE  (HZ / 2)
struct gui_synclist;
void quaver_jump_letter_step(struct gui_synclist *lists);

/* Line's lists (B1-T33), apps/quaver_list.c. With list wraparound off, a
 * Line list of 3 or more items has two buttons that aren't items: Jump to
 * top after the last item and Jump to bottom before the first. The wheel
 * reaches one QUAVER_JUMP_DETENTS steps past the end item, after a pause
 * (a fast spin stops on the end item), and one step goes back. OK on it
 * selects the other end. The selection stays on the end item meanwhile.
 * The skin shows it with %Qj (quaver_list_jump()). apps/gui/list.c calls:
 *  - quaver_list_wheel() before a wheel step moves the selection: true if
 *    it was a step onto, on or off a button (the list doesn't move);
 *  - quaver_list_action() first in gui_synclist_do_button(): OK (and hold
 *    OK) on a button; true if handled;
 *  - quaver_list_reset() when the list is set up or its items change, and
 *    quaver_list_drawing() as it draws. */
enum quaver_jump {
    QUAVER_JUMP_NONE = 0,
    QUAVER_JUMP_TOP,        /* after the last item */
    QUAVER_JUMP_BOTTOM,     /* before the first item */
};
#define QUAVER_JUMP_DETENTS 3
bool quaver_list_wheel(struct gui_synclist *l, int dir, bool fast);
bool quaver_list_action(struct gui_synclist *l, int *action);
void quaver_list_reset(struct gui_synclist *l);
void quaver_list_drawing(const struct gui_synclist *l);
/* B1-T38: the list drawn last is Home's own (quaver_home_list()) */
bool quaver_list_home_shown(void);

/* Hold OK's options (B1-T83), apps/quaver_list.c. Line draws a faint mark
 * (three dots, one above the other) in the selected row's right margin
 * when hold OK on the selected item opens something, and nowhere else.
 * has(l, item, data) says whether it does; it mirrors the screen's own
 * hold OK handling, and lives here or in the screen's Quaver file.
 * quaver_list_options_bind(l, has, data): l's items are tested by has,
 * with data (l NULL: data is a simplelist's action callback, and the list
 * simplelist_show_list() sets up with it is bound to has). Has NULL: none.
 * The stock screens' tests are below; each stock screen binds its list
 * with one call (apps/tree.c, menu.c, playlist_viewer.c, bookmark.c,
 * shortcuts.c). gui_synclist_init() unbinds a list. UI thread. */
typedef bool (*quaver_list_has_options)(const struct gui_synclist *l,
                                        int item, const void *data);
void quaver_list_options_bind(const struct gui_synclist *l,
                              quaver_list_has_options has, const void *data);
bool quaver_options_tree(const struct gui_synclist *l, int item,
                         const void *data);
bool quaver_options_menu(const struct gui_synclist *l, int item,
                         const void *data);
bool quaver_options_playlist(const struct gui_synclist *l, int item,
                             const void *data);
bool quaver_options_every(const struct gui_synclist *l, int item,
                          const void *data);
/* apps/gui/list.c: simplelist_show_list() binds its list by its action
 * callback; gui_synclist_draw() draws the mark after a skinned list */
void quaver_list_options_simplelist(const struct gui_synclist *l,
                                    const void *action_callback);
struct screen;
void quaver_list_options_mark(const struct gui_synclist *l,
                              struct screen *display);
/* Line's Home (B1-T51, DB-T14, KM-T02, KM-T07; apps/quaver_list.c): the
 * card and Music and Podcasts fill the page; the hidden part (Daily
 * Briefing, Pomodoro, Sounds, Kids Mode, Settings; or Leave Kids Mode) is
 * under them,
 * uncovered by the wheel's extra travel past the page's last row (as for
 * Jump to top). KM-T07: as it opens the card shrinks to half its height
 * (its art and title stay) and the rows slide up, one eased motion; a
 * window of three rows then shows the hidden part. The rows sit 48 px
 * apart, 6 px under the card.
 * %Qh, quaver_home_layout(): 0 when the list drawn last isn't Line's Home,
 * else: */
#define QUAVER_HOME_CARD     1  /* the card selected */
#define QUAVER_HOME_ROWS     2  /* a row selected, the card whole */
#define QUAVER_HOME_SLIDE    3  /* a frame of a slide: the firmware draws
                                   the card's text too */
#define QUAVER_HOME_COMPACT  4  /* the hidden part shown, the card small */
/* A row's look */
#define QUAVER_HOME_ROW           1  /* bordered */
#define QUAVER_HOME_ROW_SEL       2  /* bordered, selected (the accent) */
#define QUAVER_HOME_ROW_PLAIN     3  /* no border (the last hidden row) */
#define QUAVER_HOME_ROW_PLAIN_SEL 4  /* ... selected: its name in the accent */
/* What Line's Home draws now (quaver_home_scene(), NULL if it isn't the
 * list drawn last): the card's shrink, 0 (whole) to QUAVER_HOME_K
 * (compact), and the rows with their tops on the screen */
#define QUAVER_HOME_K        256
#define QUAVER_HOME_MAX_ROWS 12
struct quaver_home_scene {
    int k;
    bool card_sel;
    bool frame;                 /* %Qh 3 */
    int nrows;
    struct {
        int16_t top;
        int8_t style;           /* QUAVER_HOME_ROW_* */
        int8_t icon;            /* titles.bmp's frame, from 1; 0 none */
        char name[32];
    } row[QUAVER_HOME_MAX_ROWS];
};
const struct quaver_home_scene *quaver_home_scene(void);
/* the slides' frame times, a line of four, for the debug menu */
const char *quaver_home_frames_line(int line, char *buf, size_t size);
int quaver_home_layout(void);
/* %QD(n), apps/quaver_home.c: Line's Home's list layer (the card's border
 * and art, the rows, the fade; in a slide's frames the card's text and
 * progress too), drawn by the firmware in a list draw, with the skin's own
 * images, fonts and colours. %QD(1) and %QD(2) first give it the muted
 * text colour and the accent (their viewport's %Vf); %QD(0) draws, in its
 * viewport's %Vf (text) and %Vb (page). */
struct bitmap;
struct screen;
struct viewport;
struct quaver_home_images {
    struct bitmap *frame, *framesel;    /* 9-segment borders */
    struct bitmap *noart, *titles, *segon, *segoff, *fade;
    int titles_h;                       /* a titles.bmp frame's height */
    struct bitmap *art;                 /* the playing track's, or NULL */
};
void quaver_home_colour(int which, unsigned colour);
void quaver_home_draw(struct screen *display, struct viewport *vp,
                      const struct quaver_home_images *im);
/* %QD(3) (B1-T74): the card's progress at rest while nothing plays, over
 * the viewport: where OK resumes. The skin's %pb draws a playing one's. */
void quaver_home_progress(struct screen *display, struct viewport *vp,
                          const struct quaver_home_images *im);
int quaver_list_jump(void);  /* the list drawn last: enum quaver_jump */
/* %Qn / %Qm: item starts with a track number ("03 Song", "3. Song",
 * "03 - Song", "2-03 Song") and neighbour (the next item, or the one
 * before; NULL in a one-item list) does too: the number's length in
 * *num_len and the title in *rest */
bool quaver_list_split(const char *item, const char *neighbour,
                       int *num_len, const char **rest);
int quaver_jump_letter_timeout(struct gui_synclist *lists, int timeout);

/* Settings from the companion (docs/quaver/DESIGN.md, "Settings from the
 * companion"): at boot and when USB is unplugged, apply
 * QUAVER_PENDING_SETTINGS if it exists, then save, reload the theme if it
 * changed, write QUAVER_SETTINGS_APPLIED and delete the pending file. The
 * file is renamed to QUAVER_PENDING_APPLYING first, so a crash part-way
 * doesn't apply it again at the next boot. */
#define QUAVER_DATA_DIR          "/.quaver"
#define QUAVER_PENDING_SETTINGS  QUAVER_DATA_DIR "/pending-settings.cfg"
#define QUAVER_PENDING_APPLYING  QUAVER_DATA_DIR "/pending-settings.applying"
#define QUAVER_SETTINGS_APPLIED  QUAVER_DATA_DIR "/settings-applied.json"
void quaver_pending_settings(void);
void quaver_pending_settings_after_usb(void); /* applies at the next action */

/* The themed USB screen and the sync status block (UTL-T13),
 * apps/quaver_usb.c. /.quaver/usb-status.bin is created and reset at boot
 * and after USB; the screen enters before the USB acknowledge (finds the
 * block's sector while the filesystem is still ours), draws into the USB
 * screen's viewport, ticks every 500 ms and leaves after USB. While a
 * sync or the host's writes are under way the tick keeps the screen on
 * (UTL-T27). */
struct viewport;
void quaver_usb_status_reset(void);
void quaver_usb_screen_enter(bool early_usb);
void quaver_usb_screen_draw(struct viewport *vp);
void quaver_usb_screen_tick(void);
void quaver_usb_screen_leave(bool early_usb);
/* B-T22: a queue in USB's broadcast list that is about to be deleted
 * acknowledges each USB connect still waiting in it: USB counted the
 * queue when it broadcast, and waits for every ack before the computer
 * gets the card (on the player, with no time limit). Call it after the
 * queue's thread has ended, just before queue_delete(). */
struct event_queue;
void quaver_usb_ack_left(struct event_queue *q);
#ifdef SIMULATOR
void quaver_usb_test_init(void);    /* B-T22: /.quaver/usb-test.txt */
#endif

/* Battery care (DB-T09), apps/quaver_battery.c: a charge limit while plugged
 * in. Boot turns charging back on, whatever the setting; check starts the
 * thread when the setting is on (it ends by itself when it's off). */
#define QUAVER_BATTERY_NEXT_MAX (30u * 24 * 60 * 60)
void quaver_battery_boot(void);
void quaver_battery_check(void);
int quaver_battery_status(void); /* the readout; true: USB was plugged in */
int quaver_battery_holding(void); /* the limit it's holding at, or 0 */
/* seconds to the next briefing, from the status block: 0 doesn't say, more
 * than QUAVER_BATTERY_NEXT_MAX is none */
void quaver_battery_next_briefing(uint32_t secs);
const char *quaver_battery_format(char *buf, size_t size, int val, const char *unit);

/* the host's write commands (firmware/usbstack/usb_storage.c) */
extern volatile unsigned int quaver_usb_msc_writes;
/* the host has ejected the card (firmware/usbstack/usb_storage.c; the sim
 * fakes it with /.quaver/usb-sim-ejected) */
bool quaver_usb_msc_ejected(void);

/* Hold BACK in a setting's value list (apps/gui/option_select.c) cancels
 * the change, and the menu it returns to then opens Now Playing, as hold
 * BACK does in the menu itself: the menu doesn't see the rest of the hold,
 * because a new screen waits for the button to be released. The request
 * lasts a second, so a value list opened outside a menu can't leave it
 * behind. */
void quaver_hold_back_request(void);
bool quaver_hold_back_take(void);

/* Settings > Advanced opens Files, Plugins, Recent Bookmarks and System in
 * place (apps/root_menu.c), so BACK at their top returns to Advanced */
int quaver_open_root_screen(int screen);

/* (UTL-T22) The resume at startup, or from Player, can't allocate while a
 * database commit holds all free memory (it does after a sync, for a
 * minute or more on a large card). playlist_resume() then fails quietly
 * and quaver_playlist_resume_oom() is true (apps/playlist.c). From there:
 * quaver_resume_wait() resumes as soon as there's memory, true once
 * playing; past the first second it shows one steady screen, "Committing
 * database" with the commit's bar (UTL-T29, as quaver_db_wait()), or
 * "Resuming…" if no commit holds the memory; BACK leaves it (false), and the resume then
 * finishes in the background, unless something else plays first.
 * quaver_resume_retrying(): true while one of these retries runs (only
 * its failure is logged to quaver-oom.txt). */
bool quaver_playlist_resume_oom(void);
bool quaver_resume_wait(void);
/* B1-T81: room to start playback: its buffer is still there, or as much is
 * allocatable as it takes. Starting it without (stock's
 * audio_reset_buffer()) panics: a database commit holds memory at power on
 * after new files, leaving only fragments. playback_wait(): before a play
 * the user asked for, the wait above until there's room; false: BACK. The
 * resumes (Player, the resume cards, in the background) wait as UTL-T22's
 * does. */
bool quaver_playback_room(void);
bool quaver_playback_wait(void);
bool quaver_resume_retrying(void);
/* B1-T74, B1-T78: Now Playing closed because playback's memory was taken
 * (a database commit after new files: stopped, and its buffer freed): the
 * same wait, then true once it plays again. A stop like that anywhere else
 * is resumed in the background, and logged to /.quaver/playback-stops.log */
bool quaver_resume_after_commit(void);
/* (UTL-T29) BACK left the wait: the resume finishes in the background
 * (Player then returns to Home) */
bool quaver_resume_pending(void);

/* Home → Podcasts (B1-T43; on Home since B1-T51), apps/quaver_podcasts.c.
 * The card:
 * /Podcasts/<Show>/<YYYY-MM-DD> <Title>.<ext>; each episode's position and
 * played state in /.quaver/podcasts.state ("<path>\t<position_ms>\t
 * <length_ms>\t<played 0|1>", written only by the firmware). An episode
 * plays alone from its own position; it is played at its end or within
 * 30 s of it. */
/* GO_TO_WPS, GO_TO_ROOT, GO_TO_PREVIOUS (BACK, or no shows: root_menu.c
 * goes Home). It opens on the show it was last left on. */
int quaver_podcasts_screen(void);
/* a podcast episode's path: under /Podcasts/ (B1-T52: its own speed) */
bool quaver_is_episode(const char *path);
void quaver_podcasts_init(void);   /* quaver_init(): the position saves */
/* B-T19: quaver.c's playback event handlers call these */
void quaver_podcasts_track_finish(const struct track_event *ev);
void quaver_podcasts_tick(void);   /* each action update: 30 s, pause */
void quaver_podcasts_prune(void);  /* boot, after USB: gone episodes */
/* an episode's saved position to go on from, ms (0: none, or played) */
long quaver_podcasts_resume_pos(const char *path);

/* DB-T10, apps/quaver_briefing_next.c: when the Daily Briefing (an episode
 * in /Podcasts/Daily Briefing/) plays to its end, the tracks of the
 * companion's /.quaver/briefing-next.m3u8 play next. track_finish: from
 * quaver.c's track-finish event (audio thread); tick: each action update.
 * quaver_speed_kind_of(): the speed kind of a track (QUAVER_SPEED_*): the
 * file's #QUAVER-KIND for its tracks, else by folder (B1-T52; DB-T14: the
 * briefing's own). */
#define QUAVER_SPEED_MUSIC    0
#define QUAVER_SPEED_PODCAST  1
#define QUAVER_SPEED_BRIEFING 2
#define QUAVER_SPEED_SOUND    3     /* SFS-T01: always 1x, not set */
#define QUAVER_SPEED_KINDS    4
#define QUAVER_BRIEFING_SHOW  "Daily Briefing"  /* its folder in /Podcasts */
struct track_event;
bool quaver_is_briefing(const char *path);
void quaver_briefing_track_finish(const struct track_event *ev);
void quaver_briefing_tick(void);
/* Now Playing, as it sees playback stop: true if the file's tracks now
 * play (it stays open) */
bool quaver_briefing_continue(void);
int quaver_speed_kind_of(const char *path);
/* DB-T14: Home's Daily Briefing, the hidden row above Settings. available:
 * a briefing is on the card (the folder is read once, and again after USB
 * or quaver_briefing_forget()); play: the latest plays alone, from its
 * saved position, as an episode picked in Podcasts does: GO_TO_WPS, or
 * GO_TO_ROOT if it couldn't (gone, or the playlist kept). */
bool quaver_briefing_available(void);
void quaver_briefing_forget(void);
int quaver_briefing_play(void);
/* %Qd / %Qg: a podcast list row's detail line ("2026-03-01 · 23 min
 * left", "3 new") and whether the episode is played; NULL / false in any
 * other list */
struct gui_synclist;
const char *quaver_podcasts_detail(const struct gui_synclist *l, int item,
                                   char *buf, size_t size);
bool quaver_podcasts_played(const struct gui_synclist *l, int item);
/* B1-T60, a show page (its episode list): %Qi, the header above it (1 the
 * description item is selected, 2 the newest episode is, else 0); %Qv /
 * %Qk, the show's cover (NULL if none), decoded when the page opened;
 * %Qe, line `line` of the description wrapped to `width` px in `font`,
 * "…" ending line `lines` if there's more (NULL past the end) */
int quaver_podcasts_header(const struct gui_synclist *l);
struct bitmap;
const struct bitmap *quaver_podcasts_cover(void);
/* B1-T64: %Qv in viewport vp asks for the cover; wps_display_images()
 * draws it there (after the text, before the images, as album art):
 * centred in the viewport, on its foreground colour (the theme's art
 * surface) if it isn't square */
struct viewport;
struct screen;
/* B1-T65: rounds the w x h box at x, y in the current viewport:
 * the part outside a rounded rectangle of radius r_x8 (1/8 px, up to
 * QUAVER_CORNER_R_MAX px, at most half the short side) is filled with
 * colour, its edge anti-aliased
 * over what's drawn there (apps/quaver_card.c) */
#define QUAVER_CORNER_R_MAX 15
void quaver_round_corners(struct screen *display, unsigned colour,
                          int x, int y, int w, int h, int r_x8);
/* B1-T66, %Cd%Qu(radius): %Qu marks its viewport; wps_display_images()
 * rounds the album art it has just drawn there (at x, y, w x h) in the
 * viewport's foreground colour (the page): the whole viewport if its
 * background is another colour (a surface card), else the art itself.
 * Then it forgets the mark when done with that viewport. */
void quaver_art_round_mark(const struct viewport *vp, int radius);
void quaver_art_round_draw(struct screen *display, struct viewport *vp,
                           int x, int y, int w, int h);
void quaver_art_round_done(const struct viewport *vp);
/* SFS-T08: a sound's tile, in place of the cover wherever a sound plays
 * (Line's Home card, its Now Playing): noart.bmp's tile, the accent
 * rounded by r_x8 (1/8 px) on bg, with a waveform in the ink on it, s x s
 * at x, y in the current viewport. %Qu in a viewport on the page (%Vb
 * the same as %Vf) where no album art was drawn draws it there while a
 * sound plays: the whole viewport, %Qu's radius (apps/quaver_card.c). */
void quaver_sound_tile(unsigned bg, int x, int y, int s, int r_x8);
void quaver_podcasts_cover_mark(const struct viewport *vp, int radius);
void quaver_podcasts_cover_draw(struct screen *display, struct viewport *vp);
const char *quaver_podcasts_desc_line(int line, int lines, int width,
                                      int font, char *buf, size_t size);
/* B1-T60: an episode's notes (the companion's "<file>.txt" next to it,
 * ".txt" in place of the audio extension),
 * for the Now Playing menu: whether it has them, and the viewer. The
 * viewer returns true for USB; hold BACK / hold MENU in it ask for Now
 * Playing / Home (quaver_hold_back_request(), quaver_home_request()). */
bool quaver_podcasts_has_notes(const char *path);
bool quaver_podcasts_show_notes(const char *path);

/* B1-T60: the text viewer, apps/quaver_textview.c. Full screen in the
 * theme: `title` large, `meta` (a date and duration, or NULL) small under
 * it, then `text` wrapped to the screen, scrolled by the wheel. BACK and
 * MENU close it; hold BACK asks for Now Playing, hold MENU for Home (as
 * above). True for USB. */
bool quaver_text_viewer(const char *title, const char *meta,
                        const char *text);
bool quaver_text_viewer_open(void);    /* one is showing (no nesting) */
/* apps/quaver_podcasts.c: a text file into buf (NUL-ended, no CRs; false
 * if missing or empty), and B1-T59's sidecar split: two header lines into
 * *l1 and *l2, the text after the blank line returned (NULL if none) */
bool quaver_read_text(const char *path, char *buf, size_t size);
const char *quaver_split_sidecar(char *buf, const char **l1, const char **l2);

/* Sleep & Focus Sounds (SFS-T01), apps/quaver_sounds.c: /Sounds on the
 * card, a Home item (hidden without sounds: available, read once and
 * again after USB or forget), its screen, and Sounds' Now Playing (any
 * way into Now Playing while a sound plays, root_menu.c's
 * quaver_open_now_playing(); BACK returns where it was opened from as the
 * WPS does, GO_TO_PREVIOUS_BROWSER, SFS-T12). tick: each action update (the loop's
 * copies, the timer's fade); was_last: the playlist is a sound's (not
 * resumed at power on). */
bool quaver_is_sound(const char *path);
/* SM-T09: path past a volume's prefix ("/<microSD0>/Sounds/x" is
 * "/Sounds/x"): dircache's spelling of the playlist's tracks */
const char *quaver_path_unvolumed(const char *path);
bool quaver_sounds_available(void);
void quaver_sounds_forget(void);
int quaver_sounds_screen(void);
int quaver_sounds_now_playing(void);
bool quaver_sounds_playing(void);
bool quaver_sounds_was_last(void);
/* SM-T03: the name of the mix that played last (the playlist still a
 * sound's, the mix still saved), else NULL: the cards show it in place of
 * its first sound's name */
const char *quaver_sounds_last_mix(void);
/* SFS-T05: a file in /Sounds by the name the list shows ("01 Brown
 * noise.flac" is "Brown noise"; the companion's sounds.DisplayName()) */
const char *quaver_sound_name(const char *file, char *buf, size_t size);
/* SFS-T05: the parent's remove of one sound while all sounds are allowed:
 * all off, then each other sound on the card on by name */
bool quaver_sounds_kids_remove(const char *name);
void quaver_sounds_init(void);
void quaver_sounds_track_change(const struct track_event *ev); /* B-T19 */
void quaver_mix_track_change(const struct track_event *ev);    /* B-T19 */
void quaver_sounds_tick(void);
/* SM-T01: play a file in /Sounds by name, as OK on it in the list does
 * (its loop, the timer); a mix's first layer */
bool quaver_sounds_play_file(const char *file);

/* Mixes (SM-T01), apps/quaver_mix.c: several Sounds at once, each at its
 * own level. Layer 0 plays through playback as a Sound does (its loop,
 * Now Playing, the volume, the timers); layers 1.. are decoded here and
 * played on one more mixer channel that follows playback's pause and
 * stop. file: a name in /Sounds; level 0..100. play: replaces whatever
 * plays, as playing a Sound does; current: NULL if no mix plays;
 * layer_ok: the file's format can be a layer after the first (FLAC or
 * WAV, 44.1 kHz, 1-2 channels), any Sound can be the first. SM-T02
 * (storage) and SM-T03 (UI) build on this. */
#ifdef QUAVER_MIX_TEST     /* the cap's measurement: test builds only */
#define QUAVER_MIX_MAX_LAYERS  12
void quaver_mix_test(const char *file);
#else
#define QUAVER_MIX_MAX_LAYERS  6    /* provisional until measured (SM-T01) */
#endif
struct quaver_mix_layer { char file[64]; unsigned char level; };
struct quaver_mix {
    char name[32];
    int count;
    struct quaver_mix_layer layer[QUAVER_MIX_MAX_LAYERS];
};
bool quaver_mix_play(const struct quaver_mix *m);
void quaver_mix_set_level(int i, int level);
const struct quaver_mix *quaver_mix_current(void);
bool quaver_mix_layer_ok(const char *file);
/* the mix ends, its first layer playing on alone (a Sound picked alone) */
void quaver_mix_stop(void);
/* SM-T10: the mix whose first layer path is (SM-T09's path rule), playing
 * or being started by quaver_mix_play() (playlist_start() asks Kids Mode
 * about the track before the mix is current), else NULL */
const struct quaver_mix *quaver_mix_of(const char *path);
/* the layers after the first ducked 12 dB, as pcmbuf's soft mode does the
 * first (the Pomodoro's chime, PT-T12) */
void quaver_mix_duck(bool on);

/* SM-T02, apps/quaver_mixes.c: the saved mixes, QUAVER_DATA_DIR
 * "/mixes.cfg" (the file in docs/quaver/DESIGN.md, "Sound Mixes: the saved
 * mixes"). Read at first use and again after USB (forget); each change is
 * written at once, through a temp file. Up to QUAVER_MIXES_MAX, all static.
 * save: i = -1 adds; returns its index, -1 if refused (no name, a name
 * taken, a bad layer, full) or not written (then nothing changed).
 * name_taken: by another mix than except (-1: any), ignoring ASCII case.
 * layer_missing: its file isn't in /Sounds (the layer is kept, so the mix
 * plays the rest and the file may come back). Any thread. */
#define QUAVER_MIXES_MAX 32
int  quaver_mixes_count(void);
bool quaver_mixes_get(int i, struct quaver_mix *out);
int  quaver_mixes_save(int i, const struct quaver_mix *m);
bool quaver_mixes_delete(int i);
bool quaver_mixes_name_taken(const char *name, int except);
bool quaver_mixes_layer_missing(const struct quaver_mix *m, int layer);
void quaver_mixes_forget(void);

/* B1-T62, apps/quaver_chapters.c: the playing episode's chapters (the
 * companion's "<file>.chapters", ".chapters" in place of the audio
 * extension: "<start_ms>\t<title>" lines), read once per episode in the
 * UI thread. quaver_chapters(): how many (0: none, or not an episode);
 * the one playing (-1 none) and a title; Prev / Next on Now Playing
 * (dir -1 / 1): true if a chapter skip did it, false to do as without
 * chapters; the Now Playing menu's Chapters list (true for USB; OK seeks
 * and asks for Now Playing, quaver_hold_back_request()); its rows' %Qd
 * ("Playing" on the chapter playing, NULL in other lists) */
int quaver_chapters(void);
int quaver_chapter_current(void);
const char *quaver_chapter_title(int i);
bool quaver_chapter_skip(int dir);
bool quaver_chapters_screen(void);
const char *quaver_chapters_detail(const struct gui_synclist *l, int item);
/* One line of s wrapped to width px in font: its length in *len (a new
 * line ends it; it breaks at a space, or in a word longer than the line);
 * returns where the next starts */
const char *quaver_wrap_line(const char *s, int width, int font, size_t *len);
/* buf (size bytes) cut to end in "…" within width px in font */
void quaver_ellipsize(char *buf, size_t size, int width, int font);

/* The theme's look, for Quaver's own full screens (apps/quaver_sleep.c) */
struct quaver_look {
    int style;          /* enum quaver_theme */
    bool dark;
    unsigned fg, bg, acc, ink, muted, track;    /* ink: on the accent */
};
void quaver_get_look(struct quaver_look *l);
/* a font already loaded (a theme's %Fl), by path; FONT_UI if none: no
 * file access, no allocation (B1-T31) */
int quaver_loaded_font(const char *path);

/* B1-T79, apps/quaver_splash.c: splashf() and splash_progress() hand a
 * message over (total > 0: a progress bar). A toast if it has a time and
 * isn't an error or busy, else a panel; false if it can't draw it (the
 * stock box then). A toast takes the caller's ticks itself. */
#include <stdarg.h>
bool quaver_splash(int ticks, int current, int total, const char *fmt, va_list ap);
/* B1-T80, the same file: yesno.c's question (its text_message lines;
 * tmo_default 1 yes, 2 no, else 0) and the message after the answer. False:
 * the stock drawing. */
bool quaver_yesno(const char **lines, int n, int tmo_default, long end_tick);
bool quaver_yesno_result(const char **lines, int n);
/* BSA-T07, the same file: the panel with a few options in a row (at most
 * QUAVER_CHOICES_MAX; the wheel moves, OK picks) and "BACK <dismiss>"
 * under them (dismiss NULL: none shown, BACK still dismisses). Blocks until
 * answered: the index picked, QUAVER_CHOICES_DISMISSED, or
 * QUAVER_CHOICES_STOCK when it can't be drawn (another theme or screen,
 * another message up), for the caller to ask another way. */
#define QUAVER_CHOICES_MAX       4
#define QUAVER_CHOICES_DISMISSED (-1)
#define QUAVER_CHOICES_STOCK     (-2)
int quaver_choices(const char **lines, int n, const char *const *opts,
                   int nopts, int selected, const char *dismiss);
/* B1-T82, apps/quaver_keyboard.c: the ring keyboard, from kbd_input()
 * (apps/recorder/keyboard.c) when the caller has no layout of its own.
 * text is UTF-8, edited in place, at most buflen - 1 bytes; 0 accepted
 * (hold OK), -1 cancelled (BACK with the text empty, or POWER). */
int quaver_kbd_input(char *text, int buflen);

#ifdef QUAVER_BLUETOOTH
/* B-T02: Bluetooth, Settings → Bluetooth (docs/quaver/DESIGN.md,
 * "Settings → Bluetooth"). Only built with QUAVER_BLUETOOTH, off in normal
 * builds. The stack (docs/quaver/BLUETOOTH.md) implements the stack's side;
 * until it exists (QUAVER_BT_STACK undefined) apps/quaver_bt_ui.c has a
 * fake one for the simulator. UI thread unless it says. */
#define QUAVER_BT_NAME_MAX    40
#define QUAVER_BT_DEVICES_MAX 16
enum quaver_bt_power {
    QUAVER_BT_OFF, QUAVER_BT_TURNING_ON, QUAVER_BT_ON, QUAVER_BT_TURNING_OFF
};
enum quaver_bt_link {           /* a device's connection */
    QUAVER_BT_IDLE, QUAVER_BT_CONNECTING, QUAVER_BT_CONNECTED,
    QUAVER_BT_DISCONNECTING, QUAVER_BT_PAIRING
};
struct quaver_bt_device {
    uint8_t addr[6];
    char name[QUAVER_BT_NAME_MAX];  /* UTF-8, as the device gives it */
    bool paired;                    /* remembered (My devices); else found */
    uint8_t link;                   /* enum quaver_bt_link */
    bool apple;                     /* B-T16: AirPods or Beats (its Device
                                     * ID's vendor is Apple), once seen */
    bool ear_pause;                 /* B-T16: "Pause when an AirPod is
                                     * removed", on unless turned off */
};
enum quaver_bt_event_kind {
    QUAVER_BT_EV_CHANGED,       /* on/off or the list changed: redraw */
    QUAVER_BT_EV_CONNECTED,     /* a toast each */
    QUAVER_BT_EV_DISCONNECTED,
    QUAVER_BT_EV_FAILED,        /* a connection gave up */
    QUAVER_BT_EV_CONFIRM,       /* numeric comparison: answer it with
                                 * quaver_bt_confirm() */
    QUAVER_BT_EV_ON_FAILED,     /* B-T13: turning on failed; name: the step
                                 * ("patch"), for "Bluetooth couldn't start
                                 * (patch)" */
};
struct quaver_bt_event {
    uint8_t kind;               /* enum quaver_bt_event_kind */
    uint8_t addr[6];
    char name[QUAVER_BT_NAME_MAX];
    uint32_t passkey;           /* CONFIRM: the six digits both show */
};
/* the stack's side. power(): also sets and saves the "bluetooth" setting
 * (off by default; the stack turns it on at boot when it's on). devices():
 * the remembered ones first, then those the search found; none while off.
 * search(): looks for others while the screen shows (true), stops (false).
 * connect / disconnect / forget / pair / confirm: by address, answered
 * later with events and the devices' links. */
void quaver_bt_power(bool on);
int  quaver_bt_power_state(void);           /* enum quaver_bt_power */
int  quaver_bt_devices(struct quaver_bt_device *out, int max);
void quaver_bt_search(bool on);
bool quaver_bt_searching(void);
void quaver_bt_connect(const uint8_t *addr);
void quaver_bt_disconnect(const uint8_t *addr);
void quaver_bt_forget(const uint8_t *addr);
void quaver_bt_pair(const uint8_t *addr);
void quaver_bt_confirm(const uint8_t *addr, bool yes);
/* the UI's side, apps/quaver_bt_ui.c. post(): an event for the screen, from
 * any thread (eight queued; the oldest goes). screen(): Settings →
 * Bluetooth, a menu function's result. menu_text(): Settings' row,
 * "Bluetooth: Off", "On" or "Connected to <name>". */
void quaver_bt_post(const struct quaver_bt_event *ev);
int  quaver_bt_screen(void);
/* B1-T91: the status bar's icon, %QB: 0 off, 1 on (turning on or off,
 * searching, connecting), 2 a device connected. UI thread. */
int  quaver_bt_status(void);
const char *quaver_bt_menu_text(char *buf, size_t size);

/* B-T07: the real backend, apps/quaver_bt_devices.c (pairing, remembered
 * devices, the reconnect policy), replaces the UI's fake: on the player
 * (over Bluedroid, B-T03: apps/quaver_bt_gap.c), and in the simulator with
 * QUAVER_BT_SIM_STACK (a simulated stack, apps/quaver_bt_fakegap.c). */
#if !defined(SIMULATOR) || defined(QUAVER_BT_SIM_STACK)
#define QUAVER_BT_STACK
#endif

/* The stack's lifecycle calls these: start once the stack is up (loads the
 * remembered devices, goes connectable, pages the last one), stop before
 * it goes down (nothing left running or allocated). */
int quaver_bt_devices_start(void);  /* 0, or -1: nothing left running */
void quaver_bt_devices_stop(void);

/* B-T13, apps/quaver_bt_snoop.c: one line with the time into
 * /.quaver/bluetooth/log.txt (with Bluedroid's own), in every build:
 * the steps of turning on and where it failed. Never a key. begin(): at
 * each on, keeps the file under 512 KB (the last as log-old.txt).
 * snoop_start()/stop(): the HCI debug log (/.rockbox/bluetooth/debug),
 * from before the stack starts until after it has stopped, so it covers
 * the patch download and Bluedroid's init. */
void quaver_bt_log(const char *fmt, ...)
    __attribute__((format(printf, 1, 2)));
void quaver_bt_log_begin(void);
bool quaver_bt_snoop_start(void);
void quaver_bt_snoop_stop(void);

/* Between the device manager and the stack's GAP side (on the player
 * apps/quaver_bt_gap.c over Bluedroid; in the sim apps/quaver_bt_fakegap.c).
 * Addresses: 6 bytes, most significant first, as shown. */
enum quaver_bt_gap_ev_kind {
    QUAVER_BT_GAP_FOUND,        /* an inquiry result: name ("" unknown), rssi */
    QUAVER_BT_GAP_SEARCH_DONE,
    QUAVER_BT_GAP_CONNECTED,    /* A2DP open: the device is connected */
    QUAVER_BT_GAP_CONNECT_FAILED,   /* a connect gave up: reason (HCI) */
    QUAVER_BT_GAP_DISCONNECTED, /* after CONNECTED: reason (HCI; 0: the
                                 * profile only, the link still up) */
    QUAVER_BT_GAP_CONFIRM,      /* SSP user confirmation: num, just_works */
    QUAVER_BT_GAP_BONDED,       /* authentication done, the key stored */
    QUAVER_BT_GAP_NAME,         /* a remote name, read later */
    QUAVER_BT_GAP_VENDOR,       /* B-T16: its Device ID read: apple */
};
struct quaver_bt_gap_event {
    uint8_t kind;               /* enum quaver_bt_gap_ev_kind */
    uint8_t addr[6];
    uint8_t reason;
    bool just_works;
    int8_t rssi;
    uint32_t num;
    char name[QUAVER_BT_NAME_MAX];
    bool apple;                 /* VENDOR */
};
struct quaver_bt_gap_ops {
    void (*set_connectable)(bool on);   /* page scan; inquiry scan stays off */
    void (*discover)(bool on);          /* an inquiry, with names */
    void (*connect)(const uint8_t *addr);   /* page and open A2DP; pairs
                                               (SSP) if there's no key */
    void (*disconnect)(const uint8_t *addr);
    void (*ssp_reply)(const uint8_t *addr, bool yes);
    void (*remove_bond)(const uint8_t *addr);
    void (*tick)(void);         /* may be NULL: the manager's thread, at
                                   least four times a second */
};
/* the GAP side: start registers its callbacks and returns its calls, stop
 * unregisters them (no events after it returns) */
const struct quaver_bt_gap_ops *quaver_bt_gap_start(void);
void quaver_bt_gap_stop(void);
/* the GAP side's events, from any thread but an interrupt */
void quaver_bt_devices_event(const struct quaver_bt_gap_event *ev);

/* Between the device manager's GAP side and A2DP (B-T08). The manager
 * decides when to connect: A2DP never retries on its own. connect: page
 * and open A2DP (pairing first if there's no key); disconnect: close it
 * and the link. a2dp_state(): every A2DP connection's change, incoming
 * ones too (headphones out of their case), from any thread but an
 * interrupt. */
void quaver_bt_a2dp_connect(const uint8_t *addr);
void quaver_bt_a2dp_disconnect(const uint8_t *addr);
void quaver_bt_devices_a2dp_state(const uint8_t *addr, bool connected);
/* B-T16: a remembered device's "Pause when an AirPod is removed" (UI
 * thread; saved), and the same for any thread, as last saved: true for a
 * device that isn't remembered */
void quaver_bt_set_ear_pause(const uint8_t *addr, bool on);
bool quaver_bt_ear_pause(const uint8_t *addr);

/* B-T08: AVRCP target, apps/quaver_bt_avrcp.c (docs/quaver/DESIGN.md,
 * "Bluetooth: headphone controls"). The stack's AVRCP binding calls these
 * from its own thread; they queue, and SYS_QUAVER_BT has the UI thread act
 * (default_event_handler(), apps/misc.c): Play (resumes; nothing while
 * playing), Pause and Stop (pause), Next and Prev (as Now Playing's,
 * chapters first), FFWD and REW (10 s), volume up and down (headphones
 * without absolute volume). SYS_QUAVER_BT: beside SYS_QUAVER_KIDS. */
enum quaver_bt_key {
    QUAVER_BT_KEY_PLAY, QUAVER_BT_KEY_PAUSE, QUAVER_BT_KEY_STOP,
    QUAVER_BT_KEY_NEXT, QUAVER_BT_KEY_PREV, QUAVER_BT_KEY_FFWD,
    QUAVER_BT_KEY_REW, QUAVER_BT_KEY_VOL_UP, QUAVER_BT_KEY_VOL_DOWN
};
enum quaver_bt_play { QUAVER_BT_STOPPED, QUAVER_BT_PLAYING, QUAVER_BT_PAUSED };
enum quaver_bt_note {           /* what changed, for the headphones */
    QUAVER_BT_NOTE_STATUS,      /* playing, paused, stopped */
    QUAVER_BT_NOTE_TRACK        /* another track */
};
struct quaver_bt_now {          /* what plays, for the headphones' display */
    uint8_t status;             /* enum quaver_bt_play */
    uint32_t pos_ms, len_ms;
    int track, tracks;          /* 1-based in the playlist; its length */
    char title[64], artist[64], album[64];  /* UTF-8; title: else the file */
};
struct quaver_bt_avrcp_ops {    /* the binding's, called in the UI thread
                                 * (set_absvol) or in poll()'s (notify) */
    void (*set_absvol)(int v);  /* the headphones' volume, 0-127 */
    void (*notify)(int note);   /* enum quaver_bt_note, if they asked */
};
/* the binding's side, any thread. bind(): as AVRCP connects; NULL as it
 * goes. key(): a passthrough command, enum quaver_bt_key; a press acts.
 * absvol_peer(): the headphones take absolute volume (they registered for
 * its notification). absvol(): their volume changed, 0-127. now(): what
 * plays. poll(): from the stack's timer, about once a second: notifies. */
void quaver_bt_avrcp_bind(const struct quaver_bt_avrcp_ops *ops);
void quaver_bt_avrcp_key(int key, bool pressed);
void quaver_bt_avrcp_absvol_peer(bool supported);
void quaver_bt_avrcp_absvol(int v);
void quaver_bt_avrcp_now(struct quaver_bt_now *out);
void quaver_bt_avrcp_poll(void);
void quaver_bt_avrcp_track_change(void); /* B-T19: quaver.c's handler */
/* A2DP (any thread): the stream to the headphones started or stopped;
 * a route change for the UI thread (enum quaver_bt_a2dp_ev) */
void quaver_bt_avrcp_streaming(bool on);
void quaver_bt_avrcp_a2dp(int ev);
/* the Bluetooth sink (any context): true, play at unity; the headphones
 * have the volume. Changes call setvol(). */
bool quaver_bt_absvol_active(void);
/* UI thread: SYS_QUAVER_BT; setvol()'s new volume */
void quaver_bt_avrcp_event(void);
void quaver_bt_on_volume(int vol);
/* the player's volume (sound units) <-> AVRCP's 0-127, linear in steps */
int  quaver_bt_absvol_to(int vol);
int  quaver_bt_absvol_from(int v);

/* B-T08: A2DP source, the glue, apps/quaver_bt_a2dp.c (docs/quaver/
 * DESIGN.md, "Bluetooth: A2DP audio"): a ring between the Bluetooth sink
 * (B-T04) and the stack's A2DP data path, and where the sound goes as the
 * stream opens, starts, suspends, closes or is lost. The stack's binding
 * calls these from any thread. open(): A2DP connected (44.1 kHz SBC
 * configured); the sink becomes Bluetooth's. started() / suspended(): the
 * stream's state, as AVDTP confirms it (ours or the headphones'). close():
 * gone, cleanly (back to the socket) or lost (paused first, B-T04's
 * policy). read(): the media task's PCM, 16-bit stereo, 44.1 kHz; returns
 * the frames there were, the rest is silence. poll(): the binding's timer,
 * every 200 ms, in a thread. */
struct quaver_bt_a2dp_ops {     /* the binding's; called from poll() */
    void (*start)(void);        /* AVDTP START */
    void (*suspend)(void);      /* AVDTP SUSPEND */
};
struct quaver_bt_a2dp_stats {
    int stream;                 /* 0 closed, 1 open, 2 starting, 3 started */
    unsigned long queued;       /* frames in the ring */
    unsigned long long frames;  /* read by the stack */
    unsigned long short_reads;  /* reads the ring couldn't fill while playing */
    unsigned long opens, starts, suspends;
};
enum quaver_bt_a2dp_ev {
    QUAVER_BT_A2DP_EV_OPEN, QUAVER_BT_A2DP_EV_CLOSE, QUAVER_BT_A2DP_EV_LOST
};
void quaver_bt_a2dp_open(const struct quaver_bt_a2dp_ops *ops);
void quaver_bt_a2dp_started(void);
void quaver_bt_a2dp_suspended(void);
void quaver_bt_a2dp_close(bool lost);
int  quaver_bt_a2dp_read(int16_t *out, int frames);
void quaver_bt_a2dp_poll(void);
void quaver_bt_a2dp_get_stats(struct quaver_bt_a2dp_stats *out);
void quaver_bt_a2dp_event(int ev);      /* UI thread, from SYS_QUAVER_BT */

/* B-T08: the binding to the stack, apps/quaver_bt_av.c (ESP-IDF's A2DP and
 * AVRCP API). up(): after quaver_bt_stack_on() returned 0, before
 * quaver_bt_devices_start(); down(): before quaver_bt_devices_stop() and
 * quaver_bt_stack_off(). Both from B-T04's quaver_bt_power() worker. It also has B-T07's quaver_bt_a2dp_connect() and
 * _disconnect() (declared with the device manager's, above), and tells the
 * manager every A2DP connection's change, the headphones' own included. */
void quaver_bt_av_up(void);
void quaver_bt_av_down(void);
/* B-T16: AirPods' ear detection over Apple's AAP, apps/quaver_bt_aap.c
 * (docs/quaver/BLUETOOTH.md, "B-T16"). up/down: with av_up/av_down.
 * link_up/link_down: A2DP's connection (the binding's thread); a Device ID
 * query a second later, and only if it says Apple, the AAP channel. poll:
 * the binding's timer, five times a second (the in-ear count, debounced,
 * to the UI thread). setting: the UI's toggle (opens or closes it while
 * connected). ear: UI thread (SYS_QUAVER_BT): the number of buds in the
 * ear, -1 unknown; pauses and resumes playback. */
void quaver_bt_aap_up(void);
void quaver_bt_aap_down(void);
void quaver_bt_aap_link_up(const uint8_t *addr);
void quaver_bt_aap_link_down(void);
void quaver_bt_aap_poll(void);
void quaver_bt_aap_setting(const uint8_t *addr, bool on);
void quaver_bt_aap_ear(int in_ear);
void quaver_bt_avrcp_ear(int in_ear);       /* to the UI thread */
unsigned quaver_bt_avrcp_changes(void);     /* playback's changes so far */
#if defined(SIMULATOR) && !defined(QUAVER_BT_STACK)
void quaver_bt_aap_sim_line(const char *s);
#endif
#if defined(SIMULATOR) && !defined(QUAVER_BT_STACK)
/* the simulator's stand-in for the stack (apps/quaver_bt_avrcp.c): its
 * thread, its log; the binding's callbacks driven by "esp ..." lines, its
 * data callback read as the stack's media task would (apps/quaver_bt_av.c) */
void quaver_bt_avrcp_sim_start(void);
void quaver_bt_sim_log(const char *fmt, ...);
void quaver_bt_av_sim_line(const char *s);
void quaver_bt_av_sim_tick(void);
int32_t quaver_bt_av_sim_data(uint8_t *buf, int32_t len);
#endif
#endif

/* Resume cards (B1-T57, apps/quaver_resume.c; the cards are B1-T58): the
 * player remembers the last music and the last podcast episode apart, across
 * power off, whatever played since. Home → Player still resumes whatever
 * played last (stock's resume).
 *
 * Music: the playlist music last played from (an album, an artist, a
 * playlist, Favourites, Shuffle All, Songs, a database view, a folder) with
 * its order and shuffle, its track and the position in it. Kept in
 * /.quaver/last-music.control (a copy of stock's playlist control file, so
 * stock's playlist_resume() restores it exactly) and
 * /.quaver/last-music.state (the track, position, context label), saved as
 * music stops being what plays (an episode starts, stop, USB, power off)
 * and every 30 s while it plays. Podcasts: the episode played last
 * (/.quaver/last-episode); its position is podcasts.state's.
 *
 * Both are UI-thread only. get() is cheap (a copy of what's kept in RAM; a
 * song's tags are read once, when the saved song changes), so a card can
 * call it as it draws; while its track plays, elapsed is the live one.
 * Nothing resumable (a fresh card, the music's playlist or every one of its
 * songs gone, the episode deleted): has is false, and the card is hidden.
 * A song gone since is skipped to the next one there. */
#define QUAVER_RESUME_TEXT 96
struct quaver_resume_info {
    bool has;               /* false: nothing to resume; the rest is empty */
    char title[QUAVER_RESUME_TEXT];  /* the song's title (else its file
                                        name); the episode's title */
    char artist[QUAVER_RESUME_TEXT]; /* the song's artist; the show */
    char album[QUAVER_RESUME_TEXT];  /* the song's album; the show */
    /* where it plays from, for the card's caption:
     * music: "<Album> · <Artist>" (an album's songs), "Playlist: <Name>"
     * (a playlist file), "Favourites", "Shuffle All", "Songs", "<Artist>", the
     * database view's or folder's name; "Music" when not known.
     * podcast: the show */
    char label[QUAVER_RESUME_TEXT];
    char path[MAX_PATH];    /* the song's or episode's file */
    /* a cover image file next to it (cover.jpg, folder.jpg …, as stock's
     * album art search finds it; the show's cover.jpg), "" if none: the
     * song's embedded art is then the only art (read it from path) */
    char cover[MAX_PATH];
    unsigned long elapsed;  /* ms into the track: where play starts */
    unsigned long length;   /* ms, 0 if not known */
    int index;              /* music: the track's place in the playlist's
                               play order, from 0; podcast: 0 */
    int count;              /* music: the playlist's length; podcast: 1 */
    bool played;            /* podcast: played to its end (it then starts
                               from 0); music: false */
};
/* Fills *info and returns info->has. */
bool quaver_resume_music_get(struct quaver_resume_info *info);
bool quaver_resume_podcast_get(struct quaver_resume_info *info);
/* Plays it: the music's playlist restored with the same order and shuffle,
 * from the saved track and position (a song gone since: the next one
 * there), at the music speed (B1-T52); the episode alone from its saved
 * position, at the podcast speed. If it's what plays already (or is
 * paused) it carries on. Saves the music first if music plays. Asks
 * before erasing a changed playlist, as stock does (warn_on_pl_erase()).
 * Returns GO_TO_WPS (it plays: show Now Playing) or GO_TO_PREVIOUS (it
 * didn't: has is false now; the question was answered No; or BACK left the
 * wait while a database commit holds the memory, UTL-T22, and it finishes
 * in the background). */
int quaver_resume_music_play(void);
int quaver_resume_podcast_play(void);
/* B1-T74: what Home's Player resumes while nothing plays, exactly what
 * wpsscrn() (root_menu.c) does on OK: stock's resume track (a song, an
 * episode, the briefing) at the position it starts from, or the last sound
 * if a sound played last (title: its name; no length; OK opens Sounds).
 * NULL while something plays, and when there's nothing to resume (a new
 * card, a finished playlist, the file gone, or Kids Mode doesn't allow
 * it). UI thread. Cheap: the files are looked at again only when the
 * answer may have changed; serial changes when they were. */
const struct quaver_resume_info *quaver_resume_last(void);
unsigned int quaver_resume_last_serial(void);
/* Changes whenever either one's info changes (a save, a play, USB): a
 * card drawn from get() needs drawing again. */
unsigned int quaver_resume_generation(void);
/* Its hooks: quaver_init() (boot: the files read, gone songs skipped),
 * the action update (the music followed), quaver.c's TRACK_FINISH handler
 * (a song's position as it stops; audio thread), after USB, and
 * apps/quaver_podcasts.c: an episode starts (_episode_started), is about
 * to replace the playlist (_music_save: the music kept first), or its
 * position is saved (_changed). Whatever replaces the playlist with a Sound
 * (apps/quaver_sounds.c, and a mix's layer 0, SM board) calls _music_save
 * first too; Sounds (/Sounds) are never kept as the music or the episode
 * (SFS-T11). */
void quaver_resume_init(void);
void quaver_resume_tick(void);
void quaver_resume_track_finish(const struct track_event *ev);
void quaver_resume_after_usb(void);
void quaver_resume_music_save(void);
void quaver_resume_episode_started(const char *path);
void quaver_resume_changed(void);
/* apps/quaver_podcasts.c for the podcast card: an episode's title, show,
 * cover and saved position into *info (false: not an episode, or gone),
 * and playing one as OK on it does */
bool quaver_podcasts_episode(const char *path, struct quaver_resume_info *info);
bool quaver_podcasts_play(const char *path);

/* The resume cards at the top of Music and Podcasts (B1-T58),
 * apps/quaver_card.c: the first item of Music's own list (the database's
 * root, apps/tagtree.c) and of Podcasts' shows, when there is something to
 * resume. The skins draw it: %Qc(offset) the item is the card, %Qa it has
 * a cover, %Qw draws the cover, %Qo a rounded border, %Qp the progress;
 * its %LT is the title and its %Qd the second line. */
enum {
    QUAVER_CARD_NONE = 0,
    QUAVER_CARD_MUSIC,
    QUAVER_CARD_PODCAST,
    QUAVER_CARD_LAST,       /* B1-T74: Home's, quaver_resume_last() */
    QUAVER_CARD_KINDS
};
#define CARD_ART          44   /* the cover, px (Line and Orbit) */
#define CARD_ART_LAST     78   /* Home's, as its playing art (Line's %Cl) */
#define CARD_BORDER_W     2    /* %Qo's border, px */
#define CARD_BORDER_R_X8  (10 * 8)  /* its corner radius, 1/8 px */
#define QUAVER_CUSTOMACTION_RESUME 0x72  /* Music's card (apps/tree.c) */
/* reads what to resume (a page opens): true if the page has a card */
bool quaver_card_load(int kind);
bool quaver_card_valid(int kind);
const char *quaver_card_title(int kind);
/* OK on the card: B1-T57's play(): GO_TO_WPS (it plays), GO_TO_ROOT (USB)
 * or GO_TO_PREVIOUS (it couldn't) */
int quaver_card_play(int kind);
struct gui_synclist;
struct screen;
struct viewport;
int quaver_card_kind(const struct gui_synclist *l);  /* the list's card */
bool quaver_card_at(const struct gui_synclist *l, int item);
const char *quaver_card_detail(const struct gui_synclist *l, int item);
bool quaver_card_has_cover(const struct gui_synclist *l);
enum { QUAVER_CARD_DRAW_COVER, QUAVER_CARD_DRAW_BORDER, QUAVER_CARD_DRAW_PROGRESS };
void quaver_card_draw(int what, const struct gui_synclist *l,
                      struct screen *display, struct viewport *vp);
/* B1-T74: Home's cover while nothing plays: kept from playback's album art
 * as it plays, else read from the card once Home is on the screen, then
 * Home is drawn again (last_tick: each action update). NULL: none (yet).
 * _forget: after USB, the file may be another. */
struct bitmap;
struct bitmap *quaver_card_last_art(void);
void quaver_card_last_tick(void);
void quaver_card_last_forget(void);
/* the lists with a card: Music's root (apps/tree.c), Podcasts' shows */
bool quaver_tree_card(const struct gui_synclist *l);
bool quaver_podcasts_card(const struct gui_synclist *l);

/* Kids Mode (KM-T01), apps/quaver_kids.c: only the music and podcasts the
 * companion (or the parent, on the player) allowed, a volume cap, a daily
 * time limit and bedtime. Turning it on is free; leaving it needs the PIN.
 * The files and the PIN hash: docs/quaver/DESIGN.md, "Kids Mode".
 *
 * UI thread only, except quaver_kids_active(). None of it allocates, so all
 * of it may be called while music plays. */
#define QUAVER_KIDS_CFG       QUAVER_DATA_DIR "/kids.cfg"       /* companion's */
#define QUAVER_KIDS_STATE     QUAVER_DATA_DIR "/kids.state"     /* player's */
#define QUAVER_KIDS_EDITS     QUAVER_DATA_DIR "/kids-edits.txt" /* player adds,
                                                          companion merges */
/* posted to the button queue when a limit stops playback; every screen
 * hands it to default_event_handler() (apps/misc.c), which shows why */
#define SYS_QUAVER_KIDS       MAKE_SYS_EVENT(SYS_EVENT_CLS_MISC, 0x51)
/* B-T08: the headphones' buttons and A2DP's route changes, queued for the
 * UI thread (apps/quaver_bt_avrcp.c); only posted with QUAVER_BLUETOOTH */
#define SYS_QUAVER_BT         MAKE_SYS_EVENT(SYS_EVENT_CLS_MISC, 0x52)

enum quaver_kids_kind {
    QUAVER_KIDS_PLAYLIST = 0,   /* name: "/Playlists/Bedtime.m3u8" */
    QUAVER_KIDS_ALBUM,          /* artist: the album artist; name: the album */
    QUAVER_KIDS_ARTIST,         /* name: the artist (or album artist) */
    QUAVER_KIDS_PODCAST,        /* name: the show's folder in /Podcasts */
    QUAVER_KIDS_SOUND,          /* SFS-T05: name: a sound's display name */
    QUAVER_KIDS_SOUNDS,         /* SFS-T05: all of /Sounds; name "" */
    QUAVER_KIDS_MIX,            /* SM-T10: name: a saved mix's name */
    QUAVER_KIDS_MIXES,          /* SM-T10: all saved mixes; name "" */
    QUAVER_KIDS_KINDS
};
struct quaver_kids_item {
    int kind;                   /* enum quaver_kids_kind */
    const char *name;
    const char *artist;         /* albums; "" for the other kinds */
};

/* Kids Mode is on. Cheap: a flag in RAM. */
bool quaver_kids_active(void);
/* A 4-digit PIN is set, in kids.cfg or on the player (without one it can't be turned on) */
bool quaver_kids_has_pin(void);
/* Turns it on (true at once if it was on) or off, saves that, and applies
 * or lifts the limits. On needs a PIN: false, and nothing
 * changes, without one; it stops what plays if that isn't allowed. Off
 * doesn't ask for the PIN: call quaver_kids_pin_prompt() first, or use
 * quaver_kids_leave(). The screens above should then go Home
 * (quaver_home_request()). */
bool quaver_kids_set(bool on);
/* The way out: the PIN screen, then "Leave Kids Mode" or "Change PIN"
 * (KM-T05). True once it's off; false after changing the PIN. */
bool quaver_kids_leave(void);
/* Home's Kids Mode row (KM-T02). While off it's a list: turn it on (it asks
 * first, with how much is allowed, and has a PIN set if there's none) and
 * change or set the PIN (KM-T05); while on it is quaver_kids_leave(). Goes
 * Home after turning it on or off. MENU_ATTACHED_USB if USB was plugged in
 * at the list or the question, GO_TO_PREVIOUS_MUSIC for hold BACK in its
 * menu (SFS-T12: Now Playing), else 0. */
int quaver_kids_screen(void);

/* The PIN dial, full screen: the wheel moves round the digits, OK enters
 * one, BACK deletes the last or, with none, cancels. why is drawn in the
 * ring ("Leave Kids Mode"), up to about 30 characters on two lines. True if
 * the PIN was right, or if none is set; false if cancelled or USB was
 * plugged in (the USB screen has then run). Five wrong tries, counted over
 * restarts, make it wait a minute. */
bool quaver_kids_pin_prompt(const char *why);

/* What's allowed: kids.cfg's list with kids-edits.txt on top, in the files'
 * order. Works with Kids Mode off too (for the parent's add and remove).
 * The strings stay valid until quaver_kids_generation() changes (an edit,
 * or USB): read the items again then. */
int quaver_kids_count(int kind);
bool quaver_kids_item(int kind, int i, struct quaver_kids_item *item);
unsigned int quaver_kids_generation(void);
/* The item itself is on the list, ignoring case (A to Z) */
bool quaver_kids_listed(int kind, const char *name, const char *artist);
/* SFS-T05: the sound with this display name may play: it, or all sounds,
 * is on the list */
bool quaver_kids_sound_allowed(const char *name);
/* SM-T10: the saved mix with this name may play: it, or all mixes, is on
 * the list. Its sounds needn't be: a playing allowed mix's first layer
 * is allowed by the mix (quaver_mix_of()), the others aren't asked about. */
bool quaver_kids_mix_allowed(const char *name);
/* A track may play: its show is allowed; or its album, artist or album
 * artist (from its tags) is; or it's in an allowed playlist; or, in
 * /Sounds, the sound is (quaver_kids_sound_allowed()). Says what the
 * list says whether or not Kids Mode is on. path is absolute. Reads the
 * file's tags and perhaps the playlists when the answer isn't known yet:
 * for one track, not for each row of a list. */
bool quaver_kids_allows_track(const char *path);
/* The parent's quick add (true) and remove: changes the list now and adds
 * the line to kids-edits.txt for the companion. artist: albums only (the
 * album artist), else NULL. False while Kids Mode is on, or if the file
 * can't be written or the list is full. Already so: true, nothing
 * written. */
bool quaver_kids_edit(bool add, int kind, const char *name, const char *artist);

/* Seconds left to play today, -1 with no daily limit */
long quaver_kids_seconds_left(void);

/* Its hooks: quaver_init(), each action update, power off and USB;
 * quaver_kids_event() for SYS_QUAVER_KIDS (apps/misc.c); playlist_start() (apps/playlist.c) asks
 * quaver_kids_may_start() before it plays path */
void quaver_kids_init(void);
void quaver_kids_tick(void);
void quaver_kids_flush(void);       /* system_flush(): power off, USB */
void quaver_kids_after_usb(void);
void quaver_kids_event(void);
bool quaver_kids_may_start(const char *path);

/* Kids Mode's screens (KM-T02), apps/quaver_kids_ui.c. Home (apps/
 * root_menu.c): a Kids Mode row in its hidden part, above Settings (it's
 * quaver_kids_screen()); while Kids Mode is on, Home's items are the card,
 * Music (quaver_kids_music_screen()), Podcasts (the allowed shows only),
 * Sounds (the allowed sounds only, SFS-T05) and Leave Kids Mode; Music,
 * Podcasts and Sounds are hidden while nothing in them is allowed. */
#define QUAVER_KIDS_NAME       "Kids Mode"
#define QUAVER_KIDS_LEAVE_NAME "Leave Kids Mode"
/* Music: the allowed playlists, albums and artists on the card, A to Z.
 * Returns where to go (GO_TO_ROOT, GO_TO_WPS). Nothing on the card: "Nothing
 * here yet. Ask a grown-up." and Home. */
int quaver_kids_music_screen(void);
/* the allowed playlists, albums and artists, whether on the card or not:
 * Home hides Music without any */
int quaver_kids_music_rows(void);
/* %QK: 0 Kids Mode is off, 1 on, 2 on with nothing allowed (Home's card:
 * "Nothing here yet. Ask a grown-up.") */
int quaver_kids_home_state(void);
/* %Qd for Music's rows ("Playlist", "Album · <artist>", "Artist"); NULL
 * for another list's */
struct gui_synclist;
const char *quaver_kids_detail(const struct gui_synclist *l, int item,
                               char *buf, size_t size);
/* An artist (album NULL) or an album opened in the database browser
 * (apps/root_menu.c): GO_TO_PREVIOUS after BACK at its top, else where to */
int quaver_kids_browse(const char *artist, const char *album);
#ifdef HAVE_TAGCACHE
/* apps/tagtree.c for quaver_kids_browse(): the browser placed at Music →
 * Artists → artist (→ album), with BACK there leaving it (tree.c asks
 * _floor()); 0, -1 not in the database, -2 the database refused (a
 * commit). _close() puts it back at Music's top. _find(): the album's (or
 * the artist's) tag seek, as _open() needs, or -1 / -2; seeks: [artist,
 * album]. _row(): the album or artist a database row is, for the quick
 * add: its kind (QUAVER_KIDS_*), or -1 for another row. */
struct tree_context;
int quaver_tagtree_kids_open(struct tree_context *c, const char *artist,
                             const char *album);
bool quaver_tagtree_kids_floor(struct tree_context *c);
void quaver_tagtree_kids_close(struct tree_context *c);
int quaver_tagtree_kids_find(const char *artist, const char *album, int *seeks);
int quaver_tagtree_kids_row(struct tree_context *c, char *name, size_t name_size,
                            char *artist, size_t artist_size);
#endif
/* The parent's quick add on hold-OK menus while Kids Mode is off: the
 * menu's item is set first (_set(), the kind, the name as kids.cfg has it,
 * the album artist for an album); _valid() says whether to show the row
 * (an item, and Kids Mode off), _label() is "Add to Kids Mode" or "Remove
 * from Kids Mode", _toggle() does it (quaver_kids_edit()) and says so.
 * quaver_kids_menu(title): a menu of that one row (a podcast show's):
 * ACTION_REDRAW, ACTION_STD_CANCEL (Home asked for) or ACTION_TREE_WPS. */
void quaver_kids_target_set(int kind, const char *name, const char *artist);
bool quaver_kids_target_valid(void);
const char *quaver_kids_target_label(void);
bool quaver_kids_target_toggle(void);
int quaver_kids_menu(const char *title);

/* PT-T02: Pomodoro on Home, and back to it after idling elsewhere.
 * quaver_pomodoro_screen(), _running(): PT-T01's (apps/quaver_pomodoro.c).
 * quaver_pomodoro_open(): Home's Pomodoro row, and the way back: the
 * screen, marked open meanwhile. While a timer runs and the screen isn't
 * open, QUAVER_POMODORO_RETURN seconds with no button on a plain list (one
 * waiting in list_do_action(), quaver_jump_letter_timeout() says) or on
 * Now Playing open it from the action update, over what's there; never over
 * a yes/no, a text entry, the USB screen or a plugin, which don't wait
 * there. quaver_action_last_tick(): the last button's tick (apps/action.c). */
#define QUAVER_POMODORO_RETURN 30
void quaver_pomodoro_open(void);
/* PT-T15: a screen of Quaver's own about to wait for a button that the
 * way back may open over, as a list (Sounds' Now Playing); call it just
 * before its get_action(). It redraws all of itself on ACTION_REDRAW. */
void quaver_pomodoro_may_return(void);

/* SFS-T12: hold BACK toggles between the Pomodoro screen and the player
 * page (the WPS, or Sounds' Now Playing for a Sound), never stacking.
 * wanted: on a player page, with the action it got: that was hold BACK
 * and a timer exists; over_player: then the screen, over the page (which
 * leaves its theme first and draws everything again after). hold_back: the Pomodoro screen's hold BACK, then it
 * closes: over a player page that's all, else the player page is wanted:
 * np_take for Home's row (GO_TO_WPS), tree_wps_take in get_action() for
 * the list pomodoro_tick() opened it over (ACTION_TREE_WPS).
 * hold_back_held: a context with nothing for hold BACK returned it
 * (ACTION_UNKNOWN), once a hold; hold_back_eat: the rest of a hold that's
 * still down is ignored. */
bool quaver_pomodoro_wanted(int action);
void quaver_pomodoro_over_player(void);
void quaver_pomodoro_hold_back(void);
bool quaver_pomodoro_np_take(void);
bool quaver_tree_wps_take(void);
bool quaver_hold_back_held(int action);
void quaver_hold_back_eat(void);

/* PT-T04: the Pomodoro's time left at the top centre of every other
 * screen, in the clock's style. remaining: seconds (rounded up), -1 with no
 * timer; paused: PT-T01's (apps/quaver_pomodoro.c). left: it as the header
 * shows it, m:ss under an hour, h:mm:ss from one; NULL with no timer or
 * while its screen is open; *state 1 running, 2 paused, 0 none (%QF). A
 * tick task wakes the UI thread each second while it runs, so the header
 * counts every second (apps/quaver.c). header: the firmware-drawn screens'
 * own header (Sounds' Now Playing, the Sleep Timer): the time centred at
 * y in the 13 px caps font and the muted colour, nothing with no timer. */
int quaver_pomodoro_remaining(void);
bool quaver_pomodoro_paused(void);
const char *quaver_pomodoro_left(char *buf, size_t size, int *state);
#define QUAVER_HEADER_Y 8   /* Line's header text: the .sbs's and .wps's */
void quaver_pomodoro_header(int y, int font, unsigned colour, unsigned bg);
long quaver_action_last_tick(void);

#ifdef QUAVER_BLUETOOTH
/* B-T04: Bluetooth's sink (apps/quaver_bt.c, firmware/pcm_sink_bt.c).
 * quaver_bt_route(): all the mixer's output (playback, mixes, the chime,
 * beeps) to Bluetooth (true) or the headphone socket, carrying on from
 * where it was; the headphone amplifier is off while it's Bluetooth.
 * quaver_bt_disconnected(): the A2DP side's, as the link drops: paused
 * first if the policy says so (the default; quaver_bt_set_disconnect_policy
 * replaces it, NULL for the default), then the socket. quaver_bt_init():
 * at start, the stub encoder (and its test, /.quaver/bt-test.txt). */
void quaver_bt_init(void);
bool quaver_bt_route(bool bt);
bool quaver_bt_routed(void);
void quaver_bt_disconnected(void);
void quaver_bt_set_disconnect_policy(bool (*pauses)(void));
/* B-T09: USB connected, shutdown (apps/misc.c's system_flush()): Bluetooth
 * off there and then, the setting kept; resume (system_restore()): on
 * again if the setting is on. quaver_bt_power() (above) is the toggle's. */
void quaver_bt_suspend(void);
void quaver_bt_resume(void);
/* B-T03, apps/quaver_bt_stack.c: the Bluetooth host stack, Espressif's
 * Bluedroid (lib/bluedroid, docs/quaver/BLUETOOTH.md), under the Bluetooth
 * API above (quaver_bt_power() and the rest, apps/quaver_bt.c), which
 * starts and stops it. on(): one allocation for all of it, the controller
 * up (bt_hci_transport.h), Bluedroid's threads and init, then GAP (the
 * name; scan mode and security are B-T07's), AVRCP controller and target
 * and A2DP source, with no callbacks (their owners register them after
 * on()); blocks
 * until done (a second or so with the patch download). 0, or a
 * QUAVER_BT_STACK_ERR_ (BUSY: a database commit holds the memory;
 * CONTROLLER: the transport's BT_ERR_ is logged). off(): all of it undone
 * and the memory freed; nothing is allocated while off. Both from one
 * thread at a time. report(): the RAM figures into fd. failed_at() (B-T13):
 * the step the last on() failed at, short, for a message ("memory",
 * "controller", "init", "enable", "gap", "avrcp", "a2dp", "a2dp init"), or
 * NULL; on() also writes it, with its error, to log.txt. */
enum quaver_bt_stack_state {
    QUAVER_BT_STACK_OFF, QUAVER_BT_STACK_STARTING,
    QUAVER_BT_STACK_ON, QUAVER_BT_STACK_STOPPING,
};
#define QUAVER_BT_STACK_ERR_BUSY        (-2)
#define QUAVER_BT_STACK_ERR_MEMORY      (-3)
#define QUAVER_BT_STACK_ERR_CONTROLLER  (-4)
#define QUAVER_BT_STACK_ERR_STACK       (-5)
int  quaver_bt_stack_on(void);
void quaver_bt_stack_off(void);
enum quaver_bt_stack_state quaver_bt_stack_state(void);
void quaver_bt_stack_report(int fd);
const char *quaver_bt_stack_failed_at(void);
#ifdef SIMULATOR
/* B-T03, apps/quaver_bt_test.c: the sim's test hook, started once by
 * quaver_bt_init(): "on", "off" or "report" in /.quaver/bt-stack-test.txt
 * starts or stops the stack, with the result and the RAM figures in
 * /.quaver/bt-stack-test.out. B-T10: "cycles <n>" runs n power cycles
 * through the stack and B-T08's A2DP side, idle, connected and streaming
 * in turn (QUAVER_BT_SIM_STACK builds, for B-T08's real A2DP path) */
void quaver_bt_test_init(void);
#ifdef QUAVER_BT_STACK
bool quaver_bt_test_headset(void);  /* B-T22: for the USB test */
#endif

/* B-T10, apps/quaver_bt_fakehci.c: the fake controller's headphones. On,
 * a page connects to them (an A2DP sink); off, a page times out */
struct quaver_bt_fake_stats {
    bool link, open, streaming;
    unsigned long media, connects, streams;
    unsigned long aap_opens, aap_handshakes, aap_notify_reqs; /* B-T16 */
};
void quaver_bt_fake_headset(bool on);
void quaver_bt_fake_headset_stats(struct quaver_bt_fake_stats *s);
/* B-T13: the fake answers one opcode as a real controller might: how 1,
 * Command Status "Unknown HCI Command"; 2, never; 0, normally again.
 * The hook's "odd <hex opcode> unknown|silent|off" */
void quaver_bt_fake_odd(uint16_t opcode, int how);
/* B-T23: the fake controller sends an event every tick while on, whatever
 * the host does (as a real one may at off); how many it has sent */
void quaver_bt_fake_chatter(bool on);
unsigned long quaver_bt_fake_chatter_sent(void);
/* B-T16: the headphones' maker: 0 another (no AAP), 1 Apple (a Device
 * ID with Apple's vendor, AAP on PSM 0x1001), 2 Apple but the channel
 * refused, 3 no Device ID record at all; ear: each pod 0 in the ear, 1 out, 2 in the case, sent as
 * AirPods do once notifications were asked for */
void quaver_bt_fake_apple(int mode);
void quaver_bt_fake_ear(int primary, int secondary);
#endif
#endif

#endif /* QUAVER */

#endif /* _QUAVER_H_ */

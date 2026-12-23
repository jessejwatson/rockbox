/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: default shortcuts, the Appearance (light/dark/auto) setting and
 * the controls from the designs (sleep timer, jump letter).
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
#include <stdio.h>
#include <stdlib.h>
#include <ctype.h>
#include <string.h>
#include "config.h"
#include "file.h"
#include "kernel.h"
#include "settings.h"
#include "appevents.h"
#include "rbpaths.h"
#include "timefuncs.h"
#include "powermgmt.h"
#include "font.h"
#include "screens.h"
#include "screen_access.h"
#include "viewport.h"
#include "rbunicode.h"
#include "gui/list.h"
#include "lang.h"
#include "string-extra.h"
#include "misc.h"
#include "quaver.h"
#include "quaver_briefing_ask.h"
#include "quaver_briefing_log.h"
#include "menu.h"
#include "eq.h"
#include "menus/eq_menu.h"
#include "sound.h"
#include "settings_list.h"
#include "button.h"
#include "audio.h"
#include "playlist.h"
#include "splash.h"
#include "core_alloc.h"
#include "action.h"
#include "backlight.h"
#include "lcd.h"
#include "statusbar-skinned.h"
#include "gui/wps.h" /* B1-T92: pause_action() */
#ifdef HAVE_TAGCACHE
#include "tagcache.h"
#include "pcmbuf.h"
#endif

/* Mode last applied by Appearance: 0 light, 1 dark, -1 unknown */
static int applied = -1;
static long next_check;

static const char * const styles[QUAVER_THEME_COUNT] = { "line", "orbit" };

static void accent_suffix(char *buf, size_t size); /* Colours, below */

/* "quaver-<style>-<mode>[-<accent>]" for the current Theme and Colours settings */
static void theme_name(char *buf, size_t size, int dark)
{
    int style = global_settings.quaver_theme;
    if (style < 0 || style >= QUAVER_THEME_COUNT)
        style = QUAVER_THEME_LINE;
    snprintf(buf, size, "quaver-%s-%s", styles[style], dark ? "dark" : "light");
    accent_suffix(buf, size);
}

static int wanted_dark(void)
{
    switch (global_settings.quaver_appearance)
    {
        case QUAVER_APPEARANCE_DARK:
            return 1;
#if CONFIG_RTC
        case QUAVER_APPEARANCE_AUTO:
        {
            struct tm *tm = get_time();
            int m = tm->tm_hour * 60 + tm->tm_min;
            int l = global_settings.quaver_light_from;
            int d = global_settings.quaver_dark_from;
            bool light = (l <= d) ? (m >= l && m < d) : (m >= l || m < d);
            return light ? 0 : 1;
        }
#endif
        default:
            return 0;
    }
}

void quaver_appearance_apply(bool force)
{
    char name[32], path[MAX_PATH];
    int dark = wanted_dark();

    if (!force && dark == applied)
        return;
    theme_name(name, sizeof(name), dark);
    snprintf(path, sizeof(path), THEME_DIR "/%s.cfg", name);
    /* recorded only once loaded: while the computer has the card the file
     * can't be read, and the Scheduled switch is retried after unplug */
    if (file_exists(path))
    {
        applied = dark;
        settings_load_config(path, true);
        /* the open screen was drawn with the old theme (the Scheduled
         * switch reloads it from inside any screen) */
        button_queue_post(BUTTON_REDRAW, 0);
    }
}

/* A confirmed Appearance change: load the theme only if it differs from
 * the one in use (e.g. a new Auto time that doesn't flip light/dark) */
void quaver_appearance_changed(int value)
{
    char name[32];
    int dark = wanted_dark();

    (void)value;
    theme_name(name, sizeof(name), dark);
    if (!strcmp(global_settings.wps_file, name))
    {
        applied = dark;
        return;
    }
    quaver_appearance_apply(true);
}

#if CONFIG_RTC
/* The Scheduled switch. Loading a theme stops playback (stock's
 * settings_apply_skins()), and Now Playing then closes to Home: what
 * plays goes on from where it was (B1-T74). */
static void scheduled_switch(void)
{
    int status = audio_status();
    const struct mp3entry *id3 = status & AUDIO_STATUS_PLAY ?
                                 audio_current_track() : NULL;
    unsigned long elapsed = id3 ? id3->elapsed : 0;
    unsigned long offset = id3 ? id3->offset : 0;

    quaver_appearance_apply(false);
    if (!id3 || audio_status() || global_status.resume_index == -1)
        return;
    playlist_start(global_status.resume_index, elapsed, offset);
    if (status & AUDIO_STATUS_PAUSE)
        audio_pause();
}
#endif

void quaver_appearance_tick(void)
{
#if CONFIG_RTC
    if (TIME_BEFORE(current_tick, next_check))
        return;
    /* an option list edits the setting in place while scrolling: don't
     * act on a value that hasn't been confirmed */
    if (get_current_activity() == ACTIVITY_OPTIONSELECT)
        return;
    next_check = current_tick + 30 * HZ;

    /* B1-T30: the Tiles theme is gone. A card still showing it (its files
     * stay on the card after an update) loads the theme its settings name:
     * "appearance theme: tiles" isn't a value any more, so the default,
     * Line (B1-T32) */
    if (!strncmp(global_settings.wps_file, "quaver-tiles-", 13))
    {
        quaver_appearance_apply(true);
        return;
    }

    if (global_settings.quaver_appearance != QUAVER_APPEARANCE_AUTO)
        return;
    if (applied < 0)
    {
        /* first check since boot: trust the saved theme if it is ours */
        char name[32];
        theme_name(name, sizeof(name), 1);
        if (!strcmp(global_settings.wps_file, name))
            applied = 1;
        theme_name(name, sizeof(name), 0);
        if (!strcmp(global_settings.wps_file, name))
            applied = 0;
    }
    scheduled_switch();
#endif
}

static void pending_settings_tick(void);

/* Songs that end as soon as they start (UTL-T18): a damaged or cut-short
 * file opens, "plays" for a moment and the next one starts; with Repeat on,
 * a playlist of them flicks between its songs forever. A track that ends on
 * its own within 2 s, or before a quarter of its length, ended early (a
 * crossfade only cuts its last seconds). After a whole pass (at least two)
 * of those, playback stops with a splash. Counted in the audio thread,
 * acted on in the UI's. */
#define SHORT_PLAY_MS 2000
static volatile int short_plays;
static volatile bool short_stop;

static void short_play_track_finish(unsigned short id, void *data)
{
    struct track_event *ev = data;
    (void)id;
    quaver_volume_track_finish(ev); /* B1-T75: the next track's volume, first */
    quaver_speed_track_finish(ev);  /* B1-T52: the next track's speed */
    quaver_resume_track_finish(ev); /* B1-T57: a song's position as it stops */
    quaver_briefing_track_finish(ev); /* DB-T10: the briefing played out */
    quaver_podcasts_track_finish(ev); /* B1-T43: an episode's position */
    /* SFS-T01: a sound's copies follow each other: a short one isn't
     * damaged */
    if ((ev->flags & TEF_AUTO_SKIP) && ev->id3 &&
        !quaver_is_sound(ev->id3->path) &&
        (ev->id3->elapsed < SHORT_PLAY_MS ||
         ev->id3->elapsed < ev->id3->length / 4))
    {
        int pass = playlist_amount();
        if (pass < 2)
            pass = 2;
        if (++short_plays >= pass)
        {
            short_plays = 0;
            short_stop = true;
        }
    }
    else
        short_plays = 0;
}

/* B-T19: Quaver's one PLAYBACK_EVENT_TRACK_CHANGE handler. Each
 * add_event() takes one of firmware/events.c's 28 slots, and playback
 * takes more while it plays (its buffer events, storage idle callbacks):
 * a handler of each module's own filled the table ("event line full").
 * A module's handler for a playback event goes here, or in
 * short_play_track_finish() or short_play_start(), not in add_event(). */
static void quaver_track_change(unsigned short id, void *data)
{
    const struct track_event *ev = data;
    (void)id;
    /* the order matters: the briefing log reads the track before Sounds
     * changes the playlist */
    quaver_briefing_log_track_change(ev); /* BSA-T04: a stop that was a skip */
    quaver_sounds_track_change(ev);       /* SFS-T01: a sound's copies */
    quaver_mix_track_change(ev);          /* SM-T01: a mix stops */
#ifdef QUAVER_BLUETOOTH
    quaver_bt_avrcp_track_change();       /* B-T08: told to the headphones */
#endif
}

static void short_play_start(unsigned short id, void *data)
{
    (void)id;
    (void)data;
    short_plays = 0;
    short_stop = false;
    quaver_speed_playback_start();  /* B1-T52: this track's speed */
    quaver_volume_playback_start(); /* B1-T75: and volume */
}

static void short_play_tick(void)
{
    if (!short_stop)
        return;
    short_stop = false;
    audio_stop();
    splash(HZ * 3, ID2P(LANG_QUAVER_SHORT_PLAYS));
}

/* One steady wait screen (UTL-T28, shared since UTL-T29): nothing for a
 * wait under a second; then one box with a bar, drawn with
 * splash_progress(), which, unlike splashf(), doesn't mark the screen
 * dirty: the status bar's next update would redraw everything and clear
 * it (a splashf() redrawn every pass flashes). Redrawn only when the bar
 * moves, and up for at least 1.5 s so it can be read. */
struct wait_screen {
    long start, shown_at;
    bool shown;
    int drawn;      /* the bar's value drawn, -1: none yet */
    int text;       /* the lang id shown, fixed once shown */
};

static void wait_screen_init(struct wait_screen *w)
{
    w->start = current_tick;
    w->shown = false;
    w->drawn = -1;
}

/* waiting: the wait goes on (a screen first shows only then) */
static void wait_screen_update(struct wait_screen *w, bool waiting, int text,
                               int value, int max)
{
    if (!w->shown)
    {
        if (!waiting || !TIME_AFTER(current_tick, w->start + HZ))
            return;
        w->shown = true;
        w->shown_at = current_tick;
        w->text = text; /* the same words throughout: the box keeps its size */
    }
    /* never full: a full bar makes splash_progress() redraw the screen */
    value = MIN(value, max - 1);
    if (value != w->drawn)
    {
        splash_progress_set_delay(0); /* draw now, not rate limited */
        splash_progress(value, max, "%s", str(w->text));
        w->drawn = value;
    }
}

/* true: whatever replaces the screen may draw now */
static bool wait_screen_may_end(const struct wait_screen *w)
{
    return !w->shown || TIME_AFTER(current_tick, w->shown_at + HZ*3/2);
}

#ifdef HAVE_TAGCACHE
/* The commit's bar: the steps done. commit_step is 0 for a moment at both
 * ends of a commit: keep what's drawn then */
static int commit_bar(const struct wait_screen *w)
{
    int step = tagcache_get_commit_step();
    return step > 0 ? step - 1 : MAX(w->drawn, 0);
}
#endif

/* B1-T81: room to start playback (quaver.h). Its buffer is still there
 * (audio_reset_buffer() frees it before taking it again, so it gets it
 * back), or as much is allocatable as it takes: the PCM buffer, its
 * scratch and something to buffer into. Less, and stock's
 * audio_reset_buffer() panics ("OOM!", or "EOM (need > got)"). A database
 * commit (auto-update at power on after new files; on the H2 it frees
 * dircache too) takes all it can for seconds but leaves fragments: 200 KB
 * free is no room. */
#define PLAYBACK_MARGIN   (1024 * 1024)

bool quaver_playback_room(void)
{
    return audio_buffer_size() > 0 ||
           core_allocatable() >= pcmbuf_size_reqd() + PLAYBACK_MARGIN;
}

/* The resume that ran out of memory (UTL-T22): see quaver.h. It's tried
 * again once there's room for playback (B1-T81: it was once 64 KB, which
 * a commit's leftovers pass), every tenth of a second while "Resuming…"
 * shows, every second in the background, and given up after ten
 * minutes. */
#define RESUME_GIVE_UP    (10 * 60 * HZ)
static bool resume_retrying;   /* a retry's playlist_resume() runs */
static bool resume_background; /* BACK left "Resuming…": finish it later */
static bool resume_paused;     /* B1-T78: it was paused: pause it again */
static long resume_end, resume_next;

bool quaver_resume_retrying(void)
{
    return resume_retrying;
}

bool quaver_resume_pending(void)
{
    return resume_background;
}

/* One try, if there's memory for it: true once playing. *gone: it ran and
 * failed anyway (nothing to resume, or out of memory though some was
 * free, which is logged): stop trying */
static bool resume_try(bool *gone)
{
    *gone = false;
    if (!quaver_playback_room())
        return false;
    resume_retrying = true;
    int ret = playlist_resume();
    resume_retrying = false;
    if (ret == -1)
    {
        *gone = true;
        return false;
    }
    playlist_resume_track(global_status.resume_index,
                          global_status.resume_crc32,
                          global_status.resume_elapsed,
                          global_status.resume_offset);
    if (resume_paused && audio_status())
        audio_pause();
    resume_paused = false;
    return true;
}

bool quaver_resume_wait(void)
{
    struct wait_screen w;
    bool gone;

    wait_screen_init(&w);
    resume_background = false;
    resume_end = current_tick + RESUME_GIVE_UP;
    while (TIME_BEFORE(current_tick, resume_end))
    {
        bool room = quaver_playback_room();
        if (room && wait_screen_may_end(&w))
        {
            if (resume_try(&gone))
                return true;
            if (gone)
                return false;
        }
        /* (UTL-T29) the wait's reason: stock's "Committing database" with
         * the commit's steps, as the Library's wait (UTL-T28); "Resuming…"
         * if something else holds the memory */
#ifdef HAVE_TAGCACHE
        if (tagcache_get_commit_step() > 0 ||
            (w.shown && w.text == LANG_TAGCACHE_INIT))
            wait_screen_update(&w, !room, LANG_TAGCACHE_INIT, commit_bar(&w),
                               tagcache_get_max_commit_step());
        else
#endif
            wait_screen_update(&w, !room, LANG_QUAVER_RESUMING, 0, 1);
        int button = get_action(CONTEXT_STD, HZ/10);
        if (button == ACTION_STD_CANCEL || button == ACTION_STD_MENU)
        {
            resume_background = true;
            resume_next = current_tick + HZ;
            return false;
        }
        if (default_event_handler(button) == SYS_USB_CONNECTED)
            return false; /* the files are the computer's now */
    }
    return false;
}

/* The background half: in the UI thread, at each action update */
static void resume_tick(void)
{
    bool gone;

    if (!resume_background || TIME_BEFORE(current_tick, resume_next))
        return;
    resume_next = current_tick + HZ;
    /* something else plays, or too long */
    if (audio_status() || TIME_AFTER(current_tick, resume_end))
    {
        resume_background = false;
        return;
    }
    if (resume_try(&gone) || gone)
    {
        resume_background = false;
        button_queue_post(BUTTON_REDRAW, 0); /* the screen shows it plays */
    }
}

/* B1-T78: playback stopped because its memory was taken: the database's
 * commit after new or changed files (auto-update, at power on or after a
 * sync) takes all of it with core_alloc_maximum(), with dircache's
 * (apps/tagcache.c, HAVE_DIRCACHE: the H2, not the simulator), and
 * playback's shrink_callback() then stops and frees its buffer, for good.
 * Now Playing closes to Home. A stop the user asks for keeps the buffer:
 * stopped with none (audio_buffer_size() 0, stock) is the mark. The buffer
 * goes just after the stop, so a stop is looked at for a second. */
#define STOPS_LOG     QUAVER_DATA_DIR "/playback-stops.log"
#define STOPS_LOG_MAX (8 * 1024)    /* then it starts again */

static bool playback_taken(void)
{
    return !audio_status() && audio_buffer_size() == 0 &&
           global_status.resume_index != -1;
}

/* a line for each: when, how much memory is free, what and where
 * (USING.md) */
static void stops_log(void)
{
    struct tm *tm = get_time();
    int fd = open(STOPS_LOG, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd < 0)
        return;
    if (lseek(fd, 0, SEEK_END) > STOPS_LOG_MAX)
    {
        close(fd);
        fd = open(STOPS_LOG, O_WRONLY | O_CREAT | O_TRUNC, 0666);
        if (fd < 0)
            return;
    }
    char path[MAX_PATH];
    if (!playlist_peek(0, path, sizeof(path)))
        path[0] = '\0';
    fdprintf(fd, "%04d-%02d-%02d %02d:%02d:%02d up %lds: stopped, playback's "
             "memory taken (%lu KB free now; a database commit after new "
             "files takes it all): %s at %lu ms%s; resumed when it's free\n",
             tm->tm_year + 1900, tm->tm_mon + 1, tm->tm_mday, tm->tm_hour,
             tm->tm_min, tm->tm_sec, current_tick / HZ,
             (unsigned long)(core_allocatable() / 1024),
             path, (unsigned long)global_status.resume_elapsed,
             resume_paused ? ", paused" : "");
    close(fd);
}

static bool was_paused;     /* as it last played */
static bool taken_logged;   /* this stop is in the log */

/* the stop, logged once; paused again when it resumes if it was */
static void taken_note(void)
{
    resume_paused = was_paused;
    if (!taken_logged)
        stops_log();
    taken_logged = true;
}

/* At each action update: a stop nobody asked for is resumed in the
 * background (resume_tick()) once the memory is back. Not in a plugin:
 * one may take the buffer itself. */
static void taken_tick(void)
{
    static bool was_playing, looking;
    static long stopped_at;
    int status = audio_status();

    if (status & AUDIO_STATUS_PLAY)
    {
        was_playing = true;
        was_paused = status & AUDIO_STATUS_PAUSE;
        looking = false;
        taken_logged = false;
        return;
    }
    if (was_playing)
    {
        was_playing = false;
        looking = true;
        stopped_at = current_tick;
    }
    if (!looking)
        return;
    if (TIME_AFTER(current_tick, stopped_at + HZ) ||
        get_current_activity() == ACTIVITY_PLUGIN)
    {
        looking = false;
        return;
    }
    if (!playback_taken())
        return;
    looking = false;
    taken_note();
    if (!resume_background)
    {
        resume_background = true;
        resume_end = current_tick + RESUME_GIVE_UP;
        resume_next = current_tick;
    }
}

/* PT-T04: the firmware-drawn header's time, where the skins have it
 * (tools/quaver-line-lists.py, POM_X / POM_W): cleared there, centred */
#define POMODORO_HEADER_X 136
#define POMODORO_HEADER_W 48

/* PT-T02: Pomodoro's screen, from Home's row and from pomodoro_tick() */
static bool pomodoro_shown;
/* a list is about to wait for a button (quaver_jump_letter_timeout()) */
static bool list_waiting;

/* SFS-T12: the screen is open over a player page (hold BACK there, or
 * pomodoro_tick() over the WPS): hold BACK in it just closes it. Else hold
 * BACK in it asks for the player page (pomodoro_np), which whoever opened
 * it opens: Home's row (root_menu.c, quaver_pomodoro_np_take()) or the
 * list under pomodoro_tick() (ACTION_TREE_WPS, quaver_tree_wps_take()). */
static bool pomodoro_over_player;
static bool pomodoro_np;
static bool tree_wps;

static void pomodoro_open(bool over_player)
{
    if (pomodoro_shown)
        return;
    pomodoro_shown = true;
    pomodoro_over_player = over_player;
    pomodoro_np = false;
    /* PT-T15: the status bar on first, whatever the screen under it had:
     * Line's Now Playing has its own header (no status bar), and Sounds'
     * Now Playing and the pickers turn the theme off. The screen keeps the
     * status bar's pixels and takes its top from under it, so opened over
     * those it was the whole screen, no clock or battery. The caller's
     * state again after (its own redraw follows: pomodoro_tick(), Home). */
    viewportmanager_theme_enable(SCREEN_MAIN, true, NULL);
    /* PT-T04: its header without the time (%QF is empty now): the screen
     * keeps the status bar's pixels but turns it off */
    sb_skin_update(SCREEN_MAIN, true);
    quaver_pomodoro_screen();
    viewportmanager_theme_undo(SCREEN_MAIN, false);
    pomodoro_shown = false;
}

/* SFS-T12: the list waiting is Sounds' Now Playing, a player page */
static bool player_waiting;

/* PT-T15: Sounds' Now Playing waits as a list does (quaver.h) */
void quaver_pomodoro_may_return(void)
{
    list_waiting = true;
    player_waiting = true;
}

void quaver_pomodoro_open(void)
{
    pomodoro_open(false);
}

/* SFS-T12: hold BACK on a player page while a timer exists (the page's
 * own loop asks, with the action it got), then the screen over it: the
 * page has left its theme as for any screen over it (the WPS:
 * gwps_leave_wps()), and draws itself again after */
bool quaver_pomodoro_wanted(int action)
{
    return !pomodoro_shown && quaver_pomodoro_running() &&
           !quaver_kids_active() && quaver_hold_back_held(action);
}

void quaver_pomodoro_over_player(void)
{
    pomodoro_open(true);
}

/* SFS-T12: hold BACK in the Pomodoro screen, which then closes */
void quaver_pomodoro_hold_back(void)
{
    pomodoro_np = !pomodoro_over_player;
}

bool quaver_pomodoro_np_take(void)
{
    bool np = pomodoro_np;
    pomodoro_np = false;
    return np;
}

bool quaver_tree_wps_take(void)
{
    bool t = tree_wps;
    tree_wps = false;
    return t;
}

/* SFS-T12: hold BACK where the context maps nothing to it (the WPS, Sounds'
 * Now Playing, the Pomodoro screen: an ACTION_UNKNOWN for BACK's first
 * repeat). True once a hold: the rest of it is eaten, so the screen it
 * opens doesn't take it as well (quaver_hold_back_eat()). */
bool quaver_hold_back_held(int action)
{
#ifdef BUTTON_BACK
    int button;
    if (action != ACTION_UNKNOWN)
        return false;
    get_action_statuscode(&button);
    if (button != (BUTTON_BACK | BUTTON_REPEAT))
        return false;
    action_wait_for_release();
    return true;
#else
    (void)action;
    return false;
#endif
}

/* SFS-T12: a screen opened by a hold BACK (Now Playing from a list, the
 * Pomodoro screen, the player page from it) ignores the rest of the hold,
 * or its repeats would toggle again there */
void quaver_hold_back_eat(void)
{
#ifdef BUTTON_BACK
    if (button_status() & BUTTON_BACK)
        action_wait_for_release();
#endif
}

/* PT-T02: while a timer runs, back to its screen after QUAVER_POMODORO_RETURN
 * seconds with no button anywhere else. In get_action() (each action
 * update), so from whatever screen: only one waiting in a list (a menu,
 * the Library, Home, a setting's values; list_waiting, set just before)
 * or Now Playing, not a yes/no, a text entry, the USB screen, a plugin,
 * the Quickscreen, which don't. The screen opens over it, and it's drawn
 * again after. With the backlight off as well: waking shows the timer. */
static void pomodoro_tick(void)
{
    bool list = list_waiting, player = player_waiting;
    list_waiting = player_waiting = false;
    if (pomodoro_shown || !quaver_pomodoro_running() || quaver_kids_active())
        return;
    if (!TIME_AFTER(current_tick, quaver_action_last_tick() +
                                  QUAVER_POMODORO_RETURN * HZ))
        return;
    int activity = get_current_activity();
    if (!(list || activity == ACTIVITY_WPS) || activity == ACTIVITY_PLUGIN ||
        activity == ACTIVITY_USBSCREEN || activity == ACTIVITY_QUICKSCREEN)
        return;
    /* SFS-T12: over Now Playing (the WPS, or Sounds' since PT-T15), hold
     * BACK in it just closes it; over a list, it closes and the list gets
     * hold BACK (Now Playing) */
    pomodoro_open(player || (activity == ACTIVITY_WPS && !list));
    if (quaver_pomodoro_np_take())
        tree_wps = true;
    /* the screen under it doesn't know (as quaver_kids_event()): all of it
     * again at its next action, the theme's parts too */
    lcd_clear_display();
    send_event(GUI_EVENT_ACTIONUPDATE, (void *)1);
    button_queue_post(BUTTON_REDRAW, 0);
}

/* B1-T92: a power button double press (apps/action.c, quaver.h), done here
 * at the next action update. Play/Pause and Bluetooth on/off at once; a
 * screen opens over the one waiting for a button, as pomodoro_tick()'s
 * does: a list or Now Playing, not a plugin, the USB screen, the
 * Quickscreen, a yes/no or a text entry (it waits a second for one, then
 * is dropped). Not over a screen it opened. Home from that screen: the
 * screen under it gets hold MENU; hold BACK: a list under it gets hold
 * BACK (Now Playing). */
static int double_what = -1;
static long double_tick;
static bool double_open;

void quaver_power_double_request(int what)
{
    double_what = what;
    double_tick = current_tick;
}

/* B-T18: the pause and play here don't refresh the WPS (false), as B-T17
 * does for the AirPods' and AVRCP's. This runs in whatever screen waits
 * for a button, and wps_do_action()'s refresh goes by the activity, which
 * stays the WPS's under Pomodoro opened over the player: it drew Now
 * Playing into the frame buffer there. redraw_under() then has the open
 * screen draw all of itself, Now Playing included when it's the one open. */
static void double_play_pause(void)
{
    int st = audio_status();
    if (st & AUDIO_STATUS_PAUSE)
        unpause_action(false);
    else if (st & AUDIO_STATUS_PLAY)
        pause_action(false);
    else if (playlist_resume() != -1)   /* stopped: the last music again */
        playlist_start(global_status.resume_index,
                       global_status.resume_elapsed,
                       global_status.resume_offset);
}

/* the screen under doesn't know (as quaver_kids_event()): all of it again
 * at its next action, the theme's parts too (a splash may be over it) */
static void redraw_under(void)
{
    lcd_clear_display();
    send_event(GUI_EVENT_ACTIONUPDATE, (void *)1);
    button_queue_post(BUTTON_REDRAW, 0);
}

static void power_double_tick(void)
{
    int what = double_what;
    if (what < 0)
        return;
    if (TIME_AFTER(current_tick, double_tick + HZ) || double_open ||
        (quaver_kids_active() && what != QUAVER_DOUBLE_PLAY_PAUSE))
    {
        double_what = -1;
        return;
    }
    switch (what)
    {
        case QUAVER_DOUBLE_PLAY_PAUSE:
            double_what = -1;
            double_play_pause();
            redraw_under();         /* resuming splashes "Loading..." */
            return;
#ifdef QUAVER_BLUETOOTH
        case QUAVER_DOUBLE_BT_TOGGLE:
        {
            double_what = -1;
            int p = quaver_bt_power_state();
            bool on = !(p == QUAVER_BT_ON || p == QUAVER_BT_TURNING_ON);
            quaver_bt_power(on);
            splashf(HZ, "%s: %s", str(LANG_QUAVER_BLUETOOTH),
                    str(on ? LANG_ON : LANG_OFF));
            redraw_under();
            return;
        }
#endif
        default:
            break;
    }

    bool list = list_waiting, player = player_waiting;
    int activity = get_current_activity();
    if (!(list || activity == ACTIVITY_WPS) || activity == ACTIVITY_PLUGIN ||
        activity == ACTIVITY_USBSCREEN || activity == ACTIVITY_QUICKSCREEN)
        return;                         /* not yet: wait for one */
    double_what = -1;
    list_waiting = player_waiting = false;
    bool over_player = player || (activity == ACTIVITY_WPS && !list);
    int ret = 0;

    double_open = true;
    if (what == QUAVER_DOUBLE_POMODORO)
    {
        if (!pomodoro_shown)
        {
            pomodoro_open(over_player);
            if (quaver_pomodoro_np_take())
                ret = GO_TO_WPS;
        }
    }
    else
    {
        /* as pomodoro_open(): the status bar on, whatever was under it */
        viewportmanager_theme_enable(SCREEN_MAIN, true, NULL);
        switch (what)
        {
#ifdef QUAVER_BLUETOOTH
            case QUAVER_DOUBLE_BT_SETTINGS:
                ret = quaver_bt_screen();
                break;
#endif
            case QUAVER_DOUBLE_SLEEP:
                quaver_sleep_picker();  /* USB: handled, the screen goes on */
                break;
            case QUAVER_DOUBLE_SOUNDS:
                ret = quaver_sounds_screen();
                break;
        }
        viewportmanager_theme_undo(SCREEN_MAIN, false);
    }
    double_open = false;

    if (quaver_home_take())             /* hold MENU there (the picker's) */
        ret = GO_TO_ROOT;
    if (ret == GO_TO_ROOT)
        quaver_action_hold_menu();
    else if (ret == GO_TO_WPS && !over_player)
        tree_wps = true;
    redraw_under();
}

/* PT-T04: the time left in every other screen's header (see quaver.h) */
const char *quaver_pomodoro_left(char *buf, size_t size, int *state)
{
    int left = quaver_pomodoro_remaining();
    *state = 0;
    if (left < 0 || pomodoro_shown)
        return NULL;
    *state = quaver_pomodoro_paused() ? 2 : 1;
    if (left >= 3600)
        snprintf(buf, size, "%d:%02d:%02d", left / 3600, left / 60 % 60,
                 left % 60);
    else
        snprintf(buf, size, "%d:%02d", left / 60, left % 60);
    return buf;
}

void quaver_pomodoro_header(int y, int font, unsigned colour, unsigned bg)
{
    static bool drawn;  /* a time is there: clear it when it goes */
    char buf[16];
    int state, w, h = font_get(font)->height;
    bool show = quaver_pomodoro_left(buf, sizeof(buf), &state) != NULL;
    if (!show && !drawn)
        return;         /* the header as it was: nothing to clear */
    drawn = show;
    lcd_set_foreground(bg);
    lcd_fillrect(POMODORO_HEADER_X, y, POMODORO_HEADER_W, h);
    if (show)
    {
        font_getstringsize(buf, &w, &h, font);
        lcd_setfont(font);
        lcd_set_foreground(colour);
        lcd_set_drawmode(DRMODE_FG);
        lcd_putsxy((LCD_WIDTH - w) / 2, y, buf);
        lcd_set_drawmode(DRMODE_SOLID);
    }
    lcd_update_rect(POMODORO_HEADER_X, y, POMODORO_HEADER_W,
                    font_get(font)->height);
}

/* Each second while a timer runs and the screen is on: an empty button,
 * so get_action() returns and the header is drawn again (a list waits up
 * to a second, Home's too). In the tick interrupt: reads only. */
static void pomodoro_header_wake(void)
{
    static int shown = -1;
    if (quaver_pomodoro_paused())
        return;
    int left = quaver_pomodoro_remaining();
    if (left != shown)
    {
        shown = left;
        if (left >= 0 && is_backlight_on(false))
            button_queue_post(BUTTON_NONE, 0);
    }
}

/* the wake runs only while a timer does: added and taken away here */
static void pomodoro_header_tick(void)
{
    static bool waking;
    bool on = quaver_pomodoro_running();
    if (on == waking)
        return;
    waking = on;
    if (on)
        tick_add_task(pomodoro_header_wake);
    else
    {
        tick_remove_task(pomodoro_header_wake);
        sb_skin_force_next_update(); /* the time goes from the header */
    }
}

/* B1-T74, B1-T78: Now Playing closed as its memory was taken: the wait,
 * then back in Now Playing */
bool quaver_resume_after_commit(void)
{
    if (!playback_taken())
        return false;
    taken_note();
    return quaver_resume_wait();
}

static bool home_open; /* Home is open (quaver_home_open()) */

static void quaver_action_update(unsigned short id, void *data)
{
    (void)id;
    (void)data;
    short_play_tick();
    quaver_kids_tick();     /* KM-T01: its limits and what may play */
    quaver_podcasts_tick(); /* B1-T43: an episode's position */
    quaver_briefing_tick(); /* DB-T10: on to briefing-next.m3u8 */
    quaver_sounds_tick();   /* SFS-T01: a sound's loop and its timer's fade */
    quaver_pomodoro_tick(); /* PT-T01: its end, the chime and the fade */
    quaver_speed_tick();    /* B1-T52: the speed of what plays */
    quaver_volume_tick();   /* B1-T75: and its volume */
    quaver_resume_tick();   /* B1-T57: the music kept for its card */
    quaver_card_last_tick(); /* B1-T74: Home's card while nothing plays */
    taken_tick();           /* B1-T78: playback's memory taken: resume */
    resume_tick();
    quaver_appearance_tick();
    pending_settings_tick();
    quaver_battery_check(); /* DB-T09: the setting may have been turned on */
    pomodoro_header_tick(); /* PT-T04: the header's time each second */
    quaver_briefing_ask_tick(home_open); /* BSA-T07: may open the question */
    power_double_tick();    /* B1-T92: a power button double press; it
                               may open a screen here */
    pomodoro_tick();        /* PT-T02: back to Pomodoro's screen; last, as
                               it may open the screen here */
}

void quaver_init(void)
{
    add_event(GUI_EVENT_ACTIONUPDATE, quaver_action_update);
    add_event(PLAYBACK_EVENT_TRACK_FINISH, short_play_track_finish);
    add_event(PLAYBACK_EVENT_START_PLAYBACK, short_play_start);
    add_event(PLAYBACK_EVENT_TRACK_CHANGE, quaver_track_change);
    quaver_kids_init();     /* KM-T01: on again if it was on */
    quaver_podcasts_init(); /* B1-T43: episode positions, pruned */
    quaver_resume_init();   /* B1-T57: the last music and episode */
    quaver_sounds_init();   /* SFS-T01: the last sound, the timer */
    quaver_speed_init();    /* B1-T50: the saved playback speed */
    quaver_volume_init();   /* B1-T75: the last kind's volume (after Sounds') */
    /* the USB status block: there, and no old sync shown (UTL-T13) */
    quaver_usb_status_reset();
#ifdef SIMULATOR
    quaver_usb_test_init(); /* B-T22: the USB connect's test */
#endif
    quaver_battery_check(); /* DB-T09 */
#ifdef QUAVER_BLUETOOTH
    quaver_bt_init();       /* B-T04: Bluetooth's sink, its stub encoder */
#endif
    /* The Sleep Timer setting (Behaviour, the Now Playing menu) shows the
     * timer, which doesn't survive a restart: Off, or the startup timer if
     * one was started */
    global_settings.quaver_sleep =
        get_sleep_timer_active() ? global_settings.sleeptimer_duration * 60 : 0;
}

/* Orbit's Now Playing, next to the heart (see quaver.h) */
const char *quaver_sleep_left(char *buf, size_t size)
{
    if (!get_sleep_timer_active())
        return NULL;
    int left = get_sleep_timer();
    if (left < 0)
        left = 0;
    if (left < 60)
    {
        snprintf(buf, size, "%ds", left);
        return buf;
    }
    int mins = (left + 59) / 60;    /* rounded up, as a countdown reads */
    int h = mins / 60, m = mins % 60;
    if (h == 0)
        snprintf(buf, size, "%dmin", m);
    else if (m == 0 || h >= 10)     /* "10h 59min" is wider than the box */
        snprintf(buf, size, "%dh", h);
    else
        snprintf(buf, size, "%dh %dmin", h, m);
    return buf;
}

/* Home opening or closing (see quaver.h); declared above */

void quaver_home_open(bool open)
{
    home_open = open;
}

bool quaver_home_list(const struct gui_synclist *l)
{
    return home_open && l->title && !strcmp(l->title, QUAVER_NAME);
}

/* B1-T38: Line's Home moves the selection over a page that stays, so
 * clockwise goes down there even with natural scrolling */
bool quaver_wheel_natural(void)
{
    if (!quaver_natural_scrolling())
        return false;
    return !(global_settings.quaver_theme == QUAVER_THEME_LINE &&
             home_open && quaver_list_home_shown());
}

/* Fast-spin jump letter (see quaver.h) */
static long jl_last_step;   /* tick of the last wheel step */
static int jl_fast_steps;   /* fast steps in a row */
static long jl_hide_tick;   /* when to hide it; 0 = not shown */
static int jl_font = -2;   /* -2: not loaded yet, -1: failed (UI font) */

/* The first character of s, as a capital if it's a letter */
static void first_letter(const char *s, char *out, size_t size)
{
    int len;

    while (*s == ' ')
        s++;
    len = utf8seek((const unsigned char *)s, 1);
    if (len <= 0 || (size_t)len >= size)
    {
        strmemccpy(out, "#", size);
        return;
    }
    memcpy(out, s, len);
    out[len] = '\0';
    if (out[0] >= 'a' && out[0] <= 'z')
        out[0] -= 'a' - 'A';
}

static void jump_letter_draw(struct gui_synclist *lists)
{
    struct screen *display = &screens[SCREEN_MAIN];
    struct viewport vp, *last;
    char buf[MAX_PATH], letter[8];
    const char *name;
    const int size = QUAVER_JUMP_LETTER_SIZE, r = size / 5;
    int w, h, y;

    if (!lists->callback_get_item_name)
        return;
    name = lists->callback_get_item_name(lists->selected_item, lists->data,
                                         buf, sizeof(buf));
    if (!name)
        return;
    first_letter(P2STR((const unsigned char *)name), letter, sizeof(letter));

    if (jl_font == -2) /* once; font_load() counts references per file */
        jl_font = font_load(QUAVER_JUMP_LETTER_FONT);

    memset(&vp, 0, sizeof(vp)); /* no buffer: the default framebuffer */
    viewport_set_fullscreen(&vp, SCREEN_MAIN);
    vp.x = (display->lcdwidth - size) / 2;
    vp.y = (display->lcdheight - size) / 2;
    vp.width = size;
    vp.height = size;
    /* the font has space to Z only: anything else uses the UI font, as
     * does a card without the font file */
    vp.font = (jl_font >= 0 && !(letter[0] & 0x80)) ? jl_font : FONT_UI;
    last = display->set_viewport(&vp);

    /* a rounded square in the selector colour (corners left alone) */
    display->set_drawmode(DRMODE_SOLID);
    display->set_foreground(global_settings.lss_color);
    for (y = 0; y < size; y++)
    {
        /* rows within r of the top or bottom: dy from the corner's centre */
        int dy = y < r ? r - y : (y > size - 1 - r ? y - (size - 1 - r) : 0);
        int dx = 0; /* largest dx with dx^2 + dy^2 <= r^2 */
        while ((dx + 1) * (dx + 1) + dy * dy <= r * r)
            dx++;
        display->hline(r - dx, size - 1 - r + dx, y);
    }
    display->set_foreground(global_settings.lst_color);
    display->set_background(global_settings.lss_color);
    display->getstringsize((const unsigned char *)letter, &w, &h);
    display->putsxy((size - w) / 2, (size - h) / 2, (const unsigned char *)letter);
    display->update_viewport();
    display->set_viewport(last);
}

void quaver_jump_letter_step(struct gui_synclist *lists)
{
    long now = current_tick;

    if (!global_settings.quaver_jump_letter
        || lists->nb_items < QUAVER_JUMP_LETTER_ITEMS)
        return;

    if (now - jl_last_step <= QUAVER_JUMP_LETTER_FAST)
        jl_fast_steps++;
    else
        jl_fast_steps = 0;
    jl_last_step = now;

    /* once shown, follow every step until the wheel stops */
    if (jl_fast_steps < QUAVER_JUMP_LETTER_STEPS && !jl_hide_tick)
        return;
    jump_letter_draw(lists);
    jl_hide_tick = now + QUAVER_JUMP_LETTER_HIDE;
}

int quaver_jump_letter_timeout(struct gui_synclist *lists, int timeout)
{
    long left;

    list_waiting = true;    /* PT-T02: list_do_action_timeout() asks here
                               just before the list's get_action() */

    if (!jl_hide_tick)
        return timeout;
    left = jl_hide_tick - current_tick;
    if (left <= 0)
    {
        jl_hide_tick = 0;
        gui_synclist_draw(lists); /* the list again, without the letter */
        return timeout;
    }
    if (timeout == TIMEOUT_BLOCK || timeout > left)
        timeout = left;
    return timeout;
}

void quaver_default_shortcuts(const char *path)
{
    static const char text[] = QUAVER_DEFAULT_SHORTCUTS;
    int fd;

    if (file_exists(path))
        return;

    fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return;
    write(fd, text, sizeof(text) - 1);
    close(fd);
}

/* Settings menus (USA-T02): open a stock setting under a plainer name */
int quaver_setting_screen(void *param)
{
    const struct quaver_named_setting *n = param;
    const struct settings_list *setting = find_setting(n->var);
    if (!setting)
        return 0;
    do_setting_screen(setting, ID2P(n->lang_id), NULL);
    if (n->apply)
        n->apply();
    return 0;
}

/* EQ presets (Sound > EQ Preset) as band gains in tenths of a dB on the
 * equalizer's ten bands (32 Hz ... 16 kHz; the user's cutoffs and Q are
 * kept), with a precut that stops the boosted bands from clipping. Flat
 * turns the equalizer off. */
static const short eq_gains[QUAVER_EQ_CUSTOM][EQ_NUM_BANDS] = {
    [QUAVER_EQ_FLAT]   = {   0,   0,   0,   0,  0,  0,  0,  0,  0,   0 },
    [QUAVER_EQ_BASS]   = {  60,  50,  35,  15,  0,  0,  0,  0,  0,   0 },
    [QUAVER_EQ_TREBLE] = {   0,   0,   0,   0,  0, 10, 25, 40, 50,  60 },
    [QUAVER_EQ_VOCAL]  = { -20, -20, -10,   0, 20, 30, 30, 20,  0, -10 },
};
static const short eq_precut[QUAVER_EQ_CUSTOM] = { 0, 60, 60, 30 };

/* Sets the settings for a preset without applying them */
static void eq_preset_set(int preset)
{
    if (preset == QUAVER_EQ_CUSTOM)
        global_settings.eq_enabled = true;
    else
    {
        for (int i = 0; i < EQ_NUM_BANDS; i++)
            global_settings.eq_band_settings[i].gain = eq_gains[preset][i];
        global_settings.eq_precut = eq_precut[preset];
        global_settings.eq_enabled = preset != QUAVER_EQ_FLAT;
    }
    global_settings.quaver_eq_preset = preset;
}

void quaver_eq_apply_preset(int preset)
{
    if (preset < 0 || preset >= QUAVER_EQ_COUNT)
        return;
    eq_preset_set(preset);
    eq_enabled_option_callback(global_settings.eq_enabled); /* applies all */
}

/* Settings from the companion: QUAVER_PENDING_SETTINGS (see quaver.h).
 *
 * Two passes over the file. The first applies each line that names a
 * setting with a value the firmware accepts, and lists it under "applied";
 * the second lists the rest under "rejected" with a reason. Checking a line
 * depends only on its text, so both passes agree, and the result is
 * written as it goes with no list kept in RAM. */

#define PENDING_LINE 128 /* the .cfg parser's line, with its terminator */

/* A whole decimal number, optionally negative, and nothing else */
static bool pending_int(const char *s, int *out)
{
    const char *p = s;
    if (*p == '-')
        p++;
    if (!*p)
        return false;
    for (; *p; p++)
        if (*p < '0' || *p > '9')
            return false;
    *out = atoi(s);
    return true;
}

static const char *pending_range(int v, int lo, int hi, int step,
                                 char *buf, size_t size)
{
    if (lo > hi)
    {
        int t = lo; lo = hi; hi = t;
    }
    if (step < 0)
        step = -step;
    if (v < lo || v > hi)
    {
        snprintf(buf, size, "out of range (%d to %d)", lo, hi);
        return buf;
    }
    if (step > 1 && (v - lo) % step)
    {
        snprintf(buf, size, "not a step of %d from %d", step, lo);
        return buf;
    }
    return NULL;
}

static const char *pending_choices(const struct settings_list *s,
                                   char *buf, size_t size)
{
    const char *vals = setting_get_cfgvals(s);
    snprintf(buf, size, "not one of: %s", vals ? vals : "the choices");
    if (strlen(buf) == size - 1) /* cut short */
        strcpy(buf + size - 4, "...");
    return buf;
}

/* Why the value can't be set, or NULL if it can. Stricter than the .cfg
 * loader, which quietly clamps a number or falls back to the default. */
static const char *pending_check(const struct settings_list *s,
                                 const char *value, char *buf, size_t size)
{
    uint32_t flags = s->flags;
    int v;

    switch (flags & F_T_MASK)
    {
    case F_T_CUSTOM:
        if (s->setting == &global_settings.volume_limit)
        {
            if (!pending_int(value, &v))
                return "not a number";
            return pending_range(v, sound_min(SOUND_VOLUME),
                                 sound_max(SOUND_VOLUME),
                                 sound_steps(SOUND_VOLUME), buf, size);
        }
        return NULL; /* its own parser */
    case F_T_BOOL:
        if (!cfg_string_to_int(s, &v, value))
            return pending_choices(s, buf, size);
        return NULL;
    case F_T_INT:
    case F_T_UINT:
#ifdef HAVE_LCD_COLOR
        if (flags & F_RGB)
        {
            int i;
            for (i = 0; i < 6 && isxdigit((unsigned char)value[i]); i++);
            if (i < 6 || value[6])
                return "not a colour (RRGGBB)";
            return NULL;
        }
#endif
        if (setting_get_cfgvals(s) == NULL)
        {
            if (!pending_int(value, &v))
                return "not a number";
            if (flags & F_T_SOUND)
            {
                int id = s->sound_setting->setting;
                return pending_range(v, sound_min(id), sound_max(id),
                                     sound_steps(id), buf, size);
            }
            if (flags & F_INT_SETTING)
                return pending_range(v, s->int_setting->min,
                                     s->int_setting->max,
                                     s->int_setting->step, buf, size);
            return NULL;
        }
        if (cfg_string_to_int(s, &v, value))
            return NULL;
        if ((flags & (F_ALLOW_ARBITRARY_VALS | F_TABLE_SETTING))
            && pending_int(value, &v))
        {
            if (flags & F_ALLOW_ARBITRARY_VALS)
                return NULL;
            const struct table_setting *t = s->table_setting;
            for (int i = 0; t->values && i < t->count; i++)
                if (t->values[i] == v)
                    return NULL;
        }
        return pending_choices(s, buf, size);
    case F_T_CHARPTR:
    case F_T_UCHARPTR:
        if (strlen(value) >= (size_t)s->filename_setting->max_len)
            return "too long";
        return NULL;
    }
    return "can't be set";
}

/* Length of the well-formed UTF-8 sequence at s, or 0 */
static int utf8_len(const unsigned char *s)
{
    int n;
    if (s[0] >= 0xc2 && s[0] <= 0xdf)
        n = 2;
    else if (s[0] >= 0xe0 && s[0] <= 0xef)
        n = 3;
    else if (s[0] >= 0xf0 && s[0] <= 0xf4)
        n = 4;
    else
        return 0;
    for (int i = 1; i < n; i++)
        if ((s[i] & 0xc0) != 0x80)
            return 0;
    return n;
}

/* Writes s as a JSON string. The file may be anything, so a byte that
 * isn't UTF-8 becomes U+FFFD and the JSON stays valid. */
static void json_str(int fd, const char *str)
{
    const unsigned char *s = (const unsigned char *)str;
    write(fd, "\"", 1);
    while (*s)
    {
        unsigned char c = *s;
        int n;
        if (c == '"' || c == '\\')
            fdprintf(fd, "\\%c", c);
        else if (c < 0x20 || c == 0x7f)
            fdprintf(fd, "\\u%04x", c);
        else if (c < 0x80)
            write(fd, &c, 1);
        else if ((n = utf8_len(s)))
        {
            write(fd, s, n);
            s += n;
            continue;
        }
        else
            write(fd, "\\ufffd", 6);
        s++;
    }
    write(fd, "\"", 1);
}

/* The next line, or false at the end. A line too long for the .cfg parser
 * is skipped to its end and marked with *too_long. */
static bool pending_line(int fd, char *line, size_t size, bool *too_long)
{
    int n = read_line(fd, line, size);
    if (n <= 0)
        return false;
    *too_long = false;
    while (strlen(line) == size - 1) /* filled: there may be more */
    {
        char rest[PENDING_LINE];
        *too_long = true;
        if (read_line(fd, rest, sizeof rest) <= 0 || strlen(rest) < sizeof rest - 1)
            break;
    }
    return true;
}

/* One pass: apply (and list) the good lines, or list the bad ones */
static void pending_pass(int in, int out, bool apply, bool *first,
                         bool *theme_changed, bool *eq_preset)
{
    char line[PENDING_LINE], why[96];
    bool too_long;
    int number = 0;

    lseek(in, 0, SEEK_SET);
    while (pending_line(in, line, sizeof line, &too_long))
    {
        char *name, *value;
        const char *reason = NULL;
        const struct settings_list *s = NULL;
        char where[16];

        number++;
        snprintf(where, sizeof where, "line %d", number);
        name = skip_whitespace(line);
        if (too_long && *name == '#')
            continue;
        if (too_long)
        {
            reason = "line too long (over 127 characters)";
            name = where;
        }
        else if (!*name || *name == '#')
            continue;
        else if (!settings_parseline(line, &name, &value))
        {
            reason = "not \"name: value\"";
            name = where;
        }
        else if (!(s = find_setting_by_cfgname(name)))
            reason = "unknown setting";
        else
            reason = pending_check(s, value, why, sizeof why);

        if (apply && !reason)
        {
            if (!string_to_cfg(name, value, theme_changed))
                continue; /* can't happen: checked */
            if (s->setting == &global_settings.quaver_eq_preset)
                *eq_preset = true;
        }
        if (apply == !reason)
        {
            if (!*first)
                write(out, ", ", 2);
            *first = false;
            if (apply)
                json_str(out, name);
            else
            {
                write(out, "{\"name\": ", 9);
                json_str(out, name);
                write(out, ", \"reason\": ", 12);
                json_str(out, reason);
                write(out, "}", 1);
            }
        }
    }
}

/* The Quaver theme cfg to load for the Appearance settings, or false if
 * it's the one in use (as quaver_appearance_changed() decides) */
static bool pending_theme_path(char *path, size_t size)
{
    char name[32];
    int dark = wanted_dark();

    theme_name(name, sizeof name, dark);
    applied = dark;
    if (!strcmp(global_settings.wps_file, name))
        return false;
    snprintf(path, size, THEME_DIR "/%s.cfg", name);
    return file_exists(path);
}

/* Set when USB is unplugged. The USB screen runs inside whatever screen
 * was open, with the system still being restored, so the settings are
 * applied at the next action instead, where the Appearance switcher
 * reloads the theme too. */
static bool pending_after_usb;

void quaver_pending_settings_after_usb(void)
{
    pending_after_usb = true;
    next_check = current_tick; /* a Scheduled switch missed during USB */
    quaver_liked_forget(); /* a sync may have changed Favourites */
    quaver_podcasts_prune(); /* B1-T43: episodes a sync removed */
    quaver_kids_after_usb(); /* KM-T01: kids.cfg may be a new one */
    quaver_resume_after_usb(); /* B1-T57: songs or episodes a sync removed */
    quaver_briefing_forget(); /* DB-T14: a sync may have made a new one */
    quaver_briefing_ask_forget(); /* BSA-T07: and a clothing question */
    quaver_sounds_forget(); /* SFS-T01: a sync may have added or removed sounds */
    quaver_mixes_forget(); /* SM-T02: mixes.cfg may be a new one */
}

static void pending_settings_tick(void)
{
    if (!pending_after_usb)
        return;
    pending_after_usb = false;
    if (!file_exists(QUAVER_PENDING_SETTINGS) &&
        !file_exists(QUAVER_PENDING_APPLYING))
        return;
    quaver_pending_settings();
    /* the open screen was drawn with the old theme */
    button_queue_post(BUTTON_REDRAW, 0);
}

static void pending_settings_apply(void);

void quaver_pending_settings(void)
{
    pending_settings_apply();
    /* B1-T74: a Scheduled switch due since the player was last on, now:
     * before the first screen, not once something plays in it */
    next_check = current_tick;
    quaver_appearance_tick();
}

static void pending_settings_apply(void)
{
    bool unfinished = file_exists(QUAVER_PENDING_APPLYING);
    bool first, theme_changed = false, eq_preset = false;
    int in = -1, out;

    if (!unfinished && !file_exists(QUAVER_PENDING_SETTINGS))
        return;

    /* An .applying file is an apply that didn't finish (the player
     * stopped part-way): report it, don't try it again */
    if (unfinished)
        remove(QUAVER_PENDING_APPLYING);
    if (file_exists(QUAVER_PENDING_SETTINGS))
    {
        if (rename(QUAVER_PENDING_SETTINGS, QUAVER_PENDING_APPLYING) < 0)
            remove(QUAVER_PENDING_SETTINGS); /* never apply twice */
        else
            in = open_utf8(QUAVER_PENDING_APPLYING, O_RDONLY);
    }

    out = open(QUAVER_SETTINGS_APPLIED ".tmp", O_WRONLY|O_CREAT|O_TRUNC, 0666);
    if (out >= 0)
    {
        /* The player's clock is local time without a zone, so this is
         * local wall-clock seconds, as in the play log */
#if CONFIG_RTC
        fdprintf(out, "{\"time\": %ld, \"applied\": [", (long)mktime(get_time()));
#else
        fdprintf(out, "{\"time\": null, \"applied\": [");
#endif
    }

    /* Appearance before, to reload the Quaver theme only on a change */
    int theme = global_settings.quaver_theme;
    int appearance = global_settings.quaver_appearance;
    int light_from = global_settings.quaver_light_from;
    int dark_from = global_settings.quaver_dark_from;

    first = true;
    if (in >= 0)
        pending_pass(in, out, true, &first, &theme_changed, &eq_preset);
    if (out >= 0)
        write(out, "], \"rejected\": [", 16);
    first = true;
    if (unfinished && out >= 0)
    {
        static const char earlier[] =
            "{\"name\": \"(earlier file)\", \"reason\": "
            "\"the player stopped while applying it; not applied again\"}";
        write(out, earlier, sizeof earlier - 1);
        first = false;
    }
    if (in >= 0)
    {
        pending_pass(in, out, false, &first, NULL, NULL);
        close(in);
    }
    if (out >= 0)
    {
        write(out, "]}\n", 3);
        close(out);
        rename(QUAVER_SETTINGS_APPLIED ".tmp", QUAVER_SETTINGS_APPLIED);
    }

    /* The EQ preset's bands; settings_apply() below applies them */
    if (eq_preset && global_settings.quaver_eq_preset >= 0 &&
        global_settings.quaver_eq_preset < QUAVER_EQ_COUNT)
        eq_preset_set(global_settings.quaver_eq_preset);

    /* Apply everything once. Each settings_apply() posts to the backlight
     * thread's 16-entry queue (brightness, timeouts), and after USB the
     * USB screen has just called it too, so a second and third call in a
     * row could overflow it. A Quaver theme change loads the theme cfg,
     * which applies, saves and reloads the skins itself (as the Appearance
     * menu does); otherwise apply and save here. */
    char path[MAX_PATH];
    if ((theme != global_settings.quaver_theme ||
         appearance != global_settings.quaver_appearance ||
         light_from != global_settings.quaver_light_from ||
         dark_from != global_settings.quaver_dark_from) &&
        pending_theme_path(path, sizeof path))
        settings_load_config(path, true);
    else
    {
        settings_apply(true);
        settings_save();
        if (theme_changed) /* the skin is in RAM: reload it */
            settings_apply_skins();
    }

    remove(QUAVER_PENDING_APPLYING);
}

/* --- Colours (USA-T03): the accent swatches --- */
static const char * const accents[QUAVER_ACCENT_COUNT] = QUAVER_ACCENT_NAMES;

/* Swatch 1 (original) is the base theme quaver-<style>-<mode>. Any other
 * swatch appends "-<accent>": the variant theme, if it's on the card (an
 * older theme set falls back to the base theme). */
static void accent_suffix(char *buf, size_t size)
{
    int accent = global_settings.quaver_accent;
    char path[MAX_PATH];
    size_t len = strlen(buf);

    if (accent <= QUAVER_ACCENT_ORIGINAL || accent >= QUAVER_ACCENT_COUNT)
        return;
    snprintf(path, sizeof(path), THEME_DIR "/%s-%s.cfg", buf, accents[accent]);
    if (file_exists(path))
        snprintf(buf + len, size - len, "-%s", accents[accent]);
}

static const int accent_names[QUAVER_ACCENT_COUNT] = {
    LANG_QUAVER_ACCENT_ORIGINAL, LANG_QUAVER_ACCENT_RED, LANG_QUAVER_ACCENT_AMBER,
    LANG_QUAVER_ACCENT_GREEN, LANG_QUAVER_ACCENT_VIOLET, LANG_QUAVER_ACCENT_PINK,
};

/* the swatch names (the skins draw lists themselves, so a list can't show
 * each name in its colour) */
static const char *colours_get_name(int i, void *data, char *buf, size_t len)
{
    (void)data; (void)buf; (void)len;
    return str(accent_names[i]);
}

int quaver_colours_screen(void)
{
    struct simplelist_info info;
    int sel;

    simplelist_info_init(&info, str(LANG_QUAVER_COLOURS), QUAVER_ACCENT_COUNT, NULL);
    info.get_name = colours_get_name;
    info.selection = global_settings.quaver_accent;
    simplelist_show_list(&info);

    sel = info.selection;   /* -1: BACK, -2: to Now Playing */
    if (sel >= 0 && sel < QUAVER_ACCENT_COUNT && sel != global_settings.quaver_accent)
    {
        global_settings.quaver_accent = sel;
        settings_save();
        quaver_appearance_changed(sel);
    }
    return 0;
}

/* Scrolling (USA-T08): see quaver.h */
bool quaver_natural_scrolling(void)
{
    /* "theme", until one is picked: Standard in every theme (B1-T76) */
    return global_settings.quaver_scrolling == QUAVER_SCROLL_NATURAL;
}

static const char *scrolling_get_name(int i, void *data, char *buf, size_t len)
{
    (void)data; (void)buf; (void)len;
    return str(i == 0 ? LANG_QUAVER_SCROLL_NATURAL : LANG_QUAVER_SCROLL_STANDARD);
}

/* Natural / Standard, on the one in use. Picking either (even the
 * default) keeps it from then on. */
int quaver_scrolling_screen(void)
{
    struct simplelist_info info;
    int value;

    simplelist_info_init(&info, str(LANG_QUAVER_SCROLLING), 2, NULL);
    info.get_name = scrolling_get_name;
    info.selection = quaver_natural_scrolling() ? 0 : 1;
    simplelist_show_list(&info);

    if (info.selection < 0)  /* -1: BACK, -2: to Now Playing */
        return 0;
    value = info.selection == 0 ? QUAVER_SCROLL_NATURAL : QUAVER_SCROLL_STANDARD;
    if (value != global_settings.quaver_scrolling)
    {
        global_settings.quaver_scrolling = value;
        settings_save();
    }
    return 0;
}

/* Hold BACK in a value list: see quaver.h */
static bool hold_back;
static long hold_back_tick;

void quaver_hold_back_request(void)
{
    hold_back = true;
    hold_back_tick = current_tick;
}

bool quaver_hold_back_take(void)
{
    bool take = hold_back && TIME_BEFORE(current_tick, hold_back_tick + HZ);
    hold_back = false;
    return take;
}

#ifdef HAVE_TAGCACHE
/* see quaver.h (UTL-T26, UTL-T28) */
/* B1-T81: before a play the user asked for (quaver.h): until there's room
 * for playback, the same steady screen as the resume's wait (UTL-T29):
 * "Committing database" with its bar, or "Wait…"; BACK: false */
bool quaver_playback_wait(void)
{
    struct wait_screen w;

    wait_screen_init(&w);
    while (true)
    {
        bool room = quaver_playback_room();
        if (room && wait_screen_may_end(&w))
            return true;
#ifdef HAVE_TAGCACHE
        if (tagcache_get_commit_step() > 0 ||
            (w.shown && w.text == LANG_TAGCACHE_INIT))
            wait_screen_update(&w, !room, LANG_TAGCACHE_INIT, commit_bar(&w),
                               tagcache_get_max_commit_step());
        else
#endif
            wait_screen_update(&w, !room, LANG_WAIT, 0, 1);
        if (action_userabort(HZ/10))
            return false;
    }
}

bool quaver_db_wait(void)
{
    struct tagcache_search tcs;
    struct wait_screen w;
    /* commit_step is 0 for a moment at both ends of a commit, while it
     * sets up its buffers and while it writes the master header, but
     * searches are still refused then; allow that long for the step to
     * start or the search to come back */
    long idle_until = current_tick + HZ;

    wait_screen_init(&w);

    while (true)
    {
        int step = tagcache_get_commit_step();
        bool done = false;

        if (step > 0)
            idle_until = current_tick + HZ;
        else if (!tagcache_is_usable()) /* not a commit: leave it to the caller */
            done = true;
        else if (tagcache_search(&tcs, tag_title))
        {
            tagcache_search_finish(&tcs);
            done = true;
        }
        else if (TIME_AFTER(current_tick, idle_until))
            done = true;

        /* A short wait shows nothing; once shown, the screen stays up long
         * enough to read, then the list replaces it */
        if (done && wait_screen_may_end(&w))
            return true;

        wait_screen_update(&w, !done, LANG_TAGCACHE_INIT, commit_bar(&w),
                           tagcache_get_max_commit_step());

        if (action_userabort(HZ/10))
            return false;
    }
}
#endif /* HAVE_TAGCACHE */

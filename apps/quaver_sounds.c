/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Sleep & Focus Sounds (SFS-T01), the player's half.
 *
 * The card (the contract; the companion writes it, SFS-T02/T03):
 *   /Sounds/<Name>.flac   one file per sound, already made to loop: its
 *                         last sample flows into its first. An optional
 *                         sort prefix "NN " is hidden ("01 Brown
 *                         noise.flac" shows as "Brown noise"). FLAC:
 *                         docs/quaver/DESIGN.md says why. Any format the
 *                         player plays is listed, but only FLAC is gapless.
 *   /Sounds/credits.txt   credits and licences (B1-T59's text format: a
 *                         title line, a second line, a blank line, the
 *                         text), shown as the list's last row, About.
 *   /.quaver/sounds.state the player's: "sound: <file>" (the last one),
 *                         "timer: <0-7>" (the Timer row's choice),
 *                         "active: 1" while the playlist is a sound's and
 *                         "mix: <name>" while it's a mix's (SM-T03).
 *
 * Home → Sounds (a Home item, hidden without sounds) lists them, then
 * Timer and About. OK on a sound plays it, looping until it's stopped or
 * the timer ends, and opens Sounds' own Now Playing: the name, the timer
 * and play / pause; PREV / NEXT change sound, the wheel and the volume
 * buttons set the volume.
 *
 * Looping. A sound plays as a playlist of the same file, several times,
 * and each time one starts another is added at the end, so there are
 * always copies ahead. Moving from one copy to the next is an ordinary
 * gapless track change, and the user's Repeat setting is left alone (a
 * Repeat One that a settings save could write to config.cfg). Measured in
 * the simulator with a looped sine: no gap and no click with FLAC.
 *
 * The timer is the stock sleep timer (apps/quaver_sleep.c sets it, as the
 * Now Playing menu's Sleep Timer does): what it does at the end (turn off,
 * or pause while charging) is stock's. While a sound plays, its last 60 s
 * fade the volume down (sound_set_volume(); Sounds' saved volume isn't
 * touched: quaver_volume_hold(), B1-T75) and the sound pauses just before
 * the end, then the volume is set back for next time.
 *
 * Sounds aren't music: not in the database (its scan paths are /Music and
 * /Playlists), not on Music's resume card or kept as the music to resume,
 * not Liked or added to playlists, always 1x (QUAVER_SPEED_SOUND), not
 * counted as damaged short plays, and not resumed at power on.
 *
 * Mixes (SM-T03): several sounds at once, each at its own level (the
 * engine, apps/quaver_mix.c; the saved mixes, apps/quaver_mixes.c). The
 * list has them first, then New mix, then the sounds; OK plays one, hold
 * OK edits, renames or deletes it. The editor lists the mix's sounds with
 * their levels (OK: the level on the picker's segmented bar; hold OK:
 * remove), then Add a sound, the name and Save. While a mix plays, Sounds'
 * Now Playing lists its sounds with their levels: PREV / NEXT choose one,
 * the wheel sets its level live (the volume buttons still the volume), and
 * the levels are saved back to the mix. In Kids Mode (SM-T10) the list
 * has the allowed mixes first (no New mix), OK plays one, and there's no
 * menu; its Now Playing sets only the volume, so nothing is saved to it.
 *
 * Nothing is allocated: the names, the credits and the state are static.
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
#include <string.h>
#include <ctype.h>
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "dir.h"
#include "action.h"
#include "audio.h"
#include "sound.h"
#include "playback.h"
#include "playlist.h"
#include "appevents.h"
#include "settings.h"
#include "misc.h"
#include "filetypes.h"
#include "root_menu.h"
#include "gui/list.h"
#include "lcd.h"
#include "font.h"
#include "viewport.h"
#include "screen_access.h"
#include "powermgmt.h"
#include "timefuncs.h"
#include "lang.h"
#include "splash.h"
#include "gui/wps.h"
#include "gui/skin_engine/skin_engine.h"
#include "statusbar-skinned.h"
#include "gui/yesno.h"
#include "keyboard.h"
#include "quaver.h"
#include "quaver_shapes.h"

#define SOUNDS_DIR      "/Sounds"
#define CREDITS_FILE    SOUNDS_DIR "/credits.txt"
#define STATE_FILE      QUAVER_DATA_DIR "/sounds.state"
#define STATE_TMP       QUAVER_DATA_DIR "/sounds.state.tmp"
#define MAX_SOUNDS      64
#define POOL_SIZE       4096
#define COPIES          3       /* the copies ahead of the one playing */
#define FADE_S          60      /* the timer's fade, its last seconds */
#define CREDITS_SIZE    8192

static char pool[POOL_SIZE];        /* the file names, NUL-ended */
static uint16_t sounds[MAX_SOUNDS]; /* offsets in pool, sorted */
static int count;
static int known = -1;              /* -1 not read, 0 none, 1 some */
static bool known_kids;             /* known for Kids Mode, at: */
static unsigned int known_gen;      /* its list's generation */

/* the state */
static char last_sound[MAX_PATH];   /* a file name in /Sounds */
static int timer_choice;            /* index into timer_min[] */
static bool active;                 /* the playlist is a sound's */
static char last_mix[32];           /* SM-T03: and a mix's, by its name */
static bool state_read;
/* the timer's fade: the volume it started from (sound_set_volume() keeps
 * every value it's given as the volume to save), and the last one it set */
static bool fading;
static int fade_base, fade_set;

/* the Timer row: Off, minutes, and until 07:00 (-1) */
static const short timer_min[] = { 0, 15, 30, 45, 60, 90, 120, -1 };
#define TIMER_COUNT ((int)ARRAYLEN(timer_min))
#define MORNING_H   7

/* SM-T09: a path without a volume's prefix. With HAVE_MULTIVOLUME (the
 * Eros Q), once dircache is built the playlist spells its tracks from it:
 * "/<microSD0>/Sounds/x.flac" for "/Sounds/x.flac". A copy that started
 * after that was taken for music (the Music volume, Music's resume card,
 * its own title) and the loop stopped topping up. */
const char *quaver_path_unvolumed(const char *path)
{
    if (path && path[0] == '/' && path[1] == '<')
    {
        const char *end = strchr(path + 2, '>');
        if (end && (end[1] == '/' || end[1] == '\0'))
            return end + 1;
    }
    return path;
}

/* The one test of a Sound's track (its kind, Sounds' volume, Home's and
 * Now Playing's title, kept out of Music's card): every check asks this,
 * so it must hold whichever way the playlist spells the path */
bool quaver_is_sound(const char *path)
{
    path = quaver_path_unvolumed(path);
    return path && !strncasecmp(path, SOUNDS_DIR "/", sizeof(SOUNDS_DIR));
}

/* the same file, as the card has it (case aside, as FAT's names) */
static bool same_path(const char *a, const char *b)
{
    return !strcasecmp(quaver_path_unvolumed(a), quaver_path_unvolumed(b));
}

/* --- the files ----------------------------------------------------------- */

/* "01 Brown noise.flac" → "Brown noise": the sort prefix, exactly two
 * digits and a space, once, and the extension go. The companion's
 * sounds.DisplayName() is the same: Kids Mode's kids.cfg names sounds by it
 * ("50 01 Sea.wav" is "01 Sea", "7 Up.flac" stays "7 Up"). */
const char *quaver_sound_name(const char *file, char *buf, size_t size)
{
    strmemccpy(buf, file, size);
    char *dot = strrchr(buf, '.');
    if (dot)
        *dot = '\0';
    if (strlen(buf) > 3 && isdigit((unsigned char)buf[0]) &&
        isdigit((unsigned char)buf[1]) && buf[2] == ' ')
        memmove(buf, buf + 3, strlen(buf + 3) + 1);
    return buf;
}

static bool sound_file(DIR *d, struct dirent *e)
{
    return e->d_name[0] != '.' && !(dir_get_info(d, e).attribute & ATTR_DIRECTORY)
        && (filetype_get_attr(e->d_name) & FILE_ATTR_MASK) == FILE_ATTR_AUDIO
        && sizeof(SOUNDS_DIR) + strlen(e->d_name) < MAX_PATH;
}

/* a sound for the list: in Kids Mode only the allowed ones (SFS-T05) */
static bool sound_listed(DIR *d, struct dirent *e)
{
    char name[MAX_PATH];
    return sound_file(d, e) && (!quaver_kids_active() ||
        quaver_kids_sound_allowed(quaver_sound_name(e->d_name, name, sizeof(name))));
}

static void known_for(void)
{
    known_kids = quaver_kids_active();
    known_gen = quaver_kids_generation();
}

static int cmp_name(const void *a, const void *b)
{
    return strcasecmp(pool + *(const uint16_t *)a, pool + *(const uint16_t *)b);
}

/* SM-T10: the saved mixes Kids Mode allows */
static int kids_mixes(void)
{
    struct quaver_mix m;
    int n = 0;
    for (int i = 0; i < quaver_mixes_count(); i++)
        n += quaver_mixes_get(i, &m) && quaver_kids_mix_allowed(m.name);
    return n;
}

static void load_sounds(void)
{
    size_t used = 0;
    count = 0;
    DIR *d = opendir(SOUNDS_DIR);
    if (d)
    {
        struct dirent *e;
        while ((e = readdir(d)) && count < MAX_SOUNDS)
        {
            if (!sound_listed(d, e))
                continue;
            size_t n = strlen(e->d_name) + 1;
            if (used + n > sizeof(pool))
                break;
            memcpy(pool + used, e->d_name, n);
            sounds[count++] = used;
            used += n;
        }
        closedir(d);
    }
    qsort(sounds, count, sizeof(sounds[0]), cmp_name);
    known_for();
    /* SM-T10: in Kids Mode an allowed mix is a reason to show Sounds */
    known = count > 0 || (known_kids && kids_mixes() > 0);
}

bool quaver_sounds_available(void)
{
    /* Kids Mode turned on or off, or its list changed: again */
    if (known >= 0 && (known_kids != quaver_kids_active() ||
                       (known_kids && known_gen != quaver_kids_generation())))
        known = -1;
    if (known < 0)
    {
        known_for();
        /* Home asks: is there one at all (stops at the first) */
        known = 0;
        DIR *d = opendir(SOUNDS_DIR);
        if (d)
        {
            struct dirent *e;
            while (!known && (e = readdir(d)))
                if (sound_listed(d, e))
                    known = 1;
            closedir(d);
        }
        /* SM-T10: in Kids Mode an allowed mix is a reason to show Sounds */
        if (!known && known_kids && kids_mixes() > 0)
            known = 1;
    }
    return known > 0;
}

void quaver_sounds_forget(void)
{
    known = -1;
}

bool quaver_sounds_kids_remove(const char *name)
{
    char other[MAX_PATH];
    bool ok = quaver_kids_edit(false, QUAVER_KIDS_SOUNDS, "", NULL);
    DIR *d = ok ? opendir(SOUNDS_DIR) : NULL;
    if (d)
    {
        struct dirent *e;
        while (ok && (e = readdir(d)))
            if (sound_file(d, e) &&
                strcasecmp(quaver_sound_name(e->d_name, other, sizeof(other)), name))
                ok = quaver_kids_edit(true, QUAVER_KIDS_SOUND, other, NULL);
        closedir(d);
    }
    quaver_sounds_forget();
    return ok;
}

static const char *path_file(const char *path)
{
    const char *slash = strrchr(path, '/');
    return slash ? slash + 1 : path;
}

/* --- the state ----------------------------------------------------------- */

static void state_load(void)
{
    static char line[MAX_PATH + 16];
    if (state_read)
        return;
    state_read = true;
    int fd = open(STATE_FILE, O_RDONLY);
    if (fd < 0)
        return;
    while (read_line(fd, line, sizeof(line)) > 0)
    {
        if (!strncmp(line, "sound: ", 7))
            strmemccpy(last_sound, line + 7, sizeof(last_sound));
        else if (!strncmp(line, "timer: ", 7))
        {
            int t = atoi(line + 7);
            timer_choice = t >= 0 && t < TIMER_COUNT ? t : 0;
        }
        else if (!strncmp(line, "active: ", 8))
            active = atoi(line + 8) != 0;
        else if (!strncmp(line, "mix: ", 5))
            strmemccpy(last_mix, line + 5, sizeof(last_mix));
        else if (!strncmp(line, "volume: ", 8))
        {
            /* turned off while fading: the volume from before the fade */
            fading = true;
            fade_base = atoi(line + 8);
        }
    }
    close(fd);
}

static void state_save(void)
{
    remove(STATE_TMP);
    int fd = open(STATE_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return;
    fdprintf(fd, "# Quaver sounds\nsound: %s\ntimer: %d\nactive: %d\n",
             last_sound, timer_choice, active ? 1 : 0);
    if (last_mix[0])
        fdprintf(fd, "mix: %s\n", last_mix);
    if (fading)     /* while the volume is the fade's */
        fdprintf(fd, "volume: %d\n", fade_base);
    if (close(fd) == 0)
        rename(STATE_TMP, STATE_FILE);
}

/* --- the timer ----------------------------------------------------------- */

/* seconds from now to MORNING_H:00, today's or tomorrow's */
static int until_morning(void)
{
    struct tm *tm = get_time();
    int now = tm->tm_hour * 3600 + tm->tm_min * 60 + tm->tm_sec;
    int left = MORNING_H * 3600 - now;
    return left > 0 ? left : left + 24 * 3600;
}

static const char *timer_format(int idx, char *buf, size_t size)
{
    int m = timer_min[idx];
    if (m < 0)
        snprintf(buf, size, "Until %02d:00", MORNING_H);
    else if (m == 0)
        strmemccpy(buf, str(LANG_OFF), size);
    else
        quaver_sleep_format(buf, size, m * 60, NULL);
    return buf;
}

/* the stock sleep timer for the Timer row's choice (Off stops it) */
static void timer_start(void)
{
    int m = timer_min[timer_choice];
    quaver_sleep_set(m < 0 ? until_morning() : m * 60);
}

/* --- playing ------------------------------------------------------------- */

static const struct mp3entry *playing_sound(void)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    return id3 && quaver_is_sound(id3->path) ? id3 : NULL;
}

bool quaver_sounds_playing(void)
{
    return playing_sound() != NULL;
}

/* A file in /Sounds plays, from the start, as COPIES copies; the timer
 * starts if it's set and isn't running. SM-T01: by name, for a mix's
 * first layer too (apps/quaver_mix.c) */
bool quaver_sounds_play_file(const char *file)
{
    char path[MAX_PATH];

    snprintf(path, sizeof(path), SOUNDS_DIR "/%s", file);
    const struct mp3entry *id3 = playing_sound();
    if (id3 && same_path(id3->path, path))
    {
        if (audio_status() & AUDIO_STATUS_PAUSE)
            audio_resume();
        return true;
    }
    /* a sound's playlist is nothing to lose: no "Erase current playlist?" */
    if (!id3 && !active && !warn_on_pl_erase())
        return false;
    /* B1-T81: room for playback first (a commit at power on holds it) */
    if (!quaver_playback_wait())
        return false;
    /* the music this replaces, kept for Music's resume card (B1-T57) */
    quaver_resume_music_save();
    if (playlist_create(NULL, NULL) < 0)
        return false;
    for (int c = 0; c < COPIES; c++)
        if (playlist_insert_track(NULL, path, PLAYLIST_INSERT_LAST,
                                  false, false) < 0)
            return false;
    playlist_sync(NULL);
    playlist_set_modified(NULL, false);
    strmemccpy(last_sound, file, sizeof(last_sound));
    active = true;
    state_save();
    playlist_start(0, 0, 0);
    /* The skins' track (Line's Home card) is set by the theme's Now
     * Playing's track events, registered the first time it opens; Sounds
     * don't open it. The playing slot: it stays the one playing. */
    get_wps_state()->id3 = audio_current_track();
    skin_request_full_update(WPS);
    if (timer_choice && !get_sleep_timer_active())
        timer_start();
    return true;
}

/* sound i alone: a mix playing ends (SM-T01), even if it starts with it */
static bool play_sound(int i)
{
    quaver_mix_stop();
    return quaver_sounds_play_file(pool + sounds[i]);
}

/* the sound playing (or paused) in the list, -1 if none */
static int sound_index(const char *file)
{
    for (int i = 0; i < count; i++)
        if (!strcmp(pool + sounds[i], file))
            return i;
    return -1;
}

#ifdef SIMULATOR
/* The resume test hook's "sound <file>" (apps/quaver_resume.c, SFS-T11):
 * that file of /Sounds plays as Sounds' list plays it. Never on a device. */
bool quaver_sounds_test_play(const char *file)
{
    load_sounds();
    int i = sound_index(file);
    return i >= 0 && play_sound(i);
}
#endif

/* --- the loop: each track change (SFS-T07) -------------------------------- */

/* As a copy starts, copies are added at the end until COPIES - 1 follow it.
 * The next one is already there, so the flush and reload a playlist change
 * makes is long before the next track change: gapless as before.
 *
 * In playback's track change event, in the audio thread, not at the UI's
 * action update: that only runs while a screen asks for buttons, and a copy
 * that starts without one leaves the copies ahead running out (two or three
 * plays, then silence). The audio thread changes the playlist here as it
 * does in stock's playlist_next() (the same lock). Only while the playlist
 * playing is still this sound's: playlist_peek(0) is the file playing, and
 * play_sound() making a new playlist doesn't get a copy of the old one. */
static void track_change(unsigned short id, void *data)
{
    static char cur[MAX_PATH];  /* the audio thread's only */
    const struct track_event *ev = data;
    (void)id;

    if (!ev || !ev->id3 || !quaver_is_sound(ev->id3->path))
        return;
    const char *path = playlist_peek(0, cur, sizeof(cur));
    if (!path || !same_path(path, ev->id3->path))
        return;
    int added = 0;
    while (added < COPIES &&
           playlist_amount() - playlist_get_display_index() < COPIES - 1)
    {
        if (playlist_insert_track(NULL, ev->id3->path, PLAYLIST_INSERT_LAST,
                                  false, false) < 0)
            break;
        added++;
    }
    if (added)
    {
        playlist_sync(NULL);    /* the control file, then the flush */
        /* not a change of the user's: playing something else after it
         * doesn't ask "Erase current playlist?" */
        playlist_set_modified(NULL, false);
    }
}

/* --- each action update (quaver.c) --------------------------------------- */

/* The volume back as it was before the fade. Paused or stopped, a second
 * later: a pause fades out on its own, and a louder volume would be heard
 * in its tail. */
static void fade_end(void)
{
    static long quiet_since;
    if (!fading)
        return;
    if (!audio_status() || (audio_status() & AUDIO_STATUS_PAUSE))
    {
        if (!quiet_since)
            quiet_since = current_tick | 1;
        if (!TIME_AFTER(current_tick, quiet_since + HZ))
            return;
    }
    quiet_since = 0;
    fading = false;
    quaver_volume_hold(false);  /* Sounds' own, unless something else plays */
    status_save(false);
    state_save();
}

void quaver_sounds_tick(void)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;

    state_load();
    if (id3 && id3->path[0] && !quaver_is_sound(id3->path))
    {
        /* something else plays: the playlist isn't a sound's any more */
        fade_end();
        if (active)
        {
            active = false;
            state_save();
        }
        return;
    }
    if (!id3 || !id3->path[0])
    {
        fade_end();
        return;
    }

    /* The loop's copies are added at each track change (track_change()),
     * not here. */

    /* SM-T03: a mix or a sound: kept for the cards (quaver_sounds_last_mix()) */
    const struct quaver_mix *mix = quaver_mix_current();
    const char *mix_name = mix ? mix->name : "";
    if (strcmp(mix_name, last_mix))
    {
        strmemccpy(last_mix, mix_name, sizeof(last_mix));
        state_save();
    }

    /* The timer's fade: from the volume set to the lowest, in the dB
     * steps of the volume setting, over the last FADE_S seconds; paused
     * at the end, then the volume as it was */
    if (!get_sleep_timer_active() || (audio_status() & AUDIO_STATUS_PAUSE))
    {
        fade_end();
        return;
    }
    int secs = get_sleep_timer();
    if (secs > FADE_S)
    {
        fade_end();
        return;
    }
    if (secs <= 2)     /* the stock timer's end is next: stop first */
    {
        audio_pause();
        return;
    }
    if (!fading)
    {
        fading = true;
        quaver_volume_hold(true);   /* B1-T75: the fade's isn't Sounds' */
        fade_base = fade_set = global_status.volume;
        state_save();   /* the volume to come back to, if it turns off */
    }
    else if (global_status.volume != fade_set)
    {
        /* the volume buttons in the fade: they move what it fades from */
        fade_base = MAX(sound_min(SOUND_VOLUME),
                        MIN(sound_max(SOUND_VOLUME),
                            fade_base + global_status.volume - fade_set));
        quaver_volume_held_set(fade_base);
    }
    int vmin = sound_min(SOUND_VOLUME);
    int v = fade_base + (vmin - fade_base) * (FADE_S - secs) / FADE_S;
    if (v != fade_set || global_status.volume != fade_set)
    {
        sound_set_volume(v);
        fade_set = global_status.volume;  /* as limited */
    }
}

void quaver_sounds_init(void)
{
    add_event(PLAYBACK_EVENT_TRACK_CHANGE, track_change);
    state_load();
    if (fading)         /* turned off in a fade: its volume back */
    {
        fading = false;
        global_status.volume = fade_base;
        setvol();
        state_save();
    }
}

/* Power on with the last playlist a sound's: not resumed (Home instead),
 * and Home's Player resumes the music instead (quaver.h) */
bool quaver_sounds_was_last(void)
{
    state_load();
    return active;
}

/* SM-T03: the mix that played last, if the playlist is still a sound's
 * and the mix is still saved; NULL for a sound */
const char *quaver_sounds_last_mix(void)
{
    state_load();
    return active && last_mix[0] && quaver_mixes_name_taken(last_mix, -1)
           ? last_mix : NULL;
}

/* --- Sounds' Now Playing ------------------------------------------------- */

#define FONT_TITLE_LINE   FONT_DIR "/23-Inter-SemiBold.fnt"
#define FONT_CAPS_LINE    FONT_DIR "/13-Inter-MediumCaps.fnt"
#define FONT_TITLE_ORBIT  FONT_DIR "/23-InterDisplay-SemiBold.fnt"
#define FONT_CAPS_ORBIT   FONT_DIR "/14-JetBrainsMono-Medium.fnt"

static void put_centre(const char *s, int y, int font, unsigned colour)
{
    int w = 0, h;
    font_getstringsize(s, &w, &h, font);
    lcd_setfont(font);
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    lcd_putsxy(MAX(0, (LCD_WIDTH - w) / 2), y, s);
    lcd_set_drawmode(DRMODE_SOLID);
}

static void put_at(const char *s, int x, int y, int font, unsigned colour)
{
    lcd_setfont(font);
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    lcd_putsxy(x, y, s);
    lcd_set_drawmode(DRMODE_SOLID);
}

static int text_width(const char *s, int font)
{
    int w = 0, h;
    font_getstringsize(s, &w, &h, font);
    return w;
}

/* cut to end in "…" only if it's wider than w */
static void fit(char *buf, size_t size, int w, int font)
{
    if (text_width(buf, font) > w)
        quaver_ellipsize(buf, size, w, font);
}

/* "Timer: 45 min left", "Timer: Off", "Fading out" */
static const char *np_timer(char *line, size_t size, bool paused)
{
    char left[24];
    if (get_sleep_timer_active())
    {
        int secs = get_sleep_timer();
        if (secs <= FADE_S && !paused)
            strmemccpy(line, "Fading out", size);
        else
            snprintf(line, size, "Timer: %s left",
                     quaver_sleep_format(left, sizeof(left), MAX(secs, 1), NULL));
    }
    else
        strmemccpy(line, "Timer: Off", size);
    return line;
}

/* --- a mix on Sounds' Now Playing (SM-T03) --- */

#define MIX_LEVEL_STEP  5           /* the wheel's and the picker's step */
#define MIX_LEVEL_NEW   50          /* a sound just added */
#define MIX_SAVE_AFTER  (2 * HZ)    /* live levels saved once still this long */
#define MIX_TILE        48
#define MIX_ROW_Y       60          /* the Volume row, from the top (SM-T07) */
#define MIX_ROW_H       20
#define MIX_VOL_GAP     6           /* between it and the sounds: a rule */
/* the sounds' rows: under Volume; six fit above the bottom */
#define MIX_SOUND_Y(i)  (MIX_ROW_Y + MIX_ROW_H + MIX_VOL_GAP + (i) * MIX_ROW_H)
#define MIX_SEGS        10          /* each 10 % */
#define MIX_SEG         8
#define MIX_SEG_GAP     3
#define MIX_SEG_R       (2 * SUB)
#define MIX_BAR_W       (MIX_SEGS * MIX_SEG + (MIX_SEGS - 1) * MIX_SEG_GAP)
#define MIX_BAR_X       (LCD_WIDTH - 16 - MIX_BAR_W)
#define FONT_BODY_LINE  FONT_DIR "/17-Inter.fnt"    /* Line .wps */
#define FONT_SMALL_LINE FONT_DIR "/15-Inter.fnt"    /* Line .wps, SM-T07 */

#define MIX_SEL_VOL     (-1)        /* np_layer: the Volume row (SM-T08) */
static int np_layer = MIX_SEL_VOL;  /* the row the wheel sets: Volume, or
                                     * a sound */
static bool levels_dirty;           /* changed live, not saved yet */
static long levels_changed;

/* a mix's level as Line's segmented bar, small: in the accent for the
 * sound the wheel sets, else the secondary colour */
static void level_bar(int x, int y, int level, unsigned on, unsigned off)
{
    int lit = (level * MIX_SEGS + 50) / 100;
    for (int i = 0; i < MIX_SEGS; i++)
    {
        int sx = x + i * (MIX_SEG + MIX_SEG_GAP);
        struct quaver_shape sh = { .type = SH_RRECT, .x0 = sx * SUB, .y0 = y * SUB,
                                   .x1 = (sx + MIX_SEG) * SUB, .y1 = (y + MIX_SEG) * SUB,
                                   .r = MIX_SEG_R };
        quaver_fill_shape(&sh, i < lit ? on : off, sx, y, MIX_SEG, MIX_SEG);
    }
}

/* a row of the mix: its label, its value and a bar filled to level (0..100) */
static void mix_row(const char *label, const char *value, int level, int y,
                    unsigned label_col, unsigned col,
                    const struct quaver_look *l, int vfont, int body)
{
    char name[MAX_PATH];
    int fh = font_get(body)->height;
    int vh = vfont == FONT_UI ? 13 : font_get(vfont)->height;
    strmemccpy(name, label, sizeof(name));
    fit(name, sizeof(name), MIX_BAR_X - 16 - 52, body);
    put_at(name, 16, y, body, label_col);
    put_at(value, MIX_BAR_X - 10 - text_width(value, vfont),
           y + (fh - vh) / 2 + 1, vfont, col);
    level_bar(MIX_BAR_X, y + (fh - MIX_SEG) / 2, level, col,
              QUAVER_LINE_DIVIDER(l->dark));
}

/* SM-T07: the player's volume (the volume buttons', Sounds' remembered one,
 * B1-T75), as Line's Now Playing shows it: in dB, the bar over the
 * volume's range as %pv fills it (skin_display.c). SM-T08: a row as the
 * sounds' are, the first, in the accent when the wheel sets it. */
static void np_volume(const struct quaver_look *l, int y, int caps, int body)
{
    char db[16], value[24];
    int minvol = sound_min(SOUND_VOLUME), maxvol = sound_max(SOUND_VOLUME);
    int vol = global_status.volume;
#if defined(HAVE_PERCEPTUAL_VOLUME) || defined(HAVE_TOUCHSCREEN)
    int level = to_normalized_volume(vol, minvol, maxvol, 100);
#else
    int level = maxvol > minvol ? (vol - minvol) * 100 / (maxvol - minvol) : 0;
#endif
    format_sound_value_ex(db, sizeof(db), SOUND_VOLUME, vol, true);
    snprintf(value, sizeof(value), "%s dB", db);
    /* "dB" needs a lowercase b: Line's 15 px Inter (its album's), not the
     * caps font the sounds' "80%" are in */
    int small = quaver_loaded_font(FONT_SMALL_LINE);
    bool sel = np_layer == MIX_SEL_VOL;
    mix_row(str(LANG_VOLUME), value, level, y, sel ? l->acc : l->fg,
            sel ? l->acc : l->muted, l, small == FONT_UI ? caps : small, body);
}

/* the tile and the mix's name beside it, playing and the timer under the
 * name, then each sound: its name, level and bar (no SOUNDS caption: six
 * sounds need the room) */
static void np_draw_mix(const struct quaver_mix *m, const struct quaver_look *l,
                        int top, int title, int caps, int body)
{
    char name[MAX_PATH], line[48];
    bool paused = audio_status() & AUDIO_STATUS_PAUSE;
    int x = 16 + MIX_TILE + 14;

    quaver_sound_tile(l->bg, 16, top + 6, MIX_TILE, 5 * 8);
    strmemccpy(name, m->name, sizeof(name));
    fit(name, sizeof(name), LCD_WIDTH - 16 - x, title);
    put_at(name, x, top + 4, title, l->fg);
    const char *state = paused ? "PAUSED" : "PLAYING";
    put_at(state, x, top + 38, caps, paused ? l->muted : l->acc);
    snprintf(line, sizeof(line), " \xc2\xb7 %s",
             np_timer(name, sizeof(name), paused));
    put_at(line, x + text_width(state, caps), top + 38, caps, l->muted);

    /* SM-T07: the player's volume first, a rule, then each sound */
    np_volume(l, top + MIX_ROW_Y, caps, body);
    lcd_set_foreground(QUAVER_LINE_DIVIDER(l->dark));
    lcd_hline(16, LCD_WIDTH - 16,
              top + MIX_ROW_Y + MIX_ROW_H + MIX_VOL_GAP / 2 - 1);
    for (int i = 0; i < m->count; i++)
    {
        char pct[8];
        bool sel = i == np_layer;
        quaver_sound_name(m->layer[i].file, name, sizeof(name));
        snprintf(pct, sizeof(pct), "%d%%", m->layer[i].level);
        mix_row(name, pct, m->layer[i].level, top + MIX_SOUND_Y(i),
                sel ? l->acc : l->fg, sel ? l->acc : l->muted, l, caps, body);
    }
}

/* the saved mix that's playing (by its name: names are unique), -1 */
static int mix_saved_index(const struct quaver_mix *m, struct quaver_mix *out)
{
    for (int i = 0; m && i < quaver_mixes_count(); i++)
        if (quaver_mixes_get(i, out) && !strcasecmp(out->name, m->name))
            return i;
    return -1;
}

/* the levels set live, saved back to the mix (its sounds by file: an edit
 * since may have moved them) */
static void levels_save(void)
{
    struct quaver_mix saved;
    const struct quaver_mix *m = quaver_mix_current();
    if (!levels_dirty)
        return;
    levels_dirty = false;
    if (quaver_kids_active())   /* SM-T10: never a kid's change */
        return;
    int i = mix_saved_index(m, &saved);
    if (i < 0)
        return;
    for (int a = 0; a < saved.count; a++)
        for (int b = 0; b < m->count; b++)
            if (!strcmp(saved.layer[a].file, m->layer[b].file))
                saved.layer[a].level = m->layer[b].level;
    quaver_mixes_save(i, &saved);
}

static void level_step(const struct quaver_mix *m, int dir)
{
    if (np_layer >= m->count)
        np_layer = MIX_SEL_VOL;
    if (np_layer == MIX_SEL_VOL)
    {
        /* SM-T08: the player's volume, as the volume buttons set it (its
         * step, limits and Sounds' remembered volume, B1-T75); not the
         * mix's, nothing saved to it */
        adjust_volume(dir);
        return;
    }
    int level = m->layer[np_layer].level + dir * MIX_LEVEL_STEP;
    level = MAX(0, MIN(100, level));
    if (level == m->layer[np_layer].level)
        return;
    quaver_mix_set_level(np_layer, level);
    levels_dirty = true;
    levels_changed = current_tick;
}

/* the wheel, not the volume buttons (the same actions on Now Playing) */
static bool from_wheel(void)
{
    int button = 0;
    get_action_statuscode(&button);
    return button & (BUTTON_SCROLL_FWD | BUTTON_SCROLL_BACK);
}

#define NP_TILE         78          /* SFS-T08: the sound tile, Line */
#define NP_TILE_R_X8    (7 * 8)
static void np_draw(const struct quaver_look *l, int top, int title, int caps,
                    int body)
{
    char name[MAX_PATH], line[48];
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    bool paused = audio_status() & AUDIO_STATUS_PAUSE;
    const struct quaver_mix *mix = quaver_mix_current();

    lcd_set_foreground(l->bg);
    lcd_fillrect(0, top, LCD_WIDTH, LCD_HEIGHT - top);
    if (mix && mix->count > 0)
    {
        np_draw_mix(mix, l, top, title, caps, body);
        lcd_update_rect(0, top, LCD_WIDTH, LCD_HEIGHT - top);
        if (l->style == QUAVER_THEME_LINE)
            quaver_pomodoro_header(QUAVER_HEADER_Y, caps, l->muted, l->bg);
        return;
    }

    /* SFS-T08: Line has the sound tile above the name, as on its Home
     * card and Now Playing (78 px, radius 7); the text moves down */
    bool tile = l->style == QUAVER_THEME_LINE;
    int y_name = tile ? top + 120 : top + 80;
    if (tile)
    {
        put_centre("SOUNDS", top + 8, caps, l->muted);
        quaver_sound_tile(l->bg, (LCD_WIDTH - NP_TILE) / 2, top + 30,
                          NP_TILE, NP_TILE_R_X8);
    }
    else
        put_centre("SOUNDS", top + 26, caps, l->muted);
    quaver_sound_name(id3 ? path_file(id3->path) : last_sound, name, sizeof(name));
    /* a long name in the UI's own font size: cut, not wrapped */
    int w, h;
    font_getstringsize(name, &w, &h, title);
    if (w > LCD_WIDTH - 24)
    {
        size_t n = strlen(name);
        while (n > 1 && w > LCD_WIDTH - 40)
        {
            do n--; while (n > 1 && ((unsigned char)name[n] & 0xc0) == 0x80);
            name[n] = '\0';
            font_getstringsize(name, &w, &h, title);
        }
        strlcat(name, "\xe2\x80\xa6", sizeof(name));
    }
    put_centre(name, y_name, title, l->fg);

    put_centre(np_timer(line, sizeof(line), paused), y_name + 38, caps, l->muted);
    put_centre(paused ? "PAUSED" : "PLAYING", y_name + (tile ? 62 : 70), caps,
               paused ? l->muted : l->acc);
    lcd_update_rect(0, top, LCD_WIDTH, LCD_HEIGHT - top);
    /* PT-T04: the status bar is off here: the Pomodoro's time in its place,
     * as the status bar has it (Line) */
    if (tile)
        quaver_pomodoro_header(QUAVER_HEADER_Y, caps, l->muted, l->bg);
}

/* Returns 0 (back to the list), GO_TO_ROOT (Home, USB) or GO_TO_WPS
 * (hold BACK: nothing else to show, the same) */
static int now_playing(void)
{
    struct quaver_look l;
    static struct viewport vp;  /* zeroed: the main frame buffer */
    struct viewport ui, *last;
    int title, caps, body, to = 0;
    bool done = false;

    quaver_get_look(&l);
    viewport_set_defaults(&ui, SCREEN_MAIN);
    if (l.style == QUAVER_THEME_ORBIT)
    {
        title = quaver_loaded_font(FONT_TITLE_ORBIT);
        caps = quaver_loaded_font(FONT_CAPS_ORBIT);
    }
    else
    {
        title = quaver_loaded_font(FONT_TITLE_LINE);
        caps = quaver_loaded_font(FONT_CAPS_LINE);
    }
    body = quaver_loaded_font(FONT_BODY_LINE);
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
    viewport_set_fullscreen(&vp, SCREEN_MAIN);
    vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
    last = lcd_set_viewport(&vp);
    quaver_hold_back_eat(); /* SFS-T12: a hold BACK that opened it */
    np_layer = MIX_SEL_VOL; /* SM-T08: a mix's page opens on Volume */

    while (!done)
    {
        if (!audio_status())
            break;      /* stopped: the timer, or stopped elsewhere */
        lcd_set_viewport(&vp);
        np_draw(&l, ui.y, title, caps, body);
        quaver_pomodoro_may_return();   /* PT-T15: as a list */
        int action = get_action(CONTEXT_WPS, HZ / 2);
        const struct mp3entry *id3 = playing_sound();
        int i = id3 ? sound_index(path_file(id3->path)) : -1;
        /* SM-T03: a mix: PREV / NEXT choose its sound, the wheel sets
         * its level */
        const struct quaver_mix *mix = quaver_mix_current();
        if (mix && mix->count > 0)
        {
            /* SM-T10: in Kids Mode only the volume: no sound's level */
            bool kids = quaver_kids_active();
            if (np_layer >= mix->count || kids)
                np_layer = MIX_SEL_VOL;
            /* the rows: Volume (MIX_SEL_VOL), then each sound */
            switch (action)
            {
                case ACTION_WPS_SKIPNEXT:
                    if (kids)
                        continue;
                    np_layer = np_layer + 1 >= mix->count ? MIX_SEL_VOL
                                                          : np_layer + 1;
                    continue;
                case ACTION_WPS_SKIPPREV:
                    if (kids)
                        continue;
                    np_layer = np_layer <= MIX_SEL_VOL ? mix->count - 1
                                                       : np_layer - 1;
                    continue;
                case ACTION_WPS_VOLUP:
                case ACTION_WPS_VOLDOWN:
                    if (from_wheel())
                    {
                        level_step(mix, action == ACTION_WPS_VOLUP ? 1 : -1);
                        continue;
                    }
                    break;
            }
            if (levels_dirty && TIME_AFTER(current_tick, levels_changed + MIX_SAVE_AFTER))
                levels_save();
        }
        switch (action)
        {
            case ACTION_WPS_PLAY:
                if (audio_status() & AUDIO_STATUS_PAUSE)
                    audio_resume();
                else
                    audio_pause();
                break;
            case ACTION_WPS_SKIPNEXT:
                if (count > 1 && i >= 0)
                    play_sound((i + 1) % count);
                break;
            case ACTION_WPS_SKIPPREV:
                if (count > 1 && i >= 0)
                    play_sound((i + count - 1) % count);
                break;
            case ACTION_WPS_VOLUP:
                adjust_volume(1);
                break;
            case ACTION_WPS_VOLDOWN:
                adjust_volume(-1);
                break;
            case ACTION_WPS_BROWSE:         /* BACK: the list */
            case ACTION_WPS_QUICKSCREEN:    /* MENU: the same */
                done = true;
                break;
            case ACTION_WPS_MENU:           /* hold MENU: Home */
                to = GO_TO_ROOT;
                done = true;
                break;
            case ACTION_WPS_STOP:
                audio_stop();
                done = true;
                break;
            case ACTION_REDRAW:
                /* PT-T15: back from the Pomodoro screen, which opened over
                 * this one and cleared it: the status bar's pixels again
                 * (it's off here), then all of this screen */
                viewportmanager_theme_undo(SCREEN_MAIN, false);
                sb_skin_update(SCREEN_MAIN, true);
                viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
                lcd_set_viewport(&vp);
                np_draw(&l, ui.y, title, caps, body);
                lcd_update();
                break;
            case ACTION_NONE:
            case ACTION_WPS_SEEKBACK:       /* no seeking in a loop */
            case ACTION_WPS_SEEKFWD:
            case ACTION_WPS_STOPSEEK:
                break;
            default:
                /* SFS-T12: hold BACK with a Pomodoro timer: its screen
                 * over this one (hold BACK there comes back); then all of
                 * this one again, as after PT-T15's return (ACTION_REDRAW) */
                if (quaver_pomodoro_wanted(action))
                {
                    quaver_pomodoro_over_player();
                    button_queue_post(BUTTON_REDRAW, 0);
                    break;
                }
                if (default_event_handler(action) == SYS_USB_CONNECTED)
                {
                    to = GO_TO_ROOT;
                    done = true;
                }
                break;
        }
    }
    levels_save();
    lcd_set_viewport(last);
    viewportmanager_theme_undo(SCREEN_MAIN, true);
    return to;
}

/* Now Playing (root_menu.c, quaver_open_now_playing()) while a sound
 * plays. SFS-T12: BACK, or it stopped, goes where it was opened from, as
 * Line's Now Playing does (GO_TO_PREVIOUS_BROWSER), not to the list */
int quaver_sounds_now_playing(void)
{
    load_sounds();  /* PREV / NEXT: in Kids Mode, the allowed ones only */
    int to = now_playing();
    return to ? to : GO_TO_PREVIOUS_BROWSER;
}

/* --- making and editing mixes (SM-T03) ----------------------------------- */

static struct quaver_mix ed;        /* the mix being made or edited */
static int ed_index;                /* its place in the saved ones, -1 new */
static char ed_was[sizeof(ed.name)];/* its name as it was: playing? */
static bool ed_dirty;

/* the list's mix rows: the mixes, then New mix. SM-T10: in Kids Mode only
 * the allowed mixes, and no New mix. mix_n: the mix rows; mix_at: each
 * row's index among the saved mixes. */
static int mix_n;
static unsigned char mix_at[QUAVER_MIXES_MAX];

static int mix_rows(void)
{
    bool kids = quaver_kids_active();
    struct quaver_mix m;
    mix_n = 0;
    for (int i = 0; i < quaver_mixes_count() && mix_n < QUAVER_MIXES_MAX; i++)
        if (!kids || (quaver_mixes_get(i, &m) && quaver_kids_mix_allowed(m.name)))
            mix_at[mix_n++] = i;
    return mix_n + !kids;
}

/* the row of saved mix i, -1 if it isn't listed */
static int mix_row_of(int i)
{
    for (int r = 0; r < mix_n; r++)
        if (mix_at[r] == i)
            return r;
    return -1;
}

/* Home asked for in a screen opened from a list's callback: asked for
 * again, for the list that opened it (as Kids Mode's menu does) */
static bool home_again(void)
{
    if (!quaver_home_take())
        return false;
    quaver_home_request();
    return true;
}

static const char *level_format(int idx, char *buf, size_t size)
{
    snprintf(buf, size, "%d%%", idx * MIX_LEVEL_STEP);
    return buf;
}

/* the picker for a sound's level, Line's segmented bar (true: USB) */
static bool level_pick(struct quaver_mix_layer *ly)
{
    struct quaver_picker p = {
        .lang = LANG_QUAVER_MIX_LEVEL,
        .count = 100 / MIX_LEVEL_STEP + 1,
        .idx = ly->level / MIX_LEVEL_STEP,
        .zero_off = true,
        .format = level_format,
    };
    switch (quaver_picker(&p))
    {
        case QUAVER_PICK_SET:
            ly->level = p.idx * MIX_LEVEL_STEP;
            ed_dirty = true;
            break;
        case QUAVER_PICK_RESET:     /* hold OK: as a sound's when added */
            ly->level = MIX_LEVEL_NEW;
            ed_dirty = true;
            break;
        case QUAVER_PICK_USB:
            return true;
        default:
            break;
    }
    return false;
}

/* "Mix 1", "Mix 2"…: the first not taken */
static void default_name(char *buf, size_t size)
{
    for (int n = 1; n <= QUAVER_MIXES_MAX + 1; n++)
    {
        snprintf(buf, size, "Mix %d", n);
        if (!quaver_mixes_name_taken(buf, -1))
            return;
    }
}

/* the keyboard for a mix's name; true if it changed (the same name in
 * another case is a change; another mix's is refused) */
static bool name_edit(char *name, size_t size, int except)
{
    char buf[sizeof(ed.name)];
    strmemccpy(buf, name, sizeof(buf));
    if (kbd_input(buf, sizeof(buf), NULL) < 0)
        return false;
    char *b = buf;
    while (*b == ' ')
        b++;
    size_t n = strlen(b);
    while (n && b[n - 1] == ' ')
        b[--n] = '\0';
    if (!*b || !strcmp(b, name))
        return false;
    if (quaver_mixes_name_taken(b, except))
    {
        splashf(HZ * 2, "There's already a mix called %s", b);
        return false;
    }
    strmemccpy(name, b, size);
    return true;
}

/* the mix playing is this one, as it was saved before: it plays again as
 * saved now (its levels live if only they changed) */
static void replay_if_playing(const char *was, const struct quaver_mix *now)
{
    const struct quaver_mix *cur = quaver_mix_current();
    if (!cur || strcasecmp(cur->name, was))
        return;
    bool same = cur->count == now->count && !strcmp(cur->name, now->name);
    for (int i = 0; same && i < now->count; i++)
        same = !strcmp(cur->layer[i].file, now->layer[i].file);
    if (!same)
    {
        quaver_mix_play(now);
        np_layer = MIX_SEL_VOL;
        return;
    }
    for (int i = 0; i < now->count; i++)
        if (cur->layer[i].level != now->layer[i].level)
            quaver_mix_set_level(i, now->layer[i].level);
}

static int ed_save(void)
{
    int r = quaver_mixes_save(ed_index, &ed);
    if (r < 0)
    {
        splash(HZ * 2, "Couldn't save the mix");
        return -1;
    }
    if (ed_index >= 0)
        replay_if_playing(ed_was, &ed);
    ed_index = r;
    ed_dirty = false;
    return r;
}

/* the editor's rows: its sounds, Add a sound, the name, Save */
#define ED_ADD   (ed.count)
#define ED_NAME  (ed.count + 1)
#define ED_SAVE  (ed.count + 2)
#define ED_ROWS  (ed.count + 3)

static const char *ed_row_name(int i, void *data, char *buf, size_t size)
{
    char name[MAX_PATH];
    (void)data;
    if (i < ed.count)
    {
        quaver_sound_name(ed.layer[i].file, name, sizeof(name));
        if (quaver_mixes_layer_missing(&ed, i))
            snprintf(buf, size, "%s \xc2\xb7 missing", name);
        else
            snprintf(buf, size, "%s \xc2\xb7 %d%%", name, ed.layer[i].level);
        return buf;
    }
    if (i == ED_ADD)
        return "Add a sound";
    if (i == ED_NAME)
    {
        snprintf(buf, size, "Name: %s", ed.name);
        return buf;
    }
    return "Save";
}

/* hold OK on one of its sounds: remove it */
static int ed_row_action(int action, struct gui_synclist *l)
{
    char name[MAX_PATH], q[MAX_PATH + 16];
    if (action != ACTION_STD_CONTEXT)
        return action;
    int i = gui_synclist_get_sel_pos(l);
    if (i < 0 || i >= ed.count)
        return ACTION_REDRAW;
    quaver_sound_name(ed.layer[i].file, name, sizeof(name));
    snprintf(q, sizeof(q), "Remove %s?", name);
    if (yesno_pop(q))
    {
        memmove(&ed.layer[i], &ed.layer[i + 1],
                (ed.count - i - 1) * sizeof(ed.layer[0]));
        ed.count--;
        ed_dirty = true;
        gui_synclist_set_nb_items(l, ED_ROWS);
        /* on a sound still: the one after it, else the one before */
        gui_synclist_select_item(l, ed.count ? MIN(i, ed.count - 1) : ED_ADD);
    }
    return home_again() ? ACTION_STD_CANCEL : ACTION_REDRAW;
}

/* B1-T83: ed_row_action()'s: hold OK removes one of its sounds */
static bool ed_has_options(const struct gui_synclist *l, int item,
                           const void *data)
{
    (void)l; (void)data;
    return item >= 0 && item < ed.count;
}

/* Add a sound: the sounds; one that can't be layered says so while the
 * mix has a first sound */
static bool first_only(int i)
{
    return ed.count > 0 && !quaver_mix_layer_ok(pool + sounds[i]);
}

static const char *add_row_name(int i, void *data, char *buf, size_t size)
{
    char name[MAX_PATH];
    (void)data;
    quaver_sound_name(pool + sounds[i], name, sizeof(name));
    if (first_only(i))
        snprintf(buf, size, "%s (first sound only)", name);
    else
        strmemccpy(buf, name, size);
    return buf;
}

/* true: USB or Home */
static bool ed_add(void)
{
    struct simplelist_info info;
    char name[MAX_PATH];
    if (ed.count >= QUAVER_MIX_MAX_LAYERS)
    {
        splashf(HZ * 2, "A mix has %d sounds at most", QUAVER_MIX_MAX_LAYERS);
        return false;
    }
    int sel = 0;
    while (1)
    {
        simplelist_info_init(&info, "Add a sound", count, NULL);
        info.get_name = add_row_name;
        info.selection = sel;
        if (simplelist_show_list(&info))
            return true;
        if (info.selection < 0)
            return home_again();
        sel = info.selection;
        const char *file = pool + sounds[sel];
        quaver_sound_name(file, name, sizeof(name));
        bool there = false;
        for (int i = 0; i < ed.count; i++)
            there |= !strcmp(ed.layer[i].file, file);
        if (there)
            splashf(HZ * 2, "%s is in this mix already", name);
        else if (first_only(sel))
            splashf(HZ * 2, "%s can only be a mix's first sound", name);
        else if (strlen(file) >= sizeof(ed.layer[0].file))
            splashf(HZ * 2, "%s: its file name is too long", name);
        else
        {
            struct quaver_mix_layer *ly = &ed.layer[ed.count++];
            strmemccpy(ly->file, file, sizeof(ly->file));
            ly->level = MIX_LEVEL_NEW;
            ed_dirty = true;
            /* its level next */
            return level_pick(ly) || home_again();
        }
    }
}

/* New mix (index -1) or Edit. Returns the mix's index once saved, -1 if
 * not; *out true for USB or Home. */
static int mix_edit(int index, bool *out)
{
    struct simplelist_info info;
    *out = false;
    memset(&ed, 0, sizeof(ed));
    if (index >= 0 && !quaver_mixes_get(index, &ed))
        return -1;
    if (index < 0)
        default_name(ed.name, sizeof(ed.name));
    ed_index = index;
    strmemccpy(ed_was, ed.name, sizeof(ed_was));
    ed_dirty = false;
    int sel = 0;
    while (1)
    {
        simplelist_info_init(&info, index < 0 ? "New mix" : ed.name, ED_ROWS, NULL);
        info.get_name = ed_row_name;
        info.action_callback = ed_row_action;
        quaver_list_options_bind(NULL, ed_has_options, (const void *)ed_row_action);
        info.selection = MIN(sel, ED_ROWS - 1);
        if (simplelist_show_list(&info) || home_again())
        {
            *out = true;
            return -1;
        }
        if (info.selection < 0)     /* BACK (or hold BACK) */
        {
            if (info.selection == -2)
                quaver_hold_back_take();
            if (!ed_dirty || !ed.count)
                return ed_index;
            if (!yesno_pop("Save this mix?"))
                return ed_index;
            if (ed_save() >= 0)
                return ed_index;
            continue;
        }
        sel = info.selection;
        bool leave = false;
        if (sel < ed.count)
            leave = level_pick(&ed.layer[sel]) || home_again();
        else if (sel == ED_ADD)
        {
            leave = ed_add();
            sel = ed.count ? ed.count - 1 : 0;   /* on the sound added */
        }
        else if (sel == ED_NAME)
            ed_dirty |= name_edit(ed.name, sizeof(ed.name), ed_index);
        else if (!ed.count)
            splash(HZ * 2, "Add a sound first");
        else if (ed_save() >= 0)
            return ed_index;
        if (leave)
        {
            *out = true;
            return -1;
        }
    }
}

/* hold OK on a mix: Edit, Rename, Delete */
static const char *const mix_menu_items[] = { "Edit", "Rename", "Delete" };

static const char *mix_menu_name(int i, void *data, char *buf, size_t size)
{
    (void)data; (void)buf; (void)size;
#ifdef HAVE_TAGCACHE
    if (i == ARRAYLEN(mix_menu_items))  /* SM-T10: Add to / Remove from Kids Mode */
        return quaver_kids_target_label();
#endif
    return mix_menu_items[i];
}

/* returns the action for the Sounds list; *sel the row to select */
static int mix_menu(int i, int *sel)
{
    struct simplelist_info info;
    struct quaver_mix m;
    char q[sizeof(m.name) + 16];
    bool out = false;
    int rows = ARRAYLEN(mix_menu_items);
    if (!quaver_mixes_get(i, &m))
        return ACTION_REDRAW;
#ifdef HAVE_TAGCACHE
    /* SM-T10: the parent's quick add, while Kids Mode is off (the menu
     * isn't offered in it) */
    quaver_kids_target_set(QUAVER_KIDS_MIX, m.name, NULL);
    if (quaver_kids_target_valid())
        rows++;
#endif
    simplelist_info_init(&info, m.name, rows, NULL);
    info.get_name = mix_menu_name;
    if (simplelist_show_list(&info))
        out = true;
    else if (info.selection == 0)
    {
        int r = mix_edit(i, &out);
        if (r >= 0)
            *sel = r;
    }
    else if (info.selection == 1)
    {
        char was[sizeof(m.name)];
        strmemccpy(was, m.name, sizeof(was));
        if (name_edit(m.name, sizeof(m.name), i))
        {
            if (quaver_mixes_save(i, &m) < 0)
                splash(HZ * 2, "Couldn't save the mix");
            else
                replay_if_playing(was, &m);
        }
    }
    else if (info.selection == 2)
    {
        snprintf(q, sizeof(q), "Delete %s?", m.name);
        if (yesno_pop(q) && quaver_mixes_delete(i))
            *sel = MIN(i, quaver_mixes_count());
    }
#ifdef HAVE_TAGCACHE
    else if (info.selection == ARRAYLEN(mix_menu_items))
        quaver_kids_target_toggle();
#endif
    if (out || home_again())
    {
        quaver_home_request();
        return ACTION_STD_CANCEL;
    }
    return ACTION_REDRAW;
}

/* OK on a mix: it plays. A sound gone from the card is skipped (the
 * saved mix keeps it, SM-T02), and a toast says which. */
static bool mix_play(int i)
{
    struct quaver_mix m, play;
    char name[MAX_PATH];
    int gone = -1;
    if (!quaver_mixes_get(i, &m))
        return false;
    play = m;
    play.count = 0;
    for (int k = 0; k < m.count; k++)
    {
        if (quaver_mixes_layer_missing(&m, k))
            gone = k;
        else
            play.layer[play.count++] = m.layer[k];
    }
    if (!play.count)
    {
        splash(HZ * 2, "This mix's sounds are missing from Sounds");
        return false;
    }
    if (gone >= 0)
    {
        quaver_sound_name(m.layer[gone].file, name, sizeof(name));
        splashf(HZ * 2, "%s is missing from Sounds: the rest plays", name);
    }
    if (!quaver_mix_play(&play))
    {
        splash(HZ * 2, "Couldn't play the mix");
        return false;
    }
    np_layer = MIX_SEL_VOL;
    return true;
}

/* --- the Sounds screen ---------------------------------------------------- */

static char credits[CREDITS_SIZE];
static bool has_credits;
static const char *credits_title, *credits_meta, *credits_text;

static int list_base;               /* the mix rows before the sounds */

static const char *row_name(int i, void *data, char *buf, size_t size)
{
    char v[24];
    (void)data;
    if (i < mix_n)                  /* SM-T03: a mix */
    {
        struct quaver_mix m;
        if (!quaver_mixes_get(mix_at[i], &m))
            return "";
        strmemccpy(buf, m.name, size);
        return buf;
    }
    if (i < list_base)              /* not in Kids Mode (SM-T10) */
        return "New mix";
    i -= list_base;
    if (i < count)
        return quaver_sound_name(pool + sounds[i], buf, size);
    if (i == count)
    {
        snprintf(buf, size, "Timer: %s", timer_format(timer_choice, v, sizeof(v)));
        return buf;
    }
    return "About";
}

static enum themable_icons row_icon(int i, void *data)
{
    (void)data;
    if (i < list_base)
        return i >= mix_n ? Icon_Menu_functioncall : Icon_Playlist;
    i -= list_base;
    return i < count ? Icon_Audio : i == count ? Icon_Menu_setting
                                               : Icon_Questionmark;
}

static bool timer_pick(void)
{
    struct quaver_picker p = {
        .lang = LANG_SLEEP_TIMER,
        .count = TIMER_COUNT,
        .idx = timer_choice,
        .zero_off = true,
        .format = timer_format,
    };
    switch (quaver_picker(&p))
    {
        case QUAVER_PICK_SET:
            timer_choice = p.idx;
            break;
        case QUAVER_PICK_RESET:     /* hold OK: Off */
            timer_choice = 0;
            break;
        case QUAVER_PICK_USB:
            return true;
        default:
            return false;
    }
    state_save();
    /* a sound playing: the timer from now (Off stops it) */
    if (quaver_sounds_playing())
        timer_start();
    return false;
}

static void credits_load(void)
{
    /* SFS-T05: no About on the kids' Sounds */
    has_credits = !quaver_kids_active() &&
                  quaver_read_text(CREDITS_FILE, credits, sizeof(credits));
    if (!has_credits)
        return;
    credits_text = quaver_split_sidecar(credits, &credits_title, &credits_meta);
    if (!credits_text)     /* one or two lines only: the text is them */
    {
        has_credits = quaver_read_text(CREDITS_FILE, credits, sizeof(credits));
        credits_title = "About";
        credits_meta = NULL;
        credits_text = credits;
    }
    if (!credits_title || !*credits_title)
        credits_title = "About";
    if (credits_meta && !*credits_meta)
        credits_meta = NULL;
}

/* hold OK on a sound (SFS-T05): the parent's Add to / Remove from Kids
 * Mode, while Kids Mode is off; as a podcast show's */
static int row_action(int action, struct gui_synclist *l)
{
    if (action != ACTION_STD_CONTEXT)
        return action;
    int i = gui_synclist_get_sel_pos(l);
    /* SM-T03: a mix's menu (the rows are the saved mixes' own order);
     * SM-T10: none in Kids Mode */
    if (i >= 0 && i < mix_n && !quaver_kids_active())
    {
        int sel = i;
        int r = mix_menu(i, &sel);
        list_base = mix_rows();
        gui_synclist_set_nb_items(l, list_base + count + 1 + has_credits);
        gui_synclist_select_item(l, sel);
        return r;
    }
    i -= list_base;
#ifdef HAVE_TAGCACHE
    char name[MAX_PATH];
    if (i < 0 || i >= count || quaver_kids_active())
        return ACTION_REDRAW;   /* Timer, About, or Kids Mode: no menu */
    quaver_sound_name(pool + sounds[i], name, sizeof(name));
    quaver_kids_target_set(QUAVER_KIDS_SOUND, name, NULL);
    return quaver_kids_menu(name);
#else
    return ACTION_REDRAW;
#endif
}

/* B1-T83: row_action()'s: a mix's menu, or a sound's Kids Mode menu
 * (with the database, while Kids Mode is off) */
static bool row_has_options(const struct gui_synclist *l, int item,
                            const void *data)
{
    (void)l; (void)data;
    if (item >= 0 && item < mix_n)
        return !quaver_kids_active();
#ifdef HAVE_TAGCACHE
    item -= list_base;
    return item >= 0 && item < count && !quaver_kids_active();
#else
    return false;
#endif
}

int quaver_sounds_screen(void)
{
    struct simplelist_info info;
    struct quaver_mix saved;
    int sel = 0;

    state_load();
    load_sounds();
    list_base = mix_rows();
    /* SM-T10: the kids' list may have only mixes */
    if (!count && (!quaver_kids_active() || !mix_n))
    {
        splash(HZ * 2, "No sounds \xe2\x80\x94 add them in the Quaver app");
        return GO_TO_PREVIOUS;
    }
    credits_load();
    /* on what plays: the mix, or the sound */
    const struct mp3entry *id3 = playing_sound();
    int i = -1;
    if (mix_n)
    {
        const struct quaver_mix *cur = quaver_mix_current();
        struct quaver_mix last;
        const char *lm = id3 ? NULL : quaver_sounds_last_mix();
        if (!cur && lm)
        {
            strmemccpy(last.name, lm, sizeof(last.name));
            cur = &last;
        }
        i = mix_row_of(mix_saved_index(cur, &saved));
    }
    if (i >= 0)
        sel = i;
    else if ((i = sound_index(id3 ? path_file(id3->path) : last_sound)) >= 0)
        sel = list_base + i;
    while (1)
    {
        list_base = mix_rows();
        simplelist_info_init(&info, "Sounds", list_base + count + 1 + has_credits, NULL);
        info.get_name = row_name;
        info.get_icon = row_icon;
        info.action_callback = row_action;
        quaver_list_options_bind(NULL, row_has_options, (const void *)row_action);
        info.selection = sel;
        bool usb = simplelist_show_list(&info);
        if (usb || quaver_home_take())
            return GO_TO_ROOT;
        if (info.selection == -2)       /* hold BACK: Now Playing */
        {
            quaver_hold_back_take();
            if (quaver_sounds_playing())
            {
                int to = now_playing();
                if (to)
                    return to;
                continue;
            }
            return GO_TO_WPS;
        }
        if (info.selection < 0)
            return GO_TO_PREVIOUS;
        sel = info.selection;
        int to = 0;
        if (sel < mix_n)                /* SM-T03: a mix plays */
        {
            if (mix_play(mix_at[sel]))
                to = now_playing();
        }
        else if (sel < list_base)       /* New mix */
        {
            bool out;
            int r = mix_edit(-1, &out);
            if (out)
                to = GO_TO_ROOT;
            else if (r >= 0)
                sel = r;
        }
        else if (sel - list_base < count)
        {
            if (play_sound(sel - list_base))
                to = now_playing();
            /* back on the sound that plays (PREV / NEXT may have moved) */
            id3 = playing_sound();
            if (id3 && (i = sound_index(path_file(id3->path))) >= 0)
                sel = list_base + i;
        }
        else if (sel - list_base == count)
            to = timer_pick() ? GO_TO_ROOT : 0;
        else
        {
            to = quaver_text_viewer(credits_title, credits_meta, credits_text)
                 ? GO_TO_ROOT : 0;
            if (!to && quaver_hold_back_take())
                to = GO_TO_WPS;
        }
        if (!to && quaver_home_take())
            to = GO_TO_ROOT;
        if (to)
            return to;
    }
}

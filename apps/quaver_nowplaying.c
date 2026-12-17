/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the Now Playing menu (USA-T10), opened by MENU from any screen
 * and by hold OK on Now Playing. It replaces the Quickscreen: every caller
 * of quickscreen_show() gets this menu (apps/gui/quickscreen.c). It is a
 * simplelist, so each theme draws it as its own list.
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
#include "config.h"
#include "file.h"
#include "dir.h"
#include "kernel.h"
#include "action.h"
#include "audio.h"
#include "metadata.h"
#include "settings.h"
#include "settings_list.h"
#include "powermgmt.h"
#include "gui/list.h"
#include "gui/option_select.h"
#include "gui/quickscreen.h"
#include "gui/splash.h"
#include "keyboard.h"
#include "lang.h"
#include "misc.h"
#include "playlist_viewer.h"
#include "playlist.h"
#include "appevents.h"
#include "string-extra.h"
#include "quaver.h"
#ifdef HAVE_PITCHCONTROL
#include "tdspeed.h"
#endif

/* The rows, in order. Like, Add to playlist and Playing Next only show
 * while something is playing (or paused). */
enum np_item {
    NP_SHUFFLE = 0,
    NP_REPEAT,
    NP_SPEED,
    NP_LIKE,
    NP_ADD,
    NP_SLEEP,
    NP_NEXT,
    NP_NOTES,       /* B1-T60: a podcast episode with notes */
    NP_CHAPTERS,    /* B1-T62: a podcast episode with chapters */
    NP_COUNT
};

struct np_menu {
    int items[NP_COUNT];    /* the rows shown, enum np_item */
    int count;
    bool liked;             /* the current song is in Favourites */
};

/* --- Playlist files ------------------------------------------------------
 * The companion writes each playlist in /Playlists as
 *     #EXTM3U
 *     #EXTINF:<seconds>,<artist> - <title>
 *     ../Music/<artist>/<album>/<file>
 * (companion/internal/playlist Render) and reads relative, absolute and
 * backslash paths (Read). The player writes the same lines. */

#define NP_LINE_MAX (MAX_PATH * 2)

static char np_line[NP_LINE_MAX];
static char np_held[NP_LINE_MAX]; /* an #EXTINF line waiting for its path */
static char np_copy[NP_LINE_MAX];

/* A playlist line as an absolute path, or NULL for a comment or a blank */
static const char *line_track(char *line, char *out, size_t size)
{
    char *p = line;
    size_t len;

    if ((unsigned char)p[0] == 0xef && (unsigned char)p[1] == 0xbb
        && (unsigned char)p[2] == 0xbf)
        p += 3;                             /* UTF-8 BOM */
    while (*p == ' ' || *p == '\t')
        p++;
    len = strlen(p);
    while (len && (p[len-1] == ' ' || p[len-1] == '\t'))
        p[--len] = '\0';
    if (*p == '\0' || *p == '#')
        return NULL;
    for (char *c = p; *c; c++)
        if (*c == '\\')
            *c = '/';

    if (*p == '/')
        strlcpy(out, p, size);
    else
    {
        /* relative to /Playlists: "../X" is /X, "./X" and "X" are
         * /Playlists/X */
        bool up = false;
        for (;;)
        {
            if (!strncmp(p, "./", 2))
                p += 2;
            else if (!strncmp(p, "../", 3))
            {
                p += 3;
                up = true;
            }
            else
                break;
        }
        snprintf(out, size, "%s/%s", up ? "" : QUAVER_PLAYLISTS_DIR, p);
    }
    return out;
}

bool quaver_playlist_has(const char *playlist, const char *track)
{
    char abs[MAX_PATH];
    bool found = false;
    int fd = open_utf8(playlist, O_RDONLY);

    if (fd < 0)
        return false;
    while (!found && read_line(fd, np_line, sizeof(np_line)) > 0)
    {
        const char *t = line_track(np_line, abs, sizeof(abs));
        found = t && !strcasecmp(t, track);
    }
    close(fd);
    return found;
}

int quaver_playlist_add(const char *playlist, const struct mp3entry *id3)
{
    const char *path = id3->path;
    const char *artist = id3->artist ? id3->artist : id3->albumartist;
    const char *title = id3->title;
    bool exists = file_exists(playlist);
    int fd;

    if (exists && quaver_playlist_has(playlist, path))
        return 1;
    if (!dir_exists(QUAVER_PLAYLISTS_DIR) && mkdir(QUAVER_PLAYLISTS_DIR) < 0)
        return -1;

    fd = open(playlist, O_CREAT|O_RDWR|O_APPEND, 0666);
    if (fd < 0)
        return -1;

    if (!exists || ffilesize(fd) == 0)
        fdprintf(fd, "#EXTM3U\n");
    else
    {
        /* a file that doesn't end in a newline gets one first */
        char last = '\n';
        if (lseek(fd, -1, SEEK_END) >= 0 && read(fd, &last, 1) == 1
            && last != '\n')
            fdprintf(fd, "\n");
    }

    if (!title)
    {
        title = strrchr(path, '/');
        title = title ? title + 1 : path;
    }
    fdprintf(fd, "#EXTINF:%lu,%s - %s\n", id3->length / 1000,
             artist ? artist : "", title);
    /* relative to /Playlists, as the companion writes it */
    int r = fdprintf(fd, "%s%s\n", *path == '/' ? ".." : "", path);
    close(fd);
    return r > 0 ? 0 : -1;
}

int quaver_playlist_remove(const char *playlist, const char *track)
{
    char abs[MAX_PATH];
    char tmp[MAX_PATH];
    int in, out, removed = 0;
    bool held = false;

    snprintf(tmp, sizeof(tmp), "%s.tmp", playlist);
    in = open_utf8(playlist, O_RDONLY);
    if (in < 0)
        return 0;
    out = open(tmp, O_CREAT|O_WRONLY|O_TRUNC, 0666);
    if (out < 0)
    {
        close(in);
        return -1;
    }

    while (read_line(in, np_line, sizeof(np_line)) > 0)
    {
        if (!strncmp(np_line, "#EXTINF", 7))
        {
            if (held)
                fdprintf(out, "%s\n", np_held);
            strlcpy(np_held, np_line, sizeof(np_held));
            held = true;
            continue;
        }
        /* line_track() edits the line: keep a copy to write back */
        strlcpy(np_copy, np_line, sizeof(np_copy));
        const char *t = line_track(np_line, abs, sizeof(abs));
        if (t && !strcasecmp(t, track))
        {
            removed++;          /* the path and its #EXTINF go */
            held = false;
            continue;
        }
        if (held)
            fdprintf(out, "%s\n", np_held);
        held = false;
        fdprintf(out, "%s\n", np_copy);
    }
    if (held)
        fdprintf(out, "%s\n", np_held);
    close(in);
    close(out);

    if (!removed)
    {
        remove(tmp);
        return 0;
    }
    if (remove(playlist) < 0 || rename(tmp, playlist) < 0)
        return -1;
    return removed;
}

/* --- Liked, for the skins' %Qf (UTL-T30) ---------------------------------
 * Read from Favourites once per song, not on every redraw of Now Playing.
 * The menu's Like and Liked set it, and opening the menu reads the file
 * again, so a change shows as soon as the menu closes. */

static char liked_path[MAX_PATH]; /* the song liked_value is for; "" none */
static bool liked_value;

static void liked_set(const char *track, bool liked)
{
    strlcpy(liked_path, track, sizeof(liked_path));
    liked_value = liked;
}

bool quaver_liked(const char *track)
{
    if (!track || !*track)
        return false;
    if (strcmp(liked_path, track))
        liked_set(track, quaver_playlist_has(QUAVER_FAVOURITES, track));
    return liked_value;
}

void quaver_liked_forget(void)
{
    liked_path[0] = '\0';
}

/* --- The menu ------------------------------------------------------------ */

static int32_t np_row_speed(void);

static bool np_playing(void)
{
    return audio_status() && audio_current_track();
}

#ifdef HAVE_PITCHCONTROL
static int speed_kind(void);
#endif

static void np_build(struct np_menu *m)
{
    bool playing = np_playing();
    m->count = 0;
    for (int i = 0; i < NP_COUNT; i++)
    {
        if (!playing && (i == NP_LIKE || i == NP_ADD || i == NP_NEXT))
            continue;
        if (quaver_kids_active() && /* KM-T01: no editing */
            (i == NP_LIKE || i == NP_ADD || i == NP_NEXT))
            continue;
        if (i == NP_NOTES && (quaver_text_viewer_open() || !playing ||
            !quaver_podcasts_has_notes(audio_current_track()->path)))
            continue;
        if (i == NP_CHAPTERS && !(playing && quaver_chapters()))
            continue;
        /* SFS-T01: a sound isn't music: no Like or playlists, and no
         * speed while one plays (or played last) */
        if ((i == NP_LIKE || i == NP_ADD) && playing &&
            quaver_is_sound(audio_current_track()->path))
            continue;
#ifdef HAVE_PITCHCONTROL
        if (i == NP_SPEED && speed_kind() == QUAVER_SPEED_SOUND)
            continue;
#endif
#ifndef HAVE_PITCHCONTROL
        if (i == NP_SPEED)
            continue;
#endif
        m->items[m->count++] = i;
    }
    m->liked = false;
    if (playing)
    {
        const char *track = audio_current_track()->path;
        m->liked = quaver_playlist_has(QUAVER_FAVOURITES, track);
        liked_set(track, m->liked);
    }
}

/* "Shuffle: On": the skins draw one text per row (docs/quaver/DESIGN.md) */
static const char *np_setting_row(int lang, const void *var, int value,
                                  char *buf, size_t len)
{
    char val[32];
    const struct settings_list *s = find_setting(var);
    snprintf(buf, len, "%s: %s", str(lang),
             s ? option_get_valuestring(s, val, sizeof(val), value) : "");
    return buf;
}

static const char *np_get_name(int i, void *data, char *buf, size_t len)
{
    struct np_menu *m = data;
    switch (m->items[i])
    {
        case NP_SHUFFLE:    /* Off / On (the setting's own words are No / Yes) */
            snprintf(buf, len, "%s: %s", str(LANG_SHUFFLE),
                     str(global_settings.playlist_shuffle ? LANG_ON : LANG_OFF));
            return buf;
        case NP_REPEAT:
            return np_setting_row(LANG_REPEAT, &global_settings.repeat_mode,
                                  global_settings.repeat_mode, buf, len);
        case NP_SPEED:  /* "Speed: 1.25x" */
        {
            char val[16];
            quaver_speed_format(val, sizeof(val), np_row_speed());
            snprintf(buf, len, "%s: %s", str(LANG_SPEED), val);
            return buf;
        }
        case NP_LIKE:
            return str(m->liked ? LANG_QUAVER_LIKED : LANG_QUAVER_LIKE);
        case NP_ADD:
            return str(LANG_QUAVER_ADD_TO_PLAYLIST);
        case NP_SLEEP:  /* "Sleep Timer: 1h 15min" */
        {
            char val[16];
            quaver_sleep_format(val, sizeof(val), quaver_sleep_value(), NULL);
            snprintf(buf, len, "%s: %s", str(LANG_SLEEP_TIMER), val);
            return buf;
        }
        case NP_NEXT:
            return str(LANG_QUAVER_PLAYING_NEXT);
        case NP_NOTES:
            return "Show Notes";
        case NP_CHAPTERS:
            return "Chapters";
    }
    return "";
}

/* The closest stock icons (themes that draw icons, such as Orbit, show
 * them): settings for the value rows, playlist for the playlist rows, a
 * song for Like */
static enum themable_icons np_get_icon(int i, void *data)
{
    struct np_menu *m = data;
    switch (m->items[i])
    {
        case NP_SHUFFLE:
        case NP_REPEAT:
        case NP_SPEED:
        case NP_SLEEP:
            return Icon_Menu_setting;
        case NP_LIKE:
            return Icon_Audio;
        case NP_ADD:
        case NP_NEXT:
            return Icon_Playlist;
        case NP_NOTES:
            return Icon_Questionmark;
        case NP_CHAPTERS:
            return Icon_Bookmark;
    }
    return Icon_NOICON;
}

static void np_shuffle(void)
{
    const struct settings_list *s = find_setting(&global_settings.playlist_shuffle);
    if (s)
        option_select_next_val(s, false, true); /* runs the shuffle callback */
}

/* Off, All, One, Off: Repeat Shuffle and A-B (Settings > Advanced) go to
 * Off */
static void np_repeat(void)
{
    const struct settings_list *s = find_setting(&global_settings.repeat_mode);
    int v = global_settings.repeat_mode;

    v = (v == REPEAT_OFF) ? REPEAT_ALL : (v == REPEAT_ALL) ? REPEAT_ONE : REPEAT_OFF;
    global_settings.repeat_mode = v;
    if (s && s->choice_setting->option_callback)
        s->choice_setting->option_callback(v);
}

/* --- Speed (B1-T50, B1-T52) -------------------------------------------------
 * Stock time-stretch: the speed changes and the pitch stays. Its buffers
 * (56 KB from the core allocator) are taken once, at boot, before the audio
 * buffer: Quaver's default for Sound > Timestretch is on (settings_list.c),
 * and settings_apply() enables it. Taking them while a song plays would
 * shrink the audio buffer, which stops and restarts playback (B1-T31), so
 * that's never done here. OK on the row opens a picker like the Sleep
 * Timer's.
 *
 * Two speeds (B1-T52): one for podcast episodes (a path under /Podcasts/),
 * one for the rest, both kept across power off in .resume.cfg: music's is
 * stock's global_status.resume_speed ("speed:", so a saved speed from
 * before stays music's), the podcast one Quaver's quaver_podcast_speed
 * ("podcast speed:"). dsp_set_timestretch() writes resume_speed whatever
 * it sets, so speed[] holds them all and resume_speed is put back after each
 * call. The kind is applied as the player moves to a track, before its
 * audio is decoded where stock events allow (see
 * quaver_speed_playback_start() below).
 *
 * A third (DB-T14): the Daily Briefing's (/Podcasts/Daily Briefing/),
 * "briefing speed:" in .resume.cfg, 1x until it's set. The kinds are
 * QUAVER_SPEED_* (quaver.h); quaver_speed_podcast ("speed podcast:"), the
 * kind that played last, holds one of them (0 and 1 as before). */

#define SPEED_STEP  (25L * PITCH_SPEED_PRECISION)   /* 0.25x */
#define SPEED_MIN   (50L * PITCH_SPEED_PRECISION)   /* 0.5x */
#define SPEED_MAX   (250L * PITCH_SPEED_PRECISION)  /* 2.5x */

#ifdef HAVE_PITCHCONTROL
static int32_t speed[QUAVER_SPEED_KINDS];   /* by QUAVER_SPEED_* */
static int speed_applied = -1;  /* the kind last set in the DSP */
#endif

/* the speed in effect, as the skins' %Qx shows it */
int32_t quaver_speed(void)
{
#ifdef HAVE_PITCHCONTROL
    if (dsp_timestretch_available())
        return dsp_get_timestretch();
#endif
    return PITCH_SPEED_100;
}

/* "1x", "0.75x", "2.5x"; a speed off the ladder (a bookmark's) as "1.37x" */
void quaver_speed_format(char *buf, size_t size, int32_t speed)
{
    long hundredths = (speed + PITCH_SPEED_PRECISION / 2) / PITCH_SPEED_PRECISION;
    long whole = hundredths / 100, frac = hundredths % 100;

    if (frac == 0)
        snprintf(buf, size, "%ldx", whole);
    else if (frac % 10 == 0)
        snprintf(buf, size, "%ld.%ldx", whole, frac / 10);
    else
        snprintf(buf, size, "%ld.%02ldx", whole, frac);
}

#ifdef HAVE_PITCHCONTROL
/* Sets kind's speed in the DSP (QUAVER_SPEED_*) and remembers which kind
 * played last. Called from the audio thread (the events) and the UI
 * (the picker); stock's pitch screen calls dsp_set_timestretch() from the
 * UI while music plays too. */
static void speed_save(void)
{
    global_status.resume_speed = speed[QUAVER_SPEED_MUSIC];
    global_status.quaver_podcast_speed = speed[QUAVER_SPEED_PODCAST];
    global_status.quaver_briefing_speed = speed[QUAVER_SPEED_BRIEFING];
}

static void speed_apply(int kind)
{
    speed_applied = kind;
    global_status.quaver_speed_podcast = kind;
    if (dsp_timestretch_available())
        dsp_set_timestretch(speed[kind]);
    /* dsp_set_timestretch() wrote resume_speed: music's again */
    speed_save();
}

/* the kind that played last, as saved (a bad value: music) */
static int speed_kind_saved(void)
{
    int kind = global_status.quaver_speed_podcast;
    return kind >= 0 && kind < QUAVER_SPEED_KINDS ? kind : QUAVER_SPEED_MUSIC;
}

/* the kind that plays now, or played last with nothing playing */
static int speed_kind(void)
{
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3)
        return quaver_speed_kind_of(id3->path);
    return speed_kind_saved();
}

/* The track steps on in the playlist, about to play (see below) */
static void speed_from_playlist(int steps)
{
    static char path[MAX_PATH];
    const char *p = playlist_peek(steps, path, sizeof(path));
    if (p)
        speed_apply(quaver_speed_kind_of(p));
}
#endif

/* Stock playback events only, no hook in the playback core. quaver.c's
 * handlers call these (each add_event() takes one of the 28 slots of
 * firmware/events.c, and playback adds its own as it starts: more slots
 * end in "event line full"):
 * - START_PLAYBACK, from stopped: before the first track is buffered;
 * - TRACK_FINISH of a manual change (a list's song or an episode picked
 *   while another plays): the old track ends, the playlist is on the new
 *   one and it isn't decoded yet. An automatic change sends it as the new
 *   track starts to be heard, the playlist still one before it;
 * - and each UI action update (quaver_speed_tick()): the track heard now,
 *   for anything the two missed. In a playlist mixing songs and episodes,
 *   the next track's first seconds (the PCM buffer, about 2 s) play at the
 *   last one's speed before it changes. */
void quaver_speed_playback_start(void)
{
#ifdef HAVE_PITCHCONTROL
    speed_from_playlist(0);
#endif
}

void quaver_speed_track_finish(const struct track_event *ev)
{
#ifdef HAVE_PITCHCONTROL
    speed_from_playlist((ev->flags & TEF_AUTO_SKIP) ? 1 : 0);
#else
    (void)ev;
#endif
}

void quaver_speed_tick(void)
{
#ifdef HAVE_PITCHCONTROL
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3 && id3->path[0])
    {
        int kind = quaver_speed_kind_of(id3->path); /* DB-T10 */
        if (kind != speed_applied)
            speed_apply(kind);
    }
#endif
}

/* The speeds at boot: dsp_timestretch_init() starts at 1x, and stock sets
 * its saved speed only when Now Playing opens with nothing playing
 * (root_menu.c). Here, the kind that played last, until a track plays.
 * Called after settings_apply(). */
void quaver_speed_init(void)
{
#ifdef HAVE_PITCHCONTROL
    speed[QUAVER_SPEED_MUSIC] = global_status.resume_speed > 0 ?
               global_status.resume_speed : PITCH_SPEED_100;
    speed[QUAVER_SPEED_PODCAST] = global_status.quaver_podcast_speed > 0 ?
               global_status.quaver_podcast_speed : PITCH_SPEED_100;
    speed[QUAVER_SPEED_BRIEFING] = global_status.quaver_briefing_speed > 0 ?
               global_status.quaver_briefing_speed : PITCH_SPEED_100;
    speed[QUAVER_SPEED_SOUND] = PITCH_SPEED_100;    /* SFS-T01: never set */
    speed_apply(speed_kind_saved());
#endif
}

/* the Now Playing menu's row: the speed the picker would edit */
static int32_t np_row_speed(void)
{
#ifdef HAVE_PITCHCONTROL
    if (dsp_timestretch_available())
        return speed[speed_kind()];
#endif
    return PITCH_SPEED_100;
}

#ifdef HAVE_PITCHCONTROL
#define SPEED_STEPS ((SPEED_MAX - SPEED_MIN) / SPEED_STEP + 1)    /* 9 */

static const char *speed_pick_format(int idx, char *buf, size_t size)
{
    quaver_speed_format(buf, size, SPEED_MIN + idx * SPEED_STEP);
    return buf;
}

/* OK on Speed: the picker (apps/quaver_sleep.c, the Sleep Timer's), 0.5x
 * to 2.5x, for what plays now (or played last): MUSIC SPEED, PODCAST
 * SPEED or BRIEFING SPEED (DB-T14). dsp_set_timestretch() takes effect at the DSP's next format
 * update, mid-song: the overlap buffer starts again, with no rebuffering.
 * Returns true if USB was plugged in. */
static bool np_speed(void)
{
    if (!dsp_timestretch_available())
    {
        /* Sound > Timestretch turned off: on again for the next boot. With
         * nothing playing its buffers can be taken now; while a song plays
         * that would stop and restart it, so it asks for a restart instead */
        global_settings.timestretch_enabled = true;
        if (!audio_status())
            dsp_timestretch_enable(true);
        if (!dsp_timestretch_available())
        {
            splash(HZ*2, ID2P(LANG_PLEASE_REBOOT));
            return false;
        }
    }

    int kind = speed_kind();
    if (kind == QUAVER_SPEED_SOUND)
        return false;   /* SFS-T01: sounds play at 1x (no row for them) */
    /* it opens at the nearest step (a bookmark or the pitch screen can set
     * a speed between them) */
    int32_t now = MAX(SPEED_MIN, MIN(speed[kind], SPEED_MAX));
    struct quaver_picker p = {
        .lang = kind == QUAVER_SPEED_BRIEFING ? LANG_QUAVER_BRIEFING_SPEED :
                kind == QUAVER_SPEED_PODCAST ? LANG_QUAVER_PODCAST_SPEED :
                LANG_QUAVER_MUSIC_SPEED,
        .count = SPEED_STEPS,
        .idx = (now - SPEED_MIN + SPEED_STEP / 2) / SPEED_STEP,
        .format = speed_pick_format,
    };

    switch (quaver_picker(&p))
    {
        case QUAVER_PICK_SET:
            speed[kind] = SPEED_MIN + p.idx * SPEED_STEP;
            break;
        case QUAVER_PICK_RESET:     /* hold OK: 1x */
            speed[kind] = PITCH_SPEED_100;
            break;
        case QUAVER_PICK_USB:
            return true;
        default:
            return false;
    }
    /* in effect now if it's what plays (it is, unless the track changed
     * while the picker was open) */
    if (kind == speed_kind())
        speed_apply(kind);
    else
        speed_save();
    return false;
}
#endif

static void np_like(struct np_menu *m)
{
    struct mp3entry *id3 = audio_current_track();
    int r;

    if (!id3)
        return;
    if (m->liked)
    {
        r = quaver_playlist_remove(QUAVER_FAVOURITES, id3->path);
        if (r >= 0)
        {
            m->liked = false;
            liked_set(id3->path, false);
        }
        splash(HZ, r >= 0 ? ID2P(LANG_QUAVER_UNLIKED) : ID2P(LANG_FAILED));
    }
    else
    {
        r = quaver_playlist_add(QUAVER_FAVOURITES, id3);
        if (r >= 0)
        {
            m->liked = true;
            liked_set(id3->path, true);
        }
        splash(HZ, r >= 0 ? ID2P(LANG_QUAVER_LIKED) : ID2P(LANG_FAILED));
    }
}

/* --- Add to playlist: the playlists in /Playlists but Favourites ---------- */

#define NP_PLAYLISTS_MAX 200
#define NP_NAME_MAX      96

static char np_names[NP_PLAYLISTS_MAX][NP_NAME_MAX]; /* file names */
static int np_names_count;

static int np_name_cmp(const void *a, const void *b)
{
    return strcasecmp((const char *)a, (const char *)b);
}

static bool np_is_playlist(const char *name)
{
    const char *dot = strrchr(name, '.');
    return name[0] != '.' && dot
        && (!strcasecmp(dot, ".m3u8") || !strcasecmp(dot, ".m3u"));
}

static void np_read_playlists(void)
{
    DIR *dir = opendir(QUAVER_PLAYLISTS_DIR);
    struct dirent *e;

    np_names_count = 0;
    if (!dir)
        return;
    while (np_names_count < NP_PLAYLISTS_MAX && (e = readdir(dir)))
    {
        struct dirinfo info = dir_get_info(dir, e);
        if ((info.attribute & ATTR_DIRECTORY) || !np_is_playlist(e->d_name)
            || !strcasecmp(e->d_name, QUAVER_FAVOURITES_NAME)
            || strlen(e->d_name) >= NP_NAME_MAX)
            continue;
        strlcpy(np_names[np_names_count++], e->d_name, NP_NAME_MAX);
    }
    closedir(dir);
    qsort(np_names, np_names_count, NP_NAME_MAX, np_name_cmp);
}

/* row 0 is New Playlist…, then the playlists without their extension */
static const char *np_pick_name(int i, void *data, char *buf, size_t len)
{
    (void)data;
    if (i == 0)
        return str(LANG_QUAVER_NEW_PLAYLIST);
    strlcpy(buf, np_names[i - 1], len);
    char *dot = strrchr(buf, '.');
    if (dot)
        *dot = '\0';
    return buf;
}

static enum themable_icons np_pick_icon(int i, void *data)
{
    (void)i; (void)data;
    return Icon_Playlist;
}

/* The new playlist's file name from the keyboard; false if cancelled */
static bool np_new_playlist(char *path, size_t size)
{
    char name[NP_NAME_MAX] = "";
    size_t dirlen = strlen(QUAVER_PLAYLISTS_DIR "/");

    if (kbd_input(name, sizeof(name) - 6, NULL) < 0 || name[0] == '\0')
        return false;
    snprintf(path, size, QUAVER_PLAYLISTS_DIR "/%s", name);
    fix_path_part(path, dirlen, strlen(path) - dirlen);
    char *dot = strrchr(path + dirlen, '.');
    if (dot && (!strcasecmp(dot, ".m3u8") || !strcasecmp(dot, ".m3u")))
        *dot = '\0';
    strlcat(path, ".m3u8", size);
    return true;
}

/* returns true if USB was plugged in */
static bool np_add_to_playlist(void)
{
    struct simplelist_info info;
    struct mp3entry *id3 = audio_current_track();
    char path[MAX_PATH];
    char name[NP_NAME_MAX];

    if (!id3)
        return false;
    np_read_playlists();
    simplelist_info_init(&info, str(LANG_QUAVER_ADD_TO_PLAYLIST),
                         np_names_count + 1, NULL);
    info.get_name = np_pick_name;
    info.get_icon = np_pick_icon;
    if (simplelist_show_list(&info))
        return true;
    if (info.selection < 0)
        return false;

    if (info.selection == 0)
    {
        if (!np_new_playlist(path, sizeof(path)))
            return false;
    }
    else
        snprintf(path, sizeof(path), QUAVER_PLAYLISTS_DIR "/%s",
                 np_names[info.selection - 1]);

    /* the name for the splash */
    strlcpy(name, strrchr(path, '/') + 1, sizeof(name));
    char *dot = strrchr(name, '.');
    if (dot)
        *dot = '\0';

    id3 = audio_current_track();    /* may have changed meanwhile */
    int r = id3 ? quaver_playlist_add(path, id3) : -1;
    if (r < 0)
        splash(HZ*2, ID2P(LANG_FAILED));
    else
        splashf(HZ, str(r ? LANG_QUAVER_ALREADY_IN : LANG_QUAVER_ADDED_TO), name);
    return false;
}

/* --- Hold MENU: Home; MENU in a value list (see quaver.h) ----------------- */

static bool home;
static long home_tick;

void quaver_home_request(void)
{
    home = true;
    home_tick = current_tick;
}

bool quaver_home_take(void)
{
    bool take = home && TIME_BEFORE(current_tick, home_tick + HZ);
    home = false;
    return take;
}

static bool np_menu;
static long np_menu_tick;

void quaver_np_menu_request(void)
{
    np_menu = true;
    np_menu_tick = current_tick;
}

bool quaver_np_menu_take(void)
{
    bool take = np_menu && TIME_BEFORE(current_tick, np_menu_tick + HZ);
    np_menu = false;
    return take;
}

static int np_action(int action, struct gui_synclist *lists)
{
    (void)lists;
    switch (action)
    {
        case ACTION_STD_QUICKSCREEN:    /* MENU again: close */
            return ACTION_STD_CANCEL;
        case ACTION_STD_MENU:           /* hold MENU: Home */
            quaver_home_request();
            return ACTION_STD_CANCEL;
    }
    return action;
}

static bool np_open;
bool quaver_np_viewer_open;

int quaver_now_playing_menu(void)
{
    struct np_menu m;
    struct simplelist_info info;
    int selected = 0;
    bool changed = false;

    /* MENU in Playing Next (opened from here) doesn't open another one */
    if (np_open)
        return QUICKSCREEN_OK;
    np_open = true;

    for (;;)
    {
        np_build(&m);
        if (selected >= m.count)
            selected = m.count - 1;

        simplelist_info_init(&info, str(LANG_NOW_PLAYING), m.count, &m);
        info.get_name = np_get_name;
        info.get_icon = np_get_icon;
        info.action_callback = np_action;
        info.selection = selected;
        if (simplelist_show_list(&info))
            goto usb;
        if (info.selection < 0)     /* BACK, hold BACK (quaver.h), MENU */
            break;

        selected = info.selection;
        switch (m.items[selected])
        {
            case NP_SHUFFLE:
                np_shuffle();
                changed = true;
                break;
            case NP_REPEAT:
                np_repeat();
                changed = true;
                break;
#ifdef HAVE_PITCHCONTROL
            case NP_SPEED:  /* global_status.resume_speed, saved below */
                changed = true;
                if (np_speed())
                    goto usb;
                break;
#endif
            case NP_SLEEP:  /* the picker (B1-T26) saves it */
                if (quaver_sleep_picker())
                    goto usb;
                break;
            case NP_LIKE:
                np_like(&m);
                break;
            case NP_ADD:
                if (np_add_to_playlist())
                    goto usb;
                break;
            case NP_NOTES:  /* B1-T60: BACK comes back here */
            {
                char path[MAX_PATH];
                struct mp3entry *id3 = audio_current_track();
                if (!id3)
                    break;
                strmemccpy(path, id3->path, sizeof(path));
                if (quaver_podcasts_show_notes(path))
                    goto usb;
                break;
            }
            case NP_CHAPTERS:   /* B1-T62: OK on one goes to Now Playing */
                if (quaver_chapters_screen())
                    goto usb;
                break;
            case NP_NEXT:
            {
                quaver_np_viewer_open = true;
                enum playlist_viewer_result r = playlist_viewer();
                quaver_np_viewer_open = false;
                switch (r)
                {
                    case PLAYLIST_VIEWER_USB:
                        goto usb;
                    case PLAYLIST_VIEWER_MAINMENU: /* hold MENU */
                        quaver_home_request();
                        goto done;
                    case PLAYLIST_VIEWER_OK:
                        /* a song was picked, or hold BACK: the menu closes
                         * and Now Playing opens (from a list too) */
                        quaver_hold_back_request();
                        goto done;
                    default:
                        break;
                }
                break;
            }
        }
        if (quaver_hold_back_take())
        {
            /* hold BACK in a screen opened from here: on to Now Playing */
            quaver_hold_back_request();
            break;
        }
        if (quaver_home_take())
        {
            /* hold MENU in a screen opened from here: Home */
            quaver_home_request();
            break;
        }
    }
done:
    if (changed)
        settings_save();
    np_open = false;
    return QUICKSCREEN_OK;
usb:
    if (changed)
        settings_save();
    np_open = false;
    return QUICKSCREEN_IN_USB;
}

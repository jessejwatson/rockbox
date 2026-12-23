/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: after the Daily Briefing (DB-T10, the player's half of DB-T05).
 *
 * The card (contract with the companion, which writes it at each sync):
 *   /.quaver/briefing-next.m3u8: UTF-8, one absolute card path a line
 *   ("/Music/…", "/Podcasts/…"), in play order; "#" lines are ignored. An
 *   optional first line "#QUAVER-KIND:music" or "#QUAVER-KIND:podcast"
 *   says which speed its tracks play at; without it each track's folder
 *   decides, as everywhere (B1-T52: /Podcasts/ the podcast speed). Missing
 *   or empty: nothing happens.
 *
 * When the briefing (an episode in /Podcasts/Daily Briefing/) ends on its
 * own (its track finishes with TEF_AUTO_SKIP: played to the end; not a
 * skip, a stop, or a seek to its end with a held Next, seen as the
 * fast-forward the UI shows in the 2 s before), the file's tracks that are
 * on the card become the playlist and play from the first; an episode
 * among them goes on from its saved position (podcasts.state), as when
 * it's picked in Podcasts. However the briefing was started (Podcasts, a
 * resume card, Home's player card, Files), it's the same. Nothing
 * playable: playback stops, as it does without the file. The resume cards
 * and Home's player follow what plays, as for any track.
 *
 * Noticed in the audio thread (the track-finish event quaver.c already
 * handles), acted on in the UI thread's action update. Nothing is
 * allocated: the line buffer and the list of the playlist's paths (for the
 * kind's speed) are static.
 *
 * Home's Daily Briefing (DB-T14): a Home item of its own, in Line's hidden
 * part above Settings, shown when the folder has a briefing. OK plays the
 * latest (the file whose name sorts last: the companion names them by
 * date, "2026-12-17 Daily Briefing.mp3") alone, from its saved position,
 * and opens Now Playing. The folder is read once and again after USB (a
 * sync is the only thing that changes it) or when a play finds the file
 * gone. Podcasts doesn't list the show (apps/quaver_podcasts.c), and the
 * briefing has its own speed (QUAVER_SPEED_BRIEFING).
 *
 * BSA-T04: the briefing log (apps/quaver_briefing_log.c) gets each track
 * finish and action update from here, and asks which tracks are this
 * session's list (quaver_briefing_next_listed()): from the briefing's end
 * until something else plays, the playlist changes (replaced, even with
 * the current track kept, or added to) or playback stops, whatever the
 * list's kind.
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
#include <string.h>
#include <ctype.h>
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "crc32.h"
#include "misc.h"
#include "quaver_briefing_ask.h"
#include "audio.h"
#include "appevents.h"
#include "playback.h"
#include "playlist.h"
#include "status.h"
#include "dir.h"
#include "filetypes.h"
#include "root_menu.h"
#include "quaver.h"
#include "quaver_briefing_log.h"

#define NEXT_FILE       "/.quaver/briefing-next.m3u8"
#define BRIEFING_FOLDER "/Podcasts/" QUAVER_BRIEFING_SHOW
#define BRIEFING_DIR    BRIEFING_FOLDER "/"
#define KIND_TAG        "#QUAVER-KIND:"
#define MAX_TRACKS      200     /* the most taken from the file */

/* set in the audio thread when the briefing ends on its own */
static volatile bool briefing_ended;
/* when the briefing was last seen fast-forwarding: a seek to its end
 * (held Next) isn't playing it out */
static long seek_seen;
#define SEEK_GRACE      (2 * HZ)

/* The playlist made from the file, for its kind's speed: each track's
 * path checksum, and the kind (-1: by folder, 0 music, 1 podcast) */
static uint32_t list_crc[MAX_TRACKS];
static volatile int list_count;
static volatile int list_kind = -1;
/* BSA-T04: the list is this session's (any kind, -1 too) */
static volatile bool list_active;

static char line[MAX_PATH + 16];

bool quaver_is_briefing(const char *path)
{
    path = quaver_path_unvolumed(path);   /* SM-T09: dircache's spelling */
    return path && !strncasecmp(path, BRIEFING_DIR, sizeof(BRIEFING_DIR) - 1);
}

/* audio thread: any track finishing (quaver.c) */
void quaver_briefing_track_finish(const struct track_event *ev)
{
    quaver_briefing_log_finish(ev);     /* BSA-T04 */
    if (ev->id3 && (ev->flags & TEF_AUTO_SKIP) && !(ev->flags & TEF_REWIND) &&
        quaver_is_briefing(ev->id3->path))
        briefing_ended = true;
}

/* Paths compare without case (as FAT names do; ASCII only) */
static uint32_t crc_nocase(const char *path)
{
    uint32_t crc = 0xffffffff;
    unsigned char c;
    while ((c = *path++))
    {
        c = tolower(c);
        crc = crc_32(&c, 1, crc);
    }
    return crc;
}

static bool in_list(const char *path)
{
    if (!list_active || !path)
        return false;
    uint32_t crc = crc_nocase(quaver_path_unvolumed(path)); /* SM-T09 */
    for (int i = 0; i < list_count; i++)
        if (list_crc[i] == crc)
            return true;
    return false;
}

/* The speed's kind for a track (B1-T52): the file's #QUAVER-KIND for its
 * tracks, else by folder: the briefing's own (DB-T14), podcasts, music.
 * Audio thread and UI. */
int quaver_speed_kind_of(const char *path)
{
    if (list_kind >= 0 && in_list(path))
        return list_kind;
    if (quaver_is_briefing(path))
        return QUAVER_SPEED_BRIEFING;
    if (quaver_is_sound(path))
        return QUAVER_SPEED_SOUND;  /* SFS-T01: always 1x */
    return quaver_is_episode(path) ? QUAVER_SPEED_PODCAST : QUAVER_SPEED_MUSIC;
}

/* a line's path: trimmed (spaces, CR, a UTF-8 BOM), "" for a comment */
static char *line_path(char *s)
{
    if (!strncmp(s, "\xef\xbb\xbf", 3))
        s += 3;
    while (*s == ' ' || *s == '\t')
        s++;
    char *end = s + strlen(s);
    while (end > s && (end[-1] == ' ' || end[-1] == '\t' || end[-1] == '\r' || end[-1] == '\n'))
        *--end = '\0';
    return s;
}

/* Makes the file's tracks on the card the playlist and plays it: true if
 * there was one */
static bool play_next(void)
{
    int fd = open(NEXT_FILE, O_RDONLY);
    if (fd < 0)
        return false;

    int kind = -1, n = 0;
    long start = 0;
    bool first_line = true, made = false;
    list_kind = -1;     /* by folder until the new list is in place */
    list_active = false;
    list_count = 0;

    while (n < MAX_TRACKS && read_line(fd, line, sizeof(line)) > 0)
    {
        char *p = line_path(line);
        if (first_line && !strncasecmp(p, KIND_TAG, sizeof(KIND_TAG) - 1))
        {
            const char *k = p + sizeof(KIND_TAG) - 1;
            if (!strcasecmp(k, "music"))
                kind = QUAVER_SPEED_MUSIC;
            else if (!strcasecmp(k, "podcast"))
                kind = QUAVER_SPEED_PODCAST;
        }
        first_line = false;
        if (*p != '/' || !file_exists(p))
            continue;       /* a comment, a blank, or not on the card */
        if (!made)
        {
            if (playlist_create(NULL, NULL) < 0)
                break;
            made = true;
            /* an episode goes on from its saved position */
            if (quaver_is_episode(p))
                start = quaver_podcasts_resume_pos(p);
        }
        if (playlist_insert_track(NULL, p, PLAYLIST_INSERT_LAST, false, false) < 0)
            continue;
        list_crc[n++] = crc_nocase(p);
    }
    close(fd);
    if (n == 0)
        return false;

    playlist_sync(NULL);
    list_count = n;
    list_kind = kind;
    list_active = true;
    playlist_start(0, start, 0);
    return true;
}

/* UI thread: if the briefing has just played out, on to the file's
 * tracks; true if they play now. Now Playing asks as it sees playback
 * stop (apps/gui/wps.c), so it stays open on the next track instead of
 * leaving: the event comes before the stop (audio_stop_playback()), and
 * audio_play() returns once playback has started. */
bool quaver_briefing_continue(void)
{
    if (!briefing_ended)
        return false;
    briefing_ended = false;
    if (TIME_BEFORE(current_tick, seek_seen + SEEK_GRACE))
        return false;   /* sought to its end */
    return play_next();
}

/* UI thread, at each action update (quaver.c) */
bool quaver_briefing_next_listed(const char *path)
{
    return in_list(path);
}

void quaver_briefing_tick(void)
{
    quaver_briefing_log_tick();         /* BSA-T04, before the list ends */
    if (list_active)
    {
        /* the kind stays with the file's playlist: something else playing
         * ends it; BSA-T04: and the session, as does playback stopping */
        const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
        if (!audio_status() || playlist_amount() != list_count ||
            (id3 && id3->path[0] && !in_list(id3->path)))
        {
            list_kind = -1;
            list_active = false;
            list_count = 0;
        }
    }
    if (status_get_ffmode() == STATUS_FASTFORWARD)
    {
        const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
        if (id3 && quaver_is_briefing(id3->path))
            seek_seen = current_tick;
    }
    /* elsewhere than Now Playing (and with Repeat, which starts the
     * briefing again: replaced here) */
    quaver_briefing_continue();
}

/* --- Home's Daily Briefing (DB-T14) ------------------------------------- */

static int latest_known = -1;       /* -1 not read yet, 0 none, 1 latest */
static char latest[MAX_PATH];       /* the latest briefing's path */

/* The folder's latest audio file, by name (the date it starts with) */
static void latest_find(void)
{
    static char name[MAX_PATH];

    latest_known = 0;
    name[0] = '\0';
    DIR *d = opendir(BRIEFING_FOLDER);
    if (!d)
        return;
    struct dirent *e;
    while ((e = readdir(d)))
    {
        if (e->d_name[0] == '.' || (dir_get_info(d, e).attribute & ATTR_DIRECTORY)
            || (filetype_get_attr(e->d_name) & FILE_ATTR_MASK) != FILE_ATTR_AUDIO
            || sizeof(BRIEFING_DIR) + strlen(e->d_name) > sizeof(latest))
            continue;
        if (!name[0] || strcmp(e->d_name, name) > 0)
            strmemccpy(name, e->d_name, sizeof(name));
    }
    closedir(d);
    if (name[0])
    {
        snprintf(latest, sizeof(latest), BRIEFING_DIR "%s", name);
        latest_known = 1;
    }
}

/* B-T20: Now Playing was opened for the briefing, and Home hasn't been
 * shown since */
static bool from_briefing;

static bool available(void)
{
    if (latest_known < 0)
        latest_find();
    return latest_known > 0;
}

/* Home asks as it builds its list (root_menu.c) */
bool quaver_briefing_available(void)
{
    from_briefing = false;      /* B-T20: Home is shown */
    return available();
}

void quaver_briefing_forget(void)
{
    latest_known = -1;
}

/* Home → Daily Briefing (root_menu.c's briefing_screen()).
 * B-T20: the root menu comes back here when Now Playing closes as
 * playback stops (stopped, or the after-briefing list played out): Now
 * Playing returns GO_TO_PREVIOUS (apps/gui/wps.c), and the previous
 * screen is this one. Then it's Home, on Daily Briefing (as BACK, DB-T14),
 * not the briefing from its start again. Playing from Home's card resumes
 * what stopped. */
int quaver_briefing_play(void)
{
    if (from_briefing)
    {
        from_briefing = false;
        if (!(audio_status() & AUDIO_STATUS_PLAY))
            return GO_TO_ROOT;
    }
    quaver_briefing_ask();      /* BSA-T07: yesterday's clothing first */
    quaver_briefing_forget();   /* read again: Files may have deleted it */
    if (!available())
        return GO_TO_ROOT;
    if (!quaver_podcasts_play(latest))
        return GO_TO_ROOT;
    from_briefing = true;
    return GO_TO_WPS;
}

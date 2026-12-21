/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the last music and the last podcast episode, kept apart for the
 * resume cards (B1-T57; the cards are B1-T58). The API is in quaver.h.
 *
 * Stock resume keeps one playlist, the current one: an episode (it plays
 * alone, apps/quaver_podcasts.c) replaces the music's. So the music's is
 * kept here as well, on the card:
 *
 *   /.quaver/last-music.control  a copy of stock's playlist control file
 *       (/.rockbox/.playlist_control) as it was while the music played.
 *       It holds the whole playlist: where it came from (a playlist file
 *       or folder), the songs inserted (the database's, with their paths:
 *       the playlist reads them from this file), the shuffles with their
 *       seeds, the deletions. Stock's playlist_resume() replays it, so the
 *       order and shuffle come back exactly. Copied when the playlist
 *       changes (once it's been the same for 2 s) while music plays; a
 *       copy is checked (every byte read, no NUL, ends with a line) and
 *       only then replaces the last one.
 *   /.quaver/last-music.state  "key: value" lines: index (the track's in
 *       the playlist, as stock's resume_index), display and count (track N
 *       of M), crc (its file name's, stock's resume_crc32), elapsed and
 *       offset (ms and bytes into it), length, label (the card's caption),
 *       track (its path), and up to 8 "next: <index>\t<crc>\t<path>" (the
 *       tracks after it in play order, for a song deleted since). Written
 *       when the track changes, as it pauses and every 30 s while music
 *       plays, and when a song stops (stop, power off, USB, an episode
 *       starting: TRACK_FINISH, in the audio thread).
 *   /.quaver/last-episode  the path of the episode played last; its
 *       position is podcasts.state's.
 *   /.quaver/last-played  the path of whatever played last (B1-T74: a song,
 *       an episode, the briefing, a sound), for Home's card while nothing
 *       plays. Written as a track starts.
 *
 * Every file is written to a .tmp and renamed over the old one.
 *
 * Restoring the music: the current playlist is closed (stock
 * playlist_close()), the copy put in place of stock's control file, and
 * stock's resume runs on it as Home → Player's does (with the wait of
 * UTL-T22 when a database commit holds the memory). No change to the
 * playlist or playback code.
 *
 * Memory: nothing is allocated (B1-T31): the buffers are static.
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
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "audio.h"
#include "playback.h"
#include "playlist.h"
#include "settings.h"
#include "misc.h"
#include "tree.h"
#include "root_menu.h"
#include "metadata.h"
#include "crc32.h"
#include "pathfuncs.h"
#ifdef HAVE_TAGCACHE
#include "tagtree.h"
#endif
#ifdef HAVE_ALBUMART
#include "albumart.h"
#endif
#include "quaver.h"

#define MUSIC_CONTROL     QUAVER_DATA_DIR "/last-music.control"
#define MUSIC_CONTROL_TMP QUAVER_DATA_DIR "/last-music.control.tmp"
#define MUSIC_STATE       QUAVER_DATA_DIR "/last-music.state"
#define MUSIC_STATE_TMP   QUAVER_DATA_DIR "/last-music.state.tmp"
#define LAST_EPISODE      QUAVER_DATA_DIR "/last-episode"
#define LAST_EPISODE_TMP  QUAVER_DATA_DIR "/last-episode.tmp"
#define LAST_PLAYED       QUAVER_DATA_DIR "/last-played"
#define LAST_PLAYED_TMP   QUAVER_DATA_DIR "/last-played.tmp"

#define NEXT_MAX    8
#define SAVE_EVERY  (30 * HZ)
#define SETTLE      (2 * HZ)    /* a changed playlist is copied once still */

/* --- the music's state, as in last-music.state ------------------------- */

struct next_track {
    int index;
    unsigned long crc;
    char path[MAX_PATH];
};

struct music_state {
    bool has;
    int index, display, count;
    unsigned long crc, elapsed, offset, length;
    unsigned long was;      /* the crc of the song it was before its file
                               went (music_check_files()), 0: the same */
    char label[QUAVER_RESUME_TEXT];
    char track[MAX_PATH];
    int next_count;
    struct next_track next[NEXT_MAX];
};
static struct music_state ms;

static char episode[MAX_PATH];      /* the last episode, "" none */
static char played[MAX_PATH];       /* the last track of any kind, "" none */
static volatile unsigned int generation;
static struct mutex mtx;            /* ms and its file: UI and audio thread */
static bool loaded;
static char line[MAX_PATH + 64];
static char last_tags_of[MAX_PATH]; /* last_info's tags are this file's */
static char live_track[MAX_PATH];   /* the song that plays, */
static bool live_gone;              /* and its file isn't there */

unsigned int quaver_resume_generation(void)
{
    return generation;
}

void quaver_resume_changed(void)
{
    generation++;
}

static bool replace_file(const char *tmp, const char *path)
{
    if (rename(tmp, path) == 0)
        return true;
    remove(path);
    return rename(tmp, path) == 0;
}

static unsigned long num(const char *s)
{
    return strtoul(s, NULL, 10);
}

static void music_load(void)
{
    memset(&ms, 0, sizeof(ms));
    int fd = open(MUSIC_STATE, O_RDONLY);
    if (fd < 0)
        return;
    while (read_line(fd, line, sizeof(line)) > 0)
    {
        char *v = strchr(line, ':');
        if (line[0] == '#' || !v)
            continue;
        *v++ = '\0';
        if (*v == ' ')
            v++;
        if (!strcmp(line, "index"))
            ms.index = num(v);
        else if (!strcmp(line, "display"))
            ms.display = num(v);
        else if (!strcmp(line, "count"))
            ms.count = num(v);
        else if (!strcmp(line, "crc"))
            ms.crc = num(v);
        else if (!strcmp(line, "was"))
            ms.was = num(v);
        else if (!strcmp(line, "elapsed"))
            ms.elapsed = num(v);
        else if (!strcmp(line, "offset"))
            ms.offset = num(v);
        else if (!strcmp(line, "length"))
            ms.length = num(v);
        else if (!strcmp(line, "label"))
            strmemccpy(ms.label, v, sizeof(ms.label));
        else if (!strcmp(line, "track"))
            strmemccpy(ms.track, v, sizeof(ms.track));
        else if (!strcmp(line, "next") && ms.next_count < NEXT_MAX)
        {
            /* <index>\t<crc>\t<path> */
            char *crc = strchr(v, '\t'), *path = crc ? strchr(crc + 1, '\t') : NULL;
            if (!path)
                continue;
            if (quaver_is_sound(path + 1))
                continue;       /* SFS-T11: never one to go on to */
            struct next_track *n = &ms.next[ms.next_count++];
            n->index = num(v);
            n->crc = num(crc + 1);
            strmemccpy(n->path, path + 1, sizeof(n->path));
        }
    }
    close(fd);
    /* SFS-T11: a Sound kept as the music (by any version): no card, until
     * music plays again */
    ms.has = ms.track[0] && !quaver_is_sound(ms.track) && ms.count > 0 &&
             file_exists(MUSIC_CONTROL);
}

/* Caller holds mtx */
static void music_write(void)
{
    remove(MUSIC_STATE_TMP);
    int fd = open(MUSIC_STATE_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return;
    fdprintf(fd, "# Quaver: the last music (B1-T57), with last-music.control\n"
             "index: %d\ndisplay: %d\ncount: %d\ncrc: %lu\nelapsed: %lu\n"
             "offset: %lu\nlength: %lu\nlabel: %s\ntrack: %s\n",
             ms.index, ms.display, ms.count, ms.crc, ms.elapsed, ms.offset,
             ms.length, ms.label, ms.track);
    if (ms.was)
        fdprintf(fd, "was: %lu\n", ms.was);
    for (int i = 0; i < ms.next_count; i++)
        fdprintf(fd, "next: %d\t%lu\t%s\n", ms.next[i].index,
                 ms.next[i].crc, ms.next[i].path);
    bool ok = close(fd) == 0;
    if (ok && replace_file(MUSIC_STATE_TMP, MUSIC_STATE))
        ms.has = true;
    generation++;
}

/* A song deleted since (a sync): on to the next one in play order that's
 * still there, from its start. None of them: nothing to resume (fail safe;
 * the card is hidden). */
static void music_check_files(void)
{
    if (!ms.has || file_exists(ms.track))
        return;
    for (int i = 0; i < ms.next_count; i++)
    {
        struct next_track *n = &ms.next[i];
        if (quaver_is_sound(n->path) || !file_exists(n->path))
            continue;
        ms.display += n->index - ms.index;
        ms.index = n->index;
        if (!ms.was)
            ms.was = ms.crc;    /* stock's resume still names it */
        ms.crc = n->crc;
        ms.elapsed = ms.offset = ms.length = 0;
        strmemccpy(ms.track, n->path, sizeof(ms.track));
        /* the ones before it are gone */
        ms.next_count -= i + 1;
        memmove(ms.next, &ms.next[i + 1], ms.next_count * sizeof(ms.next[0]));
        music_write();
        return;
    }
    ms.has = false;
    generation++;
}

static void episode_load(void)
{
    episode[0] = '\0';
    int fd = open(LAST_EPISODE, O_RDONLY);
    if (fd < 0)
        return;
    /* DB-T14: not the briefing, which an older version kept here */
    if (read_line(fd, line, sizeof(line)) > 0 && !quaver_is_briefing(line) &&
        !quaver_is_sound(line))     /* SFS-T11 */
        strmemccpy(episode, line, sizeof(episode));
    close(fd);
}

/* a one-line file, through its .tmp */
static void write_path(const char *tmp, const char *file, const char *path)
{
    remove(tmp);
    int fd = open(tmp, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return;
    fdprintf(fd, "%s\n", path);
    if (close(fd) == 0)
        replace_file(tmp, file);
}

static void played_load(void)
{
    played[0] = '\0';
    int fd = open(LAST_PLAYED, O_RDONLY);
    if (fd < 0)
        return;
    if (read_line(fd, line, sizeof(line)) > 0)
        strmemccpy(played, line, sizeof(played));
    close(fd);
}

static void load(void)
{
    if (loaded)
        return;
    loaded = true;
    mutex_lock(&mtx);
    music_load();
    music_check_files();
    mutex_unlock(&mtx);
    episode_load();
    played_load();
    generation++;
}

void quaver_resume_init(void)
{
    mutex_init(&mtx);
    load();
}

void quaver_resume_after_usb(void)
{
    loaded = false; /* a sync may have changed the files */
    live_track[0] = '\0';
    last_tags_of[0] = '\0';  /* its tags or cover may have changed */
    quaver_card_last_forget();
    load();
}

/* --- copying the control file ------------------------------------------ */

static char cbuf[2048], cbuf2[2048];

/* Copies src to dst through tmp, checked: every byte of the src_size
 * read, no NUL, the last a '\n'. With compare: 0, dst had the same bytes
 * already (left as it was); 2, copied, and src starts with dst's bytes (the
 * same playlist, grown: stock appends to its control file); 1, copied, and
 * dst was another file. -1: failed, dst left as it was. */
static int copy_checked(const char *src, off_t src_size, const char *tmp,
                        const char *dst, bool compare)
{
    int in = open(src, O_RDONLY);
    if (in < 0)
        return -1;
    remove(tmp);
    int out = open(tmp, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (out < 0)
    {
        close(in);
        return -1;
    }
    int old = compare ? open(dst, O_RDONLY) : -1;
    off_t old_size = old >= 0 ? ffilesize(old) : -1;
    bool prefix = old_size > 0 && old_size <= src_size;
    bool ok = true;
    off_t total = 0;
    char last = '\0';
    ssize_t n;
    while (ok && (n = read(in, cbuf, sizeof(cbuf))) > 0)
    {
        if (memchr(cbuf, '\0', n) || write(out, cbuf, n) != n)
            ok = false;
        if (prefix && total < old_size)
        {
            ssize_t m = MIN(n, old_size - total);
            if (read(old, cbuf2, m) != m || memcmp(cbuf, cbuf2, m))
                prefix = false;
        }
        total += n;
        last = cbuf[n - 1];
    }
    if (total != src_size || last != '\n')
        ok = false;
    close(in);
    if (old >= 0)
        close(old);
    if (close(out) != 0)
        ok = false;
    bool same = prefix && old_size == src_size;
    if (!ok || same)
    {
        remove(tmp);
        return ok ? 0 : -1;
    }
    if (!replace_file(tmp, dst))
        return -1;
    return prefix ? 2 : 1;
}

/* --- following the music as it plays (UI thread) ------------------------ */

static unsigned long seen_created;  /* the playlist's created_tick */
static off_t seen_size = -1;        /* its control file's size */
static bool list_dirty;             /* changed since the copy */
static long dirty_since, next_save;
static char new_label[QUAVER_RESUME_TEXT];
static volatile bool music_live;    /* ms follows the music that plays */
static bool was_playing;

static const char *base_name(const char *path, char *buf, size_t size,
                             bool strip_ext)
{
    size_t len = strlen(path);
    while (len > 1 && path[len - 1] == '/')
        len--;
    const char *b = path + len;
    while (b > path && b[-1] != '/')
        b--;
    size_t n = MIN((size_t)(path + len - b), size - 1);
    memcpy(buf, b, n);
    buf[n] = '\0';
    char *dot = strip_ext ? strrchr(buf, '.') : NULL;
    if (dot && dot != buf)
        *dot = '\0';
    return buf;
}

#ifdef HAVE_TAGCACHE
/* The database list the user is in, kept at every action while they
 * browse: the browser has returned (to Now Playing) by the time a new
 * playlist is seen, and rockbox_browse() takes its context with it. The
 * list's title (an album's, an artist's, "Songs"), or at a menu the row's
 * name (Music's "Shuffle All" plays from the menu itself). */
static char db_label[QUAVER_RESUME_TEXT];

static void db_label_tick(void)
{
    struct tree_context *tc = tree_get_context();
    if (!tc || !tc->dirfilter || *tc->dirfilter != SHOW_ID3DB)
        return;
    static char row[QUAVER_RESUME_TEXT];
    const char *t = quaver_tagtree_menu_row(tc, row, sizeof(row));
    if (!t)
        t = tagtree_get_title(tc);
    if (t && strcmp(t, "?") && strcmp(t, db_label))
        strmemccpy(db_label, t, sizeof(db_label));
}
#endif

/* Where the new playlist was started from: a playlist file's name or a
 * folder's (the file browser's), else the database list's (db_label),
 * else the folder the file browser was last in. "" not known. */
static void label_from_context(char *buf, size_t size)
{
    struct playlist_info *pl = playlist_get_current();
    buf[0] = '\0';
    if (pl->filename[0])
    {
        size_t len = strlen(pl->filename);
        bool file = len > 4 && (!strcasecmp(pl->filename + len - 4, ".m3u") ||
                    (len > 5 && !strcasecmp(pl->filename + len - 5, ".m3u8")) ||
                    !strcasecmp(pl->filename + len - 4, ".pls"));
        /* the database's is "/": no name */
        if (base_name(pl->filename, buf, size, file)[0])
        {
            /* a playlist file, as "Playlist: Road Trip" (the card can't
             * tell it from a folder or an artist); Favourites stays bare */
            const char *slash = strrchr(pl->filename, '/');
            if (file && strcasecmp(slash ? slash + 1 : pl->filename,
                                   QUAVER_FAVOURITES_NAME))
            {
                char name[QUAVER_RESUME_TEXT];
                strmemccpy(name, buf, sizeof(name));
                snprintf(buf, size, "Playlist: %s", name);
            }
            return;
        }
    }
#ifdef HAVE_TAGCACHE
    if (db_label[0])
    {
        strmemccpy(buf, db_label, size);
        return;
    }
#endif
    struct tree_context *tc = tree_get_context();
    if (tc && tc->currdir[0] && strcmp(tc->currdir, "/"))
        base_name(tc->currdir, buf, size, false);
}

/* The caption: an album's songs as "<Album> · <Artist>". The database
 * lists name an album "<Artist> - <Album>" (Albums) or "<Album> (<year>)"
 * (an artist's), so a list whose name holds the album's is the album. */
static void compose_label(const struct mp3entry *id3, const char *from,
                          char *buf, size_t size)
{
    const char *artist = id3->albumartist && id3->albumartist[0] ?
                         id3->albumartist : id3->artist;
    if (from[0] && id3->album && id3->album[0] && strstr(from, id3->album) &&
        artist && artist[0])
        snprintf(buf, size, "%s \xc2\xb7 %s", id3->album, artist);
    else
        strmemccpy(buf, from[0] ? from : QUAVER_MUSIC_NAME, size);
}

/* Where the music is in its playlist, and up to NEXT_MAX tracks after it
 * in play order (until the order's end, the first track), into the
 * snapshot. UI thread, without mtx: these take the playlist's lock. */
static struct {
    int index, display, count;
    unsigned long crc;
    int next_count;
    struct next_track next[NEXT_MAX];
} snap;

static void music_snapshot(void)
{
    static struct playlist_track_info ti;
    struct playlist_info *pl = playlist_get_current();
    snap.index = pl->index;
    snap.count = pl->amount;
    snap.display = playlist_get_display_index();
    snap.crc = playlist_get_filename_crc32(pl, pl->index);
    snap.next_count = 0;
    for (int k = 1; k <= NEXT_MAX && pl->amount > 0; k++)
    {
        int j = (pl->index + k) % pl->amount;
        if (j == pl->first_index ||
            playlist_get_track_info(pl, j, &ti) < 0 || !ti.filename[0] ||
            quaver_is_sound(ti.filename))   /* SFS-T11: not music after it */
            break;
        struct next_track *n = &snap.next[snap.next_count++];
        n->index = j;
        n->crc = playlist_get_filename_crc32(pl, j);
        strmemccpy(n->path, ti.filename, sizeof(n->path));
    }
}

/* The control file, copied if it changed. true: the copy is the
 * playlist's (so ms may be written) */
static bool music_copy(const struct mp3entry *id3, bool now)
{
    struct playlist_info *pl = playlist_get_current();
    off_t size = pl->control_fd >= 0 ? ffilesize(pl->control_fd) : -1;
    if (pl->created_tick != seen_created)
    {
        seen_created = pl->created_tick;
        label_from_context(new_label, sizeof(new_label));
        list_dirty = true;
        dirty_since = current_tick;
    }
    if (size != seen_size)
    {
        seen_size = size;
        list_dirty = true;
        dirty_since = current_tick;
    }
    if (!list_dirty)
        return true;
    if (size <= 0 || (!now && TIME_BEFORE(current_tick, dirty_since + SETTLE)))
        return false;
    int r = copy_checked(pl->control_filename, size, MUSIC_CONTROL_TMP,
                         MUSIC_CONTROL, true);
    if (r < 0)
    {
        dirty_since = current_tick; /* not all on disk yet: later */
        return false;
    }
    list_dirty = false;
    /* another playlist than the one kept: its own label (the same one,
     * resumed by stock or by quaver_resume_music_play(), or grown, keeps
     * it) */
    if (r == 1 || !ms.label[0])
    {
        compose_label(id3, new_label, ms.label, sizeof(ms.label));
        ms.track[0] = '\0'; /* a snapshot of the new list follows */
    }
    return true;
}

/* SFS-T11: the playlist's current track is the file playing. Not while
 * one replaces the other: a new playlist (a Sound's, an episode's) is in
 * place before playback has moved on to it, and the other way round, so
 * the music playing then and the playlist then aren't each other's.
 * Looked at again only when the file, the playlist or its place in it
 * changes (playlist_peek() may read the control file). */
static bool playlist_is_playing(const char *path)
{
    static char cur[MAX_PATH], of[MAX_PATH];
    static unsigned long created;
    static int index = -1, amount;
    static bool same;
    struct playlist_info *pl = playlist_get_current();
    if (pl->created_tick != created || pl->index != index ||
        pl->amount != amount || strcmp(path, of))
    {
        const char *p = playlist_peek(0, cur, sizeof(cur));
        same = p && !strcmp(p, path);
        created = pl->created_tick;
        index = pl->index;
        amount = pl->amount;
        strmemccpy(of, path, sizeof(of));
    }
    return same;
}

/* now: save at once (an episode is about to replace the playlist) */
static void music_follow(bool now)
{
    int status = audio_status();
    struct mp3entry *id3 = status ? audio_current_track() : NULL;
    if (!id3 || !id3->path[0] || quaver_is_episode(id3->path) ||
        quaver_is_sound(id3->path) || /* SFS-T01: not music */
        !playlist_is_playing(id3->path)) /* SFS-T11 */
    {
        music_live = false;
        was_playing = false;
        return;
    }
    /* a song gone (a resume over deleted files skips through them): not
     * one to come back to, nor its playlist (checked once per song) */
    if (strcmp(id3->path, live_track))
    {
        strmemccpy(live_track, id3->path, sizeof(live_track));
        live_gone = !file_exists(id3->path);
    }
    if (live_gone)
    {
        music_live = false;
        return;
    }
    mutex_lock(&mtx);
    bool copied = music_copy(id3, now);
    mutex_unlock(&mtx);
    if (!copied)
    {
        music_live = false; /* the copy is behind: don't save into it */
        return;
    }
    /* (ms's track, index and count change only here, in this thread) */
    struct playlist_info *pl = playlist_get_current();
    bool changed = strcmp(id3->path, ms.track) || pl->index != ms.index ||
                   pl->amount != ms.count || !music_live;
    bool playing = !(status & AUDIO_STATUS_PAUSE);
    bool paused_now = was_playing && !playing;
    was_playing = playing;
    if (!(changed || now || paused_now ||
          (playing && TIME_AFTER(current_tick, next_save))))
        return;
    if (changed)
        music_snapshot();
    mutex_lock(&mtx);
    if (changed)
    {
        ms.index = snap.index;
        ms.display = snap.display;
        ms.count = snap.count;
        ms.crc = snap.crc;
        ms.was = 0;
        ms.next_count = snap.next_count;
        memcpy(ms.next, snap.next, snap.next_count * sizeof(ms.next[0]));
        strmemccpy(ms.track, id3->path, sizeof(ms.track));
    }
    ms.elapsed = id3->elapsed;
    ms.offset = id3->offset;
    ms.length = id3->length;
    music_write();
    music_live = true;
    mutex_unlock(&mtx);
    next_save = current_tick + SAVE_EVERY;
}

/* B1-T74: whatever plays, for Home's card once nothing does */
static void played_follow(void)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (!id3 || !id3->path[0] || !strcmp(id3->path, played))
        return;
    strmemccpy(played, id3->path, sizeof(played));
    write_path(LAST_PLAYED_TMP, LAST_PLAYED, played);
    generation++;
}

#ifdef SIMULATOR
void quaver_resume_test_tick(void);
bool quaver_sounds_test_play(const char *file);
#endif

void quaver_resume_tick(void)
{
    load();
#ifdef HAVE_TAGCACHE
    db_label_tick();
#endif
    music_follow(false);
    played_follow();
#ifdef SIMULATOR
    quaver_resume_test_tick();
#endif
}

void quaver_resume_music_save(void)
{
    load();
    music_follow(true);
}

/* Audio thread: a song stops (stop, power off, USB, another playlist
 * started over it): its position. Not an automatic skip (the next song's
 * snapshot follows) nor a rewind. */
void quaver_resume_track_finish(const struct track_event *ev)
{
    if (!ev->id3 || !music_live || (ev->flags & (TEF_AUTO_SKIP | TEF_REWIND)) ||
        quaver_is_episode(ev->id3->path) || quaver_is_sound(ev->id3->path))
        return;
    mutex_lock(&mtx);
    if (!strcmp(ev->id3->path, ms.track))
    {
        ms.elapsed = ev->id3->elapsed;
        ms.offset = ev->id3->offset;
        music_write();
    }
    mutex_unlock(&mtx);
}

/* The episode that plays (apps/quaver_podcasts.c, as it starts) */
void quaver_resume_episode_started(const char *path)
{
    path = quaver_path_unvolumed(path); /* SM-T09: as Podcasts keys it */
    load();
    if (!strcmp(path, episode) || quaver_is_sound(path)) /* SFS-T11 */
        return;
    strmemccpy(episode, path, sizeof(episode));
    write_path(LAST_EPISODE_TMP, LAST_EPISODE, episode);
    generation++;
}

/* --- the API (quaver.h) ------------------------------------------------- */

static struct quaver_resume_info music_info, podcast_info;
static unsigned int music_gen = ~0u, podcast_gen = ~0u;
static char music_tags_of[MAX_PATH];    /* music_info's tags are this file's */
static struct mp3entry tags;

/* i->path's tags and cover file into i (its length too, if not known) */
static void read_tags(struct quaver_resume_info *i)
{
    i->title[0] = i->artist[0] = i->album[0] = i->cover[0] = '\0';
    int fd = open(i->path, O_RDONLY);
    bool ok = fd >= 0 && get_metadata(&tags, fd, i->path);
    if (fd >= 0)
        close(fd);
    if (ok)
    {
        if (tags.title)
            strmemccpy(i->title, tags.title, sizeof(i->title));
        if (tags.artist)
            strmemccpy(i->artist, tags.artist, sizeof(i->artist));
        else if (tags.albumartist)
            strmemccpy(i->artist, tags.albumartist, sizeof(i->artist));
        if (tags.album)
            strmemccpy(i->album, tags.album, sizeof(i->album));
        if (!i->length)
            i->length = tags.length;
#ifdef HAVE_ALBUMART
        if (!search_albumart_files(&tags, "", i->cover, sizeof(i->cover)))
            i->cover[0] = '\0';
#endif
    }
    if (!i->title[0])
        base_name(i->path, i->title, sizeof(i->title), true);
}

static void music_info_build(void)
{
    struct quaver_resume_info *i = &music_info;
    mutex_lock(&mtx);
    if (!ms.has)
    {
        mutex_unlock(&mtx);
        memset(i, 0, sizeof(*i));
        music_tags_of[0] = '\0';
        return;
    }
    i->has = true;
    strmemccpy(i->path, ms.track, sizeof(i->path));
    strmemccpy(i->label, ms.label[0] ? ms.label : QUAVER_MUSIC_NAME, sizeof(i->label));
    i->elapsed = ms.elapsed;
    i->length = ms.length;
    i->index = MAX(ms.display - 1, 0);
    i->count = ms.count;
    i->played = false;
    mutex_unlock(&mtx);

    if (!strcmp(music_tags_of, i->path))
        return;
    /* the song's tags (once per song) */
    strmemccpy(music_tags_of, i->path, sizeof(music_tags_of));
    read_tags(i);
}

bool quaver_resume_music_get(struct quaver_resume_info *info)
{
    load();
    if (music_gen != generation)
    {
        music_gen = generation;
        music_info_build();
    }
    *info = music_info;
    /* the song that plays: where it is now */
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (info->has && id3 && !strcmp(id3->path, info->path))
        info->elapsed = id3->elapsed;
    return info->has;
}

bool quaver_resume_podcast_get(struct quaver_resume_info *info)
{
    load();
    if (podcast_gen != generation)
    {
        podcast_gen = generation;
        memset(&podcast_info, 0, sizeof(podcast_info));
        if (episode[0])
            podcast_info.has = quaver_podcasts_episode(episode, &podcast_info);
    }
    *info = podcast_info;
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (info->has && id3 && !strcmp(id3->path, info->path))
    {
        info->elapsed = id3->elapsed;
        info->length = id3->length; /* before its first save */
        info->played = false;
    }
    return info->has;
}

/* --- what Home's Player resumes while nothing plays (B1-T74) ------------ */

static struct quaver_resume_info last_info;
static unsigned int last_serial;

/* as playlist_get_filename_crc32() makes stock's resume_crc32 */
static uint32_t path_crc(const char *path)
{
    const char *name = path;
#ifdef HAVE_MULTIVOLUME
    path_strip_volume(path, &name, false);
    if (!name)
        name = path;
#endif
    return crc_32(name, strlen(name), -1);
}

/* The file wpsscrn() (root_menu.c) would play or open, into path, and where
 * stock starts it; false: none. Stock keeps only the track's checksum, and
 * its playlist isn't read until it's resumed: the path is the one kept
 * here that has that checksum. */
static bool last_find(char *path, size_t size, unsigned long *elapsed)
{
    *elapsed = 0;
    if ((!quaver_kids_active() || quaver_sounds_available()) &&
        quaver_sounds_was_last())
    {
        strmemccpy(path, played, size);
        return quaver_is_sound(path) && file_exists(path);
    }
    if (global_status.resume_index == -1)
        return false;

    const uint32_t crc = global_status.resume_crc32;
    path[0] = '\0';
    if (played[0] && path_crc(played) == crc)
        strmemccpy(path, played, size);
    else if (episode[0] && path_crc(episode) == crc)
        strmemccpy(path, episode, size);
    if (path[0] && file_exists(path))
    {
        *elapsed = global_status.resume_elapsed;
        return true;
    }
    /* the music's song (the card is from before this version, or it turned
     * off as the song changed), or the one after it if its file is gone:
     * playback skips to that one, and starts it at the same position */
    bool found = false;
    mutex_lock(&mtx);
    music_check_files();
    if (ms.has && (uint32_t)ms.crc == crc)
    {
        strmemccpy(path, ms.track, size);
        *elapsed = global_status.resume_elapsed;
        found = true;
    }
    else if (ms.has && ms.was && (uint32_t)ms.was == crc)
    {
        strmemccpy(path, ms.track, size);
        *elapsed = global_status.resume_elapsed;
        found = true;
    }
    for (int i = 0; ms.has && !found && i < ms.next_count; i++)
        if ((uint32_t)ms.next[i].crc == crc && file_exists(ms.next[i].path))
        {
            strmemccpy(path, ms.next[i].path, size);
            *elapsed = global_status.resume_elapsed;
            found = true;
        }
    mutex_unlock(&mtx);
    return found;
}

static void last_build(void)
{
    static char path[MAX_PATH];
    static struct quaver_resume_info ep;
    struct quaver_resume_info *i = &last_info;
    unsigned long elapsed;

    i->has = last_find(path, sizeof(path), &elapsed) &&
             (!quaver_kids_active() || quaver_kids_allows_track(path));
    if (!i->has)
        return;
    if (strcmp(last_tags_of, path))
    {
        memset(i, 0, sizeof(*i));
        i->has = true;
        strmemccpy(i->path, path, sizeof(i->path));
        strmemccpy(last_tags_of, path, sizeof(last_tags_of));
        if (!quaver_is_sound(path))
            read_tags(i);
    }
    if (quaver_is_sound(path))      /* no tags: its name, no progress */
    {
        /* SM-T03: a mix's name, if a mix played last (each time: the
         * same first sound may be a mix's or not) */
        const char *mix = quaver_sounds_last_mix();
        char name[MAX_PATH];
        if (mix)
            strmemccpy(i->title, mix, sizeof(i->title));
        else
        {
            quaver_sound_name(strrchr(path, '/') + 1, name, sizeof(name));
            strmemccpy(i->title, name, sizeof(i->title));
        }
        strmemccpy(i->artist, QUAVER_SOUNDS_NAME, sizeof(i->artist));
    }
    i->elapsed = elapsed;
    if (quaver_is_episode(path) && quaver_podcasts_episode(path, &ep))
    {
        /* quaver_podcasts_tick(): on from its own position if it's later */
        if (!ep.played && ep.elapsed > elapsed + 2000)
            i->elapsed = ep.elapsed;
        if (!i->artist[0])
            strmemccpy(i->artist, ep.artist, sizeof(i->artist));
        if (!i->cover[0])
            strmemccpy(i->cover, ep.cover, sizeof(i->cover));
        if (!i->length)
            i->length = ep.length;
    }
}

const struct quaver_resume_info *quaver_resume_last(void)
{
    /* what the answer depends on: the files are only looked at again when
     * one of these changes (skins ask at every update) */
    static struct {
        unsigned int gen, kids_gen;
        uint32_t crc, elapsed;
        int index;
        bool kids, sound, valid;
        char mix[32];       /* SM-T03: the mix's name, renamed or deleted */
    } key;

    if (audio_status())
        return NULL;
    load();
    bool kids = quaver_kids_active(), sound = quaver_sounds_was_last();
    unsigned int kids_gen = kids ? quaver_kids_generation() : 0;
    const char *mix = sound ? quaver_sounds_last_mix() : NULL;
    if (!mix)
        mix = "";
    if (strcmp(key.mix, mix) ||
        !key.valid || key.gen != generation || key.kids_gen != kids_gen ||
        key.crc != global_status.resume_crc32 ||
        key.elapsed != global_status.resume_elapsed ||
        key.index != global_status.resume_index ||
        key.kids != kids || key.sound != sound)
    {
        last_build();
        last_serial++;
        key.valid = true;
        key.gen = generation;   /* (last_find() may have moved it on) */
        key.kids_gen = kids_gen;
        key.crc = global_status.resume_crc32;
        key.elapsed = global_status.resume_elapsed;
        key.index = global_status.resume_index;
        key.kids = kids;
        key.sound = sound;
        strmemccpy(key.mix, mix, sizeof(key.mix));
    }
    return last_info.has ? &last_info : NULL;
}

unsigned int quaver_resume_last_serial(void)
{
    return last_serial;
}

int quaver_resume_music_play(void)
{
    load();
    mutex_lock(&mtx);
    bool has = ms.has;
    mutex_unlock(&mtx);
    if (!has)
        return GO_TO_PREVIOUS;

    /* music plays (or is paused) already: it's the one kept; on with it */
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3 && id3->path[0] && !quaver_is_episode(id3->path) &&
        !quaver_is_sound(id3->path))
    {
        if (audio_status() & AUDIO_STATUS_PAUSE)
            audio_resume();
        return GO_TO_WPS;
    }
    if (!warn_on_pl_erase())
        return GO_TO_PREVIOUS;
    if (audio_status())
        audio_stop();   /* an episode (its position is saved as it stops), or a sound */

    /* the kept playlist in place of the current one's control file */
    struct playlist_info *pl = playlist_get_current();
    playlist_close(pl);
    int fd = open(MUSIC_CONTROL, O_RDONLY);
    off_t size = fd >= 0 ? ffilesize(fd) : -1;
    if (fd >= 0)
        close(fd);
    if (size <= 0 ||
        copy_checked(MUSIC_CONTROL, size, MUSIC_CONTROL_TMP,
                     pl->control_filename, false) < 0)
    {
        mutex_lock(&mtx);
        ms.has = false;
        mutex_unlock(&mtx);
        generation++;
        return GO_TO_PREVIOUS;
    }

    /* stock's resume on it, as Home → Player (root_menu.c) */
    mutex_lock(&mtx);
    global_status.resume_index = ms.index;
    global_status.resume_crc32 = ms.crc;
    global_status.resume_elapsed = ms.elapsed;
    global_status.resume_offset = ms.offset;
    mutex_unlock(&mtx);
    generation++;
    /* B1-T81: not without room for playback, as Player's resume */
    bool room = quaver_playback_room();
    if (room && playlist_resume() != -1)
    {
        playlist_resume_track(global_status.resume_index,
                              global_status.resume_crc32,
                              global_status.resume_elapsed,
                              global_status.resume_offset);
        return GO_TO_WPS;
    }
    /* (UTL-T22) no memory while a database commit holds it: the wait;
     * BACK leaves it and the resume finishes in the background */
    if ((!room || quaver_playlist_resume_oom()) && quaver_resume_wait())
        return GO_TO_WPS;
    if (!quaver_resume_pending())
    {
        mutex_lock(&mtx);
        ms.has = false; /* nothing left to play in it */
        mutex_unlock(&mtx);
    }
    return GO_TO_PREVIOUS;
}

int quaver_resume_podcast_play(void)
{
    static struct quaver_resume_info i;
    if (!quaver_resume_podcast_get(&i))
        return GO_TO_PREVIOUS;
    /* it plays (or is paused) already: on with it */
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3 && !strcmp(id3->path, i.path))
    {
        if (audio_status() & AUDIO_STATUS_PAUSE)
            audio_resume();
        return GO_TO_WPS;
    }
    return quaver_podcasts_play(i.path) ? GO_TO_WPS : GO_TO_PREVIOUS;
}

#ifdef SIMULATOR
/* The simulator's test hook (B1-T57's test steps, docs/quaver/DESIGN.md):
 * write a command into /.quaver/resume-test.cmd ("dump", "music",
 * "podcast", "folder", "playlist", "episode", and SFS-T11's "sound <file
 * in /Sounds>", "pause", "resume", "stop"); at the next action update it runs (music, podcast: the play
 * call) and appends both get() results to /.quaver/resume-test.out. Never
 * in a device build. */
#define TEST_CMD QUAVER_DATA_DIR "/resume-test.cmd"
#define TEST_OUT QUAVER_DATA_DIR "/resume-test.out"

static void test_dump(int fd, const char *what, const struct quaver_resume_info *i)
{
    fdprintf(fd, "%s: has=%d\n", what, i->has);
    if (!i->has)
        return;
    fdprintf(fd, "  title=%s\n  artist=%s\n  album=%s\n  label=%s\n  path=%s\n"
             "  cover=%s\n  elapsed=%lu length=%lu index=%d count=%d played=%d\n",
             i->title, i->artist, i->album, i->label, i->path, i->cover,
             i->elapsed, i->length, i->index, i->count, i->played);
}

/* "folder <dir>\t<index>\t<ms>\t<seed>": that folder's songs (and its
 * subfolders') from the index-th at ms (as a pick in the file browser;
 * seed not 0: shuffled first, as Shuffle on) */
static void test_folder(char *arg)
{
    char *f[4] = { arg, NULL, NULL, NULL };
    for (int k = 1; k < 4 && f[k - 1]; k++)
        if ((f[k] = strchr(f[k - 1], '\t')))
            *f[k]++ = '\0';
    if (!f[3] || !warn_on_pl_erase())
        return;
    playlist_create(f[0], NULL);
    playlist_insert_directory(NULL, f[0], PLAYLIST_INSERT_LAST, false, true, NULL);
    if (num(f[3]))
        playlist_randomise(NULL, num(f[3]), false);
    playlist_start(num(f[1]), num(f[2]), 0);
}

void quaver_resume_test_tick(void)
{
    static char cmd[MAX_PATH + 32];
    static long next;
    struct quaver_resume_info info;

    if (TIME_BEFORE(current_tick, next))
        return;
    next = current_tick + HZ / 2;
    int fd = open(TEST_CMD, O_RDONLY);
    if (fd < 0)
        return;
    int n = read_line(fd, cmd, sizeof(cmd));
    close(fd);
    remove(TEST_CMD);
    if (n <= 0)
        return;
    int r = -1;
    if (!strcmp(cmd, "music"))
        r = quaver_resume_music_play();
    else if (!strcmp(cmd, "podcast"))
        r = quaver_resume_podcast_play();
    else if (!strncmp(cmd, "folder ", 7))
        test_folder(cmd + 7);
    else if (!strncmp(cmd, "playlist ", 9))
    {
        /* "playlist <dir>\t<file>": a playlist file, as Files plays it */
        char *file = strchr(cmd + 9, '\t');
        if (file && warn_on_pl_erase())
        {
            *file++ = '\0';
            if (playlist_create(cmd + 9, file) != -1)
                playlist_start(0, 0, 0);
        }
    }
    else if (!strncmp(cmd, "episode ", 8))
        r = quaver_podcasts_play(cmd + 8) ? GO_TO_WPS : GO_TO_PREVIOUS;
    /* SFS-T11: a Sound as Sounds plays it, and the transport */
    else if (!strncmp(cmd, "sound ", 6))
        r = quaver_sounds_test_play(cmd + 6) ? GO_TO_WPS : GO_TO_PREVIOUS;
    else if (!strcmp(cmd, "pause"))
        audio_pause();
    else if (!strcmp(cmd, "resume"))
        audio_resume();
    else if (!strcmp(cmd, "stop"))
        audio_stop();
    fd = open(TEST_OUT, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd < 0)
        return;
    fdprintf(fd, "== %s%s\n", cmd, r == GO_TO_WPS ? ": GO_TO_WPS" :
             r == GO_TO_PREVIOUS ? ": GO_TO_PREVIOUS" : "");
    quaver_resume_music_get(&info);
    test_dump(fd, "music", &info);
    quaver_resume_podcast_get(&info);
    test_dump(fd, "podcast", &info);
    const struct quaver_resume_info *last = quaver_resume_last();
    if (last)
        test_dump(fd, "last", last);
    else
        fdprintf(fd, "last: none\n");
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    fdprintf(fd, "playing: %s @ %lu (index %d of %d)\n", id3 ? id3->path : "-",
             id3 ? id3->elapsed : 0, playlist_get_display_index(),
             playlist_amount());
    {
        char ctx[QUAVER_RESUME_TEXT];
        label_from_context(ctx, sizeof(ctx));
        struct tree_context *tc = tree_get_context();
        fdprintf(fd, "context: \"%s\" (playlist \"%s\", currdir \"%s\", "
                 "dirfilter %d, created %lu)\n",
                 ctx, playlist_get_current()->filename, tc ? tc->currdir : "-",
                 tc && tc->dirfilter ? *tc->dirfilter : -1,
                 (unsigned long)playlist_get_current()->created_tick);
    }
    /* the order, from the first track played */
    struct playlist_info *pl = playlist_get_current();
    static struct playlist_track_info ti;
    for (int k = 0; id3 && k < pl->amount; k++)
        if (playlist_get_track_info(pl, (pl->first_index + k) % pl->amount, &ti) >= 0)
            fdprintf(fd, "  %d %s%s\n", k + 1, ti.filename,
                     (pl->first_index + k) % pl->amount == pl->index ? "  <" : "");
    close(fd);
}
#endif

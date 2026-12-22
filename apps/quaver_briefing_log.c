/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the briefing log (BSA-T04). What the user did with the Daily
 * Briefing's chapters and the after-briefing playlist, for the companion
 * to learn from (BSA-T05 reads the file and empties it). The user allowed
 * learning from those two only: nothing else that plays is looked at or
 * written, and stock's playback.log is neither read nor changed.
 *
 * /.quaver/briefing-log.txt (the format is DESIGN.md's contract, "Player:
 * the briefing log"): tab-separated, "#" lines comments, the first
 * "# quaver briefing log 1".
 *   chapter <ts> <episode file> <index> <listened ms> <length ms> <reason>
 *   track   <ts> <card path> <played ms> <length ms> <reason>
 *   clothing <ts> <YYYY-MM-DD> <too-warm|right|too-cold>: BSA-T07's
 *            question, through quaver_briefing_log_clothing()
 *
 * Chapters (an episode in /Podcasts/Daily Briefing/): the UI thread's
 * tick follows the chapter playing and counts what was heard (elapsed
 * moving forward while it plays, not seeks or fast-forward). A chapter is
 * left when another one plays: "end" played into the next, "skip" sought
 * forward (Next, the Chapters list, fast-forward), "back" sought back. The
 * episode is left when its track finishes (the audio thread: stop, skip,
 * the end, power off, something else started): "end" played out, "skip"
 * Next at its last chapter, else "stop". Prev that restarts the chapter
 * it's in isn't leaving it. An episode without chapters is chapter 0.
 *
 * Tracks (only those the briefing's end made the playlist, from
 * /.quaver/briefing-next.m3u8, in that session): as each finishes, "end"
 * played out, else "stop"; when the next track starts within 3 s and is
 * one of the list's too, it was a skip (Next, Prev, a pick in the
 * playlist): the line just written gets "skip" in place of its "stop"
 * (as long, so it's overwritten where it is).
 *
 * The file is capped at 64 KiB: past that, the older half goes (from a
 * line's start). Nothing is allocated (an allocation while music plays
 * shrinks the audio buffer, B1-T31): the buffers are static. Writes come
 * from the UI and audio threads, one at a time (a mutex).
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
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "audio.h"
#include "metadata.h"
#include "appevents.h"
#include "status.h"
#include "timefuncs.h"
#include "quaver.h"
#include "quaver_briefing_log.h"

#define LOG_FILE    QUAVER_BRIEFING_LOG
#define LOG_TMP     QUAVER_BRIEFING_LOG ".tmp"
#define LOG_HEADER  "# quaver briefing log 1\n"
#define LOG_CAP     (64 * 1024L)
#define STEP_MAX    2000        /* ms: more between ticks isn't playing */
#define SEEK_WAIT   (3 * HZ)    /* elapsed catching up with a seek */
#define SEEK_GRACE  (2 * HZ)    /* a seek this recent made the change */
#define SKIP_GRACE  (3 * HZ)    /* the next track this soon: a skip */

static struct mutex log_mtx;
static bool log_ready;
static char out[MAX_PATH + 128];        /* the line being written */
static char copy_buf[512];              /* the cap's copy */
static long patch_at = -1;              /* the last track line's reason */
static long patch_tick;

/* --- the file ----------------------------------------------------------- */

static void log_init(void)
{
    if (!log_ready)
    {
        mutex_init(&log_mtx);
        log_ready = true;
    }
}

/* the newer half, from a line's start, after a new header */
static void cap(int fd, long size)
{
    int in = fd, tmp;
    long from = size / 2;
    if (lseek(in, from, SEEK_SET) != from)
        return;
    /* on to the next line's start */
    bool found = false;
    ssize_t n;
    while (!found && (n = read(in, copy_buf, sizeof copy_buf)) > 0)
    {
        for (ssize_t i = 0; i < n; i++)
            if (copy_buf[i] == '\n')
            {
                from += i + 1;
                found = true;
                break;
            }
        if (!found)
            from += n;
    }
    tmp = open(LOG_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (tmp < 0)
        return;
    bool ok = write(tmp, LOG_HEADER, sizeof LOG_HEADER - 1) ==
              (ssize_t)(sizeof LOG_HEADER - 1);
    lseek(in, from, SEEK_SET);
    while (ok && (n = read(in, copy_buf, sizeof copy_buf)) > 0)
        ok = write(tmp, copy_buf, n) == n;
    close(tmp);
    if (!ok)
    {
        remove(LOG_TMP);
        return;
    }
    close(fd);          /* the caller's: reopened after */
    if (rename(LOG_TMP, LOG_FILE) != 0)
    {
        /* a filesystem whose rename doesn't replace (as podcasts.state) */
        remove(LOG_FILE);
        rename(LOG_TMP, LOG_FILE);
    }
}

/* out[0..len) appended; returns where it starts in the file (-1 failed) */
static long append(size_t len)
{
    long at = -1;
    int fd = open(LOG_FILE, O_RDWR | O_CREAT, 0666);
    if (fd < 0)
        return -1;
    long size = lseek(fd, 0, SEEK_END);
    if (size > 0 && size + (long)len > LOG_CAP)
    {
        cap(fd, size);
        fd = open(LOG_FILE, O_RDWR | O_CREAT, 0666);
        if (fd < 0)
            return -1;
        size = lseek(fd, 0, SEEK_END);
    }
    /* new, or emptied by the companion */
    if (size <= 0 && write(fd, LOG_HEADER, sizeof LOG_HEADER - 1) ==
                     (ssize_t)(sizeof LOG_HEADER - 1))
        size = sizeof LOG_HEADER - 1;
    if (size >= 0 && write(fd, out, len) == (ssize_t)len)
        at = size;
    close(fd);
    return at;
}

static long now_ts(void)
{
    return (long)mktime(get_time());
}

/* a name or path as one field: no tabs or line ends in it */
static const char *field(const char *s, char *buf, size_t size)
{
    strmemccpy(buf, s, size);
    for (char *p = buf; *p; p++)
        if (*p == '\t' || *p == '\n' || *p == '\r')
            *p = ' ';
    return buf;
}

static void write_chapter(const char *path, int index, unsigned long heard,
                          unsigned long length, const char *why)
{
    static char name[MAX_PATH];
    const char *slash = strrchr(path, '/');
    log_init();
    mutex_lock(&log_mtx);
    int len = snprintf(out, sizeof out, "chapter\t%ld\t%s\t%d\t%lu\t%lu\t%s\n",
                       now_ts(), field(slash ? slash + 1 : path, name, sizeof name),
                       index, heard < length || !length ? heard : length,
                       length, why);
    if (len > 0 && len < (int)sizeof out)
    {
        append(len);
        patch_at = -1;
    }
    mutex_unlock(&log_mtx);
}

static void write_track(const char *path, unsigned long played,
                        unsigned long length, const char *why)
{
    static char p[MAX_PATH];
    const char *card = quaver_path_unvolumed(path);     /* SM-T09 */
    log_init();
    mutex_lock(&log_mtx);
    int len = snprintf(out, sizeof out, "track\t%ld\t%s\t%lu\t%lu\t%s\n",
                       now_ts(), field(card ? card : path, p, sizeof p),
                       played < length || !length ? played : length,
                       length, why);
    if (len > 0 && len < (int)sizeof out)
    {
        long at = append(len);
        /* a stop may turn out a skip: "stop" is the line's last four
         * letters, and "skip" takes their place */
        patch_at = at < 0 || strcmp(why, "stop") ? -1 : at + len - 5;
        patch_tick = current_tick;
    }
    mutex_unlock(&log_mtx);
}

/* BSA-T07: see the header */
bool quaver_briefing_log_clothing(const char *date, const char *answer)
{
    static const char *const answers[] = { "too-warm", "right", "too-cold" };
    bool ok = false;
    for (unsigned i = 0; i < sizeof answers / sizeof answers[0]; i++)
        if (answer && !strcmp(answer, answers[i]))
            ok = true;
    if (!ok || !date || strlen(date) != 10 || date[4] != '-' || date[7] != '-')
        return false;
    for (int i = 0; i < 10; i++)
        if (i != 4 && i != 7 && (date[i] < '0' || date[i] > '9'))
            return false;
    log_init();
    mutex_lock(&log_mtx);
    int len = snprintf(out, sizeof out, "clothing\t%ld\t%s\t%s\n",
                       now_ts(), date, answer);
    ok = len > 0 && len < (int)sizeof out && append(len) >= 0;
    if (ok)
        patch_at = -1;
    mutex_unlock(&log_mtx);
    return ok;
}

/* the last track line was a skip: its "stop" becomes "skip" */
static void patch_skip(void)
{
    log_init();
    mutex_lock(&log_mtx);
    if (patch_at >= 0)
    {
        int fd = open(LOG_FILE, O_WRONLY);
        if (fd >= 0)
        {
            if (lseek(fd, patch_at, SEEK_SET) == patch_at)
                write(fd, "skip", 4);
            close(fd);
        }
        patch_at = -1;
    }
    mutex_unlock(&log_mtx);
}

/* --- what plays ------------------------------------------------------- */

/* the briefing episode playing: the UI thread's, closed by finish() */
static struct {
    bool on;
    char path[MAX_PATH];
    int ch;                     /* its chapter (0 without chapters) */
    unsigned long ch_len;       /* that chapter's length, ms */
    unsigned long heard;        /* of it, ms */
    unsigned long last;         /* elapsed at the last tick */
} ep;

/* an after-briefing track playing, and the one before it: after a skip
 * the next track is current before the last one's finish comes */
struct trk {
    bool on;
    char path[MAX_PATH];
    unsigned long played, last;
};
static struct trk trk, trk_prev;

static long seek_tick, ff_tick, next_tick;
static unsigned long seek_to;
static bool seek_fwd, seek_set, seek_wait, next_set;

void quaver_briefing_log_seek(unsigned long from_ms, unsigned long to_ms)
{
    seek_set = seek_wait = true;
    seek_fwd = to_ms > from_ms;
    seek_to = to_ms;
    seek_tick = current_tick;
}

void quaver_briefing_log_next(void)
{
    next_set = true;
    next_tick = current_tick;
}

/* the episode's chapter at ms, and its length (UI thread: the chapters'
 * tables are read there) */
static int chapter_of(const struct mp3entry *id3, unsigned long ms,
                      unsigned long *len)
{
    int n = quaver_chapters(), i = 0;
    while (i + 1 < n && (unsigned long)quaver_chapter_start(i + 1) <= ms)
        i++;
    long start = n ? quaver_chapter_start(i) : 0;
    long end = i + 1 < n ? quaver_chapter_start(i + 1) : (long)id3->length;
    *len = end > start ? (unsigned long)(end - start) : 0;
    return i;
}

/* where the episode is: a seek's target until elapsed catches up with it
 * (it lags, then jumps: neither is listening) */
static unsigned long ep_position(const struct mp3entry *id3)
{
    unsigned long e = id3->elapsed;
    if (seek_wait)
    {
        if ((e >= seek_to && e <= seek_to + STEP_MAX) ||
            TIME_AFTER(current_tick, seek_tick + SEEK_WAIT))
            seek_wait = false;
        else
            e = seek_to;
    }
    return e;
}

static void ep_tick(const struct mp3entry *id3, bool playing, bool ff)
{
    unsigned long e = ep_position(id3), len;
    if (!ep.on || strcmp(ep.path, id3->path))
    {
        ep.on = true;
        strmemccpy(ep.path, id3->path, sizeof ep.path);
        ep.ch = chapter_of(id3, e, &ep.ch_len);
        ep.heard = 0;
        ep.last = e;
        seek_set = seek_wait = next_set = false;
        return;
    }
    bool sought = seek_set && TIME_BEFORE(current_tick, seek_tick + SEEK_GRACE);
    long d = (long)(e - ep.last);
    if (playing && !ff && d > 0 && d <= STEP_MAX)
        ep.heard += d;
    ep.last = e;
    int ch = chapter_of(id3, e, &len);
    if (ch == ep.ch)
        return;
    const char *why;
    if (sought)
        why = seek_fwd ? "skip" : "back";
    else if (TIME_BEFORE(current_tick, ff_tick + SEEK_GRACE) ||
             d > STEP_MAX || d < 0)
        why = ch > ep.ch ? "skip" : "back";
    else
        why = ch > ep.ch ? "end" : "back";
    seek_set = false;
    write_chapter(ep.path, ep.ch, ep.heard, ep.ch_len, why);
    ep.ch = ch;
    ep.ch_len = len;
    ep.heard = 0;
}

static void trk_tick(const struct mp3entry *id3, bool playing, bool ff)
{
    unsigned long e = id3->elapsed;
    if (!trk.on || strcmp(trk.path, id3->path))
    {
        trk_prev = trk;                 /* its finish is still to come */
        trk.on = true;
        strmemccpy(trk.path, id3->path, sizeof trk.path);
        trk.played = 0;
        trk.last = e;
        return;
    }
    long d = (long)(e - trk.last);
    if (playing && !ff && d > 0 && d <= STEP_MAX)
        trk.played += d;
    trk.last = e;
}

/* audio thread: a track starts. Within 3 s of a listed track's line, and
 * listed too: that was a skip */
static void track_change(unsigned short id, void *data)
{
    (void)id;
    struct track_event *ev = data;
    if (patch_at >= 0 && ev->id3 &&
        TIME_BEFORE(current_tick, patch_tick + SKIP_GRACE) &&
        quaver_briefing_next_listed(ev->id3->path))
        patch_skip();
}

void quaver_briefing_log_tick(void)
{
    static bool subscribed;
    if (!subscribed)
    {
        add_event(PLAYBACK_EVENT_TRACK_CHANGE, track_change);
        subscribed = true;
    }
    int status = audio_status();
    const struct mp3entry *id3 = status ? audio_current_track() : NULL;
    if (!id3 || !id3->path[0])
        return;
    bool ff = status_get_ffmode() != 0;
    if (ff)
        ff_tick = current_tick;
    bool playing = !(status & AUDIO_STATUS_PAUSE);
    if (quaver_is_briefing(id3->path))
        ep_tick(id3, playing, ff);
    else if (quaver_briefing_next_listed(id3->path))
        trk_tick(id3, playing, ff);
}

/* audio thread: any track finishing (stop, skip, the end, power off) */
void quaver_briefing_log_finish(const struct track_event *ev)
{
    if (!ev->id3 || (ev->flags & TEF_REWIND))
        return;
    const char *path = ev->id3->path;
    bool ended = ev->flags & TEF_AUTO_SKIP;
    unsigned long e = ev->id3->elapsed;
    if (ep.on && !strcmp(path, ep.path))
    {
        long d = (long)(e - ep.last);
        if (d > 0 && d <= STEP_MAX)
            ep.heard += d;
        ep.on = false;
        bool next = next_set && TIME_BEFORE(current_tick, next_tick + SEEK_GRACE);
        next_set = false;
        write_chapter(path, ep.ch, ep.heard, ep.ch_len,
                      ended ? "end" : next ? "skip" : "stop");
    }
    else
    {
        struct trk *t = trk.on && !strcmp(path, trk.path) ? &trk :
                        trk_prev.on && !strcmp(path, trk_prev.path) ? &trk_prev :
                        NULL;
        if (!t)
            return;
        long d = (long)(e - t->last);
        if (d > 0 && d <= STEP_MAX)
            t->played += d;
        t->on = false;
        write_track(path, t->played, ev->id3->length, ended ? "end" : "stop");
    }
}

/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: a podcast episode's chapters (B1-T62).
 *
 * The companion (B1-T61) writes them next to the episode, ".chapters" in
 * place of its audio extension: UTF-8, one "<start_ms>\t<title>" a line,
 * sorted, the first at 0, at most 500. They're read once per episode, in
 * the UI thread, the first time something asks (Now Playing's %Qy, the Now
 * Playing menu): into static tables, nothing allocated (B1-T31).
 *
 * With chapters, Prev and Next on Now Playing skip chapters (apps/gui/
 * wps.c asks quaver_chapter_skip() first), the Now Playing menu has
 * Chapters, and %Qy is the chapter playing. A seek is the stock one
 * (audio_pre_ff_rewind(), audio_ff_rewind(), as Prev's restart): the
 * episode's position is saved as for any seek, and the speed is the
 * episode's own (B1-T52).
 *
 * BSA-T04: in the Daily Briefing, each chapter seek and Next past the last
 * chapter are told to the briefing log (apps/quaver_briefing_log.c), so it
 * knows a skip from a chapter played to its end.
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
#include "misc.h"
#include "action.h"
#include "gui/list.h"
#include "quaver.h"
#include "quaver_briefing_log.h"

#define CH_MAX      500         /* the companion's most */
#define CH_POOL     24000       /* their titles: 48 bytes each on average */
#define CH_TITLE    208         /* one title's most (the companion's: 200) */
#define PREV_RESTART 3000       /* ms into a chapter: Prev goes to its start */

static unsigned long ch_start[CH_MAX];      /* ms */
static unsigned short ch_title[CH_MAX];     /* offsets into ch_pool */
static char ch_pool[CH_POOL];  /* its last byte stays 0: "" */
static int ch_count;
static char ch_for[MAX_PATH];   /* the episode they're for ("" none yet) */

/* a chapter seek just made: elapsed catches up a moment later */
static long seek_ms = -1;
static long seek_tick;

/* "/Podcasts/Show/2026-03-01 Title.mp3" -> ".../2026-03-01 Title.chapters" */
static bool chapters_path(const char *audio, char *buf, size_t size)
{
    const char *dot = strrchr(audio, '.');
    const char *slash = strrchr(audio, '/');
    if (!dot || (slash && dot < slash))
        return false;
    return (size_t)snprintf(buf, size, "%.*s.chapters",
                            (int)(dot - audio), audio) < size;
}

/* the title cut to fit, not in the middle of a character */
static size_t title_len(const char *s)
{
    size_t n = strlen(s);
    if (n < CH_TITLE)
        return n;
    n = CH_TITLE - 1;
    while (n && ((unsigned char)s[n] & 0xc0) == 0x80)
        n--;
    return n;
}

static void load(const char *audio)
{
    char path[MAX_PATH], line[CH_TITLE + 32];
    size_t used = 0;

    ch_pool[CH_POOL - 1] = '\0';

    strmemccpy(ch_for, audio, sizeof(ch_for));
    ch_count = 0;
    seek_ms = -1;
    if (!quaver_is_episode(audio) || !chapters_path(audio, path, sizeof(path)))
        return;
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return;
    while (ch_count < CH_MAX && read_line(fd, line, sizeof(line)) > 0)
    {
        char *end;
        unsigned long ms = strtoul(line, &end, 10);
        if (end == line || *end != '\t')
            continue;   /* not a chapter line */
        /* sorted: one out of order (or a repeat) is left out */
        if (ch_count && ms <= ch_start[ch_count - 1])
            continue;
        const char *title = end + 1;
        size_t n = title_len(title);
        ch_start[ch_count] = ms;
        if (used + n + 1 > CH_POOL - 1) /* the pool's full: no title, */
            ch_title[ch_count] = CH_POOL - 1;   /* but Prev / Next skip it */
        else
        {
            memcpy(ch_pool + used, title, n);
            ch_pool[used + n] = '\0';
            ch_title[ch_count] = used;
            used += n + 1;
        }
        ch_count++;
    }
    close(fd);
    if (ch_count)
        ch_start[0] = 0;    /* the first starts the episode */
}

/* see quaver.h */
int quaver_chapters(void)
{
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (!id3 || !id3->path[0])
        return 0;
    if (strcmp(id3->path, ch_for))
        load(id3->path);
    return ch_count;
}

/* where playback is, ms: a seek just made counts before elapsed shows it */
static unsigned long position(void)
{
    if (seek_ms >= 0 && TIME_BEFORE(current_tick, seek_tick + HZ))
        return seek_ms;
    seek_ms = -1;
    struct mp3entry *id3 = audio_current_track();
    return id3 ? id3->elapsed : 0;
}

static int chapter_at(unsigned long ms)
{
    int i = 0;
    while (i + 1 < ch_count && ch_start[i + 1] <= ms)
        i++;
    return i;
}

static void seek(unsigned long ms)
{
    if (quaver_is_briefing(ch_for))     /* BSA-T04 */
        quaver_briefing_log_seek(position(), ms);
    seek_ms = ms;
    seek_tick = current_tick;
    audio_pre_ff_rewind();
    audio_ff_rewind(ms);
}

/* see quaver.h */
int quaver_chapter_current(void)
{
    return quaver_chapters() ? chapter_at(position()) : -1;
}

/* BSA-T04: chapter i's start, ms (-1: none) */
long quaver_chapter_start(int i)
{
    return (i >= 0 && i < ch_count) ? (long)ch_start[i] : -1;
}

/* BSA-T04: Next leaves the episode (no chapters, or the last): the
 * briefing log calls that a skip */
static bool next_leaves(void)
{
    struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3 && quaver_is_briefing(id3->path))
        quaver_briefing_log_next();
    return false;
}

const char *quaver_chapter_title(int i)
{
    return (i >= 0 && i < ch_count) ? ch_pool + ch_title[i] : NULL;
}

bool quaver_chapter_skip(int dir)
{
    if (!quaver_chapters())
        return dir > 0 ? next_leaves() : false;
    unsigned long pos = position();
    int i = chapter_at(pos);
    if (dir > 0)
    {
        if (i + 1 >= ch_count)
            return next_leaves(); /* the last: as without chapters */
        seek(ch_start[i + 1]);
    }
    else if (pos - ch_start[i] > PREV_RESTART || i == 0)
        seek(ch_start[i]);  /* into it, or the first: its start */
    else
        seek(ch_start[i - 1]);
    return true;
}

/* --- the list (the Now Playing menu's Chapters) ------------------------- */

static int list_current;    /* the chapter playing as it opened */

/* "12:34 Topic", "1:02:03 Topic" */
static const char *ch_get_name(int i, void *data, char *buf, size_t size)
{
    (void)data;
    unsigned long s = ch_start[i] / 1000;
    if (s >= 3600)
        snprintf(buf, size, "%lu:%02lu:%02lu %s", s / 3600, s / 60 % 60,
                 s % 60, quaver_chapter_title(i));
    else
        snprintf(buf, size, "%lu:%02lu %s", s / 60, s % 60,
                 quaver_chapter_title(i));
    return buf;
}

static enum themable_icons ch_get_icon(int i, void *data)
{
    (void)data;
    return i == list_current ? Icon_Audio : Icon_Bookmark;
}

/* see quaver.h */
const char *quaver_chapters_detail(const struct gui_synclist *l, int item)
{
    if (!l || l->callback_get_item_name != ch_get_name)
        return NULL;
    return item == list_current ? "Playing" : NULL;
}

bool quaver_chapters_screen(void)
{
    struct simplelist_info info;

    if (!quaver_chapters())
        return false;
    list_current = chapter_at(position());
    simplelist_info_init(&info, "Chapters", ch_count, NULL);
    info.get_name = ch_get_name;
    info.get_icon = ch_get_icon;
    info.selection = list_current;
    if (simplelist_show_list(&info))
        return true;
    /* the episode could have ended meanwhile: only if it still plays */
    if (info.selection >= 0 && info.selection < ch_count && quaver_chapters())
    {
        seek(ch_start[info.selection]);
        quaver_hold_back_request();     /* on to Now Playing */
    }
    return false;
}

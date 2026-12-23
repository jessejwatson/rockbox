/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the briefing log (BSA-T04), /.quaver/briefing-log.txt. Its
 * format is DESIGN.md's "Player: the briefing log (BSA-T04)".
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
#ifndef QUAVER_BRIEFING_LOG_H
#define QUAVER_BRIEFING_LOG_H
#include <stdbool.h>

struct track_event;

#define QUAVER_BRIEFING_LOG     "/.quaver/briefing-log.txt"

/* apps/quaver_briefing_next.c calls these, so quaver.c needs nothing new:
 * tick() at each action update (UI thread), finish() as any track
 * finishes (the audio thread: stop, skip, the end, power off) */
void quaver_briefing_log_tick(void);
void quaver_briefing_log_finish(const struct track_event *ev);
/* quaver.c's one PLAYBACK_EVENT_TRACK_CHANGE handler calls this (B-T19):
 * a "stop" line that was a skip or a leaving becomes "skip" or "left", and
 * the chose line's track is taken (BSA-T17) */
void quaver_briefing_log_track_change(const struct track_event *ev);

/* BSA-T07's clothing question: a "clothing" line, through the same writer
 * (header, cap, one writer at a time). date "YYYY-MM-DD"; answer
 * "too-warm", "right" or "too-cold". False if either is malformed or the
 * write failed. Any thread but an interrupt (it writes the file). */
bool quaver_briefing_log_clothing(const char *date, const char *answer);

/* apps/quaver_chapters.c: a chapter seek it makes (Prev, Next, the
 * Chapters list), and Next at the last chapter (or with none), which
 * leaves the episode */
void quaver_briefing_log_seek(unsigned long from_ms, unsigned long to_ms);
void quaver_briefing_log_next(void);

/* apps/quaver_chapters.c: chapter i's start in the current episode, ms
 * (-1: no such chapter; quaver_chapters() says how many) */
long quaver_chapter_start(int i);

/* apps/quaver_briefing_next.c: path is one of the tracks the briefing's
 * end made the playlist (/.quaver/briefing-next.m3u8), in this session:
 * since then, nothing else played and playback didn't stop. Any thread */
bool quaver_briefing_next_listed(const char *path);

#endif

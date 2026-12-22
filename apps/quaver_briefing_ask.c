/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the briefing's clothing question (BSA-T07).
 *
 * The companion writes /.quaver/briefing-ask.txt after a sync whose
 * briefing gave clothing advice: one line, "clothing<TAB>YYYY-MM-DD<TAB>
 * the advice". Once that day is over the player asks, at Home after start
 * or after USB, or just before the next briefing plays: "Yesterday's
 * clothing advice was…" with the advice under it, and Too warm · Right ·
 * Too cold. The answer goes to the briefing log (BSA-T04's writer) for the
 * comfort learner; answered or dismissed, the file is removed and it isn't
 * asked again. DESIGN.md's "Briefing: the clothing question (BSA-T07)".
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
#include "misc.h"
#include "timefuncs.h"
#include "quaver.h"
#include "quaver_briefing_log.h"
#include "quaver_briefing_ask.h"

#define ASK_KIND    "clothing"
#define ADVICE_MAX  200

static const char *const answers[] = { "too-warm", "right", "too-cold" };
static const char *const labels[] = { "Too warm", "Right", "Too cold" };
#define RIGHT       1   /* selected at first */

static bool due = true;     /* look at the file at the next tick at Home */
static bool asking;         /* up now (a tick under the panel's own loop) */
static bool kept;           /* the answer couldn't be logged: not again
                               until USB, so the file waits for a write */
static bool waiting;        /* one for later (the day isn't over, Kids
                               Mode, no clock): looked at again from */
static long retry_at;       /* here */
#define RETRY       (10 * 60 * HZ)

static bool later(void)
{
    waiting = true;
    retry_at = current_tick + RETRY;
    return false;
}

/* days since 1970-01-01 of a civil date (Howard Hinnant's) */
static long days_of(int y, int m, int d)
{
    y -= m <= 2;
    long era = (y >= 0 ? y : y - 399) / 400;
    long yoe = y - era * 400;
    long doy = (153 * (m + (m > 2 ? -3 : 9)) + 2) / 5 + d - 1;
    return era * 146097 + yoe * 365 + yoe / 4 - yoe / 100 + doy - 719468;
}

/* "YYYY-MM-DD" to its day number; -1 if it isn't one */
static long day_of(const char *s)
{
    int y, m, d;
    char tail;
    if (strlen(s) != 10 || s[4] != '-' || s[7] != '-' ||
        sscanf(s, "%4d-%2d-%2d%c", &y, &m, &d, &tail) != 3 ||
        y < 2000 || m < 1 || m > 12 || d < 1 || d > 31)
        return -1;
    return days_of(y, m, d);
}

/* the file's question: its day and the advice; false if there's none or
 * it isn't one this player knows */
static bool ask_read(char *day, size_t day_size, char *advice, size_t advice_size)
{
    char line[16 + ADVICE_MAX];
    int fd = open(QUAVER_BRIEFING_ASK, O_RDONLY);
    if (fd < 0)
        return false;
    int len = read_line(fd, line, sizeof(line));
    close(fd);
    if (len <= 0)
        return false;
    char *d = strchr(line, '\t');
    if (!d || (size_t)(d - line) != strlen(ASK_KIND) ||
        strncmp(line, ASK_KIND, d - line))
        return false;
    char *a = strchr(++d, '\t');
    if (!a)
        return false;
    *a++ = '\0';
    if (day_of(d) < 0 || !*a)
        return false;
    strmemccpy(day, d, day_size);
    strmemccpy(advice, a, advice_size);
    return true;
}

bool quaver_briefing_ask(void)
{
    char day[11], advice[ADVICE_MAX];
    char head[48];

    if (asking || kept)
        return false;
    waiting = false;
    if (quaver_kids_active())
        return later(); /* a child has the player: it waits for a grown-up */
    struct tm *tm = get_time();
    if (!valid_time(tm))
        return later(); /* no clock: which day is over isn't known */
    if (!ask_read(day, sizeof(day), advice, sizeof(advice)))
        return false;
    long today = days_of(tm->tm_year + 1900, tm->tm_mon + 1, tm->tm_mday);
    long asked = day_of(day);
    if (asked >= today)
        return later(); /* the day isn't over: asked tomorrow */
    if (asked == today - 1)
        strmemccpy(head, "Yesterday's clothing advice was…", sizeof(head));
    else
    {
        static const char *const months[] = { "Jan", "Feb", "Mar", "Apr",
            "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec" };
        int m = (day[5] - '0') * 10 + (day[6] - '0');
        int d = (day[8] - '0') * 10 + (day[9] - '0');
        snprintf(head, sizeof(head), "The clothing advice on %d %s was…",
                 d, months[m - 1]);
    }

    const char *lines[] = { head, advice };
    asking = true;
    int got = quaver_choices(lines, 2, labels, 3, RIGHT, "Not now");
    asking = false;
    if (got == QUAVER_CHOICES_STOCK)
        return later(); /* not this theme, or another message up */
    if (got >= 0 && !quaver_briefing_log_clothing(day, answers[got]))
    {
        kept = true;    /* the answer isn't lost if the card is full */
        return true;
    }
    remove(QUAVER_BRIEFING_ASK);    /* answered, or dismissed: asked once */
    return true;
}

void quaver_briefing_ask_tick(bool at_home)
{
    if (waiting && TIME_AFTER(current_tick, retry_at))
        due = true, waiting = false;
    if (!due || !at_home || asking)
        return;
    due = false;
    if (file_exists(QUAVER_BRIEFING_ASK))
        quaver_briefing_ask();
}

void quaver_briefing_ask_forget(void)
{
    due = true;
    kept = waiting = false;
}

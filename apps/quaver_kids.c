/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Kids Mode (KM-T01), the player core: what's allowed, the limits
 * and turning it on and off. The PIN dial and the "That's all for today"
 * screen are in apps/quaver_kidspin.c; the API in apps/quaver.h; the files
 * and the PIN hash in docs/quaver/DESIGN.md, "Kids Mode".
 *
 * Part 1 is plain C with no player calls: tools/quaver-kids-test compiles
 * it on the computer (QUAVER_KIDS_HOST_TEST).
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
#include <stdint.h>
#include <stdbool.h>
#ifndef QUAVER_KIDS_HOST_TEST
#include "config.h"
#include "file.h"
#include "dir.h"
#include "lcd.h"
#include "appevents.h"
#include "kernel.h"
#include "audio.h"
#include "button.h"
#include "metadata.h"
#include "playlist.h"
#include "settings.h"
#include "sound.h"
#include "ata_idle_notify.h"
#include "timefuncs.h"
#include "lang.h"
#include "misc.h"
#include "menu.h"
#include "gui/list.h"
#include "gui/splash.h"
#include "gui/yesno.h"
#include "string-extra.h"
#include "quaver.h"
#include "quaver_kids.h"
#endif

/* --- 1: the files, the hash and the limits ------------------------------ */

#define QK_ITEMS     1000
#define QK_POOL      (48 * 1024 + 1) /* [0] is ""; offsets fit in 16 bits */
#define QK_LINE      600
#define QK_HASH_ROUNDS 10000

struct qk_cfg {
    int generation;         /* the companion's number for the file, -1 none */
    bool has_pin;
    char salt[17];
    uint64_t hash;
    bool volume;            /* volume_max is set, to this: */
    int volume_max;
    int daily;              /* minutes, 0 none */
    int bed_from, bed_to;   /* minutes after midnight; the same: off */
};

struct qk_state {
    bool on;
    int volume_limit;       /* the user's own */
    char date[12];
    long used;              /* s, on date */
    int extra;              /* minutes, on date */
    char bed_ok[12];        /* the evening allowed, "-" none */
    int tries;
};

struct qk_entry {
    uint16_t name, artist;  /* in the pool */
    uint8_t kind;
};

static struct qk_cfg cfg;
static struct qk_state st = { .date = "-", .bed_ok = "-" };
static struct qk_entry list[QK_ITEMS];
static int list_count;
static char pool[QK_POOL];
static unsigned int pool_used = 1;

static const char * const kind_words[QUAVER_KIDS_KINDS] = {
    "playlist", "album", "artist", "podcast"
};

static uint64_t fnv1a(const unsigned char *p, size_t n)
{
    uint64_t h = 0xcbf29ce484222325ull;
    while (n--)
        h = (h ^ *p++) * 0x100000001b3ull;
    return h;
}

/* salt: 16 hex digits; pin: 4 digits. DESIGN.md, "The PIN hash" */
static uint64_t qk_hash(const char *salt, const char *pin)
{
    unsigned char b[8 + 16 + 1 + 4];
    uint64_t h;

    memcpy(b + 8, salt, 16);
    b[24] = ':';
    memcpy(b + 25, pin, 4);
    h = fnv1a(b + 8, sizeof(b) - 8);
    for (int r = 0; r < QK_HASH_ROUNDS; r++)
    {
        for (int i = 0; i < 8; i++)
            b[i] = h >> (8 * i);
        h = fnv1a(b, sizeof(b));
    }
    return h;
}

static bool hex16(const char *s, uint64_t *v)
{
    *v = 0;
    for (int i = 0; i < 16; i++)
    {
        int d = s[i] >= '0' && s[i] <= '9' ? s[i] - '0' :
                s[i] >= 'a' && s[i] <= 'f' ? s[i] - 'a' + 10 : -1;
        if (d < 0)
            return false;
        *v = *v << 4 | d;
    }
    return true;
}

static int fold(char c)
{
    if (c >= 'A' && c <= 'Z')
        return c + 'a' - 'A';
    return c == '\t' || c == '\n' || c == '\r' ? ' ' : (unsigned char)c;
}

/* The same name, ignoring the case of A to Z and spaces at the end */
static bool same(const char *a, const char *b)
{
    while (*a && fold(*a) == fold(*b))
        a++, b++;
    while (fold(*a) == ' ')
        a++;
    while (fold(*b) == ' ')
        b++;
    return !*a && !*b;
}

static int qk_find(int kind, const char *name, const char *artist)
{
    for (int i = 0; i < list_count; i++)
        if (list[i].kind == kind && same(pool + list[i].name, name) &&
            (kind != QUAVER_KIDS_ALBUM || same(pool + list[i].artist, artist)))
            return i;
    return -1;
}

static int qk_put(const char *s)
{
    size_t n = strlen(s) + 1;
    unsigned int at = pool_used;

    if (n == 1)
        return 0;
    if (pool_used + n > QK_POOL)
        return -1;
    memcpy(pool + at, s, n);
    pool_used += n;
    return at;
}

/* false: the list is full */
static bool qk_change(bool add, int kind, const char *name, const char *artist)
{
    int i = qk_find(kind, name, artist);

    if (add && i < 0)
    {
        unsigned int was = pool_used;
        int n = list_count < QK_ITEMS ? qk_put(name) : -1;
        int a = n >= 0 && kind == QUAVER_KIDS_ALBUM ? qk_put(artist) : 0;
        if (n < 0 || a < 0)
        {
            pool_used = was;
            return false;
        }
        list[list_count++] = (struct qk_entry){ n, a, kind };
    }
    else if (!add && i >= 0)
    {
        memmove(&list[i], &list[i + 1], (list_count - i - 1) * sizeof(*list));
        list_count--;
    }
    return true;
}

/* "playlist /Playlists/X.m3u8", what follows "allow "; edits p */
static void qk_allow(char *p, bool add)
{
    for (int k = 0; k < QUAVER_KIDS_KINDS; k++)
    {
        size_t n = strlen(kind_words[k]);
        if (strncmp(p, kind_words[k], n) || p[n] != ' ')
            continue;
        char *name = p + n + 1, *artist = "";
        if (k == QUAVER_KIDS_ALBUM)
        {
            artist = name;
            name = strchr(artist, '\t');
            if (!name)
                return;
            *name++ = '\0';
        }
        if (*name)
            qk_change(add, k, name, artist);
        return;
    }
}

static void trim(char *line)
{
    size_t n = strlen(line);
    while (n && (line[n - 1] == '\r' || line[n - 1] == '\n' ||
                 line[n - 1] == ' '))
        line[--n] = '\0';
}

static int hhmm(const char *s)
{
    int h, m;
    if (s[0] < '0' || s[0] > '2' || s[1] < '0' || s[1] > '9' || s[2] != ':' ||
        s[3] < '0' || s[3] > '5' || s[4] < '0' || s[4] > '9')
        return -1;
    h = (s[0] - '0') * 10 + s[1] - '0';
    m = (s[3] - '0') * 10 + s[4] - '0';
    return h < 24 ? h * 60 + m : -1;
}

static void qk_cfg_reset(void)
{
    memset(&cfg, 0, sizeof(cfg));
    cfg.generation = -1;
    list_count = 0;
    pool_used = 1;
}

/* the first line of kids.cfg */
static bool qk_cfg_header(char *line)
{
    trim(line);
    if (!strncmp(line, "\xef\xbb\xbf", 3))
        line += 3;
    return !strcmp(line, "quaver-kids 1");
}

static void qk_cfg_line(char *line)
{
    trim(line);
    if (!strncmp(line, "allow ", 6))
        qk_allow(line + 6, true);
    else if (!strncmp(line, "pin ", 4))
    {
        uint64_t v;
        cfg.has_pin = strlen(line) == 4 + 16 + 1 + 16 && line[20] == ' ' &&
                      hex16(line + 4, &v) && hex16(line + 21, &cfg.hash);
        memcpy(cfg.salt, line + 4, cfg.has_pin ? 16 : 0);
    }
    else if (!strncmp(line, "generation ", 11))
        cfg.generation = line[11] >= '0' && line[11] <= '9' ? atoi(line + 11) : -1;
    else if (!strncmp(line, "volume_max ", 11))
    {
        const char *p = line + 11;
        cfg.volume = *p == '-' || (*p >= '0' && *p <= '9');
        cfg.volume_max = atoi(p);
    }
    else if (!strncmp(line, "daily_minutes ", 14))
    {
        cfg.daily = atoi(line + 14);
        if (cfg.daily < 0 || cfg.daily > 1440)
            cfg.daily = 0;
    }
    else if (!strncmp(line, "bedtime ", 8))
    {
        int from = strlen(line) == 19 ? hhmm(line + 8) : -1;
        int to = from >= 0 ? hhmm(line + 14) : -1;
        cfg.bed_from = to >= 0 ? from : 0;
        cfg.bed_to = to >= 0 ? to : 0;
    }
}

/* "1765962000 12 + allow podcast Story Time"; 12, the generation, only if
 * kids.cfg had one */
static void qk_edit_line(char *line)
{
    char *p = line;
    trim(line);
    while (*p >= '0' && *p <= '9')
        p++;
    if (p > line && p[0] == ' ' && p[1] >= '0' && p[1] <= '9')
        for (p++; *p >= '0' && *p <= '9'; p++)
            ;
    if (p == line || p[0] != ' ' || (p[1] != '+' && p[1] != '-') ||
        strncmp(p + 2, " allow ", 7))
        return;
    qk_allow(p + 9, p[1] == '+');
}

static void qk_state_line(char *line)
{
    char *v = strchr(line, ' ');
    trim(line);
    if (!v)
        return;
    *v++ = '\0';
    if (!strcmp(line, "on"))
        st.on = atoi(v) != 0;
    else if (!strcmp(line, "volume_limit"))
        st.volume_limit = atoi(v);
    else if (!strcmp(line, "date"))
        snprintf(st.date, sizeof(st.date), "%.11s", v);
    else if (!strcmp(line, "used"))
        st.used = atoi(v) > 0 ? atoi(v) : 0;
    else if (!strcmp(line, "extra"))
        st.extra = atoi(v) > 0 ? atoi(v) : 0;
    else if (!strcmp(line, "bedtime_ok"))
        snprintf(st.bed_ok, sizeof(st.bed_ok), "%.11s", v);
    else if (!strcmp(line, "tries"))
        st.tries = atoi(v) > 0 ? atoi(v) : 0;
}

/* year: 2026; mon, day from 1; back: the day before */
static void qk_date(char *buf, size_t size, int year, int mon, int day, bool back)
{
    static const char days[] = { 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31 };
    if (back && --day < 1)
    {
        if (--mon < 1)
        {
            mon = 12;
            year--;
        }
        day = days[mon - 1] +
              (mon == 2 && year % 4 == 0 && (year % 100 || year % 400 == 0));
    }
    snprintf(buf, size, "%04u-%02u-%02u", (unsigned)year % 10000u,
             (unsigned)mon % 100u, (unsigned)day % 100u);
}

/* Bedtime at min (minutes after midnight): 0 no, 1 since today, 2 since
 * yesterday evening */
static int qk_bedtime(int min)
{
    if (cfg.bed_from == cfg.bed_to)
        return 0;
    if (cfg.bed_from < cfg.bed_to)
        return min >= cfg.bed_from && min < cfg.bed_to;
    return min >= cfg.bed_from ? 1 : min < cfg.bed_to ? 2 : 0;
}

/* Seconds left today, -1 no limit */
static long qk_left(void)
{
    long left = (cfg.daily + st.extra) * 60L - st.used;
    return !cfg.daily ? -1 : left > 0 ? left : 0;
}

/* The PIN's extra time: minutes from now, even if more than the limit has
 * been played (it was lowered since) */
static void qk_extend(int minutes)
{
    long over = st.used - (cfg.daily + st.extra) * 60L;
    st.extra += minutes + (over > 0 ? (over + 59) / 60 : 0);
}

#ifndef QUAVER_KIDS_HOST_TEST
/* --- 2: the card --------------------------------------------------------- */

#define STATE_TMP   QUAVER_KIDS_STATE ".tmp"
#define SAVE_EVERY  (60 * HZ)
#define LOCK_TRIES  5
#define LOCK_TIME   (60 * HZ)

static char line[QK_LINE];
static volatile bool active;        /* st.on, for any thread */
static unsigned int generation;
static bool reload;                 /* USB may have changed the files */
static bool away;                   /* the computer has the card */

static bool locked;                 /* too many wrong PINs, until: */
static long lock_end;

static long last_tick;              /* playing since then isn't in used */
static bool was_playing;
static long part;                   /* ticks played short of a second */
static long next_save, next_look;
static bool dirty;                  /* used changed since the save */

static int applied_limit;           /* what volume_limit was set to */
static bool pending;                /* SYS_QUAVER_KIDS is on its way */
static long pending_tick;
static bool paused_here;            /* the limit paused it: the PIN goes on */

static char seen[MAX_PATH];         /* the last track asked about, */
static unsigned int seen_generation;
static bool seen_ok;                /* and the answer */

/* The next line, or false at the end; a line too long is skipped */
static bool next_line(int fd)
{
    char c;

    while (read_line(fd, line, sizeof(line)) > 0)
    {
        if (strlen(line) < sizeof(line) - 1)
            return true;
        while (read(fd, &c, 1) == 1 && c != '\n')
            ;
    }
    return false;
}

static void read_cfg(void)
{
    int fd = open(QUAVER_KIDS_CFG, O_RDONLY);
    qk_cfg_reset();
    if (fd >= 0)
    {
        if (next_line(fd) && qk_cfg_header(line))
            while (next_line(fd))
                qk_cfg_line(line);
        close(fd);
    }
    fd = open(QUAVER_KIDS_EDITS, O_RDONLY);
    if (fd >= 0)
    {
        while (next_line(fd))
            qk_edit_line(line);
        close(fd);
    }
    generation++;
}

static void read_state(void)
{
    /* the power can go between removing the old file and the rename */
    int fd = open(QUAVER_KIDS_STATE, O_RDONLY);
    if (fd < 0)
        fd = open(STATE_TMP, O_RDONLY);
    if (fd < 0)
        return;
    while (next_line(fd))
        qk_state_line(line);
    close(fd);
}

static bool write_state(void)
{
    int fd, r;

    if (!dir_exists(QUAVER_DATA_DIR))
        mkdir(QUAVER_DATA_DIR);
    fd = open(STATE_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return false;
    r = fdprintf(fd, "quaver-kids-state 1\non %d\nvolume_limit %d\ndate %s\n"
                 "used %ld\nextra %d\nbedtime_ok %s\ntries %d\n",
                 st.on, st.volume_limit, st.date, st.used, st.extra, st.bed_ok,
                 st.tries);
    if (close(fd) < 0 || r <= 0)
        return false;
    next_save = current_tick + SAVE_EVERY;
    dirty = false;
    if (rename(STATE_TMP, QUAVER_KIDS_STATE) == 0)
        return true;
    remove(QUAVER_KIDS_STATE);
    return rename(STATE_TMP, QUAVER_KIDS_STATE) == 0;
}

/* --- 3: the limits --------------------------------------------------------- */

/* The day, and the evening bedtime is for ("" when it isn't bedtime, or
 * the clock isn't set). A new day starts the count again. */
static void look_at_clock(char *evening, size_t size)
{
    struct tm *tm = get_time();
    bool ok = valid_time(tm);
    char today[12] = "-";

    evening[0] = '\0';
    if (ok)
    {
        int y = tm->tm_year + 1900, m = tm->tm_mon + 1, d = tm->tm_mday;
        int bed = qk_bedtime(tm->tm_hour * 60 + tm->tm_min);
        qk_date(today, sizeof(today), y, m, d, false);
        if (bed)
            qk_date(evening, size, y, m, d, bed == 2);
    }
    if (strcmp(today, st.date))
    {
        strmemccpy(st.date, today, sizeof(st.date));
        st.used = 0;
        st.extra = 0;
        dirty = true;
    }
}

int quaver_kids_stopped(void)
{
    char evening[12];

    if (!active)
        return QK_OPEN;
    look_at_clock(evening, sizeof(evening));
    if (evening[0] && strcmp(evening, st.bed_ok))
        return QK_BEDTIME;
    return qk_left() == 0 ? QK_DAILY : QK_OPEN;
}

/* The PIN's answer to each: until the next morning, or minutes more */
void quaver_kids_grant(int minutes)
{
    char evening[12];

    look_at_clock(evening, sizeof(evening));
    if (minutes)
        qk_extend(minutes);
    else if (evening[0])
        strmemccpy(st.bed_ok, evening, sizeof(st.bed_ok));
    write_state();
}

long quaver_kids_seconds_left(void)
{
    return active ? qk_left() : -1;
}

/* The cap over the user's own Volume Limit (stock's setting), which is kept
 * in kids.state. A change made meanwhile (the companion's settings) is the
 * user's new one. */
static void volume_apply(void)
{
    int v = st.volume_limit;
    if (cfg.volume)
        v = MAX(sound_min(SOUND_VOLUME), MIN(v, cfg.volume_max));
    global_settings.volume_limit = applied_limit = v;
    sound_set_volume(global_status.volume); /* down to it, if it's over */
}

static void stop_for_limit(void)
{
    pending = true;
    pending_tick = current_tick;
    button_queue_post(SYS_QUAVER_KIDS, 0);
}

static void read_card(void)
{
    reload = away = false;
    read_cfg();
    if (active)
        volume_apply();
}

/* The time since the last look, if it played */
static void count(bool playing)
{
    if (playing && was_playing)
    {
        part += current_tick - last_tick;
        st.used += part / HZ;
        dirty = dirty || part >= HZ;
        part %= HZ;
    }
    last_tick = current_tick;
}

/* Power off, or the computer is about to take the card (apps/misc.c) */
void quaver_kids_flush(void)
{
    if (!active || away)
        return;
    count(true);
    if (dirty)
        write_state();
    was_playing = false;
    away = true;
}

void quaver_kids_tick(void)
{
    if (reload)
        read_card();
    if (!active || away)
        return;

    int status = audio_status();
    bool playing = (status & AUDIO_STATUS_PLAY) && !(status & AUDIO_STATUS_PAUSE);

    count(playing);
    if (was_playing && !playing)
        write_state();
    was_playing = playing;

    if (global_settings.volume_limit != applied_limit)
    {
        st.volume_limit = global_settings.volume_limit;
        volume_apply();
        write_state();
    }

    /* a track that isn't allowed: one left from before, or further on in
     * a playlist */
    struct mp3entry *id3 = status ? audio_current_track() : NULL;
    if (id3 && id3->path[0] && !quaver_kids_allows_track(id3->path))
    {
        audio_stop();
        return;
    }

    if (playing && TIME_AFTER(current_tick, next_look))
    {
        next_look = current_tick + HZ / 4;
        if (quaver_kids_stopped() != QK_OPEN)
        {
            audio_pause();
            paused_here = true;
            stop_for_limit();
        }
    }
    else if (pending && TIME_AFTER(current_tick, pending_tick + 2 * HZ))
        stop_for_limit(); /* a screen dropped it: again */

    if (playing && dirty && TIME_AFTER(current_tick, next_save))
        write_state();
}

/* SYS_QUAVER_KIDS, in whatever screen is open */
void quaver_kids_event(void)
{
    static bool open;
    int why = quaver_kids_stopped();

    pending = false;
    if (open)
        return;
    open = true;
    while (why != QK_OPEN && quaver_kids_stopped_screen(why))
        why = quaver_kids_stopped(); /* bedtime allowed: the daily limit too */
    open = false;
    if (paused_here && quaver_kids_stopped() == QK_OPEN &&
        (audio_status() & AUDIO_STATUS_PAUSE))
        audio_resume();
    paused_here = false;
    /* the screen under it doesn't know: Now Playing clears only its own
     * viewports. All of it again, the theme's parts and then its own. */
    lcd_clear_display();
    send_event(GUI_EVENT_ACTIONUPDATE, (void *)1);
    button_queue_post(BUTTON_REDRAW, 0);
}

bool quaver_kids_may_start(const char *path)
{
    if (reload)
        read_card();
    if (!active)
        return true;
    if (!path || !quaver_kids_allows_track(path))
        return false;
    if (quaver_kids_stopped() == QK_OPEN)
        return true;
    stop_for_limit();
    return false;
}

/* --- 4: what's allowed ------------------------------------------------------ */

bool quaver_kids_active(void)
{
    return active;
}

bool quaver_kids_has_pin(void)
{
    return cfg.has_pin;
}

unsigned int quaver_kids_generation(void)
{
    return generation;
}

int quaver_kids_count(int kind)
{
    int n = 0;
    for (int i = 0; i < list_count; i++)
        n += list[i].kind == kind;
    return n;
}

bool quaver_kids_item(int kind, int i, struct quaver_kids_item *item)
{
    for (int j = 0; j < list_count; j++)
        if (list[j].kind == kind && i-- == 0)
        {
            item->kind = kind;
            item->name = pool + list[j].name;
            item->artist = pool + list[j].artist;
            return true;
        }
    return false;
}

bool quaver_kids_listed(int kind, const char *name, const char *artist)
{
    return qk_find(kind, name, artist ? artist : "") >= 0;
}

static bool tags_allow(const struct mp3entry *id3)
{
    const char *artist = id3->artist ? id3->artist : "";
    const char *albumartist = id3->albumartist && *id3->albumartist ?
                              id3->albumartist : artist;
    return (*artist && qk_find(QUAVER_KIDS_ARTIST, artist, "") >= 0) ||
           (*albumartist && qk_find(QUAVER_KIDS_ARTIST, albumartist, "") >= 0) ||
           (id3->album && *id3->album &&
            qk_find(QUAVER_KIDS_ALBUM, id3->album, albumartist) >= 0);
}

static bool find_allowed(const char *path)
{
    static struct mp3entry tags;
    struct quaver_kids_item item;

    if (!strncasecmp(path, "/Podcasts/", 10))
    {
        char show[MAX_PATH];
        strmemccpy(show, path + 10, sizeof(show));
        char *end = strchr(show, '/');
        if (end)
            *end = '\0';
        return end && quaver_kids_listed(QUAVER_KIDS_PODCAST, show, NULL);
    }
    if (quaver_kids_count(QUAVER_KIDS_ALBUM) || quaver_kids_count(QUAVER_KIDS_ARTIST))
    {
        struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
        if (!id3 || strcmp(id3->path, path))
            id3 = get_metadata(&tags, -1, path) ? &tags : NULL;
        if (id3 && tags_allow(id3))
            return true;
    }
    for (int i = 0; quaver_kids_item(QUAVER_KIDS_PLAYLIST, i, &item); i++)
        if (quaver_playlist_has(item.name, path))
            return true;
    return false;
}

bool quaver_kids_allows_track(const char *path)
{
    if (seen_generation != generation || strcmp(seen, path))
    {
        seen_ok = find_allowed(path);
        seen_generation = generation;
        strmemccpy(seen, path, sizeof(seen));
    }
    return seen_ok;
}

/* name without tabs and line ends, for a line of the file */
static void flat(char *out, const char *s, size_t size)
{
    strlcpy(out, s, size);
    for (; *out; out++)
        if (*out == '\t' || *out == '\n' || *out == '\r')
            *out = ' ';
}

bool quaver_kids_edit(bool add, int kind, const char *name, const char *artist)
{
    static char n[MAX_PATH], a[MAX_PATH];
    char gen[16] = "";
    int fd, r;

    if (active || kind < 0 || kind >= QUAVER_KIDS_KINDS || !name || !*name)
        return false;
    flat(n, name, sizeof(n));
    flat(a, artist && kind == QUAVER_KIDS_ALBUM ? artist : "", sizeof(a));
    if ((qk_find(kind, n, a) >= 0) == add)
        return true;

    if (!qk_change(add, kind, n, a))
        return false;
    generation++;
    if (cfg.generation >= 0)
        snprintf(gen, sizeof(gen), " %d", cfg.generation);
    if (!dir_exists(QUAVER_DATA_DIR))
        mkdir(QUAVER_DATA_DIR);
    fd = open(QUAVER_KIDS_EDITS, O_WRONLY | O_CREAT | O_APPEND, 0666);
    r = fd < 0 ? -1 :
        fdprintf(fd, "%ld%s %c allow %s %s%s%s\n", (long)mktime(get_time()), gen,
                 add ? '+' : '-', kind_words[kind], a,
                 kind == QUAVER_KIDS_ALBUM ? "\t" : "", n);
    if (fd >= 0 && close(fd) < 0)
        r = -1;
    if (r <= 0)
    {
        qk_change(!add, kind, n, a); /* it would be gone after a restart */
        generation++;
        return false;
    }
    return true;
}

/* --- 5: the PIN, on and off -------------------------------------------------- */

/* Seconds to wait after too many wrong PINs; 0: try away. A restart starts
 * the wait again. */
int quaver_kids_pin_wait(void)
{
    if (st.tries < LOCK_TRIES)
        return 0;
    if (!locked)
    {
        locked = true;
        lock_end = current_tick + LOCK_TIME;
    }
    if (TIME_BEFORE(current_tick, lock_end))
        return (lock_end - current_tick + HZ - 1) / HZ;
    locked = false;
    st.tries = 0;
    write_state();
    return 0;
}

bool quaver_kids_pin_try(const char *pin)
{
    bool ok = !cfg.has_pin || qk_hash(cfg.salt, pin) == cfg.hash;
    int tries = ok ? 0 : st.tries + 1;

    if (tries != st.tries)
    {
        st.tries = tries;
        write_state();
    }
    return ok;
}

bool quaver_kids_set(bool on)
{
    if (reload)
        read_card();
    if (on == active)
        return true;
    if (on && !cfg.has_pin)
        return false;

    if (on)
        st.volume_limit = global_settings.volume_limit;
    st.on = on;
    if (!write_state())
    {
        st.on = !on;
        return false; /* a restart would undo it */
    }
    active = on;
    was_playing = pending = paused_here = false;
    if (on)
        volume_apply();     /* what plays is looked at at the next action */
    else
    {
        global_settings.volume_limit = st.volume_limit;
        sound_set_volume(global_status.volume);
        settings_save();
        call_storage_idle_notifys(true); /* now: not the cap after a crash */
    }
    return true;
}

bool quaver_kids_leave(void)
{
    return quaver_kids_pin_prompt(str(LANG_QUAVER_KIDS_LEAVE)) &&
           quaver_kids_set(false);
}

/* Settings > Kids Mode: Turn On, then what's set, to check it */
enum { KS_TURN, KS_PLAYLISTS, KS_ALBUMS, KS_ARTISTS, KS_PODCASTS, KS_VOLUME,
       KS_DAILY, KS_BEDTIME, KS_COUNT };

static const char *screen_line(int item, void *data, char *buf, size_t size)
{
    static const int names[] = {
        [KS_PLAYLISTS] = LANG_PLAYLISTS, [KS_ALBUMS] = LANG_QUAVER_KIDS_ALBUMS,
        [KS_ARTISTS] = LANG_QUAVER_KIDS_ARTISTS,
        [KS_PODCASTS] = LANG_QUAVER_KIDS_PODCASTS,
        [KS_VOLUME] = LANG_QUAVER_VOLUME_LIMIT, [KS_DAILY] = LANG_QUAVER_KIDS_DAILY,
        [KS_BEDTIME] = LANG_QUAVER_KIDS_BEDTIME,
    };
    char v[24];

    (void)data;
    strmemccpy(v, str(LANG_OFF), sizeof(v));
    switch (item)
    {
        case KS_TURN:
            return str(LANG_QUAVER_KIDS_TURN_ON);
        case KS_VOLUME:
            if (cfg.volume)
                snprintf(v, sizeof(v), "%d dB", cfg.volume_max);
            break;
        case KS_DAILY:
            if (cfg.daily)
                quaver_sleep_format(v, sizeof(v), cfg.daily * 60, NULL);
            break;
        case KS_BEDTIME:
            if (cfg.bed_from != cfg.bed_to)
                snprintf(v, sizeof(v), "%02d:%02d - %02d:%02d",
                         cfg.bed_from / 60, cfg.bed_from % 60,
                         cfg.bed_to / 60, cfg.bed_to % 60);
            break;
        default:
            snprintf(v, sizeof(v), "%d", quaver_kids_count(
                     QUAVER_KIDS_PLAYLIST + item - KS_PLAYLISTS));
    }
    snprintf(buf, size, "%s: %s", str(names[item]), v);
    return buf;
}

int quaver_kids_screen(void)
{
    struct simplelist_info info;

    if (reload)
        read_card();
    if (active)
    {
        if (quaver_kids_leave())
        {
            splash(HZ, ID2P(LANG_QUAVER_KIDS_IS_OFF));
            quaver_home_request();
        }
        return 0;
    }
    if (!cfg.has_pin)
    {
        splash(HZ * 3, ID2P(LANG_QUAVER_KIDS_NO_PIN));
        return 0;
    }
    simplelist_info_init(&info, str(LANG_QUAVER_KIDS_MODE), KS_COUNT, NULL);
    info.get_name = screen_line;
    do
    {
        if (simplelist_show_list(&info))
            return MENU_ATTACHED_USB;
        if (info.selection < 0)
            return 0;
    } while (info.selection != KS_TURN);

    static const char *lines[] = { ID2P(LANG_QUAVER_KIDS_CONFIRM),
                                   ID2P(LANG_QUAVER_KIDS_CONFIRM_2) };
    static const struct text_message message = { lines, 2 };
    enum yesno_res r = gui_syncyesno_run(&message, NULL, NULL);
    if (r == YESNO_USB)
        return MENU_ATTACHED_USB;
    if (r != YESNO_YES)
        return 0;
    if (!quaver_kids_set(true))
        splash(HZ * 2, ID2P(LANG_FAILED));
    else
    {
        splash(HZ, ID2P(LANG_QUAVER_KIDS_IS_ON));
        quaver_home_request();
    }
    return 0;
}

void quaver_kids_after_usb(void)
{
    reload = true;      /* at the next action, with the card ours again */
    was_playing = false;
}

/* After the settings are read; volume_limit may be the cap, saved with
 * them while Kids Mode was on */
void quaver_kids_init(void)
{
    read_state();
    active = st.on;
    read_card();
}
#endif /* !QUAVER_KIDS_HOST_TEST */

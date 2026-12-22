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
#include "root_menu.h" /* SFS-T12: GO_TO_PREVIOUS_MUSIC */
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
#define QK_PIN       (16 + 1 + 16 + 1) /* "<salt> <hash>" */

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
    /* a PIN set on the player, until kids.cfg has it or a computer's newer
     * one ("" for none), and kids.cfg's as it was set ("-" for none) */
    char pin[QK_PIN], pin_was[QK_PIN];
};

struct qk_entry {
    uint16_t name, artist;  /* in the pool */
    uint8_t kind;
};

static struct qk_cfg cfg;
static struct qk_state st = { .date = "-", .bed_ok = "-" };
static bool pin_sent;           /* kids-edits.txt ends with st.pin */
static struct qk_entry list[QK_ITEMS];
static int list_count;
static char pool[QK_POOL];
static unsigned int pool_used = 1;

static const char * const kind_words[QUAVER_KIDS_KINDS] = {
    "playlist", "album", "artist", "podcast", "sound", "sounds", "mix", "mixes"
};

/* the kinds that are all of something, with no name: "allow sounds"
 * (SFS-T05), "allow mixes" (SM-T10) */
static bool kind_all(int kind)
{
    return kind == QUAVER_KIDS_SOUNDS || kind == QUAVER_KIDS_MIXES;
}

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

/* "playlist /Playlists/X.m3u8", what follows "allow "; edits p. SFS-T05:
 * "sound <name>", and "sounds" alone (all; "sounds Rain" isn't a line);
 * SM-T10: "mix <name>" and "mixes" the same */
static void qk_allow(char *p, bool add)
{
    for (int k = 0; k < QUAVER_KIDS_KINDS; k++)
        if (kind_all(k) && !strcmp(p, kind_words[k]))
        {
            qk_change(add, k, "", "");
            return;
        }
    for (int k = 0; k < QUAVER_KIDS_KINDS; k++)
    {
        size_t n = strlen(kind_words[k]);
        if (kind_all(k) || strncmp(p, kind_words[k], n) || p[n] != ' ')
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

/* "<salt> <hash>", 16 hex digits each; false, and nothing changes, if it
 * isn't that */
static bool qk_pin(const char *p)
{
    uint64_t v, hash;
    if (strlen(p) != 16 + 1 + 16 || p[16] != ' ' || !hex16(p, &v) ||
        !hex16(p + 17, &hash))
        return false;
    memcpy(cfg.salt, p, 16);
    cfg.salt[16] = '\0';
    cfg.hash = hash;
    cfg.has_pin = true;
    return true;
}

/* kids.cfg's PIN as its line has it, "-" for none */
static void qk_pin_text(char *buf)
{
    if (cfg.has_pin)
        snprintf(buf, QK_PIN, "%s %08lx%08lx", cfg.salt,
                 (unsigned long)(cfg.hash >> 32),
                 (unsigned long)(cfg.hash & 0xffffffffu));
    else
        strcpy(buf, "-");
}

/* After kids.cfg is read: the PIN set on the player stays until the file has
 * it, or has another than the one it replaced (a computer's later change).
 * A companion that doesn't know "pin" edits writes the replaced one again.
 * True if the player's own was dropped: save the state. */
static bool qk_own_pin(void)
{
    char now[QK_PIN];

    if (!st.pin[0])
        return false;
    qk_pin_text(now);
    if (strcmp(now, st.pin) && (!cfg.has_pin || !strcmp(now, st.pin_was)) &&
        qk_pin(st.pin))
        return false;
    st.pin[0] = '\0';
    return true;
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
        cfg.has_pin = qk_pin(line + 4);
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

/* "1765962000 12 + allow podcast Story Time" or "1765962000 12 pin <salt>
 * <hash>"; 12, the generation, only if kids.cfg had one. The PIN is for the
 * companion: the player's is in kids.state (qk_own_pin()). */
static void qk_edit_line(char *line)
{
    char *p = line;
    trim(line);
    while (*p >= '0' && *p <= '9')
        p++;
    if (p > line && p[0] == ' ' && p[1] >= '0' && p[1] <= '9')
        for (p++; *p >= '0' && *p <= '9'; p++)
            ;
    if (p > line && !strncmp(p, " pin ", 5))
    {
        pin_sent = !strcmp(p + 5, st.pin);
        return;
    }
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
    else if (!strcmp(line, "pin") || !strcmp(line, "pin_was"))
        snprintf(line[3] ? st.pin_was : st.pin, QK_PIN, "%.33s", v);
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

static bool write_state(void);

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

/* kids-edits.txt, with the start of a line written: the time and, if
 * kids.cfg had one, its generation */
static int open_edits(void)
{
    char gen[16] = "";
    int fd;

    if (cfg.generation >= 0)
        snprintf(gen, sizeof(gen), " %d", cfg.generation);
    if (!dir_exists(QUAVER_DATA_DIR))
        mkdir(QUAVER_DATA_DIR);
    fd = open(QUAVER_KIDS_EDITS, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0 && fdprintf(fd, "%ld%s ", (long)mktime(get_time()), gen) <= 0)
    {
        close(fd);
        fd = -1;
    }
    return fd;
}

/* The player's own PIN to the companion. If it can't be written, or a
 * companion that didn't know it deleted it, the next read_cfg() does. */
static void send_pin(void)
{
    int fd = open_edits();
    if (fd >= 0)
    {
        fdprintf(fd, "pin %s\n", st.pin);
        close(fd);
    }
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
    if (qk_own_pin())
        write_state();
    pin_sent = false;
    fd = open(QUAVER_KIDS_EDITS, O_RDONLY);
    if (fd >= 0)
    {
        while (next_line(fd))
            qk_edit_line(line);
        close(fd);
    }
    if (st.pin[0] && !pin_sent)
        send_pin();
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
    if (r > 0 && st.pin[0])
        r = fdprintf(fd, "pin %s\npin_was %s\n", st.pin, st.pin_was);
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
    quaver_volume_limit_changed();  /* down to it, if it's over (B1-T75) */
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
    quaver_volume_flush();  /* B1-T75: here as it's the first thing saved */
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
    struct mp3entry *id3 = status ? audio_current_track() : NULL;
    /* SFS-T05: an allowed sound plays through bedtime and the daily limit,
     * and its time isn't counted */
    bool sound = id3 && quaver_is_sound(id3->path);

    count(playing && !sound);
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
    if (id3 && id3->path[0] && !quaver_kids_allows_track(id3->path))
    {
        audio_stop();
        return;
    }

    if (playing && !sound && TIME_AFTER(current_tick, next_look))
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
    if (quaver_kids_stopped() == QK_OPEN || quaver_is_sound(path))
        return true;    /* SFS-T05: a sound plays at bedtime, past the limit */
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

bool quaver_kids_sound_allowed(const char *name)
{
    return quaver_kids_count(QUAVER_KIDS_SOUNDS) > 0 ||
           (name && *name && qk_find(QUAVER_KIDS_SOUND, name, "") >= 0);
}

bool quaver_kids_mix_allowed(const char *name)
{
    return quaver_kids_count(QUAVER_KIDS_MIXES) > 0 ||
           (name && *name && qk_find(QUAVER_KIDS_MIX, name, "") >= 0);
}

/* a track in /Sounds: by its display name (SFS-T05), or as an allowed
 * mix's first layer (SM-T10), whether or not the sound is allowed */
static bool sound_allowed(const char *path)
{
    char name[MAX_PATH];
    const struct quaver_mix *mix = quaver_mix_of(path);
    if (mix && quaver_kids_mix_allowed(mix->name))
        return true;
    /* SM-T09: past a volume's prefix, as quaver_is_sound() reads it */
    const char *file = quaver_path_unvolumed(path) + sizeof("/Sounds");
    return !strchr(file, '/') &&
           quaver_kids_sound_allowed(quaver_sound_name(file, name, sizeof(name)));
}

static bool find_allowed(const char *path)
{
    static struct mp3entry tags;
    struct quaver_kids_item item;

    if (quaver_is_sound(path))
        return sound_allowed(path);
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
    /* SM-T10: a sound's answer depends on the mix playing too, and needs
     * no tags: not kept */
    if (quaver_is_sound(path))
        return sound_allowed(path);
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
    int fd, r;

    if (active || kind < 0 || kind >= QUAVER_KIDS_KINDS || !name ||
        (!*name && !kind_all(kind)))
        return false;
    if (kind_all(kind))
        name = "";  /* "allow sounds", "allow mixes": nothing after it */
    flat(n, name, sizeof(n));
    flat(a, artist && kind == QUAVER_KIDS_ALBUM ? artist : "", sizeof(a));
    if ((qk_find(kind, n, a) >= 0) == add)
        return true;

    if (!qk_change(add, kind, n, a))
        return false;
    generation++;
    fd = open_edits();
    r = fd < 0 ? -1 :
        kind_all(kind) ?
        fdprintf(fd, "%c allow %s\n", add ? '+' : '-', kind_words[kind]) :
        fdprintf(fd, "%c allow %s %s%s%s\n", add ? '+' : '-', kind_words[kind], a,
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

static uint64_t stirred;

/* The salt's randomness: when the buttons were pressed, never which */
void quaver_kids_stir(void)
{
    uint32_t t[4] = { current_tick, mktime(get_time()), stirred, stirred >> 32 };
    stirred = fnv1a((unsigned char *)t, sizeof(t));
}

/* Only the salt and hash are kept, in kids.state, and sent to the
 * companion in kids-edits.txt */
static bool set_pin(const char *pin)
{
    char was[QK_PIN];
    struct qk_cfg cfg_was;

    if (reload)
        read_card();
    strcpy(was, st.pin);
    cfg_was = cfg;
    if (!st.pin[0])
        qk_pin_text(st.pin_was); /* else still kids.cfg's */
    quaver_kids_stir();
    snprintf(cfg.salt, sizeof(cfg.salt), "%08lx%08lx",
             (unsigned long)(stirred >> 32),
             (unsigned long)(stirred & 0xffffffffu));
    cfg.hash = qk_hash(cfg.salt, pin);
    cfg.has_pin = true;
    qk_pin_text(st.pin);
    if (!write_state())
    {
        strcpy(st.pin, was); /* it would be gone after a restart */
        cfg = cfg_was;
        return false;
    }
    send_pin();
    return true;
}

/* The dial, the new PIN twice, after the current one unless it was just
 * entered; says how it went. True if it changed. */
static bool change_pin(bool ask)
{
    bool had = cfg.has_pin, ok;
    char pin[5];

    if (!quaver_kids_new_pin(ask && had, pin))
        return false;
    ok = set_pin(pin);
    memset(pin, 0, sizeof(pin));
    splash(HZ, !ok ? ID2P(LANG_FAILED) : had ? ID2P(LANG_QUAVER_KIDS_PIN_CHANGED)
                                             : ID2P(LANG_QUAVER_KIDS_PIN_IS_SET));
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
        quaver_volume_limit_changed();  /* each kind's own again (B1-T75) */
        settings_save();
        call_storage_idle_notifys(true); /* now: not the cap after a crash */
    }
    return true;
}

bool quaver_kids_leave(void)
{
    MENUITEM_STRINGLIST(menu, ID2P(LANG_QUAVER_KIDS_MODE), NULL,
                        ID2P(LANG_QUAVER_KIDS_LEAVE),
                        ID2P(LANG_QUAVER_KIDS_CHANGE_PIN));

    if (!quaver_kids_pin_prompt(str(LANG_QUAVER_KIDS_LEAVE)))
        return false;
    if (cfg.has_pin)
    {
        int sel = do_menu(&menu, NULL, NULL, false);
        if (sel == 1)
            change_pin(false);
        if (sel != 0)
            return false;
    }
    return quaver_kids_set(false);
}

/* The question, with what's allowed, so an empty list is seen before it's
 * turned on. True if it was answered Yes, or USB was plugged in: *usb. */
static bool ask_turn_on(bool *usb)
{
    static char music[64], more[64], sounds[48];
    static const char *lines[] = { ID2P(LANG_QUAVER_KIDS_CONFIRM), music, more,
                                   sounds, ID2P(LANG_QUAVER_KIDS_CONFIRM_2) };
    static const struct text_message message = { lines, 5 };

    snprintf(music, sizeof(music), "%s: %d, %s: %d",
             str(LANG_PLAYLISTS), quaver_kids_count(QUAVER_KIDS_PLAYLIST),
             str(LANG_QUAVER_KIDS_ALBUMS), quaver_kids_count(QUAVER_KIDS_ALBUM));
    snprintf(more, sizeof(more), "%s: %d, %s: %d",
             str(LANG_QUAVER_KIDS_ARTISTS), quaver_kids_count(QUAVER_KIDS_ARTIST),
             str(LANG_QUAVER_KIDS_PODCASTS), quaver_kids_count(QUAVER_KIDS_PODCAST));
    /* SFS-T05: "Sounds: all" while they all are; SM-T10: mixes the same */
    char s[8], m[8];
    if (quaver_kids_count(QUAVER_KIDS_SOUNDS))
        strmemccpy(s, "all", sizeof(s));
    else
        snprintf(s, sizeof(s), "%d", quaver_kids_count(QUAVER_KIDS_SOUND));
    if (quaver_kids_count(QUAVER_KIDS_MIXES))
        strmemccpy(m, "all", sizeof(m));
    else    /* the saved ones: a deleted or renamed mix isn't counted */
    {
        struct quaver_mix mix;
        int n = 0;
        for (int i = 0; i < quaver_mixes_count(); i++)
            n += quaver_mixes_get(i, &mix) &&
                 qk_find(QUAVER_KIDS_MIX, mix.name, "") >= 0;
        snprintf(m, sizeof(m), "%d", n);
    }
    snprintf(sounds, sizeof(sounds), "Sounds: %s, Mixes: %s", s, m);
    enum yesno_res r = gui_syncyesno_run(&message, NULL, NULL);
    *usb = r == YESNO_USB;
    return *usb || r == YESNO_YES;
}

/* Home's Kids Mode row (KM-T02) */
int quaver_kids_screen(void)
{
    MENUITEM_STRINGLIST(change, ID2P(LANG_QUAVER_KIDS_MODE), NULL,
                        ID2P(LANG_QUAVER_KIDS_TURN_ON),
                        ID2P(LANG_QUAVER_KIDS_CHANGE_PIN));
    MENUITEM_STRINGLIST(first, ID2P(LANG_QUAVER_KIDS_MODE), NULL,
                        ID2P(LANG_QUAVER_KIDS_TURN_ON),
                        ID2P(LANG_QUAVER_KIDS_SET_PIN));
    int at = 0;
    bool usb;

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
    while (true)
    {
        int sel = do_menu(cfg.has_pin ? &change : &first, &at, NULL, false);
        if (sel == MENU_ATTACHED_USB)
            return MENU_ATTACHED_USB;
        if (sel == GO_TO_PREVIOUS_MUSIC)    /* SFS-T12: hold BACK */
            return GO_TO_PREVIOUS_MUSIC;
        if (sel < 0)
            return 0;
        if (reload)
            read_card();
        if (sel == 1)
        {
            if (change_pin(true))
                at = 0; /* on to turning it on */
            continue;
        }
        if (!cfg.has_pin)
        {
            splash(HZ, ID2P(LANG_QUAVER_KIDS_NO_PIN));
            if (!change_pin(false))
                continue;
        }
        if (!ask_turn_on(&usb))
            continue;
        if (usb)
            return MENU_ATTACHED_USB;
        if (quaver_kids_set(true))
            break;
        splash(HZ * 2, ID2P(LANG_FAILED));
    }
    splash(HZ, ID2P(LANG_QUAVER_KIDS_IS_ON));
    quaver_home_request();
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

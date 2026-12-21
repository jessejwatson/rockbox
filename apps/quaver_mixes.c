/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Sound Mixes' saved mixes (SM-T02), /.quaver/mixes.cfg. The
 * player holds the master copy; the engine that plays a mix is
 * apps/quaver_mix.c (SM-T01). The API is in apps/quaver.h, the file in
 * docs/quaver/DESIGN.md, "Sound Mixes: the saved mixes".
 *
 * The file: UTF-8 text, a line a mix,
 *     <name>[|volume=<master>]|<file>:<level>|<file>:<level>...
 * <file> a name in /Sounds, <level> 0..100. <master> the mix's volume,
 * 0..100 (SM-T05): written only below 100, a line without it reads as
 * 100 (the lines before SM-T05, and readers before it skip it: a field
 * with no ':'). In a name or a
 * file, '\' '|' ':' '#' are written "\\" "\|" "\:" "\#", a line break
 * "\n", a carriage return "\r" (any other "\x" reads as x). '#' starts a
 * comment line; blank lines and lines
 * with no name are skipped. For later (the companion's sync): a field may
 * get more ':' parts after the level, and the line more '|' fields that
 * aren't "<file>:<level>" (no ':' at all); both are ignored here, and
 * dropped when the player writes the file.
 *
 * Part 1 (escaping, a line to a mix and back) is plain C with no player
 * calls: tools/quaver-mixes-test compiles it on the computer
 * (QUAVER_MIXES_HOST_TEST).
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
#include <stdbool.h>
#ifndef QUAVER_MIXES_HOST_TEST
#include "config.h"
#include "file.h"
#include "dir.h"
#include "kernel.h"
#include "string-extra.h"
#include "quaver.h"
#endif

/* --- 1: a line to a mix and back --------------------------------------- */

/* a mix's longest line: each name or file escaped (2 bytes a byte at
 * most), its level (3 digits), the separators, the line break */
#define MX_NAME_SZ  sizeof(((struct quaver_mix *)0)->name)
#define MX_FILE_SZ  sizeof(((struct quaver_mix_layer *)0)->file)
#define MX_LEVEL_MAX 100    /* a layer's level, 0..100 (apps/quaver.h) */
#define MX_VOLUME   "volume="  /* SM-T05: the mix's volume's field */
#define MX_LINE     (2 * MX_NAME_SZ + (sizeof(MX_VOLUME) + 4) + \
                     QUAVER_MIX_MAX_LAYERS * (2 * MX_FILE_SZ + 6) + 4)

/* Escapes s onto *p (not past end); false if it didn't fit */
static bool mx_put(char **p, char *end, const char *s)
{
    for (; *s; s++)
    {
        char c = *s, e = c == '\n' ? 'n' : c == '\r' ? 'r'
                       : c == '\\' || c == '|' || c == ':' || c == '#' ? c
                       : 0;
        if (*p + (e ? 2 : 1) >= end)
            return false;
        if (e)
        {
            *(*p)++ = '\\';
            c = e;
        }
        *(*p)++ = c;
    }
    **p = '\0';
    return true;
}

/* The mix as a line (no line break) in buf; false if it can't be one:
 * no name, a bad count, or buf too small */
static bool mx_format(const struct quaver_mix *m, char *buf, size_t size)
{
    char *p = buf, *end = buf + size;
    if (size == 0 || !m->name[0] || m->count < 0 ||
        m->count > QUAVER_MIX_MAX_LAYERS)
        return false;
    if (!mx_put(&p, end, m->name))
        return false;
    if (m->master < MX_LEVEL_MAX)   /* SM-T05: 100 needs no field */
    {
        int n = snprintf(p, end - p, "|" MX_VOLUME "%d", (int)m->master);
        if (n < 0 || n >= end - p)
            return false;
        p += n;
    }
    for (int i = 0; i < m->count; i++)
    {
        const struct quaver_mix_layer *l = &m->layer[i];
        int n;
        if (p + 1 >= end)
            return false;
        *p++ = '|';
        if (!mx_put(&p, end, l->file))
            return false;
        n = snprintf(p, end - p, ":%d", (int)l->level);
        if (n < 0 || n >= end - p)
            return false;
        p += n;
    }
    return true;
}

/* Copies up to size - 1 bytes of s, cut on a whole UTF-8 character */
static void mx_copy(char *dst, const char *s, size_t size)
{
    size_t n = strlen(s);
    if (n >= size)
    {
        n = size - 1;
        while (n > 0 && ((unsigned char)s[n] & 0xc0) == 0x80)
            n--;    /* s[n] would be a continuation: cut before its lead */
    }
    memcpy(dst, s, n);
    dst[n] = '\0';
}

/* The next '|' field of the line at *s, cut off in place (still escaped);
 * *s moves past its '|', to NULL after the last field */
static char *mx_field(char **s)
{
    char *f = *s, *p = f;
    while (*p && *p != '|')
        p += p[0] == '\\' && p[1] ? 2 : 1;
    *s = *p ? p + 1 : NULL;
    *p = '\0';
    return f;
}

/* The field's first part (to its first unescaped ':'), unescaped in
 * place; *rest the text after that ':', NULL if there's none */
static char *mx_unescape(char *f, char **rest)
{
    char *in = f, *out = f;
    if (rest)
        *rest = NULL;
    while (*in)
    {
        char c = *in++;
        if (c == '\\' && *in)
        {
            c = *in++;
            c = c == 'n' ? '\n' : c == 'r' ? '\r' : c;
        }
        else if (c == ':' && rest)
        {
            *rest = in;
            break;
        }
        *out++ = c;
    }
    *out = '\0';
    return f;
}

/* A level: the digits up to the next ':' or the end, clamped; -1 if not
 * one ("", "x", "50x") */
static int mx_level(const char *s)
{
    int v = 0;
    if (*s < '0' || *s > '9')
        return -1;
    for (; *s >= '0' && *s <= '9'; s++)
        if (v <= MX_LEVEL_MAX)
            v = v * 10 + (*s - '0');
    if (*s && *s != ':')
        return -1;
    return v > MX_LEVEL_MAX ? MX_LEVEL_MAX : v;
}

/* Reads a line (its line break gone, edited in place) into *m; false for
 * a comment, a blank line or a line with no name. Layers past the most
 * and fields that aren't "<file>:<level>" are skipped. */
static bool mx_parse(char *line, struct quaver_mix *m)
{
    char *s = line, *rest;
    size_t n = strlen(s);

    while (n > 0 && (s[n - 1] == '\r' || s[n - 1] == '\n'))
        s[--n] = '\0';
    if (!strncmp(s, "\xef\xbb\xbf", 3))
        s += 3;     /* a BOM, from an editor on the computer */
    memset(m, 0, sizeof(*m));
    m->master = MX_LEVEL_MAX;       /* SM-T05: no volume field, 100 */
    if (*s == '#')
        return false;
    mx_copy(m->name, mx_unescape(mx_field(&s), NULL), MX_NAME_SZ);
    if (!m->name[0])
        return false;
    while (s)
    {
        char *file = mx_unescape(mx_field(&s), &rest);
        if (!rest && !strncmp(file, MX_VOLUME, sizeof(MX_VOLUME) - 1))
        {
            int master = mx_level(file + sizeof(MX_VOLUME) - 1);
            if (master >= 0)
                m->master = master;
            continue;
        }
        int level = rest ? mx_level(rest) : -1;
        if (level < 0 || !*file || m->count >= QUAVER_MIX_MAX_LAYERS)
            continue;
        struct quaver_mix_layer *l = &m->layer[m->count++];
        mx_copy(l->file, file, MX_FILE_SZ);
        l->level = level;
    }
    return true;
}

/* Two names the same, ignoring ASCII case */
static bool mx_same_name(const char *a, const char *b)
{
    for (; *a && *b; a++, b++)
    {
        char x = *a, y = *b;
        if (x >= 'A' && x <= 'Z')
            x += 'a' - 'A';
        if (y >= 'A' && y <= 'Z')
            y += 'a' - 'A';
        if (x != y)
            return false;
    }
    return *a == *b;
}

#ifndef QUAVER_MIXES_HOST_TEST
/* --- 2: the file and the API -------------------------------------------- */

#define MIXES_FILE  QUAVER_DATA_DIR "/mixes.cfg"
#define MIXES_TMP   MIXES_FILE ".tmp"
#define SOUNDS_DIR  "/Sounds"

/* All static: nothing is allocated, the engine may be playing */
static struct quaver_mix mixes[QUAVER_MIXES_MAX];
static int count;
static bool loaded;
static struct mutex mtx;
static bool mtx_ready;
static char line[MX_LINE + 1];

static void lock(void)
{
    if (!mtx_ready)     /* first use is from the UI thread, before others */
    {
        mutex_init(&mtx);
        mtx_ready = true;
    }
    mutex_lock(&mtx);
}

/* Reads a line into line[]; a line too long for it is skipped whole (it
 * can't be one this file writes). 0 at the end. */
static int next_line(int fd)
{
    static char rd[256];
    static int rd_len, rd_pos;
    int n = 0;
    bool too_long = false, any = false;

    if (fd < 0)
    {
        rd_len = rd_pos = 0;    /* a new file */
        return 0;
    }
    for (;;)
    {
        if (rd_pos >= rd_len)
        {
            rd_len = read(fd, rd, sizeof(rd));
            rd_pos = 0;
            if (rd_len <= 0)
            {
                rd_len = 0;
                break;
            }
        }
        char c = rd[rd_pos++];
        any = true;
        if (c == '\n')
        {
            if (!too_long)
                break;
            too_long = false;   /* the next line, then */
            n = 0;
            continue;
        }
        if (n < (int)MX_LINE)
            line[n++] = c;
        else
            too_long = true;
    }
    line[too_long ? 0 : n] = '\0';
    return any ? 1 : 0;
}

static void load(void)
{
    if (loaded)
        return;
    loaded = true;
    count = 0;
    /* a power cut between writing and renaming: the temp file is whole
     * (it's renamed only once closed), so it's the file */
    if (!file_exists(MIXES_FILE) && file_exists(MIXES_TMP))
        rename(MIXES_TMP, MIXES_FILE);
    int fd = open(MIXES_FILE, O_RDONLY);
    if (fd < 0)
        return;
    next_line(-1);
    while (count < QUAVER_MIXES_MAX && next_line(fd) > 0)
        if (mx_parse(line, &mixes[count]))
            count++;
    close(fd);
}

/* The array to the file, through the temp file */
static bool write_all(void)
{
    remove(MIXES_TMP);  /* a new file, not one O_TRUNC must empty */
    int fd = open(MIXES_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
    {
        mkdir(QUAVER_DATA_DIR);
        fd = open(MIXES_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
        if (fd < 0)
            return false;
    }
    bool ok = fdprintf(fd, "# Quaver mixes: name|file:level|file:level..."
                           " (docs/quaver/DESIGN.md)\n") > 0;
    for (int i = 0; ok && i < count; i++)
        ok = mx_format(&mixes[i], line, sizeof(line)) &&
             fdprintf(fd, "%s\n", line) > 0;
    if (close(fd) < 0)
        ok = false;
    if (!ok)
    {
        remove(MIXES_TMP);
        return false;
    }
    if (rename(MIXES_TMP, MIXES_FILE) == 0)
        return true;
    /* Rockbox's FAT rename replaces the file; one whose rename doesn't
     * (the sim on some hosts) gets it removed first. A power cut in
     * between leaves the temp file, which load() takes. */
    remove(MIXES_FILE);
    return rename(MIXES_TMP, MIXES_FILE) == 0;
}

void quaver_mixes_forget(void)
{
    lock();
    loaded = false;
    mutex_unlock(&mtx);
}

int quaver_mixes_count(void)
{
    lock();
    load();
    int n = count;
    mutex_unlock(&mtx);
    return n;
}

bool quaver_mixes_get(int i, struct quaver_mix *out)
{
    lock();
    load();
    bool ok = i >= 0 && i < count;
    if (ok)
        *out = mixes[i];
    mutex_unlock(&mtx);
    return ok;
}

static bool name_taken(const char *name, int except)
{
    for (int i = 0; i < count; i++)
        if (i != except && mx_same_name(mixes[i].name, name))
            return true;
    return false;
}

bool quaver_mixes_name_taken(const char *name, int except)
{
    lock();
    load();
    bool taken = name_taken(name, except);
    mutex_unlock(&mtx);
    return taken;
}

int quaver_mixes_save(int i, const struct quaver_mix *m)
{
    static struct quaver_mix old;
    int ret = -1;

    lock();
    load();
    if (!m->name[0] || m->count < 0 || m->count > QUAVER_MIX_MAX_LAYERS ||
        m->master > MX_LEVEL_MAX ||
        !memchr(m->name, '\0', MX_NAME_SZ) || name_taken(m->name, i) ||
        (i == -1 ? count >= QUAVER_MIXES_MAX : i < 0 || i >= count))
        goto out;
    for (int j = 0; j < m->count; j++)
        if (!m->layer[j].file[0] ||
            !memchr(m->layer[j].file, '\0', MX_FILE_SZ) ||
            m->layer[j].level > MX_LEVEL_MAX ||
            (j > 0 && !quaver_mix_layer_ok(m->layer[j].file)))
            goto out;   /* layers after the first: FLAC or WAV (SM-T01) */
    int at = i == -1 ? count : i;
    old = mixes[at];
    mixes[at] = *m;
    if (i == -1)
        count++;
    if (write_all())
        ret = at;
    else if (i == -1)   /* as it was */
        count--;
    else
        mixes[at] = old;
out:
    mutex_unlock(&mtx);
    return ret;
}

bool quaver_mixes_delete(int i)
{
    static struct quaver_mix old;
    bool ok = false;

    lock();
    load();
    if (i >= 0 && i < count)
    {
        old = mixes[i];
        memmove(&mixes[i], &mixes[i + 1], (count - i - 1) * sizeof(*mixes));
        count--;
        ok = write_all();
        if (!ok)            /* as it was */
        {
            memmove(&mixes[i + 1], &mixes[i], (count - i) * sizeof(*mixes));
            mixes[i] = old;
            count++;
        }
    }
    mutex_unlock(&mtx);
    return ok;
}

bool quaver_mixes_layer_missing(const struct quaver_mix *m, int layer)
{
    char path[sizeof(SOUNDS_DIR) + MX_FILE_SZ];
    if (layer < 0 || layer >= m->count)
        return true;
    const char *file = m->layer[layer].file;
    if (!file[0] || strchr(file, '/'))
        return true;    /* a name in /Sounds, nothing else */
    snprintf(path, sizeof(path), SOUNDS_DIR "/%s", file);
    return !file_exists(path);
}
#endif /* !QUAVER_MIXES_HOST_TEST */

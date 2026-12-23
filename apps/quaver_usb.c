/***************************************************************************
 * Quaver: the themed USB screen and the sync status block (UTL-T13)
 *
 * While the computer owns the card over USB the firmware can't use the
 * filesystem, so the companion reports its sync in a fixed status block,
 * /.quaver/usb-status.bin (4096 bytes; the layout is in DESIGN.md, "USB
 * status block"). Before USB starts, this file finds the block's first
 * sector on the card by reading the FAT itself (read only), and checks it
 * by writing a header (state 0, a random seq) through the filesystem and
 * reading the raw sector back. While the USB screen shows it reads that
 * one sector every 500 ms and never writes. At boot and after USB the
 * block is reset to zeros, so an old "done" never shows on the next
 * connect.
 *
 * The screen follows the theme (Line, Orbit; light and dark; the
 * accent): the art (a USB-C plug, a check mark, pause, "!"), the ring and
 * bars are drawn here as anti-aliased shapes in the theme's colours.
 *
 * Part 1 (the block and the FAT walk) builds on its own for the host test
 * in tools/quaver-usb-test (QUAVER_USB_HOST_TEST).
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 ****************************************************************************/

#ifdef QUAVER_USB_HOST_TEST
#include <stdbool.h>
#include <stdint.h>
#include <string.h>
#include <strings.h>
#else
#include <stdio.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "usb.h"
#include "file.h"
#include "dir.h"
#include "disk.h"
#include "storage.h"
#include "lcd.h"
#include "font.h"
#include "screen_access.h"
#include "settings.h"
#include "ata_idle_notify.h"
#include "lang.h"
#include "rbunicode.h"
#include "string-extra.h"
#include "fixedpoint.h"
#include "quaver.h"
#include "backlight.h"
#include "bitmaps/quaver_usb_art.h"
#endif

/* ======================================================================
 * Part 1: the status block and finding its sector (no Rockbox APIs)
 * ====================================================================== */

#define QVUS_FILE_SIZE 4096
#define QVUS_BLOCK     512
#define QVUS_TEXT      120

/* what the progress is of (B1-T53): a block from a companion before it
 * has 0 there, a sync */
enum qvus_kind {
    QVUS_SYNC = 0,
    QVUS_FIRMWARE,          /* a firmware install: the title is its step */
};

enum qvus_state {
    QVUS_NONE = 0,
    QVUS_PLANNING,
    QVUS_SYNCING,
    QVUS_PAUSED,
    QVUS_DONE,
    QVUS_ERROR,
    QVUS_HELD,              /* DB-T07: synced, and unmounted but not ejected:
                               the computer takes it again for a briefing */
};

struct qvus {
    int state;              /* enum qvus_state */
    int kind;               /* enum qvus_kind */
    int percent;            /* x100, 0..10000 */
    uint32_t seq;
    uint32_t files_done, files_total;
    uint64_t bytes_done, bytes_total;
    uint32_t next_briefing; /* seconds from this write */
    char title[QVUS_TEXT + 1];   /* "Artist – Title", always NUL-terminated */
    char message[QVUS_TEXT + 1];
};

static uint32_t qvus_le16(const unsigned char *p)
{
    return p[0] | (p[1] << 8);
}

static uint32_t qvus_le32(const unsigned char *p)
{
    return p[0] | (p[1] << 8) | (p[2] << 16) | ((uint32_t)p[3] << 24);
}

static uint64_t qvus_le64(const unsigned char *p)
{
    return qvus_le32(p) | ((uint64_t)qvus_le32(p + 4) << 32);
}

/* The first 512 bytes of the block, little-endian:
 *   0 magic "QVUS"   4 u8 version (1)   5 u8 state   6 u16 percent x100
 *   8 u32 seq   12 u32 files done   16 u32 files total
 *  20 u64 bytes done   28 u64 bytes total
 *  36 char[120] title   156 char[120] message (UTF-8, NUL-padded)
 * 276 u8 kind (B1-T53; an unknown kind is a sync's)
 * 280 u32 seconds to the next briefing (DB-T09): 0 doesn't say, ~0 none
 * false: not a block (no magic, another version, an unknown state) */
static bool qvus_parse(const unsigned char *b, struct qvus *s)
{
    if (memcmp(b, "QVUS", 4) || b[4] != 1 || b[5] > QVUS_HELD)
        return false;
    s->state = b[5];
    s->kind = b[276] == QVUS_FIRMWARE ? QVUS_FIRMWARE : QVUS_SYNC;
    s->percent = qvus_le16(b + 6);
    if (s->percent > 10000)
        s->percent = 10000;
    s->seq = qvus_le32(b + 8);
    s->files_done = qvus_le32(b + 12);
    s->files_total = qvus_le32(b + 16);
    s->bytes_done = qvus_le64(b + 20);
    s->bytes_total = qvus_le64(b + 28);
    s->next_briefing = qvus_le32(b + 280);
    memcpy(s->title, b + 36, QVUS_TEXT);
    s->title[QVUS_TEXT] = '\0';
    memcpy(s->message, b + 156, QVUS_TEXT);
    s->message[QVUS_TEXT] = '\0';
    return true;
}

/* DB-T07: the time in a held block's message ("Briefing at 05:30. Done: 3 added"), as
 * the computer wrote it, so a wrong clock here doesn't matter; "" for none */
static void qvus_briefing_at(const struct qvus *s, char out[6])
{
    const char *m = s->message;

    /* the first one: the message starts with it, then the sync's summary */
    out[0] = '\0';
    for (const char *c = strchr(m, ':'); c; c = strchr(c + 1, ':'))
    {
        const char *p = c;
        while (p > m && c - p < 2 && p[-1] >= '0' && p[-1] <= '9')
            p--;
        if (p < c && c[1] >= '0' && c[1] <= '5' && c[2] >= '0' && c[2] <= '9')
        {
            memcpy(out, p, c + 3 - p);
            out[c + 3 - p] = '\0';
            return;
        }
    }
}

/* A firmware install's step, for under its "Updating firmware" heading
 * (B1-T56): the title without its "<message>: ". The companion starts the
 * title with the message so that firmware from before B1-T53, which heads
 * a firmware block "Syncing", still says the firmware is updating. ""
 * when there's no step. */
static const char *qvus_firmware_step(const struct qvus *s)
{
    size_t n = strlen(s->message);

    if (n && !strncmp(s->title, s->message, n))
    {
        if (!s->title[n])
            return ""; /* the message alone */
        if (s->title[n] == ':' && s->title[n + 1] == ' ')
            return s->title + n + 2;
    }
    return s->title;
}

/* The header the firmware writes before USB: state 0 and the given seq,
 * everything else zero */
static void qvus_header(unsigned char *b, uint32_t seq)
{
    memset(b, 0, QVUS_BLOCK);
    memcpy(b, "QVUS", 4);
    b[4] = 1;
    b[8] = seq;
    b[9] = seq >> 8;
    b[10] = seq >> 16;
    b[11] = seq >> 24;
}

/* The FAT walk; the sim has no card to walk */
#if defined(QUAVER_USB_HOST_TEST) || !defined(SIMULATOR)
/* Reads one 512-byte sector (absolute, on the card); 0 when it worked */
typedef int (*qvus_read_fn)(uint64_t sector, void *buf);

/* A FAT16/FAT32 volume; sectors here are the volume's own (bps bytes) */
struct qvus_fat {
    qvus_read_fn read;
    unsigned char *buf;     /* 512 bytes */
    uint64_t start;         /* the volume's first sector, in 512-byte sectors */
    uint64_t cached;        /* the 512-byte sector in buf, or ~0 */
    uint32_t bps, spc, type;
    uint32_t fat, rootsec, rootcnt, rootclus, data, clusters;
};

/* The byte at a volume offset (entries never cross a 512-byte sector) */
static const unsigned char *qvus_at(struct qvus_fat *v, uint64_t off)
{
    uint64_t sec = v->start + off / 512;
    if (sec != v->cached)
    {
        v->cached = ~(uint64_t)0;
        if (v->read(sec, v->buf))
            return NULL;
        v->cached = sec;
    }
    return v->buf + (off % 512);
}

static bool qvus_fat_open(struct qvus_fat *v, uint64_t start)
{
    const unsigned char *b;
    uint32_t rsv, nfats, rootent, tot, fatsz, rootsecs;

    v->start = start;
    v->cached = ~(uint64_t)0;
    b = qvus_at(v, 0);
    if (!b || b[510] != 0x55 || b[511] != 0xAA)
        return false;
    v->bps = qvus_le16(b + 11);
    v->spc = b[13];
    rsv = qvus_le16(b + 14);
    nfats = b[16];
    rootent = qvus_le16(b + 17);
    tot = qvus_le16(b + 19) ? qvus_le16(b + 19) : qvus_le32(b + 32);
    fatsz = qvus_le16(b + 22) ? qvus_le16(b + 22) : qvus_le32(b + 36);
    v->rootclus = qvus_le32(b + 44);
    if ((v->bps != 512 && v->bps != 1024 && v->bps != 2048 && v->bps != 4096) ||
        !v->spc || (v->spc & (v->spc - 1)) || !rsv || !nfats || !fatsz || !tot)
        return false;
    rootsecs = (rootent * 32 + v->bps - 1) / v->bps;
    v->fat = rsv;
    v->rootsec = rsv + nfats * fatsz;
    v->rootcnt = rootent;
    v->data = v->rootsec + rootsecs;
    if (v->data >= tot)
        return false;
    v->clusters = (tot - v->data) / v->spc;
    if (v->clusters < 4085)
        return false; /* FAT12: not on a music card */
    v->type = v->clusters < 65525 ? 16 : 32;
    if (v->type == 32 && (v->rootclus < 2 || v->rootclus >= v->clusters + 2))
        return false;
    return true;
}

/* The next cluster in a chain; 0 at its end (or on a bad entry) */
static uint32_t qvus_fat_next(struct qvus_fat *v, uint32_t cl)
{
    const unsigned char *e;
    uint32_t n;

    if (v->type == 32)
    {
        e = qvus_at(v, (uint64_t)v->fat * v->bps + (uint64_t)cl * 4);
        if (!e)
            return 0;
        n = qvus_le32(e) & 0x0FFFFFFF;
    }
    else
    {
        e = qvus_at(v, (uint64_t)v->fat * v->bps + (uint64_t)cl * 2);
        if (!e)
            return 0;
        n = qvus_le16(e);
    }
    return (n >= 2 && n < v->clusters + 2) ? n : 0;
}

static unsigned char qvus_lfn_sum(const unsigned char *e)
{
    unsigned char sum = 0;
    for (int i = 0; i < 11; i++)
        sum = ((sum & 1) << 7) + (sum >> 1) + e[i];
    return sum;
}

/* Finds name (ASCII, any case) in a directory (cl 0: the root): its
 * first cluster and size. Matches the long name, or the 8.3 name when
 * there's no long one. */
static bool qvus_dir_find(struct qvus_fat *v, uint32_t cl, const char *name,
                          bool dir, uint32_t *first, uint32_t *size)
{
    static const unsigned char lfn_pos[13] =
        { 1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30 };
    char lfn[256], nm[256];
    int lfn_next = 0; /* the next long-name entry expected (0: none) */
    bool lfn_ok = false;
    unsigned char lfn_sum = 0;
    unsigned guard = 0;

    if (cl == 0 && v->type == 32)
        cl = v->rootclus;
    for (;;)
    {
        uint64_t base;
        uint32_t count;

        if (cl == 0)
        {
            base = (uint64_t)v->rootsec * v->bps;
            count = v->rootcnt;
        }
        else
        {
            if (cl < 2 || cl >= v->clusters + 2)
                return false;
            base = ((uint64_t)v->data + (uint64_t)(cl - 2) * v->spc) * v->bps;
            count = v->spc * v->bps / 32;
        }
        for (uint32_t i = 0; i < count; i++)
        {
            const unsigned char *e = qvus_at(v, base + i * 32);
            if (!e || e[0] == 0)
                return false;
            if (e[0] == 0xE5)
            {
                lfn_ok = false;
                continue;
            }
            if (e[11] == 0x0F) /* a long-name part, last part first */
            {
                int ord = e[0] & 0x1F;
                if (e[0] & 0x40)
                {
                    memset(lfn, 0, sizeof(lfn));
                    lfn_sum = e[13];
                    lfn_ok = ord >= 1 && ord <= 19;
                }
                else if (!lfn_ok || ord != lfn_next || e[13] != lfn_sum)
                    lfn_ok = false;
                if (lfn_ok)
                {
                    for (int k = 0; k < 13; k++)
                    {
                        uint32_t c = qvus_le16(e + lfn_pos[k]);
                        int pos = (ord - 1) * 13 + k;
                        if (c == 0 || c == 0xFFFF)
                            break;
                        lfn[pos] = c < 0x80 ? (char)c : 0x7f; /* no match */
                    }
                    lfn_next = ord - 1;
                }
                continue;
            }
            if (e[11] & 0x08) /* volume label */
            {
                lfn_ok = false;
                continue;
            }
            if (lfn_ok && lfn_next == 0 && qvus_lfn_sum(e) == lfn_sum)
                strcpy(nm, lfn);
            else
            {
                int n = 0;
                for (int k = 0; k < 8 && e[k] != ' '; k++)
                    nm[n++] = (k == 0 && e[k] == 0x05) ? (char)0xE5 : (char)e[k];
                if (e[8] != ' ')
                {
                    nm[n++] = '.';
                    for (int k = 8; k < 11 && e[k] != ' '; k++)
                        nm[n++] = e[k];
                }
                nm[n] = '\0';
            }
            lfn_ok = false;
            if (!strcasecmp(nm, name) && !!(e[11] & 0x10) == dir)
            {
                *first = qvus_le16(e + 26) |
                         (v->type == 32 ? qvus_le16(e + 20) << 16 : 0);
                *size = qvus_le32(e + 28);
                return true;
            }
        }
        if (cl == 0)
            return false;
        cl = qvus_fat_next(v, cl);
        if (!cl || ++guard > (1u << 20))
            return false;
    }
}

/* The absolute 512-byte sector where /.quaver/usb-status.bin starts, on
 * the FAT volume whose boot sector is at start. buf: 512 bytes. */
static bool qvus_locate(qvus_read_fn read, unsigned char *buf, uint64_t start,
                        uint64_t *sector)
{
    struct qvus_fat v;
    uint32_t cl, size;

    v.read = read;
    v.buf = buf;
    if (!qvus_fat_open(&v, start) ||
        !qvus_dir_find(&v, 0, ".quaver", true, &cl, &size) ||
        !qvus_dir_find(&v, cl, "usb-status.bin", false, &cl, &size) ||
        size != QVUS_FILE_SIZE || cl < 2 || cl >= v.clusters + 2)
        return false;
    *sector = start + ((uint64_t)v.data + (uint64_t)(cl - 2) * v.spc) *
                      v.bps / 512;
    return true;
}

#endif /* QUAVER_USB_HOST_TEST || !SIMULATOR */

#ifndef QUAVER_USB_HOST_TEST
/* ======================================================================
 * Part 2: the file, and the sector during USB
 * ====================================================================== */

#define QVUS_DIR  "/.quaver"
#define QVUS_PATH QVUS_DIR "/usb-status.bin"
#define QVUS_STALE (30 * HZ)    /* planning/syncing without a new seq */
#define QVUS_TRANSFER (2 * HZ)  /* "Transferring" after the last write */
#define QVUS_AWAKE (30 * HZ)    /* the screen stays on after the last write */
#define QVUS_NOTE (60 * HZ)     /* a finished sync's note, before Battery Care's */

#if defined(SIMULATOR) || !defined(USB_ENABLE_STORAGE)
/* firmware/usbstack/usb_storage.c counts the host's writes; the sim fakes
 * them (/.quaver/usb-sim-transfer, see quaver_usb_screen_tick) */
volatile unsigned int quaver_usb_msc_writes;
#define QVUS_SIM_TRANSFER QVUS_DIR "/usb-sim-transfer"
/* and the host's eject: /.quaver/usb-sim-ejected (UTL-T17) */
#define QVUS_SIM_EJECTED QVUS_DIR "/usb-sim-ejected"
static bool qvus_sim_ejected;
bool quaver_usb_msc_ejected(void)
{
    return qvus_sim_ejected;
}
#endif

static unsigned char qvus_buf[QVUS_BLOCK] STORAGE_ALIGN_ATTR;
static bool qvus_located;
#ifndef SIMULATOR
static uint64_t qvus_sector;
#endif

/* Creates the block if it's missing or the wrong size; reset: zero its
 * first 512 bytes (if they aren't already). true: the file is fine. */
static bool qvus_file(bool reset)
{
    int fd;

    if (!dir_exists(QVUS_DIR))
        mkdir(QVUS_DIR);
    fd = open(QVUS_PATH, O_RDWR);
    if (fd >= 0 && ffilesize(fd) != QVUS_FILE_SIZE)
    {
        close(fd);
        remove(QVUS_PATH);
        fd = -1;
    }
    if (fd < 0)
    {
        fd = open(QVUS_PATH, O_WRONLY | O_CREAT | O_TRUNC, 0666);
        if (fd < 0)
            return false;
        memset(qvus_buf, 0, QVUS_BLOCK);
        for (int i = 0; i < QVUS_FILE_SIZE / QVUS_BLOCK; i++)
        {
            if (write(fd, qvus_buf, QVUS_BLOCK) != QVUS_BLOCK)
            {
                close(fd);
                remove(QVUS_PATH);
                return false;
            }
        }
        close(fd);
        return true;
    }
    if (reset && read(fd, qvus_buf, QVUS_BLOCK) == QVUS_BLOCK)
    {
        int i = 0;
        while (i < QVUS_BLOCK && !qvus_buf[i])
            i++;
        if (i < QVUS_BLOCK)
        {
            memset(qvus_buf, 0, QVUS_BLOCK);
            lseek(fd, 0, SEEK_SET);
            write(fd, qvus_buf, QVUS_BLOCK);
        }
    }
    close(fd);
    return true;
}

void quaver_usb_status_reset(void)
{
    qvus_file(true);
}

#ifndef SIMULATOR
static int qvus_read_card(uint64_t sector, void *buf)
{
    return storage_read_sectors(IF_MD(0,) (sector_t)sector, 1, buf);
}
#endif

/* Before USB, with the filesystem still ours: write the header with a
 * random seq, find the block's sector and check it holds that header */
static void qvus_prepare(void)
{
    unsigned char want[QVUS_BLOCK];
    uint32_t seq;
    int fd;

    qvus_located = false;
    if (!qvus_file(false))
        return;
    static uint32_t n;
    seq = ((uint32_t)current_tick * 2654435761u) ^ (++n * 0x9E3779B9u);
    qvus_header(want, seq);
    fd = open(QVUS_PATH, O_WRONLY);
    if (fd < 0)
        return;
    /* committed before the raw read: fsync writes the data and commits
     * the FAT's cached sectors (close does too) */
    if (write(fd, want, QVUS_BLOCK) != QVUS_BLOCK || fsync(fd) < 0)
    {
        close(fd);
        return;
    }
    close(fd);
#ifdef SIMULATOR
    /* the sim reads the file itself (quaver_usb_screen_tick) */
    qvus_located = true;
#else
    for (int p = 0; p < MAX_PARTITIONS_PER_DRIVE && !qvus_located; p++)
    {
        struct partinfo pi;
        uint64_t sector;
        if (!disk_partinfo(p, &pi) || !pi.size)
            continue;
        if (qvus_locate(qvus_read_card, qvus_buf, pi.start, &sector) &&
            !qvus_read_card(sector, qvus_buf) &&
            !memcmp(qvus_buf, want, QVUS_BLOCK))
        {
            qvus_located = true;
            qvus_sector = sector;
        }
    }
#endif
}

/* The block now, read straight from the card; false: no block */
static bool qvus_read_now(struct qvus *s)
{
    if (!qvus_located)
        return false;
#ifdef SIMULATOR
    int fd = open(QVUS_PATH, O_RDONLY);
    bool ok = fd >= 0 && read(fd, qvus_buf, QVUS_BLOCK) == QVUS_BLOCK;
    if (fd >= 0)
        close(fd);
    if (!ok)
        return false;
#else
    if (storage_read_sectors(IF_MD(0,) (sector_t)qvus_sector, 1, qvus_buf))
        return false;
#endif
    return qvus_parse(qvus_buf, s);
}

/* ======================================================================
 * Part 3: the screen
 * ====================================================================== */

/* what the screen shows */
static struct {
    struct qvus st;
    bool have;
    long changed;           /* tick of the last new seq or state */
    unsigned writes;        /* quaver_usb_msc_writes at the last tick */
    bool ejected;           /* the host has ejected the card (UTL-T17) */
    long wrote;             /* tick the host last wrote (0: not yet) */
    int phase;              /* the activity dots */
    struct viewport *vp;    /* the USB screen's main viewport */
    int font_head, font_small;
    int font_mid, font_big, font_unit; /* Line only (B1-T36) */
} usb;

/* --- anti-aliased shapes --------------------------------------------- */

/* lcd-color-common.c (not in a header): 4-bit alpha, 0 opaque, 15 clear */
extern void lcd_alpha_bitmap_part(const unsigned char *src, int src_x,
                                  int src_y, int stride, int x, int y,
                                  int width, int height);

#define SUB 8 /* coordinates in 1/8 px */

enum { SH_DISC, SH_RING, SH_RRECT, SH_SEG };
struct shape {
    int type;
    int x0, y0, x1, y1, r, r2; /* 1/8 px; see shape_in() */
    long ex, ey;               /* ring: end of the arc (Q10), sweep */
    int sweep;                 /* ring: 0..10000 (x100 %) */
};

static bool shape_in(const struct shape *s, int x, int y)
{
    long dx, dy;
    switch (s->type)
    {
        case SH_DISC: /* centre x0,y0, radius r */
            dx = x - s->x0;
            dy = y - s->y0;
            return dx * dx + dy * dy <= (long)s->r * s->r;
        case SH_RING: /* centre x0,y0, radii r..r2, clockwise from 12 */
        {
            dx = x - s->x0;
            dy = y - s->y0;
            long d2 = dx * dx + dy * dy;
            if (d2 < (long)s->r * s->r || d2 > (long)s->r2 * s->r2)
                return false;
            if (s->sweep >= 10000)
                return true;
            if (s->sweep <= 0)
                return false;
            /* cross(up, p) = dx; cross(p, end) = dx*ey - dy*ex */
            bool after_start = dx >= 0;
            bool before_end = dx * s->ey - dy * s->ex >= 0;
            return s->sweep <= 5000 ? (after_start && before_end)
                                    : (after_start || before_end);
        }
        case SH_RRECT: /* x0,y0 - x1,y1, corner radius r */
        {
            if (x < s->x0 || x > s->x1 || y < s->y0 || y > s->y1)
                return false;
            int cx = x < s->x0 + s->r ? s->x0 + s->r :
                     x > s->x1 - s->r ? s->x1 - s->r : x;
            int cy = y < s->y0 + s->r ? s->y0 + s->r :
                     y > s->y1 - s->r ? s->y1 - s->r : y;
            dx = x - cx;
            dy = y - cy;
            return dx * dx + dy * dy <= (long)s->r * s->r;
        }
        case SH_SEG: /* x0,y0 - x1,y1, round ends, radius r */
        {
            long vx = s->x1 - s->x0, vy = s->y1 - s->y0;
            long px = x - s->x0, py = y - s->y0;
            int64_t len2 = (int64_t)vx * vx + (int64_t)vy * vy;
            int64_t t = (int64_t)px * vx + (int64_t)py * vy; /* Q0 */
            if (t <= 0 || len2 == 0)
                t = 0;
            else if (t >= len2)
                t = 1 << 12;
            else
                t = (t << 12) / len2; /* Q12 along the segment */
            int64_t qx = px - ((vx * t) >> 12), qy = py - ((vy * t) >> 12);
            return qx * qx + qy * qy <= (int64_t)s->r * s->r;
        }
    }
    return false;
}

/* Fills the union of shapes in colour (blended over what's there), in
 * bands of rows so the alpha buffer stays small. Box in whole pixels. */
static void fill_shapes(const struct shape *sh, int n, unsigned colour,
                        int bx, int by, int bw, int bh)
{
    static unsigned char alpha[(LCD_WIDTH * 16 + 1) / 2];
    int band = sizeof(alpha) * 2 / (bw > 0 ? bw : 1);
    struct viewport *vp = usb.vp;

    if (bx < 0) { bw += bx; bx = 0; }
    if (by < 0) { bh += by; by = 0; }
    if (bx + bw > vp->width)
        bw = vp->width - bx;
    if (by + bh > vp->height)
        bh = vp->height - by;
    if (bw <= 0 || bh <= 0)
        return;
    band = sizeof(alpha) * 2 / bw;
    if (band > 16)
        band = 16;
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    for (int y0 = by; y0 < by + bh; y0 += band)
    {
        int rows = MIN(band, by + bh - y0);
        memset(alpha, 0xff, (rows * bw + 1) / 2);
        for (int j = 0; j < rows; j++)
        {
            for (int i = 0; i < bw; i++)
            {
                int cover = 0;
                for (int sy = 0; sy < 4; sy++)
                {
                    int y = (y0 + j) * SUB + sy * 2 + 1;
                    for (int sx = 0; sx < 4; sx++)
                    {
                        int x = (bx + i) * SUB + sx * 2 + 1;
                        for (int k = 0; k < n; k++)
                        {
                            if (shape_in(&sh[k], x, y))
                            {
                                cover++;
                                break;
                            }
                        }
                    }
                }
                int a = 15 - (cover * 15 + 8) / 16;
                int idx = j * bw + i;
                if (idx & 1)
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0x0f) | (a << 4);
                else
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0xf0) | a;
            }
        }
        lcd_alpha_bitmap_part(alpha, 0, 0, bw, bx, y0, bw, rows);
    }
    lcd_set_drawmode(DRMODE_SOLID);
}

static struct shape disc(int cx, int cy, int r)
{
    return (struct shape){ .type = SH_DISC, .x0 = cx, .y0 = cy, .r = r };
}

static struct shape rrect(int x0, int y0, int x1, int y1, int r)
{
    return (struct shape){ .type = SH_RRECT, .x0 = x0, .y0 = y0, .x1 = x1,
                           .y1 = y1, .r = r };
}

static struct shape seg(int x0, int y0, int x1, int y1, int r)
{
    return (struct shape){ .type = SH_SEG, .x0 = x0, .y0 = y0, .x1 = x1,
                           .y1 = y1, .r = r };
}

/* the point at a sweep (x100 %) clockwise from 12 on a circle */
static void arc_point(int cx, int cy, int r, int sweep, int *x, int *y)
{
    long c;
    unsigned long phase = (unsigned long)((uint64_t)sweep * 0xFFFFFFFFu / 10000);
    long s = fp_sincos(phase, &c);
    *x = cx + (int)(((int64_t)s * r) >> 31);
    *y = cy - (int)(((int64_t)c * r) >> 31);
}

static struct shape ring(int cx, int cy, int r_in, int r_out, int sweep)
{
    struct shape s = { .type = SH_RING, .x0 = cx, .y0 = cy, .r = r_in,
                       .r2 = r_out, .sweep = sweep };
    long c;
    unsigned long phase = (unsigned long)((uint64_t)sweep * 0xFFFFFFFFu / 10000);
    long sn = fp_sincos(phase, &c);
    s.ex = sn >> 21;  /* Q10 */
    s.ey = -(c >> 21);
    return s;
}

/* --- colours ------------------------------------------------------- */

static unsigned mix(unsigned a, unsigned b, int pct) /* pct of a */
{
    int r = (RGB_UNPACK_RED(a) * pct + RGB_UNPACK_RED(b) * (100 - pct)) / 100;
    int g = (RGB_UNPACK_GREEN(a) * pct + RGB_UNPACK_GREEN(b) * (100 - pct)) / 100;
    int bl = (RGB_UNPACK_BLUE(a) * pct + RGB_UNPACK_BLUE(b) * (100 - pct)) / 100;
    return LCD_RGBPACK(r, g, bl);
}

struct look {
    int style;          /* enum quaver_theme */
    bool dark;
    unsigned fg, bg, acc, ink, muted, track;
};

/* the theme in use, from its name: quaver-<style>-<mode>[-<accent>] */
static void get_look(struct look *l)
{
    static const char *const styles[QUAVER_THEME_COUNT] = { "line", "orbit" };
    static const char *const accents[] = QUAVER_ACCENT_NAMES;
    const char *name = global_settings.wps_file;
    int accent = 0;

    l->style = QUAVER_THEME_LINE;
    l->dark = true;
    l->fg = global_settings.fg_color;
    l->bg = global_settings.bg_color;
    if (!strncmp(name, "quaver-", 7))
    {
        const char *p = name + 7;
        for (int i = 0; i < QUAVER_THEME_COUNT; i++)
        {
            size_t n = strlen(styles[i]);
            if (!strncmp(p, styles[i], n) && p[n] == '-')
            {
                l->style = i;
                p += n + 1;
                break;
            }
        }
        l->dark = !strncmp(p, "dark", 4);
        p = strchr(p, '-');
        for (int i = 1; p && i < QUAVER_ACCENT_COUNT; i++)
            if (!strcmp(p + 1, accents[i]))
                accent = i;
    }
    l->acc = quaver_usb_accent[l->style][l->dark][accent][0];
    l->ink = quaver_usb_accent[l->style][l->dark][accent][1];
    l->muted = mix(l->fg, l->bg, 58);
    l->track = mix(l->fg, l->bg, 18);
}

/* --- text ---------------------------------------------------------- */

#define FONT_HEAD_LINE  FONT_DIR "/23-Inter-SemiBold.fnt"
#define FONT_SMALL      FONT_DIR "/15-Inter.fnt"
/* Line (B1-T36): Now Playing's artist, big time and length fonts. The Line
 * skins have them loaded already, so font_load() only counts them again */
#define FONT_MID_LINE   FONT_DIR "/17-Inter.fnt"
#define FONT_BIG_LINE   FONT_DIR "/64-Inter-SemiBold-Digits.fnt"
#define FONT_UNIT_LINE  FONT_DIR "/25-Inter-SemiBold.fnt"

/* While USB runs the font files are closed, so only cached glyphs draw:
 * cache the ones the screen is likely to need while they can load */
static const char glyphs_text[] =
    " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`"
    "abcdefghijklmnopqrstuvwxyz{|}~"
    "–—…‘’“”·•"
    "àáâäãåæçèéêëìíîïñòóôöõøùúûüýÿßÀÁÂÄÅÆÇÈÉÊËÌÍÎÏÑÒÓÔÖØÙÚÛÜ";

static void cache_glyphs(const char *s, int font)
{
    font_getstringsize(s, NULL, NULL, font);
}

static int text_w(const char *s, int font)
{
    int w = 0;
    font_getstringsize(s, &w, NULL, font);
    return w;
}

static int font_h(int font)
{
    return font_get(font)->height;
}

enum { AL_LEFT, AL_CENTRE, AL_RIGHT };

/* Draws s in at most maxw pixels (cut with "…"); returns its width */
static int put_fit(int x, int y, int maxw, int align, const char *s,
                   int font, unsigned colour)
{
    char buf[QVUS_TEXT * 2 + 8];
    int w;

    strmemccpy(buf, s, sizeof(buf));
    w = text_w(buf, font);
    if (w > maxw)
    {
        size_t n = strlen(buf);
        do {
            while (n > 0 && (buf[n - 1] & 0xC0) == 0x80)
                n--;
            if (n > 0)
                n--;
            while (n > 0 && buf[n - 1] == ' ')
                n--;
            strcpy(buf + n, "…");
            w = text_w(buf, font);
        } while (w > maxw && n > 0);
    }
    if (align == AL_CENTRE)
        x -= w / 2;
    else if (align == AL_RIGHT)
        x -= w;
    usb.vp->font = font;
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    lcd_putsxy(x, y, buf);
    lcd_set_drawmode(DRMODE_SOLID);
    return w;
}

/* Up to lines lines, broken at spaces (the last one cut with "…");
 * returns the lines drawn */
static int put_wrap(int x, int y, int maxw, int align, const char *s,
                    int font, unsigned colour, int lines)
{
    char part[QVUS_TEXT + 1];
    int n = 0;

    while (*s && n < lines)
    {
        const char *cut = NULL;
        if (n < lines - 1 && text_w(s, font) > maxw)
        {
            for (const char *p = strchr(s, ' '); p; p = strchr(p + 1, ' '))
            {
                size_t len = p - s;
                if (len >= sizeof(part))
                    break;
                memcpy(part, s, len);
                part[len] = '\0';
                if (text_w(part, font) > maxw)
                    break;
                cut = p;
            }
        }
        if (!cut)
        {
            put_fit(x, y, maxw, align, s, font, colour);
            return n + 1;
        }
        memcpy(part, s, cut - s);
        part[cut - s] = '\0';
        put_fit(x, y, maxw, align, part, font, colour);
        y += font_h(font) + 2;
        s = cut + 1;
        n++;
    }
    return n;
}

/* --- what to show -------------------------------------------------- */

#define S(id) ((const char *)str(id))

enum glyph { GL_PLUG, GL_PAUSE, GL_CHECK, GL_ALERT };

struct view {
    int state;              /* shown: stale planning/syncing shows NONE */
    bool transferring;
    const char *head;
    const char *sub;        /* may wrap to two lines (errors) */
    char line3[64];         /* files, or the companion's note */
    char pct[8];            /* "40%", or "" for no bar */
    int bar;                /* x100 %, -1: no bar */
    bool bar_muted;         /* paused */
    enum glyph glyph;
};

static void get_sync_view(struct view *v)
{
    const struct qvus *s = &usb.st;

    memset(v, 0, sizeof(*v));
    v->state = usb.have ? s->state : QVUS_NONE;
    if ((v->state == QVUS_PLANNING || v->state == QVUS_SYNCING) &&
        TIME_AFTER(current_tick, usb.changed + QVUS_STALE))
        v->state = QVUS_NONE;
    v->bar = -1;
    v->glyph = GL_PLUG;
    if (s->kind == QVUS_FIRMWARE && v->state != QVUS_NONE &&
        v->state != QVUS_PAUSED)
    {
        /* B1-T53: a firmware install, the sync's look: its step under
         * the heading, and its bar from 0% */
        switch (v->state)
        {
            case QVUS_DONE:
                v->head = S(LANG_QUAVER_USB_FIRMWARE_DONE);
                v->sub = usb.ejected ? S(LANG_QUAVER_USB_UNPLUG) :
                                       S(LANG_QUAVER_USB_SAFE);
                strmemccpy(v->line3, s->message, sizeof(v->line3));
                v->bar = 10000;
                v->glyph = GL_CHECK;
                break;
            case QVUS_ERROR:
                v->head = S(LANG_QUAVER_USB_FIRMWARE_ERROR);
                v->sub = s->message[0] ? s->message : s->title;
                v->glyph = GL_ALERT;
                break;
            default:
                v->head = S(LANG_QUAVER_USB_FIRMWARE);
                v->sub = qvus_firmware_step(s);
                if (!v->sub[0])
                    v->sub = S(LANG_QUAVER_USB_PLANNING);
                v->bar = s->percent;
                break;
        }
        if (v->bar >= 0)
            snprintf(v->pct, sizeof(v->pct), "%d%%", v->bar / 100);
        return;
    }
    switch (v->state)
    {
        case QVUS_PLANNING:
        case QVUS_SYNCING:
            v->head = S(LANG_QUAVER_USB_SYNCING);
            v->sub = s->title[0] ? s->title : s->message[0] ? s->message :
                     S(LANG_QUAVER_USB_PLANNING);
            if (s->files_total)
                snprintf(v->line3, sizeof(v->line3), S(LANG_QUAVER_USB_FILES),
                         (unsigned long)s->files_done,
                         (unsigned long)s->files_total);
            if (v->state == QVUS_SYNCING || s->percent > 0)
                v->bar = s->percent;
            break;
        case QVUS_PAUSED:
            v->head = S(LANG_QUAVER_USB_PAUSED);
            v->sub = s->message[0] ? s->message : s->title;
            if (s->files_total)
                snprintf(v->line3, sizeof(v->line3), S(LANG_QUAVER_USB_FILES),
                         (unsigned long)s->files_done,
                         (unsigned long)s->files_total);
            v->bar = s->percent;
            v->bar_muted = true;
            v->glyph = GL_PAUSE;
            break;
        case QVUS_DONE:
            v->head = S(LANG_QUAVER_USB_DONE);
            /* the companion ejects the card when it's done (by default);
             * until the host has, unplugging risks the card (UTL-T17) */
            v->sub = usb.ejected ? S(LANG_QUAVER_USB_UNPLUG) :
                                   S(LANG_QUAVER_USB_SAFE);
            strmemccpy(v->line3, s->message, sizeof(v->line3));
            v->bar = 10000;
            v->glyph = GL_CHECK;
            break;
        case QVUS_HELD:
        {
            static char held[64]; /* the view points to it */
            char at[6];
            qvus_briefing_at(s, at);
            if (at[0])
                snprintf(held, sizeof(held), S(LANG_QUAVER_USB_BRIEFING), at);
            v->head = S(LANG_QUAVER_USB_HELD);
            v->sub = at[0] ? held : S(LANG_QUAVER_USB_UNPLUG);
            v->state = QVUS_DONE; /* drawn as a finished sync */
            v->bar = 10000;
            v->glyph = GL_CHECK;
            break;
        }
        case QVUS_ERROR:
            v->head = S(LANG_QUAVER_USB_ERROR);
            v->sub = s->message[0] ? s->message : s->title;
            v->glyph = GL_ALERT;
            break;
        default:
            v->state = QVUS_NONE;
            if (usb.ejected)
            {
                /* ejected without a sync result (a Finder eject) */
                v->head = S(LANG_QUAVER_USB_EJECTED);
                v->sub = S(LANG_QUAVER_USB_UNPLUG);
                break;
            }
            v->head = S(LANG_QUAVER_USB_CONNECTED);
            v->transferring = usb.wrote &&
                TIME_BEFORE(current_tick, usb.wrote + QVUS_TRANSFER);
            v->sub = v->transferring ? S(LANG_QUAVER_USB_TRANSFERRING) :
                                       S(LANG_QUAVER_USB_PLUGGED);
            break;
    }
    if (v->bar >= 0)
        snprintf(v->pct, sizeof(v->pct), "%d%%", v->bar / 100);
}

/* DB-T09: under what the sync says, that Battery Care is holding the
 * charge: when nothing is going on, once a finished sync's own note has had
 * a minute. A held card (DB-T07) has no note */
static void get_view(struct view *v)
{
    int limit = quaver_battery_holding();

    get_sync_view(v);
    if (limit && !v->transferring &&
        (v->state == QVUS_NONE ||
         (v->state == QVUS_DONE && !v->line3[0]) ||
         (v->state == QVUS_DONE &&
          TIME_AFTER(current_tick, usb.changed + QVUS_NOTE))))
    {
        /* Orbit's circle is too narrow for all of it: "holding at 80%" */
        const char *fmt = S(LANG_QUAVER_BATTERY_HOLDING);
        const char *rest = strstr(fmt, ": ");
        if (global_settings.quaver_theme == QUAVER_THEME_ORBIT && rest)
            fmt = rest + 2;
        snprintf(v->line3, sizeof(v->line3), fmt, limit);
    }
}

/* --- drawing ------------------------------------------------------- */

/* The glyph in a box of size sz (px) centred on cx, cy (px), in colour,
 * with cut-outs in hole (the colour under it) */
static void draw_glyph(enum glyph g, int cx, int cy, int sz, unsigned colour,
                       unsigned hole)
{
    struct shape sh[4];
    int c = cx * SUB + SUB / 2, m = cy * SUB + SUB / 2, u = sz * SUB;
    int box = sz * 5 / 4; /* the cable runs on past the glyph */
#define U(f) ((int)((f) * u))

    switch (g)
    {
        case GL_PLUG:
            /* a USB-C plug from the side: the cable in from the left, the
             * moulded grip, the pill-shaped metal shell with its opening */
            sh[0] = seg(c - U(0.60), m, c - U(0.26), m, U(0.055));
            sh[1] = rrect(c - U(0.30), m - U(0.15), c + U(0.05), m + U(0.15), U(0.07));
            sh[2] = rrect(c + U(0.02), m - U(0.095), c + U(0.38), m + U(0.095), U(0.095));
            fill_shapes(sh, 3, colour, cx - box / 2, cy - box / 2, box, box);
            sh[0] = rrect(c + U(0.09), m - U(0.035), c + U(0.31), m + U(0.035), U(0.035));
            fill_shapes(sh, 1, hole, cx - box / 2, cy - box / 2, box, box);
            break;
        case GL_PAUSE:
            sh[0] = seg(c - U(0.12), m - U(0.18), c - U(0.12), m + U(0.18), U(0.07));
            sh[1] = seg(c + U(0.12), m - U(0.18), c + U(0.12), m + U(0.18), U(0.07));
            fill_shapes(sh, 2, colour, cx - box / 2, cy - box / 2, box, box);
            break;
        case GL_CHECK:
            sh[0] = seg(c - U(0.24), m + U(0.01), c - U(0.07), m + U(0.18), U(0.065));
            sh[1] = seg(c - U(0.07), m + U(0.18), c + U(0.25), m - U(0.16), U(0.065));
            fill_shapes(sh, 2, colour, cx - box / 2, cy - box / 2, box, box);
            break;
        case GL_ALERT:
            sh[0] = seg(c, m - U(0.24), c, m + U(0.05), U(0.07));
            sh[1] = disc(c, m + U(0.22), U(0.08));
            fill_shapes(sh, 2, colour, cx - box / 2, cy - box / 2, box, box);
            break;
    }
#undef U
}

/* three dots, one lit, after "Transferring" */
static void draw_dots(int x, int y, const struct look *l)
{
    for (int i = 0; i < 3; i++)
    {
        struct shape d = disc((x + i * 9) * SUB + SUB / 2, y * SUB + SUB / 2,
                              (int)(2.5 * SUB));
        fill_shapes(&d, 1, i == usb.phase % 3 ? l->acc : l->track,
                    x + i * 9 - 4, y - 4, 9, 9);
    }
}

/* Line's progress, as on its Now Playing: 20 rounded segments at y (px),
 * filled to bar (x100 %); the segment it ends in fills partly, as the
 * skin's %pb(...,image,...) does */
static void draw_segs(int y, int bar, unsigned fill, unsigned empty)
{
    const int pitch = QUAVER_LINE_SEG_W + QUAVER_LINE_SEG_GAP;
    const int w = QUAVER_LINE_SEGS * pitch - QUAVER_LINE_SEG_GAP;
    int fx = QUAVER_LINE_SEG_X + (int)((int64_t)w * bar / 10000);

    for (int i = 0; i < QUAVER_LINE_SEGS; i++)
    {
        int x = QUAVER_LINE_SEG_X + i * pitch;
        struct shape sh = rrect(x * SUB, y * SUB, (x + QUAVER_LINE_SEG_W) * SUB,
                                (y + QUAVER_LINE_SEG_H) * SUB,
                                SUB * QUAVER_LINE_SEG_R_X2 / 2);
        int on = bar <= 0 ? 0 : MIN(fx - x, QUAVER_LINE_SEG_W);
        if (on < QUAVER_LINE_SEG_W)
            fill_shapes(&sh, 1, empty, x, y, QUAVER_LINE_SEG_W, QUAVER_LINE_SEG_H);
        if (on > 0)
            fill_shapes(&sh, 1, fill, x, y, on, QUAVER_LINE_SEG_H);
    }
}

/* Line (B1-T36): laid out like Line's Now Playing (screen y, the
 * viewport starts under the status bar): the 78 px art (rounded, radius
 * 7) at 16, 34; the heading, the line under it and the files at x 106 in
 * Now Playing's title, artist and album fonts; while a sync runs, the
 * percentage in the big time's digits at y 116 and the segments at 192 */
static void draw_line(const struct view *v, const struct look *l, int W, int H)
{
    const int m = 16, art = 78, top = usb.vp->y;
    const int ay = 34 - top, tx = m + art + 12, tw = W - tx - m;
    unsigned sec = QUAVER_LINE_SECONDARY(l->dark);
    unsigned div = QUAVER_LINE_DIVIDER(l->dark);
    int mh = font_h(usb.font_mid) + 2;
    struct shape sq = rrect(m * SUB, ay * SUB, (m + art) * SUB, (ay + art) * SUB,
                            7 * SUB);
    bool big = v->bar >= 0 && v->state != QVUS_DONE;
    int y;
    (void)H;

    fill_shapes(&sq, 1, l->acc, m, ay, art, art);
    draw_glyph(v->glyph, m + art / 2, ay + art / 2, art * 3 / 4, l->ink, l->acc);

    put_fit(tx, ay, tw, AL_LEFT, v->head, usb.font_head, l->fg);
    y = 64 - top;
    if (v->sub && v->sub[0])
    {
        int n = 1;
        if (v->state == QVUS_ERROR || (v->state == QVUS_DONE) ||
            (v->state == QVUS_PAUSED && !big))
            n = put_wrap(tx, y, tw, AL_LEFT, v->sub, usb.font_mid, sec,
                         v->state == QVUS_ERROR ? 3 : 2);
        else
        {
            int w = put_fit(tx, y, tw - (v->transferring ? 34 : 0), AL_LEFT,
                            v->sub, usb.font_mid, sec);
            if (v->transferring)
                draw_dots(tx + w + 8, y + mh / 2, l);
        }
        y += 22 + (n - 1) * mh; /* Now Playing: artist 64, album 86 */
    }
    if (v->line3[0])
        put_fit(tx, y, tw, AL_LEFT, v->line3, usb.font_small, sec);

    if (v->bar >= 0)
    {
        if (big)
        {
            char num[8];
            snprintf(num, sizeof(num), "%d", v->bar / 100);
            int by = 116 - top;
            int w = put_fit(m, by, 200, AL_LEFT, num, usb.font_big, l->fg);
            /* on the digits' baseline, as "/ 4:19" after the time */
            put_fit(m + w + 6, by + font_get(usb.font_big)->ascent -
                    font_get(usb.font_unit)->ascent, 60, AL_LEFT, "%",
                    usb.font_unit, sec);
        }
        draw_segs(192 - top, v->bar, v->bar_muted ? sec : l->acc, div);
    }
}

/* the width of a circle of radius r at dy from its centre */
static int chord(int r, int dy)
{
    int d2 = r * r - dy * dy;
    int w = 0;
    if (d2 <= 0)
        return 0;
    while ((w + 1) * (w + 1) <= d2)
        w++;
    return 2 * w;
}

static void draw_orbit(const struct view *v, const struct look *l, int W, int H)
{
    int cx = W / 2, cy = H / 2;
    int r = MIN(W, H) / 2 - 8, t = 5;
    int rc = r - t / 2; /* the track's centre line */
    int C = cx * SUB + SUB / 2, M = cy * SUB + SUB / 2;
    int hh = font_h(usb.font_head);
    int tile = 56;
    bool wrapped = false;
    struct shape s[3];
    int y;

    s[0] = ring(C, M, (r - t) * SUB, r * SUB, 10000);
    fill_shapes(s, 1, l->track, cx - r - 1, cy - r - 1, 2 * r + 3, 2 * r + 3);
    if (v->bar > 0)
    {
        int ex, ey;
        unsigned colour = v->bar_muted ? l->muted : l->acc;
        s[0] = ring(C, M, (r - t) * SUB, r * SUB, v->bar);
        s[1] = disc(C, M - rc * SUB, t * SUB / 2);
        arc_point(C, M, rc * SUB, v->bar, &ex, &ey);
        s[2] = disc(ex, ey, t * SUB / 2);
        fill_shapes(s, 3, colour, cx - r - 1, cy - r - 1, 2 * r + 3, 2 * r + 3);
        if (v->bar < 10000)
        {
            s[0] = disc(ex, ey, 7 * SUB);
            fill_shapes(s, 1, l->fg, ex / SUB - 8, ey / SUB - 8, 17, 17);
        }
    }

    /* Sync complete's eject line wraps (UTL-T15): up a little, so the line
     * under it is where the circle is wider ("Safe to unplug" fits) */
    y = cy - 80 - (v->state == QVUS_DONE &&
                   v->sub == S(LANG_QUAVER_USB_SAFE) ? 9 : 0);
    s[0] = rrect((cx - tile / 2) * SUB, y * SUB, (cx + tile / 2) * SUB,
                 (y + tile) * SUB, 12 * SUB);
    fill_shapes(s, 1, mix(l->acc, l->bg, 20), cx - tile / 2, y, tile, tile);
    draw_glyph(v->glyph, cx, y + tile / 2, tile - 8, l->acc, mix(l->acc, l->bg, 20));

    y += tile + 10;
    put_fit(cx, y, chord(r - t, y + hh / 2 - cy) - 24, AL_CENTRE, v->head,
            usb.font_head, l->fg);
    y += hh + 4;
    if (v->sub && v->sub[0])
    {
        int sh = font_h(usb.font_small);
        int w = chord(r - t, y + 2 * sh - cy) - 32;
        if (v->state == QVUS_ERROR || v->state == QVUS_PAUSED ||
            v->state == QVUS_DONE)
        {
            int n = put_wrap(cx, y, w, AL_CENTRE, v->sub, usb.font_small,
                             l->muted, v->state == QVUS_ERROR ? 3 : 2);
            y += n * (sh + 2);
            wrapped = n > 1;
        }
        else
        {
            int tw2 = put_fit(cx - (v->transferring ? 17 : 0), y,
                              w - (v->transferring ? 34 : 0), AL_CENTRE,
                              v->sub, usb.font_small, l->muted);
            if (v->transferring)
                draw_dots(cx - 17 + tw2 / 2 + 8, y + sh / 2 + 1, l);
            y += sh + 2;
        }
    }
    if (v->line3[0] || v->pct[0])
    {
        char line[80];
        int sh = font_h(usb.font_small);
        /* the ring shows the progress too: the % goes when space is short */
        if (v->line3[0] && v->pct[0] && v->state != QVUS_DONE && !wrapped)
            snprintf(line, sizeof(line), "%s · %s", v->line3, v->pct);
        else
            strmemccpy(line, v->line3[0] ? v->line3 : v->pct, sizeof(line));
        put_fit(cx, y + 4, chord(r - t, y + 4 + sh - cy) - 32, AL_CENTRE, line,
                usb.font_small, l->fg);
    }
}

static bool str_same(const char *a, const char *b)
{
    return (!a || !b) ? a == b : !strcmp(a, b);
}

/* true: the screen would look the same (the dots move while transferring) */
static bool view_same(const struct view *a, const struct view *b)
{
    return a->state == b->state && a->transferring == b->transferring &&
           !a->transferring && a->bar == b->bar &&
           a->bar_muted == b->bar_muted && a->glyph == b->glyph &&
           str_same(a->head, b->head) && str_same(a->sub, b->sub) &&
           !strcmp(a->line3, b->line3) && !strcmp(a->pct, b->pct);
}

/* the view last drawn, with its text (sub points into the block) */
static struct view shown;
static char shown_sub[QVUS_TEXT + 1];

static void draw(void)
{
    struct viewport *vp = usb.vp, *last;
    struct look l;
    struct view v;
    int font;

    if (!vp)
        return;
    font = vp->font;
    get_look(&l);
    get_view(&v);
    shown = v;
    if (v.sub)
    {
        strmemccpy(shown_sub, v.sub, sizeof(shown_sub));
        shown.sub = shown_sub;
    }
    last = lcd_set_viewport(vp);
    lcd_set_background(l.bg);
    lcd_clear_viewport();
    switch (l.style)
    {
        case QUAVER_THEME_ORBIT:
            draw_orbit(&v, &l, vp->width, vp->height);
            break;
        default:
            draw_line(&v, &l, vp->width, vp->height);
            break;
    }
    vp->font = font;
    lcd_set_foreground(l.fg);
    lcd_update_viewport();
    lcd_set_viewport(last);
}

/* --- the backlight (UTL-T27) ---------------------------------------- */

/* true: something is happening, so the screen stays on (backlight_on()
 * from each tick; no setting changes). A sync that is planning, syncing
 * or paused, until its block goes stale (the companion rewrites it at
 * least every 10 s, paused too, so a companion that died stops it), or
 * host writes without one (a firmware install, a Finder copy) until
 * QVUS_AWAKE after the last. Not once the host has ejected the card or
 * the sync is done or failed: the normal backlight timeout applies */
static bool usb_awake(void)
{
    int state = usb.have ? usb.st.state : QVUS_NONE;

    if (usb.ejected || state == QVUS_DONE || state == QVUS_ERROR ||
        state == QVUS_HELD)
        return false;
    if ((state == QVUS_PLANNING || state == QVUS_SYNCING ||
         state == QVUS_PAUSED) &&
        TIME_BEFORE(current_tick, usb.changed + QVUS_STALE))
        return true;
    return usb.wrote && TIME_BEFORE(current_tick, usb.wrote + QVUS_AWAKE);
}

/* --- the screen's life --------------------------------------------- */

#ifdef SIMULATOR
static volatile long usb_test_entered;  /* B-T22's test, below */
#endif

void quaver_usb_screen_enter(bool early_usb)
{
    memset(&usb.st, 0, sizeof(usb.st));
    usb.have = false;
    usb.changed = current_tick;
    usb.writes = quaver_usb_msc_writes;
    usb.wrote = 0;
    usb.ejected = false; /* a new connection: not ejected yet */
    usb.phase = 0;
    usb.vp = NULL;
    usb.font_head = usb.font_small = FONT_UI;
    usb.font_mid = usb.font_big = usb.font_unit = FONT_UI;
    qvus_located = false;
    if (early_usb) /* no filesystem: "Connected" only */
        return;

    /* USA-T12: the companion keeps the player's newer settings by
     * comparing them with what it last saw, so they must be on the card
     * before the computer mounts it. A change made in a menu is written
     * at the next storage idle, which system_flush() has just forced, but
     * volume, pitch and speed (.resume.cfg) only every 15 minutes unless a
     * settings save is due. Ask for one and write it now: config.cfg only
     * if a setting changed, .resume.cfg always. */
    settings_save();
    call_storage_idle_notifys(true);

    qvus_prepare();

    int f = font_load(FONT_HEAD_LINE);
    if (f >= 0)
        usb.font_head = f;
    f = font_load(FONT_SMALL);
    if (f >= 0)
        usb.font_small = f;
    for (int i = LANG_QUAVER_USB_CONNECTED; i <= LANG_QUAVER_USB_ERROR; i++)
        cache_glyphs(S(i), usb.font_head);
    for (int i = LANG_QUAVER_USB_EJECTED; i <= LANG_QUAVER_USB_UNPLUG; i++)
        cache_glyphs(S(i), usb.font_head);
    /* B1-T53: the card is the computer's while the screen shows, so every
     * heading's glyphs are loaded now */
    for (int i = LANG_QUAVER_USB_FIRMWARE; i <= LANG_QUAVER_USB_FIRMWARE_ERROR; i++)
        cache_glyphs(S(i), usb.font_head);
    cache_glyphs(S(LANG_QUAVER_USB_HELD), usb.font_head);
    cache_glyphs(glyphs_text, FONT_UI);
    cache_glyphs(glyphs_text, usb.font_small);

    struct look l;
    get_look(&l);
    if (l.style == QUAVER_THEME_LINE)
    {
        f = font_load(FONT_MID_LINE);
        if (f >= 0)
            usb.font_mid = f;
        f = font_load(FONT_BIG_LINE);
        if (f >= 0)
            usb.font_big = f;
        f = font_load(FONT_UNIT_LINE);
        if (f >= 0)
            usb.font_unit = f;
        cache_glyphs(glyphs_text, usb.font_mid);
        cache_glyphs("0123456789", usb.font_big);
        cache_glyphs("%", usb.font_unit);
    }
#ifdef SIMULATOR
    usb_test_entered = current_tick;    /* B-T22: the UI's ack is next */
#endif
}

void quaver_usb_screen_draw(struct viewport *vp)
{
    /* everything under the status bar: a theme's UI viewport may leave
     * room for things the USB screen doesn't show */
    static struct viewport full;
    full = *vp;
    full.x = 0;
    full.width = LCD_WIDTH;
    full.height = LCD_HEIGHT - full.y;
    usb.vp = &full;
    draw();
}

void quaver_usb_screen_tick(void)
{
    struct qvus s;

#ifdef QVUS_SIM_TRANSFER
#ifdef SIMULATOR
    if (file_exists(QVUS_SIM_TRANSFER))
        quaver_usb_msc_writes++;
    qvus_sim_ejected = file_exists(QVUS_SIM_EJECTED);
#endif
#endif
    usb.ejected = quaver_usb_msc_ejected();
    if (quaver_usb_msc_writes != usb.writes)
    {
        usb.writes = quaver_usb_msc_writes;
        usb.wrote = current_tick;
    }
    if (qvus_read_now(&s))
    {
        if (!usb.have || s.seq != usb.st.seq || s.state != usb.st.state)
        {
            usb.changed = current_tick;
            quaver_battery_next_briefing(s.next_briefing); /* DB-T09 */
        }
        usb.st = s;
        usb.have = true;
    }
    else
        usb.have = false;
    if (usb_awake())
        backlight_on();
    usb.phase++;
    if (usb.vp)
    {
        struct view v;
        get_view(&v);
        if (view_same(&v, &shown))
            return;
    }
    draw();
}

void quaver_usb_screen_leave(bool early_usb)
{
    usb.vp = NULL;
    if (usb.font_head != FONT_UI)
        font_unload(usb.font_head);
    if (usb.font_small != FONT_UI)
        font_unload(usb.font_small);
    if (usb.font_mid != FONT_UI)
        font_unload(usb.font_mid);
    if (usb.font_big != FONT_UI)
        font_unload(usb.font_big);
    if (usb.font_unit != FONT_UI)
        font_unload(usb.font_unit);
    usb.font_head = usb.font_small = FONT_UI;
    usb.font_mid = usb.font_big = usb.font_unit = FONT_UI;
    if (!early_usb)
        quaver_usb_status_reset();
}
#endif /* !QUAVER_USB_HOST_TEST */

/* B-T22: see quaver.h */
void quaver_usb_ack_left(struct event_queue *q)
{
    struct queue_event ev;
    while (!queue_empty(q))
    {
        queue_wait_w_tmo(q, &ev, 0);
        if (ev.id == SYS_USB_CONNECTED)
            usb_acknowledge(SYS_USB_CONNECTED_ACK, ev.data);
    }
}

/* --- B-T22: the USB connect's test (the simulator) ----------------------
 *
 * Nothing may hold up USB's connect: every thread in its broadcast list
 * acknowledges, the UI last (after Bluetooth's suspend and this screen's
 * set-up), and only then is the card the computer's. With
 * /.quaver/usb-test.txt the simulator plugs and unplugs USB itself (as its
 * USB key does), in these conditions, one per line:
 *
 *   cycles <n>          plug and unplug n times (20)
 *   plugged <s>         seconds plugged in (4), then
 *   unplugged <s>       seconds out (3)
 *   bt                  Bluetooth on (its setting, as Settings turns it
 *                       on); without it, Bluetooth is turned off first
 *   headset             and connected to the fake headphones before each
 *                       plug (QUAVER_BT_SIM_STACK)
 *   mix <a>|<b>|...     a mix of those /Sounds files plays first
 *
 * For each plug, the time to this screen's set-up (the UI's ack is the
 * next thing) goes to /.quaver/usb-test.out, and a "quaver usb test: plug
 * <n>" line to the sim's output, beside its own "Waiting for <n> acks" and
 * "All threads have acknowledged the connect": run it with stdout
 * timestamped to see the time to every ack. A plug the UI didn't
 * acknowledge within 30 s is a failure. */
#ifdef SIMULATOR
#include "debug.h"
#include "misc.h"
void sim_trigger_usb(bool inserted);

#define USB_TEST_FILE   "/.quaver/usb-test.txt"
#define USB_TEST_OUT    "/.quaver/usb-test.out"

static struct {
    int cycles, plugged, unplugged;
    bool bt, headset;
    struct quaver_mix mix;
} usb_test = { .cycles = 20, .plugged = 4, .unplugged = 3 };
static long usb_test_stack[DEFAULT_STACK_SIZE * 2 / sizeof(long)];

static void usb_test_line(const char *fmt, ...)
{
    char line[160];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(line, sizeof(line), fmt, ap);
    va_end(ap);
    DEBUGF("quaver usb test: %s", line);
    int fd = open(USB_TEST_OUT, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0)
    {
        write(fd, line, strlen(line));
        close(fd);
    }
}

#ifdef QUAVER_BLUETOOTH
/* Bluetooth on, up to 30 s */
static bool usb_test_bt_on(void)
{
    for (int i = 0; i < 300; i++)
    {
        if (quaver_bt_power_state() == QUAVER_BT_ON)
            return true;
        sleep(HZ / 10);
    }
    return false;
}
#endif

static void usb_test_thread(void)
{
    sleep(5 * HZ);                      /* the UI up */
    usb_test_line("%d cycles, %d s in, %d s out;%s%s%s\n", usb_test.cycles,
                  usb_test.plugged, usb_test.unplugged,
                  usb_test.bt ? " bluetooth" : "",
                  usb_test.headset ? " headphones" : "",
                  usb_test.mix.count ? " a mix" : "");
#ifdef QUAVER_BLUETOOTH
    /* as asked, either way: the setting is saved, so a run before may
     * have left it on */
    quaver_bt_power(usb_test.bt);
    for (int i = 0; i < 300 && !usb_test.bt &&
                    quaver_bt_power_state() != QUAVER_BT_OFF; i++)
        sleep(HZ / 10);
#endif
    if (usb_test.mix.count && !quaver_mix_play(&usb_test.mix))
        usb_test_line("the mix didn't start\n");

    int failed = 0;
    long worst = 0, sum = 0;
    for (int n = 1; n <= usb_test.cycles; n++)
    {
        const char *as = "";
#ifdef QUAVER_BLUETOOTH
        if (usb_test.bt)
        {
            as = " (bluetooth on)";
            if (!usb_test_bt_on())
                as = " (bluetooth didn't turn on)";
#ifdef QUAVER_BT_SIM_STACK
            else if (usb_test.headset)
                as = quaver_bt_test_headset() ? " (headphones connected)"
                                              : " (headphones didn't connect)";
#endif
        }
#endif
        usb_test_entered = 0;
        long t0 = current_tick;
        DEBUGF("quaver usb test: plug %d\n", n);
        sim_trigger_usb(true);
        while (!usb_test_entered && current_tick - t0 < 30 * HZ)
            sleep(1);
        long ms = (usb_test_entered ? usb_test_entered - t0 : -1) * 1000 / HZ;
        if (usb_test_entered)
        {
            sum += ms;
            if (ms > worst)
                worst = ms;
            usb_test_line("plug %d: the UI acknowledges after %ld ms%s\n",
                          n, ms, as);
        }
        else
        {
            failed++;
            usb_test_line("plug %d: FAIL, no ack from the UI in 30 s%s\n",
                          n, as);
        }
        sleep(usb_test.plugged * HZ);
        DEBUGF("quaver usb test: unplug %d\n", n);
        sim_trigger_usb(false);
        sleep(usb_test.unplugged * HZ);
    }
    int ok = usb_test.cycles - failed;
    usb_test_line("== %d of %d acknowledged, mean %ld ms, worst %ld ms\n", ok,
                  usb_test.cycles, ok ? sum / ok : 0, worst);
    /* returns, not thread_exit(): the sim frees a thread only on return */
}

void quaver_usb_test_init(void)
{
    int fd = open(USB_TEST_FILE, O_RDONLY);
    if (fd < 0)
        return;
    char line[160];
    while (read_line(fd, line, sizeof(line)) > 0)
    {
        if (!strncmp(line, "cycles ", 7))
            usb_test.cycles = atoi(line + 7);
        else if (!strncmp(line, "plugged ", 8))
            usb_test.plugged = atoi(line + 8);
        else if (!strncmp(line, "unplugged ", 10))
            usb_test.unplugged = atoi(line + 10);
        else if (!strcmp(line, "bt"))
            usb_test.bt = true;
        else if (!strcmp(line, "headset"))
            usb_test.bt = usb_test.headset = true;
        else if (!strncmp(line, "mix ", 4))
        {
            char *p = line + 4;
            strcpy(usb_test.mix.name, "USB test");
            while (*p && usb_test.mix.count < QUAVER_MIX_MAX_LAYERS)
            {
                char *bar = strchr(p, '|');
                if (bar)
                    *bar = '\0';
                struct quaver_mix_layer *l =
                    &usb_test.mix.layer[usb_test.mix.count++];
                strmemccpy(l->file, p, sizeof(l->file));
                l->level = 100;
                if (!bar)
                    break;
                p = bar + 1;
            }
        }
    }
    close(fd);
    remove(USB_TEST_OUT);
    create_thread(usb_test_thread, usb_test_stack, sizeof(usb_test_stack), 0,
                  "quaver usb test" IF_PRIO(, PRIORITY_BACKGROUND)
                  IF_COP(, CPU));
}
#endif /* SIMULATOR */

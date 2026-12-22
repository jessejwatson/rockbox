/* Quaver (B-T07): a debug log of every HCI packet, in btsnoop format
 * (Wireshark opens it), for diagnosing a reconnect on the user's player.
 *
 * Only when /.rockbox/bluetooth/debug exists: then each time Bluetooth
 * turns on, /.rockbox/bluetooth/hci.btsnoop starts again (the last one
 * kept as hci-old.btsnoop), up to 8 MB. Packets are taken from the HCI
 * transport's trace (bt_hci_set_trace(), firmware/export/bt_hci_transport.h)
 * into a ring buffer allocated while it runs, and written out by the
 * Bluetooth thread (quaver_bt_snoop_flush()), never in the RX thread.
 *
 * Secrets never reach the file: link keys and PINs (Link Key Request
 * Reply, PIN Code Request Reply, Write Stored Link Key, Link Key
 * Notification, Return Link Keys) are zeroed in the copy that's logged.
 *
 * btsnoop: "btsnoop\0", version 1, datalink 1002 (HCI UART, H4: each
 * packet with its type byte), then records: original length, included
 * length, flags (bit 0: received, bit 1: command or event), drops, and the
 * time in microseconds since 0000-01-01, all big-endian.
 */

#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>

#ifdef QUAVER_BT_DM_TEST
#include "quaver_bt_test_shim.h"
#else
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "dir.h"
#include "timefuncs.h"
#include "core_alloc.h"
#include "misc.h"
#include "bt_hci_transport.h"
#include "quaver.h"
#endif

#define SNOOP_DIR       "/.rockbox/bluetooth"
#define SNOOP_FLAG      SNOOP_DIR "/debug"
#define SNOOP_FILE      SNOOP_DIR "/hci.btsnoop"
#define SNOOP_OLD       SNOOP_DIR "/hci-old.btsnoop"
#define SNOOP_MAX       (8L * 1024 * 1024)
#define SNOOP_RING      (64 * 1024)

/* microseconds from 0000-01-01 to 1970-01-01, as btsnoop counts */
#define SNOOP_EPOCH     0x00dcddb30f2f8000ULL

#define H4_CMD  0x01
#define H4_EVT  0x04

/* --- the format, and what's hidden (the host test checks these) -------- */
#if defined(QUAVER_BT_DM_TEST) || (defined(QUAVER_BT_STACK) && !defined(SIMULATOR))

static void be32(uint8_t *p, uint32_t v)
{
    p[0] = v >> 24; p[1] = v >> 16; p[2] = v >> 8; p[3] = v;
}

static void be64(uint8_t *p, uint64_t v)
{
    be32(p, v >> 32);
    be32(p + 4, (uint32_t)v);
}

/* the file's header: 16 bytes */
static void snoop_header(uint8_t *h)
{
    memcpy(h, "btsnoop\0", 8);
    be32(h + 8, 1);
    be32(h + 12, 1002);
}

/* a record's header: 24 bytes, for len bytes of packet (its H4 type byte
 * first) */
static void snoop_record(uint8_t *r, bool out, uint8_t type, uint32_t len,
                         uint64_t usec_unix)
{
    uint32_t flags = (out ? 0 : 1) | (type == H4_CMD || type == H4_EVT ? 2 : 0);
    be32(r, len);
    be32(r + 4, len);
    be32(r + 8, flags);
    be32(r + 12, 0);
    be64(r + 16, usec_unix + SNOOP_EPOCH);
}

static void zero(uint8_t *data, size_t len, size_t from, size_t n)
{
    if (from >= len)
        return;
    if (from + n > len)
        n = len - from;
    memset(data + from, 0, n);
}

/* Hides the secrets in a packet (without its type byte), in place */
static void snoop_redact(uint8_t type, uint8_t *data, size_t len)
{
    if (type == H4_CMD && len >= 3)
    {
        /* opcode (2), length (1), parameters */
        uint16_t op = data[0] | data[1] << 8;
        switch (op)
        {
        case 0x040b:    /* Link Key Request Reply: address, key (16) */
            zero(data, len, 3 + 6, 16);
            break;
        case 0x040d:    /* PIN Code Request Reply: address, length, PIN (16) */
            zero(data, len, 3 + 7, 16);
            break;
        case 0x0c11:    /* Write Stored Link Key: count, (address, key) * n */
            if (len >= 4)
                for (size_t k = 0; k < data[3]; k++)
                    zero(data, len, 4 + k * 22 + 6, 16);
            break;
        }
    }
    else if (type == H4_EVT && len >= 2)
    {
        /* code (1), length (1), parameters */
        switch (data[0])
        {
        case 0x18:      /* Link Key Notification: address, key (16), type */
            zero(data, len, 2 + 6, 16);
            break;
        case 0x15:      /* Return Link Keys: count, (address, key) * n */
            if (len >= 3)
                for (size_t k = 0; k < data[2]; k++)
                    zero(data, len, 3 + k * 22 + 6, 16);
            break;
        }
    }
}

#endif /* the format */

#if !defined(QUAVER_BT_DM_TEST) && defined(QUAVER_BT_STACK)

/* --- the device manager's lines: devices-log.txt (the sim too) ----------- */

#define LINES_FILE      SNOOP_DIR "/devices-log.txt"
#define LINES_MAX       (256L * 1024)

static int lines_fd = -1;
static long lines_written;

static void lines_start(void)
{
    if (lines_fd >= 0 || !file_exists(SNOOP_FLAG))
        return;
    lines_fd = open(LINES_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    lines_written = lines_fd >= 0 ? lseek(lines_fd, 0, SEEK_END) : 0;
    if (lines_written > LINES_MAX)      /* too long: start again */
    {
        close(lines_fd);
        lines_fd = open(LINES_FILE, O_WRONLY | O_CREAT | O_TRUNC, 0666);
        lines_written = 0;
    }
}

static void lines_stop(void)
{
    if (lines_fd >= 0)
        close(lines_fd);
    lines_fd = -1;
}

/* one line, with the time; the device manager's (its mutex held) */
void quaver_bt_snoop_line(const char *line)
{
    if (lines_fd < 0 || lines_written > LINES_MAX)
        return;
    struct tm *tm = get_time();
    int n = fdprintf(lines_fd, "%04d-%02d-%02d %02d:%02d:%02d.%02ld %s\n",
                     tm->tm_year + 1900, tm->tm_mon + 1, tm->tm_mday,
                     tm->tm_hour, tm->tm_min, tm->tm_sec,
                     (long)(current_tick % HZ), line);
    if (n > 0)
        lines_written += n;
}

/* --- B-T13: what turning on did, in every build ---------------------------
 *
 * One line with the time into /.quaver/bluetooth/log.txt, the file
 * Bluedroid's own log goes to (B-T03, lib/bluedroid/port/log.c), so a
 * failed on leaves its step and code where the user can send them, debug
 * file or not. Each line is its own open and close, as Bluedroid's are.
 * Never a key: only steps, codes and counts are written here. */
#ifndef QUAVER_DATA_DIR
#define QUAVER_DATA_DIR "/.quaver"      /* tools/quaver-bt-test */
#endif
#define BT_LOG_DIR      QUAVER_DATA_DIR "/bluetooth"
#define BT_LOG_FILE     BT_LOG_DIR "/log.txt"
#define BT_LOG_OLD      BT_LOG_DIR "/log-old.txt"
#define BT_LOG_MAX      (512L * 1024)

void quaver_bt_log(const char *fmt, ...)
{
    char line[192];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(line, sizeof(line), fmt, ap);
    va_end(ap);
    int fd = open(BT_LOG_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd < 0)
    {
        mkdir(QUAVER_DATA_DIR);
        mkdir(BT_LOG_DIR);
        fd = open(BT_LOG_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
        if (fd < 0)
            return;
    }
    struct tm *tm = get_time();
    fdprintf(fd, "%04d-%02d-%02d %02d:%02d:%02d.%02ld quaver: %s\n",
             tm->tm_year + 1900, tm->tm_mon + 1, tm->tm_mday,
             tm->tm_hour, tm->tm_min, tm->tm_sec,
             (long)(current_tick % HZ), line);
    close(fd);
}

/* at each on, before anything's written: over BT_LOG_MAX, it starts
 * again (the last kept as log-old.txt), so it can't grow for ever */
void quaver_bt_log_begin(void)
{
    int fd = open(BT_LOG_FILE, O_RDONLY);
    if (fd < 0)
        return;
    long size = lseek(fd, 0, SEEK_END);
    close(fd);
    if (size > BT_LOG_MAX)
    {
        remove(BT_LOG_OLD);
        rename(BT_LOG_FILE, BT_LOG_OLD);
    }
}

#ifdef SIMULATOR
/* no HCI transport in the sim: the lines only */
bool quaver_bt_snoop_start(void) { lines_start(); return false; }
void quaver_bt_snoop_flush(void) { }
void quaver_bt_snoop_stop(void) { lines_stop(); }
#else

/* --- the log, on the player --------------------------------------------- */

/* The ring holds whole records (header and packet), written by the trace
 * (the RX thread and senders) and read by the flush (the Bluetooth
 * thread). One mutex: the trace only copies under it. The 8 MB cap is
 * counted as records are taken, so the file only ever holds whole ones. */
static struct mutex mtx;
static int handle;              /* the ring's buflib allocation, 0 none */
static uint8_t *ring;
static size_t head, used;       /* the oldest byte, and how many */
static long taken;              /* bytes taken for the file, header too */
static uint32_t dropped;
static int fd = -1;
static uint64_t base_usec;      /* the time at start, from the RTC */
static long base_tick;
static uint8_t copy[1 + BT_HCI_MAX_PACKET];  /* under mtx */

static uint64_t now_usec(void)
{
    return base_usec + (uint64_t)(current_tick - base_tick) * (1000000 / HZ);
}

static void ring_put(const uint8_t *p, size_t n)
{
    size_t tail = (head + used) % SNOOP_RING;
    size_t first = MIN(n, SNOOP_RING - tail);
    memcpy(ring + tail, p, first);
    memcpy(ring, p + first, n - first);
    used += n;
}

static void trace(bool out, uint8_t type, const uint8_t *data, size_t len)
{
    uint8_t hdr[24];
    if (len > sizeof(copy) - 1)
        len = sizeof(copy) - 1;
    size_t n = sizeof(hdr) + 1 + len;

    mutex_lock(&mtx);
    if (ring && used + n <= SNOOP_RING && taken + (long)n <= SNOOP_MAX)
    {
        copy[0] = type;
        memcpy(copy + 1, data, len);
        snoop_redact(type, copy + 1, len);
        snoop_record(hdr, out, type, len + 1, now_usec());
        ring_put(hdr, sizeof(hdr));
        ring_put(copy, len + 1);
        taken += n;
    }
    else
        dropped++;
    mutex_unlock(&mtx);
}

bool quaver_bt_snoop_start(void)
{
    lines_start();
    if (handle > 0 || !file_exists(SNOOP_FLAG))
        return false;
    mutex_init(&mtx);
    handle = core_alloc(SNOOP_RING);
    if (handle <= 0)
    {
        handle = 0;
        return false;
    }
    remove(SNOOP_OLD);
    rename(SNOOP_FILE, SNOOP_OLD);
    fd = open(SNOOP_FILE, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    uint8_t h[16];
    snoop_header(h);
    if (fd < 0 || write(fd, h, sizeof(h)) != sizeof(h))
    {
        if (fd >= 0)
            close(fd);
        fd = -1;
        core_free(handle);
        handle = 0;
        return false;
    }
    base_usec = (uint64_t)mktime(get_time()) * 1000000;
    base_tick = current_tick;
    head = used = 0;
    taken = sizeof(h);
    dropped = 0;
    ring = core_get_data_pinned(handle);
    bt_hci_set_trace(trace);
    return true;
}

/* writes out what's in the ring; the Bluetooth thread, every second */
void quaver_bt_snoop_flush(void)
{
    static uint8_t chunk[4096];
    if (!handle)
        return;
    for (;;)
    {
        mutex_lock(&mtx);
        size_t n = MIN(used, sizeof(chunk));
        size_t first = MIN(n, SNOOP_RING - head);
        memcpy(chunk, ring + head, first);
        memcpy(chunk + first, ring, n - first);
        head = (head + n) % SNOOP_RING;
        used -= n;
        mutex_unlock(&mtx);
        if (!n)
            break;
        if (fd >= 0 && write(fd, chunk, n) != (ssize_t)n)
        {
            /* the card's full: stop here, and take no more */
            close(fd);
            fd = -1;
            mutex_lock(&mtx);
            taken = SNOOP_MAX;
            mutex_unlock(&mtx);
        }
    }
}

void quaver_bt_snoop_stop(void)
{
    lines_stop();
    if (!handle)
        return;
    bt_hci_set_trace(NULL);
    quaver_bt_snoop_flush();
    /* a trace still running sees no ring once this is done */
    mutex_lock(&mtx);
    uint8_t *r = ring;
    ring = NULL;
    mutex_unlock(&mtx);
    core_put_data_pinned(r);
    core_free(handle);
    handle = 0;
    if (fd >= 0)
    {
        close(fd);
        fd = -1;
    }
}

#endif /* SIMULATOR */

#endif /* QUAVER_BT_STACK */

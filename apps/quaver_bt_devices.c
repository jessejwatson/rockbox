/* Quaver (B-T07): Bluetooth devices and reconnect. The real backend of the
 * Settings → Bluetooth API in quaver.h (B-T02's screen): pairing (Secure
 * Simple Pairing: Just Works and numeric comparison), the remembered
 * devices, connect / disconnect / forget, and the reconnect policy of
 * docs/quaver/BLUETOOTH.md ("Reconnect, reliable by design"; "B-T07"):
 *
 *   - Bluetooth on: page the last-connected device, three tries (at once,
 *     then 2 s and 5 s after a failure), each page up to 10 s; then stay
 *     connectable (page scan on, inquiry scan off), so headphones taken out
 *     of their case connect in themselves.
 *   - A link lost (supervision or LMP timeout, anything but the other side
 *     or we ending it on purpose): the same three tries, from 1 s.
 *   - Incoming connections: accepted from bonded devices only. Pairing a
 *     device nobody asked for here is refused.
 *   - A link key is never dropped on a timeout, only when the device says
 *     it has lost its own ("key missing"): then a connect pairs again.
 *
 * Two parts:
 *   1. The core: one state machine, driven by the stack's events, the
 *      UI's calls and a clock, acting only through struct dm_ops. No
 *      threads and no Rockbox in it, so tools/quaver-bt-test/ runs it on
 *      the build machine against a scripted stack, with fake time.
 *   2. The glue (not in that test): a thread with its event queue and
 *      timer, the quaver.h API (the UI's thread) under one mutex, and the
 *      ops: the stack's GAP side (apps/quaver_bt_gap.c on the device, a
 *      simulated one in the sim, apps/quaver_bt_fakegap.c).
 *
 * Stored in /.quaver/bluetooth/devices.txt: address, profiles, the order
 * and time of the last connection, the name. No keys: the link keys are
 * the stack's (Bluedroid's bt_config, beside it), never logged in clear,
 * and the companion copies nothing from /.quaver/bluetooth/.
 */

#include <stdarg.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifdef QUAVER_BT_DM_TEST
/* the host test (tools/quaver-bt-test/) gives quaver.h's types and these */
#include "quaver_bt_test_shim.h"
#else
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "thread.h"
#include "file.h"
#include "dir.h"
#include "timefuncs.h"
#include "string-extra.h"
#include "misc.h"
#include "debug.h"
#include "usb.h"
#include "quaver.h"
#endif

#if defined(QUAVER_BT_STACK) || defined(QUAVER_BT_DM_TEST)

/* ======================================================================
 * 1. The core
 * ====================================================================== */

#define DM_DIR          "/.quaver/bluetooth"
#define DM_FILE         DM_DIR "/devices.txt"
#define DM_TMP          DM_DIR "/devices.txt.tmp"

#define DM_TRIES        3
#define DM_ATTEMPT_MAX  (15 * HZ)   /* a page (10 s) and the profile's setup */
#define DM_PAIR_MAX     (60 * HZ)   /* a pairing, with the user to answer */

/* HCI reasons and statuses (Bluetooth Core, Vol 1, Part F) */
#define HCI_PAGE_TIMEOUT        0x04
#define HCI_AUTH_FAILURE        0x05
#define HCI_KEY_MISSING         0x06
#define HCI_CONN_TIMEOUT        0x08
#define HCI_REMOTE_USER         0x13
#define HCI_REMOTE_LOW_RES      0x14
#define HCI_REMOTE_POWER_OFF    0x15
#define HCI_LOCAL_HOST          0x16
#define HCI_LMP_TIMEOUT         0x22

/* The core's world: the stack's GAP side (quaver.h), the UI, a clock */
struct dm_ops {
    const struct quaver_bt_gap_ops *gap;
    void (*post)(const struct quaver_bt_event *ev);     /* to the UI */
    long (*time)(void);                 /* seconds since 1970, 0 unknown */
    void (*log)(const char *line);      /* the debug log; may be NULL */
};

#define DM_A2DP     0x01
#define DM_AVRCP    0x02

struct dm_dev {
    uint8_t addr[6];
    char name[QUAVER_BT_NAME_MAX];
    bool bonded;                /* remembered: a link key */
    bool found;                 /* the last search saw it */
    bool key_missing;           /* the device lost our key: pair again */
    bool apple;                 /* B-T16: AirPods or Beats (Device ID) */
    bool no_ear;                /* B-T16: "Pause when an AirPod is removed"
                                 * turned off */
    uint8_t link;               /* enum quaver_bt_link */
    uint8_t profiles;           /* DM_A2DP, DM_AVRCP */
    int8_t rssi;
    uint32_t order;             /* last connected: the higher the later */
    long when;                  /* its time, seconds since 1970 (0: unknown) */
};

/* a reconnect or a user's connect: the tries and their delays */
enum { RC_NONE, RC_USER, RC_POWER_ON, RC_LINK_LOSS };
static const long rc_delay[][DM_TRIES] = {
    [RC_USER]      = { 0, 2 * HZ, 5 * HZ },
    [RC_POWER_ON]  = { 0, 2 * HZ, 5 * HZ },
    [RC_LINK_LOSS] = { 1 * HZ, 2 * HZ, 5 * HZ },
};

static struct dm {
    const struct dm_ops *ops;
    bool on;
    struct dm_dev dev[QUAVER_BT_DEVICES_MAX];
    int n;
    uint32_t order;             /* the highest order given */
    bool dirty;                 /* the file is behind */
    bool searching;             /* as the UI sees it */
    bool search_held;           /* waiting for the connect being tried */
    struct {                    /* the connect being tried */
        int idx;                /* -1: none */
        int kind;               /* RC_* */
        int attempt;            /* tries made */
        bool waiting;           /* a try is out */
        long due;               /* the next try, or the try's deadline */
    } rc;
    struct {                    /* a pairing the user asked for */
        int idx;                /* -1: none */
        bool confirming;        /* the UI is asking */
        long deadline;
    } pair;
    int disconnecting;          /* a disconnect we asked for: -1 none */
} dm = { .rc.idx = -1, .pair.idx = -1, .disconnecting = -1 };

static void dm_logf(const char *fmt, ...) __attribute__((format(printf, 1, 2)));
static void dm_logf(const char *fmt, ...)
{
    if (!dm.ops || !dm.ops->log)
        return;
    char line[128];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(line, sizeof(line), fmt, ap);
    va_end(ap);
    dm.ops->log(line);
}

/* "aa:bb:cc:dd:ee:ff": the address is the device's, not a secret */
static const char *addr_str(const uint8_t *a, char *buf)
{
    snprintf(buf, 18, "%02x:%02x:%02x:%02x:%02x:%02x",
             a[0], a[1], a[2], a[3], a[4], a[5]);
    return buf;
}

static bool addr_parse(const char *s, uint8_t *a)
{
    unsigned v[6];
    if (sscanf(s, "%2x:%2x:%2x:%2x:%2x:%2x",
               &v[0], &v[1], &v[2], &v[3], &v[4], &v[5]) != 6)
        return false;
    for (int i = 0; i < 6; i++)
        a[i] = v[i];
    return true;
}

static int dev_find(const uint8_t *addr)
{
    for (int i = 0; i < dm.n; i++)
        if (!memcmp(dm.dev[i].addr, addr, 6))
            return i;
    return -1;
}

/* indexes into dev[] that the core holds, after dev i is removed */
static void index_removed(int *idx, int i)
{
    if (*idx == i)
        *idx = -1;
    else if (*idx > i)
        (*idx)--;
}

static void dev_remove(int i)
{
    memmove(&dm.dev[i], &dm.dev[i + 1], (dm.n - i - 1) * sizeof(dm.dev[0]));
    dm.n--;
    index_removed(&dm.rc.idx, i);
    index_removed(&dm.pair.idx, i);
    index_removed(&dm.disconnecting, i);
}

/* A slot for a device: a new one at the end. Full: a found, unremembered,
 * idle one goes (the weakest signal); none: -1. */
static int dev_add(const uint8_t *addr)
{
    if (dm.n == QUAVER_BT_DEVICES_MAX)
    {
        int worst = -1;
        for (int i = 0; i < dm.n; i++)
        {
            const struct dm_dev *d = &dm.dev[i];
            if (d->bonded || d->link != QUAVER_BT_IDLE || i == dm.pair.idx)
                continue;
            if (worst < 0 || d->rssi < dm.dev[worst].rssi)
                worst = i;
        }
        if (worst < 0)
            return -1;
        dev_remove(worst);
    }
    struct dm_dev *d = &dm.dev[dm.n];
    memset(d, 0, sizeof(*d));
    memcpy(d->addr, addr, 6);
    d->rssi = -128;
    return dm.n++;
}

static void post(int kind, int i, uint32_t passkey)
{
    struct quaver_bt_event ev;
    memset(&ev, 0, sizeof(ev));
    ev.kind = kind;
    if (i >= 0)
    {
        memcpy(ev.addr, dm.dev[i].addr, 6);
        strmemccpy(ev.name, dm.dev[i].name, sizeof(ev.name));
        if (!ev.name[0])
            addr_str(dm.dev[i].addr, ev.name);
    }
    ev.passkey = passkey;
    dm.ops->post(&ev);
}

static void changed(void)
{
    post(QUAVER_BT_EV_CHANGED, -1, 0);
}

/* --- storage ------------------------------------------------------------ */

/* "v1", then one line a remembered device:
 *   aa:bb:cc:dd:ee:ff|a2dp,avrcp|<order>|<time>|<name>
 * The profiles field also holds flags: rekey, and (B-T16) apple, noear */
static bool dm_load_file(const char *path)
{
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return false;
    char line[128];
    bool v1 = false;
    while (read_line(fd, line, sizeof(line)) > 0)
    {
        if (line[0] == '#' || !line[0])
            continue;
        if (!strcmp(line, "v1"))
        {
            v1 = true;
            continue;
        }
        uint8_t addr[6];
        char *f[5], *p = line;
        int nf = 0;
        while (nf < 5)
        {
            f[nf++] = p;
            if (nf == 5)
                break;          /* the name may hold '|' */
            p = strchr(p, '|');
            if (!p)
                break;
            *p++ = 0;
        }
        if (!v1 || nf != 5 || !addr_parse(f[0], addr) || dev_find(addr) >= 0)
            continue;
        int i = dev_add(addr);
        if (i < 0)
            break;
        struct dm_dev *d = &dm.dev[i];
        d->bonded = true;
        d->profiles = (strstr(f[1], "a2dp") ? DM_A2DP : 0)
                    | (strstr(f[1], "avrcp") ? DM_AVRCP : 0);
        d->key_missing = strstr(f[1], "rekey") != NULL;
        d->apple = strstr(f[1], "apple") != NULL;
        d->no_ear = strstr(f[1], "noear") != NULL;
        d->order = strtoul(f[2], NULL, 10);
        d->when = strtol(f[3], NULL, 10);
        strmemccpy(d->name, f[4], sizeof(d->name));
        if (d->order > dm.order)
            dm.order = d->order;
    }
    close(fd);
    return v1;
}

static void dm_load(void)
{
    /* a save cut short between its remove and its rename leaves only the
     * temporary file, whole: it was closed before */
    if (!dm_load_file(DM_FILE))
        dm_load_file(DM_TMP);
    dm.dirty = false;
}

static bool dm_save(void)
{
    char a[18];
    mkdir(DM_DIR);
    int fd = open(DM_TMP, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return false;
    int r = fdprintf(fd, "# Quaver Bluetooth devices: address|profiles|order|"
                         "time|name. No keys here.\nv1\n");
    for (int i = 0; i < dm.n && r > 0; i++)
    {
        const struct dm_dev *d = &dm.dev[i];
        if (!d->bonded)
            continue;
        r = fdprintf(fd, "%s|%s%s%s%s%s|%lu|%ld|%s\n", addr_str(d->addr, a),
                     d->profiles & DM_A2DP ? "a2dp," : "",
                     d->profiles & DM_AVRCP ? "avrcp," : "",
                     d->key_missing ? "rekey," : "",
                     d->apple ? "apple," : "",
                     d->no_ear ? "noear," : "",
                     (unsigned long)d->order, d->when, d->name);
    }
    if (close(fd) < 0 || r <= 0)
        return false;
    dm.dirty = false;
    if (rename(DM_TMP, DM_FILE) == 0)
        return true;
    remove(DM_FILE);
    return rename(DM_TMP, DM_FILE) == 0;
}

/* --- connecting --------------------------------------------------------- */

static void rc_cancel(void)
{
    dm.rc.idx = -1;
    dm.rc.kind = RC_NONE;
    dm.rc.waiting = false;
    if (dm.on && dm.search_held)
    {
        /* the connect is done: the search it held back starts */
        dm.search_held = false;
        dm_logf("search on (held)");
        dm.ops->gap->discover(true);
    }
}

static void rc_start(int i, int kind, long now)
{
    char a[18];
    dm.rc.idx = i;
    dm.rc.kind = kind;
    dm.rc.attempt = 0;
    dm.rc.waiting = false;
    dm.rc.due = now + rc_delay[kind][0];
    dm.dev[i].link = QUAVER_BT_CONNECTING;
    dm_logf("connect %s: %s", addr_str(dm.dev[i].addr, a),
            kind == RC_USER ? "asked" : kind == RC_POWER_ON ? "Bluetooth on"
                                                           : "link lost");
    changed();
}

/* a try failed (or timed out): the next, or give up */
static void rc_failed(int reason, long now)
{
    int i = dm.rc.idx;
    char a[18];
    dm.rc.waiting = false;
    dm.rc.attempt++;
    dm_logf("connect %s: try %d failed (0x%02x)", addr_str(dm.dev[i].addr, a),
            dm.rc.attempt, reason);
    if (dm.rc.attempt < DM_TRIES)
    {
        dm.rc.due = now + rc_delay[dm.rc.kind][dm.rc.attempt];
        return;
    }
    /* given up: stay connectable, so it can connect in. A toast only if
     * the user asked; a link lost already had its "disconnected". */
    bool user = dm.rc.kind == RC_USER;
    dm.dev[i].link = QUAVER_BT_IDLE;
    rc_cancel();
    if (user)
        post(QUAVER_BT_EV_FAILED, i, 0);
    changed();
}

static bool is_link_loss(int reason)
{
    switch (reason)
    {
    case HCI_REMOTE_USER:       /* the other side ended it: in the case,
                                   switched to a phone */
    case HCI_REMOTE_POWER_OFF:
    case HCI_LOCAL_HOST:        /* we did */
        return false;
    default:                    /* timeouts, and anything else */
        return true;
    }
}

/* the one connected device, if any */
static int connected_dev(void)
{
    for (int i = 0; i < dm.n; i++)
        if (dm.dev[i].link == QUAVER_BT_CONNECTED)
            return i;
    return -1;
}

static void disconnect_dev(int i)
{
    if (dm.rc.idx == i)
        rc_cancel();
    if (dm.dev[i].link == QUAVER_BT_IDLE)
        return;
    dm.dev[i].link = QUAVER_BT_DISCONNECTING;
    dm.disconnecting = i;
    dm.ops->gap->disconnect(dm.dev[i].addr);
}

/* --- the UI's calls (core side) ----------------------------------------- */

/* the pairing ends here: a question still on screen is refused, since the
 * stack waits for an answer to every one and would hang until the
 * controller gives up */
static void pair_end(void)
{
    if (dm.pair.idx >= 0 && dm.pair.confirming)
        dm.ops->gap->ssp_reply(dm.dev[dm.pair.idx].addr, false);
    dm.pair.idx = -1;
    dm.pair.confirming = false;
}

static void dm_start(const struct dm_ops *ops, long now)
{
    dm.ops = ops;
    dm.n = 0;
    dm.order = 0;
    rc_cancel();
    dm.pair.idx = -1;
    dm.pair.confirming = false;
    dm.disconnecting = -1;
    dm.searching = false;
    dm.search_held = false;
    dm_load();
    dm.on = true;
    dm_logf("on: %d remembered", dm.n);
    ops->gap->set_connectable(true);

    int last = -1;
    for (int i = 0; i < dm.n; i++)
        if (!dm.dev[i].key_missing && dm.dev[i].order &&
            (last < 0 || dm.dev[i].order > dm.dev[last].order))
            last = i;
    if (last >= 0)
        rc_start(last, RC_POWER_ON, now);
    changed();
}

static void dm_stop(void)
{
    if (!dm.on)
        return;
    if (dm.searching && !dm.search_held)
        dm.ops->gap->discover(false);
    dm.search_held = false;
    if (dm.dirty)
        dm_save();
    dm_logf("off");
    dm.on = false;
    dm.n = 0;
    rc_cancel();
    dm.pair.idx = -1;
    dm.disconnecting = -1;
    dm.searching = false;
    changed();
}

static void dm_search(bool on)
{
    if (!dm.on || on == dm.searching)
        return;
    dm.searching = on;
    dm_logf("search %s", on ? "on" : "off");
    if (on)
    {
        /* a new search: what the last one found goes, unless it's ours */
        for (int i = dm.n - 1; i >= 0; i--)
        {
            dm.dev[i].found = false;
            if (!dm.dev[i].bonded && dm.dev[i].link == QUAVER_BT_IDLE &&
                i != dm.pair.idx)
                dev_remove(i);
        }
    }
    if (on && dm.rc.idx >= 0)
    {
        /* an inquiry slows paging down: the search waits for the connect
         * (shown as searching meanwhile) */
        dm.search_held = true;
    }
    else if (on || !dm.search_held)
        dm.ops->gap->discover(on);
    if (!on)
        dm.search_held = false;
    changed();
}

static void dm_pair(const uint8_t *addr, long now)
{
    int i = dev_find(addr);
    char a[18];
    if (!dm.on || i < 0 || dm.pair.idx >= 0)
        return;
    if (dm.searching)           /* an inquiry slows paging down */
        dm_search(false);
    int c = connected_dev();
    if (c >= 0 && c != i)
        disconnect_dev(c);
    if (dm.rc.idx >= 0 && dm.rc.idx != i)
    {
        dm.dev[dm.rc.idx].link = QUAVER_BT_IDLE;
        rc_cancel();
    }
    if (dm.dev[i].bonded)       /* the old key goes: it's being replaced */
        dm.ops->gap->remove_bond(dm.dev[i].addr);
    dm.dev[i].key_missing = false;
    dm.pair.idx = i;
    dm.pair.confirming = false;
    dm.pair.deadline = now + DM_PAIR_MAX;
    dm.dev[i].link = QUAVER_BT_PAIRING;
    dm_logf("pair %s", addr_str(addr, a));
    dm.ops->gap->connect(addr);
    changed();
}

static void dm_connect(const uint8_t *addr, long now)
{
    int i = dev_find(addr);
    if (!dm.on || i < 0)
        return;
    struct dm_dev *d = &dm.dev[i];
    if (!d->bonded || d->key_missing)
    {
        dm_pair(addr, now);
        return;
    }
    if (d->link == QUAVER_BT_CONNECTED || d->link == QUAVER_BT_PAIRING)
        return;
    int c = connected_dev();            /* one at a time */
    if (c >= 0)
        disconnect_dev(c);
    if (dm.rc.idx >= 0 && dm.rc.idx != i)
        dm.dev[dm.rc.idx].link = QUAVER_BT_IDLE;
    rc_start(i, RC_USER, now);
}

static void dm_disconnect(const uint8_t *addr)
{
    int i = dev_find(addr);
    if (!dm.on || i < 0)
        return;
    if (i == dm.pair.idx)
        pair_end();
    if (dm.rc.idx == i && !dm.rc.waiting)
    {
        dm.dev[i].link = QUAVER_BT_IDLE;    /* between tries: just stop */
        rc_cancel();
    }
    else
        disconnect_dev(i);
    changed();
}

static void dm_forget(const uint8_t *addr)
{
    int i = dev_find(addr);
    char a[18];
    if (!dm.on || i < 0)
        return;
    if (dm.dev[i].link != QUAVER_BT_IDLE)
        dm.ops->gap->disconnect(dm.dev[i].addr);
    dm.ops->gap->remove_bond(dm.dev[i].addr);
    dm_logf("forget %s", addr_str(addr, a));
    dev_remove(i);
    dm_save();
    changed();
}

static void dm_confirm(const uint8_t *addr, bool yes)
{
    int i = dev_find(addr);
    if (!dm.on || i < 0 || i != dm.pair.idx || !dm.pair.confirming)
        return;
    dm.pair.confirming = false;
    dm.ops->gap->ssp_reply(addr, yes);
    /* no: the stack fails the pairing, which comes back as a failure */
}

/* --- the stack's events (core side) ------------------------------------- */

static void ev_connected(int i, long now)
{
    struct dm_dev *d = &dm.dev[i];
    char a[18];
    (void)now;
    if (!d->bonded && i != dm.pair.idx)
    {
        /* not ours (a pairing refused should prevent it): end it */
        dm_logf("connected %s: not remembered, disconnecting",
                addr_str(d->addr, a));
        dm.ops->gap->disconnect(d->addr);
        return;
    }
    int c = connected_dev();            /* one at a time: the newer wins */
    if (c >= 0 && c != i)
        disconnect_dev(c);
    if (dm.rc.idx == i || (dm.rc.idx >= 0 && dm.rc.kind != RC_USER))
    {
        /* this one, or a reconnect to another one it beat */
        if (dm.rc.idx != i)
            dm.dev[dm.rc.idx].link = QUAVER_BT_IDLE;
        rc_cancel();
    }
    if (i == dm.pair.idx)
        dm.pair.idx = -1;
    if (dm.disconnecting == i)
        dm.disconnecting = -1;
    d->bonded = true;
    d->key_missing = false;
    d->found = false;
    d->link = QUAVER_BT_CONNECTED;
    d->profiles |= DM_A2DP;
    d->order = ++dm.order;
    d->when = dm.ops->time();
    dm.dirty = true;
    dm_save();
    dm_logf("connected %s", addr_str(d->addr, a));
    post(QUAVER_BT_EV_CONNECTED, i, 0);
    changed();
}

static void ev_connect_failed(int i, int reason, long now)
{
    struct dm_dev *d = &dm.dev[i];
    char a[18];
    if (i == dm.pair.idx)
    {
        dm.pair.idx = -1;
        d->link = QUAVER_BT_IDLE;
        dm_logf("pair %s: failed (0x%02x)", addr_str(d->addr, a), reason);
        post(QUAVER_BT_EV_FAILED, i, 0);
        changed();
        return;
    }
    if (dm.disconnecting == i)
    {
        dm.disconnecting = -1;
        d->link = QUAVER_BT_IDLE;
        changed();
        return;
    }
    if (i != dm.rc.idx || !dm.rc.waiting)
        return;                 /* an incoming connection that failed */
    if (d->bonded && (reason == HCI_KEY_MISSING || reason == HCI_AUTH_FAILURE))
    {
        /* the device has lost our key (it was reset, or paired elsewhere
         * too often): retrying can't work. The key stays until a connect
         * pairs again. */
        bool user = dm.rc.kind == RC_USER;
        d->key_missing = true;
        d->link = QUAVER_BT_IDLE;
        dm.dirty = true;
        dm_save();
        rc_cancel();
        dm_logf("connect %s: key missing, pair again", addr_str(d->addr, a));
        if (user)
            post(QUAVER_BT_EV_FAILED, i, 0);
        changed();
        return;
    }
    rc_failed(reason, now);
}

static void ev_disconnected(int i, int reason, long now)
{
    struct dm_dev *d = &dm.dev[i];
    char a[18];
    bool ours = dm.disconnecting == i;
    bool was = d->link == QUAVER_BT_CONNECTED || ours;
    if (ours)
        dm.disconnecting = -1;
    if (!was)
    {
        ev_connect_failed(i, reason, now);
        return;
    }
    d->link = QUAVER_BT_IDLE;
    dm_logf("disconnected %s (0x%02x)%s", addr_str(d->addr, a), reason,
            ours ? ", asked" : "");
    post(QUAVER_BT_EV_DISCONNECTED, i, 0);
    if (!ours && d->bonded && is_link_loss(reason) && dm.rc.idx < 0 &&
        dm.pair.idx < 0)
        rc_start(i, RC_LINK_LOSS, now);
    changed();
}

static void ev_confirm(int i, uint32_t num, bool just_works)
{
    char a[18];
    if (i != dm.pair.idx)
    {
        /* a pairing nobody asked for here: refused */
        dm_logf("pairing from %s refused", addr_str(dm.dev[i].addr, a));
        dm.ops->gap->ssp_reply(dm.dev[i].addr, false);
        return;
    }
    if (just_works)
    {
        /* headphones have no screen: nothing to compare */
        dm.ops->gap->ssp_reply(dm.dev[i].addr, true);
        return;
    }
    dm.pair.confirming = true;
    post(QUAVER_BT_EV_CONFIRM, i, num % 1000000);
}

static void dm_event(const struct quaver_bt_gap_event *ev, long now)
{
    if (!dm.on)
        return;
    int i = dev_find(ev->addr);
    char a[18];

    switch (ev->kind)
    {
    case QUAVER_BT_GAP_FOUND:
        if (!dm.searching)
            return;
        if (i < 0)
        {
            i = dev_add(ev->addr);
            if (i < 0)
                return;
        }
        if (ev->name[0])
            strmemccpy(dm.dev[i].name, ev->name, sizeof(dm.dev[i].name));
        dm.dev[i].rssi = ev->rssi;
        dm.dev[i].found = true;
        changed();
        return;
    case QUAVER_BT_GAP_SEARCH_DONE:
        if (dm.searching)
        {
            dm.searching = false;
            changed();
        }
        return;
    case QUAVER_BT_GAP_VENDOR:      /* B-T16: its Device ID, once read */
        if (i >= 0 && dm.dev[i].apple != ev->apple)
        {
            dm.dev[i].apple = ev->apple;
            dm_logf("%s: %s", addr_str(ev->addr, a),
                    ev->apple ? "Apple (AirPods, Beats)" : "not Apple");
            if (dm.dev[i].bonded)
                dm.dirty = true;
            changed();
        }
        return;
    case QUAVER_BT_GAP_NAME:
        if (i >= 0 && ev->name[0] && strcmp(dm.dev[i].name, ev->name))
        {
            strmemccpy(dm.dev[i].name, ev->name, sizeof(dm.dev[i].name));
            if (dm.dev[i].bonded)
                dm.dirty = true;
            changed();
        }
        return;
    default:
        break;
    }

    if (i < 0)
    {
        if (ev->kind == QUAVER_BT_GAP_CONFIRM)
        {
            /* a stranger wants to pair: no */
            dm_logf("pairing from %s refused", addr_str(ev->addr, a));
            dm.ops->gap->ssp_reply(ev->addr, false);
        }
        else if (ev->kind == QUAVER_BT_GAP_CONNECTED)
            dm.ops->gap->disconnect(ev->addr);
        return;
    }

    switch (ev->kind)
    {
    case QUAVER_BT_GAP_CONNECTED:
        if (ev->name[0])
            strmemccpy(dm.dev[i].name, ev->name, sizeof(dm.dev[i].name));
        ev_connected(i, now);
        break;
    case QUAVER_BT_GAP_CONNECT_FAILED:
        ev_connect_failed(i, ev->reason, now);
        break;
    case QUAVER_BT_GAP_DISCONNECTED:
        ev_disconnected(i, ev->reason, now);
        break;
    case QUAVER_BT_GAP_CONFIRM:
        ev_confirm(i, ev->num, ev->just_works);
        break;
    case QUAVER_BT_GAP_BONDED:
        if (i == dm.pair.idx && !dm.dev[i].bonded)
        {
            dm.dev[i].bonded = true;
            dm.dirty = true;
            dm_save();
        }
        break;
    }
}

/* The timers. Returns the ticks until it wants to run again, or -1. */
static long dm_tick(long now)
{
    long next = -1;
    if (!dm.on)
        return -1;

    if (dm.pair.idx >= 0 && now - dm.pair.deadline >= 0)
    {
        int i = dm.pair.idx;            /* the stack never answered */
        pair_end();
        dm.ops->gap->disconnect(dm.dev[i].addr);
        dm.dev[i].link = QUAVER_BT_IDLE;
        post(QUAVER_BT_EV_FAILED, i, 0);
        changed();
    }

    if (dm.rc.idx >= 0)
    {
        if (now - dm.rc.due >= 0)
        {
            if (dm.rc.waiting)
            {
                /* no answer in time: count it, and make sure it's off */
                dm.ops->gap->disconnect(dm.dev[dm.rc.idx].addr);
                rc_failed(HCI_PAGE_TIMEOUT, now);
            }
            else
            {
                char a[18];
                dm.rc.waiting = true;
                dm.rc.due = now + DM_ATTEMPT_MAX;
                dm_logf("connect %s: try %d",
                        addr_str(dm.dev[dm.rc.idx].addr, a), dm.rc.attempt + 1);
                dm.ops->gap->connect(dm.dev[dm.rc.idx].addr);
            }
        }
        if (dm.rc.idx >= 0)
            next = dm.rc.due - now;
    }
    if (dm.pair.idx >= 0)
    {
        long p = dm.pair.deadline - now;
        if (next < 0 || p < next)
            next = p;
    }
    if (dm.dirty)
        dm_save();
    return next < 0 ? -1 : next;
}

/* quaver_bt_devices(): the remembered ones first, the last connected
 * first, then the found ones, the strongest first */
static int dm_list(struct quaver_bt_device *out, int max)
{
    int idx[QUAVER_BT_DEVICES_MAX], n = 0;
    if (!dm.on)
        return 0;
    for (int i = 0; i < dm.n; i++)
        if (dm.dev[i].bonded || dm.dev[i].found || dm.dev[i].link != QUAVER_BT_IDLE)
            idx[n++] = i;
    for (int a = 1; a < n; a++)         /* insertion sort: n <= 16 */
    {
        int k = idx[a], b = a;
        const struct dm_dev *x = &dm.dev[k];
        while (b > 0)
        {
            const struct dm_dev *y = &dm.dev[idx[b - 1]];
            bool before = x->bonded != y->bonded ? x->bonded
                        : x->bonded ? x->order > y->order
                        : x->rssi > y->rssi;
            if (!before)
                break;
            idx[b] = idx[b - 1];
            b--;
        }
        idx[b] = k;
    }
    if (n > max)
        n = max;
    for (int k = 0; k < n; k++)
    {
        const struct dm_dev *d = &dm.dev[idx[k]];
        memcpy(out[k].addr, d->addr, 6);
        strmemccpy(out[k].name, d->name, sizeof(out[k].name));
        if (!out[k].name[0])
            addr_str(d->addr, out[k].name);
        out[k].paired = d->bonded;
        out[k].link = d->link;
        out[k].apple = d->apple;
        out[k].ear_pause = !d->no_ear;
    }
    return n;
}

/* B-T16: a remembered device's "Pause when an AirPod is removed"; and
 * its value, true for a device that isn't remembered */
static void dm_set_ear_pause(const uint8_t *addr, bool on)
{
    int i = dev_find(addr);
    if (i < 0 || !dm.dev[i].bonded || dm.dev[i].no_ear == !on)
        return;
    dm.dev[i].no_ear = !on;
    char a[18];
    dm_logf("%s: pause when removed %s", addr_str(addr, a), on ? "on" : "off");
    dm.dirty = true;                    /* the thread saves when idle */
    changed();
}

static bool dm_ear_pause(const uint8_t *addr)
{
    int i = dev_find(addr);
    return i < 0 || !dm.dev[i].bonded || !dm.dev[i].no_ear;
}

#endif /* QUAVER_BT_STACK || QUAVER_BT_DM_TEST */

#if defined(QUAVER_BT_STACK) && !defined(QUAVER_BT_DM_TEST)

/* ======================================================================
 * 2. The glue: a thread, the stack's events, the UI's calls
 * ====================================================================== */

/* The Bluetooth debug log's pieces (apps/quaver_bt_snoop.c): the
 * manager's own lines go to /.rockbox/bluetooth/devices-log.txt with the
 * HCI log, when /.rockbox/bluetooth/debug exists */
bool quaver_bt_snoop_start(void);
void quaver_bt_snoop_flush(void);
void quaver_bt_snoop_stop(void);
void quaver_bt_snoop_line(const char *line);

#define Q_WAKE      1
#define Q_STOP      2
#define EV_RING     16

static struct mutex mtx;            /* the core, and the UI's calls */
static bool mtx_ready;
static struct event_queue queue;
static unsigned int thread_id;
/* B-T13: 16 KB, or the platform's default if that's more (the sim's).
 * It was DEFAULT_STACK_SIZE + 4 KB, 5 KB on MIPS, and in the sim its peak
 * was 7.5 KB (connect, save, the log lines, off): too close or over */
#define DEVICES_STACK   MAX(16 * 1024, DEFAULT_STACK_SIZE + 0x1000)
static long stack[DEVICES_STACK / sizeof(long)];
static const char thread_name[] = "bt devices";

/* the stack's events, until the thread takes them (they come from the
 * stack's own task: no waiting there) */
static struct quaver_bt_gap_event ring[EV_RING];
static int ring_head, ring_count;

/* B-T23: the thread woken, if it still runs. The check and the post with
 * interrupts off, as devices_stop() clears thread_id: a post from the UI
 * (unlock_wake()) or the stack's task (an event) never reaches the queue
 * once it's being deleted */
static void wake(void)
{
    int old = disable_irq_save();
    if (thread_id)
        queue_post(&queue, Q_WAKE, 0);
    restore_irq(old);
}

void quaver_bt_devices_event(const struct quaver_bt_gap_event *ev)
{
    int old = disable_irq_save();
    if (ring_count == EV_RING)      /* full: the oldest search result goes,
                                       else the oldest */
    {
        int k = 0;
        while (k < EV_RING &&
               ring[(ring_head + k) % EV_RING].kind != QUAVER_BT_GAP_FOUND &&
               ring[(ring_head + k) % EV_RING].kind != QUAVER_BT_GAP_NAME)
            k++;
        if (k == EV_RING)
            k = 0;
        for (; k > 0; k--)          /* close the gap from the head side */
            ring[(ring_head + k) % EV_RING] =
                ring[(ring_head + k - 1) % EV_RING];
        ring_head = (ring_head + 1) % EV_RING;
        ring_count--;
    }
    ring[(ring_head + ring_count) % EV_RING] = *ev;
    ring_count++;
    restore_irq(old);
    wake();
}

static bool ring_take(struct quaver_bt_gap_event *ev)
{
    bool got = false;
    int old = disable_irq_save();
    if (ring_count)
    {
        *ev = ring[ring_head];
        ring_head = (ring_head + 1) % EV_RING;
        ring_count--;
        got = true;
    }
    restore_irq(old);
    return got;
}

static long glue_time(void)
{
#if CONFIG_RTC
    return mktime(get_time());
#else
    return 0;
#endif
}

static void glue_log(const char *line)
{
    DEBUGF("bt: %s\n", line);
    quaver_bt_snoop_line(line);
}

static struct dm_ops glue_ops = {
    .post = quaver_bt_post,
    .time = glue_time,
    .log = glue_log,
};

static void thread(void)
{
    struct queue_event qev;
    long next = 0;
    long flush_due = current_tick + HZ;
    for (;;)
    {
        long wait = next < 0 ? HZ / 4 : MIN(next, HZ / 4);
        queue_wait_w_tmo(&queue, &qev, MAX(wait, 1));
        if (qev.id == Q_STOP)
            break;
        if (qev.id == SYS_USB_CONNECTED)
        {
            /* B-T22: the queue is in USB's broadcast list, so USB waits
             * for this ack; without it the card wasn't the computer's
             * until a reboot. Safe at once: Bluetooth's suspend (USB's,
             * apps/quaver_bt.c) stops this thread before the UI's own
             * ack, so it touches no file once the computer has the card */
            usb_acknowledge(SYS_USB_CONNECTED_ACK, qev.data);
            continue;
        }
        if (glue_ops.gap->tick)
            glue_ops.gap->tick();       /* may post events: taken below */
        mutex_lock(&mtx);
        struct quaver_bt_gap_event ev;
        while (ring_take(&ev))
            dm_event(&ev, current_tick);
        next = dm_tick(current_tick);
        mutex_unlock(&mtx);
        if (TIME_AFTER(current_tick, flush_due))
        {
            quaver_bt_snoop_flush();
            flush_due = current_tick + HZ;
        }
    }
    /* returns, not thread_exit(): the sim (thread-unix) frees a thread's
     * context only on return; on the player returning ends it the same */
}

static void lock(void)
{
    if (!mtx_ready)
    {
        mutex_init(&mtx);
        mtx_ready = true;
    }
    mutex_lock(&mtx);
}

/* the UI's call changed what's due: let the thread look again */
static void unlock_wake(void)
{
    mutex_unlock(&mtx);
    wake();
}

int quaver_bt_devices_start(void)
{
    if (thread_id)
        return 0;                   /* already running */
    /* (the debug log is started before the stack, apps/quaver_bt.c, B-T13) */
    const struct quaver_bt_gap_ops *gap = quaver_bt_gap_start();
    if (!gap)
        return -1;
    glue_ops.gap = gap;
    ring_head = ring_count = 0;
    queue_init(&queue, true);
    lock();
    dm_start(&glue_ops, current_tick);
    mutex_unlock(&mtx);
    thread_id = create_thread(thread, stack, sizeof(stack), 0, thread_name
                              IF_PRIO(, PRIORITY_SYSTEM) IF_COP(, CPU));
    if (!thread_id)
    {
        quaver_bt_devices_stop();
        return -1;
    }
    return 0;
}

void quaver_bt_devices_stop(void)
{
    if (thread_id)                  /* first: no reconnect can start */
    {
        queue_post(&queue, Q_STOP, 0);
        thread_wait(thread_id);
        int old = disable_irq_save();   /* B-T23: see wake() */
        thread_id = 0;
        restore_irq(old);
        quaver_usb_ack_left(&queue);    /* B-T22: a connect behind the stop */
        queue_delete(&queue);
    }
    quaver_bt_gap_stop();           /* then every link closed: the stack's
                                       disable must find none */
    lock();
    dm_stop();
    mutex_unlock(&mtx);
    ring_count = 0;
}

/* --- quaver.h's API (the UI's thread) ----------------------------------- */

int quaver_bt_devices(struct quaver_bt_device *out, int max)
{
    lock();
    int n = dm_list(out, max);
    mutex_unlock(&mtx);
    return n;
}

void quaver_bt_search(bool on)
{
    lock();
    dm_search(on);
    unlock_wake();
}

bool quaver_bt_searching(void)
{
    return dm.on && dm.searching;
}

void quaver_bt_connect(const uint8_t *addr)
{
    lock();
    dm_connect(addr, current_tick);
    unlock_wake();
}

void quaver_bt_disconnect(const uint8_t *addr)
{
    lock();
    dm_disconnect(addr);
    unlock_wake();
}

void quaver_bt_forget(const uint8_t *addr)
{
    lock();
    dm_forget(addr);
    unlock_wake();
}

void quaver_bt_pair(const uint8_t *addr)
{
    lock();
    dm_pair(addr, current_tick);
    unlock_wake();
}

void quaver_bt_confirm(const uint8_t *addr, bool yes)
{
    lock();
    dm_confirm(addr, yes);
    unlock_wake();
}

/* B-T16: the UI's toggle; and the setting for the AAP side (any thread) */
void quaver_bt_set_ear_pause(const uint8_t *addr, bool on)
{
    lock();
    dm_set_ear_pause(addr, on);
    on = dm_ear_pause(addr);            /* as kept: unchanged if ignored */
    unlock_wake();
    quaver_bt_aap_setting(addr, on);
}

bool quaver_bt_ear_pause(const uint8_t *addr)
{
    lock();
    bool on = dm_ear_pause(addr);
    mutex_unlock(&mtx);
    return on;
}

/* --- on and off: apps/quaver_bt.c's quaver_bt_power() (B-T04) runs
 * quaver_bt_devices_start() once the stack is up and
 * quaver_bt_devices_stop() before it goes down. */

#endif /* QUAVER_BT_STACK && !QUAVER_BT_DM_TEST */

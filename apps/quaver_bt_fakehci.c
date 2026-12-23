/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * quaver (B-T03): a fake Bluetooth controller for the simulator, behind
 * firmware/export/bt_hci_transport.h (B-T01's API). Enough for a host
 * stack to come up and run its state machines: it answers every command,
 * with the data Bluedroid's init reads (version, address, buffer sizes,
 * supported commands and features, as a BCM4343A1 reports them) and
 * success for the rest. Link control commands get a Command Status, as a
 * real controller's do. A page times out, unless B-T10's fake headphones
 * are on (quaver_bt_fake_headset()): then it connects to an A2DP sink
 * that answers SDP and AVDTP and takes the stream (B-T16: and, as AirPods,
 * a Device ID record with Apple's vendor and AAP on PSM 0x1001, with ear
 * packets on the test's word). Answers go out from its own
 * thread, as B-T01's RX thread delivers them, never from inside send().
 * Its buffers are static, not in Bluetooth's pool: on the player, the
 * transport's aren't either. Simulator only.
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 ****************************************************************************/
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "thread.h"
#include "file.h"
#include <stdio.h>
#include <string.h>
#include "bt_hci_transport.h"
#include "quaver.h"

#define EVENTS      32      /* answers waiting */
#define EVENT_MAX   (2 + 255)
#define STACK_SIZE  (16 * 1024)
/* with the headphones off, Create Connection ends as a real controller's
 * does when the device isn't there, with Page Timeout, but sooner than
 * B-T07's 10 s; with them on, it connects after a short page */
#define PAGE_TIME   (3 * HZ)
#define PAGE_FOUND  (HZ / 5)
#define HS_HANDLE   0x0040

struct event { uint16_t len; uint8_t data[1 + EVENT_MAX]; };

static struct fake {
    const struct bt_hci_ops *ops;
    struct event *ring;         /* ring_buf: not the pool, which is
                                 * Bluetooth's on the player (B-T01's
                                 * transport has its own buffers, stack) */
    int head, count;
    struct mutex lock;
    struct semaphore ready;
    unsigned int thread;
    volatile bool stopping;
    unsigned long commands;
    long page_due;              /* a page in progress, if page_addr[6] */
    uint8_t page_addr[7];
} f;

/* B-T10's fake headphones: one A2DP sink. On or off across controller
 * restarts (the test sets it); the link's state goes with the controller */
static volatile bool hs_on;
/* B-T13: one command answered as a real controller might: Command Status
 * "Unknown HCI Command" (1), or never (2) */
static volatile uint16_t odd_op;
static volatile int odd_how;
/* B-T23: an event every tick whatever the host does, as a real controller
 * goes on sending (Number Of Completed Packets, a late disconnect) */
static volatile bool chatter;
static volatile unsigned long chatter_sent;
#define CHANS 6
static struct hs {
    bool link;
    uint8_t addr[6];
    struct { bool used; uint16_t psm, cid, host_cid; } chan[CHANS];
    uint16_t next_cid;
    uint8_t sig_id;             /* our L2CAP signalling identifiers */
    bool avdtp_open, streaming;
    uint8_t acl[1024];          /* an L2CAP frame being put together */
    size_t acl_len, acl_want;
} hs;
static volatile unsigned long hs_media, hs_connects, hs_streams;
/* B-T16: the headphones are AirPods: a Device ID with Apple's vendor, AAP
 * on PSM 0x1001; what they've seen of it; their pods (0 in the ear, 1
 * out, 2 in the case) */
#define AAP_PSM 0x1001
static volatile int hs_apple;   /* 0 no, 1 yes, 2 AAP refused, 3 no DI */
static volatile unsigned long aap_opens, aap_handshakes, aap_notify_reqs;
static volatile int ear_p, ear_s;
static bool aap_notifying;
static struct event ring_buf[EVENTS];
static long fake_stack[STACK_SIZE / sizeof(long)];

/* a BCM4343A1's, roughly: BR/EDR with EDR, SSP, EIR, sniff, role switch */
static const uint8_t features[8] = { 0xbf, 0xfe, 0xcf, 0xfe, 0xdb, 0xff, 0x7b, 0x87 };
static const uint8_t bd_addr[6] = { 0x56, 0x34, 0x12, 0xb5, 0x1f, 0x00 };

static void queue_event(const uint8_t *ev, size_t len)
{
    mutex_lock(&f.lock);
    if (f.count == EVENTS || len > sizeof f.ring[0].data)
    {
        mutex_unlock(&f.lock);
        printf("bt fake: answer dropped\n");
        return;
    }
    struct event *e = &f.ring[(f.head + f.count) % EVENTS];
    memcpy(e->data, ev, len);
    e->len = len;
    f.count++;
    mutex_unlock(&f.lock);
    semaphore_release(&f.ready);
}

static void command_complete(uint16_t opcode, const uint8_t *ret, size_t ret_len)
{
    uint8_t ev[1 + 2 + 3 + EVENT_MAX];
    ev[0] = BT_H4_EVENT;
    ev[1] = 0x0e;                   /* Command Complete */
    ev[2] = 3 + ret_len;
    ev[3] = 1;                      /* commands it may send */
    ev[4] = opcode & 0xff;
    ev[5] = opcode >> 8;
    memcpy(ev + 6, ret, ret_len);
    queue_event(ev, 6 + ret_len);
}

static void command_status(uint16_t opcode, uint8_t status)
{
    const uint8_t ev[] = { BT_H4_EVENT, 0x0f, 4, status, 1,
                           opcode & 0xff, opcode >> 8 };
    queue_event(ev, sizeof ev);
}

/* a page's end: Connection Complete, status 0x04 (Page Timeout) or 0x02
 * (cancelled: Unknown Connection Identifier) */
static void page_end(const uint8_t *addr, uint8_t status)
{
    uint8_t ev[2 + 1 + 11] = { BT_H4_EVENT, 0x03, 11, status, 0, 0 };
    memcpy(ev + 6, addr, 6);
    ev[12] = 1;                 /* ACL */
    queue_event(ev, sizeof ev);
}

static void answer(uint16_t opcode, const uint8_t *p, uint8_t plen)
{
    uint8_t r[1 + 64] = { 0 };     /* status 0, then the read's data */
    size_t n = 1;

    switch (opcode)
    {
        case 0x1001:    /* Read Local Version Information */
            r[1] = 0x07;            /* HCI 4.1 */
            r[2] = 0x00; r[3] = 0x01;
            r[4] = 0x07;            /* LMP 4.1 */
            r[5] = 0x0f; r[6] = 0x00;   /* Broadcom */
            r[7] = 0x0b; r[8] = 0x41;
            n = 9;
            break;
        case 0x1002:    /* Read Local Supported Commands */
            memset(r + 1, 0xff, 64);
            n = 65;
            break;
        case 0x1003:    /* Read Local Supported Features */
            memcpy(r + 1, features, 8);
            n = 9;
            break;
        case 0x1004:    /* Read Local Extended Features */
            r[1] = plen ? p[0] : 0;
            r[2] = 1;               /* max page */
            if (r[1] == 0)
                memcpy(r + 3, features, 8);
            else if (r[1] == 1)
                r[3] = 0x01;        /* host SSP */
            n = 11;
            break;
        case 0x1005:    /* Read Buffer Size */
            r[1] = 1021 & 0xff; r[2] = 1021 >> 8;   /* ACL length */
            r[3] = 64;                              /* SCO length */
            r[4] = 8; r[5] = 0;                     /* ACL packets */
            r[6] = 1; r[7] = 0;                     /* SCO packets */
            n = 8;
            break;
        case 0x1009:    /* Read BD_ADDR */
            memcpy(r + 1, bd_addr, 6);
            n = 7;
            break;
        case 0x0c23:    /* Read Class of Device */
            n = 4;
            break;
        case 0x0c18:    /* Read Page Timeout */
        case 0x0c1b:    /* Read Page Scan Activity (and the rest zero) */
            r[1] = 0x00; r[2] = 0x20;
            n = 5;
            break;
        case 0x0c58:    /* Read Inquiry Response Transmit Power Level */
            n = 2;
            break;
        default:
            break;
    }
    command_complete(opcode, r, n);
}

/* --- B-T10's fake headphones ------------------------------------------ *
 * Enough of a pair of A2DP headphones for Bluedroid to connect, configure
 * and start a stream, and for a power-off to find a link to take down:
 * the link (authentication and encryption just succeed: no keys here),
 * L2CAP's signalling, an SDP record for an A2DP sink, AVDTP's signals
 * for one SBC sink endpoint, and the media packets, counted and dropped.
 * AVRCP (AVCTP) is refused. Called under f.lock. */

static void event(uint8_t code, const uint8_t *p, size_t n)
{
    uint8_t ev[3 + 255];
    ev[0] = BT_H4_EVENT;
    ev[1] = code;
    ev[2] = n;
    memcpy(ev + 3, p, n);
    queue_event(ev, 3 + n);
}

static void put16(uint8_t *p, uint16_t v)
{
    p[0] = v & 0xff;
    p[1] = v >> 8;
}

static uint16_t get16(const uint8_t *p)
{
    return p[0] | (p[1] << 8);
}

/* an L2CAP frame to the host, in one ACL packet */
static void hs_send(uint16_t cid, const uint8_t *p, size_t n)
{
    uint8_t pkt[1 + 4 + 4 + 200];
    if (n > 200)
        return;
    pkt[0] = BT_H4_ACL;
    put16(pkt + 1, HS_HANDLE | (0x2 << 12));    /* start, flushable */
    put16(pkt + 3, 4 + n);
    put16(pkt + 5, n);
    put16(pkt + 7, cid);
    memcpy(pkt + 9, p, n);
    queue_event(pkt, 9 + n);
}

static void hs_signal(uint8_t code, uint8_t id, const uint8_t *p, size_t n)
{
    uint8_t s[4 + 64];
    s[0] = code;
    s[1] = id;
    put16(s + 2, n);
    memcpy(s + 4, p, n);
    hs_send(0x0001, s, 4 + n);
}

static void hs_reset(void)
{
    memset(&hs, 0, sizeof hs);
    hs.next_cid = 0x0040;
}

static void hs_link_up(const uint8_t *addr)
{
    hs_reset();
    hs.link = true;
    memcpy(hs.addr, addr, 6);
    hs_connects++;
    uint8_t p[11] = { 0 };
    put16(p + 1, HS_HANDLE);
    memcpy(p + 3, addr, 6);
    p[9] = 1;                   /* ACL */
    event(0x03, p, sizeof p);   /* Connection Complete */
}

static void hs_link_down(uint8_t reason)
{
    if (!hs.link)
        return;
    uint8_t p[4] = { 0 };
    put16(p + 1, HS_HANDLE);
    p[3] = reason;
    hs_reset();
    event(0x05, p, sizeof p);   /* Disconnection Complete */
}

/* the link's commands; false: not ours, answer() does it */
static bool hs_command(uint16_t op, const uint8_t *p, uint8_t n)
{
    uint8_t e[16] = { 0 };
    bool ours = n >= 2 && (get16(p) & 0x0fff) == HS_HANDLE && hs.link;
    switch (op)
    {
        case 0x0406:    /* Disconnect */
            if (!ours)
                return false;
            command_status(op, 0);
            hs_link_down(0x16); /* by the local host */
            return true;
        case 0x0411:    /* Authentication Requested */
            if (!ours)
                return false;
            command_status(op, 0);
            put16(e + 1, HS_HANDLE);
            event(0x06, e, 3);  /* Authentication Complete */
            return true;
        case 0x0413:    /* Set Connection Encryption */
            if (!ours)
                return false;
            command_status(op, 0);
            put16(e + 1, HS_HANDLE);
            e[3] = n >= 3 ? p[2] : 1;
            event(0x08, e, 4);  /* Encryption Change */
            return true;
        case 0x041b:    /* Read Remote Supported Features */
            if (!ours)
                return false;
            command_status(op, 0);
            put16(e + 1, HS_HANDLE);
            memcpy(e + 3, features, 8);
            event(0x0b, e, 11);
            return true;
        case 0x041c:    /* Read Remote Extended Features */
            if (!ours)
                return false;
            command_status(op, 0);
            put16(e + 1, HS_HANDLE);
            e[3] = n >= 3 ? p[2] : 0;
            e[4] = 1;
            if (e[3] == 0)
                memcpy(e + 5, features, 8);
            else
                e[5] = 0x01;    /* host SSP */
            event(0x23, e, 13);
            return true;
        case 0x041d:    /* Read Remote Version Information */
            if (!ours)
                return false;
            command_status(op, 0);
            put16(e + 1, HS_HANDLE);
            e[3] = 0x07;
            put16(e + 4, 0x000f);
            event(0x0c, e, 8);
            return true;
        case 0x0419:    /* Remote Name Request */
        {
            if (n < 6 || !hs.link || memcmp(p, hs.addr, 6))
                return false;
            command_status(op, 0);
            uint8_t r[1 + 6 + 248] = { 0 };
            memcpy(r + 1, hs.addr, 6);
            strcpy((char *)r + 7, "Fake Headphones");
            event(0x07, r, sizeof r);
            return true;
        }
        case 0x080b:    /* Switch Role */
            if (n < 7 || !hs.link)
                return false;
            command_status(op, 0);
            memcpy(e + 1, hs.addr, 6);
            e[7] = p[6];
            event(0x12, e, 8);  /* Role Change */
            return true;
        case 0x0803:    /* Sniff Mode */
        case 0x0804:    /* Exit Sniff Mode */
            if (!ours)
                return false;
            command_status(op, 0);
            put16(e + 1, HS_HANDLE);
            e[3] = op == 0x0803 ? 2 : 0;
            put16(e + 4, op == 0x0803 ? 0x0320 : 0);
            event(0x14, e, 6);  /* Mode Change */
            return true;
        default:
            return false;
    }
}

static int hs_chan_by_cid(uint16_t cid)
{
    for (int i = 0; i < CHANS; i++)
        if (hs.chan[i].used && hs.chan[i].cid == cid)
            return i;
    return -1;
}

/* SDP: one record, an A2DP sink (AVDTP 1.3, A2DP 1.3, headphones) */
static void hs_sdp(int c, const uint8_t *p, size_t n)
{
    if (n < 5 || (p[0] != 0x06 && p[0] != 0x02 && p[0] != 0x04))
        return;     /* ServiceSearchAttribute, (B-T16) ServiceSearch and
                     * ServiceAttribute, the Device ID query's two */
    bool sink = false, pnp = false;
    for (size_t i = 5; i + 2 < n; i++)
    {
        if (p[i] == 0x19 && p[i + 1] == 0x11 && p[i + 2] == 0x0b)
            sink = true;
        if (p[i] == 0x19 && p[i + 1] == 0x12 && p[i + 2] == 0x00)
            pnp = true;
    }
    /* B-T16: the Device ID (PnP Information): Apple's vendor (0x004c,
     * source Bluetooth SIG) as AirPods, else another maker's */
    static uint8_t di[] = {
        0x35, 0,
        0x35, 0,
        0x09, 0x00, 0x00, 0x0a, 0x00, 0x01, 0x00, 0x02,  /* handle */
        0x09, 0x00, 0x01, 0x35, 0x03, 0x19, 0x12, 0x00,  /* PnP Information */
        0x09, 0x02, 0x00, 0x09, 0x01, 0x03,              /* spec 1.3 */
        0x09, 0x02, 0x01, 0x09, 0x00, 0x4c,              /* vendor */
        0x09, 0x02, 0x02, 0x09, 0x20, 0x14,              /* product */
        0x09, 0x02, 0x03, 0x09, 0x01, 0x00,              /* version */
        0x09, 0x02, 0x04, 0x28, 0x01,                    /* primary */
        0x09, 0x02, 0x05, 0x09, 0x00, 0x01,              /* source: SIG */
    };
    di[1] = sizeof di - 2;
    di[3] = sizeof di - 4;
    di[31] = hs_apple ? 0x4c : 0x0a;                     /* else CSR's */
    if (p[0] == 0x02)               /* the handles: the Device ID's */
    {
        bool di_rec = pnp && hs_apple != 3;
        uint8_t r[5 + 4 + 4 + 1] = { 0x03, p[1], p[2], 0, 9 };
        r[6] = di_rec;                  /* total */
        r[8] = di_rec;                  /* in this answer */
        if (di_rec)
        {
            static const uint8_t h[4] = { 0x00, 0x01, 0x00, 0x02 };
            memcpy(r + 9, h, 4);
        }
        else
            r[4] = 5;
        size_t rn = di_rec ? 14 : 10;
        r[rn - 1] = 0;                  /* no continuation */
        hs_send(hs.chan[c].host_cid, r, rn);
        return;
    }
    if (p[0] == 0x04)               /* the Device ID record's attributes */
    {
        size_t ln = sizeof di - 2;      /* one record, not a list of them */
        uint8_t r[5 + 2 + sizeof di + 1];
        r[0] = 0x05;
        r[1] = p[1];
        r[2] = p[2];
        r[3] = (2 + ln + 1) >> 8;
        r[4] = (2 + ln + 1) & 0xff;
        r[5] = ln >> 8;
        r[6] = ln & 0xff;
        memcpy(r + 7, di + 2, ln);
        r[7 + ln] = 0;
        hs_send(hs.chan[c].host_cid, r, 8 + ln);
        return;
    }
    if (pnp)
    {
        uint8_t r[5 + 2 + sizeof di + 1];
        r[0] = 0x07;
        r[1] = p[1];
        r[2] = p[2];
        r[3] = (2 + sizeof di + 1) >> 8;
        r[4] = (2 + sizeof di + 1) & 0xff;
        r[5] = sizeof di >> 8;
        r[6] = sizeof di & 0xff;
        memcpy(r + 7, di, sizeof di);
        r[7 + sizeof di] = 0;
        hs_send(hs.chan[c].host_cid, r, 8 + sizeof di);
        return;
    }
    static uint8_t rec[] = {
        0x35, 0,                        /* the lists */
        0x35, 0,                        /* the record */
        0x09, 0x00, 0x00, 0x0a, 0x00, 0x01, 0x00, 0x01,  /* handle */
        0x09, 0x00, 0x01, 0x35, 0x03, 0x19, 0x11, 0x0b,  /* AudioSink */
        0x09, 0x00, 0x04, 0x35, 0x10,                    /* protocols */
            0x35, 0x06, 0x19, 0x01, 0x00, 0x09, 0x00, 0x19,  /* L2CAP 25 */
            0x35, 0x06, 0x19, 0x00, 0x19, 0x09, 0x01, 0x03,  /* AVDTP 1.3 */
        0x09, 0x00, 0x09, 0x35, 0x08,                    /* profiles */
            0x35, 0x06, 0x19, 0x11, 0x0d, 0x09, 0x01, 0x03,  /* A2DP 1.3 */
    };
    rec[1] = sizeof rec - 2;
    rec[3] = sizeof rec - 4;
    static const uint8_t none[] = { 0x35, 0x00 };
    const uint8_t *l = sink ? rec : none;
    size_t ln = sink ? sizeof rec : sizeof none;
    uint8_t r[5 + 2 + sizeof rec + 1];
    r[0] = 0x07;
    r[1] = p[1];                /* transaction */
    r[2] = p[2];
    r[3] = (2 + ln + 1) >> 8;
    r[4] = (2 + ln + 1) & 0xff;
    r[5] = ln >> 8;
    r[6] = ln & 0xff;
    memcpy(r + 7, l, ln);
    r[7 + ln] = 0;              /* no continuation */
    hs_send(hs.chan[c].host_cid, r, 8 + ln);
}

/* AVDTP's signals, one SBC sink endpoint (SEID 1) */
static void hs_avdtp(int c, const uint8_t *p, size_t n)
{
    if (n < 2)
        return;
    uint8_t tl = p[0] & 0xf0, sig = p[1] & 0x3f;
    if ((p[0] & 0x03) != 0)     /* not a command (or fragmented) */
        return;
    uint8_t r[2 + 16] = { tl | 0x02, sig };    /* accept */
    size_t rn = 2;
    switch (sig)
    {
        case 0x01:  /* DISCOVER */
            r[2] = 1 << 2;                      /* SEID 1, not in use */
            r[3] = (0 << 4) | (1 << 3);         /* audio, sink */
            rn = 4;
            break;
        case 0x02:  /* GET_CAPABILITIES */
        case 0x0c:  /* GET_ALL_CAPABILITIES */
        {
            static const uint8_t caps[] = {
                0x01, 0x00,                     /* media transport */
                0x07, 0x06, 0x00, 0x00,         /* codec: audio, SBC */
                0xff, 0xff, 2, 53,              /* everything, bitpool */
            };
            memcpy(r + 2, caps, sizeof caps);
            rn = 2 + sizeof caps;
            break;
        }
        case 0x06:  /* OPEN */
            hs.avdtp_open = true;
            break;
        case 0x07:  /* START */
            hs.streaming = true;
            hs_streams++;
            break;
        case 0x09:  /* SUSPEND */
            hs.streaming = false;
            break;
        case 0x08:  /* CLOSE */
        case 0x0a:  /* ABORT */
            hs.avdtp_open = hs.streaming = false;
            break;
        default:    /* SET_CONFIGURATION, DELAYREPORT, the rest: accepted */
            break;
    }
    hs_send(hs.chan[c].host_cid, r, rn);
}

/* B-T16: AAP, as AirPods answer it: the handshake, then (once asked
 * for notifications) the pods' state, now and on each change */
static int aap_chan(void)
{
    for (int i = 0; i < CHANS; i++)
        if (hs.chan[i].used && hs.chan[i].psm == AAP_PSM)
            return i;
    return -1;
}

static void aap_send_ear(void)
{
    int c = aap_chan();
    if (c < 0 || !aap_notifying)
        return;
    uint8_t e[8] = { 0x04, 0x00, 0x04, 0x00, 0x06, 0x00, ear_p, ear_s };
    hs_send(hs.chan[c].host_cid, e, sizeof e);
}

static void hs_aap(int c, const uint8_t *p, size_t n)
{
    if (n >= 6 && p[0] == 0x00 && p[4] == 0x01)
        aap_handshakes++;               /* no answer needed */
    else if (n >= 6 && p[0] == 0x04 && p[4] == 0x0f)
    {
        aap_notify_reqs++;
        aap_notifying = true;
        /* a battery packet first, as AirPods send theirs: not ear's */
        uint8_t b[12] = { 0x04, 0x00, 0x04, 0x00, 0x04, 0x00, 0x01,
                          0x04, 0x01, 0x64, 0x02, 0x01 };
        hs_send(hs.chan[c].host_cid, b, sizeof b);
        aap_send_ear();
    }
}

static void hs_l2cap_signal(const uint8_t *p, size_t n)
{
    while (n >= 4)
    {
        uint8_t code = p[0], id = p[1];
        uint16_t len = get16(p + 2);
        const uint8_t *d = p + 4;
        if (4u + len > n)
            return;
        uint8_t r[16] = { 0 };
        switch (code)
        {
            case 0x02:  /* Connection Request: PSM, source CID */
            {
                uint16_t psm = get16(d), scid = get16(d + 2);
                int c = -1;
                for (int i = 0; i < CHANS && c < 0; i++)
                    if (!hs.chan[i].used)
                        c = i;
                bool ok = c >= 0 && (psm == 0x0001 || psm == 0x0019 ||
                                     (psm == AAP_PSM && hs_apple == 1));
                put16(r + 2, scid);
                if (ok)
                {
                    hs.chan[c].used = true;
                    hs.chan[c].psm = psm;
                    hs.chan[c].cid = hs.next_cid++;
                    hs.chan[c].host_cid = scid;
                    put16(r, hs.chan[c].cid);
                    if (psm == AAP_PSM)
                    {
                        aap_opens++;
                        aap_notifying = false;
                    }
                }
                put16(r + 4, ok ? 0 : 0x0002);  /* else PSM not supported */
                hs_signal(0x03, id, r, 8);
                if (ok)
                {
                    uint8_t q[4] = { 0 };       /* our configuration: none */
                    put16(q, scid);
                    hs_signal(0x04, ++hs.sig_id, q, 4);
                }
                break;
            }
            case 0x04:  /* Configuration Request: ours, flags, options */
            {
                int c = hs_chan_by_cid(get16(d));
                put16(r, c >= 0 ? hs.chan[c].host_cid : 0);
                hs_signal(0x05, id, r, 6);      /* success, no options */
                break;
            }
            case 0x06:  /* Disconnection Request: ours, theirs */
            {
                int c = hs_chan_by_cid(get16(d));
                memcpy(r, d, 4);
                hs_signal(0x07, id, r, 4);
                if (c >= 0)
                {
                    if (hs.chan[c].psm == 0x0019)
                        hs.avdtp_open = hs.streaming = false;
                    hs.chan[c].used = false;
                }
                break;
            }
            case 0x08:  /* Echo Request */
                hs_signal(0x09, id, NULL, 0);
                break;
            case 0x0a:  /* Information Request */
            {
                uint16_t type = get16(d);
                put16(r, type);
                put16(r + 2, 0);                /* success */
                size_t rn = 4;
                if (type == 2)
                    rn = 8;                     /* no extended features */
                else if (type == 3)
                {
                    r[4] = 0x02;                /* signalling only */
                    rn = 12;
                }
                else
                    put16(r + 2, 1);            /* not supported */
                hs_signal(0x0b, id, r, rn);
                break;
            }
            default:    /* responses to ours, and the rest: ignored */
                break;
        }
        p += 4 + len;
        n -= 4 + len;
    }
}

static void hs_frame(const uint8_t *p, size_t n)
{
    if (n < 4)
        return;
    uint16_t cid = get16(p + 2);
    p += 4;
    n -= 4;
    if (cid == 0x0001)
    {
        hs_l2cap_signal(p, n);
        return;
    }
    int c = hs_chan_by_cid(cid);
    if (c < 0)
        return;
    if (hs.chan[c].psm == 0x0001)
        hs_sdp(c, p, n);
    else if (hs.chan[c].psm == AAP_PSM)
        hs_aap(c, p, n);
    else
    {
        /* AVDTP: the first channel signals, the next one is the media */
        int first = -1;
        for (int i = 0; i < CHANS; i++)
            if (hs.chan[i].used && hs.chan[i].psm == 0x0019 &&
                (first < 0 || hs.chan[i].cid < hs.chan[first].cid))
                first = i;
        if (c == first)
            hs_avdtp(c, p, n);
        else
            hs_media++;
    }
}

/* an ACL packet from the host: its credit back, then the frame */
static void hs_acl(const uint8_t *p, size_t n)
{
    uint16_t hdr = get16(p);
    size_t len = get16(p + 2);
    uint8_t e[5] = { 1 };
    put16(e + 1, hdr & 0x0fff);
    put16(e + 3, 1);
    event(0x13, e, 5);          /* Number Of Completed Packets */
    if ((hdr & 0x0fff) != HS_HANDLE || !hs.link)
        return;
    p += 4;
    if (((hdr >> 12) & 0x3) != 0x1)     /* a start */
    {
        hs.acl_len = 0;
        hs.acl_want = len >= 2 ? 4 + get16(p) : 0;
    }
    if (hs.acl_len + len > sizeof hs.acl)
    {
        hs.acl_want = 0;        /* too big for us (media): counted only */
        hs_media++;
        return;
    }
    memcpy(hs.acl + hs.acl_len, p, len);
    hs.acl_len += len;
    if (hs.acl_want && hs.acl_len >= hs.acl_want)
    {
        hs_frame(hs.acl, hs.acl_want);
        hs.acl_want = 0;
    }
    (void)n;
}

/* the test's: the headphones on or off, and what they've seen */
void quaver_bt_fake_odd(uint16_t opcode, int how)
{
    odd_op = opcode;
    odd_how = how;
}

void quaver_bt_fake_chatter(bool on)
{
    chatter = on;
    if (on && f.thread)
        semaphore_release(&f.ready);
}

unsigned long quaver_bt_fake_chatter_sent(void)
{
    return chatter_sent;
}

void quaver_bt_fake_headset(bool on)
{
    hs_on = on;
    if (!on && f.thread)
    {
        mutex_lock(&f.lock);
        hs_link_down(0x13);     /* the remote user ended it */
        mutex_unlock(&f.lock);
    }
}

void quaver_bt_fake_apple(int mode)
{
    hs_apple = mode;
}

void quaver_bt_fake_ear(int primary, int secondary)
{
    ear_p = primary;
    ear_s = secondary;
    if (!f.thread)
        return;                         /* sent once asked, when it's on */
    mutex_lock(&f.lock);
    if (hs.link)
        aap_send_ear();
    mutex_unlock(&f.lock);
}

void quaver_bt_fake_headset_stats(struct quaver_bt_fake_stats *s)
{
    s->aap_opens = aap_opens;
    s->aap_handshakes = aap_handshakes;
    s->aap_notify_reqs = aap_notify_reqs;
    s->link = hs.link;
    s->open = hs.avdtp_open;
    s->streaming = hs.streaming;
    s->media = hs_media;
    s->connects = hs_connects;
    s->streams = hs_streams;
}

static void fake_thread(void)
{
    while (!f.stopping)
    {
        int wait = TIMEOUT_BLOCK;
        uint8_t timed_out[6];
        bool ended = false;
        mutex_lock(&f.lock);
        if (f.page_addr[6])
        {
            long left = f.page_due - current_tick;
            if (left <= 0 && hs_on)
            {
                f.page_addr[6] = 0;
                hs_link_up(f.page_addr);
                mutex_unlock(&f.lock);
                continue;
            }
            if (left <= 0)
            {
                memcpy(timed_out, f.page_addr, 6);
                f.page_addr[6] = 0;
                ended = true;
            }
            else
                wait = left;
        }
        mutex_unlock(&f.lock);
        if (ended)
            page_end(timed_out, 0x04);  /* wakes this thread for it */
        if (chatter)
        {
            /* Number Of Completed Packets, no handles: nothing to do.
             * One each pass, the next a tick later: through the stack's
             * disable and deinit, as AirPods' traffic goes on (B-T23's
             * PANIC: a packet handled after deinit freed the receive
             * queue). Gentler (only while the ring was half empty) never
             * hit that window in the sim */
            static const uint8_t nocp[] = { BT_H4_EVENT, 0x13, 1, 0 };
            queue_event(nocp, sizeof nocp);
            chatter_sent++;
            wait = 1;
        }
        semaphore_wait(&f.ready, wait);
        for (;;)
        {
            struct event e;
            mutex_lock(&f.lock);
            if (f.stopping || f.count == 0)
            {
                mutex_unlock(&f.lock);
                break;
            }
            e = f.ring[f.head];
            f.head = (f.head + 1) % EVENTS;
            f.count--;
            mutex_unlock(&f.lock);
            if (f.ops && f.ops->recv)
                f.ops->recv(e.data, e.len);
        }
    }
    /* returns, not thread_exit(): the sim frees a thread's context only
     * on return (firmware/asm/thread-unix.c) */
}

/* The sim always has its controller. (B-T01's bring-up extras,
 * bt_hci_open_ex() and the synchronous calls, are the player's only:
 * Bluedroid doesn't use them.) */
bool bt_hci_present(void)
{
    return true;
}

bool bt_hci_is_open(void)
{
    return f.thread != 0;
}

/* B-T13: the steps, as the player's open names them; and a way to see a
 * failed on in the sim: /.rockbox/bluetooth/fake-fail on the card makes
 * the patch download fail, as a refused record would */
#define FAKE_FAIL "/.rockbox/bluetooth/fake-fail"
static const char *last_step = "none";
static bt_hci_step_fn step_log;

void bt_hci_set_step_log(bt_hci_step_fn fn)
{
    step_log = fn;
}

const char *bt_hci_last_step(void)
{
    return last_step;
}

const char *bt_hci_summary(void)
{
    return file_exists(FAKE_FAIL) ? "try 1: patch: writing: -5 (fake)"
                                  : "try 1: open: 0; the fake controller";
}

static void step_begin(const char *what)
{
    last_step = what;
    if (step_log)
        step_log(what);
}

int bt_hci_open(const struct bt_hci_ops *ops)
{
    if (f.thread)
        return BT_ERR_STATE;
    step_begin("power on");
    step_begin("patch: writing");
    if (file_exists(FAKE_FAIL))
    {
        if (step_log)
            step_log("patch: record 1 (op fc4c) failed: -6, status 12 (fake)");
        return BT_ERR_PATCH;
    }
    step_begin("rx thread");
    memset(&f, 0, sizeof f);
    hs_reset();
    f.ring = ring_buf;
    f.ops = ops;
    mutex_init(&f.lock);
    semaphore_init(&f.ready, EVENTS, 0);
    f.thread = create_thread(fake_thread, fake_stack, sizeof fake_stack, 0,
                             "bt fake hci" IF_PRIO(, PRIORITY_REALTIME + 2)
                             IF_COP(, CPU));
    if (!f.thread)
    {
        memset(&f, 0, sizeof f);
        return BT_ERR_NO_MEM;
    }
    printf("bt fake: controller on\n");
    step_begin("open");
    return 0;
}

void bt_hci_close(void)
{
    if (!f.thread)
        return;
    f.stopping = true;
    semaphore_release(&f.ready);
    thread_wait(f.thread);
    printf("bt fake: controller off after %lu commands\n", f.commands);
    memset(&f, 0, sizeof f);
    hs_reset();
}

bool bt_hci_can_send(void)
{
    return f.thread && f.count < EVENTS - 1;
}

int bt_hci_send(const uint8_t *h4, size_t len)
{
    if (!f.thread)
        return BT_ERR_STATE;
    if (len < 1)
        return BT_ERR_FORMAT;
    if (h4[0] == BT_H4_ACL)
    {
        if (len < 5 || len < 5u + (h4[3] | (h4[4] << 8)))
            return BT_ERR_FORMAT;
        mutex_lock(&f.lock);
        hs_acl(h4 + 1, len - 1);
        mutex_unlock(&f.lock);
        return 0;
    }
    if (h4[0] != BT_H4_COMMAND)
        return 0;               /* SCO: none here, dropped */
    if (len < 4 || len < 4u + h4[3])
        return BT_ERR_FORMAT;
    uint16_t opcode = h4[1] | (h4[2] << 8);
    f.commands++;
    if (odd_how && opcode == odd_op)
    {
        if (odd_how == 1)
            command_status(opcode, 0x01);
        return 0;
    }
    mutex_lock(&f.lock);
    bool done = hs_command(opcode, h4 + 4, h4[3]);
    mutex_unlock(&f.lock);
    if (done)
        return 0;
    if (opcode == 0x0c35)       /* Host Number Of Completed Packets: */
        return 0;               /* the host's credits, no answer */
    /* the rest of link control (OGF 1) answers with a status: the result
     * would come later, in its own event, and here never does */
    if (opcode == 0x0405 && h4[3] >= 6)     /* Create Connection */
    {
        command_status(opcode, 0);
        mutex_lock(&f.lock);
        memcpy(f.page_addr, h4 + 4, 6);
        f.page_addr[6] = 1;
        f.page_due = current_tick + (hs_on ? PAGE_FOUND : PAGE_TIME);
        mutex_unlock(&f.lock);
        semaphore_release(&f.ready);    /* the thread times it */
        return 0;
    }
    if (opcode == 0x0408 && h4[3] >= 6)     /* Create Connection Cancel */
    {
        uint8_t r[7] = { 0 };
        memcpy(r + 1, h4 + 4, 6);
        mutex_lock(&f.lock);
        bool paging = f.page_addr[6] && !memcmp(f.page_addr, h4 + 4, 6);
        if (paging)
            f.page_addr[6] = 0;
        mutex_unlock(&f.lock);
        r[0] = paging ? 0 : 0x02;
        command_complete(opcode, r, sizeof r);
        if (paging)
            page_end(h4 + 4, 0x02);
        return 0;
    }
    if ((opcode >> 10) == 0x01 && opcode != 0x0402 /* Inquiry Cancel */ &&
        opcode != 0x040b /* Link Key Request Reply */ &&
        opcode != 0x040c /* Link Key Request Negative Reply */)
        command_status(opcode, 0);
    else
        answer(opcode, h4 + 4, h4[3]);
    return 0;
}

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
 * real controller's do; nothing ever connects. Answers go out from its own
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
#include <stdio.h>
#include <string.h>
#include "bt_hci_transport.h"

#define EVENTS      16      /* answers waiting */
#define EVENT_MAX   (2 + 255)
#define STACK_SIZE  (16 * 1024)
/* nothing answers a page here: Create Connection ends as a real
 * controller's does when the device isn't there, with Page Timeout, but
 * sooner than B-T07's 10 s */
#define PAGE_TIME   (3 * HZ)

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

int bt_hci_open(const struct bt_hci_ops *ops)
{
    if (f.thread)
        return BT_ERR_STATE;
    memset(&f, 0, sizeof f);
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
    if (h4[0] != BT_H4_COMMAND)
        return 0;               /* ACL/SCO: no link, dropped */
    if (len < 4 || len < 4u + h4[3])
        return BT_ERR_FORMAT;
    uint16_t opcode = h4[1] | (h4[2] << 8);
    f.commands++;
    /* the rest of link control (OGF 1) answers with a status: the result
     * would come later, in its own event, and here never does */
    if (opcode == 0x0405 && h4[3] >= 6)     /* Create Connection */
    {
        command_status(opcode, 0);
        mutex_lock(&f.lock);
        memcpy(f.page_addr, h4 + 4, 6);
        f.page_addr[6] = 1;
        f.page_due = current_tick + PAGE_TIME;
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

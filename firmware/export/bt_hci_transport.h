/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * quaver (B-T01): a Bluetooth controller's HCI transport, H4 framing over a
 * UART, for the host stack (Bluedroid, B-T03) to sit on. One controller,
 * one user at a time. Built with QUAVER_BLUETOOTH. The target implements
 * it (HW4 Eros Q: firmware/target/mips/ingenic_x1000/erosqnative/
 * bt-erosqnative.c); the simulator has a fake controller behind it.
 *
 * Packets are whole H4 packets, the type byte first (1 command, 2 ACL,
 * 3 SCO, 4 event; Bluetooth Core, Vol 4, Part A).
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
#ifndef BT_HCI_TRANSPORT_H
#define BT_HCI_TRANSPORT_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

/* H4 packet types */
#define BT_H4_COMMAND   0x01
#define BT_H4_ACL       0x02
#define BT_H4_SCO       0x03
#define BT_H4_EVENT     0x04

/* HCI events the transport itself looks at */
#define BT_EVT_COMMAND_COMPLETE 0x0e
#define BT_EVT_COMMAND_STATUS   0x0f

/* Results: 0 or more is success (a length, where one is returned) */
enum {
    BT_OK           = 0,
    BT_ERR_NO_HW    = -1,   /* no supported controller on this player */
    BT_ERR_TIMEOUT  = -2,   /* no answer in time */
    BT_ERR_IO       = -3,   /* the UART couldn't send (CTS held off) */
    BT_ERR_FORMAT   = -4,   /* a packet that doesn't parse, or too big */
    BT_ERR_PATCH    = -5,   /* the patch file is missing, malformed or refused */
    BT_ERR_STATUS   = -6,   /* the controller answered with an error status */
    BT_ERR_STATE    = -7,   /* not open (or already) */
    BT_ERR_NO_MEM   = -8,   /* no memory for the patch or the RX thread */
};

/* The largest packet delivered: an ACL packet of up to 1021 bytes (the
 * controller says its own limit in Read Buffer Size), an event up to 255 */
#define BT_HCI_MAX_PACKET   (1 + 4 + 1021)
#define BT_HCI_MAX_EVENT    (2 + 255)

/* The patch the transport loads at open (a .hcd: the controller's vendor
 * command records), from the card */
#define BT_HCI_PATCH_FILE   "/.rockbox/bluetooth/BCM43430A1.hcd"

/* --- for the host stack ------------------------------------------------- */

struct bt_hci_ops {
    /* One whole H4 packet, type byte first, from the transport's RX
     * thread (never an interrupt). The buffer is valid only during the
     * call: copy it. While this runs, the controller waits (RTS/CTS). */
    void (*recv)(const uint8_t *h4, size_t len);
    /* Optional (may be NULL): called after a send has finished if
     * bt_hci_can_send() said false meanwhile */
    void (*can_send)(void);
};

/* A supported controller is fitted (on the Eros Q: hardware revision 4) */
bool bt_hci_present(void);

/* Powers the controller on, resets it, loads the patch (BT_HCI_PATCH_FILE;
 * without it the controller runs its ROM), resets it again and switches to
 * the operating baud, then starts delivering packets to ops->recv. On 0 the
 * controller is patched and idle: the host's own HCI_Reset is fine. On an
 * error it's powered off again. Blocks for a few seconds. */
int bt_hci_open(const struct bt_hci_ops *ops);

/* Powers it off, clean: the RX thread stopped (no callbacks after this
 * returns), the UART stopped and its pins left as inputs, BT_REG_ON and
 * BT_PWR low. Nothing powers the chip until the next open. */
void bt_hci_close(void);

/* False only while another send is in flight */
bool bt_hci_can_send(void);

/* One whole H4 packet, type byte first. Blocks until it's out; safe from
 * any thread (not an interrupt). 0 or an error. */
int bt_hci_send(const uint8_t *h4, size_t len);

bool bt_hci_is_open(void);

/* --- bring-up and tests (B-T01) ----------------------------------------- */

/* How to power and talk to the controller. The defaults are what's
 * expected; the others let a test try them on the hardware. */
struct bt_hci_options {
    bool flow_control;      /* RTS/CTS (default true) */
    bool bt_pwr;            /* drive BT_PWR high while on, with BT_REG_ON
                               (default true; off is always both low) */
    int  baud;              /* the operating baud after the patch, 0: stay
                               at 115200 (default 3000000; the UART takes
                               115200, 1500000, 2000000, 3000000, 4000000) */
    /* B-T13, as the original firmware powers it; zero is the default, so
     * an initializer that leaves them out gets it: */
    bool no_sleep_clock;    /* without the 32.768 kHz sleep clock (LPO) out
                               to the chip while on */
    bool no_bt_wake;        /* HOST_WAKE_BT left low (it's held high while
                               on, so the controller never sleeps its UART) */
    int  boot_ms;           /* after BT_REG_ON, before the first reset; 0:
                               200 */
};
void bt_hci_default_options(struct bt_hci_options *o);

/* Steps of the open, for a progress line. May be NULL. */
typedef void (*bt_hci_step_fn)(const char *step);

/* bt_hci_open() with options, a progress callback and the patch given (NULL:
 * none). With ops NULL there's no RX thread: the caller reads with
 * bt_hci_receive() and bt_hci_command() instead. */
int bt_hci_open_ex(const struct bt_hci_ops *ops, const struct bt_hci_options *opt,
                   const uint8_t *patch, size_t patch_len, bt_hci_step_fn step);

/* Every packet in and out (type, then header and payload), for a log: out
 * is true for what the host sent. May be NULL. Called in the thread that
 * sends or receives. */
typedef void (*bt_hci_trace_fn)(bool out, uint8_t type,
                                const uint8_t *data, size_t len);
void bt_hci_set_trace(bt_hci_trace_fn fn);

/* B-T13: bt_hci_open() tries again rather than give up: a longer boot
 * and BT_PWR the other way if the controller doesn't answer, the ROM
 * firmware if the patch is refused, 2 Mbaud and then 115200 if the switch
 * to 3 Mbaud fails. summary(): what the last open did, one line for a log
 * ("try 1: reset: -2 (timeout); try 2: open; patched, 3000000 baud,
 * sleep clock on, BT_PWR off") */
const char *bt_hci_summary(void);

/* B-T13: why an open failed. last_step(): the step the last open was on
 * when it returned ("hardware", "patch file", "power on", "reset",
 * "patch: download mode", "patch: writing", "reset (patched)", "baud",
 * "version", "rx thread"; "open" once open), for the stack to log and
 * show. set_step_log(): each of those as it starts, and a few details
 * ("patch: 118 records", "version: ..."), from every open, for a debug
 * log; NULL for none. Called in the opening thread. */
const char *bt_hci_last_step(void);
void bt_hci_set_step_log(bt_hci_step_fn fn);

/* The baud in use now */
int bt_hci_baud(void);

/* Opened without ops only: one whole packet (its type in *type, header and
 * payload in buf): the length, 0 if nothing came within timeout (ticks), or
 * an error (a packet longer than size is read and dropped: BT_ERR_FORMAT) */
int bt_hci_receive(uint8_t *type, uint8_t *buf, size_t size, int timeout);

/* Opened without ops only: a command and its Command Complete (the return
 * parameters, status first, copied to ret) or Command Status (its status in
 * ret[0]), other packets skipped. The number of return bytes, or an error;
 * BT_ERR_STATUS if the status isn't 0 (ret still filled). */
int bt_hci_command(uint16_t opcode, const uint8_t *params, uint8_t plen,
                   uint8_t *ret, size_t retsize, int timeout);

#endif /* BT_HCI_TRANSPORT_H */

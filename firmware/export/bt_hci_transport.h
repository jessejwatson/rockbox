/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * quaver (B-T01): a Bluetooth controller's HCI transport, H4 framing over a
 * UART, whatever host stack sits on it later. One controller, one user at a
 * time. The target implements it (HW4 Eros Q:
 * firmware/target/mips/ingenic_x1000/erosqnative/bt-erosqnative.c).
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

/* H4 packet types (Bluetooth Core, Vol 4, Part A) */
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
    BT_ERR_PATCH    = -5,   /* the patch file is malformed or refused */
    BT_ERR_STATUS   = -6,   /* the controller answered with an error status */
    BT_ERR_STATE    = -7,   /* not open (or already) */
};

/* The largest packet bt_hci_receive() returns: an event is at most 2 + 255
 * bytes; ACL data is limited by the caller's buffer */
#define BT_HCI_MAX_EVENT    (2 + 255)

/* Options for bt_hci_open(): how to power and talk to the controller. The
 * defaults are what's expected; the others are there so a test can try
 * them on hardware no one here has (the result says which worked). */
struct bt_hci_options {
    bool flow_control;      /* RTS/CTS (default true) */
    bool bt_pwr;            /* drive BT_PWR high while on, with BT_REG_ON
                               (default true; off is always both low) */
    int  baud;              /* the operating baud after the patch, 0: stay
                               at 115200 (default 3000000) */
};
void bt_hci_default_options(struct bt_hci_options *o);

/* Every packet in and out (with its H4 type), for a log: out is true for
 * what the host sent. May be NULL. Called in the caller's thread. */
typedef void (*bt_hci_trace_fn)(bool out, uint8_t type,
                                const uint8_t *data, size_t len);
void bt_hci_set_trace(bt_hci_trace_fn fn);

/* Steps of bt_hci_open(), for a progress line. May be NULL. */
typedef void (*bt_hci_step_fn)(const char *step);

/* A supported controller is fitted (on the Eros Q: hardware revision 4) */
bool bt_hci_present(void);

/* Powers the controller on, resets it, loads the patch (a .hcd file's
 * contents: HCI vendor command records, may be NULL to skip it), resets
 * again and switches to the operating baud. BT_OK once it answers;
 * otherwise it's powered off again. Blocks for a few seconds. */
int bt_hci_open(const uint8_t *patch, size_t patch_len,
                const struct bt_hci_options *opt, bt_hci_step_fn step);

/* Powers it off, clean: UART stopped and its pins left as inputs, so
 * nothing powers the chip through them; BT_REG_ON and BT_PWR low */
void bt_hci_close(void);
bool bt_hci_is_open(void);

/* The baud in use now */
int bt_hci_baud(void);

/* One packet: the H4 type and its bytes (header and payload) */
int bt_hci_send(uint8_t type, const uint8_t *data, size_t len, int timeout);

/* One whole packet: its H4 type in *type, its bytes (header and payload) in
 * buf. Returns the length, 0 if nothing came within timeout (ticks), or an
 * error. A packet longer than size is read and dropped (BT_ERR_FORMAT). */
int bt_hci_receive(uint8_t *type, uint8_t *buf, size_t size, int timeout);

/* A command and its answer: waits for the Command Complete (its return
 * parameters, the status first, copied to ret) or Command Status (its
 * status in ret[0]) for opcode, skipping other packets (they go to the
 * trace). Returns the number of return-parameter bytes, or an error;
 * BT_ERR_STATUS if the status isn't 0 (ret still filled). */
int bt_hci_command(uint16_t opcode, const uint8_t *params, uint8_t plen,
                   uint8_t *ret, size_t retsize, int timeout);

#endif /* BT_HCI_TRANSPORT_H */

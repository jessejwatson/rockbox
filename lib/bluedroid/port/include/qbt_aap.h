/* SPDX-License-Identifier: GPL-2.0-or-later */
/* lib/bluedroid/port/aap.c (B-T16): the stack's side of AirPods' ear
 * detection: a device's SDP Device ID, and an L2CAP channel to Apple's
 * AAP (PSM 0x1001). Ours, on Bluedroid's internal API, so it's built with
 * the stack's headers; apps/quaver_bt_aap.c (the protocol, the rule) only
 * sees this. docs/quaver/BLUETOOTH.md, "B-T16".
 *
 * The calls may come from any thread but an interrupt: each becomes a
 * message to Bluedroid's BTU thread (BTA_ID_SYSTEM, which Bluedroid leaves
 * to the platform). The callbacks run on the BTU thread. */
#ifndef QBT_AAP_H
#define QBT_AAP_H
#include <stdbool.h>
#include <stdint.h>

#define QBT_AAP_SEND_MAX 64

struct qbt_aap_cb {
    /* the Device ID was read: apple is Apple's vendor ID with Bluetooth
     * SIG as its source (AirPods, Beats); false too when there's none */
    void (*vendor)(const uint8_t *addr, bool apple);
    /* the device's setting: may the channel open? */
    bool (*wanted)(const uint8_t *addr);
    void (*opened)(void);                   /* send the first packets */
    void (*packet)(const uint8_t *p, int n);
    void (*closed)(void);                   /* theirs, ours or the link's */
    void (*log)(const char *line);          /* the Bluetooth log */
};

/* start: after the stack is on (its BTA starts afresh each time);
 * stop: before it goes off */
void qbt_aap_start(const struct qbt_aap_cb *cb);
void qbt_aap_stop(void);
/* A2DP's link: up reads the Device ID, then for Apple's, if wanted,
 * opens the channel; down closes it */
void qbt_aap_link_up(const uint8_t *addr);
void qbt_aap_link_down(void);
/* the setting changed for addr: open or close the channel, if linked */
void qbt_aap_want(const uint8_t *addr, bool on);
/* a packet on the open channel (n <= QBT_AAP_SEND_MAX) */
void qbt_aap_send(const uint8_t *p, int n);

#endif

/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver (B-T16): AirPods' ear detection. Playback pauses when a bud
 * leaves the ear and resumes when it's back, as on an iPhone.
 * docs/quaver/BLUETOOTH.md, "B-T16" (and "B-T15", the study).
 *
 * AirPods tell a non-Apple player nothing about the ear over A2DP or
 * AVRCP. They do over AAP, Apple's own protocol on an L2CAP channel (PSM
 * 0x1001): after a handshake and a request for notifications they send,
 * on each change, 04 00 04 00 06 00 <primary> <secondary>, each pod 00 in
 * the ear, 01 out, 02 in the case. Written from those protocol facts
 * (public reverse engineering for interoperability; no one's code).
 *
 *  - A2DP connects (the binding, quaver_bt_av.c): a second later the
 *    device's SDP Device ID record is read. Only Apple's vendor ID
 *    (0x004C, Bluetooth SIG source: AirPods and Beats) goes on, so other
 *    headphones never see AAP. The device manager remembers it (the
 *    setting's row shows for it).
 *  - With the device's setting on: a basic-mode L2CAP channel to PSM
 *    0x1001 (basic mode: Android's failure with AirPods is its sockets'
 *    ERTM), the handshake, the notification request.
 *  - Each ear packet: the number of buds in the ear. Debounced on the
 *    binding's timer (half a second), then to the UI thread as the
 *    headphones' buttons go (SYS_QUAVER_BT).
 *  - The rule (UI thread): fewer buds in the ear while playing pauses,
 *    and we remember it; as many as before back in resumes, only if we
 *    paused, it's still paused, nothing else played, paused, stopped or
 *    skipped since, within 5 minutes of the pause, still routed to
 *    Bluetooth, and the sleep timer and Kids Mode's limit haven't run
 *    out. The link or the stack going forgets it all. Music, podcasts,
 *    Sounds and mixes
 *    all pause with playback; the Pomodoro's chime isn't playback.
 *  - Any failure (no record, a refused channel, AirPods that never send
 *    a packet) only ends AAP; A2DP and AVRCP carry on. Each step goes to
 *    the Bluetooth log (quaver_bt_log()).
 *
 * The stack's side is lib/bluedroid/port/aap.c (include/qbt_aap.h): it
 * needs Bluedroid's internal headers, which apps files don't get. It runs
 * on Bluedroid's BTU thread; its callbacks here run there too, so they
 * only set volatiles or queue. In the simulator without the stack, a
 * stand-in plays
 * the stack's part from "esp aap ..." lines (apps/quaver_bt_av.c).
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
#include "config.h"

#ifdef QUAVER_BLUETOOTH
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#include "system.h"
#include "kernel.h"
#include "audio.h"
#include "misc.h"
#include "gui/wps.h"
#include "powermgmt.h"
#include "quaver.h"

#if defined(SIMULATOR) && !defined(QUAVER_BT_STACK)
#define SIM_AAP
#else
#include "qbt_aap.h"                /* lib/bluedroid/port/aap.c */
#endif

#define VENDOR_APPLE    0x004c
#define QUERY_AFTER     HZ          /* after A2DP connected: its own SDP and
                                     * AVRCP's are done */
#define DEBOUNCE        (HZ / 2)    /* an ear change holds this long */
#define RESUME_WITHIN   (5 * 60 * HZ)

#ifdef SIM_AAP                      /* the stand-in's log (no stack's) */
#define LOG(...)        quaver_bt_sim_log("aap: " __VA_ARGS__)
#else                               /* the Bluetooth log, every build */
#define LOG(...)        quaver_bt_log("aap: " __VA_ARGS__)
#endif

/* --- what goes to the AirPods, what comes back (protocol facts) -------- */

#ifndef SIM_AAP
static const uint8_t handshake[16] = {
    0x00, 0x00, 0x04, 0x00, 0x01, 0x00, 0x02, 0x00,
    0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
};
static const uint8_t notify_req[10] = {
    0x04, 0x00, 0x04, 0x00, 0x0f, 0x00, 0xff, 0xff, 0xff, 0xff,
};
#endif
static const uint8_t ear_hdr[6] = { 0x04, 0x00, 0x04, 0x00, 0x06, 0x00 };

/* the buds in the ear: written by the stack's thread, read by the timer's */
static volatile int ear_raw = -1;       /* -1 unknown (no channel) */
static volatile long ear_at;
static int ear_sent = -1;               /* the timer's: last to the UI */

static void ear_packet(const uint8_t *p, int n)
{
    if (n < 8 || memcmp(p, ear_hdr, sizeof ear_hdr))
        return;                         /* battery, noise control, ... */
    int in = (p[6] == 0) + (p[7] == 0);
    LOG("ear %02x %02x: %d in", p[6], p[7], in);
    ear_raw = in;
    ear_at = current_tick;
}

static void ear_unknown(void)
{
    ear_raw = -1;
    ear_at = current_tick;
}

/* the link or the stack went (A2DP's close or loss, power off, USB,
 * shutdown): forget the count and a pause of ours now, not on the next
 * tick, which may not come */
static void ear_forget(void)
{
    ear_unknown();
    ear_sent = -1;
    quaver_bt_avrcp_ear(-1);
}

/* --- the rule (UI thread) ---------------------------------------------- */

static struct {
    int worn;               /* buds in the ear, -1 unknown */
    bool paused;            /* we paused */
    int worn_before;        /* as many back in resumes */
    long paused_at;
    unsigned changes;       /* quaver_bt_avrcp_changes() at our pause */
} rule = { -1, false, 0, 0, 0 };

static bool playing(void)
{
    int st = audio_status();
    return (st & AUDIO_STATUS_PLAY) && !(st & AUDIO_STATUS_PAUSE);
}

static bool paused(void)
{
    int st = audio_status();
    return (st & AUDIO_STATUS_PLAY) && (st & AUDIO_STATUS_PAUSE);
}

/* the connected device's setting (on for one not remembered) */
static bool setting_on(void)
{
    struct quaver_bt_device d[QUAVER_BT_DEVICES_MAX];
    int n = quaver_bt_devices(d, QUAVER_BT_DEVICES_MAX);
    for (int i = 0; i < n; i++)
        if (d[i].link == QUAVER_BT_CONNECTED)
            return d[i].ear_pause;
    return true;
}

/* Resuming must still be right (Pam's cases, B-T16): the sound still goes
 * to the headphones (not the socket, after a drop and a reconnect); the
 * sleep timer hasn't run out (its fade, then its stop or power off); Kids
 * Mode's daily limit isn't used up (resuming would get round it) */
static const char *resume_blocked(void)
{
    if (!quaver_bt_routed())
        return "not routed to Bluetooth";
    if (get_sleep_timer_active() && get_sleep_timer() <= 0)
        return "sleep timer ended";
    if (quaver_kids_active() && quaver_kids_seconds_left() == 0)
        return "Kids Mode's time is up";
    return NULL;
}

void quaver_bt_aap_ear(int in)
{
    int was = rule.worn;
    rule.worn = in;
    if (in < 0 || was < 0)
    {
        /* the first count is where we start; none (AAP closed) forgets
         * a pause: the link's own rules (B-T04) take over */
        rule.paused = false;
        return;
    }
    if (in < was)                       /* a bud came out */
    {
        if (!rule.paused && playing() && setting_on())
        {
            LOG("%d in, was %d: pause", in, was);
            /* B-T17: no WPS refresh from here; this runs in whatever
             * screen is open (Pomodoro over the player is still the WPS's
             * activity), and each one repaints itself after the event */
            pause_action(false);
            rule.paused = true;
            rule.worn_before = was;
            rule.paused_at = current_tick;
            rule.changes = quaver_bt_avrcp_changes();
        }
        return;
    }
    if (in > was && rule.paused && in >= rule.worn_before)
    {
        rule.paused = false;
        /* our pause shows as one change (counted before or after we
         * looked); more: someone played, paused, stopped or skipped */
        unsigned since = quaver_bt_avrcp_changes() - rule.changes;
        const char *why = !paused() ? "not paused now" :
            since > 1 ? "playback changed since" :
            !setting_on() ? "setting off" :
            /* from our pause, not the last bud event: flapping can't
             * stretch it */
            !TIME_BEFORE(current_tick, rule.paused_at + RESUME_WITHIN) ?
                "paused too long" : resume_blocked();
        LOG("%d in: %s%s (changes %u)", in, why ? "stay paused: " : "resume",
            why ? why : "", since);
        if (!why)
            unpause_action(false);      /* B-T17: as the pause */
    }
}

/* the binding's timer: a change that has held goes to the UI thread */
static void ear_poll(void)
{
    int raw = ear_raw;
    if (raw != ear_sent && (raw < 0 ||
        TIME_AFTER(current_tick, ear_at + DEBOUNCE)))
    {
        ear_sent = raw;
        quaver_bt_avrcp_ear(raw);
    }
}

/* --- the stack's side -------------------------------------------------- */

/* A2DP's link, from the binding's thread: the query is made from poll()
 * a second later, so A2DP's and AVRCP's own SDP are done */
static uint8_t link_addr[6];
static volatile bool link_pending;      /* a query is due */
static volatile long link_at;
static volatile bool link_is_up;

#ifdef SIM_AAP
/* --- the simulator's stand-in: the stack's part from "esp aap" lines ---
 *   esp aap vendor apple|other|none    the Device ID the next link has
 *   esp aap ear <p> <s>                an ear packet (0 in, 1 out, 2 case)
 *   esp aap close                      the AirPods close the channel
 * What would go to the stack is logged ("esp > aap ..."). */
static int sim_vendor = 1;              /* 1 apple, 0 other, -1 none */
static bool sim_chan;

static void query_and_open(void)
{
    if (sim_vendor < 0)
    {
        LOG("no Device ID record: not AirPods");
        quaver_bt_sim_log("esp > aap no device id: off");
        return;
    }
    bool apple = sim_vendor == 1;
    LOG("device id vendor %04x source 1", apple ? VENDOR_APPLE : 0x000a);
    if (!apple)
    {
        quaver_bt_sim_log("esp > aap not apple: off");
        return;
    }
    if (!quaver_bt_ear_pause(link_addr))
    {
        quaver_bt_sim_log("esp > aap apple, setting off: no channel");
        return;
    }
    sim_chan = true;
    quaver_bt_sim_log("esp > aap open psm 1001, handshake, notifications");
}

static void close_chan(void)
{
    if (sim_chan)
        quaver_bt_sim_log("esp > aap close");
    sim_chan = false;
    ear_unknown();
}

void quaver_bt_aap_sim_line(const char *s)
{
    int p, q;
    if (!strncmp(s, "vendor ", 7))
        sim_vendor = !strcmp(s + 7, "apple") ? 1 :
                     !strcmp(s + 7, "other") ? 0 : -1;
    else if (sscanf(s, "ear %d %d", &p, &q) == 2 && sim_chan)
    {
        uint8_t pkt[8] = { 0x04, 0x00, 0x04, 0x00, 0x06, 0x00, p, q };
        ear_packet(pkt, sizeof pkt);
    }
    else if (!strcmp(s, "close"))
        close_chan();
}

void quaver_bt_aap_up(void) {}
void quaver_bt_aap_down(void)
{
    link_pending = link_is_up = false;
    close_chan();
    ear_forget();
}

#else /* the stack: lib/bluedroid/port/aap.c, on its BTU thread */

static void cb_vendor(const uint8_t *addr, bool apple)
{
#ifndef SIMULATOR
    struct quaver_bt_gap_event ev;      /* the manager remembers it */
    memset(&ev, 0, sizeof ev);
    ev.kind = QUAVER_BT_GAP_VENDOR;
    memcpy(ev.addr, addr, 6);
    ev.apple = apple;
    quaver_bt_devices_event(&ev);
#else
    (void)addr; (void)apple;            /* the sim's manager is fakegap's */
#endif
}

/* On Bluedroid's thread, this takes the device manager's mutex. Safe
 * while the manager never waits on Bluedroid holding it; and never call
 * this (or quaver_bt_set_ear_pause()) holding quaver_bt_gap.c's mtx, or
 * the lock order inverts. */
static bool cb_wanted(const uint8_t *addr)
{
    return quaver_bt_ear_pause(addr);
}

static void cb_opened(void)
{
    LOG("handshake, notifications");
    qbt_aap_send(handshake, sizeof handshake);
    qbt_aap_send(notify_req, sizeof notify_req);
}

static void cb_log(const char *line)
{
    LOG("%s", line);
}

static const struct qbt_aap_cb cbs = {
    .vendor = cb_vendor, .wanted = cb_wanted, .opened = cb_opened,
    .packet = ear_packet, .closed = ear_unknown, .log = cb_log,
};

/* with the binding's up and down */
void quaver_bt_aap_up(void)
{
    qbt_aap_start(&cbs);
}

void quaver_bt_aap_down(void)
{
    link_pending = link_is_up = false;
    qbt_aap_stop();
    ear_forget();
}
#endif /* SIM_AAP */

void quaver_bt_aap_link_up(const uint8_t *addr)
{
    memcpy(link_addr, addr, 6);
    link_at = current_tick;
    link_is_up = true;
    link_pending = true;
}

void quaver_bt_aap_link_down(void)
{
    bool was = link_is_up;
    link_pending = link_is_up = false;
    ear_forget();
    if (!was)
        return;
#ifdef SIM_AAP
    close_chan();
#else
    qbt_aap_link_down();
#endif
}

/* the UI's toggle, for the device that's connected */
void quaver_bt_aap_setting(const uint8_t *addr, bool on)
{
    if (!link_is_up || memcmp(addr, link_addr, 6))
        return;
#ifdef SIM_AAP
    if (on)
        query_and_open();
    else
        close_chan();
#else
    qbt_aap_want(addr, on);
#endif
}

/* the binding's timer: the query once A2DP has settled, and the ear */
static void link_poll(void)
{
    if (link_pending && TIME_AFTER(current_tick, link_at + QUERY_AFTER))
    {
        link_pending = false;
#ifdef SIM_AAP
        query_and_open();
#else
        qbt_aap_link_up(link_addr);
#endif
    }
}

void quaver_bt_aap_poll(void)
{
    link_poll();
    ear_poll();
}

#endif /* QUAVER_BLUETOOTH */

/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Bluetooth audio's binding to the stack (B-T08). ESP-IDF's public
 * A2DP and AVRCP API (Bluedroid, lib/bluedroid, B-T03) on one side; on the
 * other, Quaver's own interfaces (quaver.h): the A2DP glue
 * (apps/quaver_bt_a2dp.c), the AVRCP target (apps/quaver_bt_avrcp.c), and
 * the device manager's seam (B-T07). docs/quaver/DESIGN.md, "Bluetooth:
 * the binding".
 *
 *  - A2DP source: the stack's own SBC encoder (44.1 kHz, joint stereo,
 *    bitpool up to 53, as it negotiates) pulls PCM through the data
 *    callback, which reads the glue's ring. Connection and audio state go
 *    to the glue and to the device manager; start and suspend come back
 *    as media control.
 *  - AVRCP target: the headphones' passthrough buttons, and their
 *    notifications (play status, track) answered from what plays.
 *  - AVRCP controller: absolute volume. The headphones' capabilities are
 *    asked for as AVRCP connects; with VOLUME_CHANGE they take it: they're
 *    sent the player's volume (SetAbsoluteVolume) as it changes, and their
 *    own changes are registered for.
 * Callbacks run on Bluedroid's BTC thread: they only call Quaver's
 * any-thread functions, which queue. A timer (200 ms) polls the glue and
 * the target. Up after quaver_bt_stack_on(), down before off.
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
#include <string.h>
#include <stdlib.h>
#include "system.h"
#include "kernel.h"
#include "logf.h"
#include "quaver.h"
#include "esp_timer.h"
#include "esp_a2dp_api.h"
#include "esp_a2dp_legacy_api.h"
#include "esp_avrc_api.h"

static bool up;
static esp_timer_handle_t timer;
static volatile bool ct_connected, tg_connected;
static uint8_t tl;                  /* AVRCP transaction label, 0-15 */
static uint16_t registered;         /* the headphones' notifications, by
                                     * event id bit, awaiting CHANGED */

static uint8_t next_tl(void)
{
    tl = (tl + 1) & 15;
    return tl;
}

/* what goes to the stack. In the simulator without it (the stand-in,
 * apps/quaver_bt_avrcp.c), logged instead, and the headphones' answers
 * played back by the stand-in's lines */
#if defined(SIMULATOR) && !defined(QUAVER_BT_STACK)
#define SIM_AV
static void dm_state(const uint8_t *addr, bool up)
{
    quaver_bt_sim_log("esp > devices_a2dp_state %02x:..:%02x %s",
                      addr[0], addr[5], up ? "connected" : "disconnected");
}
static volatile int sim_audio = -1;     /* an audio state to report */
static volatile long sim_audio_at;
static void out_media(int cmd)
{
    quaver_bt_sim_log("esp > media_ctrl %s",
                      cmd == ESP_A2D_MEDIA_CTRL_START ? "start" : "suspend");
    sim_audio = cmd == ESP_A2D_MEDIA_CTRL_START ? ESP_A2D_AUDIO_STATE_STARTED
                                                : ESP_A2D_AUDIO_STATE_SUSPEND;
    sim_audio_at = current_tick + HZ / 10;
}
static void out_rn(uint8_t id, int rsp, esp_avrc_rn_param_t *rp)
{
    quaver_bt_sim_log("esp > rn_rsp %s %s %s",
        id == ESP_AVRC_RN_PLAY_STATUS_CHANGE ? "status" : "track",
        rsp == ESP_AVRC_RN_RSP_INTERIM ? "interim" : "changed",
        id == ESP_AVRC_RN_PLAY_STATUS_CHANGE ?
            (rp->playback == ESP_AVRC_PLAYBACK_PLAYING ? "playing" :
             rp->playback == ESP_AVRC_PLAYBACK_PAUSED ? "paused" : "stopped")
        : (rp->elm_id[0] == 0xff ? "none" : "selected"));
}
static void out_absvol(uint8_t t, int v)
{
    quaver_bt_sim_log("esp > set_absolute_volume %d (tl %d)", v, t);
}
static void out_ct_caps(uint8_t t)
{
    quaver_bt_sim_log("esp > get_rn_capabilities (tl %d)", t);
}
static void out_ct_register(uint8_t t)
{
    quaver_bt_sim_log("esp > register volume_change (tl %d)", t);
}
#else
/* the device manager (B-T07), on the player; its simulated stack in the
 * sim (QUAVER_BT_SIM_STACK) has no A2DP behind it */
static void dm_state(const uint8_t *addr, bool up)
{
#ifndef SIMULATOR
    quaver_bt_devices_a2dp_state(addr, up);
#else
    (void)addr; (void)up;
#endif
}
static void out_media(int cmd)
{
    esp_a2d_media_ctrl(cmd);
}
static void out_rn(uint8_t id, int rsp, esp_avrc_rn_param_t *rp)
{
    esp_avrc_tg_send_rn_rsp(id, rsp, rp);
}
static void out_absvol(uint8_t t, int v)
{
    esp_avrc_ct_send_set_absolute_volume_cmd(t, v);
}
static void out_ct_caps(uint8_t t)
{
    esp_avrc_ct_send_get_rn_capabilities_cmd(t);
}
static void out_ct_register(uint8_t t)
{
    esp_avrc_ct_send_register_notification_cmd(t, ESP_AVRC_RN_VOLUME_CHANGE, 0);
}
#endif

/* --- A2DP ------------------------------------------------------------- */

static void a2dp_start(void)
{
    out_media(ESP_A2D_MEDIA_CTRL_START);
}

static void a2dp_suspend(void)
{
    out_media(ESP_A2D_MEDIA_CTRL_SUSPEND);
}

static const struct quaver_bt_a2dp_ops a2dp_ops = {
    .start = a2dp_start,
    .suspend = a2dp_suspend,
};

/* the stack's SBC encoder asks for len bytes of 16-bit stereo, 44.1 kHz */
static int32_t a2dp_data(uint8_t *buf, int32_t len)
{
    if (!buf || len <= 0)
        return 0;
    quaver_bt_a2dp_read((int16_t *)buf, len / 4);  /* the rest: silence */
    return len & ~3;
}

static void a2dp_cb(esp_a2d_cb_event_t ev, esp_a2d_cb_param_t *p)
{
    switch (ev)
    {
        case ESP_A2D_CONNECTION_STATE_EVT:
        {
            int st = p->conn_stat.state;
            if (st == ESP_A2D_CONNECTION_STATE_CONNECTED)
            {
                quaver_bt_a2dp_open(&a2dp_ops);
                dm_state(p->conn_stat.remote_bda, true);
                quaver_bt_aap_link_up(p->conn_stat.remote_bda); /* B-T16 */
            }
            else if (st == ESP_A2D_CONNECTION_STATE_DISCONNECTED)
            {
                /* any reason: paused first, as a phone does when the
                 * headphones go back in their case or out of range */
                quaver_bt_aap_link_down();      /* B-T16: first, so the
                                                 * pause is the link's */
                quaver_bt_a2dp_close(true);
                dm_state(p->conn_stat.remote_bda, false);
            }
            break;
        }
        case ESP_A2D_AUDIO_STATE_EVT:
            if (p->audio_stat.state == ESP_A2D_AUDIO_STATE_STARTED)
                quaver_bt_a2dp_started();
            else
                quaver_bt_a2dp_suspended();
            break;
        case ESP_A2D_MEDIA_CTRL_ACK_EVT:
            /* a refused start: the glue asks again a second later */
            if (p->media_ctrl_stat.cmd == ESP_A2D_MEDIA_CTRL_START &&
                p->media_ctrl_stat.status != ESP_A2D_MEDIA_CTRL_ACK_SUCCESS)
                logf("bt a2dp: start refused (%d)", p->media_ctrl_stat.status);
            break;
        case ESP_A2D_AUDIO_CFG_EVT:
            logf("bt a2dp: codec type %d configured", p->audio_cfg.mcc.type);
            break;
        default:
            break;
    }
}

/* B-T07's: connect to or disconnect from a device's A2DP (it pages, and
 * pairs if need be); the result comes back as a connection state. One the
 * stack refuses outright is reported as down at once, as B-T07 expects. */
void quaver_bt_a2dp_connect(const uint8_t *addr)
{
#ifdef SIM_AV
    quaver_bt_sim_log("esp > a2dp connect");
    (void)addr;
#else
    if (!up || esp_a2d_source_connect((uint8_t *)addr) != ESP_OK)
        dm_state(addr, false);
#endif
}

void quaver_bt_a2dp_disconnect(const uint8_t *addr)
{
#ifdef SIM_AV
    quaver_bt_sim_log("esp > a2dp disconnect");
    (void)addr;
#else
    if (!up || esp_a2d_source_disconnect((uint8_t *)addr) != ESP_OK)
        dm_state(addr, false);
#endif
}

/* --- AVRCP target: the headphones' buttons, what plays ----------------- */

static int key_of(uint8_t code)
{
    switch (code)
    {
        case ESP_AVRC_PT_CMD_PLAY:          return QUAVER_BT_KEY_PLAY;
        case ESP_AVRC_PT_CMD_PAUSE:         return QUAVER_BT_KEY_PAUSE;
        case ESP_AVRC_PT_CMD_STOP:          return QUAVER_BT_KEY_STOP;
        case ESP_AVRC_PT_CMD_FORWARD:       return QUAVER_BT_KEY_NEXT;
        case ESP_AVRC_PT_CMD_BACKWARD:      return QUAVER_BT_KEY_PREV;
        case ESP_AVRC_PT_CMD_FAST_FORWARD:  return QUAVER_BT_KEY_FFWD;
        case ESP_AVRC_PT_CMD_REWIND:        return QUAVER_BT_KEY_REW;
        case ESP_AVRC_PT_CMD_VOL_UP:        return QUAVER_BT_KEY_VOL_UP;
        case ESP_AVRC_PT_CMD_VOL_DOWN:      return QUAVER_BT_KEY_VOL_DOWN;
        default:                            return -1;
    }
}

static void rn_param(uint8_t id, esp_avrc_rn_param_t *rp)
{
    struct quaver_bt_now now;
    quaver_bt_avrcp_now(&now);
    memset(rp, 0, sizeof(*rp));
    if (id == ESP_AVRC_RN_PLAY_STATUS_CHANGE)
        rp->playback = now.status == QUAVER_BT_PLAYING ? ESP_AVRC_PLAYBACK_PLAYING
                     : now.status == QUAVER_BT_PAUSED ? ESP_AVRC_PLAYBACK_PAUSED
                     : ESP_AVRC_PLAYBACK_STOPPED;
    else if (id == ESP_AVRC_RN_TRACK_CHANGE && now.status == QUAVER_BT_STOPPED)
        memset(rp->elm_id, 0xff, sizeof(rp->elm_id));  /* none selected */
    /* else a track is selected: elm_id 0, as AVRCP 1.3 without browsing */
}

static void tg_cb(esp_avrc_tg_cb_event_t ev, esp_avrc_tg_cb_param_t *p)
{
    switch (ev)
    {
        case ESP_AVRC_TG_CONNECTION_STATE_EVT:
            tg_connected = p->conn_stat.connected;
            registered = 0;
            break;
        case ESP_AVRC_TG_PASSTHROUGH_CMD_EVT:
        {
            int k = key_of(p->psth_cmd.key_code);
            if (k >= 0)
                quaver_bt_avrcp_key(k, p->psth_cmd.key_state == 0);
            break;
        }
        case ESP_AVRC_TG_SET_ABSOLUTE_VOLUME_CMD_EVT:
            quaver_bt_avrcp_absvol(p->set_abs_vol.volume);
            break;
        case ESP_AVRC_TG_REGISTER_NOTIFICATION_EVT:
        {
            uint8_t id = p->reg_ntf.event_id;
            esp_avrc_rn_param_t rp;
            rn_param(id, &rp);
            if (id < 16)
                registered |= 1u << id;
            out_rn(id, ESP_AVRC_RN_RSP_INTERIM, &rp);
            break;
        }
        default:
            break;
    }
}

/* the target's notify (from quaver_bt_avrcp_poll(), the timer's thread):
 * CHANGED to what the headphones registered for; they register again */
static void avrcp_notify(int note)
{
    uint8_t id = note == QUAVER_BT_NOTE_TRACK ? ESP_AVRC_RN_TRACK_CHANGE
                                              : ESP_AVRC_RN_PLAY_STATUS_CHANGE;
    if (!tg_connected || !(registered & (1u << id)))
        return;
    registered &= ~(1u << id);
    esp_avrc_rn_param_t rp;
    rn_param(id, &rp);
    out_rn(id, ESP_AVRC_RN_RSP_CHANGED, &rp);
}

/* --- AVRCP controller: absolute volume ---------------------------------- */

static void avrcp_set_absvol(int v)     /* the UI thread */
{
    if (ct_connected)
        out_absvol(next_tl(), v);
}

static const struct quaver_bt_avrcp_ops avrcp_ops = {
    .set_absvol = avrcp_set_absvol,
    .notify = avrcp_notify,
};

static void ct_cb(esp_avrc_ct_cb_event_t ev, esp_avrc_ct_cb_param_t *p)
{
    switch (ev)
    {
        case ESP_AVRC_CT_CONNECTION_STATE_EVT:
            ct_connected = p->conn_stat.connected;
            if (ct_connected)
            {
                quaver_bt_avrcp_bind(&avrcp_ops);
                out_ct_caps(next_tl());
            }
            else
                quaver_bt_avrcp_bind(NULL);     /* and no absolute volume */
            break;
        case ESP_AVRC_CT_GET_RN_CAPABILITIES_RSP_EVT:
        {
            /* VOLUME_CHANGE among them: they take absolute volume (as
             * ESP-IDF's own source example decides). They're sent the
             * player's volume, and their changes are registered for. */
            esp_avrc_rn_evt_cap_mask_t set = p->get_rn_caps_rsp.evt_set;
            bool vol = esp_avrc_rn_evt_bit_mask_operation(
                ESP_AVRC_BIT_MASK_OP_TEST, &set, ESP_AVRC_RN_VOLUME_CHANGE);
            quaver_bt_avrcp_absvol_peer(vol);
            if (vol)
                out_ct_register(next_tl());
            break;
        }
        case ESP_AVRC_CT_CHANGE_NOTIFY_EVT:
            /* a change on the headphones (ESP-IDF passes on CHANGED only,
             * not the interim answer): each one needs registering again */
            if (p->change_ntf.event_id == ESP_AVRC_RN_VOLUME_CHANGE)
            {
                quaver_bt_avrcp_absvol(p->change_ntf.event_parameter.volume);
                out_ct_register(next_tl());
            }
            break;
        default:
            break;
    }
}

/* --- up and down -------------------------------------------------------- */

static void tick(void *arg)
{
    (void)arg;
    quaver_bt_a2dp_poll();
    quaver_bt_avrcp_poll();
    quaver_bt_aap_poll();       /* B-T16: AirPods' ear */
}

/* after quaver_bt_stack_on() returned 0 */
void quaver_bt_av_up(void)
{
    if (up)
        return;
    esp_a2d_register_callback(a2dp_cb);
    esp_a2d_source_register_data_callback(a2dp_data);

    esp_avrc_tg_register_callback(tg_cb);
    esp_avrc_psth_bit_mask_t cmds;
    memset(&cmds, 0, sizeof(cmds));
    static const uint8_t keys[] = {
        ESP_AVRC_PT_CMD_PLAY, ESP_AVRC_PT_CMD_PAUSE, ESP_AVRC_PT_CMD_STOP,
        ESP_AVRC_PT_CMD_FORWARD, ESP_AVRC_PT_CMD_BACKWARD,
        ESP_AVRC_PT_CMD_FAST_FORWARD, ESP_AVRC_PT_CMD_REWIND,
        ESP_AVRC_PT_CMD_VOL_UP, ESP_AVRC_PT_CMD_VOL_DOWN,
    };
    for (unsigned i = 0; i < ARRAYLEN(keys); i++)
        esp_avrc_psth_bit_mask_operation(ESP_AVRC_BIT_MASK_OP_SET, &cmds,
                                         keys[i]);
    esp_avrc_tg_set_psth_cmd_filter(ESP_AVRC_PSTH_FILTER_SUPPORTED_CMD, &cmds);
    esp_avrc_rn_evt_cap_mask_t evts = { 0 };
    esp_avrc_rn_evt_bit_mask_operation(ESP_AVRC_BIT_MASK_OP_SET, &evts,
                                       ESP_AVRC_RN_PLAY_STATUS_CHANGE);
    esp_avrc_rn_evt_bit_mask_operation(ESP_AVRC_BIT_MASK_OP_SET, &evts,
                                       ESP_AVRC_RN_TRACK_CHANGE);
    /* ESP-IDF's own target allows volume change only, and refuses the
     * rest, play status included (lib/bluedroid's patch 0007 allows
     * these): then the headphones go by the stream (B-T14) */
    if (esp_avrc_tg_set_rn_evt_cap(&evts) != ESP_OK)
        logf("bt avrcp: play status and track notifications refused");

    /* the controller role, for absolute volume (on() started it) */
    esp_avrc_ct_register_callback(ct_cb);

    if (!timer)
    {
        const esp_timer_create_args_t args = {
            .callback = tick, .name = "quaver bt av",
            .dispatch_method = ESP_TIMER_TASK,
        };
        esp_timer_create(&args, &timer);
    }
    quaver_bt_aap_up();         /* B-T16 */
    if (timer)
        esp_timer_start_periodic(timer, 200000);
    up = true;
}

/* before quaver_bt_stack_off(): what's open closes as the stack goes */
void quaver_bt_av_down(void)
{
    if (!up)
        return;
    up = false;
    if (timer)
    {
        esp_timer_stop(timer);
        esp_timer_delete(timer);
        timer = NULL;
    }
    ct_connected = tg_connected = false;
    registered = 0;
    quaver_bt_avrcp_bind(NULL);
    quaver_bt_a2dp_close(true);
    quaver_bt_aap_down();       /* B-T16 */
}

#ifdef SIM_AV
/* --- the simulator: the stack's events, from the stand-in's lines ------- *
 * a2dp connected | disconnected | suspended     (the headphones' side)
 * key play|pause|stop|forward|backward|ffwd|rewind|volup|voldown
 * tg connected | disconnected | register status | register track
 * ct connected | disconnected | caps volume | caps none | volume N
 * aap ...                      (B-T16: AirPods' AAP, apps/quaver_bt_aap.c)
 * The headphones accept a start or suspend 100 ms after it's asked. */

static uint8_t sim_bda[6] = { 0x10, 0x94, 0xbb, 0x01, 0x02, 0x03 };

static void sim_a2dp_conn(int state)
{
    esp_a2d_cb_param_t p;
    memset(&p, 0, sizeof(p));
    p.conn_stat.state = state;
    memcpy(p.conn_stat.remote_bda, sim_bda, 6);
    p.conn_stat.disc_rsn = ESP_A2D_DISC_RSN_ABNORMAL;
    a2dp_cb(ESP_A2D_CONNECTION_STATE_EVT, &p);
}

static void sim_audio_state(int state)
{
    esp_a2d_cb_param_t p;
    memset(&p, 0, sizeof(p));
    p.audio_stat.state = state;
    memcpy(p.audio_stat.remote_bda, sim_bda, 6);
    a2dp_cb(ESP_A2D_AUDIO_STATE_EVT, &p);
}

void quaver_bt_av_sim_line(const char *s)
{
    static const struct { const char *name; uint8_t code; } keys[] = {
        { "play", ESP_AVRC_PT_CMD_PLAY }, { "pause", ESP_AVRC_PT_CMD_PAUSE },
        { "stop", ESP_AVRC_PT_CMD_STOP }, { "forward", ESP_AVRC_PT_CMD_FORWARD },
        { "backward", ESP_AVRC_PT_CMD_BACKWARD },
        { "ffwd", ESP_AVRC_PT_CMD_FAST_FORWARD },
        { "rewind", ESP_AVRC_PT_CMD_REWIND },
        { "volup", ESP_AVRC_PT_CMD_VOL_UP },
        { "voldown", ESP_AVRC_PT_CMD_VOL_DOWN },
    };
    esp_avrc_tg_cb_param_t tg;
    esp_avrc_ct_cb_param_t ct;
    memset(&tg, 0, sizeof(tg));
    memset(&ct, 0, sizeof(ct));

    if (!strcmp(s, "a2dp connected"))
        sim_a2dp_conn(ESP_A2D_CONNECTION_STATE_CONNECTED);
    else if (!strcmp(s, "a2dp disconnected"))
        sim_a2dp_conn(ESP_A2D_CONNECTION_STATE_DISCONNECTED);
    else if (!strcmp(s, "a2dp suspended"))
        sim_audio_state(ESP_A2D_AUDIO_STATE_SUSPEND);
    else if (!strncmp(s, "key ", 4))
    {
        for (unsigned i = 0; i < ARRAYLEN(keys); i++)
            if (!strcmp(s + 4, keys[i].name))
            {
                tg.psth_cmd.key_code = keys[i].code;
                tg.psth_cmd.key_state = 0;
                tg_cb(ESP_AVRC_TG_PASSTHROUGH_CMD_EVT, &tg);
                tg.psth_cmd.key_state = 1;
                tg_cb(ESP_AVRC_TG_PASSTHROUGH_CMD_EVT, &tg);
            }
    }
    else if (!strcmp(s, "tg connected") || !strcmp(s, "tg disconnected"))
    {
        tg.conn_stat.connected = s[3] == 'c';
        tg_cb(ESP_AVRC_TG_CONNECTION_STATE_EVT, &tg);
    }
    else if (!strncmp(s, "tg register ", 12))
    {
        tg.reg_ntf.event_id = !strcmp(s + 12, "track") ?
            ESP_AVRC_RN_TRACK_CHANGE : ESP_AVRC_RN_PLAY_STATUS_CHANGE;
        tg_cb(ESP_AVRC_TG_REGISTER_NOTIFICATION_EVT, &tg);
    }
    else if (!strcmp(s, "ct connected") || !strcmp(s, "ct disconnected"))
    {
        ct.conn_stat.connected = s[3] == 'c';
        ct_cb(ESP_AVRC_CT_CONNECTION_STATE_EVT, &ct);
    }
    else if (!strncmp(s, "ct caps ", 8))
    {
        if (!strcmp(s + 8, "volume"))
            esp_avrc_rn_evt_bit_mask_operation(ESP_AVRC_BIT_MASK_OP_SET,
                &ct.get_rn_caps_rsp.evt_set, ESP_AVRC_RN_VOLUME_CHANGE);
        ct_cb(ESP_AVRC_CT_GET_RN_CAPABILITIES_RSP_EVT, &ct);
    }
    else if (!strncmp(s, "aap ", 4))
        quaver_bt_aap_sim_line(s + 4);
    else if (!strncmp(s, "ct volume ", 10))
    {
        ct.change_ntf.event_id = ESP_AVRC_RN_VOLUME_CHANGE;
        ct.change_ntf.event_parameter.volume = atoi(s + 10);
        ct_cb(ESP_AVRC_CT_CHANGE_NOTIFY_EVT, &ct);
    }
    else
        quaver_bt_sim_log("esp ? %s", s);
}

/* the stand-in's thread, every 200 ms: the headphones' answer, and the
 * binding's own timer (not running: the stack isn't up) */
void quaver_bt_av_sim_tick(void)
{
    int a = sim_audio;
    if (a >= 0 && TIME_AFTER(current_tick, sim_audio_at))
    {
        sim_audio = -1;
        quaver_bt_sim_log("esp < audio %s",
            a == ESP_A2D_AUDIO_STATE_STARTED ? "started" : "suspended");
        sim_audio_state(a);
    }
}

int32_t quaver_bt_av_sim_data(uint8_t *buf, int32_t len)
{
    return a2dp_data(buf, len);
}
#endif /* SIM_AV */

#endif /* QUAVER_BLUETOOTH */

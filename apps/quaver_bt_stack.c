/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * quaver (B-T03): Bluetooth on and off, on Espressif's Bluedroid
 * (lib/bluedroid). On: one buflib allocation for everything Bluetooth uses,
 * the OS layer's timer thread, the controller (bt_hci_transport.h),
 * Bluedroid's threads and init over HCI, then GAP, AVRCP target and A2DP
 * source. Off: the same, undone, and the allocation freed. Nothing is
 * allocated while it's off. Only in QUAVER_BLUETOOTH builds. Started and
 * stopped by the Bluetooth API (apps/quaver_bt.c, quaver_bt_power()).
 * See docs/quaver/BLUETOOTH.md.
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 ****************************************************************************/
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "logf.h"
#include "tagcache.h"
#include <stdio.h>
#include <string.h>
#include "quaver.h"
#include "qbt_port.h"
#include "esp_bt_main.h"
#include "esp_bt_device.h"
#include "esp_gap_bt_api.h"
#include "esp_a2dp_api.h"
#include "esp_avrc_api.h"

/* All of Bluetooth's memory: Bluedroid's heap, its queues and kernel
 * objects, the threads' stacks. The figures (BLUETOOTH.md) say what's
 * used; this leaves room for a connection's buffers. */
#define POOL_SIZE   (160 * 1024)
#define DEVICE_NAME "Quaver"
#define LOG_PATH    QUAVER_DATA_DIR "/bluetooth/log.txt"

static enum quaver_bt_stack_state state = QUAVER_BT_STACK_OFF;
static size_t peak_after_init;

/* --- callbacks: Bluedroid's BTC thread ---------------------------------- */

static void gap_cb(esp_bt_gap_cb_event_t event, esp_bt_gap_cb_param_t *param)
{
    switch (event)
    {
        case ESP_BT_GAP_AUTH_CMPL_EVT:
            logf("bt: auth %s %d", param->auth_cmpl.device_name,
                 param->auth_cmpl.stat);
            break;
        case ESP_BT_GAP_CFM_REQ_EVT:
            /* numeric comparison needs the UI; until then, not without it */
            esp_bt_gap_ssp_confirm_reply(param->cfm_req.bda, false);
            break;
        default:
            break;
    }
}

static void a2d_cb(esp_a2d_cb_event_t event, esp_a2d_cb_param_t *param)
{
    (void)event; (void)param;
    logf("bt: a2dp event %d", (int)event);
}

static int32_t a2d_data_cb(uint8_t *buf, int32_t len)
{
    /* the Bluetooth sink fills this (a later task): silence till then */
    if (buf && len > 0)
        memset(buf, 0, len);
    return len;
}

static void avrc_tg_cb(esp_avrc_tg_cb_event_t event, esp_avrc_tg_cb_param_t *param)
{
    (void)event; (void)param;
    logf("bt: avrc tg event %d", (int)event);
}

/* --- on and off -------------------------------------------------------- */

static int fail(int code, const char *what)
{
    logf("bt: on failed at %s", what);
#ifdef SIMULATOR
    printf("bt: on failed at %s\n", what);
#endif
    quaver_bt_stack_off();
    return code;
}

int quaver_bt_stack_on(void)
{
    if (state == QUAVER_BT_STACK_ON)
        return 0;
    if (state != QUAVER_BT_STACK_OFF)
        return -1;
#ifdef HAVE_TAGCACHE
    /* a commit holds all free memory (B1-T81/T86): not while it runs */
    if (tagcache_get_commit_step() > 0)
        return QUAVER_BT_STACK_ERR_BUSY;
#endif
    if (qbt_heap_open(POOL_SIZE) < 0)
        return QUAVER_BT_STACK_ERR_MEMORY;
    state = QUAVER_BT_STACK_STARTING;
    qbt_log_file(LOG_PATH);

    if (qbt_port_start() < 0)
        return fail(QUAVER_BT_STACK_ERR_MEMORY, "port");
    int ret = qbt_hci_attach();
    if (ret < 0)
    {
        logf("bt: controller %d", ret);
        return fail(QUAVER_BT_STACK_ERR_CONTROLLER, "controller");
    }
    esp_bluedroid_config_t cfg = BT_BLUEDROID_INIT_CONFIG_DEFAULT();
    if (esp_bluedroid_init_with_cfg(&cfg) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "init");
    if (esp_bluedroid_enable() != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "enable");

    /* GAP: our name, connectable (bonded headphones can come back by
     * themselves) but not discoverable until pairing is asked for */
    esp_bt_gap_register_callback(gap_cb);
    esp_bt_gap_set_device_name(DEVICE_NAME);
    esp_bt_sp_param_t param = ESP_BT_SP_IOCAP_MODE;
    esp_bt_io_cap_t iocap = ESP_BT_IO_CAP_NONE;
    esp_bt_gap_set_security_param(param, &iocap, sizeof iocap);
    if (esp_bt_gap_set_scan_mode(ESP_BT_CONNECTABLE, ESP_BT_NON_DISCOVERABLE) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "gap");

    /* AVRCP target before A2DP, as ESP-IDF's examples do */
    if (esp_avrc_tg_init() != ESP_OK ||
        esp_avrc_tg_register_callback(avrc_tg_cb) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "avrcp");
    if (esp_a2d_register_callback(a2d_cb) != ESP_OK ||
        esp_a2d_source_register_data_callback(a2d_data_cb) != ESP_OK ||
        esp_a2d_source_init() != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "a2dp");

    struct qbt_heap_stats s;
    qbt_heap_stats(&s);
    peak_after_init = s.peak;
    state = QUAVER_BT_STACK_ON;
    return 0;
}

void quaver_bt_stack_off(void)
{
    if (state == QUAVER_BT_STACK_OFF)
        return;
    state = QUAVER_BT_STACK_STOPPING;
    if (esp_bluedroid_get_status() == ESP_BLUEDROID_STATUS_ENABLED)
    {
        esp_avrc_tg_deinit();      /* before A2DP, as Bluedroid asks */
        esp_a2d_source_deinit();
        esp_bluedroid_disable();
    }
    if (esp_bluedroid_get_status() == ESP_BLUEDROID_STATUS_INITIALIZED)
        esp_bluedroid_deinit();
    qbt_hci_detach();
    qbt_log_file(NULL);
    if (qbt_port_stop())
        qbt_heap_close();
    else
        logf("bt: a thread didn't end; its memory stays");
    state = QUAVER_BT_STACK_OFF;
}

enum quaver_bt_stack_state quaver_bt_stack_state(void)
{
    return state;
}

/* The RAM figures (docs/quaver/BLUETOOTH.md): the pool, what Bluedroid
 * holds in it once on and its peak, and each thread's stack. */
void quaver_bt_stack_report(int fd)
{
    struct qbt_heap_stats s;
    struct qbt_task_info t[8];
    qbt_heap_stats(&s);
    fdprintf(fd, "bt: state %d, pool %lu, used %lu, peak %lu, peak at init %lu\n",
             (int)state, (unsigned long)s.size, (unsigned long)s.used,
             (unsigned long)s.peak, (unsigned long)peak_after_init);
    int n = qbt_port_tasks(t, 8);
    for (int i = 0; i < n; i++)
        fdprintf(fd, "bt: thread %s stack %lu used %lu\n", t[i].name,
                 (unsigned long)t[i].stack_size, (unsigned long)t[i].stack_used);
}

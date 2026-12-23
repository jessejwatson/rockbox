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
 * Bluedroid's threads and init over HCI, then GAP (our name), AVRCP controller
 * and target and A2DP source, with no callbacks: those are their owners' (below).
 * Off: the same, undone, and the allocation freed. Nothing is allocated
 * while it's off. Only in QUAVER_BLUETOOTH builds. Started and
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
#include "quaver.h"
#include "qbt_port.h"
#include "qbt_links.h"                /* lib/bluedroid/port/links.c */
#include "esp_bt_main.h"
#include "esp_bt_device.h"
#include "esp_gap_bt_api.h"
#include "esp_a2dp_api.h"
#include "esp_avrc_api.h"
#include "esp_log.h"
#include "bt_hci_transport.h"
#include <string.h>

/* All of Bluetooth's memory: Bluedroid's heap, its queues and kernel
 * objects, the threads' stacks. The figures (BLUETOOTH.md) say what's
 * used; this leaves room for a connection's buffers. */
#define POOL_SIZE   (160 * 1024)
#define DEVICE_NAME "Quaver"
#define LOG_PATH    QUAVER_DATA_DIR "/bluetooth/log.txt"
/* off() waits this long for A2DP's deinit: longer than a page (B-T07's
 * timeout is 10 s), which it has to wait out if one is in progress */
#define A2DP_DEINIT_WAIT    (12 * HZ)
/* on() waits this long for A2DP's init, which runs on BTC after
 * esp_a2d_source_init() returns: 2 s was enough in the sim, but the
 * player's first on (beta 634) fell back to Off, so it has room (B-T13) */
#define A2DP_INIT_WAIT      (10 * HZ)
/* B-T21: the links left at off, dropped: their disconnects' wait */
#define LINKS_DROP_WAIT     (1 * HZ)

static enum quaver_bt_stack_state state = QUAVER_BT_STACK_OFF;
static size_t peak_after_init;

/* No callbacks here: ESP-IDF keeps one per profile, and each belongs to its
 * owner, who registers it once on() has returned (they're called on
 * Bluedroid's BTC thread): GAP to B-T07 (apps/quaver_bt_devices.c, which
 * also sets the scan mode and the security), A2DP and AVRCP to B-T08.
 * Until then nothing can connect (not connectable), and a missing callback
 * is skipped (btc_profile_cb_get(), NULL-checked). */

/* --- on and off -------------------------------------------------------- */

static long on_start;
static const char *failed_at;       /* the last on()'s, short; NULL if on */

/* A line in log.txt (and logf, and the sim's stdout), whatever the trace
 * levels: what on() did, for a player's report (B-T13) */
#define on_log(fmt, ...) \
    esp_log_write(ESP_LOG_ERROR, "quaver", "quaver: on: " fmt " (%ld ms)", \
                  ##__VA_ARGS__, (current_tick - on_start) * (1000 / HZ))

/* what failed (step: short, for quaver_bt_stack_failed_at(); detail, if
 * any, only in the log), and the error it returned (an esp_err_t, or the
 * transport's BT_ERR_*); written before off() closes the log */
static int fail(int code, const char *step, const char *detail, int err)
{
    failed_at = step;
    on_log("failed at %s%s%s, error %d (0x%x); returns %d", step,
           detail ? " " : "", detail ? detail : "", err, (unsigned)err, code);
    quaver_bt_stack_off();
    return code;
}

const char *quaver_bt_stack_failed_at(void)
{
    return failed_at;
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
    qbt_log_file(LOG_PATH);
    on_start = current_tick;
    failed_at = NULL;
    on_log("starting");
    if (qbt_heap_open(POOL_SIZE) < 0)
    {
        failed_at = "memory";
        on_log("failed at memory: no room for the %d KB pool", POOL_SIZE / 1024);
        qbt_log_file(NULL);
        return QUAVER_BT_STACK_ERR_MEMORY;
    }
    state = QUAVER_BT_STACK_STARTING;

    int ret = qbt_port_start();
    if (ret < 0)
        return fail(QUAVER_BT_STACK_ERR_MEMORY, "memory", "(port)", ret);
    ret = qbt_hci_attach();
    if (ret < 0)
    {
        /* B-T13: the transport's step, up to its colon ("patch: writing"
         * is "patch"), for the toast; the whole of it in the log */
        static char step[24], detail[40];
        const char *s = bt_hci_last_step();
        size_t n = strcspn(s, ":");
        if (n >= sizeof(step))
            n = sizeof(step) - 1;
        memcpy(step, s, n);
        step[n] = 0;
        snprintf(detail, sizeof(detail), "(%s)", s);
        return fail(QUAVER_BT_STACK_ERR_CONTROLLER, step, detail, ret);
    }
    on_log("controller ready");
    esp_bluedroid_config_t cfg = BT_BLUEDROID_INIT_CONFIG_DEFAULT();
    if ((ret = esp_bluedroid_init_with_cfg(&cfg)) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "init", NULL, ret);
    if ((ret = esp_bluedroid_enable()) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "enable", NULL, ret);
    on_log("enabled");

    /* GAP is up with enable(): our name. Its scan mode and security are
     * B-T07's (it starts not connectable, not discoverable) */
    if ((ret = esp_bt_gap_set_device_name(DEVICE_NAME)) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "gap", NULL, ret);

    /* AVRCP controller (absolute volume) and target (the buttons) before
     * A2DP source, as ESP-IDF's a2dp_source example does; their callbacks
     * and the source's data callback are B-T08's */
    if ((ret = esp_avrc_ct_init()) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "avrcp", "(controller)", ret);
    if ((ret = esp_avrc_tg_init()) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "avrcp", "(target)", ret);
    if ((ret = esp_a2d_source_init()) != ESP_OK)
        return fail(QUAVER_BT_STACK_ERR_STACK, "a2dp", NULL, ret);
    /* that only posts the work to BTC: wait for it, or a connect right
     * after on() (B-T07's reconnect) is refused as too early */
    long asked = current_tick;
    long until = asked + A2DP_INIT_WAIT;
    while (!qbt_a2dp_init_done() && TIME_BEFORE(current_tick, until))
        sleep(1);
    if (!qbt_a2dp_init_done())
        return fail(QUAVER_BT_STACK_ERR_STACK, "a2dp init", "(timed out)",
                    ESP_ERR_TIMEOUT);
    on_log("A2DP init took %ld ms", (current_tick - asked) * (1000 / HZ));

    struct qbt_heap_stats s;
    qbt_heap_stats(&s);
    peak_after_init = s.peak;
    state = QUAVER_BT_STACK_ON;
    on_log("on, pool peak %lu", (unsigned long)s.peak);
    return 0;
}

/* B-T21: a link still up makes the disable wait 5 s for it, then up to
 * 1.5 s more (bta_dm_disable()): at power off, with headphones
 * connected, "Shutting down" stayed ~10 s. The manager has closed its
 * links (quaver_bt_devices_stop()), but a link stays for L2CAP's idle
 * timeout (4 s) after its channels close, and one made outside the
 * manager (the sim's test) isn't its to close. So whatever is left is
 * dropped here, and waited for a second at most; log.txt says so. */
static void drop_links(void)
{
    int n = qbt_links_count();
    if (n <= 0)
        return;
    long asked = current_tick;
    qbt_links_drop();
    while (qbt_links_count() > 0 &&
           TIME_BEFORE(current_tick, asked + LINKS_DROP_WAIT))
        sleep(HZ / 50);
    int left = qbt_links_count();
    esp_log_write(ESP_LOG_ERROR, "quaver",
                  "quaver: off: %d link%s dropped: %s after %ld ms", n,
                  n == 1 ? "" : "s", left ? "still up" : "gone",
                  (current_tick - asked) * (1000 / HZ));
    qbt_links_done();
}

void quaver_bt_stack_off(void)
{
    if (state == QUAVER_BT_STACK_OFF)
        return;
    state = QUAVER_BT_STACK_STOPPING;
    if (esp_bluedroid_get_status() == ESP_BLUEDROID_STATUS_ENABLED)
    {
        esp_avrc_tg_deinit();      /* before A2DP, as Bluedroid asks */
        esp_avrc_ct_deinit();
        esp_a2d_source_deinit();
        /* and wait until it has finished: it may first have a link to
         * close or a page to wait out. Disabling before that loses its
         * clean-up (btc_av's state is static: the next on() can't init
         * A2DP) or runs it in the middle of disable(). ESP-IDF's examples
         * wait for ESP_A2D_PROF_STATE_EVT too; that event is B-T08's
         * callback's, so the flag behind it is read here */
        long until = current_tick + A2DP_DEINIT_WAIT;
        while (!qbt_a2dp_deinit_done() && TIME_BEFORE(current_tick, until))
            sleep(HZ / 20);
        if (!qbt_a2dp_deinit_done())
        {
            logf("bt: A2DP deinit unfinished");
#ifdef SIMULATOR
            printf("bt: A2DP deinit unfinished\n");
#endif
        }
        drop_links();
        esp_bluedroid_disable();
    }
    /* B-T23: the controller quiet before the host goes: a packet it sent
     * during deinit (AirPods talk until the end) reached a freed receive
     * queue, an assert: a PANIC on the player */
    qbt_hci_quiet();
    if (esp_bluedroid_get_status() == ESP_BLUEDROID_STATUS_INITIALIZED)
        esp_bluedroid_deinit();
    qbt_stack_release();        /* its threads are gone: no one's using it */
    qbt_hci_detach();
    bool ended = qbt_port_stop();
    if (!ended)                 /* B-T23: in log.txt, for a player's report */
        esp_log_write(ESP_LOG_ERROR, "quaver", "quaver: off: thread %s "
                      "didn't end; its memory stays, no on until it does",
                      qbt_port_unended());
    qbt_log_file(NULL);
    if (ended)
        qbt_heap_close();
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

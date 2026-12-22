/* SPDX-License-Identifier: GPL-2.0-or-later */
/* The rest of ESP-IDF Bluedroid calls (B-T03) */
#include "config.h"
#include "system.h"
#include "kernel.h"
#include <stdlib.h>
#include <string.h>
#include "esp_err.h"
#include "esp_system.h"
#include "panic.h"
#ifndef SIMULATOR
#include "../libc/sys/time.h"
#endif

void qbt_assert_failed(const char *file, int line)
{
    const char *f = strrchr(file, '/');
    panicf("bt assert %s:%d", f ? f + 1 : file, line);
    while (1);
}

const char *esp_err_to_name(esp_err_t code)
{
    switch (code)
    {
        case ESP_OK:                return "ESP_OK";
        case ESP_FAIL:              return "ESP_FAIL";
        case ESP_ERR_NO_MEM:        return "ESP_ERR_NO_MEM";
        case ESP_ERR_INVALID_ARG:   return "ESP_ERR_INVALID_ARG";
        case ESP_ERR_INVALID_STATE: return "ESP_ERR_INVALID_STATE";
        case ESP_ERR_NOT_SUPPORTED: return "ESP_ERR_NOT_SUPPORTED";
        default:                    return "ESP_ERR";
    }
}

/* Not for keys: the controller makes those (SSP's ECDH is in the chip). The
 * host uses randoms only for things like SDP transaction ids. */
uint32_t esp_random(void)
{
    static uint32_t x;
    if (!x)
        x = (uint32_t)current_tick * 2654435761u ^ 0x9e3779b9u;
    x ^= x << 13; x ^= x >> 17; x ^= x << 5;   /* xorshift32 */
    return x ^ (uint32_t)current_tick;
}

#ifndef SIMULATOR
/* port/libc/sys/time.h: the A2DP source measures intervals with it, so
 * time since boot does (the sim has the host's) */
int gettimeofday(struct timeval *tv, void *tz)
{
    (void)tz;
    long t = current_tick;
    tv->tv_sec = t / HZ;
    tv->tv_usec = (t % HZ) * (1000000 / HZ);
    return 0;
}
#endif

/* btc_av.c's: false from esp_a2d_source_init()'s work in BTC until its
 * clean_up(); and true from that work until then */
extern bool g_a2dp_on_deinit, g_a2dp_on_init;

bool qbt_a2dp_deinit_done(void)
{
    return g_a2dp_on_deinit;
}

bool qbt_a2dp_init_done(void)
{
    return g_a2dp_on_init;
}

/* btc_profile_queue.c: the connect queue (A2DP's connects wait in it)
 * is made at the first connect and only freed by this, which nothing in
 * ESP-IDF calls */
extern void btc_queue_release(void);

void qbt_stack_release(void)
{
    btc_queue_release();
}

void esp_fill_random(void *buf, size_t len)
{
    unsigned char *b = buf;
    while (len)
    {
        uint32_t r = esp_random();
        size_t n = len < 4 ? len : 4;
        memcpy(b, &r, n);
        b += n;
        len -= n;
    }
}

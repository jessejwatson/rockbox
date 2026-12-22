/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver (B-T04): the Bluetooth sink. The mixer's output goes to an encoder
 * (A2DP's SBC, registered by the Bluetooth side) instead of the DAC.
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
#include "system.h"
#include "kernel.h"
#include "pcm.h"
#include "pcm-internal.h"
#include "pcm_sampr.h"
#include "pcm_sink.h"
#include "pcm_mixer.h"
#include "dsp-util.h"     /* clip_sample_16() */
#ifdef SIMULATOR
#include <time.h>
#endif

/*
 * How it runs. The DAC's sink is pulled by its DMA, at the I2S clock. This
 * one has no clock of its own: a tick task (every 10 ms) works out from a
 * microsecond clock how many frames are due since playback started, and
 * hands that many to the encoder, or fewer if the encoder has no room (the
 * link's credits). Frames held back stay due: the next tick sends them, so
 * a link that stalls briefly catches up from the small buffer the mixer
 * already has. One that falls more than PCM_BT_MAX_DEBT behind restarts
 * the clock instead of bursting; nothing is dropped, playback just went
 * slower. A tick that comes late (the pacer's own delay, not the link's)
 * is simply caught up, TICK_MAX frames a tick, unless it's a second late.
 * The count is exact (no rounding per tick), so over any length of time
 * the rate is the clock's.
 *
 * The buffers come as the DAC's do: pcm.c's software volume (or the
 * mixer's frames directly without it) through play(), the next through
 * pcm_play_dma_complete_callback(), and PCM_DMAST_STARTED as each of
 * those starts (which prepares the one after it in the other half of the
 * double buffer, so the one being read is never written). With 24-bit software volume (the Eros Q) they hold 32-bit
 * samples; the encoder gets 16-bit ones.
 *
 * Locking is the DMA drivers': while pcm_play_lock() is held the tick only
 * notes that it's due, and unlock() runs it.
 */

#if defined(WANT_SWVOL) && defined(WANT_SWVOL_32)
typedef int32_t sample_t;
#define TO_16(s)    clip_sample_16((s) >> (PCM_NATIVE_BITDEPTH - 16))
#else
typedef int16_t sample_t;
#define TO_16(s)    (s)
#endif
#define FRAME_BYTES     (2 * sizeof(sample_t))
#define CHUNK           256     /* frames per write to the encoder */
#define TICK_MAX        2048    /* frames per tick at most */

static const unsigned long samprs[] = { SAMPR_44 };

static const struct pcm_bt_encoder *encoder;
static int16_t staging[CHUNK * 2];

static volatile bool playing;
static const sample_t *cur;     /* the buffer being sent */
static size_t cur_frames;       /* frames of it left */

static unsigned long long t0;   /* the clock's start, microseconds */
static unsigned long sent;      /* frames sent since t0 (< 1 s + due) */

static int lock_count;
static bool pending;            /* a tick came while locked */

static struct pcm_bt_stats stats;

unsigned long long pcm_bt_clock_us(void)
{
#if defined(SIMULATOR)
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (unsigned long long)ts.tv_sec * 1000000 + ts.tv_nsec / 1000;
#elif CONFIG_CPU == X1000
    return __ost_read64() / OST_TICKS_PER_US;
#else
    return (unsigned long long)current_tick * (1000000 / HZ);
#endif
}

static unsigned long rate(void)
{
    unsigned long f = bt_pcm_sink.configured_freq;
    return samprs[f < ARRAYLEN(samprs) ? f : 0];
}

/* the next buffer, false if playback stopped */
static bool next_buffer(void)
{
    const void *addr;
    size_t size;
    if (!pcm_play_dma_complete_callback(PCM_DMAST_OK, &addr, &size) ||
        !addr || !size)
        return false;
    cur = addr;
    cur_frames = size / FRAME_BYTES;
    pcm_play_dma_status_callback(PCM_DMAST_STARTED);
    return true;
}

/* n frames to the encoder: the mixer's, silence after a stop */
static void send(int n)
{
    bool silent = false;
    while (n > 0)
    {
        int k = MIN(n, CHUNK);
        if (!silent && !cur_frames && (!playing || !next_buffer()))
        {
            silent = true;      /* stopped within this tick */
            stats.underruns++;
        }
        if (silent)
        {
            memset(staging, 0, k * 2 * sizeof(int16_t));
            stats.silent += k;
        }
        else
        {
            k = MIN((size_t)k, cur_frames);
            for (int i = 0; i < 2 * k; i++)
                staging[i] = TO_16(cur[i]);
            cur += 2 * k;
            cur_frames -= k;
        }
        if (encoder)
            encoder->write(staging, k);
        stats.frames += k;
        n -= k;
    }
}

static void pace(void)
{
    unsigned long long now = pcm_bt_clock_us();
    unsigned long r = rate();
    long due = (long)((now - t0) * r / 1000000) - (long)sent;
    if (due <= 0)
        return;
    if (due > (long)(2 * r / HZ))
        stats.late++;
    if (due > (long)r)
    {
        /* more than a second late (the system held up): start again from
           here rather than send a second at once */
        stats.resyncs++;
        t0 = now;
        sent = 0;
        due = r / HZ;
    }
    long n = MIN(due, TICK_MAX);
    if (encoder && encoder->room)
    {
        int room = MAX(encoder->room(), 0);
        if (room < n)
        {
            stats.held++;
            n = room;
            if (due - n > PCM_BT_MAX_DEBT)
            {
                /* the link fell far behind: it sets the pace from here,
                   not a burst to catch up */
                stats.resyncs++;
                t0 = now;
                sent = 0;
            }
        }
    }
    if (n <= 0)
        return;
    send(n);
    sent += n;
    /* a whole second is exact: move the start on, keeping the numbers small */
    while (sent >= r)
    {
        sent -= r;
        t0 += 1000000;
    }
}

/* the tick task: in the timer's interrupt */
static void tick(void)
{
    if (!playing)
        return;
    if (lock_count)
    {
        pending = true;
        return;
    }
    pace();
}

static void sink_init(void)
{
    tick_add_task(tick);
}

static void sink_postinit(void)
{
}

static void sink_set_freq(uint16_t freq)
{
    (void)freq;     /* 44.1 kHz only; the encoder is told when it starts */
}

static void sink_lock(void)
{
    int irq = disable_irq_save();
    ++lock_count;
    restore_irq(irq);
}

static void sink_unlock(void)
{
    int irq = disable_irq_save();
    if (--lock_count == 0 && pending)
    {
        pending = false;
        if (playing)
            pace();
    }
    restore_irq(irq);
}

static void sink_play(const void *addr, size_t size)
{
    int irq = disable_irq_save();
    cur = addr;
    cur_frames = size / FRAME_BYTES;
    pending = false;
    t0 = pcm_bt_clock_us();
    sent = 0;
    if (!stats.since_us)
        stats.since_us = t0;
    playing = true;
    restore_irq(irq);
    /* no PCM_DMAST_STARTED for this first one: pcm.c's start has already
       prepared it and the next (software volume's double buffer); only
       for each one after (next_buffer()), as the SDL sink does */
    if (encoder && encoder->started)
        encoder->started(true);
}

static void sink_stop(void)
{
    int irq = disable_irq_save();
    bool was = playing;
    playing = false;
    cur = NULL;
    cur_frames = 0;
    pending = false;
    restore_irq(irq);
    if (was && encoder && encoder->started)
        encoder->started(false);
}

struct pcm_sink bt_pcm_sink = {
    .caps = {
        .samprs       = samprs,
        .num_samprs   = ARRAYLEN(samprs),
        .default_freq = 0,
#ifdef WANT_SWVOL
        .volume_type  = PCM_SINK_SWVOL,     /* the volume buttons as now */
#else
        .volume_type  = PCM_SINK_HWVOL,
#endif
    },
    .ops = {
        .init     = sink_init,
        .postinit = sink_postinit,
        .set_freq = sink_set_freq,
        .lock     = sink_lock,
        .unlock   = sink_unlock,
        .play     = sink_play,
        .stop     = sink_stop,
    },
};

/* without one, the frames are paced and dropped (the link isn't up) */
void pcm_bt_set_encoder(const struct pcm_bt_encoder *enc)
{
    int irq = disable_irq_save();
    encoder = enc;
    restore_irq(irq);
}

/* absolute volume (AVRCP, B-T08): the headphones apply the volume, so the
 * route to Bluetooth applies 0 dB. Any thread; the caller then runs
 * setvol(), which reapplies the volume */
static volatile bool absvol;

void pcm_bt_set_absvol(bool on)
{
    absvol = on;
}

bool pcm_bt_absvol(void)
{
    return absvol;
}

void pcm_bt_get_stats(struct pcm_bt_stats *s)
{
    int irq = disable_irq_save();
    *s = stats;
    restore_irq(irq);
}

#if defined(SIMULATOR) || !defined(EROS_QN)
/* no amplifier to switch here (the simulator, other targets); the Eros Q's
 * is in audiohw-erosqnative.c */
void pcm_bt_target_route(bool bt)
{
    (void)bt;
}
#endif

#endif /* QUAVER_BLUETOOTH */

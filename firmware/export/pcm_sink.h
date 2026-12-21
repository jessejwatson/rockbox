/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Copyright (C) 2025 by Sho Tanimoto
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
#pragma once
#include <stddef.h>
#include <stdint.h>
#include <stdbool.h>

#include "config.h"

#define PCM_SINK_HWVOL 0
#ifdef WANT_SWVOL
#define PCM_SINK_SWVOL 1
#endif

struct pcm_sink_caps {
    const unsigned long* samprs;
    uint8_t              num_samprs;
    uint8_t              default_freq;
    uint8_t              volume_type;
};

struct pcm_sink_ops {
    void (*init)(void);
    void (*postinit)(void);
    void (*set_freq)(uint16_t freq);
    void (*lock)(void);
    void (*unlock)(void);
    void (*play)(const void* addr, size_t size);
    void (*stop)(void);
};

struct pcm_sink {
    /* characteristics */
    struct pcm_sink_caps caps;

    /* operations */
    const struct pcm_sink_ops ops;

    /* runtime states */
    unsigned long pending_freq;
    unsigned long configured_freq;
};

enum pcm_sink_ids {
    PCM_SINK_BUILTIN = 0,
#ifdef USB_ENABLE_IAP
    PCM_SINK_IAP,
#endif
#ifdef QUAVER_BLUETOOTH
    PCM_SINK_BT,    /* quaver (B-T04): to Bluetooth headphones */
#endif
    PCM_SINK_NUM
};

/* defined in each platform pcm source */
extern struct pcm_sink builtin_pcm_sink;

#ifdef QUAVER_BLUETOOTH
/* quaver (B-T04): the Bluetooth sink (firmware/pcm_sink_bt.c). The mixer's
 * output, 44.1 kHz stereo 16 bit, after software volume, goes to an
 * encoder (A2DP's SBC) instead of the DAC. It's pulled at the sample rate
 * by a microsecond clock, a tick at a time, as much as the encoder has
 * room for: the link paces it, not the I2S clock. */
extern struct pcm_sink bt_pcm_sink;

struct pcm_bt_encoder {
    /* frames it can take now (the link's credits); NULL: all due */
    int  (*room)(void);
    /* count frames of interleaved 16-bit stereo. In the pacer's context
     * (the tick's interrupt): queue them, don't block */
    void (*write)(const int16_t *frames, int count);
    /* playback to it started or stopped (a gap follows), optional */
    void (*started)(bool playing);
};

struct pcm_bt_stats {
    unsigned long long frames;  /* handed to the encoder */
    unsigned long long silent;  /* of them, silence: the mixer had none */
    unsigned long underruns;    /* ticks that wrote silence */
    unsigned long held;         /* ticks the encoder took less than due */
    unsigned long late;         /* ticks that found over 2 ticks' due: the
                                 * pacer itself late (caught up) */
    unsigned long resyncs;      /* the clock restarted: the link fell
                                 * behind by more than PCM_BT_MAX_DEBT,
                                 * or the pacer was a second late */
    unsigned long long since_us;/* the first play, pcm_bt_clock_us() */
};

/* PCM_BT_MAX_DEBT: frames the link may fall behind before the clock is
 * restarted (100 ms); nothing is dropped, playback just went slower */
#define PCM_BT_MAX_DEBT     4410

void pcm_bt_set_encoder(const struct pcm_bt_encoder *enc);
void pcm_bt_get_stats(struct pcm_bt_stats *stats);
unsigned long long pcm_bt_clock_us(void);
/* absolute volume (AVRCP): while on, the route to Bluetooth applies 0 dB
 * and the headphones the volume; call setvol() after a change */
void pcm_bt_set_absvol(bool on);
bool pcm_bt_absvol(void);
/* the target's: the DAC's output (headphone amplifier) on or off, as the
 * Bluetooth sink is left or chosen; called by mixer_switch_sink() */
void pcm_bt_target_route(bool bt);
#endif /* QUAVER_BLUETOOTH */

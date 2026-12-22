/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Bluetooth A2DP source, the glue (B-T08). Between the Bluetooth
 * sink (B-T04, firmware/pcm_sink_bt.c: the mixer's output, paced) and the
 * stack's A2DP data path (B-T03): a ring of PCM the sink writes into and
 * the stack's media task reads out of, and the stream's life: where the
 * sound goes as the headphones connect, start, stop and go.
 * docs/quaver/DESIGN.md, "Bluetooth: A2DP audio".
 *
 *  - A2DP opens (the headphones connected): the sink becomes Bluetooth's,
 *    so everything plays to them (quaver_bt_route()).
 *  - Playback starts on the sink (its started(true)): the stream is asked
 *    to start (ops->start, from poll(): within 200 ms; again each second
 *    until it has); meanwhile the ring fills and the sink holds playback
 *    back, so nothing is lost.
 *  - The stream started: the stack reads (quaver_bt_a2dp_read()), as fast
 *    as the link takes it; the ring's free space is the sink's room, so
 *    the link paces the mixer.
 *  - Playback stops on the sink: after 3 s of quiet the stream is asked to
 *    suspend (the headphones may sleep); playing again starts it again.
 *  - The player pauses or stops (B-T14): the stream suspends within half a
 *    second, though the mixer pads the pause with 3 s of silence. Headphones
 *    that go by the stream (AirPods: our play status doesn't reach them,
 *    docs/quaver/BLUETOOTH.md) see it stop, so their button sends Play, not
 *    Pause again. While it's held, the silence is dropped as it comes and
 *    any other sound (a voice prompt) starts the stream again.
 *  - A2DP closes (the headphones disconnect cleanly): back to the socket.
 *  - The link drops: quaver_bt_disconnected(), paused first by Pam's policy,
 *    then the socket.
 * The route changes run in the UI thread (SYS_QUAVER_BT), as the stack's
 * calls may come from any thread and a switch waits for a pause's fade.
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
#include "system.h"
#include "kernel.h"
#include "pcm_sink.h"
#include "audio.h"
#include "quaver.h"

#define RING        8192            /* frames: 186 ms at 44.1 kHz */
#define LEVEL       6615            /* the sink fills it to 150 ms, no more:
                                     * the delay, against the link's jitter
                                     * (the stack queues SBC behind it) */
#define PRIME       (LEVEL / 2)     /* reading waits for 75 ms in the ring:
                                     * at the start, and after it ran dry
                                     * (a late pacer, or a reader's burst as
                                     * the link catches up), so one gap gives
                                     * the slack back instead of many */
#define SUSPEND_AFTER (3 * HZ)      /* quiet this long: the stream suspends */
#define HELD_AFTER  (HZ / 2)        /* the player paused or stopped this long:
                                     * the stream suspends (its fade is done) */

static int16_t ring[RING * 2];
static volatile unsigned long ring_in, ring_out;    /* frames, ever */

static const struct quaver_bt_a2dp_ops *ops;
enum stream { CLOSED, OPEN, STARTING, STARTED };
static volatile int stream = CLOSED;
static bool priming = true;         /* see PRIME */
static volatile bool playing;       /* the sink plays (its started()) */
static volatile long quiet_since;   /* when it stopped; 0 playing */
static long held_since;             /* the player paused or stopped; 0 not */
static bool suspend_asked;          /* held: asked once, until the answer */
static struct quaver_bt_a2dp_stats stats;

/* --- the sink's encoder hook: the pacer's interrupt ------------------- */

static int enc_room(void)
{
    int queued = (int)(ring_in - ring_out);
    return queued < LEVEL ? LEVEL - queued : 0;
}

static void enc_write(const int16_t *frames, int count)
{
    unsigned long in = ring_in;
    while (count > 0)
    {
        unsigned long at = in % RING;
        int n = MIN(count, (int)(RING - at));
        memcpy(&ring[2 * at], frames, n * 4);
        frames += 2 * n;
        count -= n;
        in += n;
    }
    ring_in = in;       /* after the copy: the reader sees whole frames */
}

/* from the sink, maybe its interrupt: only flags; poll() acts on them */
static void enc_started(bool on)
{
    playing = on;
    quiet_since = on ? 0 : (current_tick | 1);
}

static const struct pcm_bt_encoder encoder = {
    .room    = enc_room,
    .write   = enc_write,
    .started = enc_started,
};

/* --- the stack's side ------------------------------------------------- */

int quaver_bt_a2dp_read(int16_t *out, int frames)
{
    if (stream != STARTED)
        return 0;
    unsigned long avail = ring_in - ring_out;
    int got = 0;
    bool was_priming = priming;
    if (priming && avail < PRIME && playing)
        avail = 0;                  /* silence until there's slack */
    else
        priming = false;
    while (got < frames && avail)
    {
        unsigned long at = ring_out % RING;
        int n = MIN(frames - got, (int)MIN(avail, RING - at));
        memcpy(out + 2 * got, &ring[2 * at], n * 4);
        got += n;
        avail -= n;
        ring_out += n;
    }
    stats.frames += got;
    if (got < frames)
    {
        if (playing)
        {
            if (!was_priming)       /* ran dry: the sink fell behind */
                stats.short_reads++;
            priming = true;
        }
        memset(out + 2 * got, 0, (frames - got) * 4);
    }
    return got;
}

void quaver_bt_a2dp_open(const struct quaver_bt_a2dp_ops *o)
{
    ops = o;
    ring_out = ring_in;
    stream = OPEN;
    stats.opens++;
    quaver_bt_avrcp_a2dp(QUAVER_BT_A2DP_EV_OPEN);
}

void quaver_bt_a2dp_started(void)
{
    if (stream == CLOSED)
        return;
    priming = true;
    stream = STARTED;
    suspend_asked = false;
    quaver_bt_avrcp_streaming(true);    /* absolute volume may take over */
}

void quaver_bt_a2dp_suspended(void)
{
    if (stream == CLOSED)
        return;
    stream = OPEN;                      /* playing: poll() asks again */
    suspend_asked = false;
    quaver_bt_avrcp_streaming(false);
}

void quaver_bt_a2dp_close(bool lost)
{
    if (stream == CLOSED)
        return;
    stream = CLOSED;
    ops = NULL;
    quaver_bt_avrcp_streaming(false);
    quaver_bt_avrcp_a2dp(lost ? QUAVER_BT_A2DP_EV_LOST
                              : QUAVER_BT_A2DP_EV_CLOSE);
}

/* the player paused or stopped (not playing a track) */
static bool player_held(void)
{
    int st = audio_status();
    return !(st & AUDIO_STATUS_PLAY) || (st & AUDIO_STATUS_PAUSE);
}

/* within this of 0 is silence (-78 dBFS): the sink's silence comes out as
 * -1s, its rounding */
#define SILENT      4
static inline bool silent(int s)
{
    return s >= -SILENT && s <= SILENT;
}

/* the first frame from ring_out on that isn't silent; ring_in if none */
static unsigned long first_sound(void)
{
    unsigned long out = ring_out, in = ring_in;
    while (out != in)
    {
        const int16_t *f = &ring[2 * (out % RING)];
        if (!silent(f[0]) || !silent(f[1]))
            break;
        out++;
    }
    return out;
}

/* while held and the stream isn't started: the ring's leading silence goes
 * (the mixer's padding, as it'd play), so the sink runs on, as to the
 * socket, and its own idle stop comes; true if sound is left in it.
 * Rockbox's threads are cooperative: the stack's reader only reads a
 * started stream, the sink's interrupt only adds. */
static bool drop_silence(void)
{
    ring_out = first_sound();
    return ring_out != ring_in;
}

/* the stack's timer, five times a second, in a thread: a stream asked to
 * start as the sink plays (again, a second later, if the start didn't
 * come), and a stream quiet long enough, or held, suspends */
void quaver_bt_a2dp_poll(void)
{
    static long asked;
    bool held = player_held();
    if (!held)
        held_since = 0;
    else if (!held_since)
        held_since = current_tick | 1;
    bool hold = held && TIME_AFTER(current_tick, held_since + HELD_AFTER);
    bool sound = playing;
    if (held && stream == OPEN)
        sound = playing && drop_silence();
    if (sound && ops && ops->start && (stream == OPEN ||
        (stream == STARTING && TIME_AFTER(current_tick, asked + HZ))))
    {
        stream = STARTING;
        asked = current_tick;
        stats.starts++;
        ops->start();
    }
    long q = quiet_since;
    if (stream == STARTED && !playing && q &&
        TIME_AFTER(current_tick, q + SUSPEND_AFTER) && ops && ops->suspend)
    {
        quiet_since = 0;
        stats.suspends++;
        ops->suspend();
    }
    else if (stream == STARTED && hold && !suspend_asked &&
             first_sound() == ring_in && ops && ops->suspend)
    {
        /* only silence queued: a voice prompt while paused plays out */
        suspend_asked = true;
        stats.suspends++;
        ops->suspend();
    }
}

void quaver_bt_a2dp_get_stats(struct quaver_bt_a2dp_stats *out)
{
    *out = stats;
    out->stream = stream;
    out->queued = ring_in - ring_out;
}

/* --- the UI thread (SYS_QUAVER_BT): where the sound goes -------------- */

void quaver_bt_a2dp_event(int ev)
{
    switch (ev)
    {
        case QUAVER_BT_A2DP_EV_OPEN:
            pcm_bt_set_encoder(&encoder);
            quaver_bt_route(true);
            break;
        case QUAVER_BT_A2DP_EV_CLOSE:
            quaver_bt_route(false);
            break;
        case QUAVER_BT_A2DP_EV_LOST:
            quaver_bt_disconnected();   /* paused first, by the policy */
            break;
    }
}

#endif /* QUAVER_BLUETOOTH */

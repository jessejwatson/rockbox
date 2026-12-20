/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: a volume each for Music, Podcasts, the Daily Briefing and Sounds
 * (B1-T75). The kinds are the speed's (QUAVER_SPEED_*, quaver.h).
 *
 * global_status.volume stays what stock makes it: the volume now, whoever
 * sets it. It belongs to the kind playing, or played last. Nothing hooks
 * the callers: collect() compares it with the last value put here, and a
 * difference is a change of the user's, kept for that kind in
 * global_status.quaver_volume[] (.resume.cfg). At a change of kind the new
 * kind's is put in place.
 *
 * Not the user's, so never kept:
 * - the limit's doing (Volume Limit, Kids Mode's cap): quaver_volume[] has
 *   the volume asked for, put() the volume allowed;
 * - a fade's: Sounds' timer's (quaver_volume_hold()) and the Pomodoro's
 *   end and start (quaver_volume_hold_by(), PT-T05), each its own hold,
 *   so one ending doesn't let the other's steps be kept; a change of kind
 *   in a fade doesn't end it either (its owner does, and the volume is
 *   then the new kind's);
 * - a stand-in during a skip (below);
 * - the volume while the player is a computer's USB sound card.
 * An accessory's mute (iap_set_mute()) leaves global_status.volume alone.
 *
 * When. Volume acts on what's heard now, not on what's decoded (as speed
 * does), so the old track's audio must be gone first. quaver.c's handlers
 * call in here, in the audio thread:
 * - START_PLAYBACK, from stopped: nothing is left to hear;
 * - TRACK_FINISH, automatic: sent as the next track starts to be heard;
 * - TRACK_FINISH, by hand: up to 2 s of the old track is still queued, and
 *   stock drops it just after. It's dropped here first (drain()). After a pick the
 *   playlist is on the new track. After Next / Prev it isn't yet, so if the
 *   tracks around are of another kind, the quietest of their volumes stands
 *   in until the tick sees which one plays.
 * The tick (UI thread) corrects anything the events missed.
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
#include <string.h>
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "audio.h"
#include "sound.h"
#include "appevents.h"
#include "playback.h"
#include "pcmbuf.h"
#include "playlist.h"
#include "settings.h"
#include "usb.h"
#include "iap-usb.h"
#ifdef IPOD_ACCESSORY_PROTOCOL
#include "iap/iap-core.h"
#endif
#include "quaver.h"

static int * const vol = global_status.quaver_volume; /* by QUAVER_SPEED_* */

static bool ready;          /* quaver_volume_init() has run */
static int cur;             /* the kind global_status.volume belongs to */
static int shown;           /* global_status.volume as last put or kept */
static int limit;           /* the volume limit then */
static unsigned held;       /* a fade has the volume: QUAVER_VOLUME_BY_* */
static bool standin;        /* a skip's stand-in volume */
static bool computer;       /* it was the computer's */

static char left[MAX_PATH]; /* the track that just finished: the playing */
static long left_until;     /* id3 can still be its, until then */
static bool waiting;        /* the tick has another kind to put, since: */
static long waiting_since;
static volatile int next_kind = -1; /* the next track's, near the end */
static long next_look;

#define LEFT_GRACE      (2 * HZ)
#define WAIT_MOST       (HZ / 2)
#define NEXT_MS         10000   /* how near the end it's looked up */
#define DRAIN           (HZ / 20)

static bool computer_has_it(void)
{
#if defined(USB_ENABLE_AUDIO) || defined(HAVE_HOST_USB_AUDIO)
    return usb_audio_get_active();
#else
    return false;
#endif
}

static void put(int v)
{
#ifdef IPOD_ACCESSORY_PROTOCOL
    if (device.mute)
    {
        /* still muted, with this to come back to */
        global_status.volume = MAX(sound_min(SOUND_VOLUME),
                                   MIN(v, global_settings.volume_limit));
        iap_set_mute(true);
    }
    else
#endif
    {
        sound_set_volume(v);    /* within the limit */
        iap_on_volume(global_status.volume);
    }
    shown = global_status.volume;
    limit = global_settings.volume_limit;
}

/* A volume set since the last look is the current kind's */
static void collect(void)
{
    if (!ready || held || standin || computer || computer_has_it())
        return;

    int now = global_status.volume;
    /* the first run, or Reset Settings: the volume there is, for all */
    for (int k = 0; k < QUAVER_SPEED_KINDS; k++)
        if (vol[k] == QUAVER_VOLUME_UNSET)
            vol[k] = now;
    if (now == shown)
        return;
    /* brought down to a limit lowered since: not the user's volume */
    if (now != global_settings.volume_limit ||
        shown <= global_settings.volume_limit)
        vol[cur] = now;
    shown = now;
}

static void switch_to(int kind)
{
    if (!ready || computer || computer_has_it() || (kind == cur && !standin))
        return;
    collect();
    standin = waiting = false;  /* not held: its owner ends it (PT-T05) */
    cur = kind;
    put(vol[kind]);
}

/* the kind of the track steps on in the playlist, -1 if there's none */
static int playlist_kind(int steps, char *path, size_t size)
{
    const char *p = playlist_peek(steps, path, size);
    return p ? quaver_speed_kind_of(p) : -1;
}

static char peeked[MAX_PATH];   /* audio thread only */

/* Audio thread: what's queued is dropped, and what the mixer has already
 * taken (about 20 ms) plays out, before another volume is put */
static void drain(void)
{
    pcmbuf_play_stop();
    sleep(DRAIN);
}

void quaver_volume_playback_start(void)
{
    int kind = playlist_kind(0, peeked, sizeof(peeked));
    if (kind < 0 || kind == cur)
        return;
    drain();    /* the end of what was just stopped */
    switch_to(kind);
}

void quaver_volume_track_finish(const struct track_event *ev)
{
    if (!ready || !ev->id3)
        return;
    strmemccpy(left, ev->id3->path, sizeof(left));
    left_until = current_tick + LEFT_GRACE;
    waiting = false;
    int kind = next_kind;
    next_kind = -1;

    if (ev->flags & TEF_AUTO_SKIP)
    {
        /* it can be heard already: no card read if the tick did it */
        if (kind < 0)
            kind = playlist_kind(1, peeked, sizeof(peeked));
        if (kind >= 0)
            switch_to(kind);
        return;
    }

    const char *p = playlist_peek(0, peeked, sizeof(peeked));
    if (p && strcmp(p, left))
    {
        kind = quaver_speed_kind_of(p);     /* a pick */
        if (kind != cur)
        {
            drain();
            switch_to(kind);
        }
        return;
    }

    /* Next, Prev or a stop: the playlist hasn't moved yet */
    if (held || computer || computer_has_it())
        return;
    collect();
    int v = vol[cur];
    bool mixed = false;
    for (int s = -1; s <= 1; s += 2)
    {
        kind = playlist_kind(s, peeked, sizeof(peeked));
        if (kind >= 0 && kind != cur)
        {
            mixed = true;
            v = MIN(v, vol[kind]);
        }
    }
    if (mixed)
    {
        drain();
        standin = true;
        put(v);
    }
}

void quaver_volume_tick(void)
{
    if (!ready)
        return;
    if (computer_has_it())
    {
        computer = true;
        return;
    }
    if (computer)
    {
        computer = false;
        if (!held)
            put(vol[cur]);
    }

    collect();
    if (global_settings.volume_limit != limit)
        quaver_volume_limit_changed();

    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (!id3 || !id3->path[0])
    {
        waiting = false;
        if (standin && !audio_status())
            switch_to(cur);     /* it was a stop */
        return;
    }

    /* the next track's kind, for an automatic change */
    if (id3->length > id3->elapsed + NEXT_MS)
        next_kind = -1;
    else if (TIME_AFTER(current_tick, next_look))
    {
        char path[MAX_PATH];
        next_look = current_tick + HZ;
        next_kind = playlist_kind(1, path, sizeof(path));
    }

    /* the change is still going on */
    if (TIME_BEFORE(current_tick, left_until) && !strcmp(id3->path, left))
        return;

    int kind = quaver_speed_kind_of(id3->path);
    if (kind == cur && !standin)
    {
        waiting = false;
        return;
    }
    /* While a skip waits for the audio thread, id3 is already its track
     * and the old one is still heard. The playlist moves only once that
     * one is silent: until then, wait (not for ever: a path the playlist
     * spells differently) */
    char path[MAX_PATH];
    const char *p = playlist_peek(0, path, sizeof(path));
    if (p && !strcmp(p, id3->path))
        switch_to(kind);
    else if (!waiting)
    {
        waiting = true;
        waiting_since = current_tick;
    }
    else if (TIME_AFTER(current_tick, waiting_since + WAIT_MOST))
        switch_to(kind);
}

void quaver_volume_hold_by(unsigned who, bool hold)
{
    unsigned was = held;
    if (hold == ((held & who) != 0))
        return;
    if (hold && !was)
        collect();
    held = hold ? held | who : held & ~who;
    if (was && !held)
        put(vol[cur]);  /* the last fade over: the kind's volume back */
}

void quaver_volume_hold(bool hold)
{
    quaver_volume_hold_by(QUAVER_VOLUME_BY_SOUNDS, hold);
}

void quaver_volume_held_set(int v)
{
    if (held)
        vol[cur] = v;
}

void quaver_volume_limit_changed(void)
{
    if (!ready || held || standin || computer || computer_has_it())
    {
        sound_set_volume(global_status.volume); /* down to it, if it's over */
        limit = global_settings.volume_limit;
        return;
    }
    collect();
    put(vol[cur]);
}

void quaver_volume_flush(void)
{
    collect();
}

void quaver_volume_init(void)
{
    cur = global_status.quaver_speed_podcast;
    if (cur < 0 || cur >= QUAVER_SPEED_KINDS)
        cur = QUAVER_SPEED_MUSIC;
    shown = global_status.volume;
    ready = true;
    collect();      /* the first run: the volume there is, for all */
    put(vol[cur]);
}

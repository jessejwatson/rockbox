/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Bluetooth AVRCP target (B-T08). The headphones' buttons into
 * playback, absolute volume, and what plays for the headphones' display.
 * docs/quaver/DESIGN.md, "Bluetooth: headphone controls".
 *
 * The stack's AVRCP binding (Bluedroid's btif_rc callbacks, on its own
 * thread) calls quaver_bt_avrcp_key() and the rest from any thread. They
 * queue; a SYS_QUAVER_BT on the button queue has the UI thread act on
 * them in whatever screen is open (default_event_handler(), as
 * SYS_QUAVER_KIDS), so Next and Prev do what Now Playing's do, chapters
 * included (quaver_chapters() is UI-thread only).
 *
 * Absolute volume: when the headphones support it and the stream goes to
 * them, the player's volume is the headphones' (0-127 over AVRCP) and the
 * Bluetooth sink plays at unity (quaver_bt_absvol_active()), so the sound
 * isn't turned down twice. Otherwise the sink's software volume, as now.
 *
 * Until the stack (QUAVER_BT_STACK undefined), the simulator has a test
 * thread in its place: it reads commands from /.quaver/bt-sim-avrcp and
 * logs what would go to the headphones in /.quaver/bt-sim.log.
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
#include <stdio.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "appevents.h"
#include "audio.h"
#include "button.h"
#include "metadata.h"
#include "playlist.h"
#include "settings.h"
#include "pcm_sink.h"
#include "sound.h"
#include "misc.h"
#include "gui/wps.h"
#include "string-extra.h"
#include "quaver.h"

#ifdef QUAVER_BLUETOOTH

#define SEEK_MS     10000   /* FFWD / REW: one press */
#define PREV_RESTART 3000   /* ms in: Prev restarts the track (as wps.c) */

/* --- from the binding's thread to the UI thread ------------------------ */

enum ev_kind { EV_KEY, EV_ABSVOL, EV_ABSVOL_STATE, EV_A2DP, EV_EAR };
struct ev { uint8_t kind; int8_t value; };

#define EVENTS 16
static struct ev events[EVENTS];
static int ev_head, ev_count;
static volatile bool pending;   /* SYS_QUAVER_BT is on its way */
static long posted;             /* when; a screen that loses it (one not
                                 * calling default_event_handler()) mustn't
                                 * stop the next ones: posted again after 1 s */

static void ev_put(int kind, int value)
{
    int old = disable_irq_save();
    if (ev_count == EVENTS)             /* full: the oldest goes */
    {
        ev_head = (ev_head + 1) % EVENTS;
        ev_count--;
    }
    events[(ev_head + ev_count) % EVENTS] = (struct ev){ kind, value };
    ev_count++;
    bool post = !pending || TIME_AFTER(current_tick, posted + HZ);
    pending = true;
    if (post)
        posted = current_tick;
    restore_irq(old);
    if (post)
        button_queue_post(SYS_QUAVER_BT, 0);
}

static bool ev_take(struct ev *out)
{
    int old = disable_irq_save();
    bool got = ev_count > 0;
    if (got)
    {
        *out = events[ev_head];
        ev_head = (ev_head + 1) % EVENTS;
        ev_count--;
    }
    else
        pending = false;
    restore_irq(old);
    return got;
}

/* --- the binding ------------------------------------------------------- */

static const struct quaver_bt_avrcp_ops *ops;
static volatile bool peer_absvol;   /* the headphones take absolute volume */
static volatile bool streaming;     /* A2DP plays to them */
static volatile bool absvol_on;     /* the UI thread's view of both */
static int absvol_sent = -1;        /* 0-127 last sent or heard, -1 none */
static volatile unsigned track_serial;  /* bumped on each track change */

static void track_changed(unsigned short id, void *data)
{
    (void)id; (void)data;
    track_serial++;
}

static void subscribe(void)
{
    static bool subscribed;
    if (!subscribed)
    {
        add_event(PLAYBACK_EVENT_TRACK_CHANGE, track_changed);
        subscribed = true;
    }
}

void quaver_bt_avrcp_bind(const struct quaver_bt_avrcp_ops *o)
{
    subscribe();
    ops = o;
    if (!o)                             /* the link went: back to software */
        quaver_bt_avrcp_absvol_peer(false);
}

void quaver_bt_avrcp_key(int key, bool pressed)
{
    if (pressed)            /* a press acts; its release doesn't */
        ev_put(EV_KEY, key);
}

void quaver_bt_avrcp_absvol(int v)
{
    ev_put(EV_ABSVOL, MIN(MAX(v, 0), 127));
}

void quaver_bt_avrcp_absvol_peer(bool supported)
{
    peer_absvol = supported;
    ev_put(EV_ABSVOL_STATE, 0);
}

void quaver_bt_avrcp_streaming(bool on)
{
    streaming = on;
    ev_put(EV_ABSVOL_STATE, 0);
}

/* A2DP's route changes, for the UI thread (apps/quaver_bt_a2dp.c) */
void quaver_bt_avrcp_a2dp(int ev)
{
    ev_put(EV_A2DP, ev);
}

/* B-T16: the buds in the ear, for the UI thread (apps/quaver_bt_aap.c) */
void quaver_bt_avrcp_ear(int in_ear)
{
    ev_put(EV_EAR, in_ear);
}

bool quaver_bt_absvol_active(void)
{
    return absvol_on;
}

/* --- absolute volume --------------------------------------------------- */

/* the player's volume (sound units) <-> AVRCP's 0-127, linear in steps */
int quaver_bt_absvol_to(int vol)
{
    int min = sound_min(SOUND_VOLUME), max = sound_max(SOUND_VOLUME);
    if (max <= min)
        return 127;
    vol = MIN(MAX(vol, min), max);
    return ((vol - min) * 127 + (max - min) / 2) / (max - min);
}

int quaver_bt_absvol_from(int v)
{
    int min = sound_min(SOUND_VOLUME), max = sound_max(SOUND_VOLUME);
    int step = MAX(sound_steps(SOUND_VOLUME), 1);
    v = MIN(MAX(v, 0), 127);
    int steps = ((max - min) / step * v + 63) / 127;
    return min + steps * step;
}

static void send_absvol(int v)
{
    absvol_sent = v;
    if (ops && ops->set_absvol)
        ops->set_absvol(v);
}

/* setvol() (apps/misc.c): the player's volume changed */
void quaver_bt_on_volume(int vol)
{
    if (!absvol_on)
        return;
    /* the headphones' own change, coming back: no echo */
    if (absvol_sent >= 0 && quaver_bt_absvol_from(absvol_sent) == vol)
        return;
    send_absvol(quaver_bt_absvol_to(vol));
}

static void absvol_state(void)
{
    bool on = peer_absvol && streaming;
    if (on == absvol_on)
        return;
    absvol_on = on;
    pcm_bt_set_absvol(on);  /* B-T04: the sink at 0 dB, the headphones
                             * have the volume */
    absvol_sent = -1;
    if (on)                 /* the headphones start at the player's volume */
        send_absvol(quaver_bt_absvol_to(global_status.volume));
    setvol();               /* the sink to unity, or back to its volume */
}

static void absvol_heard(int v)
{
    if (!absvol_on)
        return;
    absvol_sent = v;
    int vol = quaver_bt_absvol_from(v);
    if (vol != global_status.volume)
    {
        global_status.volume = vol;
        setvol();           /* shows on the player; not sent back */
    }
}

/* --- the buttons ------------------------------------------------------- */

static int play_state(void)
{
    int st = audio_status();
    if (!(st & AUDIO_STATUS_PLAY))
        return QUAVER_BT_STOPPED;
    return (st & AUDIO_STATUS_PAUSE) ? QUAVER_BT_PAUSED : QUAVER_BT_PLAYING;
}

static void seek_by(long ms)
{
    struct mp3entry *id3 = audio_current_track();
    if (!id3 || play_state() == QUAVER_BT_STOPPED)
        return;
    long pos = (long)id3->elapsed + ms;
    if (pos < 0)
        pos = 0;
    if (id3->length && pos >= (long)id3->length)
    {
        audio_next();           /* past the end: as Now Playing's FFWD */
        return;
    }
    audio_pre_ff_rewind();
    audio_ff_rewind(pos);
}

/* play_pause_note (B-T17): the pause and play here don't refresh the
 * WPS. key() runs in whatever screen is open (SYS_QUAVER_BT), and
 * wps_do_action()'s refresh goes by the activity, which stays the WPS's
 * under Pomodoro opened over the player: it drew the player over the
 * timer. Each screen repaints itself after the event: the WPS's loop
 * (its default case sets update), the others and the status bar at their
 * next action. */
static void key(int k)
{
    int state = play_state();
    switch (k)
    {
        case QUAVER_BT_KEY_PLAY:
            /* while playing, nothing: headphones send Play as they
             * connect, and some twice */
            if (state == QUAVER_BT_PAUSED)
                unpause_action(false);  /* B-T17: see play_pause_note */
            else if (state == QUAVER_BT_STOPPED && playlist_resume() != -1)
                playlist_start(global_status.resume_index,
                               global_status.resume_elapsed,
                               global_status.resume_offset);
            break;
        case QUAVER_BT_KEY_PAUSE:
        case QUAVER_BT_KEY_STOP:    /* a pause: Quaver keeps the place */
            if (state == QUAVER_BT_PLAYING)
                pause_action(false);
            break;
        case QUAVER_BT_KEY_NEXT:
            if (state != QUAVER_BT_STOPPED && !quaver_chapter_skip(1))
                audio_next();
            break;
        case QUAVER_BT_KEY_PREV:
        {
            if (state == QUAVER_BT_STOPPED || quaver_chapter_skip(-1))
                break;
            struct mp3entry *id3 = audio_current_track();
            if (id3 && id3->elapsed >= PREV_RESTART)
            {
                audio_pre_ff_rewind();
                audio_ff_rewind(0);
            }
            else
                audio_prev();
            break;
        }
        case QUAVER_BT_KEY_FFWD:
            seek_by(SEEK_MS);
            break;
        case QUAVER_BT_KEY_REW:
            seek_by(-SEEK_MS);
            break;
        case QUAVER_BT_KEY_VOL_UP:  /* headphones without absolute volume */
            adjust_volume(1);
            break;
        case QUAVER_BT_KEY_VOL_DOWN:
            adjust_volume(-1);
            break;
    }
}

/* SYS_QUAVER_BT, in whatever screen is open (apps/misc.c) */
void quaver_bt_avrcp_event(void)
{
    struct ev e;
    while (ev_take(&e))
    {
        switch (e.kind)
        {
            case EV_KEY:          key(e.value);        break;
            case EV_ABSVOL:       absvol_heard(e.value); break;
            case EV_ABSVOL_STATE: absvol_state();      break;
            case EV_A2DP:         quaver_bt_a2dp_event(e.value); break;
            case EV_EAR:          quaver_bt_aap_ear(e.value); break;
        }
    }
}

/* --- what plays, for the headphones ------------------------------------ */

void quaver_bt_avrcp_now(struct quaver_bt_now *out)
{
    memset(out, 0, sizeof(*out));
    out->status = play_state();
    if (out->status == QUAVER_BT_STOPPED)
        return;
    struct mp3entry *id3 = audio_current_track();
    if (!id3)
        return;
    out->pos_ms = id3->elapsed;
    out->len_ms = id3->length;
    out->track = playlist_get_display_index();
    out->tracks = playlist_amount();
    const char *t = id3->title;
    if (!t || !*t)                  /* no tags: the file's name */
    {
        t = strrchr(id3->path, '/');
        t = t ? t + 1 : id3->path;
    }
    strmemccpy(out->title, t, sizeof(out->title));
    if (id3->artist)
        strmemccpy(out->artist, id3->artist, sizeof(out->artist));
    if (id3->album)
        strmemccpy(out->album, id3->album, sizeof(out->album));
}

/* B-T16: playback's changes (play, pause, stop, another track) as poll()
 * saw them, so the ear's resume knows if anyone else acted */
static volatile unsigned changes;

unsigned quaver_bt_avrcp_changes(void)
{
    return changes;
}

void quaver_bt_avrcp_poll(void)
{
    static int last_status = -1;
    static unsigned last_serial;
    subscribe();            /* B-T16: counted with no headphones bound too */
    int st = play_state();
    bool status = st != last_status, track = track_serial != last_serial;
    last_status = st;
    last_serial = track_serial;
    changes += status + track;
    if (!ops || !ops->notify)
        return;
    if (status)
        ops->notify(QUAVER_BT_NOTE_STATUS);
    if (track)
        ops->notify(QUAVER_BT_NOTE_TRACK);
}

/* --- the simulator's stand-in for the stack ---------------------------- */
#if defined(SIMULATOR) && !defined(QUAVER_BT_STACK)
#include "file.h"

#define SIM_IN  QUAVER_DATA_DIR "/bt-sim-avrcp"
#define SIM_LOG QUAVER_DATA_DIR "/bt-sim.log"

#define sim_log quaver_bt_sim_log
void quaver_bt_sim_log(const char *fmt, ...)
{
    char line[160];
    va_list ap;
    va_start(ap, fmt);
    int n = snprintf(line, sizeof(line), "%ld ", current_tick * (1000 / HZ));
    vsnprintf(line + n, sizeof(line) - n, fmt, ap);
    va_end(ap);
    int fd = open(SIM_LOG, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0)
    {
        write(fd, line, strlen(line));
        write(fd, "\n", 1);
        close(fd);
    }
}

static void sim_set_absvol(int v)
{
    sim_log("set_absvol %d", v);
}

static void sim_notify(int note)
{
    struct quaver_bt_now now;
    quaver_bt_avrcp_now(&now);
    if (note == QUAVER_BT_NOTE_TRACK)
        sim_log("notify track %d/%d \"%s\" \"%s\" %lu ms", now.track,
                now.tracks, now.title, now.artist, (unsigned long)now.len_ms);
    else
        sim_log("notify status %s", now.status == QUAVER_BT_PLAYING ? "playing"
                : now.status == QUAVER_BT_PAUSED ? "paused" : "stopped");
}

static const struct quaver_bt_avrcp_ops sim_ops = {
    .set_absvol = sim_set_absvol,
    .notify = sim_notify,
};

/* A2DP: the headphones accept a start or a suspend 100 ms after it's asked
 * (the binding's calls come from the sink's pacer: only flags here) */
static volatile long sim_start_ack, sim_suspend_ack;

static void sim_a2dp_start(void)
{
    sim_start_ack = current_tick + HZ / 10;
}

static void sim_a2dp_suspend(void)
{
    sim_suspend_ack = current_tick + HZ / 10;
}

static const struct quaver_bt_a2dp_ops sim_a2dp_ops = {
    .start = sim_a2dp_start,
    .suspend = sim_a2dp_suspend,
};

/* the media task's stand-in: reads what's due at 44.1 kHz, 10 ms at a
 * time, by the microsecond clock, as Bluedroid's would for SBC frames;
 * with "a2dp file on", into SIM_PCM */
#define SIM_PCM QUAVER_DATA_DIR "/bt-a2dp.raw"
static volatile bool sim_reading, sim_to_file;
static int16_t sim_buf[2048 * 2];
static long sim_rd_stack[DEFAULT_STACK_SIZE / sizeof(long)];

static void sim_reader(void)
{
    unsigned long long t0 = 0, done = 0, t_line = 0, f_line = 0;
    unsigned long short_line = 0;
    int fd = -1;
    while (1)
    {
        sleep(HZ / 100);
        struct quaver_bt_a2dp_stats st;
        quaver_bt_a2dp_get_stats(&st);
        if (st.stream != 3)             /* not started */
        {
            t0 = 0;
            if (fd >= 0 && !sim_to_file)
            {
                close(fd);
                fd = -1;
            }
            continue;
        }
        unsigned long long now = pcm_bt_clock_us();
        if (!t0)
        {
            t0 = t_line = now;
            done = 0;
            f_line = st.frames;
            short_line = st.short_reads;
            sim_log("a2dp reading");
        }
        if (sim_to_file && fd < 0)
            fd = open(SIM_PCM, O_WRONLY | O_CREAT | O_APPEND, 0666);
        unsigned long long due = (now - t0) * 44100 / 1000000 - done;
        while (due)
        {
            int n = MIN(due, 2048ULL);
            quaver_bt_av_sim_data((uint8_t *)sim_buf, n * 4);
            if (fd >= 0)
                write(fd, sim_buf, n * 4);
            done += n;
            due -= n;
        }
        if (now - t_line >= 5000000)    /* a line every 5 s */
        {
            quaver_bt_a2dp_get_stats(&st);
            unsigned long long f = st.frames - f_line;
            unsigned long long c = f * 100000000ULL / (now - t_line);
            sim_log("a2dp %llu frames in %llu ms = %llu.%02llu Hz, short %lu,"
                    " queued %lu, routed %d", f, (now - t_line) / 1000,
                    c / 100, c % 100, st.short_reads - short_line, st.queued,
                    quaver_bt_routed());
            t_line = now;
            f_line = st.frames;
            short_line = st.short_reads;
        }
    }
}

static const char *const sim_keys[] = {
    [QUAVER_BT_KEY_PLAY] = "play", [QUAVER_BT_KEY_PAUSE] = "pause",
    [QUAVER_BT_KEY_STOP] = "stop", [QUAVER_BT_KEY_NEXT] = "next",
    [QUAVER_BT_KEY_PREV] = "prev", [QUAVER_BT_KEY_FFWD] = "ffwd",
    [QUAVER_BT_KEY_REW] = "rew", [QUAVER_BT_KEY_VOL_UP] = "volup",
    [QUAVER_BT_KEY_VOL_DOWN] = "voldown",
};

/* one line of SIM_IN, as the stack's thread would call */
static void sim_line(char *s)
{
    for (unsigned k = 0; k < ARRAYLEN(sim_keys); k++)
        if (!strcmp(s, sim_keys[k]))
        {
            sim_log("key %s", s);
            quaver_bt_avrcp_key(k, true);
            quaver_bt_avrcp_key(k, false);
            return;
        }
    if (!strncmp(s, "absvol ", 7))
    {
        sim_log("heard absvol %d", atoi(s + 7));
        quaver_bt_avrcp_absvol(atoi(s + 7));
    }
    else if (!strcmp(s, "peer absvol on") || !strcmp(s, "peer absvol off"))
    {
        sim_log("%s", s);
        quaver_bt_avrcp_absvol_peer(s[13] == 'n');
    }
    else if (!strcmp(s, "stream on") || !strcmp(s, "stream off"))
    {
        sim_log("%s", s);
        quaver_bt_avrcp_streaming(s[8] == 'n');
    }
    else if (!strcmp(s, "a2dp open"))
    {
        sim_log("a2dp open");
        quaver_bt_a2dp_open(&sim_a2dp_ops);
    }
    else if (!strcmp(s, "a2dp close") || !strcmp(s, "a2dp lost"))
    {
        sim_log("%s", s);
        quaver_bt_a2dp_close(s[5] == 'l');
    }
    else if (!strcmp(s, "a2dp suspend"))    /* the headphones' own */
    {
        sim_log("%s", s);
        quaver_bt_a2dp_suspended();
    }
    else if (!strcmp(s, "a2dp file on") || !strcmp(s, "a2dp file off"))
    {
        sim_log("%s", s);
        sim_to_file = s[11] == 'n';
    }
    else if (!strcmp(s, "a2dp stats"))
    {
        struct quaver_bt_a2dp_stats st;
        quaver_bt_a2dp_get_stats(&st);
        struct pcm_bt_stats sk;
        pcm_bt_get_stats(&sk);
        sim_log("a2dp stream %d queued %lu frames %llu short %lu opens %lu"
                " starts %lu suspends %lu routed %d; sink frames %llu silent"
                " %llu underruns %lu held %lu late %lu resyncs %lu",
                st.stream, st.queued, st.frames, st.short_reads, st.opens,
                st.starts, st.suspends, quaver_bt_routed(), sk.frames,
                sk.silent, sk.underruns, sk.held, sk.late, sk.resyncs);
    }
    else if (!strcmp(s, "now"))
    {
        struct quaver_bt_now n;
        quaver_bt_avrcp_now(&n);
        sim_log("now %d %lu/%lu ms %d/%d \"%s\" \"%s\" \"%s\" volume %d"
                " absvol %s q %d%s", n.status, (unsigned long)n.pos_ms,
                (unsigned long)n.len_ms, n.track, n.tracks, n.title,
                n.artist, n.album, global_status.volume,
                quaver_bt_absvol_active() ? "on" : "off", ev_count,
                pending ? " pending" : "");
    }
    else if (!strncmp(s, "esp ", 4))   /* into the binding's callbacks */
    {
        sim_log("%s", s);
        quaver_bt_av_sim_line(s + 4);
    }
    else if (*s)
        sim_log("? %s", s);
}

static void sim_thread(void)
{
    quaver_bt_avrcp_bind(&sim_ops);
    sim_log("bound");
    create_thread(sim_reader, sim_rd_stack, sizeof(sim_rd_stack), 0,
                  "bt sim a2dp" IF_PRIO(, PRIORITY_PLAYBACK) IF_COP(, CPU));
    while (1)
    {
        sleep(HZ / 5);
        quaver_bt_avrcp_poll();         /* as the binding's timer would */
        quaver_bt_a2dp_poll();
        quaver_bt_aap_poll();           /* B-T16 */
        quaver_bt_av_sim_tick();
        long a = sim_start_ack, b = sim_suspend_ack;
        if (a && TIME_AFTER(current_tick, a))
        {
            sim_start_ack = 0;
            sim_log("a2dp started");
            quaver_bt_a2dp_started();
        }
        if (b && TIME_AFTER(current_tick, b))
        {
            sim_suspend_ack = 0;
            sim_log("a2dp suspended");
            quaver_bt_a2dp_suspended();
        }
        int fd = open(SIM_IN, O_RDONLY);
        if (fd < 0)
            continue;
        char buf[512];
        int n = read(fd, buf, sizeof(buf) - 1);
        close(fd);
        remove(SIM_IN);
        buf[n > 0 ? n : 0] = '\0';
        char *save;
        for (char *line = strtok_r(buf, "\r\n", &save); line;
             line = strtok_r(NULL, "\r\n", &save))
        {
            sim_line(line);
            sleep(HZ / 10);             /* commands arrive apart */
        }
    }
}

/* the fake stack starts this as Bluetooth comes on (apps/quaver_bt_ui.c) */
void quaver_bt_avrcp_sim_start(void)
{
    static long stack[DEFAULT_STACK_SIZE / sizeof(long)];
    static bool started;
    if (started)
        return;
    started = true;
    create_thread(sim_thread, stack, sizeof(stack), 0, "bt sim avrcp"
                  IF_PRIO(, PRIORITY_BACKGROUND) IF_COP(, CPU));
}
#endif /* SIMULATOR && !QUAVER_BT_STACK */

#endif /* QUAVER_BLUETOOTH */

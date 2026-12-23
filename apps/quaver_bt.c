/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver (B-T04): the app's side of the Bluetooth sink. Which sink plays
 * (the headphone socket or Bluetooth), what a disconnect does, and until
 * A2DP is there, a stub encoder that counts what the sink sends and, for a
 * test, writes it to a file.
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
#include <stdarg.h>
#include "string-extra.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "misc.h"
#include "audio.h"
#include "pcm.h"
#include "pcm_mixer.h"
#include "pcm_sink.h"
#include "quaver.h"

#define TEST_FILE   "/.quaver/bt-test.txt"
#define STATS_FILE  "/.quaver/bt-stats.txt"
#define OUT_FILE    "/.quaver/bt-out.raw"

/* --- the route ------------------------------------------------------------ */

/* The policy on disconnect: pause first (the default), or carry on out of
 * the headphone socket. A setting can replace it later. */
static bool pause_first(void)
{
    return true;
}
static bool (*disconnect_pauses)(void) = pause_first;

void quaver_bt_set_disconnect_policy(bool (*pauses)(void))
{
    disconnect_pauses = pauses ? pauses : pause_first;
}

bool quaver_bt_routed(void)
{
    return pcm_current_sink() == PCM_SINK_BT;
}

/* All the mixer's output (playback, mixes, the chime, beeps) to Bluetooth,
 * or back to the socket. Playing, it carries on from where it was, after a
 * gap of one buffer or so. */
bool quaver_bt_route(bool bt)
{
    return mixer_switch_sink(bt ? PCM_SINK_BT : PCM_SINK_BUILTIN);
}

/* The link dropped (the A2DP side calls this): paused first if the policy
 * says so, then the socket. The pause is let finish (its fade) before the
 * switch, so the tail isn't heard from the socket. */
void quaver_bt_disconnected(void)
{
    if (!quaver_bt_routed())
        return;
    int st = audio_status();
    if (disconnect_pauses() && (st & AUDIO_STATUS_PLAY) &&
        !(st & AUDIO_STATUS_PAUSE))
    {
        audio_pause();
        long end = current_tick + HZ / 2;
        while (!(audio_status() & AUDIO_STATUS_PAUSE) &&
               TIME_BEFORE(current_tick, end))
            sleep(HZ / 50);
        sleep(HZ / 5);  /* the pause's fade */
    }
    quaver_bt_route(false);
}

/* --- the stub encoder ----------------------------------------------------- *
 *
 * In place of SBC and the link until the A2DP side registers its own. It
 * takes everything it's given and counts it (the sink's stats). With the
 * test file, frames go through a ring (its free space is the "credit"
 * the sink is paced by) that a thread empties, into OUT_FILE if asked: so
 * a writer that stalls holds the sink back, as a slow link would.
 */

#define RING        8192            /* frames: 186 ms */
static int16_t ring[RING * 2];
static volatile unsigned long ring_in, ring_out;    /* frames, ever */
static bool use_ring;

static int stub_room(void)
{
    return RING - (int)(ring_in - ring_out);
}

static void stub_write(const int16_t *frames, int count)
{
    if (!use_ring)
        return;
    for (int i = 0; i < count; i++)
    {
        unsigned long at = (ring_in + i) % RING;
        ring[2 * at] = frames[2 * i];
        ring[2 * at + 1] = frames[2 * i + 1];
    }
    ring_in += count;
}

static const struct pcm_bt_encoder stub = {
    .room  = stub_room,
    .write = stub_write,
};

/* --- the test (a simulator, or a card with the test file) ---------------- *
 *
 * /.quaver/bt-test.txt, one setting per line:
 *   file                write what the sink sends to /.quaver/bt-out.raw
 *                       (raw 44.1 kHz stereo 16 bit)
 *   cycle <bt> <dac>    seconds on Bluetooth, then on the socket, again and
 *                       again; <dac> 0: Bluetooth from then on
 *   stall <ms> <every>  the writer stops for <ms> every <every> seconds,
 *                       as a link that holds up
 *   at <s> bt|dac       a switch at <s> seconds (tenths allowed) after the
 *                       test starts; as many lines as wanted, in order
 *   mix <a>|<b>|...     5 s after the start, a mix of those /Sounds files
 *                       (each at 100), as Sounds plays one
 * A line a minute, and a line for each switch, go to /.quaver/bt-stats.txt.
 */

static bool to_file;
static int cycle_bt, cycle_dac;
static int stall_ms, stall_every;
static int power_on_s, power_off_s;     /* B-T09: "power <on> <off>" */
static int usb_every;                   /* B-T09: "usb <every>" */
static int out_fd = -1;
#define AT_MAX 64
static struct { long at; bool bt; } ats[AT_MAX];   /* ticks after start */
static int at_count;
static struct quaver_mix test_mix;

static long stack[DEFAULT_STACK_SIZE / sizeof(long)];

static void stats_line(const char *fmt, ...)
{
    char line[160];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(line, sizeof(line), fmt, ap);
    va_end(ap);
    int fd = open(STATS_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0)
    {
        write(fd, line, strlen(line));
        close(fd);
    }
}

static bool read_test(void)
{
    int fd = open(TEST_FILE, O_RDONLY);
    if (fd < 0)
        return false;
    char line[64];
    while (read_line(fd, line, sizeof(line)) > 0)
    {
        if (!strcmp(line, "file"))
            to_file = true;
        else if (!strncmp(line, "cycle ", 6))
            sscanf(line + 6, "%d %d", &cycle_bt, &cycle_dac);
        else if (!strncmp(line, "power ", 6))
            sscanf(line + 6, "%d %d", &power_on_s, &power_off_s);
        else if (!strncmp(line, "usb ", 4))
            usb_every = atoi(line + 4);
        else if (!strncmp(line, "stall ", 6))
            sscanf(line + 6, "%d %d", &stall_ms, &stall_every);
        else if (!strncmp(line, "at ", 3) && at_count < AT_MAX)
        {
            /* seconds with tenths, by hand: no float formatting here */
            char *p = line + 3;
            long t = strtol(p, &p, 10) * HZ;
            if (*p == '.')
            {
                p++;
                if (*p >= '0' && *p <= '9')
                    t += (*p++ - '0') * HZ / 10;
                while (*p >= '0' && *p <= '9')
                    p++;
            }
            while (*p == ' ')
                p++;
            ats[at_count].at = t;
            ats[at_count++].bt = !strcmp(p, "bt");
        }
        else if (!strncmp(line, "mix ", 4))
        {
            char *p = line + 4, *bar;
            strcpy(test_mix.name, "BT test");
            while (*p && test_mix.count < QUAVER_MIX_MAX_LAYERS)
            {
                bar = strchr(p, '|');
                if (bar)
                    *bar = '\0';
                struct quaver_mix_layer *l = &test_mix.layer[test_mix.count++];
                strmemccpy(l->file, p, sizeof(l->file));
                l->level = 100;
                if (!bar)
                    break;
                p = bar + 1;
            }
        }
    }
    close(fd);
    return true;
}

/* what's in the ring, to the file (or just taken) */
static void drain(void)
{
    unsigned long in = ring_in;
    while (ring_out != in)
    {
        unsigned long at = ring_out % RING;
        unsigned long n = MIN(in - ring_out, RING - at);
        if (out_fd >= 0)
            write(out_fd, &ring[2 * at], n * 4);
        ring_out += n;
    }
}

#ifdef QUAVER_BT_STACK
/* a power change, with the stack's memory figures after it */
static void power_line(unsigned long long t_start, const char *what)
{
    unsigned long long ms = (pcm_bt_clock_us() - t_start) / 1000;
    stats_line("%llu.%03llu s: %s (state %d, stack %d)\n", ms / 1000,
               ms % 1000, what, quaver_bt_power_state(),
               (int)quaver_bt_stack_state());
    /* the report walks the stack's threads: never while they're being
     * made or ended (a turn on or off) */
    int ps = quaver_bt_power_state();
    if (ps != QUAVER_BT_ON && ps != QUAVER_BT_OFF)
        return;
    int fd = open(STATS_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0)
    {
        quaver_bt_stack_report(fd);
        close(fd);
    }
}
#endif

static void test_thread(void)
{
    struct pcm_bt_stats st, last;
    unsigned long long t_last = pcm_bt_clock_us(), t_start = t_last;
    long next_switch = current_tick + 10 * HZ;  /* after the boot */
    long next_stall = stall_every ? current_tick + stall_every * HZ : 0;
    long next_line = current_tick + 60 * HZ;
    long start = current_tick;
    int at_next = 0;
#ifdef QUAVER_BT_STACK
    long next_power = current_tick + 5 * HZ;
    long next_usb = current_tick + usb_every * HZ;
#endif
    bool mixed = false;
    bool bt = false;

    pcm_bt_get_stats(&last);
    stats_line("bt test: cycle %d/%d s, stall %d ms every %d s, file %d,"
               " power %d/%d s, usb every %d s\n", cycle_bt, cycle_dac,
               stall_ms, stall_every, to_file, power_on_s, power_off_s,
               usb_every);
    while (1)
    {
        sleep(HZ / 20);
        drain();

        if (next_stall && TIME_AFTER(current_tick, next_stall))
        {
            sleep(stall_ms * HZ / 1000);
            next_stall = current_tick + stall_every * HZ;
        }

        if (test_mix.count && !mixed &&
            TIME_AFTER(current_tick, start + 5 * HZ))
        {
            mixed = true;
            stats_line("%llu s: mix of %d: %d\n",
                       (pcm_bt_clock_us() - t_start) / 1000000,
                       test_mix.count, quaver_mix_play(&test_mix));
        }

        while (at_next < at_count &&
               TIME_AFTER(current_tick, start + ats[at_next].at))
        {
            bt = ats[at_next++].bt;
            quaver_bt_route(bt);
            unsigned long long ms = (pcm_bt_clock_us() - t_start) / 1000;
            stats_line("%llu.%03llu s: to %s\n", ms / 1000, ms % 1000,
                       bt ? "Bluetooth" : "the socket");
        }

        if (cycle_bt && TIME_AFTER(current_tick, next_switch) &&
            (!bt || cycle_dac))
        {
            bt = !bt;
            quaver_bt_route(bt);
            pcm_bt_get_stats(&st);
            stats_line("%llu s: to %s (audio %x, frames %llu)\n",
                       (pcm_bt_clock_us() - t_start) / 1000000,
                       bt ? "Bluetooth" : "the socket", audio_status(),
                       st.frames);
            next_switch = current_tick + (bt ? cycle_bt : cycle_dac) * HZ;
        }

#ifdef QUAVER_BT_STACK
        /* B-T09: on and off as the toggle does it, and USB's suspend */
        if (power_on_s && TIME_AFTER(current_tick, next_power))
        {
            int ps = quaver_bt_power_state();
            if (ps == QUAVER_BT_ON || ps == QUAVER_BT_OFF)
            {
                bool on = ps == QUAVER_BT_OFF;
                power_line(t_start, on ? "power on" : "power off");
                quaver_bt_power(on);
                next_power = current_tick + (on ? power_on_s : power_off_s) * HZ;
            }
        }
        if (power_on_s)
        {
            static int last_ps = -1;
            int ps = quaver_bt_power_state();
            if (ps != last_ps)
            {
                last_ps = ps;
                power_line(t_start, ps == QUAVER_BT_ON ? "now on" :
                           ps == QUAVER_BT_OFF ? "now off" :
                           ps == QUAVER_BT_TURNING_ON ? "turning on" :
                           "turning off");
            }
        }
        if (usb_every && TIME_AFTER(current_tick, next_usb))
        {
            power_line(t_start, "usb: suspend");
            quaver_bt_suspend();
            power_line(t_start, "usb: suspended");
            sleep(3 * HZ);
            quaver_bt_resume();
            power_line(t_start, "usb: resumed");
            next_usb = current_tick + usb_every * HZ;
        }
#endif

        if (TIME_AFTER(current_tick, next_line))
        {
            /* the rate over the last minute: frames sent / time, while
             * Bluetooth played the whole minute */
            unsigned long long now = pcm_bt_clock_us();
            pcm_bt_get_stats(&st);
            unsigned long long frames = st.frames - last.frames;
            unsigned long long us = now - t_last;
            unsigned long long rate_c = us ? frames * 100000000ULL / us : 0;
            stats_line("%llu s: %s, %llu frames in %llu us = %llu.%02llu Hz;"
                       " total %llu (silent %llu), underruns %lu, held %lu,"
                       " late %lu, resyncs %lu\n",
                       (now - t_start) / 1000000,
                       quaver_bt_routed() ? "BT" : "DAC",
                       frames, us, rate_c / 100, rate_c % 100,
                       st.frames, st.silent, st.underruns, st.held,
                       st.late, st.resyncs);
            last = st;
            t_last = now;
            next_line = current_tick + 60 * HZ;
        }
    }
}

/* --- on and off (B-T04, B-T09) -------------------------------------------
 *
 * The one owner of Bluetooth on and off: Settings' toggle
 * (quaver_bt_power()), the setting at start (quaver_bt_init()), and USB,
 * shutdown and the low battery's shutdown (quaver_bt_suspend() and
 * _resume(), apps/misc.c's system_flush() and system_restore()).
 *
 * On: Bluedroid (B-T03: the controller up, its patch downloaded), then the
 * device manager (B-T07), which pages the last device; the sink is there
 * for A2DP from then on. Off: the sound back to the socket (paused, as a
 * disconnect) if it was Bluetooth's, the manager stopped, then the stack
 * and the controller's transport; nothing stays allocated. Both block for
 * seconds, so a short worker thread does a change asked for from the UI
 * while the screen shows turning on or off; suspend does it there and then.
 * BUSY (a database commit holds the memory) is tried again every few
 * seconds, for a while, while it's still meant to turn on.
 *
 * On the player, and in the simulator with QUAVER_BT_SIM_STACK (Bluedroid
 * over the fake controller, the GAP side simulated by quaver_bt_fakegap.c).
 * Without it the simulator has the UI's fake (quaver_bt_ui.c). */
#ifdef QUAVER_BT_STACK

#include "settings.h"
#include "debug.h"
#include "file.h"
#include "bt_hci_transport.h"

#define BUSY_RETRY      (5 * HZ)
#define BUSY_TRIES      120         /* ten minutes */

static volatile int power = QUAVER_BT_OFF;
static volatile bool cancel_on;     /* suspend: stop waiting for BUSY */
static bool suspended;              /* off for USB or shutdown, not asked */
static unsigned int worker_id;
/* B-T13: 16 KB (or the platform's default if that's more: the sim's).
 * It runs Bluedroid's init and enable, the A2DP and AVRCP set-up and the
 * controller's open. It had DEFAULT_STACK_SIZE + 4 KB: 5 KB on MIPS,
 * where DEFAULT_STACK_SIZE is 1 KB, but about 33 KB in the sim, which is
 * why no sim test showed it. Its peak in the sim: 7.6 KB for an on */
#define WORKER_STACK    MAX(16 * 1024, DEFAULT_STACK_SIZE + 0x1000)
static long worker_stack[WORKER_STACK / sizeof(long)];
static struct mutex power_mtx;      /* one change at a time */

static void power_changed(void)
{
    struct quaver_bt_event ev = { .kind = QUAVER_BT_EV_CHANGED };
    quaver_bt_post(&ev);
}

/* B-T13: with the debug file, each of the controller's steps (power,
 * the UART's first reset, the patch, the baud, the version) into
 * log.txt as the transport starts it */
#define DEBUG_FLAG      "/.rockbox/bluetooth/debug"

static void controller_step(const char *step)
{
    quaver_bt_log("controller: %s", step);
}

/* the caller holds power_mtx.
 *
 * B-T13: a failed on says why. The step and code go to
 * /.quaver/bluetooth/log.txt (logf and DEBUGF are compiled out of player
 * builds), the screen shows "Bluetooth couldn't start (patch)", and the
 * setting goes back to Off: the screen and the setting agree, and a
 * player whose Bluetooth can't start doesn't try again at every boot.
 * Turning it on again is the retry. A suspend's cancel (USB, shutdown)
 * and ten minutes of a database update keep the setting: they pass. With the debug
 * file, the HCI log runs from before the stack starts, so it has the
 * patch download and Bluedroid's init too. */
static void turn_on(void)
{
    long start = current_tick;
    quaver_bt_log_begin();
    quaver_bt_log("turning on");
    quaver_bt_snoop_start();
    if (file_exists(DEBUG_FLAG))
        bt_hci_set_step_log(controller_step);

    const char *failed_at = NULL;
    int r = quaver_bt_stack_on();
    if (r == QUAVER_BT_STACK_ERR_BUSY)
        quaver_bt_log("waiting: a database update holds the memory");
    for (int t = 0; r == QUAVER_BT_STACK_ERR_BUSY && t < BUSY_TRIES; t++)
    {
        for (int w = 0; w < BUSY_RETRY / (HZ / 10) && !cancel_on; w++)
            sleep(HZ / 10);
        if (cancel_on)
            break;
        r = quaver_bt_stack_on();
    }
    if (r == 0)
    {
        quaver_bt_av_up();              /* A2DP and AVRCP (B-T08) */
        if (quaver_bt_devices_start() < 0)
        {
            /* no manager (GAP or its thread): not on with nothing behind
             * it; not the BUSY kind, so no retry */
            quaver_bt_av_down();
            quaver_bt_stack_off();
            r = -1;
            failed_at = "devices";
        }
    }
    else if (r == QUAVER_BT_STACK_ERR_BUSY)
        failed_at = "database update";
    else
        failed_at = quaver_bt_stack_failed_at();
    bt_hci_set_step_log(NULL);
    if (r != QUAVER_BT_STACK_ERR_BUSY && r != QUAVER_BT_STACK_ERR_MEMORY)
        quaver_bt_log("controller: %s", bt_hci_summary());

    if (r == 0)
    {
        quaver_bt_log("on, in %ld ms", (current_tick - start) * 1000 / HZ);
        power = QUAVER_BT_ON;
        return;
    }
    quaver_bt_snoop_stop();
    power = QUAVER_BT_OFF;
    if (r == QUAVER_BT_STACK_ERR_BUSY && cancel_on)
    {
        quaver_bt_log("not turned on: USB or shutdown came first");
        return;
    }
    bool keep = r == QUAVER_BT_STACK_ERR_BUSY;  /* a database update: it
                                                 * passes; the next boot
                                                 * tries again */
    if (!failed_at || !*failed_at)
        failed_at = "unknown";
    quaver_bt_log("on failed at %s, code %d, after %ld ms", failed_at, r,
                  (current_tick - start) * 1000 / HZ);
    struct quaver_bt_event ev = { .kind = QUAVER_BT_EV_ON_FAILED };
    strlcpy(ev.name, failed_at, sizeof(ev.name));
    quaver_bt_post(&ev);
    if (!keep && global_settings.quaver_bluetooth)
    {
        /* settings_save() only asks for a save at the next idle */
        global_settings.quaver_bluetooth = false;
        settings_save();
    }
}

/* the caller holds power_mtx */
static void turn_off(void)
{
    power = QUAVER_BT_TURNING_OFF;
    if (quaver_bt_routed())
        quaver_bt_disconnected();   /* paused, the socket again */
    /* B-T21: the links closed while A2DP is still up, so the disconnect is
     * sent (after av_down() it isn't: the links stayed, the manager waited
     * 3 s for them and the stack's disable 5 to 6.5 s more) */
    quaver_bt_devices_stop();       /* no links left (B-T07) */
    quaver_bt_av_down();            /* the stream closed (B-T08) */
    quaver_bt_stack_off();          /* and the transport */
    quaver_bt_snoop_stop();         /* its debug log last (B-T13) */
    quaver_bt_log("off");
    power = QUAVER_BT_OFF;
}

static void power_worker(void)
{
    mutex_lock(&power_mtx);
    if (power == QUAVER_BT_TURNING_ON)
        turn_on();
    else if (power == QUAVER_BT_TURNING_OFF)
        turn_off();
    mutex_unlock(&power_mtx);
    power_changed();
    /* returns, not thread_exit(): the sim (thread-unix) frees a thread's
     * context only on return; on the player returning ends it the same */
}

static void power_start(bool on)
{
    int now = power;
    if (worker_id)
        thread_wait(worker_id);     /* the last one has finished */
    worker_id = 0;
    cancel_on = false;
    power = on ? QUAVER_BT_TURNING_ON : QUAVER_BT_TURNING_OFF;
    worker_id = create_thread(power_worker, worker_stack,
                              sizeof(worker_stack), 0, "bt power"
                              IF_PRIO(, PRIORITY_BACKGROUND) IF_COP(, CPU));
    if (!worker_id)
        power = now;
    power_changed();
}

void quaver_bt_power(bool on)
{
    int now = power;
    if (now == QUAVER_BT_TURNING_ON || now == QUAVER_BT_TURNING_OFF)
        return;                     /* one change at a time */
    if (global_settings.quaver_bluetooth != on)
    {
        global_settings.quaver_bluetooth = on;
        settings_save();
    }
    if (on == (now == QUAVER_BT_ON) || suspended)
        return;                     /* (suspended: resume() follows it) */
    power_start(on);
}

int quaver_bt_power_state(void)
{
    return power;
}

/* USB, shutdown: off now, in this thread, whatever it was doing; the
 * setting stays as it is */
void quaver_bt_suspend(void)
{
    if (suspended)
        return;
    suspended = true;
    cancel_on = true;               /* a BUSY wait gives up */
    if (worker_id)
        thread_wait(worker_id);
    worker_id = 0;
    mutex_lock(&power_mtx);
    bool was = power != QUAVER_BT_OFF;
    if (was)
        turn_off();
    mutex_unlock(&power_mtx);
    if (was)
        power_changed();
}

/* USB gone: on again if the setting is */
void quaver_bt_resume(void)
{
    if (!suspended)
        return;
    suspended = false;
    if (global_settings.quaver_bluetooth && power == QUAVER_BT_OFF)
        power_start(true);
}

static void power_boot(void)
{
    mutex_init(&power_mtx);
    if (global_settings.quaver_bluetooth)
        power_start(true);
}
#else
void quaver_bt_suspend(void)
{
}

void quaver_bt_resume(void)
{
}

static void power_boot(void)
{
}
#endif /* QUAVER_BT_STACK */

void quaver_bt_init(void)
{
#ifdef SIMULATOR
    quaver_bt_test_init();      /* B-T03: /.quaver/bt-stack-test.txt */
#endif
    power_boot();
    if (!read_test())
    {
        pcm_bt_set_encoder(&stub);  /* counts only */
        return;
    }
    use_ring = true;
    if (to_file)
        out_fd = open(OUT_FILE, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    pcm_bt_set_encoder(&stub);
    create_thread(test_thread, stack, sizeof(stack), 0, "quaver bt test"
                  IF_PRIO(, PRIORITY_PLAYBACK) IF_COP(, CPU));
}

#endif /* QUAVER_BLUETOOTH */

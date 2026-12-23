/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * quaver (B-T03): the simulator's Bluetooth test hook. quaver_bt_init()
 * starts it once. Every second it looks for /.quaver/bt-stack-test.txt: "on",
 * "off" or "report" starts or stops the host stack (apps/quaver_bt_stack.c)
 * over the fake controller (apps/quaver_bt_fakehci.c), deletes the file,
 * and appends the result and the RAM figures to /.quaver/bt-stack-test.out.
 * B-T10: "cycles <n> [<sound>]" runs n power cycles, each one idle,
 * connected to the fake headphones, or streaming <sound> (a file in
 * /Sounds) to them, in turn, with a line for each and nothing allocated
 * after each off.
 * B-T16: "aap [<sound>]" plays <sound> to fake AirPods and takes their
 * buds out and back in, line by line: the pause and resume rules, other
 * headphones (no AAP), and AirPods that refuse it (audio unharmed).
 * B-T17: one step at a time, for trying a screen by hand: "connect
 * [<sound>]" connects fake AirPods (both buds in) and plays <sound>; "ear
 * <p> <s>" puts their buds in (0) or out (1); "key play|pause|stop|next|
 * prev" is their button (AVRCP, as the stack hands it on); "disconnect".
 * B-T23: "toggle <n> [<sound>]" turns Bluetooth on and off n times as
 * the setting's toggle does (quaver_bt_power()), connected to fake
 * AirPods (AAP on) every other time, idle the others, then leaves it off
 * 15 s (a panic after the off showed some seconds later): a line each.
 * Its own thread, not a tick task: a tick runs in interrupt context, where
 * files can't be read and the stack's on and off, which block, can't run.
 * SIMULATOR && QUAVER_BLUETOOTH only.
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
#include <string.h>
#include <stdlib.h>
#include "quaver.h"
#include "audio.h"
#include "qbt_port.h"

#define CMD_FILE QUAVER_DATA_DIR "/bt-stack-test.txt"
#define OUT_FILE QUAVER_DATA_DIR "/bt-stack-test.out"

/* the stack's on() and off() run on this thread: Bluedroid's API calls
 * and its init's waits, not its threads (those have their own stacks) */
static long test_stack[(16 * 1024) / sizeof(long)];
static unsigned int test_thread;

static bool read_command(char *cmd, size_t size)
{
    int fd = open(CMD_FILE, O_RDONLY);
    if (fd < 0)
        return false;
    ssize_t n = read(fd, cmd, size - 1);
    close(fd);
    remove(CMD_FILE);
    if (n < 0)
        n = 0;
    cmd[n] = '\0';
    cmd[strcspn(cmd, "\r\n")] = '\0';
    return true;
}

/* --- B-T10: power cycles, idle, connected and streaming ----------------- */
#ifdef QUAVER_BT_STACK      /* B-T08's A2DP over the stack, not its stand-in */

static const uint8_t headphones[6] = { 0x10, 0x94, 0xbb, 0x01, 0x02, 0x03 };

/* waits up to ticks for what: true if it came */
static bool wait_for(bool (*what)(void), long ticks)
{
    long until = current_tick + ticks;
    while (!what())
    {
        if (TIME_AFTER(current_tick, until))
            return false;
        sleep(HZ / 20);
    }
    return true;
}

static bool hs_open(void)
{
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    return s.open;
}

static unsigned long media_at_start;
static bool hs_streaming(void)
{
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    return s.media >= media_at_start + 100;    /* two seconds or so */
}

enum { IDLE, CONNECTED, STREAMING };
static const char *const kind_name[] = { "idle", "connected", "streaming" };

/* one cycle: on, A2DP and AVRCP up (as the power worker does), maybe a
 * connection and a stream, then down and off; false if it went wrong */
static bool cycle(int fd, int i, int kind, const char *sound)
{
    long t0 = current_tick;
    int on = quaver_bt_stack_on();
    long t_on = current_tick - t0;
    bool linked = false, streamed = false;
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    unsigned long media0 = s.media;
    if (on == 0)
    {
        quaver_bt_av_up();
        if (kind != IDLE)
        {
            quaver_bt_fake_headset(true);
            quaver_bt_a2dp_connect(headphones);
            linked = wait_for(hs_open, 8 * HZ);
            sleep(HZ / 2);          /* the media channel, the AVRCP try */
        }
        if (kind == STREAMING && linked)
        {
            quaver_bt_fake_headset_stats(&s);
            media_at_start = s.media;
            if (sound && *sound)
                quaver_sounds_play_file(sound);
            streamed = wait_for(hs_streaming, 10 * HZ);
        }
        else
            sleep(HZ);
        quaver_bt_av_down();
    }
    long t1 = current_tick;
    quaver_bt_stack_off();      /* a hang here: no line, the test stops */
    long t_off = current_tick - t1;
    if (kind == STREAMING)
        audio_stop();
    quaver_bt_fake_headset(false);
    quaver_bt_fake_headset_stats(&s);
    bool pool = qbt_heap_is_open();
    bool ok = on == 0 && !pool && !s.link &&
              (kind == IDLE || linked) && (kind != STREAMING || streamed);
    fdprintf(fd, "cycle %d %s: on %d (%ld ms), link %d, media %lu, "
             "off %ld ms, pool %s: %s\n", i + 1, kind_name[kind], on,
             t_on * 1000 / HZ, linked, s.media - media0, t_off * 1000 / HZ,
             pool ? "LEFT" : "0", ok ? "ok" : "FAIL");
    return ok;
}

/* --- B-T16: AirPods' ear detection, over the real stack ----------------- */

static unsigned long aap_reqs_before;
static bool aap_asked(void)
{
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    return s.aap_notify_reqs > aap_reqs_before;
}

static bool is_playing(void)
{
    int st = audio_status();
    return (st & AUDIO_STATUS_PLAY) && !(st & AUDIO_STATUS_PAUSE);
}

static bool is_paused(void)
{
    int st = audio_status();
    return (st & AUDIO_STATUS_PLAY) && (st & AUDIO_STATUS_PAUSE);
}

static int aap_fails;
static void check(int fd, const char *what, bool ok)
{
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    fdprintf(fd, "  %-52s %s (aap opens %lu, media %lu)\n", what,
             ok ? "ok" : "FAIL", s.aap_opens, s.media);
    if (!ok)
        aap_fails++;
    fsync(fd);
}

/* the ear changes, then the rule's debounce and the UI thread */
static void ear(int p, int q)
{
    quaver_bt_fake_ear(p, q);
    sleep(HZ * 3 / 2);
}

static bool media_moves(void)
{
    struct quaver_bt_fake_stats s0, s1;
    quaver_bt_fake_headset_stats(&s0);
    sleep(HZ);
    quaver_bt_fake_headset_stats(&s1);
    return s1.media > s0.media + 20;
}

static void connect_as(int fd, int mode, const char *sound)
{
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    aap_reqs_before = s.aap_notify_reqs;
    quaver_bt_fake_apple(mode);
    quaver_bt_fake_headset(true);
    quaver_bt_fake_ear(0, 0);
    quaver_bt_a2dp_connect(headphones);
    check(fd, "A2DP open", wait_for(hs_open, 8 * HZ));
    if (sound && *sound)
        quaver_sounds_play_file(sound);
    sleep(2 * HZ);
}

/* B-T22: the fake headphones connected (A2DP open) for the USB test
 * (apps/quaver_usb.c), with Bluetooth on through its setting; true once
 * they are */
bool quaver_bt_test_headset(void)
{
    if (hs_open())
        return true;
    quaver_bt_fake_headset(true);
    quaver_bt_fake_ear(0, 0);
    quaver_bt_a2dp_connect(headphones);
    return wait_for(hs_open, 8 * HZ);
}

static void disconnect(void)
{
    quaver_bt_a2dp_disconnect(headphones);
    sleep(HZ);
    quaver_bt_fake_headset(false);
    audio_stop();
    sleep(HZ);
}

static int aap_test(int fd, const char *sound)
{
    aap_fails = 0;
    if (quaver_bt_stack_on() != 0)
    {
        fdprintf(fd, "aap: the stack didn't start\n");
        return 1;
    }
    quaver_bt_av_up();

    fdprintf(fd, "AirPods:\n");
    connect_as(fd, 1, sound);
    check(fd, "AAP opened, handshake and notifications asked",
          wait_for(aap_asked, 5 * HZ));
    check(fd, "playing to them", is_playing() && media_moves());
    ear(1, 0);
    check(fd, "one bud out: paused", is_paused());
    ear(0, 0);
    check(fd, "back in: resumed", is_playing());
    ear(0, 1);
    ear(1, 1);
    check(fd, "one out, then the other: paused", is_paused());
    ear(0, 1);
    check(fd, "one back of two: still paused", is_paused());
    ear(0, 0);
    check(fd, "both back: resumed", is_playing());
    audio_pause();
    sleep(HZ);
    ear(1, 0);
    ear(0, 0);
    check(fd, "paused by the user, out and in: stays paused", is_paused());
    audio_resume();
    sleep(HZ);
    ear(2, 0);
    check(fd, "one into the case: paused", is_paused());
    audio_resume();             /* the user plays on with one bud */
    sleep(HZ);
    audio_pause();
    sleep(HZ);
    ear(0, 0);
    check(fd, "played and paused since: no resume", is_paused());
    audio_resume();
    sleep(HZ);
    quaver_bt_aap_setting(headphones, false);   /* as the UI's toggle */
    sleep(HZ);
    ear(1, 0);
    check(fd, "setting off (channel closed): plays on", is_playing());
    ear(0, 0);
    quaver_bt_aap_setting(headphones, true);
    check(fd, "setting on again: AAP again", wait_for(aap_asked, 5 * HZ));
    sleep(2 * HZ);              /* the first count, past the debounce */
    /* Pam's case: a bud out pauses, the link drops, they come back and
     * the bud goes in: the pause is forgotten with the link */
    ear(1, 0);
    check(fd, "bud out before a drop: paused", is_paused());
    quaver_bt_a2dp_disconnect(headphones);
    sleep(2 * HZ);
    quaver_bt_fake_ear(1, 0);
    quaver_bt_a2dp_connect(headphones);
    check(fd, "reconnected", wait_for(hs_open, 8 * HZ));
    sleep(3 * HZ);
    ear(0, 0);
    check(fd, "bud in after the drop: stays paused", is_paused());
    disconnect();

    fdprintf(fd, "Other headphones (not Apple's Device ID):\n");
    struct quaver_bt_fake_stats s;
    quaver_bt_fake_headset_stats(&s);
    unsigned long opens = s.aap_opens;
    connect_as(fd, 0, sound);
    sleep(3 * HZ);
    quaver_bt_fake_headset_stats(&s);
    check(fd, "no AAP channel tried", s.aap_opens == opens);
    check(fd, "playing to them", is_playing() && media_moves());
    disconnect();

    fdprintf(fd, "Headphones with no Device ID record:\n");
    quaver_bt_fake_headset_stats(&s);
    opens = s.aap_opens;
    connect_as(fd, 3, sound);
    sleep(3 * HZ);
    quaver_bt_fake_headset_stats(&s);
    check(fd, "no AAP channel tried", s.aap_opens == opens);
    check(fd, "playing to them", is_playing() && media_moves());
    disconnect();

    fdprintf(fd, "AirPods refusing AAP:\n");
    connect_as(fd, 2, sound);
    sleep(3 * HZ);
    check(fd, "audio unharmed", is_playing() && media_moves());
    disconnect();

    quaver_bt_av_down();
    quaver_bt_stack_off();
    quaver_bt_fake_apple(0);
    return aap_fails;
}

/* --- B-T23: the toggle's on and off, then 15 s off ---------------------- */

static bool power_is_on(void)  { return quaver_bt_power_state() == QUAVER_BT_ON; }
static bool power_is_off(void) { return quaver_bt_power_state() == QUAVER_BT_OFF; }

static bool chatty;     /* "toggle <n> chatter": B-T23's late events */

static int toggles(int fd, int n, const char *sound)
{
    int failed = 0;
    for (int i = 0; i < n; i++)
    {
        bool conn = !(i % 2);
        long t0 = current_tick;
        quaver_bt_power(true);
        bool on = wait_for(power_is_on, 20 * HZ);
        long t_on = current_tick - t0;
        bool linked = false, aap = false;
        if (on && conn)
        {
            struct quaver_bt_fake_stats s;
            quaver_bt_fake_headset_stats(&s);
            aap_reqs_before = s.aap_notify_reqs;
            quaver_bt_fake_apple(1);
            quaver_bt_fake_headset(true);
            quaver_bt_fake_ear(0, 0);
            quaver_bt_a2dp_connect(headphones);
            linked = wait_for(hs_open, 8 * HZ);
            aap = wait_for(aap_asked, 5 * HZ);
            if (sound && *sound)
                quaver_sounds_play_file(sound);
            sleep(2 * HZ);
        }
        else
            sleep(HZ);
        long t1 = current_tick;
        if (chatty)
            quaver_bt_fake_chatter(true);
        quaver_bt_power(false);
        bool off = wait_for(power_is_off, 20 * HZ);
        long t_off = current_tick - t1;
        quaver_bt_fake_chatter(false);
        quaver_bt_fake_headset(false);
        quaver_bt_fake_apple(0);
        if (sound && *sound)
            audio_stop();
        sleep(15 * HZ);             /* off: whatever fires late, fires */
        bool pool = qbt_heap_is_open();
        bool ok = on && off && !pool && (!conn || (linked && aap));
        if (!ok)
            failed++;
        fdprintf(fd, "toggle %d %s: on %d (%ld ms), link %d, aap %d, off %d "
                 "(%ld ms), pool %s: %s\n", i + 1, conn ? "connected" : "idle",
                 on, t_on * 1000 / HZ, linked, aap, off, t_off * 1000 / HZ,
                 pool ? "LEFT" : "0", ok ? "ok" : "FAIL");
        fsync(fd);
    }
    return failed;
}

static int cycles(int fd, int n, const char *sound)
{
    int failed = 0;
    for (int i = 0; i < n; i++)
    {
        if (!cycle(fd, i, i % 3, sound))
            failed++;
        fsync(fd);              /* each line out before the next cycle */
        sleep(HZ / 2);
    }
    return failed;
}

/* B-T17: one step at a time (see the top) */
static int step(int fd, const char *cmd)
{
    static const struct { const char *name; int key; } keys[] = {
        { "play", QUAVER_BT_KEY_PLAY }, { "pause", QUAVER_BT_KEY_PAUSE },
        { "stop", QUAVER_BT_KEY_STOP }, { "next", QUAVER_BT_KEY_NEXT },
        { "prev", QUAVER_BT_KEY_PREV },
    };
    if (!strncmp(cmd, "connect", 7) && (!cmd[7] || cmd[7] == ' '))
    {
        aap_fails = 0;
        if (quaver_bt_stack_on() != 0)
            return fdprintf(fd, "connect: the stack didn't start\n"), 1;
        quaver_bt_av_up();
        connect_as(fd, 1, cmd[7] ? cmd + 8 : "");
        check(fd, "AAP opened", wait_for(aap_asked, 5 * HZ));
        sleep(2 * HZ);          /* the first count, past the debounce */
        return aap_fails;
    }
    if (!strcmp(cmd, "disconnect"))
    {
        disconnect();
        quaver_bt_av_down();
        quaver_bt_stack_off();
        return 0;
    }
    if (!strncmp(cmd, "ear ", 4))
    {
        char *end;
        int p = strtol(cmd + 4, &end, 10);
        int q = strtol(end, NULL, 10);
        ear(p, q);
        fdprintf(fd, "ear %d %d: %s\n", p, q,
                 is_playing() ? "playing" : is_paused() ? "paused" : "stopped");
        return 0;
    }
    if (!strncmp(cmd, "key ", 4))
    {
        for (size_t i = 0; i < sizeof keys / sizeof keys[0]; i++)
            if (!strcmp(cmd + 4, keys[i].name))
            {
                quaver_bt_avrcp_key(keys[i].key, true);
                quaver_bt_avrcp_key(keys[i].key, false);
                sleep(HZ);
                fdprintf(fd, "key %s: %s\n", keys[i].name, is_playing() ?
                         "playing" : is_paused() ? "paused" : "stopped");
                return 0;
            }
    }
    return -1;
}
#endif /* QUAVER_BT_STACK */

static void run(const char *cmd)
{
    int ret = 0;
    long start = current_tick;
#ifdef QUAVER_BT_STACK
    if (!strncmp(cmd, "aap", 3) && (!cmd[3] || cmd[3] == ' '))
    {
        const char *sound = cmd[3] ? cmd + 4 : "";
        int fd = open(OUT_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
        if (fd < 0)
            return;
        int failed = aap_test(fd, sound);
        fdprintf(fd, "== %s: %d failed (%ld s)\n", cmd, failed,
                 (current_tick - start) / HZ);
        close(fd);
        return;
    }
    if (!strncmp(cmd, "connect", 7) || !strncmp(cmd, "ear ", 4) ||
        !strncmp(cmd, "key ", 4) || !strcmp(cmd, "disconnect"))
    {
        int fd = open(OUT_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
        if (fd < 0)
            return;
        int r = step(fd, cmd);
        fdprintf(fd, "== %s: %d\n", cmd, r);
        close(fd);
        return;
    }
    if (!strncmp(cmd, "toggle ", 7))
    {
        char *end;
        int n = strtol(cmd + 7, &end, 10);
        while (*end == ' ')
            end++;
        int fd = open(OUT_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
        if (fd < 0)
            return;
        chatty = !strncmp(end, "chatter", 7);
        if (chatty)
            end += strlen("chatter") + (end[7] == ' ');
        int failed = toggles(fd, n, end);
        fdprintf(fd, "== %s: %d of %d failed (%ld s)\n", cmd, failed, n,
                 (current_tick - start) / HZ);
        quaver_bt_stack_report(fd);
        close(fd);
        return;
    }
    if (!strncmp(cmd, "cycles ", 7))
    {
        char *end;
        int n = strtol(cmd + 7, &end, 10);
        while (*end == ' ')
            end++;
        int fd = open(OUT_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
        if (fd < 0)
            return;
        int failed = cycles(fd, n, end);
        fdprintf(fd, "== %s: %d of %d failed (%ld s)\n", cmd, failed, n,
                 (current_tick - start) / HZ);
        quaver_bt_stack_report(fd);
        close(fd);
        return;
    }
#endif
    if (!strncmp(cmd, "odd ", 4))
    {
        char *end;
        int op = strtol(cmd + 4, &end, 16);
        while (*end == ' ')
            end++;
        quaver_bt_fake_odd(op, !strcmp(end, "unknown") ? 1 :
                               !strcmp(end, "silent") ? 2 : 0);
    }
    else if (!strcmp(cmd, "on"))
        ret = quaver_bt_stack_on();
    else if (!strcmp(cmd, "off"))
        quaver_bt_stack_off();
    else if (strcmp(cmd, "report"))
        ret = -1;

    int fd = open(OUT_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd < 0)
        return;
    fdprintf(fd, "== %s: %d (%ld ms)\n", cmd, ret,
             (current_tick - start) * 1000 / HZ);
    quaver_bt_stack_report(fd);
    close(fd);
}

static void test_thread_main(void)
{
    char cmd[80];
    while (1)
    {
        sleep(HZ);
        if (read_command(cmd, sizeof cmd))
            run(cmd);
    }
}

void quaver_bt_test_init(void)
{
    if (test_thread)
        return;
    test_thread = create_thread(test_thread_main, test_stack,
                                sizeof test_stack, 0, "bt test"
                                IF_PRIO(, PRIORITY_BACKGROUND) IF_COP(, CPU));
}

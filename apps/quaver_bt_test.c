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
#endif /* QUAVER_BT_STACK */

static void run(const char *cmd)
{
    int ret = 0;
    long start = current_tick;
#ifdef QUAVER_BT_STACK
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

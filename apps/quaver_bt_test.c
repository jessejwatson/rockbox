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
#include "quaver.h"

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
    cmd[strcspn(cmd, "\r\n ")] = '\0';
    return true;
}

static void run(const char *cmd)
{
    int ret = 0;
    long start = current_tick;
    if (!strcmp(cmd, "on"))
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
    char cmd[16];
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

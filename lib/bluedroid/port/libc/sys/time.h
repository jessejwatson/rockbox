/* SPDX-License-Identifier: GPL-2.0-or-later */
/* quaver (B-T03): the player's libc has no <sys/time.h>. Bluedroid's A2DP
 * source reads the time with gettimeofday() only to measure intervals, so
 * port/misc.c's counts from boot (Rockbox's tick). Player builds only. */
#ifndef QUAVER_BT_SYS_TIME_H
#define QUAVER_BT_SYS_TIME_H
#include <time.h>
struct timeval { long tv_sec; long tv_usec; };
int gettimeofday(struct timeval *tv, void *tz);
#endif

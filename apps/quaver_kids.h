/* Quaver: Kids Mode, between apps/quaver_kids.c and apps/quaver_kidspin.c
 * (KM-T01). The API for other code is in apps/quaver.h.
 * SPDX-License-Identifier: GPL-2.0-or-later */
#ifndef _QUAVER_KIDS_H_
#define _QUAVER_KIDS_H_
#include <stdbool.h>

enum { QK_OPEN = 0, QK_DAILY, QK_BEDTIME }; /* why playback is stopped */
int quaver_kids_stopped(void);
/* minutes more today, or 0: bedtime allowed until the morning */
void quaver_kids_grant(int minutes);

int quaver_kids_pin_wait(void);             /* s until the next try, or 0 */
bool quaver_kids_pin_try(const char *pin);  /* 4 digits */

/* The dial: the current PIN first, if current, then a new one twice. pin is
 * the new one: clear it after use. False if cancelled. */
bool quaver_kids_new_pin(bool current, char pin[5]);
void quaver_kids_stir(void);                /* at each button on the dial */

/* "That's all for today" or "It's bedtime"; true: the PIN allowed more */
bool quaver_kids_stopped_screen(int why);
#endif

/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Copyright (C) 2026 the Quaver contributors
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

/* quaver (B-T06): written from the C standard, replacing dietlibc's
 * (GPLv2-only). Test: tools/quaver-strtol-test/run.sh */

#include <stdlib.h>
#include "strtox.h"

long int strtol(const char *ptr, char **endptr, int base)
{
    int neg, range;
    /* the magnitude can reach LONG_MAX, or one more when negative; the
     * sign is only known after the scan, so scan up to the larger and
     * check the positive limit after */
    unsigned long v = strtox_scan(ptr, endptr, base,
                                  (unsigned long)LONG_MAX + 1, &neg, &range);
    if (!range && !neg && v > (unsigned long)LONG_MAX) {
        range = 1;
        errno = ERANGE;
    }
    if (range)
        return neg ? LONG_MIN : LONG_MAX;
    /* -(LONG_MAX + 1) without signed overflow */
    return neg ? (long)(0 - v) : (long)v;
}

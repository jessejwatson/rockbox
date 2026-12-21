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

unsigned long int strtoul(const char *ptr, char **endptr, int base)
{
    int neg, range;
    unsigned long v = strtox_scan(ptr, endptr, base, ULONG_MAX, &neg, &range);
    if (range)
        return ULONG_MAX;
    return neg ? -v : v; /* C: negated in the return type */
}

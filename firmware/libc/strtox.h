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

/* quaver (B-T06): the scanner shared by strtol.c and strtoul.c, written
 * from the C standard (C99 7.20.1.4). It replaces dietlibc's, which is
 * GPLv2-only. Private to firmware/libc. */

#ifndef _STRTOX_H
#define _STRTOX_H

#include <ctype.h>
#include <errno.h>
#include <limits.h>

/* A digit's value in any base up to 36, or 36 when it isn't one. Not
 * locale-dependent: Rockbox's C locale only. */
static inline unsigned int strtox_digit(unsigned char c)
{
    if (c >= '0' && c <= '9')
        return c - '0';
    if (c >= 'a' && c <= 'z')
        return c - 'a' + 10;
    if (c >= 'A' && c <= 'Z')
        return c - 'A' + 10;
    return 36;
}

/* Scan s as strtoul() and strtol() do, up to the magnitude max: returns the
 * magnitude (max when it was over, with *range set), *neg for a '-', and
 * sets *end (when end isn't NULL) past the last digit, or to s when there
 * were none. An invalid base sets errno to EINVAL and returns 0. */
static inline unsigned long strtox_scan(const char *s, char **end, int base,
                                        unsigned long max, int *neg,
                                        int *range)
{
    const unsigned char *p = (const unsigned char *)s;
    unsigned long v = 0;
    int any = 0;

    *neg = 0;
    *range = 0;
    if (base < 0 || base == 1 || base > 36) {
        errno = EINVAL;
        if (end)
            *end = (char *)s;
        return 0;
    }

    while (isspace(*p))
        p++;
    if (*p == '-' || *p == '+')
        *neg = (*p++ == '-');

    /* 0x / 0X: only a prefix when a hex digit follows; else "0" is the
     * number and the x is left */
    if ((base == 0 || base == 16) && p[0] == '0'
        && (p[1] == 'x' || p[1] == 'X') && strtox_digit(p[2]) < 16) {
        p += 2;
        base = 16;
    }
    else if (base == 0)
        base = (p[0] == '0') ? 8 : 10;

    const unsigned long cutoff = max / base;
    const unsigned int cutlim = max % base;
    for (;; p++) {
        unsigned int d = strtox_digit(*p);
        if (d >= (unsigned int)base)
            break;
        any = 1;
        if (*range)
            continue; /* over: read on to the last digit */
        if (v > cutoff || (v == cutoff && d > cutlim)) {
            *range = 1;
            v = max;
        }
        else
            v = v * base + d;
    }

    if (end)
        *end = (char *)(any ? (const char *)p : s);
    if (*range)
        errno = ERANGE;
    return v;
}

#endif /* _STRTOX_H */

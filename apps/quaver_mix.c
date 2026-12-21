/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Mixes, several Sounds at once, each at its own level (SM-T01).
 *
 * The contract only, for now (apps/quaver.h), so storage (MIX-T02) and the
 * UI (MIX-T03) can build on it: nothing plays yet.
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

#include <stdbool.h>
#include <string.h>
#include "strcasecmp.h"
#include "quaver.h"

bool quaver_mix_play(const struct quaver_mix *m)
{
    (void)m;
    return false;       /* stub (SM-T01) */
}

void quaver_mix_set_level(int i, int level)
{
    (void)i;
    (void)level;
}

const struct quaver_mix *quaver_mix_current(void)
{
    return NULL;
}

/* FLAC and WAV can be a layer after the first (the stub goes by the
 * extension; the engine will read the header) */
bool quaver_mix_layer_ok(const char *file)
{
    const char *dot = file ? strrchr(file, '.') : NULL;
    return dot && (!strcasecmp(dot, ".flac") || !strcasecmp(dot, ".wav"));
}

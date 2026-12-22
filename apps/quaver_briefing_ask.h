/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the briefing's clothing question (BSA-T07). DESIGN.md's
 * "Briefing: the clothing question (BSA-T07)".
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
#ifndef QUAVER_BRIEFING_ASK_H
#define QUAVER_BRIEFING_ASK_H
#include <stdbool.h>

#define QUAVER_BRIEFING_ASK     "/.quaver/briefing-ask.txt"

/* The companion's question, if there's one about a day that's over: asked
 * on the panel (Too warm · Right · Too cold, BACK Not now), the answer a
 * "clothing" line in the briefing log, then the file is removed. Blocks
 * while it's up; UI thread only. False if nothing was asked. */
bool quaver_briefing_ask(void);

/* quaver.c: at Home, once after start and once after each USB connection
 * (a sync may have written a new one); nothing is read at other times */
void quaver_briefing_ask_tick(bool at_home);
void quaver_briefing_ask_forget(void);

#endif

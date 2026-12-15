/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the last music and the last podcast episode, kept apart for the
 * resume cards (B1-T57). The API and its contract are in quaver.h.
 * Work in progress: the bodies below are stubs (nothing to resume).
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
#include <string.h>
#include "config.h"
#include "system.h"
#include "root_menu.h"
#include "quaver.h"

bool quaver_resume_music_get(struct quaver_resume_info *info)
{
    memset(info, 0, sizeof(*info));
    return false;
}

bool quaver_resume_podcast_get(struct quaver_resume_info *info)
{
    memset(info, 0, sizeof(*info));
    return false;
}

int quaver_resume_music_play(void)
{
    return GO_TO_PREVIOUS;
}

int quaver_resume_podcast_play(void)
{
    return GO_TO_PREVIOUS;
}

unsigned int quaver_resume_generation(void)
{
    return 0;
}

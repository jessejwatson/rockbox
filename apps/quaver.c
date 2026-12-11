/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: default shortcuts and the Appearance (light/dark/auto) setting.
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
#include <stdio.h>
#include <string.h>
#include "config.h"
#include "file.h"
#include "kernel.h"
#include "settings.h"
#include "appevents.h"
#include "rbpaths.h"
#include "timefuncs.h"
#include "quaver.h"

/* Mode last applied by Appearance: 0 light, 1 dark, -1 unknown */
static int applied = -1;
static long next_check;

static const char * const styles[QUAVER_THEME_COUNT] = { "line", "orbit", "tiles" };

/* "quaver-<style>-<mode>" for the current Theme setting */
static void theme_name(char *buf, size_t size, int dark)
{
    int style = global_settings.quaver_theme;
    if (style < 0 || style >= QUAVER_THEME_COUNT)
        style = QUAVER_THEME_LINE;
    snprintf(buf, size, "quaver-%s-%s", styles[style], dark ? "dark" : "light");
}

static int wanted_dark(void)
{
    switch (global_settings.quaver_appearance)
    {
        case QUAVER_APPEARANCE_DARK:
            return 1;
#if CONFIG_RTC
        case QUAVER_APPEARANCE_AUTO:
        {
            struct tm *tm = get_time();
            int m = tm->tm_hour * 60 + tm->tm_min;
            int l = global_settings.quaver_light_from;
            int d = global_settings.quaver_dark_from;
            bool light = (l <= d) ? (m >= l && m < d) : (m >= l || m < d);
            return light ? 0 : 1;
        }
#endif
        default:
            return 0;
    }
}

void quaver_appearance_apply(bool force)
{
    char name[32], path[MAX_PATH];
    int dark = wanted_dark();

    if (!force && dark == applied)
        return;
    applied = dark;
    theme_name(name, sizeof(name), dark);
    snprintf(path, sizeof(path), THEME_DIR "/%s.cfg", name);
    if (file_exists(path))
        settings_load_config(path, true);
}

void quaver_appearance_changed(int value)
{
    (void)value;
    quaver_appearance_apply(true);
}

void quaver_appearance_tick(void)
{
#if CONFIG_RTC
    if (TIME_BEFORE(current_tick, next_check))
        return;
    next_check = current_tick + 30 * HZ;

    if (global_settings.quaver_appearance != QUAVER_APPEARANCE_AUTO)
        return;
    if (applied < 0)
    {
        /* first check since boot: trust the saved theme if it is ours */
        char name[32];
        theme_name(name, sizeof(name), 1);
        if (!strcmp(global_settings.wps_file, name))
            applied = 1;
        theme_name(name, sizeof(name), 0);
        if (!strcmp(global_settings.wps_file, name))
            applied = 0;
    }
    quaver_appearance_apply(false);
#endif
}

static void quaver_action_update(unsigned short id, void *data)
{
    (void)id;
    (void)data;
    quaver_appearance_tick();
}

void quaver_init(void)
{
    add_event(GUI_EVENT_ACTIONUPDATE, quaver_action_update);
}

void quaver_default_shortcuts(const char *path)
{
    static const char text[] = QUAVER_DEFAULT_SHORTCUTS;
    int fd;

    if (file_exists(path))
        return;

    fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return;
    write(fd, text, sizeof(text) - 1);
    close(fd);
}

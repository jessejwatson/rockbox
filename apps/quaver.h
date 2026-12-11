/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: compiled defaults and small helpers shared by the few upstream
 * files Quaver changes. Every user of this header is listed in
 * docs/quaver/UPSTREAM-CHANGES.md.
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
#ifndef _QUAVER_H_
#define _QUAVER_H_

#include "config.h"

/* QV(upstream, quaver): pick the Quaver default when QUAVER is defined in
 * the target config (firmware/export/config/erosqnative.h). */
#ifdef QUAVER
#define QV(upstream, quaver) (quaver)
#else
#define QV(upstream, quaver) (upstream)
#endif

#ifdef QUAVER

#define QUAVER_NAME "Quaver"

/* Theme names, as built by wps/WPSLIST into /.rockbox/themes/<name>.cfg */
#define QUAVER_THEME_LIGHT "quaver-light"
#define QUAVER_THEME_DARK  "quaver-dark"

/* Light palette (docs/quaver/DESIGN.md) */
#define QUAVER_LIGHT_BG     LCD_RGBPACK(0xf7, 0xf7, 0xf5)
#define QUAVER_LIGHT_FG     LCD_RGBPACK(0x1c, 0x1c, 0x1e)
#define QUAVER_LIGHT_SEL    LCD_RGBPACK(0xd9, 0xe3, 0xf3) /* accent 15% */
#define QUAVER_LIGHT_SEP    LCD_RGBPACK(0xe4, 0xe4, 0xe2)

/* Root menu: Now Playing, Music (database), Playlists, Shortcuts, Settings.
 * Files, Plugins and System live in Settings > Advanced. */
#define QUAVER_ROOT_MENU "wps, database, playlists, shortcuts, settings"

/* Database: only the folders the companion manages */
#define QUAVER_SCAN_PATHS "/Music:/Playlists"

/* Written to /.rockbox/shortcuts.txt on first boot when it is missing */
#define QUAVER_DEFAULT_SHORTCUTS \
    "[shortcut]\ntype: file\ndata: /Playlists/Favourites.m3u8\nname: Favourites\n\n" \
    "[shortcut]\ntype: browse\ndata: /Playlists/\nname: Playlists folder\n\n" \
    "[shortcut]\ntype: browse\ndata: /Music/\nname: Music folder\n"

/* Appearance (light / dark / auto), apps/quaver.c */
enum quaver_appearance {
    QUAVER_APPEARANCE_LIGHT = 0,
    QUAVER_APPEARANCE_DARK,
#if CONFIG_RTC
    QUAVER_APPEARANCE_AUTO,
#endif
    QUAVER_APPEARANCE_COUNT
};

/* Load the theme for the appearance setting. With force=false only loads
 * it if the wanted mode differs from the one last applied (used by the
 * Auto mode's periodic check). */
void quaver_appearance_apply(bool force);
/* Called on UI actions (checks at most every 30 s) to drive Auto. */
void quaver_appearance_tick(void);
/* Settings callback */
void quaver_appearance_changed(int value);

/* Register the Auto appearance check; called once from main.c */
void quaver_init(void);

/* Write QUAVER_DEFAULT_SHORTCUTS if the shortcuts file doesn't exist */
void quaver_default_shortcuts(const char *path);

#endif /* QUAVER */

#endif /* _QUAVER_H_ */

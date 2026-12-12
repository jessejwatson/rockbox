/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: default shortcuts, the Appearance (light/dark/auto) setting and
 * the controls from the designs (Quickscreen sleep timer, jump letter).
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
#include "powermgmt.h"
#include "font.h"
#include "screens.h"
#include "screen_access.h"
#include "viewport.h"
#include "rbunicode.h"
#include "gui/list.h"
#include "lang.h"
#include "string-extra.h"
#include "misc.h"
#include "quaver.h"
#include "menu.h"
#include "eq.h"
#include "menus/eq_menu.h"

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

/* A confirmed Appearance change: load the theme only if it differs from
 * the one in use (e.g. a new Auto time that doesn't flip light/dark) */
void quaver_appearance_changed(int value)
{
    char name[32];
    int dark = wanted_dark();

    (void)value;
    theme_name(name, sizeof(name), dark);
    if (!strcmp(global_settings.wps_file, name))
    {
        applied = dark;
        return;
    }
    quaver_appearance_apply(true);
}

void quaver_appearance_tick(void)
{
#if CONFIG_RTC
    if (TIME_BEFORE(current_tick, next_check))
        return;
    /* an option list edits the setting in place while scrolling: don't
     * act on a value that hasn't been confirmed */
    if (get_current_activity() == ACTIVITY_OPTIONSELECT)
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
    /* The Quickscreen's sleep timer shows the timer, which doesn't survive
     * a restart: Off, or the startup timer if one was started */
    global_settings.quaver_sleep =
        get_sleep_timer_active() ? global_settings.sleeptimer_duration : 0;
}

void quaver_sleep_changed(int minutes)
{
    set_sleeptimer_duration(minutes);
}

/* Fast-spin jump letter (see quaver.h) */
static long jl_last_step;   /* tick of the last wheel step */
static int jl_fast_steps;   /* fast steps in a row */
static long jl_hide_tick;   /* when to hide it; 0 = not shown */
static int jl_font = -2;   /* -2: not loaded yet, -1: failed (UI font) */

/* The first character of s, as a capital if it's a letter */
static void first_letter(const char *s, char *out, size_t size)
{
    int len;

    while (*s == ' ')
        s++;
    len = utf8seek((const unsigned char *)s, 1);
    if (len <= 0 || (size_t)len >= size)
    {
        strmemccpy(out, "#", size);
        return;
    }
    memcpy(out, s, len);
    out[len] = '\0';
    if (out[0] >= 'a' && out[0] <= 'z')
        out[0] -= 'a' - 'A';
}

static void jump_letter_draw(struct gui_synclist *lists)
{
    struct screen *display = &screens[SCREEN_MAIN];
    struct viewport vp, *last;
    char buf[MAX_PATH], letter[8];
    const char *name;
    const int size = QUAVER_JUMP_LETTER_SIZE, r = size / 5;
    int w, h, y;

    if (!lists->callback_get_item_name)
        return;
    name = lists->callback_get_item_name(lists->selected_item, lists->data,
                                         buf, sizeof(buf));
    if (!name)
        return;
    first_letter(P2STR((const unsigned char *)name), letter, sizeof(letter));

    if (jl_font == -2) /* once; font_load() counts references per file */
        jl_font = font_load(QUAVER_JUMP_LETTER_FONT);

    memset(&vp, 0, sizeof(vp)); /* no buffer: the default framebuffer */
    viewport_set_fullscreen(&vp, SCREEN_MAIN);
    vp.x = (display->lcdwidth - size) / 2;
    vp.y = (display->lcdheight - size) / 2;
    vp.width = size;
    vp.height = size;
    /* the font has space to Z only: anything else uses the UI font, as
     * does a card without the font file */
    vp.font = (jl_font >= 0 && !(letter[0] & 0x80)) ? jl_font : FONT_UI;
    last = display->set_viewport(&vp);

    /* a rounded square in the selector colour (corners left alone) */
    display->set_drawmode(DRMODE_SOLID);
    display->set_foreground(global_settings.lss_color);
    for (y = 0; y < size; y++)
    {
        /* rows within r of the top or bottom: dy from the corner's centre */
        int dy = y < r ? r - y : (y > size - 1 - r ? y - (size - 1 - r) : 0);
        int dx = 0; /* largest dx with dx^2 + dy^2 <= r^2 */
        while ((dx + 1) * (dx + 1) + dy * dy <= r * r)
            dx++;
        display->hline(r - dx, size - 1 - r + dx, y);
    }
    display->set_foreground(global_settings.lst_color);
    display->set_background(global_settings.lss_color);
    display->getstringsize((const unsigned char *)letter, &w, &h);
    display->putsxy((size - w) / 2, (size - h) / 2, (const unsigned char *)letter);
    display->update_viewport();
    display->set_viewport(last);
}

void quaver_jump_letter_step(struct gui_synclist *lists)
{
    long now = current_tick;

    if (!global_settings.quaver_jump_letter
        || lists->nb_items < QUAVER_JUMP_LETTER_ITEMS)
        return;

    if (now - jl_last_step <= QUAVER_JUMP_LETTER_FAST)
        jl_fast_steps++;
    else
        jl_fast_steps = 0;
    jl_last_step = now;

    /* once shown, follow every step until the wheel stops */
    if (jl_fast_steps < QUAVER_JUMP_LETTER_STEPS && !jl_hide_tick)
        return;
    jump_letter_draw(lists);
    jl_hide_tick = now + QUAVER_JUMP_LETTER_HIDE;
}

int quaver_jump_letter_timeout(struct gui_synclist *lists, int timeout)
{
    long left;

    if (!jl_hide_tick)
        return timeout;
    left = jl_hide_tick - current_tick;
    if (left <= 0)
    {
        jl_hide_tick = 0;
        gui_synclist_draw(lists); /* the list again, without the letter */
        return timeout;
    }
    if (timeout == TIMEOUT_BLOCK || timeout > left)
        timeout = left;
    return timeout;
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

/* Settings menus (USA-T02): open a stock setting under a plainer name */
int quaver_setting_screen(void *param)
{
    const struct quaver_named_setting *n = param;
    const struct settings_list *setting = find_setting(n->var);
    if (!setting)
        return 0;
    do_setting_screen(setting, ID2P(n->lang_id), NULL);
    if (n->apply)
        n->apply();
    return 0;
}

/* EQ presets (Sound > EQ Preset) as band gains in tenths of a dB on the
 * equalizer's ten bands (32 Hz ... 16 kHz; the user's cutoffs and Q are
 * kept), with a precut that stops the boosted bands from clipping. Flat
 * turns the equalizer off. */
static const short eq_gains[QUAVER_EQ_CUSTOM][EQ_NUM_BANDS] = {
    [QUAVER_EQ_FLAT]   = {   0,   0,   0,   0,  0,  0,  0,  0,  0,   0 },
    [QUAVER_EQ_BASS]   = {  60,  50,  35,  15,  0,  0,  0,  0,  0,   0 },
    [QUAVER_EQ_TREBLE] = {   0,   0,   0,   0,  0, 10, 25, 40, 50,  60 },
    [QUAVER_EQ_VOCAL]  = { -20, -20, -10,   0, 20, 30, 30, 20,  0, -10 },
};
static const short eq_precut[QUAVER_EQ_CUSTOM] = { 0, 60, 60, 30 };

void quaver_eq_apply_preset(int preset)
{
    if (preset < 0 || preset >= QUAVER_EQ_COUNT)
        return;
    if (preset == QUAVER_EQ_CUSTOM)
        global_settings.eq_enabled = true;
    else
    {
        for (int i = 0; i < EQ_NUM_BANDS; i++)
            global_settings.eq_band_settings[i].gain = eq_gains[preset][i];
        global_settings.eq_precut = eq_precut[preset];
        global_settings.eq_enabled = preset != QUAVER_EQ_FLAT;
    }
    global_settings.quaver_eq_preset = preset;
    eq_enabled_option_callback(global_settings.eq_enabled); /* applies all */
}

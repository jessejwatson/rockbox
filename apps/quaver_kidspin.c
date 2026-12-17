/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the Kids Mode PIN dial and the screen a limit shows (KM-T01).
 *
 * The dial stands for the player's wheel: 0 to 9 round a ring, 0 at the
 * top, clockwise. Turning the wheel moves the highlight a digit at a time,
 * round past 9 to 0; OK enters the digit; BACK takes the last one back, or
 * leaves. The fourth is checked at once. In Orbit the ring is a solid band
 * with finger holes, in Line two thin circles.
 *
 * Like the Sleep Timer's picker it draws in code in the theme's colours and
 * accent, with the fonts the theme has loaded: no files, no allocation.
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
#include "kernel.h"
#include "action.h"
#include "lcd.h"
#include "font.h"
#include "viewport.h"
#include "settings.h"
#include "lang.h"
#include "misc.h"
#include "string-extra.h"
#include "fixedpoint.h"
#include "gui/list.h"
#include "quaver.h"
#include "quaver_kids.h"
#include "quaver_shapes.h"

#define CX       (LCD_WIDTH / 2)
#define CY       131    /* the Sleep Timer's ring */
#define R_OUT    100
#define R_IN     58
#define R_DIGIT  79     /* the digits' centres */
#define R_HOLE   18
#define DOTS_Y   (CY + 4)
#define DOT_R    5
#define DOT_GAP  21
#define NOTE_Y   (CY + 20)

static struct {
    struct quaver_look l;
    int digits, caps;   /* font ids */
    int top;            /* the screen under the status bar */
    struct viewport vp, *last;
} d;

static int text_w(const char *s, int font)
{
    int w = 0;
    font_getstringsize(s, &w, NULL, font);
    return w;
}

static void put_text(const char *s, int cx, int y, int font, unsigned colour)
{
    d.vp.font = font;
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    lcd_putsxy(cx - text_w(s, font) / 2, y, s);
    lcd_set_drawmode(DRMODE_SOLID);
}

static void upper(char *buf, const char *s, size_t size)
{
    size_t n;
    for (n = 0; s[n] && n < size - 1; n++)
        buf[n] = s[n] >= 'a' && s[n] <= 'z' ? s[n] - 'a' + 'A' : s[n];
    buf[n] = '\0';
}

static void clear(int x, int y, int w, int h)
{
    lcd_set_foreground(d.l.bg);
    lcd_fillrect(x, y, w, h);
}

static void disc(int x, int y, int r, unsigned colour) /* x, y in 1/8 px */
{
    struct quaver_shape sh = { .type = SH_RRECT, .x0 = x - r * SUB, .y0 = y - r * SUB,
                               .x1 = x + r * SUB, .y1 = y + r * SUB, .r = r * SUB };
    quaver_fill_shape(&sh, colour, x / SUB - r - 1, y / SUB - r - 1, 2 * r + 3, 2 * r + 3);
}

/* round the dial's centre, from radius in to out (1/8 px), in the box */
static void ring(int in, int out, unsigned colour, int bx, int by, int bw, int bh)
{
    struct quaver_shape sh = { .type = SH_RING, .x0 = CX * SUB + SUB / 2,
                               .y0 = CY * SUB + SUB / 2, .x1 = in, .r = out };
    quaver_fill_shape(&sh, colour, bx, by, bw, bh);
}

static void draw_band(int bx, int by, int bw, int bh)
{
    if (d.l.style == QUAVER_THEME_ORBIT)
        ring(R_IN * SUB, R_OUT * SUB, d.l.track, bx, by, bw, bh);
    else
    {
        unsigned c = QUAVER_LINE_DIVIDER(d.l.dark);
        ring(R_OUT * SUB - 12, R_OUT * SUB, c, bx, by, bw, bh);
        ring(R_IN * SUB, R_IN * SUB + 12, c, bx, by, bw, bh);
    }
}

/* One digit's place, drawn again whole, so an edge is never blended over
 * an old one; update: show it now */
static void draw_digit(int n, bool on, bool update)
{
    long c, s = fp_sincos((unsigned long)((uint64_t)n * 0xFFFFFFFFu / 10), &c);
    int x = CX * SUB + SUB / 2 + (int)(((int64_t)s * (R_DIGIT * SUB)) >> 31);
    int y = CY * SUB + SUB / 2 - (int)(((int64_t)c * (R_DIGIT * SUB)) >> 31);
    int bx = x / SUB - R_HOLE - 1, by = y / SUB - R_HOLE - 1, b = 2 * R_HOLE + 3;
    char t[2] = { '0' + n, '\0' };

    if (update)
    {
        clear(bx, by, b, b);
        draw_band(bx, by, b, b);
    }
    if (on)
        disc(x, y, R_HOLE, d.l.acc);
    else if (d.l.style == QUAVER_THEME_ORBIT)
        disc(x, y, R_HOLE, d.l.bg);
    put_text(t, x / SUB, y / SUB - font_get(d.digits)->height / 2, d.digits,
             on ? d.l.ink : d.l.fg);
    if (update)
        lcd_update_rect(bx, by, b, b);
}

static void draw_dots(int n, int dx)
{
    int w = 3 * DOT_GAP + 2 * DOT_R + 20, x = CX - w / 2;

    clear(x, DOTS_Y - DOT_R - 2, w, 2 * DOT_R + 5);
    for (int i = 0; i < 4; i++)
        disc((CX + dx) * SUB + (2 * i - 3) * DOT_GAP * SUB / 2 + SUB / 2,
             DOTS_Y * SUB + SUB / 2, DOT_R, i < n ? d.l.acc : d.l.track);
    lcd_update_rect(x, DOTS_Y - DOT_R - 2, w, 2 * DOT_R + 5);
}

/* Under the dots: "TRY AGAIN", "WAIT 0:59", or nothing */
static void draw_note(const char *s)
{
    char buf[32];
    int h = font_get(d.caps)->height;

    upper(buf, s, sizeof(buf));
    clear(CX - 48, NOTE_Y, 96, h);
    put_text(buf, CX, NOTE_Y, d.caps, d.l.acc);
    lcd_update_rect(CX - 48, NOTE_Y, 96, h);
}

static void draw_dial(const char *why, int at)
{
    char buf[48], one[48];
    const char *p = buf;
    int h = font_get(d.caps)->height + 2, lines = 1, y;
    size_t len;

    clear(0, d.top, LCD_WIDTH, LCD_HEIGHT - d.top);
    draw_band(CX - R_OUT - 1, CY - R_OUT - 1, 2 * R_OUT + 3, 2 * R_OUT + 3);
    for (int n = 0; n < 10; n++)
        draw_digit(n, n == at, false);

    /* what it's for, on one or two lines above the dots */
    upper(buf, why, sizeof(buf));
    if (*quaver_wrap_line(buf, 92, d.caps, &len))
        lines = 2;
    y = DOTS_Y - DOT_R - 8 - lines * h;
    for (int i = 0; i < lines && *p; i++, y += h)
    {
        const char *next = quaver_wrap_line(p, 92, d.caps, &len);
        snprintf(one, sizeof(one), "%.*s", (int)len, p);
        put_text(one, CX, y, d.caps, d.l.muted);
        p = next;
        while (*p == ' ')
            p++;
    }
    lcd_update_rect(0, d.top, LCD_WIDTH, LCD_HEIGHT - d.top);
}

/* The whole screen, with the theme's own drawing off (apps/quaver_sleep.c
 * has why) */
static void screen_open(void)
{
    static const char * const fonts[QUAVER_THEME_COUNT][2] = {
        [QUAVER_THEME_LINE] = { FONT_DIR "/23-Inter-SemiBold.fnt",
                                FONT_DIR "/13-Inter-MediumCaps.fnt" },
        [QUAVER_THEME_ORBIT] = { FONT_DIR "/23-InterDisplay-SemiBold.fnt",
                                 FONT_DIR "/14-JetBrainsMono-Medium.fnt" },
    };
    struct viewport ui;

    quaver_get_look(&d.l);
    viewport_set_defaults(&ui, SCREEN_MAIN);
    d.top = ui.y;
    d.digits = quaver_loaded_font(fonts[d.l.style][0]);
    d.caps = quaver_loaded_font(fonts[d.l.style][1]);
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
    viewport_set_fullscreen(&d.vp, SCREEN_MAIN);
    d.vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
    d.last = lcd_set_viewport(&d.vp);
}

static void screen_close(void)
{
    lcd_set_viewport(d.last);
    viewportmanager_theme_undo(SCREEN_MAIN, true);
}

static void shake_dots(void)
{
    static const signed char shake[] = { 9, -9, 7, -7, 4, -4, 0 };
    for (unsigned i = 0; i < sizeof(shake); i++)
    {
        draw_dots(4, shake[i]);
        sleep(HZ / 25);
    }
    button_clear_queue();
}

/* Four digits on the open screen. check: until they're the PIN, with the
 * wait after too many tries. note is under the dots until the first digit.
 * False if cancelled. */
static bool ask(const char *why, const char *said, bool check, char pin[5])
{
    char note[32], shown[32] = "";
    int n = 0, at = 0;
    bool waiting = false;

    strmemccpy(note, said, sizeof(note));
    pin[4] = '\0';
    draw_dial(why, at);
    draw_dots(0, 0);

    while (true)
    {
        int wait = check ? quaver_kids_pin_wait() : 0, was = at;

        if (wait)
            snprintf(note, sizeof(note), str(LANG_QUAVER_KIDS_WAIT),
                     wait / 60, wait % 60);
        else if (waiting)
            note[0] = '\0';
        waiting = wait;
        if (strcmp(note, shown))
        {
            draw_note(note);
            strcpy(shown, note);
        }

        /* the settings context, so clockwise is always on (as the Sleep
         * Timer's picker) */
        int action = get_action(CONTEXT_SETTINGS, wait ? HZ / 4 : HZ);
        if (action != ACTION_NONE)
            quaver_kids_stir();
        switch (action)
        {
            case ACTION_SETTINGS_INC:
            case ACTION_SETTINGS_INCREPEAT:
            case ACTION_STD_NEXT:
            case ACTION_STD_NEXTREPEAT:
                at = (at + 1) % 10;
                break;
            case ACTION_SETTINGS_DEC:
            case ACTION_SETTINGS_DECREPEAT:
            case ACTION_STD_PREV:
            case ACTION_STD_PREVREPEAT:
                at = (at + 9) % 10;
                break;
            case ACTION_SETTINGS_INCBIGSTEP:    /* the volume buttons */
                adjust_volume(1);
                break;
            case ACTION_SETTINGS_DECBIGSTEP:
                adjust_volume(-1);
                break;
            case ACTION_STD_OK:
                if (wait)
                    break;
                note[0] = '\0';
                pin[n++] = '0' + at;
                draw_dots(n, 0);
                if (n < 4)
                    break;
                if (!check || quaver_kids_pin_try(pin))
                {
                    sleep(HZ / 8); /* the fourth dot is seen */
                    return true;
                }
                shake_dots();
                n = 0;
                draw_dots(0, 0);
                strcpy(note, str(LANG_QUAVER_KIDS_TRY_AGAIN));
                break;
            case ACTION_STD_CANCEL:
                if (!n)
                    return false;
                draw_dots(--n, 0);
                break;
            case ACTION_STD_MENU:               /* hold MENU */
            case ACTION_STD_QUICKSCREEN:        /* MENU */
                return false;
            default:
                if (default_event_handler(action) == SYS_USB_CONNECTED)
                    return false;
                break;
        }
        if (at != was)
        {
            draw_digit(was, false, true);
            draw_digit(at, true, true);
        }
    }
}

bool quaver_kids_pin_prompt(const char *why)
{
    char pin[5];
    bool ok;

    if (!quaver_kids_has_pin())
        return true;
    screen_open();
    ok = ask(why, "", true, pin);
    memset(pin, 0, sizeof(pin));
    screen_close();
    return ok;
}

bool quaver_kids_new_pin(bool current, char pin[5])
{
    const char *note = "";
    char again[5];
    bool ok;

    screen_open();
    ok = !current || ask(str(LANG_QUAVER_KIDS_CURRENT_PIN), "", true, again);
    while (ok)
    {
        ok = ask(str(LANG_QUAVER_KIDS_NEW_PIN), note, false, pin) &&
             ask(str(LANG_QUAVER_KIDS_PIN_AGAIN), "", false, again);
        if (!ok || !strcmp(pin, again))
            break;
        shake_dots();
        note = str(LANG_QUAVER_KIDS_PINS_DIFFER);
    }
    memset(again, 0, sizeof(again));
    if (!ok)
        memset(pin, 0, 5);
    screen_close();
    return ok;
}

/* --- a limit ------------------------------------------------------------- */

static const char *more_name(int i, void *data, char *buf, size_t size)
{
    snprintf(buf, size, str(LANG_QUAVER_KIDS_MINUTES), ((const int *)data)[i]);
    return buf;
}

static void draw_stopped(int why)
{
    int title = why == QK_BEDTIME ? LANG_QUAVER_KIDS_ITS_BEDTIME :
                                    LANG_QUAVER_KIDS_ALL_TODAY;
    int x = CX * SUB + SUB / 2, y = 92 * SUB;
    char hint[48];

    clear(0, d.top, LCD_WIDTH, LCD_HEIGHT - d.top);
    if (why == QK_BEDTIME)
    {
        struct quaver_shape moon = { .type = SH_MOON, .x0 = x, .y0 = y,
                                     .x1 = x + 14 * SUB, .y1 = y - 10 * SUB,
                                     .r = 30 * SUB };
        quaver_fill_shape(&moon, d.l.acc, CX - 31, 92 - 31, 63, 63);
    }
    else
    {
        /* a clock */
        struct quaver_shape face = { .type = SH_RING, .x0 = x, .y0 = y,
                                     .x1 = 26 * SUB, .r = 30 * SUB };
        struct quaver_shape hand = { .type = SH_SEG, .x0 = x, .y0 = y, .x1 = x,
                                     .y1 = y - 17 * SUB, .r = 2 * SUB };
        quaver_fill_shape(&face, d.l.acc, CX - 31, 92 - 31, 63, 63);
        quaver_fill_shape(&hand, d.l.acc, CX - 31, 92 - 31, 63, 63);
        hand.x1 = x + 12 * SUB;
        hand.y1 = y;
        quaver_fill_shape(&hand, d.l.acc, CX - 31, 92 - 31, 63, 63);
    }
    put_text(str(title), CX, 140, d.digits, d.l.fg);
    upper(hint, str(LANG_QUAVER_KIDS_PRESS_OK), sizeof(hint));
    put_text(hint, CX, 180, d.caps, d.l.muted);
    lcd_update_rect(0, d.top, LCD_WIDTH, LCD_HEIGHT - d.top);
}

/* Music and podcasts stay stopped behind it. OK asks for the PIN, anything
 * back leaves it stopped. */
bool quaver_kids_stopped_screen(int why)
{
    static const int more[] = { 15, 30, 60 };
    struct simplelist_info info;
    int result = -1;

    screen_open();
    draw_stopped(why);
    while (result < 0)
    {
        int action = get_action(CONTEXT_STD, HZ);
        switch (action)
        {
            case ACTION_STD_OK:
                result = true;
                break;
            case ACTION_STD_CANCEL:
            case ACTION_STD_MENU:
            case ACTION_STD_QUICKSCREEN:
                result = false;
                break;
            default:
                if (default_event_handler(action) == SYS_USB_CONNECTED)
                    result = false;
                break;
        }
    }
    screen_close();
    if (!result)
        return false;

    if (!quaver_kids_pin_prompt(str(why == QK_BEDTIME ? LANG_QUAVER_KIDS_ALLOW_TONIGHT
                                                      : LANG_QUAVER_KIDS_MORE_TIME)))
        return false;
    if (why == QK_BEDTIME)
    {
        quaver_kids_grant(0);
        return true;
    }
    simplelist_info_init(&info, str(LANG_QUAVER_KIDS_MORE_TIME), 3, (void *)more);
    info.get_name = more_name;
    if (simplelist_show_list(&info) || info.selection < 0)
        return false;
    quaver_kids_grant(more[info.selection]);
    return true;
}

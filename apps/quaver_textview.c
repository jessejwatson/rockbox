/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the text viewer (B1-T60), for a podcast show's description and
 * an episode's notes. The whole screen, a page to read, in the theme's
 * colours and fonts: the title large, a date and duration line under it,
 * then the text, wrapped to the screen; the wheel scrolls the lot.
 *
 * Like the Sleep Timer picker (apps/quaver_sleep.c) it loads no font (it
 * uses the theme's, already loaded) and allocates nothing: the wrapped
 * rows are pointers into the caller's text, in a static table.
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
#include <stdlib.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "action.h"
#include "lcd.h"
#include "font.h"
#include "rbunicode.h"
#include "viewport.h"
#include "settings.h"
#include "misc.h"
#include "quickscreen.h"
#include "quaver.h"

/* see quaver.h */
const char *quaver_wrap_line(const char *s, int width, int font, size_t *len)
{
    struct font *pf = font_get(font);
    const unsigned char *start = (const unsigned char *)s;
    const unsigned char *p = start, *brk = NULL, *brk_next = NULL;
    int w = 0;

    while (*p && *p != '\n')
    {
        ucschar_t ch;
        const unsigned char *n = utf8decode(p, &ch);
        int cw = font_get_width(pf, ch);
        if (w + cw > width && p != start)
        {
            if (brk)    /* at the last space */
            {
                *len = brk - start;
                return (const char *)brk_next;
            }
            *len = p - start;   /* a word longer than the line */
            return (const char *)p;
        }
        w += cw;
        if (ch == ' ')
        {
            brk = p;
            brk_next = n;
        }
        p = n;
    }
    *len = p - start;
    return (const char *)(*p ? p + 1 : p);
}

/* see quaver.h */
void quaver_ellipsize(char *buf, size_t size, int width, int font)
{
    static const char ell[] = "\xe2\x80\xa6";   /* … */
    size_t n = strlen(buf);

    if (size < sizeof(ell))
        return;
    if (n + sizeof(ell) > size)
        n = size - sizeof(ell);
    for (;;)
    {
        while (n && ((unsigned char)buf[n] & 0xc0) == 0x80)
            n--;    /* not in the middle of a character */
        while (n && buf[n - 1] == ' ')
            n--;
        memcpy(buf + n, ell, sizeof(ell));
        int w = 0;
        font_getstringsize((unsigned char *)buf, &w, NULL, font);
        if (w <= width || !n)
            return;
        n--;
    }
}

/* --- the viewer ---------------------------------------------------------- */

/* The theme's fonts (as the picker finds them): every one is in that
 * theme's .sbs or .wps; one that isn't loaded falls back to the UI font */
#define FONT_TITLE_LINE   FONT_DIR "/23-Inter-SemiBold.fnt"        /* Line .sbs */
#define FONT_BODY_LINE    FONT_DIR "/17-Inter.fnt"                 /* Line .sbs */
#define FONT_CAPS_LINE    FONT_DIR "/13-Inter-MediumCaps.fnt"      /* Line .sbs */
#define FONT_TITLE_ORBIT  FONT_DIR "/23-InterDisplay-SemiBold.fnt" /* Orbit .sbs */
#define FONT_BODY_ORBIT   FONT_DIR "/15-Inter.fnt"                 /* Orbit .sbs */
#define FONT_MONO_ORBIT   FONT_DIR "/14-JetBrainsMono-Medium.fnt"  /* Orbit .sbs */

#define MARGIN       16     /* left and right */
#define BAR_W        3      /* the scroll bar, at the right edge */
#define TITLE_ROWS   3      /* the title's most, "…" ending the last */
#define ROWS_MAX     1024   /* 16000 bytes at 16 a row */

enum row_kind { ROW_TITLE, ROW_META, ROW_BODY };

struct row {
    const char *s;
    unsigned short len;
    unsigned char kind;     /* enum row_kind */
    short y;                /* from the top of the text, px */
};

static struct {
    struct quaver_look l;
    int font[3];            /* by row kind */
    int lh[3];              /* line heights */
    struct row rows[ROWS_MAX];
    int count;
    int height;             /* all the rows, px */
    char title[TITLE_ROWS][160];    /* the title's rows, the last cut */
    struct viewport vp;     /* the text's area */
} tv;

static void add_row(const char *s, size_t len, int kind, int *y, int gap)
{
    if (tv.count >= ROWS_MAX)
        return;
    struct row *r = &tv.rows[tv.count++];
    *y += gap;
    r->s = s;
    r->len = MIN(len, 0xffff);
    r->kind = kind;
    r->y = MIN(*y, 0x7fff);
    *y += tv.lh[kind];
}

static void layout(const char *title, const char *meta, const char *text)
{
    int width = tv.vp.width - 2 * MARGIN;
    int y = 14, gap;
    size_t len;
    const char *s, *next;

    tv.count = 0;

    /* the title, at most TITLE_ROWS, "…" ending the last if there's more */
    s = title;
    for (int i = 0; i < TITLE_ROWS && *s; i++)
    {
        next = quaver_wrap_line(s, width, tv.font[ROW_TITLE], &len);
        len = MIN(len, sizeof(tv.title[i]) - 1);
        memcpy(tv.title[i], s, len);
        tv.title[i][len] = '\0';
        while (*next == ' ' || *next == '\n')
            next++;
        if (i == TITLE_ROWS - 1 && *next)
            quaver_ellipsize(tv.title[i], sizeof(tv.title[i]), width,
                             tv.font[ROW_TITLE]);
        add_row(tv.title[i], strlen(tv.title[i]), ROW_TITLE, &y, 0);
        s = next;
    }
    if (meta && *meta)
        add_row(meta, strlen(meta), ROW_META, &y, 2);

    /* the text: a new line breaks, a blank line starts a paragraph */
    gap = tv.count ? 12 : 0;
    s = text;
    while (*s == '\n')
        s++;
    while (*s && tv.count < ROWS_MAX)
    {
        next = quaver_wrap_line(s, width, tv.font[ROW_BODY], &len);
        add_row(s, len, ROW_BODY, &y, gap);
        gap = 0;
        if (next > s && next[-1] == '\n' && *next == '\n')
        {
            while (*next == '\n')
                next++;
            gap = tv.lh[ROW_BODY] / 2;
        }
        s = next;
    }
    tv.height = y + 12;
}

static void draw(int top)
{
    const struct quaver_look *l = &tv.l;
    struct viewport *last = lcd_set_viewport(&tv.vp);
    int h = tv.vp.height;

    lcd_set_background(l->bg);
    lcd_clear_viewport();
    lcd_set_drawmode(DRMODE_FG);
    for (int i = 0; i < tv.count; i++)
    {
        const struct row *r = &tv.rows[i];
        int y = r->y - top;
        if (y + tv.lh[r->kind] <= 0)
            continue;
        if (y >= h)
            break;
        char buf[256];
        size_t n = MIN((size_t)r->len, sizeof(buf) - 1);
        memcpy(buf, r->s, n);
        buf[n] = '\0';
        tv.vp.font = tv.font[r->kind];
        lcd_set_foreground(r->kind == ROW_META ? l->muted : l->fg);
        lcd_putsxy(MARGIN, y, buf);
    }
    lcd_set_drawmode(DRMODE_SOLID);

    /* the scroll bar, if it doesn't all fit */
    if (tv.height > h)
    {
        int th = MAX(12, h * h / tv.height);
        int ty = (h - th) * top / (tv.height - h);
        lcd_set_foreground(l->track);
        lcd_fillrect(tv.vp.width - BAR_W - 2, 0, BAR_W, h);
        lcd_set_foreground(l->acc);
        lcd_fillrect(tv.vp.width - BAR_W - 2, ty, BAR_W, th);
    }
    lcd_update_viewport();
    lcd_set_viewport(last);
}

/* the theme off while it shows (its status bar skin draws the lists
 * over it, as with the picker); back on with a full redraw */
static void open_screen(void)
{
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
    viewport_set_fullscreen(&tv.vp, SCREEN_MAIN);
    tv.vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
}

static void close_screen(void)
{
    viewportmanager_theme_undo(SCREEN_MAIN, true);
}

/* one at a time: the rows are static (the Now Playing menu, opened with
 * MENU here, has no Show Notes meanwhile) */
static bool tv_open;

bool quaver_text_viewer_open(void)
{
    return tv_open;
}

bool quaver_text_viewer(const char *title, const char *meta,
                        const char *text)
{
    int top = 0, shown = -1;
    bool usb = false, done = false;

    if (tv_open)
        return false;
    tv_open = true;

    quaver_get_look(&tv.l);
    if (tv.l.style == QUAVER_THEME_ORBIT)
    {
        tv.font[ROW_TITLE] = quaver_loaded_font(FONT_TITLE_ORBIT);
        tv.font[ROW_META] = quaver_loaded_font(FONT_MONO_ORBIT);
        tv.font[ROW_BODY] = quaver_loaded_font(FONT_BODY_ORBIT);
    }
    else
    {
        tv.font[ROW_TITLE] = quaver_loaded_font(FONT_TITLE_LINE);
        tv.font[ROW_META] = quaver_loaded_font(FONT_CAPS_LINE);
        tv.font[ROW_BODY] = quaver_loaded_font(FONT_BODY_LINE);
    }
    for (int i = 0; i < 3; i++)
        tv.lh[i] = font_get(tv.font[i])->height + (i == ROW_BODY ? 3 : 0);

    open_screen();
    layout(title ? title : "", meta, text ? text : "");

    while (!done)
    {
        int h = tv.vp.height;
        int max = MAX(0, tv.height - h);
        top = MAX(0, MIN(top, max));
        if (top != shown)
        {
            draw(top);
            shown = top;
        }
        /* the lists' context: Natural scrolling turns the wheel round
         * here as in them (apps/action.c) */
        int action = get_action(CONTEXT_TREE | ALLOW_SOFTLOCK, HZ);
        int step = tv.lh[ROW_BODY];
        switch (action)
        {
            case ACTION_STD_NEXTREPEAT:
                step *= 3;
                /* fall through */
            case ACTION_STD_NEXT:
                top += step;
                break;
            case ACTION_STD_PREVREPEAT:
                step *= 3;
                /* fall through */
            case ACTION_STD_PREV:
                top -= step;
                break;
#ifdef HAVE_VOLUME_IN_LIST
            case ACTION_LIST_VOLUP:
                adjust_volume(1);
                break;
            case ACTION_LIST_VOLDOWN:
                adjust_volume(-1);
                break;
#endif
            case ACTION_STD_OK:
            case ACTION_STD_CANCEL:         /* BACK: where it came from */
                done = true;
                break;
            case ACTION_TREE_WPS:           /* hold BACK: Now Playing */
                quaver_hold_back_request();
                done = true;
                break;
            case ACTION_STD_MENU:           /* hold MENU: Home */
                quaver_home_request();
                done = true;
                break;
            case ACTION_STD_QUICKSCREEN:    /* MENU: the Now Playing menu */
            {
                close_screen();
                if (quaver_now_playing_menu() == QUICKSCREEN_IN_USB)
                {
                    tv_open = false;
                    return true;
                }
                /* hold BACK / hold MENU in it: on to Now Playing / Home */
                bool back = quaver_hold_back_take();
                bool home = quaver_home_take();
                if (home || back)
                {
                    if (home)
                        quaver_home_request();
                    else
                        quaver_hold_back_request();
                    tv_open = false;
                    return false;
                }
                open_screen();
                shown = -1;
                break;
            }
            default:
                if (default_event_handler(action) == SYS_USB_CONNECTED)
                {
                    usb = true;
                    done = true;
                }
                break;
        }
    }
    close_screen();
    tv_open = false;
    return usb;
}

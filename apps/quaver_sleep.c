/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the Sleep Timer and its picker (B1-T26).
 *
 * The setting (quaver_sleep) is in seconds and shows the timer as it is:
 * 0 (Off) when no timer runs. The picker fills the screen under the status
 * bar in the theme's colours and accent, with the time large in the middle
 * and the value's place on the ladder shown round or under it: in Orbit
 * the volume display's ring of 60 ticks, filled clockwise from 12; in Line
 * a bar of 20 segments like Tiles' progress bar (B1-T29). Tiles keeps the
 * ring in a round window over the list. The Now Playing menu's Sleep Timer
 * row and Settings > Behaviour > Sleep Timer open it.
 *
 * The ladder: Off, 30s, 1, 2, 3, 4, 5min, every 5 min to 1h, then every
 * 15 min to 12h.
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
#include "viewport.h"
#include "powermgmt.h"
#include "settings.h"
#include "lang.h"
#include "misc.h"
#include "fixedpoint.h"
#include "string-extra.h"
#include "quaver.h"
#include "bitmaps/quaver_usb_art.h"

/* --- the ladder ----------------------------------------------------- */

/* Off, 30s, 1-5min (5), 10-60min (11), 1h 15min-12h (44) */
#define LADDER_COUNT 62

static int ladder_value(int i)
{
    if (i <= 0)
        return 0;
    if (i == 1)
        return 30;
    if (i <= 6)
        return (i - 1) * 60;                /* 1..5 min */
    if (i <= 17)
        return (5 + (i - 6) * 5) * 60;      /* 10..60 min */
    if (i >= LADDER_COUNT - 1)
        i = LADDER_COUNT - 1;
    return (60 + (i - 17) * 15) * 60;       /* 75..720 min */
}

/* the first step at or above seconds (Off only for 0) */
static int ladder_ceil(int seconds)
{
    int i = 0;
    while (i < LADDER_COUNT - 1 && ladder_value(i) < seconds)
        i++;
    return i;
}

/* --- the setting ---------------------------------------------------- */

const char *quaver_sleep_format(char *buf, size_t size, int seconds,
                                const char *unit)
{
    int h = seconds / 3600, m = seconds / 60 % 60;
    (void)unit;

    if (seconds <= 0)
        strmemccpy(buf, str(LANG_OFF), size);
    else if (seconds < 60)
        snprintf(buf, size, "%ds", seconds);
    else if (h == 0)
        snprintf(buf, size, "%dmin", m);
    else if (m == 0)
        snprintf(buf, size, "%dh", h);
    else
        snprintf(buf, size, "%dh %dmin", h, m);
    return buf;
}

/* Tiles' row: "Sleep: 11h45m" fits a tile, "Sleep: 11h 45min" doesn't */
const char *quaver_sleep_format_short(char *buf, size_t size, int seconds)
{
    int h = seconds / 3600, m = seconds / 60 % 60;

    if (seconds >= 3600 && m)
        snprintf(buf, size, "%dh%dm", h, m);
    else
        quaver_sleep_format(buf, size, seconds, NULL);
    return buf;
}

/* Starts (seconds) or stops (0) the stock sleep timer. Whole minutes go
 * through set_sleeptimer_duration(); 30s needs seconds
 * (quaver_set_sleep_timer_seconds(), firmware/powermgmt.c). */
static void sleep_start(int seconds)
{
    if (seconds % 60)
        quaver_set_sleep_timer_seconds(seconds);
    else
        set_sleeptimer_duration(seconds / 60);
}

void quaver_sleep_changed(int seconds)
{
    sleep_start(seconds);
}

int quaver_sleep_value(void)
{
    if (!get_sleep_timer_active())
        return 0;   /* gone off, cancelled (Advanced), or never started */
    if (global_settings.quaver_sleep == 0)
        /* started elsewhere (Advanced, at startup): what's left */
        return ladder_value(ladder_ceil(get_sleep_timer()));
    return global_settings.quaver_sleep;
}

static void sleep_set(int seconds)
{
    global_settings.quaver_sleep = seconds;
    sleep_start(seconds);
    settings_save();
}

/* --- anti-aliased shapes (as in apps/quaver_usb.c) -------------------- */

/* lcd-color-common.c (not in a header): 4-bit alpha, 0 opaque, 15 clear */
extern void lcd_alpha_bitmap_part(const unsigned char *src, int src_x,
                                  int src_y, int stride, int x, int y,
                                  int width, int height);

#define SUB 8 /* coordinates in 1/8 px */

enum { SH_DISC, SH_RING, SH_SEG, SH_RRECT };
struct shape {
    int type;
    int x0, y0, x1, y1, r, r2; /* 1/8 px */
};

static bool shape_in(const struct shape *s, int x, int y)
{
    long dx = x - s->x0, dy = y - s->y0;
    switch (s->type)
    {
        case SH_DISC: /* centre x0,y0, radius r */
            return dx * dx + dy * dy <= (long)s->r * s->r;
        case SH_RING: /* centre x0,y0, radii r..r2 */
        {
            long d2 = dx * dx + dy * dy;
            return d2 >= (long)s->r * s->r && d2 <= (long)s->r2 * s->r2;
        }
        case SH_RRECT: /* x0,y0 - x1,y1, corner radius r */
        {
            if (x < s->x0 || x > s->x1 || y < s->y0 || y > s->y1)
                return false;
            int cx = x < s->x0 + s->r ? s->x0 + s->r :
                     x > s->x1 - s->r ? s->x1 - s->r : x;
            int cy = y < s->y0 + s->r ? s->y0 + s->r :
                     y > s->y1 - s->r ? s->y1 - s->r : y;
            dx = x - cx;
            dy = y - cy;
            return dx * dx + dy * dy <= (long)s->r * s->r;
        }
        case SH_SEG: /* x0,y0 - x1,y1, round ends, radius r */
        {
            long vx = s->x1 - s->x0, vy = s->y1 - s->y0;
            int64_t len2 = (int64_t)vx * vx + (int64_t)vy * vy;
            int64_t t = (int64_t)dx * vx + (int64_t)dy * vy;
            if (t <= 0 || len2 == 0)
                t = 0;
            else if (t >= len2)
                t = 1 << 12;
            else
                t = (t << 12) / len2; /* Q12 along the segment */
            int64_t qx = dx - ((vx * t) >> 12), qy = dy - ((vy * t) >> 12);
            return qx * qx + qy * qy <= (int64_t)s->r * s->r;
        }
    }
    return false;
}

/* Fills a shape in colour, blended over what's there, in bands of rows so
 * the alpha buffer stays small. Box in whole pixels, on the screen. */
static void fill_shape(const struct shape *sh, unsigned colour,
                       int bx, int by, int bw, int bh)
{
    static unsigned char alpha[(LCD_WIDTH * 16 + 1) / 2];
    int band;

    if (bx < 0) { bw += bx; bx = 0; }
    if (by < 0) { bh += by; by = 0; }
    if (bx + bw > LCD_WIDTH)
        bw = LCD_WIDTH - bx;
    if (by + bh > LCD_HEIGHT)
        bh = LCD_HEIGHT - by;
    if (bw <= 0 || bh <= 0)
        return;
    band = MIN((int)sizeof(alpha) * 2 / bw, 16);
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    for (int y0 = by; y0 < by + bh; y0 += band)
    {
        int rows = MIN(band, by + bh - y0);
        for (int j = 0; j < rows; j++)
        {
            for (int i = 0; i < bw; i++)
            {
                int cover = 0;
                for (int sy = 0; sy < 4; sy++)
                {
                    int y = (y0 + j) * SUB + sy * 2 + 1;
                    for (int sx = 0; sx < 4; sx++)
                        cover += shape_in(sh, (bx + i) * SUB + sx * 2 + 1, y);
                }
                int a = 15 - (cover * 15 + 8) / 16;
                int idx = j * bw + i;
                if (idx & 1)
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0x0f) | (a << 4);
                else
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0xf0) | a;
            }
        }
        lcd_alpha_bitmap_part(alpha, 0, 0, bw, bx, y0, bw, rows);
    }
    lcd_set_drawmode(DRMODE_SOLID);
}

/* a solid disc, no edge blending: for redrawing inside the window */
static void clear_disc(int cx, int cy, int r, unsigned colour)
{
    lcd_set_foreground(colour);
    for (int dy = -r; dy <= r; dy++)
    {
        int w = 0;
        while ((w + 1) * (w + 1) + dy * dy <= r * r)
            w++;
        lcd_hline(cx - w, cx + w, cy + dy);
    }
}

/* --- colours (as in apps/quaver_usb.c) -------------------------------- */

static unsigned mix(unsigned a, unsigned b, int pct) /* pct of a */
{
    int r = (RGB_UNPACK_RED(a) * pct + RGB_UNPACK_RED(b) * (100 - pct)) / 100;
    int g = (RGB_UNPACK_GREEN(a) * pct + RGB_UNPACK_GREEN(b) * (100 - pct)) / 100;
    int bl = (RGB_UNPACK_BLUE(a) * pct + RGB_UNPACK_BLUE(b) * (100 - pct)) / 100;
    return LCD_RGBPACK(r, g, bl);
}

struct look {
    int style;          /* enum quaver_theme */
    bool dark;
    unsigned fg, bg, acc, muted, track;
};

/* the theme in use, from its name: quaver-<style>-<mode>[-<accent>] */
static void get_look(struct look *l)
{
    static const char *const styles[] = { "line", "orbit", "tiles" };
    static const char *const accents[] = QUAVER_ACCENT_NAMES;
    const char *name = global_settings.wps_file;
    int style = QUAVER_THEME_LINE, accent = 0;
    bool dark = true;

    l->fg = global_settings.fg_color;
    l->bg = global_settings.bg_color;
    if (!strncmp(name, "quaver-", 7))
    {
        const char *p = name + 7;
        for (int i = 0; i < 3; i++)
        {
            size_t n = strlen(styles[i]);
            if (!strncmp(p, styles[i], n) && p[n] == '-')
            {
                style = i;
                p += n + 1;
                break;
            }
        }
        dark = !strncmp(p, "dark", 4);
        p = strchr(p, '-');
        for (int i = 1; p && i < QUAVER_ACCENT_COUNT; i++)
            if (!strcmp(p + 1, accents[i]))
                accent = i;
    }
    l->style = style;
    l->dark = dark;
    l->acc = quaver_usb_accent[style][dark][accent][0];
    l->muted = mix(l->fg, l->bg, 58);
    l->track = mix(l->fg, l->bg, 18);
}

/* --- the picker ------------------------------------------------------- */

/* Orbit and Tiles: Orbit's volume ring, radius 100 round (160, 131), 60
 * ticks 14 px long. Orbit clears the whole screen under the status bar,
 * like its volume display; Tiles (to be removed) keeps a round window, a
 * disc a little larger than the ring. */
#define CX       (LCD_WIDTH / 2)
#define CY       131
#define R_OUT    100
#define R_TICK   86
#define R_WIN    106
#define TICKS    60

/* Line: the time large, SLEEP TIMER under it and a segmented bar, the
 * geometry of Tiles' Now Playing bar (segon.bmp), which Line's Now Playing
 * uses too: 20 segments 10 x 10 px, 4 px apart, corner radius 2.5, 276 px
 * from x 22. Empty segments are Line's divider colour. */
#define SEGS       20
#define SEG_W      10
#define SEG_GAP    4
#define SEG_H      10
#define SEG_R      (SUB * 5 / 2)  /* 2.5 px, in 1/8 px */
#define SEG_EMPTY_LIGHT LCD_RGBPACK(0xDA, 0xDA, 0xD4)
#define SEG_EMPTY_DARK  LCD_RGBPACK(0x2C, 0x2C, 0x2F)
#define SEG_X      ((LCD_WIDTH - (SEGS * SEG_W + (SEGS - 1) * SEG_GAP)) / 2)
#define SEG_Y      172
#define LINE_BASE  132  /* the time's baseline */

/* Fonts (B1-T31). The picker loads nothing when it opens: a font_load()
 * while music plays has to take its memory from the audio buffer (buflib
 * is full: the buffer has all the rest), and shrinking it stops playback
 * and starts it again, a stutter. Opening a font file is disk I/O too. So
 * the picker uses the theme's own skin fonts (%Fl), loaded with the theme,
 * found by path. Every font it uses is in that theme's .wps or .sbs. A
 * font that isn't there (a card without it) falls back to the UI font. */
#define FONT_DIGITS_ORBIT FONT_DIR "/58-InterDisplay-Medium.fnt" /* Orbit .wps: the volume */
#define FONT_DIGITS_BIG   FONT_DIR "/64-Inter-SemiBold-Digits.fnt" /* Line, Tiles .wps */
#define FONT_TITLE_ORBIT  FONT_DIR "/23-InterDisplay-SemiBold.fnt" /* Orbit .sbs/.wps */
#define FONT_MONO_ORBIT   FONT_DIR "/14-JetBrainsMono-Medium.fnt"  /* Orbit: VOLUME dB */
#define FONT_TITLE_LINE   FONT_DIR "/23-Inter-SemiBold.fnt"        /* Line .wps */
#define FONT_CAPS         FONT_DIR "/13-Inter-MediumCaps.fnt"      /* Line, Tiles .sbs */
#define FONT_BOLD_TILES   FONT_DIR "/29-Inter-Bold.fnt"            /* Tiles .sbs */

static struct {
    int big, unit, caption;     /* font ids, FONT_UI if not loaded */
    int top;                    /* the screen under the status bar */
    struct look l;
    struct viewport vp;
} pk;

/* A font already in memory, by path (no file access, no allocation, no
 * reference taken); FONT_UI if none */
static int pk_font(const char *path)
{
    for (int id = FONT_FIRSTUSERFONT; id < MAXFONTS; id++)
        if (font_filename_matches_loaded_id(id, path))
            return id;
    return FONT_UI;
}

static int text_w(const char *s, int font)
{
    int w = 0;
    font_getstringsize(s, &w, NULL, font);
    return w;
}

static bool is_digits(char c)
{
    return (c >= '0' && c <= '9') || c == ' ';
}

/* The time's runs: digits (and spaces) in the big font, the words (h,
 * min, s, Off) in the unit font, 2 px after a number. Draws them from x
 * on baseline if draw; returns the width. */
static int time_runs(const char *s, int x, int baseline, bool draw)
{
    char run[16];
    int x0 = x;

    for (const char *p = s; *p; )
    {
        bool dig = is_digits(*p);
        size_t n = 0;
        while (p[n] && is_digits(p[n]) == dig && n < sizeof(run) - 1)
            n++;
        memcpy(run, p, n);
        run[n] = '\0';
        int font = dig ? pk.big : pk.unit;
        if (!dig && p > s)
            x += 2;
        if (draw)
        {
            pk.vp.font = font;
            lcd_putsxy(x, baseline - font_get(font)->ascent, run);
        }
        x += text_w(run, font);
        p += n;
    }
    return x - x0;
}

/* The time centred on cx; all in the unit font if the big digits didn't
 * load or it would be wider than maxw */
static void put_time(const char *s, int cx, int baseline, int maxw)
{
    int w = pk.big != FONT_UI ? time_runs(s, 0, baseline, false) : maxw + 1;

    if (w <= maxw)
        time_runs(s, cx - w / 2, baseline, true);
    else
    {
        pk.vp.font = pk.unit;
        lcd_putsxy(cx - text_w(s, pk.unit) / 2,
                   baseline - font_get(pk.unit)->ascent, s);
    }
}

static int ladder_fill(int idx, int n) /* of n, at least 1 unless Off */
{
    return idx ? MAX((idx * n + (LADDER_COUNT - 1) / 2) / (LADDER_COUNT - 1), 1)
               : 0;
}

/* "SLEEP TIMER", centred, its top at y */
static void put_caption(int y)
{
    const char *caption = str(LANG_SLEEP_TIMER);
    char upper[32];
    size_t n;
    for (n = 0; caption[n] && n < sizeof(upper) - 1; n++)
        upper[n] = (caption[n] >= 'a' && caption[n] <= 'z') ?
                   caption[n] - 'a' + 'A' : caption[n];
    upper[n] = '\0';
    pk.vp.font = pk.caption;
    lcd_set_foreground(pk.l.muted);
    lcd_set_drawmode(DRMODE_FG);
    lcd_putsxy(CX - text_w(upper, pk.caption) / 2, y, upper);
    lcd_set_drawmode(DRMODE_SOLID);
}

static void put_value(int idx, int baseline, int maxw)
{
    char buf[32];
    lcd_set_foreground(pk.l.fg);
    lcd_set_drawmode(DRMODE_FG);
    put_time(quaver_sleep_format(buf, sizeof(buf), ladder_value(idx), NULL),
             CX, baseline, maxw);
    lcd_set_drawmode(DRMODE_SOLID);
}

/* Orbit and Tiles: the ring of ticks and the time in it */
static void draw_ring(int idx)
{
    const struct look *l = &pk.l;
    int C = CX * SUB + SUB / 2, M = CY * SUB + SUB / 2;
    int filled = ladder_fill(idx, TICKS);

    if (l->style == QUAVER_THEME_ORBIT)
    {
        lcd_set_foreground(l->bg);
        lcd_fillrect(0, pk.top, LCD_WIDTH, LCD_HEIGHT - pk.top);
    }
    else
        clear_disc(CX, CY, R_WIN - 2, l->bg);

    for (int t = 0; t < TICKS; t++)
    {
        int x0, y0, x1, y1;
        long c, s;
        unsigned long phase = (unsigned long)((uint64_t)t * 0xFFFFFFFFu / TICKS);
        s = fp_sincos(phase, &c);
        x0 = C + (int)(((int64_t)s * (R_TICK * SUB)) >> 31);
        y0 = M - (int)(((int64_t)c * (R_TICK * SUB)) >> 31);
        x1 = C + (int)(((int64_t)s * ((R_OUT - 1) * SUB)) >> 31);
        y1 = M - (int)(((int64_t)c * ((R_OUT - 1) * SUB)) >> 31);
        struct shape sh = { .type = SH_SEG, .x0 = x0, .y0 = y0, .x1 = x1,
                            .y1 = y1, .r = SUB * 5 / 4 };
        int bx = MIN(x0, x1) / SUB - 2, by = MIN(y0, y1) / SUB - 2;
        fill_shape(&sh, t < filled ? l->acc : l->track, bx, by,
                   abs(x1 - x0) / SUB + 5, abs(y1 - y0) / SUB + 5);
    }

    /* the time, centred a little above the middle, and the caption */
    int bh = font_get(pk.big != FONT_UI ? pk.big : pk.unit)->ascent;
    int baseline = CY + bh / 2 - 6;
    put_value(idx, baseline, 2 * (R_TICK - 12));
    put_caption(baseline + 14);
}

/* Line: the time, SLEEP TIMER and the segmented bar, full screen */
static void draw_bar(int idx)
{
    const struct look *l = &pk.l;
    int filled = ladder_fill(idx, SEGS);
    unsigned empty = l->dark ? SEG_EMPTY_DARK : SEG_EMPTY_LIGHT;

    lcd_set_foreground(l->bg);
    lcd_fillrect(0, pk.top, LCD_WIDTH, LCD_HEIGHT - pk.top);

    put_value(idx, LINE_BASE, LCD_WIDTH - 2 * SEG_X);
    put_caption(LINE_BASE + 12);

    for (int i = 0; i < SEGS; i++)
    {
        int x = SEG_X + i * (SEG_W + SEG_GAP);
        struct shape sh = { .type = SH_RRECT, .x0 = x * SUB, .y0 = SEG_Y * SUB,
                            .x1 = (x + SEG_W) * SUB, .y1 = (SEG_Y + SEG_H) * SUB,
                            .r = SEG_R };
        fill_shape(&sh, i < filled ? l->acc : empty, x, SEG_Y, SEG_W, SEG_H);
    }
}

static void pk_draw(int idx)
{
    if (pk.l.style == QUAVER_THEME_LINE)
        draw_bar(idx);
    else
        draw_ring(idx);
    lcd_update_rect(0, pk.top, LCD_WIDTH, LCD_HEIGHT - pk.top);
}

/* Tiles' round window's edge, over what's on the screen */
static void pk_frame(void)
{
    const struct look *l = &pk.l;
    int C = CX * SUB + SUB / 2, M = CY * SUB + SUB / 2;
    int box = 2 * R_WIN + 5;
    struct shape s = { .type = SH_DISC, .x0 = C, .y0 = M, .r = R_WIN * SUB };

    fill_shape(&s, l->bg, CX - R_WIN - 2, CY - R_WIN - 2, box, box);
    s = (struct shape){ .type = SH_RING, .x0 = C, .y0 = M,
                        .r = (R_WIN - 1) * SUB - SUB / 2, .r2 = R_WIN * SUB };
    fill_shape(&s, l->track, CX - R_WIN - 2, CY - R_WIN - 2, box, box);
}

bool quaver_sleep_picker(void)
{
    struct viewport *last;
    /* at the time left, rounded up to the next step; Off if none runs */
    int idx = get_sleep_timer_active() ?
              ladder_ceil(MAX(get_sleep_timer(), 1)) : 0;
    int shown = -1;
    bool usb = false, done = false;

    get_look(&pk.l);
    {
        /* the screen under the status bar, before it goes off */
        struct viewport ui;
        viewport_set_defaults(&ui, SCREEN_MAIN);
        pk.top = ui.y;
    }
    /* The skinned status bar off while the picker shows: its updates
     * redraw the theme's list (Orbit's and Tiles' are drawn by the
     * status bar skin) over it. Back on with a full redraw. */
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
    switch (pk.l.style)
    {
        case QUAVER_THEME_ORBIT:    /* as the volume display */
            pk.big = pk_font(FONT_DIGITS_ORBIT);
            pk.unit = pk_font(FONT_TITLE_ORBIT);
            pk.caption = pk_font(FONT_MONO_ORBIT);
            break;
        case QUAVER_THEME_TILES:
            pk.big = pk_font(FONT_DIGITS_BIG);
            pk.unit = pk_font(FONT_BOLD_TILES);
            pk.caption = pk_font(FONT_CAPS);
            break;
        default:
            pk.big = pk_font(FONT_DIGITS_BIG);
            pk.unit = pk_font(FONT_TITLE_LINE);
            pk.caption = pk_font(FONT_CAPS);
            break;
    }
    viewport_set_fullscreen(&pk.vp, SCREEN_MAIN);
    pk.vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
    last = lcd_set_viewport(&pk.vp);
    if (pk.l.style == QUAVER_THEME_TILES)
        pk_frame();

    while (!done)
    {
        if (idx != shown)
        {
            lcd_set_viewport(&pk.vp);
            pk_draw(idx);
            shown = idx;
        }
        /* the settings context: the wheel isn't turned round by Natural
         * scrolling, so clockwise is always longer, like the volume */
        int action = get_action(CONTEXT_SETTINGS, HZ);
        switch (action)
        {
            case ACTION_SETTINGS_INC:
            case ACTION_SETTINGS_INCREPEAT:
            case ACTION_STD_NEXT:
            case ACTION_STD_NEXTREPEAT:
                if (idx < LADDER_COUNT - 1)  /* 12h is the end: no wrap */
                    idx++;
                break;
            case ACTION_SETTINGS_DEC:
            case ACTION_SETTINGS_DECREPEAT:
            case ACTION_STD_PREV:
            case ACTION_STD_PREVREPEAT:
                if (idx > 0)
                    idx--;
                break;
            case ACTION_SETTINGS_INCBIGSTEP:    /* the volume buttons */
                adjust_volume(1);
                break;
            case ACTION_SETTINGS_DECBIGSTEP:
                adjust_volume(-1);
                break;
            case ACTION_STD_OK:                 /* set it (Off cancels) */
                sleep_set(ladder_value(idx));
                done = true;
                break;
            case ACTION_STD_CONTEXT:            /* hold OK / Play: Off */
                sleep_set(0);
                done = true;
                break;
            case ACTION_STD_CANCEL:             /* BACK: no change */
            case ACTION_STD_QUICKSCREEN:        /* MENU: the same */
                done = true;
                break;
            case ACTION_STD_MENU:               /* hold MENU: Home */
                quaver_home_request();
                done = true;
                break;
            default:
                if (default_event_handler(action) == SYS_USB_CONNECTED)
                {
                    usb = true;
                    done = true;
                }
                break;
        }
    }

    lcd_set_viewport(last);
    viewportmanager_theme_undo(SCREEN_MAIN, true);
    return usb;
}

/* Settings > Behaviour > Sleep Timer. USB has been handled (the USB
 * screen ran in default_event_handler()), so the menu just goes on. */
int quaver_sleep_screen(void)
{
    quaver_sleep_picker();
    return 0;
}

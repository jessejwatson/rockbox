/***************************************************************************
 * Quaver: the boot screen (B1-T25)
 *
 * The Quaver logo (the quaver mark in the accent, the "Quaver" wordmark in
 * the theme's text colour), the version and "Built with Rockbox" in small
 * grey text, on the theme's page colour. apps/main.c's show_logo_boot()
 * draws it instead of the Rockbox logo.
 *
 * The first draw comes before the settings are loaded, so it uses Line
 * Dark, the compiled-in default look. main.c calls
 * quaver_boot_settings_loaded() right after settings_load(), which redraws
 * in the theme the user last had (light or dark, the accent) before the
 * slow dircache and database start, and adds the version (the disk is up
 * by then).
 *
 * The logo is a mask made by tools/quaver-boot-logo.py
 * (apps/bitmaps/native/quaverlogo.*.bmp): red is the mark's coverage, green
 * the wordmark's. It and everything here are INIT_ATTR / INITDATA, freed
 * after boot. Text is in SYSFIXED: the theme's fonts load later, in
 * settings_apply().
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 ****************************************************************************/

#include <stdio.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "lcd.h"
#include "font.h"
#include "settings.h"
#include "misc.h"
#include "rbpaths.h"
#include "version.h"
#include "quaver.h"
#include "bitmaps/quaverlogo.h"
#include "bitmaps/quaver_usb_art.h"

/* lcd-color-common.c (not in a header): 4-bit alpha, 0 opaque, 15 clear */
extern void lcd_alpha_bitmap_part(const unsigned char *src, int src_x,
                                  int src_y, int stride, int x, int y,
                                  int width, int height);

#define LOGO_W BMPWIDTH_quaverlogo
#define LOGO_H BMPHEIGHT_quaverlogo
#define LOGO_Y 82               /* the logo's top; centred a little above
                                   the middle, the version goes under it */
#define VERSION_GAP 16          /* logo to version line, px */
#define BOTTOM_GAP 12           /* "Built with Rockbox" above the bottom */
#define BAND 8                  /* mask rows converted at a time */

static bool settings_loaded;    /* false: the default look */

struct boot_look {
    unsigned bg, fg, acc, muted;
};

static unsigned INIT_ATTR mix(unsigned a, unsigned b, int pct) /* pct of a */
{
    int r = (RGB_UNPACK_RED(a) * pct + RGB_UNPACK_RED(b) * (100 - pct)) / 100;
    int g = (RGB_UNPACK_GREEN(a) * pct + RGB_UNPACK_GREEN(b) * (100 - pct)) / 100;
    int bl = (RGB_UNPACK_BLUE(a) * pct + RGB_UNPACK_BLUE(b) * (100 - pct)) / 100;
    return LCD_RGBPACK(r, g, bl);
}

/* The theme in use, from its name quaver-<style>-<mode>[-<accent>], as the
 * USB screen reads it (apps/quaver_usb.c); before the settings load, or
 * for a theme that isn't Quaver's, Line Dark's colours and accent */
static void INIT_ATTR get_look(struct boot_look *l)
{
    static const char *const styles[QUAVER_THEME_COUNT] = { "line", "orbit" };
    static const char *const accents[] = QUAVER_ACCENT_NAMES;

    l->bg = QUAVER_DARK_BG;
    l->fg = QUAVER_DARK_FG;
    l->acc = QUAVER_DARK_ACC;
    if (settings_loaded)
    {
        const char *p = global_settings.wps_file;
        int style = QUAVER_THEME_LINE, accent = 0;
        bool dark = true;

        l->bg = global_settings.bg_color;
        l->fg = global_settings.fg_color;
        if (!strncmp(p, "quaver-", 7))
        {
            p += 7;
            for (int i = 0; i < QUAVER_THEME_COUNT; i++)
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
        l->acc = quaver_usb_accent[style][dark][accent][0];
    }
    l->muted = mix(l->fg, l->bg, 50);
}

/* One channel of the logo mask (red: the mark, green: the wordmark) drawn
 * in colour, blended over the page */
static void INIT_ATTR draw_mask(int x, int y, bool green, unsigned colour)
{
    uint32_t buf[(LOGO_W * BAND + 7) / 8]; /* word aligned for the blitter */
    unsigned char *alpha = (unsigned char *)buf;
    const unsigned short *src = quaverlogo;

    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    for (int y0 = 0; y0 < LOGO_H; y0 += BAND)
    {
        int rows = MIN(BAND, LOGO_H - y0);
        memset(buf, 0xff, sizeof(buf));
        for (int j = 0; j < rows; j++)
        {
            for (int i = 0; i < LOGO_W; i++)
            {
                unsigned px = src[(y0 + j) * LOGO_W + i];
                int v = green ? RGB_UNPACK_GREEN(px) : RGB_UNPACK_RED(px); /* 0..255 */
                int a = 15 - (v * 15 + 127) / 255;
                int idx = j * LOGO_W + i;
                if (idx & 1)
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0x0f) | (a << 4);
                else
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0xf0) | a;
            }
        }
        lcd_alpha_bitmap_part(alpha, 0, 0, LOGO_W, x, y + y0, LOGO_W, rows);
    }
    lcd_set_drawmode(DRMODE_SOLID);
}

static void INIT_ATTR put_centred(int y, const char *s)
{
    int w;
    font_getstringsize(s, &w, NULL, FONT_SYSFIXED);
    lcd_putsxy(w > LCD_WIDTH ? 0 : (LCD_WIDTH - w) / 2, y, s);
}

/* "Quaver <version>" from /.rockbox/quaver.version ("<version>+<hash>",
 * written by the release zip), else the Rockbox build; empty before the
 * disk is up (the first draw) */
static void INIT_ATTR get_version(char *buf, size_t size)
{
    char v[40] = "";

    buf[0] = '\0';
    if (!settings_loaded)
        return;
    int fd = open(ROCKBOX_DIR "/quaver.version", O_RDONLY);
    if (fd >= 0)
    {
        if (read_line(fd, v, sizeof v) < 0)
            v[0] = '\0';
        close(fd);
    }
    char *plus = strchr(v, '+');
    if (plus)
        *plus = '\0';
    if (v[0])
        snprintf(buf, size, QUAVER_NAME " %s", v);
    else
        snprintf(buf, size, "Rockbox %s", rbversion);
}

void quaver_boot_show(void)
{
    struct boot_look look;
    char version[56];
    unsigned old_fg = lcd_get_foreground(), old_bg = lcd_get_background();
    int font_h;

    quaver_battery_boot(); /* DB-T09: charging on, whatever was left */
    get_look(&look);
    get_version(version, sizeof version);
    font_getstringsize("Ag", NULL, &font_h, FONT_SYSFIXED);

    lcd_set_background(look.bg);
    lcd_clear_display();
    draw_mask((LCD_WIDTH - LOGO_W) / 2, LOGO_Y, false, look.acc);
    draw_mask((LCD_WIDTH - LOGO_W) / 2, LOGO_Y, true, look.fg);
    lcd_setfont(FONT_SYSFIXED);
    lcd_set_foreground(look.muted);
    if (version[0])
        put_centred(LOGO_Y + LOGO_H + VERSION_GAP, version);
    put_centred(LCD_HEIGHT - BOTTOM_GAP - font_h, "Built with Rockbox");
    lcd_setfont(FONT_UI);
    lcd_update();
    lcd_set_foreground(old_fg);
    lcd_set_background(old_bg);
}

void quaver_boot_settings_loaded(void)
{
    settings_loaded = true;
    quaver_boot_show();
}

/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Line's Home, drawn by the firmware (KM-T07).
 *
 * Home's card shrinks to half its height while the hidden part is shown,
 * its art and title staying, and grows back as it closes, in one eased
 * motion with the rows' slide (apps/quaver_list.c drives it and says what
 * to draw: quaver_home_scene()). A skin's viewports are fixed, so the
 * list layer (the card's border and art, the rows, the fade over the rows
 * under the card) is drawn here, in every state: at rest and in a slide's
 * frames alike, so the frames on either side of a slide are the layouts at
 * rest. It uses the skin's own images (frame.bmp, framesel.bmp, noart.bmp,
 * titles.bmp, segon.bmp, segoff.bmp, fade.bmp), fonts and colours. At rest
 * the card's text and progress are the skin's (they follow playback, and
 * a long title scrolls); in a slide's frames they are drawn here, where
 * they move. A sound's card has the sound tile in place of the art, at
 * every size (SFS-T08, quaver_sound_tile()), and while one plays its text
 * is drawn here at rest too: its name as Sounds shows it, and "Sounds"
 * (SFS-T09; the skin's text is hidden then, its progress stays).
 *
 * The geometry, on the screen (the whole card; the small one):
 *   the card       16,30 288x112          16,30 288x56
 *   the art        29,38 78 px, r 7       29,38 40 px, r 3.6
 *   the text       x 117                  x 81
 *   the title      y 38 (23 px)           y 38; alone (nothing plays): 47
 *   line 2         y 68 (17 px)           y 61 when something plays
 *   line 3, the progress (y 90, 124): wiped up ahead of the card's edge
 *   the rows       from 148               from 92, 48 px apart
 * Everything in between is in proportion to the shrink, k.
 *
 * Nothing is allocated: the art is scaled into a static buffer as it's
 * drawn (a box filter, 78 px at most: a few thousand pixels a frame).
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
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "lcd.h"
#include "font.h"
#include "screen_access.h"
#include "viewport.h"
#include "audio.h"
#include "metadata.h"
#include "gui/scrollbar.h"
#include "quaver.h"

#define K           QUAVER_HOME_K
#define CARD_X      16
#define CARD_Y      30
#define CARD_W      288
#define CARD_H      112
#define CARD_H_S    56          /* the small card */
#define EDGE_IN     2           /* the border's width, rounded up */
#define ART_X       29
#define ART_Y       38
#define ART         78          /* the skin's %Cl, and noart.bmp */
#define ART_S       40
#define ART_R_X8    (7 * 8)     /* %Qu(7) */
#define TEXT_X      117
#define TEXT_X_S    (ART_X + ART_S + 12)
#define TEXT_R      292         /* the text's right edge */
#define TITLE_Y     38
#define TITLE_H     23
#define TITLE_Y_ALONE 47        /* the small card's title, alone */
#define L2_Y        68
#define L2_Y_S      61
#define L2_H        20
#define L3_Y        90
#define L3_H        18
#define PROG_X      29
#define PROG_Y      124
#define PROG_W      262
#define PROG_H      10
#define WIPE_END    L2_Y_S      /* line 3 and the progress are gone by k */
#define ROW_X       16
#define ROW_W       288
#define ROW_H       42
#define ROW_GAP     6           /* between the card and the first row */
#define ICON_X      30
#define ICON_DY     9
#define ICON        24
#define NAME_X      66
#define NAME_DY     10
#define NAME_W      220
#define FADE_H      18

#define FONT_TITLE  FONT_DIR "/23-Inter-SemiBold.fnt"   /* Line's .sbs */
#define FONT_LINE2  FONT_DIR "/17-Inter.fnt"
#define FONT_LINE3  FONT_DIR "/15-Inter.fnt"

static unsigned col_mute, col_acc;     /* %QD(1), %QD(2) */

void quaver_home_colour(int which, unsigned colour)
{
    if (which == 1)
        col_mute = colour;
    else if (which == 2)
        col_acc = colour;
}

static int lerp(int a, int b, int k)
{
    return a + (b - a) * k / K;
}

/* --- clipping: a viewport for each part, on the screen ------------------ */

struct clip { int x0, y0, x1, y1; };

static struct viewport cvp;

/* sets a viewport over the rect x, y, w, h cut to c (and the screen);
 * false if nothing of it is left */
static bool clip_to(struct screen *d, const struct viewport *base,
                    const struct clip *c, int x, int y, int w, int h)
{
    int x0 = MAX(MAX(x, c->x0), 0), y0 = MAX(MAX(y, c->y0), 0);
    int x1 = MIN(MIN(x + w, c->x1), LCD_WIDTH);
    int y1 = MIN(MIN(y + h, c->y1), LCD_HEIGHT);
    if (x1 <= x0 || y1 <= y0)
        return false;
    cvp = *base;
    cvp.x = x0;
    cvp.y = y0;
    cvp.width = x1 - x0;
    cvp.height = y1 - y0;
    d->set_viewport(&cvp);
    d->set_drawmode(DRMODE_SOLID);
    return true;
}

static void text(struct screen *d, const struct viewport *base,
                 const struct clip *c, int x, int y, int w, int h,
                 int font, unsigned colour, const char *s)
{
    if (!s || !*s || !clip_to(d, base, c, x, y, w, h))
        return;
    cvp.font = font;
    d->set_foreground(colour);
    d->set_drawmode(DRMODE_FG);
    d->putsxy(x - cvp.x, y - cvp.y, s);
    d->set_drawmode(DRMODE_SOLID);
}

/* --- the art ------------------------------------------------------------ */

static fb_data scaled[ART * ART];

/* src (w x h, at most ART) averaged down to dw x dh into scaled; an image
 * with an alpha channel (noart.bmp's rounded corners) on bg */
static void scale(const struct bitmap *src, int dw, int dh, unsigned bg)
{
    int sw = src->width, sh = src->height;
    const fb_data *px = (const fb_data *)src->data;
    const unsigned char *alpha = NULL;
#ifdef HAVE_LCD_COLOR
    if (src->alpha_offset > 0)
        alpha = src->data + src->alpha_offset;
#endif
    int astride = ALIGN_UP(sw, 2) / 2;
    unsigned bg_p = FB_UNPACK_SCALAR_LCD(FB_SCALARPACK(bg));
    int bg_r = RGB_UNPACK_RED(bg_p), bg_g = RGB_UNPACK_GREEN(bg_p),
        bg_b = RGB_UNPACK_BLUE(bg_p);
    for (int y = 0; y < dh; y++)
    {
        int y0 = y * sh / dh, y1 = MAX((y + 1) * sh / dh, y0 + 1);
        for (int x = 0; x < dw; x++)
        {
            int x0 = x * sw / dw, x1 = MAX((x + 1) * sw / dw, x0 + 1);
            long r = 0, g = 0, b = 0, n = 0;
            for (int yy = y0; yy < y1; yy++)
                for (int xx = x0; xx < x1; xx++)
                {
                    unsigned p = FB_UNPACK_SCALAR_LCD(px[yy * sw + xx]);
                    int pr = RGB_UNPACK_RED(p), pg = RGB_UNPACK_GREEN(p),
                        pb = RGB_UNPACK_BLUE(p);
                    if (alpha)
                    {
                        /* 4 bits a pixel, 0 opaque, 15 clear */
                        unsigned char a2 = alpha[yy * astride + xx / 2];
                        int a = (xx & 1) ? a2 >> 4 : a2 & 0x0f;
                        pr = (pr * (15 - a) + bg_r * a) / 15;
                        pg = (pg * (15 - a) + bg_g * a) / 15;
                        pb = (pb * (15 - a) + bg_b * a) / 15;
                    }
                    r += pr;
                    g += pg;
                    b += pb;
                    n++;
                }
            scaled[y * dw + x] = FB_SCALARPACK(LCD_RGBPACK(r / n, g / n, b / n));
        }
    }
}

/* SFS-T09: a sound plays (or is paused): the card's text is drawn here at
 * rest too, the skin's hidden (its .sbs: tools/quaver-line-lists.py) */
static bool sound_playing(void)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    return id3 && quaver_is_sound(id3->path);
}

/* SFS-T08: the card's item is a sound: what plays, else what OK resumes */
static bool card_sound(void)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (id3)
        return quaver_is_sound(id3->path);
    const struct quaver_resume_info *last = quaver_resume_last();
    return last && quaver_is_sound(last->path);
}

/* the art (or noart.bmp) in the s px box at ART_X, ART_Y, rounded on bg:
 * at the whole size exactly as the skin draws it (%Cd%Qu(7), %xd(N)); a
 * sound's tile for a sound (SFS-T08), at every size */
static void draw_art(struct screen *d, const struct viewport *base,
                     const struct clip *c, const struct quaver_home_images *im,
                     int s, unsigned bg)
{
    if (card_sound())
    {
        if (d->screen_type == SCREEN_MAIN
            && clip_to(d, base, c, ART_X, ART_Y, s, s))
            quaver_sound_tile(bg, ART_X - cvp.x, ART_Y - cvp.y, s,
                              ART_R_X8 * s / ART);
        return;
    }
    const struct bitmap *src = im->art ? im->art : im->noart;
    if (!src || src->width <= 0 || src->height <= 0)
        return;
    int w = MIN(src->width, ART), h = MIN(src->height, ART);
    int dw = s >= ART ? w : MAX((w * s + ART / 2) / ART, 1);
    int dh = s >= ART ? h : MAX((h * s + ART / 2) / ART, 1);
    int x = ART_X + (MIN(s, ART) - dw) / 2, y = ART_Y + (MIN(s, ART) - dh) / 2;
    if (!clip_to(d, base, c, x, y, dw, dh))
        return;
    x -= cvp.x;
    y -= cvp.y;
    if (s >= ART)
    {
        if (im->art)
        {
            d->bitmap_part((fb_data *)src->data, (src->width - w) / 2,
                           (src->height - h) / 2,
                           STRIDE(SCREEN_MAIN, src->width, src->height),
                           x, y, w, h);
            quaver_round_corners(d, bg, x, y, w, h, ART_R_X8);
        }
        else
            d->bmp_part(src, 0, 0, x, y, w, h);
        return;
    }
    scale(src, dw, dh, bg);
    d->bitmap_part(scaled, 0, 0, STRIDE(SCREEN_MAIN, dw, dh), x, y, dw, dh);
    quaver_round_corners(d, bg, x, y, dw, dh, ART_R_X8 * s / ART);
}

/* --- the card's text, in a slide's frames -------------------------------- */

/* the card's lines, as the skin's: what plays, or what OK resumes
 * (B1-T74), or "Nothing playing"; false when there's neither */
static bool card_lines(char *l1, char *l2, char *l3, size_t size)
{
    *l1 = *l2 = *l3 = '\0';
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    const struct quaver_resume_info *last = id3 ? NULL : quaver_resume_last();
    if (last)
    {
        strmemccpy(l1, last->title, size);
        strmemccpy(l2, last->artist, size);
        strmemccpy(l3, last->album, size);
        return true;
    }
    if (!id3)
    {
        bool none = quaver_kids_home_state() == 2;
        strmemccpy(l1, none ? "Nothing here yet" : "Nothing playing", size);
        strmemccpy(l2, none ? "Ask a grown-up" : "Pick something in", size);
        if (!none)
            strmemccpy(l3, "Music or Podcasts", size);
        return false;
    }
    if (quaver_is_sound(id3->path))
    {
        /* SFS-T09: its name as Sounds shows it, tagged or not; SM-T03:
         * a mix's name */
        const struct quaver_mix *mix = quaver_mix_current();
        const char *n = strrchr(id3->path, '/');
        if (mix)
            strmemccpy(l1, mix->name, size);
        else
            quaver_sound_name(n ? n + 1 : id3->path, l1, size);
        strmemccpy(l2, QUAVER_SOUNDS_NAME, size);
        return true;
    }
    if (id3->title && *id3->title)
        strmemccpy(l1, id3->title, size);
    else
    {
        /* %fn: the file's name without its extension */
        const char *n = strrchr(id3->path, '/');
        strmemccpy(l1, n ? n + 1 : id3->path, size);
        char *dot = strrchr(l1, '.');
        if (dot)
            *dot = '\0';
    }
    const char *a = id3->artist && *id3->artist ? id3->artist : id3->albumartist;
    if (a)
        strmemccpy(l2, a, size);
    if (id3->album)
        strmemccpy(l3, id3->album, size);
    return true;
}

/* where the card's song is, ms: what plays, else what OK resumes; false:
 * neither, or no length */
static bool card_progress(unsigned long *pos, unsigned long *len)
{
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    const struct quaver_resume_info *last = id3 ? NULL : quaver_resume_last();
    *len = id3 ? id3->length : last ? last->length : 0;
    *pos = id3 ? id3->elapsed : last ? last->elapsed : 0;
    *pos = MIN(*pos, *len);
    return *len > 0;
}

/* the progress, PROG_W x PROG_H: segoff.bmp, and segon.bmp as far as it
 * has played */
static void draw_progress(struct screen *d, int x, int y,
                          const struct quaver_home_images *im)
{
    unsigned long pos, len;
    d->bmp_part(im->segoff, 0, 0, x, y, PROG_W, PROG_H);
    if (im->segon && card_progress(&pos, &len))
        gui_bitmap_scrollbar_draw(d, im->segon, x, y, PROG_W, PROG_H,
                                  len, 0, pos, HORIZONTAL | DONT_CLEAR_EXCESS);
}

void quaver_home_progress(struct screen *display, struct viewport *vp,
                          const struct quaver_home_images *im)
{
    (void)vp;
    if (im->segoff && display->screen_type == SCREEN_MAIN)
        draw_progress(display, 0, 0, im);
}

/* the card's text, and its progress unless the skin draws it (a sound's
 * card at rest, SFS-T09) */
static void draw_text(struct screen *d, const struct viewport *base, int k,
                      int edge, const struct quaver_home_images *im,
                      bool progress)
{
    static char l1[128], l2[128], l3[128];
    bool song = card_lines(l1, l2, l3, sizeof(l1));
    unsigned fg = base->fg_pattern;
    int x = lerp(TEXT_X, TEXT_X_S, k), w = TEXT_R - x;
    if (sound_playing())    /* it doesn't scroll as the skin's would */
    {
        int tw = 0, font = quaver_loaded_font(FONT_TITLE);
        font_getstringsize(l1, &tw, NULL, font);
        if (tw > w)
            quaver_ellipsize(l1, sizeof(l1), w, font);
    }
    struct clip in = { CARD_X, CARD_Y, CARD_X + CARD_W, edge - EDGE_IN };
    /* line 3 and the progress (and "Pick something in") are wiped
     * up ahead of the card's edge, gone as it reaches its small size */
    struct clip wipe = in;
    wipe.y1 = MIN(in.y1, lerp(CARD_Y + CARD_H - EDGE_IN - 1, WIPE_END, k));

    text(d, base, &in, x, song ? TITLE_Y : lerp(TITLE_Y, TITLE_Y_ALONE, k),
         w, TITLE_H, quaver_loaded_font(FONT_TITLE), fg, l1);
    if (song)
        text(d, base, &in, x, lerp(L2_Y, L2_Y_S, k), w, L2_H,
             quaver_loaded_font(FONT_LINE2), col_mute, l2);
    else
        text(d, base, &wipe, x, L2_Y, w, L2_H,
             quaver_loaded_font(FONT_LINE2), col_mute, l2);
    text(d, base, &wipe, x, L3_Y, w, L3_H, quaver_loaded_font(FONT_LINE3),
         col_mute, l3);

    if (progress && im->segoff
        && clip_to(d, base, &wipe, PROG_X, PROG_Y, PROG_W, PROG_H))
        draw_progress(d, PROG_X - cvp.x, PROG_Y - cvp.y, im);
}

/* --- the whole layer ------------------------------------------------------ */

void quaver_home_draw(struct screen *display, struct viewport *vp,
                      const struct quaver_home_images *im)
{
    const struct quaver_home_scene *sc = quaver_home_scene();
    if (!sc || display->screen_type != SCREEN_MAIN)
        return;
    unsigned fg = vp->fg_pattern, bg = vp->bg_pattern;
    int k = MIN(MAX(sc->k, 0), K);
    int edge = CARD_Y + lerp(CARD_H, CARD_H_S, k);  /* the card's lower edge */
    struct clip screen = { 0, CARD_Y, LCD_WIDTH, LCD_HEIGHT };

    /* the card */
    const struct bitmap *border = sc->card_sel ? im->framesel : im->frame;
    if (border && clip_to(display, vp, &screen, CARD_X, CARD_Y, CARD_W,
                          edge - CARD_Y))
        display->nine_segment_bmp(border, 0, 0, CARD_W, edge - CARD_Y);
    struct clip in = { CARD_X, CARD_Y, CARD_X + CARD_W, edge - EDGE_IN };
    draw_art(display, vp, &in, im, lerp(ART, ART_S, k), bg);
    if (sc->frame)
        draw_text(display, vp, k, edge, im, true);
    else if (sound_playing())   /* SFS-T09: at rest; the skin draws the progress */
        draw_text(display, vp, k, edge, im, false);

    /* the rows, cut off at the card's edge; over those that have slid
     * under it, the fade (KM-T06: a row at rest isn't faded) */
    struct clip rows = { 0, edge, LCD_WIDTH, LCD_HEIGHT };
    int title_font = quaver_loaded_font(FONT_TITLE);
    for (int i = 0; i < sc->nrows; i++)
    {
        int top = sc->row[i].top, style = sc->row[i].style;
        const struct bitmap *b = style == QUAVER_HOME_ROW ? im->frame
                               : style == QUAVER_HOME_ROW_SEL ? im->framesel : NULL;
        if (b && clip_to(display, vp, &rows, ROW_X, top, ROW_W, ROW_H))
            display->nine_segment_bmp(b, ROW_X - cvp.x, top - cvp.y, ROW_W, ROW_H);
        int icon = sc->row[i].icon;
        if (icon > 0 && im->titles && im->titles_h > 0
            && clip_to(display, vp, &rows, ICON_X, top + ICON_DY, ICON, ICON))
            display->bmp_part(im->titles, 0, (icon - 1) * im->titles_h,
                              ICON_X - cvp.x, top + ICON_DY - cvp.y, ICON, ICON);
        text(display, vp, &rows, NAME_X, top + NAME_DY, NAME_W, TITLE_H,
             title_font, style == QUAVER_HOME_ROW_PLAIN_SEL ? col_acc : fg,
             sc->row[i].name);
        if (top < edge + ROW_GAP && im->fade)
        {
            struct clip under = { ROW_X, top, ROW_X + ROW_W, top + ROW_H };
            if (clip_to(display, vp, &rows, ROW_X, edge, ROW_W, FADE_H)
                && clip_to(display, vp, &under, cvp.x, cvp.y, cvp.width, cvp.height))
                display->bmp_part(im->fade, 0, 0, ROW_X - cvp.x, edge - cvp.y,
                                  ROW_W, FADE_H);
        }
    }

    display->set_viewport(vp);
    display->set_foreground(fg);
    display->set_background(bg);
    display->set_drawmode(DRMODE_SOLID);
}

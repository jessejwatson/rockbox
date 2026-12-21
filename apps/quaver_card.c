/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: the resume cards at the top of Music and Podcasts (B1-T58).
 *
 * Each page's list gets one more item, the first: the card. Line and Orbit
 * draw it from their skins (tools/quaver-line-lists.py,
 * tools/quaver-orbit-rings.py) with these tags:
 *   %Qc(offset)  the item at offset (as %LT) is the card
 *   %LT / %Qd    on the card: its title / its second line
 *   %Qa          the card has a cover
 *   %Qw          draws the cover (or, without one, a tile in the
 *                viewport's foreground colour), corners rounded
 *   %Qo          draws a rounded border in the foreground colour (Orbit)
 *   %Qp          draws the progress line across the viewport: the track
 *                in its background colour, the part played in its
 *                foreground colour (nothing without a length)
 * What to resume comes from B1-T57's quaver_resume_music_get() and
 * quaver_resume_podcast_get(); OK plays it with their _play().
 *
 * Covers follow the album art's paths and limits (as playback's
 * audio_load_albumart()): an image file next to the track (for an episode,
 * its show's cover.jpg) or the track's embedded JPEG, by the Album Art
 * setting, decoded at CARD_ART px into a static buffer and kept while the
 * card's track stays the same. The decoder's work buffer is allocated only
 * while nothing plays (an allocation while music plays shrinks the audio
 * buffer, which restarts playback, B1-T31). While something plays, a card
 * for the playing track takes its cover from playback's album art,
 * scaled down; any other card waits for the next time playback stops.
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
#include "string-extra.h"
#include "config.h"
#include "system.h"
#include "file.h"
#include "core_alloc.h"
#include "lcd.h"
#include "font.h"
#include "screen_access.h"
#include "viewport.h"
#include "audio.h"
#include "settings.h"
#include "metadata.h"
#include "playback.h"
#include "buffering.h"
#include "bmp.h"
#ifdef HAVE_JPEG
#include "jpeg_load.h"
#endif
#include "gui/list.h"
#include "root_menu.h"
#include "button.h"
#include "kernel.h"
#include "misc.h"
#include "quaver.h"
#include "quaver_shapes.h"

#define ART_R_X8    (5 * 8)     /* the cover's corner radius, 1/8 px */

struct card {
    bool valid;
    char title[MAX_PATH];
    char detail[MAX_PATH];
    char path[MAX_PATH];        /* the track or episode */
    char cover[MAX_PATH];       /* its image file, "" for embedded art */
    long pos, len;              /* ms; len 0: no progress line */
    /* the cover: art_w x art_h, centred on the tile */
    char art_key[MAX_PATH];     /* the track it was decoded for */
    bool art_tried;             /* decoded, or failed for good */
    int art_w, art_h;
    int art_px;                 /* art's size: art_px squared */
    fb_data *art;
};
static fb_data art_music[CARD_ART * CARD_ART],
               art_podcast[CARD_ART * CARD_ART],
               art_last[CARD_ART_LAST * CARD_ART_LAST];
static struct card cards[QUAVER_CARD_KINDS] = {
    [QUAVER_CARD_MUSIC]   = { .art = art_music,   .art_px = CARD_ART },
    [QUAVER_CARD_PODCAST] = { .art = art_podcast, .art_px = CARD_ART },
    [QUAVER_CARD_LAST]    = { .art = art_last,    .art_px = CARD_ART_LAST },
};

static struct card *card_of(int kind)
{
    return kind > QUAVER_CARD_NONE && kind < QUAVER_CARD_KINDS ? &cards[kind] : NULL;
}

/* --- what to resume (B1-T57) ------------------------------------------- */

static void fmt_left(char *buf, size_t size, long pos, long len)
{
    long left = len > pos ? (len - pos + 59999) / 60000 : 0; /* min, up */
    if (left >= 60)
        snprintf(buf, size, "%ldh %ldmin left", left / 60, left % 60);
    else
        snprintf(buf, size, "%ld min left", left);
}

/* B1-T57's resume state: a copy from RAM, cheap enough to read as the
 * card draws (the position moves while it plays) */
static bool fetch(int kind, struct card *c)
{
    if (kind == QUAVER_CARD_LAST)       /* Orbit's Home (B1-T74) */
    {
        const struct quaver_resume_info *i = quaver_resume_last();
        if (!i)
            return false;
        strmemccpy(c->path, i->path, sizeof(c->path));
        strmemccpy(c->cover, i->cover, sizeof(c->cover));
        strmemccpy(c->title, i->title, sizeof(c->title));
        if (i->artist[0] && i->album[0] && strcmp(i->artist, i->album))
            snprintf(c->detail, sizeof(c->detail), "%s \xc2\xb7 %s",
                     i->artist, i->album);
        else
            strmemccpy(c->detail, i->artist[0] ? i->artist : i->album,
                       sizeof(c->detail));
        c->pos = i->elapsed;
        c->len = i->length;
        return true;
    }
    static struct quaver_resume_info r;
    if (!(kind == QUAVER_CARD_MUSIC ? quaver_resume_music_get(&r)
                                    : quaver_resume_podcast_get(&r)))
        return false;
    strmemccpy(c->path, r.path, sizeof(c->path));
    strmemccpy(c->cover, r.cover, sizeof(c->cover));
    strmemccpy(c->title, r.title, sizeof(c->title));
    c->pos = r.played ? 0 : (long)r.elapsed;
    c->len = r.length;
    if (kind == QUAVER_CARD_MUSIC || r.length == 0)
        strmemccpy(c->detail, r.label, sizeof(c->detail));
    else
    {
        /* the show and the time left */
        char left[32];
        fmt_left(left, sizeof(left), c->pos, c->len);
        snprintf(c->detail, sizeof(c->detail), "%s \xc2\xb7 %s", r.label, left);
    }
    return true;
}

/* --- the cover ---------------------------------------------------------- */

static bool decode_no_memory;   /* the last decode() couldn't allocate */

/* the decoder's buffer: struct bitmap, the pixels, the JPEG overhead */
static int decode(int fd, struct card *c, const struct mp3_albumart *aa,
                  bool bmp_file)
{
#ifdef HAVE_JPEG
    size_t size = sizeof(struct bitmap) + c->art_px * c->art_px * sizeof(fb_data)
                  + JPEG_DECODE_OVERHEAD + 64;
#else
    size_t size = sizeof(struct bitmap) + c->art_px * c->art_px * sizeof(fb_data)
                  + 64;
#endif
    if (audio_status())        /* never while something plays (B1-T31) */
        return -1;
    int h = core_alloc(size);
    decode_no_memory = h <= 0;
    if (h <= 0)
        return -1;
    char *buf = core_get_data_pinned(h);
    struct bitmap *bm = (struct bitmap *)ALIGN_UP((uintptr_t)buf, sizeof(long));
    bm->width = c->art_px;
    bm->height = c->art_px;
    bm->data = (unsigned char *)(bm + 1);
#if (LCD_DEPTH > 1)
    bm->maskdata = NULL;
#endif
    int max = size - ((char *)bm->data - buf);
    const int format = FORMAT_NATIVE | FORMAT_DITHER |
                       FORMAT_RESIZE | FORMAT_KEEP_ASPECT;
    int rc;
    (void)aa;
#ifdef HAVE_JPEG
    if (aa)
    {
        lseek(fd, aa->pos, SEEK_SET);
        rc = clip_jpeg_fd(fd, aa->type, aa->size, bm, max, format, NULL);
    }
    else if (!bmp_file)
        rc = read_jpeg_fd(fd, bm, max, format, NULL);
    else
#endif
        rc = read_bmp_fd(fd, bm, max, format, NULL);
    (void)bmp_file;
    if (rc > 0 && bm->width > 0 && bm->height > 0
        && bm->width <= c->art_px && bm->height <= c->art_px)
    {
        c->art_w = bm->width;
        c->art_h = bm->height;
        memcpy(c->art, bm->data, c->art_w * c->art_h * sizeof(fb_data));
    }
    else
        rc = -1;
    core_put_data_pinned(buf);
    core_free(h);
    return rc;
}

static bool decode_file(struct card *c, const char *image)
{
    int fd = open(image, O_RDONLY);
    if (fd < 0)
        return false;
    size_t n = strlen(image);
    bool bmp = n > 4 && !strcasecmp(image + n - 4, ".bmp");
    int rc = decode(fd, c, NULL, bmp);
    close(fd);
    return rc > 0;
}

static bool decode_embedded(struct card *c, const struct mp3entry *id3)
{
    if (!id3->has_embedded_albumart
        || (id3->albumart.type & AA_CLEAR_FLAGS_MASK) != AA_TYPE_JPG)
        return false;
    int fd = open(id3->path, O_RDONLY);
    if (fd < 0)
        return false;
    int rc = decode(fd, c, &id3->albumart, false);
    close(fd);
    return rc > 0;
}

/* As audio_load_albumart(): the image file next to it (B1-T57 found it as
 * stock's album art search does; for an episode, its show's cover.jpg) and
 * the embedded art, in the order the Album Art setting prefers */
static bool load_art_file(struct card *c)
{
    static struct mp3entry id3;

    if (global_settings.album_art == AA_OFF)
        return false;
    bool file_first = global_settings.album_art == AA_PREFER_IMAGE_FILE;
    if (file_first && c->cover[0] && decode_file(c, c->cover))
        return true;
    int fd = open(c->path, O_RDONLY);
    if (fd >= 0)
    {
        bool ok = get_metadata(&id3, fd, c->path);
        close(fd);
        if (ok && decode_embedded(c, &id3))
            return true;
    }
    return !file_first && c->cover[0] && decode_file(c, c->cover);
}

/* src averaged down to fit px x px, into dst */
static bool fit_art(const struct bitmap *src_bm, int px, fb_data *dst,
                    int *w, int *h)
{
    int sw = src_bm->width, sh = src_bm->height;
    int s = MAX(sw, sh);
    int dw = (sw * px + s / 2) / s, dh = (sh * px + s / 2) / s;
    if (dw < 1 || dh < 1)
        return false;
    const fb_data *src = (const fb_data *)src_bm->data;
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
                    unsigned p = FB_UNPACK_SCALAR_LCD(src[yy * sw + xx]);
                    r += RGB_UNPACK_RED(p);
                    g += RGB_UNPACK_GREEN(p);
                    b += RGB_UNPACK_BLUE(p);
                    n++;
                }
            dst[y * dw + x] = FB_SCALARPACK(LCD_RGBPACK(r / n, g / n, b / n));
        }
    }
    *w = dw;
    *h = dh;
    return true;
}

/* The playing track's: playback's album art (decoded already, at a skin's
 * size), averaged down to fit the card's. No allocation. */
static bool copy_playing_art(struct card *c)
{
#ifdef HAVE_ALBUMART
    struct bitmap *best = NULL;
    for (int slot = 0; slot < 4; slot++)
    {
        int hid = playback_current_aa_hid(slot);
        struct bitmap *bm;
        if (hid < 0 || bufgetdata(hid, 0, (void **)&bm) <= 0 || !bm
            || bm->width <= 0 || bm->height <= 0)
            continue;
        /* the card's own size as it is, else the largest */
        if (!best || (best->width != c->art_px &&
                      (bm->width == c->art_px || bm->width > best->width)))
            best = bm;
    }
    return best && fit_art(best, c->art_px, c->art, &c->art_w, &c->art_h);
#else
    (void)c;
    return false;
#endif
}

static void load_art(struct card *c)
{
    if (c->art_tried && !strcmp(c->art_key, c->path))
        return;
    if (strcmp(c->art_key, c->path))
        c->art_w = c->art_h = 0;
    strmemccpy(c->art_key, c->path, sizeof(c->art_key));
    if (!audio_status())
    {
        c->art_tried = true;
        if (!load_art_file(c))
            c->art_w = c->art_h = 0;
        return;
    }
    /* something plays: only the playing track's cover, from playback */
    const struct mp3entry *id3 = audio_current_track();
    c->art_tried = false;               /* try the file when it stops */
    if (id3 && !strcmp(id3->path, c->path) && copy_playing_art(c))
        c->art_tried = true;
}

/* --- Home's cover while nothing plays (B1-T74) --------------------------- */

struct bitmap *quaver_card_last_art(void)
{
    static struct bitmap bm;
    const struct card *c = &cards[QUAVER_CARD_LAST];
    const struct quaver_resume_info *i = quaver_resume_last();
    if (!i || c->art_w <= 0 || strcmp(c->art_key, i->path)
        || global_settings.album_art == AA_OFF)
        return NULL;
    memset(&bm, 0, sizeof(bm));
    bm.width = c->art_w;
    bm.height = c->art_h;
    bm.data = (unsigned char *)c->art;
    return &bm;
}

void quaver_card_last_forget(void)
{
    cards[QUAVER_CARD_LAST].art_key[0] = '\0';
}

static void last_art_for(struct card *c, const char *path)
{
    if (!strcmp(c->art_key, path))
        return;
    strmemccpy(c->art_key, path, sizeof(c->art_key));
    c->art_w = c->art_h = 0;
    c->art_tried = false;
}

/* After the action update has pushed the screen (the status bar's handler
 * is registered first): the first Home after power on doesn't wait for the
 * cover. */
void quaver_card_last_tick(void)
{
    static unsigned int shown;
    static bool was_stopped;
    static long next_try;
    struct card *c = &cards[QUAVER_CARD_LAST];

    if (audio_status())
    {
        /* kept as it plays, so it's there at once when playback stops */
        const struct mp3entry *id3 = audio_current_track();
        was_stopped = false;
        if (!id3 || !id3->path[0])
            return;
        last_art_for(c, id3->path);
        if (!c->art_tried && copy_playing_art(c))
            c->art_tried = true;
        return;
    }
    if (get_current_activity() != ACTIVITY_MAINMENU)
        return;
#ifdef HAVE_LCD_ENABLE
    /* the status bar, the card's text, isn't drawn while the screen is off */
    if (!lcd_active())
        return;
#endif
    const struct quaver_resume_info *i = quaver_resume_last();
    bool redraw = !was_stopped || shown != quaver_resume_last_serial();
    was_stopped = true;
    shown = quaver_resume_last_serial();
    if (i)
    {
        last_art_for(c, i->path);
        if (!c->art_tried && !quaver_is_sound(i->path) &&
            !TIME_BEFORE(current_tick, next_try))
        {
            strmemccpy(c->path, i->path, sizeof(c->path));
            strmemccpy(c->cover, i->cover, sizeof(c->cover));
            decode_no_memory = false;
            if (load_art_file(c))
                redraw = true;
            else
                c->art_w = c->art_h = 0;
            /* a database commit holds the memory: again later */
            c->art_tried = !decode_no_memory;
            next_try = decode_no_memory ? current_tick + HZ : current_tick;
        }
    }
    if (redraw)
        button_queue_post(BUTTON_REDRAW, 0);
}

/* --- the API ------------------------------------------------------------ */

bool quaver_card_load(int kind)
{
    struct card *c = card_of(kind);
    if (!c)
        return false;
    c->valid = fetch(kind, c);
    /* KM-T02: Kids Mode's Podcasts resumes an allowed show's episode only
     * (its Music has no card) */
    if (c->valid && quaver_kids_active() && !quaver_kids_allows_track(c->path))
        c->valid = false;
    if (c->valid)
        load_art(c);
    return c->valid;
}

bool quaver_card_valid(int kind)
{
    struct card *c = card_of(kind);
    return c && c->valid;
}

const char *quaver_card_title(int kind)
{
    struct card *c = card_of(kind);
    return c && c->valid ? c->title : "";
}

int quaver_card_play(int kind)
{
    return kind == QUAVER_CARD_MUSIC ? quaver_resume_music_play()
                                     : quaver_resume_podcast_play();
}

/* The card as it is now: its second line and position follow the resume
 * state (B1-T57 keeps the position live while it plays), read again as the
 * list draws it: a copy from RAM. Another file than the card's keeps the
 * card as it is until the page opens again (its title and cover are the
 * list's). */
static struct card *card_now(const struct gui_synclist *l)
{
    static struct card now;     /* the text fields only */
    int kind = quaver_card_kind(l);
    struct card *c = card_of(kind);
    if (c && c->valid && fetch(kind, &now) && !strcmp(now.path, c->path))
    {
        strmemccpy(c->detail, now.detail, sizeof(c->detail));
        c->pos = now.pos;
        c->len = now.len;
    }
    return c;
}

/* the card of the list the skin draws (apps/gui/bitmap/list-skinned.c) */
int quaver_card_kind(const struct gui_synclist *l)
{
    if (!l)
        return QUAVER_CARD_NONE;
#ifdef HAVE_TAGCACHE
    if (quaver_tree_card(l))
        return QUAVER_CARD_MUSIC;
#endif
    if (quaver_podcasts_card(l))
        return QUAVER_CARD_PODCAST;
    /* B1-T74: Orbit's Home draws Player as a card while nothing plays and
     * there's something to resume (Line's is apps/quaver_home.c) */
    if (global_settings.quaver_theme == QUAVER_THEME_ORBIT && quaver_home_list(l))
    {
        struct card *c = &cards[QUAVER_CARD_LAST];
        c->valid = fetch(QUAVER_CARD_LAST, c);
        if (c->valid)
            return QUAVER_CARD_LAST;
    }
    return QUAVER_CARD_NONE;
}

bool quaver_card_at(const struct gui_synclist *l, int item)
{
    return item == 0 && quaver_card_kind(l) != QUAVER_CARD_NONE;
}

const char *quaver_card_detail(const struct gui_synclist *l, int item)
{
    struct card *c = item == 0 ? card_now(l) : NULL;
    return c && c->valid && c->detail[0] ? c->detail : NULL;
}

bool quaver_card_has_cover(const struct gui_synclist *l)
{
    int kind = quaver_card_kind(l);
    struct card *c = card_of(kind);
    if (kind == QUAVER_CARD_LAST)
        return quaver_card_last_art() != NULL;
    return c && c->valid && c->art_w > 0;
}

/* --- drawing (%Qw, %Qo, %Qp) ------------------------------------------- */

/* lcd-color-common.c (not in a header): 4-bit alpha, 0 opaque, 15 clear */
extern void lcd_alpha_bitmap_part(const unsigned char *src, int src_x,
                                  int src_y, int stride, int x, int y,
                                  int width, int height);

/* inside the rounded rectangle 0,0 - w,h (1/8 px), corner radius r */
static bool in_rrect(int x, int y, int w, int h, int r)
{
    if (x < 0 || y < 0 || x > w || y > h)
        return false;
    int cx = x < r ? r : x > w - r ? w - r : x;
    int cy = y < r ? r : y > h - r ? h - r : y;
    long dx = x - cx, dy = y - cy;
    return dx * dx + dy * dy <= (long)r * r;
}

/* Fills, in colour over what's there, the part of the viewport's w x h
 * box (whole px) that is outside the rounded rectangle inset by `in` px
 * (outside=true), or the ring between it and the box's own rounded edge.
 * Only the corners and, for a ring, the edges, need it. */
enum { FILL_OUTSIDE, FILL_RING };
static void fill_corners(struct screen *display, unsigned colour, int mode,
                         int ox, int oy, int w, int h, int r_x8, int ring)
{
    static unsigned char alpha[(16 * 16 + 1) / 2];
    int bw = w, bh = h;
    int span = MIN((r_x8 + 7) / 8 + 1, 16);  /* the corner squares, px */
    if (display->screen_type != SCREEN_MAIN)
        return;
    lcd_set_foreground(colour);
    lcd_set_drawmode(DRMODE_FG);
    /* the four corners, each span x span */
    for (int k = 0; k < 4; k++)
    {
        int bx = (k & 1) ? bw - span : 0, by = (k & 2) ? bh - span : 0;
        for (int j = 0; j < span; j++)
            for (int i = 0; i < span; i++)
            {
                int cover = 0;
                for (int sy = 0; sy < 4; sy++)
                    for (int sx = 0; sx < 4; sx++)
                    {
                        int x = (bx + i) * 8 + sx * 2 + 1;
                        int y = (by + j) * 8 + sy * 2 + 1;
                        bool outer = in_rrect(x, y, bw * 8, bh * 8, r_x8);
                        if (mode == FILL_OUTSIDE)
                            cover += !outer;
                        else
                            cover += outer && !in_rrect(x - ring * 8, y - ring * 8,
                                        (bw - 2 * ring) * 8, (bh - 2 * ring) * 8,
                                        MAX(r_x8 - ring * 8, 0));
                    }
                int a = 15 - (cover * 15 + 8) / 16;
                int idx = j * span + i;
                if (idx & 1)
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0x0f) | (a << 4);
                else
                    alpha[idx >> 1] = (alpha[idx >> 1] & 0xf0) | a;
            }
        lcd_alpha_bitmap_part(alpha, 0, 0, span, ox + bx, oy + by, span, span);
    }
    if (mode == FILL_RING)              /* the straight edges */
    {
        lcd_set_drawmode(DRMODE_SOLID);
        lcd_fillrect(ox + span, oy, bw - 2 * span, ring);
        lcd_fillrect(ox + span, oy + bh - ring, bw - 2 * span, ring);
        lcd_fillrect(ox, oy + span, ring, bh - 2 * span);
        lcd_fillrect(ox + bw - ring, oy + span, ring, bh - 2 * span);
    }
    lcd_set_drawmode(DRMODE_SOLID);
}

void quaver_round_corners(struct screen *display, unsigned colour,
                          int x, int y, int w, int h, int r_x8)
{
    unsigned fg = display->get_foreground();
    r_x8 = MIN(r_x8, MIN(w, h) * 4);     /* at most half the short side */
    fill_corners(display, colour, FILL_OUTSIDE, x, y, w, h,
                 MIN(r_x8, QUAVER_CORNER_R_MAX * 8), 0);
    display->set_foreground(fg);
}

/* --- a sound's tile (SFS-T08) ------------------------------------------ */

/* The waveform: five bars with round ends, centred, in proportion to the
 * tile so it reads the same at 78 px (Now Playing, Home's card) and at
 * 40 px (the small card): heights and pitch in % of the tile */
#define WAVE_BARS   5
#define WAVE_PITCH  14      /* bar to bar */
#define WAVE_W      9       /* a bar's width */
static const unsigned char wave_h[WAVE_BARS] = { 24, 48, 70, 48, 24 };

void quaver_sound_tile(unsigned bg, int x, int y, int s, int r_x8)
{
    struct quaver_look l;
    if (s <= 0)
        return;
    quaver_get_look(&l);
    unsigned fg = lcd_get_foreground();
    /* the tile on the page, as noart.bmp: its corners blend into bg */
    lcd_set_drawmode(DRMODE_SOLID);
    lcd_set_foreground(bg);
    lcd_fillrect(x, y, s, s);
    struct quaver_shape tile = {
        SH_RRECT, x * SUB, y * SUB, (x + s) * SUB, (y + s) * SUB,
        MIN(r_x8, s * SUB / 2)
    };
    quaver_fill_shape(&tile, l.acc, x, y, s, s);
    /* the bars, each a segment from top to bottom (r its half width) */
    int r = MAX(s * SUB * WAVE_W / 200, SUB);       /* at least 1 px */
    int cy = y * SUB + s * SUB / 2;
    for (int i = 0; i < WAVE_BARS; i++)
    {
        int cx = x * SUB + s * SUB / 2
               + (2 * i - (WAVE_BARS - 1)) * s * SUB * WAVE_PITCH / 200;
        int half = MAX(s * SUB * wave_h[i] / 200 - r, 0);
        struct quaver_shape bar = { SH_SEG, cx, cy - half, cx, cy + half, r };
        int bx = (cx - r) / SUB, by = (cy - half - r) / SUB;
        quaver_fill_shape(&bar, l.ink, bx, by,
                          (cx + r + SUB - 1) / SUB - bx,
                          (cy + half + r + SUB - 1) / SUB - by);
    }
    lcd_set_foreground(fg);
}

/* B1-T66: %Qu, the viewport whose album art to round, and the radius.
 * SFS-T08: whether art was drawn there, else a sound's tile */
static const struct viewport *round_vp;
static int round_r;
static bool round_art;

void quaver_art_round_mark(const struct viewport *vp, int radius)
{
    round_vp = vp;
    round_r = radius;
    round_art = false;
}

void quaver_art_round_draw(struct screen *display, struct viewport *vp,
                           int x, int y, int w, int h)
{
    if (!vp || vp != round_vp || round_r <= 0 || w <= 0 || h <= 0)
        return;
    round_art = true;
    /* on a surface card (%Vb isn't the page colour, %Vf): round the card,
     * the whole box; on the page: round the art itself */
    if (vp->bg_pattern != vp->fg_pattern)
        x = 0, y = 0, w = vp->width, h = vp->height;
    quaver_round_corners(display, vp->fg_pattern, x, y, w, h, round_r * 8);
}

/* SFS-T09: a sound's title beside its tile on Line's Now Playing, where
 * the skin's title is (the line after the art, 12 px right of it, to 16 px
 * from the screen's edge, in its font and the text colour): the name as
 * Sounds shows it, which the skin can't make from a file name. Its line
 * there is empty for a sound, and drawn before this. */
#define NP_TITLE_GAP    12
#define NP_TITLE_MARGIN 16
#define NP_TITLE_FONT   FONT_DIR "/23-Inter-SemiBold.fnt"
static void sound_title(const struct viewport *vp, const char *path)
{
    static struct viewport full;
    static char name[MAX_PATH];
    struct quaver_look l;
    int x = vp->x + vp->width + NP_TITLE_GAP, y = vp->y;
    int w = LCD_WIDTH - NP_TITLE_MARGIN - x;
    int font = quaver_loaded_font(NP_TITLE_FONT);
    const char *file = strrchr(path, '/');
    if (w <= 0)
        return;
    quaver_get_look(&l);
    const struct quaver_mix *mix = quaver_mix_current();    /* SM-T03 */
    if (mix)
        strmemccpy(name, mix->name, sizeof(name));
    else
        quaver_sound_name(file ? file + 1 : path, name, sizeof(name));
    int tw = 0;
    font_getstringsize(name, &tw, NULL, font);
    if (tw > w)
        quaver_ellipsize(name, sizeof(name), w, font);
    viewport_set_fullscreen(&full, SCREEN_MAIN);
    struct viewport *last = lcd_set_viewport(&full);
    unsigned fg = lcd_get_foreground();
    /* on the page, as each pass draws it again */
    lcd_set_drawmode(DRMODE_SOLID);
    lcd_set_foreground(vp->fg_pattern);
    lcd_fillrect(x, y, w, font_get(font)->height);
    lcd_setfont(font);
    lcd_set_foreground(l.fg);
    lcd_set_drawmode(DRMODE_FG);
    lcd_putsxy(x, y, name);
    lcd_set_drawmode(DRMODE_SOLID);
    lcd_set_foreground(fg);
    lcd_set_viewport(last);
}

void quaver_art_round_done(const struct viewport *vp)
{
    if (vp != round_vp)
        return;
    /* SFS-T08: a viewport on the page (%Vb is %Vf: not an art card, whose
     * art may just not be redrawn this time) with no art drawn in it,
     * while a sound plays: the sound's tile, over the whole viewport (the
     * current one: wps_display_images() draws in it) */
    const struct mp3entry *id3 = audio_status() ? audio_current_track() : NULL;
    if (!round_art && vp->bg_pattern == vp->fg_pattern
        && id3 && quaver_is_sound(id3->path) && lcd_current_viewport == vp)
    {
        quaver_sound_tile(vp->fg_pattern, 0, 0, MIN(vp->width, vp->height),
                          round_r * SUB);
        sound_title(vp, id3->path);
    }
    round_vp = NULL;
}

void quaver_card_draw(int what, const struct gui_synclist *l,
                      struct screen *display, struct viewport *vp)
{
    struct card *c = what == QUAVER_CARD_DRAW_PROGRESS ? card_now(l)
                                                       : card_of(quaver_card_kind(l));
    if (!c || !c->valid || display->screen_type != SCREEN_MAIN)
        return;
    unsigned fg = vp->fg_pattern, bg = vp->bg_pattern;
    int w = vp->width, h = vp->height;
    switch (what)
    {
        case QUAVER_CARD_DRAW_COVER:
        {
            int s = MIN(MIN(w, h), CARD_ART);
            const fb_data *art = c->art;
            int aw = c->art_w, ah = c->art_h;
            if (c == &cards[QUAVER_CARD_LAST])  /* Line's size: made smaller */
            {
                static fb_data small[CARD_ART * CARD_ART];
                const struct bitmap *bm = quaver_card_last_art();
                art = small;
                if (!bm || !fit_art(bm, CARD_ART, small, &aw, &ah))
                    aw = ah = 0;
            }
            if (aw > 0 && aw >= s - 1 && ah >= s - 1)
            {
                /* a square cover fills the tile */
                display->bitmap_part(art, (aw - s) / 2, (ah - s) / 2,
                                     STRIDE(SCREEN_MAIN, aw, ah), 0, 0, s, s);
            }
            else
            {
                display->set_foreground(fg);
                display->fillrect(0, 0, s, s);
                if (aw > 0)
                    display->bitmap_part(art, 0, 0, STRIDE(SCREEN_MAIN, aw, ah),
                                         (s - aw) / 2, (s - ah) / 2, aw, ah);
            }
            fill_corners(display, bg, FILL_OUTSIDE, 0, 0, s, s, ART_R_X8, 0);
            display->set_foreground(fg);
            break;
        }
        case QUAVER_CARD_DRAW_BORDER:
            fill_corners(display, fg, FILL_RING, 0, 0, w, h, CARD_BORDER_R_X8,
                         CARD_BORDER_W);
            display->set_foreground(fg);
            break;
        case QUAVER_CARD_DRAW_PROGRESS:
            /* the track in the viewport's background colour, the part
             * played in its foreground colour */
            if (c->len > 0)
            {
                long pos = MIN(MAX(c->pos, 0), c->len);
                int fw = (int)((int64_t)w * pos / c->len);
                display->set_foreground(bg);
                display->fillrect(0, 0, w, h);
                display->set_foreground(fg);
                if (fw > 0)
                    display->fillrect(0, 0, fw, h);
            }
            break;
    }
}

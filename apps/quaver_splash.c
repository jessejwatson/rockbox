/* Quaver: Rockbox's messages restyled (B1-T79). splashf() and
 * splash_progress() (apps/gui/splash.c) hand every message over here; the
 * stock box is the fallback when this can't draw it.
 *
 * - A message with a time (splash(HZ, ...)) is information: a toast that
 *   slides up from the bottom, stays, and slides away in the caller's time,
 *   then puts back what was under it.
 * - The rest is a panel in the centre over the screen dimmed: a message
 *   with no time (work goes on), a progress bar, and a timed one that's an
 *   error or busy (is_panel()).
 *
 * Fonts are the theme's own, already loaded (no file access or allocation
 * while music plays, see apps/quaver_sleep.c); the UI font otherwise.
 * docs/quaver/DESIGN.md, "Messages".
 *
 * SPDX-License-Identifier: GPL-2.0-or-later */
#include "config.h"
#include <stdarg.h>
#include <stdio.h>
#include <string.h>
#include <ctype.h>
#include "string-extra.h"
#include "system.h"
#include "kernel.h"
#include "lcd.h"
#include "font.h"
#include "lang.h"
#include "usb.h"
#include "viewport.h"
#include "quaver.h"

#if LCD_DEPTH == 16 && NB_SCREENS == 1

#define BODY_FONT_LINE   FONT_DIR "/17-Inter.fnt"
#define BODY_FONT_ORBIT  FONT_DIR "/15-Inter.fnt"
#define TITLE_FONT_LINE  FONT_DIR "/23-Inter-SemiBold.fnt"
#define TITLE_FONT_ORBIT FONT_DIR "/23-InterDisplay-SemiBold.fnt"

#define RADIUS      12          /* as the cards */
#define PANEL_PAD   16
#define PANEL_MIN_W 160
#define PANEL_MAX_W (LCD_WIDTH - 2 * 20)
#define BAR_H       6
#define BAR_GAP     12
#define TOAST_MARGIN 12
#define TOAST_PAD_X 16
#define TOAST_PAD_Y 10
#define TOAST_DOT   6           /* the accent's dot before the text */
#define TOAST_LINES 2
#define TOAST_AREA  80          /* rows at the bottom a toast can cover */
#define SLIDE       (HZ * 15 / 100)
#define MAX_LINES   8

/* --- which is which ---------------------------------------------------- */

/* A timed message is a panel if it's an error or a warning, or asks the
 * user to do something, by these words in it (lower case; a word that's a
 * whole word when it starts with ' '), or busy: it ends with "..." or "…" */
static const char *const panel_words[] = {
    "error", " err", "fail", "invalid", "not found", "not supported",
    "unsupported", " oom", "memory", " full", "can't", "cannot", "couldn't",
    "could not", "unable", "denied", "corrupt", "warning", "not saved",
    "not on this player", "reboot",
};

static bool has_word(const char *low, const char *w)
{
    bool whole = w[0] == ' ';
    if (whole)
        w++;
    size_t n = strlen(w);
    for (const char *p = strstr(low, w); p; p = strstr(p + 1, w))
    {
        if (!whole)
            return true;
        bool start = p == low || !isalpha((unsigned char)p[-1]);
        bool end = !isalpha((unsigned char)p[n]);
        if (start && end)
            return true;
    }
    return false;
}

static bool is_panel(const char *text)
{
    char low[160];
    size_t n = strlcpy(low, text, sizeof(low));
    n = MIN(n, sizeof(low) - 1);
    for (size_t i = 0; i < n; i++)
        low[i] = tolower((unsigned char)low[i]);
    while (n > 0 && isspace((unsigned char)low[n - 1]))
        low[--n] = '\0';
    if ((n >= 3 && !strcmp(low + n - 3, "...")) ||
        (n >= 3 && !strcmp(low + n - 3, "\xe2\x80\xa6")))
        return true;
    for (size_t i = 0; i < ARRAYLEN(panel_words); i++)
        if (has_word(low, panel_words[i]))
            return true;
    return usb_inserted();
}

/* --- pixels -------------------------------------------------------------- */

static inline fb_data *px(int x, int y)
{
    return FBADDRBUF(lcd_current_viewport->buffer, x, y);
}

/* a over b, alpha in 16ths of a */
static fb_data blend(fb_data a, fb_data b, int alpha)
{
    if (alpha >= 16)
        return a;
    if (alpha <= 0)
        return b;
    unsigned ra = a >> 11, ga = (a >> 5) & 63, ba = a & 31;
    unsigned rb = b >> 11, gb = (b >> 5) & 63, bb = b & 31;
    unsigned r = (ra * alpha + rb * (16 - alpha)) >> 4;
    unsigned g = (ga * alpha + gb * (16 - alpha)) >> 4;
    unsigned bl = (ba * alpha + bb * (16 - alpha)) >> 4;
    return (r << 11) | (g << 5) | bl;
}

/* the screen behind a panel: 37.5 % of itself in Dark, half way to white
 * in Light */
static inline fb_data dim(fb_data p, bool dark)
{
    if (dark)
        return ((p >> 2) & 0x39e7) + ((p >> 3) & 0x18e3);
    fb_data w = ~p;
    return ~((w >> 1) & 0x7bef);
}

/* A rounded rectangle in colour, its corners anti-aliased over what's
 * there, only rows y0 <= y < y1 of it (the part on the screen) */
static void fill_rrect(int x, int y, int w, int h, int r, unsigned colour,
                       int y0, int y1)
{
    fb_data c = FB_SCALARPACK(colour);
    r = MIN(r, MIN(w, h) / 2);
    y0 = MAX(MAX(y0, y), 0);
    y1 = MIN(MIN(y1, y + h), LCD_HEIGHT);
    int x0 = MAX(x, 0), x1 = MIN(x + w, LCD_WIDTH);
    for (int row = y0; row < y1; row++)
    {
        fb_data *p = px(0, row);
        bool corner_row = row < y + r || row >= y + h - r;
        for (int col = x0; col < x1; col++)
        {
            if (!corner_row || (col >= x + r && col < x + w - r))
            {
                p[col] = c;
                continue;
            }
            /* 4 x 4 samples at the centres of the pixel's quarters, in
             * eighths of a pixel, against the corner's circle */
            int cover = 0;
            for (int sy = 0; sy < 4; sy++)
            {
                int qy = (row - y) * 8 + sy * 2 + 1;
                int dy = MAX(MAX(r * 8 - qy, qy - (h - r) * 8), 0);
                for (int sx = 0; sx < 4; sx++)
                {
                    int qx = (col - x) * 8 + sx * 2 + 1;
                    int dx = MAX(MAX(r * 8 - qx, qx - (w - r) * 8), 0);
                    cover += dx * dx + dy * dy <= r * r * 64;
                }
            }
            p[col] = blend(c, p[col], cover);
        }
    }
}

/* --- what's behind ------------------------------------------------------- */

/* A part of the screen kept to be put back: back is the screen as others
 * drew it, shown what this file last put there. A pixel that differs from
 * shown was drawn since by someone else, so it's new in back. */
struct layer {
    int y0, y1;             /* rows */
    fb_data *back, *shown;
    bool live;              /* back and shown are this screen's */
    int panel_x, panel_y, panel_w, panel_h; /* what's on it now */
};

static fb_data panel_back[LCD_WIDTH * LCD_HEIGHT];
static fb_data panel_shown[LCD_WIDTH * LCD_HEIGHT];
static fb_data toast_back[LCD_WIDTH * TOAST_AREA];
static fb_data toast_shown[LCD_WIDTH * TOAST_AREA];
static struct layer panel = { .back = panel_back, .shown = panel_shown };
static struct layer toast = { .back = toast_back, .shown = toast_shown };

/* takes in what was drawn since; returns how many of the pixels of the
 * box it showed (a panel's) are no longer as it left them */
static int layer_sync(struct layer *l, int y0, int y1)
{
    int moved = 0;
    if (!l->live || l->y0 != y0 || l->y1 != y1)
    {
        l->y0 = y0, l->y1 = y1, l->live = true;
        for (int y = y0; y < y1; y++)
            memcpy(&l->back[(y - y0) * LCD_WIDTH], px(0, y), LCD_WIDTH * sizeof(fb_data));
        l->panel_w = 0;
        return -1;
    }
    for (int y = y0; y < y1; y++)
    {
        fb_data *p = px(0, y), *b = &l->back[(y - y0) * LCD_WIDTH];
        fb_data *s = &l->shown[(y - y0) * LCD_WIDTH];
        bool in_y = y >= l->panel_y && y < l->panel_y + l->panel_h;
        for (int x = 0; x < LCD_WIDTH; x++)
            if (p[x] != s[x])
            {
                b[x] = p[x];
                moved += in_y && x >= l->panel_x && x < l->panel_x + l->panel_w;
            }
    }
    return moved;
}

/* puts back on the screen, dimmed or not */
static void layer_put(struct layer *l, bool dimmed, bool dark)
{
    for (int y = l->y0; y < l->y1; y++)
    {
        fb_data *p = px(0, y), *b = &l->back[(y - l->y0) * LCD_WIDTH];
        if (!dimmed)
            memcpy(p, b, LCD_WIDTH * sizeof(fb_data));
        else
            for (int x = 0; x < LCD_WIDTH; x++)
                p[x] = dim(b[x], dark);
    }
}

/* what's on the screen now is what this file put there */
static void layer_shown(struct layer *l)
{
    for (int y = l->y0; y < l->y1; y++)
        memcpy(&l->shown[(y - l->y0) * LCD_WIDTH], px(0, y), LCD_WIDTH * sizeof(fb_data));
}

/* --- text ---------------------------------------------------------------- */

struct text {
    char buf[512];
    const char *line[MAX_LINES];
    unsigned char len[MAX_LINES];
    char last[160];         /* the last line, cut with "…" */
    int n, w;               /* lines, the widest */
    int title;              /* the first line is in the title font */
    int body_font, title_font, lh, title_h;
};

static int font_of(const char *line_path, const char *orbit_path)
{
    int f = quaver_loaded_font(line_path);
    return f != FONT_UI ? f : quaver_loaded_font(orbit_path);
}

static int text_w(const char *s, size_t len, int font)
{
    return font_getstringnsize((const unsigned char *)s, len, NULL, NULL, font);
}

/* splash's escapes: \n and \t end a line, \f \r \v \b are spaces, \f
 * first resets the size (a panel's own, see below) */
static bool text_clean(struct text *t);

static bool text_prepare(struct text *t, const char *fmt, va_list ap)
{
    if (vsnprintf(t->buf, sizeof(t->buf), fmt, ap) <= 0)
        return false;
    return text_clean(t);
}

/* the escapes of t->buf, already written (by text_prepare, or a screen's
 * own text) */
static bool text_clean(struct text *t)
{
    bool reset = t->buf[0] == '\f';
    for (char *p = t->buf; *p; p++)
    {
        if (*p == '\t')
            *p = '\n';
        else if (*p == '\f' || *p == '\r' || *p == '\v' || *p == '\b')
            *p = ' ';
    }
    char *s = t->buf;
    while (*s == ' ' || *s == '\n')
        s++;
    memmove(t->buf, s, strlen(s) + 1);
    t->n = reset;   /* passed on in n until laid out */
    return t->buf[0] != '\0';
}

/* Lays the text out in width px, at most max lines; the last cut with "…" */
static void text_layout(struct text *t, int width, int max, bool titled)
{
    const char *s = t->buf;
    t->n = 0, t->w = 0, t->title = 0;
    t->body_font = font_of(BODY_FONT_LINE, BODY_FONT_ORBIT);
    t->title_font = font_of(TITLE_FONT_LINE, TITLE_FONT_ORBIT);
    t->lh = font_get(t->body_font)->height + 2;
    t->title_h = font_get(t->title_font)->height + 4;
    if (titled)     /* the first line in the title font if it fits */
    {
        const char *nl = strchr(s, '\n');
        size_t n = nl ? (size_t)(nl - s) : strlen(s);
        int w = text_w(s, n, t->title_font);
        if (n > 0 && w <= width && n < 255)
        {
            t->line[0] = s, t->len[0] = n, t->w = w;
            t->n = t->title = 1;
            s += n + (nl != NULL);
        }
    }
    while (*s && t->n < max)
    {
        size_t len;
        const char *next = quaver_wrap_line(s, width, t->body_font, &len);
        len = MIN(len, 255u);
        if (t->n == max - 1 && *next)  /* more than fits: cut the last */
        {
            strlcpy(t->last, s, sizeof(t->last));
            for (char *p = t->last; *p; p++)
                if (*p == '\n')
                    *p = ' ';
            quaver_ellipsize(t->last, sizeof(t->last), width, t->body_font);
            s = t->last, len = strlen(t->last), next = "";
        }
        t->line[t->n] = s, t->len[t->n] = len;
        t->w = MAX(t->w, text_w(s, len, t->body_font));
        t->n++;
        s = next;
    }
}

static int text_h(const struct text *t)
{
    return t->title * t->title_h + (t->n - t->title) * t->lh;
}

/* draws it in the viewport vp (on the screen), centred or from x */
static void text_draw(const struct text *t, struct viewport *vp, int x, int y,
                      bool centre, unsigned colour)
{
    char line[256];
    vp->fg_pattern = colour;
    vp->drawmode = DRMODE_FG;
    for (int i = 0; i < t->n; i++)
    {
        int f = i < t->title ? t->title_font : t->body_font;
        int w = text_w(t->line[i], t->len[i], f);
        memcpy(line, t->line[i], t->len[i]);
        line[t->len[i]] = '\0';
        vp->font = f;
        lcd_set_foreground(colour);
        lcd_set_drawmode(DRMODE_FG);
        lcd_putsxy(centre ? (vp->width - w) / 2 : x, y, line);
        y += i < t->title ? t->title_h : t->lh;
    }
}

/* --- the look ------------------------------------------------------------ */

struct colours {
    bool dark;
    unsigned text, surface, border, acc, track;
};

static unsigned mix(unsigned a, unsigned b, int pct) /* pct of a */
{
    int r = (RGB_UNPACK_RED(a) * pct + RGB_UNPACK_RED(b) * (100 - pct)) / 100;
    int g = (RGB_UNPACK_GREEN(a) * pct + RGB_UNPACK_GREEN(b) * (100 - pct)) / 100;
    int bl = (RGB_UNPACK_BLUE(a) * pct + RGB_UNPACK_BLUE(b) * (100 - pct)) / 100;
    return LCD_RGBPACK(r, g, bl);
}

static void get_colours(struct colours *c)
{
    struct quaver_look l;
    quaver_get_look(&l);
    c->dark = l.dark;
    c->text = l.fg;
    c->acc = l.acc;
    /* Light: whiter than the page, which the dimming has made paler */
    c->surface = l.dark ? mix(l.fg, l.bg, 9) : mix(LCD_RGBPACK(255, 255, 255), l.bg, 75);
    c->border = mix(l.fg, l.bg, l.dark ? 16 : 24);
    c->track = mix(l.fg, c->surface, 18);
}

/* a card: the border, then the surface inside it */
static void card(const struct colours *c, int x, int y, int w, int h,
                 int y0, int y1)
{
    fill_rrect(x, y, w, h, RADIUS, c->border, y0, y1);
    fill_rrect(x + 1, y + 1, w - 2, h - 2, RADIUS - 1, c->surface, y0, y1);
}

/* --- the panel ----------------------------------------------------------- */

/* What a panel has under its text, both optional. Kept apart from splash's
 * arguments so that other screens can draw the same panel (B1-T80, the
 * yes/no questions: a title, wrapped text and the two choices as footer). */
struct panel_parts {
    int current, total;     /* a progress bar in the accent when total > 0 */
    const char *footer;     /* one line under the text, in the accent */
};

static int panel_maxw, panel_maxh;  /* it doesn't shrink while it's up */

/* Draws the panel, centred under the status bar, over the screen dimmed.
 * The first line of t is its title (title font) if it fits. A panel drawn
 * again (a progress) only grows, unless the screen changed under it. */
static bool draw_panel(struct text *t, const struct panel_parts *p)
{
    struct viewport ui;
    viewport_set_defaults(&ui, SCREEN_MAIN);  /* under the status bar */
    int top = ui.y, area_h = ui.height;
    bool bar = p->total > 0;
    bool reset = t->n;

    struct colours c;
    get_colours(&c);
    int inner_max = PANEL_MAX_W - 2 * PANEL_PAD;
    int body_font = font_of(BODY_FONT_LINE, BODY_FONT_ORBIT);
    char footer[96];
    int foot_h = 0;
    if (p->footer && *p->footer)
    {
        strlcpy(footer, p->footer, sizeof(footer));
        if (text_w(footer, strlen(footer), body_font) > inner_max)
            quaver_ellipsize(footer, sizeof(footer), inner_max, body_font);
        foot_h = BAR_GAP + font_get(body_font)->height;
    }
    int under = (bar ? BAR_GAP + BAR_H : 0) + foot_h;
    int fit = area_h - 2 * PANEL_PAD - under;
    text_layout(t, inner_max, MAX_LINES, true);
    while (t->n > 1 && text_h(t) > fit)    /* the font is bigger than thought */
        text_layout(t, inner_max, t->n - 1, true);

    int moved = layer_sync(&panel, top, LCD_HEIGHT);
    if (moved != 0 || reset)    /* a new panel, or the screen changed under it */
        panel_maxw = panel_maxh = 0;
    int w = MAX(t->w + 2 * PANEL_PAD, PANEL_MIN_W);
    if (foot_h)
        w = MAX(w, text_w(footer, strlen(footer), body_font) + 2 * PANEL_PAD);
    int h = text_h(t) + 2 * PANEL_PAD + under;
    w = panel_maxw = MIN(MAX(w, panel_maxw), PANEL_MAX_W);
    h = panel_maxh = MIN(MAX(h, panel_maxh), area_h);
    int x = (LCD_WIDTH - w) / 2, y = top + (area_h - h) / 2;

    layer_put(&panel, true, c.dark);
    card(&c, x, y, w, h, 0, LCD_HEIGHT);

    struct viewport vp = ui;
    vp.x = x + PANEL_PAD, vp.y = y + PANEL_PAD;
    vp.width = w - 2 * PANEL_PAD, vp.height = h - 2 * PANEL_PAD;
    vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
    struct viewport *last = lcd_set_viewport_ex(&vp, 0);
    int ty = under ? 0 : (vp.height - text_h(t)) / 2;
    text_draw(t, &vp, 0, ty, true, c.text);
    if (foot_h)
    {
        int fw = text_w(footer, strlen(footer), body_font);
        vp.font = body_font;
        lcd_set_foreground(c.acc);
        lcd_set_drawmode(DRMODE_FG);
        lcd_putsxy((vp.width - fw) / 2, vp.height - font_get(body_font)->height, footer);
    }
    lcd_set_viewport_ex(last, 0);
    if (bar)
    {
        int bw = vp.width, by = vp.y + vp.height - BAR_H - foot_h;
        int fill = (int)((long long)bw * MAX(0, MIN(p->current, p->total)) / p->total);
        fill_rrect(vp.x, by, bw, BAR_H, BAR_H / 2, c.track, 0, LCD_HEIGHT);
        if (fill > 0)
            fill_rrect(vp.x, by, MAX(fill, BAR_H), BAR_H, BAR_H / 2, c.acc, 0, LCD_HEIGHT);
    }
    panel.panel_x = x, panel.panel_y = y, panel.panel_w = w, panel.panel_h = h;
    layer_shown(&panel);
    lcd_update_rect(0, top, LCD_WIDTH, LCD_HEIGHT - top);
    return true;
}

/* --- the toast ----------------------------------------------------------- */

struct toast_box { int x, y, w, h; };

static void draw_toast(const struct text *t, const struct colours *c,
                       const struct toast_box *b, int off)
{
    int y = b->y + off;
    layer_put(&toast, false, false);
    if (y < LCD_HEIGHT)
    {
        card(c, b->x, y, b->w, b->h, toast.y0, LCD_HEIGHT);
        struct viewport vp;
        viewport_set_defaults(&vp, SCREEN_MAIN);
        vp.x = b->x + TOAST_PAD_X, vp.y = y + TOAST_PAD_Y;
        vp.width = b->w - 2 * TOAST_PAD_X;
        vp.height = MIN(b->h - 2 * TOAST_PAD_Y, LCD_HEIGHT - vp.y);
        vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
        if (vp.height > 0)
        {
            struct viewport *last = lcd_set_viewport_ex(&vp, 0);
            text_draw(t, &vp, TOAST_DOT + 8, 0, false, c->text);
            lcd_set_viewport_ex(last, 0);
        }
        int dy = y + TOAST_PAD_Y + (t->lh - TOAST_DOT) / 2;
        fill_rrect(b->x + TOAST_PAD_X, dy, TOAST_DOT, TOAST_DOT, TOAST_DOT / 2,
                   c->acc, toast.y0, LCD_HEIGHT);
    }
    layer_shown(&toast);
    lcd_update_rect(0, toast.y0, LCD_WIDTH, LCD_HEIGHT - toast.y0);
}

static bool show_toast(struct text *t, int ticks)
{
    struct colours c;
    get_colours(&c);
    int inner = LCD_WIDTH - 2 * TOAST_MARGIN - 2 * TOAST_PAD_X - TOAST_DOT - 8;
    text_layout(t, inner, TOAST_LINES, false);
    struct toast_box b;
    b.w = t->w + 2 * TOAST_PAD_X + TOAST_DOT + 8;
    b.h = text_h(t) + 2 * TOAST_PAD_Y;
    if (b.h + TOAST_MARGIN > TOAST_AREA)
        return false;   /* a font this big: the stock box */
    b.x = (LCD_WIDTH - b.w) / 2;
    b.y = LCD_HEIGHT - TOAST_MARGIN - b.h;
    int full = b.h + TOAST_MARGIN;

    long start = current_tick;
    int slide = MIN(SLIDE, ticks / 4);
    int last_off = -1;
    toast.live = false; /* a fresh copy of what's under it */
    while (true)
    {
        long el = current_tick - start;
        if (el >= ticks)
            break;
        int off = 0;
        long wait = 1;
        if (slide > 0 && el < slide)            /* in: eases out */
        {
            int k = (slide - el) * 256 / slide;
            off = full * k * k / 256 * k / 65536;
        }
        else if (slide > 0 && el > ticks - slide) /* out: eases in */
        {
            int k = (el - (ticks - slide)) * 256 / slide;
            off = full * k * k / 256 * k / 65536;
        }
        else
            wait = MAX(1, ticks - slide - el);   /* stays */
        if (off != last_off)
        {
            layer_sync(&toast, b.y, LCD_HEIGHT);
            draw_toast(t, &c, &b, off);
            last_off = off;
        }
        sleep(wait);
    }
    layer_sync(&toast, b.y, LCD_HEIGHT);
    layer_put(&toast, false, false);
    lcd_update_rect(0, toast.y0, LCD_WIDTH, LCD_HEIGHT - toast.y0);
    toast.live = false;
    return true;
}

/* --- from splash.c ------------------------------------------------------- */

bool quaver_splash(int ticks, int current, int total, const char *fmt, va_list ap)
{
    static bool busy; /* another thread's message: the stock box */
    static struct text t;

#if defined(HAVE_LCD_ENABLE) || defined(HAVE_LCD_SLEEP)
    if (!lcd_active())
        return false;
#endif
    if (busy)
        return false;
    busy = true;
    bool done = false;
    if (text_prepare(&t, fmt, ap))
    {
        bool is_toast = total <= 0 && ticks > 0 && !is_panel(t.buf);
        /* As stock, a panel marks the screen's viewport dirty, so it's
         * drawn again once the work is done and nothing of the panel
         * stays; a progress only at its end. A toast puts back what was
         * under it itself: nothing to draw again, so no flash. */
        bool dirty = !is_toast && (total <= 0 || current >= total);
        struct viewport *last = lcd_set_viewport_ex(NULL, dirty ? VP_FLAG_VP_DIRTY : 0);
        if (is_toast)
            done = show_toast(&t, ticks);
        else
        {
            struct panel_parts parts = { current, total, NULL };
            done = draw_panel(&t, &parts);
            if (done && ticks > 0)
                sleep(ticks);
        }
        lcd_set_viewport_ex(last, 0);
    }
    busy = false;
    return done;
}

#else /* another screen: the stock box */

bool quaver_splash(int ticks, int current, int total, const char *fmt, va_list ap)
{
    (void)ticks, (void)current, (void)total, (void)fmt, (void)ap;
    return false;
}

#endif

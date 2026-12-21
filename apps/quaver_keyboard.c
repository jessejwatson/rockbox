/* Quaver (B1-T82): the ring keyboard, in place of Rockbox's grid keyboard
 * wherever text is typed (kbd_input() hands over to quaver_kbd_input(),
 * apps/recorder/keyboard.c, unless the caller brings its own layout).
 *
 * The characters sit round a circle in the Pomodoro and Sleep picker's
 * place under the status bar, Line's look (its accent whatever the theme):
 * space at 12 o'clock in every mode, the rest clockwise. The wheel moves
 * round the ring (clockwise forward: the selection moves over a page that
 * stays, as on Line's Home, B1-T38, so natural scrolling doesn't turn it
 * round); the selected character sits in an accent disc, and an accent arc
 * on the thin track outside points at it.
 *
 *   OK            types the selected character at the cursor
 *   hold OK       done: the text as it is (0)
 *   MENU          the next mode: abc, ABC, 123, #+=, abc again; the
 *                 selection stays at the same angle (space stays space).
 *                 In ABC after a capital was typed there, straight back
 *                 to abc, as a shift (B1-T87); with none typed, on to 123
 *   BACK          deletes the character before the cursor (held, it
 *                 repeats); with the text empty, a fresh press cancels
 *                 (-1, "Cancelled", as the stock keyboard's POWER)
 *   PREV/NEXT     moves the cursor left/right, repeating while held
 *                 (B1-T85: rewind and skip, as in a text field)
 *   VOL +/-       the volume, as everywhere else (adjust_volume(); held,
 *                 it repeats as in lists). The wheel alone moves round
 *                 the ring.
 *
 * An empty field starts in ABC for one letter, then abc (a name's first
 * capital); otherwise abc. The text shows in the middle, the mode above it,
 * "HOLD OK FOR DONE" under it. Too wide in Line's 23 px font, it's drawn in
 * the 17 px one; too wide for that too, the part round the cursor with "…"
 * where some is hidden. UTF-8 in and out: the ring types ASCII, a delete
 * or a cursor step takes a whole character, so others already in the text
 * stay as they were. Nothing typed makes it longer than buflen - 1 bytes.
 */

#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "action.h"
#include "button.h"
#include "lcd.h"
#include "font.h"
#include "viewport.h"
#include "settings.h"
#include "lang.h"
#include "misc.h"
#include "rbunicode.h"
#include "fixedpoint.h"
#include "splash.h"
#include "statusbar-skinned.h"
#include "quaver.h"
#include "bitmaps/quaver_usb_art.h"   /* Line's accents (look()) */

#define FONT_RING_LINE  FONT_DIR "/17-Inter.fnt"          /* Line .sbs */
#define FONT_TEXT_LINE  FONT_DIR "/23-Inter-SemiBold.fnt"
#define FONT_CAPS_LINE  FONT_DIR "/13-Inter-MediumCaps.fnt"

#define RING_MARGIN 3       /* px from the edges of the space it's in */
#define TRACK_T     2       /* the outer track's thickness, px */
#define ARC_T       4       /* the accent arc on it */
#define ARC_GAP     3       /* px left each side of the arc's slot */
#define DISC_R      12      /* the selected character's disc */
#define TRACK_GAP   4       /* px from the track to a disc */
#define INNER_PAD   6       /* px inside the characters to the middle's text */
#define LINE_GAP    4

enum { MODE_LOWER, MODE_UPPER, MODE_DIGITS, MODE_SYMBOLS, MODES };

/* index 0, 12 o'clock, is space in every mode */
static const char *const ring_chars[MODES] = {
    " abcdefghijklmnopqrstuvwxyz",
    " ABCDEFGHIJKLMNOPQRSTUVWXYZ",
    " 0123456789",
    /* what names, searches and passwords use; ASCII only */
    " .,-_'!?@#$%&*()+=/\\:;\"~[]{}<>^`|",
};
static const char *const mode_names[MODES] = { "abc", "ABC", "123", "#+=" };

static struct {
    struct quaver_look l;
    unsigned track;
    int ring, text, small, caps;    /* font ids, FONT_UI if not loaded */
    int top, w, h;                  /* the space under the status bar */
    int cx, cy;                     /* its middle, in the viewport */
    int r_track, r_chars;           /* radii, px */
    struct viewport vp;
} kb;

static struct {
    char *text;
    int buflen;
    int pos;            /* the cursor, in characters */
    int mode, sel;      /* the ring's mode and selected index */
    bool shift_once;    /* ABC for one letter (an empty field) */
    bool upper_typed;   /* a capital typed since ABC came (B1-T87) */
} ed;

static int font_line(const char *path)
{
    return quaver_loaded_font(path);
}

static int text_w(const char *s, size_t bytes, int font)
{
    int w = 0;
    font_getstringnsize((const unsigned char *)s, bytes, &w, NULL, font);
    return w;
}

static unsigned mix(unsigned a, unsigned b, int a255) /* a255/255 of a */
{
    int r = (RGB_UNPACK_RED(a) * a255 + RGB_UNPACK_RED(b) * (255 - a255)) / 255;
    int g = (RGB_UNPACK_GREEN(a) * a255 + RGB_UNPACK_GREEN(b) * (255 - a255)) / 255;
    int bl = (RGB_UNPACK_BLUE(a) * a255 + RGB_UNPACK_BLUE(b) * (255 - a255)) / 255;
    return LCD_RGBPACK(r, g, bl);
}

static uint32_t isqrt(uint32_t v)
{
    uint32_t r = 0, bit = 1u << 30;
    while (bit > v)
        bit >>= 2;
    while (bit)
    {
        if (v >= r + bit)
        {
            v -= r + bit;
            r = (r >> 1) + bit;
        }
        else
            r >>= 1;
        bit >>= 2;
    }
    return r;
}

/* Line's accent whatever the theme (as the Pomodoro screen's look()) */
static void look(void)
{
    quaver_get_look(&kb.l);
    if (kb.l.style != QUAVER_THEME_LINE)
        for (int a = 0; a < QUAVER_USB_ACCENTS; a++)
            if (quaver_usb_accent[QUAVER_THEME_ORBIT][kb.l.dark][a][0] == kb.l.acc)
            {
                kb.l.acc = quaver_usb_accent[QUAVER_THEME_LINE][kb.l.dark][a][0];
                kb.l.ink = quaver_usb_accent[QUAVER_THEME_LINE][kb.l.dark][a][1];
                break;
            }
    kb.track = QUAVER_LINE_DIVIDER(kb.l.dark);
}

static int count(void)
{
    return strlen(ring_chars[ed.mode]);
}

/* slot i's direction, clockwise from 12: sin, cos in Q14 */
static void slot_dir(int i, int n, int32_t *sn, int32_t *cs)
{
    long c, s = fp_sincos((unsigned long)((uint64_t)i * 0x100000000ULL / n), &c);
    *sn = s >> 17;
    *cs = c >> 17;
}

/* The track: a thin circle in the divider colour, the selected slot's part
 * of it thicker in the accent (Pomodoro's lit dash), anti-aliased from the
 * distance to each. Every pixel near it is set, so it redraws over itself. */
static void draw_track(int n)
{
    int32_t r8 = kb.r_track * 256;
    int ext = kb.r_track + ARC_T;
    int32_t ux, uy;
    slot_dir(ed.sel, n, &ux, &uy);
    /* half the slot less ARC_GAP px, as sin and cos */
    unsigned long half = (unsigned long)(0x80000000ULL / n) -
        (unsigned long)((uint64_t)ARC_GAP * 0x100000000ULL /
                        (2 * 314159ULL * kb.r_track / 100000));
    long hc, hs = fp_sincos(half, &hc);
    int32_t sinb = hs >> 17, cosb = hc >> 17;

    for (int y = MAX(kb.cy - ext, 0); y <= MIN(kb.cy + ext, kb.h - 1); y++)
    {
        int32_t dy = kb.cy * 256 + 128 - (y * 256 + 128);        /* up */
        for (int x = MAX(kb.cx - ext, 0); x <= MIN(kb.cx + ext, kb.w - 1); x++)
        {
            int32_t dx = x * 256 + 128 - kb.cx * 256;
            int32_t r = isqrt((uint32_t)(dx * dx) + (uint32_t)(dy * dy));
            int32_t dr = abs(r - r8);
            if (dr > ARC_T * 128 + 256)
                continue;
            /* the track */
            int a = MAX(0, MIN(255, TRACK_T * 128 + 128 - dr));
            unsigned c = mix(kb.track, kb.l.bg, a);
            /* the arc: inside the slot's angle, past neither end */
            int32_t along = (dx * ux + dy * uy) >> 14;
            if (along > 0)
            {
                int32_t perp = abs((dx * uy - dy * ux) >> 14);
                int32_t de = (perp * cosb - along * sinb) >> 14;  /* past the end */
                int32_t d = MAX(dr - ARC_T * 128, de);
                int aa = MAX(0, MIN(255, 128 - d));
                if (aa)
                    c = mix(kb.l.acc, c, aa);
            }
            lcd_set_foreground(c);
            lcd_drawpixel(x, y);
        }
    }
}

/* a filled circle, anti-aliased, centred on px, py (pixel centres) */
static void draw_disc(int px, int py, int rad, unsigned colour)
{
    for (int y = py - rad - 1; y <= py + rad + 1; y++)
        for (int x = px - rad - 1; x <= px + rad + 1; x++)
        {
            int32_t dx = (x - px) * 256, dy = (y - py) * 256;
            int32_t d = isqrt((uint32_t)(dx * dx) + (uint32_t)(dy * dy));
            int a = MAX(0, MIN(255, rad * 256 + 128 - d));
            if (!a)
                continue;
            lcd_set_foreground(mix(colour, kb.l.bg, a));
            lcd_drawpixel(x, y);
        }
}

/* space on the ring: a bracket open at the top, as on a phone's key */
static void draw_space(int px, int py, unsigned colour)
{
    lcd_set_foreground(colour);
    lcd_fillrect(px - 6, py + 2, 13, 2);
    lcd_fillrect(px - 6, py - 2, 2, 4);
    lcd_fillrect(px + 5, py - 2, 2, 4);
}

static void draw_ring(void)
{
    const char *chars = ring_chars[ed.mode];
    int n = count();
    struct font *pf = font_get(kb.ring);
    /* letters' middle: between the baseline and x-height-ish, from the
     * line box's top: ascent less about a third of it */
    int mid = pf->ascent - pf->ascent * 2 / 5;

    draw_track(n);
    for (int i = 0; i < n; i++)
    {
        int32_t sn, cs;
        slot_dir(i, n, &sn, &cs);
        int px = kb.cx + (int)((sn * kb.r_chars + (1 << 13)) >> 14);
        int py = kb.cy - (int)((cs * kb.r_chars + (1 << 13)) >> 14);
        bool on = i == ed.sel;
        if (on)
            draw_disc(px, py, DISC_R, kb.l.acc);
        unsigned colour = on ? kb.l.ink : kb.l.fg;
        if (chars[i] == ' ')
        {
            draw_space(px, py, colour);
            continue;
        }
        char ch[2] = { chars[i], '\0' };
        lcd_set_drawmode(DRMODE_FG);
        lcd_set_foreground(colour);
        kb.vp.font = kb.ring;
        lcd_putsxy(px - text_w(ch, 1, kb.ring) / 2, py - mid, ch);
        lcd_set_drawmode(DRMODE_SOLID);
    }
}

/* byte offset of character i */
static int byte_at(int i)
{
    return utf8seek((const unsigned char *)ed.text, i);
}

/* the text line, with the cursor, centred at baseline base, in max px */
static void draw_text(int base, int max)
{
    static const char ell[] = "\xe2\x80\xa6";       /* … */
    int len = utf8length((const unsigned char *)ed.text);
    int bytes = strlen(ed.text);
    int font = kb.text;
    int caret_w = 2, ew;
    int s = 0, e = len;

    if (text_w(ed.text, bytes, font) + caret_w + 1 > max)
    {
        font = kb.small;
        if (text_w(ed.text, bytes, font) + caret_w + 1 > max)
        {
            /* the part round the cursor: as much before it as fits, then
             * after it, "…" each side where some is hidden */
            ew = text_w(ell, sizeof(ell) - 1, font);
            int c = ed.pos;
            int room = max - caret_w - 1 - (c < len ? ew : 0);
            s = c;
            while (s > 0 && text_w(ed.text + byte_at(s - 1),
                                   byte_at(c) - byte_at(s - 1), font) +
                            ew <= room)
                s--;
            e = c;
            int left = s > 0 ? ew : 0;
            while (e < len)
            {
                int right = e + 1 < len ? ew : 0;
                if (left + text_w(ed.text + byte_at(s),
                                  byte_at(e + 1) - byte_at(s), font) +
                    caret_w + 1 + right > max)
                    break;
                e++;
            }
        }
    }

    /* before the cursor and after it, each with its "…" */
    char left[160], right[160];
    int b0 = byte_at(s), bc = byte_at(ed.pos), b1 = byte_at(e);
    size_t nl = 0, nr = 0;
    if (s > 0)
    {
        memcpy(left, ell, sizeof(ell) - 1);
        nl = sizeof(ell) - 1;
    }
    size_t part = MIN((size_t)(bc - b0), sizeof(left) - nl - 1);
    memcpy(left + nl, ed.text + b0, part);
    left[nl += part] = '\0';
    part = MIN((size_t)(b1 - bc), sizeof(right) - sizeof(ell));
    memcpy(right, ed.text + bc, part);
    nr = part;
    if (e < len)
    {
        memcpy(right + nr, ell, sizeof(ell) - 1);
        nr += sizeof(ell) - 1;
    }
    right[nr] = '\0';

    struct font *pf = font_get(font);
    int wl = text_w(left, nl, font), wr = text_w(right, nr, font);
    int x = kb.cx - (wl + 1 + caret_w + 1 + wr) / 2;
    lcd_set_drawmode(DRMODE_FG);
    lcd_set_foreground(kb.l.fg);
    kb.vp.font = font;
    if (nl)
        lcd_putsxy(x, base - pf->ascent, left);
    if (nr)
        lcd_putsxy(x + wl + 1 + caret_w + 1, base - pf->ascent, right);
    lcd_set_drawmode(DRMODE_SOLID);
    /* the caret, in the accent: the capitals' height, a touch below */
    lcd_set_foreground(kb.l.acc);
    int ch = pf->ascent - pf->ascent / 6;
    lcd_fillrect(x + wl + 1, base - ch, caret_w, ch + 2);
}

/* the middle: the mode, the text and the hint, centred as one */
static void draw_centre(void)
{
    struct font *pm = font_get(kb.ring), *pt = font_get(kb.text),
                *pc = font_get(kb.caps);
    int hgt = pm->height + LINE_GAP + pt->height + LINE_GAP + pc->height;
    int y = kb.cy - hgt / 2;
    int inner = kb.r_chars - DISC_R - INNER_PAD;

    /* the mode, in the accent */
    const char *name = mode_names[ed.mode];
    lcd_set_drawmode(DRMODE_FG);
    lcd_set_foreground(kb.l.acc);
    kb.vp.font = kb.ring;
    lcd_putsxy(kb.cx - text_w(name, strlen(name), kb.ring) / 2, y, name);
    y += pm->height + LINE_GAP;

    /* the text: as wide as the ring's inside allows at its farther edge */
    int dy = MAX(abs(y - kb.cy), abs(y + pt->height - kb.cy));
    int max = dy < inner ? 2 * (int)isqrt(inner * inner - dy * dy) : 0;
    draw_text(y + pt->ascent, max);
    y += pt->height + LINE_GAP;

    /* the hint, in capitals */
    const char *hint = str(LANG_QUAVER_KBD_HINT);
    char upper[48];
    size_t n;
    for (n = 0; hint[n] && n < sizeof(upper) - 1; n++)
        upper[n] = (hint[n] >= 'a' && hint[n] <= 'z') ? hint[n] - 'a' + 'A'
                                                       : hint[n];
    upper[n] = '\0';
    lcd_set_drawmode(DRMODE_FG);
    lcd_set_foreground(kb.l.muted);
    kb.vp.font = kb.caps;
    lcd_putsxy(kb.cx - text_w(upper, n, kb.caps) / 2, y, upper);
    lcd_set_drawmode(DRMODE_SOLID);
}

static void draw(void)
{
    lcd_set_viewport(&kb.vp);
    lcd_set_background(kb.l.bg);
    lcd_clear_viewport();
    draw_ring();
    draw_centre();
    lcd_update();
}

/* the status bar drawn into the frame buffer (it's off while the keyboard
 * shows; the full draw pushes it), as the Pomodoro screen's header_again() */
static void header_again(bool force)
{
    viewportmanager_theme_undo(SCREEN_MAIN, force);
    sb_skin_update(SCREEN_MAIN, true);
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);
}

static void set_mode(int mode)
{
    int n = count();
    ed.mode = mode;
    ed.upper_typed = false;
    /* the same angle in the new ring, so space stays space */
    int m = count();
    ed.sel = (ed.sel * m + n / 2) / n % m;
}

static void type_selected(void)
{
    char c = ring_chars[ed.mode][ed.sel];
    int len = strlen(ed.text);
    if (len + 1 >= ed.buflen)
        return;
    int at = byte_at(ed.pos);
    memmove(ed.text + at + 1, ed.text + at, len - at + 1);
    ed.text[at] = c;
    ed.pos++;
    if (ed.mode == MODE_UPPER && c != ' ')
    {
        ed.upper_typed = true;
        if (ed.shift_once)
        {
            ed.shift_once = false;
            set_mode(MODE_LOWER);
        }
    }
}

static void delete_before(void)
{
    if (ed.pos <= 0)
        return;
    int from = byte_at(ed.pos - 1), to = byte_at(ed.pos);
    memmove(ed.text + from, ed.text + to, strlen(ed.text + to) + 1);
    ed.pos--;
}

int quaver_kbd_input(char *text, int buflen)
{
    int ret = 0;
    bool done = false;
    struct viewport *last;

    if (!text || buflen <= 0)
        return -1;
    text[buflen - 1] = '\0';
    ed.text = text;
    ed.buflen = buflen;
    ed.pos = utf8length((const unsigned char *)text);
    ed.shift_once = !text[0];
    ed.mode = ed.shift_once ? MODE_UPPER : MODE_LOWER;
    ed.upper_typed = false;
    ed.sel = 1;

    look();
    kb.ring = font_line(FONT_RING_LINE);
    kb.text = font_line(FONT_TEXT_LINE);
    kb.small = kb.ring;
    kb.caps = font_line(FONT_CAPS_LINE);

    /* the status bar on, drawn, then off while the keyboard shows (its
     * updates would draw over it), whatever the caller had (PT-T15) */
    viewportmanager_theme_enable(SCREEN_MAIN, true, NULL);
    {
        struct viewport ui;
        viewport_set_defaults(&ui, SCREEN_MAIN);
        kb.top = ui.y;
    }
    sb_skin_update(SCREEN_MAIN, true);
    viewportmanager_theme_enable(SCREEN_MAIN, false, NULL);

    viewport_set_fullscreen(&kb.vp, SCREEN_MAIN);
    kb.vp.flags &= ~VP_FLAG_ALIGNMENT_MASK;
    kb.vp.y = kb.top;
    kb.vp.height = LCD_HEIGHT - kb.top;
    kb.w = kb.vp.width;
    kb.h = kb.vp.height;
    kb.cx = kb.w / 2;
    kb.cy = kb.h / 2;
    kb.r_track = kb.h / 2 - RING_MARGIN - ARC_T / 2;
    kb.r_chars = kb.r_track - ARC_T / 2 - TRACK_GAP - DISC_R;
    last = lcd_set_viewport(&kb.vp);

    while (!done)
    {
        draw();
        int action = get_action(CONTEXT_KEYBOARD, HZ);
        int n = count();
        switch (action)
        {
            case ACTION_KBD_RIGHT:          /* the wheel, clockwise */
                ed.sel = (ed.sel + 1) % n;
                break;
            case ACTION_KBD_LEFT:
                ed.sel = (ed.sel + n - 1) % n;
                break;
            case ACTION_KBD_SELECT:         /* OK */
                type_selected();
                break;
            case ACTION_KBD_DONE:           /* hold OK */
                action_wait_for_release();  /* not the caller's hold OK */
                ret = 0;
                done = true;
                break;
            case ACTION_KBD_PAGE_FLIP:      /* MENU */
                /* B1-T87: capitals typed, MENU is back to abc at once
                 * (like a shift); none yet, it goes on to 123 */
                if (ed.mode == MODE_UPPER && ed.upper_typed)
                    set_mode(MODE_LOWER);
                else
                    set_mode((ed.mode + 1) % MODES);
                ed.shift_once = false;
                break;
            case ACTION_KBD_BACKSPACE:      /* BACK, and held */
            {
                int button;
                get_action_statuscode(&button);
                if (ed.text[0])
                    delete_before();
                else if (!(button & BUTTON_REPEAT))
                {
                    /* the release isn't the caller's BACK */
                    action_wait_for_release();
                    ret = -1;
                    done = true;
                }
                break;
            }
            case ACTION_KBD_UP:             /* PREV (rewind), and held */
                if (ed.pos > 0)
                    ed.pos--;
                break;
            case ACTION_KBD_DOWN:           /* NEXT (skip), and held */
                if (ed.pos < (int)utf8length((const unsigned char *)ed.text))
                    ed.pos++;
                break;
            case ACTION_KBD_CURSOR_LEFT:    /* VOL+ (CONTEXT_KEYBOARD's name) */
                adjust_volume(1);
                break;
            case ACTION_KBD_CURSOR_RIGHT:   /* VOL- */
                adjust_volume(-1);
                break;
            case ACTION_KBD_ABORT:          /* POWER, as the stock one */
                ret = -1;
                done = true;
                break;
            case ACTION_REDRAW:             /* a screen over it closed */
                header_again(false);
                lcd_set_viewport(&kb.vp);
                break;
            case ACTION_NONE:
                break;
            default:
            {
                /* a volume button held: CONTEXT_KEYBOARD maps only the
                 * press, so its repeats come as ACTION_UNKNOWN */
                int button;
                get_action_statuscode(&button);
                if (action == ACTION_UNKNOWN &&
                    button == (BUTTON_VOL_UP | BUTTON_REPEAT))
                    adjust_volume(1);
                else if (action == ACTION_UNKNOWN &&
                         button == (BUTTON_VOL_DOWN | BUTTON_REPEAT))
                    adjust_volume(-1);
                else if (default_event_handler(action) == SYS_USB_CONNECTED)
                {
                    header_again(true);
                    lcd_set_viewport(&kb.vp);
                }
                break;
            }
        }
    }

    lcd_set_viewport(last);
    viewportmanager_theme_undo(SCREEN_MAIN, false);
    viewportmanager_theme_undo(SCREEN_MAIN, false);
    if (ret < 0)
        splash(HZ / 2, ID2P(LANG_CANCEL));
    return ret;
}

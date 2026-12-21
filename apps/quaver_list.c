/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Quaver: Line's lists (B1-T33).
 *
 * Jump buttons. With list wraparound off, a Line list has two buttons that
 * aren't items: Jump to top after the last item and Jump to bottom before
 * the first. Turning the wheel on past the last item, by more than a fast
 * spin carries over (QUAVER_JUMP_DETENTS detents after a pause), selects
 * Jump to top; OK on it selects the first item. Jump to bottom is the same
 * at the top. The list's selection stays on the end item meanwhile, so
 * callers and item counts don't change: apps/gui/list.c asks here before
 * it moves (quaver_list_wheel()) and before a caller sees OK
 * (quaver_list_action()). The skin shows the button with %Qj.
 *
 * Line's Home (B1-T51): the Now Playing card, Music and Podcasts fill the
 * page, and the hidden part is under them: Daily Briefing when there is
 * one (DB-T14), Pomodoro (PT-T02), Sounds when there are some (SFS-T01),
 * Kids Mode and Settings; Leave Kids Mode alone while Kids
 * Mode is on (KM-T02, whose Home may lack Music or Podcasts). The
 * selection stops at the page's last row, like at a list's last item; the
 * wheel's extra travel there (as for Jump to top) opens the hidden part:
 * the card shrinks to half its height (KM-T07: its art and title stay) as
 * the rows slide up under it, one eased motion, and the hidden part's
 * first row is selected. A window of three rows shows it then: moving on
 * past them slides the rows up one more, and back the other way. One step
 * back from the first hidden row closes it again, the card growing back.
 * The firmware draws the list layer in every state (apps/quaver_home.c,
 * from quaver_home_scene()); the skin, the card's text at rest.
 *
 * Track numbers. %Qn / %Qm split a track list's item ("03 Song") into its
 * number and the rest (quaver_list_split()).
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
#include "kernel.h"
#include "action.h"
#include "settings.h"
#include "gui/list.h"
#include "appevents.h"
#include "lang.h"
#include "language.h"
#include "quaver.h"
#include "screen_access.h"
#include "tree.h"
#include "menu.h"
#include "onplay.h"
#ifdef HAVE_TAGCACHE
#include "tagtree.h"
#endif
#include "viewport.h"
#include "lcd.h"
#include <stdio.h>
#ifdef SIMULATOR
#include <SDL.h>   /* the frames' time (KM-T07) */
#endif

/* A wheel step that comes sooner than this after the last one is part of
 * a spin: at an end it doesn't count towards a jump button, so a fast spin
 * (or acceleration, or a held button) stops on the end item. After a pause
 * this long, each step counts. */
#define JUMP_SETTLE  (HZ / 4)
/* Steps pushed towards a button are forgotten after this long */
#define JUMP_RESET   HZ

static int shown_jump; /* the jump state of the list drawn last, for %Qj */

static bool jump_enabled(const struct gui_synclist *l)
{
    /* Lists of 1 or 2 items have no buttons: the other end is one step
     * away. Lists that select several lines at once (selected_size > 1)
     * keep stock behaviour too, and so does Home (B1-T35), whose skin
     * draws no buttons. */
    return global_settings.quaver_theme == QUAVER_THEME_LINE
        && !l->wraparound && l->nb_items >= 3 && l->selected_size == 1
        && !quaver_home_list(l);
}

static void jump_set(struct gui_synclist *l, int jump)
{
    l->quaver_jump = jump;
    l->quaver_travel = 0;
    shown_jump = jump;
}

/* --- Line's Home (B1-T51) --------------------------------------------- */

/* Home's items: the card, then rows. The first rows are Music and Podcasts
 * (either may be missing in Kids Mode, KM-T02), the page's own; the rest
 * are the hidden part, uncovered by the slide. The rows sit 48 px apart,
 * from ROW1 under the whole card, ROW1 - SHRINK under the small one, where
 * a window of three shows them: home_first is the row at its top. */
#define HOME_ROW1    148        /* the first row's top, the card whole */
#define HOME_PITCH   48
#define HOME_SHRINK  56         /* the card's height: 112, small 56 */
#define HOME_WINDOW  3          /* the rows shown with the card small */
#define HOME_SLIDE_MS 200       /* a slide's length */

static int home_first;          /* the row (0: the first after the card)
                                   at the window's top once slid */
static bool home_anim;          /* a slide's frame is being drawn: */
static int anim_k, anim_off;    /* the card's shrink, the rows' offset */

static bool line_home(const struct gui_synclist *l)
{
    return global_settings.quaver_theme == QUAVER_THEME_LINE
        && l->nb_items >= 1 && quaver_home_list(l);
}

static const char *home_item_name(const struct gui_synclist *l, int i,
                                  char *buf, size_t size)
{
    const char *n = l->callback_get_item_name(i, l->data, buf, size);
    return n ? P2STR((unsigned char *)n) : "";
}

/* the rows on the page itself (Music, Podcasts): the items after the card
 * up to the first that isn't one of them. SFS-T05: on the kids Home,
 * Sounds too, after them: it takes a place Music or Podcasts left. */
static int home_visible(const struct gui_synclist *l)
{
    char buf[32];
    int v = 0;
    bool kids = quaver_kids_active();
    for (int i = 1; i < l->nb_items && v < 2; i++)
    {
        const char *n = home_item_name(l, i, buf, sizeof(buf));
        if (strcmp(n, QUAVER_MUSIC_NAME) && strcmp(n, QUAVER_PODCASTS_NAME) &&
            !(kids && !strcmp(n, QUAVER_SOUNDS_NAME)))
            break;
        v++;
    }
    return v;
}

/* the window's first row as the slide first opens it: the hidden part's
 * first rows, or the last three rows if fewer are hidden */
static int home_base(int v, int rows)
{
    return MAX(0, MIN(v, rows - HOME_WINDOW));
}

/* a clock for the frames' numbers (docs/quaver/DESIGN.md), and the time
 * between two of its readings in us (a difference first, so it survives
 * the counter wrapping) */
static unsigned long home_clock(void)
{
#if CONFIG_CPU == X1000
    return __ost_read32();
#elif defined(SIMULATOR)
    return (unsigned long)SDL_GetPerformanceCounter();
#else
    return current_tick;
#endif
}

static unsigned long home_us(unsigned long from, unsigned long to)
{
    unsigned long d = to - from;
#if CONFIG_CPU == X1000
    return d / OST_TICKS_PER_US;
#elif defined(SIMULATOR)
    return (unsigned long)((unsigned long long)d * 1000000ULL
                           / SDL_GetPerformanceFrequency());
#else
    return d * (1000000UL / HZ);
#endif
}

/* ease out (cubic): quick to answer the wheel, settling softly; x and the
 * result 0 to 1024 */
static int home_ease(int x)
{
    long y = 1024 - x;
    return 1024 - (int)(y * y * y / (1024L * 1024));
}

/* the frames' draw time (one list draw and the status bar's update, which
 * pushes it to the screen), us: the last slide's and all since boot. In
 * the sim it's printed; on the player, System > Debug (Keep Out) > Quaver:
 * Home slide frames shows it (quaver_home_frames_line()). */
static struct { int frames; unsigned long sum, max; } home_frame_stats;
static struct { int slides, frames; unsigned long sum, max; } home_frame_all;

const char *quaver_home_frames_line(int line, char *buf, size_t size)
{
    const int n = home_frame_stats.frames, an = home_frame_all.frames;
    switch (line)
    {
        case 0:
            snprintf(buf, size, "Last: %d frames in %d ms", n, HOME_SLIDE_MS);
            break;
        case 1:
            snprintf(buf, size, "Last: %lu us avg, %lu us max",
                     n ? home_frame_stats.sum / n : 0, home_frame_stats.max);
            break;
        case 2:
            snprintf(buf, size, "All: %d slides, %d frames", home_frame_all.slides, an);
            break;
        default:
            snprintf(buf, size, "All: %lu us avg, %lu us max",
                     an ? home_frame_all.sum / an : 0, home_frame_all.max);
            break;
    }
    return buf;
}

/* A slide, from one state to another: the card's shrink (0 to
 * QUAVER_HOME_K) and the rows' offset (px, up), eased together over
 * HOME_SLIDE_MS. Each frame is drawn for the time it is shown, so a slow
 * frame doesn't slow the motion, only makes it coarser. Each is one list
 * draw and the status bar's update, as a wheel step is. Nothing is
 * allocated per frame. */
static void home_slide(struct gui_synclist *l, int k0, int off0,
                       int k1, int off1)
{
    if (k0 == k1 && off0 == off1)
        return;
    long dur = MAX(HOME_SLIDE_MS * HZ / 1000, 1);
    long start = current_tick;
    home_frame_stats.frames = 0;
    home_frame_stats.sum = home_frame_stats.max = 0;
    home_anim = true;
    for (;;)
    {
        sleep(1);       /* the frame is for the next tick on */
        long t = current_tick - start;
        if (t >= dur)
            break;
        int e = home_ease(t * 1024 / dur);
        anim_k = k0 + (k1 - k0) * e / 1024;
        anim_off = off0 + (off1 - off0) * e / 1024;
        unsigned long t0 = home_clock();
        gui_synclist_draw(l);
        send_event(GUI_EVENT_ACTIONUPDATE, NULL);
        unsigned long dt = home_us(t0, home_clock());
        home_frame_stats.frames++;
        home_frame_stats.sum += dt;
        home_frame_stats.max = MAX(home_frame_stats.max, dt);
    }
    home_anim = false;
    home_frame_all.slides++;
    home_frame_all.frames += home_frame_stats.frames;
    home_frame_all.sum += home_frame_stats.sum;
    home_frame_all.max = MAX(home_frame_all.max, home_frame_stats.max);
#ifdef SIMULATOR
    printf("quaver home slide: %d frames, %lu us avg, %lu us max\n",
           home_frame_stats.frames,
           home_frame_stats.frames ? home_frame_stats.sum / home_frame_stats.frames : 0,
           home_frame_stats.max);
    fflush(stdout);
#endif
}

/* A wheel step on Line's Home: one item at a time, whatever the wheel's
 * acceleration, and no wrapping (the hidden part stays hidden until the
 * slide). KM-T06: the item it moves to is selected first, so the slide's
 * frames show it selected as it moves into place. */
static bool home_wheel(struct gui_synclist *l, int dir, bool fast, long gap)
{
    int sel = l->selected_item;
    int v = home_visible(l);            /* the last item on the page */
    int rows = l->nb_items - 1;
    bool slid = sel > v;
    const int K = QUAVER_HOME_K;

    if (dir < 0)
    {
        l->quaver_travel = 0;
        if (sel == v + 1)               /* the hidden part closes */
        {
            gui_synclist_select_item(l, v);
            home_slide(l, K, HOME_PITCH * home_first, 0, 0);
        }
        else if (slid)
        {
            int row = sel - 2;          /* the row it moves to */
            gui_synclist_select_item(l, sel - 1);
            if (row < home_first)
            {
                home_slide(l, K, HOME_PITCH * home_first, K, HOME_PITCH * row);
                home_first = row;
            }
        }
        else if (sel > 0)
            gui_synclist_select_item(l, sel - 1);
        return true;
    }

    if (sel < v)
    {
        l->quaver_travel = 0;
        gui_synclist_select_item(l, sel + 1);
        return true;
    }
    if (slid)
    {
        l->quaver_travel = 0;
        if (sel < l->nb_items - 1)      /* at the last, the end: stays */
        {
            int row = sel;              /* the row it moves to */
            gui_synclist_select_item(l, sel + 1);
            if (row > home_first + HOME_WINDOW - 1)
            {
                int first = row - (HOME_WINDOW - 1);
                home_slide(l, K, HOME_PITCH * home_first, K, HOME_PITCH * first);
                home_first = first;
            }
        }
        return true;
    }
    if (v >= rows)
        return true;                    /* nothing hidden: the end */

    /* past the page's last row: the extra travel, as for Jump to top */
    if (l->quaver_travel && gap >= JUMP_RESET)
        l->quaver_travel = 0;
    if (fast || (l->quaver_travel == 0 && gap < JUMP_SETTLE))
        return true;    /* the rest of a spin: stop on the last row */
    if (++l->quaver_travel >= QUAVER_JUMP_DETENTS)
    {
        home_first = home_base(v, rows);
        gui_synclist_select_item(l, v + 1);
        home_slide(l, 0, 0, K, HOME_PITCH * home_first);
    }
    return true;
}

bool quaver_list_wheel(struct gui_synclist *l, int dir, bool fast)
{
    long gap = current_tick - l->quaver_step_tick;
    int last = l->nb_items - 1;

    l->quaver_step_tick = current_tick;
    if (line_home(l))
        return home_wheel(l, dir, fast, gap);
    if (!jump_enabled(l))
    {
        if (l->quaver_jump)
            jump_set(l, QUAVER_JUMP_NONE);
        return false;
    }

    if (l->quaver_jump)
    {
        /* back into the list: one step, to the end item it came from */
        if ((l->quaver_jump == QUAVER_JUMP_TOP && dir < 0) ||
            (l->quaver_jump == QUAVER_JUMP_BOTTOM && dir > 0))
            jump_set(l, QUAVER_JUMP_NONE);
        return true;    /* further on: stays on the button, no wrap */
    }

    bool at_end = (dir > 0 && l->selected_item == last) ||
                  (dir < 0 && l->selected_item == 0);
    if (!at_end)
    {
        l->quaver_travel = 0;
        return false;   /* a normal move (it may arrive at the end) */
    }

    /* a step past an end item */
    if (l->quaver_travel && gap >= JUMP_RESET)
        l->quaver_travel = 0;
    if (fast || (l->quaver_travel == 0 && gap < JUMP_SETTLE))
        return true;    /* the rest of a spin: stop on the end item */
    if (++l->quaver_travel >= QUAVER_JUMP_DETENTS)
        jump_set(l, dir > 0 ? QUAVER_JUMP_TOP : QUAVER_JUMP_BOTTOM);
    return true;
}

bool quaver_list_action(struct gui_synclist *l, int *action)
{
    if (!l->quaver_jump)
        return false;
    switch (*action)
    {
        case ACTION_STD_OK:     /* the other end of the list */
        {
            int to = l->quaver_jump == QUAVER_JUMP_TOP ? 0 : l->nb_items - 1;
            jump_set(l, QUAVER_JUMP_NONE);
            gui_synclist_select_item(l, to);
            gui_synclist_draw(l);
            *action = ACTION_NONE;
            return true;
        }
        case ACTION_STD_CONTEXT: /* no item to open a context menu for */
            *action = ACTION_NONE;
            return true;
    }
    return false;   /* BACK, MENU and the rest as usual */
}

void quaver_list_reset(struct gui_synclist *l)
{
    if (l->quaver_jump)
        shown_jump = QUAVER_JUMP_NONE;
    l->quaver_jump = QUAVER_JUMP_NONE;
    l->quaver_travel = 0;
    /* the last step's time stays: a spin goes on across the move */
}

/* the list drawn last is Home's own (B1-T38). A flag set as it draws, not
 * the list: menu lists live on the stack */
static bool shown_home;
static int shown_home_layout;   /* %Qh, see quaver.h */
static struct quaver_home_scene home_scene;

static void home_layout(const struct gui_synclist *l)
{
    struct quaver_home_scene *sc = &home_scene;
    int sel = l->selected_item;
    int v = home_visible(l);
    int rows = l->nb_items - 1;
    bool slid = sel > v;
    int off = 0;

    sc->k = 0;
    if (home_anim)
    {
        sc->k = anim_k;
        off = anim_off;
    }
    else if (slid)
    {
        /* back on Home on a hidden row, or the items changed: the window
         * shows it */
        int row = sel - 1;
        home_first = MIN(MAX(home_first, row - (HOME_WINDOW - 1)), row);
        home_first = MAX(0, MIN(home_first, rows - HOME_WINDOW));
        sc->k = QUAVER_HOME_K;
        off = HOME_PITCH * home_first;
    }
    sc->card_sel = sel == 0;
    sc->frame = home_anim;
    shown_home_layout = home_anim ? QUAVER_HOME_SLIDE
                      : slid ? QUAVER_HOME_COMPACT
                      : sel == 0 ? QUAVER_HOME_CARD : QUAVER_HOME_ROWS;

    int row1 = HOME_ROW1 - HOME_SHRINK * sc->k / QUAVER_HOME_K;
    sc->nrows = 0;
    for (int r = 0; r < rows && sc->nrows < QUAVER_HOME_MAX_ROWS; r++)
    {
        if (r >= v && !slid && !home_anim)
            break;              /* the hidden part, not uncovered */
        int top = row1 + HOME_PITCH * r - off;
        if (top + HOME_PITCH < HOME_ROW1 - HOME_SHRINK || top >= LCD_HEIGHT)
            continue;           /* under the card, or off the screen */
        int item = r + 1;
        /* the last of the hidden part (Settings, Leave Kids Mode) has no
         * border: its name is in the accent when it's selected */
        bool plain = item == l->nb_items - 1 && r >= v;
        bool on = item == sel;  /* in a slide's frames too (KM-T06) */
        int icon = l->callback_get_item_icon ?
                   l->callback_get_item_icon(item, l->data) : Icon_NOICON;
        char buf[sizeof(sc->row[0].name)];
        sc->row[sc->nrows].top = top;
        sc->row[sc->nrows].style = plain ? (on ? QUAVER_HOME_ROW_PLAIN_SEL : QUAVER_HOME_ROW_PLAIN)
                                         : (on ? QUAVER_HOME_ROW_SEL : QUAVER_HOME_ROW);
        sc->row[sc->nrows].icon = icon >= 0 ? icon + 1 : 0;
        strmemccpy(sc->row[sc->nrows].name,
                   home_item_name(l, item, buf, sizeof(buf)),
                   sizeof(sc->row[0].name));
        sc->nrows++;
    }
}

void quaver_list_drawing(const struct gui_synclist *l)
{
    shown_jump = l->quaver_jump;
    shown_home = quaver_home_list(l);
    if (shown_home && line_home(l))
        home_layout(l);
    else if (shown_home)
        shown_home_layout = 0;
}

int quaver_home_layout(void)
{
    return shown_home ? shown_home_layout : 0;
}

const struct quaver_home_scene *quaver_home_scene(void)
{
    return shown_home && shown_home_layout ? &home_scene : NULL;
}

bool quaver_list_home_shown(void)
{
    return shown_home;
}

int quaver_list_jump(void)
{
    return shown_jump;
}

/* --- hold OK's options (B1-T83) ------------------------------------------ */

/* Line's selected row: its text box runs from x 48 to 304 (the skin's
 * TEXT_X and X + W, tools/quaver-line-lists.py) and is where it scrolls;
 * the 16 px right margin is never drawn in. The mark goes there, centred
 * on the selected row, which stays at the middle of the list (MID_Y 108,
 * a 23 px line; the selected resume card is centred there too). */
#define OPT_X       311     /* the dots' left edge, in the margin */
#define OPT_CY      120     /* the selected row's middle */
#define OPT_DOT     2       /* px, square */
#define OPT_GAP     2       /* px between them */
#define OPT_KEYS    8       /* simplelists' action callbacks */
#define OPT_LISTS   8       /* lists bound: they nest a few deep */

static struct { const void *key; quaver_list_has_options has; } opt_keys[OPT_KEYS];
static struct {
    const struct gui_synclist *l;
    quaver_list_has_options has;
    const void *data;
    unsigned age;           /* when bound: a closed list keeps its slot */
} opt_lists[OPT_LISTS];
static unsigned opt_age;

static void bind_list(const struct gui_synclist *l, quaver_list_has_options has,
                      const void *data)
{
    int slot = -1;
    for (int i = 0; i < OPT_LISTS; i++)
        if (opt_lists[i].l == l)
            slot = i;
    if (slot < 0 && !has)
        return;
    if (slot < 0)   /* a free one, else the one bound longest ago */
    {
        slot = 0;
        for (int i = 0; i < OPT_LISTS && opt_lists[slot].l; i++)
            if (!opt_lists[i].l || opt_lists[i].age < opt_lists[slot].age)
                slot = i;
    }
    opt_lists[slot].l = has ? l : NULL;
    opt_lists[slot].has = has;
    opt_lists[slot].data = data;
    opt_lists[slot].age = ++opt_age;
}

void quaver_list_options_bind(const struct gui_synclist *l,
                              quaver_list_has_options has, const void *data)
{
    if (l)
    {
        bind_list(l, has, data);
        return;
    }
    int free = -1;  /* data: a simplelist's action callback */
    for (int i = 0; i < OPT_KEYS; i++)
    {
        if (opt_keys[i].key == data)
        {
            opt_keys[i].has = has;
            return;
        }
        if (!opt_keys[i].key && free < 0)
            free = i;
    }
    if (free >= 0)
    {
        opt_keys[free].key = data;
        opt_keys[free].has = has;
    }
}

void quaver_list_options_simplelist(const struct gui_synclist *l,
                                    const void *action_callback)
{
    for (int i = 0; action_callback && i < OPT_KEYS; i++)
        if (opt_keys[i].key == action_callback)
            bind_list(l, opt_keys[i].has, NULL);
}

/* The stock screens' hold OK, as they handle it */

/* apps/tree.c (ACTION_STD_CONTEXT): Files and Music. None in a browser
 * without context menus; in Music, not Playlists / Favourites, a
 * playlist's songs there, the resume card, nor "Shuffle songs" (hold OK
 * shuffles, as OK does). The custom action is the item's: tagtree reads
 * tc->selected_item, which follows the list after the draw. */
bool quaver_options_tree(const struct gui_synclist *l, int item,
                         const void *data)
{
    (void)l; (void)data;
    struct tree_context *tc = tree_get_context();
    if (!tc || (tc->browse && (tc->browse->flags & BROWSE_NO_CONTEXT_MENU)))
        return false;
#ifdef HAVE_TAGCACHE
    if (tc->dirfilter && *tc->dirfilter == SHOW_ID3DB)
    {
        int was = tc->selected_item;
        tc->selected_item = item;
        int ca = tagtree_get_custom_action(tc);
        tc->selected_item = was;
        return ca != QUAVER_CUSTOMACTION_PLAYLISTS &&
               ca != QUAVER_CUSTOMACTION_PLAYLIST &&
               ca != QUAVER_CUSTOMACTION_RESUME &&
               ca != ONPLAY_CUSTOMACTION_SHUFFLE_SONGS;
    }
#endif
    return true;
}

/* apps/menu.c (do_menu(), ACTION_STD_CONTEXT): a setting in a menu opens
 * its menu (Reset setting, the shortcuts). Not Home's (its own rows), not
 * a list of strings. The list's data is the menu; its rows are the items
 * its callbacks don't hide, counted here as init_menu_lists() does (its
 * own map is shared by every menu open, so a nested one leaves it wrong
 * for the menu under it). */
static menu_callback_type item_callback(const struct menu_item_ex *m)
{
    menu_callback_type cb = (m->flags & (MENU_HAS_DESC | MENU_DYNAMIC_DESC))
                            ? m->callback_and_desc->menu_callback
                            : m->menu_callback;
    return cb;
}

bool quaver_options_menu(const struct gui_synclist *l, int item,
                         const void *data)
{
    (void)data;
    const struct menu_item_ex *menu = l->data;
    if (!menu || (menu->flags & MENU_TYPE_MASK) != MT_MENU || item < 0)
        return false;
    int count = MENU_GET_COUNT(menu->flags), row = 0;
    for (int i = 0; i < count; i++)
    {
        const struct menu_item_ex *it = menu->submenus[i];
        menu_callback_type cb = item_callback(it);
        if (cb && cb(ACTION_REQUEST_MENUITEM, it,
                     (struct gui_synclist *)l) == ACTION_EXIT_MENUITEM)
            continue;   /* hidden: not a row */
        if (row++ < item)
            continue;
        int type = it->flags & MENU_TYPE_MASK;
        return (type == MT_SETTING || type == MT_SETTING_W_TEXT) &&
               find_setting(it->variable) != NULL;
    }
    return false;
}

/* apps/playlist_viewer.c: a track's menu, not in Kids Mode (KM-T01) */
bool quaver_options_playlist(const struct gui_synclist *l, int item,
                             const void *data)
{
    (void)l; (void)item; (void)data;
    return !quaver_kids_active();
}

/* apps/bookmark.c, apps/shortcuts.c: every item */
bool quaver_options_every(const struct gui_synclist *l, int item,
                          const void *data)
{
    (void)l; (void)item; (void)data;
    return true;
}

static const void *opt_data;   /* options_of()'s list's */

static quaver_list_has_options options_of(const struct gui_synclist *l)
{
    for (int i = 0; i < OPT_LISTS; i++)
        if (opt_lists[i].l == l)
        {
            opt_data = opt_lists[i].data;
            return opt_lists[i].has;
        }
    return NULL;
}

void quaver_list_options_mark(const struct gui_synclist *l,
                              struct screen *display)
{
    static struct viewport vp;
    quaver_list_has_options has = options_of(l);
    if (!has || display->screen_type != SCREEN_MAIN ||
        global_settings.quaver_theme != QUAVER_THEME_LINE ||
        l->quaver_jump != QUAVER_JUMP_NONE || quaver_home_list(l) ||
        l->nb_items <= 0 || !has(l, l->selected_item, opt_data))
        return;
    struct quaver_look look;
    quaver_get_look(&look);
    /* fainter than the muted text (9A9A94 dark, 66665F light) */
    unsigned colour = look.dark ? LCD_RGBPACK(0x5E, 0x5E, 0x5A)
                                : LCD_RGBPACK(0xB2, 0xB2, 0xAC);
    viewport_set_fullscreen(&vp, SCREEN_MAIN);
    struct viewport *last = display->set_viewport(&vp);
    unsigned fg = display->get_foreground();
    display->set_drawmode(DRMODE_SOLID);
    display->set_foreground(colour);
    int top = OPT_CY - (3 * OPT_DOT + 2 * OPT_GAP) / 2;
    for (int d = 0; d < 3; d++)
        display->fillrect(OPT_X, top + d * (OPT_DOT + OPT_GAP), OPT_DOT, OPT_DOT);
    display->set_foreground(fg);
    display->set_viewport(last);
}

/* --- track numbers ---------------------------------------------------- */

/* The length of s's leading track number ("03", "3", "2-03": a disc and
 * track) and, in *rest, where the title starts after its separator (" ",
 * ". ", ".", " - "). 0 if s doesn't start with a number and a separator. */
static int number_len(const char *s, const char **rest)
{
    const char *p = s;

    while (*p >= '0' && *p <= '9')
        p++;
    if (p == s)
        return 0;
    if (*p == '-' && p[1] >= '0' && p[1] <= '9')   /* disc-track */
    {
        p++;
        while (*p >= '0' && *p <= '9')
            p++;
    }
    int n = p - s;
    if (!strncmp(p, " - ", 3))
        p += 3;
    else if (*p == '.')
        p += p[1] == ' ' ? 2 : 1;
    else if (*p == ' ')
        p++;
    else
        return 0;
    while (*p == ' ')
        p++;
    if (!*p)
        return 0;   /* nothing after the number: it is the title */
    *rest = p;
    return n;
}

bool quaver_list_split(const char *item, const char *neighbour,
                       int *num_len, const char **rest)
{
    const char *r, *nr;

    if (!item || !(*num_len = number_len(item, &r)))
        return false;
    /* a numbered list numbers its neighbours too: "99 Luftballons -
     * Nena" in Songs (between titles without numbers) stays whole */
    if (neighbour && !number_len(neighbour, &nr))
        return false;
    *rest = r;
    return true;
}

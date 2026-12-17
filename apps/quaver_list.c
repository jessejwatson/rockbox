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
 * one (DB-T14), Kids Mode and Settings; Leave Kids Mode alone while Kids
 * Mode is on (KM-T02, whose Home may lack Music or Podcasts). The
 * selection stops at the page's last row, like at a list's last item; the
 * wheel's extra travel there (as for Jump to top) slides the rows up under
 * the card, uncovering the hidden part's first two rows (with only one
 * hidden row: the page's last row and it), and selects the first. The
 * hidden part shows two rows at a time: moving on past them slides the
 * rows up one more, and back the other way. One step back from the first
 * hidden row slides them all down again. KM-T02 made this one layout for
 * any rows: the skin draws, at each of its row positions, the row there
 * (%QH its name, %Qq its look, %Qz its icon), and %Qh says whether the
 * card is selected or the rows are sliding (quaver_home_layout()).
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
 * are the hidden part (Daily Briefing, Kids Mode, Settings; or Leave Kids
 * Mode), uncovered by the slide. The rows sit 48 px apart from ROW1, and a
 * two-row window shows them: home_first is the row at ROW1 once slid. The
 * skin draws whatever row is at each of its positions (%QH, %Qq, %Qz). */
#define HOME_ROW1    148        /* the first row's top, steady */
#define HOME_PITCH   48
#define HOME_POS0    112        /* position 0's top; then 12 px apart */
#define HOME_POS_STEP 12

static int home_first;          /* the row (0: the first after the card)
                                   at ROW1 once slid */
static int home_anim = -1;      /* a slide's offset being drawn (px), or -1 */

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
 * up to the first that isn't one of them */
static int home_visible(const struct gui_synclist *l)
{
    char buf[32];
    int v = 0;
    for (int i = 1; i < l->nb_items && v < 2; i++)
    {
        const char *n = home_item_name(l, i, buf, sizeof(buf));
        if (strcmp(n, QUAVER_MUSIC_NAME) && strcmp(n, QUAVER_PODCASTS_NAME))
            break;
        v++;
    }
    return v;
}

/* the window's first row as the slide first opens it: the hidden part's
 * first rows, or the last two rows if there's only one hidden */
static int home_base(int v, int rows)
{
    return MAX(0, MIN(v, rows - 2));
}

/* The rows slide from one offset to another (up as the hidden part opens
 * or the window moves on, down as it closes), one frame at a time: each is
 * one list draw and the status bar's update, which pushes it to the
 * screen, as a wheel step does. Nothing is allocated per frame. */
static void home_slide(struct gui_synclist *l, int from, int to)
{
    if (from == to)
        return;
    for (int i = 1; i <= QUAVER_HOME_FRAMES; i++)
    {
        home_anim = from + (to - from) * i / (QUAVER_HOME_FRAMES + 1);
        gui_synclist_draw(l);
        send_event(GUI_EVENT_ACTIONUPDATE, NULL);
        sleep(QUAVER_HOME_FRAME_TICKS);
    }
    home_anim = -1;
}

/* A wheel step on Line's Home: one item at a time, whatever the wheel's
 * acceleration, and no wrapping (the hidden part stays hidden until the
 * slide). KM-T06: the item it moves to is selected first, so the slide's
 * frames show it selected as it moves into place (the selection doesn't
 * blink off for the slide and on again after it). */
static bool home_wheel(struct gui_synclist *l, int dir, bool fast, long gap)
{
    int sel = l->selected_item;
    int v = home_visible(l);            /* the last item on the page */
    int rows = l->nb_items - 1;
    bool slid = sel > v;

    if (dir < 0)
    {
        l->quaver_travel = 0;
        if (sel == v + 1)               /* the hidden part closes */
        {
            gui_synclist_select_item(l, v);
            home_slide(l, HOME_PITCH * home_first, 0);
        }
        else if (slid)
        {
            int row = sel - 2;          /* the row it moves to */
            gui_synclist_select_item(l, sel - 1);
            if (row < home_first)
            {
                home_slide(l, HOME_PITCH * home_first, HOME_PITCH * row);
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
            if (row > home_first + 1)
            {
                home_slide(l, HOME_PITCH * home_first, HOME_PITCH * (row - 1));
                home_first = row - 1;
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
        home_slide(l, 0, HOME_PITCH * home_first);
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
/* what's at each of the skin's row positions (%QH, %Qq, %Qz) */
#define HOME_NAME 32
static struct {
    int8_t style;               /* QUAVER_HOME_ROW_*, 0: no row */
    int8_t icon;                /* titles.bmp's frame, from 1 */
    char name[HOME_NAME];
} home_pos[QUAVER_HOME_POSITIONS];

static void home_layout(const struct gui_synclist *l)
{
    int sel = l->selected_item;
    int v = home_visible(l);
    int rows = l->nb_items - 1;
    bool slid = sel > v;
    bool sliding = home_anim >= 0;
    int off = 0;

    if (sliding)
        off = home_anim;
    else if (slid)
    {
        /* back on Home on a hidden row, or the items changed: the window
         * shows it */
        int row = sel - 1;
        home_first = MIN(MAX(home_first, row - 1), row);
        home_first = MAX(0, MIN(home_first, rows - 2));
        off = HOME_PITCH * home_first;
    }
    shown_home_layout = sliding ? QUAVER_HOME_SLIDE
                      : sel == 0 ? QUAVER_HOME_CARD : QUAVER_HOME_ROWS;

    memset(home_pos, 0, sizeof(home_pos));
    for (int r = 0; r < rows; r++)
    {
        if (r >= v && !slid && !sliding)
            break;              /* the hidden part, not uncovered */
        int top = HOME_ROW1 + HOME_PITCH * r - off;
        if (top < HOME_POS0 || (top - HOME_POS0) % HOME_POS_STEP)
            continue;
        int p = (top - HOME_POS0) / HOME_POS_STEP;
        if (p >= QUAVER_HOME_POSITIONS)
            continue;
        int item = r + 1;
        /* the last of the hidden part (Settings, Leave Kids Mode) has no
         * border: its name is in the accent when it's selected */
        bool plain = item == l->nb_items - 1 && r >= v;
        bool on = item == sel;  /* in a slide's frames too (KM-T06) */
        home_pos[p].style = plain ? (on ? QUAVER_HOME_ROW_PLAIN_SEL : QUAVER_HOME_ROW_PLAIN)
                                  : (on ? QUAVER_HOME_ROW_SEL : QUAVER_HOME_ROW);
        int icon = l->callback_get_item_icon ?
                   l->callback_get_item_icon(item, l->data) : Icon_NOICON;
        home_pos[p].icon = icon >= 0 ? icon + 1 : 0;
        char buf[HOME_NAME];
        strmemccpy(home_pos[p].name, home_item_name(l, item, buf, sizeof(buf)),
                   HOME_NAME);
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

const char *quaver_home_row(int pos, int *style, int *icon)
{
    if (!shown_home || !shown_home_layout || pos < 0 || pos >= QUAVER_HOME_POSITIONS
        || !home_pos[pos].style)
    {
        *style = 0;
        *icon = 0;
        return NULL;
    }
    *style = home_pos[pos].style;
    *icon = home_pos[pos].icon;
    return home_pos[pos].name;
}

bool quaver_list_home_shown(void)
{
    return shown_home;
}

int quaver_list_jump(void)
{
    return shown_jump;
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

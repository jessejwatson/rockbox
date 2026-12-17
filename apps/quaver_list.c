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
 * page, and Settings is under them. The selection stops at Podcasts, like
 * at a list's last item; the wheel's extra travel there (as for Jump to
 * top) slides Music and Podcasts up under the card, which uncovers
 * Settings, and selects it. One step back slides them down again and
 * selects Podcasts. The skin draws each layout and the slide's frames from
 * %Qh (quaver_home_layout()). DB-T14: with a briefing on the card Home has
 * a fifth item, Daily Briefing, above Settings: the slide then moves both
 * rows under the card, uncovering Daily Briefing and Settings, and selects
 * Daily Briefing; the wheel moves between the two, and one step back from
 * Daily Briefing slides down again.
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
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "action.h"
#include "settings.h"
#include "gui/list.h"
#include "appevents.h"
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

/* Home's items, in QUAVER_ROOT_MENU's order: then the hidden part, Daily
 * Briefing when there is one (DB-T14) and Settings, the last */
enum { HOME_CARD = 0, HOME_MUSIC, HOME_PODCASTS, HOME_HIDDEN };
#define HOME_ITEMS          4   /* without Daily Briefing */
#define HOME_ITEMS_BRIEFING 5   /* with it */

static int home_frame;  /* the slide's frame being drawn, 0 when none */
static int home_frames; /* its first frame's layout */

static bool line_home(const struct gui_synclist *l)
{
    return global_settings.quaver_theme == QUAVER_THEME_LINE
        && (l->nb_items == HOME_ITEMS || l->nb_items == HOME_ITEMS_BRIEFING)
        && quaver_home_list(l);
}

static bool home_briefing(const struct gui_synclist *l)
{
    return l->nb_items == HOME_ITEMS_BRIEFING;
}

/* Music and Podcasts slide up under the card (up) or back down, one frame
 * at a time: each is one list draw and the status bar's update, which
 * pushes it to the screen, as a wheel step does. The skin has the frames
 * (%Qh); nothing is allocated or computed per frame. */
static void home_slide(struct gui_synclist *l, bool up)
{
    home_frames = home_briefing(l) ? QUAVER_HOME_SLIDE2 : QUAVER_HOME_SLIDE;
    for (int i = 1; i <= QUAVER_HOME_FRAMES; i++)
    {
        home_frame = up ? i : QUAVER_HOME_FRAMES + 1 - i;
        gui_synclist_draw(l);
        send_event(GUI_EVENT_ACTIONUPDATE, NULL);
        sleep(QUAVER_HOME_FRAME_TICKS);
    }
    home_frame = 0;
}

/* A wheel step on Line's Home: one item at a time, whatever the wheel's
 * acceleration, and no wrapping (Settings, and Daily Briefing, are hidden
 * until the slide). */
static bool home_wheel(struct gui_synclist *l, int dir, bool fast, long gap)
{
    int sel = l->selected_item;

    if (dir < 0)
    {
        l->quaver_travel = 0;
        if (sel == HOME_HIDDEN)
        {
            home_slide(l, false);
            gui_synclist_select_item(l, HOME_PODCASTS);
        }
        else if (sel > 0)
            gui_synclist_select_item(l, sel - 1);
        return true;
    }

    if (sel < HOME_PODCASTS)
    {
        l->quaver_travel = 0;
        gui_synclist_select_item(l, sel + 1);
        return true;
    }
    if (sel >= HOME_HIDDEN)
    {
        /* Daily Briefing on to Settings; at Settings, the end: stays */
        l->quaver_travel = 0;
        if (sel < l->nb_items - 1)
            gui_synclist_select_item(l, sel + 1);
        return true;
    }

    /* past Podcasts: the extra travel, as for Jump to top */
    if (l->quaver_travel && gap >= JUMP_RESET)
        l->quaver_travel = 0;
    if (fast || (l->quaver_travel == 0 && gap < JUMP_SETTLE))
        return true;    /* the rest of a spin: stop on Podcasts */
    if (++l->quaver_travel >= QUAVER_JUMP_DETENTS)
    {
        home_slide(l, true);
        gui_synclist_select_item(l, HOME_HIDDEN);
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

void quaver_list_drawing(const struct gui_synclist *l)
{
    shown_jump = l->quaver_jump;
    shown_home = quaver_home_list(l);
    if (!shown_home)
        return;
    if (home_frame)
        shown_home_layout = home_frames + home_frame - 1;
    else if (l->selected_item >= HOME_HIDDEN && line_home(l))
        shown_home_layout = !home_briefing(l) ? QUAVER_HOME_SETTINGS :
                            l->selected_item == HOME_HIDDEN ?
                            QUAVER_HOME_BRIEFING : QUAVER_HOME_BRIEFING_SETTINGS;
    else
        shown_home_layout = QUAVER_HOME_CARD + MIN(l->selected_item, HOME_PODCASTS);
}

int quaver_home_layout(void)
{
    return shown_home ? shown_home_layout : 0;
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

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

bool quaver_list_wheel(struct gui_synclist *l, int dir, bool fast)
{
    long gap = current_tick - l->quaver_step_tick;
    int last = l->nb_items - 1;

    l->quaver_step_tick = current_tick;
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

void quaver_list_drawing(const struct gui_synclist *l)
{
    shown_jump = l->quaver_jump;
    shown_home = quaver_home_list(l);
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

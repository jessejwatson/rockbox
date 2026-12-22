/* Quaver (B-T02): Settings → Bluetooth, the screen only. It's built with
 * QUAVER_BLUETOOTH (off in normal builds, so a beta has no page that does
 * nothing); the stack (B1-T88's plan, docs/quaver/BLUETOOTH.md) will
 * implement the stack side of the API in quaver.h. Until it does
 * (QUAVER_BT_STACK undefined), a fake backend below plays every state, so
 * the screen can be tried and screenshotted in the simulator.
 *
 * The screen is a Line list (simplelist), refreshed four times a second:
 *
 *   Bluetooth: Off / On            OK turns it on or off (selected on open)
 *   Uses more battery while on     (off: a note, not selectable)
 *   MY DEVICES                     (on: a heading, skipped by the wheel)
 *   AirPods Pro: Connected         OK connects or disconnects; hold OK
 *   Car Audio: Not connected       asks "Forget …?" (B1-T83's faint mark);
 *                                  on AirPods or Beats it opens their
 *                                  options first (B-T16, below)
 *   OTHER DEVICES · Searching…     (a heading; the dots move)
 *   JBL Flip 5                     OK pairs: "Does … show 123 456?"
 *   Search again                   (when a search has ended)
 *
 * The stack's events (quaver_bt_post(), any thread) are taken here: a
 * toast for connected, disconnected and failed, the yes/no for a numeric
 * comparison. On or off is the "bluetooth" setting, off by default.
 */

#include <stdio.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "action.h"
#include "settings.h"
#include "lang.h"
#include "misc.h"
#include "splash.h"
#include "gui/list.h"
#include "screen_access.h"
#include "gui/yesno.h"
#include "root_menu.h"
#include "string-extra.h"
#include "gui/statusbar-skinned.h"
#include "quaver.h"

#ifdef QUAVER_BLUETOOTH

/* --- events, from the stack (any thread) to the screen ----------------- */

#define EVENTS 8
static struct quaver_bt_event events[EVENTS];
static int ev_head, ev_count;

void quaver_bt_post(const struct quaver_bt_event *ev)
{
    int old = disable_irq_save();
    if (ev_count == EVENTS)             /* full: the oldest goes */
    {
        ev_head = (ev_head + 1) % EVENTS;
        ev_count--;
    }
    events[(ev_head + ev_count) % EVENTS] = *ev;
    ev_count++;
    restore_irq(old);
    /* B1-T91: the status bar's icon (%QB) now, not at its next tick: a
     * full update and a wake for the screen's loop. It only sets flags and
     * posts to the button queue, so any thread may (no lock is taken: the
     * manager posts with its own held) */
    if (ev->kind != QUAVER_BT_EV_CONFIRM)
        do_sbs_update_callback(0, NULL);
}

/* B1-T91: the status bar's Bluetooth icon (%QB): 0 off, 1 on (turning on
 * or off, searching and connecting too), 2 a device connected. UI thread
 * (the skin's render): devices() takes the manager's lock. */
int quaver_bt_status(void)
{
    static struct quaver_bt_device d[QUAVER_BT_DEVICES_MAX];
    if (quaver_bt_power_state() == QUAVER_BT_OFF)
        return 0;
    int n = quaver_bt_devices(d, QUAVER_BT_DEVICES_MAX);
    for (int i = 0; i < n; i++)
        if (d[i].link == QUAVER_BT_CONNECTED)
            return 2;
    return 1;
}

static bool event_take(struct quaver_bt_event *ev)
{
    bool got = false;
    int old = disable_irq_save();
    if (ev_count)
    {
        *ev = events[ev_head];
        ev_head = (ev_head + 1) % EVENTS;
        ev_count--;
        got = true;
    }
    restore_irq(old);
    return got;
}

#ifndef QUAVER_BT_STACK
/* --- the fake backend: until the stack, every state on a timer ---------
 * Two remembered devices (AirPods Pro connects; Car Audio's connection
 * fails), three found one after another while searching (12 s). Pairing
 * asks to compare 482 913, then connects. Times are ticks from now. */

/* an event from the fake, as the stack would post one */
static void post(int kind, const struct quaver_bt_device *d, uint32_t passkey)
{
    struct quaver_bt_event ev;
    memset(&ev, 0, sizeof(ev));
    ev.kind = kind;
    if (d)
    {
        memcpy(ev.addr, d->addr, sizeof(ev.addr));
        strmemccpy(ev.name, d->name, sizeof(ev.name));
    }
    ev.passkey = passkey;
    quaver_bt_post(&ev);
}

static struct fake_dev {
    struct quaver_bt_device d;
    long due;           /* the link's next step, 0 none */
    long found_at;      /* when the search finds it (not paired) */
    bool fails;         /* connecting gives up */
} fake[] = {
    /* B-T16: the AirPods are Apple's (their Device ID), with the setting */
    { { {0x10,0x94,0xbb,0x01,0x02,0x03}, "AirPods Pro", true,  0, true, true }, 0, 0, false },
    { { {0x00,0x1a,0x7d,0x11,0x22,0x33}, "Car Audio",   true,  0, false, true }, 0, 0, true  },
    { { {0xa4,0x77,0x58,0x44,0x55,0x66}, "JBL Flip 5",  false, 0, false, true }, 0, HZ * 6 / 5, false },
    { { {0x38,0x18,0x4c,0x77,0x88,0x99}, "Sony WH-1000XM4", false, 0, false, true }, 0, HZ * 5 / 2, false },
    { { {0x04,0x52,0xc7,0xaa,0xbb,0xcc}, "Bose SoundLink", false, 0, false, true }, 0, HZ * 4, false },
};
#define FAKES ((int)(sizeof(fake) / sizeof(fake[0])))

static int power = -1;      /* enum quaver_bt_power; -1 not read yet */
static long power_due;
static long search_from, search_until;

static void fake_init(void)
{
    if (power < 0)
        power = global_settings.quaver_bluetooth ? QUAVER_BT_ON : QUAVER_BT_OFF;
}

static struct fake_dev *fake_find(const uint8_t *addr)
{
    for (int i = 0; i < FAKES; i++)
        if (!memcmp(fake[i].d.addr, addr, 6))
            return &fake[i];
    return NULL;
}

static bool found(const struct fake_dev *f)
{
    return f->d.paired || (search_from &&
           TIME_AFTER(current_tick, search_from + f->found_at));
}

/* each link's next step, when it's due */
static void fake_tick(void)
{
    fake_init();
    if (power_due && TIME_AFTER(current_tick, power_due))
    {
        power_due = 0;
        power = power == QUAVER_BT_TURNING_ON ? QUAVER_BT_ON : QUAVER_BT_OFF;
        post(QUAVER_BT_EV_CHANGED, NULL, 0);
    }
#ifdef SIMULATOR
    if (power == QUAVER_BT_ON)  /* B-T08: AVRCP's stand-in for the stack */
        quaver_bt_avrcp_sim_start();
#endif
    for (int i = 0; i < FAKES; i++)
    {
        struct fake_dev *f = &fake[i];
        if (!f->due || !TIME_AFTER(current_tick, f->due))
            continue;
        f->due = 0;
        switch (f->d.link)
        {
            case QUAVER_BT_CONNECTING:
                if (f->fails)
                {
                    f->d.link = QUAVER_BT_IDLE;
                    post(QUAVER_BT_EV_FAILED, &f->d, 0);
                }
                else
                {
                    f->d.link = QUAVER_BT_CONNECTED;
                    post(QUAVER_BT_EV_CONNECTED, &f->d, 0);
                }
                break;
            case QUAVER_BT_DISCONNECTING:
                f->d.link = QUAVER_BT_IDLE;
                post(QUAVER_BT_EV_DISCONNECTED, &f->d, 0);
                break;
            case QUAVER_BT_PAIRING:     /* the other side's number */
                post(QUAVER_BT_EV_CONFIRM, &f->d, 482913);
                break;
        }
    }
}

void quaver_bt_power(bool on)
{
    fake_init();
    if (on == (power == QUAVER_BT_ON || power == QUAVER_BT_TURNING_ON))
        return;
    power = on ? QUAVER_BT_TURNING_ON : QUAVER_BT_TURNING_OFF;
    power_due = current_tick + (on ? HZ * 6 / 5 : HZ / 2);
    if (!on)
    {
        for (int i = 0; i < FAKES; i++)
        {
            fake[i].d.link = QUAVER_BT_IDLE;
            fake[i].due = 0;
        }
        search_from = search_until = 0;
    }
    global_settings.quaver_bluetooth = on;
    settings_save();
}

int quaver_bt_power_state(void)
{
    fake_tick();
    return power;
}

int quaver_bt_devices(struct quaver_bt_device *out, int max)
{
    int n = 0;
    fake_tick();
    if (power != QUAVER_BT_ON)
        return 0;
    for (int pass = 0; pass < 2; pass++)        /* remembered ones first */
        for (int i = 0; i < FAKES && n < max; i++)
            if (fake[i].d.paired == !pass && found(&fake[i]))
                out[n++] = fake[i].d;
    return n;
}

void quaver_bt_search(bool on)
{
    fake_init();
    if (on && power == QUAVER_BT_ON)
    {
        if (!quaver_bt_searching())
        {
            search_from = current_tick;
            search_until = current_tick + HZ * 12;
        }
    }
    else if (!on)
        search_until = current_tick;
}

bool quaver_bt_searching(void)
{
    return search_from && power == QUAVER_BT_ON &&
           TIME_BEFORE(current_tick, search_until);
}

void quaver_bt_connect(const uint8_t *addr)
{
    struct fake_dev *f = fake_find(addr);
    if (!f || f->d.link != QUAVER_BT_IDLE)
        return;
    for (int i = 0; i < FAKES; i++)             /* one at a time */
        if (fake[i].d.link == QUAVER_BT_CONNECTED)
        {
            fake[i].d.link = QUAVER_BT_IDLE;
            post(QUAVER_BT_EV_DISCONNECTED, &fake[i].d, 0);
        }
    f->d.link = QUAVER_BT_CONNECTING;
    f->due = current_tick + (f->fails ? HZ * 2 : HZ * 6 / 5);
}

void quaver_bt_disconnect(const uint8_t *addr)
{
    struct fake_dev *f = fake_find(addr);
    if (!f || f->d.link != QUAVER_BT_CONNECTED)
        return;
    f->d.link = QUAVER_BT_DISCONNECTING;
    f->due = current_tick + HZ / 2;
}

void quaver_bt_forget(const uint8_t *addr)
{
    struct fake_dev *f = fake_find(addr);
    if (!f)
        return;
    f->d.paired = false;
    f->d.link = QUAVER_BT_IDLE;
    f->due = 0;
    f->found_at = 0;            /* found again at once, if searching */
}

void quaver_bt_pair(const uint8_t *addr)
{
    struct fake_dev *f = fake_find(addr);
    if (!f || f->d.paired || f->d.link != QUAVER_BT_IDLE)
        return;
    f->d.link = QUAVER_BT_PAIRING;
    f->due = current_tick + HZ * 4 / 5;
}

/* B-T16: the setting, kept for the session (the fake saves nothing) */
void quaver_bt_set_ear_pause(const uint8_t *addr, bool on)
{
    struct fake_dev *f = fake_find(addr);
    if (!f || !f->d.paired)
        return;
    f->d.ear_pause = on;
    post(QUAVER_BT_EV_CHANGED, NULL, 0);
    quaver_bt_aap_setting(addr, on);
}

bool quaver_bt_ear_pause(const uint8_t *addr)
{
    struct fake_dev *f = fake_find(addr);
    return !f || !f->d.paired || f->d.ear_pause;
}

void quaver_bt_confirm(const uint8_t *addr, bool yes)
{
    struct fake_dev *f = fake_find(addr);
    if (!f || f->d.link != QUAVER_BT_PAIRING)
        return;
    if (!yes)
    {
        f->d.link = QUAVER_BT_IDLE;
        return;
    }
    f->d.paired = true;         /* then it connects */
    f->d.link = QUAVER_BT_IDLE;
    quaver_bt_connect(addr);
}
#endif /* !QUAVER_BT_STACK */

/* --- the screen -------------------------------------------------------- */

enum row_kind { ROW_POWER, ROW_NOTE, ROW_HEADING, ROW_DEVICE, ROW_SEARCH };

#define ROWS (QUAVER_BT_DEVICES_MAX + 6)
static struct {
    struct quaver_bt_device dev[QUAVER_BT_DEVICES_MAX];
    int ndev;
    struct { uint8_t kind; int8_t dev; const char *text; } row[ROWS];
    int nrows;
    int power;
    bool searching;
    int dots;                   /* the searching heading's 0..3 dots */
    bool open;                  /* the screen shows */
} ui;

static void add(int kind, int dev, const char *text)
{
    if (ui.nrows < ROWS)
    {
        ui.row[ui.nrows].kind = kind;
        ui.row[ui.nrows].dev = dev;
        ui.row[ui.nrows].text = text;
        ui.nrows++;
    }
}

static void rows_build(void)
{
    int was = ui.power;
    ui.power = quaver_bt_power_state();
    if (ui.power == QUAVER_BT_ON && was != QUAVER_BT_ON && ui.open)
        quaver_bt_search(true);         /* just turned on here: look */
    ui.ndev = quaver_bt_devices(ui.dev, QUAVER_BT_DEVICES_MAX);
    ui.searching = quaver_bt_searching();
    ui.nrows = 0;
    add(ROW_POWER, -1, NULL);
    if (ui.power != QUAVER_BT_ON)
    {
        add(ROW_NOTE, -1, "Uses more battery while on");
        return;
    }
    add(ROW_HEADING, -1, "MY DEVICES");
    int mine = 0;
    for (int i = 0; i < ui.ndev; i++)
        if (ui.dev[i].paired)
        {
            add(ROW_DEVICE, i, NULL);
            mine++;
        }
    if (!mine)
        add(ROW_NOTE, -1, "None yet");
    add(ROW_HEADING, -1, NULL);         /* OTHER DEVICES, with the search */
    int other = 0;
    for (int i = 0; i < ui.ndev; i++)
        if (!ui.dev[i].paired)
        {
            add(ROW_DEVICE, i, NULL);
            other++;
        }
    if (!ui.searching)
    {
        if (!other)
            add(ROW_NOTE, -1, "None found");
        add(ROW_SEARCH, -1, "Search again");
    }
}

static bool selectable(int r)
{
    return r >= 0 && r < ui.nrows &&
           ui.row[r].kind != ROW_HEADING && ui.row[r].kind != ROW_NOTE;
}

static const char *link_text(const struct quaver_bt_device *d)
{
    switch (d->link)
    {
        case QUAVER_BT_CONNECTING:      return "Connecting\xe2\x80\xa6";
        case QUAVER_BT_CONNECTED:       return "Connected";
        case QUAVER_BT_DISCONNECTING:   return "Disconnecting\xe2\x80\xa6";
        case QUAVER_BT_PAIRING:         return "Pairing\xe2\x80\xa6";
    }
    return d->paired ? "Not connected" : NULL;
}

static const char *power_text(int p)
{
    switch (p)
    {
        case QUAVER_BT_ON:              return str(LANG_ON);
        case QUAVER_BT_TURNING_ON:      return "Turning on\xe2\x80\xa6";
        case QUAVER_BT_TURNING_OFF:     return "Turning off\xe2\x80\xa6";
    }
    return str(LANG_OFF);
}

static const char *row_name(int r, void *data, char *buf, size_t size)
{
    (void)data;
    if (r < 0 || r >= ui.nrows)
        return "";
    switch (ui.row[r].kind)
    {
        case ROW_POWER:
            snprintf(buf, size, "%s: %s", str(LANG_QUAVER_BLUETOOTH),
                     power_text(ui.power));
            return buf;
        case ROW_HEADING:
            if (ui.row[r].text)
                return ui.row[r].text;
            snprintf(buf, size, "OTHER DEVICES%s%.*s",
                     ui.searching ? " \xc2\xb7 SEARCHING" : "",
                     ui.searching ? ui.dots : 0, "...");
            return buf;
        case ROW_DEVICE:
        {
            const struct quaver_bt_device *d = &ui.dev[ui.row[r].dev];
            const char *s = link_text(d);
            if (!s)
                return d->name;
            snprintf(buf, size, "%s: %s", d->name, s);
            return buf;
        }
    }
    return ui.row[r].text;
}

/* B1-T83's faint mark: hold OK forgets a remembered device */
static bool row_has_options(const struct gui_synclist *l, int item,
                            const void *data)
{
    (void)l; (void)data;
    return item >= 0 && item < ui.nrows && ui.row[item].kind == ROW_DEVICE &&
           ui.dev[ui.row[item].dev].paired;
}

/* the selection again after the rows changed: the same device (or row
 * kind), else the nearest row that can be selected */
static int reselect(int old_kind, const uint8_t *old_addr, int old_row)
{
    for (int r = 0; r < ui.nrows; r++)
    {
        if (ui.row[r].kind != old_kind)
            continue;
        if (old_kind != ROW_DEVICE ||
            !memcmp(ui.dev[ui.row[r].dev].addr, old_addr, 6))
            return r;
    }
    if (old_row >= ui.nrows)            /* the list got shorter */
        old_row = ui.nrows - 1;
    for (int d = 0; d < ui.nrows; d++)
    {
        if (selectable(old_row - d))
            return old_row - d;
        if (selectable(old_row + d))
            return old_row + d;
    }
    return 0;
}

static void refresh(struct gui_synclist *l)
{
    int sel = gui_synclist_get_sel_pos(l);
    int kind = sel >= 0 && sel < ui.nrows ? ui.row[sel].kind : ROW_POWER;
    uint8_t addr[6] = { 0 };
    if (kind == ROW_DEVICE)
        memcpy(addr, ui.dev[ui.row[sel].dev].addr, 6);
    rows_build();
    gui_synclist_set_nb_items(l, ui.nrows);
    gui_synclist_select_item(l, reselect(kind, addr, sel));
}

/* a toast or a question for each event */
static void events_show(void)
{
    struct quaver_bt_event ev;
    while (event_take(&ev))
    {
        switch (ev.kind)
        {
            case QUAVER_BT_EV_CONNECTED:
                splashf(HZ * 2, "Connected to %s", ev.name);
                break;
            case QUAVER_BT_EV_DISCONNECTED:
                splashf(HZ * 2, "Disconnected from %s", ev.name);
                break;
            case QUAVER_BT_EV_FAILED:
                splashf(HZ * 2, "Couldn't connect to %s", ev.name);
                break;
            case QUAVER_BT_EV_ON_FAILED:    /* B-T13: the step, "patch" */
                splashf(HZ * 3, "Bluetooth couldn't start (%s)", ev.name);
                break;
            case QUAVER_BT_EV_CONFIRM:
            {
                /* numeric comparison: both sides show the same six
                 * digits, in two threes as phones show them */
                char q[QUAVER_BT_NAME_MAX + 32];
                snprintf(q, sizeof(q), "Does %s show %03lu %03lu?", ev.name,
                         (unsigned long)(ev.passkey / 1000 % 1000),
                         (unsigned long)(ev.passkey % 1000));
                quaver_bt_confirm(ev.addr, yesno_pop(q));
                break;
            }
        }
    }
}

/* B-T16: hold OK on AirPods or Beats: their options, a small list
 *   Pause when an AirPod is removed: On     OK turns it off and on
 *   Forget…                                 asks, as hold OK did */
static struct {
    uint8_t addr[6];
    char name[QUAVER_BT_NAME_MAX];
    bool ear_pause;
} opt;

static const char *opt_row_name(int r, void *data, char *buf, size_t size)
{
    (void)data;
    if (r == 0)
    {
        snprintf(buf, size, "Pause when an AirPod is removed: %s",
                 str(opt.ear_pause ? LANG_ON : LANG_OFF));
        return buf;
    }
    return "Forget\xe2\x80\xa6";
}

static bool forget_asked(const uint8_t *addr, const char *name)
{
    char q[QUAVER_BT_NAME_MAX + 16];
    snprintf(q, sizeof(q), "Forget %s?", name);
    if (!yesno_pop(q))
        return false;
    quaver_bt_forget(addr);
    return true;
}

static int opt_action(int action, struct gui_synclist *l)
{
    if (action != ACTION_STD_OK)
        return action;
    if (gui_synclist_get_sel_pos(l) == 0)
    {
        opt.ear_pause = !opt.ear_pause;
        quaver_bt_set_ear_pause(opt.addr, opt.ear_pause);
        return ACTION_REDRAW;
    }
    return forget_asked(opt.addr, opt.name) ? ACTION_STD_CANCEL
                                            : ACTION_REDRAW;
}

static void device_options(const struct quaver_bt_device *d)
{
    struct simplelist_info info;
    memcpy(opt.addr, d->addr, 6);
    strmemccpy(opt.name, d->name, sizeof(opt.name));
    opt.ear_pause = d->ear_pause;
    simplelist_info_init(&info, opt.name, 2, NULL);
    info.get_name = opt_row_name;
    info.action_callback = opt_action;
    info.selection = 0;
    simplelist_show_list(&info);
}

static int row_action(int action, struct gui_synclist *l)
{
    int sel = gui_synclist_get_sel_pos(l);
    switch (action)
    {
        case ACTION_STD_OK:
            if (sel < 0 || sel >= ui.nrows)
                break;
            switch (ui.row[sel].kind)
            {
                case ROW_POWER:
                    quaver_bt_power(ui.power != QUAVER_BT_ON &&
                                    ui.power != QUAVER_BT_TURNING_ON);
                    break;
                case ROW_SEARCH:
                    quaver_bt_search(true);
                    break;
                case ROW_DEVICE:
                {
                    const struct quaver_bt_device *d = &ui.dev[ui.row[sel].dev];
                    if (!d->paired)
                        quaver_bt_pair(d->addr);
                    else if (d->link == QUAVER_BT_CONNECTED)
                        quaver_bt_disconnect(d->addr);
                    else if (d->link == QUAVER_BT_IDLE)
                        quaver_bt_connect(d->addr);
                    break;
                }
            }
            refresh(l);
            return ACTION_REDRAW;
        case ACTION_STD_CONTEXT:                /* hold OK: forget */
            if (row_has_options(l, sel, NULL))
            {
                const struct quaver_bt_device *d = &ui.dev[ui.row[sel].dev];
                if (d->apple)                   /* B-T16: their options */
                    device_options(d);
                else
                    forget_asked(d->addr, d->name);
                refresh(l);
            }
            return ACTION_REDRAW;
        case ACTION_STD_NEXT:
        case ACTION_STD_NEXTREPEAT:
        case ACTION_STD_PREV:
        case ACTION_STD_PREVREPEAT:
        {
            /* over the headings and notes, the way the wheel went (wrapping
             * as the list does); none there: back where it was */
            if (selectable(sel))
                break;
            int dir = (action == ACTION_STD_NEXT ||
                       action == ACTION_STD_NEXTREPEAT) ? 1 : -1;
            int r = sel;
            for (int n = 0; n < ui.nrows; n++)
            {
                r = (r + dir + ui.nrows) % ui.nrows;
                if (selectable(r))
                    break;
            }
            gui_synclist_select_item(l, r);
            return ACTION_REDRAW;
        }
        case ACTION_NONE:                       /* four times a second */
        case ACTION_REDRAW:
            ui.dots = (ui.dots + 1) % 4;
            refresh(l);
            if (ev_count)
            {
                /* B-T12: the rows on the screen first, then the toast
                 * over them. The toast updates only its own strip, so a
                 * row drawn but not yet shown stays "Pairing…" above
                 * "Connected to …" until the toast has gone */
                gui_synclist_draw(l);
                FOR_NB_SCREENS(i)
                    screens[i].update();
                events_show();
                refresh(l);                     /* what a question changed */
            }
            return ACTION_REDRAW;
    }
    return action;
}

int quaver_bt_screen(void)
{
    struct simplelist_info info;

    ui.power = QUAVER_BT_OFF;
    ui.open = true;
    rows_build();                       /* on: looks for others while it shows */
    simplelist_info_init(&info, str(LANG_QUAVER_BLUETOOTH), ui.nrows, NULL);
    info.get_name = row_name;
    info.action_callback = row_action;
    info.timeout = HZ / 4;
    info.selection = 0;                 /* on the switch */
    quaver_list_options_bind(NULL, row_has_options, (const void *)row_action);
    bool usb = simplelist_show_list(&info);
    ui.open = false;
    quaver_bt_search(false);
    if (usb || quaver_home_take())
        return GO_TO_ROOT;
    if (info.selection == -2)           /* hold BACK: Now Playing */
    {
        quaver_hold_back_take();
        return GO_TO_WPS;
    }
    return 0;
}

/* Settings' row: "Bluetooth: Off", "On" or "Connected to …" */
const char *quaver_bt_menu_text(char *buf, size_t size)
{
    const char *state = power_text(quaver_bt_power_state());
    struct quaver_bt_device dev[QUAVER_BT_DEVICES_MAX];
    int n = quaver_bt_devices(dev, QUAVER_BT_DEVICES_MAX);
    for (int i = 0; i < n; i++)
        if (dev[i].link == QUAVER_BT_CONNECTED)
        {
            snprintf(buf, size, "%s: Connected to %s",
                     str(LANG_QUAVER_BLUETOOTH), dev[i].name);
            return buf;
        }
    snprintf(buf, size, "%s: %s", str(LANG_QUAVER_BLUETOOTH), state);
    return buf;
}

#endif /* QUAVER_BLUETOOTH */

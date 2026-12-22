/***************************************************************************
 * Quaver: Battery care, a charge limit while plugged in (DB-T09)
 *
 * With Settings > Behaviour > Power & battery > Battery Care on (off by
 * default), charging stops at the limit and starts again 5% below it, so a
 * player left plugged in overnight isn't held at 100%.
 *
 * Stock Rockbox can only lower the charge current, to 100 mA. This file
 * writes the PMU's own charger-enable bit instead, with the exported
 * register calls: the drivers and the power code are unchanged, and stock's
 * current setting (the low 4 bits of another field) doesn't touch the bit.
 *
 * Whether the bit outlives a restart isn't known, so it's taken that it
 * does: charging is turned back on at every boot (quaver_battery_boot(),
 * before the settings load), when the cable goes, when USB mode ends, at
 * power off and reboot,
 * and whenever the setting is off, the battery is low or its reading makes
 * no sense.
 *
 * The work is done by a small thread that exists only while the setting is
 * on. Part 1, the decisions, builds on its own for the host test in
 * tools/quaver-battery-test (QUAVER_BATTERY_HOST_TEST). DESIGN.md, "Battery
 * care", has the rules and why.
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 ****************************************************************************/

#ifdef QUAVER_BATTERY_HOST_TEST
#include <stdbool.h>
#include <stdint.h>
#include <stddef.h>
#else
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "thread.h"
#include "file.h"
#include "dir.h"
#include "power.h"
#include "powermgmt.h"
#include "settings.h"
#include "timefuncs.h"
#include "usb.h"
#include "list.h"
#include "action.h"
#include "lang.h"
#include "quaver.h"
#if defined(EROS_QN) && !defined(SIMULATOR)
#include "i2c-async.h"
#include "axp-192.h"
#include "axp-2101.h"
#include "power-erosqnative.h"
#define QVBC_HW
#endif
#endif

/* ======================================================================
 * Part 1: when to charge (no Rockbox APIs). Times are in seconds.
 * ====================================================================== */

#if defined(SIMULATOR) && !defined(QUAVER_BATTERY_HOST_TEST)
#define QVBC_MIN_SWITCH 10 /* to see it happen */
#endif
#ifndef QVBC_MIN_SWITCH
/* The shortest time between two switches, and so how long charging is
 * paused before the reading is believed: most readings come from the
 * battery's voltage, which is higher while it charges and takes minutes to
 * settle (stock's average is over a minute too) */
#define QVBC_MIN_SWITCH (10 * 60)
#endif
#define QVBC_RESUME     5       /* charge again this far under the limit */
#define QVBC_NEAR       2       /* near enough to the limit to hold: the
                                   shortest charge adds about 6% */
#define QVBC_LOW        30      /* never hold under this % ... */
#define QVBC_LOW_MV     3600    /* ... or this voltage, whatever the % */
#define QVBC_MIN_MV     3000    /* a reading outside these is no reading */
#define QVBC_MAX_MV     4400
#define QVBC_LIFT_AFTER (60 * 60)   /* the lift ends this long after the
                                       briefing, if nothing newer came */

enum qvbc_state {
    QVBC_IDLE = 0,              /* off, or not plugged in */
    QVBC_CHARGE,
    QVBC_SETTLE,                /* paused, for a true reading */
    QVBC_HOLD,
    QVBC_FAILED,                /* it charges with the charger off: leave it
                                   alone until it's unplugged */
};

struct qvbc {
    int state;
    long switched;              /* when the charger last went on or off */
    bool ever;                  /* it has */
};

struct qvbc_in {
    int limit;                  /* %, 0: the setting is off */
    bool plugged;
    bool charging;              /* the PMU says it's charging */
    bool lift;                  /* topping up before a briefing */
    int level;                  /* %, -1: unknown */
    int mv;
};

static bool qvbc_off(const struct qvbc *b) /* is the charger to be off? */
{
    return b->state == QVBC_SETTLE || b->state == QVBC_HOLD;
}

static const char *qvbc_to(struct qvbc *b, int state, long now, const char *why)
{
    bool was = qvbc_off(b);
    b->state = state;
    if (qvbc_off(b) != was)
    {
        b->switched = now;
        b->ever = true;
    }
    return why;
}

/* The next state; returns why it changed, NULL when it didn't. Everything
 * that ends a pause for safety does so at once; only the limit itself waits
 * for QVBC_MIN_SWITCH. */
static const char *qvbc_step(struct qvbc *b, long now, const struct qvbc_in *in)
{
    bool waited = !b->ever || now - b->switched >= QVBC_MIN_SWITCH;

    if (!in->limit || !in->plugged)
        return b->state == QVBC_IDLE ? NULL :
               qvbc_to(b, QVBC_IDLE, now, in->limit ? "unplugged" : "turned off");
    if (b->state == QVBC_IDLE)
        return qvbc_to(b, QVBC_CHARGE, now, "plugged in");
    if (b->state == QVBC_FAILED)
        return NULL;

    const char *must = NULL;
    if (in->level < 0 || in->level > 100 ||
        in->mv < QVBC_MIN_MV || in->mv > QVBC_MAX_MV)
        must = "no battery reading";
    else if (in->level < QVBC_LOW || in->mv < QVBC_LOW_MV)
        must = "battery low";
    else if (in->lift)
        must = "topping up for the briefing";
    if (must)
        return qvbc_off(b) ? qvbc_to(b, QVBC_CHARGE, now, must) : NULL;

    switch (b->state)
    {
        case QVBC_CHARGE:
            if (in->level >= in->limit && waited)
                return qvbc_to(b, QVBC_SETTLE, now, "paused to measure");
            break;
        case QVBC_SETTLE:
            if (!waited)
                break;
            if (in->charging)
                return qvbc_to(b, QVBC_FAILED, now, "FAILED: still charging");
            if (in->level >= in->limit - QVBC_NEAR)
                return qvbc_to(b, QVBC_HOLD, now, "holding");
            return qvbc_to(b, QVBC_CHARGE, now, "under the limit");
        case QVBC_HOLD:
            if (in->charging)
                return qvbc_to(b, QVBC_FAILED, now, "FAILED: still charging");
            if (in->level <= in->limit - QVBC_RESUME && waited)
                return qvbc_to(b, QVBC_CHARGE, now, "5% under the limit");
            break;
    }
    return NULL;
}

/* How long before the briefing the limit lifts: 90 minutes from 80% or
 * more; a lower limit has further to go, at about 450 mA */
static long qvbc_lead(int limit)
{
    return (90 + (limit < 80 ? (80 - limit) * 3 : 0)) * 60L;
}

/* left: seconds to the briefing, negative once it's past */
static bool qvbc_lift(long left, int limit)
{
    return left <= qvbc_lead(limit) && left > -(long)QVBC_LIFT_AFTER;
}

#ifndef QUAVER_BATTERY_HOST_TEST
/* ======================================================================
 * Part 2: the PMU's charger-enable bit
 * ====================================================================== */

#ifdef QVBC_HW
/* AXP192: REG 33H bit 7 (Linux: AXP20X_CHRG_CTRL1_ENABLE).
 * AXP2101: REG 18H bit 1, the cell battery charge enable. */
static bool charger_bit(int *reg, int *bit)
{
    switch (eros_qn_pmu_type)
    {
        case EROS_QN_PMU_AXP192:
            *reg = AXP192_REG_CHARGECONTROL1;
            *bit = 7;
            return true;
        case EROS_QN_PMU_AXP2101:
            *reg = AXP2101_REG_PERIPHERALCTRL;
            *bit = 1;
            return true;
    }
    return false; /* not a PMU we know: never touched */
}

/* Turns the charger on or off; false: it couldn't, or it didn't take. The
 * register is only written when the bit isn't right already. */
static bool charger_set(bool on)
{
    int reg, bit, v;

    if (!charger_bit(&reg, &bit))
        return false;
    for (int tries = 0; tries < 3; tries++)
    {
        v = i2c_reg_read1(AXP_PMU_BUS, AXP_PMU_ADDR, reg);
        if (v >= 0 && !!(v & (1 << bit)) == on)
            return true;
        if (v >= 0)
            i2c_reg_setbit1(AXP_PMU_BUS, AXP_PMU_ADDR, reg, bit, on, NULL);
    }
    return false;
}

/* the bit as it is now: 1 on, 0 off, -1 can't be read */
static int charger_get(void)
{
    int reg, bit, v;

    if (!charger_bit(&reg, &bit))
        return -1;
    v = i2c_reg_read1(AXP_PMU_BUS, AXP_PMU_ADDR, reg);
    return v < 0 ? -1 : (v >> bit) & 1;
}

static const char *pmu_name(void)
{
    return eros_qn_pmu_type == EROS_QN_PMU_AXP192 ? "AXP192" :
           eros_qn_pmu_type == EROS_QN_PMU_AXP2101 ? "AXP2101" : "unknown PMU";
}

/* The AXP192's charging flag is only the current's direction, which can be
 * wrong when there's next to none, so there it takes a real current too */
static bool charging_now(void)
{
    return charging_state() &&
           (eros_qn_pmu_type != EROS_QN_PMU_AXP192 ||
            axp192_adc_read(AXP192_ADC_CHARGE_CURRENT) > 20);
}

/* for the log: mA into and out of the battery; -1: the PMU can't say */
static void currents(int *in, int *out)
{
    *in = *out = -1;
    if (eros_qn_pmu_type == EROS_QN_PMU_AXP192)
    {
        *in = axp192_adc_read(AXP192_ADC_CHARGE_CURRENT);
        *out = axp192_adc_read(AXP192_ADC_DISCHARGE_CURRENT);
    }
}
#else /* the sim, or another player */
#ifdef SIMULATOR
static bool sim_on = true;
static bool charger_set(bool on)
{
    sim_on = on;
    return true;
}
static int charger_get(void) { return sim_on; }
#else
static bool charger_set(bool on)
{
    return on; /* can't be turned off */
}
static int charger_get(void) { return -1; }
#endif
static bool charging_now(void) { return charging_state(); }
static const char *pmu_name(void) { return "sim"; }
static void currents(int *in, int *out) { *in = *out = -1; }
#endif

void quaver_battery_boot(void)
{
    charger_set(true);
}

/* ======================================================================
 * Part 3: the thread
 * ====================================================================== */

#define LOG_FILE  QUAVER_DATA_DIR "/battery-care.log"
#define LOG_OLD   QUAVER_DATA_DIR "/battery-care.old.log"
#define LOG_MAX   (16 * 1024)   /* then it becomes the .old one */
#define LOG_LINES 64            /* kept while the computer has the card */
#define LOG_LINE  96
#define LOG_EVERY (15 * 60)     /* a reading this often while plugged in */

#define SIM_FILE  QUAVER_DATA_DIR "/battery-sim"

static long stack[(DEFAULT_STACK_SIZE + 0x1000) / sizeof(long)];
static struct event_queue queue SHAREDBSS_ATTR;
static bool running;
static struct qvbc care;
/* at the user interface's priority, so that a power off doesn't overtake it;
 * it sleeps nearly all the time */

/* the next briefing (quaver_battery_next_briefing) */
static bool next_set;
static long next_tick;

static char lines[LOG_LINES][LOG_LINE];
static int line_first, line_count;

static void log_add(const char *what, const struct qvbc_in *in)
{
    char *l = lines[(line_first + line_count) % LOG_LINES];
    struct tm *tm = get_time();
    int cin, cout;

    if (line_count < LOG_LINES)
        line_count++;
    else
        line_first = (line_first + 1) % LOG_LINES; /* the oldest goes */
    currents(&cin, &cout);
    snprintf(l, LOG_LINE, "%04d-%02d-%02d %02d:%02d:%02d %d%% %dmV%s in=%d out=%d %s\n",
             tm->tm_year + 1900, tm->tm_mon + 1, tm->tm_mday,
             tm->tm_hour, tm->tm_min, tm->tm_sec, in->level, in->mv,
             in->charging ? " charging" : "", cin, cout, what);
}

/* Only while the card is ours */
static void log_write(void)
{
    int fd;

    if (!line_count)
        return;
    if (!dir_exists(QUAVER_DATA_DIR))
        mkdir(QUAVER_DATA_DIR);
    fd = open(LOG_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    if (fd >= 0 && lseek(fd, 0, SEEK_END) > LOG_MAX)
    {
        close(fd);
        remove(LOG_OLD);
        rename(LOG_FILE, LOG_OLD);
        fd = open(LOG_FILE, O_WRONLY | O_CREAT | O_APPEND, 0666);
    }
    if (fd < 0)
        return;
    for (; line_count; line_count--)
    {
        write(fd, lines[line_first], strlen(lines[line_first]));
        line_first = (line_first + 1) % LOG_LINES;
    }
    close(fd);
}

static void read_in(struct qvbc_in *in)
{
    in->limit = global_settings.quaver_battery_care;
    in->plugged = (power_input_status() & POWER_INPUT_CHARGER) != 0;
    in->charging = charging_now();
    in->level = battery_level();
    in->mv = battery_voltage();
#ifdef SIMULATOR
    /* "PLUGGED LEVEL MILLIVOLTS", as the test wants them */
    char b[32];
    int fd = open(SIM_FILE, O_RDONLY), n = fd >= 0 ? read(fd, b, sizeof(b) - 1) : 0;
    if (fd >= 0)
        close(fd);
    if (n > 0)
    {
        char *p = b;
        b[n] = '\0';
        in->plugged = atoi(p) != 0;
        if ((p = strchr(p, ' ')))
            in->level = atoi(++p);
        if (p && (p = strchr(p, ' ')))
            in->mv = atoi(p + 1);
        in->charging = in->plugged && sim_on;
    }
#endif
    in->lift = false;
    if (next_set)
    {
        long left = (next_tick - current_tick) / HZ;
        if (left <= -(long)QVBC_LIFT_AFTER)
            next_set = false;
        else
            in->lift = qvbc_lift(left, in->limit);
    }
}

static void battery_thread(void)
{
    struct qvbc_in in;
    struct queue_event ev;
    bool card = true;           /* the card is ours, not the computer's */
    bool usb_over = false;      /* USB mode has just ended */
    long sampled = current_tick;
    static char what[48];

    while (1)
    {
        read_in(&in);
        const char *why = qvbc_step(&care, current_tick / HZ, &in);
        if (usb_over && qvbc_off(&care)) /* still plugged in, maybe */
            why = qvbc_to(&care, QVBC_CHARGE, current_tick / HZ, "USB mode ended");
        usb_over = false;
        bool off = qvbc_off(&care);

        if (!charger_set(!off) && off)
        {
            /* it can't be turned off: leave it on until it's unplugged */
            charger_set(true);
            qvbc_to(&care, QVBC_FAILED, current_tick / HZ, NULL);
            why = "FAILED: the PMU didn't take it";
        }
        if (why)
        {
            snprintf(what, sizeof(what), "%s (%s, limit %d)", why, pmu_name(), in.limit);
            log_add(what, &in);
            sampled = current_tick;
        }
        else if (care.state != QVBC_IDLE &&
                 TIME_AFTER(current_tick, sampled + LOG_EVERY * HZ))
        {
            log_add(off ? "charger off" : "charger on", &in);
            sampled = current_tick;
        }
        if (card)
            log_write();
        if (!in.limit && charger_set(true))
            break; /* not before charging is on again */

        queue_wait_w_tmo(&queue, &ev, off ? HZ : HZ * 5);
        switch (ev.id)
        {
            case SYS_USB_CONNECTED:
                card = false;
                usb_acknowledge(SYS_USB_CONNECTED_ACK, ev.data);
                break;
            case SYS_USB_DISCONNECTED:
                card = true;
                usb_over = true;
                break;
            case SYS_POWEROFF:
            case SYS_REBOOT:
                /* on again, and nothing more: the player is closing down */
                charger_set(true);
                care.state = QVBC_IDLE;
                while (1)
                {
                    queue_wait(&queue, &ev);
                    if (ev.id == SYS_USB_CONNECTED)
                        usb_acknowledge(SYS_USB_CONNECTED_ACK, ev.data);
                }
        }
    }
    /* turned off: the charger is on again; nothing is left running. USB
     * waits for every queue's answer, so none may go with one unanswered */
    while (!queue_empty(&queue))
    {
        queue_wait(&queue, &ev);
        if (ev.id == SYS_USB_CONNECTED)
            usb_acknowledge(SYS_USB_CONNECTED_ACK, ev.data);
    }
    queue_delete(&queue);
    running = false;
}

void quaver_battery_check(void)
{
    if (running || !global_settings.quaver_battery_care)
        return;
    queue_init(&queue, true);
    running = true;
    if (!create_thread(battery_thread, stack, sizeof(stack), 0,
                       "battery care" IF_PRIO(, PRIORITY_USER_INTERFACE)
                       IF_COP(, CPU)))
    {
        queue_delete(&queue); /* no room: it charges as stock */
        running = false;
    }
}

int quaver_battery_holding(void)
{
    return running && care.state == QVBC_HOLD ?
           global_settings.quaver_battery_care : 0;
}

void quaver_battery_next_briefing(uint32_t secs)
{
    if (!secs)
        return; /* the block doesn't say */
    next_set = secs <= QUAVER_BATTERY_NEXT_MAX;
    if (next_set)
        next_tick = current_tick + (long)secs * HZ;
}

/* Settings > Behaviour > Power & battery > Battery Care > Status: what it's
 * doing and what the PMU says, twice a second. A readout for testing, so it
 * isn't translated. Plugged into a charger, or with USB Mode on charging
 * only: the USB screen covers it otherwise. */
enum { ST_STATE, ST_BIT, ST_IN, ST_BATTERY, /* the first four show together */
       ST_PMU, ST_OUT, ST_POWER, ST_NEXT, ST_COUNT };

static const char *status_line(int item, void *data, char *buf, size_t size)
{
    static const char * const states[] = {
        [QVBC_IDLE] = "Not plugged in", [QVBC_CHARGE] = "Charging",
        [QVBC_SETTLE] = "Paused to measure", [QVBC_HOLD] = "Holding",
        [QVBC_FAILED] = "Can't stop charging",
    };
    struct qvbc_in in;
    int ma[2], bit;

    (void)data;
    switch (item)
    {
        case ST_STATE:
            read_in(&in);
            if (!in.limit)
                return "State: Off";
            snprintf(buf, size, "State: %s (limit %d%%)",
                     care.state == QVBC_CHARGE && in.lift ?
                     "Topping up" : states[care.state], in.limit);
            break;
        case ST_PMU:
            snprintf(buf, size, "PMU: %s", pmu_name());
            break;
        case ST_BIT:
            bit = charger_get();
            snprintf(buf, size, "Charger bit: %s",
                     bit < 0 ? "can't read" : bit ? "on" : "off");
            break;
        case ST_IN:
        case ST_OUT:
            currents(&ma[0], &ma[1]);
            bit = ma[item == ST_OUT];
            if (bit < 0)
                snprintf(buf, size, "%s current: not measured",
                         item == ST_IN ? "Charge" : "Discharge");
            else
                snprintf(buf, size, "%s current: %d mA",
                         item == ST_IN ? "Charge" : "Discharge", bit);
            break;
        case ST_BATTERY:
            read_in(&in);
            snprintf(buf, size, "Battery: %d mV, %d%%", in.mv, in.level);
            break;
        case ST_POWER:
            read_in(&in);
            snprintf(buf, size, "Power: %s, %s", in.plugged ? "plugged in" : "battery",
                     in.charging ? "charging" : "not charging");
            break;
        case ST_NEXT:
            if (next_set && TIME_BEFORE(current_tick, next_tick))
            {
                long mins = (next_tick - current_tick) / HZ / 60;
                snprintf(buf, size, "Next briefing: in %ld:%02ld", mins / 60, mins % 60);
            }
            else
                return "Next briefing: not known";
            break;
    }
    return buf;
}

static int status_action(int action, struct gui_synclist *lists)
{
    (void)lists;
    return action == ACTION_NONE ? ACTION_REDRAW : action;
}

int quaver_battery_status(void)
{
    struct simplelist_info info;

    simplelist_info_init(&info, str(LANG_QUAVER_BATTERY_STATUS), ST_COUNT, NULL);
    info.get_name = status_line;
    info.action_callback = status_action;
    info.timeout = HZ / 2;
    return simplelist_show_list(&info);
}

const char *quaver_battery_format(char *buf, size_t size, int val, const char *unit)
{
    (void)unit;
    if (!val)
        return str(LANG_OFF);
    snprintf(buf, size, "%d%%", val);
    return buf;
}
#endif /* !QUAVER_BATTERY_HOST_TEST */

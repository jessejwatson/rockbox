/* Quaver (B-T07): a simulated Bluetooth stack for the simulator, built with
 * QUAVER_BT_SIM_STACK. It stands in for the stack's GAP side and its on/off
 * (on the player: apps/quaver_bt_gap.c over Bluedroid, and quaver_bt.c's
 * lifecycle), so the real device manager (apps/quaver_bt_devices.c), its
 * reconnect policy and its file run behind B-T02's screen, in real time.
 *
 * The world, each device showing a part of the policy:
 *   AirPods Pro       pairs with Just Works (they've no screen). Busy
 *                     with a phone: the first page times out, the
 *                     second connects. Connected 90 s, the link is lost
 *                     (supervision timeout); the reconnect brings it back.
 *   Car Audio         out of range: every page times out (10 s): a
 *                     connect gives up after three tries.
 *   JBL Flip 5        pairs with numeric comparison (482 913).
 *   Sony WH-1000XM4   pairs with Just Works (no number to compare).
 *   Bose SoundLink    pairs with numeric comparison (113 520).
 * The search finds them over about 4 s and ends after 10 s. A pairing
 * makes a bond the simulated stack remembers until forgotten, so turning
 * Bluetooth off and on again shows the reconnect at power on.
 */

#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "thread.h"
#include "settings.h"
#include "string-extra.h"
#include "quaver.h"

#if defined(QUAVER_BLUETOOTH) && defined(SIMULATOR) && defined(QUAVER_BT_SIM_STACK)

enum behaviour { BUSY_THEN_DROPS, AWAY, NUMERIC, JUST_WORKS };

static struct sim_dev {
    uint8_t addr[6];
    const char *name;
    int8_t rssi;
    uint8_t behaviour;
    uint32_t passkey;
    long found_after;           /* into a search */
    /* the simulated state */
    bool bonded;
    bool connected;
    int pages;                  /* pages since the last connection */
} sim[] = {
    { {0x10,0x94,0xbb,0x01,0x02,0x03}, "AirPods Pro",     -48, BUSY_THEN_DROPS, 0,      HZ / 2, false, false, 0 },
    { {0x00,0x1a,0x7d,0x11,0x22,0x33}, "Car Audio",       -90, AWAY,            0,      HZ * 3, false, false, 0 },
    { {0xa4,0x77,0x58,0x44,0x55,0x66}, "JBL Flip 5",      -60, NUMERIC,    482913,      HZ * 6 / 5, false, false, 0 },
    { {0x38,0x18,0x4c,0x77,0x88,0x99}, "Sony WH-1000XM4", -55, JUST_WORKS,      0,      HZ * 5 / 2, false, false, 0 },
    { {0x04,0x52,0xc7,0xaa,0xbb,0xcc}, "Bose SoundLink",  -75, NUMERIC,    113520,      HZ * 4, false, false, 0 },
};
#define SIMS ((int)(sizeof(sim) / sizeof(sim[0])))

/* what the simulated stack will say, and when */
#define PENDING 16
static struct {
    long due;                   /* 0: free */
    struct quaver_bt_gap_event ev;
} pending[PENDING];

static struct mutex mtx;
static struct event_queue queue;
static unsigned int thread_id;
static long stack[DEFAULT_STACK_SIZE * 2 / sizeof(long)];
static bool connectable;
static int power = -1;          /* enum quaver_bt_power; -1 not read */
static long power_due;
static int searching;           /* 0 no; else the found count */
static long search_start;
static int pairing = -1;        /* the device being paired */

static struct sim_dev *sim_find(const uint8_t *a)
{
    for (int i = 0; i < SIMS; i++)
        if (!memcmp(sim[i].addr, a, 6))
            return &sim[i];
    return NULL;
}

/* say something in ticks (mtx held) */
static void later(long ticks, int kind, const struct sim_dev *d, int reason)
{
    for (int i = 0; i < PENDING; i++)
    {
        if (pending[i].due)
            continue;
        struct quaver_bt_gap_event *ev = &pending[i].ev;
        memset(ev, 0, sizeof(*ev));
        ev->kind = kind;
        if (d)
        {
            memcpy(ev->addr, d->addr, 6);
            strmemccpy(ev->name, d->name, sizeof(ev->name));
            ev->rssi = d->rssi;
            ev->num = d->passkey;
            /* no screen of their own: nothing to compare */
            ev->just_works = d->behaviour == JUST_WORKS || !d->passkey;
        }
        ev->reason = reason;
        pending[i].due = current_tick + MAX(ticks, 1);
        return;
    }
}

static void cancel(const struct sim_dev *d)
{
    for (int i = 0; i < PENDING; i++)
        if (pending[i].due && !memcmp(pending[i].ev.addr, d->addr, 6))
            pending[i].due = 0;
}

/* --- the GAP side's calls (the manager's mutex held) -------------------- */

static void g_connectable(bool on) { connectable = on; }

static void g_discover(bool on)
{
    mutex_lock(&mtx);
    for (int i = 0; i < PENDING; i++)
        if (pending[i].due && (pending[i].ev.kind == QUAVER_BT_GAP_FOUND ||
                               pending[i].ev.kind == QUAVER_BT_GAP_SEARCH_DONE))
            pending[i].due = 0;
    searching = on;
    if (on)
    {
        search_start = current_tick;
        for (int i = 0; i < SIMS; i++)
            if (!sim[i].bonded)
                later(sim[i].found_after, QUAVER_BT_GAP_FOUND, &sim[i], 0);
        later(10 * HZ, QUAVER_BT_GAP_SEARCH_DONE, NULL, 0);
    }
    mutex_unlock(&mtx);
}

static void g_connect(const uint8_t *a)
{
    struct sim_dev *d = sim_find(a);
    if (!d)
        return;
    mutex_lock(&mtx);
    if (!d->bonded)
    {
        /* pairing first: the confirmation, then the link */
        pairing = d - sim;
        later(HZ, QUAVER_BT_GAP_CONFIRM, d, 0);
    }
    else
    {
        d->pages++;
        switch (d->behaviour)
        {
        case AWAY:
            later(10 * HZ, QUAVER_BT_GAP_CONNECT_FAILED, d, 0x04);
            break;
        case BUSY_THEN_DROPS:
            if (d->pages == 1)  /* busy with a phone: no answer in time */
            {
                later(10 * HZ, QUAVER_BT_GAP_CONNECT_FAILED, d, 0x04);
                break;
            }
            /* fall through */
        default:
            later(HZ * 3 / 2, QUAVER_BT_GAP_CONNECTED, d, 0);
            break;
        }
    }
    mutex_unlock(&mtx);
}

static void g_disconnect(const uint8_t *a)
{
    struct sim_dev *d = sim_find(a);
    if (!d)
        return;
    mutex_lock(&mtx);
    cancel(d);
    if (d - sim == pairing)
        pairing = -1;
    if (d->connected)
        later(HZ / 2, QUAVER_BT_GAP_DISCONNECTED, d, 0x16);
    else    /* a page or a pairing cancelled */
        later(HZ / 4, QUAVER_BT_GAP_CONNECT_FAILED, d, 0x16);
    mutex_unlock(&mtx);
}

static void g_ssp_reply(const uint8_t *a, bool yes)
{
    struct sim_dev *d = sim_find(a);
    if (!d)
        return;
    mutex_lock(&mtx);
    if (d - sim == pairing)
    {
        pairing = -1;
        if (yes)
        {
            d->bonded = true;
            later(HZ / 2, QUAVER_BT_GAP_BONDED, d, 0);
            later(HZ * 3 / 2, QUAVER_BT_GAP_CONNECTED, d, 0);
        }
        else
            later(HZ / 2, QUAVER_BT_GAP_CONNECT_FAILED, d, 0x05);
    }
    mutex_unlock(&mtx);
}

static void g_remove_bond(const uint8_t *a)
{
    struct sim_dev *d = sim_find(a);
    if (d)
        d->bonded = false;
}

static const struct quaver_bt_gap_ops gap = {
    g_connectable, g_discover, g_connect, g_disconnect, g_ssp_reply,
    g_remove_bond, NULL,
};

/* --- the simulated stack's own thread: what's due ----------------------- */

static void thread(void)
{
    struct queue_event qev;
    for (;;)
    {
        queue_wait_w_tmo(&queue, &qev, HZ / 10);
        if (qev.id == 1)
            break;
        for (;;)
        {
            struct quaver_bt_gap_event ev;
            bool got = false;
            mutex_lock(&mtx);
            for (int i = 0; i < PENDING && !got; i++)
            {
                if (!pending[i].due || TIME_BEFORE(current_tick, pending[i].due))
                    continue;
                pending[i].due = 0;
                ev = pending[i].ev;
                got = true;
                struct sim_dev *d = sim_find(ev.addr);
                if (d && ev.kind == QUAVER_BT_GAP_CONNECTED)
                {
                    d->connected = true;
                    d->pages = 0;
                    if (d->behaviour == BUSY_THEN_DROPS)
                        later(90 * HZ, QUAVER_BT_GAP_DISCONNECTED, d, 0x08);
                }
                else if (d && ev.kind == QUAVER_BT_GAP_DISCONNECTED)
                    d->connected = false;
            }
            mutex_unlock(&mtx);
            if (!got)
                break;
            quaver_bt_devices_event(&ev);
        }
    }
    thread_exit();
}

const struct quaver_bt_gap_ops *quaver_bt_gap_start(void)
{
    mutex_init(&mtx);
    memset(pending, 0, sizeof(pending));
    pairing = -1;
    for (int i = 0; i < SIMS; i++)
        sim[i].connected = false, sim[i].pages = 0;
    queue_init(&queue, true);
    thread_id = create_thread(thread, stack, sizeof(stack), 0, "bt sim stack"
                              IF_PRIO(, PRIORITY_SYSTEM) IF_COP(, CPU));
    return thread_id ? &gap : NULL;
}

void quaver_bt_gap_stop(void)
{
    if (!thread_id)
        return;
    queue_post(&queue, 1, 0);
    thread_wait(thread_id);
    thread_id = 0;
    queue_delete(&queue);
    connectable = false;
}

/* --- on and off (on the player: quaver_bt.c's) -------------------------- */

void quaver_bt_power(bool on)
{
    int now = quaver_bt_power_state();
    if (on == (now == QUAVER_BT_ON || now == QUAVER_BT_TURNING_ON))
        return;
    if (on)
    {
        power = QUAVER_BT_TURNING_ON;   /* the controller's patch and reset */
        power_due = current_tick + HZ;
    }
    else
    {
        power = QUAVER_BT_TURNING_OFF;
        quaver_bt_devices_stop();
        power = QUAVER_BT_OFF;
    }
    global_settings.quaver_bluetooth = on;
    settings_save();
    struct quaver_bt_event ev = { .kind = QUAVER_BT_EV_CHANGED };
    quaver_bt_post(&ev);
}

int quaver_bt_power_state(void)
{
    if (power < 0)
    {
        power = QUAVER_BT_OFF;
        if (global_settings.quaver_bluetooth)
        {
            power = QUAVER_BT_TURNING_ON;
            power_due = current_tick;
        }
    }
    if (power == QUAVER_BT_TURNING_ON && TIME_AFTER(current_tick, power_due))
    {
        quaver_bt_devices_start();
        power = QUAVER_BT_ON;
        struct quaver_bt_event ev = { .kind = QUAVER_BT_EV_CHANGED };
        quaver_bt_post(&ev);
    }
    return power;
}

#endif

/* Quaver (B-T07): the device manager's GAP side over Bluedroid (B-T03), on
 * the player. It owns GAP: the callback, the scan mode (connectable, never
 * discoverable), security (Secure Simple Pairing, DisplayYesNo), the page
 * timeout, inquiry, the SSP answers and the bonds. It turns Bluedroid's
 * callbacks (on its BTC thread) into the manager's events
 * (quaver_bt_devices_event(), quaver.h), and its calls into Bluedroid's.
 *
 * What the manager needs and Bluedroid gives in pieces:
 *   - "connected" is A2DP open (quaver_bt_devices_a2dp_state(), from A2DP);
 *   - the HCI reason for a failure or a drop comes from GAP's ACL events
 *     (esp_bt_status_t keeps an HCI code as 0x100 | code) and from
 *     authentication ("key missing": Bluedroid has dropped the bond);
 *   - so when A2DP goes down, the event waits (up to 600 ms, tick()) for
 *     its ACL reason; with none, it was A2DP alone (reason 0), or for a
 *     connect that never opened, a page timeout.
 * Just Works comes to the app (B-T07's change in btc_dm.c) so the manager
 * can refuse a pairing nobody asked for. A legacy PIN request (headphones
 * from before 2.1) is answered "0000", for the pairing the user started.
 * A2DP's connect, disconnect and connection state are B-T08's
 * (apps/quaver_bt_av.c), which calls quaver_bt_devices_a2dp_state().
 */

#include <string.h>
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "debug.h"
#include "string-extra.h"
#include "quaver.h"

#if defined(QUAVER_BLUETOOTH) && defined(QUAVER_BT_STACK) && !defined(SIMULATOR)

#include "esp_bt_defs.h"
#include "esp_gap_bt_api.h"

#define PAGE_TIMEOUT_SLOTS  16000   /* 0.625 ms each: 10 s */
#define INQUIRY_LEN         8       /* 1.28 s each: 10.24 s */
#define REASON_WAIT         (HZ * 6 / 10)
#define HCI_PAGE_TIMEOUT    0x04
#define HCI_KEY_MISSING     0x06

/* what's known of each device in play: its A2DP and link, and a down
 * waiting for its reason */
#define PEERS 4
static struct peer {
    bool used;
    uint8_t addr[6];
    bool a2dp_up;           /* told the manager CONNECTED */
    bool acl_up;
    bool paging;            /* connect asked, no ACL or A2DP answer yet */
    uint8_t reason;         /* the last failure's HCI reason, 0 none */
    bool pin;               /* a legacy PIN request is waiting */
    long down_at;           /* A2DP went down then: waiting; 0 none */
    bool down_was_up;
} peers[PEERS];
static struct mutex mtx;
static bool started;                /* events go to the manager */
static bool tracking;               /* links tracked: until stop's done */

static struct peer *peer(const uint8_t *a, bool make)
{
    struct peer *free = NULL;
    for (int i = 0; i < PEERS; i++)
    {
        if (peers[i].used && !memcmp(peers[i].addr, a, 6))
            return &peers[i];
        if (!peers[i].used && !free)
            free = &peers[i];
    }
    if (!make)
        return NULL;
    if (!free)                      /* full: the oldest quiet one goes */
    {
        for (int i = 0; i < PEERS && !free; i++)
            if (!peers[i].a2dp_up && !peers[i].acl_up && !peers[i].down_at)
                free = &peers[i];
        if (!free)
            free = &peers[0];
    }
    memset(free, 0, sizeof(*free));
    free->used = true;
    memcpy(free->addr, a, 6);
    return free;
}

/* an esp_bt_status_t's HCI code (0x100 | code), or what it means */
static uint8_t hci_reason(esp_bt_status_t s)
{
    if (s >= ESP_BT_STATUS_BASE_FOR_HCI_ERR)
        return s & 0xff;
    if (s == ESP_BT_STATUS_SUCCESS)
        return 0;
    if (s == ESP_BT_STATUS_TIMEOUT)
        return 0x08;
    return 0x1f;                    /* unspecified */
}

static void send(int kind, const uint8_t *addr, uint8_t reason)
{
    if (!started)                   /* stopping: the manager's gone */
        return;
    struct quaver_bt_gap_event ev;
    memset(&ev, 0, sizeof(ev));
    ev.kind = kind;
    memcpy(ev.addr, addr, 6);
    ev.reason = reason;
    quaver_bt_devices_event(&ev);
}

/* a down that has its reason, or has waited long enough (mtx held) */
static void down_report(struct peer *p, bool timed_out)
{
    uint8_t reason = p->reason;
    if (!reason && timed_out && !p->down_was_up)
        reason = HCI_PAGE_TIMEOUT;  /* never opened, nothing said why */
    send(p->down_was_up ? QUAVER_BT_GAP_DISCONNECTED
                        : QUAVER_BT_GAP_CONNECT_FAILED, p->addr, reason);
    p->down_at = 0;
    p->reason = 0;
}

/* --- Bluedroid's callbacks (its BTC thread) ----------------------------- */

static void name_from(const esp_bt_gap_dev_prop_t *prop, int n, char *name)
{
    for (int i = 0; i < n; i++)
    {
        const esp_bt_gap_dev_prop_t *p = &prop[i];
        if (p->type == ESP_BT_GAP_DEV_PROP_BDNAME && p->len > 0)
        {
            int len = MIN(p->len, QUAVER_BT_NAME_MAX - 1);
            memcpy(name, p->val, len);
            name[len] = 0;
            return;
        }
        if (p->type == ESP_BT_GAP_DEV_PROP_EIR && p->val)
        {
            uint8_t len = 0;
            uint8_t *s = esp_bt_gap_resolve_eir_data(p->val,
                                ESP_BT_EIR_TYPE_CMPL_LOCAL_NAME, &len);
            if (!s)
                s = esp_bt_gap_resolve_eir_data(p->val,
                                ESP_BT_EIR_TYPE_SHORT_LOCAL_NAME, &len);
            if (s && len)
            {
                len = MIN(len, QUAVER_BT_NAME_MAX - 1);
                memcpy(name, s, len);
                name[len] = 0;
                return;
            }
        }
    }
}

static void gap_cb(esp_bt_gap_cb_event_t event, esp_bt_gap_cb_param_t *param)
{
    struct quaver_bt_gap_event ev;
    struct peer *p;
    if (!tracking)                  /* stopped: Bluedroid can't unregister */
        return;
    if (!started &&                 /* stopping: only the links, for stop */
        event != ESP_BT_GAP_ACL_CONN_CMPL_STAT_EVT &&
        event != ESP_BT_GAP_ACL_DISCONN_CMPL_STAT_EVT)
        return;
    memset(&ev, 0, sizeof(ev));

    switch (event)
    {
    case ESP_BT_GAP_DISC_RES_EVT:
        ev.kind = QUAVER_BT_GAP_FOUND;
        memcpy(ev.addr, param->disc_res.bda, 6);
        ev.rssi = -128;
        for (int i = 0; i < param->disc_res.num_prop; i++)
            if (param->disc_res.prop[i].type == ESP_BT_GAP_DEV_PROP_RSSI)
                ev.rssi = *(int8_t *)param->disc_res.prop[i].val;
        name_from(param->disc_res.prop, param->disc_res.num_prop, ev.name);
        quaver_bt_devices_event(&ev);
        if (!ev.name[0])                /* the name comes later */
            esp_bt_gap_read_remote_name(param->disc_res.bda);
        break;
    case ESP_BT_GAP_DISC_STATE_CHANGED_EVT:
        if (param->disc_st_chg.state == ESP_BT_GAP_DISCOVERY_STOPPED)
        {
            ev.kind = QUAVER_BT_GAP_SEARCH_DONE;
            quaver_bt_devices_event(&ev);
        }
        break;
    case ESP_BT_GAP_READ_REMOTE_NAME_EVT:
        if (param->read_rmt_name.stat == ESP_BT_STATUS_SUCCESS)
        {
            ev.kind = QUAVER_BT_GAP_NAME;
            memcpy(ev.addr, param->read_rmt_name.bda, 6);
            strmemccpy(ev.name, (const char *)param->read_rmt_name.rmt_name,
                       sizeof(ev.name));
            quaver_bt_devices_event(&ev);
        }
        break;
    case ESP_BT_GAP_CFM_REQ_EVT:
        ev.kind = QUAVER_BT_GAP_CONFIRM;
        memcpy(ev.addr, param->cfm_req.bda, 6);
        ev.num = param->cfm_req.num_val;
        ev.just_works = param->cfm_req.just_works;
        quaver_bt_devices_event(&ev);
        break;
    case ESP_BT_GAP_PIN_REQ_EVT:
        /* legacy pairing: "0000", if the manager says yes (as Just Works) */
        mutex_lock(&mtx);
        p = peer(param->pin_req.bda, true);
        p->pin = true;
        mutex_unlock(&mtx);
        ev.kind = QUAVER_BT_GAP_CONFIRM;
        memcpy(ev.addr, param->pin_req.bda, 6);
        ev.just_works = true;
        quaver_bt_devices_event(&ev);
        break;
    case ESP_BT_GAP_KEY_REQ_EVT:
        /* passkey entry: not with DisplayYesNo against headphones (a
         * keyboard would ask). Refused now: unanswered, the pairing
         * would hang until the controller gives up */
        esp_bt_gap_ssp_passkey_reply(param->key_req.bda, false, 0);
        break;
    case ESP_BT_GAP_AUTH_CMPL_EVT:
        if (param->auth_cmpl.stat == ESP_BT_STATUS_SUCCESS)
        {
            ev.kind = QUAVER_BT_GAP_BONDED;
            memcpy(ev.addr, param->auth_cmpl.bda, 6);
            strmemccpy(ev.name, (const char *)param->auth_cmpl.device_name,
                       sizeof(ev.name));
            quaver_bt_devices_event(&ev);
        }
        else if (param->auth_cmpl.stat == ESP_BT_STATUS_AUTH_FAILURE)
        {
            /* key missing or refused: Bluedroid has dropped the bond */
            mutex_lock(&mtx);
            peer(param->auth_cmpl.bda, true)->reason = HCI_KEY_MISSING;
            mutex_unlock(&mtx);
        }
        break;
    case ESP_BT_GAP_ACL_CONN_CMPL_STAT_EVT:
        mutex_lock(&mtx);
        p = peer(param->acl_conn_cmpl_stat.bda, true);
        p->paging = false;
        if (param->acl_conn_cmpl_stat.stat == ESP_BT_STATUS_SUCCESS)
        {
            p->acl_up = true;
            p->reason = 0;
        }
        else
        {
            p->reason = hci_reason(param->acl_conn_cmpl_stat.stat);
            if (p->down_at)
                down_report(p, false);
        }
        mutex_unlock(&mtx);
        break;
    case ESP_BT_GAP_ACL_DISCONN_CMPL_STAT_EVT:
        mutex_lock(&mtx);
        p = peer(param->acl_disconn_cmpl_stat.bda, true);
        p->acl_up = false;
        if (p->reason != HCI_KEY_MISSING)
            p->reason = hci_reason(param->acl_disconn_cmpl_stat.reason);
        if (p->down_at)
            down_report(p, false);
        mutex_unlock(&mtx);
        break;
    default:
        break;
    }
}

/* A2DP's connection changes (from B-T08's callback, apps/quaver_bt_av.c) */
void quaver_bt_devices_a2dp_state(const uint8_t *addr, bool connected)
{
    if (!tracking)
        return;
    mutex_lock(&mtx);
    struct peer *p = peer(addr, true);
    p->paging = false;
    if (connected && !p->a2dp_up)
    {
        p->a2dp_up = true;
        p->down_at = 0;
        p->reason = 0;
        mutex_unlock(&mtx);
        send(QUAVER_BT_GAP_CONNECTED, addr, 0);
        return;
    }
    if (!connected && !p->down_at)
    {
        p->down_was_up = p->a2dp_up;
        p->a2dp_up = false;
        if (p->reason)
            down_report(p, false);      /* the reason's already here */
        else
            p->down_at = current_tick;  /* wait for it: tick() */
    }
    mutex_unlock(&mtx);
}

/* --- the manager's calls ------------------------------------------------ */

static void g_connectable(bool on)
{
    esp_bt_gap_set_scan_mode(on ? ESP_BT_CONNECTABLE : ESP_BT_NON_CONNECTABLE,
                             ESP_BT_NON_DISCOVERABLE);
}

static void g_discover(bool on)
{
    if (on)
        esp_bt_gap_start_discovery(ESP_BT_INQ_MODE_GENERAL_INQUIRY,
                                   INQUIRY_LEN, 0);
    else
        esp_bt_gap_cancel_discovery();
}

static void g_connect(const uint8_t *addr)
{
    mutex_lock(&mtx);
    struct peer *p = peer(addr, true);
    p->reason = 0;
    p->down_at = 0;
    p->paging = true;
    mutex_unlock(&mtx);
    quaver_bt_a2dp_connect(addr);
}

static void g_disconnect(const uint8_t *addr)
{
    quaver_bt_a2dp_disconnect(addr);
}

static void g_ssp_reply(const uint8_t *addr, bool yes)
{
    mutex_lock(&mtx);
    struct peer *p = peer(addr, false);
    bool pin = p && p->pin;
    if (p)
        p->pin = false;
    mutex_unlock(&mtx);
    if (pin)
    {
        esp_bt_pin_code_t code = { '0', '0', '0', '0' };
        esp_bt_gap_pin_reply((uint8_t *)addr, yes, yes ? 4 : 0, code);
    }
    else
        esp_bt_gap_ssp_confirm_reply((uint8_t *)addr, yes);
}

static void g_remove_bond(const uint8_t *addr)
{
    esp_bt_gap_remove_bond_device((uint8_t *)addr);
}

/* the manager's thread: downs that waited long enough for a reason */
static void g_tick(void)
{
    mutex_lock(&mtx);
    for (int i = 0; i < PEERS; i++)
        if (peers[i].used && peers[i].down_at &&
            TIME_AFTER(current_tick, peers[i].down_at + REASON_WAIT))
            down_report(&peers[i], true);
    mutex_unlock(&mtx);
}

static const struct quaver_bt_gap_ops gap = {
    g_connectable, g_discover, g_connect, g_disconnect, g_ssp_reply,
    g_remove_bond, g_tick,
};

/* --- start and stop (the manager's lifecycle) --------------------------- */

const struct quaver_bt_gap_ops *quaver_bt_gap_start(void)
{
    mutex_init(&mtx);
    memset(peers, 0, sizeof(peers));
    esp_bt_io_cap_t iocap = ESP_BT_IO_CAP_IO;   /* DisplayYesNo */
    if (esp_bt_gap_register_callback(gap_cb) != ESP_OK ||
        esp_bt_gap_set_security_param(ESP_BT_SP_IOCAP_MODE, &iocap,
                                      sizeof(iocap)) != ESP_OK)
        return NULL;
    esp_bt_gap_set_page_timeout(PAGE_TIMEOUT_SLOTS);
    started = true;
    tracking = true;
    return &gap;
}

/* Stop leaves the radio idle, so the stack's disable finds no links:
 * with links, Bluedroid's disable waits on a timer, and it never finishes
 * if BTM counts a link BTA doesn't list (bta_dm_disable_timer_cback). So:
 * no search, nobody can connect in, every link or page asked to close,
 * and a wait (up to STOP_WAIT) until GAP reports none left. Called with
 * the manager's thread already stopped, so nothing starts a new one. */
#define STOP_WAIT   (HZ * 3)

static bool links_left(void)
{
    bool any = false;
    mutex_lock(&mtx);
    for (int i = 0; i < PEERS; i++)
        if (peers[i].used &&
            (peers[i].acl_up || peers[i].a2dp_up || peers[i].paging))
            any = true;
    mutex_unlock(&mtx);
    return any;
}

void quaver_bt_gap_stop(void)
{
    if (!started)
        return;
    started = false;                /* nothing more to the manager */
    esp_bt_gap_cancel_discovery();
    esp_bt_gap_set_scan_mode(ESP_BT_NON_CONNECTABLE, ESP_BT_NON_DISCOVERABLE);

    uint8_t close[PEERS][6];
    int n = 0;
    mutex_lock(&mtx);
    for (int i = 0; i < PEERS; i++)
        if (peers[i].used &&
            (peers[i].acl_up || peers[i].a2dp_up || peers[i].paging))
            memcpy(close[n++], peers[i].addr, 6);
    mutex_unlock(&mtx);
    for (int i = 0; i < n; i++)
        quaver_bt_a2dp_disconnect(close[i]);    /* A2DP, then its link */

    long end = current_tick + STOP_WAIT;
    while (links_left() && TIME_BEFORE(current_tick, end))
        sleep(HZ / 20);
    if (links_left())
        DEBUGF("bt gap: stop: links left after %d ms\n", STOP_WAIT * 1000 / HZ);
    /* Bluedroid can't unregister a callback (NULL is refused): ours drop
     * what comes from here, until quaver_bt_stack_off() */
    tracking = false;
}

#endif

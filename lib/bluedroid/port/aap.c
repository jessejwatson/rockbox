/* SPDX-License-Identifier: GPL-2.0-or-later */
/* lib/bluedroid/port/aap.c (B-T16): the stack's side of AirPods' ear
 * detection, on Bluedroid's own API as its profiles use it (include/
 * qbt_aap.h says what it does). Ours, not upstream's: built with the
 * stack's headers and Rockbox's warnings (bluedroid.make).
 *
 *  - Everything runs on the BTU thread. The calls post a BTA message to
 *    BTA_ID_SYSTEM ("platform specific": no Bluedroid module has it);
 *    SDP's and L2CAP's callbacks are on that thread already.
 *  - The Device ID: SDP_DiDiscover(), the first record's vendor.
 *  - The channel: registered outgoing-only (L2CAP gives a virtual PSM),
 *    no security of its own (A2DP's link is authenticated and encrypted
 *    already), basic mode. Android's L2CAP sockets ask AirPods for ERTM,
 *    which is where they fail (Android issue 371713238).
 */
#include <string.h>
#include <stdio.h>
#include <stdarg.h>
/* bt_trace.h's inline dump uses printf, which the player's libc doesn't
 * declare (upstream's files build with -w; this one doesn't) */
int printf(const char *fmt, ...);
#include "common/bt_target.h"
#include "osi/allocator.h"
#include "stack/bt_types.h"
#include "stack/l2c_api.h"
#include "stack/sdp_api.h"
#include "stack/btm_api.h"
#include "bta/bta_sys.h"
#include "qbt_aap.h"

#define AAP_PSM         0x1001
#define VENDOR_APPLE    0x004c
#define SOURCE_SIG      0x0001
#define DB_SIZE         1024

enum {
    EV_LINK_UP = BTA_ID_SYSTEM << 8, EV_LINK_DOWN, EV_WANT, EV_UNWANT,
    EV_SEND,
};
struct msg {
    BT_HDR hdr;
    uint8_t addr[6];
    uint16_t n;
    uint8_t data[QBT_AAP_SEND_MAX];
};

enum { CH_NONE, CH_QUERY, CH_CONNECTING, CH_CONFIG, CH_OPEN };
static struct {                 /* the BTU thread's */
    const struct qbt_aap_cb *cb;
    uint8_t addr[6];
    bool linked, apple;
    int ch;
    uint16_t vpsm, lcid;
    uint8_t cfg;                /* 1 ours accepted, 2 theirs answered */
    tSDP_DISCOVERY_DB *db;
} a;

static void logf_(const char *fmt, ...)
{
    char line[96];
    va_list ap;
    va_start(ap, fmt);
    vsnprintf(line, sizeof line, fmt, ap);
    va_end(ap);
    if (a.cb && a.cb->log)
        a.cb->log(line);
}

static void post(int event, const uint8_t *addr, const uint8_t *p, int n)
{
    if (n > QBT_AAP_SEND_MAX)
        return;
    struct msg *m = osi_malloc(sizeof *m);
    if (!m)
        return;
    memset(m, 0, sizeof *m);
    m->hdr.event = event;
    if (addr)
        memcpy(m->addr, addr, 6);
    if (p && n > 0)
    {
        memcpy(m->data, p, n);
        m->n = n;
    }
    bta_sys_sendmsg(m);
}

/* --- the channel ------------------------------------------------------- */

static void ended(void)
{
    a.ch = CH_NONE;
    a.lcid = 0;
    if (a.cb && a.cb->closed)
        a.cb->closed();
}

static void open_chan(void)
{
    if (a.ch != CH_NONE || !a.linked || !a.apple || !a.vpsm)
        return;
    if (a.cb && a.cb->wanted && !a.cb->wanted(a.addr))
    {
        logf_("setting off: no channel");
        return;
    }
    /* security is looked up by the PSM the connect used, the virtual
     * one, and L2CAP clears a virtual PSM's record as each channel on it
     * ends (l2cu_release_ccb()): set again for each, as GAP's are */
    BTM_SetSecurityLevel(TRUE, "", BTM_SEC_SERVICE_FIRST_EMPTY,
                         BTM_SEC_NONE, a.vpsm, 0, 0);
    a.lcid = L2CA_ConnectReq(a.vpsm, a.addr);
    if (!a.lcid)
    {
        logf_("channel refused by L2CAP");
        return;
    }
    a.ch = CH_CONNECTING;
    a.cfg = 0;
    logf_("connecting psm %04x", AAP_PSM);
}

static void close_chan(void)
{
    if (a.ch < CH_CONNECTING)
        return;
    L2CA_DisconnectReq(a.lcid);
    ended();
}

static void send_now(const uint8_t *p, int n)
{
    if (a.ch != CH_OPEN)
        return;
    BT_HDR *b = osi_malloc(sizeof(BT_HDR) + L2CAP_MIN_OFFSET + n);
    if (!b)
        return;
    b->offset = L2CAP_MIN_OFFSET;
    b->len = n;
    b->layer_specific = 0;
    memcpy((uint8_t *)(b + 1) + b->offset, p, n);
    L2CA_DataWrite(a.lcid, b);         /* L2CAP frees it */
}

static void opened(void)
{
    a.ch = CH_OPEN;
    logf_("open");
    if (a.cb && a.cb->opened)
        a.cb->opened();
}

static void l2c_connect_cfm(UINT16 lcid, UINT16 result)
{
    if (lcid != a.lcid || a.ch != CH_CONNECTING)
        return;
    if (result != L2CAP_CONN_OK)
    {
        logf_("channel refused by the device (%u)", result);
        a.ch = CH_NONE;
        a.lcid = 0;
        return;
    }
    a.ch = CH_CONFIG;
    tL2CAP_CFG_INFO cfg;
    memset(&cfg, 0, sizeof cfg);        /* basic mode, the default MTU */
    L2CA_ConfigReq(lcid, &cfg);
}

static void l2c_config_ind(UINT16 lcid, tL2CAP_CFG_INFO *cfg)
{
    if (lcid != a.lcid)
        return;
    memset(cfg, 0, sizeof *cfg);
    cfg->result = L2CAP_CFG_OK;
    L2CA_ConfigRsp(lcid, cfg);
    a.cfg |= 2;
    if (a.cfg == 3 && a.ch == CH_CONFIG)
        opened();
}

static void l2c_config_cfm(UINT16 lcid, tL2CAP_CFG_INFO *cfg)
{
    if (lcid != a.lcid || a.ch != CH_CONFIG)
        return;
    if (cfg->result != L2CAP_CFG_OK)
    {
        logf_("configuration refused (%u)", cfg->result);
        close_chan();
        return;
    }
    a.cfg |= 1;
    if (a.cfg == 3)
        opened();
}

static void l2c_disconnect_ind(UINT16 lcid, BOOLEAN ack)
{
    if (ack)
        L2CA_DisconnectRsp(lcid);
    if (lcid != a.lcid || a.ch == CH_NONE)
        return;
    logf_("closed by the device");
    ended();
}

static void l2c_disconnect_cfm(UINT16 lcid, UINT16 result)
{
    (void)lcid; (void)result;
}

static void l2c_data_ind(UINT16 lcid, BT_HDR *b)
{
    if (lcid == a.lcid && a.ch == CH_OPEN && a.cb && a.cb->packet)
        a.cb->packet((uint8_t *)(b + 1) + b->offset, b->len);
    osi_free(b);
}

static tL2CAP_APPL_INFO l2c_info = {
    .pL2CA_ConnectCfm_Cb = l2c_connect_cfm,
    .pL2CA_ConfigInd_Cb = l2c_config_ind,
    .pL2CA_ConfigCfm_Cb = l2c_config_cfm,
    .pL2CA_DisconnectInd_Cb = l2c_disconnect_ind,
    .pL2CA_DisconnectCfm_Cb = l2c_disconnect_cfm,
    .pL2CA_DataInd_Cb = l2c_data_ind,
};

/* --- the Device ID ----------------------------------------------------- */

static void sdp_done(UINT16 result)
{
    tSDP_DI_GET_RECORD r;
    bool current = a.ch == CH_QUERY;
    if (current)
        a.ch = CH_NONE;
    a.apple = false;
    if (!current || !a.linked)
        ;                               /* the link went meanwhile */
    else if (result != SDP_SUCCESS ||
             SDP_GetDiRecord(1, &r, a.db) != SDP_SUCCESS)
    {
        logf_("no Device ID record (%u): not AirPods", result);
        if (a.cb && a.cb->vendor)
            a.cb->vendor(a.addr, false);
    }
    else
    {
        a.apple = r.rec.vendor == VENDOR_APPLE &&
                  r.rec.vendor_id_source == SOURCE_SIG;
        logf_("device id vendor %04x source %u product %04x: %s",
              r.rec.vendor, r.rec.vendor_id_source, r.rec.product,
              a.apple ? "Apple" : "not Apple, no AAP");
        if (a.cb && a.cb->vendor)
            a.cb->vendor(a.addr, a.apple);
        open_chan();
    }
    osi_free(a.db);
    a.db = NULL;
}

static void link_up(const uint8_t *addr)
{
    close_chan();
    memcpy(a.addr, addr, 6);
    a.linked = true;
    a.apple = false;
    if (!a.vpsm)
    {
        /* outgoing only (no connect indication): a virtual PSM */
        a.vpsm = L2CA_Register(AAP_PSM, &l2c_info);
        if (!a.vpsm)
        {
            logf_("couldn't register psm %04x", AAP_PSM);
            return;
        }
    }
    a.ch = CH_QUERY;
    if (a.db)
        return;                         /* a query still out answers this */
    a.db = osi_malloc(DB_SIZE);
    if (!a.db || SDP_DiDiscover(a.addr, a.db, DB_SIZE, sdp_done)
                 != SDP_SUCCESS)
    {
        logf_("device id query refused");
        a.ch = CH_NONE;
        osi_free(a.db);
        a.db = NULL;
    }
}

/* our messages (BTU thread); TRUE: BTA frees them */
static BOOLEAN on_msg(BT_HDR *h)
{
    struct msg *m = (struct msg *)h;
    switch (h->event)
    {
        case EV_LINK_UP:
            link_up(m->addr);
            break;
        case EV_LINK_DOWN:
            close_chan();
            a.linked = false;
            if (a.ch == CH_QUERY)
                a.ch = CH_NONE;         /* sdp_done() frees the database */
            break;
        case EV_WANT:
            if (a.linked && !memcmp(a.addr, m->addr, 6))
                open_chan();
            break;
        case EV_UNWANT:
            if (a.linked && !memcmp(a.addr, m->addr, 6) &&
                a.ch >= CH_CONNECTING)
            {
                logf_("setting off: closed");
                close_chan();
            }
            break;
        case EV_SEND:
            send_now(m->data, m->n);
            break;
    }
    return TRUE;
}

static const tBTA_SYS_REG reg = { on_msg, NULL };

void qbt_aap_start(const struct qbt_aap_cb *cb)
{
    memset(&a, 0, sizeof a);
    a.cb = cb;
    bta_sys_register(BTA_ID_SYSTEM, &reg);
}

void qbt_aap_stop(void)
{
    /* the stack goes next and its L2CAP with it; a query's database is
     * in its pool, freed with it */
    bta_sys_deregister(BTA_ID_SYSTEM);
    memset(&a, 0, sizeof a);
}

void qbt_aap_link_up(const uint8_t *addr)
{
    post(EV_LINK_UP, addr, NULL, 0);
}

void qbt_aap_link_down(void)
{
    post(EV_LINK_DOWN, NULL, NULL, 0);
}

void qbt_aap_want(const uint8_t *addr, bool on)
{
    post(on ? EV_WANT : EV_UNWANT, addr, NULL, 0);
}

void qbt_aap_send(const uint8_t *p, int n)
{
    post(EV_SEND, NULL, p, n);
}

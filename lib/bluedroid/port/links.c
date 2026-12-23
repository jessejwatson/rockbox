/* SPDX-License-Identifier: GPL-2.0-or-later */
/* lib/bluedroid/port/links.c (B-T21): every ACL link closed before the
 * stack is disabled (include/qbt_links.h says why). Ours, not upstream's,
 * on Bluedroid's internal API as aap.c is: built with the stack's headers
 * and Rockbox's warnings (bluedroid.make).
 *
 * ESP-IDF declares BTA_DmCloseACL() but has no body for it, and the esp_*
 * API has no ACL disconnect, so the drop is a BTA message to a module ID
 * of ours, BTA_ID_SWRAP (Insight's script wrapper: nothing in the stack
 * registers it, only DM, DM_SEARCH and AV do; aap.c has BTA_ID_SYSTEM). On the BTU thread, where BTM's ACL table
 * is: btm_remove_acl() for each link, as bta_dm_disable()'s own timer
 * does after its 5 s. */
#include <string.h>
#include <stdio.h>
/* bt_trace.h's inline dump uses printf, which the player's libc doesn't
 * declare (upstream's files build with -w; this one doesn't) */
int printf(const char *fmt, ...);
#include "common/bt_target.h"
#include "osi/allocator.h"
#include "osi/list.h"
#include "stack/bt_types.h"
#include "stack/btm_api.h"
#include "bta/bta_sys.h"
#include "btm_int.h"
#include "qbt_links.h"

#define EV_DROP     (BTA_ID_SWRAP << 8)

/* BTU thread: an HCI disconnect for each link (the addresses first:
 * btm_remove_acl() doesn't change the list, but its completion does) */
static void drop(void)
{
    BD_ADDR addr[MAX_L2CAP_LINKS];
    tBT_TRANSPORT transport[MAX_L2CAP_LINKS];
    int n = 0;
    for (list_node_t *p = list_begin(btm_cb.p_acl_db_list);
         p != list_end(btm_cb.p_acl_db_list) && n < MAX_L2CAP_LINKS;
         p = list_next(p))
    {
        tACL_CONN *c = list_node(p);
        if (!c->in_use)
            continue;
        memcpy(addr[n], c->remote_addr, BD_ADDR_LEN);
#if BLE_INCLUDED == TRUE
        transport[n++] = c->transport;
#else
        transport[n++] = BT_TRANSPORT_BR_EDR;   /* Classic only */
#endif
    }
    for (int i = 0; i < n; i++)
        btm_remove_acl(addr[i], transport[i]);
}

/* our messages (BTU thread); TRUE: BTA frees them */
static BOOLEAN on_msg(BT_HDR *h)
{
    if (h->event == EV_DROP)
        drop();
    return TRUE;
}

static const tBTA_SYS_REG reg = { on_msg, NULL };

int qbt_links_count(void)
{
    return BTM_GetNumAclLinks();
}

void qbt_links_drop(void)
{
    BT_HDR *m = osi_malloc(sizeof *m);
    if (!m)
        return;
    memset(m, 0, sizeof *m);
    m->event = EV_DROP;
    bta_sys_register(BTA_ID_SWRAP, &reg);
    bta_sys_sendmsg(m);
}

void qbt_links_done(void)
{
    bta_sys_deregister(BTA_ID_SWRAP);
}

/* SPDX-License-Identifier: GPL-2.0-or-later */
/* lib/bluedroid/port/include/qbt_links.h (B-T21): the stack's ACL links,
 * closed before it's disabled (lib/bluedroid/port/links.c).
 *
 * esp_bluedroid_disable() with a link still up waits 5 s for it, then
 * removes it and waits up to 1.5 s more (bta_dm_disable()). A link stays
 * up for L2CAP's idle timeout (4 s) after its last channel closes, so a
 * disconnect just made doesn't help in time. quaver_bt_stack_off() drops
 * whatever is left first and waits for it (a second at most). */
#ifndef QBT_LINKS_H
#define QBT_LINKS_H

/* ACL links the stack has up now (any thread; a snapshot) */
int qbt_links_count(void);

/* every ACL link closed (an HCI disconnect each), on the BTU thread; it
 * returns at once: qbt_links_count() says when they're gone. Only while
 * the stack is on */
void qbt_links_drop(void);

/* after the wait, before the stack is disabled: our BTA module goes */
void qbt_links_done(void);

#endif

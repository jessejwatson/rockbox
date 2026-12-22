/* SPDX-License-Identifier: GPL-2.0-or-later */
/* lib/bluedroid/port: Bluedroid's OS layer on Rockbox (B-T03). Called by
 * apps/quaver_bt.c; not by Bluedroid itself. */
#ifndef QUAVER_BT_PORT_H
#define QUAVER_BT_PORT_H
#include <stdbool.h>
#include <stddef.h>

/* heap.c: the pool. open() makes the buflib allocation (false if there's
 * no room); close() frees it, and everything in it. */
struct qbt_heap_stats { size_t size, used, peak; };
int  qbt_heap_open(size_t size);
void qbt_heap_close(void);
bool qbt_heap_is_open(void);
void qbt_heap_stats(struct qbt_heap_stats *s);
void *qbt_malloc(size_t size);
void *qbt_calloc(size_t n, size_t size);
void *qbt_realloc(void *p, size_t size);
void qbt_free(void *p);
size_t qbt_heap_free(void);
size_t qbt_heap_largest(void);
size_t qbt_heap_block_size(void *p);

/* freertos.c, esp_timer.c: start() after the heap, stop() before closing
 * it: ends the timer thread and waits for Bluedroid's, which must have
 * ended themselves (false if one hasn't: the pool must then stay) */
int  qbt_port_start(void);
bool qbt_port_stop(void);
/* the threads made for Bluedroid, for the RAM figures */
struct qbt_task_info { const char *name; size_t stack_size; size_t stack_used; };
int qbt_port_tasks(struct qbt_task_info *out, int max);
int qbt_timer_start(void);
void qbt_timer_stop(void);
const void *qbt_timer_stack(size_t *size);    /* NULL while stopped */

/* hci.c: attach Bluedroid to firmware/export/bt_hci.h's transport */
int  qbt_hci_attach(void);
void qbt_hci_detach(void);

/* log.c: also into this file on the card, if set (NULL: off) */
void qbt_log_file(const char *path);
#endif

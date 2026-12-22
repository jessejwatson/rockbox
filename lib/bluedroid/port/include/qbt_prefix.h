/* SPDX-License-Identifier: GPL-2.0-or-later */
/* Included before every Bluedroid source (bluedroid.make: -include), so the
 * upstream files build unmodified: the configuration, and the C heap
 * onto Bluetooth's own pool (port/heap.c; Rockbox's core has no malloc). */
#ifndef QUAVER_BT_PREFIX_H
#define QUAVER_BT_PREFIX_H
#include "sdkconfig.h"
#include <stddef.h>
#include <stdint.h>
#include <string.h>     /* upstream gets it through ESP-IDF's headers */
/* ESP-IDF's controller headers add this to every Bluedroid stack */
#define BT_TASK_EXTRA_STACK_SIZE 2048
/* ESP-IDF's esp_bit_defs.h */
#ifndef BIT
#define BIT(nr) (1UL << (nr))

/* B-T10: Bluedroid passes pointers through a timer's param (L2CAP's link
 * block, among others), as UINT32 by default: ESP32s are 32-bit, and so is
 * the player, but the simulator may be 64-bit, where they were cut short */
#define TIMER_PARAM_TYPE uintptr_t
#endif
void *qbt_malloc(size_t size);
void *qbt_calloc(size_t n, size_t size);
void *qbt_realloc(void *p, size_t size);
void qbt_free(void *p);
#define malloc(s)       qbt_malloc(s)
#define calloc(n, s)    qbt_calloc(n, s)
#define realloc(p, s)   qbt_realloc(p, s)
#define free(p)         qbt_free(p)
#endif

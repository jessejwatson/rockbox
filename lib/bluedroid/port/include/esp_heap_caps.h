/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's heap with capabilities, onto Bluetooth's own pool (port/heap.c) */
#ifndef QUAVER_BT_ESP_HEAP_CAPS_H
#define QUAVER_BT_ESP_HEAP_CAPS_H
#include <stddef.h>
#include <stdint.h>
#define MALLOC_CAP_DEFAULT  (1 << 0)
#define MALLOC_CAP_INTERNAL (1 << 1)
#define MALLOC_CAP_8BIT     (1 << 2)
#define MALLOC_CAP_SPIRAM   (1 << 3)
#define MALLOC_CAP_DMA      (1 << 4)
void *qbt_malloc(size_t size);
void *qbt_calloc(size_t n, size_t size);
void qbt_free(void *p);
size_t qbt_heap_free(void);
size_t qbt_heap_largest(void);
size_t qbt_heap_block_size(void *p);
#define heap_caps_malloc(s, caps)              qbt_malloc(s)
#define heap_caps_calloc(n, s, caps)           qbt_calloc(n, s)
#define heap_caps_free(p)                      qbt_free(p)
#define heap_caps_malloc_prefer(s, n, ...)     qbt_malloc(s)
#define heap_caps_calloc_prefer(c, s, n, ...)  qbt_calloc(c, s)
#define heap_caps_get_free_size(caps)          qbt_heap_free()
#define heap_caps_get_largest_free_block(caps) qbt_heap_largest()
#define heap_caps_get_allocated_size(p)        qbt_heap_block_size(p)
#endif

/* SPDX-License-Identifier: GPL-2.0-or-later */
/* Bluetooth's memory (B-T03): one buflib allocation made at Bluetooth on,
 * pinned, carved up with TLSF, and freed at off. Nothing is allocated while
 * Bluetooth is off. Every Bluedroid allocation, kernel object and thread
 * stack comes from here. Each block carries its size, so the pool counts
 * what it holds and its peak (the RAM figures in docs/quaver/BLUETOOTH.md). */
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "core_alloc.h"
#include "tlsf.h"
#include <string.h>
#include "qbt_port.h"

#define HDR 8   /* keeps blocks 8-byte aligned */

static int handle = -1;
static void *pool;
static size_t pool_size, used, peak;
static struct mutex lock;

static int cannot_move(int h, void *cur, void *new)
{
    (void)h; (void)cur; (void)new;
    return BUFLIB_CB_CANNOT_MOVE;
}
static struct buflib_callbacks ops = { .move_callback = cannot_move };

int qbt_heap_open(size_t size)
{
    if (handle > 0)
        return 0;
    handle = core_alloc_ex(size, &ops);
    if (handle <= 0)
    {
        handle = -1;
        return -1;
    }
    core_pin(handle);
    pool = core_get_data(handle);
    pool_size = size;
    used = peak = 0;
    mutex_init(&lock);
    if (init_memory_pool(size, pool) == (size_t)-1)
    {
        qbt_heap_close();
        return -1;
    }
    return 0;
}

void qbt_heap_close(void)
{
    if (handle <= 0)
        return;
    destroy_memory_pool(pool);
    core_unpin(handle);
    core_free(handle);
    handle = -1;
    pool = NULL;
}

bool qbt_heap_is_open(void)
{
    return pool != NULL;
}

void *qbt_malloc(size_t size)
{
    if (!pool)
        return NULL;
    mutex_lock(&lock);
    unsigned char *p = malloc_ex(size + HDR, pool);
    if (p)
    {
        *(size_t *)p = size;
        used += size + HDR;
        if (used > peak)
            peak = used;
    }
    mutex_unlock(&lock);
    return p ? p + HDR : NULL;
}

void *qbt_calloc(size_t n, size_t size)
{
    if (size && n > (size_t)-1 / size)
        return NULL;
    void *p = qbt_malloc(n * size);
    if (p)
        memset(p, 0, n * size);
    return p;
}

void qbt_free(void *p)
{
    if (!p || !pool)
        return;
    unsigned char *b = (unsigned char *)p - HDR;
    mutex_lock(&lock);
    used -= *(size_t *)b + HDR;
    free_ex(b, pool);
    mutex_unlock(&lock);
}

void *qbt_realloc(void *p, size_t size)
{
    if (!p)
        return qbt_malloc(size);
    if (!size)
    {
        qbt_free(p);
        return NULL;
    }
    size_t old = qbt_heap_block_size(p);
    void *n = qbt_malloc(size);
    if (n)
    {
        memcpy(n, p, old < size ? old : size);
        qbt_free(p);
    }
    return n;
}

size_t qbt_heap_block_size(void *p)
{
    return p ? *(size_t *)((unsigned char *)p - HDR) : 0;
}

size_t qbt_heap_free(void)
{
    return pool ? pool_size - used : 0;
}

size_t qbt_heap_largest(void)
{
    return qbt_heap_free();     /* TLSF 2 doesn't say; an upper bound */
}

void qbt_heap_stats(struct qbt_heap_stats *s)
{
    s->size = pool ? pool_size : 0;
    s->used = used;
    s->peak = peak;
}

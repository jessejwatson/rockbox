/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's esp_timer on Rockbox (B-T03): one thread keeps the timers in
 * a list and sleeps on a semaphore until the next one is due, or until a
 * timer is started or stopped. Callbacks run in that thread, as
 * ESP_TIMER_TASK's do. osi's alarms (Bluedroid's timeouts) are built on
 * this. Resolution: one tick (10 ms); a timer is never early. */
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "thread.h"
#include <string.h>
#include "esp_timer.h"
#include "qbt_port.h"

struct esp_timer {
    esp_timer_cb_t cb;
    void *arg;
    long due;           /* tick */
    long period;        /* ticks, 0: once */
    bool active;
    bool deleted;
    struct esp_timer *next;
};

static struct esp_timer *timers;
static struct esp_timer *running;   /* its callback is being run */
static struct mutex lock;
static struct semaphore wake;
static unsigned int thread_id;
static volatile bool stopping;
static void *stack;
/* the alarms' callbacks run on it: osi's, which post to Bluedroid's
 * queues. The same in the sim, so its figures are the player's */
#define STACK_SIZE (8 * 1024)

static long us_to_ticks(uint64_t us)
{
    uint64_t t = (us + (1000000 / HZ) - 1) / (1000000 / HZ);
    return t < 1 ? 1 : (long)t;
}

static void timer_thread(void)
{
    /* switch away once before anything else: the sim (thread-unix) panics
     * if a thread returns before its first switch, which an off straight
     * after on (a failed on) made this one do (B-T13). Harmless on the
     * player */
    yield();
    while (!stopping)
    {
        int wait = TIMEOUT_BLOCK;
        struct esp_timer *due = NULL;

        mutex_lock(&lock);
        for (struct esp_timer *t = timers; t; t = t->next)
        {
            if (!t->active)
                continue;
            long left = t->due - current_tick;
            if (left <= 0)
            {
                due = t;
                break;
            }
            if (wait == TIMEOUT_BLOCK || left < wait)
                wait = left;
        }
        if (due)
        {
            if (due->period)
                due->due += due->period;
            else
                due->active = false;
            running = due;
        }
        mutex_unlock(&lock);

        if (due)
        {
            due->cb(due->arg);  /* not under the lock: it may restart it */
            mutex_lock(&lock);  /* nor touched after: it may be freed */
            running = NULL;     /* delete() may free it now */
            mutex_unlock(&lock);
        }
        else
            semaphore_wait(&wake, wait);
    }
    /* returns, not thread_exit(): see task_entry() in freertos.c */
}

esp_err_t esp_timer_create(const esp_timer_create_args_t *args, esp_timer_handle_t *out)
{
    if (!args || !args->callback || !out)
        return ESP_ERR_INVALID_ARG;
    struct esp_timer *t = qbt_calloc(1, sizeof *t);
    if (!t)
        return ESP_ERR_NO_MEM;
    t->cb = args->callback;
    t->arg = args->arg;
    mutex_lock(&lock);
    t->next = timers;
    timers = t;
    mutex_unlock(&lock);
    *out = t;
    return ESP_OK;
}

static esp_err_t start(esp_timer_handle_t t, uint64_t us, bool periodic)
{
    if (!t)
        return ESP_ERR_INVALID_ARG;
    mutex_lock(&lock);
    if (t->active)
    {
        mutex_unlock(&lock);
        return ESP_ERR_INVALID_STATE;
    }
    long ticks = us_to_ticks(us);
    t->due = current_tick + ticks;
    t->period = periodic ? ticks : 0;
    t->active = true;
    mutex_unlock(&lock);
    semaphore_release(&wake);
    return ESP_OK;
}

esp_err_t esp_timer_start_once(esp_timer_handle_t t, uint64_t timeout_us)
{
    return start(t, timeout_us, false);
}

esp_err_t esp_timer_start_periodic(esp_timer_handle_t t, uint64_t period_us)
{
    return start(t, period_us, true);
}

esp_err_t esp_timer_stop(esp_timer_handle_t t)
{
    if (!t)
        return ESP_ERR_INVALID_ARG;
    mutex_lock(&lock);
    bool was = t->active;
    t->active = false;
    mutex_unlock(&lock);
    return was ? ESP_OK : ESP_ERR_INVALID_STATE;
}

esp_err_t esp_timer_delete(esp_timer_handle_t t)
{
    if (!t)
        return ESP_ERR_INVALID_ARG;
    mutex_lock(&lock);
    if (t->active)
    {
        mutex_unlock(&lock);
        return ESP_ERR_INVALID_STATE;
    }
    /* its callback still running (another thread's stop() and delete()):
     * wait for it, as ESP-IDF's does, rather than free it under it. From
     * its own callback it's freed at once: the thread doesn't touch it */
    while (t == running && thread_self() != thread_id)
    {
        mutex_unlock(&lock);
        sleep(1);
        mutex_lock(&lock);
    }
    for (struct esp_timer **p = &timers; *p; p = &(*p)->next)
        if (*p == t)
        {
            *p = t->next;
            break;
        }
    mutex_unlock(&lock);
    qbt_free(t);
    return ESP_OK;
}

bool esp_timer_is_active(esp_timer_handle_t t)
{
    return t && t->active;
}

int64_t esp_timer_get_time(void)
{
    return (int64_t)current_tick * (1000000 / HZ);
}

/* for the RAM figures (qbt_port_tasks()) */
const void *qbt_timer_stack(size_t *size)
{
    *size = STACK_SIZE;
    return thread_id ? stack : NULL;
}

int qbt_timer_start(void)
{
    timers = NULL;
    running = NULL;
    stopping = false;
    mutex_init(&lock);
    semaphore_init(&wake, 1, 0);
    stack = qbt_malloc(STACK_SIZE);
    if (!stack)
        return -1;
    thread_id = create_thread(timer_thread, stack, STACK_SIZE, 0, "bt timer"
                              IF_PRIO(, PRIORITY_REALTIME + 6) IF_COP(, CPU));
    if (!thread_id)
    {
        qbt_free(stack);
        stack = NULL;
        return -1;
    }
    return 0;
}

void qbt_timer_stop(void)
{
    if (!thread_id)
        return;
    stopping = true;
    semaphore_release(&wake);
    thread_wait(thread_id);
    thread_id = 0;
    /* timers left are in the pool, which goes with it */
    timers = NULL;
    qbt_free(stack);
    stack = NULL;
}

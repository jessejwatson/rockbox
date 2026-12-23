/* SPDX-License-Identifier: GPL-2.0-or-later */
/* The part of FreeRTOS Bluedroid uses, on Rockbox's kernel (B-T03).
 *
 * Tasks are Rockbox threads. create_thread() takes no argument, so each
 * task gets a slot whose entry function finds its own FreeRTOS function and
 * argument. Stacks come from Bluetooth's pool. Rockbox can't end another
 * thread: a task ends itself (vTaskSuspend(NULL) or vTaskDelete(NULL), or
 * returning), and vTaskDelete() of another task waits for that, then frees
 * its stack. That's how osi_thread_stop() ends Bluedroid's threads.
 *
 * Semaphores and mutexes are Rockbox semaphores (they time out, Rockbox's
 * mutex doesn't). A recursive mutex adds an owner and a depth. Queues are
 * a ring of fixed-size items between two counting semaphores.
 *
 * Ticks are Rockbox ticks: FreeRTOS.h's portTICK_PERIOD_MS is 1000 / HZ. */
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "thread.h"
#include <string.h>
#include "string-extra.h"
#include "freertos/FreeRTOS.h"
#include "freertos/task.h"
#include "freertos/semphr.h"
#include "freertos/queue.h"
#include "qbt_port.h"
#include <setjmp.h>     /* lib/libsetjmp on the player, the host's in the sim */

#if HZ != 1000 / portTICK_PERIOD_MS
#error "portTICK_PERIOD_MS must match HZ"
#endif

static inline int tmo(TickType_t t)
{
    return t == portMAX_DELAY ? TIMEOUT_BLOCK : (int)t;
}

/* FreeRTOS priorities (higher is more urgent, up to configMAX_PRIORITIES)
 * onto Rockbox's (lower is more urgent). Bluedroid's HCI (max - 3), BTU
 * (max - 5) and BTC (max - 6) land on 8, 12 and 14: above the UI (16),
 * below the realtime range (1-4) and playback's highest (5). */
static int rb_priority(UBaseType_t p)
{
    int r = PRIORITY_REALTIME + 2 * ((configMAX_PRIORITIES - 1) - (int)p);
    if (r < PRIORITY_PLAYBACK_MAX + 1)
        r = PRIORITY_PLAYBACK_MAX + 1;
    if (r > PRIORITY_BACKGROUND)
        r = PRIORITY_BACKGROUND;
    return r;
}

/* --- critical sections ------------------------------------------------- */

static int crit_depth, crit_level;

void qbt_critical_enter(void)
{
    int level = disable_irq_save();
    if (crit_depth++ == 0)
        crit_level = level;
}

void qbt_critical_exit(void)
{
    if (--crit_depth == 0)
        restore_irq(crit_level);
}

/* --- memory ------------------------------------------------------------ */

void *pvPortMalloc(size_t size) { return qbt_malloc(size); }
void *pvPortZalloc(size_t size) { return qbt_calloc(1, size); }
void vPortFree(void *p)         { qbt_free(p); }

/* --- tasks ------------------------------------------------------------- */

#define TASKS 8
#define NAME_LEN 16
/* The sim runs threads on these stacks too (firmware/asm/thread-unix.c),
 * at the same sizes, so its pool and stack figures are the player's (its
 * 64-bit frames are bigger: a stack that fits there fits on the player) */
#define MIN_STACK (8 * 1024)

struct qbt_task {
    TaskFunction_t fn;
    void *arg;
    unsigned int id;
    void *stack;
    size_t stack_size;
    volatile eTaskState state;
    bool used;
    char name[NAME_LEN];
    jmp_buf end;                /* task_end_self(): back to task_entry() */
};

static struct qbt_task tasks[TASKS];

/* A task ends by returning from its Rockbox thread function, never by
 * thread_exit(): the sim frees a thread's context only on that return
 * (firmware/asm/thread-unix.c), so exiting leaked one per thread and per
 * Bluetooth on, until a new thread couldn't start. A FreeRTOS task ends
 * deep inside its own code (osi_thread_run()'s vTaskSuspend(NULL)), so it
 * jumps back here first. */
static void task_entry(int i)
{
    struct qbt_task *t = &tasks[i];
    if (setjmp(t->end) == 0)
    {
        t->fn(t->arg);
        t->state = eDeleted;    /* returned: FreeRTOS would assert, end it */
    }
}

#define ENTRY(i) static void entry##i(void) { task_entry(i); }
ENTRY(0) ENTRY(1) ENTRY(2) ENTRY(3) ENTRY(4) ENTRY(5) ENTRY(6) ENTRY(7)
static void (*const entries[TASKS])(void) = {
    entry0, entry1, entry2, entry3, entry4, entry5, entry6, entry7,
};

static struct qbt_task *self(void)
{
    unsigned int id = thread_self();
    for (int i = 0; i < TASKS; i++)
        if (tasks[i].used && tasks[i].id == id)
            return &tasks[i];
    return NULL;
}

BaseType_t xTaskCreatePinnedToCore(TaskFunction_t fn, const char *name,
                                   uint32_t stack_bytes, void *arg,
                                   UBaseType_t priority, TaskHandle_t *out,
                                   BaseType_t core)
{
    (void)core;
    int i;
    for (i = 0; i < TASKS && tasks[i].used; i++)
        ;
    if (i == TASKS)
        return pdFAIL;
    struct qbt_task *t = &tasks[i];
    /* B-T23: claimed before anything that can block (the pool's lock):
     * two tasks created at once never share a slot, nor one's entry the
     * other's function and argument */
    t->used = true;
    t->id = 0;
    size_t size = stack_bytes < MIN_STACK ? MIN_STACK : stack_bytes;
    size = (size + 7) & ~7;
    void *stack = qbt_malloc(size);
    if (!stack)
    {
        t->used = false;
        return pdFAIL;
    }
    memset(t, 0, sizeof *t);
    t->fn = fn;
    t->arg = arg;
    t->stack = stack;
    t->stack_size = size;
    t->state = eReady;
    t->used = true;
    strlcpy(t->name, name ? name : "bt", NAME_LEN);
    /* frozen, so the slot is complete before the thread can run */
    t->id = create_thread(entries[i], stack, size, CREATE_THREAD_FROZEN,
                          t->name IF_PRIO(, rb_priority(priority))
                          IF_COP(, CPU));
    if (t->id == 0)
    {
        qbt_free(stack);
        t->used = false;
        return pdFAIL;
    }
    if (out)
        *out = t;
    t->state = eRunning;
    thread_thaw(t->id);
    return pdPASS;
}

TaskHandle_t xTaskCreateStaticPinnedToCore(TaskFunction_t fn, const char *name,
                                           uint32_t stack_bytes, void *arg,
                                           UBaseType_t priority, StackType_t *stack,
                                           StaticTask_t *task, BaseType_t core)
{
    (void)fn; (void)name; (void)stack_bytes; (void)arg; (void)priority;
    (void)stack; (void)task; (void)core;
    return NULL;
}

static void task_end_self(eTaskState state)
{
    struct qbt_task *t = self();
    if (!t)
        thread_exit();          /* not one of ours: can't happen */
    t->state = state;
    longjmp(t->end, 1);
}

void vTaskSuspend(TaskHandle_t t)
{
    /* Bluedroid only suspends itself, at its end (osi_thread_run()) */
    if (!t || t == self())
        task_end_self(eSuspended);
}

void vTaskDelete(TaskHandle_t t)
{
    if (!t || t == self())
        task_end_self(eDeleted);
    if (!t->used)
        return;
    if (t->state != eSuspended && t->state != eDeleted)
    {
        /* can't be ended from outside: it keeps its slot and stack, and
         * qbt_port_stop() then keeps the pool */
        return;
    }
    thread_wait(t->id);
    qbt_free(t->stack);
    t->used = false;
}

void vTaskDelay(TickType_t ticks)
{
    if (ticks == 0)
        yield();
    else
        sleep(ticks);
}

void vTaskPrioritySet(TaskHandle_t t, UBaseType_t priority)
{
#ifdef HAVE_PRIORITY_SCHEDULING
    struct qbt_task *task = t ? t : self();
    if (task)
        thread_set_priority(task->id, rb_priority(priority));
#else
    (void)t; (void)priority;
#endif
}

char *pcTaskGetName(TaskHandle_t t)
{
    struct qbt_task *task = t ? t : self();
    return task ? task->name : (char *)"?";
}

eTaskState eTaskGetState(TaskHandle_t t)
{
    return (t && t->used) ? t->state : eDeleted;
}

TaskHandle_t xTaskGetCurrentTaskHandle(void)
{
    return self();
}

TickType_t xTaskGetTickCount(void)
{
    return current_tick;
}

/* only osi's thread debug dump uses these; Rockbox's threads don't preempt */
void vTaskSuspendAll(void) { }
BaseType_t xTaskResumeAll(void) { return pdFALSE; }

/* Stack use: create_thread() fills a stack with 0xdeadbeef; the untouched
 * words left at its bottom are what was never used (the most it ever
 * used, not now) */
static size_t stack_used(const void *stack, size_t size)
{
    const uint32_t *w = stack;
    size_t n = size / 4, i = 0;
    while (i < n && w[i] == 0xdeadbeef)
        i++;
    return (n - i) * 4;
}

int qbt_port_tasks(struct qbt_task_info *out, int max)
{
    int n = 0;
    for (int i = 0; i < TASKS && n < max; i++)
    {
        if (!tasks[i].used)
            continue;
        out[n].name = tasks[i].name;
        out[n].stack_size = tasks[i].stack_size;
        out[n].stack_used = stack_used(tasks[i].stack, tasks[i].stack_size);
        n++;
    }
    size_t size;
    const void *timer = qbt_timer_stack(&size);
    if (timer && n < max)
    {
        out[n].name = "bt timer";
        out[n].stack_size = size;
        out[n].stack_used = stack_used(timer, size);
        n++;
    }
    return n;
}

/* --- semaphores and mutexes ------------------------------------------- */

enum { SEM_COUNTING, SEM_MUTEX, SEM_RECURSIVE };

struct qbt_sem {
    int kind;
    struct semaphore s;
    UBaseType_t count, max;     /* ours: Rockbox's isn't readable */
    unsigned int owner;         /* recursive: holder's thread, depth */
    int depth;
};

static SemaphoreHandle_t sem_new(int kind, UBaseType_t max, UBaseType_t initial)
{
    struct qbt_sem *s = qbt_calloc(1, sizeof *s);
    if (!s)
        return NULL;
    s->kind = kind;
    s->max = max;
    s->count = initial;
    semaphore_init(&s->s, max, initial);
    return s;
}

SemaphoreHandle_t xSemaphoreCreateCounting(UBaseType_t max, UBaseType_t initial)
{
    return sem_new(SEM_COUNTING, max, initial);
}

SemaphoreHandle_t xSemaphoreCreateMutex(void)
{
    return sem_new(SEM_MUTEX, 1, 1);
}

SemaphoreHandle_t xSemaphoreCreateRecursiveMutex(void)
{
    return sem_new(SEM_RECURSIVE, 1, 1);
}

BaseType_t xSemaphoreTake(SemaphoreHandle_t s, TickType_t ticks)
{
    if (!s)
        return pdFALSE;
    if (semaphore_wait(&s->s, tmo(ticks)) != OBJ_WAIT_SUCCEEDED)
        return pdFALSE;
    s->count--;
    return pdTRUE;
}

BaseType_t xSemaphoreGive(SemaphoreHandle_t s)
{
    if (!s || s->count >= s->max)
        return pdFALSE;
    s->count++;
    semaphore_release(&s->s);
    return pdTRUE;
}

BaseType_t xSemaphoreTakeRecursive(SemaphoreHandle_t s, TickType_t ticks)
{
    if (!s)
        return pdFALSE;
    unsigned int me = thread_self();
    if (s->depth > 0 && s->owner == me)
    {
        s->depth++;
        return pdTRUE;
    }
    if (xSemaphoreTake(s, ticks) != pdTRUE)
        return pdFALSE;
    s->owner = me;
    s->depth = 1;
    return pdTRUE;
}

BaseType_t xSemaphoreGiveRecursive(SemaphoreHandle_t s)
{
    if (!s || s->depth == 0 || s->owner != thread_self())
        return pdFALSE;
    if (--s->depth == 0)
        xSemaphoreGive(s);
    return pdTRUE;
}

UBaseType_t uxSemaphoreGetCount(SemaphoreHandle_t s)
{
    return s ? s->count : 0;
}

void vSemaphoreDelete(SemaphoreHandle_t s)
{
    qbt_free(s);
}

/* --- queues ------------------------------------------------------------ */

struct qbt_queue {
    struct semaphore items, spaces;
    struct mutex lock;
    UBaseType_t length, size, head, count;
    unsigned char *buf;
};

QueueHandle_t xQueueCreate(UBaseType_t length, UBaseType_t item_size)
{
    if (!length || !item_size)
        return NULL;
    struct qbt_queue *q = qbt_calloc(1, sizeof *q);
    if (!q)
        return NULL;
    q->buf = qbt_malloc((size_t)length * item_size);
    if (!q->buf)
    {
        qbt_free(q);
        return NULL;
    }
    q->length = length;
    q->size = item_size;
    semaphore_init(&q->items, length, 0);
    semaphore_init(&q->spaces, length, length);
    mutex_init(&q->lock);
    return q;
}

BaseType_t xQueueGenericSend(QueueHandle_t q, const void *item, TickType_t ticks,
                             bool front)
{
    if (!q || semaphore_wait(&q->spaces, tmo(ticks)) != OBJ_WAIT_SUCCEEDED)
        return errQUEUE_FULL;
    mutex_lock(&q->lock);
    UBaseType_t slot;
    if (front)
    {
        q->head = (q->head + q->length - 1) % q->length;
        slot = q->head;
    }
    else
        slot = (q->head + q->count) % q->length;
    memcpy(q->buf + (size_t)slot * q->size, item, q->size);
    q->count++;
    mutex_unlock(&q->lock);
    semaphore_release(&q->items);
    return pdPASS;
}

BaseType_t xQueueReceive(QueueHandle_t q, void *out, TickType_t ticks)
{
    if (!q || semaphore_wait(&q->items, tmo(ticks)) != OBJ_WAIT_SUCCEEDED)
        return pdFALSE;
    mutex_lock(&q->lock);
    memcpy(out, q->buf + (size_t)q->head * q->size, q->size);
    q->head = (q->head + 1) % q->length;
    q->count--;
    mutex_unlock(&q->lock);
    semaphore_release(&q->spaces);
    return pdTRUE;
}

UBaseType_t uxQueueMessagesWaiting(QueueHandle_t q)
{
    return q ? q->count : 0;
}

UBaseType_t uxQueueSpacesAvailable(QueueHandle_t q)
{
    return q ? q->length - q->count : 0;
}

void vQueueDelete(QueueHandle_t q)
{
    if (!q)
        return;
    qbt_free(q->buf);
    qbt_free(q);
}

/* --- start and stop ---------------------------------------------------- */

/* B-T23: a task the last stop couldn't end (it missed osi's 1 s join:
 * Bluedroid freed its queues under it) keeps its slot. Reaped here once
 * it has ended; while it runs, nothing starts again (its slot wiped under
 * it, its entry would run the next task's function with its argument) */
static int reap(void)
{
    int running = 0;
    for (int i = 0; i < TASKS; i++)
    {
        if (!tasks[i].used)
            continue;
        if (tasks[i].state != eSuspended && tasks[i].state != eDeleted)
        {
            running++;
            continue;
        }
        if (tasks[i].id)
            thread_wait(tasks[i].id);
        qbt_free(tasks[i].stack);       /* nothing if the pool's gone */
        tasks[i].used = false;
    }
    return running;
}

const char *qbt_port_unended(void)
{
    for (int i = 0; i < TASKS; i++)
        if (tasks[i].used &&
            tasks[i].state != eSuspended && tasks[i].state != eDeleted)
            return tasks[i].name;
    return NULL;
}

int qbt_port_start(void)
{
    if (reap())
        return -1;
    memset(tasks, 0, sizeof tasks);
    crit_depth = 0;
    return qbt_timer_start();
}

bool qbt_port_stop(void)
{
    qbt_timer_stop();
    /* a thread still running would run on freed memory: then the pool
     * must stay (false) */
    bool ended = true;
    for (int i = 0; i < TASKS; i++)
    {
        if (!tasks[i].used)
            continue;
        if (tasks[i].state != eSuspended && tasks[i].state != eDeleted)
            ended = false;
        else
            thread_wait(tasks[i].id);
    }
    return ended;
}

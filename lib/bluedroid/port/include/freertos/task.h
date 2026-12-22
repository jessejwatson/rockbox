/* SPDX-License-Identifier: GPL-2.0-or-later */
#ifndef QUAVER_BT_FREERTOS_TASK_H
#define QUAVER_BT_FREERTOS_TASK_H
#include "freertos/FreeRTOS.h"

typedef struct qbt_task *TaskHandle_t;
typedef void (*TaskFunction_t)(void *arg);
typedef enum { eRunning, eReady, eBlocked, eSuspended, eDeleted, eInvalid } eTaskState;

BaseType_t xTaskCreatePinnedToCore(TaskFunction_t fn, const char *name,
                                   uint32_t stack_bytes, void *arg,
                                   UBaseType_t priority, TaskHandle_t *out,
                                   BaseType_t core);
#define xTaskCreate(fn, name, stack, arg, prio, out) \
        xTaskCreatePinnedToCore(fn, name, stack, arg, prio, out, tskNO_AFFINITY)
/* static task memory isn't used on Rockbox: always fails */
TaskHandle_t xTaskCreateStaticPinnedToCore(TaskFunction_t fn, const char *name,
                                           uint32_t stack_bytes, void *arg,
                                           UBaseType_t priority, StackType_t *stack,
                                           StaticTask_t *task, BaseType_t core);
void vTaskDelete(TaskHandle_t t);
void vTaskDelay(TickType_t ticks);
void vTaskSuspend(TaskHandle_t t);
void vTaskPrioritySet(TaskHandle_t t, UBaseType_t priority);
char *pcTaskGetName(TaskHandle_t t);
eTaskState eTaskGetState(TaskHandle_t t);
TaskHandle_t xTaskGetCurrentTaskHandle(void);
TickType_t xTaskGetTickCount(void);
void vTaskSuspendAll(void);
BaseType_t xTaskResumeAll(void);
#endif

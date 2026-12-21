/* SPDX-License-Identifier: GPL-2.0-or-later */
#ifndef QUAVER_BT_FREERTOS_SEMPHR_H
#define QUAVER_BT_FREERTOS_SEMPHR_H
#include "freertos/FreeRTOS.h"
#include "freertos/queue.h"

typedef struct qbt_sem *SemaphoreHandle_t;

SemaphoreHandle_t xSemaphoreCreateCounting(UBaseType_t max, UBaseType_t initial);
SemaphoreHandle_t xSemaphoreCreateMutex(void);
SemaphoreHandle_t xSemaphoreCreateRecursiveMutex(void);
#define xSemaphoreCreateBinary() xSemaphoreCreateCounting(1, 0)
BaseType_t xSemaphoreTake(SemaphoreHandle_t s, TickType_t ticks);
BaseType_t xSemaphoreGive(SemaphoreHandle_t s);
BaseType_t xSemaphoreTakeRecursive(SemaphoreHandle_t s, TickType_t ticks);
BaseType_t xSemaphoreGiveRecursive(SemaphoreHandle_t s);
UBaseType_t uxSemaphoreGetCount(SemaphoreHandle_t s);
void vSemaphoreDelete(SemaphoreHandle_t s);
#define xSemaphoreGiveFromISR(s, woken) xSemaphoreGive(s)
#define xSemaphoreTakeFromISR(s, woken) xSemaphoreTake(s, 0)
#endif

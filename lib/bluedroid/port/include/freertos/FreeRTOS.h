/* SPDX-License-Identifier: GPL-2.0-or-later */
/* The part of FreeRTOS's API Bluedroid uses, on Rockbox's kernel
 * (lib/bluedroid/port/freertos.c). Ticks are Rockbox ticks (HZ 100, 10 ms);
 * portMAX_DELAY blocks. Objects come from Bluetooth's pool (port/heap.c). */
#ifndef QUAVER_BT_FREERTOS_H
#define QUAVER_BT_FREERTOS_H
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include "esp_attr.h"     /* ESP-IDF's FreeRTOS brings these in */

typedef int BaseType_t;
typedef unsigned int UBaseType_t;
typedef uint32_t TickType_t;
typedef uint8_t StackType_t;            /* ESP-IDF: stack sizes in bytes */
typedef struct { int unused; } StaticTask_t;
typedef struct { int unused; } StaticSemaphore_t;
typedef struct { int unused; } StaticQueue_t;

#define pdTRUE                  1
#define pdFALSE                 0
#define pdPASS                  1
#define pdFAIL                  0
#define errQUEUE_FULL           0
#define errQUEUE_EMPTY          0
#define portMAX_DELAY           ((TickType_t)0xffffffffu)
#define portTICK_PERIOD_MS      10
#define portTICK_RATE_MS        portTICK_PERIOD_MS
#define pdMS_TO_TICKS(ms)       ((TickType_t)(((ms) + portTICK_PERIOD_MS - 1) / portTICK_PERIOD_MS))
#define configMAX_PRIORITIES    25
#define configTICK_RATE_HZ      (1000 / portTICK_PERIOD_MS)
#define tskNO_AFFINITY          0x7fffffff
#define tskIDLE_PRIORITY        0
#define portNUM_PROCESSORS      1

typedef int portMUX_TYPE;
#define portMUX_INITIALIZER_UNLOCKED 0
void qbt_critical_enter(void);
void qbt_critical_exit(void);
#define portENTER_CRITICAL(mux)         qbt_critical_enter()
#define portEXIT_CRITICAL(mux)          qbt_critical_exit()
#define portENTER_CRITICAL_ISR(mux)     qbt_critical_enter()
#define portEXIT_CRITICAL_ISR(mux)      qbt_critical_exit()
#define taskENTER_CRITICAL(mux)         qbt_critical_enter()
#define taskEXIT_CRITICAL(mux)          qbt_critical_exit()
#define portYIELD_FROM_ISR(x)           ((void)(x))
#define xPortGetCoreID()                0

void *pvPortMalloc(size_t size);
void *pvPortZalloc(size_t size);
void vPortFree(void *p);

#endif

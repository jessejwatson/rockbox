/* SPDX-License-Identifier: GPL-2.0-or-later */
#ifndef QUAVER_BT_FREERTOS_QUEUE_H
#define QUAVER_BT_FREERTOS_QUEUE_H
#include "freertos/FreeRTOS.h"

typedef struct qbt_queue *QueueHandle_t;

QueueHandle_t xQueueCreate(UBaseType_t length, UBaseType_t item_size);
BaseType_t xQueueGenericSend(QueueHandle_t q, const void *item, TickType_t ticks,
                             bool front);
#define xQueueSend(q, item, ticks)        xQueueGenericSend(q, item, ticks, false)
#define xQueueSendToBack(q, item, ticks)  xQueueGenericSend(q, item, ticks, false)
#define xQueueSendToFront(q, item, ticks) xQueueGenericSend(q, item, ticks, true)
#define xQueueSendFromISR(q, item, woken) xQueueGenericSend(q, item, 0, false)
BaseType_t xQueueReceive(QueueHandle_t q, void *out, TickType_t ticks);
UBaseType_t uxQueueMessagesWaiting(QueueHandle_t q);
UBaseType_t uxQueueSpacesAvailable(QueueHandle_t q);
void vQueueDelete(QueueHandle_t q);
#endif

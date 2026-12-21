/* SPDX-License-Identifier: GPL-2.0-or-later */
/* FreeRTOS software timers: only their handle type, which osal's headers
 * name (Bluedroid's timers are esp_timer's, port/esp_timer.c) */
#ifndef QUAVER_BT_FREERTOS_TIMERS_H
#define QUAVER_BT_FREERTOS_TIMERS_H
#include "freertos/FreeRTOS.h"
typedef struct qbt_freertos_timer *TimerHandle_t;
#endif

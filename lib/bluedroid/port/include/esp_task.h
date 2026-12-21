/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's task constants (priorities are mapped in port/freertos.c) */
#ifndef QUAVER_BT_ESP_TASK_H
#define QUAVER_BT_ESP_TASK_H
#include "freertos/FreeRTOS.h"
#define ESP_TASK_PRIO_MAX       (configMAX_PRIORITIES)
#define ESP_TASK_PRIO_MIN       (0)
#define ESP_TASK_BT_CONTROLLER_PRIO (ESP_TASK_PRIO_MAX - 2)
#define ESP_TASK_BT_CONTROLLER_STACK (4096)
#define ESP_TASK_TIMER_PRIO     (ESP_TASK_PRIO_MAX - 3)
#endif

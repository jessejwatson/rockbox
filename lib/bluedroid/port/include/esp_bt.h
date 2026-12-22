/* SPDX-License-Identifier: GPL-2.0-or-later */
/* What Bluedroid wants from ESP-IDF's controller API. Quaver has no ESP
 * controller (BT_CONTROLLER_INCLUDED is FALSE): HCI goes through
 * esp_bluedroid_attach_hci_driver(), see port/hci.c. */
#ifndef QUAVER_BT_ESP_BT_H
#define QUAVER_BT_ESP_BT_H
#include <stdbool.h>
#include <stdint.h>
#include "esp_err.h"
typedef enum {
    ESP_PWR_LVL_N0 = 0, ESP_PWR_LVL_N1, ESP_PWR_LVL_N2, ESP_PWR_LVL_N3,
    ESP_PWR_LVL_N4, ESP_PWR_LVL_N5, ESP_PWR_LVL_N6, ESP_PWR_LVL_N7,
    ESP_PWR_LVL_INVALID = 0xFF,
} esp_power_level_t;
typedef enum {
    ESP_BT_MODE_IDLE = 0, ESP_BT_MODE_BLE, ESP_BT_MODE_CLASSIC_BT, ESP_BT_MODE_BTDM,
} esp_bt_mode_t;
#endif

/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's system calls Bluedroid uses */
#ifndef QUAVER_BT_ESP_SYSTEM_H
#define QUAVER_BT_ESP_SYSTEM_H
#include <stddef.h>
#include <stdint.h>
#include "esp_err.h"
#include "esp_attr.h"
uint32_t esp_random(void);
void esp_fill_random(void *buf, size_t len);
#endif

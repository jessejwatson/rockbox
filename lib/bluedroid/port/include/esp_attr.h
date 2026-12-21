/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's placement attributes: no meaning on Rockbox */
#ifndef QUAVER_BT_ESP_ATTR_H
#define QUAVER_BT_ESP_ATTR_H
#define IRAM_ATTR
#define DRAM_ATTR
#define RTC_DATA_ATTR
#define EXT_RAM_BSS_ATTR
#define WORD_ALIGNED_ATTR __attribute__((aligned(4)))
#endif

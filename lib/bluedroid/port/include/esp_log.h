/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's logging, onto Rockbox's debug output (port/log.c) */
#ifndef QUAVER_BT_ESP_LOG_H
#define QUAVER_BT_ESP_LOG_H
#include <stdint.h>
#include <inttypes.h>
#include <stddef.h>
typedef enum {
    ESP_LOG_NONE, ESP_LOG_ERROR, ESP_LOG_WARN, ESP_LOG_INFO, ESP_LOG_DEBUG,
    ESP_LOG_VERBOSE,
} esp_log_level_t;
void esp_log_write(esp_log_level_t level, const char *tag, const char *format, ...)
    __attribute__((format(printf, 3, 4)));
uint32_t esp_log_timestamp(void);
void esp_log_buffer_hex_internal(const char *tag, const void *buffer,
                                 uint16_t buff_len, esp_log_level_t level);
#define LOG_FORMAT(letter, format)  #letter " (%" PRIu32 ") %s: " format "\n"
#ifndef LOG_LOCAL_LEVEL
#define LOG_LOCAL_LEVEL ESP_LOG_WARN
#endif
#define ESP_LOG_LEVEL(level, tag, format, ...) do { \
        if ((level) <= LOG_LOCAL_LEVEL) \
            esp_log_write(level, tag, "%s: " format "\n", tag, ##__VA_ARGS__); \
    } while (0)
#define ESP_LOGE(tag, format, ...) ESP_LOG_LEVEL(ESP_LOG_ERROR,   tag, format, ##__VA_ARGS__)
#define ESP_LOGW(tag, format, ...) ESP_LOG_LEVEL(ESP_LOG_WARN,    tag, format, ##__VA_ARGS__)
#define ESP_LOGI(tag, format, ...) ESP_LOG_LEVEL(ESP_LOG_INFO,    tag, format, ##__VA_ARGS__)
#define ESP_LOGD(tag, format, ...) ESP_LOG_LEVEL(ESP_LOG_DEBUG,   tag, format, ##__VA_ARGS__)
#define ESP_LOGV(tag, format, ...) ESP_LOG_LEVEL(ESP_LOG_VERBOSE, tag, format, ##__VA_ARGS__)
#define ESP_EARLY_LOGE ESP_LOGE
#define ESP_EARLY_LOGW ESP_LOGW
#define ESP_EARLY_LOGI ESP_LOGI
#define ESP_LOG_BUFFER_HEX_LEVEL(tag, buf, len, level) \
        esp_log_buffer_hex_internal(tag, buf, len, level)
#define esp_rom_printf(...) esp_log_write(ESP_LOG_INFO, "rom", __VA_ARGS__)
#endif

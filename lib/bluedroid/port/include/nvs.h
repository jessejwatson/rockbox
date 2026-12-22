/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's NVS, as files on the card: /.quaver/bluetooth/<namespace>.<key>
 * (port/nvs.c). Bluedroid keeps its config (bonded devices, link keys)
 * there. Each blob is written to a temp file, then renamed over. */
#ifndef QUAVER_BT_NVS_H
#define QUAVER_BT_NVS_H
#include <stddef.h>
#include <stdint.h>
#include "esp_err.h"
typedef uint32_t nvs_handle_t;
typedef enum { NVS_READONLY, NVS_READWRITE } nvs_open_mode_t;
#define NVS_KEY_NAME_MAX_SIZE 16
#define NVS_NS_NAME_MAX_SIZE  16
esp_err_t nvs_open(const char *ns, nvs_open_mode_t mode, nvs_handle_t *out);
void nvs_close(nvs_handle_t h);
esp_err_t nvs_get_blob(nvs_handle_t h, const char *key, void *out, size_t *length);
esp_err_t nvs_set_blob(nvs_handle_t h, const char *key, const void *value, size_t length);
esp_err_t nvs_erase_key(nvs_handle_t h, const char *key);
esp_err_t nvs_commit(nvs_handle_t h);
#endif

/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's NVS as files (B-T03): a blob is /.quaver/bluetooth/<ns>.<key>,
 * written to a temp file and renamed over, so a power cut leaves the old
 * blob or the new one. Bluedroid keeps its config in it: bonded devices and
 * their link keys. Those are secrets: the companion doesn't sync this
 * folder (docs/quaver/BLUETOOTH.md). */
#include "config.h"
#include "system.h"
#include "file.h"
#include "dir.h"
#include <stdio.h>
#include <string.h>
#include "string-extra.h"
#include "nvs.h"

#define DIR_PATH "/.quaver/bluetooth"
#define HANDLES 4

static char spaces[HANDLES][NVS_NS_NAME_MAX_SIZE];

static bool name_ok(const char *s, size_t max)
{
    size_t n = s ? strlen(s) : 0;
    if (n == 0 || n >= max)
        return false;
    for (size_t i = 0; i < n; i++)
        if (s[i] == '/' || s[i] == '\\' || (s[i] == '.' && i == 0))
            return false;
    return true;
}

static bool path_of(nvs_handle_t h, const char *key, char *buf, size_t size)
{
    if (h < 1 || h > HANDLES || !spaces[h - 1][0] ||
        !name_ok(key, NVS_KEY_NAME_MAX_SIZE))
        return false;
    snprintf(buf, size, DIR_PATH "/%s.%s", spaces[h - 1], key);
    return true;
}

esp_err_t nvs_open(const char *ns, nvs_open_mode_t mode, nvs_handle_t *out)
{
    (void)mode;
    if (!name_ok(ns, NVS_NS_NAME_MAX_SIZE) || !out)
        return ESP_ERR_INVALID_ARG;
    for (int i = 0; i < HANDLES; i++)
        if (!spaces[i][0])
        {
            strlcpy(spaces[i], ns, sizeof spaces[i]);
            *out = i + 1;
            mkdir("/.quaver");
            mkdir(DIR_PATH);
            return ESP_OK;
        }
    return ESP_ERR_NO_MEM;
}

void nvs_close(nvs_handle_t h)
{
    if (h >= 1 && h <= HANDLES)
        spaces[h - 1][0] = '\0';
}

esp_err_t nvs_get_blob(nvs_handle_t h, const char *key, void *out, size_t *length)
{
    char path[MAX_PATH];
    if (!length || !path_of(h, key, path, sizeof path))
        return ESP_ERR_INVALID_ARG;
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return ESP_ERR_NVS_NOT_FOUND;
    off_t size = ffilesize(fd);
    esp_err_t err = ESP_OK;
    if (out)
    {
        if ((size_t)size > *length)
            err = ESP_ERR_INVALID_SIZE;
        else if (read(fd, out, size) != size)
            err = ESP_FAIL;
    }
    close(fd);
    *length = size;
    return err;
}

esp_err_t nvs_set_blob(nvs_handle_t h, const char *key, const void *value, size_t length)
{
    char path[MAX_PATH], tmp[MAX_PATH];
    if (!path_of(h, key, path, sizeof path))
        return ESP_ERR_INVALID_ARG;
    snprintf(tmp, sizeof tmp, "%s.tmp", path);
    int fd = open(tmp, O_WRONLY | O_CREAT | O_TRUNC, 0666);
    if (fd < 0)
        return ESP_FAIL;
    bool ok = write(fd, value, length) == (ssize_t)length;
    ok = close(fd) == 0 && ok;
    if (ok && rename(tmp, path) < 0)
    {
        /* a rename that won't replace (the sim on some hosts) */
        remove(path);
        ok = rename(tmp, path) == 0;
    }
    if (!ok)
        remove(tmp);
    return ok ? ESP_OK : ESP_FAIL;
}

esp_err_t nvs_erase_key(nvs_handle_t h, const char *key)
{
    char path[MAX_PATH];
    if (!path_of(h, key, path, sizeof path))
        return ESP_ERR_INVALID_ARG;
    return remove(path) == 0 ? ESP_OK : ESP_ERR_NVS_NOT_FOUND;
}

esp_err_t nvs_commit(nvs_handle_t h)
{
    (void)h;    /* each set is already on the card */
    return ESP_OK;
}

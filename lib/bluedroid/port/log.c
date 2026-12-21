/* SPDX-License-Identifier: GPL-2.0-or-later */
/* ESP-IDF's logging (Bluedroid's traces) on Rockbox (B-T03): printed in
 * the sim, logf on the player, and appended to a file on the card when
 * apps/quaver_bt.c names one. Levels are set in include/sdkconfig.h. */
#include "config.h"
#include "system.h"
#include "kernel.h"
#include "file.h"
#include "logf.h"
#include <stdio.h>
#include <stdarg.h>
#include <string.h>
#include "esp_log.h"
#include "qbt_port.h"

static const char *log_path;

void qbt_log_file(const char *path)
{
    log_path = path;
}

static void out(const char *s)
{
#ifdef SIMULATOR
    printf("bt: %s", s);
    fflush(stdout);
#else
    logf("bt: %s", s);
#endif
    if (log_path)
    {
        int fd = open(log_path, O_WRONLY | O_CREAT | O_APPEND, 0666);
        if (fd >= 0)
        {
            write(fd, s, strlen(s));
            close(fd);
        }
    }
}

void esp_log_write(esp_log_level_t level, const char *tag, const char *format, ...)
{
    (void)level; (void)tag;
    char buf[256];
    va_list ap;
    va_start(ap, format);
    vsnprintf(buf, sizeof buf, format, ap);
    va_end(ap);
    size_t n = strlen(buf);
    if (n == 0 || buf[n - 1] != '\n')
    {
        if (n > sizeof buf - 2)
            n = sizeof buf - 2;
        buf[n] = '\n';
        buf[n + 1] = '\0';
    }
    out(buf);
}

uint32_t esp_log_timestamp(void)
{
    return current_tick * (1000 / HZ);
}

void esp_log_buffer_hex_internal(const char *tag, const void *buffer,
                                 uint16_t len, esp_log_level_t level)
{
    const unsigned char *b = buffer;
    char line[16 * 3 + 32];
    for (uint16_t i = 0; i < len; i += 16)
    {
        int n = snprintf(line, sizeof line, "%s:", tag);
        for (uint16_t j = i; j < len && j < i + 16; j++)
            n += snprintf(line + n, sizeof line - n, " %02x", b[j]);
        esp_log_write(level, tag, "%s", line);
    }
}

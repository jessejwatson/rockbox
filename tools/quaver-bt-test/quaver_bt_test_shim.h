/* quaver (B-T07): what apps/quaver_bt_devices.c's core needs from Rockbox,
 * on the build machine, for tools/quaver-bt-test/. quaver_bt_api.h is
 * quaver.h's Bluetooth block, extracted by run.sh, so it can't drift. */
#ifndef QUAVER_BT_TEST_SHIM_H
#define QUAVER_BT_TEST_SHIM_H
#include <fcntl.h>
#include <stdarg.h>
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

#define HZ 100

/* paths: under the test's own directory */
extern const char *test_root;
static inline const char *test_path(const char *p, char *buf, size_t n)
{
    snprintf(buf, n, "%s%s", test_root, p);
    return buf;
}
static inline int t_open(const char *p, int f, ...)
{
    char b[512];
    return open(test_path(p, b, sizeof(b)), f, 0666);
}
static inline int t_mkdir(const char *p)
{
    char b[512];
    return mkdir(test_path(p, b, sizeof(b)), 0777);
}
static inline int t_rename(const char *a, const char *b)
{
    char x[512], y[512];
    return rename(test_path(a, x, sizeof(x)), test_path(b, y, sizeof(y)));
}
static inline int t_remove(const char *p)
{
    char b[512];
    return remove(test_path(p, b, sizeof(b)));
}
#define open    t_open
#define mkdir   t_mkdir
#define rename  t_rename
#define remove  t_remove

static inline int fdprintf(int fd, const char *fmt, ...)
{
    char buf[512];
    va_list ap;
    va_start(ap, fmt);
    int n = vsnprintf(buf, sizeof(buf), fmt, ap);
    va_end(ap);
    return write(fd, buf, n) == n ? n : -1;
}

/* Rockbox's read_line(): one line without its newline; 0 at the end */
static inline int read_line(int fd, char *buf, int size)
{
    int n = 0;
    char c;
    while (read(fd, &c, 1) == 1)
    {
        if (c == '\n')
        {
            buf[n] = 0;
            return n + 1;
        }
        if (n < size - 1)
            buf[n++] = c;
    }
    buf[n] = 0;
    return n;
}

static inline char *strmemccpy(char *dst, const char *src, size_t n)
{
    char *p = memccpy(dst, src, 0, n);
    if (!p && n)
        dst[n - 1] = 0;
    return p;
}

#define QUAVER_BLUETOOTH
#include "quaver_bt_api.h"
#endif

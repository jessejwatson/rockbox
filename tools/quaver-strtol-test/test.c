/* Host test for firmware/libc/strtol.c and strtoul.c (B-T06): Rockbox's
 * strtol()/strtoul(), built here as rb_strtol()/rb_strtoul(), against the
 * host C library's, on edge cases: every base, signs, whitespace, 0x and
 * 0 prefixes, overflow, invalid bases and where endptr points. The value,
 * errno and endptr must all match.
 * SPDX-License-Identifier: GPL-2.0-or-later */
#include <errno.h>
#include <limits.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

long rb_strtol(const char *s, char **end, int base);
unsigned long rb_strtoul(const char *s, char **end, int base);

static int fails, checks;

/* An invalid base (not 0 or 2..36): C leaves it undefined, POSIX asks
 * only for EINVAL. glibc's endptr then varies; ours points at s (nothing
 * converted), so it isn't compared. */
static int valid(int base) { return base == 0 || (base >= 2 && base <= 36); }

static void one(const char *s, int base)
{
    char *e1, *e2;
    int r1, r2;

    errno = 0; long a = strtol(s, &e1, base); r1 = errno;
    errno = 0; long b = rb_strtol(s, &e2, base); r2 = errno;
    checks++;
    if (a != b || (valid(base) && e1 != e2) || r1 != r2) {
        fails++;
        printf("FAIL strtol(\"%s\", %d): host %ld end+%td errno %d, "
               "rockbox %ld end+%td errno %d\n",
               s, base, a, e1 - s, r1, b, e2 - s, r2);
    }

    errno = 0; unsigned long c = strtoul(s, &e1, base); r1 = errno;
    errno = 0; unsigned long d = rb_strtoul(s, &e2, base); r2 = errno;
    checks++;
    if (c != d || (valid(base) && e1 != e2) || r1 != r2) {
        fails++;
        printf("FAIL strtoul(\"%s\", %d): host %lu end+%td errno %d, "
               "rockbox %lu end+%td errno %d\n",
               s, base, c, e1 - s, r1, d, e2 - s, r2);
    }
}

int main(void)
{
    char buf[128];
    static const char *const cases[] = {
        "", " ", "+", "-", "0", "-0", "+0", "00", "1", "-1", "+1", "12345",
        "  42", "\t\n\v\f\r 42", "42  ", "4 2", "--1", "+-1", "-+1", " -7x",
        "0x", "0X", "0x1f", "0X1F", "-0x1f", "0xg", "0x 1", " 0x10", "0x0x1",
        "010", "08", "0b101", "z", "Z", "zz", "-zz", "9", "a", "f", "g",
        "1e3", "12abc", "abc12", "\xff" "1", "1\xff",
        "2147483647", "2147483648", "-2147483648", "-2147483649",
        "4294967295", "4294967296", "-4294967295", "-4294967296",
        "9223372036854775807", "9223372036854775808",
        "-9223372036854775808", "-9223372036854775809",
        "18446744073709551615", "18446744073709551616",
        "-18446744073709551615", "-18446744073709551616",
        "99999999999999999999999999999999", "-99999999999999999999999999999",
        "0x7fffffff", "0x80000000", "0xffffffff", "0x100000000",
        "-0x80000000", "-0x80000001", "0x7fffffffffffffff",
        "0x8000000000000000", "0xffffffffffffffff", "0x10000000000000000",
        "017777777777", "020000000000", "037777777777", "040000000000",
        "1111111111111111111111111111111", "11111111111111111111111111111111",
        "100000000000000000000000000000000",
        "zik0zj", "zik0zk", "1z141z3", "1z141z4", "3w5e11264sgsf",
    };
    static const int bases[] = { 0, 2, 3, 7, 8, 10, 11, 16, 17, 35, 36,
                                 -1, 1, 37, 100 };

    for (size_t i = 0; i < sizeof cases / sizeof *cases; i++)
        for (size_t j = 0; j < sizeof bases / sizeof *bases; j++)
            one(cases[i], bases[j]);

    /* Around the limits, in every base 2..36 */
    static const unsigned long long edges[] = {
        0, 1, LONG_MAX, (unsigned long long)LONG_MAX + 1, ULONG_MAX,
        (unsigned long long)ULONG_MAX + 1, (unsigned long long)ULONG_MAX * 3,
    };
    for (int base = 2; base <= 36; base++)
        for (size_t i = 0; i < sizeof edges / sizeof *edges; i++)
            for (int sign = 0; sign < 2; sign++) {
                unsigned long long v = edges[i];
                char digits[80], *p = digits + sizeof digits;
                *--p = 0;
                do { *--p = "0123456789abcdefghijklmnopqrstuvwxyz"[v % base]; v /= base; } while (v);
                snprintf(buf, sizeof buf, "%s%s", sign ? "-" : "", p);
                one(buf, base);
                if (base == 16) {
                    snprintf(buf, sizeof buf, "%s0x%s", sign ? "-" : "", p);
                    one(buf, 0);
                    one(buf, 16);
                }
            }

    printf("%d checks, %d failed\n", checks, fails);
    return fails != 0;
}

/* SPDX-License-Identifier: GPL-2.0-or-later */
/* Bluedroid's assert(), ahead of Rockbox's firmware/include/assert.h, whose
 * config.h shares its include guard with Bluedroid's osi/config.h. Like
 * ESP-IDF's, a failed assert stops: a panic naming the file and line. */
#ifndef QUAVER_BT_ASSERT_H
#define QUAVER_BT_ASSERT_H
void qbt_assert_failed(const char *file, int line) __attribute__((noreturn));
#define assert(x) ((x) ? (void)0 : qbt_assert_failed(__FILE__, __LINE__))
#endif

/* SPDX-License-Identifier: GPL-2.0-or-later */
/* quaver (B-T03): the player's libc has no <arpa/inet.h>; Bluedroid uses
 * only the byte-order conversions (big-endian on the wire). Player builds
 * only (bluedroid.make): the sim has the host's. */
#ifndef QUAVER_BT_ARPA_INET_H
#define QUAVER_BT_ARPA_INET_H
#include <stdint.h>
#if __BYTE_ORDER__ == __ORDER_BIG_ENDIAN__
#define ntohs(x) ((uint16_t)(x))
#define ntohl(x) ((uint32_t)(x))
#else
#define ntohs(x) __builtin_bswap16((uint16_t)(x))
#define ntohl(x) __builtin_bswap32((uint32_t)(x))
#endif
#define htons(x) ntohs(x)
#define htonl(x) ntohl(x)
#endif

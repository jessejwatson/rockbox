/* SPDX-License-Identifier: GPL-2.0-or-later */
/* SMP is LE's pairing; Quaver builds no BLE (include/sdkconfig.h), so
 * stack/smp isn't imported. With BLE off, Bluedroid still names two SMP
 * calls on LE-only paths: these are their answers when no LE pairing can
 * exist. (ESP-IDF's own link drops those paths with --gc-sections.) */
#include <stdint.h>
#include <stdbool.h>

/* btc_main.c: is an SMP pairing in progress? (0: idle) */
uint8_t smp_get_state(void)
{
    return 0;
}

/* btm_sec.c, BTM_SecBondCancel(): cancel an LE pairing. There is none:
 * FALSE (BOOLEAN), as SMP would answer with nothing to cancel. */
unsigned char SMP_PairCancel(unsigned char *bd_addr)
{
    (void)bd_addr;
    return 0;
}

/***************************************************************************
 *             __________               __   ___.
 *   Open      \______   \ ____   ____ |  | _\_ |__   _______  ___
 *   Source     |       _//  _ \_/ ___\|  |/ /| __ \ /  _ \  \/  /
 *   Jukebox    |    |   (  <_> )  \___|    < | \_\ (  <_> > <  <
 *   Firmware   |____|_  /\____/ \___  >__|_ \|___  /\____/__/\_ \
 *                     \/            \/     \/    \/            \/
 *
 * Copyright (C) 2026 the Quaver contributors
 *
 * This program is free software; you can redistribute it and/or
 * modify it under the terms of the GNU General Public License
 * as published by the Free Software Foundation; either version 2
 * of the License, or (at your option) any later version.
 *
 * This software is distributed on an "AS IS" basis, WITHOUT WARRANTY OF ANY
 * KIND, either express or implied.
 *
 ****************************************************************************/

/* quaver (B-T06): MIPS32 coprocessor 0 access, written from the register
 * map in the MIPS32 Architecture For Programmers, Volume III (the
 * Privileged Resource Architecture). It replaces Linux's
 * include/asm-mips/mipsregs.h, which is GPLv2-only and so can't be in a
 * GPLv3 firmware. Only what Rockbox uses is here, under the same names, so
 * no call site changes; the code generated is the same instruction for
 * instruction. Rockbox's MIPS targets are 32-bit, so every register is
 * read and written with mfc0/mtc0. */

#ifndef _MIPSREGS_H
#define _MIPSREGS_H

/* Status register: IE, the global interrupt enable (bit 0) */
#define ST0_IE      0x00000001

/* PageMask for 4 KiB pages (its Mask field all 0), and the page size as a
 * shift (2^12) */
#define PM_4K       0x00000000
#define PL_4K       12

#ifndef __ASSEMBLER__

/* Read CP0 register `reg` (written as $n), select 0. */
#define __mips_read_c0(reg)                                     \
({  unsigned int __val;                                         \
    __asm__ __volatile__("mfc0\t%0, " #reg "\n\t"               \
                         : "=r" (__val));                       \
    __val; })

/* Write CP0 register `reg`, select 0. %z0: $0 when val is constant 0. */
#define __mips_write_c0(reg, val)                               \
do {                                                            \
    __asm__ __volatile__("mtc0\t%z0, " #reg "\n\t"              \
                         : : "Jr" (val));                       \
} while (0)

/* CP0 registers by number (select 0), Vol. III */
#define write_c0_index(val)     __mips_write_c0($0, val)    /* Index */
#define write_c0_entrylo0(val)  __mips_write_c0($2, val)    /* EntryLo0 */
#define write_c0_entrylo1(val)  __mips_write_c0($3, val)    /* EntryLo1 */
#define read_c0_pagemask()      __mips_read_c0($5)          /* PageMask */
#define write_c0_pagemask(val)  __mips_write_c0($5, val)
#define read_c0_wired()         __mips_read_c0($6)          /* Wired */
#define write_c0_wired(val)     __mips_write_c0($6, val)
#define read_c0_badvaddr()      __mips_read_c0($8)          /* BadVAddr */
#define read_c0_count()         __mips_read_c0($9)          /* Count */
#define read_c0_entryhi()       __mips_read_c0($10)         /* EntryHi */
#define write_c0_entryhi(val)   __mips_write_c0($10, val)
#define read_c0_status()        __mips_read_c0($12)         /* Status */
#define write_c0_status(val)    __mips_write_c0($12, val)
#define read_c0_cause()         __mips_read_c0($13)         /* Cause */
#define write_c0_cause(val)     __mips_write_c0($13, val)
/* $21: implementation-defined in MIPS32; FrameMask on the cores that
 * have one (written 0 by mmu-mips.c) */
#define write_c0_framemask(val) __mips_write_c0($21, val)
#define read_c0_cacheerr()      __mips_read_c0($27)         /* CacheErr */

/* Set or clear bits in Status (read, modify, write); returns the value
 * written */
static inline unsigned int set_c0_status(unsigned int bits)
{
    unsigned int val = read_c0_status() | bits;
    write_c0_status(val);
    return val;
}

static inline unsigned int clear_c0_status(unsigned int bits)
{
    unsigned int val = read_c0_status() & ~bits;
    write_c0_status(val);
    return val;
}

/* TLBWI: write the TLB entry at Index from EntryHi/EntryLo0/1/PageMask */
static inline void tlb_write_indexed(void)
{
    __asm__ __volatile__(
        ".set noreorder\n\t"
        "tlbwi\n\t"
        ".set reorder");
}

#endif /* !__ASSEMBLER__ */

#endif /* _MIPSREGS_H */

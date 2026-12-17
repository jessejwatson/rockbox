/* Quaver: the anti-aliased shapes of the Sleep Timer's picker, shared with
 * the Kids Mode screens (apps/quaver_sleep.c, apps/quaver_kidspin.c).
 * SPDX-License-Identifier: GPL-2.0-or-later */
#ifndef _QUAVER_SHAPES_H_
#define _QUAVER_SHAPES_H_

#define SUB 8 /* coordinates in 1/8 px */

enum { SH_SEG, SH_RRECT, SH_RING, SH_MOON };
struct quaver_shape {
    int type;
    int x0, y0, x1, y1, r; /* 1/8 px */
};
/* The part of the shape in the box (whole pixels) in colour, blended over
 * what's there in the current viewport, which is the whole screen */
void quaver_fill_shape(const struct quaver_shape *sh, unsigned colour,
                       int bx, int by, int bw, int bh);
#endif

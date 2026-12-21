/* SPDX-License-Identifier: GPL-2.0-or-later */
/* quaver (B-T03): the player's libc has no <sys/queue.h>. The singly
 * linked tail queue macros osi's pkt_queue uses, with the BSD meanings.
 * Player builds only (bluedroid.make): the sim has the host's. */
#ifndef QUAVER_BT_SYS_QUEUE_H
#define QUAVER_BT_SYS_QUEUE_H

#define STAILQ_HEAD(name, type)                                         \
    struct name { struct type *stqh_first; struct type **stqh_last; }
#define STAILQ_ENTRY(type)                                              \
    struct { struct type *stqe_next; }

#define STAILQ_FIRST(head)          ((head)->stqh_first)
#define STAILQ_NEXT(elm, field)     ((elm)->field.stqe_next)
#define STAILQ_EMPTY(head)          ((head)->stqh_first == NULL)

#define STAILQ_INIT(head) do {                                          \
    (head)->stqh_first = NULL;                                          \
    (head)->stqh_last = &(head)->stqh_first;                            \
} while (0)

#define STAILQ_INSERT_TAIL(head, elm, field) do {                       \
    (elm)->field.stqe_next = NULL;                                      \
    *(head)->stqh_last = (elm);                                         \
    (head)->stqh_last = &(elm)->field.stqe_next;                        \
} while (0)

#define STAILQ_REMOVE_HEAD(head, field) do {                            \
    if (((head)->stqh_first = (head)->stqh_first->field.stqe_next) == NULL) \
        (head)->stqh_last = &(head)->stqh_first;                        \
} while (0)

#endif

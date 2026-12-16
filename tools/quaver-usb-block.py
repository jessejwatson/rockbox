#!/usr/bin/env python3
# Quaver: write a USB status block (companion/internal/usbstatus) into a
# usb-status.bin, as the companion does, for the simulator's USB screen.
# Usage: quaver-usb-block.py FILE STATE PERCENTx100 KIND TITLE MESSAGE [NEXT]
#   STATE 1 planning, 2 syncing, 3 paused, 4 done, 5 error, 6 held; KIND 0 sync,
#   1 firmware install (B1-T53). NEXT: seconds to the
#   next briefing (DB-T09), -1 none. The seq is one more than the block's.
# SPDX-License-Identifier: GPL-2.0-or-later
import struct, sys
path, state, pct, kind, title, msg = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4]), sys.argv[5], sys.argv[6]
with open(path, 'r+b') as f:
    old = f.read(12)
    seq = struct.unpack_from('<I', old, 8)[0] if old[:4] == b'QVUS' else 100
    b = bytearray(512)
    b[0:4] = b'QVUS'; b[4] = 1; b[5] = state
    struct.pack_into('<HIIIQQ', b, 6, pct, seq + 1, 0, 0, 0, 0)
    cut = lambda x: x.encode()[:119].decode('utf-8', 'ignore').encode()  # on a character
    t = cut(title); m = cut(msg)
    b[36:36+len(t)] = t; b[156:156+len(m)] = m
    b[276] = kind
    struct.pack_into('<I', b, 280, (int(sys.argv[7]) if len(sys.argv) > 7 else 0) & 0xffffffff)
    f.seek(0); f.write(b); f.flush()

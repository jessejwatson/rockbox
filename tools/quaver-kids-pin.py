#!/usr/bin/env python3
"""The Kids Mode PIN hash (KM-T01, docs/quaver/DESIGN.md, "Kids Mode").

  quaver-kids-pin.py PIN [SALT]    the "pin" line for /.quaver/kids.cfg
  quaver-kids-pin.py --check       the test vectors

64-bit FNV-1a, iterated. It stops casual reading of the PIN, no more: there
are only 10,000 PINs to try.
"""
import secrets
import sys

BASIS, PRIME, ROUNDS = 0xcbf29ce484222325, 0x100000001b3, 10000
VECTORS = [  # salt, pin, hash
    ("0123456789abcdef", "1234", "9e9bcfa3f86b647d"),
    ("0123456789abcdef", "0000", "7b6de6d1a99dafd2"),
    ("00000000deadbeef", "9075", "1e4d6a83c580307f"),
]


def fnv1a(data):
    h = BASIS
    for b in data:
        h = (h ^ b) * PRIME & 0xffffffffffffffff
    return h


def pin_hash(salt, pin):
    """salt: 16 lowercase hex digits, hashed as that text; pin: 4 digits"""
    text = (salt + ":" + pin).encode("ascii")
    h = fnv1a(text)
    for _ in range(ROUNDS):
        h = fnv1a(h.to_bytes(8, "little") + text)
    return "%016x" % h


if __name__ == "__main__":
    if sys.argv[1:] == ["--check"]:
        for salt, pin, want in VECTORS:
            got = pin_hash(salt, pin)
            print(salt, pin, got, "ok" if got == want else "WANT " + want)
            if got != want:
                sys.exit(1)
    elif len(sys.argv) in (2, 3) and len(sys.argv[1]) == 4 and sys.argv[1].isdigit():
        salt = sys.argv[2] if len(sys.argv) == 3 else secrets.token_hex(8)
        print("pin", salt, pin_hash(salt, sys.argv[1]))
    else:
        sys.exit(__doc__)

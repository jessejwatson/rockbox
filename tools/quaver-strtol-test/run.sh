#!/bin/sh
# Host test for firmware/libc/strtol.c and strtoul.c (B-T06): against the
# host C library's strtol()/strtoul(), at the firmware's width (-m32 when
# the compiler can, or armhf under qemu: the players' long is 32 bits) and
# at the host's.
# Needs a C compiler. Usage: tools/quaver-strtol-test/run.sh
# SPDX-License-Identifier: GPL-2.0-or-later
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$here/../..
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# build NAME CC [FLAGS...]
build() {
    out=$tmp/$1; c=$2; shift 2
    for f in strtol strtoul; do
        $c -std=gnu99 -O1 "$@" -I"$root/firmware/include" \
            -Dstrtol=rb_strtol -Dstrtoul=rb_strtoul \
            -c "$root/firmware/libc/$f.c" -o "$out-$f.o"
    done
    $c -std=gnu99 -Wall -Wextra -Werror -O1 "$@" -c "$here/test.c" -o "$out-test.o"
    $c "$@" -o "$out" "$out-test.o" "$out-strtol.o" "$out-strtoul.o"
}
fail=0
echo 'int main(void){return 0;}' > "$tmp/m32.c"
if ${CC:-cc} -m32 -o "$tmp/m32" "$tmp/m32.c" 2>/dev/null; then
    build t32 "${CC:-cc}" -m32
    printf '32-bit long: '; "$tmp/t32" || fail=1
elif command -v arm-linux-gnueabihf-gcc >/dev/null && command -v qemu-arm >/dev/null; then
    build t32 arm-linux-gnueabihf-gcc -static
    printf '32-bit long (armhf, qemu): '
    qemu-arm "$tmp/t32" || fail=1
else
    echo "32-bit long: skipped (needs cc -m32, or arm-linux-gnueabihf-gcc and qemu-arm)"
fi
build t64 "${CC:-cc}"
printf 'host long:   '; "$tmp/t64" || fail=1
exit $fail

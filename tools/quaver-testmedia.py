#!/usr/bin/env python3
# Quaver: write a small fake library (silent, tagged MP3s laid out like the
# companion does it) into a simulator disk, for screenshots and testing the
# database views. Standard library only.
#
# Usage: tools/quaver-testmedia.py <simdisk>
# SPDX-License-Identifier: GPL-2.0-or-later
import os
import sys
import time

# MPEG-1 Layer III, 128 kbps, 44.1 kHz, stereo: 417-byte frames of silence
FRAME = b"\xff\xfb\x90\x00" + bytes(413)
SECONDS = 200
FRAMES = int(SECONDS * 44100 / 1152)

LIBRARY = [
    # album artist, album, year, mtime (days ago), [titles]
    ("Aurora Lane", "Northern Lights", 2019, 2, ["Polaris", "Glass Coast", "Midnight Sun"]),
    ("Aurora Lane", "First Light", 2015, 40, ["Dawn", "Harbour"]),
    ("The Quiet Hours", "Slow Rooms", 2021, 1, ["Lamplight", "Open Window", "Static"]),
    ("Marlow Fields", "Paper Boats", 2008, 300, ["Riverbend", "Kites"]),
]


def frame(fid, text):
    data = b"\x03" + text.encode("utf-8")  # UTF-8 (ID3v2.4)
    return fid.encode() + syncsafe(len(data)) + b"\x00\x00" + data


def syncsafe(n):
    return bytes([(n >> 21) & 0x7F, (n >> 14) & 0x7F, (n >> 7) & 0x7F, n & 0x7F])


def id3(tags):
    body = b"".join(frame(k, v) for k, v in tags.items())
    return b"ID3\x04\x00\x00" + syncsafe(len(body)) + body


def main():
    root = sys.argv[1]
    now = time.time()
    for artist, album, year, age, titles in LIBRARY:
        d = os.path.join(root, "Music", artist, f"{album} ({year})")
        os.makedirs(d, exist_ok=True)
        for n, title in enumerate(titles, 1):
            p = os.path.join(d, f"01-{n:02d} {title}.mp3")
            with open(p, "wb") as f:
                f.write(id3({"TIT2": title, "TPE1": artist, "TPE2": artist,
                             "TALB": album, "TDRC": str(year),
                             "TRCK": str(n), "TPOS": "1"}))
                f.write(FRAME * FRAMES)
            t = now - age * 86400
            os.utime(p, (t, t))
    pl = os.path.join(root, "Playlists")
    os.makedirs(pl, exist_ok=True)
    with open(os.path.join(pl, "Favourites.m3u8"), "w", encoding="utf-8") as f:
        f.write("#EXTM3U\n../Music/Aurora Lane/Northern Lights (2019)/01-01 Polaris.mp3\n")
    print(f"wrote {sum(len(a[4]) for a in LIBRARY)} tracks under {root}/Music")


if __name__ == "__main__":
    main()

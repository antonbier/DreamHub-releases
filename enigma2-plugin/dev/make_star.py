#!/usr/bin/env python3
# Renders the rating star (src/star.png, 48 x 48, gold on transparent) the Mediathek and the film page draw before a rating:
# the skins' fonts have no star glyph (U+2605 draws as a gap), so a picture is used. No image library: the shape is rasterised
# here (4 x 4 samples per pixel) and written with zlib. Run: python3 enigma2-plugin/dev/make_star.py
import math
import os
import struct
import zlib

SIZE = 48
GOLD = (0xF2, 0xB8, 0x3C)


def star_points(cx, cy, ro, ri):
    pts = []
    for i in range(10):
        r = ro if i % 2 == 0 else ri
        a = -math.pi / 2 + i * math.pi / 5
        pts.append((cx + r * math.cos(a), cy + r * math.sin(a)))
    return pts


def inside(poly, x, y):
    n, c = len(poly), False
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        if (y1 > y) != (y2 > y) and x < (x2 - x1) * (y - y1) / (y2 - y1) + x1:
            c = not c
    return c


def render():
    poly = star_points(SIZE / 2.0, SIZE / 2.0 + 1.5, SIZE / 2.0 - 2, (SIZE / 2.0 - 2) * 0.4)
    rows = []
    for py in range(SIZE):
        row = bytearray([0])
        for px in range(SIZE):
            n = sum(inside(poly, px + (sx + 0.5) / 4, py + (sy + 0.5) / 4) for sx in range(4) for sy in range(4))
            row += bytes(GOLD) + bytes([round(255 * n / 16)])
        rows.append(bytes(row))
    return b"".join(rows)


def png(raw):
    def chunk(t, d):
        c = struct.pack(">I", len(d)) + t + d
        return c + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", SIZE, SIZE, 8, 6, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b"")


if __name__ == "__main__":
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src", "star.png")
    open(path, "wb").write(png(render()))
    print("wrote", os.path.normpath(path))

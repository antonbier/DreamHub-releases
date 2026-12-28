#!/usr/bin/env python3
# Renders src/ph_poster.png (240 x 360, RGBA): the picture a Mediathek card shows where its poster is missing. The grid's list
# template draws the tile's text first and this picture over it (MultiContentEntryPixmapAlphaTest), so the picture is only
# decoration: a soft light-to-dark wash, a thin frame and a small "screen with a play mark" in the upper part; the middle stays
# clear for the title the tile writes (kind and title, centred). No image library, like make_star.py.
# Run: python3 enigma2-plugin/dev/make_placeholder.py
import os
import struct
import zlib

W, H = 240, 360
LIGHT = (0xCF, 0xDA, 0xE8)


def rounded_rect_dist(x, y, x0, y0, x1, y1, r):
    """Signed distance to a rounded rectangle (negative inside)."""
    cx, cy = (x0 + x1) / 2.0, (y0 + y1) / 2.0
    hx, hy = (x1 - x0) / 2.0 - r, (y1 - y0) / 2.0 - r
    dx, dy = abs(x - cx) - hx, abs(y - cy) - hy
    ox, oy = max(dx, 0), max(dy, 0)
    return (ox * ox + oy * oy) ** 0.5 + min(max(dx, dy), 0) - r


def in_triangle(x, y, a, b, c):
    def s(p, q, r):
        return (p[0] - r[0]) * (q[1] - r[1]) - (q[0] - r[0]) * (p[1] - r[1])
    d1, d2, d3 = s((x, y), a, b), s((x, y), b, c), s((x, y), c, a)
    return not ((d1 < 0 or d2 < 0 or d3 < 0) and (d1 > 0 or d2 > 0 or d3 > 0))


def pixel(x, y):
    """(r, g, b, a) of one sample."""
    a = 0.0
    wash = max(0.0, 1.0 - y / 150.0) * 0.16  # a light wash at the top fading out
    a = max(a, wash)
    frame = abs(rounded_rect_dist(x, y, 4, 4, W - 4, H - 4, 14))  # the thin frame
    if frame < 1.5:
        a = max(a, 0.22)
    icon = rounded_rect_dist(x, y, 80, 44, 160, 100, 8)  # the screen
    if abs(icon) < 2.2:
        a = max(a, 0.62)
    if in_triangle(x, y, (108, 58), (108, 86), (134, 72)):  # its play mark
        a = max(a, 0.62)
    return LIGHT[0], LIGHT[1], LIGHT[2], a


def render():
    rows = []
    for py in range(H):
        row = bytearray([0])
        for px in range(W):
            n = 0.0
            for sy in range(2):
                for sx in range(2):
                    n += pixel(px + (sx + 0.5) / 2, py + (sy + 0.5) / 2)[3]
            row += bytes(LIGHT) + bytes([round(255 * n / 4)])
        rows.append(bytes(row))
    return b"".join(rows)


def chunk(t, d):
    c = struct.pack(">I", len(d)) + t + d
    return c + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)


def main():
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", W, H, 8, 6, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(render(), 9)) + chunk(b"IEND", b"")
    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src", "ph_poster.png")
    with open(out, "wb") as f:
        f.write(png)
    print("wrote", os.path.abspath(out), len(png), "bytes")


if __name__ == "__main__":
    main()

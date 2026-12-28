#!/usr/bin/env python3
# Renders logo 1 of the approved mock (docs/design/tv-mock-2.html: the play triangle with a star on a blue-violet
# rounded square) to the PNGs the plugin needs. No SVG tool and no image library is needed: the shapes are
# rasterised here (4 x 4 samples per pixel) and written with zlib. Run: python3 enigma2-plugin/dev/make_logo.py
#   src/logo.png     72 x  72  the menu bar (blocks/layout.py LOGO)
#   src/menu_icon.png 192 x 192 the main menu (the skin looks for menu/<entry id>.png: postinst copies it as dreamhub_tv.png).
#                              Drawn flat in one grey (#bababa), like the Gemini skins' own menu glyphs (ring and triangle), not as the coloured tile
#   src/plugin.png  100 x  40  the plugin list (replaces the hub icon of art/plugin-icon.svg: the owner approved logo 1 on 2026-11-26) (the size of the icon it replaces; the One's list is checked in E4)
import os
import struct
import zlib

SRC = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src")
C0, C1 = (0x6A, 0xA6, 0xE8), (0x7B, 0x5B, 0xE0)  # the mock's gradient, top left to bottom right
WHITE, GOLD = (255, 255, 255), (0xFF, 0xE0, 0x8A)


def inside_round_rect(x, y, r=24.0):
    if not (0 <= x <= 100 and 0 <= y <= 100):
        return False
    cx = min(max(x, r), 100 - r)
    cy = min(max(y, r), 100 - r)
    return (x - cx) ** 2 + (y - cy) ** 2 <= r * r


def inside_triangle(x, y, a=(38, 28), b=(72, 50), c=(38, 72)):
    def side(p, q):
        return (q[0] - p[0]) * (y - p[1]) - (q[1] - p[1]) * (x - p[0])
    s = (side(a, b), side(b, c), side(c, a))
    return all(v >= 0 for v in s) or all(v <= 0 for v in s)


def colour_at(x, y):
    """(r, g, b, covered) of the logo at a point of its 100 x 100 square, or None outside."""
    if not inside_round_rect(x, y):
        return None
    if (x - 73) ** 2 + (y - 27) ** 2 <= 36:
        return GOLD
    if inside_triangle(x, y):
        return WHITE
    t = (x + y) / 200.0
    return tuple(int(round(C0[i] + (C1[i] - C0[i]) * t)) for i in range(3))


FLAT = (0xBA, 0xBA, 0xBA)  # the grey every glyph of the GP4 skins' menu folder uses (fill="#bababa")
RING = 9.0                 # the ring's width in the 100 x 100 square


def flat_colour_at(x, y):
    """The menu glyph: ring and play triangle in one grey, like the skin's own icons. No gold dot: with the
    dot in the corner a ring reads as another app's logo."""
    if not inside_round_rect(x, y):
        return None
    if inside_triangle(x, y, (36, 27), (74, 50), (36, 73)):
        return FLAT
    # inside the ring's hole: a rounded square shrunk by RING on every side
    ix, iy = x - RING, y - RING
    s = 100.0 - 2 * RING
    if 0 <= ix <= s and 0 <= iy <= s:
        r = 24.0 - RING
        cx, cy = min(max(ix, r), s - r), min(max(iy, r), s - r)
        if (ix - cx) ** 2 + (iy - cy) ** 2 <= r * r:
            return None
    return FLAT


def render(w, h, size, colour=None):
    """w x h pixels, the logo `size` pixels square in the middle, transparent around it."""
    colour = colour or colour_at
    ox, oy, n = (w - size) / 2.0, (h - size) / 2.0, 4
    rows = []
    for py in range(h):
        row = bytearray(b"\x00")
        for px in range(w):
            acc, hit = [0, 0, 0], 0
            for sy in range(n):
                for sx in range(n):
                    x = (px + (sx + 0.5) / n - ox) * 100.0 / size
                    y = (py + (sy + 0.5) / n - oy) * 100.0 / size
                    c = colour(x, y)
                    if c is not None:
                        hit += 1
                        for i in range(3):
                            acc[i] += c[i]
            if hit:
                row += bytes(bytearray([acc[0] // hit, acc[1] // hit, acc[2] // hit, 255 * hit // (n * n)]))
            else:
                row += b"\x00\x00\x00\x00"
        rows.append(bytes(row))
    return rows


def write_png(path, w, h, rows):
    def chunk(t, d):
        c = struct.pack(">I", len(d)) + t + d
        return c + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)
    png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(b"".join(rows), 9)) + chunk(b"IEND", b"")
    with open(path, "wb") as f:
        f.write(png)


if __name__ == "__main__":
    write_png(os.path.join(SRC, "logo.png"), 72, 72, render(72, 72, 72))
    write_png(os.path.join(SRC, "plugin.png"), 100, 40, render(100, 40, 38))
    write_png(os.path.join(SRC, "menu_icon.png"), 192, 192, render(192, 192, 160, flat_colour_at))  # the main menu's glyph: installed as menu/dreamhub_tv.png of the skin

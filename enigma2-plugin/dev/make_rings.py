#!/usr/bin/env python3
# Renders the focus rings and the rounded tile of the TV screens (src/ring_*.png, src/tile_apps.png): a list's own selection
# picture (`selectionPixmap` of the grid lists, blocks/*.xml) is drawn at the size of the cell, so each ring is made at the
# exact size of its list's cell (blocks/layout.py *_ITEM_W / *_ITEM_H). The ring is white, the inside transparent, the
# corners rounded like the mock's cards. No image library: 4 x 4 samples per pixel, written with zlib.
# Run: python3 enigma2-plugin/dev/make_rings.py
import os
import struct
import sys
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
# name: (width, height, corner radius, ring thickness or 0 for a filled tile, colour)
PICTURES = {
    "ring_grid.png": (456, 452, 22, 4, (255, 255, 255)),   # the Mediathek grid cell (GRID_GRID_ITEM_W x _H)
    "ring_board.png": (330, 470, 24, 4, (255, 255, 255)),  # the start page's board cell (BOARD_GRID_ITEM_W x _H)
    "ring_apps.png": (590, 440, 28, 6, (255, 255, 255)),   # an Apps tile's cell (APPS_APPS_ITEM_W x _H)
    "tile_apps.png": (560, 420, 28, 0, (0x16, 0x1b, 0x21)),  # the rounded tile the Apps list draws under its texts
    "ring_tonight.png": (600, 180, 28, 6, (255, 255, 255)),  # a *Heute Abend* card's cell (TGRID_TGRID_ITEM_W x _H)
    "tile_tonight.png": (560, 140, 28, 0, (0x26, 0x2e, 0x39)),  # the rounded card of that grid
}
SAMPLES = 4
sys.path.insert(0, os.path.join(HERE, "..", "src"))
from blocks import common, scale  # noqa: E402  (the variants for other desktops: <name>@<width>.png, the size the skin has there)


def in_round_rect(x, y, w, h, r):
    """Is the point inside the rectangle (0,0)-(w,h) with corners of radius r?"""
    if x < 0 or y < 0 or x > w or y > h:
        return False
    cx = r if x < r else (w - r if x > w - r else None)
    cy = r if y < r else (h - r if y > h - r else None)
    if cx is None or cy is None:
        return True
    return (x - cx) ** 2 + (y - cy) ** 2 <= r * r


def covered(px, py, w, h, r, t):
    """Fraction of the pixel that is paint: the whole shape, or only the band of thickness t at its edge."""
    n = 0
    for sy in range(SAMPLES):
        for sx in range(SAMPLES):
            x, y = px + (sx + 0.5) / SAMPLES, py + (sy + 0.5) / SAMPLES
            if in_round_rect(x, y, w, h, r) and (t == 0 or not in_round_rect(x - t, y - t, w - 2 * t, h - 2 * t, max(0, r - t))):
                n += 1
    return n / float(SAMPLES * SAMPLES)


def render(w, h, r, t, rgb):
    rows = []
    for py in range(h):
        row = bytearray([0])
        for px in range(w):
            core = (r + t + 1 < px < w - r - t - 1 and t + 2 < py < h - t - 2) or (r + t + 1 < py < h - r - t - 1 and t + 2 < px < w - t - 2)
            if core:
                a = 0.0 if t else 1.0  # well inside the ring: nothing; well inside a tile: paint
            else:
                a = covered(px, py, w, h, r, t)
            row += bytes(rgb) + bytes([round(255 * a)])
        rows.append(bytes(row))
    return b"".join(rows)


def png(w, h, raw):
    def chunk(tag, data):
        c = struct.pack(">I", len(data)) + tag + data
        return c + struct.pack(">I", zlib.crc32(tag + data) & 0xffffffff)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b"")


RING_BLOCK = {"ring_apps": "apps", "ring_board": "board", "ring_grid": "grid", "ring_tonight": "tgrid"}


def cell_size(ring, f):
    """The size of the cell the skin really has on a desktop of factor f (blocks/scale.py keeps a list's columns and rows, so a cell can be a pixel smaller than the rounded design size)."""
    xml = scale.scale_skin(common.paint(common._children(common.read_xml(RING_BLOCK[ring])), True), f)
    m = [x for x in xml.split("</widget>") if ring + "@" in x or ring + ".png" in x][0]
    return int(__import__("re").search(r'"itemWidth": (\d+)', m).group(1)), int(__import__("re").search(r'"itemHeight": (\d+)', m).group(1))


def write(path, w, h, r, t, rgb):
    with open(path, "wb") as f:
        f.write(png(w, h, render(w, h, r, t, rgb)))
    print("wrote", path)


if __name__ == "__main__":
    for name, (w, h, r, t, rgb) in sorted(PICTURES.items()):
        write(os.path.normpath(os.path.join(SRC, name)), w, h, r, t, rgb)
        for width in scale.VARIANT_WIDTHS:  # the same picture at the size the cell has on that desktop (blocks/scale.py)
            f = width / float(scale.DESIGN_W)
            vw, vh = cell_size(name[:-4], f) if name[:-4] in RING_BLOCK else (scale.px(w, f), scale.px(h, f))
            write(os.path.normpath(os.path.join(SRC, "%s@%d.png" % (name[:-4], width))), vw, vh, scale.px(r, f), scale.px(t, f) if t else 0, rgb)

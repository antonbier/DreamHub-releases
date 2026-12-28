#!/usr/bin/env python3
# Renders the position marker of the start page's big card (src/hnav_<n>_<i>.png): a round arrow button on each side and one dot per
# continue card between them, the current card's dot long and blue, an arrow dimmed where there is no card that way. The canvas has
# the same size for every n (the marker sits at its right end), so the page needs one Pixmap widget and a file name.
# No image library: 4 x 4 samples per pixel, written with zlib (as make_rings.py). Run: python3 enigma2-plugin/dev/make_hero_nav.py
import math
import os
import struct
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
MAX_N = 6  # pages/home.py MAX_HEROES
H = 64  # canvas height = arrow button diameter
GAP = 22  # between an arrow and the dots
DOT = 18
DOT_LONG = 44  # the current card's dot
DOT_GAP = 12
W = 2 * H + 2 * GAP + (MAX_N - 1) * DOT + DOT_LONG + (MAX_N - 1) * DOT_GAP  # the widest marker
BTN = (0x26, 0x2e, 0x39)
BTN_OFF = (0x1a, 0x20, 0x28)
CHEV = (0xff, 0xff, 0xff)
CHEV_OFF = (0x4a, 0x54, 0x60)
DOT_COL = (0x4a, 0x56, 0x64)
CUR_COL = (0x6a, 0xa6, 0xe8)
SAMPLES = 4


def seg_dist(px, py, ax, ay, bx, by):
    dx, dy = bx - ax, by - ay
    t = max(0.0, min(1.0, ((px - ax) * dx + (py - ay) * dy) / float(dx * dx + dy * dy)))
    return math.hypot(px - (ax + t * dx), py - (ay + t * dy))


def shapes(n, i, x0):
    """[(kind, params, colour)] drawn in order: a circle (cx, cy, r), a round rectangle (x, y, w, h), a thick line (ax, ay, bx, by, half width)."""
    out = []
    left_on, right_on = i > 0, i < n - 1
    cy = H / 2.0
    for cx, on, d in ((x0 + H / 2.0, left_on, -1), (x0 + 2 * GAP + (n - 1) * (DOT + DOT_GAP) + DOT_LONG + DOT_GAP * 0 + H * 1.5, right_on, 1)):
        out.append(("circle", (cx, cy, H / 2.0), BTN if on else BTN_OFF))
        k = 9  # half the chevron's height
        tip = cx + d * 5
        out.append(("line", (tip, cy, tip - d * 10, cy - k, 3.0), CHEV if on else CHEV_OFF))
        out.append(("line", (tip, cy, tip - d * 10, cy + k, 3.0), CHEV if on else CHEV_OFF))
    x = x0 + H + GAP
    for j in range(n):
        w = DOT_LONG if j == i else DOT
        out.append(("pill", (x, cy - DOT / 2.0, w, DOT), CUR_COL if j == i else DOT_COL))
        x += w + DOT_GAP
    return out


def cover(shape, x, y):
    kind, p, _ = shape
    if kind == "circle":
        return math.hypot(x - p[0], y - p[1]) <= p[2]
    if kind == "line":
        return seg_dist(x, y, p[0], p[1], p[2], p[3]) <= p[4]
    sx, sy, w, h = p  # pill: a rectangle with round ends
    r = h / 2.0
    if x < sx or x > sx + w or y < sy or y > sy + h:
        return False
    cx = sx + r if x < sx + r else (sx + w - r if x > sx + w - r else None)
    return cx is None or math.hypot(x - cx, y - (sy + r)) <= r


def render(n, i):
    width_n = 2 * H + 2 * GAP + (n - 1) * DOT + DOT_LONG + (n - 1) * DOT_GAP
    x0 = W - width_n  # right-aligned
    shs = shapes(n, i, x0)
    # the right arrow's centre follows the dots: x0 + H + GAP + dots + GAP + H/2
    dots_w = (n - 1) * DOT + DOT_LONG + (n - 1) * DOT_GAP
    shs[3] = ("circle", (x0 + H + GAP + dots_w + GAP + H / 2.0, H / 2.0, H / 2.0), shs[3][2])
    cxr = x0 + H + GAP + dots_w + GAP + H / 2.0
    d = 1
    on = i < n - 1
    shs[4] = ("line", (cxr + 5, H / 2.0, cxr - 5, H / 2.0 - 9, 3.0), CHEV if on else CHEV_OFF)
    shs[5] = ("line", (cxr + 5, H / 2.0, cxr - 5, H / 2.0 + 9, 3.0), CHEV if on else CHEV_OFF)
    rows = []
    for py in range(H):
        row = bytearray([0])
        for px in range(W):
            acc = [0.0, 0.0, 0.0]
            a = 0.0
            for sy in range(SAMPLES):
                for sx in range(SAMPLES):
                    x, y = px + (sx + 0.5) / SAMPLES, py + (sy + 0.5) / SAMPLES
                    top = None
                    for s in shs:
                        if cover(s, x, y):
                            top = s[2]
                    if top is not None:
                        a += 1
                        for c in range(3):
                            acc[c] += top[c]
            if a:
                row += bytes([round(acc[c] / a) for c in range(3)]) + bytes([round(255 * a / (SAMPLES * SAMPLES))])
            else:
                row += bytes([0, 0, 0, 0])
        rows.append(bytes(row))
    return b"".join(rows)


def png(w, h, raw):
    def chunk(tag, data):
        c = struct.pack(">I", len(data)) + tag + data
        return c + struct.pack(">I", zlib.crc32(tag + data) & 0xffffffff)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 6, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b"")


if __name__ == "__main__":
    for n in range(2, MAX_N + 1):
        for i in range(n):
            path = os.path.normpath(os.path.join(SRC, "hnav_%d_%d.png" % (n, i)))
            with open(path, "wb") as f:
                f.write(png(W, H, render(n, i)))
    print("wrote the pictures, %d x %d each" % (W, H))

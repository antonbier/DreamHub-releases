# -*- coding: utf-8 -*-
# The screen size of the TV screens. Every screen is laid out on a 2560 x 1440 grid (blocks/layout.py); enigma2 does not
# scale a plugin's skin, so a 1920 x 1080 or 1280 x 720 skin showed only a corner of it. This module reads the desktop once
# per screen, and the numbers of a composed skin (positions, sizes, fonts, corner radii, list item sizes, template entries)
# and the few that the code hands to enigma2 (ePoint, eSize, fonts, picture sizes) are multiplied by the factor at the very
# last step. All page logic stays on the design grid, so nothing changes at 2560 x 1440 (the factor is then exactly 1 and
# every function returns its input). No second copy of any skin is kept: the text is rewritten while it is composed.
# Pure Python (the desktop is read with a guarded import), Python 2.7 and 3.
from __future__ import print_function

import math
import re
import struct

DESIGN_W, DESIGN_H = 2560, 1440
MIN_FACTOR, MAX_FACTOR = 0.4, 2.0  # beyond this the desktop is not a screen (a failed read answers 0)
# the pictures that are made ready for these desktop widths (dev/make_rings.py: ring_*@<width>.png, tile_*@<width>.png)
VARIANT_WIDTHS = (1280, 1920, 3840)

_state = {"w": DESIGN_W, "h": DESIGN_H, "pinned": False}


def set_desktop(w, h):
    """Pin the desktop size (the tests and the preview). `None` unpins: the next call reads enigma2 again."""
    if w is None:
        _state["pinned"] = False
        _state["w"], _state["h"] = DESIGN_W, DESIGN_H
        return
    _state["w"], _state["h"], _state["pinned"] = int(w), int(h), True


def _read_desktop():
    try:
        from enigma import getDesktop
        size = getDesktop(0).size()
        w, h = int(size.width()), int(size.height())
    except Exception:
        return  # no enigma2 (the tests): the last known size stays
    if w > 0 and h > 0:
        _state["w"], _state["h"] = w, h


def refresh():
    """Read the desktop again (a skin can be changed while enigma2 runs); a pinned size stays."""
    if not _state["pinned"]:
        _read_desktop()


def factor_for(w, h, design_w=DESIGN_W, design_h=DESIGN_H, clamp=None):
    """The factor that makes the design grid fit a w x h desktop; 1.0 when it is the design size itself or the reading is nonsense.
    `clamp` = (lowest, highest) for a grid that may only grow (the first-start screens); else MIN_FACTOR to MAX_FACTOR, above it MAX_FACTOR."""
    try:
        f = min(float(w) / design_w, float(h) / design_h)
    except (TypeError, ValueError, ZeroDivisionError):
        return 1.0
    if f <= 0:
        return 1.0
    low, high = clamp if clamp else (MIN_FACTOR, MAX_FACTOR)
    if clamp is None and f < low:
        return 1.0  # not a screen
    return max(low, min(high, f))


def factor():
    return factor_for(_state["w"], _state["h"])


def scaled():
    return factor() != 1.0


def desktop():
    return _state["w"], _state["h"]


def screen_size():
    """The size of the screens: the design size scaled (the desktop itself on a 16:9 desktop)."""
    return px(DESIGN_W), px(DESIGN_H)


def _round(v, f):
    return int(math.floor(v * f + 0.5))  # half up on both Python versions (round() differs on 2.7 and 3)


def px(v, f=None):
    """One pixel number of the design grid on this desktop; a positive size never becomes 0."""
    f = factor() if f is None else f
    if f == 1.0:
        return v
    out = _round(v, f)
    if v > 0 and out < 1:
        out = 1
    return out


def font(v, f=None):
    """A font size, never below 10 pixels so that a small desktop stays readable."""
    f = factor() if f is None else f
    if f == 1.0:
        return v
    return max(10, int(math.floor(v * f))) if v > 0 else v  # rounded down: a text must not outgrow the box that was scaled with it


_PAIR = re.compile(r'\b(position|size|margin)="(-?\d+),(-?\d+)"')
_FONT = re.compile(r'\bfont="([A-Za-z]+);(\d+)"')
_ONE = re.compile(r'\b(cornerRadius|itemHeight|itemWidth|scrollbarWidth|scrollbarBorderWidth|borderWidth|scrollbarSliderBorderWidth)="(\d+)"')
_TPAIR = re.compile(r'\b(pos|size)=\((-?\d+),\s*(-?\d+)\)')
_GFONT = re.compile(r'gFont\(("[A-Za-z]+"),\s*(\d+)\)')
_TONE = re.compile(r'"(itemWidth|itemHeight)":\s*(\d+)')
_PICTURE = re.compile(r'/((?:ring|tile)_[a-z]+)\.png')


def scale_skin(xml, f=None):
    """The numbers of a composed skin XML text multiplied by the factor. At factor 1 the text itself comes back. A list keeps
    the number of columns and rows it has on the design grid: its cells are made a pixel smaller where rounding would push one out."""
    f = factor() if f is None else f
    if f == 1.0:
        return xml
    out, pos = [], 0
    for m in _LISTBOX.finditer(xml):
        if m.start() < pos:
            continue
        end = m.end() if m.group(0).endswith("/>") else _block_end(xml, m.end())
        out.append(_scale_plain(xml[pos:m.start()], f))
        out.append(_scale_list(xml[m.start():end], f))
        pos = end
    out.append(_scale_plain(xml[pos:], f))
    return _picture_attributes("".join(out))


def _block_end(xml, start):
    i = xml.find("</widget>", start)
    return len(xml) if i < 0 else i + len("</widget>")


def _scale_plain(xml, f):
    xml = _PAIR.sub(lambda m: '%s="%d,%d"' % (m.group(1), px(int(m.group(2)), f), px(int(m.group(3)), f)), xml)
    xml = _FONT.sub(lambda m: 'font="%s;%d"' % (m.group(1), font(int(m.group(2)), f)), xml)
    xml = _ONE.sub(lambda m: '%s="%d"' % (m.group(1), px(int(m.group(2)), f)), xml)
    xml = _TPAIR.sub(lambda m: '%s=(%d, %d)' % (m.group(1), px(int(m.group(2)), f), px(int(m.group(3)), f)), xml)
    xml = _GFONT.sub(lambda m: 'gFont(%s, %d)' % (m.group(1), font(int(m.group(2)), f)), xml)
    xml = _TONE.sub(lambda m: '"%s": %d' % (m.group(1), px(int(m.group(2)), f)), xml)
    return _PICTURE.sub(lambda m: "/" + variant(m.group(1), f) + ".png", xml)


def _fit(count, item, gap, room):
    """The item size at which `count` items with `gap` between them still fit `room` (never larger than `item`)."""
    count = max(1, count)
    most = (room + gap) // count - gap
    return max(1, min(item, most))


def _scale_list(block, f):
    """One Listbox widget: scaled like everything else, then its item size reduced where the scaled box would hold fewer
    columns or rows than the design's (Apps: four to a row at 2560, three at 1920 with every number rounded on its own)."""
    scaled = _scale_plain(block, f)
    head = _OPEN.match(block)
    size = _SIZE.search(head.group(0)) if head else None
    ih = _TONE_ONE.search(block, 0)
    if size is None or ih is None:
        return scaled
    w, h = int(size.group(1)), int(size.group(2))
    margin = _MARGIN.search(head.group(0))
    mx, my = (int(margin.group(1)), int(margin.group(2))) if margin and 'mode="grid"' in head.group(0) else (0, 0)
    values = dict((m.group(1), int(m.group(2))) for m in _TONE.finditer(block))
    head_s = _OPEN.match(scaled).group(0)
    size_s = _SIZE.search(head_s)
    W, H = int(size_s.group(1)), int(size_s.group(2))
    MX, MY = px(mx, f), px(my, f)
    fixed = {}
    if "itemHeight" in values and values["itemHeight"] > 0:
        rows = max(1, (h + my) // (values["itemHeight"] + my))
        fixed["itemHeight"] = _fit(rows, px(values["itemHeight"], f), MY, H)
    if "itemWidth" in values and values["itemWidth"] > 0 and 'mode="grid"' in head.group(0):
        cols = max(1, (w + mx) // (values["itemWidth"] + mx))
        fixed["itemWidth"] = _fit(cols, px(values["itemWidth"], f), MX, W)
    return _TONE.sub(lambda m: '"%s": %d' % (m.group(1), fixed.get(m.group(1), int(m.group(2)))), scaled)


_LISTBOX = re.compile(r'<widget\b[^>]*\brender="Listbox"[^>]*>')
_OPEN = re.compile(r'<widget\b[^>]*>')
_SIZE = re.compile(r'\bsize="(-?\d+),(-?\d+)"')
_MARGIN = re.compile(r'\bmargin="(-?\d+),(-?\d+)"')
_TONE_ONE = re.compile(r'"item(?:Width|Height)":\s*\d+')
# the pictures a widget shows through setPixmap: the screen scales them to the widget only with scale="1" (added when the desktop is not the design size, so the design grid's skin stays as it was)
_PICTURE_WIDGETS = ("hero_navpic", "logo", "detail_star", "preview_star", "qr")
_PICTURE_TAG = re.compile(r'<widget\b[^>]*\bname="(?:%s)"[^>]*?/?>' % "|".join(_PICTURE_WIDGETS))


def _picture_attributes(xml):
    def one(m):
        tag = m.group(0)
        if " scale=" in tag:
            return tag
        return tag[:-2] + ' scale="1"/>' if tag.endswith("/>") else tag[:-1] + ' scale="1">'
    return _PICTURE_TAG.sub(one, xml)


LEGACY_W, LEGACY_H = 1280, 720  # the grid of the two small first-start screens (DreamHubScreen, DreamHubSetup)


def legacy_skin(xml):
    """A skin written for 1280 x 720 on the desktop that is on (no change at 1280 x 720)."""
    refresh()
    f = factor_for(_state["w"], _state["h"], LEGACY_W, LEGACY_H, clamp=(1.0, 3.0))
    return scale_skin(xml, f)


def variant(stem, f=None):
    """The file stem of a picture made for this desktop (`ring_apps` -> `ring_apps@1920`), or the stem itself when there is none close enough."""
    f = factor() if f is None else f
    if f == 1.0:
        return stem
    best = min(VARIANT_WIDTHS, key=lambda w: abs(w / float(DESIGN_W) - f))
    if abs(best / float(DESIGN_W) - f) > 0.1:
        return stem
    return "%s@%d" % (stem, best)


def picture(name, f=None):
    """`ring_apps.png` -> the file of this desktop (the plugin ships `ring_apps@1920.png` ...); the caller checks it exists."""
    if name.endswith(".png"):
        return variant(name[:-4], f) + ".png"
    return name


# --- what the code hands to enigma2 -----------------------------------------


def point(x, y):
    return px(x), px(y)


def size(w, h):
    return px(w), px(h)


def image_size(data):
    """(width, height) of a PNG or JPEG from its bytes (the header only), or None. The pictures of a list cell are not stretched
    by the list: they are decoded at their size times the factor (tvscreen.py)."""
    try:
        if data[:8] == b"\x89PNG\r\n\x1a\n" and data[12:16] == b"IHDR":
            return struct.unpack(">II", data[16:24])
        if data[:2] == b"\xff\xd8":
            i, n = 2, len(data)
            while i + 9 < n:
                if data[i:i + 1] != b"\xff":
                    i += 1
                    continue
                marker = ord(data[i + 1:i + 2])
                if marker in (0xd8, 0x01) or 0xd0 <= marker <= 0xd7 or marker == 0xff:
                    i += 1 if marker == 0xff else 2
                    continue
                length = struct.unpack(">H", data[i + 2:i + 4])[0]
                if marker in (0xc0, 0xc1, 0xc2, 0xc3, 0xc5, 0xc6, 0xc7, 0xc9, 0xca, 0xcb, 0xcd, 0xce, 0xcf):
                    h, w = struct.unpack(">HH", data[i + 5:i + 9])
                    return (w, h) if w and h else None
                i += 2 + length
    except Exception:
        return None
    return None


def scaled_image_size(data):
    """The size to decode a picture at on a smaller desktop, or None at the design size or larger, or for a picture that cannot be read."""
    if factor() >= 1.0:
        return None  # never decoded larger than it comes: the memory the guard planned for stays (the cell shows it smaller than the cell)
    wh = image_size(data)
    return size(*wh) if wh else None

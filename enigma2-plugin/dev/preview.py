# -*- coding: utf-8 -*-
# U1: the layout preview of the TV screens, without a box (Python 3, a development tool: never copied to the box).
#
# It composes the skin XML of a screen exactly as the plugin does (`blocks.common.compose`), draws every widget
# as an absolutely placed HTML box (position, size, colours, `cornerRadius`, fonts, zPosition; list templates from
# sample rows), takes a PNG with a headless Chromium and runs a checker over the same widgets:
#   overlap          two widgets that show something (text, a list, a picture) cover each other
#   outside          a widget leaves the 2560 x 1440 screen
#   text-too-long    the sample text cannot fit its box (an estimate: width of a glyph = 0.55 x the font size)
#   under-the-bar    a widget that is not the bar's own sits in the menu bar (y < BAR_H) on a screen that has the bar
# Colours: enigma2's alpha is inverted, `#ff......` is fully transparent and `#rrggbb` is opaque.
#
#   python3 dev/preview.py --out /tmp/tv-preview            # every page: <kind>.html, <kind>.png, report.txt
#   python3 dev/preview.py --size 1920x1080 --out /tmp/tv-1080   # the same for a Full HD skin (1280x720 too)
#   python3 dev/preview.py --page home switch --no-png      # some pages, HTML and the report only
#   DREAMHUB_CHROME=/path/to/chrome LD_LIBRARY_PATH=... python3 dev/preview.py   # a Chromium of your own
# Exit code 1 when the checker found something.
from __future__ import print_function

import argparse
import glob
import html
import math
import os
import re
import subprocess
import sys
import xml.etree.ElementTree as ET

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
sys.path.insert(0, SRC)
from blocks import common, layout, scale  # noqa: E402
from pages import descriptor  # noqa: E402

W, H = layout.W, layout.H  # the screen the report is drawn for; main() sets them from --size (blocks/scale.py)
BAR_H = layout.BAR_H
GLYPH = 0.55  # the average width of a glyph, in font sizes (Source Sans: about 0.5; a margin on top)
LINE = 1.15  # the height of a line, in font sizes
BAR_NAMES = ("logo", "pill", "clock")  # the bar's own widgets (names starting with these; the eLabels of the bar are told by their height)

# --- sample data: what the screens put into the widgets ---------------------

BAR_PAGES = [u"Start", u"Mediathek", u"Boxes", u"Apps", u"Music", u"Photos", u"Settings", u""]
KEYS = {"key_red": u"RED  Filter", "key_green": u"GREEN  Evening", "key_yellow": u"YELLOW  Filters", "key_blue": u"BLUE  More"}
LOREM = (u"A long night in the city: two friends meet by chance on a rainy evening, and what looks like an ordinary "
         u"evening turns into a chase through the old town that nobody will forget.")
TEXT = {
    "status": u"Next recording: Tagesschau, tomorrow 20:00  ·  Free: 412 GB  ·  2 sources off",
    "switch_title": u"Apps  >  Desk plug", "sw_cap_l": u"SWITCH", "sw_name": u"Desk plug", "sw_state": u"On", "sw_arrow_l": u"<", "sw_arrow_r": u">",
    "sw_change": u"Off -> On (OK saves, EXIT cancels)", "sw_hint": u"LEFT / RIGHT choose, OK saves", "sw_cap_r": u"MEASUREMENTS",
    "switch_line": u"Last changed today 19:42",
    "preview_title": u"The Long Night", "preview_facts": u"2023  ·  Thriller  ·  1 h 52 min  ·  Plex",
    "seasons": u"Seasons", "side_title": u"The Long Night", "side_text": LOREM, "tile_hint": u"OK opens, EXIT leaves",
    "hero_src": u"On: Unraid, Dreambox (off)", "hero_nav": u"<  2 / 4  >", "hero_title": u"Tatort: Die lange Nacht", "hero_sub": u"Resume at 40%", "hero_sub2": u"Open season", "hero_btn": u"Play", "hero_open": u"Details",
    "hero_play": u"Play", "hero_open": u"Open season", "hero_sub": u"Resume at 40%", "row_a": u"New", "evening": u"Tonight, 20:15", "focus_title": u"The Long Night",
    "focus_text": u"2023 · Thriller", "chips": u"Films  Series  Recordings", "detail_title": u"The Long Night", "detail_facts": u"2023 · Thriller · 1 h 52 min",
    "detail_text": LOREM, "detail_where": u"On Plex and on the box", "detail_label": u"Where", "month_title": u"November 2026", "side_facts": u"2023 · Thriller",
    "dialog_title": u"Delete recording?", "dialog_text": u"The recording moves to the trash.", "new_head": u"New for you", "tiles_head": u"Tonight", "tile_hint_text": u"",
    "title": u"Mediathek", "message": u"Nothing here yet", "state_text": u"The box is offline",
}
for _i in range(6):
    TEXT["mv%d" % _i] = [u"84 W", u"231 V", u"0.36 A", u"1.9 kWh", u"31 kWh", u"230 V"][_i]
    TEXT["ml%d" % _i] = [u"Power", u"Voltage", u"Current", u"Today", u"This month", u"Line"][_i]
for _i, _t in enumerate([(u"Next recording", u"Tagesschau, tomorrow 20:00"), (u"Tonight", u"Tatort, 20:15"), (u"Calendar", u"Football, Sat 15:00")]):
    TEXT["st_t%d" % _i], TEXT["st_s%d" % _i] = _t
for _i, _t in enumerate([(u"Films", u""), (u"Series", u""), (u"Recordings", u""), (u"Continue watching", u"3 titles"), (u"Photos", u""), (u"Next recording", u"20:15 Tatort | Room for 12 h")]):
    TEXT["sg_t%d" % _i], TEXT["sg_s%d" % _i] = _t  # the 2 x 3 grid of the start page (K3)
for _i, _t in enumerate([u"Films", u"Series", u"Continue", u"Watchlist"]):
    TEXT["tb_t%d" % _i] = _t
TEXT["tb_t4"] = TEXT["tb_t5"] = u""
for _i, _t in enumerate([u"Plex", u"Unwatched", u"Drama", u"2010s", u"Sort: Rating"]):
    TEXT["af_t%d" % _i] = _t
TEXT["preview_rating"] = TEXT["detail_rating"] = u"7.9"
for _i, _t in enumerate([u"Play", u"Mark as seen", u"Watchlist"]):
    TEXT["db_t%d" % _i] = _t
for _i, _t in enumerate([(u"All", u"24 episodes"), (u"Season 1", u"8 watched"), (u"Season 2", u"3 of 8 seen"), (u"Season 3", u"8 episodes")]):
    TEXT["sc_t%d" % _i], TEXT["sc_s%d" % _i] = _t
for _g, (_h, _c) in enumerate([(u"SOURCE", [u"\u2022 Plex", u"Jellyfin", u"This box"]), (u"STATUS", [u"All", u"\u2022 Unwatched", u"Started"]), (u"GENRE", [u"\u2022 Comedy", u"Drama", u"Crime"]),
                              (u"PERIOD", [u"2020s", u"2010s", u"2000s"]), (u"SORT", [u"Recently added", u"Title", u"Year"])]):
    TEXT["fp_h%d" % _g] = _h
    TEXT["fp_n%d" % _g] = u"3 / 12" if _g == 2 else u""
    for _i, _t in enumerate(_c):
        TEXT["fp%d_t%d" % (_g, _i)] = _t
TEXT["fp_title"] = u"Filter & sort"
for _i in range(4, 10):
    TEXT["sc_t%d" % _i], TEXT["sc_s%d" % _i] = u"Season %d" % _i, u"8 episodes"
for _i, _k in enumerate(KEYS):
    TEXT[_k] = KEYS[_k]
for _i, _p in enumerate(BAR_PAGES):
    TEXT["pill%d" % _i] = _p

# rows of the list sources (a tuple per row; text=N / png=N of a template pick the column)
ROWS = {
    "apps": [(u"Calendar", u"Next: Football, Sat 15:00", u"", u"C"), (u"Desk plug", u"Off", u"", u"P"), (u"Garden", u"2 events today", u"", u"G"),
             (u"Radio", u"Not reachable", u"", u"R")],
    "list": [(u"Tagesschau", u"Today 20:00 · Das Erste", u"", u""), (u"Tatort", u"Today 20:15 · Das Erste", u"", u""),
             (u"heute-journal", u"Today 21:45 · ZDF", u"", u"")] * 3,
    "textlist": [(u"Free recording time", u"412 GB"), (u"Sofa list", u"On"), (u"Language", u"Deutsch")] * 4,
    "grid": [(u"The Long Night", u"", u"3.9", u"NEW", u"")] * 10,
    "tiles": [(u"Start", ), (u"Films", ), (u"Series", )] * 2,
    "start_tiles": [(u"NEXT RECORDING", u"Tagesschau, tomorrow 20:00", u""), (u"TONIGHT", u"Tatort, 20:15", u""), (u"CALENDAR", u"Football, Sat 15:00", u"")],
    "start_focus": [],
    "tabs": [(u"Continue", ), (u"Films", ), (u"Series", ), (u"Recordings", )],
}
# Hooks for the README pictures (dev/readme_shots.py): a CSS background for the picture of a list cell (row, entry, w, h) and for a
# picture widget (the Box); None: the grey placeholder.
CELL_PIXMAP = None
BOX_PIXMAP = None
DEFAULT_ROW = (u"Sample row", u"A second line of the row", u"", u"")


def sample_text(name):
    if name in TEXT:
        return TEXT[name]
    for p in ("pill", "key_"):
        if name.startswith(p):
            return TEXT.get(name, u"")
    return u"Sample " + name.replace("_", " ")


# --- the skin as a list of boxes ---------------------------------------------


class Box(object):
    """One widget ready to be drawn and checked."""

    def __init__(self, kind, name, x, y, w, h):
        self.kind, self.name, self.x, self.y, self.w, self.h = kind, name, x, y, w, h
        self.bg = None  # CSS colour of the fill, None = transparent
        self.fg = "#ffffff"
        self.radius = 0
        self.size = 0  # font size
        self.bold = False
        self.halign, self.valign = "left", "top"
        self.text = u""
        self.z = 0
        self.pixmap = False
        self.listbox = None  # a Listbox: its parsed template and the sample rows
        self.in_bar = False

    @property
    def shows(self):
        """True when the widget shows content (text, a list, a picture): only those are checked for overlap."""
        return bool(self.text) or self.listbox is not None or self.pixmap

    def rect(self):
        """The area the widget really covers: a text only as high (and, on one line, as wide) as it is, placed by halign / valign;
        a list by its cells; a picture or a filler by its box."""
        if self.listbox is not None and self.listbox[1]:
            cells = self.listbox[1]
            return (min(c[0] for c in cells), min(c[1] for c in cells), max(c[0] + c[2] for c in cells), max(c[1] + c[3] for c in cells))
        if self.text and self.size:
            lines = text_lines(self.text, self.size, self.w)
            hh = min(self.h, int(math.ceil(lines * self.size * LINE)))
            ww = self.w if lines > 1 else min(self.w, int(len(self.text) * self.size * GLYPH))
            x = self.x + {"center": (self.w - ww) // 2, "right": self.w - ww}.get(self.halign, 0)
            y = self.y + {"center": (self.h - hh) // 2, "bottom": self.h - hh}.get(self.valign, 0)
            return (x, y, x + ww, y + hh)
        return (self.x, self.y, self.x + self.w, self.y + self.h)


def css_colour(value, named=None):
    """enigma2's colour to CSS: `#rrggbb` opaque, `#aarrggbb` with an INVERTED alpha (00 opaque, ff transparent)."""
    if value is None:
        return None
    v = value.strip()
    if v.startswith("#") and len(v) == 9:
        a = 255 - int(v[1:3], 16)
        return "rgba(%d,%d,%d,%.3f)" % (int(v[3:5], 16), int(v[5:7], 16), int(v[7:9], 16), a / 255.0)
    if v.startswith("#") and len(v) == 7:
        return v
    return named.get(v) if named else None


def int_pair(text):
    a, b = [int(float(t)) for t in text.split(",")]
    return a, b


def parse_font(text):
    """`Bold;48` -> (True, 48)."""
    face, _, size = (text or "Regular;30").partition(";")
    return face.lower().startswith("bold"), int(float(size or 30))


def parse_template(convert_text):
    """The entries of a TemplatedMultiContent: [{'kind', 'pos', 'size', 'font', 'flags', 'text', 'color', 'backcolor', 'backcolor_sel', 'png'}]
    and the fonts [(bold, size)], the item width / height."""
    entries = []
    for m in re.finditer(r"MultiContentEntry(\w+)\((.*?)\)(?=\s*(?:,\s*MultiContentEntry|\]))", convert_text, re.S):
        body = m.group(2)
        e = {"kind": m.group(1)}
        for key in ("pos", "size"):
            mm = re.search(key + r"=\((\d+),\s*(\d+)\)", body)
            if mm:
                e[key] = (int(mm.group(1)), int(mm.group(2)))
        for key in ("font", "text", "png"):
            mm = re.search(r"\b" + key + r"=(\d+)", body)
            if mm:
                e[key] = int(mm.group(1))
        for key in ("color", "backcolor", "backcolor_sel", "color_sel"):
            mm = re.search(r"\b" + key + r"=0x([0-9a-fA-F]{6})", body)
            if mm:
                e[key] = "#" + mm.group(1)
        mm = re.search(r"flags=([\w|]+)", body)
        e["flags"] = mm.group(1) if mm else ""
        entries.append(e)
    fonts = [(f.group(1).lower() == "bold", int(f.group(2))) for f in re.finditer(r'gFont\("(\w+)",\s*(\d+)\)', convert_text)]
    mm = re.search(r'"itemHeight":\s*(\d+)', convert_text)
    item_h = int(mm.group(1)) if mm else 50
    mm = re.search(r'"itemWidth":\s*(\d+)', convert_text)
    item_w = int(mm.group(1)) if mm else None
    return entries, fonts, item_w, item_h


def list_cells(box, widget_el):
    """The drawn cells of a Listbox: [(x, y, w, h, entry, text)] in absolute screen coordinates, the first row is the cursor's."""
    conv = widget_el.find("convert")
    entries, fonts, item_w, item_h = parse_template(conv.text or "")
    rows = ROWS.get(widget_el.get("source"), [DEFAULT_ROW])
    if not rows:
        return []  # a list that is empty on purpose (the lit list while the cursor is elsewhere)
    grid = widget_el.get("mode") == "grid"
    mx, my = int_pair(widget_el.get("margin", "0,0")) if grid else (0, 0)
    cells = []
    if grid:
        cols = max(1, (box.w + mx) // (item_w + mx)) if item_w else 1
        rows_n = max(1, (box.h + my) // (item_h + my))
        shown = [rows[i % len(rows)] for i in range(cols * rows_n)]
        origin = [(box.x + (i % cols) * (item_w + mx), box.y + (i // cols) * (item_h + my)) for i in range(len(shown))]
    else:
        n = max(1, box.h // item_h)
        shown = [rows[i % len(rows)] for i in range(n)]
        origin = [(box.x, box.y + i * item_h) for i in range(n)]
        item_w = box.w
    for idx, (ox, oy) in enumerate(origin):
        row = shown[idx]
        for e in entries:
            if "pos" not in e or "size" not in e:
                continue
            txt = u""
            if e["kind"] == "Text" and "text" in e:
                txt = row[e["text"]] if e["text"] < len(row) else u""
            font = fonts[e.get("font", 0)] if fonts else (False, 30)
            cells.append((ox + e["pos"][0], oy + e["pos"][1], e["size"][0], e["size"][1], e, txt, font, idx == 0, row))
    return cells


def boxes_of(skin_xml):
    """Every widget and eLabel of a composed skin as Box objects, in file order."""
    root = ET.fromstring(skin_xml.encode("utf-8"))
    out = []
    for el in root:
        if el.tag not in ("widget", "eLabel"):
            continue
        if el.get("position") is None or el.get("size") is None:
            continue
        x, y = int_pair(el.get("position"))
        w, h = int_pair(el.get("size"))
        name = el.get("name") or el.get("source") or "eLabel"
        b = Box(el.tag, name, x, y, w, h)
        b.z = int(el.get("zPosition", "0"))
        b.bold, b.size = parse_font(el.get("font")) if el.get("font") else (False, 0)
        b.fg = css_colour(el.get("foregroundColor")) or "#ffffff"
        if el.get("transparent") != "1":
            b.bg = css_colour(el.get("backgroundColor"))
        b.radius = int(el.get("cornerRadius", "0"))
        b.halign, b.valign = el.get("halign", "left"), el.get("valign", "top")
        if el.tag == "widget" and el.get("render") == "Listbox":
            b.listbox = (el, list_cells(b, el))
        elif el.get("name") is not None:
            b.text = _text_for(el)
            if el.get("alphatest") or el.get("scale") or (not el.get("font") and b.bg is None):
                b.pixmap = not el.get("font")
        elif el.get("source", "").startswith("global.CurrentTime"):
            b.text = u"20:15" if int(el.get("font", ";30").split(";")[1]) > scale.px(30) else u"Thu 26.11."
        b.in_bar = el.tag == "eLabel" and y == 0 and h == BAR_H or any(name.startswith(p) for p in BAR_NAMES) or (name == "global.CurrentTime")
        if el.tag == "eLabel" or (name.startswith("pill_") or name.startswith("sw_panel") or name == "sw_ring"):
            b.text = u"" if not el.get("font") else b.text
        out.append(b)
    return out


def _text_for(el):
    if not el.get("font"):
        return u""
    return sample_text(el.get("name"))


# --- the checker -------------------------------------------------------------


FULLSCREEN = ("photo",)  # the slideshow's picture covers the whole screen on purpose (the page hides the bar while it runs)


class Finding(object):
    def __init__(self, check, a, b, detail):
        self.check, self.a, self.b, self.detail = check, a, b, detail

    def __str__(self):
        return "%s: %s%s — %s" % (self.check, self.a, (" / " + self.b) if self.b else "", self.detail)


def text_lines(text, size, width):
    """How many lines the text needs in a box `width` wide (a greedy wrap on words, glyph = GLYPH x size)."""
    if not text:
        return 0
    per = max(1, int(width / (size * GLYPH)))
    lines, cur = 1, 0
    for word in text.split(" "):
        n = len(word)
        if cur and cur + 1 + n > per:
            lines += 1
            cur = n
        else:
            cur = cur + (1 if cur else 0) + n
        while cur > per:  # one word longer than the line: cut
            lines += 1
            cur -= per
    return lines


def fits(text, size, width, height, wrap=True):
    """(ok, detail) for a text in a box: the width of the longest line and the height of the lines."""
    if not text:
        return True, ""
    if not wrap:
        need = len(text) * size * GLYPH
        return need <= width, "needs about %d px, has %d" % (need, width)
    lines = text_lines(text, size, width)
    need = lines * size * LINE
    return need <= height + 1, "%d line(s) need about %d px, the box is %d high" % (lines, need, height)


def intersect(a, b):
    ax0, ay0, ax1, ay1 = a
    bx0, by0, bx1, by1 = b
    return max(ax0, bx0) < min(ax1, bx1) and max(ay0, by0) < min(ay1, by1)


def check(boxes, has_bar, allow=()):
    """The findings of a screen. `allow` = pairs of names that may overlap on purpose."""
    out = []
    allowed = set(frozenset(p) for p in allow)
    for b in boxes:
        if b.x < 0 or b.y < 0 or b.x + b.w > W or b.y + b.h > H:
            out.append(Finding("outside", b.name, None, "%d,%d %dx%d leaves %dx%d" % (b.x, b.y, b.w, b.h, W, H)))
        if has_bar and not b.in_bar and b.y < BAR_H and b.shows and b.name not in FULLSCREEN:
            out.append(Finding("under-the-bar", b.name, None, "y=%d is inside the bar (0 to %d)" % (b.y, BAR_H)))
        if b.text and b.size:
            ok, detail = fits(b.text, b.size, b.w, b.h)
            if not ok:
                out.append(Finding("text-too-long", b.name, None, detail))
        if b.listbox:
            for (cx, cy, cw, ch, e, txt, font, _first, _row) in b.listbox[1]:
                if txt:
                    ok, detail = fits(txt, font[1], cw, ch, wrap="RT_WRAP" in e["flags"])
                    if not ok:
                        out.append(Finding("text-too-long", b.name + " row", None, detail))
                        break
            lx, ly = b.x + b.w, b.y + b.h
            for (cx, cy, cw, ch, e, txt, font, _first, _row) in b.listbox[1]:
                if cx + cw > lx or cy + ch > ly:
                    out.append(Finding("outside", b.name + " cell", None, "a cell (%d,%d %dx%d) leaves the list (%d,%d %dx%d)" % (cx, cy, cw, ch, b.x, b.y, b.w, b.h)))
                    break
    shown = [b for b in boxes if b.shows and b.name not in FULLSCREEN]
    for i, a in enumerate(shown):
        for b in shown[i + 1:]:
            if frozenset((a.name, b.name)) in allowed or a.name == b.name:
                continue
            if intersect(a.rect(), b.rect()):
                out.append(Finding("overlap", a.name, b.name, "%s and %s cover each other" % (a.rect(), b.rect())))
    return out


# --- HTML ---------------------------------------------------------------------


def _style(b):
    s = ["left:%dpx" % b.x, "top:%dpx" % b.y, "width:%dpx" % b.w, "height:%dpx" % b.h, "z-index:%d" % (b.z + 10)]
    if b.bg:
        s.append("background:" + b.bg)
    if b.radius:
        s.append("border-radius:%dpx" % b.radius)
    if b.size:
        s.append("font-size:%dpx;line-height:%dpx;font-weight:%d;color:%s" % (b.size, int(b.size * LINE), 700 if b.bold else 400, b.fg))
        s.append("text-align:" + {"center": "center", "right": "right"}.get(b.halign, "left"))
        s.append("display:flex;align-items:" + {"center": "center", "bottom": "flex-end"}.get(b.valign, "flex-start"))
        s.append("justify-content:" + {"center": "center", "right": "flex-end"}.get(b.halign, "flex-start"))
    return ";".join(s)


def to_html(title, bg, boxes):
    parts = ['<!doctype html><meta charset="utf-8"><title>%s</title>' % html.escape(title),
             "<style>html,body{margin:0;background:%s}#s{position:relative;width:%dpx;height:%dpx;overflow:hidden;font-family:'Source Sans 3','Source Sans Pro',"
             "'Noto Sans','DejaVu Sans',sans-serif}#s div{position:absolute;box-sizing:border-box;overflow:hidden}.l{display:block !important}</style>" % (bg, W, H),
             '<div id="s">']
    for b in boxes:
        if b.listbox:
            parts.append('<div style="%s"></div>' % _style(b))
            for (cx, cy, cw, ch, e, txt, font, first, row) in b.listbox[1]:
                back = e.get("backcolor_sel") if first and e.get("backcolor_sel") else e.get("backcolor")
                fg = (e.get("color_sel") if first and e.get("color_sel") else e.get("color")) or "#ffffff"
                st = "left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:%d;font-size:%dpx;line-height:%dpx;font-weight:%d;color:%s" % (
                    cx, cy, cw, ch, b.z + 11, font[1], int(font[1] * LINE), 700 if font[0] else 400, fg)
                if back:
                    st += ";background:" + back
                if e["kind"] == "PixmapAlphaTest":
                    st += ";background:" + (CELL_PIXMAP(row, e, cw, ch) if CELL_PIXMAP else "#33414d")
                fl = e["flags"]
                st += ";text-align:" + ("center" if "HALIGN_CENTER" in fl else "right" if "HALIGN_RIGHT" in fl else "left")
                st += ";display:flex;align-items:" + ("center" if "VALIGN_CENTER" in fl else "flex-start")
                st += ";justify-content:" + ("center" if "HALIGN_CENTER" in fl else "flex-end" if "HALIGN_RIGHT" in fl else "flex-start")
                if "RT_WRAP" not in fl:
                    st += ";white-space:nowrap"
                parts.append('<div style="%s">%s</div>' % (st, html.escape(txt or u"")))
            continue
        label = b.text
        if b.pixmap:
            fill = (BOX_PIXMAP(b) if BOX_PIXMAP else None) or "#33414d"
            parts.append('<div style="%s;background:%s;border-radius:%dpx"></div>' % (_style(b), fill, max(b.radius, 8)))
            continue
        parts.append('<div style="%s">%s</div>' % (_style(b), html.escape(label)))
    parts.append("</div>")
    return "\n".join(parts)


# --- the pages -----------------------------------------------------------------


# A page shows different things at different times: the widgets that never show together are scenes. A scene hides names (prefix match with `*`).
PANEL = ("fp_panel", "fp_title") + tuple("fp_h%d" % g for g in range(5)) + tuple("fp_n%d" % g for g in range(5)) + tuple(
    "fp%d_%s%d" % (g, k, i) for g in range(5) for k in "bt" for i in range(3)) + tuple("fp%d_ring" % g for g in range(5))  # the filter panel (U4): only the "filter" scene
AF = tuple("af_%s%d" % (k, i) for k in "bclt" for i in range(5)) + ("af_ring",)  # the chips of the active filters: hidden while the panel is open (it shows the values itself)
STATE = ("state_title", "state_text")  # the full-page message (offline, empty, sign-in failed): shown alone, over nothing else of the page
SCENES = {
    "*": [("page", STATE)],
    "home": [("column", STATE + ("sg_",)), ("grid", STATE + ("st_",))],  # three tiles are the column, more are the 2 x 3 grid (the same place)
    "mediathek": [("grid", STATE + ("textlist",)), ("list", STATE + ("grid",)), ("state", None)],
    "photos": [("albums", STATE + ("photo", "caption")), ("slideshow", STATE + ("seasons", "list", "side_title", "side_text", "status"))],
    "film": [("page", STATE + ("menu_list",)), ("menu", STATE + ("detail_text", "detail_where", "detail_label"))],
    "tonight": [("time line", STATE + ("tgrid",)), ("grid", STATE + ("list_panel", "side_panel", "list", "side_title", "side_text", "cover"))],
    "boxes": [("list", STATE + ("pig_cover",)), ("pig", STATE + ("cover",)), ("state", None)],
}
CHROME = ("logo", "pill", "global.CurrentTime", "key_", "status", "state_", "eLabel")  # what stays on a "state" scene: the bar, the key bars, the message


def hidden_in(kind, scene_hide, name):
    if scene_hide is None:  # a "state" scene: only the chrome
        return not any(name.startswith(c) for c in CHROME)
    return any(name == h or (h.endswith("_") and name.startswith(h)) for h in scene_hide)  # `tg_` hides a whole pool


def scenes_of(kind):
    sc = SCENES.get(kind) or SCENES["*"]
    if not any(n == "state" for n, _ in sc):
        sc = list(sc) + [("state", None)]
    return sc


# the screens that are not a kind of the TVScreen: the film page and the series page (their blocks, as tvscreen.TVDetail / TVSeries compose them)
OWN_SCREENS = {"film": ("detail", "chips_db"), "series": ("episodes", "filterbar", "chips_sc"),
               "filterpanel": ("filterpanel",) + tuple("chips_fp%d" % g for g in range(5))}  # the filter panel: a screen of its own over the Mediathek (tvscreen.TVFilterPanel)
BUDGET_KNOWN = {}  # a screen over the budget that is not split yet: listed, not failed (Tonight was one with 130 until its grid became one list)
WIDGET_BUDGET = 100  # most widgets one screen's skin may have: every widget costs about 9 ms when the screen opens (ARCHITECTURE.md, T3)


def blocks_of(kind):
    return OWN_SCREENS[kind] if kind in OWN_SCREENS else descriptor.blocks_for(kind)


def skin_for(kind):
    skin = common.SkinInfo(common.LAYOUTS, common.COLOURS)  # a skin with the layouts and the named colours (the One's)
    blocks = blocks_of(kind)
    xml = common.compose("DreamHubTV_" + kind, blocks, skin, overlay=(kind == "filterpanel"))
    return xml, "states" in blocks


def named_colours():
    return dict(common.COLOURS)


def render_page(kind, scene=None):
    """(html, boxes, has_bar) of one scene of a page (the first scene when none is named)."""
    xml, has_bar = skin_for(kind)
    boxes = boxes_of(xml)
    if scene is None:
        scene = scenes_of(kind)[0][0]
    hide = dict(scenes_of(kind))[scene]
    boxes = [b for b in boxes if not hidden_in(kind, hide, b.name) and not re.search(r"_[cl]\d+$", b.name)]  # a chip's filled / lit box lies over its normal one
    return to_html("DreamHub TV %s (%s)" % (kind, scene), common.COLOURS["background"], boxes), boxes, has_bar


def find_chrome():
    env = os.environ.get("DREAMHUB_CHROME")
    if env and os.path.exists(env):
        return env
    for pattern in (os.path.expanduser("~/.cache/ms-playwright/chromium-*/chrome-linux64/chrome"), "/opt/pw-browsers/chromium", "/usr/bin/chromium", "/usr/bin/chromium-browser"):
        found = sorted(glob.glob(pattern))
        if found:
            return found[-1]
    return None


def screenshot(chrome, html_path, png_path):
    env = dict(os.environ)
    libs = "/tmp/libs/root/usr/lib/x86_64-linux-gnu"
    if os.path.isdir(libs) and "LD_LIBRARY_PATH" not in env:
        env["LD_LIBRARY_PATH"] = libs
    cmd = [chrome, "--headless", "--no-sandbox", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=1",
           "--window-size=%d,%d" % (W, H), "--screenshot=" + png_path, "file://" + os.path.abspath(html_path)]
    r = subprocess.run(cmd, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=120)
    return r.returncode == 0 and os.path.exists(png_path)


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0] if __doc__ else "")
    ap.add_argument("--out", default=os.path.join(os.environ.get("TMPDIR", "/tmp"), "dreamhub-tv-preview"))
    ap.add_argument("--page", nargs="*", help="the kinds to draw (default: all)")
    ap.add_argument("--no-png", action="store_true")
    ap.add_argument("--size", default="2560x1440", help="the desktop to draw for: 2560x1440 (the design grid), 1920x1080, 1280x720 ...")
    a = ap.parse_args(argv)
    global W, H, BAR_H
    dw, dh = (int(v) for v in a.size.lower().split("x"))
    scale.set_desktop(dw, dh)
    W, H = scale.screen_size()
    BAR_H = scale.px(layout.BAR_H)
    kinds = a.page or sorted(list(descriptor.BLOCKS) + list(OWN_SCREENS))
    os.makedirs(a.out, exist_ok=True)
    chrome = None if a.no_png else find_chrome()
    if not a.no_png and not chrome:
        print("no Chromium found (set DREAMHUB_CHROME): HTML and report only", file=sys.stderr)
    total = 0
    lines = []
    for kind in kinds:
        for n, (scene, _hide) in enumerate(scenes_of(kind)):
            page_html, boxes, has_bar = render_page(kind, scene)
            stem = kind if n == 0 else "%s-%s" % (kind, scene)
            hp = os.path.join(a.out, stem + ".html")
            with open(hp, "w", encoding="utf-8") as f:
                f.write(page_html)
            if chrome and not screenshot(chrome, hp, os.path.join(a.out, stem + ".png")):
                print("screenshot failed for", stem, file=sys.stderr)
            found = check(boxes, has_bar, ALLOW.get(kind, ()) + ALLOW.get("*", ()))
            total += len(found)
            lines.append("== %s (%s): %d widgets, %d finding(s)" % (kind, scene, len(boxes), len(found)))
            if n == 0:  # the skin's own widget count (hidden ones too): the cost of opening the screen
                count = len(re.findall(r"<widget\b", skin_for(kind)[0]))
                lines.append("   skin: %d widgets%s" % (count, "" if count <= WIDGET_BUDGET else "  -- OVER THE BUDGET of %d" % WIDGET_BUDGET))
                total += count > max(WIDGET_BUDGET, BUDGET_KNOWN.get(kind, 0))
            lines.extend("   " + str(f) for f in found)
    report = "\n".join(lines)
    with open(os.path.join(a.out, "report.txt"), "w", encoding="utf-8") as f:
        f.write(report + "\n")
    print(report)
    print("-> " + a.out)
    return 1 if total else 0


# pairs that overlap on purpose: (name, name); "*" = every page
ALLOW = {"*": ((),)}

if __name__ == "__main__":
    sys.exit(main())

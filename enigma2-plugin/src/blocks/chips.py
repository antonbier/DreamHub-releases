# -*- coding: utf-8 -*-
# U2: one block for everything that is a row or a grid of rounded labels (chips, tiles, buttons, cards).
# A *spec* (geometry, pool size, style; the numbers come from layout.py) names a pool of widgets:
#   <name>_b<i>   the rounded box of slot i in the normal colour; <name>_c<i> the same box filled (the chosen one) and <name>_l<i> lit (the cursor):
#                 exactly one of the three is shown (none is painted over another: the order of equal z is not safe), they are only shown or hidden (the box of a rounded widget keeps the colour of the skin,
#                 setBackgroundColor does nothing there: seen on the One 2026-11-27),
#   <name>_t<i>   the label on it (a one-line chip: its only text; two lines: the upper one),
#   <name>_s<i>   the lower line (two lines only),
#   <name>_ring   one rounded white box that is moved under the slot with the cursor and drawn RING px bigger (as the bar's pills).
# `xml(spec)` writes the skin fragment, `Chips.draw` fills the pool: normal, current (the chosen one, filled) and cursor (the ring
# and the lit colour). A spec with more items than slots shows a window that follows the cursor. No enigma2 here: the widgets are
# reached through a `get(name)` and the few enigma2 calls through an `ops` object, so fake widgets test everything.
# Python 2.7 and 3.
from __future__ import print_function

try:
    from . import layout
except (ImportError, ValueError):
    import layout  # noqa: F401

STATES = ("normal", "current", "cursor")


class Spec(object):
    """The geometry and the style of one pool. `lines` is 1 or 2; `columns` > 1 makes a grid (filled row by row).
    `style` is a name of layout.STYLES; `top` / `bottom` are (font, size) of the two text lines."""

    def __init__(self, name, count, x, y, w, h, gap=0, lines=1, columns=0, style="pill", font=("Bold", 32), font2=("Regular", 26),
                 halign="center", radius=None, ring=None, pad=14, wrap=False, line_h=None, z=1):
        self.name, self.count, self.x, self.y, self.w, self.h = name, count, x, y, w, h
        self.gap, self.lines, self.style = gap, lines, style
        self.columns = columns or 0  # 0: one row (or one column when `vertical`), N: that many cells per row
        self.vertical = False
        self.font, self.font2 = font, font2
        self.halign = halign
        self.radius = layout.CHIP_RADIUS if radius is None else radius
        self.ring = layout.RING if ring is None else ring
        self.pad, self.wrap, self.z = pad, wrap, z
        self.line_h = line_h  # the height of the lower line's box (two lines); None = what is left under the upper one

    # --- geometry ---
    def cell(self, i):
        """(x, y) of slot i."""
        if self.columns:
            return self.x + (i % self.columns) * (self.w + self.gap), self.y + (i // self.columns) * (self.h + self.gap)
        if self.vertical:
            return self.x, self.y + i * (self.h + self.gap)
        return self.x + i * (self.w + self.gap), self.y

    def rect(self, i):
        x, y = self.cell(i)
        return x, y, self.w, self.h

    def extent(self):
        """(w, h) of the whole pool."""
        n = max(1, self.count)
        if self.columns:
            cols, rows = min(self.columns, n), (n + self.columns - 1) // self.columns
        elif self.vertical:
            cols, rows = 1, n
        else:
            cols, rows = n, 1
        return cols * self.w + (cols - 1) * self.gap, rows * self.h + (rows - 1) * self.gap

    def box(self, i):
        return "%s_b%d" % (self.name, i)

    def filled(self, i):
        return "%s_c%d" % (self.name, i)

    def lit(self, i):
        return "%s_l%d" % (self.name, i)

    def top(self, i):
        return "%s_t%d" % (self.name, i)

    def bottom(self, i):
        return "%s_s%d" % (self.name, i)

    @property
    def ring_name(self):
        return self.name + "_ring"

    def widgets(self):
        """Every widget name of the pool (the screen makes a Label of each)."""
        out = [self.ring_name]
        for i in range(self.count):
            out.append(self.box(i))
            out.append(self.filled(i))
            out.append(self.lit(i))
            out.append(self.top(i))
            if self.lines == 2:
                out.append(self.bottom(i))
        return tuple(out)

    def colours(self):
        return layout.STYLES[self.style]


def vertical(spec):
    spec.vertical = True
    return spec


# --- the specs of the pages (every number is a name of layout.py) ---------------

def start_tiles():
    """The start page's column: a small grey caption over the line (the next recording, the evening, an app)."""
    return vertical(Spec("st", layout.START_TILE_COUNT, layout.TILES_X, layout.BODY_TOP, layout.TILES_W, layout.START_TILE_BG,
                         gap=layout.START_TILE_H - layout.START_TILE_BG, lines=2, style="tile", font=("Regular", 28), font2=("Bold", 38),
                         halign="left", pad=34, wrap=True))


def start_grid():
    """The start page's 2 x 3 grid of tiles (more than three tiles): half as wide as the column's, the same height."""
    return Spec("sg", layout.START_GRID_COUNT, layout.TILES_X, layout.BODY_TOP, layout.START_GRID_W, layout.START_TILE_BG,
                gap=layout.START_TILE_GAP, lines=2, columns=layout.START_GRID_COLS, style="tile", font=("Regular", 26), font2=("Bold", 34),
                halign="left", pad=26, wrap=True)


def detail_buttons():
    """The film page's buttons under the facts (Play, Continue, Mark as seen, Watchlist)."""
    return Spec("db", layout.DETAIL_BTN_COUNT, layout.DETAIL_BTN_X, layout.DETAIL_BTN_Y, layout.DETAIL_BTN_W, layout.DETAIL_BTN_H,
                gap=layout.DETAIL_BTN_GAP, lines=1, style="button", font=("Bold", 36))


def season_cards():
    """The series page's strip: a card per season (*All*, then the seasons) with the number of episodes under it."""
    return Spec("sc", layout.SEASON_COUNT, layout.MARGIN, layout.SEASON_Y, layout.SEASON_W, layout.SEASON_H, gap=layout.SEASON_GAP, lines=2,
                style="card", font=("Bold", 34), font2=("Regular", 26), halign="left", pad=16)


def panel_row(g):
    """Row g of the Mediathek's filter panel: three rounded chips under the row's heading (a longer row slides)."""
    return Spec("fp%d" % g, layout.FP_CHIPS, layout.FP_X + layout.FP_PAD, layout.FP_ROW0_Y + g * layout.FP_ROW_H + layout.FP_CHIPS_DY,
                layout.FP_CHIP_W, layout.FP_CHIP_H, gap=layout.FP_CHIP_GAP, lines=1, style="pill", font=("Regular", layout.FP_CHIP_FONT), pad=layout.FP_CHIP_PAD, z=layout.FP_Z + 2)


def tab_row():
    """The tabs under the header (Films / Series / ..., Live / Programme / ... of a box): rounded chips, the open tab filled, a ring while the row has the focus."""
    return Spec("tb", layout.TB_COUNT, layout.TB_X, layout.TB_Y, layout.TB_W, layout.TB_H, gap=layout.TB_GAP, lines=1, style="pill", font=("Bold", layout.TB_FONT), pad=10)


def active_filters():
    """The Mediathek's filters that are set, as filled chips right of the tabs (nothing set: nothing shown)."""
    return Spec("af", layout.AF_COUNT, layout.AF_X, layout.AF_Y, layout.AF_W, layout.AF_H, gap=layout.AF_GAP, lines=1, style="pill",
                font=("Regular", layout.AF_FONT), pad=10)


SPECS = {"active": active_filters, "tabs": tab_row, "start_tiles": start_tiles, "start_grid": start_grid, "detail_buttons": detail_buttons, "season_cards": season_cards}
for _g in range(layout.FP_ROWS):
    SPECS["panel_%d" % _g] = (lambda g=_g: panel_row(g))


# --- the skin fragment ----------------------------------------------------------

def _q(v):
    return str(v)


def xml(spec):
    """The `<block>` of a pool: one rounded box, one or two labels per slot and the ring."""
    c = spec.colours()
    out = ['<?xml version="1.0" encoding="UTF-8"?>', '<block name="chips_%s">' % spec.name]
    ew, eh = spec.extent()
    x0, y0 = spec.cell(0)
    out.append('  <widget name="%s" position="%d,%d" size="%d,%d" backgroundColor="%s" cornerRadius="%d" zPosition="%d"/>'
               % (spec.ring_name, x0 - spec.ring, y0 - spec.ring, spec.w + 2 * spec.ring, spec.h + 2 * spec.ring, c["ring"], spec.radius + spec.ring // 2, spec.z - 1))
    for i in range(spec.count):
        x, y, w, h = spec.rect(i)
        for name, colour in ((spec.box(i), c["normal"]), (spec.filled(i), c["current"]), (spec.lit(i), c["cursor"])):
            out.append('  <widget name="%s" position="%d,%d" size="%d,%d" backgroundColor="%s" cornerRadius="%d" zPosition="%d"/>'
                       % (name, x, y, w, h, colour, spec.radius, spec.z))
        tw = w - 2 * spec.pad
        if spec.lines == 2:
            lh = spec.line_h or (h - (14 + spec.font[1] + 12) - 14)
            out.append(_label(spec.top(i), x + spec.pad, y + 14, tw, spec.font[1] + 12, spec.font, spec.halign,
                              "center", c["fg2_normal"], c["normal"], spec.z + 2))
            out.append(_label(spec.bottom(i), x + spec.pad, y + 14 + spec.font[1] + 12, tw, lh, spec.font2, spec.halign,
                              "top", c["fg_normal"], c["normal"], spec.z + 2))
        else:
            out.append(_label(spec.top(i), x + spec.pad, y, tw, h, spec.font, spec.halign, "center", c["fg_normal"], c["normal"], spec.z + 2))
    out.append("</block>")
    return "\n".join(out) + "\n"


def _label(name, x, y, w, h, font, halign, valign, fg, bg, z):
    return ('  <widget name="%s" position="%d,%d" size="%d,%d" font="%s;%d" halign="%s" valign="%s" foregroundColor="%s" backgroundColor="%s" '
            'transparent="1" zPosition="%d"/>' % (name, x, y, w, h, font[0], font[1], halign, valign, fg, bg, z))


def fragment_names():
    """{fragment name: skin XML} of every pool the pages use (common.read_xml finds them here)."""
    return dict(("chips_" + f().name, xml(f())) for f in SPECS.values())


# --- drawing ----------------------------------------------------------------------

def window_start(n, count, anchor, start=0):
    """The first item shown when `n` items go into `count` slots and `anchor` must be visible: the old start while it still shows
    the anchor, else the least move (the window slides, it does not jump)."""
    if n <= count:
        return 0
    start = max(0, min(start, n - count))
    if anchor is None:
        return start
    if anchor < start:
        start = anchor
    elif anchor >= start + count:
        start = anchor - count + 1
    return max(0, min(start, n - count))


def state_of(i, current, cursor):
    """normal, current or cursor (the cursor wins; a cursor on the current one keeps the filled colour but gets the ring)."""
    if cursor is not None and i == cursor:
        return "cursor"
    return "current" if current is not None and i == current else "normal"


class Chips(object):
    """The runtime of one pool. `get(name)` gives a widget (setText, show, hide, instance); `ops` has `color(css)`, `point(x, y)`,
    `size(w, h)` and `text(s)` (the native string the widget takes)."""

    def __init__(self, spec, get, ops):
        self.spec, self.get, self.ops = spec, get, ops
        self.start = 0
        self.view = (0, None, None)  # (first item shown, slot of the current one, slot of the cursor) after the last draw

    def _widget(self, name):
        try:
            return self.get(name)
        except KeyError:
            return None

    def _paint(self, w, fg=None, bg=None):
        inst = getattr(w, "instance", None) if w is not None else None
        if inst is None:
            return
        if bg is not None:
            inst.setBackgroundColor(self.ops.color(bg))
        if fg is not None:
            inst.setForegroundColor(self.ops.color(fg))

    def move_to(self, y):
        """Put the whole pool at another y (a page whose panels follow their text): every box, label and the ring (the ring is placed on draw)."""
        s = self.spec
        s.y = y
        for i in range(s.count):
            x, yy, w, h = s.rect(i)
            for name in (s.box(i), s.filled(i), s.lit(i)):
                self._place(name, x, yy)
            tx = x + s.pad
            if s.lines == 2:
                self._place(s.top(i), tx, yy + 14)
                self._place(s.bottom(i), tx, yy + 14 + s.font[1] + 12)
            else:
                self._place(s.top(i), tx, yy)

    def _place(self, name, x, y):
        inst = getattr(self._widget(name), "instance", None)
        if inst is not None:
            inst.move(self.ops.point(x, y))

    def hide(self):
        for name in self.spec.widgets():
            w = self._widget(name)
            if w is not None:
                w.hide()

    def draw(self, items, current=None, cursor=None, all_current=False):
        """`items` are tuples of text (one, or two for two lines); `current` and `cursor` are indexes into them (None: none);
        `all_current` fills every chip (a row of values that are set)."""
        s, c = self.spec, self.spec.colours()
        n = len(items)
        anchor = cursor if cursor is not None else current
        self.start = window_start(n, s.count, anchor, self.start)
        cur = None if current is None else current - self.start
        cur = cur if cur is not None and 0 <= cur < s.count else None
        cu = None if cursor is None else cursor - self.start
        cu = cu if cu is not None and 0 <= cu < s.count else None
        shown = min(s.count, n - self.start) if n else 0
        self.view = (self.start, cur, cu)
        for i in range(s.count):
            box, top = self._widget(s.box(i)), self._widget(s.top(i))
            fill, lit = self._widget(s.filled(i)), self._widget(s.lit(i))
            low = self._widget(s.bottom(i)) if s.lines == 2 else None
            if i >= shown:
                for w in (box, fill, lit, top, low):
                    if w is not None:
                        w.hide()
                        if w is not box:
                            w.setText(self.ops.text(""))
                continue
            item = items[self.start + i]
            state = "current" if all_current else state_of(i, cur, cu)
            if cu == i and cur == i:
                state = "current"  # the cursor on the chosen chip keeps the filled colour (the ring tells the cursor)
            for w, on in ((box, state == "normal"), (fill, state == "current"), (lit, state == "cursor")):  # exactly one box per slot
                if w is not None:
                    w.show() if on else w.hide()
            fg_top = c["fg_" + state] if s.lines == 1 else c["fg2_" + state]
            if top is not None:
                top.setText(self.ops.text(item[0] if item else ""))
                self._paint(top, fg=fg_top, bg=c[state])
                top.show()
            if low is not None:
                low.setText(self.ops.text(item[1] if len(item) > 1 else ""))
                self._paint(low, fg=c["fg_" + state], bg=c[state])
                low.show()
        ring = self._widget(s.ring_name)
        if ring is not None:
            if cu is not None and cu < shown:
                x, y = s.cell(cu)
                inst = getattr(ring, "instance", None)
                if inst is not None:
                    inst.move(self.ops.point(x - s.ring, y - s.ring))
                    inst.resize(self.ops.size(s.w + 2 * s.ring, s.h + 2 * s.ring))
                ring.show()
            else:
                ring.hide()


class _Block(object):
    """What tvscreen's BLOCK_MODULES wants of a block: its widget names."""

    def __init__(self, spec):
        self.WIDGETS = spec.widgets()


def modules():
    """{block name: object with WIDGETS} of every pool."""
    return dict(("chips_" + f().name, _Block(f())) for f in SPECS.values())

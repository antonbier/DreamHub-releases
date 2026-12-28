# -*- coding: utf-8 -*-
# The start block (E3, start page B): the big *continue* card (the hero), the small tiles on its right (the backend's start
# tiles: next recording, the evening, the apps that have one) and, under both, the row *New* (the board block's grid).
# This module is the model of the first two and of the focus between the three zones; the cards of *New* stay with the
# board and pages/home.py. The parts and their order come from the backend (`parts`); a part that is not listed is off.
# Pure model, no enigma2.
from __future__ import print_function

import re
import time

from ._imp import facts, texts
from . import apps as appsblock

WIDGETS = ("hero_box", "hero_focus", "hero_pic", "hero_title", "hero_sub", "hero_play", "hero_open", "hero_src", "hero_keys", "hero_navpic")

HERO, TILES, NEW = "hero", "tiles", "new"
DEFAULT_PARTS = ("continue", "tiles", "new")
MAX_TILES = 6  # the backend sends at most six
COLUMN_TILES = 3  # up to three tiles are the column beside the hero (full width); more are the 2 x 3 grid (PLAN_TV_HOME_SHORTCUTS D3)
GRID_COLS = 2
GRID_LINE = 30  # a fact line in the half-width tile of the grid is cut to this many characters
MEDIATHEK_TABS = ("films", "series", "recordings", "continue", "watchlist")  # the fixed order of the Mediathek's tabs
COLS = 7  # the cards of a row of the board; the cursor of the board is an index into rows padded to this width


def parts_of(answer):
    """The parts of the page in their order: the backend's `parts`, else all three (an older backend sends none)."""
    p = answer.get("parts") if isinstance(answer, dict) else None
    if not isinstance(p, list):
        return list(DEFAULT_PARTS)
    return [x for x in p if x in DEFAULT_PARTS]


class Tile(object):
    """One small tile: `kind` recording, evening or app; `page` is the page it opens."""

    def __init__(self, d):
        self.id = d.get("id") or ""
        self.kind = d.get("kind") or ""
        self.page = d.get("page") or ""
        self.titles = d.get("titles") or {}
        self.status = d.get("status") or {}
        self.timer = d.get("timer")
        self.count = d.get("count")
        self.free = d.get("freeBytes")  # recording tile: the free room for recordings
        self.url = d.get("url") or ""
        tg = d.get("target")
        self.target = tg if isinstance(tg, dict) else {}  # {page, tab?}: what OK opens (an older backend sends none: `page` is used)
        self.code = d.get("title") if isinstance(d.get("title"), (str, type(u""))) else ""  # a translation code of the words
        fact = d.get("fact")
        self.fact = fact if isinstance(fact, dict) else {}

    def descriptor(self, descriptors, own=None):
        """The descriptor of the page this tile opens, or None. A tile that names a Mediathek tab opens the Mediathek on that tab; a tab the
        backend hid from the tab row is put back into it for this visit (D5): `descriptors` is never changed. `own(page)` gives the
        descriptor of a page the plugin makes itself (apps, discover)."""
        page = self.target.get("page") or self.page
        tab = self.target.get("tab")
        descriptors = descriptors or {}
        if tab == "recordings" and page == "mediathek" and descriptors.get("recordings") is not None:
            return descriptors["recordings"]  # no folder mode: the separate Recordings page is the only Aufnahmen there is (K-04)
        d = descriptors.get(page)
        if d is None and not tab and own is not None and page in ("apps", "discover"):
            d = own(page)  # the plugin's own pages: the backend names no descriptor for them (K-03)
        if d is None or not tab:
            return d
        tabs = list(d.get("tabs") or [])
        if tab not in tabs:
            tabs = _with_tab(tabs, tab)
        return dict(d, tabs=tabs, start_tab=tab, focus_tabs=False, put_back=tab)  # `put_back`: the tab stays in the row for this visit even if the server hides it meanwhile (D5)

    def title(self, lang, translate=None):
        if self.kind == "recording":
            code = "tv.tile.recordingRunning" if (self.timer or {}).get("running") else "tv.tile.recording"  # F-092
            return facts.text(texts.text(code, translate))
        if self.kind == "evening":
            return facts.text(texts.text("tv.tile.evening", translate))
        if self.kind == "phone":
            return facts.text(texts.text("tv.tile.phone", translate))
        if self.kind == "target":
            return facts.text(texts.text(self.code, translate)) if self.code else facts.text(self.id)
        return appsblock.title_of({"titles": self.titles, "id": self.id}, lang)

    def line(self, translate=None, now=None, localtime=time.localtime):
        """The tile's one line."""
        tr = translate or (lambda s: s)
        if self.kind == "recording":
            t = self.timer
            if not t:
                room = u"  |  " + facts.text(tr("Room for %d h")) % facts.hours_free(int(self.free)) if self.free is not None else u""
                return facts.text(tr("No recording planned")) + room
            name = facts.text(t.get("name"))
            room = u"  |  " + facts.text(tr("Room for %d h")) % facts.hours_free(int(self.free)) if self.free is not None else u""
            if t.get("running"):
                return facts.text(tr("Recording now: %s")) % facts.text(name) + room
            return u"%s  %s" % (facts.clock_text(int(t.get("begin") or 0), now, localtime), facts.text(name)) + room
        if self.kind == "evening":
            n = int(self.count or 0)
            return facts.text(tr("%d broadcasts tonight")) % n if n else facts.text(tr("Nothing special tonight"))
        if self.kind == "phone":
            return facts.text(tr("OK shows the QR code"))
        if self.kind == "target":  # works without a fact: name and icon are fixed, a fact is added only where the answer had the data
            n = self.fact.get("count") if self.fact.get("kind") == "count" else None
            return facts.text(tr("%d titles")) % int(n) if n else facts.text(tr("OK opens it"))  # F5: a tile with no value says what OK does, it does not look finished
        return appsblock.status_text(self.status, translate, now, localtime)


def _with_tab(tabs, tab):
    """`tabs` with `tab` put in at its place of the fixed order (the Discover tab stays last)."""
    order = [t for t in MEDIATHEK_TABS if t in tabs or t == tab]
    return order + [t for t in tabs if t not in MEDIATHEK_TABS]


def cut(text, n=GRID_LINE):
    """A line cut to `n` characters with three dots (the half-width tiles of the grid)."""
    text = facts.text(text)
    return text if len(text) <= n else text[:n - 3].rstrip() + u"..."


def is_grid(n_tiles):
    """More than three tiles: the 2 x 3 grid, else the column."""
    return n_tiles > COLUMN_TILES


def season_of(code):
    """The season of an episode code ("S5E17" gives 5); None when it is no code."""
    m = re.match(r"^S(\d+)E\d+$", code or "")
    return int(m.group(1)) if m else None


def tiles_of(answer):
    out = [Tile(t) for t in (answer.get("tiles") or []) if isinstance(t, dict)] if isinstance(answer, dict) else []
    return out[:MAX_TILES]


def hero_lines(card, translate=None):
    """(title, subtitle, what PLAY does, what OK does) of the continue card."""
    tr = translate or (lambda s: s)
    title = facts.text(card.get("t"))
    bits = []
    if card.get("n"):
        bits.append(facts.text(card["n"]))
    if card.get("y"):
        bits.append(facts.text(card["y"]))
    p = int(card.get("p") or 0)
    if card.get("nx"):
        play = facts.text(tr("Next episode"))  # a finished or not started episode: the card offers the next one
    else:
        play = facts.text(tr("Resume at %d%%")) % p if card.get("w") == 1 and p else facts.text(tr("Play"))
    is_series = bool(card.get("n")) or (card.get("k") or "").startswith("series:")
    # Each button names its key: PLAY does the white one, OK the other (owner's decision 2026-12-10: OK opens the season at
    # the episode shown, PLAY plays it), so the card never suggests OK does what PLAY does.
    opn = facts.text(tr("Open season" if is_series else "Details"))
    return title, u"  |  ".join(bits), (u"PLAY" if play == facts.text(tr("Play")) else u"PLAY  " + play), u"OK  " + opn


class Focus(object):
    """Which zone has the cursor: the hero, the column of tiles or the row *New*. Zones the page lacks are skipped."""

    def __init__(self):
        self.zone = None
        self.tile = 0
        self.new = 0
        self.has_hero = False
        self.n_tiles = 0
        self.n_new = 0
        self.rows = []  # the length of each row of the board
        self.cols = 1  # the columns of the tiles: 2 for the grid

    def set(self, has_hero, n_tiles, n_new, rows=None):
        self.has_hero, self.n_tiles, self.n_new = bool(has_hero), n_tiles, n_new
        self.cols = GRID_COLS if is_grid(n_tiles) else 1
        self.rows = list(rows) if rows is not None else ([n_new] if n_new else [])
        self.tile = min(self.tile, max(0, n_tiles - 1))
        r, c = divmod(self.new, COLS)
        r = min(r, max(0, len(self.rows) - 1))
        self.new = r * COLS + min(c, max(0, (self.rows[r] if self.rows else 1) - 1))
        order = self.order()
        if self.zone not in order:
            self.zone = order[0] if order else None

    def order(self):
        return [z for z, present in ((HERO, self.has_hero), (TILES, self.n_tiles > 0), (NEW, self.n_new > 0)) if present]

    def at_top(self):
        """UP goes on to the menu bar from the top of the first zone (the first tile of the column)."""
        order = self.order()
        if not order or self.zone is None:
            return True
        if self.zone == TILES:
            return self.tile < self.cols  # the first row of the tiles
        if self.zone == NEW and self.new >= COLS:
            return False  # a lower row of the board
        return self.zone == order[0] or (self.zone == NEW and not self.has_hero and self.n_tiles == 0)

    def move(self, action):
        z = self.zone
        if z is None:
            return
        if z == HERO:
            if action == "right" and self.n_tiles:
                self.zone = TILES
            elif action == "down" and self.n_new:
                self.zone = NEW
        elif z == TILES:
            k = self.cols
            if action == "up":
                self.tile = max(0, self.tile - k)
            elif action == "down":
                if self.tile + k < self.n_tiles:
                    self.tile += k
                elif self.tile // k < (self.n_tiles - 1) // k:
                    self.tile = self.n_tiles - 1  # a shorter last row: its last tile, not the board
                elif self.n_new:
                    self.zone = NEW
            elif k > 1 and action == "right":
                if self.tile % k < k - 1 and self.tile + 1 < self.n_tiles:
                    self.tile += 1
            elif action == "left":
                if k > 1 and self.tile % k > 0:
                    self.tile -= 1
                elif self.has_hero:
                    self.zone = HERO
        elif z == NEW:
            r, c = divmod(self.new, COLS)
            n = self.rows[r] if r < len(self.rows) else 1
            if action == "left":
                self.new = r * COLS + max(0, c - 1)
            elif action == "right":
                self.new = r * COLS + min(n - 1, c + 1)
            elif action == "down" and r + 1 < len(self.rows):
                self.new = (r + 1) * COLS + min(c, self.rows[r + 1] - 1)
            elif action == "up" and r > 0:
                self.new = (r - 1) * COLS + min(c, self.rows[r - 1] - 1)
            elif action == "up":
                self.zone = HERO if self.has_hero else (TILES if self.n_tiles else NEW)

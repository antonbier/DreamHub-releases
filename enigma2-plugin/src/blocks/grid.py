# -*- coding: utf-8 -*-
# The grid block: posters in a native grid, loaded through the window of
# images.py and the budget of memguard.py (docs/PLAN_TV.md, "Memory rules").
# Pure model: the cards (slim, a few dozen bytes each), the view over them (a
# filter), the cursor, paging, and the pixmaps it holds. It never holds more
# pixmaps than the window; `loaded()` refuses a picture that arrived after its
# card left the window. Loading the picture itself is the glue's job.
from __future__ import print_function


from ._imp import images, memguard

WIDGETS = ("preview_star", "preview_rating", "preview_title", "preview_facts", "grid", "textlist")

COLUMNS = 5
ROWS = 2
PAGE = COLUMNS * ROWS  # the cards of one screenful: the window's page

KEEP = ("k", "t", "y", "i", "w", "p", "s", "n", "nw", "na", "rs", "ov", "ty")


PLACEHOLDER_CHARS = 17  # a 240 px tile in the 23 px font: about 18 glyphs, one less for the margin
PLACEHOLDER_LINES = 6  # the title lines of a plain tile (the tile is 360 px high: the kind and these fit with room)
ELLIPSIS = u"\u2026"


def _after_hyphens(word):
    """A word cut after each hyphen, the hyphen kept (a manual loop: CPython 2.7's re.split ignores a zero-width match)."""
    parts, start = [], 0
    for i, ch in enumerate(word):
        if ch == u"-" and i + 1 < len(word):
            parts.append(word[start:i + 1])
            start = i + 1
    parts.append(word[start:])
    return [x for x in parts if x]


def _pieces(text):
    """(piece, space before it) of a text: the words, and a word with a hyphen breaks after the hyphen too."""
    out = []
    for word in text.split():
        parts = _after_hyphens(word)
        for i, part in enumerate(parts):
            out.append((part, i == 0))
    return out


def wrap_text(text, per=PLACEHOLDER_CHARS, max_lines=PLACEHOLDER_LINES):
    """The lines of a title on a tile with no poster: breaks at spaces (and after a hyphen), never inside a word;
    a word longer than a line is cut with an ellipsis; a text longer than `max_lines` ends with an ellipsis on the last line.
    The renderer's own RT_WRAP would split a long word across two lines."""
    if not isinstance(text, type(u"")):
        text = text.decode("utf-8") if isinstance(text, bytes) else type(u"")(text)
    lines, cur = [], u""
    for piece, spaced in _pieces(text):
        if len(piece) > per:
            piece = piece[:per - 1] + ELLIPSIS
        add = (u" " if spaced and cur else u"") + piece
        if len(cur) + len(add) <= per:
            cur += add
        else:
            lines.append(cur)
            cur = piece
    if cur:
        lines.append(cur)
    if len(lines) > max_lines:
        lines = lines[:max_lines]
        last = lines[-1]
        if len(last) > per - 1:
            last = last[:per - 1]
        lines[-1] = last.rstrip(u" -") + ELLIPSIS if not last.endswith(ELLIPSIS) else last
    return lines


def kind_of(card, tab="films"):
    """Which sort of title a card is: a recording of this box, a series (the series tab, or a card that names an episode), else a film."""
    if str(card.get("k") or "").startswith("box-"):
        return "recording"
    if card.get("ty") in ("film", "series"):  # a Discover card names its own kind
        return card["ty"]
    return "series" if tab == "series" or card.get("n") else "film"


def slim(card):
    """Only the fields the grid uses (a card of the backend may carry more)."""
    return dict((k, card[k]) for k in KEEP if k in card)


class GridPlan(object):
    def __init__(self, load, release):
        self.load = load  # [(view position, image ref)] to fetch, most important first
        self.release = release  # [view position] given back already

    def __repr__(self):
        return "GridPlan(load=%r, release=%r)" % (self.load, self.release)


class Grid(object):
    def __init__(self, columns=COLUMNS, rows=ROWS, window=None):
        self.columns = columns
        self.page_size = columns * rows
        self.window = window if window is not None else images.Window(page=self.page_size, size=memguard.WINDOW_MAX[memguard.FULL_W], poster_w=memguard.FULL_W)
        self.names = {}  # source letter -> the name of the server or box (the page sets it)
        self.off = []  # letters of the sources that do not answer: a title only they have is shown as it was
        self.cards = []  # every card fetched so far, slim
        self.view = []  # indexes into cards that pass the filter, in order
        self.next = None  # the backend's cursor for the next page, None = the end
        self.pictures = {}  # view position -> a pixmap handle (opaque to this model)
        self.cursor = 0
        self.filter = None
        self.decision = None
        self.loading = False
        self.rev = 0  # grows with every change of what the widgets show (the screen redraws on it)

    # --- the cards ---
    def add(self, items, next_cursor):
        """A page of cards arrived."""
        new = [slim(c) for c in items]
        base = len(self.cards)
        self.cards.extend(new)
        pred = self.filter
        for i, c in enumerate(new):
            if pred is None or pred(c):
                self.view.append(base + i)
        self.next = next_cursor or None
        self.loading = False
        self.rev += 1

    def set_filter(self, predicate):
        """A new filter: the view is built again, every picture goes back, the cursor starts over."""
        self.filter = predicate
        self.view = [i for i, c in enumerate(self.cards) if predicate is None or predicate(c)]
        self.release_all()
        self.cursor = 0
        self.rev += 1

    def clear(self):
        self.release_all()
        self.cards, self.view, self.next, self.cursor, self.loading = [], [], None, 0, False
        self.rev += 1

    def __len__(self):
        return len(self.view)

    def card(self, pos):
        return self.cards[self.view[pos]]

    def current(self):
        return self.card(self.cursor) if self.view else None

    # --- moving ---
    def _go(self, pos):
        if self.view:
            self.cursor = max(0, min(len(self.view) - 1, pos))

    def move(self, dx=0, dy=0):
        self._go(self.cursor + dx + dy * self.columns)

    def page(self, d):
        self._go(self.cursor + d * self.page_size)

    def needs_more(self):
        """Fetch the next page of cards: the cursor is within two screens of the
        end, the backend has more, the memory rules allow it, nothing is on the way."""
        if self.loading or not self.next:
            return False
        if self.decision is not None and not self.decision.load_more:
            return False
        return len(self.view) - self.cursor <= 2 * self.page_size

    # --- memory ---
    def apply(self, decision):
        """The memguard's decision for now: the window and the poster width change,
        what no longer fits is given back at once. Returns the positions given back."""
        self.decision = decision
        gone = self.window.resize(decision.window, decision.poster_w if decision.poster_w else None)
        if decision.mode in (memguard.TEXT, memguard.MESSAGE):
            gone = gone + self.window.release_all()
        for pos in gone:
            self.pictures.pop(pos, None)
        if gone:
            self.rev += 1
        return gone

    @property
    def text_only(self):
        return self.decision is not None and self.decision.mode in (memguard.TEXT, memguard.MESSAGE)

    def plan(self):
        """Move the window to the cursor: what to give back (already dropped from
        `pictures`) and which pictures to fetch."""
        if self.text_only or not self.view:
            return GridPlan([], [])
        p = self.window.plan(self.cursor, len(self.view))
        for pos in p.release:
            self.pictures.pop(pos, None)
        if p.release:
            self.rev += 1
        load = [(pos, self.card(pos).get("i")) for pos in p.load if self.card(pos).get("i")]
        return GridPlan(load, p.release)

    def loaded(self, pos, handle):
        """A picture arrived. Returns False (and keeps nothing) when the card is
        no longer in the window, so a late answer cannot grow the memory."""
        if pos not in self.window.held or pos in self.pictures:
            return False
        if len(self.pictures) >= max(0, self.window.size):
            return False
        self.pictures[pos] = handle
        self.rev += 1
        return True

    def release_all(self):
        for pos in self.window.release_all():
            self.pictures.pop(pos, None)
        self.pictures.clear()
        self.rev += 1

    def close(self):
        """Closing the screen: everything goes."""
        self.release_all()
        self.cards, self.view = [], []

    # --- what the widgets show ---
    @staticmethod
    def label(card):
        t = card.get("t") or ""
        y = card.get("y")
        if not isinstance(t, str) and not hasattr(t, "encode"):
            t = str(t)
        return u"%s (%s)" % (t, y) if y else t

    @staticmethod
    def badge(card):
        w = card.get("w") or 0
        if w == 1:
            return "%d%%" % (card.get("p") or 0)
        if w == 2:
            return "100%"  # a tick is not in the box's font
        return ""

    KINDS = {"film": "Film", "series": "Series", "recording": "Recording"}  # the page sets the translated words
    tab = "films"  # the list the cards are of ("series": a title here is a series)

    def kind(self, card):
        return kind_of(card, self.tab)

    def placeholder(self, card):
        """What a plain tile says where the poster is missing: the kind over the title (F-066: the same card, not a hole)."""
        return u"%s\n%s" % (self.KINDS.get(self.kind(card), ""), u"\n".join(wrap_text(self.label(card))))

    NEW = "New"  # the page sets the translated words
    MARKED = "Marked"
    marked = frozenset()  # the keys marked in *Select several*
    selecting = False  # *Select several* is on: every card shows a box, ticked or empty
    OFFLINE = "Offline"

    REQUEST_WORDS = {}  # request state -> the band's word (the page sets the translated words)
    SOURCE_NAMES = {"P": "Plex", "J": "Jellyfin", "B": "Box"}  # until the backend names the sources

    def banner(self, card):
        """The band over the poster: *new*, where the title lies by name, then the progress (`Plex+Dreambox  45%`)."""
        if card.get("ty"):  # a title of the request manager's Discover: the band says where the request stands, no server
            return self.REQUEST_WORDS.get(card.get("rs") or "", u"")
        names = [(self.names.get(c) or self.SOURCE_NAMES.get(c, "")) for c in (card.get("s") or "")]
        text = "+".join(n for n in names if n)
        if card.get("na"):
            return u""  # on the watchlist, not there yet
        b = self.badge(card)
        text = u"%s  %s" % (text, b) if text and b else (text or b)
        if card.get("s") and all(c in self.off for c in card["s"]):
            text = (self.OFFLINE + u"  " + text).strip()  # the last known state: its server is off
        elif card.get("nw") and not b:
            text = (self.NEW + u"  " + text).strip()
        if card.get("k") in self.marked:  # *Select several*: a tick is not in the box's font, so "[x]" and the word
            text = (u"[x]  %s" % text).strip()
        elif self.selecting and card.get("k") and not card.get("na"):
            text = (u"[  ]  %s" % text).strip()
        return text

    def grid_rows(self):
        """The list source of the grid: (label, pixmap or None, badge, banner, title-if-no-pixmap) per card of the view."""
        rows = []
        for p in range(len(self.view)):
            label, pm = self.label(self.card(p)), self.pictures.get(p)
            # the fifth field is the title on a plain tile where the poster is not there (yet, or at all)
            rows.append((label, pm, self.badge(self.card(p)), self.banner(self.card(p)), self.placeholder(self.card(p)) if pm is None else u""))
        return rows

    def text_rows(self):
        """The list source of the text list (no pictures): (label, badge)."""
        return [(self.label(self.card(p)), self.badge(self.card(p))) for p in range(len(self.view))]


class Loader(object):
    """The queue of picture fetches: at most `limit` in flight, a card that left
    the window before its turn is never fetched. `start(pos, url, done)` is the
    glue's fetch; it calls `done(handle or None)` once."""

    def __init__(self, start, limit=4):
        self._start = start
        self.limit = limit
        self.waiting = []  # [(pos, url, cb)]
        self.flying = set()

    def submit(self, pos, url, cb):
        if pos in self.flying or any(p == pos for p, _, _ in self.waiting):
            return
        self.waiting.append((pos, url, cb))
        self._pump()

    def cancel(self, pos):
        """The card left the window: a fetch not yet started is dropped (one in flight
        finishes, and Grid.loaded() refuses its picture)."""
        self.waiting = [w for w in self.waiting if w[0] != pos]

    def cancel_all(self):
        self.waiting = []

    def _pump(self):
        while self.waiting and len(self.flying) < self.limit:
            pos, url, cb = self.waiting.pop(0)
            self.flying.add(pos)
            self._start(pos, url, self._finisher(pos, cb))

    def _finisher(self, pos, cb):
        done = [False]

        def finish(handle):
            if done[0]:
                return
            done[0] = True
            self.flying.discard(pos)
            try:
                cb(handle)
            finally:
                self._pump()
        return finish

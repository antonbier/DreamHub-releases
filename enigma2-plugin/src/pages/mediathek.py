# -*- coding: utf-8 -*-
# The Mediathek page: the grid over /library/tv/rows/{films,series,continue}
# (tabs and the path from the page descriptor of `tv/pages`), the source and
# state chips, the context menu, details, "mark as seen" through plan and
# confirm, and the memory rules. The page owns no widgets: the screen reads
# its models and calls key(action); it calls `on_change` when something moved.
from __future__ import print_function

import time

from ._imp import common, dialog, detail, filterbar, grid, keys, net, observer, states, texts
from . import navigation
from .actions import Actions

try:
    from urllib import quote as _quote
except ImportError:  # Python 3
    from urllib.parse import quote as _quote

CHECK_EVERY = 5  # seconds, the memory guard's timer (the screen calls tick())

# the choices of the filter and sort list (msgids; the backend filters and sorts)
SORTS = (("added", "Recently added"), ("title", "Title"), ("year", "Year"), ("rating", "Rating"))
STATES = (("", "All"), ("unwatched", "Unwatched"), ("started", "Started"), ("watched", "Watched"))
# The period choice: quick picks, then the single years the library has titles of. A value is "from-to" (an empty end is open):
# "2026-2026" is one year, "-2009" is older than the 2010s.
DECADES = (2020, 2010)
OLDER_BEFORE = 2010  # "Older" is everything before the 2010s
MAX_YEARS = 40  # single years listed (the newest ones)
# The Discover tab (the request manager's own Discover page): the rows BLUE offers, and the words on a card's band
DISCOVER = "discover"
FOLDERS_SOURCE = "/api/v1/library/tv/folders"  # the Aufnahmen screen's list, asked for one row by the fall-through
DISCOVER_ROWS = (("trending", "Trending"), ("films", "Popular films"), ("series", "Popular series"), ("upcoming", "Coming soon"), ("requests", "My requests"))
REQUEST_WORDS = {"pending": "Requested", "processing": "Downloading", "partial": "Partly there", "available": "Available", "declined": "Declined"}
UNMATCHED = "U"  # the source choice *This box · not matched*: the recordings no film or series was matched to


def period_range(value):
    """(from, to) of a period value, 0 for an open end."""
    a, _, b = (value or "").partition("-")
    return int(a or 0), int(b or 0)


def quick_periods(now_year, translate=None):
    """[(value, label)] of the quick picks: this year, last year, the 2020s, the 2010s, older."""
    tr = translate or (lambda s: s)
    out = [("%d-%d" % (now_year, now_year), tr("This year")), ("%d-%d" % (now_year - 1, now_year - 1), tr("Last year"))]
    out += [("%d-%d" % (d, d + 9), tr("%ds") % d) for d in DECADES]
    out.append(("-%d" % (OLDER_BEFORE - 1), tr("Older")))
    return out


class MediathekPage(object):
    keys_page = "grid"

    def __init__(self, net_, descriptor, guard, fetch_image, on_change=None, translate=None):
        self._tr = translate or (lambda s: s)
        self.net = net_
        self.desc = descriptor
        self.guard = guard
        self.tabs = list(descriptor.get("tabs") or [])
        self.tab = 0
        self.swap = None  # the tab the screen should swap to (B-5: *recordings* is the other screen of the same tab row)
        self.on_tabs = bool(descriptor.get("focus_tabs"))  # the tab focus travels with the swap
        # a fresh entry (no swap named a tab) on an empty tab goes on to the next tab with content (D1 of PLAN_TV_HOME_SHORTCUTS.md)
        # (K4: a hidden tab changes only `tabs`; the first tab left, whichever it is, is the first one tried. The old order, *recordings* first, keeps its tab)
        # (K5b: an explicit `fall` from the folder screen is honoured even when *Aufnahmen* is the first visible tab; only a fresh entry there is not this screen's)
        self.fall = len(self.tabs) > 1 and (bool(descriptor.get("fall")) or (not descriptor.get("start_tab") and self.tabs[0] != "recordings"))
        self._fall_gen = 0
        start = descriptor.get("start_tab")  # only a swap names a tab: a fresh visit never inherits the last one (F1, R3-B2)
        if start in self.tabs and start != "recordings":
            self.tab = self.tabs.index(start)
        elif self.tabs[:1] == ["recordings"] and len(self.tabs) > 1:
            self.tab = 1  # this screen never sits on *recordings*
        self.grid = grid.Grid()
        self.grid.tab = self.tab_id
        self.grid.NEW = self._tr("New")
        self.grid.OFFLINE = self._tr("Offline")
        self.grid.KINDS = {"film": self._tr("Film"), "series": self._tr("Series"), "recording": self._tr("Recording")}
        self.loader = grid.Loader(fetch_image)
        # what the filter and sort list chose; the rows come already filtered and sorted from the backend.
        # The sort is kept while the plugin stays open (navigation.VIEW), the filters only while this page is.
        self.view = {"sort": navigation.VIEW["sort"], "src": "", "state": "", "genre": "", "period": ""}
        self.drow = "trending"  # the Discover tab's row
        self.dgenre = None  # (id, name) of the Discover genre, or None
        self.dgenres = {}  # kind -> [(id, name)] the manager's genres, asked when the genre list is opened
        self.grid.REQUEST_WORDS = dict((k, self._tr(v)) for k, v in REQUEST_WORDS.items())
        self.names = {}  # source letter -> the name of the server or box (the first page of rows names them)
        self.off = []  # letters of the sources that do not answer
        self.total = 0  # the size of the whole filtered list
        self.genres = None  # the genres of the library, asked when the list is opened
        self.years = None  # the years the library has titles of (newest first), asked when the list is opened
        self.now_year = time.localtime().tm_year
        self.state = None  # a states.State that replaces the content
        self.note = None  # a states.State shown as one line (pictures off)
        self.detail = None  # a Detail the screen should open
        self.dialog = None  # a Dialog the screen should open
        self.menu = None  # an open common.ContextMenu
        self._on_change = on_change
        self._gen = 0  # grows when the content is replaced: late answers are ignored
        self._pending = None  # ("seen", token) while the plan preview is open
        self._pending_dlg = None  # the preview dialog `_pending` belongs to: only its own result may apply it (N-01)
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)
        self._pv = {}  # key -> detail.Detail: what the preview line of the focused title says (a few, fetched after the cursor rested)
        self._pv_asked = set()
        self.panel_count = None  # titles the filter panel's choice gives (None until it is known)
        self._panel_gen = 0
        self._hold = False  # the first paint of the grid waits for the first screenful of posters (HOLD_MS at most, the screen's timer)
        self._hold_wait = None  # positions of that screenful whose posters are on the way
        self.closed = False
        self.query = u""  # the title search while its results show (the pill at the end of the tab row is the chosen one)
        self.on_pill = False  # the focus is on the search pill
        self.want_search = False  # the screen should open the box's keyboard
        self.sel = None  # the keys marked in *Select several* (None = not selecting)
        self._gone = set()  # keys moved to the trash or taken out of Continue watching: the grid does not show them again
        self.grid.MARKED = self._tr("Marked")
        self.actions = Actions(net_, on_change=self._actions_changed, on_marked=self._marked, on_unmarked=self._unmarked, on_gone=self._left, on_requested=self._requested_title)

    # --- life ---
    def start(self):
        self.tick()
        if self.state is None or self.state.kind != states.LOW_MEMORY:
            self._fetch()

    def close(self):
        """Give everything back: pictures, cards, the queue."""
        self.closed = True
        self._hold = False
        self._gen += 1
        self.loader.cancel_all()
        self.grid.close()

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    # --- the tabs and the source of rows ---
    @property
    def tab_id(self):
        return self.tabs[self.tab] if self.tabs else "films"

    def _rows_path(self, view=None):
        if self.tab_id == DISCOVER and not self.query:
            return b"/api/v1/library/tv/discover"
        if self.query:
            return b"/api/v1/library/tv/search"
        if self.unmatched(view):
            return b"/api/v1/library/tv/unmatched"
        template = self.desc.get("source") or "/api/v1/library/tv/rows/{id}"
        return net.to_bytes(template).replace(b"{id}", net.to_bytes(_quote(net.to_bytes(self.tab_id), safe=b"")))

    on_tabs = False  # the focus is on the tab row

    def _src_label(self, letter):
        if letter == UNMATCHED:
            return u"%s \u00b7 %s" % (self.names.get("B", self._tr("This box")), self._tr("not matched"))
        return self.names.get(letter, letter)

    def unmatched(self, view=None):
        """The list is the box's recordings no film or series was matched to (the source choice); it ignores the other filters."""
        return self.tab_id in ("films", "series") and (view or self.view)["src"] == UNMATCHED and not self.query

    def preselect(self, tab_id):
        """Another start tab for a screen that is built but not started (a held key changed where the swap goes, F1 R3-B3)."""
        if tab_id in self.tabs and tab_id != "recordings":
            self.tab = self.tabs.index(tab_id)
            self.grid.tab = self.tab_id

    def set_tabs(self, tabs):
        """The row changed on the server while this screen is open (a tab hidden or shown in the web, F2). The tab on screen stays when it is
        still in the row; when it is hidden the first visible tab takes its place (*Aufnahmen* is the other screen: it is swapped to)."""
        tabs = list(tabs or [])
        if not tabs or tabs == self.tabs or self.closed:
            return
        cur = self.tab_id
        self.tabs = tabs
        self._fall_gen += 1  # a probe of *Aufnahmen* that is still on its way was asked for the old row
        if cur in tabs:
            self.tab = tabs.index(cur)
            if self.fall and not self.grid.loading and self.state is not None and self.state.kind == states.EMPTY:
                self._fall_through(self.tab + 1)  # the probe it waited for was dropped: go on in the new row
                return
            self._changed()
            return
        usable = [i for i, t in enumerate(tabs) if t != "recordings"]
        if (not usable or tabs[0] == "recordings") and not (self.query and usable):  # *Aufnahmen* is all there is, or the first visible tab: it is the other screen (a running title search stays where it is)
            self.fall = False
            self.tab = 0
            self.grid.tab = self.tab_id if not self.query else "search"
            self.swap = "recordings"
            self._changed()
            return
        self.tab = usable[0]
        if self.query:  # the title search ignores the tabs: its results stay
            self._changed()
            return
        self.on_pill = False
        self.grid.tab = self.tab_id
        if self.state is not None and self.state.kind == states.LOW_MEMORY:  # the memory guard stopped this screen: a refresh does not start it
            low = self.state
            self._reset()  # the cards of the old tab go; the guard's recovery asks for the new tab's rows (it fetches when the grid is empty)
            self.state = low
            self._changed()
            return
        self._reset()  # (a fresh entry keeps `fall`: an empty first tab still goes on to the next one)
        self._fetch()

    def set_tab(self, i):
        if i < 0 or i >= len(self.tabs) or i == self.tab:
            return
        if self.tabs[i] == "recordings":  # the other screen of the row: this one is left, the controller never moves
            self.swap = "recordings"
            return
        self.fall = False
        self.tab = i
        self.query = u""
        self.on_pill = False
        self.grid.tab = self.tab_id
        self._reset()
        self._fetch()

    # --- the title search (F-065): the pill after the tabs, or *Search* in More; the text comes from the box's keyboard ---
    def take_search(self):
        w, self.want_search = self.want_search, False
        return w

    def ask_search(self):
        self.want_search = True
        self._changed()

    def search(self, text):
        """The text the keyboard gave: show the titles that match (films, series, recordings, all sources). Nothing typed leaves the search."""
        text = (text or u"").strip()
        if not text:
            self.on_pill = False
            return self.leave_search()
        self.query = text
        self.on_pill = False
        self.on_tabs = False  # the results have the focus (a search from the tab row: OK opens the first hit, not the keyboard again)
        self._reset()
        self.grid.tab = "search"
        self._fetch()

    def leave_search(self):
        if not self.query:
            return
        self.query = u""
        self.grid.tab = self.tab_id
        self._reset()
        self._fetch()

    def can_go_up(self):
        """EXIT leaves the selection and the search results first (the screen asks)."""
        return bool(self.query) or self.sel is not None

    def _reset(self):
        self._gen += 1
        self.loader.cancel_all()
        self.grid.clear()
        self.state = None
        self.grid.filter = None
        self._gone = set()
        self._hold, self._hold_wait = False, None

    # --- fetching ---
    def _fetch(self):
        if self.grid.loading or self.closed:
            return
        self.grid.loading = True
        if not self.grid.cards and self.state is None:
            self.state = states.State(states.LOADING, retry=False)  # the first page is on its way: say so instead of an empty grid (F-060)
        gen = self._gen
        after = self.grid.next
        params = ([("after", after)] if after else []) + self._params()
        self.net.get(self._rows_path(), params or None, lambda r: self._got(gen, r))

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        self.grid.loading = False
        if not r.ok:
            self.fall = False
            self.state = states.for_result(r)
            self._changed()
            return
        if self.tab_id == DISCOVER and not self.query:
            if r.data.get("configured") is False:
                self.state = states.empty()
                self._changed()
                return
            if r.data.get("unreachable") and not r.data.get("items"):
                self.state = states.State(states.REQUEST_OFF)
                self._changed()
                return
        items = r.data.get("items") or []
        if "names" in r.data:  # the first page names the sources and counts the whole list
            self.names = r.data.get("names") or {}
            self.off = r.data.get("off") or []
            self.total = int(r.data.get("total") or 0)
            self.grid.names = self.names
            self.grid.off = self.off
        first = not self.grid.cards
        self.grid.add(items, r.data.get("next"))
        if self.grid.cards:
            self.state = None
        elif self.grid.next:  # a page without a card (all hidden): the next one is on its way, say so instead of showing an empty grid
            self.state = states.State(states.LOADING, retry=False)
        else:  # a filter that matches nothing is not an empty library: its keys keep working
            self.state = states.no_hits(self.query) if self.query else states.no_match() if (self.active_filters() and self.tab_id in ("films", "series")) else states.empty()
        if self.fall and self.state is not None and self.state.kind == states.EMPTY and not self.query and not self.want_search:
            self._fall_through()
            return
        self.fall = False
        if first and self.grid.cards:  # the first page: its posters come before the grid is drawn, and the preview line starts now
            self._hold, self._hold_wait = True, None
            if self.tab_id != DISCOVER:
                self.preview_load(self.grid.cards[0].get("k"))
        self._moved()
        if self.state is not None and self.state.kind == states.EMPTY:
            self._why_empty(gen)

    def _fall_through(self, i=None):
        """The tab is empty on a fresh entry: the next tab with content opens. *Aufnahmen* is the other screen: it is asked for one row first.
        Nothing with content anywhere: back on the first tab with its empty state."""
        i = self.tab + 1 if i is None else i
        while i < len(self.tabs):
            t = self.tabs[i]
            if t == "recordings":
                self._fall_gen += 1
                gen = self._fall_gen
                self.net.get(net.to_bytes(FOLDERS_SOURCE), {"n": 1}, lambda r, i=i, gen=gen: self._probed(gen, i, r))
                return
            if t != DISCOVER:
                self.tab = i
                self.grid.tab = t
                self._reset()
                self._fetch()
                return
            i += 1
        self._fall_end()

    def _probed(self, gen, i, r):
        if gen != self._fall_gen or self.closed or not self.fall:
            return
        d = r.data if r.ok and isinstance(r.data, dict) else {}
        if d.get("folders") or d.get("items") or d.get("locations"):
            self.fall = False
            self.swap = "recordings"
            self._changed()
            return
        self._fall_through(i + 1)

    def _fall_end(self):
        self.fall = False
        if self.tabs[:1] == ["recordings"]:  # everything is empty: back on the first visible tab, *Aufnahmen*, with the fall-through off (K5b)
            self.swap = "recordings"
            self._changed()
            return
        self.tab = 1 if self.tabs[:1] == ["recordings"] and len(self.tabs) > 1 else 0
        self.grid.tab = self.tab_id
        self._reset()
        self._fetch()

    def _why_empty(self, gen):
        """An empty library is "nothing here yet" unless a media server is switched off: then that is
        the reason (the backend answered, the server did not), and OK tries again."""
        def got(r):
            if gen != self._gen or self.closed or not r.ok:
                return
            off = states.for_sources(r.data.get("sources"))
            if off is not None and self.state is not None and self.state.kind == states.EMPTY:
                self.state = off
                self._changed()
        self.net.status(got)

    def retry(self):
        if self.state is not None and self.state.retry:
            self.state = None
            self._gen += 1
            self.grid.loading = False
            self._fetch()
            self._changed()

    # --- memory and pictures ---
    def tick(self):
        """Look at memory (the screen calls this every CHECK_EVERY seconds)."""
        d = self.guard.check(held=len(self.grid.pictures))
        gone = self.grid.apply(d)
        for pos in gone:
            self.loader.cancel(pos)
        low = states.for_decision(d)
        self.note = states.note_for_decision(d)
        if low is not None:
            self.state = low
            self.loader.cancel_all()
            self.grid.release_all()
        elif self.state is not None and self.state.kind == states.LOW_MEMORY:
            self.state = None
            if not self.grid.cards:
                self._fetch()
        self._pictures()
        self._changed()

    def _pictures(self):
        p = self.grid.plan()
        for pos in p.release:
            self.loader.cancel(pos)
        gen = self._gen
        if self._hold and self._hold_wait is None:  # the first screenful: the first paint waits for these
            self._hold_wait = set(pos for pos, _ in p.load if pos < self.grid.page_size)
        for pos, ref in p.load:
            url = self.net.poster_url(ref, self.grid.window.poster_w)
            self.loader.submit(pos, url, lambda h, pos=pos: self._picture(gen, pos, h))
        if self._hold and not self._hold_wait:
            self._end_hold()

    def _picture(self, gen, pos, handle):
        if gen != self._gen or self.closed:
            return
        if self._hold_wait is not None:
            self._hold_wait.discard(pos)
            if self._hold and not self._hold_wait:
                self._end_hold()
        if handle is None:
            return
        if self.grid.loaded(pos, handle):
            self._changed()

    # --- the first paint ---
    HOLD_MS = 2000  # the longest the grid waits for its first posters (the screen's timer calls release_hold)

    def holding(self):
        """True while the first paint of the grid waits for the first screenful of posters (the plain title tiles come when it is over)."""
        return self._hold and not self.closed

    def release_hold(self):
        if self._hold:
            self._end_hold()
            self._changed()

    def _end_hold(self):
        self._hold = False
        if not self.closed and self.grid.needs_more():  # the second page was waiting for the posters
            self._fetch()

    def _moved(self):
        """After the cursor or the cards changed: the window of pictures, more cards (not while the first posters are awaited), redraw."""
        self._pictures()
        if not self._hold and self.grid.needs_more():
            self._fetch()
        self._changed()

    def at_top(self):
        """UP goes on to the header row from the tab row (or from the first poster row when there is one tab only)."""
        return self.on_tabs or (len(self.tabs) <= 1 and self.grid.cursor < self.grid.columns)

    # --- the preview of the focused title (the mock's panel above the posters) ---
    PREVIEW_KEEP = 40
    PREVIEW_TEXT = 150  # characters of the summary on the line

    def preview_key(self):
        card = self.grid.current() if self.state is None and self.menu is None else None
        if card is not None and card.get("ty"):
            return None  # a Discover card: its summary came with it, the library knows no such title
        return card.get("k") if card else None

    def preview_load(self, key):
        """Ask for the detail of the focused title once (the screen calls this when the cursor has rested)."""
        if self.closed or not key or key in self._pv or key in self._pv_asked:
            return
        self._pv_asked.add(key)
        self.net.title(key, lambda r: self._got_preview(key, r))

    def _got_preview(self, key, r):
        self._pv_asked.discard(key)
        if self.closed or not r.ok:
            return
        if len(self._pv) >= self.PREVIEW_KEEP:
            self._pv.pop(next(iter(self._pv)))
        self._pv[key] = detail.Detail(r.data)
        self._changed()

    def preview_rating(self):
        """The rating of the focused title ("7.9") for the star next to it, u"" while it is not known."""
        card = self.grid.current() if self.state is None and self.menu is None else None
        d = self._pv.get(card.get("k")) if card else None
        return d.rating() if d is not None else u""

    def preview(self, translate=None):
        """(title, line) of the focused title: the title with its year, then minutes, rating, genres, where it lies and the start of the summary."""
        card = self.grid.current() if self.state is None and self.menu is None else None
        if card is None:
            return u"", u""
        if card.get("ty"):  # Discover: where the request stands, then the start of the summary
            text = (card.get("ov") or u"").replace(u"\n", u" ")
            if len(text) > self.PREVIEW_TEXT:
                text = text[:self.PREVIEW_TEXT].rsplit(u" ", 1)[0] + u" ..."
            b = self.grid.banner(card)
            return self.grid.label(card), u"  -  ".join(x for x in (b, text) if x)
        parts = []
        d = self._pv.get(card.get("k"))
        if d is not None:
            f = d.facts()
            if f:
                parts.append(f)
        b = self.grid.banner(card)
        if b:
            parts.append(b)
        line = u"  |  ".join(parts)
        if d is not None and d.summary():
            text = d.summary().replace(u"\n", u" ")
            if len(text) > self.PREVIEW_TEXT:
                text = text[:self.PREVIEW_TEXT].rsplit(u" ", 1)[0] + u" ..."
            line = (line + u"  -  " if line else u"") + text
        return self.grid.label(card), line

    # --- what the screen shows ---
    def tab_rows(self, translate=None):
        """([(name,) per tab], the chosen tab): the tabs as pills; the screen shows them in blue while the focus is on the row."""
        rows = [(texts.text("tv.tab." + t, translate),) for t in self.tabs]
        if not self.has_pill:  # five tabs, Search is no tab (D3): while its results show, no tab is the chosen one
            return rows, (None if self.query else self.tab)
        return rows + [(self._tr("Search"),)], (len(self.tabs) if self.query or self.on_pill else self.tab)

    @property
    def has_pill(self):
        """An old backend (no Recordings tab) keeps its Search pill after the tabs; the new row has five tabs and Search is in BLUE -> More."""
        return "recordings" not in self.tabs

    def active_filters(self, translate=None):
        """[(group, label)] of what is set now, in the order of the panel: the value of every filter, and the sort when it is not the default.
        The screen shows them as chips next to the tabs (nothing is preselected without being seen)."""
        tr = translate or self._tr
        if self.query:  # a title search covers every source and ignores the filters: the chip says so instead of showing the filter of the tab (F-116)
            return [("q", u"\u201e%s\u201c" % self.query), ("src", tr("All sources"))]  # what was searched for, and where
        if self.tab_id == DISCOVER:
            out = [("row", tr(dict(DISCOVER_ROWS)[self.drow]))]
            if self.dgenre and self.drow in ("films", "series"):
                out.append(("genre", self.dgenre[1]))
            return out
        if self.tab_id not in ("films", "series"):
            return []
        v = self.view
        out = []
        if v["src"]:
            out.append(("src", self._src_label(v["src"])))
        if v["state"]:
            out.append(("state", tr(dict(STATES)[v["state"]])))
        if v["genre"]:
            out.append(("genre", v["genre"]))
        if v["period"]:
            out.append(("period", self.period_label(v["period"], tr)))
        if v["sort"] != "added":
            out.append(("sort", u"%s: %s" % (tr("Sort"), dict((k, tr(l)) for k, l in SORTS)[v["sort"]])))
        return out

    def period_label(self, value, translate=None):
        for k, label in quick_periods(self.now_year, translate or self._tr):
            if k == value:
                return label
        a, b = period_range(value)
        return u"%d" % a if a and a == b else value

    def status_line(self, translate=None):
        n = len(self.grid)
        if not n:
            return ""
        more = "+" if self.grid.next else ""
        line = "%d / %d%s" % (self.grid.cursor + 1, n, more)
        if self.sel is not None:
            tr = translate or self._tr
            line += u"     " + (tr("%d marked") % len(self._selected_cards()))
        if self.off:  # the library is shown as it was: which source does not answer
            tr = translate or self._tr
            line += u"     %s: %s" % (tr("As last seen"), u", ".join(self.names.get(l, l) for l in self.off))
        return line

    def colour_labels(self, translate=None):
        if self.menu is not None and not isinstance(self.menu, filterbar.FilterPanel):  # a list menu is open: only OK / EXIT
            return common.menu_open_labels(translate)
        if self.sel is not None and not isinstance(self.menu, filterbar.FilterPanel):  # marking: OK marks, BLUE has the bulk entries
            tr = translate or (lambda s: s)
            return {"red": "", "green": "", "yellow": "", "blue": tr("More"), "hint": tr("OK Mark | BLUE Actions | EXIT Done")}
        card = self.grid.current()
        if self.tab_id == DISCOVER and not self.query:
            tr = translate or (lambda s: s)
            return {"red": "", "green": tr("Request") if self._requestable(card) else "", "yellow": "", "blue": tr("More"), "hint": tr("OK Details | EXIT Back")}
        labels = common.colour_labels("grid", translate, green=("Mark as seen" if card is not None and not card.get("na") and int(card.get("w") or 0) != 2 else ""))
        tr = translate or (lambda s: s)
        if isinstance(self.menu, filterbar.FilterPanel):  # the filter panel is open: its own keys
            n = self.panel_count
            show = tr("Show the result") if n is None else (tr("Show 1 title") if n == 1 else tr("Show %d titles") % n)
            return {"red": tr("Reset"), "green": show, "yellow": "", "blue": ""}
        labels["blue"] = tr("More")
        if self.query:  # the filters do not apply to a search
            labels["yellow"] = ""
            labels["red"] = ""
        elif self.tab_id in ("films", "series"):  # *continue* and the watchlist are not filtered: no filter key is promised there
            n = len(self.active_filters())
            labels["red"] = tr("Filter & sort") + (u" \u00b7 %d" % n if n else u"")  # the number marks the entry while something is set
            labels["yellow"] = tr("Reset filters") if n else ""  # without a filter it would only repeat RED
        else:
            labels["yellow"] = ""
            labels["red"] = ""
        if card is None and self.state is not None:  # nothing to open (an empty search, a state): the hint must not promise OK
            labels["hint"] = tr(common.KEY_HINTS["extlist"])
        return labels

    # --- keys ---
    def key(self, action):
        if self.closed or self.swap:  # a swap is on its way: held keys are dropped, nothing is replayed on the new screen
            return
        if isinstance(self.menu, filterbar.FilterPanel):
            return self._panel_key(action)
        if self.menu is not None:
            return self._menu_key(action)
        if self.query and action == "back":
            self.leave_search()
            return
        searching_empty = self.query and self.state is not None and self.state.kind == states.NO_MATCH
        if self.state is not None and self.state.kind != states.LOADING and not searching_empty:  # while the first page loads the tabs and the filter keys still work
            if self.on_tabs and action == "ok" and ((self.has_pill and self.on_pill) or self.query):
                pass  # the search pill has the focus: OK opens the keyboard (below), not *Retry* or nothing
            elif action in ("ok", "green") and self.state.retry:
                self.retry()
                return
            elif action == "help":
                self._help()
                return
            elif action in ("blue", "menu") and not self.query and self.state.kind != states.ERROR:
                self._more_menu()  # an empty grid still has its way to Discovery and the settings (B-6)
                return
            elif self.state.kind == states.NO_MATCH and action in ("red", "yellow") and not self.query:
                self.state = None
                return self.key(action)  # the filter panel, or the reset
            elif action in ("up", "left", "right") and (len(self.tabs) > 1 or self.query):
                # An empty tab must not trap the focus: the tab row still switches (*Continue* said
                # "Nothing here yet" and LEFT / RIGHT went nowhere). There are no cards, so the focus goes to the tabs
                # first and LEFT / RIGHT then work as on any tab row (below).
                if action == "up" or not self.on_tabs:
                    self.on_tabs = True
                    self._changed()
                    return
            else:
                return
        g = self.grid
        if self.sel is not None and self._select_key(action):
            return
        if self.on_tabs and action in ("left", "right", "down", "ok", "up", "info"):
            # the focus is on the tab row: LEFT / RIGHT switch the tab (the last stop is the search pill), DOWN goes back to the posters
            pill = self.has_pill and (self.on_pill or bool(self.query))
            if not self.has_pill and self.query and action in ("left", "right"):
                self.leave_search()  # the results leave, the tab row moves on as it would have
            if action == "left":
                if pill:
                    self.on_pill = False
                    if self.query:
                        self.leave_search()
                else:
                    self.set_tab(self.tab - 1)
            elif action == "right":
                if self.has_pill and not pill and self.tab == len(self.tabs) - 1:
                    self.on_pill = True
                elif not pill:
                    self.set_tab(self.tab + 1)
            elif action == "ok" and (pill or (self.query and not self.has_pill)):
                self.ask_search()
                return
            elif action in ("down", "ok"):
                self.on_pill = False if not self.query else self.on_pill
                self.on_tabs = False
            self._changed()
            return
        if action == "up":
            if g.cursor < g.columns and (len(self.tabs) > 1 or self.query):
                self.on_tabs = True
            else:
                g.move(dy=-1)
        elif action == "down":
            g.move(dy=1)
        elif action == "left":
            g.move(dx=-1)
        elif action == "right":
            g.move(dx=1)
        elif action in ("prevPage", "chPrev"):
            g.page(-1)
        elif action in ("nextPage", "chNext"):
            g.page(1)
        elif action in ("red", "yellow") and self.query:
            return  # the filters do not apply to a search
        elif action == "red":
            self._open_panel()
            return
        elif action == "yellow":  # Reset while something is set, else the panel (the same as RED)
            if self.active_filters():
                self.reset_filters()
            else:
                self._open_panel()
            return
        elif action in ("menu", "blue"):  # BLUE is *More* here as on every page; MENU is the same list
            self._more_menu()
            return
        elif action in ("ok", "info"):
            self.open_detail()
            return
        elif action == "play":
            if self.tab_id != DISCOVER or self.query:
                self.play()
            return
        elif action == "green":
            if self.tab_id == DISCOVER and not self.query:
                self.discover_request()
            else:
                self.mark_seen()
            return
        elif action == "help":
            self._help()
            return
        else:
            return
        self._moved()

    # --- the filter and sort list (BLUE; RED and YELLOW are shortcuts to two of its choices) ---
    def is_filtered(self):
        v = self.view
        return bool(self.active_filters())

    def _params(self, view=None):
        """The query of the rows: only what is not the default."""
        if self.query:
            return [("q", self.query)]
        if self.tab_id == DISCOVER:
            out = [("row", self.drow)]
            if self.dgenre and self.drow in ("films", "series"):
                out.append(("genre", self.dgenre[0]))
            return out
        if self.tab_id not in ("films", "series"):
            return []
        v = view or self.view
        if v["src"] == UNMATCHED:
            return []
        out = []
        if v["sort"] != "added":
            out.append(("sort", v["sort"]))
        for k in ("state", "src", "genre"):
            if v[k]:
                out.append((k, v[k]))
        if v["period"]:
            a, b = period_range(v["period"])
            if a:
                out.append(("from", a))
            if b:
                out.append(("to", b))
        return out

    def choices(self, group):
        """[(id, label)] of one choice list; the ids are strings."""
        tr = self._tr
        all_ = ("", tr("All"))
        if group == "sort":
            return [(k, tr(label)) for k, label in SORTS]
        if group == "src":
            out = [all_] + [(l, self.names[l]) for l in "PJB" if l in self.names]
            if "B" in self.names:
                out.append((UNMATCHED, u"%s \u00b7 %s" % (self.names["B"], tr("not matched"))))
            return out
        if group == "state":
            return [(k, tr(label)) for k, label in STATES]
        if group == "genre":
            return [all_] + [(g, g) for g in (self.genres or [])]
        if group == "period":
            quick = quick_periods(self.now_year, tr)
            taken = set(k for k, _ in quick)
            singles = [("%d-%d" % (y, y), u"%d" % y) for y in (self.years or [])[:MAX_YEARS]]
            return [all_] + quick + [x for x in singles if x[0] not in taken]
        return []

    def _ensure_lists(self, then):
        """The genres and the years of the library are asked once, before the panel or a list needs them; `then` runs when both are there."""
        if self.genres is None:
            def got(r):
                if self.closed:
                    return
                self.genres = list(r.data.get("items") or []) if r.ok else []
                self._ensure_lists(then)
            self.net.get(net.API + b"/library/tv/genres", None, got)
        elif self.years is None:
            def got_years(r):
                if self.closed:
                    return
                self.years = [int(y) for y in (r.data.get("items") or [])] if r.ok else []
                self._ensure_lists(then)
            self.net.get(net.API + b"/library/tv/years", None, got_years)
        else:
            then()

    def _pick(self, group):
        """A list of the choices of one group, the one in use marked."""
        if self.tab_id not in ("films", "series") and group != "sort":
            return
        if group in ("genre", "period") and (self.genres is None or self.years is None):
            return self._ensure_lists(lambda: self._pick(group))
        cur = str(self.view[group] or "")
        entries = []
        for value, label in self.choices(group):
            entries.append((value, ("* " if value == cur else "   ") + label))
        self.menu = common.ContextMenu(entries)
        self.menu.group = group
        ids = [e[0] for e in entries]
        self.menu.cursor = ids.index(cur) if cur in ids else 0
        self._changed()

    def _more_menu(self):
        """BLUE and MENU: what can be done with the title (details, play, mark as seen), the source, the keys, the settings."""
        card = self.grid.current()
        if self.tab_id == DISCOVER and not self.query:
            self._discover_menu()
            return
        if self.sel is not None:
            m = common.ContextMenu(common.selection_entries(self._selected_cards(), self.tab_id))
            self.menu = m
            self._changed()
            return
        if card is not None and not card.get("na"):
            m = common.card_menu(card, int(card.get("w") or 0) != 2, tab=self.tab_id)
        else:
            m = common.ContextMenu(common.page_menu_entries())
        if self.tab_id in ("films", "series") and len(self.names) > 1:
            tr = self._tr
            at = [i for i, (cid, _) in enumerate(m.entries) if cid == "keys"][0]
            m.entries.insert(at, ("src", u"%s: %s" % (tr("Source"), self._src_label(self.view["src"]) if self.view["src"] else tr("All"))))
        at = [i for i, (cid, _) in enumerate(m.entries) if cid == "keys"][0]
        if self.grid.cards:
            m.entries.insert(at, ("select", "Select several"))
            at += 1
        m.entries.insert(at, ("search", self._tr("Search")))
        at = [i for i, (cid, _) in enumerate(m.entries) if cid == "keys"][0]
        m.entries[at:at] = common.extra_entries(navigation.extras())  # Music and Photos open from here, not from the menu bar
        self.menu = common.grouped(m.entries, common.LIBRARY_GROUPS)
        self._changed()

    def _open_panel(self):
        """RED (or YELLOW while nothing is set): the filter panel (source, status, genre, period, sort). The genres are asked once, when it is first opened."""
        if self.tab_id not in ("films", "series"):
            return
        if self.genres is None or self.years is None:
            return self._ensure_lists(self._open_panel)
        values = dict(self.view)
        self.menu = filterbar.FilterPanel(dict((g, self.choices(g)) for g in filterbar.PANEL_GROUPS), values)
        self._panel_gen += 1
        self.panel_count = self.total or None  # the list as it is now; a change asks again
        self._changed()

    def _ask_count(self, pn):
        """How many titles the panel's choice gives: the backend's `total` of the same query (one page of cards comes with it)."""
        self._panel_gen += 1
        gen = self._panel_gen
        self.panel_count = None

        def got(r):
            if gen != self._panel_gen or self.closed or not isinstance(self.menu, filterbar.FilterPanel) or not r.ok:
                return
            if "total" in r.data:
                self.panel_count = int(r.data.get("total") or 0)
                self._changed()
        params = self._params(pn.values)
        self.net.get(self._rows_path(pn.values), params or None, got)

    def _panel_key(self, action):
        pn = self.menu
        if action == "up":
            pn.move(-1)
        elif action == "down":
            pn.move(1)
        elif action == "left":
            pn.side(-1)
        elif action == "right":
            pn.side(1)
        elif action == "ok":
            pn.ok()
            self._ask_count(pn)
        elif action == "red":
            pn.reset()
            self._ask_count(pn)
        elif action in ("green", "back", "yellow", "menu", "blue"):  # the result is shown; a filter changes nothing, so EXIT applies too
            self.menu = None
            self.panel_count = None
            self._panel_gen += 1
            self._apply_panel(pn)
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    def _apply_panel(self, pn):
        v = pn.values
        self.view.update({"src": v["src"], "state": v["state"], "genre": v["genre"], "period": v["period"], "sort": v["sort"]})
        navigation.VIEW["sort"] = v["sort"]  # kept while the plugin stays open
        if pn.changed():
            self._refetch()
        else:
            if not self.grid.cards and not self.grid.next and self.active_filters():
                self.state = states.no_match()  # closed without a change: the empty list says why again
            self._changed()

    def set_view(self, group, value):
        self.view[group] = value
        if group == "sort":
            navigation.VIEW["sort"] = value  # kept while the plugin stays open
        self._refetch()

    def reset_filters(self):
        """Everything back to the default, the sort too (it is one of the chips)."""
        self.view.update({"src": "", "state": "", "genre": "", "period": "", "sort": "added"})
        navigation.VIEW["sort"] = "added"
        self._refetch()

    def _refetch(self):
        self._reset()
        self._fetch()
        self._changed()

    def _menu_key(self, action):
        m = self.menu
        if action == "up":
            m.move(-1)
        elif action == "down":
            m.move(1)
        elif action in ("back", "menu"):
            if not m.leave():
                self.menu = None
        elif action == "ok":
            if m.enter():
                self._changed()
                return
            choice, self.menu = m.current(), None
            if getattr(m, "discover", None) is not None:
                self._discover_choice(m.discover, choice)
                return
            group = getattr(m, "group", None)
            if group is not None:  # a choice of the sort, the source, the status, the genre or the decade
                self.set_view(group, choice)
                return
            if choice == "phone":
                self.dialog = dialog.Dialog.phone_default(self.net)
                self._changed()
                return
            if choice == "settings":
                self.want_settings = True
                self._changed()
                return
            if choice == "src":
                self._pick("src")
                return
            if choice == "search":
                self.ask_search()
                return
            if choice in self.MENU_ACTIONS:
                getattr(self, self.MENU_ACTIONS[choice])()
                return
            if choice and choice.startswith(common.PAGE_PREFIX):
                self.want_page = navigation.page(choice[len(common.PAGE_PREFIX):])
                self._changed()
                return
            {"details": self.open_detail, "play": self.play, "seen": self.mark_seen, "keys": self._help}.get(choice, lambda: None)()
            return
        self._changed()

    # --- the Discover tab: rows, genres, what a title is, asking for it ---
    @staticmethod
    def _requestable(card):
        """GREEN asks for a title: a film nobody asked for (or that was declined), a series that is not completely there."""
        if card is None or not card.get("ty"):
            return False
        rs = card.get("rs") or ""
        return rs in ("", "declined") if card["ty"] == "film" else rs != "available"

    def _discover_menu(self):
        tr = self._tr
        entries = [("row:" + k, ("* " if k == self.drow else "   ") + tr(label)) for k, label in DISCOVER_ROWS]
        entries.append(("genre", u"%s: %s" % (tr("Genre"), self.dgenre[1] if self.dgenre else tr("All"))))
        entries += [("keys", "The keys of this page"), common.PHONE_ENTRY, common.SETTINGS_ENTRY]
        self.menu = common.ContextMenu(entries)
        self.menu.discover = "main"
        self.menu.cursor = [e[0] for e in entries].index("row:" + self.drow)
        self._changed()

    def _discover_choice(self, step, choice):
        if step == "genre":
            if choice == "":
                self.dgenre = None
            else:
                kind, gid, name = choice.split("|", 2)
                self.drow, self.dgenre = ("films" if kind == "film" else "series"), (gid, name)
            self._refetch()
            return
        if step == "seasons":
            self._discover_ask_seasons(choice)
            return
        if choice.startswith("row:"):
            self.drow = choice[4:]
            if self.drow not in ("films", "series"):
                self.dgenre = None
            self._refetch()
        elif choice == "genre":
            self._discover_genres()
        elif choice == "keys":
            self._help()
        elif choice == "phone":
            self.dialog = dialog.Dialog.phone_default(self.net)
            self._changed()
        elif choice == "settings":
            self.want_settings = True
            self._changed()

    def _discover_genres(self):
        """The manager's genres of films and of series, asked when the list is opened; one list, the kind in each line."""
        tr = self._tr
        if "film" in self.dgenres and "series" in self.dgenres:
            entries = [("", tr("All"))]
            for kind, word in (("film", tr("Films")), ("series", tr("Series"))):
                entries += [("%s|%s|%s" % (kind, gid, name), u"%s  (%s)" % (name, word)) for gid, name in self.dgenres[kind]]
            self.menu = common.ContextMenu(entries)
            self.menu.discover = "genre"
            self._changed()
            return
        kind = "series" if "film" in self.dgenres else "film"

        def got(r):
            if self.closed:
                return
            self.dgenres[kind] = [(str(g.get("id")), g.get("name") or u"") for g in (r.data.get("items") or []) if g.get("id")] if r.ok else []
            self._discover_genres()
        self.net.get(net.API + b"/library/tv/discover/genres", [("kind", kind)], got)

    def discover_info(self, card):
        """OK on a Discover card: what it is and where its request stands (a dialog; GREEN asks for it)."""
        tr = self._tr
        word = tr(REQUEST_WORDS[card["rs"]]) if card.get("rs") in REQUEST_WORDS else tr("Not requested")
        lines = [u"%s  |  %s" % (tr("Film") if card["ty"] == "film" else tr("Series"), word)]
        if card.get("ov"):
            lines.append(card["ov"])
        if self._requestable(card):
            lines.append(tr("GREEN asks for it."))
        self.dialog = dialog.Dialog.message(self.grid.label(card), lines)
        self._changed()

    def discover_request(self):
        """GREEN: a film goes straight to the preview of the request; a series first asks which seasons are free."""
        card = self.grid.current()
        if not self._requestable(card):
            return
        if card["ty"] == "film":
            self.actions.request_title(card["k"], card["t"], [])
            return
        gen = self._gen

        def got(r):
            if gen != self._gen or self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
                self._changed()
                return
            free = [x for x in (r.data.get("se") or []) if x.get("s") in ("none", "declined") and x.get("n")]
            if not free:
                self.dialog = dialog.Dialog.message(card["t"], [self._tr("Every season is there or asked for already.")])
                self._changed()
                return
            tr = self._tr
            entries = [("all", tr("All free seasons"))] + [("s%d" % x["n"], u"%s %d" % (tr("Season"), x["n"])) for x in free]
            self.menu = common.ContextMenu(entries)
            self.menu.discover = "seasons"
            self._dreq = (card["k"], card["t"], [x["n"] for x in free])
            self._changed()
        self.net.season_requests(card["k"], got)

    def _discover_ask_seasons(self, choice):
        key, title, free = self._dreq
        seasons = free if choice == "all" else [int(choice[1:])]
        self.actions.request_title(key, title, seasons)

    def _requested_title(self, key):
        """The request was sent: the card says so at once."""
        for c in self.grid.cards:
            if c.get("k") == key:
                c["rs"] = "pending"
        self.grid.rev += 1
        self._changed()

    # what a choice of the card menu or of the selection menu calls
    MENU_ACTIONS = {"restart": "restart", "unseen": "mark_unseen", "hide": "hide_continue", "trash": "trash",
                    "select": "start_select", "select_all": "select_all", "select_done": "end_select",
                    "bulk_seen": "bulk_seen", "bulk_unseen": "bulk_unseen", "bulk_trash": "bulk_trash", "bulk_hide": "bulk_hide", "bulk_why": "bulk_why"}

    want_settings = False
    want_page = None  # a page of Music / Photos the person chose in *More*; the screen opens it

    def take_page(self):
        p, self.want_page = self.want_page, None
        return p

    def take_settings(self):
        w, self.want_settings = self.want_settings, False
        return w

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    # --- details, play, mark as seen ---
    def open_detail(self):
        card = self.grid.current()
        if card is not None and card.get("ty") and not self.query:
            self.discover_info(card)
            return
        if card is not None and card.get("na"):
            self.dialog = dialog.Dialog.message("Not available yet", ["It is on your watchlist, but no server or box has it yet."])
            self._changed()
            return
        if card is None or not card.get("k"):
            return
        gen = self._gen

        def got(r):
            if gen != self._gen or self.closed:
                return
            if r.ok:
                self.detail = detail.Detail(r.data)
            else:
                self.state = states.for_result(r)
            self._changed()
        # a *continue* card names an episode (`n`); its page is the series (the card's `i` is the show), play keeps the episode
        self.net.title(card["i"] if card.get("n") and card.get("i") else card["k"], got)

    def play(self):
        card = self.grid.current()
        if card is None or not card.get("k"):
            return

        def failed(r):
            if not self.closed:
                self.state = states.for_result(r)
                self._changed()
        observer.play(self.net, card["k"], on_error=failed)

    def mark_seen(self):
        """Plan first: the lines are shown, nothing changes before the person confirms."""
        card = self.grid.current()
        if card is None or not card.get("k") or card.get("na") or int(card.get("w") or 0) == 2:
            return
        if common.is_box_key(card.get("k")):  # a recording of this box: the household's own note, no plan
            self.actions.box_seen([card["k"]], True)
            return

        def got(r):
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                self._pending = ("seen", r.data.get("token"), card["k"])
                lines = list(r.data.get("lines") or [])
                if r.data.get("n"):  # the first line in the TV's language (the backend's summary is English); the titles follow
                    lines = [dialog.Fmt("Mark as seen on %s: %d", r.data.get("server") or "", int(r.data["n"]))] + lines[1:]
                self.dialog = self._pending_dlg = dialog.Dialog.plan("Mark as seen", lines)
            self._changed()
        self.net.post(net.API + b"/library/tv/watched/plan", {"key": card["k"]}, got)

    # --- DreamHub's own card menu: from the beginning, not seen, out of Continue watching, the trash ---
    def _actions_changed(self):
        if self.actions.state is not None:  # a failure of one of the actions: the page says so
            self.state, self.actions.state = self.actions.state, None
        self._changed()

    def restart(self):
        card = self.grid.current()
        if card is None or not card.get("k"):
            return

        def failed(r):
            if not self.closed:
                self.state = states.for_result(r)
                self._changed()
        observer.play(self.net, card["k"], on_error=failed, start=0)

    def mark_unseen(self):
        card = self.grid.current()
        if card is None or not card.get("k") or card.get("na"):
            return
        if common.is_box_key(card["k"]):
            self.actions.box_seen([card["k"]], False)
        else:
            self.actions.mark_unseen(card["k"])

    def hide_continue(self):
        card = self.grid.current()
        if card is not None and card.get("k"):
            self.actions.hide_continue([card["k"]])

    def trash(self):
        card = self.grid.current()
        if card is not None and common.can_trash(card, self.tab_id):
            self.actions.trash([card["k"]])

    def _unmarked(self, keys):
        """Marked as not seen: the cards follow."""
        for c in self.grid.cards:
            if c.get("k") in keys:
                c["w"] = 0
                c.pop("p", None)
        if self.view["state"] == "watched":  # the card leaves the view
            self._refilter()
        else:
            self.grid.rev += 1
        self._moved()

    def _marked(self, key):
        for c in self.grid.cards:
            if c.get("k") == key:
                c["w"] = 2
                c.pop("p", None)
        if self.view["state"] == "unwatched":
            self._refilter()
        else:
            self.grid.rev += 1
        self._moved()

    def _left(self, keys):
        """Moved to the trash or taken out of Continue watching: the cards leave the grid."""
        self._gone.update(keys if not isinstance(keys, str) else [keys])
        if self.sel is not None:
            self.sel.clear()
        self._refilter()
        self._moved()

    def _visible(self, c):
        if c.get("k") in self._gone:
            return False
        if self.view["state"] == "unwatched" and int(c.get("w") or 0) == 2:
            return False
        if self.view["state"] == "watched" and int(c.get("w") or 0) != 2:
            return False
        return True

    def _refilter(self):
        at = self.grid.cursor
        self.grid.set_filter(self._visible)
        self.loader.cancel_all()
        self._gen += 1
        self.grid.cursor = max(0, min(at, len(self.grid) - 1))

    # --- Select several: OK marks, BLUE has the bulk entries, EXIT leaves ---
    def _selected_cards(self):
        return [c for c in self.grid.cards if c.get("k") in (self.sel or ())]

    def start_select(self):
        self.sel = set()
        self.grid.marked = self.sel
        self.grid.selecting = True
        self.grid.rev += 1
        self._changed()

    def end_select(self):
        self.sel = None
        self.grid.marked = frozenset()
        self.grid.selecting = False
        self.grid.rev += 1
        self._changed()

    def select_all(self):
        if self.sel is not None:
            self.sel.update(c["k"] for c in self.grid.cards if c.get("k") and not c.get("na") and c["k"] not in self._gone)
            self.grid.rev += 1
            self._changed()

    def _select_key(self, action):
        """Keys while selecting; True when handled here (movement keys fall through to the grid)."""
        card = self.grid.current()
        if action == "ok" and not self.on_tabs:
            if card is not None and card.get("k") and not card.get("na"):
                self.sel.symmetric_difference_update([card["k"]])
                self.grid.rev += 1
                self._changed()
            return True
        if action == "back":
            self.end_select()
            return True
        if action in ("red", "yellow", "green", "play", "info"):
            return True  # nothing else happens while marking
        return False

    def _bulk_keys(self):
        return [c["k"] for c in self._selected_cards()]

    def bulk_seen(self):
        self.actions.box_seen(self._bulk_keys(), True)

    def bulk_unseen(self):
        self.actions.box_seen(self._bulk_keys(), False)

    def bulk_trash(self):
        self.actions.trash(self._bulk_keys())

    def bulk_why(self):
        self.dialog = dialog.Dialog.message("Why are some actions missing?", common.selection_why(self._selected_cards(), self.tab_id))
        self._changed()

    def bulk_hide(self):
        self.actions.hide_continue(self._bulk_keys())

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d or self.actions.take_dialog()

    def take_detail(self):
        d, self.detail = self.detail, None
        return d

    def dialog_done(self, result):
        """The screen reports how the dialog it opened ended: (OK|CANCEL, value)."""
        if self._pending is None or (self.delivering is not None and self.delivering is not self._pending_dlg):
            self.actions.dialog_done(result)  # the plan of one of the card menu's entries (which checks whose result it is), or a message
            return
        pending, self._pending, self._pending_dlg = self._pending, None, None
        if result is None or result[0] != dialog.OK:
            return
        _, token, key = pending
        if not token:  # no plan token: nothing to apply (never ".../plans/None/apply")
            return

        def got(r):
            if self.closed:
                return
            if r.ok:
                for c in self.grid.cards:
                    if c.get("k") == key:
                        c["w"] = 2
                        c.pop("p", None)
                if self.view["state"] == "unwatched":  # the card leaves the view
                    at = self.grid.cursor
                    self.grid.set_filter(lambda c: int(c.get("w") or 0) != 2)
                    self.loader.cancel_all()
                    self._gen += 1
                    self.grid.cursor = max(0, min(at, len(self.grid) - 1))
                self._moved()
            else:
                self.state = states.for_result(r)
                self._changed()
        self.net.post(net.API + b"/plans/" + net.to_bytes(token) + b"/apply", {}, got)

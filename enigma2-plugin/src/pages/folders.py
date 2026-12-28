# -*- coding: utf-8 -*-
# The page *Recordings* as folders (phase B of docs/PLAN_TV_LIBRARY_FOLDERS.md, B-4; `library/tv/folders`, block `listdetail`): the
# recording locations of the box one folder at a time. The list shows the locations (when there are several), then folders first and
# the recordings under them, 40 rows to a page. The index only enriches a file; a file it does not know is a row too.
#   OK      on a folder: into it; on a recording: plays (continues) exactly that file
#   EXIT    one folder up (the row we came from is under the cursor again); at the top of a location with several locations: the
#           list of locations; at the top of the only location: the screen's usual EXIT
#   YELLOW  the sort (newest, oldest, A to Z, Z to A)       GREEN  seen / not seen
#   BLUE    the actions of the row (from the start, seen, the trash with its preview) and the sort      INFO  the details of the row
# Memory (T-D13): at most MAX_PAGES pages of rows are held, in both directions; the pages dropped at the front or at the end are asked
# for again with the continuation they were read by. One picture at a time (the cover of the row after the cursor rested).
# The tab row (B-5) is the Library's: the descriptor's tabs, *recordings* chosen. UP from the first row (or in any state) reaches it,
# RIGHT asks the screen to swap to the grid (`swap` names the tab), LEFT on the first tab goes nowhere. Held keys after a swap are dropped.
from __future__ import print_function

import time

from ._imp import common, dialog, facts, keys, listdetail, net, states, texts
from . import navigation
from .actions import Actions
from .recordings import LABELS, _u, size_text

SORTS = (("new", "Newest first"), ("old", "Oldest first"), ("az", "A to Z"), ("za", "Z to A"))
PAGE_SIZE = 40
MAX_PAGES = 4  # pages of rows held at a time (160 rows): the list never grows with the folder (T-D13)
MORE_AT = 6  # rows before the end (or the start) of what is held at which the next page is asked for
INFO = "/api/v1/library/tv/recinfo"
INFO_KEPT = 16  # answers of the details route kept (small dictionaries)
NEAR = 3  # neighbour rows on each side saved with an anchor
SOURCE = "/api/v1/library/tv/folders"
MAX_RESETS = 2  # answers of `reset: true` followed in one stay in a folder; the next one is taken as the first page and the search for the row ends
BOUNDARY_TEXT = "This folder is too deep to open here"


def _t(x):
    """Text, whatever `x` is (UTF-8 bytes on Python 2, a gettext answer, a JSON string): rows are composed only from text, so a umlaut never meets an ASCII decode."""
    return _u(facts.native(x))


def _nav(k):
    """The identity a row is followed by while the person moves, searches and returns (N-07): this box and the exact path of the file. The
    key (`<box>:<ref>#<path>`) is for the actions only: its `ref` and the file's sort class change when the index learns the file."""
    if k and u"#" in k and not k.startswith((u"f:", u"l:", u"p:")):
        return u"p:" + k.split(u"#", 1)[1]
    return k


def _entry_key(d):
    return _nav(d.get("k")) if d.get("kind") not in ("folder", "location") else d.get("key")


class FoldersPage(object):
    keys_page = "folders"

    def __init__(self, net_, descriptor, on_change=None, clock=None, localtime=time.localtime, lang="en", translate=None):
        self.net = net_
        self.desc = descriptor or {}
        self._tr = translate or (lambda s: s)
        self.clock = clock or time.time
        self.localtime = localtime
        self.list = listdetail.ListDetail([], page=8)
        self.state = None
        self.dialog = None
        self.closed = False
        self.tabs = list(self.desc.get("tabs") or [])
        self.on_tabs = bool(self.desc.get("focus_tabs")) and len(self.tabs) > 1  # the tab focus travels with the swap
        self.swap = None  # the tab the screen should swap to
        self.fall = not self.desc.get("start_tab") and not self.desc.get("visit") and self.tabs[:1] == ["recordings"] and len(self.tabs) > 1  # K4: a fresh entry on the first visible tab, which is this one
        self.swap_fresh = False  # the swap is a fall-through: the next screen goes on too when it is empty
        self.box = ""
        self.loc = None  # the stable id of the open location (None: the list of locations)
        self.path = u""
        self.sort = SORTS[0][0]
        self.locations = []  # [{id, name, state}] as the backend gave them
        self.crumbs = []  # [{name, path}] of the open folder (the location first)
        self.total = 0
        self.offline = False  # the open location did not answer
        self.pages = []  # [{after, next, rows}]: the pages held, in order
        self.dropped_front = []  # the `after` of every page dropped at the front, the last one is the page right before the first held
        self._stack = []  # [(loc, path, key of the row)] of the folders we came in through
        self._want = None  # the key of the row the cursor must go to once it is loaded
        self._finding = 0
        self._busy = False
        self.loading = False  # a replacement read is on its way (or the row to return to is being searched): the rows are not actionable
        self._anchors = []
        self._anchor = None  # the scalar position of the read in flight (see _save_anchor)
        self._infos = {}  # key -> details of the exact recording (the recinfo route)
        self._info_order = []
        self._info_side = None  # the key of the side-panel request in flight
        self._info_open = None  # the key INFO waits for (one intent: pressing it again asks for nothing new)
        self._info_wait = {}  # key -> the callbacks waiting for the one request in flight for it
        self._info_missed = []  # keys whose lookup failed: not asked for again by the side panel, only by an INFO press
        self._gen = 0
        self._searched = set()
        self._restarted = False  # the contradictory end was read again already (once a stay in a folder)
        self._resets = 0  # answers of `reset: true` followed in this stay in a folder (bounded: a server that keeps resetting must not loop)
        self._on_change = on_change
        self._choose = None
        self._choose_dlg = None  # the dialog `_choose` belongs to: only its own result answers it (N-01)
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)
        self.actions = Actions(net_, self._changed, on_unmarked=self._unmarked, on_gone=self._gone, on_marked=self._marked)

    # ------------------------------------------------------------------ plumbing
    def _changed(self):
        if self.actions.state is not None:
            self.state = self.actions.state
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        """Releases what is heavy at once (T-D13): no cycle (the actions' callbacks point back here) is left for the collector."""
        self.closed = True
        a = self.actions
        a.closed = True
        for name in ("_on_change", "_on_marked", "_on_listed", "_on_unmarked", "_on_gone", "_on_requested", "_pending", "_list", "_choices", "_owner", "_retry"):
            setattr(a, name, None)
        a.dialog = a.state = None
        self._gen += 1
        self.pages, self.dropped_front, self._stack, self._anchors = [], [], [], []
        self.locations, self.crumbs = [], []
        self.list.set_entries([])
        self.dialog = self.state = self._choose = self._choose_dlg = self._anchor = self._want = self.want_page = None
        self._infos, self._info_order, self._info_wait, self._info_missed, self._info_open = {}, [], {}, [], None
        self._on_change = None

    def start(self, want=None):
        """Opens the page: the top of the box (the locations, or straight into the only one)."""
        self.state = None
        self.loc, self.path = None, u""
        self._stack, self._anchors = [], []
        self._restarted, self._resets = False, 0
        self._fetch_top(want=want)

    def _params(self, after=None):
        p = {"sort": self.sort, "n": PAGE_SIZE}
        if self.loc:
            p["loc"] = self.loc
            p["path"] = self.path
        if after:
            p["after"] = after
        return p

    def _fetch_top(self, want=None, anchor=None, notify=False):
        """A replacement read of the open folder, everything held is let go. The loading state is there at once (the old rows do nothing);
        `anchor` reads the page the cursor was on (the order is unchanged), `want` searches for its row from the first page."""
        self._gen += 1
        gen = self._gen
        self._busy = True
        self._want, self._finding, self._anchor = _nav(want), 0, anchor
        self._info_open = None
        self._searched = set()  # the continuations the search asked for: one that comes again ends it
        self.loading = True
        if self.actions.state is None:
            self.state = None
        self.pages, self.dropped_front = [], []
        self._rebuild(keep=False)
        if notify:
            self._changed()
        self.net.get(net.to_bytes(self.desc.get("source") or SOURCE), self._params(anchor["after"] if anchor else None), lambda r: self._got_top(gen, r))

    def _fetch_page(self, after, front=False):
        if self._busy:
            return
        self._busy = True
        gen = self._gen
        self.net.get(net.to_bytes(self.desc.get("source") or SOURCE), self._params(after), lambda r: self._got_page(gen, r, after, front))

    def _fail(self, r):
        self.state = states.for_result(r)
        self.offline = False
        self.loading = False
        self._want = None

    def _read(self, data):
        """The rows (folders first) of an answer as entries' data."""
        rows = []
        for f in data.get("folders") or []:
            if isinstance(f, dict) and f.get("name") is not None and f.get("path") is not None:
                rows.append({"kind": "folder", "key": u"f:%s" % _t(f.get("path")), "name": f.get("name"), "path": f.get("path"), "id": f.get("id"), "boundary": f.get("boundary") is True})
        for d in data.get("items") or []:
            if isinstance(d, dict) and d.get("k"):
                rows.append(d)
        return rows

    def _got_top(self, gen, r):
        if gen != self._gen or self.closed:
            return
        self._busy = False
        anchor, self._anchor = self._anchor, None
        if not r.ok and anchor is not None:  # the continuation was not accepted: the row is searched from the first page instead (this spends the one restart)
            self._restarted = True
            self._fetch_top(want=anchor["key"], notify=True)
            return
        if not r.ok:
            self._fail(r)
            self._changed()
            return
        data = r.data
        if anchor is not None and data.get("reset") is True:  # the order changed under the saved chain: this is the folder's first page, the chain is void
            self._resets += 1
            anchor = None
            if self._resets > MAX_RESETS:
                self._want = None
        self.state = None
        self.box = _t(data.get("box"))
        locs = data.get("locations")
        self.pages, self.dropped_front = [], []
        self.loading = bool(self._want) and not anchor
        if isinstance(locs, list) and self.loc is None and not data.get("loc"):  # the list of locations
            self.locations = [l for l in locs if isinstance(l, dict) and l.get("id")]
            self.crumbs, self.total, self.offline = [], len(self.locations), False
        else:
            self.loc = data.get("loc") or self.loc
            self.path = data.get("path") if data.get("path") is not None else self.path
            self.crumbs = [c for c in data.get("crumbs") or [] if isinstance(c, dict)]
            self.total = int(data.get("total") or 0)
            self.offline = data.get("state") == "offline"
            self.pages = [{"after": anchor["after"] if anchor else "", "next": data.get("next") or None, "rows": self._read(data)}]
            if anchor:
                self.dropped_front = list(anchor["chain"])
            self.sort = data.get("sort") if data.get("sort") in [s for s, _ in SORTS] else self.sort
        if self.fall and anchor is None:
            self.fall = False
            if not self.locations and not self.total and not self.offline and not self.pages[0]["rows"] if self.pages else False:  # nothing here: the next visible tab
                if len(self.tabs) > 1:  # (the row may have shrunk to *Aufnahmen* alone while the answer was on its way)
                    self.swap, self.swap_fresh = self.tabs[1], True
        self._rebuild(keep=False)
        if anchor:  # the page was read by its continuation: the row is in it, or its nearest neighbour is
            self._settle(anchor)
        else:
            self._find_wanted()
        self._changed()
        self._side_info()

    def _settle(self, anchor):
        self._want = None
        self.loading = False
        self._rebuild(keep=False)
        index = dict((_entry_key(e.data), i) for i, e in enumerate(self.list.entries))
        for k in [anchor["key"]] + list(anchor["near"]):
            if k in index:
                self.list.cursor = index[k]
                return
        self.list.cursor = max(0, min(anchor["idx"], len(self.list.entries) - 1))

    def _got_page(self, gen, r, after, front):
        if gen != self._gen or self.closed:
            return
        self._busy = False
        if not r.ok and r.code == "invalid_cursor":  # a continuation the server does not know (an old one): never asked for again
            self._refused(after, front)
            return
        if not r.ok:  # the rows held stay; the page is asked for again by the next move
            if self._want:  # a search that cannot go on ends where it is
                self._want, self.loading = None, False
                self._rebuild(keep=False)
            self._changed()
            return
        page = {"after": after, "next": r.data.get("next") or None, "rows": self._read(r.data)}
        cur = self.current()
        key = _entry_key(cur) if cur else None
        if r.data.get("reset") is True:  # the order of the folder changed under the chain: this is its first page, what is held is dropped
            self._reset(page, r.data, self._want or key)
            return
        if not front and not self._want and not page["next"] and self._contradictory_end(page, r.data):
            if self._restart(key):
                return
        if front:
            kept = ([page] + self.pages)[:MAX_PAGES]
        else:
            kept = (self.pages + [page])[-MAX_PAGES:]
        if key and not self._want and cur.get("kind") not in ("empty", "offline", "loading") and not any(_entry_key(d) == key for p in kept for d in p["rows"]):
            self._maybe_more()  # the cursor moved on while it was on its way: keeping this page would evict the selected row
            return
        if front:
            if self.dropped_front and self.dropped_front[-1] == after:
                self.dropped_front.pop()
            self.pages.insert(0, page)
            while len(self.pages) > MAX_PAGES:
                self.pages.pop()  # the end goes: its `next` is kept by the page before it
        else:
            self.pages.append(page)
            while len(self.pages) > MAX_PAGES:
                self.dropped_front.append(self.pages[0]["after"])
                self.pages.pop(0)
        self._rebuild(keep=key)
        self._find_wanted()
        self._changed()
        self._side_info()  # a search that ended on its row: that row's details are asked for now (N-05)

    def _reset(self, page, data, key):
        """`reset: true`: the rows held for this folder are dropped and the walk goes on from the first page the answer is, the cursor row
        is found again by its path. Bounded: after MAX_RESETS answers in one stay the row is given up and the folder is shown from its top."""
        self._resets += 1
        page["after"] = ""
        self.pages, self.dropped_front = [page], []
        self.total = int(data.get("total") or self.total)
        self._searched, self._finding = set(), 0
        if self._resets > MAX_RESETS:
            key = None
        self._want = key
        self.loading = bool(key)
        self._rebuild(keep=False)
        self._find_wanted()
        self._changed()
        self._side_info()

    def _refused(self, after, front):
        """The server refused a continuation (400 `invalid_cursor`): the folder is read again from its top once, the row found by its path;
        a second refusal in the same stay drops that edge's continuation instead of asking again."""
        cur = self.current()
        key = self._want or (_entry_key(cur) if cur and cur.get("kind") not in ("empty", "offline", "loading") else None)
        if self._restart(key):
            return
        if front:
            if self.dropped_front and self.dropped_front[-1] == after:
                self.dropped_front.pop()
        elif self.pages and self.pages[-1]["next"] == after:
            self.pages[-1]["next"] = None
        if self._want:
            self._want, self.loading = None, False
        self._rebuild(keep=None)
        self._changed()

    def _contradictory_end(self, page, data):
        """A forward page that ends the folder where the folder says there is more: nothing at all after a continuation, or fewer rows than
        `total` with nothing dropped at the front. The index was refreshed between the pages and the order moved (N-07)."""
        if not page["rows"]:
            return True
        return not self.dropped_front and sum(len(p["rows"]) for p in self.pages) + len(page["rows"]) < int(data.get("total") or 0)

    def _restart(self, key):
        """Reads the folder again from the top once and finds the row the cursor is on by its path; only once a stay in a folder (bounded)."""
        if self._restarted:
            return False
        self._restarted = True
        self._fetch_top(want=key, notify=True)
        return True

    # ------------------------------------------------------------------ rows
    def _all_rows(self):
        return [d for p in self.pages for d in p["rows"]]

    def _when(self, ts):
        if not ts:
            return u""
        t, n = self.localtime(int(ts)), self.localtime(self.clock())
        text = facts.clock_text(int(ts), self.clock(), self.localtime)
        if t.tm_year != n.tm_year:
            text = u"%02d.%02d.%02d %02d:%02d" % (t.tm_mday, t.tm_mon, t.tm_year % 100, t.tm_hour, t.tm_min)
        return text

    def _state_text(self, d):
        tr = self._tr
        w = int(d.get("w") or 0)
        if w == 2:
            return tr("Seen")
        if w == 1:
            return tr("Resume at %d%%") % int(d.get("p") or 0) if d.get("p") else tr("Continue")
        return tr("Not seen")

    def _title_of(self, d):
        t = _t(d.get("t"))
        g, e = _t(d.get("g")), _t(d.get("e"))
        t = u"%s  %s" % (g, e) if g and e else t
        return (u"\u2022 " + t) if d.get("kind") in ("rec", "video") and int(d.get("w") or 0) == 0 else t  # the dot: not seen yet

    @staticmethod
    def _bar(p, width=12):
        """A progress bar in ASCII (the skin fonts are not known to hold block glyphs): `[#####.......]`."""
        n = max(0, min(width, int(round(width * max(0, min(100, int(p or 0))) / 100.0))))
        return u"[" + u"#" * n + u"." * (width - n) + u"]"

    def _entry(self, d):
        tr = self._tr
        if d.get("kind") == "folder":
            return listdetail.Entry(u"%s /" % _t(d.get("name")), _t(tr("Folder")), side_title=_t(d.get("name")), side_text=u"", data=d)
        parts = [self._when(d.get("ts")), _t(self._state_text(d))]
        if d.get("sz"):
            parts.append(size_text(d["sz"]))
        side = list(parts)
        if int(d.get("w") or 0) == 1 and d.get("p"):
            side.append(u"%s %d%%" % (self._bar(d.get("p")), int(d["p"])))
        if d.get("e") and d.get("kind") != "folder":
            side.insert(0, _t(d.get("e")))
        info = self._infos.get(d.get("k"))
        side += self._facts(info)
        if info and info.get("d"):
            side.append(_t(info["d"])[:600])
        if d.get("kind") == "video":
            parts.insert(0, _t(tr("Video")))
        elif d.get("u"):
            side.append(_t(tr("Not matched to a film or series")))
        return listdetail.Entry(self._title_of(d), u"  ·  ".join(x for x in parts if x), side_title=_t(d.get("t")), side_text=u"\n".join(x for x in side if x), data=d)

    def _facts(self, info):
        """The short facts of the details route (minutes, year, genres, rating) as lines; the route has no channel."""
        if not info:
            return []
        out = []
        for x in ((u"%d min" % int(info["m"])) if info.get("m") else u"", u"%d" % int(info["y"]) if info.get("y") else u"",
                  u", ".join(_t(g) for g in info.get("g") or [] if g), (u"%.1f" % float(info["r"])) if info.get("r") else u""):
            if x:
                out.append(x)
        return out

    def _location_entry(self, l):
        tr = self._tr
        off = l.get("state") == "offline"
        return listdetail.Entry(_t(l.get("name")), _t(tr("Not reachable")) if off else u"", side_title=_t(l.get("name")),
                                side_text=_t(tr("Not reachable")) if off else u"", data={"kind": "location", "key": u"l:%s" % _t(l.get("id")), "id": l.get("id"), "state": l.get("state")})

    def _rebuild(self, keep=None):
        """The entries from the pages held. `keep`: the key of the row the cursor stays on (None: the row it is on now; False: the top)."""
        cur = self.current() if keep is None else None
        key = _entry_key(cur) if cur else (keep or None)
        tr = self._tr
        if self.loading:
            entries = [listdetail.Entry(tr("Loading the folder"), u"", data={"kind": "loading", "key": u"loading"})]
            key = None
        elif self.loc is None and not self.pages:
            entries = [self._location_entry(l) for l in self.locations]
        elif self.offline:
            entries = [listdetail.Entry(tr("Not reachable"), tr("OK Try again | EXIT Back"), data={"kind": "offline", "key": u"offline"})]
        else:
            entries = [self._entry(d) for d in self._all_rows()]
        if not entries:
            entries = [listdetail.Entry(tr("Nothing here"), u"", data={"kind": "empty", "key": u"empty"})]
        self.list.set_entries(entries)
        if key:
            for i, e in enumerate(entries):
                if _entry_key(e.data) == key:
                    self.list.cursor = i
                    break
        self.list.rev += 1

    def _keys(self):
        """The keys of the rows the list would show (the locations, or the rows held)."""
        if self.loc is None and not self.pages:
            return [u"l:%s" % _t(l.get("id")) for l in self.locations]
        return [_entry_key(d) for d in self._all_rows()]

    def _find_wanted(self):
        """The cursor goes to the row it must return to (a sort change, or an anchor that did not hold): the pages after the first are read one
        after the other, only MAX_PAGES are held (each is looked through when it arrives), the search is bounded and a key press cancels it."""
        if not self._want:
            return
        keys = self._keys()
        if self._want in keys:
            i = keys.index(self._want)
            self._want, self.loading = None, False
            self._rebuild(keep=False)
            self.list.cursor = i
            return
        last = self.pages[-1] if self.pages else None
        if last and last["next"] and last["next"] not in self._searched:  # on while the continuations advance (a repeated one ends it); only four pages are held, a key press cancels
            if not self._busy:
                self._searched.add(last["next"])
                self._finding += 1
                self._fetch_page(last["next"])
        elif not self._busy:  # the end and no row: it is gone, the folder is shown from its top (not from the end the search left it at)
            self._want, self.loading = None, False
            if self._finding and not self._restarted:
                self._restarted = True
                self._fetch_top(notify=True)
                return
            self._rebuild(keep=False)

    def _cancel_search(self):
        """The person takes over: whatever was read so far is what they see, from the top; the answer on its way is dropped."""
        self._gen += 1
        self._busy = False
        self._want, self.loading = None, False
        self._rebuild(keep=False)
        self._changed()
        self._side_info()  # the row the person stands on now may have no details yet

    def _maybe_more(self):
        """The cursor nears the end (or the start) of what is held: the page after (before) is asked for."""
        if self.loc is None and not self.pages or self.state is not None or self._busy:
            return
        n, i = len(self.list.entries), self.list.cursor
        if self.pages and i >= n - MORE_AT and self.pages[-1]["next"]:
            self._fetch_page(self.pages[-1]["next"])
        elif self.dropped_front and i < MORE_AT:
            self._fetch_page(self.dropped_front[-1], front=True)

    # ------------------------------------------------------------------ what the screen shows
    def current(self):
        e = self.list.current()
        return e.data if e is not None else None

    def at_top(self):
        """UP goes on to the header row from the tab row (or from the first row when there are no tabs)."""
        return self.on_tabs or (len(self.tabs) <= 1 and not self.dropped_front and self.list.cursor == 0)

    def can_go_up(self):
        """EXIT goes one level up (the screen asks before it closes): a folder below the top, or the top of one of several locations."""
        return self.actions.state is not None or self.loc is not None and (bool(self.path) or len(self.locations) > 1 or bool(self._stack))  # a restored visit has its parents in the stack, not in `locations`

    def heading(self, translate=None):
        parts = [texts.text("tv.page.recordings", translate)]
        if self.box:
            parts.append(self.box)
        parts += [_t(c.get("name")) for c in self.crumbs if c.get("name")]
        return u"  ›  ".join(_u(p) for p in parts)

    def tab_rows(self, translate=None):
        """([(name,) per tab], the chosen tab): the Library's tabs from the descriptor, this screen is *recordings*."""
        if len(self.tabs) < 2:
            return [], 0
        cur = self.tabs.index("recordings") if "recordings" in self.tabs else 0
        return [(texts.text("tv.tab." + t, translate),) for t in self.tabs], cur

    def _tab_key(self, action):
        """The tab row's keys; True when the key was taken."""
        if len(self.tabs) < 2:
            return False
        cur = self.tabs.index("recordings") if "recordings" in self.tabs else 0
        if self.on_tabs:
            if action in ("left", "right"):
                i = cur + (1 if action == "right" else -1)
                if 0 <= i < len(self.tabs):
                    self.swap = self.tabs[i]
                    navigation.LIBRARY["tab"] = self.swap
                self._changed()
                return True
            if action in ("down", "ok"):
                self.on_tabs = False
                self._changed()
                return True
            return action in ("up", "info", "yellow", "green", "blue", "menu", "play", "prevPage", "nextPage", "chPrev", "chNext")  # nothing else acts from the tab row
        if action in ("left", "right") and self.state is not None or action == "up" and (self.state is not None or self.at_first_row()):
            self.on_tabs = True
            self._changed()
            return True
        return False

    def at_first_row(self):
        return not self.dropped_front and self.list.cursor == 0

    def rows(self, translate=None):
        return self.list.rows()

    def side(self, translate=None):
        return self.list.side()

    def sort_label(self, translate=None):
        tr = translate or self._tr
        return _u(tr(dict(SORTS)[self.sort]))

    def status_line(self, translate=None):
        tr = translate or self._tr
        if self.loc is None and not self.pages:
            return u""
        n = self.total
        line = _u(tr("1 entry")) if n == 1 else _u(tr("%d entries")) % n
        return u"%s  ·  %s" % (line, self.sort_label(tr))

    def colour_labels(self, translate=None):
        tr = translate or self._tr
        labels = {"red": u"", "green": u"", "yellow": u"", "blue": u"", "hint": u""}
        if self.state is not None:
            if self.actions.state is not None:
                labels["green"], labels["hint"] = (tr("Try again"), tr("OK Try again | EXIT Back")) if self.actions.will_retry() else (tr("Close"), tr("OK Close | EXIT Back"))
            else:
                labels["hint"] = tr("OK Try again | EXIT Back") if self.state.retry else tr("EXIT Back")
            return labels
        d = self.current()
        labels["yellow"] = tr("Sort")
        labels["blue"] = tr("Actions")
        labels["hint"] = tr("OK Open | EXIT Back")
        if self._is_rec(d):
            labels["green"] = tr("Seen / not seen")
            labels["hint"] = tr("OK Play | EXIT Back")
        elif d is not None and d.get("kind") == "offline":
            labels["hint"] = tr("OK Try again | EXIT Back")
        return labels

    def set_tabs(self, tabs):
        """The row changed on the server while this screen is open (F2). *Aufnahmen* hidden: the first visible tab is swapped to."""
        tabs = list(tabs or [])
        if not tabs or tabs == self.tabs or self.closed:
            return
        self.tabs = tabs
        self.fall = self.fall and len(tabs) > 1
        if self.swap and self.swap not in tabs:  # a swap asked for under the old row
            self.swap, self.swap_fresh = None, False
        if "recordings" not in tabs:
            self.swap = tabs[0]
        self.on_tabs = self.on_tabs and len(tabs) > 1
        self._changed()

    def tick(self):
        pass

    def _covers(self):
        """The addresses the focused row can show, in the order of L1 (D7): the recording's own cover file, then the poster of its film or
        series entry. A foreign address is none."""
        if self.state is not None:
            return []
        d = self.current()
        out = []
        for field in ("i", "po"):
            i = d.get(field) if d else None
            if i and i.startswith(u"/api/v1/library/image?") and i not in out:
                out.append(i)
        return out

    def cover_ref(self):
        c = self._covers()
        return c[0] if c else None

    def cover_alts(self, failed):
        """R2 (L-01): what to try when the picture `failed` did not come (the own cover file is broken or gone): the poster, then the
        placeholder (the screen's own)."""
        c = self._covers()
        return c[c.index(failed) + 1:] if failed in c else []

    def cover_fallback(self):
        """L1: a recording without a picture (or whose picture did not come) shows the designed placeholder; a folder and a state show none."""
        return self.state is None and not self.closed and self._is_rec(self.current()) and self.cover_ref() is None

    @staticmethod
    def _is_rec(d):
        return d is not None and d.get("kind") in ("rec", "video") and bool(d.get("k"))

    @staticmethod
    def _allows(d, action):
        return d is not None and action in (d.get("a") or ())

    # ------------------------------------------------------------------ keys
    def key(self, action):
        if self.closed or self.swap:  # a swap is on its way: held keys are dropped, nothing is replayed on the new screen
            return
        if self._tab_key(action):
            return
        if self.state is not None:
            if action in ("ok", "green") and self.actions.state is not None:
                self.actions.retry()
                self.state = None
                self._changed()
            elif action == "back" and self.actions.state is not None:
                self.actions.dismiss()
                self.state = None
                self._changed()
            elif action == "back" and self._stack:  # a folder that could not be read: EXIT goes back to where we came from
                self.state = None
                self._up()
            elif action == "ok" and self.state.retry:
                self.start() if self.loc is None else self._fetch_top(notify=True)
            elif action == "help":
                self._help()
            return
        if self.loading:  # the old rows are gone: only EXIT (and the tabs, above) work; a key that moves takes the search over
            if action == "back":
                self._up()
            elif action in ("up", "down", "prevPage", "nextPage", "chPrev", "chNext") and self._want and self.pages:
                self._cancel_search()
            elif action == "help":
                self._help()
            return
        d = self.current()
        before = d.get("k") if d else None
        if action == "back":
            self._up()
            return
        if action == "up":
            self.list.move(-1)
        elif action == "down":
            self.list.move(1)
        elif action in ("prevPage", "chPrev"):
            self.list.page_move(-1)
        elif action in ("nextPage", "chNext"):
            self.list.page_move(1)
        elif action == "ok" and d is not None:
            self._ok(d)
            return
        elif action == "play" and self._allows(d, "play"):
            self.actions.play(d["k"])
            return
        elif action == "green" and self._allows(d, "seen"):
            self.actions.box_seen([d["k"]], int(d.get("w") or 0) != 2)
            return
        elif action == "yellow":
            self._sort_menu()
            return
        elif action in ("menu", "blue"):
            self._menu(d)
            return
        elif action == "info":
            self._info(d)
            return
        elif action == "help":
            self._help()
            return
        now = self.current()
        if (now.get("k") if now else None) != before:
            self._info_open = None  # an INFO intent belongs to the selection it was pressed on (a key that keeps the row keeps it)
        self._maybe_more()
        self._changed()
        self._side_info()

    def _ok(self, d):
        kind = d.get("kind")
        if kind in ("empty", "loading"):
            return
        if kind == "offline":
            self._fetch_top(notify=True)
            return
        if kind == "location":
            self._enter(d["id"], u"", d["key"])
        elif kind == "folder" and d.get("boundary"):  # listed, but its recordings are not reachable through the route: say why instead
            self.dialog = dialog.Dialog.message(_t(self._tr("Folder")), [_t(self._tr(BOUNDARY_TEXT))])
            self._changed()
        elif kind == "folder":
            self._enter(self.loc, d["path"], d["key"])
        elif self._allows(d, "play"):
            self.actions.play(d["k"])

    def _save_anchor(self):
        """Where the cursor is, as scalars: the continuation of the page it is on, the continuations before it, its key and the keys next to it."""
        i, n = self.list.cursor, 0
        for j, pg in enumerate(self.pages):
            if i < n + len(pg["rows"]):
                keys = [_entry_key(d) for p in self.pages for d in p["rows"]]
                near = []
                for step in range(1, NEAR + 1):
                    near += [keys[x] for x in (i - step, i + step) if 0 <= x < len(keys)]
                return {"after": pg["after"], "chain": list(self.dropped_front) + [q["after"] for q in self.pages[:j]], "key": keys[i], "near": near, "idx": i - n}
            n += len(pg["rows"])
        return None

    def _enter(self, loc, path, key):
        self._stack.append((self.loc, self.path, key))  # three scalars, the shape pages/visit.py keeps across a swap
        self._anchors.append(self._save_anchor())  # parallel to the stack; one that is missing (a restored visit) is a search by key
        self.loc, self.path = loc, path
        self.offline = False
        self._restarted, self._resets = False, 0
        self._fetch_top(notify=True)

    def _up(self):
        """EXIT: a level up, the row we came through is under the cursor again; nothing to go up to: the screen closes (`can_go_up` told it)."""
        if not self._stack:
            return
        loc, path, key = self._stack.pop()
        anchor = self._anchors.pop() if self._anchors else None  # the slots are in step with the stack: one per frame
        self.loc, self.path = loc, path
        self.offline = False
        self._restarted, self._resets = False, 0
        self._fetch_top(want=key, anchor=anchor, notify=True)

    def _sort_menu(self):
        self._info_open = None
        self._choose = ("sort", None, [s for s, _ in SORTS])
        self.dialog = self._choose_dlg = dialog.Dialog.choice(self._tr("Sort"), [l for _, l in SORTS])
        self.dialog.cursor = [s for s, _ in SORTS].index(self.sort)
        self._changed()

    def _menu(self, d):
        ids = []
        if self._is_rec(d):
            if self._allows(d, "play"):
                ids.append("continue" if int(d.get("w") or 0) == 1 else "play")
                if int(d.get("w") or 0) == 1:
                    ids.append("restart")
            if self._allows(d, "seen"):
                ids.append("unseen" if int(d.get("w") or 0) == 2 else "seen")
            if self._allows(d, "trash"):
                ids.append("trash")
        ids.append("sort")
        ids.append("search")  # Search is no tab (D3): it opens from here, the Library's search page with the keyboard up
        if navigation.FLAGS["discover"]:
            ids.append("discover")  # Discovery and requests (B-6): a page of their own, EXIT comes back here
        self._info_open = None
        self._choose = ("menu", d, ids)
        labels = [dict(LABELS, sort="Sort", search="Search", discover="Discover")[i] for i in ids]
        self.dialog = self._choose_dlg = dialog.Dialog.choice((_t(d.get("t")) if self._is_rec(d) else self.heading()), labels)
        self._changed()

    def dialog_done(self, result):
        if self._choose is None or (self.delivering is not None and self.delivering is not self._choose_dlg):
            self.actions.dialog_done(result)  # not this menu's result: the preview of an action (which checks whose result it is) or a message
            return
        choose, self._choose, self._choose_dlg = self._choose, None, None
        if result is None or result[0] != dialog.OK or result[1] is None:
            return
        if choose[0] == "sort":
            self._set_sort(choose[2][result[1]])
            return
        _, d, ids = choose
        what = ids[result[1]]
        if what in ("play", "continue"):
            self.actions.play(d["k"])
        elif what == "restart":
            self.actions.play(d["k"], 0)
        elif what == "seen":
            self.actions.box_seen([d["k"]], True)
        elif what == "unseen":
            self.actions.box_seen([d["k"]], False)
        elif what == "trash":
            self.actions.trash([d["k"]])
        elif what == "sort":
            self._sort_menu()
        elif what == "discover":
            self.want_page = navigation.page("discover")
            self._changed()
        elif what == "search":
            self.want_page, self._page_search = self.desc, True
            self._changed()

    want_page = None  # the page the person chose in the menu; the screen opens it over this one

    _page_search = False

    def take_page(self):
        p, self.want_page = self.want_page, None
        return p

    def take_page_search(self):
        """True once when the page taken last is to open on its search (the keyboard comes up at once)."""
        s, self._page_search = self._page_search, False
        return s

    def _set_sort(self, sort):
        if sort == self.sort:
            return
        cur = self.current()
        key = _entry_key(cur) if cur and cur.get("kind") not in ("empty", "offline") else None
        self.sort = sort
        if self.loc is None and not self.pages:  # the list of locations has no order of its own
            self._changed()
            return
        self._fetch_top(want=key, notify=True)  # a changed key can move a row: the page is read again and the row is found by its path

    def _ask_info(self, key, done):
        """The details of the exact recording (`recinfo`); `done(info)` gets {} when the backend does not know the file. One request per key
        is in flight at a time, whoever asks shares it; only an answer is kept, a miss is not (N-06)."""
        if key in self._info_wait:
            self._info_wait[key].append(done)
            return
        self._info_wait[key] = [done]

        def got(r):
            waiting = self._info_wait.pop(key, [])
            if self.closed:
                return
            info = r.data if r.ok and isinstance(r.data, dict) else {}
            if r.ok and info:
                self._infos[key] = info
                self._info_order.append(key)
                while len(self._info_order) > INFO_KEPT:
                    self._infos.pop(self._info_order.pop(0), None)
            else:
                if key not in self._info_missed:
                    self._info_missed.append(key)
                del self._info_missed[:-INFO_KEPT]
            for w in waiting:
                w(info)
        self.net.get(net.to_bytes(INFO), [("k", key)], got)

    def _side_info(self):
        """The row under the cursor gets its details for the side panel: one request at a time, the next one for wherever the cursor is then."""
        d = self.current()
        if self.closed or self.loading or self.state is not None or not self._is_rec(d) or d["k"] in self._infos or self._info_side or d["k"] in self._info_missed:
            return
        key = self._info_side = d["k"]

        def done(info):
            self._info_side = None
            if info:
                self._rebuild()
            self._changed()
            self._side_info()
        self._ask_info(key, done)

    def _info(self, d):
        if not self._is_rec(d):
            return
        key = d["k"]
        self._info_open = key  # the one INFO intent: whoever asked last, for the row under the cursor
        if key in self._infos:
            self._info_open = None
            self._show_info(d, self._infos[key])
            return
        if key in self._info_missed:
            self._info_missed.remove(key)  # an INFO press asks again

        def done(info):
            cur = self.current()
            if self._info_open != key:
                return  # taken: by another INFO, a dialog that opened meanwhile or a move
            self._info_open = None
            if not self.closed and self.state is None and cur is not None and cur.get("k") == key and self.dialog is None and self.actions.dialog is None:
                self._show_info(cur, info)
        self._ask_info(key, done)

    def _show_info(self, d, info):
        lines = [_t(d.get("t"))]
        if d.get("e"):
            lines.append(_t(d.get("e")))
        for x in (self._when(d.get("ts")), _t(self._state_text(d)), size_text(d.get("sz")) if d.get("sz") else u""):
            if x:
                lines.append(x)
        lines += self._facts(info)
        if info.get("d"):
            lines.append(_t(info["d"]))
        if d.get("u"):
            lines.append(_t(self._tr("Not matched to a film or series")))
        lines.append(u" › ".join(_t(c.get("name")) for c in self.crumbs if c.get("name")))
        self.dialog = dialog.Dialog.message(self._tr("Details"), [l for l in lines if l])
        self._changed()

    # ------------------------------------------------------------------ what the actions report
    def _hit(self, keys_):
        keys_ = set(keys_ if isinstance(keys_, (list, tuple, set)) else [keys_])
        return [d for d in self._all_rows() if d.get("k") in keys_]

    def _marked(self, key):
        for d in self._hit(key):
            d["w"] = 2
            d.pop("p", None)
        self._rebuild()

    def _unmarked(self, keys_):
        for d in self._hit(keys_):
            d["w"] = 0
            d.pop("p", None)
        self._rebuild()

    def _gone(self, keys_):
        """A recording left (trash): the cursor takes the nearest row that remains."""
        gone = set(d["k"] for d in self._hit(keys_))
        i = self.list.cursor
        for p in self.pages:
            p["rows"] = [d for d in p["rows"] if d.get("k") not in gone]
        self.total = max(0, self.total - len(gone))
        self._rebuild(keep=False)
        self.list.cursor = min(i, max(0, len(self.list.entries) - 1))
        self._maybe_more()

    def _help(self):
        self._info_open = None
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d or self.actions.take_dialog()

# -*- coding: utf-8 -*-
# The series page: the seasons as tiles (the first is *All*: every episode of the series, a page at a time), the filter bar
# (source and state) above the episode list, the episode's text right of it. PREVIOUS /
# NEXT (and LEFT / RIGHT) switch the season, which asks the backend for that
# season's episodes (`tv/title/{key}?season=N`); OK and PLAY play the episode,
# green marks it as seen after a preview. The screen reads the models and
# calls key(action).
from __future__ import print_function

from ._imp import common, detail as detailblock, dialog, filterbar, keys, listdetail, states, texts
from .actions import Actions

PAGE_ROWS = 10  # episodes a screen shows


def _facts(ep):
    """The one line under the episode's title: number, rating, air date, minutes, progress. Numbers only."""
    bits = [ep.get("n", "")]
    if ep.get("r"):
        bits.append(u"* %.1f" % float(ep["r"]))
    if ep.get("a"):
        bits.append(ep["a"])
    if ep.get("m"):
        bits.append("%d min" % ep["m"])
    if int(ep.get("w") or 0) == 1 and ep.get("p"):
        bits.append("%d%%" % ep["p"])
    return "  |  ".join(b for b in bits if b)


def _entry(ep):
    """An episode as a listdetail entry; `data` keeps what the filter bar, the row's second line and the actions need."""
    w = int(ep.get("w") or 0)
    return listdetail.Entry(u"%s  %s" % (ep.get("n", ""), ep.get("t", "")), "", ep.get("t", ""), ep.get("d") or "",
                            {"k": ep.get("k"), "w": w, "p": ep.get("p") or 0, "s": ep.get("src", ""), "n": ep.get("n", ""), "i": ep.get("i"), "facts": _facts(ep)})


STATE_OF = {"unwatched": "unseen", "started": "started", "watched": "watched"}  # the filter's words -> the backend's, for the All list


class SeriesPage(object):
    keys_page = "series"
    ALL_PAGE_AHEAD = 6  # the next page of the All list is asked when the cursor is this close to the end

    def __init__(self, net_, model, on_change=None, translate=None):
        self.net = net_
        self._tr = translate or (lambda x: x)
        self.detail = model  # a detail.Detail of the series (its `se`, `sn`, `ep`)
        self.list = listdetail.ListDetail(page=PAGE_ROWS)
        self.filters = filterbar.FilterBar()
        self.state = None
        self.menu = None
        self.dialog = None
        self.close_me = False
        self.closed = False
        self._on_change = on_change
        self._gen = 0  # grows with every season change: late answers are ignored
        self.loading = False
        self.all_mode = False  # the first tile: every episode of the series
        self.all_next = None  # the cursor of the next page of the All list
        self.season_next = self.detail.data.get("next") or None  # the cursor of the next page of the chosen season (a box's recordings can be many)
        self.actions = Actions(net_, self._changed, self._marked, on_requested=self._requested)
        self.request_seasons = []  # [{"n", "s"}] from the request manager; empty when it is off or cannot be reached
        self._fill()

    # --- life ---
    def start(self):
        """Asks once which seasons the request manager has and in which state (nothing is shown when it is off)."""
        key = self.detail.key
        if key:
            self.net.season_requests(key, self._got_request)

    def _got_request(self, r):
        if self.closed or not r.ok or not r.data.get("can"):
            return
        self.request_seasons = [{"n": int(x.get("n") or 0), "s": x.get("s") or "none"} for x in (r.data.get("se") or []) if x.get("n")]

    def _requested(self, n):
        for x in self.request_seasons:
            if x["n"] == n:
                x["s"] = "pending"

    REQUEST_STATES = {"available": "Available", "partial": "Available", "pending": "Already requested", "processing": "Already requested"}

    def _free_seasons(self):
        return [x for x in self.request_seasons if x["s"] in ("none", "declined")]

    def _open_request_menu(self):
        tr = self._tr
        entries = []
        for x in self.request_seasons:
            word = self.REQUEST_STATES.get(x["s"])
            label = u"%s %d" % (tr("Season"), x["n"])
            entries.append(("req%d" % x["n"], u"%s  -  %s" % (label, tr(word)) if word else label))
        self.menu = common.ContextMenu(entries)
        self.menu.request = True
        self.menu.title = "Request a missing season"
        free = self._free_seasons()
        if free:
            self.menu.cursor = [e[0] for e in entries].index("req%d" % free[0]["n"])
        self._changed()

    def tick(self):
        pass

    def close(self):
        self.closed = True
        self._gen += 1
        self.actions.closed = True
        self.list.set_entries([])

    def _changed(self):
        self.state = self.actions.state if self.actions.state is not None else self.state
        if self._on_change is not None and not self.closed:
            self._on_change()

    def _names(self):
        """Source letter -> the name of the place (the series' own sources name them)."""
        return dict((x.get("s"), x.get("name")) for x in (self.detail.data.get("src") or []) if x.get("s"))

    def _fill(self):
        eps = self.detail.episode_list()
        kept = self.filters.active[filterbar.STATE] if getattr(self, "filters", None) is not None else filterbar.ALL
        self.filters = filterbar.FilterBar()
        self.filters.names = self._names()
        self.filters.learn([{"s": e.get("src", "")} for e in eps])
        self.filters.active[filterbar.STATE] = kept  # the state filter stays when another season opens (the label says it)
        self.list.filter = None
        self.list.set_entries([_entry(e) for e in eps])
        if self.filters.is_active():
            self.list.set_filter(self.filters.predicate())
        if not self._to_episode(getattr(self.detail, "focus", "")):
            self._to_next_unseen()

    def _to_episode(self, code):
        """The cursor on the episode with this code ("S5E17") when the page was opened for one; False when it is not in the list."""
        if not code:
            return False
        for i, e in enumerate(self.list.entries):
            if e.data.get("n") == code:
                self.list.cursor = i
                return True
        return False

    def _to_next_unseen(self):
        """The cursor starts on the next episode not seen to the end (the first one when all are)."""
        for i, e in enumerate(self.list.entries):
            if e.data.get("w") != 2:
                self.list.cursor = i
                return

    # --- seasons: the tile *All*, then the seasons ---
    def seasons(self):
        return self.detail.seasons()

    def season_index(self):
        n = self.detail.season()
        for i, s in enumerate(self.seasons()):
            if s.get("n") == n:
                return i
        return 0

    def tile_index(self):
        """The chosen tile: 0 is *All*, then the seasons."""
        return 0 if self.all_mode else self.season_index() + 1

    TILE_WINDOW = 10  # tiles shown at once

    def season_tiles(self, translate=None):
        """([(title, sub)], cursor): the tiles of the strip, a window around the chosen one. The first is *All*; a season says how
        many of its episodes are seen. `<` and `>` on the first / last tile: more that way."""
        tr = translate or (lambda s: s)
        ss = self.seasons()

        def eps(c):
            return tr("1 episode") if c == 1 else tr("%d episodes") % c
        tiles = [(tr("All"), eps(sum(int(x.get("c") or 0) for x in ss)) if ss else u"")]
        for x in ss:
            n = x.get("n")
            c = int(x.get("c") or 0)
            v = int(x.get("v") or 0)
            w = int(x.get("w") or 0)
            if c and w == 2:
                sub = tr("%d watched") % c
            elif c and v:
                sub = tr("%d of %d watched") % (v, c)
            elif c:
                sub = eps(c)
            else:
                sub = u"  \u2022" if w == 1 else u""
            if n:
                name = u"%s %s" % (tr("Season"), n)
            else:  # season 0: what a server calls its extras, and what this box's recordings of a series are filed under
                name = tr("Recordings") if self._box() else tr("Specials")
            tiles.append((name, sub))
        cur = self.tile_index()
        lo = max(0, cur - 4)
        hi = min(len(tiles), lo + self.TILE_WINDOW)
        lo = max(0, hi - self.TILE_WINDOW)
        rows = []
        for i in range(lo, hi):
            title, sub = tiles[i]
            if i == lo and lo > 0:
                title = u"< " + title
            if i == hi - 1 and hi < len(tiles):
                title = title + u" >"
            rows.append((title, sub))
        return rows, cur - lo

    def set_tile(self, t):
        """Choose a tile (0 = All)."""
        if t < 0 or t > len(self.seasons()) or t == self.tile_index() or self.loading:
            return
        if t == 0:
            self.set_all()
        else:
            self.set_season(t - 1)

    def set_season(self, i):
        ss = self.seasons()
        if i < 0 or i >= len(ss) or (i == self.season_index() and not self.all_mode) or self.loading:
            return
        n = ss[i].get("n")
        self._gen += 1
        gen = self._gen
        self.loading = True
        self.all_mode = False
        self.net.title(self.detail.key, lambda r: self._got_season(gen, r), season=n)
        self._changed()

    def _got_season(self, gen, r):
        if gen != self._gen or self.closed:
            return
        self.loading = False
        if not r.ok:
            self.state = states.for_result(r)
        else:
            self.detail.data.update({"ep": r.data.get("ep") or [], "sn": r.data.get("sn"), "se": r.data.get("se") or self.detail.data.get("se")})
            self.season_next = r.data.get("next") or None
            self._fill()
        self._changed()

    # --- the All list: every episode, the state filter asked of the backend, a page at a time ---
    def set_all(self, state=None):
        if self.loading:
            return
        if state is not None:
            self.filters.active[filterbar.STATE] = state
        self.all_mode = True
        self._load_all(None)

    def _all_extra(self, after):
        extra = []
        st = STATE_OF.get(self.filters.active[filterbar.STATE])
        if st:
            extra.append(("state", st))
        if after:
            extra.append(("after", after))
        return extra

    def _load_all(self, after):
        self._gen += 1
        gen = self._gen
        self.loading = True
        self.net.title(self.detail.key, lambda r: self._got_all(gen, r, after), season="all", extra=self._all_extra(after))
        self._changed()

    def _got_all(self, gen, r, after):
        if gen != self._gen or self.closed:
            return
        self.loading = False
        if not r.ok:
            self.state = states.for_result(r)
            self.all_mode = False
        else:
            entries = [_entry(e) for e in (r.data.get("ep") or [])]
            self.all_next = r.data.get("next") or None
            if after:
                self.list.add(entries)
            else:
                self.list.filter = None
                self.list.set_entries(entries)
                self.filters.names = self._names()
                self.filters.learn([{"s": e.data.get("s", "")} for e in entries])
                if self.filters.active[filterbar.STATE] == filterbar.ALL:
                    self._to_next_unseen()
        self._changed()

    def _more(self):
        """Near the end of the All list (or of a long season): ask for the next page."""
        if self.loading or self.list.cursor < len(self.list.entries) - self.ALL_PAGE_AHEAD:
            return
        if self.all_mode and self.all_next:
            self._load_all(self.all_next)
        elif not self.all_mode and self.season_next:
            self._load_season_more()

    def _load_season_more(self):
        after, self.season_next = self.season_next, None
        self._gen += 1
        gen = self._gen
        self.loading = True
        self.net.title(self.detail.key, lambda r: self._got_season_more(gen, r), season=self.detail.season(), extra=[("after", after)])

    def _got_season_more(self, gen, r):
        if gen != self._gen or self.closed:
            return
        self.loading = False
        if r.ok:
            self.season_next = r.data.get("next") or None
            more = r.data.get("ep") or []
            self.detail.data["ep"] = list(self.detail.data.get("ep") or []) + more
            self.filters.learn([{"s": e.get("src", "")} for e in more])
            self.list.add([_entry(e) for e in more])
        self._changed()

    # --- what the screen shows ---
    def still_ref(self):
        """The still picture of the episode under the cursor (None: none, or a state is shown)."""
        e = self.list.current()
        return e.data.get("i") if e is not None and self.state is None and self.menu is None else None

    def facts(self):
        e = self.list.current()
        return e.data.get("facts", "") if e is not None else ""

    def title(self):
        return self.detail.title()

    def header(self, translate=None):
        """The page heading: series title, the chosen season (or All) and, when the episode has a named source, where it lies."""
        tr = translate or self._tr
        if self.all_mode:
            part = tr("All")
        else:
            n = self.detail.season()
            part = u"%s %s" % (tr("Season"), n) if n else (tr("Recordings") if self._box() else tr("Specials"))
        e = self.list.current()
        place = self._names().get(e.data.get("s") or "", "") if e is not None else ""
        return u"  \u00b7  ".join(x for x in (self.title(), part, place) if x)

    def rows(self, translate=None):
        """[(title, second line)]: the second line says where the episode lies and whether it is seen."""
        tr = translate or self._tr
        names = self._names()
        out = []
        for e in self.list.entries:
            d = e.data
            place = names.get(d.get("s") or "", "") if len(names) > 1 else ""
            w = d.get("w")
            state = tr("Watched") if w == 2 else ("%d%%" % d["p"] if w == 1 and d.get("p") else u"")
            out.append((e.title, u"  \u00b7  ".join(x for x in (place, state) if x)))
        return out

    def chips_line(self, translate=None):
        if self.all_mode:
            return u""  # only the pages loaded so far are known: counts would mislead, the backend filters the whole series
        return self.filters.line([e.data for e in self.list.all], translate)

    def status_line(self, translate=None):
        n = len(self.list)
        if not n:
            return ""
        more = "+" if (self.all_next if self.all_mode else self.season_next) else ""
        return "%d / %d%s" % (self.list.cursor + 1, n, more)

    def _box(self):
        return common.is_box_key(self.detail.key)

    def colour_labels(self, translate=None):
        if self.menu is not None:
            return common.menu_open_labels(translate)
        e = self.list.current()
        labels = common.colour_labels("series", translate, green=("Mark as seen" if e is not None and e.data.get("w") != 2 and not self._box() else ""))
        tr = translate or (lambda s: s)
        # yellow shows what is chosen now (Filter: Unwatched); the source is in BLUE (*More*), there is no red shortcut
        labels["yellow"] = "%s: %s" % (tr("Filter"), self.filters.label(filterbar.STATE, self.filters.active[filterbar.STATE], tr))
        return labels

    def empty_text(self, translate=None):
        tr = translate or (lambda s: s)
        if not self.list.all and not self.loading:
            return tr("No episodes")
        return tr("No description") if self.list.current() is not None else ""

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.menu is not None:
            return self._menu_key(action)
        if self.state is not None:
            if action in ("ok", "green", "back"):
                self.state = None
                self.actions.state = None
                self._changed()
            elif action == "help":
                self._help()
            return
        L = self.list
        if action == "up":
            L.move(-1)
        elif action == "down":
            L.move(1)
            self._more()
        elif action in ("prevPage", "chPrev"):
            L.page_move(-1)
        elif action in ("nextPage", "chNext"):
            L.page_move(1)
            self._more()
        elif action in ("prevSeason", "left"):
            self.set_tile(self.tile_index() - 1)
            return
        elif action in ("nextSeason", "right"):
            self.set_tile(self.tile_index() + 1)
            return
        elif action == "yellow":
            self._pick(filterbar.STATE)
            return
        elif action in ("ok", "play"):
            self.play()
            return
        elif action == "green":
            self.mark_seen()
            return
        elif action in ("menu", "blue"):
            self._open_menu()
            return
        elif action == "help":
            self._help()
            return
        elif action == "info":
            self._full_text()
            return
        elif action == "back":
            self.close_me = True
            self._changed()
            return
        else:
            return
        self._changed()

    def _pick(self, group):
        """Red / yellow: the choices of that group with their counts, the one in use marked (as in the Mediathek)."""
        tr = self._tr
        counts = self.filters.counts([e.data for e in self.list.all])[group]
        entries = []
        for chip in self.filters.groups[group]:
            mark = "* " if chip == self.filters.active[group] else "   "
            n = u"" if self.all_mode else "  (%d)" % counts.get(chip, 0)  # in the All list the counts would only be those loaded so far
            entries.append((chip, u"%s%s%s" % (mark, self.filters.label(group, chip, tr), n)))
        self.menu = common.ContextMenu(entries)
        self.menu.group = group
        self.menu.title = "Source" if group == filterbar.SOURCE else "Filter"
        ids = [x[0] for x in entries]
        self.menu.cursor = ids.index(self.filters.active[group]) if self.filters.active[group] in ids else 0
        self._changed()

    def _open_menu(self):
        e = self.list.current()
        entries = []
        if e is not None:
            entries.append(("play", "Play"))
            if e.data.get("w") != 2 and not self._box():
                entries.append(("seen", "Mark as seen"))
        entries.append(("unwatched", "All unwatched episodes"))
        if not self._box():  # this box's recordings are not marked as seen from the TV
            if not self.all_mode and self.seasons() and any(int(x.get("w") or 0) != 2 for x in self.seasons() if x.get("n") == self.detail.season()):
                entries.append(("season_seen", "Mark the season as seen"))
            if any(int(x.get("w") or 0) != 2 for x in self.seasons()):
                entries.append(("series_seen", "Mark the series as seen"))
        if len(self.filters.groups[filterbar.SOURCE]) > 2:  # the source is chosen here (BLUE is *More*; there is no red shortcut)
            tr = self._tr
            entries.append(("src", u"%s: %s" % (tr("Source"), self.filters.label(filterbar.SOURCE, self.filters.active[filterbar.SOURCE], tr))))
        if self.request_seasons:  # the request manager is set up, the profile may ask and the series has seasons
            entries.append(("request", "Request a missing season"))
        entries.append(("keys", "The keys of this page"))
        entries.append(common.PHONE_ENTRY)
        entries.append(common.SETTINGS_ENTRY)
        self.menu = common.grouped(entries, [("watched", "Mark more as seen ...", ("season_seen", "series_seen")), common.TAIL_GROUP])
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
            if getattr(m, "request", False):  # a season to ask for; one that is there or asked for already only says so
                n = int(choice[3:]) if choice and choice.startswith("req") else 0
                if any(x["n"] == n for x in self._free_seasons()):
                    self.actions.request_season(self.detail.key, n, self.title())
                else:
                    self.menu = m
                    self._changed()
                return
            group = getattr(m, "group", None)
            if group is not None:  # a choice of the source or the filter
                self.filters.active[group] = choice
                if self.all_mode and group == filterbar.STATE:
                    self._load_all(None)  # the backend filters the whole series
                    return
                self.list.set_filter(self.filters.predicate() if self.filters.is_active() else None)
                self._changed()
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
                self._pick(filterbar.SOURCE)
                return
            if choice == "request":
                self._open_request_menu()
                return
            if choice == "unwatched":
                self.set_all(filterbar.STATES[1][0])  # the *Unwatched* chip
                return
            if choice == "season_seen":
                n = self.detail.season()
                for x in self.seasons():
                    if x.get("n") == n and x.get("k"):
                        self.actions.mark_seen(x["k"])
                return
            if choice == "series_seen":
                self.actions.mark_seen(self.detail.key)
                return
            {"play": self.play, "seen": self.mark_seen, "keys": self._help}.get(choice, lambda: None)()
            return
        self._changed()

    want_settings = False

    def take_settings(self):
        w, self.want_settings = self.want_settings, False
        return w

    def _full_text(self):
        """INFO: the whole description of the episode the cursor is on, in a dialog (the side panel cuts it)."""
        e = self.list.current()
        text = (getattr(e, "side_text", "") or "").strip() if e is not None else ""
        if not text:
            return
        self.actions.dialog = dialog.Dialog.message(getattr(e, "side_title", "") or "", [text])
        self._changed()

    def _help(self):
        self.actions.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    # --- play and mark as seen ---
    def play(self):
        e = self.list.current()
        if e is not None:
            self.actions.play(e.data.get("k"))

    def mark_seen(self):
        e = self.list.current()
        if e is not None and e.data.get("w") != 2 and not self._box():
            self.actions.mark_seen(e.data.get("k"))

    def _marked(self, key):
        """An episode, a season or the whole series was marked: what is on screen follows."""
        seasons = self.seasons()
        whole = key == self.detail.key
        season_n = next((x.get("n") for x in seasons if x.get("k") == key), None)
        for e in self.list.all:
            if whole or e.data.get("k") == key or (season_n is not None and not self.all_mode and season_n == self.detail.season()):
                e.data["w"] = 2
                e.data["p"] = 0
        for ep in self.detail.data.get("ep") or []:
            if whole or ep.get("k") == key or (season_n is not None and season_n == self.detail.season()):
                ep["w"] = 2
                ep.pop("p", None)
        for x in seasons:
            if whole or x.get("k") == key:
                x["w"] = 2
                x["v"] = x.get("c") or 0
        self.list.set_filter(self.filters.predicate() if self.filters.is_active() else None)

    def take_dialog(self):
        return self.actions.take_dialog()

    def dialog_done(self, result):
        self.actions.dialog_done(result)

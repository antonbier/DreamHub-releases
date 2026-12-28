# -*- coding: utf-8 -*-
# The page *Photos* (N11, docs/PLAN_TV.md stage 7, optional package): the
# albums of `tv/photos` as a list (block `listdetail`), and OK on an album
# opens its slideshow (block `slideshow`) over `tv/photos/{id}`. Read only:
# nothing is written to Immich. Pure controller, the same shape as the other
# pages (`start`, `key`, `rows`...). The pictures are fetched one by one from
# the backend (never from Immich: the plugin has no key) and only as many as
# the window allows are held as bytes (T-D13); the screen turns them into
# bitmaps. Every text comes from the server: shown as plain text, brought to
# the native `str`.
#
# Offered to the backend since D1 (`net.BLOCKS` names `slideshow`); the slideshow is on the Photos page: OK on an album starts it
# (pause, next, before, shuffle: HELP lists the keys).
from __future__ import print_function

import calendar
import time
import unicodedata

from ._imp import common, dialog, facts, keys, listdetail, memguard, net, slideshow, states, texts

BLOCK = "slideshow"
MAX_PICTURE = 6 * 1024 * 1024  # bytes: a bigger answer is not a picture we want to decode
ALBUMS, SHOW = "albums", "show"
# Two views, LEFT / RIGHT switch them: the *timeline* (`tv/photos/timeline`: single pictures newest first, 100 a page, grouped here by the day
# they were taken; OK on a day starts the slideshow at its first picture and goes on to the older ones) and the *albums* (`tv/photos`: name, count,
# first and last day; YELLOW sorts them). What the timeline reads (the chosen albums or the whole library) is the backend's `scope` setting.
VIEWS = (("timeline", "Timeline"), ("albums", "Albums"))
SORTS = (("newest", "Newest"), ("oldest", "Oldest"), ("name", "Name"), ("size", "Most photos"))
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December")


def album_day(a):
    """The day an album belongs to on the timeline: its first day, else its last (Unix seconds), 0 when it has none."""
    return int(a.get("start") or a.get("end") or 0)


def name_key(a):
    """Sort key of an album's name: letters without case or accents (on Python 2 the name is UTF-8 bytes, which put
    "Österreich" after "Zypern"); an album without a name comes last, not first."""
    n = facts.native(a.get("name"))
    if isinstance(n, bytes):
        n = n.decode("utf-8", "replace")
    n = unicodedata.normalize("NFKD", n).lower()
    n = u"".join(c for c in n if not unicodedata.combining(c))
    return (not n.strip(), n)


def day_of(ts):
    """(year, month, day) in the TV's local time, (0, 0, 0) for no date."""
    if not ts:
        return 0, 0, 0
    t = time.localtime(ts)
    return t.tm_year, t.tm_mon, t.tm_mday


class PhotosPage(object):
    def __init__(self, net_, descriptor, on_change=None, clock=None, window=slideshow.WINDOW, rand=None, translate=None):
        self._tr = translate or (lambda s: s)
        self.items = []  # the albums as the server gave them (raw)
        self.view = "timeline"
        self._cursors = {}  # the cursor each tab was left at
        self.sort = "newest"
        self.photos = []  # the timeline's pictures as loaded so far, newest first (at most slideshow.MAX_ITEMS)
        self.t_next = None  # the cursor of the next timeline page
        self.t_wait = False  # a timeline page is on its way
        self.t_failed = False  # the timeline could not be read (the server is silent)
        self._t_gen = 0
        self._albums_done = False
        self._t_done = False
        self.day = None  # the day entry the slideshow was started from (to retry)
        self.net = net_
        self.desc = descriptor or {}
        self.clock = clock or time.time
        self.list = listdetail.ListDetail(page=8)
        self.mode = ALBUMS
        self.show = slideshow.Slideshow((), window=window, rand=rand)
        self.window = window
        self.interval = slideshow.DEFAULT_INTERVAL
        self.pictures = {}  # item index -> bytes, only the window
        self.state = None
        self.stale = False  # the albums are the last known ones (Immich is not answering)
        self.dialog = None
        self.closed = False
        self.album = None  # the entry data being shown
        self.next_cursor = None
        self._on_change = on_change
        self._gen = 0
        self._show_gen = 0
        self._wait = set()  # item indexes asked for and not yet answered

    @property
    def keys_page(self):
        return "slideshow" if self.mode == SHOW else "photos"

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1
        self._show_gen += 1
        self.list.set_entries([])
        self._drop_all()

    def _drop_all(self):
        self.pictures = {}
        self._wait = set()
        self.show.clear()

    # --- the albums ---
    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        self._albums_done = self._t_done = False
        self.photos, self.t_next, self.t_wait, self.t_failed = [], None, False, False
        self._t_gen += 1
        self._fetch_timeline(None)
        self.net.photos(net.to_bytes(self.desc["source"]) if self.desc.get("source") else None, lambda r: self._got_albums(gen, r))

    def _got_albums(self, gen, r):
        if gen != self._gen or self.closed:
            return
        self._albums_done = True
        if not r.ok:
            self.state = states.for_result(r)
            self._changed()
            return
        d = r.data
        self.items = [a for a in d.get("items") or [] if isinstance(a, dict) and a.get("id")]
        self.list.set_entries(self._build())
        self.interval = slideshow.clamp_interval(d.get("interval"))
        self.stale = not d.get("ok", True)
        code = d.get("code")
        if not d.get("ok", True) and not self.items:
            # nothing known: say why (the key was refused, nothing is set up, the server is off)
            self.state = states.for_photo_code(code)
        else:
            self.state = None
            self._check_empty()
        self._changed()

    def _check_empty(self):
        """Nothing in either view once both answers are in: say so (a library with no albums may still have a timeline)."""
        if self._albums_done and self._t_done and not self.photos and not self.t_failed and self.view == "timeline" and self.items and self.state is None:
            self.view = "albums"  # nothing on the timeline (the chosen albums hold no dated picture): show the albums, not an empty page
            self.list.set_entries(self._build())
            self.list.cursor = 0
        if self._albums_done and self._t_done and not self.items and not self.photos and self.state is None:
            self.state = states.empty()

    # --- the timeline: pictures by the day they were taken, paged ---
    def _fetch_timeline(self, after):
        self.t_wait = True
        gen = self._t_gen
        self.net.photo_timeline(after, lambda r: self._got_timeline(gen, after, r))

    def _got_timeline(self, gen, after, r):
        if gen != self._t_gen or self.closed:
            return
        self.t_wait = False
        self._t_done = True
        d = r.data if r.ok and isinstance(r.data, dict) else {}
        if not r.ok or not d.get("ok", True):
            self.t_failed = True
            self.t_next = None
            self._check_empty()
            self._changed()
            return
        room = slideshow.MAX_ITEMS - len(self.photos)
        have = set(p["id"] for p in self.photos)  # a picture on the cut of two pages comes twice
        fresh = [i for i in (d.get("items") or []) if isinstance(i, dict) and i.get("id") and i.get("url") and i["id"] not in have]
        self.photos.extend(fresh[:max(0, room)])
        self.t_next = d.get("next") if len(self.photos) < slideshow.MAX_ITEMS else None
        if after is None and d.get("interval"):
            self.interval = slideshow.clamp_interval(d.get("interval"))
        if self.view == "timeline":
            cursor = self.list.cursor
            self.list.set_entries(self._build())
            self.list.cursor = min(cursor, max(0, len(self.list.entries) - 1))
        self._check_empty()
        self._changed()

    def _more_timeline(self):
        """The cursor came near the end of the days: the next page of pictures, once."""
        if self.view == "timeline" and self.t_next and not self.t_wait and self.list.cursor >= len(self.list.entries) - 3:
            self._fetch_timeline(self.t_next)

    def _day_entries(self):
        tr = self._tr
        out = []
        last = None
        for i, ph in enumerate(self.photos):
            key = day_of(ph.get("taken"))
            if key != last:
                y, m, d = key
                title = facts.long_date(d, m, y, self._tr) if y else tr("No date")
                out.append(listdetail.Entry(title, "", data={"kind": "day", "start": i, "count": 0, "cover": "a:" + ph["id"], "taken": ph.get("taken") or 0}))
                last = key
            out[-1].data["count"] += 1
        for e in out:
            e.subtitle = self._photos(e.data["count"])
        return out

    # --- the views: albums, timeline (year, month), a sort ---
    def _count(self, n):
        return self._tr("1 album") if n == 1 else self._tr("%d albums") % n

    def _photos(self, n):
        return self._tr("1 photo") if n == 1 else self._tr("%d photos") % n

    def _album_entries(self, albums):
        albums = list(albums)
        if self.sort == "name":
            albums.sort(key=name_key)
        elif self.sort == "size":
            albums.sort(key=lambda a: -int(a.get("count") or 0))
        else:
            albums.sort(key=lambda a: (not album_day(a), album_day(a) if self.sort == "oldest" else -album_day(a)))
        return [listdetail.Entry(facts.native(a.get("name")), self._photos(int(a.get("count") or 0)), data=a) for a in albums]

    def _build(self):
        """The entries of the list for the view."""
        if self.view == "timeline":
            return self._day_entries()
        return self._album_entries(self.items)

    def _rebuild(self):
        self.list.set_entries(self._build())
        self.list.cursor = 0
        self._changed()

    def set_view(self, view):
        if view == self.view or view not in dict(VIEWS):
            return
        self._cursors[self.view] = self.list.cursor  # each tab keeps its own place (F-111)
        self.view = view
        self.list.set_entries(self._build())
        self.list.cursor = max(0, min(self._cursors.get(view, 0), len(self.list.entries) - 1))
        self._changed()

    def cycle_sort(self):
        if self.view != "albums":
            return
        ids = [k for k, _ in SORTS]
        self.sort = ids[(ids.index(self.sort) + 1) % len(ids)]
        self._rebuild()

    # --- jump to a month on the timeline (the backend's `after` is any Unix second: pictures older than it) ---
    JUMP_YEARS = 20

    def jump_menu(self):
        """YELLOW on the timeline: first the year (newest first), then the month; the timeline then starts there."""
        if self.view != "timeline" or self.mode != ALBUMS:
            return
        this = time.gmtime(self.clock()).tm_year
        self._jump_years = [None] + list(range(this, this - self.JUMP_YEARS, -1))
        lines = [self._tr("Newest")] + [u"%d" % y for y in self._jump_years[1:]]
        self._jump = "year"
        self.dialog = self._ask_dlg = dialog.Dialog.choice(self._tr("Jump to"), lines)
        self._changed()

    def _jump_to(self, year, month):
        """Start the timeline with the pictures before the end of `year`-`month` (month 0: the whole year, `year` None: newest)."""
        if year is None:
            after = None
        else:
            y, m = (year + 1, 1) if not month or month == 12 else (year, month + 1)
            after = int(calendar.timegm((y, m, 1, 0, 0, 0)))
        self.photos, self.t_next, self.t_wait, self.t_failed, self._t_done = [], None, False, False, False
        self._t_gen += 1
        self.list.set_entries([])
        self.list.cursor = 0
        self._fetch_timeline(after)
        self._changed()

    def tab_rows(self, translate=None):
        tr = translate or self._tr
        return [(tr(label),) for _, label in VIEWS], [k for k, _ in VIEWS].index(self.view)

    def active_filters(self, translate=None):
        """[(group, label)] of what is set: a sort that is not the default (albums view)."""
        if self.mode != ALBUMS or self.view != "albums" or self.sort == "newest":
            return []
        tr = translate or self._tr
        return [("sort", u"%s: %s" % (tr("Sort"), tr(dict(SORTS)[self.sort])))]

    # --- the slideshow ---
    def open_album(self, data):
        self.album = data
        self.mode = SHOW
        self._drop_all()
        self.show = slideshow.Slideshow((), interval=self.interval, window=self.window)
        self.next_cursor = None
        self.state = None
        self._show_gen += 1
        self._fetch_page(None)
        self._changed()

    def open_day(self, data):
        """OK on a day of the timeline: the slideshow starts at its first picture, goes on to the older ones and pages in more."""
        self.day = data
        self.album = {"id": None, "name": self._tr("Timeline"), "timeline": True}
        self.mode = SHOW
        self._drop_all()
        self.show = slideshow.Slideshow(self.photos, interval=self.interval, window=self.window, loop=False)
        self.show.pos = max(0, min(int(data.get("start") or 0), len(self.show) - 1))
        self.next_cursor = self.t_next
        self.state = None
        self._show_gen += 1
        self._load()
        self._changed()

    def _fetch_page(self, after):
        gen = self._show_gen
        if self.album.get("timeline"):
            self.net.photo_timeline(after, lambda r: self._got_page(gen, after, r))
            return
        self.net.photo_album(net.to_bytes(self.album["id"]), after, lambda r: self._got_page(gen, after, r))

    def _got_page(self, gen, after, r):
        if gen != self._show_gen or self.closed or self.mode != SHOW:
            return
        if not r.ok:
            if after is None:
                self.state = states.for_result(r)
            self._changed()
            return
        items = [dict((k, (facts.native(v) if k == "title" else v)) for k, v in i.items()) for i in r.data.get("items") or [] if isinstance(i, dict)]
        if after is None:
            self.show.set_items(items)
            self.show.interval = slideshow.clamp_interval(r.data.get("interval") or self.interval)
            if not items:
                self.state = states.empty()
        else:
            self.show.add_items(items)
        self.next_cursor = r.data.get("next") or None
        self._load()
        self._changed()

    def _load(self):
        """Hold the pictures of the window: give back first, then ask for the missing ones."""
        plan = self.show.plan()
        for i in plan.release:
            self.pictures.pop(i, None)
            self._wait.discard(i)
        if self.show.near_end() and self.next_cursor:
            cursor, self.next_cursor = self.next_cursor, None
            self._fetch_page(cursor)
        gen = self._show_gen
        for i in plan.load:
            if i in self.pictures or i in self._wait:
                continue
            self._wait.add(i)
            item = self.show.items[i]
            self.net.photo_picture(net.to_bytes(item["url"]), lambda r, i=i: self._got_picture(gen, i, r))
        if self.show.index in self.pictures:  # the picture on screen was held already: the interval starts now
            self.show.shown(self.clock())

    def _got_picture(self, gen, i, r):
        if gen != self._show_gen or self.closed:
            return
        self._wait.discard(i)
        if i not in self.show.held():  # the window moved on while it came
            return
        data = r.data if r.ok else None
        if isinstance(data, bytes) and 0 < len(data) <= MAX_PICTURE:
            self.pictures[i] = data
        else:
            self.pictures[i] = None  # a picture that is gone or too big is skipped, not retried
        if i == self.show.index:
            self.show.shown(self.clock())
        self._changed()

    def picture(self):
        """The bytes of the picture on screen, or None while it comes (or when it cannot be shown)."""
        return self.pictures.get(self.show.index)

    def tick(self):
        """Once a second: the slideshow moves on when the interval is over."""
        if self.closed or self.mode != SHOW:
            return
        if self.show.index in self.pictures and self.pictures[self.show.index] is None:
            self.show.expire(self.clock())  # a picture that cannot be shown is passed over at once
        if self.show.tick(self.clock()):
            self._load()
            self._changed()

    def apply_memory(self, decision):
        """memguard's decision for the window; returns nothing, gives pictures back at once."""
        # a decoded picture of the TV is about 8 MB: full holds four, small two, the text modes none
        window = {memguard.FULL: slideshow.WINDOW, memguard.SMALL: 2}.get(decision.mode, 0)
        self.window = window
        for i in self.show.resize(window):
            self.pictures.pop(i, None)
        if window == 0 and self.mode == SHOW:
            self.pictures = {}
            # no black screen without a word: say why there is no picture (found on the One, rc63: 172 MB free = text mode)
            self.state = states.for_decision(decision) or states.note_for_decision(decision)
        elif window > 0 and self.state is not None and self.state.kind in (states.NO_PICTURES, states.LOW_MEMORY):
            self.state = None

    # --- what the screen shows ---
    def heading(self, translate=None):
        return texts.text("tv.page.photos", translate)

    def rows(self, translate=None):
        if self.mode == SHOW:
            return []
        return [(e.title, e.subtitle) for e in self.list.entries]

    def side(self, translate=None):
        if self.mode == SHOW:
            c = self.show.current() or {}
            return (facts.native(self.album.get("name") if self.album else ""), facts.native(c.get("title")))
        e = self.list.current()
        if e is None:
            return ("", "")
        d = e.data
        if d.get("kind") == "day":
            return (e.title, e.subtitle)
        lines = []
        if d.get("start") and d.get("end"):
            lines.append("%s - %s" % (time.strftime("%d.%m.%Y", time.gmtime(d["start"])), time.strftime("%d.%m.%Y", time.gmtime(d["end"]))))
        return (e.title, "\n".join(lines))

    def cover_ref(self):
        """The id of the album under the cursor when it has a cover picture (the backend's `cover` says so; the
        picture itself comes from `net.photo_cover`); None for a year or month row, an album without one, or an
        open album."""
        if self.mode != ALBUMS:
            return None
        e = self.list.current()
        if e is None or not e.data.get("cover"):
            return None
        if e.data.get("kind") == "day":
            return e.data["cover"]  # "a:" and the picture's id: `net.photo_cover` asks for that very picture
        return e.data.get("id") or None

    def at_top(self):
        return self.mode == ALBUMS and self.list.cursor == 0

    def status_line(self, translate=None):
        if self.mode == SHOW:
            return "%s  %s" % (self.show.number_text(), (translate or (lambda s: s))(self.show.state_text()))
        return (translate or (lambda s: s))("The photo server is not answering") if (self.stale or self.t_failed) else ""

    def colour_labels(self, translate=None):
        if self.mode == SHOW:
            return common.colour_labels(self.keys_page, translate)
        tr = translate or self._tr
        return {"red": "", "green": "", "yellow": u"%s: %s" % (tr("Sort"), tr(dict(SORTS)[self.sort])) if self.view == "albums" else tr("Jump to"), "blue": tr("More"), "hint": tr(common.KEY_HINTS["photos"])}  # OK Open | EXIT Back (it was missing, F-111)

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action == "ok" and self.state.retry:
                if self.mode == ALBUMS:
                    self.start()
                elif self.album.get("timeline"):
                    self.open_day(self.day)
                else:
                    self.open_album(self.album)
            elif action == "back" and self.mode == SHOW:
                self.leave()
            elif action == "help":
                self._help()
            return
        if self.mode == SHOW:
            self._key_show(action)
            return
        if action == "up":
            self.list.move(-1)
        elif action == "down":
            self.list.move(1)
            self._more_timeline()
        elif action == "prevPage":
            self.list.page_move(-1)
        elif action == "nextPage":
            self.list.page_move(1)
            self._more_timeline()
        elif action in ("left", "right"):
            self.set_view("timeline" if action == "left" else "albums")
            return
        elif action == "yellow":
            if self.view == "timeline":
                self.jump_menu()
            else:
                self.cycle_sort()
            return
        elif action == "ok":
            e = self.list.current()
            if e is not None and e.data.get("kind") == "day":
                self.open_day(e.data)
            elif e is not None:
                self.open_album(e.data)
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    def _key_show(self, action):
        s = self.show
        if action == "right":
            moved = s.next()
        elif action == "left":
            moved = s.prev()
        elif action in ("nextPage", "chNext"):
            moved = s.skip(slideshow.SKIP)
        elif action in ("prevPage", "chPrev"):
            moved = s.skip(-slideshow.SKIP)
        elif action in ("ok", "play"):
            s.toggle_play()
            if s.playing and s.index in self.pictures:
                s.shown(self.clock())
            moved = False
        elif action == "yellow":
            s.toggle_shuffle()
            moved = True
        elif action == "back":
            self.leave()
            return
        elif action == "help":
            self._help()
            return
        else:
            return
        if moved:
            self._load()
            if s.index in self.pictures:
                s.shown(self.clock())
        self._changed()

    def can_go_up(self):
        """EXIT leaves the show for the list before it closes the page (found on the box in D1)."""
        return self.mode == SHOW

    def leave(self):
        """Back from the slideshow to the albums: every picture is given back."""
        self._show_gen += 1
        self._drop_all()
        self.mode = ALBUMS
        self.state = None
        self.album = None
        self._changed()

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

    _ask_dlg = None  # the dialog of the open jump question: only its own result answers it (H1)
    delivering = None  # the dialog whose result is being delivered (set by the screen)

    def dialog_done(self, result):
        if self.delivering is not None and self.delivering is not self._ask_dlg:
            return  # the result of another dialog (the key help): it answers no jump question
        step = getattr(self, "_jump", None)
        self._jump = None
        if step is None or result is None or result[0] != dialog.OK:
            return
        i = result[1]
        if step == "year":
            year = self._jump_years[i]
            if year is None:
                self._jump_to(None, 0)
                return
            self._jump_year = year
            self._jump = "month"
            self.dialog = self._ask_dlg = dialog.Dialog.choice(u"%s %d" % (self._tr("Jump to"), year), [self._tr("Whole year")] + [self._tr(m) for m in MONTHS])
            self._changed()
        elif step == "month":
            self._jump_to(self._jump_year, i)

# -*- coding: utf-8 -*-
# The start page B (`tv/home`; N6, rebuilt in E3): the big *continue* card (the first card of the row `continue`), the small
# tiles on its right (the backend's `tiles`: next recording, the evening, the apps with a start tile) and the row *New*
# under both; `parts` says which of the three are on and in what order of importance (the focus skips a part that is off).
# The status line comes from the facts the same answer carries (refreshed every minute from `tv/status`), and the small
# notifications of `tv/inbox` are shown once in a dialog and then marked as seen. OK on the card or a new title opens it (the
# film or series screen), PLAY plays or continues it, OK on a tile opens the tile's page (the evening, an app), GREEN opens
# the evening page. Pictures only for the row *New* (the memory rules).
from __future__ import print_function

import time

from ._imp import common, detail as detailblock, dialog, facts, grid, keys, listdetail, memguard, net, start as startblock, states, texts
from . import navigation
from .actions import Actions

MAX_HEROES = 6  # the continue cards the big card switches between
COLS = startblock.COLS  # the board: rows of large cards, seven in a row
BOARD_ROWS = ("new", "evening")  # the rows of the board (UX round 2026-11-27: *For the evening* is the second one); the row *continue* is the hero card, *tonight* is the evening tile
STATUS_EVERY = 60  # seconds between two reads of tv/status
NOTES_TITLE = "Notice"


def _card_data(row, c):
    return {"kind": "card", "row": row, "k": c.get("k"), "i": c.get("i") or "", "t": facts.text(c.get("t")), "y": c.get("y"),
            "w": int(c.get("w") or 0), "p": int(c.get("p") or 0), "s": c.get("s") or "", "n": c.get("n") or "", "nx": bool(c.get("nx"))}


def broadcast_data(b, row="tonight"):
    return {"kind": "broadcast", "row": row, "t": facts.text(b.get("title")), "service": facts.text(b.get("service")),
            "start": int(b.get("start") or 0), "end": int(b.get("end") or 0), "bk": b.get("kind") or "",
            "series": facts.text(b.get("series")), "ref": b.get("ref") or "", "desc": facts.text(b.get("desc"))}


class HomePage(object):
    keys_page = "home"

    def __init__(self, net_, descriptor, descriptors=None, on_change=None, clock=None, localtime=time.localtime, translate=None, guard=None, lang="en"):
        self.guard = guard  # memguard.Guard: the pictures follow the memory rules
        self.poster_w = memguard.BOARD_W
        self.pictures_on = True
        self.tonight = []  # the broadcasts of tonight (data); GREEN opens the page when there are some
        self.board = []  # the entries of each row of the board that has cards
        self.board_ids = []  # and the id of each
        self.hero = None  # the entry of the big card (one of the cards of the row `continue`)
        self.heroes = []  # all of them (at most MAX_HEROES); LEFT / RIGHT on the card switch
        self.native = None  # see take_native
        self.hero_i = 0
        self.fresh = False  # nothing to continue, nothing new and no media server: a welcome in the card's place
        self.names = {}  # source letter -> the server's name (`names` of tv/home); `off`: the letters of servers that do not answer
        self.off = []
        self.parts = list(startblock.DEFAULT_PARTS)  # what the backend says is on
        self.tiles = []  # startblock.Tile
        self.focus = startblock.Focus()
        self.lang = lang
        self.pix = {}  # cell index -> pixmap handle (opaque here)
        self._wanted = set()  # cells whose picture was asked for
        self.evening = ""  # the sentence of *for the evening*
        self.rev = 0  # grows when what the board shows changes (the screen draws the grid again then)
        self._tr = translate  # the notification sentences in the box's language (found on the box in D1: they were English)
        self.net = net_
        self.desc = descriptor or {}
        self.descriptors = descriptors or {}
        self.clock = clock or time.time
        self.localtime = localtime
        self.list = listdetail.ListDetail(page=5)
        self.facts = None  # the answer of tv/status
        self.state = None
        self.dialog = None
        self.detail = None  # a Detail the screen should open
        self.open = None  # the descriptor of a page the screen should open
        self.closed = False
        self._on_change = on_change
        self._gen = 0
        self._shown = None  # the notes dialog
        self._shown_taken = False  # the screen has it
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)
        self._notes_ids = []
        self._asked_status = 0.0
        self.actions = Actions(net_, self._changed)

    # --- life ---
    def _changed(self):
        if self.actions.state is not None:
            self.state = self.actions.state
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1
        self.actions.closed = True
        self.list.set_entries([])
        self.drop_pictures()
        self.board, self.board_ids = [], []

    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        self._asked_status = self.clock()
        self.net.get(net.to_bytes(self.desc.get("source") or "/api/v1/tv/home"), None, lambda r: self._got(gen, r), handshake=True)

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.state = states.for_result(r)
            self._changed()
            return
        self.facts = r.data.get("status")
        names = r.data.get("names")
        self.names = dict((facts.text(k), facts.text(v)) for k, v in names.items()) if isinstance(names, dict) else {}
        off = r.data.get("off")
        self.off = [facts.text(x) for x in off] if isinstance(off, list) else []
        self.parts = startblock.parts_of(r.data)
        self.tiles = startblock.tiles_of(r.data) if "tiles" in self.parts else []
        entries = self._entries(r.data.get("rows") or [])
        self._make_board(entries)
        self.fresh = self.hero is None and not any(self.board) and not ((self.facts or {}).get("sources") or [])
        if not entries and not self.tiles:
            self.state = states.empty()
        self._changed()
        self.net.inbox(lambda n: self._got_notes(gen, n))

    def _entries(self, rows):
        out = []
        for row in rows:
            rid = row.get("id") or ""
            sentence = (row.get("sentence") or {}).get("text") if rid == "evening" else None
            for c in row.get("items") or []:
                d = _card_data(rid, c)
                d["sentence"] = facts.text(sentence)
                out.append(listdetail.Entry(d["t"], "", data=d))
            bs = row.get("broadcasts") or []
            for b in bs:
                out.append(listdetail.Entry(facts.text(b.get("title")), "", data=broadcast_data(b)))
            if rid == "tonight" and bs and row.get("link"):
                out.append(listdetail.Entry("", "", data={"kind": "more", "row": "tonight", "link": row["link"]}))
        return out

    # --- the board: three rows of cards with pictures ---
    def _make_board(self, entries):
        self.drop_pictures()
        rows = dict((rid, []) for rid in BOARD_ROWS)
        self.evening = ""
        self.tonight = []
        self.hero = None
        self.heroes = []
        self.hero_i = 0
        for e in entries:
            d = e.data
            if d.get("sentence"):
                self.evening = d["sentence"]
            if d["kind"] == "broadcast":
                self.tonight.append(d)
            if d["row"] == "continue" and d["kind"] == "card" and "continue" in self.parts:
                if len(self.heroes) < MAX_HEROES:
                    self.heroes.append(e)  # the first card of the row is the big card, LEFT / RIGHT show the others
                if self.hero is None:
                    self.hero = e
            elif d["row"] in rows and "new" in self.parts and len(rows[d["row"]]) < COLS:
                rows[d["row"]].append(e)
        self.board_ids = [rid for rid in BOARD_ROWS if rows[rid]]
        self.board = [rows[rid] for rid in self.board_ids]  # a row with no card is not drawn
        self.focus.set(self.hero is not None, len(self.tiles), sum(len(r) for r in self.board), [len(r) for r in self.board])
        self._sync()

    def _sync(self):
        """The list holds the hero, then the cards of *New*: its cursor follows the focus (play and open read it)."""
        flat = ([self.hero] if self.hero is not None else []) + [e for row in self.board for e in row]
        self.list.set_entries(flat)
        f = self.focus
        r, c = divmod(f.new, COLS)
        self.list.cursor = (sum(len(x) for x in self.board[:r]) + c + (1 if self.hero is not None else 0)) if f.zone == startblock.NEW else 0
        self.list.rev += 1
        self.rev += 1

    def at_top(self):
        """UP goes on to the menu bar from the top of the first zone."""
        return self.focus.at_top()

    def index(self):
        """The cell of the cursor in the grid of the row *New*."""
        return self.focus.new

    # --- what the screen shows of the start block ---
    def welcome_lines(self, translate=None):
        """(title, line) of the card on a fresh install (no library, nothing to continue), or None: where to go next."""
        if not self.fresh or self.hero is not None:
            return None
        tr = translate or (lambda s: s)
        # what already works comes first: the evening tile opens a page that needs no media server; the library is optional
        if any(t.kind == "evening" for t in self.tiles):
            return facts.text(tr("Welcome to DreamHub")), facts.text(tr("Open %s on the right to see what is on. A media library is optional.")) % facts.text(texts.text("tv.tile.evening", translate))
        return facts.text(tr("Welcome to DreamHub")), facts.text(tr("A media library is optional: set it up in the browser"))

    def hero_lines(self, translate=None):
        """(title, subtitle, what PLAY does, what OK does) of the big card, or None when there is none."""
        if self.hero is None:
            return None
        d = self.hero.data
        return startblock.hero_lines({"t": d["t"], "n": d.get("n"), "y": d.get("y"), "p": d["p"], "w": d["w"], "k": d.get("k"), "nx": d.get("nx")}, translate)

    def hero_nav(self):
        """`<  2 / 4  >`: where the big card is among the continue cards, an arrow only where there is one more that way ('' for one card)."""
        n = len(self.heroes)
        if n < 2:
            return u""
        return u"%s%d / %d%s" % (u"<  " if self.hero_i > 0 else u"", self.hero_i + 1, n, u"  >" if self.hero_i < n - 1 else u"")

    def hero_keys(self, translate=None):
        """The words over the marker that tell how to change the card (CH- / CH+); '' for one card."""
        if len(self.heroes) < 2:
            return u""
        return facts.text((translate or (lambda s: s))("CH-  Card  CH+"))

    def hero_nav_state(self):
        """(cards, position) for the marker picture of the big card; None with one card."""
        n = len(self.heroes)
        return None if n < 2 else (n, self.hero_i)

    def hero_sources(self, translate=None):
        """*On: Unraid, Dreambox*: the sources that hold the title of the big card (a server that does not answer says so); '' when the card names none."""
        if self.hero is None:
            return u""
        tr = translate or (lambda s: s)
        out = []
        for letter in facts.text(self.hero.data.get("s") or u""):
            name = facts.text(self.names.get(letter) or letter)
            out.append(facts.text(tr("%s (off)")) % name if letter in self.off else name)
        return facts.text(tr("On: %s")) % u", ".join(out) if out else u""

    def _step_hero(self, d):
        self.hero_i += d
        self.hero = self.heroes[self.hero_i]
        self.pix.pop(-1, None)  # the poster of the card before is dropped, the new one is asked for
        self._wanted.discard(-1)
        self._sync()

    def tile_rows(self, translate=None):
        cut = startblock.cut if self.grid_tiles() else (lambda x: x)  # the half-width tiles of the grid hold a shorter line
        return [(t.title(self.lang, translate), cut(t.line(translate, self.clock(), self.localtime)), "") for t in self.tiles]

    def grid_tiles(self):
        """True when the tiles are the 2 x 3 grid (more than three), false for the column."""
        return startblock.is_grid(len(self.tiles))

    def zone(self):
        return self.focus.zone

    def tile_index(self):
        return self.focus.tile

    def hero_shown(self):
        return self.hero is not None

    def cells(self, translate=None):
        """The list source of the board's grid: ROWS x COLS tuples (title, poster, badge, picon); a cell with no card is empty."""
        tr = translate or (lambda s: s)
        out = []
        for r, row in enumerate(self.board):
            for c in range(COLS):
                if c >= len(row):
                    out.append(("", None, "", None, u""))
                    continue
                d = row[c].data
                pix = self.pix.get(r * COLS + c)
                if d["kind"] == "card":
                    badge = "%d%%" % d["p"] if d["w"] == 1 and d["p"] else ("100%" if d["w"] == 2 else "")
                    kinds = {"film": tr("Film"), "series": tr("Series"), "recording": tr("Recording")}  # F-066: a missing poster is a tile with its kind
                    out.append((d["t"], pix, badge, None, u"" if pix is not None else u"%s\n%s" % (facts.text(kinds[grid.kind_of(d)]), facts.text(d["t"]))))
                elif d["kind"] == "broadcast":
                    out.append((d["t"], None, facts.clock_text(d["start"], self.clock(), self.localtime), pix, u""))
                else:
                    out.append((facts.text(tr("TV picks for today")), None, "", None, u""))
        return out

    def row_title(self, translate=None):
        """The heading over the board: the row the cursor is in (the first one while it is elsewhere); none when the board is empty."""
        if not self.board_ids:
            return ""
        r = self.focus.new // COLS if self.focus.zone == startblock.NEW else 0
        r = min(r, len(self.board_ids) - 1)
        title = texts.text("tv.row." + self.board_ids[r], translate)
        if r + 1 < len(self.board_ids):  # a row below the visible one: say so (F-098)
            title = u"%s  -  %s" % (title, (translate or (lambda s: s))("Down: %s") % texts.text("tv.row." + self.board_ids[r + 1], translate))
        return title

    def wants(self):
        """The pictures to fetch now: [(cell, kind, ref)], kind `poster` (a library image key) or `picon`
        (a service reference); nothing in the text modes of the memory rules."""
        if not self.pictures_on or self.closed:
            return []
        out = []
        if self.hero is not None and -1 not in self.pix and -1 not in self._wanted and self.hero.data.get("i"):
            out.append((-1, "poster", self.hero.data["i"]))  # the big card's poster
        for r, row in enumerate(self.board):
            for c, e in enumerate(row):
                cell = r * COLS + c
                if cell in self.pix or cell in self._wanted:
                    continue
                d = e.data
                if d["kind"] == "card" and d.get("i"):
                    out.append((cell, "poster", d["i"]))
                elif d["kind"] == "broadcast" and d.get("ref"):
                    out.append((cell, "picon", d["ref"]))
        return out

    def asked(self, cell):
        self._wanted.add(cell)

    def put(self, cell, handle):
        """A picture arrived; one for a cell that no longer holds that card is dropped by the caller's generation check."""
        if handle is not None and not self.closed and cell not in self.pix:
            self.pix[cell] = handle
            self.rev += 1
            self._changed()

    def drop_pictures(self):
        self.pix.clear()
        self._wanted.clear()
        self.rev += 1

    def _check_memory(self):
        if self.guard is None:
            return
        d = self.guard.check(held=len(self.pix))
        on = d.mode in (memguard.FULL, memguard.SMALL)
        self.poster_w = (memguard.BOARD_W if d.poster_w == memguard.FULL_W else d.poster_w) if d.poster_w else memguard.BOARD_W
        if not on and self.pictures_on:
            self.drop_pictures()
            self._changed()
        self.pictures_on = on

    def _got_notes(self, gen, r):
        if gen != self._gen or self.closed or not r.ok:
            return  # notifications are a courtesy: a failure is silent
        notes = r.data.get("notes") or []
        lines = facts.note_lines(notes, self._tr)
        self._notes_ids = facts.note_ids(notes)
        if lines:
            self._shown = dialog.Dialog.message(NOTES_TITLE, lines)
            self.dialog = self._shown
            self._changed()
        elif self._notes_ids:  # nothing this plugin can word: mark them, so they do not come back
            self._send_seen()

    def _send_seen(self):
        ids, self._notes_ids = self._notes_ids, []
        if ids:
            self.net.inbox_seen(ids)

    def tick(self):
        """Every STATUS_EVERY seconds the facts of the status line are read again; the memory is looked at every time."""
        self._check_memory()
        if self.closed or self.facts is None or self.clock() - self._asked_status < STATUS_EVERY:
            return
        self._asked_status = self.clock()
        gen = self._gen

        def got(r):
            if gen == self._gen and not self.closed and r.ok:
                self.facts = r.data
                self._changed()
        self.net.status(got)

    # --- what the screen shows ---
    def heading(self, translate=None):
        e = self.list.current() if self.focus.zone == startblock.NEW else None
        return texts.text("tv.row." + e.data["row"], translate) if e else ""

    def rows(self, translate=None):
        tr = translate or (lambda s: s)
        out = []
        for e in self.list.entries:
            d = e.data
            if d["kind"] == "card":
                sub = "%d%%" % d["p"] if d["w"] == 1 and d["p"] else ("*" if d["w"] == 2 else (str(d["y"]) if d.get("y") else ""))
                out.append((d["t"], sub))
            elif d["kind"] == "broadcast":
                at = facts.clock_text(d["start"], self.clock(), self.localtime)
                out.append(("%s  %s" % (at, d["t"]), facts.text(texts.text("tv.kind." + d["bk"], tr)) if d["bk"] else d["service"]))
            else:
                out.append((facts.text(tr("TV picks for today")), ""))
        return out

    def side(self, translate=None):
        tr = translate or (lambda s: s)
        e = self.list.current() if self.focus.zone == startblock.NEW else None
        if e is None:
            return ("", "")
        d = e.data
        if d["kind"] == "card":
            bits = [str(d["y"])] if d.get("y") else []
            if d["w"] == 1 and d["p"]:
                bits.append("%d%%" % d["p"])
            text = "  |  ".join(bits)
            if d.get("sentence"):
                text = d["sentence"] + ("\n\n" + text if text else "")
            return (d["t"], text)
        if d["kind"] == "broadcast":
            lines = [d["service"], "%s - %s" % (facts.clock_text(d["start"], self.clock(), self.localtime), facts.clock_text(d["end"], self.clock(), self.localtime))]
            if d["bk"]:
                lines.append(facts.text(texts.text("tv.kind." + d["bk"], tr)))
            if d["series"]:
                lines.append(d["series"])
            return (d["t"], "\n".join(lines))
        return (facts.text(tr("TV picks for today")), "")

    def status_line(self, translate=None):
        return facts.status_line(self.facts, translate, self.clock(), self.localtime)

    def colour_labels(self, translate=None):
        return common.colour_labels("home", translate)

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action == "ok":
                if self.actions.state is not None:  # an error of play: close it, the page stays as it was
                    self.actions.state = None
                    self.state = None
                    self._changed()
                elif self.state.retry:
                    self.start()
            elif action == "help":
                self._help()
            return
        if self.focus.zone == startblock.HERO and len(self.heroes) > 1:
            # CH+ / CH- change the continue card (the card says so); RIGHT goes straight to the tiles beside it, as the
            # screen shows it (review finding F-053). A page without tiles keeps LEFT / RIGHT for the cards.
            step = {"chNext": 1, "chPrev": -1}.get(action, 0)
            if not step and not self.tiles and action in ("left", "right"):
                step = 1 if action == "right" else -1
                if not 0 <= self.hero_i + step < len(self.heroes):
                    return
            if step:
                if 0 <= self.hero_i + step < len(self.heroes):
                    self._step_hero(step)
                    self._changed()
                return
        if action in ("chNext", "chPrev"):
            return
        if action in ("up", "down", "left", "right"):
            self.focus.move(action)
            self._sync()
        elif action == "ok":
            self._open()
            return
        elif action == "play":
            e = self.list.current() if self.focus.zone in (startblock.HERO, startblock.NEW) else None
            if e is not None and e.data["kind"] == "card":
                self.actions.play(e.data["k"])
            return
        elif action == "green":
            if self.tonight or self.descriptors.get("tonight"):
                self.open = self.descriptors.get("tonight")
            self._changed()
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def _open(self):
        if self.focus.zone == startblock.TILES:
            t = self.tiles[self.focus.tile] if self.focus.tile < len(self.tiles) else None
            if t is not None and t.kind == "phone":  # no page: a dialog with the QR code of this DreamHub
                self.dialog = dialog.Dialog.phone_default(self.net, t.url)
                self._changed()
            elif t is not None and t.kind == "recording" and t.timer:
                # The tile names one planned recording: OK opens the box's own timer list with that timer chosen, not the
                # evening guide (review findings F-054, F-064).
                self.native = ("timers", int(t.timer.get("begin") or 0), facts.text(t.timer.get("name")))
                self._changed()
            elif t is not None:  # the tile's page: the evening, an app (the descriptors are the backend's `tv/pages`)
                self.open = t.descriptor(self.descriptors, navigation.page)  # this page stays below: EXIT comes back to the same tile (D4)
                self._changed()
            return
        e = self.list.current()
        if e is None:
            return
        d = e.data
        if d["kind"] != "card":
            self.open = self.descriptors.get(d.get("link") or "tonight")
            self._changed()
            return
        if not d.get("k"):
            return
        gen = self._gen

        def got(r):
            if gen != self._gen or self.closed:
                return
            if r.ok:
                self.detail = detailblock.Detail(r.data)
                self.detail.focus = focus
            else:
                self.state = states.for_result(r)
            self._changed()
        # An episode card opens its series, in the season of that episode and with the cursor on it (review finding F-055).
        focus = d.get("n") or ""
        season = startblock.season_of(focus)
        self.net.title(d["i"] if d.get("n") and d.get("i") else d["k"], got, season=season)

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        if d is not None and d is self._shown:
            self._shown_taken = True
        return d

    def take_detail(self):
        d, self.detail = self.detail, None
        return d

    def take_open(self):
        d, self.open = self.open, None
        return d

    def take_native(self):
        """A screen of the box itself the page asks for: ("timers", begin, name) or None."""
        d, self.native = self.native, None
        return d

    def dialog_done(self, result):
        """A dialog the screen opened ended. If it was the notes dialog they are marked as
        seen (shown once, whatever key closed it); the help dialog changes nothing."""
        if self.delivering is not None and self.delivering is not self._shown:
            return  # another dialog (the key help, a message) ended: the notes are still on screen
        if self._shown_taken:
            self._shown, self._shown_taken = None, False
            self._send_seen()

# -*- coding: utf-8 -*-
# The page *Other boxes* (docs/PLAN_TV.md stage 5): the other receivers DreamHub knows (`tv/boxes`) with the tuner hint,
# then, on OK, one box with tabs: Live TV (its channels, a Pig preview, OK plays), Programme (a channel's day, DAY on
# LEFT / RIGHT), Recordings (with a poster when TMDB knows the title) and Timers (read only). Another box can hang on
# another dish: everything comes from that box (`tv/boxes/{id}/...`), BLUE picks one of its bouquets. UP from the first
# row reaches the tabs, UP again the header row. Every text of a box comes from the box: plain text, brought to `str`.
from __future__ import print_function

from ._imp import common, dialog, facts, keys, listdetail, net, states, texts

BLOCK = "listdetail"
BOXES, LIVE, EPG, DAY, RECS, TIMERS = "boxes", "live", "epg", "day", "recordings", "timers"
TABS = (LIVE, EPG, RECS, TIMERS)
TAB_NAMES = {LIVE: "Live TV", EPG: "Programme", RECS: "Recordings", TIMERS: "Timers"}
MORE_AT = 5
MAX_ROWS = 400  # a list never holds more (T-D13)
HINTS = {
    "free": "A tuner is free",
    "watching": "Someone is watching",
    "recording": "A recording is running",
    "unknown": "Tuners unknown",
}
DAYS = 7  # today and the six after


class BoxesPage(object):
    def __init__(self, net_, descriptor, on_change=None, clock=None, play=None, translate=None, localtime=None, preview=None):
        import time as _t
        self.net = net_
        self.desc = descriptor or {}
        self.clock = clock or _t.time
        self.localtime = localtime or _t.localtime
        self.play = play  # the glue: play(url, title)
        self.preview = preview  # the glue: preview(url, title) starts a picture in the Pig window, preview(None, None) gives it back
        self._previewed = None
        self._tr = facts.texty(translate)  # text whatever the box's gettext gives (bytes on Python 2): rows are composed from text
        self.list = listdetail.ListDetail(page=8)
        self.mode = BOXES
        self.box = None  # the entry data of the box that is open
        self.tab = 0
        self.on_tabs = False  # the focus is on the tab row
        self.bouquet = None  # the reference of the bouquet chosen (None: the box's first)
        self.bouquets = None  # [{ref, name}] of the open box, asked once
        self.channel = None  # {ref, name} of the channel whose day is open
        self.day = 0
        self.state = None
        self.dialog = None
        self.closed = False
        self.next_cursor = None
        self._saved = {}  # mode -> (entries, cursor) of the level above
        self._more = False
        self._on_change = on_change
        self._gen = 0
        self._pending = None  # (dialog, operation, payload) of the one open question: "wake" -> box, "bouquet" -> [ref] (W1-01)

    @property
    def keys_page(self):
        return "boxes"

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    # --- the Pig preview (live list only) ---
    def want_preview(self):
        """The channel under the cursor of the live list, or None: nothing is previewed anywhere else."""
        if self.mode != LIVE or self.state is not None or self.preview is None or self.on_tabs:
            return None
        e = self.list.current()
        return (e.data["url"], e.title) if e is not None else None

    def dwell(self):
        """The cursor has rested on a channel: its picture goes to the Pig window (the glue calls this after a pause)."""
        want = self.want_preview()
        if want is None or self.closed:
            return
        if want[0] != self._previewed:
            self._previewed = want[0]
            self.preview(want[0], want[1])

    def stop_preview(self):
        """Gives the Pig window back; the glue puts the channel the person was watching on again."""
        if self._previewed is not None:
            self._previewed = None
            if self.preview is not None:
                self.preview(None, None)

    def close(self):
        self.stop_preview()
        self.closed = True
        self._gen += 1
        self.list.set_entries([])
        self._saved = {}

    # --- the boxes ---
    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        self.net.get(net.API + b"/tv/boxes", None, lambda r: self._got_boxes(gen, r))

    def _got_boxes(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.state = states.for_result(r)
            self._changed()
            return
        entries = []
        for b in (r.data or {}).get("items") or []:
            if isinstance(b, dict) and b.get("id"):
                entries.append(listdetail.Entry(facts.native(b.get("name")), self._hint_line(b), data=b))
        self.mode = BOXES
        before = self.list.current()
        before = before.data.get("id") if before is not None and self.list.entries else None
        self.list.set_entries(entries)
        for i, e in enumerate(entries):  # a new check leaves the cursor on the box it was for
            if before is not None and e.data.get("id") == before:
                self.list.cursor = i
        self.state = None if entries else states.empty()
        self._changed()

    def _hint_line(self, b):
        tr = self._tr
        if not b.get("online"):
            return facts.native(tr("Offline"))
        return facts.native(tr(HINTS.get(b.get("hint"), HINTS["unknown"])))

    # --- one box: the tabs ---
    def _open_box(self, box):
        self.box = box
        self._saved[BOXES] = (list(self.list.all), self.list.cursor)
        self.bouquet, self.bouquets, self.channel, self.day = None, None, None, 0
        self.tab, self.on_tabs = 0, False
        self._load_tab()

    def tab_rows(self, translate=None):
        """([(name,) per tab], the chosen tab): the tabs of an open box as pills."""
        tr = translate or self._tr
        return [(tr(TAB_NAMES[t]),) for t in TABS], self.tab

    def set_tab(self, i):
        if i < 0 or i >= len(TABS) or (i == self.tab and self.mode == TABS[i]):
            return
        self.stop_preview()
        self.tab = i
        self._load_tab()

    def _load_tab(self):
        self.mode = TABS[self.tab]
        self.list.set_entries([])
        self.state = None
        self.next_cursor = None
        self._more = False
        self._gen += 1
        self._fetch(None)
        self._changed()

    def _path(self):
        base = net.API + b"/tv/boxes/" + net._quote_part(self.box["id"])
        return base + {LIVE: b"/live", EPG: b"/live", DAY: b"/epg", RECS: b"/recordings", TIMERS: b"/timers"}[self.mode]

    def _params(self, after):
        out = []
        if after:
            out.append(("after", after))
        if self.mode in (LIVE, EPG, DAY) and self.bouquet:
            out.append(("bouquet", self.bouquet))
        if self.mode == DAY:
            out += [("sref", self.channel["ref"]), ("day", self.day)]
        return out or None

    def _fetch(self, after):
        gen, mode = self._gen, self.mode
        self.net.get(self._path(), self._params(after), lambda r: self._got_list(gen, mode, after, r))

    def _clock(self, t):
        return facts.clock_text(int(t), self.clock(), self.localtime)

    def _hm(self, t):
        return "%02d:%02d" % (self.localtime(int(t))[3], self.localtime(int(t))[4])

    def _entry(self, mode, it):
        tr = self._tr
        if mode == LIVE:
            on = {"live": "Watching now", "rec": "Recording now"}.get(it.get("on"), "")
            now = self._now_line(it)
            sub = facts.native(tr(on)) if on else now
            return listdetail.Entry(facts.native(it.get("name")), sub, facts.native(it.get("name")), self._now_text(it), it)
        if mode == EPG:
            return listdetail.Entry(facts.native(it.get("name")), self._now_line(it), facts.native(it.get("name")), self._now_text(it), it)
        if mode == DAY:
            return listdetail.Entry(facts.native(u"%s  %s" % (self._hm(it.get("start") or 0), facts.text(it.get("title")))), facts.native(u"- %s" % self._hm(it.get("end") or 0)),
                                    facts.native(it.get("title")), facts.native(it.get("desc") or ""), it)
        if mode == TIMERS:
            when = u"%s - %s" % (self._clock(it.get("start") or 0), self._hm(it.get("end") or 0))
            sub = u"  ".join(x for x in (facts.text(it.get("service")), when, facts.text(tr("Off")) if it.get("off") else u"") if x)
            return listdetail.Entry(facts.native(it.get("title")), facts.native(sub), facts.native(it.get("title")), facts.native(sub + (u"\n\n" + facts.text(it["desc"]) if it.get("desc") else u"")), it)
        when = self._clock(it.get("start")) if it.get("start") else ""
        mins = int(it.get("length") or 0) // 60
        sub = "  ".join(x for x in (facts.native(it.get("service")), when, ("%d min" % mins) if mins else "") if x)
        return listdetail.Entry(facts.native(it.get("title")), sub, data=it)

    def _now_line(self, it):
        """The programme on a channel now, with its end: what the box's guide says (nothing when it says nothing)."""
        n = it.get("now")
        if not isinstance(n, dict) or not n.get("t"):
            return u""
        return u"%s  -  %s" % (facts.text(self._tr("until %s")) % self._hm(n.get("e") or 0), facts.text(n["t"]))

    def _now_text(self, it):
        """The side of a channel: now (from - to) and what follows (short: the Pig window sits under it)."""
        n = it.get("now")
        if not isinstance(n, dict) or not n.get("t"):
            return u""
        tr = self._tr
        out = [u"%s  %s - %s" % (facts.text(tr("Now")), self._hm(n.get("s") or 0), self._hm(n.get("e") or 0)), facts.text(n["t"])]
        if n.get("n"):
            out.append(u"")
            out += [u"%s" % facts.text(tr("Next")), facts.text(n["n"])]
        return u"\n".join(out)

    def _got_list(self, gen, mode, after, r):
        if gen != self._gen or self.closed or mode != self.mode:
            return
        self._more = False
        if not r.ok:
            if after is None:
                self.state = states.for_result(r)
            self._changed()
            return
        d = r.data or {}
        if d.get("box") is False:
            self.state = states.box_offline()
            self._changed()
            return
        entries = [] if after is None else list(self.list.all)
        for it in d.get("items") or []:
            if not isinstance(it, dict) or len(entries) >= MAX_ROWS:
                continue
            if mode in (LIVE, EPG, RECS) and not it.get("url"):
                continue
            entries.append(self._entry(mode, it))
        keep = self.list.cursor
        self.list.set_entries(entries)
        self.list.cursor = min(keep, max(0, len(entries) - 1)) if after is not None else 0
        if mode == DAY and after is None:
            self._to_now()
        self.next_cursor = d.get("next") or None
        self.state = None if entries else states.empty()
        self._changed()

    def _to_now(self):
        """A day's list opens on what is on now (today) or on its first programme."""
        if self.day != 0:
            return
        now = self.clock()
        for i, e in enumerate(self.list.entries):
            if int(e.data.get("end") or 0) > now:
                self.list.cursor = i
                return

    def _more_rows(self):
        if self._more or not self.next_cursor or len(self.list.all) >= MAX_ROWS:
            return
        if len(self.list.entries) - self.list.cursor > MORE_AT:
            return
        self._more = True
        cursor, self.next_cursor = self.next_cursor, None
        self._fetch(cursor)

    # --- one channel's day ---
    def _open_day(self, channel, day=0):
        self._saved[EPG] = (list(self.list.all), self.list.cursor)
        self.channel = {"ref": channel.get("ref"), "name": facts.native(channel.get("name"))}
        self.day = day
        self.mode = DAY
        self.on_tabs = False
        self.list.set_entries([])
        self.state = None
        self._gen += 1
        self._fetch(None)
        self._changed()

    def _go_day(self, d):
        if 0 <= self.day + d < DAYS:
            self.day += d
            self._reload_day()

    def _reload_day(self):
        self.list.set_entries([])
        self.state = None
        self._gen += 1
        self._fetch(None)
        self._changed()

    def day_name(self):
        """'Today', 'Tomorrow' or the weekday and date of the open day."""
        tr = self._tr
        if self.day == 0:
            return tr("Today")
        if self.day == 1:
            return tr("Tomorrow")
        t = self.clock() + self.day * 86400
        lt = self.localtime(int(t))
        return "%s.%s." % (lt[2], lt[1])

    # --- the bouquets (BLUE) ---
    def _bouquet_menu(self):
        if self.bouquets is not None:
            return self._ask_bouquet()

        def got(r):
            if self.closed:
                return
            self.bouquets = [b for b in ((r.data or {}).get("items") or []) if isinstance(b, dict) and b.get("ref")] if r.ok else []
            self._ask_bouquet()
        self.net.get(net.API + b"/tv/boxes/" + net._quote_part(self.box["id"]) + b"/bouquets", None, got)

    def _ask_bouquet(self):
        if len(self.bouquets or []) < 2:
            return
        refs = [b["ref"] for b in self.bouquets]
        d = dialog.Dialog.choice("Bouquet", [facts.native(b.get("name")) for b in self.bouquets])
        d.cursor = refs.index(self.bouquet) if self.bouquet in refs else 0
        self.dialog = d
        self._pending = (d, "bouquet", refs)  # replaces any earlier question: a late answer to that one acts on nothing
        self._changed()

    # --- levels ---
    def can_go_up(self):
        """EXIT goes up a level while there is one (found on the box in D1: it closed the whole page)."""
        return self.mode != BOXES

    def _up(self):
        """Back one level: a channel's day -> the channels -> the boxes. False at the top."""
        if self.mode == BOXES:
            return False
        parent = EPG if self.mode == DAY else BOXES
        self._gen += 1
        self.stop_preview()
        saved = self._saved.pop(parent, None)
        self.mode = parent
        self.on_tabs = False
        self.state = None
        if saved is not None:
            self.list.set_entries(saved[0])
            self.list.cursor = saved[1]
        else:
            self.start()
        self._changed()
        return True

    # --- what the screen shows ---
    def heading(self, translate=None):
        if self.mode == BOXES or self.box is None:
            return texts.text("tv.page.boxes", translate)
        if self.mode == DAY:
            return facts.native(u"%s  -  %s" % (facts.text(self.channel["name"]), facts.text(self.day_name())))
        return facts.native(self.box.get("name"))

    def rows(self, translate=None):
        return [(e.title, e.subtitle) for e in self.list.entries]

    def cover_ref(self):
        """The poster of the recording under the cursor (a TMDB path made into the image route), or None."""
        if self.mode != RECS or self.state is not None:
            return None
        e = self.list.current()
        p = e.data.get("p") if e is not None else None
        if not p or "?" in p or " " in p or not p.startswith("/"):
            return None
        return "/api/v1/library/image?instance=tmdb&kind=poster&ref=%s&w=240" % p

    def side(self, translate=None):
        e = self.list.current()
        if e is None:
            return ("", "")
        d = e.data
        if self.mode == BOXES:
            lines = [self._hint_line(d)]
            if not d.get("online"):
                lines.append(self._tr("The box does not answer. Is it switched on and on the same network?"))
            if d.get("online"):
                lines.append(self._tr("%d of %d tuners in use") % (int(d.get("busy") or 0), int(d.get("tuners") or 0)) if d.get("tuners") else "")
                for name in (d.get("rec") or [])[:3]:
                    lines.append(facts.text(name))
            return (e.title, facts.native(u"\n".join(facts.text(x) for x in lines if x)))
        if self.mode in (DAY, TIMERS) or (self.mode in (LIVE, EPG) and e.side_text):
            return (e.side_title, e.side_text)
        return (e.title, e.subtitle)

    def at_top(self):
        """UP goes on to the header row from the tab row of a box, from the first row of the boxes."""
        return self.on_tabs if self.mode != BOXES else self.list.cursor == 0

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        hint = None
        e = self.list.current() if self.mode == BOXES else None
        if e is not None and not e.data.get("online"):  # the footer promises what OK really does for this box
            hint = "OK Switch on | EXIT Back" if e.data.get("wake") else "OK Check again | EXIT Back"
        labels = common.colour_labels("boxes", translate, hint=hint)
        if self.mode in (LIVE, EPG, DAY) and len(self.bouquets or [0, 0]) > 1:
            labels["blue"] = (translate or self._tr)("Bouquet")
        return labels

    def tick(self):
        pass

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None and not (self.mode in TABS and (self.on_tabs or action == "up")) \
                and not (self.mode == DAY and action in ("left", "right")):
            # an empty or failed list: OK tries again, EXIT goes up (the tab row and a day's arrows below keep working)
            if action == "ok" and self.state.retry:
                if self.mode == BOXES:
                    self.start()
                elif self.mode == DAY:
                    self._reload_day()  # in place: the same channel and day
                else:
                    self._load_tab()
            elif action == "back":
                self._up()
            elif action == "help":
                self._help()
            return
        if self.on_tabs and action in ("left", "right", "down", "ok", "up"):
            # the focus is on the tab row: LEFT / RIGHT switch the tab, DOWN or OK go back to the list
            if action == "left":
                self.set_tab(self.tab - 1)
            elif action == "right":
                self.set_tab(self.tab + 1)
            elif action in ("down", "ok"):
                self.on_tabs = False
            self._changed()
            return
        if action == "up":
            if self.list.cursor == 0 and self.mode in TABS:
                self.on_tabs = True
            else:
                self.list.move(-1)
        elif action == "down":
            self.list.move(1)
        elif action == "prevPage":
            self.list.page_move(-1)
        elif action == "nextPage":
            self.list.page_move(1)
        elif action in ("left", "right") and self.mode == DAY:
            self._go_day(-1 if action == "left" else 1)
            return
        elif action == "blue" and self.mode in (LIVE, EPG, DAY):
            self._bouquet_menu()
            return
        elif action == "back":
            self._up()
            return
        elif action == "help":
            self._help()
            return
        elif action == "ok":
            self._ok()
            return
        if self.mode in (LIVE, EPG, RECS):
            self._more_rows()
        self._changed()

    def _ok(self):
        e = self.list.current()
        if e is None:
            return
        if self.mode == BOXES:
            if e.data.get("online"):
                self._open_box(e.data)
            elif e.data.get("wake"):
                # DreamHub holds a Wake-on-LAN address for this box: show what will happen, send only on OK
                d = dialog.Dialog.plan(self._tr("Switch on this box?"), [e.title, self._tr("A wake-up signal is sent over the network."), self._tr("The box needs a minute to start.")])
                self.dialog = d
                self._pending = (d, "wake", e.data)
                self._changed()
            else:
                self.start()  # OK checks again; the page already says what to look at (F-119)
        elif self.mode == EPG:
            self._open_day(e.data)
        elif self.mode in (LIVE, RECS) and self.play is not None:
            self.stop_preview()  # the player must remember the channel the person watched, not the preview
            self.play(e.data["url"], e.title)

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

    _pending = None  # (dialog, operation, payload) of the open question; only an exact match of its own dialog acts (N-01, W1-01)
    delivering = None  # the dialog whose result is being delivered (set by the screen)

    def _wake(self, box):
        def got(r):
            if self.closed:
                return
            line = self._tr("The signal is sent. Try again in a minute.") if r.ok else self._tr("The signal could not be sent")
            self.dialog = dialog.Dialog.message(facts.native(box.get("name")), [line])
            self._changed()
        self.net.post(net.API + b"/tv/boxes/" + net._quote_part(box["id"]) + b"/wake", {}, got)

    def dialog_done(self, result):
        pend = self._pending
        if pend is None or self.delivering is not pend[0]:
            return  # the result of another dialog (the help, a message, a superseded question): it acts on nothing
        self._pending = None
        _, op, payload = pend
        if op == "wake":
            if result is not None and result[0] == dialog.OK:
                self._wake(payload)
            return
        ch = payload
        if result is not None and result[0] == dialog.OK and result[1] is not None and 0 <= result[1] < len(ch):
            self.bouquet = ch[result[1]]
            if self.mode == DAY:  # the channel belongs to the bouquet: back to its channels
                self._saved.pop(EPG, None)
                self.mode = EPG
            self._load_tab() if self.mode != DAY else None

# -*- coding: utf-8 -*-
# The page *Heute Abend* (`tv/tonight`, N7; UX round 2026-11-27): what is on tonight on the box's first TV bouquet, in time
# order: the broadcasts a recording is planned for, the repeats of series the household follows, prime time.
# Two views (RIGHT on the time line opens the grid, LEFT past the first card of a grid row comes back): the *time line* (the `listdetail` list with a row for every hour, the cursor skips those rows; the
# channel, times and kind at the side) and the *grid* (a rounded card per broadcast, four to a row, the window follows the
# cursor's row). OK (or GREEN) on a broadcast asks the backend for the timer's plan (`POST timers/plan`: the web's own
# route, the same checks) and shows it: what will be recorded, from when to when with the margins, and the warnings (a clash,
# the same timer twice). Only OK in that dialog applies it (`POST plans/{id}/apply`); a broadcast that is planned already
# says so and asks nothing. A silent box is the state *the box is not answering*, not an error.
from __future__ import print_function

import time

from ._imp import common, dialog, facts, keys, listdetail, net, states, texts
from .home import broadcast_data

LINE, GRID = "line", "grid"
VIEWS = ((LINE, "Time line"), (GRID, "Grid"))
GRID_COLS, GRID_ROWS = 4, 3  # the cards of the grid on the screen (three rows: the detail strip under them takes the fourth's place)
WARNINGS = {"timer.conflict": ("Clashes with another timer: %s", "with"), "timer.duplicate": ("A timer for this exists already: %s", "name"),
            "timer.sameProgramme": ("The same programme is planned already: %s", "name")}


def merge(items):
    """One entry per programme that several channels air at the same time (same title, same start): the first broadcast
    is the entry, `alts` holds all of them (the channel choice before recording). Time order is kept."""
    out, seen = [], {}
    for d in items:
        key = (d["t"].strip().lower(), d["start"])
        if key in seen:
            seen[key]["alts"].append(d)
        else:
            d["alts"] = [d]
            seen[key] = d
            out.append(d)
    return out


# The groups of the time line (F-099), the same times as the backend's tonightGroup: a label row, then its broadcasts.
GROUP_NOW, GROUP_EARLY, GROUP_PRIME, GROUP_LATE = 0, 1, 2, 3
GROUPS = {GROUP_NOW: "On now", GROUP_EARLY: "Before 20:15", GROUP_PRIME: "From 20:15", GROUP_LATE: "Later this evening"}
CHIPS = {GROUP_NOW: "On now", GROUP_EARLY: "Before 20:15", GROUP_PRIME: "From 20:15", GROUP_LATE: "Later"}  # the chips are narrow


class TonightPage(object):
    keys_page = "tonight"

    def __init__(self, net_, descriptor, on_change=None, clock=None, localtime=time.localtime):
        self.net = net_
        self.desc = descriptor or {}
        self.clock = clock or time.time
        self.localtime = localtime
        self.list = listdetail.ListDetail(page=8)
        self.items = []  # the broadcasts (data of broadcast_data), time order
        self.view = LINE
        self.cur = 0  # the grid's cursor: an index into items
        self.state = None
        self.dialog = None
        self.closed = False
        self._on_change = on_change
        self._gen = 0
        self._choose = None  # the broadcasts of a merged entry while the channel choice is open
        self._now = None  # the running broadcast while "Watch now / Record" is asked
        self._placed = False  # the cursor has been put on prime time once (the first load)
        self.native = None  # see take_native
        self._pending = None  # the token of a timer plan the dialog shows
        self._ask_dlg = None  # the dialog of the one open question (watch or record, channel, plan): only its own result answers it (H1)
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1
        self.list.set_entries([])

    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        self.net.tonight(net.to_bytes(self.desc["source"]) if self.desc.get("source") else None, lambda r: self._got(gen, r))

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.state = states.for_result(r)
        elif r.data.get("box") is False:
            self.state = states.box_offline()
        else:
            self.items = merge([self._one(b) for b in r.data.get("items") or []])
            self.cur = min(self.cur, max(0, len(self.items) - 1))
            self._build()
            self.state = None if self.items else states.empty()
        self._changed()

    def group_of(self, d):
        """The group a broadcast belongs to: on now, before 20:15, from 20:15, from 22:00 (and after midnight) on."""
        if d["start"] <= self.clock():
            return GROUP_NOW
        t = self.localtime(d["start"])
        minutes = t.tm_hour * 60 + t.tm_min
        if t.tm_hour < 2:
            return GROUP_LATE
        return GROUP_EARLY if minutes < 20 * 60 + 15 else GROUP_PRIME if minutes < 22 * 60 else GROUP_LATE

    @staticmethod
    def _one(b):
        d = broadcast_data(b, "tonight")
        d["id"] = int(b.get("id") or 0)
        d["planned"] = bool(b.get("planned")) or b.get("kind") == "planned"
        return d

    def _build(self):
        """The time line: an hour row whenever the hour changes, then the broadcasts; the cursor keeps its broadcast across a reload."""
        keep = self.current()
        entries, group = [], None
        per_group = {}
        for d in self.items:
            g = self.group_of(d)
            per_group[g] = per_group.get(g, 0) + 1
        for d in self.items:
            g = self.group_of(d)
            if g != group:
                group = g
                entries.append(listdetail.Entry(GROUPS[g], "", data={"kind": "hour", "n": per_group[g]}))  # kind "hour": a label row the cursor skips
            entries.append(listdetail.Entry(d["t"], "", data=d))
        self.list.set_entries(entries)
        at = 1 if entries else 0
        if keep is not None:
            for i, e in enumerate(entries):
                if e.data is keep or (e.data.get("kind") == "broadcast" and (e.data["ref"], e.data["start"]) == (keep["ref"], keep["start"])):
                    at = i
        if keep is None and not self._placed and entries:
            # The first time the evening is shown it opens at 20:15 (what the start tile's "n broadcasts tonight" is about),
            # not at what is on now (owner's finding 2026-12-10); the *On now* chip and UP still reach it.
            for i, e in enumerate(entries):
                if e.data.get("kind") == "broadcast" and self.group_of(e.data) == GROUP_PRIME:
                    at = i
                    self.cur = self.items.index(e.data) if e.data in self.items else self.cur
                    break
        self._placed = True
        self.list.cursor = at

    # --- what the screen shows ---
    def service_ref(self):
        """The service reference of the broadcast under the cursor (its channel logo is the picture)."""
        d = self.current()
        return d.get("ref") if d is not None else None

    def current(self):
        """The data of the broadcast under the cursor, in either view."""
        if self.view == GRID:
            return self.items[self.cur] if 0 <= self.cur < len(self.items) else None
        e = self.list.current()
        return e.data if e is not None and e.data.get("kind") == "broadcast" else None

    def heading(self, translate=None):
        return texts.text("tv.page.tonight", translate)

    def group_ids(self):
        """The time groups the evening has broadcasts in, in time order."""
        out = []
        for d in self.items:
            g = self.group_of(d)
            if g not in out:
                out.append(g)
        return out

    def tab_rows(self, translate=None):
        """The time groups as chips (the one the cursor is in filled): they are the way to jump through the evening."""
        tr = translate or (lambda s: s)
        ids = self.group_ids()
        cur = self.current()
        g = self.group_of(cur) if cur is not None else None
        return [(tr(CHIPS[i]),) for i in ids], (ids.index(g) if g in ids else 0)

    def rows(self, translate=None):
        out = []
        for e in self.list.entries:
            d = e.data
            if d.get("kind") == "hour":
                tr = translate or (lambda m: m)
                out.append((tr(e.title), tr("1 broadcast") if d.get("n") == 1 else tr("%d broadcasts") % d.get("n", 0)))  # the second line says what is under the hour: a row with an empty line looked like a gap
                continue
            # the channel is always named (found on the box in D1: three *Tagesschau* at 20:00 could not be told apart)
            kind = facts.text(texts.text("tv.kind." + d["bk"], translate)) if d["bk"] and d["bk"] != "prime" else ""  # "Prime time" is the group header's word
            who = self._channels(d, translate or (lambda m: m)) if len(d["alts"]) > 1 else u"  ".join(facts.text(x) for x in (d["service"], kind) if x)
            out.append(("%s  %s" % (facts.clock_text(d["start"], self.clock(), self.localtime), d["t"]), who))
        return out

    def side(self, translate=None):
        d = self.current()
        if d is None:
            return ("", "")
        tr = translate or (lambda s: s)
        lines = [facts.native(a["service"]) for a in d["alts"]] if len(d["alts"]) > 1 else [facts.native(d["service"])]  # a merged programme: one line per channel
        planned = [a["service"] for a in d["alts"] if a["planned"]] if len(d["alts"]) > 1 else []
        if planned:  # the choice before recording marks it too, but only after OK: the details name it at once
            lines.append(facts.native(facts.text(tr("Planned on %s")) % u", ".join(facts.text(p) for p in planned)))
        lines += ["%s - %s" % (facts.clock_text(d["start"], self.clock(), self.localtime), facts.clock_text(d["end"], self.clock(), self.localtime))]
        if d["start"] <= self.clock() < d["end"]:
            lines.append(facts.native(tr("On now")))
        if d["bk"] and (d["bk"] != "prime" or self.group_of(d) == GROUP_PRIME):  # "Prime time" only where it is true (F-107)
            lines.append(facts.native(texts.text("tv.kind." + d["bk"], translate)))
        if d["series"] and d["series"] != d["t"]:  # the series' name is only news when it differs from the title
            lines.append(facts.native(d["series"]))
        if d.get("desc"):  # what an unknown title is about (F-103)
            lines += ["", facts.native(d["desc"])]
        return (facts.native(d["t"]), "\n".join(lines))

    def strip(self, translate=None):
        """The detail strip under the grid: the title, then the facts on one line and the guide text under them."""
        title, text = self.side(translate)
        facts_, _, desc = text.partition("\n\n")
        line = facts.native(u"  \u00b7  ").join(x for x in facts_.split("\n") if x)
        return title, (line + ("\n" + desc if desc else ""))

    # --- the grid ---
    def _first_row(self):
        """The window follows the cursor's row: it starts so that the row is the last one in view once the cursor is past the first screen."""
        return max(0, self.cur // GRID_COLS - GRID_ROWS + 1)

    def grid_cells(self, translate=None):
        """[(title, time and channel)] of the cards on the screen (at most GRID_COLS x GRID_ROWS): the window starts at the first row that keeps the cursor's row in view."""
        first = self._first_row() * GRID_COLS
        tr = translate or (lambda m: m)
        return [(d["t"], u"%s  %s" % (facts.clock_text(d["start"], self.clock(), self.localtime), facts.text(self._channels(d, tr) if len(d["alts"]) > 1 else d["service"])) if d["service"] else facts.clock_text(d["start"], self.clock(), self.localtime))
                for d in self.items[first:first + GRID_COLS * GRID_ROWS]]

    def grid_all(self, translate=None):
        """[(title, time and channel)] of every card: the grid is a native grid list that scrolls by itself (one widget, not a pool of cards)."""
        tr = translate or (lambda m: m)
        return [self._cell(d, tr) for d in self.items]

    def grid_index(self):
        """The cursor's place in the whole list (`grid_all`)."""
        return self.cur

    def _cell(self, d, tr):
        when = facts.clock_text(d["start"], self.clock(), self.localtime)
        if len(d["alts"]) == 1 and d["planned"]:  # a single broadcast with a timer says so in the grid too (F-106); a merged one names its planned channel
            when = u"%s  %s" % (facts.text(tr("REC")), when)  # a short mark: the long words wrapped (F-106)
        if not d["service"]:
            return (d["t"], when)
        return (d["t"], u"%s  %s" % (when, facts.text(self._channels(d, tr) if len(d["alts"]) > 1 else d["service"])))

    @staticmethod
    def _channels(d, tr):
        """The channel part of a merged programme: the count, and the planned channel when one airing is planned already."""
        n = facts.text(tr("%d channels")) % len(d["alts"])
        planned = [facts.text(a["service"]) for a in d["alts"] if a["planned"]]
        return u"%s, %s" % (n, facts.text(tr("planned: %s")) % u", ".join(planned)) if planned else n

    def grid_cursor(self):
        """The cursor's slot in the window."""
        return self.cur - self._first_row() * GRID_COLS

    def at_top(self):
        if self.view == GRID:
            return self.cur < GRID_COLS
        return self.list.cursor <= 1

    def status_line(self, translate=None):
        tr = translate or (lambda s: s)
        if not self.items:
            return ""
        return tr("CH+ / CH-: time group") if self.view == GRID else tr("LEFT / RIGHT or CH+ / CH-: time group")

    def colour_labels(self, translate=None):
        # F-094: for a programme that is on now OK opens the menu (Watch now first), so the footer must not promise planning.
        labels = common.colour_labels("tonight", translate, hint=common.KEY_HINTS["tonight-now"] if self._running(self.current()) else None)
        tr = translate or (lambda m: m)
        labels["yellow"] = tr("Grid") if self.view == LINE else tr("Time line")  # the same way to the other view from both (F-103)
        return labels

    def tick(self):
        pass

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action == "ok" and self.state.retry:
                self.start()
            elif action == "help":
                self._help()
            return
        if action in ("left", "right") and self.items:
            if self.view == LINE:
                self._jump_group(1 if action == "right" else -1)  # the time line has no sideways: the chips are the groups
            elif action == "right":
                self.cur = min(len(self.items) - 1, self.cur + 1)
            else:
                self.cur = max(0, self.cur - 1)
        elif action == "yellow" and self.items:
            self._switch(GRID if self.view == LINE else LINE)
        elif action in ("chPrev", "chNext") and self.items:
            self._jump_group(1 if action == "chNext" else -1)
        elif action in ("up", "down", "prevPage", "nextPage"):
            self._move(action)
        elif action == "ok" and self._running(self.current()):
            # A programme that is on now is first something to watch (review finding F-062); GREEN stays "Record" for it too.
            self._now = self.current()
            self._choose = self._pending = None
            self.dialog = self._ask_dlg = dialog.Dialog.choice(self._now["t"], ["Watch now", "Record this broadcast"])
            self._changed()
            return
        elif action in ("ok", "green"):
            self._plan()
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    def _running(self, d):
        """True for a broadcast that is on at this moment."""
        if d is None or d.get("kind") in ("hour",):
            return False
        try:
            return int(d.get("start") or 0) <= self.clock() < int(d.get("end") or 0)
        except (TypeError, ValueError):
            return False

    def take_native(self):
        """A screen action of the box itself the page asks for: ("zap", service reference, channel name) or None."""
        d, self.native = self.native, None
        return d

    def _switch(self, view):
        if view == self.view:
            return
        if view == GRID:  # the card of the broadcast the list had
            cur = self.current()
            self.cur = self.items.index(cur) if cur in self.items else 0
        else:  # and back: the list's cursor goes to that broadcast
            cur = self.current()
            self.view = LINE
            self._build_cursor(cur)
        self.view = view

    def _jump_group(self, step):
        """The first broadcast of the next (or previous) time group; going back from inside a group goes to its first one first."""
        if self.view == GRID:
            firsts = [i for i, d in enumerate(self.items) if i == 0 or self.group_of(self.items[i - 1]) != self.group_of(d)]
            to = next((i for i in firsts if i > self.cur), None) if step > 0 else next((i for i in reversed(firsts) if i < self.cur), None)
            if to is not None:
                self.cur = to
            return
        entries = self.list.entries
        firsts = [i for i, e in enumerate(entries) if e.data.get("kind") == "broadcast" and (i == 0 or entries[i - 1].data.get("kind") == "hour")]
        if not firsts:
            return
        at = self.list.cursor
        if step > 0:
            to = next((i for i in firsts if i > at), None)
        else:
            to = next((i for i in reversed(firsts) if i < at), None)
        if to is not None:
            self.list.cursor = to

    def _build_cursor(self, d):
        for i, e in enumerate(self.list.entries):
            if e.data is d:
                self.list.cursor = i

    def _move(self, action):
        if self.view == GRID:
            step = {"up": -GRID_COLS, "down": GRID_COLS, "prevPage": -GRID_COLS * GRID_ROWS, "nextPage": GRID_COLS * GRID_ROWS}[action]
            to = self.cur + step
            if 0 <= to < len(self.items):
                self.cur = to
            elif step > 0 and self.cur // GRID_COLS < (len(self.items) - 1) // GRID_COLS and action == "down":
                self.cur = len(self.items) - 1  # a shorter last row: the last card
            return
        d = {"up": -1, "down": 1, "prevPage": -1, "nextPage": 1}[action]
        if action in ("prevPage", "nextPage"):
            self.list.page_move(d)
        else:
            self.list.move(d)
        e = self.list.current()
        if e is not None and e.data.get("kind") == "hour":  # an hour row is a label: on to the broadcast after (before) it
            before = self.list.cursor
            self.list.move(d)
            e = self.list.current()
            if e is None or e.data.get("kind") == "hour":  # the first row at the top: the broadcast under it
                self.list.cursor = before
                self.list.move(-d)

    # --- the timer ---
    def _plan(self):
        d = self.current()
        if d is None:
            return
        if len(d["alts"]) > 1:  # which channel first: nothing is planned before the choice, and the plan call is still per broadcast
            self._choose, self._now, self._pending = d["alts"], None, None
            self.dialog = self._ask_dlg = dialog.Dialog.choice("Record on which channel?", [facts.text(a["service"]) + (u"  (REC)" if a["planned"] else u"") for a in d["alts"]])
            self._changed()
            return
        self._plan_one(d)

    def _plan_one(self, d):
        if d.get("planned"):
            self.dialog = dialog.Dialog.message("Record", ["A recording is planned already", d["t"]])
            self._changed()
            return
        gen = self._gen
        body = {"serviceReference": d["ref"], "serviceName": d["service"], "name": d["t"], "begin": d["start"], "end": d["end"], "eventId": d.get("id") or 0}

        def got(r):
            if gen != self._gen or self.closed:
                return
            plan = (r.data or {}).get("plan") if r.ok else None
            if not r.ok or not isinstance(plan, dict) or not plan.get("id"):
                self.state = states.for_result(r) if not r.ok else states.State(states.ERROR)
            else:
                self._pending, self._now, self._choose = plan["id"], None, None
                self.dialog = self._ask_dlg = dialog.Dialog.plan("Record this broadcast", self._plan_lines(d, plan), green="Plan recording")
            self._changed()
        self.net.post(net.API + b"/timers/plan", body, got)

    def _plan_lines(self, d, plan):
        """What the plan says, in words: the title, the channel, the recording's times with the margins, the warnings it has words for."""
        after = ((plan.get("changes") or [{}])[0] or {}).get("after") or {}
        begin, end = int(after.get("recordBegin") or d["start"]), int(after.get("recordEnd") or d["end"])
        lines = [dialog.Fmt("Record: %s", d["t"]), d["service"],
                 dialog.Fmt("Broadcast %s - %s", facts.clock_text(d["start"], self.clock(), self.localtime), facts.clock_text(d["end"], self.clock(), self.localtime)),
                 dialog.Fmt("Recording %s - %s", facts.clock_text(begin, self.clock(), self.localtime), facts.clock_text(end, self.clock(), self.localtime))]
        for w in plan.get("warnings") or []:
            code, params = (w or {}).get("code"), (w or {}).get("params") or {}
            if code not in WARNINGS:
                continue
            msgid, field = WARNINGS[code]
            val = params.get(field)
            names = u", ".join(facts.text(x.get("name")) for x in val if isinstance(x, dict)) if isinstance(val, list) else facts.text(val)
            lines.append(dialog.Fmt(msgid, names))
        return lines

    def dialog_done(self, result):
        if self.delivering is not None and self.delivering is not self._ask_dlg:
            return  # the result of another dialog (the key help, a message, a superseded question): it answers nothing here
        now, self._now = self._now, None
        if now is not None:
            if result is not None and result[0] == dialog.OK and result[1] is not None:
                if result[1] == 0:
                    self.native = ("zap", now.get("ref") or "", now.get("service") or "")
                    self._changed()
                else:
                    self._plan()
            return
        alts, self._choose = self._choose, None
        if alts is not None:
            if result is not None and result[0] == dialog.OK and result[1] is not None and 0 <= result[1] < len(alts):
                self._plan_one(alts[result[1]])
            return
        token, self._pending = self._pending, None
        if not token or result is None or result[0] != dialog.OK:
            return
        gen = self._gen

        def got(r):
            if gen != self._gen or self.closed:
                return
            if r.ok:
                self.start()  # the broadcast is *planned* now: read the evening again
            else:
                self.state = states.for_result(r)
                self._changed()
        self.net.post(net.API + b"/plans/" + net.to_bytes(token) + b"/apply", {}, got)

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

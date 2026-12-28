# -*- coding: utf-8 -*-
# The page *Recordings* (`library/tv/recordings`, rc104/rc105; review findings F-104 and F-109): the recordings of this box as a
# place to find what has no poster. It is no second Library (that shows films and series with posters, the box as one
# source): two tabs. There is no clean-up tab and no marks (A2): the only trash action is the single recording under the cursor, with
# its preview; bulk housekeeping is the web's.
#   Not matched  the recordings no film or series was matched to
#   All          one row per title: a title with several recordings is a row that OK opens (how many recordings, how many not seen),
#                a title with exactly one is that recording's own row (A3)
# In the lists of recordings OK plays (continues where it stopped); MENU: from the beginning, seen / not seen, the trash.
from __future__ import print_function

import re
import time

from ._imp import common, dialog, facts, keys, listdetail, net, states, texts
from .actions import Actions

LABELS = {"play": "Play", "continue": "Continue", "restart": "Start from the beginning", "seen": "Mark as seen", "unseen": "Mark as unseen", "trash": "Move to the trash"}
TABS = (("unmatched", "Unmatched"), ("all", "All"))
CAP = 300  # the backend sends the newest 300 recordings of the box
DEFAULT_TAB_ID = "all"
DEFAULT_TAB = [t[0] for t in TABS].index(DEFAULT_TAB_ID)  # chosen by its id, not by a position


def _u(x):
    """Text from what gettext gave: UTF-8 bytes on Python 2 (enigma2), text on 3. Composed only from text, so `più` and `Weboberfläche`
    never meet an ASCII decode (A5r)."""
    return x.decode("utf-8") if isinstance(x, bytes) else x


def size_text(n):
    n = int(n or 0)
    if n <= 0:
        return u""
    if n >= 10 ** 9:
        return u"%.1f GB" % (n / 1e9)
    return u"%d MB" % max(1, n // 10 ** 6)


_EPISODE = re.compile(r"^\s*[Ss](\d+)\s*[Ee](\d+)\b")


def _episode_numbers(text):
    """(season, episode) of a label at the start of `text` (`S8E17` and `S08E17` are the same), or None."""
    m = _EPISODE.match(text or u"")
    return (int(m.group(1)), int(m.group(2))) if m else None


class RecordingsPage(object):
    keys_page = "recordings"

    def __init__(self, net_, descriptor, on_change=None, clock=None, localtime=time.localtime, lang="en", translate=None):
        self.net = net_
        self.desc = descriptor or {}
        self._tr = facts.texty(translate)  # text whatever the box's gettext gives (bytes on Python 2)
        self.clock = clock or time.time
        self.localtime = localtime
        self.list = listdetail.ListDetail([], page=8)
        self.state = None
        self.dialog = None
        self.closed = False
        self.box = ""
        self.items = []  # the recordings as the backend gave them (dicts), newest first
        self.total = None  # all recordings the backend counted before its cut (A5); None: an old backend that sends none; falls with every confirmed trash
        self.capped = False  # an old backend sent no total and a full 300: the evidence that the list is a cut (kept after a trash)
        self.tab = DEFAULT_TAB  # opens on *All*: series as titles first, then their episodes (owner 2026-12-10)
        self.group = None  # the title opened in the tab *All*
        self._memory = {}  # tab -> (the open title, the key of the row) when the tab was left
        self._on_change = on_change
        self._gen = 0
        self._choose = None  # (the recording or None, [ids]) while the menu is open
        self._choose_dlg = None  # the dialog `_choose` belongs to: only its own result answers it (N-01)
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)
        self.actions = Actions(net_, self._changed, on_unmarked=self._unmarked, on_gone=self._gone, on_marked=self._marked)

    def _changed(self):
        if self.actions.state is not None:
            self.state = self.actions.state
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self.actions.closed = True
        self._gen += 1

    @property
    def tab_id(self):
        return TABS[self.tab][0]

    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        self.net.get(net.to_bytes(self.desc.get("source") or "/api/v1/library/tv/recordings"), None, lambda r: self._got(gen, r))

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.state = states.for_result(r)
        else:
            self.box = facts.text(r.data.get("box"))
            self.items = [d for d in r.data.get("items") or [] if isinstance(d, dict) and d.get("k")]
            t = r.data.get("total")
            self.total = t if isinstance(t, int) and not isinstance(t, bool) and t >= 0 else None
            self.capped = self.total is None and len(self.items) >= CAP
            self._rebuild()
            self.state = None if self.items else states.empty()
        self._changed()

    # --- the lists of the tabs ---
    def _when(self, ts):
        """`20:15` today, `24.11. 20:15` this year, `24.11.25 20:15` before (a recording of last August is not this August's)."""
        if not ts:
            return u""
        t, n = self.localtime(int(ts)), self.localtime(self.clock())
        text = facts.clock_text(int(ts), self.clock(), self.localtime)
        if t.tm_year != n.tm_year:
            text = u"%02d.%02d.%02d %02d:%02d" % (t.tm_mday, t.tm_mon, t.tm_year % 100, t.tm_hour, t.tm_min)
        return text

    def _state_text(self, d, tr):
        w = int(d.get("w") or 0)
        if w == 2:
            return tr("Seen")
        if w == 1:
            return tr("Resume at %d%%") % int(d.get("p") or 0) if d.get("p") else tr("Continue")
        return tr("Not seen")

    def _shown(self):
        """The recordings of the open tab (and group), in the order the tab shows them."""
        if self.tab_id == "unmatched":
            return [d for d in self.items if d.get("u")]
        if self.group is not None:
            return [d for d in self.items if self._group_of(d) == self.group]
        return []

    def _group_of(self, d):
        return d.get("g") or d.get("t") or u""

    def _groups(self):
        """[(title, [recordings])] of the tab *All*, the one with the newest recording first."""
        out, order = {}, []
        for d in self.items:
            g = self._group_of(d)
            if g not in out:
                out[g] = []
                order.append(g)
            out[g].append(d)
        return [(g, out[g]) for g in order]  # self.items is newest first, so the groups are

    @staticmethod
    def _episode_name(d):
        """The title of the episode without the series' name and the episode label the guide put in front (`Show - S08E17 - Name`)."""
        t = facts.text(d.get("t"))
        for lead in (d.get("g"), d.get("e")):
            lead = facts.text(lead) if lead else u""
            if lead and t.lower().startswith(lead.lower()):
                t = t[len(lead):].lstrip(u" -\u2013:")
        label = _episode_numbers(facts.text(d.get("e")))
        if label is not None and _episode_numbers(t) == label:  # the same episode with other zero padding (F-117)
            t = _EPISODE.sub(u"", t, count=1).lstrip(u" -\u2013:")
        return t

    def _title_of(self, d):
        """The row's title: the series and the episode label (`Show  S08E17`) in a flat list, the label and the episode's name inside a title."""
        t = facts.text(d.get("t"))
        g, e = facts.text(d.get("g")), facts.text(d.get("e"))
        if not (g and e):
            return t
        if self.tab_id == "all" and self.group is not None:
            name = self._episode_name(d)
            return u"%s  %s" % (e, name) if name else e
        return u"%s  %s" % (g, e)

    def _entry(self, d):
        tr = self._tr
        title = self._title_of(d)
        parts = [self._when(d.get("ts")), facts.text(self._state_text(d, tr))]
        if d.get("sz"):
            parts.append(size_text(d["sz"]))
        side = list(parts)
        if d.get("u"):
            side.append(facts.text(tr("Not matched to a film or series")))
        return listdetail.Entry(title, u"  ·  ".join(x for x in parts if x), side_title=facts.text(d.get("t")), side_text=u"\n".join(x for x in side if x), data=d)

    def _group_entry(self, g, recs):
        tr = self._tr
        unseen = len([d for d in recs if int(d.get("w") or 0) != 2])
        line = tr("1 recording") if len(recs) == 1 else tr("%d recordings") % len(recs)
        if unseen:
            line = u"%s  ·  %s" % (line, tr("%d not seen") % unseen)
        total = size_text(sum(int(d.get("sz") or 0) for d in recs))
        side = [line] + ([total] if total else []) + [self._when(recs[0].get("ts"))]
        cover = next((d.get("i") for d in recs if d.get("i")), None)  # the cover file of the newest recording that has one stands for the title
        data = {"kind": "group", "group": g, "k": u"group:" + g}
        if cover:
            data["i"] = cover
        return listdetail.Entry(facts.text(g), line, side_title=facts.text(g), side_text=u"\n".join(x for x in side if x), data=data)

    def _rebuild(self, keep=None):
        cur = self.current() if keep is None else None  # keep=False: no cursor to keep
        if self.tab_id == "all" and self.group is None:
            # a title with exactly one recording is that recording's row, not a group of one (A3)
            entries = [self._entry(r[0]) if len(r) == 1 else self._group_entry(g, r) for g, r in self._groups()]
        else:
            entries = [self._entry(d) for d in self._shown()]
        if not entries and self.items:  # an empty tab says so
            entries = [listdetail.Entry(self._tr("Nothing here"), "", data={"kind": "empty", "k": u"empty"})]
        self.list.set_entries(entries)
        if cur is not None:
            for i, e in enumerate(entries):
                if e.data.get("k") == cur.get("k"):
                    self.list.cursor = i
                    break
        self.list.rev += 1

    def set_tab(self, i):
        if i < 0 or i >= len(TABS) or i == self.tab:
            return
        cur = self.current()
        self._memory[self.tab] = (self.group, cur.get("k") if cur else None)  # each tab keeps its open title and its row (F-118)
        self.tab = i
        self.group, key = self._memory.get(i, (None, None))
        if self.group is not None and not self._shown():
            self.group, key = None, None
        self._rebuild(keep=False)
        self.list.cursor = 0
        for n, e in enumerate(self.list.entries):
            if key is not None and e.data.get("k") == key:
                self.list.cursor = n
                break
        self._changed()

    def can_go_up(self):
        """EXIT inside a title of the tab *All* goes back to the titles (the screen asks before it closes)."""
        return self.group is not None or self.actions.state is not None  # an action error is dropped first

    # --- what the screen shows ---
    def heading(self, translate=None):
        return facts.text(texts.text("tv.page.recordings", translate)) + ((u"  ›  " + self.box) if self.box else u"") + ((u"  ›  " + facts.text(self.group)) if self.group else u"")

    def tab_rows(self, translate=None):
        tr = translate or self._tr
        return [(tr(label),) for _, label in TABS], self.tab

    def rows(self, translate=None):
        return self.list.rows()

    def side(self, translate=None):
        return self.list.side()

    def cap_note(self, tr):
        """What the list holds when the backend cut it (A5): the newest 300 of what the index captured. An old backend sends
        no total: then only the cap is explained, no denominator is invented."""
        shown = len(self.items)
        if self.total is not None:
            if self.total <= shown:
                return u""
            return (_u(tr("%d of %d indexed recordings")) % (shown, self.total)) + u" \u00b7 " + _u(tr("newest first"))
        if self.capped:
            return _u(tr("Up to %d recordings, newest first")) % CAP
        return u""

    def status_line(self, translate=None):
        tr = translate or self._tr
        n = len([e for e in self.list.entries if e.data.get("kind") != "empty"])  # the note of an empty tab is no recording
        if self.tab_id == "all" and self.group is None:
            line = (_u(tr("1 title")) if n == 1 else _u(tr("%d titles")) % n) if n else u""
        else:
            line = (_u(tr("1 recording")) if n == 1 else _u(tr("%d recordings")) % n) if n else u""
        cap = self.cap_note(tr)
        return (line + u"  \u00b7  " + cap) if (line and cap) else (line or cap)

    def _state_labels(self, translate=None):
        """The bar under an error or an empty list: only the keys that do something now (A3)."""
        tr = translate or self._tr
        labels = {"red": u"", "green": u"", "yellow": u"", "blue": u"", "hint": u""}
        if self.actions.state is not None:  # an action failed: OK and GREEN close the message, or start the playback again
            if self.actions.will_retry():
                labels["green"], labels["hint"] = tr("Try again"), tr("OK Try again | EXIT Back")
            else:
                labels["green"], labels["hint"] = tr("Close"), tr("OK Close | EXIT Back")
        elif self.state.retry:  # the list itself did not load
            labels["hint"] = tr("OK Try again | EXIT Back")
        else:
            labels["hint"] = tr("EXIT Back")
        return labels

    def colour_labels(self, translate=None):
        if self.state is not None:
            return self._state_labels(translate)
        d = self.current()
        if d is not None and d.get("kind") == "group":  # a title row opens; it has nothing to switch and no menu
            labels = common.colour_labels("recordings", translate, hint="OK Open | EXIT Back")
            labels["green"] = labels["blue"] = ""
            return labels
        labels = common.colour_labels("recordings", translate)
        if not self._real(d):  # the note of an empty list, or no row: no action to name
            labels["green"] = labels["blue"] = labels["hint"] = ""
        return labels

    def tick(self):
        pass

    def at_top(self):
        return self.list.cursor == 0

    def current(self):
        e = self.list.current()
        return e.data if e is not None else None

    def cover_ref(self):
        """The picture of the row under the cursor: the recording's own cover file (the backend's `i`, an address of the image
        route), or, for a title row, that of its newest recording that has one; None where there is none or the page shows a state."""
        if self.state is not None:
            return None
        d = self.current()
        i = d.get("i") if d else None
        return i if i and i.startswith(u"/api/v1/library/image?") else None

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action in ("ok", "green") and self.actions.state is not None:  # an action failed: OK closes the message (or tries the playback again)
                self.actions.retry()
                self.state = None
                self._changed()
            elif action == "back" and self.actions.state is not None:  # EXIT only drops the error, never retries
                self.actions.dismiss()
                self.state = None
                self._changed()
            elif action == "ok" and self.state.retry:  # the list itself did not load
                self.start()
            elif action in ("left", "right"):
                self.set_tab(self.tab + (1 if action == "right" else -1))
            elif action == "help":
                self._help()
            return
        d = self.current()
        if action == "back" and self.group is not None:
            g, self.group = self.group, None
            self._rebuild(keep=False)
            names = [e.data.get("group") if e.data.get("kind") == "group" else self._group_of(e.data) for e in self.list.entries]
            self.list.cursor = names.index(g) if g in names else 0
            self._changed()
            return
        if action in ("left", "right"):
            self.set_tab(self.tab + (1 if action == "right" else -1))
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
        elif action == "play" and self._real(d):
            self.actions.play(d["k"])
            return
        elif action == "green" and self._real(d):
            self.actions.box_seen([d["k"]], int(d.get("w") or 0) != 2)
            return
        elif action in ("menu", "blue"):
            self._menu(d)
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    @staticmethod
    def _real(d):
        """A recording (not a title row of the tab *All*, not the note of an empty list)."""
        return d is not None and d.get("kind") not in ("group", "empty")

    def _ok(self, d):
        if d.get("kind") == "empty":
            return
        if d.get("kind") == "group":
            self.group = d["group"]
            self._rebuild(keep=False)
            self.list.cursor = 0
            self._changed()
        else:
            self.actions.play(d["k"])

    def _menu(self, d):
        if not self._real(d):
            return
        ids = ["continue" if int(d.get("w") or 0) == 1 else "play"]
        if int(d.get("w") or 0) == 1:
            ids.append("restart")
        ids.append("unseen" if int(d.get("w") or 0) == 2 else "seen")
        ids.append("trash")
        self._choose = (d, ids)
        self.dialog = self._choose_dlg = dialog.Dialog.choice(d.get("t") or u"", [LABELS[i] for i in ids])
        self._changed()

    def dialog_done(self, result):
        if self._choose is None or (self.delivering is not None and self.delivering is not self._choose_dlg):
            self.actions.dialog_done(result)  # not this menu's result: an action's preview (which checks whose result it is) or a message
            return
        choose, self._choose, self._choose_dlg = self._choose, None, None
        if result is None or result[0] != dialog.OK or result[1] is None:
            return
        d, ids = choose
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

    # --- what the actions report ---
    def _find(self, keys_):
        keys_ = set([keys_] if not isinstance(keys_, (list, tuple, set)) else keys_)
        return [d for d in self.items if d.get("k") in keys_]

    def _marked(self, key):
        for d in self._find(key):
            d["w"] = 2
            d.pop("p", None)
        self._rebuild()

    def _unmarked(self, keys_):
        for d in self._find(keys_):
            d["w"] = 0
            d.pop("p", None)
        self._rebuild()

    def _gone(self, keys_):
        gone = set(d["k"] for d in self._find(keys_))
        self.items = [d for d in self.items if d["k"] not in gone]
        if self.total is not None:  # the box's own count falls with what was really removed (A5r); an old backend's cap evidence stays
            self.total = max(0, self.total - len(gone))
        if self.group is not None and not self._shown():
            self.group = None
        self._rebuild(keep=False)
        self.list.cursor = min(self.list.cursor, max(0, len(self.list.entries) - 1))
        if not self.items:
            self.state = states.empty()

    def _help(self):
        lines = list(keys.help_lines(self.keys_page))
        lines.append(("", "The web interface shows all recordings."))  # the msgid: the screen translates the dialog's lines, once
        self.dialog = dialog.Dialog.message("Keys", lines)
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d or self.actions.take_dialog()

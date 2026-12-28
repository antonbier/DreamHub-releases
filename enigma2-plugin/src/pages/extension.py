# -*- coding: utf-8 -*-
# The page of a declarative extension (N10, docs/PLAN_TV.md stage 6): the
# descriptor `tv/pages` gave (`ext-<id>`, block `month`, source `tv/ext/<id>`),
# filled from that route. Pure controller over the `month` block, the same
# shape as the other pages (`start`, `key`, `rows`...). Read only. Every text
# comes from the extension or its feed: shown as plain text, brought to the
# native `str` so Python 2 never mixes bytes and unicode.
#
# NOT YET OFFERED TO THE BACKEND: `net.BLOCKS` does not name `month` until the
# skin fragment and the screen exist (D1), so `tv/pages` never lists an
# extension page to this plugin and the menu never opens this controller.
from __future__ import print_function

import datetime
import time

from ._imp import common, dialog, facts, keys, month, net, states, texts

BLOCK = "month"


def title_for(descriptor, lang):
    """The page's name in the language `lang` (two letters), else English, else the descriptor's `title`."""
    titles = descriptor.get("titles") or {}
    return facts.native(titles.get(lang) or titles.get("en") or descriptor.get("title") or "")


class ExtensionPage(object):
    keys_page = "month"

    def __init__(self, net_, descriptor, on_change=None, clock=None, localtime=time.localtime, lang="en", translate=None):
        self.net = net_
        self.desc = descriptor or {}
        self.clock = clock or time.time
        self.localtime = localtime
        self.lang = lang
        self._tr = translate or (lambda s: s)  # the words of the day dialog (the weekday, *All day*) in the box's language
        self.month = month.Month(self.clock(), (), localtime)
        self.state = None
        self.dialog = None
        self.closed = False
        self._on_change = on_change
        self._gen = 0

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1
        self.month.set_events([])

    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        source = self.desc.get("source")
        if not source:
            self.state = states.empty()
            self._changed()
            return
        self.net.ext_page(net.to_bytes(source), lambda r: self._got(gen, r))

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.state = states.for_result(r)
            if r.code == "tv_page_unknown":  # paused or removed since the menu was read
                self.state = states.empty()
        else:
            d = r.data
            now = d.get("now")
            if isinstance(now, (int, float)):  # "today" is the box's, not the TV's clock
                self.month.today = month._date(self.localtime(now))
            events = [dict((k, (facts.native(v) if k == "title" else v)) for k, v in e.items()) for e in d.get("events") or [] if isinstance(e, dict)]
            self.month.set_events(events)
            if not d.get("ok", True) and not events:
                self.state = states.State(states.OFFLINE if d.get("code") == "pending" else states.ERROR)
            else:
                self.state = None
        self._changed()

    # --- what the screen shows ---
    def heading(self, translate=None):
        return title_for(self.desc, self.lang)

    def month_heading(self, translate=None):
        return facts.native(self.month.heading(translate))

    def weekday_names(self, translate=None):
        return self.month.weekday_names(translate)

    def weeks(self):
        return self.month.weeks()

    def side(self, translate=None):
        return (facts.native(self.month.day_title(translate)), facts.native(u"\n".join(self.month.day_lines(translate))))

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        return common.colour_labels("month", translate)

    def tick(self):
        pass

    def at_top(self):
        """UP goes on to the header row from the first week of the month on screen."""
        c = self.month.cursor
        return (c - datetime.timedelta(days=7)).month != c.month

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
        m = self.month
        if action == "left":
            m.move_day(-1)
        elif action == "right":
            m.move_day(1)
        elif action == "up":
            m.move_week(-1)
        elif action == "down":
            m.move_week(1)
        elif action in ("prevPage", "chPrev"):
            m.move_month(-1)
        elif action in ("nextPage", "chNext"):
            m.move_month(1)
        elif action == "yellow":
            m.go_today()
        elif action == "ok":
            self.dialog = dialog.Dialog.message(m.day_title(self._tr), m.day_lines(self._tr))
        elif action == "help":
            self._help()
            return
        self._changed()

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

    def dialog_done(self, result):
        pass

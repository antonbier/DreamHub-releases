# -*- coding: utf-8 -*-
# The `list` and `values` pages of a declarative extension (docs/EXTENSION_MANIFEST.md, `tv`): rows of text from a feed
# (a to-do list, the requests of a manager) or a few figures (a plug's power), drawn as the `listdetail` block: the
# rows on the left, the chosen row's text on the right. Read only. Every text comes from the extension or its feed and
# is shown as plain text, brought to the native `str` so Python 2 never mixes bytes and unicode.
from __future__ import print_function

import time

from ._imp import common, dialog, facts, keys, listdetail, net, states
from .extension import title_for


class ExtListPage(object):
    keys_page = "extlist"

    def __init__(self, net_, descriptor, on_change=None, clock=None, localtime=time.localtime, lang="en", translate=None):
        self.net = net_
        self.desc = descriptor or {}
        self.lang = lang
        self._tr = translate or (lambda s: s)
        self.list = listdetail.ListDetail([])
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
            self.state = states.empty() if r.code == "tv_page_unknown" else states.for_result(r)
        else:
            d = r.data
            entries = entries_of(d)
            self.list.set_entries(entries)
            if not d.get("ok", True) and not entries:
                self.state = states.State(states.OFFLINE if d.get("code") == "pending" else states.ERROR)
            elif not entries:
                self.state = states.empty()
            else:
                self.state = None
        self._changed()

    # --- what the screen shows ---
    def heading(self, translate=None):
        return title_for(self.desc, self.lang)

    def rows(self, translate=None):
        return self.list.rows()

    def side(self, translate=None):
        return self.list.side()

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        return common.colour_labels("extlist", translate)

    def tick(self):
        pass

    def at_top(self):
        return self.list.cursor == 0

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
        if action == "up":
            self.list.move(-1)
        elif action == "down":
            self.list.move(1)
        elif action in ("prevPage", "chPrev"):
            self.list.page_move(-1)
        elif action in ("nextPage", "chNext"):
            self.list.page_move(1)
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


def entries_of(d):
    """The rows of a `list` answer, or the figures of a `values` answer, as entries of the list block."""
    out = []
    if d.get("block") == "values":
        for m in d.get("measures") or []:
            if isinstance(m, dict) and m.get("label"):
                label, value = facts.native(m.get("label")), facts.native(m.get("value"))
                out.append(listdetail.Entry(label, value, side_title=label, side_text=value))
        return out
    for r in d.get("rows") or []:
        if isinstance(r, dict) and r.get("title"):
            title, line = facts.native(r.get("title")), facts.native(r.get("line"))
            out.append(listdetail.Entry(title, line, side_title=title, side_text=line))
    return out

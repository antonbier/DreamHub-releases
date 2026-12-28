# -*- coding: utf-8 -*-
# The Apps page (E3): tiles for the pages `tv/pages` names `ext-<id>`, one status line each, OK opens the app's own page
# (a calendar, a switch ...). The page keeps no list of apps: it asks `tv/pages` again when it opens (the status lines
# are data of the backend) and every minute after that. BLUE is *More* (the screen's page menu).
from __future__ import print_function

import time

from ._imp import apps as appsblock, common, dialog, keys, layout, net, states
from . import navigation

REFRESH_EVERY = 60  # seconds between two reads of the pages


class AppsPage(object):
    keys_page = "apps"

    def __init__(self, net_, descriptor=None, on_change=None, clock=None, localtime=time.localtime, lang="en", translate=None):
        self.net = net_
        self.desc = descriptor or navigation.APPS
        self.clock = clock or time.time
        self.localtime = localtime
        self.lang = lang
        self._tr = translate or (lambda s: s)
        self.apps = appsblock.Apps(navigation.apps(), lang)
        self.state = None
        self.dialog = None
        self.open = None  # the descriptor of the app the person chose; the screen takes it
        self.closed = False
        self._on_change = on_change
        self._gen = 0
        self._asked = 0.0

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1

    def start(self):
        self.state = None
        self._gen += 1
        self._asked = self.clock()
        if not len(self.apps):
            self.state = states.empty()
        gen = self._gen
        self.net.pages(lambda r: self._got(gen, r))
        self._changed()

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            if not len(self.apps):
                self.state = states.for_result(r)
                self._changed()
            return  # the tiles stay as they were: the status lines are a courtesy
        pages = r.data.get("pages") or []
        old = self.apps.current().id if self.apps.current() else None
        navigation.apply_answer(r.data, pages)  # like the sign-in: the bar and the TV's flags (Discover in More) follow the new answer (R3-C1)
        layout.LARGE["on"] = navigation.FLAGS["large_text"]
        self.apps = appsblock.Apps(navigation.apps(), self.lang)
        ids = [a.id for a in self.apps.apps]
        if old in ids:
            self.apps.cursor = ids.index(old)
        self.state = None if len(self.apps) else states.empty()
        self._changed()

    def tick(self):
        if not self.closed and self.clock() - self._asked >= REFRESH_EVERY:
            self.start()

    # --- what the screen shows ---
    def rows(self, translate=None):
        return self.apps.rows(translate or self._tr, self.clock(), self.localtime)

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        return common.colour_labels("apps", translate)

    def at_top(self):
        return self.apps.at_top()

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
        a = self.apps
        if action == "left":
            a.move(-1)
        elif action == "right":
            a.move(1)
        elif action == "up":
            a.move(0, -1)
        elif action == "down":
            a.move(0, 1)
        elif action == "ok":
            cur = a.current()
            if cur is not None:
                self.open = cur.descriptor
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

    def take_open(self):
        d, self.open = self.open, None
        return d

    def dialog_done(self, result):
        pass

# -*- coding: utf-8 -*-
# The entry page: signs the TV in (`POST /tv/session`, a PIN when the profile
# has one), asks `tv/pages` with the version handshake and shows the pages as
# tiles. It remembers a PIN-signed token in memory for `pinRememberHours`
# (never on disk) so the PIN is not asked at every opening.
from __future__ import print_function

import time

from ._imp import dialog, keys, layout, states, tiles
from . import navigation

# token and the time it stops counting, in this process only (enigma2 keeps running between openings)
_REMEMBERED = {"token": None, "until": 0}


def forget():
    _REMEMBERED["token"], _REMEMBERED["until"] = None, 0


class MenuPage(object):
    keys_page = "menu"

    def __init__(self, net_, on_change=None, clock=None, can_open=None):
        self.net = net_
        self.clock = clock or time.time
        self.can_open = can_open  # a page this plugin cannot draw (yet) is not a tile
        self.tiles = tiles.Tiles()
        self.state = None
        self.dialog = None
        self.open = None  # the descriptor the person chose; the screen takes it
        self.closed = False
        self._on_change = on_change
        self._pin_title = "Enter the PIN"

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True

    def tick(self):
        pass

    # --- signing in ---
    def start(self):
        self.state = None
        navigation.VIEW["sort"] = "added"  # a new opening starts with the newest
        if self.net.has_token():
            return self._pages()
        if _REMEMBERED["token"] and self.clock() < _REMEMBERED["until"]:
            self.net.set_token(_REMEMBERED["token"])
            return self._pages()
        self.net.session(self._signed_in)

    def _signed_in(self, r):
        if self.closed:
            return
        if r.ok and r.data.get("pin"):
            self.dialog = self._pin_dlg = dialog.Dialog.pin(self._pin_title)
            self._changed()
            return
        if not r.ok:
            if r.code == "pin_wrong":
                self._pin_title = "Wrong PIN"
                self.dialog = self._pin_dlg = dialog.Dialog.pin(self._pin_title)
            else:
                self.state = states.for_result(r)
            self._changed()
            return
        hours = int(r.data.get("pinRememberHours") or 0)
        if hours > 0 and self._asked_pin:
            _REMEMBERED["token"] = r.data.get("token")
            _REMEMBERED["until"] = self.clock() + hours * 3600
        self._pages()

    _asked_pin = False

    _pin_dlg = None  # the PIN question that is open: only its own result answers it (H1)
    delivering = None  # the dialog whose result is being delivered (set by the screen)

    def dialog_done(self, result):
        """The PIN dialog ended."""
        if self.delivering is not None and self.delivering is not self._pin_dlg:
            return  # the key help or a message: it neither sends a PIN nor cancels the question
        if result is None or result[0] != dialog.OK:
            self.state = states.State(states.SIGN_IN, retry=True)
            self._changed()
            return
        self._asked_pin = True
        self.net.session(self._signed_in, pin=result[1])

    # --- the pages ---
    def _pages(self):
        self.net.pages(self._got_pages)

    def _got_pages(self, r):
        if self.closed:
            return
        if not r.ok:
            if r.code == "session":
                forget()
                self.net.set_token(None)
            self.state = states.for_result(r)
            self._changed()
            return
        note = states.for_pages(r.data)
        pages = r.data.get("pages") or []
        if self.can_open is not None:
            pages = [p for p in pages if self.can_open(p)]
        self.tiles = tiles.from_pages(pages)
        navigation.apply_answer(r.data, pages)  # the header row of every page and the TV's flags
        layout.LARGE["on"] = navigation.FLAGS["large_text"]  # the next screen's skin is drawn with the larger small texts
        self.descriptors = dict((p["id"], p) for p in pages)
        if note is not None and not pages:
            self.state = note
        elif not pages:
            self.state = states.State(states.NO_ACCESS, retry=False)
        elif note is not None:
            self.note = note
        if self.state is None and pages and not self._auto_opened:
            # the way in is the start page (the header row shows the other pages on every page)
            self._auto_opened = True
            self.open = self.descriptors.get("home") or pages[0]
        self._changed()

    descriptors = {}
    _auto_opened = False
    note = None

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
        if action == "left":
            self.tiles.move(-1)
        elif action == "right":
            self.tiles.move(1)
        elif action == "ok":
            t = self.tiles.current()
            if t is not None:
                self.open = self.descriptors.get(t.id)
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

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        from ._imp import common
        return common.colour_labels("menu", translate)

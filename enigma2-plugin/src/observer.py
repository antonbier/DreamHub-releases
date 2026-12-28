# -*- coding: utf-8 -*-
# The screen-less observer (docs/PLAN_TV.md, "Playback"): it watches what
# DreamHub started on the box's movie player and tells the backend how far it
# is (POST /api/v1/tv/progress, which forwards to Plex or Jellyfin), every 30
# seconds. The player ends a title with an `evEOF` that repeats about once a
# second: the end counts once. At the end the backend answers the next episode
# and the wait; the observer then asks the page layer for the *Next episode
# in n seconds* dialog (OK now, red cancels).
#
# Pure logic, no enigma2: the glue (observer_glue.py) turns the player's
# events into `event(name)`, reads the position and runs the timer that calls
# `tick()`. Python 2.7 and 3.
from __future__ import print_function

import time

try:
    from . import net as netmod
except (ImportError, ValueError):
    import net as netmod  # noqa: F401  (the tests load the flat modules)

REPORT_EVERY = 30  # seconds between two position reports
GRACE = 5.0  # seconds after the start in which an `end` is the old service going away
EVENTS = ("start", "end", "eof", "info")


class Observer(object):
    def __init__(self, clock=None, every=REPORT_EVERY, grace=GRACE):
        self.clock = clock or time.time
        self.every = every
        self.grace = grace
        self.net = None
        self.ticket = None
        self.duration = 0  # ms, from the backend (0 = unknown)
        # Set once by the glue: a function giving the position in ms (or None) and
        # a function (next_dict, wait_seconds) that shows the next-episode dialog.
        self.position = None
        self.offer = None
        self.on_end = None  # a function(ticket) called once when a title ran to its end (the music queue)
        self.on_stop = None  # a function(ticket) called when the person closed the player (the music queue stops)
        self.ended = False
        self.last_ms = 0
        self._started_at = 0.0
        self._last_report = 0.0
        self.reports = 0  # how many reports were sent (the tests read it)

    # --- the session of one title ---
    def start(self, net_, reply):
        """Called with the answer of `tv/play` (`t`, `duration`, `start`)."""
        if self.ticket is not None and not self.ended:
            self._send("stopped", self.last_ms)  # a title replaced by another one
        self.net = net_
        self.ticket = reply.get("t") or None
        self.duration = int(reply.get("duration") or 0)
        self.last_ms = int(reply.get("start") or 0)
        self.ended = False
        self._started_at = self._last_report = self.clock()
        if self.ticket:
            self._send("start", self.last_ms)

    def replacing(self):
        """The page is about to start another title on the same player: the old one's `end` that arrives before the answer
        of `tv/play` is the replacement, not the person closing the player (found on the One: a skip late in a song stopped the queue)."""
        if self.ticket is not None:
            self._started_at = self.clock()

    def active(self):
        return self.ticket is not None

    def clear(self):
        self.ticket = None
        self.net = None

    # --- what the player says ---
    def event(self, name):
        if self.ticket is None or name not in EVENTS:
            return
        if name == "eof":
            if not self.ended:  # repeated about once a second: counted once
                self.ended = True
                self._end()
        elif name == "end":
            # The service ends: the old one when ours was just started (a few seconds
            # of grace), our own when the person closed the player.
            if self.ended or self.clock() - self._started_at < self.grace:
                return
            self._read()
            self._send("stopped", self.last_ms)
            ticket = self.ticket
            self.clear()
            if self.on_stop is not None:
                try:
                    self.on_stop(ticket)
                except Exception:
                    pass

    def tick(self):
        """Called every few seconds by the glue's timer."""
        if self.ticket is None or self.ended:
            return
        now = self.clock()
        if now - self._last_report < self.every:
            return
        self._last_report = now
        self._read()
        self._send("progress", self.last_ms)

    # --- inside ---
    def _read(self):
        if self.position is None:
            return
        try:
            ms = self.position()
        except Exception:
            return
        if ms is not None and ms >= 0:
            self.last_ms = int(ms)

    def _send(self, state, ms, on_done=None):
        if self.net is None or self.ticket is None:
            return
        self.reports += 1
        self.net.post(netmod.API + b"/tv/progress", {"t": self.ticket, "ms": int(ms), "state": state}, on_done or (lambda r: None))

    def _end(self):
        offer = self.offer

        def got(r):
            if not r.ok or offer is None:
                return
            nxt = (r.data or {}).get("next")
            if nxt and nxt.get("k"):
                try:
                    offer(nxt, int((r.data or {}).get("wait") or 10))
                except Exception:
                    pass
        # The title is over: later events of this ticket mean nothing (`ended`);
        # a new `start` (the next episode) opens the next session.
        self._send("end", self.duration or self.last_ms, got)
        if self.on_end is not None:
            try:
                self.on_end(self.ticket)
            except Exception:
                pass


OBSERVER = Observer()


def play(net_, key, on_error=None, start=None, observer=None):
    """Starts `key` through the backend and, when the box's player runs it, hands the
    ticket to the observer. `on_error(Result)` gets a failure."""
    obs = observer or OBSERVER
    body = {"key": key}
    if start is not None:
        body["start"] = int(start)

    def got(r):
        if r.ok:
            obs.start(net_, r.data or {})
        elif on_error is not None:
            on_error(r)
    net_.post(netmod.API + b"/library/tv/play", body, got)

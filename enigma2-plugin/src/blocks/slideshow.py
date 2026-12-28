# -*- coding: utf-8 -*-
# The slideshow block (N11, docs/PLAN_TV.md stage 7, optional package *Photos*):
# the pictures of one album, which one is on screen, when the next one comes and
# which pictures to hold. Pure model over the items `tv/photos/{id}` sends (`id`,
# `title`, `taken`, `url`); no enigma2 and no layout. What it draws is untested
# until D1 (the skin fragment is written there). Python 2.7 and 3.
#
# Memory (T-D13): a picture the screen shows is a decoded bitmap, so at most
# `window` pictures are held (the current one, the next two and the one before:
# 4), never the album. The window is cut to what memguard allows (`resize`), and
# 0 means no pictures at all. An album is cut at MAX_ITEMS.
from __future__ import print_function

import random

WIDGETS = ("photo_back", "photo", "caption")
MAX_ITEMS = 1000
WINDOW = 4
MIN_INTERVAL = 3
MAX_INTERVAL = 60
SKIP = 10
DEFAULT_INTERVAL = 8
PLAYING = "Playing"
PAUSED = "Paused"


class Plan(object):
    def __init__(self, load, release):
        self.load = load  # item indexes to load, most important first
        self.release = release  # item indexes to give back, oldest first

    def __repr__(self):
        return "Plan(load=%r, release=%r)" % (self.load, self.release)


def clamp_interval(n):
    try:
        n = int(n)
    except (TypeError, ValueError):
        return DEFAULT_INTERVAL
    return max(MIN_INTERVAL, min(MAX_INTERVAL, n))


class Slideshow(object):
    def __init__(self, items=(), interval=DEFAULT_INTERVAL, window=WINDOW, loop=True, rand=None):
        self.interval = clamp_interval(interval)
        self.window = max(0, min(WINDOW, int(window)))
        self.loop = loop
        self.random = rand or random.Random()
        self.playing = True
        self.shuffled = False
        self.items = []
        self.pos = 0  # the place in `order`
        self.order = []  # item indexes in the order shown
        self._held = []  # item indexes with a picture, oldest first
        self._shown_at = None
        self.set_items(items)

    # --- the album ---
    def set_items(self, items):
        self.items = [i for i in list(items)[:MAX_ITEMS] if isinstance(i, dict) and i.get("url")]
        self.pos = 0
        self._held = []
        self._shown_at = None
        self._reorder(None)

    def add_items(self, more):
        """The next page of the album; the cap holds, the picture on screen stays."""
        room = MAX_ITEMS - len(self.items)
        add = [i for i in list(more)[:max(0, room)] if isinstance(i, dict) and i.get("url")]
        if not add:
            return 0
        first = len(self.items)
        self.items.extend(add)
        # New pictures follow in the order; a shuffle puts them after the shown ones in a random order.
        new = list(range(first, len(self.items)))
        if self.shuffled:
            self.random.shuffle(new)
        self.order.extend(new)
        return len(add)

    def __len__(self):
        return len(self.items)

    def _reorder(self, keep):
        n = len(self.items)
        order = list(range(n))
        if self.shuffled and n > 1:
            self.random.shuffle(order)
            if keep is not None and keep in order:  # the picture on screen stays first
                order.remove(keep)
                order.insert(0, keep)
        self.order = order
        self.pos = order.index(keep) if keep is not None and keep in order else 0

    # --- what is on screen ---
    @property
    def index(self):
        """The item index of the picture on screen (-1 when there is none)."""
        return self.order[self.pos] if self.order else -1

    def current(self):
        return self.items[self.index] if self.items else None

    def number_text(self):
        """`3 / 55`, numbers only."""
        return "%d / %d" % (self.pos + 1, len(self.items)) if self.items else ""

    def state_text(self):
        return PLAYING if self.playing else PAUSED

    def caption(self):
        c = self.current()
        return (c.get("title") or "") if c else ""

    # --- moving ---
    def _go(self, pos):
        self.pos = pos
        self._shown_at = None  # the interval starts again when the new picture is on screen

    def next(self):
        """The next picture. At the end it wraps (loop) or stops playing; returns whether it moved."""
        if not self.order:
            return False
        if self.pos + 1 < len(self.order):
            self._go(self.pos + 1)
            return True
        if self.loop and len(self.order) > 1:
            self._go(0)
            return True
        self.playing = False
        return False

    def prev(self):
        if not self.order:
            return False
        if self.pos > 0:
            self._go(self.pos - 1)
            return True
        if self.loop and len(self.order) > 1:
            self._go(len(self.order) - 1)
            return True
        return False

    def skip(self, d):
        """Ten pictures (or `d`) on or back: wraps in a loop, else stops at the ends. Returns whether it moved."""
        if not self.order:
            return False
        n = len(self.order)
        pos = (self.pos + d) % n if self.loop else max(0, min(n - 1, self.pos + d))
        if pos == self.pos:
            return False
        self._go(pos)
        return True

    def toggle_play(self):
        self.playing = not self.playing
        self._shown_at = None
        return self.playing

    def toggle_shuffle(self):
        self.shuffled = not self.shuffled
        self._reorder(self.index if self.order else None)
        return self.shuffled

    def shown(self, now):
        """The picture is on screen at `now`: the interval counts from here (a slow download never eats it)."""
        if self._shown_at is None:
            self._shown_at = now

    def expire(self, now):
        """The picture on screen has had its time (it could not be shown): the next tick moves on."""
        self._shown_at = now - self.interval

    def tick(self, now):
        """Once a second: moves on when the picture has been shown for the interval. Returns whether it moved."""
        if not self.playing or self._shown_at is None or not self.order:
            return False
        if now - self._shown_at < self.interval and now >= self._shown_at:  # a clock that went back moves on too
            return False
        return self.next()

    def near_end(self, margin=8):
        """The album has fewer than `margin` pictures left: the page asks for the next part."""
        return bool(self.items) and self.pos >= len(self.order) - margin

    # --- the window of held pictures ---
    def wanted(self):
        """The item indexes that should have a picture: the one on screen, the next two, the one before; at most `window`."""
        if not self.order or self.window <= 0:
            return []
        n = len(self.order)
        out = []
        for d in (0, 1, 2, -1):
            p = self.pos + d
            if self.loop:
                p %= n
            if 0 <= p < n and self.order[p] not in out:
                out.append(self.order[p])
        return out[: self.window]

    def plan(self):
        """Move the window to the picture on screen: what to load and what to give back, oldest first. Give back first."""
        want = self.wanted()
        keep = set(want)
        release = [i for i in self._held if i not in keep]
        self._held = [i for i in self._held if i in keep]
        load = [i for i in want if i not in self._held]
        self._held.extend(load)
        return Plan(load, release)

    def held(self):
        return list(self._held)

    def resize(self, window):
        """memguard gave a new window: the item indexes to give back at once, oldest first."""
        self.window = max(0, min(WINDOW, int(window)))
        keep = set(self.wanted())
        gone = [i for i in self._held if i not in keep]
        self._held = [i for i in self._held if i in keep]
        return gone

    def clear(self):
        """Close the show: everything to give back."""
        gone = list(self._held)
        self._held = []
        return gone

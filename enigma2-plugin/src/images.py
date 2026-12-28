# -*- coding: utf-8 -*-
# The window of pictures of a TV grid (docs/PLAN_TV.md, "Memory rules"): pure
# logic that says which card's picture to load and which to give back while
# the person pages. It holds no pixmaps itself; the grid block loads and drops
# them as told. Written for Python 2.7 and 3.
#
#   * the cards are cut into pages of `page` cards (the grid's visible count);
#   * the wanted pictures are the visible page first, then the next page, then
#     the page before, cut at `size` (the memguard's window, 48 at most);
#   * everything held that is not wanted is given back, the oldest first;
#   * the caller drops the `release` list first and loads the `load` list
#     after, so the number held never goes above `size`, not even in between.
from __future__ import print_function

from collections import OrderedDict


class Plan(object):
    def __init__(self, load, release):
        self.load = load  # card indexes to load, most important first
        self.release = release  # card indexes to give back, oldest first

    def __repr__(self):
        return "Plan(load=%r, release=%r)" % (self.load, self.release)


class Window(object):
    def __init__(self, page=16, size=48, poster_w=240):
        self.page = max(1, int(page))
        self.size = max(0, int(size))
        self.poster_w = poster_w
        self._held = OrderedDict()  # index -> None, in the order they were asked for

    @property
    def held(self):
        return list(self._held)

    def __len__(self):
        return len(self._held)

    def wanted(self, cursor, total):
        """The indexes that should have a picture with the cursor on card
        `cursor` of `total`, most important first, at most `size`."""
        if total <= 0 or self.size <= 0:
            return []
        cursor = min(max(0, int(cursor)), total - 1)
        start = (cursor // self.page) * self.page

        def span(a, b):
            return list(range(max(0, a), min(total, b)))

        visible = span(start, start + self.page)
        ahead = span(start + self.page, start + 2 * self.page)
        # The page before is cut from the far end: its last cards are the nearest.
        behind = list(reversed(span(start - self.page, start)))
        order = visible + ahead + behind
        return order[: self.size]

    def plan(self, cursor, total):
        """Move the window to `cursor` and say what to load and give back."""
        want = self.wanted(cursor, total)
        keep = set(want)
        release = [i for i in self._held if i not in keep]
        for i in release:
            del self._held[i]
        load = [i for i in want if i not in self._held]
        for i in load:
            self._held[i] = None
        return Plan(load, release)

    def resize(self, size, poster_w=None):
        """The memguard gave a new window (and maybe a new poster width):
        the indexes to give back at once, oldest first. A new width means
        every held picture is of the wrong size and goes; the next plan()
        loads them again."""
        self.size = max(0, int(size))
        if poster_w is not None and poster_w != self.poster_w:
            self.poster_w = poster_w
            gone = list(self._held)
            self._held.clear()
            return gone
        gone = []
        while len(self._held) > self.size:
            index, _ = self._held.popitem(last=False)
            gone.append(index)
        return gone

    def release_all(self):
        """Closing the screen: everything goes."""
        gone = list(self._held)
        self._held.clear()
        return gone

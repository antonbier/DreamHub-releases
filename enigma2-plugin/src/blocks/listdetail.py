# -*- coding: utf-8 -*-
# The listdetail block: a list on the left, a picture and text right of it
# (the guide's layout; the series page's episodes). Pure model over entries
# the caller builds: (title, subtitle, detail title, detail text). A filter
# (a predicate over an entry's `data`) hides entries without losing them.
from __future__ import print_function

WIDGETS = ("list_panel", "side_panel", "list", "side_title", "side_text", "seasons")


class Entry(object):
    def __init__(self, title, subtitle="", side_title=None, side_text="", data=None):
        self.title = title
        self.subtitle = subtitle
        self.side_title = title if side_title is None else side_title
        self.side_text = side_text
        self.data = data if data is not None else {}


class ListDetail(object):
    def __init__(self, entries=(), page=10):
        self.all = list(entries)
        self.entries = list(self.all)
        self.page = page
        self.cursor = 0
        self.filter = None
        self.rev = 0

    def __len__(self):
        return len(self.entries)

    def set_entries(self, entries):
        self.all = list(entries)
        self._apply(None)

    def add(self, entries):
        """More entries at the end (the next page of a long list); the cursor stays where it is."""
        keep = self.current()
        self.all.extend(entries)
        pred = self.filter
        self.entries = [e for e in self.all if pred is None or pred(e.data)]
        if keep in self.entries:
            self.cursor = self.entries.index(keep)
        self.rev += 1

    def set_filter(self, predicate):
        """Show only the entries whose data the predicate accepts; the cursor stays on its entry when that is still shown."""
        self.filter = predicate
        self._apply(self.current())

    def _apply(self, keep):
        pred = self.filter
        self.entries = [e for e in self.all if pred is None or pred(e.data)]
        self.cursor = self.entries.index(keep) if keep in self.entries else max(0, min(self.cursor, len(self.entries) - 1))
        if keep is None:
            self.cursor = 0
        self.rev += 1

    def move(self, d):
        if self.entries:
            self.cursor = max(0, min(len(self.entries) - 1, self.cursor + d))

    def page_move(self, d):
        self.move(d * self.page)

    def current(self):
        return self.entries[self.cursor] if self.entries else None

    def rows(self):
        return [(e.title, e.subtitle) for e in self.entries]

    def side(self):
        e = self.current()
        return (e.side_title, e.side_text) if e else ("", "")

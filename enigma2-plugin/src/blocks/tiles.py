# -*- coding: utf-8 -*-
# The tiles block: a row of big tiles with a hint line (the main menu of the
# TV screens, later the start page). Pure model: entries, cursor, hint.
from __future__ import print_function

from ._imp import texts

WIDGETS = ("tiles", "tile_hint")


class Tile(object):
    def __init__(self, id, title, icon="", hint="", titles=None):
        self.id = id
        self.titles = titles or {}  # an extension names its page in several languages: {"en": ..., "de": ...}
        self.title = title  # a code of the backend (tv.page.mediathek) or a plain name
        self.icon = icon
        self.hint = hint


class Tiles(object):
    def __init__(self, tiles=()):
        self.tiles = list(tiles)
        self.cursor = 0

    def __len__(self):
        return len(self.tiles)

    def move(self, d):
        """left/right: stops at the ends (no wrap, so the end is felt)."""
        if self.tiles:
            self.cursor = max(0, min(len(self.tiles) - 1, self.cursor + d))

    def current(self):
        return self.tiles[self.cursor] if self.tiles else None

    def rows(self, translate=None):
        """The list source: one row of text per tile (titles through the codes)."""
        return [(texts.text(t.title, translate),) for t in self.tiles]

    def hint(self, translate=None):
        t = self.current()
        return texts.text(t.hint, translate) if t and t.hint else ""


# one line under the row of tiles: what the page behind the focused tile is for
HINTS = {"home": "tv.hint.home", "mediathek": "tv.hint.mediathek", "tonight": "tv.hint.tonight", "boxes": "tv.hint.boxes",
         "music": "tv.hint.music", "photos": "tv.hint.photos", "settings": "tv.hint.settings"}


def from_pages(pages):
    """The descriptor list of `tv/pages` as tiles, in the menu order the backend gave."""
    return Tiles([Tile(p["id"], p.get("title", p["id"]), p.get("icon", ""), hint=HINTS.get(p["id"], ""), titles=p.get("titles")) for p in pages])

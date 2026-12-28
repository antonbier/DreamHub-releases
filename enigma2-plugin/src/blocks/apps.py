# -*- coding: utf-8 -*-
# The apps block (E3): tiles of the apps `tv/pages` names (`ext-<id>`) with one status line each, and the words for
# an app's status code (shared by the Apps page and the start page's tiles). Pure model, no enigma2. The plugin keeps
# no list of apps: a tile is whatever the backend's page descriptor says (titles per language, an icon name, `app`).
from __future__ import print_function

import time

from ._imp import facts

WIDGETS = ("apps",)

COLS = 4  # tiles in a row (the mock's 228 px wide tiles, doubled)


def title_of(d, lang):
    """The tile's name: the language of the TV, else English, else the descriptor's `title`, else its id."""
    titles = d.get("titles") or {}
    return facts.native(titles.get(lang) or titles.get("en") or d.get("title") or d.get("id") or "")


def status_text(status, translate=None, now=None, localtime=time.localtime):
    """The one line of an app's status (codes and data, the words are here); '' for nothing to say. `text` and `at`
    are the app's data: plain text, brought to the native string."""
    tr = translate or (lambda s: s)
    if not isinstance(status, dict):
        return ""
    code = status.get("code") or ""
    text = facts.native(status.get("text"))
    if code == "next":
        at = status.get("at")
        when = facts.clock_text(int(at), now, localtime) if isinstance(at, (int, float)) else ""
        return facts.text(tr("Next: %s")) % (u"%s  %s" % (facts.text(when), facts.text(text))).strip() if (text or when) else ""
    if code == "none":
        return facts.native(tr("No events"))
    if code == "on":
        return facts.text(tr("On")) + (u"  " + facts.text(text) if text else u"")
    if code == "off":
        return facts.native(tr("Off"))
    if code == "count":
        return facts.text(tr("%s on")) % facts.text(text)
    if code == "text":
        return text
    if code in ("offline", "pending"):
        return facts.native(tr("Not reachable" if code == "offline" else "Reading ..."))
    return ""


class App(object):
    def __init__(self, descriptor, lang="en"):
        self.id = descriptor.get("id") or ""
        self.descriptor = descriptor
        self.title = title_of(descriptor, lang)
        self.icon = descriptor.get("icon") or ""
        self.block = descriptor.get("block") or ""
        self.status = (descriptor.get("app") or {}).get("status") or {}
        self.start = bool((descriptor.get("app") or {}).get("start"))


class Apps(object):
    """The tiles of the Apps page: three to a row, the cursor moves like a grid and stops at the ends."""

    def __init__(self, descriptors=(), lang="en"):
        self.apps = [App(d, lang) for d in descriptors]
        self.cursor = 0

    def __len__(self):
        return len(self.apps)

    def move(self, dx, dy=0):
        n = len(self.apps)
        if not n:
            return
        c = self.cursor + dx + dy * COLS
        if dx:
            c = max(0, min(n - 1, c))
        elif 0 <= c < n:
            pass
        else:
            c = self.cursor  # UP from the first row is the bar's (the screen decides), DOWN from the last row stays
        self.cursor = c

    def current(self):
        return self.apps[self.cursor] if self.apps else None

    def at_top(self):
        return self.cursor < COLS

    def rows(self, translate=None, now=None, localtime=time.localtime):
        """The list source: (name, status line, "") per tile (the third text paints the tile)."""
        return [(a.title, status_text(a.status, translate, now, localtime), "") for a in self.apps]

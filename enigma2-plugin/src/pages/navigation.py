# -*- coding: utf-8 -*-
# The menu bar of every page (E3): Start, Mediathek, Other boxes, Apps, Settings, with the digits 1 to 5. UP from the top
# of a page reaches it, LEFT / RIGHT choose, OK opens, the digits jump. Photos and Music are no part of the bar: they
# open from the Start page and the Mediathek (the *More* list). *Apps* is not a page of the backend: it is the plugin's
# own list of the pages the backend names `ext-<id>` (no list of apps is kept here; the manifests decide).
# The overview (menu page) learns the list when it asks `tv/pages`; every page screen reads it. Module state on
# purpose: a few descriptors, no pictures, gone when enigma2 restarts.
from __future__ import print_function

from ._imp import facts

BAR = ("home", "mediathek", "boxes", "apps", "music", "photos", "settings")  # the bar, in this order; a page the backend does not list is left out
EXTRA = ("recordings",)  # (Music and Photos are in the bar again, the owner asked for it after E4: nobody found them in More)
APPS = {"id": "apps", "title": "tv.page.apps", "icon": "apps", "block": "apps", "source": "/api/v1/tv/pages"}

# Discovery and requests as a page of their own (the Mediathek's grid with the one tab `discover`), opened from BLUE -> More
DISCOVER = {"id": "discover", "title": "tv.page.discover", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["discover"]}

_PAGES = []  # [descriptor] of the bar
_ALL = {}  # id -> descriptor of every page the backend listed (and the synthetic *apps*)
_APPS = []  # the descriptors of the apps (`ext-<id>`), in the backend's order
VIEW = {"sort": "added"}  # the Mediathek's sort, kept while the plugin stays open
LIBRARY = {"tab": None}  # no longer read: a swap names its tab in its descriptor and a visit keeps its state in `visit` (F1, R3-B2); the folder screen still writes it
FLAGS = {"confirm_exit": False, "large_text": False, "discover": False}  # the TV's settings the pages answer carries (tv.confirmExit)


def is_app(page_id):
    return (page_id or "").startswith("ext-")


def set_pages(pages):
    del _PAGES[:]
    del _APPS[:]
    _ALL.clear()
    for p in pages or []:
        if p.get("id"):
            _ALL[p["id"]] = p
            if is_app(p["id"]):
                _APPS.append(p)
    if _APPS:
        _ALL["apps"] = APPS
    _PAGES.extend(_ALL[i] for i in BAR if i in _ALL)


def apply_answer(data, pages=None):
    """The pages answer of the backend (`tv/pages`): the pages of the bar and the TV's flags. `discover` is true when the backend takes
    Discovery and requests out of the tabs (B-6): they open from BLUE -> More as a page of their own."""
    set_pages(data.get("pages") or [] if pages is None else pages)
    FLAGS["confirm_exit"] = bool(data.get("confirmExit"))
    FLAGS["large_text"] = bool(data.get("largeText"))
    FLAGS["discover"] = bool(data.get("discover"))


def tabs_of(data):
    """The Mediathek tab row of a `tv/pages` answer (the hidden tabs left out), or None when the answer has none (F2)."""
    for d in (data or {}).get("pages") or []:
        if isinstance(d, dict) and d.get("id") == "mediathek" and isinstance(d.get("tabs"), list):
            return [t for t in d["tabs"] if t]
    return None


def set_tabs(tabs):
    """The Mediathek's tab row changed on the server (a tab hidden or shown in the web): the descriptor every later entry reads follows."""
    d = _ALL.get("mediathek")
    if d is not None and tabs:
        new = dict(d, tabs=list(tabs))  # a copy: the descriptor of the answer is not changed under a caller that holds it
        _ALL["mediathek"] = new
        _PAGES[:] = [new if p is d else p for p in _PAGES]


def pages():
    """The descriptors of the bar."""
    return list(_PAGES)


def apps():
    """The descriptors of the apps (the tiles of the Apps page)."""
    return list(_APPS)


def page(page_id):
    if page_id == DISCOVER["id"] and FLAGS["discover"]:
        return DISCOVER
    return _ALL.get(page_id)


def extras():
    """The pages that open from the Start page and the Mediathek (Music, Photos), when the backend lists them."""
    out = [_ALL[i] for i in EXTRA if i in _ALL]
    if FLAGS["discover"]:
        out.append(DISCOVER)
    return out


def bar_id(page_id):
    """The bar's entry a page belongs to: an app's page lights *Apps*."""
    return "apps" if is_app(page_id) else page_id


def index_of(page_id):
    page_id = bar_id(page_id)
    for i, d in enumerate(_PAGES):
        if d.get("id") == page_id:
            return i
    return None


def pills(page_id, name_of):
    """([(name,) ...], current index): the bar as pills, each with the digit that jumps to it; empty when this page is not
    one of the bar or the bar has one entry only."""
    i = index_of(page_id)
    if i is None or len(_PAGES) < 2:
        return [], 0
    return [(u"%d %s" % (n + 1, facts.text(name_of(d))),) for n, d in enumerate(_PAGES)], i

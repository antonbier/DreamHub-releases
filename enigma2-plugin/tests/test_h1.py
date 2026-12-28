# -*- coding: utf-8 -*-
# H1 of docs/PLAN_TV_HOME_SHORTCUTS.md (D1): the Mediathek's tabs are Filme, Serien, Aufnahmen, Weiterschauen, Merkliste. A fresh entry opens the
# first tab with content; Aufnahmen is the other screen of the row and swaps in both directions; no tab is remembered across visits.
from __future__ import unicode_literals
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import memguard  # noqa: E402
import net  # noqa: E402
from dummy_backend import meminfo  # noqa: E402
from pages import descriptor, folders, mediathek, navigation  # noqa: E402
from test_folders import FolderBox, NOW  # noqa: E402

TABS = ["films", "series", "recordings", "continue", "watchlist"]
LIB = {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": TABS}


def mpage(desc=LIB, empty=(), recordings=True, search=False):
    box = FolderBox(locations=1)
    if not recordings:  # a box with no recording at all: the location lists nothing
        box.files, box.dirs = {}, {}
    box.TOTAL = dict(box.TOTAL, watchlist=0)
    for row in empty:
        box.TOTAL[row] = 0
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    g = memguard.Guard(lambda: meminfo(600), lambda: {"VmRSS": 100})
    p = mediathek.MediathekPage(n, desc, g, lambda pos, url, done: done(("pixmap", pos)), lambda: None)
    if search:
        p.want_search = True  # what the controller does for *Search* on the start page, before the first read
    p.start()
    return box, p


def fpage(desc=LIB):
    box = FolderBox(locations=1)
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    p = folders.FoldersPage(n, dict(desc, source=folders.SOURCE), lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
    p.start()
    return box, p


class Order(unittest.TestCase):
    def test_a_fresh_entry_opens_the_grid_on_films(self):
        self.assertEqual(descriptor.entry_kind(LIB), "mediathek")
        self.assertEqual(mpage()[1].tab_id, "films")

    def test_the_tab_row_has_the_new_order(self):
        names = [r[0] for r in mpage()[1].tab_rows()[0]]
        self.assertEqual(names, ["Films", "Series", "Recordings", "Continue watching", "Watchlist"])

    def test_an_old_backend_keeps_its_old_order(self):
        old = dict(LIB, tabs=["recordings", "films", "series", "continue", "watchlist"])
        self.assertEqual(descriptor.entry_kind(old), "folders")
        _, p = mpage(old)
        self.assertEqual(p.tab_id, "films")
        self.assertFalse(p.fall)

    def test_no_tab_is_remembered_across_visits(self):
        _, p = mpage()
        p.key("up"), p.key("right")
        self.assertEqual(p.tab_id, "series")
        self.assertEqual(mpage()[1].tab_id, "films")


class FallThrough(unittest.TestCase):
    def test_an_empty_films_tab_falls_through_to_series(self):
        _, p = mpage(empty=("films",))
        self.assertEqual(p.tab_id, "series")
        self.assertIsNone(p.state)
        self.assertIsNone(p.swap)

    def test_films_and_series_empty_fall_through_to_aufnahmen_when_it_has_content(self):
        _, p = mpage(empty=("films", "series"))
        self.assertEqual(p.swap, "recordings")

    def test_aufnahmen_empty_too_goes_on_to_weiterschauen(self):
        _, p = mpage(empty=("films", "series"), recordings=False)
        self.assertIsNone(p.swap)
        self.assertEqual(p.tab_id, "continue")

    def test_everything_empty_ends_on_films_with_its_empty_state(self):
        _, p = mpage(empty=("films", "series", "continue", "watchlist"), recordings=False)
        self.assertEqual(p.tab_id, "films")
        self.assertIsNotNone(p.state)
        self.assertIsNone(p.swap)

    def test_a_swap_naming_its_tab_never_falls_through(self):
        _, p = mpage(dict(LIB, start_tab="series"), empty=("series",))
        self.assertEqual(p.tab_id, "series")
        self.assertIsNotNone(p.state)

    def test_a_tab_with_content_stays(self):
        _, p = mpage()
        self.assertEqual(p.tab_id, "films")
        self.assertFalse(p.fall)

    def test_a_search_does_not_fall_through(self):
        _, p = mpage(empty=("films",), search=True)
        self.assertEqual(p.tab_id, "films")
        self.assertFalse(p.fall)


class Swap(unittest.TestCase):
    def test_right_from_series_asks_for_aufnahmen(self):
        _, p = mpage()
        p.key("up"), p.key("right"), p.key("right")
        self.assertEqual(p.swap, "recordings")

    def test_left_from_aufnahmen_goes_to_series_and_right_to_weiterschauen_with_the_focus_carried(self):
        _, f = fpage(dict(LIB, focus_tabs=True))
        self.assertTrue(f.on_tabs)
        f.key("left")
        self.assertEqual(f.swap, "series")
        _, f = fpage(dict(LIB, focus_tabs=True))
        f.key("right")
        self.assertEqual(f.swap, "continue")

    def test_the_grid_after_the_swap_sits_on_series_with_the_tab_focus(self):
        _, p = mpage(dict(LIB, start_tab="series", focus_tabs=True))
        self.assertEqual(p.tab_id, "series")
        self.assertTrue(p.on_tabs)

    def test_the_grid_never_sits_on_aufnahmen(self):
        _, p = mpage(dict(LIB, start_tab="recordings"))
        self.assertNotEqual(p.tab_id, "recordings")


if __name__ == "__main__":
    unittest.main()

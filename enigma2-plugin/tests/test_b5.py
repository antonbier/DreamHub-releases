# -*- coding: utf-8 -*-
# B-5 of docs/PLAN_TV_LIBRARY_FOLDERS.md: one tab row over two screens. Aufnahmen (the folder list) and the Library's grid are two screens;
# LEFT / RIGHT across the first tab swaps them, the tab focus travels, the library remembers its tab (not persisted), a fresh entry opens
# Aufnahmen, a search keeps the grid, UP reaches the tabs in every state.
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
from dummy_backend import Box, meminfo  # noqa: E402
from pages import descriptor, folders, mediathek, navigation  # noqa: E402
from test_folders import FolderBox, NOW  # noqa: E402

TABS = ["recordings", "films", "series", "continue", "watchlist"]
LIB = {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": TABS}
OLD = dict(LIB, tabs=["films", "series", "continue", "watchlist"])


def fpage(desc=LIB, **kw):
    box = FolderBox(locations=1, **kw)
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    d = dict(desc, source=folders.SOURCE)
    p = folders.FoldersPage(n, d, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
    p.start()
    return box, p


def mpage(desc=LIB):
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    g = memguard.Guard(lambda: meminfo(600), lambda: {"VmRSS": 100})
    p = mediathek.MediathekPage(n, desc, g, lambda pos, url, done: done(("pixmap", pos)), lambda: None)
    p.start()
    return box, p


class Memory(unittest.TestCase):
    def setUp(self):
        navigation.LIBRARY["tab"] = None
        self.addCleanup(navigation.LIBRARY.update, {"tab": None})

    def test_a_fresh_entry_opens_aufnahmen_and_a_search_keeps_the_grid(self):
        self.assertEqual(descriptor.entry_kind(LIB), "folders")
        self.assertEqual(descriptor.entry_kind(LIB, search=True), "mediathek")

    def test_only_a_swap_names_the_tab_a_visit_starts_on_never_an_earlier_visit(self):
        # F1 (R3-B2): the last tab of a grid is no module state any more
        _, p = mpage()
        p.key("up")
        p.key("right")  # series, in the grid of one visit
        self.assertEqual(p.tab_id, "series")
        self.assertEqual(descriptor.entry_kind(LIB), "folders")  # a second visit: Aufnahmen
        self.assertEqual(mpage()[1].tab_id, "films")  # and a grid of it that is opened by a search or a link: the first grid tab
        navigation.LIBRARY["tab"] = "series"  # whatever an older build or the folder screen left in the old global: nothing reads it
        self.assertEqual(descriptor.entry_kind(LIB), "folders")
        self.assertEqual(mpage()[1].tab_id, "films")
        self.assertEqual(descriptor.entry_kind(dict(LIB, start_tab="series")), "mediathek")
        self.assertEqual(descriptor.entry_kind(dict(LIB, start_tab="recordings")), "folders")
        self.assertEqual(descriptor.entry_kind(dict(OLD, start_tab="series")), "mediathek")  # an old backend: the grid

    def test_the_grid_opens_on_the_tab_of_its_swap_and_not_on_aufnahmen(self):
        _, p = mpage(dict(LIB, start_tab="series"))
        self.assertEqual(p.tab_id, "series")

    def test_a_grid_that_is_opened_with_the_recordings_tab_first_starts_on_films(self):
        _, p = mpage()
        self.assertEqual(p.tab_id, "films")
        self.assertEqual([r[0] for r in p.tab_rows()[0]][:2], ["Recordings", "Films"])


class GridSide(unittest.TestCase):
    def setUp(self):
        navigation.LIBRARY["tab"] = None
        self.addCleanup(navigation.LIBRARY.update, {"tab": None})

    def test_left_from_films_asks_for_the_other_screen_and_asks_nothing_of_the_backend(self):
        box, p = mpage()
        n = len(box.calls)
        p.key("up")
        self.assertTrue(p.on_tabs)
        p.key("left")
        self.assertEqual(p.swap, "recordings")
        self.assertEqual(len(box.calls), n)

    def test_held_keys_after_the_swap_are_dropped(self):
        box, p = mpage()
        p.key("up"), p.key("left")
        n = len(box.calls)
        for a in ("left", "right", "ok", "down"):
            p.key(a)
        self.assertEqual(p.swap, "recordings")
        self.assertEqual(len(box.calls), n)

    def test_the_tab_focus_is_carried_in(self):
        _, p = mpage(dict(LIB, start_tab="series", focus_tabs=True))
        self.assertTrue(p.on_tabs)
        self.assertEqual(p.tab_id, "series")

    def test_an_old_tab_list_has_no_swap(self):
        _, p = mpage(OLD)
        p.key("up"), p.key("left")
        self.assertIsNone(getattr(p, "swap", None))


class FolderSide(unittest.TestCase):
    def setUp(self):
        navigation.LIBRARY["tab"] = None

    def test_the_tab_row_comes_from_the_descriptor_and_aufnahmen_is_chosen(self):
        _, p = fpage()
        rows, cur = p.tab_rows()
        self.assertEqual([r[0] for r in rows], ["Recordings", "Films", "Series", "Continue watching", "Watchlist"])
        self.assertEqual(cur, 0)

    def test_without_tabs_there_is_no_row(self):
        _, p = fpage(dict(LIB, tabs=[]))
        self.assertEqual(p.tab_rows(), ([], 0))
        p.key("up")
        self.assertFalse(p.on_tabs)

    def test_up_on_the_first_row_reaches_the_tabs_and_right_asks_for_the_grid(self):
        _, p = fpage()
        self.assertFalse(p.at_top() and p.on_tabs)
        p.key("down")
        p.key("up")
        self.assertFalse(p.on_tabs)
        p.key("up")
        self.assertTrue(p.on_tabs)
        self.assertTrue(p.at_top())
        p.key("right")
        self.assertEqual(p.swap, "films")
        self.assertEqual(navigation.LIBRARY["tab"], "films")

    def test_left_on_the_first_tab_goes_nowhere_and_down_returns_to_the_rows(self):
        _, p = fpage()
        p.key("up")
        p.key("left")
        self.assertIsNone(p.swap)
        p.key("down")
        self.assertFalse(p.on_tabs)

    def test_the_tab_row_stays_reachable_in_every_state(self):
        box, p = fpage()
        box.bad = (500, "boom")
        p.start()
        self.assertIsNotNone(p.state)
        p.key("up")
        self.assertTrue(p.on_tabs)
        p.key("right")
        self.assertEqual(p.swap, "films")

    def test_left_or_right_in_a_state_also_reaches_the_tabs_first(self):
        box, p = fpage()
        box.bad = (500, "boom")
        p.start()
        p.key("right")
        self.assertTrue(p.on_tabs)
        self.assertIsNone(p.swap)

    def test_held_keys_after_the_swap_are_dropped_and_ok_is_not_replayed(self):
        box, p = fpage()
        p.key("up"), p.key("right")
        n = len(box.calls)
        for a in ("ok", "right", "down", "ok"):
            p.key(a)
        self.assertEqual(len(box.calls), n)
        self.assertEqual(p.swap, "films")

    def test_the_focus_on_the_tabs_does_not_move_the_list(self):
        _, p = fpage()
        p.key("down"), p.key("down")
        p.key("up"), p.key("up"), p.key("up")
        self.assertTrue(p.on_tabs)
        self.assertEqual(p.list.cursor, 0)
        p.key("down")
        self.assertFalse(p.on_tabs)
        self.assertEqual(p.list.cursor, 0)

    def test_the_focus_is_carried_in_from_the_grid(self):
        _, p = fpage(dict(LIB, focus_tabs=True))
        self.assertTrue(p.on_tabs)

    def test_a_deep_row_is_not_the_top(self):
        _, p = fpage()
        for _ in range(60):
            p.key("down")
        self.assertFalse(p.at_top())


class Handshake(unittest.TestCase):
    def test_the_handshake_offers_folders_now_that_the_tab_row_exists(self):
        self.assertIn(b"folders", net.BLOCKS)
        self.assertIn(b"folders", net.HANDSHAKE)


if __name__ == "__main__":
    unittest.main()


class ShortcutsBlockTest(unittest.TestCase):
    def test_handshake_names_shortcuts(self):
        self.assertIn(b"shortcuts", net.BLOCKS)
        self.assertIn(b"shortcuts", net.HANDSHAKE)

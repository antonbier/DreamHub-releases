# -*- coding: utf-8 -*-
# K4 of docs/PLAN_TV_HOME_SHORTCUTS.md (D5): hidden Mediathek tabs. `tv/pages` leaves them out of `tabs`; the tab row shows what is left, LEFT / RIGHT and
# the swap skip the hidden ones, a fresh entry opens the first visible tab with content, the search still finds hidden content.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from pages import descriptor  # noqa: E402
from test_h1 import LIB, fpage, mpage  # noqa: E402


def lib(*tabs, **kw):
    return dict(LIB, tabs=list(tabs), **kw)


class Row(unittest.TestCase):
    def test_the_tab_row_shows_only_the_visible_tabs(self):
        _, p = mpage(lib("series", "recordings", "continue", "watchlist"))
        rows, cur = p.tab_rows(lambda s: s)
        self.assertEqual([r[0] for r in rows[:4]], ['Series', 'Recordings', 'Continue watching', 'Watchlist'])
        self.assertEqual(p.tab_id, "series")
        self.assertEqual(cur, 0)

    def test_left_and_right_skip_a_hidden_tab(self):
        _, p = mpage(lib("films", "recordings", "continue", "watchlist"))  # Serien hidden
        p.key("up"), p.key("right")
        self.assertEqual(p.swap, "recordings")  # the next visible one after Filme
        _, f = fpage(lib("films", "recordings", "watchlist", focus_tabs=True))  # Weiterschauen hidden
        f.key("right")
        self.assertEqual(f.swap, "watchlist")
        _, f = fpage(lib("films", "recordings", "watchlist", focus_tabs=True))
        f.key("left")
        self.assertEqual(f.swap, "films")

    def test_no_tab_beyond_the_row(self):
        _, f = fpage(lib("recordings", "continue", focus_tabs=True))
        f.key("left")
        self.assertIsNone(f.swap)


class Entry(unittest.TestCase):
    def test_first_visible_tab_is_the_entry(self):
        _, p = mpage(lib("continue", "watchlist"))
        self.assertEqual(p.tab_id, "continue")

    def test_aufnahmen_first_when_films_and_series_are_hidden(self):
        self.assertEqual(descriptor.entry_kind(lib("recordings", "continue", "watchlist")), "folders")

    def test_an_empty_first_tab_falls_through_without_aufnahmen(self):
        _, p = mpage(lib("films", "series", "continue", "watchlist"), empty=("films",))  # Aufnahmen hidden
        self.assertEqual(p.tab_id, "series")
        self.assertIsNone(p.swap)

    def test_falls_through_without_films(self):
        _, p = mpage(lib("series", "recordings", "continue", "watchlist"), empty=("series",), recordings=False)
        self.assertEqual(p.tab_id, "continue")

    def test_all_empty_ends_on_the_first_visible_tab(self):
        _, p = mpage(lib("series", "continue", "watchlist"), empty=("series", "continue", "watchlist"))
        self.assertEqual(p.tab_id, "series")
        self.assertIsNotNone(p.state)

    def test_a_swap_never_falls_through(self):
        _, p = mpage(lib("series", "continue", start_tab="continue"), empty=("continue",))
        self.assertEqual(p.tab_id, "continue")


class FirstAufnahmen(unittest.TestCase):
    def test_empty_aufnahmen_first_swaps_on_with_the_fall_flag(self):
        _, f = fpage2(None, lib("recordings", "continue", "watchlist"))
        self.assertEqual(f.swap, "continue")
        self.assertTrue(f.swap_fresh)

    def test_aufnahmen_with_content_stays(self):
        _, f = fpage(lib("recordings", "continue", "watchlist"))
        self.assertIsNone(f.swap)

    def test_a_swap_to_aufnahmen_never_falls(self):
        box, f = fpage2(None, lib("recordings", "continue", start_tab="recordings"), empty=True)
        self.assertIsNone(f.swap)

    def test_the_fall_flag_lets_the_grid_go_on(self):
        _, p = mpage(lib("films", "series", "recordings", "continue", start_tab="series", fall=True), empty=("series",), recordings=False)
        self.assertEqual(p.tab_id, "continue")
        _, p = mpage(lib("films", "series", "recordings", "continue", start_tab="series"), empty=("series",), recordings=False)
        self.assertEqual(p.tab_id, "series")  # without the flag a swap stays


class K5bExplicitFall(unittest.TestCase):
    """K-02: hidden Films and Series, *Aufnahmen* first: an explicit `fall` from the folder screen goes on past an empty *Weiterschauen*."""
    def test_explicit_fall_goes_on_when_aufnahmen_is_first(self):
        _, p = mpage(lib("recordings", "continue", "watchlist", start_tab="continue", fall=True), empty=("continue",))
        self.assertEqual(p.tab_id, "watchlist")

    def test_without_the_flag_it_stays(self):
        _, p = mpage(lib("recordings", "continue", "watchlist", start_tab="continue"), empty=("continue",))
        self.assertEqual(p.tab_id, "continue")

    def test_all_empty_returns_to_aufnahmen_without_the_fall(self):
        _, p = mpage(lib("recordings", "continue", "watchlist", start_tab="continue", fall=True), empty=("continue", "watchlist"))
        self.assertEqual(p.swap, "recordings")
        self.assertFalse(getattr(p, "swap_fresh", False))


class Search(unittest.TestCase):
    def test_the_search_reads_the_whole_library_whatever_the_tabs(self):
        box, p = mpage(lib("continue", "watchlist"))
        n = len(box.calls)
        p.search("tatort")
        paths = [c[1] for c in box.calls[n:]]
        self.assertIn("/api/v1/library/tv/search", paths)
        self.assertFalse(any("/rows/" in x for x in paths))


def fpage2(box, desc, empty=True):
    import time
    import net
    from pages import folders
    from test_folders import FolderBox, NOW
    box = box or FolderBox(locations=1)
    if empty:
        box.files, box.dirs = {}, {}
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    f = folders.FoldersPage(n, dict(desc, source=folders.SOURCE), lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
    f.start()
    return box, f


if __name__ == "__main__":
    unittest.main()

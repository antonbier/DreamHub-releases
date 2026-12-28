# -*- coding: utf-8 -*-
# D3 of docs/PLAN_TV_LIBRARY_FOLDERS.md (box walk rc126): the Library has five tabs on both screens, no sixth one. Search is not a tab
# (the owner's decision 2026-12-20): it opens from BLUE -> Search on both screens. An old backend (no Recordings tab) keeps its old row.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import dialog  # noqa: E402
from pages import navigation  # noqa: E402
from test_b5 import LIB, OLD, fpage, mpage  # noqa: E402


class SearchIsNotATab(unittest.TestCase):
    def test_both_screens_draw_the_same_five_tabs(self):
        _, f = fpage()
        _, m = mpage()
        rows_f, _ = f.tab_rows(lambda s: s)
        rows_m, _ = m.tab_rows(lambda s: s)
        self.assertEqual(rows_f, rows_m)
        self.assertEqual(len(rows_m), 5)
        self.assertNotIn(("Search",), rows_m)

    def test_right_on_the_last_tab_stops_there(self):
        _, m = mpage()
        m.on_tabs = True
        for _ in range(8):
            m.key("right")
        self.assertEqual(m.tab_id, "watchlist")
        self.assertEqual(m.tab_rows()[1], 4)
        self.assertFalse(m.take_search())
        m.key("ok")  # OK on a tab is not the keyboard
        self.assertFalse(m.take_search())

    def test_the_grid_menu_still_has_search(self):
        _, m = mpage()
        m.key("blue")
        self.assertIn("search", [k for k, _ in m.menu.entries] + [k for kids in m.menu.groups.values() for k, _ in kids])

    def test_the_folder_menu_has_search_and_it_opens_the_search_page(self):
        navigation.apply_answer({"pages": [], "discover": False})
        _, p = fpage()
        p.key("blue")
        d = p.take_dialog()
        self.assertEqual(d.lines, ["Sort", "Search"])
        d.cursor = 1
        p.dialog_done((dialog.OK, 1))
        self.assertEqual(p.take_page()["id"], "mediathek")
        self.assertTrue(p.take_page_search())
        self.assertFalse(p.take_page_search())

    def test_a_search_result_chooses_no_tab(self):
        _, m = mpage()
        m.search("Titel")
        rows, cur = m.tab_rows(lambda s: s)
        self.assertEqual(len(rows), 5)
        self.assertIsNone(cur)

    def test_a_search_from_the_tab_row_puts_the_focus_on_the_results(self):
        # Codex's check of D3: Recordings, RIGHT, BLUE, Find and filter, Search, submit left the focus on the tabs: OK reopened the keyboard
        _, m = mpage()
        m.on_tabs = True
        m.search("Titel")
        self.assertFalse(m.on_tabs)
        m.key("ok")
        self.assertFalse(m.take_search())
        m.key("up")  # UP reaches the tab row, which has a target (the ring is drawn on the browsed tab)
        self.assertTrue(m.on_tabs)
        self.assertTrue(m.query)
        m.key("down")
        self.assertFalse(m.on_tabs)

    def test_an_old_backend_keeps_its_old_row(self):
        _, m = mpage(OLD)
        rows, cur = m.tab_rows(lambda s: s)
        self.assertEqual(rows[-1], ("Search",))
        m.on_tabs = True
        for _ in range(6):
            m.key("right")
        self.assertTrue(m.on_pill)


if __name__ == "__main__":
    unittest.main()

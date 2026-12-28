# -*- coding: utf-8 -*-
# B-6 of docs/PLAN_TV_LIBRARY_FOLDERS.md: Discovery and requests open from BLUE -> More (the folder view and the Library's grids), not as
# a tab. A backend that says `discover: true` (the new pair) gets the entry; an old backend keeps the Discover tab and the Recordings page.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import dialog  # noqa: E402
from pages import descriptor, folders, mediathek, menu, navigation  # noqa: E402
from test_b5 import LIB, fpage, mpage  # noqa: E402

# what the backend answers for the new pair and for an old plugin (recorded shape of tv/pages)
NEW = {"pages": [{"id": "home", "title": "tv.page.home", "block": "tiles"},
                 {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}",
                  "tabs": ["recordings", "films", "series", "continue", "watchlist"]}], "discover": True}
OLD = {"pages": [{"id": "home", "title": "tv.page.home", "block": "tiles"},
                 {"id": "recordings", "title": "tv.page.recordings", "block": "list"},
                 {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}",
                  "tabs": ["films", "series", "continue", "watchlist", "discover"]}]}


class Flag(unittest.TestCase):
    def setUp(self):
        self.addCleanup(navigation.FLAGS.update, {"discover": False})
        navigation.FLAGS["discover"] = False

    def test_the_pages_answer_sets_the_flag_and_the_old_answer_clears_it(self):
        navigation.apply_answer(NEW)
        self.assertTrue(navigation.FLAGS["discover"])
        self.assertEqual([d["id"] for d in navigation.extras()], ["discover"])
        navigation.apply_answer(OLD)
        self.assertFalse(navigation.FLAGS["discover"])
        self.assertEqual([d["id"] for d in navigation.extras()], ["recordings"])  # the old backend keeps Recordings in More

    def test_the_discover_page_is_the_grid_with_one_tab_and_opens_as_the_grid(self):
        navigation.apply_answer(NEW)
        d = navigation.page("discover")
        self.assertEqual(d["tabs"], ["discover"])
        self.assertEqual(descriptor.entry_kind(d), "mediathek")
        self.assertTrue(d["source"])


class Entries(unittest.TestCase):
    def setUp(self):
        self.addCleanup(navigation.FLAGS.update, {"discover": False})
        navigation.apply_answer(NEW)

    def test_the_folder_menu_offers_discover_and_choosing_it_asks_the_screen_to_open_it(self):
        _, p = fpage()
        p.key("blue")
        d = p.take_dialog()
        self.assertEqual(d.lines, ["Sort", "Search", "Discover"])
        d.cursor = 2
        p.dialog_done((dialog.OK, 2))
        self.assertEqual(p.take_page()["id"], "discover")
        self.assertIsNone(p.take_page())

    def test_the_folder_menu_has_no_discover_when_the_profile_may_not(self):
        navigation.FLAGS["discover"] = False
        _, p = fpage()
        p.key("blue")
        self.assertEqual(p.take_dialog().lines, ["Sort", "Search"])

    def test_the_grid_menu_offers_discover_and_an_empty_grid_too(self):
        _, p = mpage(dict(LIB, tabs=["films", "series", "continue", "watchlist"]))
        p.key("blue")
        self.assertIn("page:discover", [e[0] for e in p.menu.entries])
        p.menu.cursor = [e[0] for e in p.menu.entries].index("page:discover")
        p.key("ok")
        self.assertEqual(p.take_page()["id"], "discover")

    def test_an_empty_grid_still_reaches_discover_through_blue(self):
        from blocks import states
        _, p = mpage(dict(LIB, tabs=["films", "series", "continue", "watchlist"]))
        p.state = states.empty()
        p.grid.cards, p.grid.view = [], []
        p.key("blue")
        ids = [e[0] for e in p.menu.entries]
        self.assertIn("page:discover", ids)
        p.menu.cursor = ids.index("page:discover")
        p.key("ok")
        self.assertEqual(p.take_page()["id"], "discover")

    def test_the_old_backend_has_no_such_entry(self):
        navigation.apply_answer(OLD)
        _, p = mpage(dict(LIB, tabs=["films", "series", "continue", "watchlist", "discover"]))
        p.key("blue")
        self.assertNotIn("page:discover", [e[0] for e in p.menu.entries])

    def test_the_discover_page_itself_offers_its_rows_and_no_second_entry(self):
        _, p = mpage(navigation.page("discover"))
        self.assertEqual(p.tab_id, "discover")
        p.key("blue")
        self.assertEqual([e[0] for e in p.menu.entries][:2], ["row:trending", "row:films"])


class Tabs(unittest.TestCase):
    def test_no_discover_tab_and_no_recordings_in_more_with_the_new_answer(self):
        navigation.apply_answer(NEW)
        self.assertNotIn("discover", navigation.page("mediathek")["tabs"])
        self.assertIsNone(navigation.page("recordings"))
        self.assertNotIn("recordings", [d["id"] for d in navigation.extras()])

    def test_the_old_answer_still_draws_the_recordings_page_and_the_discover_tab(self):
        navigation.apply_answer(OLD)
        self.assertEqual(descriptor.entry_kind(navigation.page("mediathek")), "mediathek")
        self.assertEqual(descriptor.kind_of(navigation.page("recordings")), "recordings")
        self.assertIn("discover", navigation.page("mediathek")["tabs"])


if __name__ == "__main__":
    unittest.main()

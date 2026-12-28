# -*- coding: utf-8 -*-
# The Mediathek's Discover tab (the request manager's own Discover page): rows through BLUE, the state on the band, a genre,
# the info dialog, and asking for a film or the seasons of a series through the preview (nothing is asked before the OK).
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import net  # noqa: E402
from blocks import dialog, states  # noqa: E402
from pages import mediathek  # noqa: E402
from test_pages import Env  # noqa: E402

DESC = {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films", "series", "discover"]}


def make(discover_off=None):
    e = Env()
    e.box.discover_off = discover_off
    e.page = mediathek.MediathekPage(e.net, dict(DESC), e.guard, e.fetch, e.changed)
    e.page.set_tab(2)
    return e


def calls(e, part):
    return [c for c in e.box.calls if part in c[1]]


class DiscoverTab(unittest.TestCase):
    def test_the_tab_asks_the_discover_route_and_shows_the_request_state_on_the_band(self):
        e = make()
        self.assertEqual(e.page.tab_id, "discover")
        self.assertTrue(calls(e, "/library/tv/discover"))
        self.assertEqual([c["k"] for c in e.page.grid.cards], ["film:603", "film:604", "series:1399"])
        self.assertEqual([e.page.grid.banner(c) for c in e.page.grid.cards], ["", "Requested", "Partly there"])
        self.assertEqual(e.page.active_filters(), [("row", "Trending")])

    def test_the_poster_of_a_discover_card_comes_through_dreamhub(self):
        e = make()
        urls = [u for _, u in e.fetched]
        self.assertTrue(any(b"instance=tmdb" in u and b"ref=%2Fabc.jpg" in u for u in urls), urls)

    def test_blue_chooses_a_row_and_the_row_goes_to_the_backend(self):
        e = make()
        e.page.key("blue")
        ids = [x[0] for x in e.page.menu.entries]
        self.assertEqual(ids[:5], ["row:trending", "row:films", "row:series", "row:upcoming", "row:requests"])
        e.page.key("down")
        e.page.key("ok")  # Popular films
        self.assertEqual(e.page.drow, "films")
        self.assertIn("row=films", calls(e, "/library/tv/discover")[-1][2])
        self.assertEqual(e.page.active_filters(), [("row", "Popular films")])

    def test_a_genre_comes_from_the_managers_list_and_keeps_its_kind(self):
        e = make()
        e.page.key("blue")
        for _ in range(5):
            e.page.key("down")
        e.page.key("ok")  # Genre: opens the list of both kinds
        entries = [x for x in e.page.menu.entries]
        self.assertEqual(entries[0][0], "")
        self.assertTrue(any(x[0] == "film|28|Action" for x in entries))
        self.assertTrue(any(x[0] == "series|10759|Action & Adventure" for x in entries))
        while e.page.menu.current() != "series|10759|Action & Adventure":
            e.page.key("down")
        e.page.key("ok")
        self.assertEqual((e.page.drow, e.page.dgenre), ("series", ("10759", "Action & Adventure")))
        self.assertIn("genre=10759", calls(e, "/library/tv/discover")[-1][2])

    def test_ok_says_what_it_is_and_green_asks_only_where_it_makes_sense(self):
        e = make()
        e.page.key("ok")
        d = e.page.take_dialog()
        self.assertIn("The Matrix", d.title)
        self.assertTrue(any("GREEN asks" in str(x) for x in d.lines))
        self.assertEqual(e.page.colour_labels()["green"], "Request")
        e.page.key("right")  # a film that is requested already
        self.assertEqual(e.page.colour_labels()["green"], "")
        e.page.key("green")
        self.assertFalse(calls(e, "/request/plan"))

    def test_a_film_goes_through_the_preview_and_only_the_ok_asks(self):
        e = make()
        e.page.key("green")
        plan = calls(e, "/request/plan")
        self.assertEqual(len(plan), 1)
        self.assertEqual(plan[0][3], {"key": "film:603", "title": "The Matrix"})
        d = e.page.take_dialog()
        self.assertEqual(d.title, "Request")
        self.assertFalse(calls(e, "/apply"))
        e.page.dialog_done((dialog.OK, None))
        self.assertTrue(calls(e, "/plans/plan-request/apply"))
        self.assertEqual(e.page.grid.cards[0]["rs"], "pending")  # the card says so at once

    def test_a_series_asks_which_seasons_first(self):
        e = make()
        e.page.key("right")
        e.page.key("right")  # the series
        e.page.key("green")
        ids = [x[0] for x in e.page.menu.entries]
        self.assertEqual(ids, ["all", "s3"])  # the dummy: season 1 is there, season 2 is asked for, season 3 is free
        e.page.key("down")
        e.page.key("ok")
        plan = calls(e, "/request/plan")[-1]
        self.assertEqual(plan[3], {"key": "series:1399", "title": "Some Series", "seasons": [3]})

    def test_not_set_up_shows_nothing_and_a_manager_that_is_down_says_so(self):
        e = make(discover_off="unconfigured")
        self.assertEqual(e.page.state.kind, states.EMPTY)
        e = make(discover_off="down")
        self.assertEqual(e.page.state.kind, states.REQUEST_OFF)
        self.assertTrue(e.page.state.retry)


if __name__ == "__main__":
    unittest.main()

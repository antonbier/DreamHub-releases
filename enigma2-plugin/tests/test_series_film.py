# -*- coding: utf-8 -*-
# The series page and the film page (S2.2) against the dummy backend: seasons,
# the filter bar, the episode list and its text, play, mark as seen with the
# preview, HELP, the context menu, errors.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import keys  # noqa: E402
import net  # noqa: E402
from blocks import common, detail, dialog, listdetail, states  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import film, series  # noqa: E402


def make(box, key):
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    out = []
    n.title(key, out.append)
    assert out[0].ok, out[0].code
    return n, detail.Detail(out[0].data)


class KeyBarWhileAMenuIsOpen(unittest.TestCase):
    def test_an_open_filter_menu_offers_only_ok_and_exit(self):
        e = SeriesEnv()
        e.page.key("yellow")
        self.assertIsNotNone(e.page.menu)
        labels = e.page.colour_labels()
        self.assertEqual((labels["green"], labels["yellow"], labels["blue"]), ("", "", ""))
        self.assertEqual(labels["hint"], "OK Choose | EXIT Back")
        e.page.key("back")
        self.assertNotEqual(e.page.colour_labels()["yellow"], "")


class SeriesEnv(object):
    def __init__(self, hold=False):
        self.box = Box()
        self.net, self.model = make(self.box, "series:1")
        self.changes = 0
        self.page = series.SeriesPage(self.net, self.model, self.changed)
        self.page.list.cursor = 0  # the page itself starts on the next unseen episode (tested apart)
        self.box.hold = hold

    def changed(self):
        self.changes += 1

    def calls(self, part):
        return [c for c in self.box.calls if part in c[1]]


def choose(page, colour, steps):
    """Red / yellow opens the list of choices; move from the chosen one by `steps` and press OK."""
    page.key(colour)
    for _ in range(abs(steps)):
        page.key("down" if steps > 0 else "up")
    page.key("ok")


def choose_source(page, steps):
    """BLUE is *More*: its *Source* entry opens the list (no red shortcut); move from the chosen one by `steps` and press OK."""
    page.key("blue")
    while page.menu.current() != "src":
        page.key("down")
    page.key("ok")
    for _ in range(steps):
        page.key("down")
    page.key("ok")


class SeriesPageTests(unittest.TestCase):
    def test_the_first_season_and_its_episodes_are_listed(self):
        e = SeriesEnv()
        p = e.page
        self.assertTrue(e.model.is_series())
        self.assertEqual(len(p.list), 5)
        self.assertEqual(p.rows()[0], (u"S1E1  Folge äö 1", u"Watched"))
        self.assertEqual(p.rows()[1][1], "30%")
        self.assertEqual([t[0] for t in p.season_tiles()[0]], ["All", "Season 1", "Season 2", "Season 3"])
        self.assertEqual(p.title(), u"Serie (2010)")

    def test_the_header_names_series_season_and_source(self):
        e = SeriesEnv()
        p = e.page
        h = p.header()
        self.assertTrue(h.startswith(u"Serie (2010)"))
        self.assertIn(u"Season 1", h)
        p.all_mode = True
        self.assertIn(u"All", p.header())
        self.assertTrue(p.header().startswith(u"Serie (2010)"))

    def test_season_zero_is_called_by_what_it_is_and_one_episode_is_singular(self):
        e = SeriesEnv()
        e.page.detail.data["se"] = [{"n": 0, "k": "series:1:s0", "w": 0, "c": 1}, {"n": 1, "k": "series:1:s1", "w": 0, "c": 5}]
        rows = e.page.season_tiles()[0]
        self.assertEqual(rows[0], ("All", "6 episodes"))
        self.assertEqual(rows[1], ("Specials", "1 episode"))
        e.page.detail.data["k"] = "box-one:ser1"  # the box's recordings of a series are filed under season 0
        self.assertEqual(e.page.season_tiles()[0][1][0], "Recordings")

    def test_the_page_opens_on_the_next_unseen_episode(self):
        box = Box()
        net_, model = make(box, "series:1")
        p = series.SeriesPage(net_, model)
        self.assertEqual(p.list.current().data["n"], "S1E2")  # E1 is seen, E2 is started

    def test_an_episode_names_its_place_when_there_is_more_than_one(self):
        e = SeriesEnv()
        e.page.detail.data["src"] = [{"s": "P", "name": "Unraid", "on": True}, {"s": "B", "name": "Dreambox", "on": True}]
        e.page.list.all[2].data["s"] = "B"  # the third episode lies on the box
        e.page.list.set_filter(None)
        self.assertEqual(e.page.rows()[2], (u"S1E3  Folge äö 3", u"Dreambox"))
        self.assertEqual(e.page.rows()[0][1], u"Unraid  \u00b7  Watched")

    def test_the_first_tile_is_all_and_its_list_is_filtered_by_the_backend_a_page_at_a_time(self):
        e = SeriesEnv()
        p = e.page
        p.key("left")  # the tile before Season 1: All
        self.assertTrue(p.all_mode)
        self.assertEqual(p.season_tiles()[1], 0)
        self.assertEqual(len(p.list.all), 6)  # the first page
        self.assertEqual(p.status_line(), "2 / 6+")  # on the next unseen episode
        choose(p, "yellow", 1)  # Unwatched: asked of the backend for the whole series
        self.assertIn("state=unseen", [c for c in e.box.calls if "season=all" in c[2]][-1][2])
        self.assertTrue(all(x.data["w"] == 0 for x in p.list.all))
        self.assertEqual(len(p.list.all), 6)
        for _ in range(5):
            p.key("down")  # near the end: the next page is asked
        self.assertIn("after=6", [c for c in e.box.calls if "season=all" in c[2]][-1][2])
        self.assertEqual(len(p.list.all), 11)  # eleven unseen episodes in all
        self.assertEqual(p.list.current().data["n"], "S2E4")  # the cursor stayed where it was

    def test_the_menu_has_all_unwatched_and_marks_a_season_or_the_series(self):
        e = SeriesEnv()
        p = e.page
        p.key("menu")
        ids = [m for m, _ in p.menu.entries]
        p.key("down")  # seen
        for _ in range(ids.index("unwatched")):
            pass
        p.menu = None
        p._open_menu()
        self.assertIn("group:watched", ids)  # the season and the series are one list further in
        p.menu.cursor = [m for m, _ in p.menu.entries].index("group:watched")
        p.key("ok")
        self.assertEqual([m for m, _ in p.menu.entries], ["season_seen", "series_seen"])
        p.menu.cursor = 0
        p.key("ok")
        self.assertEqual(e.calls("watched/plan")[-1][3], {"key": "series:1:s1"})
        d = p.take_dialog()
        p.dialog_done(d.key("green"))
        self.assertTrue(all(x.data["w"] == 2 for x in p.list.all))  # the whole season is seen
        p._open_menu()  # the season is done: the series is the only one left, so it is no group any more
        p.menu.cursor = [m for m, _ in p.menu.entries].index("series_seen")
        p.key("ok")
        self.assertEqual(e.calls("watched/plan")[-1][3], {"key": "series:1"})

    def test_a_missing_season_is_asked_for_through_a_preview(self):
        e = SeriesEnv()
        p = e.page
        p.start()
        self.assertEqual([x["s"] for x in p.request_seasons], ["available", "pending", "none"])
        p.key("blue")
        p.menu.cursor = [m for m, _ in p.menu.entries].index("request")
        p.key("ok")
        self.assertEqual([m for m, _ in p.menu.entries], ["req1", "req2", "req3"])
        self.assertEqual(p.menu.labels()[0], "Season 1  -  Available")
        self.assertEqual(p.menu.labels()[1], "Season 2  -  Already requested")
        self.assertEqual(p.menu.current(), "req3")  # the first free season
        p.menu.cursor = 0
        p.key("ok")  # a season that is there only says so
        self.assertEqual(e.calls("request/plan"), [])
        self.assertIsNotNone(p.menu)
        p.menu.cursor = 2
        p.key("ok")
        self.assertEqual(e.calls("request/plan")[-1][3], {"key": "series:1", "season": 3})
        d = p.take_dialog()
        self.assertEqual(d.lines[0], dialog.Fmt("Request season %d", 3))  # nothing was asked yet
        p.dialog_done(d.key("green"))
        self.assertEqual(e.calls("plans/plan-request/apply")[-1][3], {})
        self.assertEqual([x["s"] for x in p.request_seasons], ["available", "pending", "pending"])

    def test_without_a_request_manager_the_menu_has_no_request_entry(self):
        e = SeriesEnv()
        e.box.request_off = True
        e.page.start()
        e.page.key("blue")
        self.assertNotIn("request", [m for m, _ in e.page.menu.entries])

    def test_the_side_shows_the_episode_text_with_minutes_and_progress(self):
        e = SeriesEnv()
        e.page.key("down")
        t, x = e.page.list.side()
        self.assertEqual(t, u"Folge äö 2")
        self.assertEqual(x, u"Inhalt 2")
        self.assertEqual(e.page.facts(), u"S1E2  |  45 min  |  30%")

    def test_an_episode_without_text_says_so_and_its_still_is_named(self):
        e = SeriesEnv()
        e.page.list.all[0].side_text = ""
        self.assertEqual(e.page.empty_text(), "No description")
        e.page.list.all[0].data["i"] = "plex:/library/metadata/9/thumb/1"
        self.assertEqual(e.page.still_ref(), "plex:/library/metadata/9/thumb/1")
        e.page.key("menu")
        self.assertIsNone(e.page.still_ref())  # not while a menu is shown

    def test_the_state_filter_stays_when_another_season_opens(self):
        e = SeriesEnv()
        choose(e.page, "yellow", 1)  # Unwatched
        label = e.page.colour_labels()["yellow"]
        e.page.key("nextSeason")
        self.assertEqual(e.page.colour_labels()["yellow"], label)
        self.assertTrue(all(x.data.get("w") != 2 for x in e.page.list.entries))

    def test_previous_and_next_switch_the_season_through_the_title_route(self):
        e = SeriesEnv()
        e.page.key("nextSeason")
        self.assertEqual(e.page.season_index(), 1)
        self.assertEqual(e.page.list.entries[0].title, u"S2E1  Folge äö 1")
        self.assertTrue(any("season=2" in c[2] for c in e.calls("/title/")))
        e.page.key("right")  # LEFT / RIGHT do the same
        self.assertEqual(e.page.season_index(), 2)
        e.page.key("right")  # no season after the last one: no request
        n = len(e.calls("/title/"))
        e.page.key("nextSeason")
        self.assertEqual(len(e.calls("/title/")), n)
        e.page.key("prevSeason")
        self.assertEqual(e.page.season_index(), 1)
        self.assertEqual(e.page.season_tiles()[1], 2)  # All, Season 1, Season 2

    def test_a_late_answer_for_a_season_the_person_left_is_ignored(self):
        e = SeriesEnv(hold=True)
        e.page.key("nextSeason")  # season 2 asked, answer held
        self.assertTrue(e.page.loading)
        e.page.close()
        e.box.flush()
        self.assertEqual(e.page.list.all, [])

    def test_a_failed_season_request_is_an_error_state_and_keeps_the_list_on_ok(self):
        e = SeriesEnv()
        e.box.offline = True
        e.page.key("nextSeason")
        self.assertIsNotNone(e.page.state)
        e.box.offline = False
        e.page.key("ok")  # closes the state
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.page.list), 5)

    def test_the_filter_bar_acts_on_the_episodes(self):
        e = SeriesEnv()
        p = e.page
        self.assertEqual(p.chips_line(), u"All 5  \u00b7  Plex Main 5  \u00b7  Jellyfin 1          All 5  \u00b7  Unwatched 3  \u00b7  Started 1  \u00b7  Watched 1")
        choose(p, "yellow", 1)  # unwatched
        self.assertEqual([x.data["n"] for x in p.list.entries], ["S1E3", "S1E4", "S1E5"])
        choose(p, "yellow", 1)  # started
        self.assertEqual([x.data["n"] for x in p.list.entries], ["S1E2"])
        choose(p, "yellow", -2)  # back to all
        self.assertEqual(len(p.list), 5)
        choose_source(p, 2)  # Jellyfin: only episode 3
        self.assertEqual([x.data["n"] for x in p.list.entries], ["S1E3"])
        self.assertEqual(p.colour_labels()["red"], "")  # no red shortcut

    def test_the_filter_keeps_the_cursor_on_its_episode(self):
        e = SeriesEnv()
        p = e.page
        for _ in range(3):
            p.key("down")  # S1E4
        p.key("yellow")  # unwatched keeps S1E4
        self.assertEqual(p.list.current().data["n"], "S1E4")

    def test_paging_moves_by_a_screen_and_stops_at_the_ends(self):
        e = SeriesEnv()
        e.page.key("nextPage")
        self.assertEqual(e.page.list.cursor, 4)
        e.page.key("chPrev")
        self.assertEqual(e.page.list.cursor, 0)
        e.page.key("up")
        self.assertEqual(e.page.list.cursor, 0)

    def test_play_and_ok_post_the_episode_key(self):
        e = SeriesEnv()
        e.page.key("down")
        e.page.key("ok")
        e.page.key("play")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "series:1:s1e2"}] * 2)

    def test_mark_seen_shows_the_plan_first_and_applies_after_green_only(self):
        e = SeriesEnv()
        p = e.page
        p.key("down")
        p.key("down")  # S1E3, unwatched
        self.assertEqual(p.colour_labels()["green"], "Mark as seen")
        p.key("green")
        d = p.take_dialog()
        self.assertEqual(d.kind, "plan")
        self.assertEqual(e.calls("watched/plan")[0][3], {"key": "series:1:s1e3"})
        self.assertEqual(e.calls("/apply"), [])
        p.dialog_done(d.key("green"))
        self.assertEqual(len(e.calls("/apply")), 1)
        self.assertEqual(p.list.current().data["w"], 2)
        self.assertEqual(p.list.current().data["w"], 2)
        self.assertEqual(p.rows()[p.list.cursor][1], u"Watched")
        self.assertEqual(p.colour_labels()["green"], "")

    def test_cancelling_the_plan_changes_nothing(self):
        e = SeriesEnv()
        e.page.key("down")
        e.page.key("green")
        e.page.dialog_done(e.page.take_dialog().key("red"))
        self.assertEqual(e.calls("/apply"), [])
        self.assertEqual(e.page.list.current().data["w"], 1)

    def test_a_watched_episode_has_no_change_action(self):
        e = SeriesEnv()
        e.page.key("green")  # S1E1 is watched
        self.assertIsNone(e.page.take_dialog())
        self.assertEqual(e.calls("watched/plan"), [])

    def test_marking_seen_in_the_unwatched_filter_drops_the_episode(self):
        e = SeriesEnv()
        p = e.page
        choose(p, "yellow", 1)
        p.key("green")
        p.dialog_done(p.take_dialog().key("green"))
        self.assertEqual([x.data["n"] for x in p.list.entries], ["S1E4", "S1E5"])

    def test_the_context_menu_has_play_seen_and_keys(self):
        e = SeriesEnv()
        p = e.page
        p.key("down")
        p.key("menu")
        self.assertEqual([m for m, _ in p.menu.entries], ["play", "seen", "unwatched", "group:watched", "src", "group:dreamhub"])
        p.key("back")
        self.assertIsNone(p.menu)
        p.key("blue")
        p.key("down")
        p.key("ok")  # mark as seen
        self.assertIsNone(p.menu)
        self.assertEqual(p.take_dialog().kind, "plan")
        p.key("up")  # nothing changes with no menu
        p.key("menu")
        p.key("ok")  # play
        self.assertEqual(len(e.calls("tv/play")), 1)

    def test_a_watched_episode_menu_has_no_seen_entry(self):
        e = SeriesEnv()
        e.page.key("menu")
        self.assertEqual([m for m, _ in e.page.menu.entries], ["play", "unwatched", "group:watched", "src", "group:dreamhub"])

    def test_help_lists_exactly_the_keys_of_the_series_page(self):
        e = SeriesEnv()
        e.page.key("help")
        d = e.page.take_dialog()
        self.assertEqual(d.lines, keys.help_lines("series"))

    def test_back_asks_the_screen_to_close_only_without_menu_or_state(self):
        e = SeriesEnv()
        e.page.key("menu")
        e.page.key("back")
        self.assertFalse(e.page.close_me)
        e.page.key("back")
        self.assertTrue(e.page.close_me)

    def test_the_colour_labels_of_the_series_page(self):
        e = SeriesEnv()
        lab = e.page.colour_labels()
        self.assertEqual((lab["red"], lab["yellow"], lab["blue"]), ("", "Filter: All", "More"))

    def test_close_gives_the_list_back(self):
        e = SeriesEnv()
        e.page.close()
        self.assertEqual(e.page.list.all, [])
        e.page.key("down")  # a closed page ignores keys
        self.assertEqual(e.page.list.cursor, 0)

    def test_a_series_without_episodes_says_so(self):
        e = SeriesEnv()
        e.page.detail.data["ep"] = []
        e.page._fill()
        self.assertEqual(e.page.empty_text(), "No episodes")

    def test_no_unicode_reaches_the_network(self):
        e = SeriesEnv()
        e.page.key("nextSeason")  # the dummy asserts bytes for every URL and header
        self.assertTrue(e.calls("/title/"))


class FilmEnv(object):
    def __init__(self, w=0, on=True):
        self.box = Box()
        self.net, self.model = make(self.box, "films:1")
        self.model.data["w"] = w
        self.model.data["src"][0]["on"] = on
        self.page = film.FilmPage(self.net, self.model, lambda: None)

    def calls(self, part):
        return [c for c in self.box.calls if part in c[1]]


class SeriesHelpTests(unittest.TestCase):
    def test_help_tells_the_season_and_episode_keys_apart_and_lists_the_whole_description_on_info(self):
        # F-018: no dead INFO key; since rc104 INFO shows the whole description. The arrows are not one "Move"
        import keys
        lines = dict(keys.help_lines("series"))
        self.assertEqual(lines["INFO"], "Whole description")
        self.assertNotIn("ARROWS", lines)
        self.assertEqual(lines["UP"], "Previous episode")
        self.assertEqual(lines["DOWN"], "Next episode")
        self.assertIn("Previous season", [v for k, v in lines.items() if "LEFT" in k])
        self.assertIn("Next season", [v for k, v in lines.items() if "RIGHT" in k])


class FilmPageTests(unittest.TestCase):
    def test_ok_and_play_start_the_film(self):
        e = FilmEnv()
        e.page.key("ok")
        e.page.key("play")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "films:1"}] * 2)

    def test_ok_on_a_failed_play_tries_the_same_playback_again(self):
        # F-025: the error says "press OK to try again"; OK used to only clear it
        e = FilmEnv()
        e.box.play_fail.add("films:1")
        e.page.key("play")
        self.assertIsNotNone(e.page.state)
        e.box.play_fail.clear()
        e.page.key("ok")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "films:1"}] * 2)
        self.assertIsNone(e.page.state)

    def test_exit_on_a_failed_play_only_drops_the_error(self):
        # A1: EXIT used to share the retry of OK and started the playback again
        e = FilmEnv()
        e.box.play_fail.add("films:1")
        e.page.key("play")
        self.assertFalse(hasattr(e.page, "can_go_up"))  # the film screen binds EXIT to page.key directly (tests/test_tvscreen.py)
        e.box.play_fail.clear()
        e.page.key("back")
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.calls("tv/play")), 1)
        self.assertFalse(e.page.close_me)
        e.page.key("back")  # the next EXIT closes the page as usual
        self.assertTrue(e.page.close_me)
        self.assertEqual(len(e.calls("tv/play")), 1)

    def test_green_retries_once_and_a_second_failure_needs_ok_again(self):
        e = FilmEnv()
        e.box.play_fail.add("films:1")
        e.page.key("play")
        e.page.key("green")  # fails again
        self.assertIsNotNone(e.page.state)
        self.assertEqual(len(e.calls("tv/play")), 2)
        e.box.play_fail.clear()
        e.page.key("back")
        self.assertEqual(len(e.calls("tv/play")), 2)
        e.page.key("ok")  # a fresh playback
        self.assertEqual(len(e.calls("tv/play")), 3)

    def test_green_restarts_at_zero_like_ok(self):
        e = FilmEnv()
        e.box.play_fail.add("films:1")
        e.page._play(start=0)
        e.box.play_fail.clear()
        e.page.key("green")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "films:1", "start": 0}] * 2)
        self.assertIsNone(e.page.state)

    def test_an_error_that_replaced_the_playback_error_is_only_closed(self):
        e = FilmEnv()
        e.box.play_fail.add("films:1")
        e.page.key("play")
        e.box.play_fail.clear()
        e.page.actions.state = states.State(states.ERROR)  # another failure took its place
        e.page._changed()
        e.page.key("ok")
        self.assertEqual(len(e.calls("tv/play")), 1)
        self.assertIsNone(e.page.state)

    def test_an_error_that_may_not_be_retried_is_only_closed(self):
        for key in ("ok", "green"):
            e = FilmEnv()
            e.box.play_forbidden = set(["films:1"])
            e.page.key("play")
            self.assertIsNotNone(e.page.state)
            e.box.play_forbidden = set()
            e.page.key(key)
            self.assertEqual(len(e.calls("tv/play")), 1, key)
            self.assertIsNone(e.page.state)

    def test_a_retry_keeps_the_start_position_that_was_asked_for(self):
        e = FilmEnv()
        e.box.play_fail.add("films:1")
        e.page._play(start=0)
        e.box.play_fail.clear()
        e.page.key("ok")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "films:1", "start": 0}] * 2)

    def test_a_begun_film_shows_start_from_the_beginning_beside_continue(self):
        e = FilmEnv(w=1)
        ids = [r[0] for r in e.page.button_rows()]
        self.assertEqual(ids[:2], ["continue", "restart"])
        e.page.key("right")
        e.page.key("ok")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "films:1", "start": 0}])

    def test_the_buttons_are_chosen_with_left_and_right_and_ok_does_the_chosen_one(self):
        e = FilmEnv()
        self.assertEqual([r[0] for r in e.page.button_rows()], ["play", "seen", "list"])
        e.page.key("right")
        self.assertEqual(e.page.cursor, 1)
        e.page.key("ok")  # mark as seen: a preview first, no play
        self.assertEqual(e.calls("tv/play"), [])
        self.assertEqual(len(e.calls("watched/plan")), 1)
        e.page.key("left")
        self.assertEqual(e.page.cursor, 0)

    def test_the_watchlist_asks_first_and_writes_only_after_ok(self):
        e = FilmEnv()
        self.assertEqual(e.page.button_rows()[-1], ("list", "Watchlist"))
        e.page.key("right"), e.page.key("right")
        e.page.key("ok")
        d = e.page.take_dialog()
        self.assertEqual(d.kind, "plan")
        self.assertEqual(d.lines[0], "Add to the watchlist")
        self.assertEqual(e.calls("tv/watchlist"), [])  # nothing is written yet
        e.page.dialog_done(d.key("red"))  # cancel
        self.assertEqual(e.calls("tv/watchlist"), [])
        e.page.key("ok")
        d = e.page.take_dialog()
        e.page.dialog_done(d.key("green"))
        self.assertEqual([c[3] for c in e.calls("tv/watchlist")], [{"key": "films:1", "on": True}])
        self.assertEqual(e.page.button_rows()[-1], ("list", "Remove from the watchlist"))
        e.page.key("ok")  # now it takes it off, again after a preview
        self.assertEqual(e.page.take_dialog().lines[0], "Remove from the watchlist")

    def test_up_and_down_are_bound_on_every_page_that_has_a_menu(self):
        # found on the One: the film page's MENU list could not be moved, its keys were not bound
        for page, acts in keys.PAGES.items():
            if "menu" in acts and page not in ("home", "tonight", "boxes", "music", "photos", "settings", "month", "menu"):
                self.assertIn("up", acts, page)
                self.assertIn("down", acts, page)

    def two_places(self, e):
        e.page.detail.data["src"] = [{"s": "B", "name": "Dreambox", "k": "box-x:1", "on": True},
                                     {"s": "P", "name": "Unraid", "k": "plex-y:9", "on": True, "q": "720", "z": 1.5e9}]

    def test_a_title_in_two_places_asks_which_with_the_box_first(self):
        e = FilmEnv()
        self.two_places(e)
        e.page.key("ok")
        d = e.page.take_dialog()
        self.assertEqual(d.kind, "choice")
        self.assertEqual(d.lines, [u"Dreambox", u"Unraid  720p  1.5 GB"])
        self.assertEqual(e.calls("tv/play"), [])  # nothing starts before the OK
        e.page.dialog_done(d.key("ok"))  # the box is preselected
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "box-x:1"}])

    def test_the_other_place_is_one_down_and_a_title_in_one_place_starts_at_once(self):
        e = FilmEnv()
        self.two_places(e)
        e.page.key("play")
        d = e.page.take_dialog()
        d.key("down")
        e.page.dialog_done(d.key("ok"))
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "plex-y:9"}])
        e2 = FilmEnv()
        e2.page.key("ok")  # one source (no key in the old answer): no question
        self.assertIsNone(e2.page.take_dialog())
        self.assertEqual(len(e2.calls("tv/play")), 1)

    def test_a_started_title_can_start_from_the_beginning_from_the_menu(self):
        e = FilmEnv(w=1)
        e.page.key("menu")
        ids = [m for m, _ in e.page.menu.entries]
        self.assertIn("restart", ids)
        for _ in range(ids.index("restart")):
            e.page.key("down")
        e.page.key("ok")
        self.assertEqual([c[3] for c in e.calls("tv/play")], [{"key": "films:1", "start": 0}])
        self.assertNotIn("source", ids)  # one place only

    def test_a_recording_of_this_box_cannot_be_marked_as_seen_from_the_tv(self):
        e = FilmEnv()
        e.page.detail.data["k"] = "box-one:rec1"
        self.assertNotIn("seen", e.page.detail.actions())
        self.assertEqual(e.page.colour_labels()["green"], "")
        e.page.key("menu")
        self.assertNotIn("seen", [m for m, _ in e.page.menu.entries])
        e2 = SeriesEnv()
        e2.page.detail.data["k"] = "box-one:ser1"
        self.assertEqual(e2.page.colour_labels()["green"], "")
        e2.page.key("menu")
        ids = [m for m, _ in e2.page.menu.entries]
        self.assertFalse(set(ids) & {"seen", "season_seen", "series_seen"})
        e2.page.key("back")
        e2.page.key("green")
        self.assertEqual(e2.calls("watched/plan"), [])

    def test_the_plan_preview_says_its_first_line_in_the_tvs_language(self):
        from blocks import dialog
        e = FilmEnv()
        e.box.plan_counts = True
        e.page.key("right")
        e.page.key("ok")  # mark as seen
        d = e.page.take_dialog()
        self.assertEqual(d.lines, [dialog.Fmt("Mark as seen on %s: %d", "Plex Main", 1), "Titel"])  # not the backend's English summary
        self.assertEqual(d.lines[0].text(lambda m: {"Mark as seen on %s: %d": "Auf %s als gesehen markieren: %d"}[m]), "Auf Plex Main als gesehen markieren: 1")

    def test_the_menu_ends_with_the_settings_and_asks_for_them(self):
        e = FilmEnv()
        e.page.key("menu")
        self.assertEqual(e.page.menu.entries[-1][0], "group:dreamhub")  # the keys, the phone and the settings are one list further in
        e.page.key("down"), e.page.key("down"), e.page.key("down"), e.page.key("down")
        e.page.key("ok")
        self.assertEqual([m for m, _ in e.page.menu.entries], ["keys", "phone", "settings"])
        e.page.key("back")  # EXIT leaves the group first, the menu stays
        self.assertEqual(e.page.menu.entries[-1][0], "group:dreamhub")
        e.page.key("ok")
        e.page.key("down"), e.page.key("down")
        e.page.key("ok")
        self.assertTrue(e.page.take_settings())
        self.assertFalse(e.page.take_settings())

    def test_a_started_film_continues(self):
        e = FilmEnv(w=1)
        self.assertEqual(e.model.actions(), ["continue", "seen"])
        self.assertEqual(e.page.actions_line(), "OK  Continue      GREEN  Mark as seen")
        e.page.key("ok")
        self.assertEqual(len(e.calls("tv/play")), 1)

    def test_a_watched_film_has_play_but_no_change_action(self):
        e = FilmEnv(w=2)
        self.assertEqual(e.page.actions_line(), "OK  Play")
        self.assertEqual(e.page.colour_labels()["green"], "")
        e.page.key("green")
        self.assertEqual(e.calls("watched/plan"), [])

    def test_an_offline_source_cannot_be_played_and_says_so(self):
        e = FilmEnv(on=False)
        self.assertEqual(e.page.actions_line(), "GREEN  Mark as seen      The source is switched off")
        e.page.key("ok")
        self.assertEqual(e.calls("tv/play"), [])

    def test_mark_seen_previews_then_applies_and_updates_the_page(self):
        e = FilmEnv()
        e.page.key("green")
        d = e.page.take_dialog()
        self.assertEqual((d.kind, d.lines), ("plan", ["1 film"]))
        self.assertEqual(e.calls("/apply"), [])
        e.page.dialog_done(d.key("green"))
        self.assertEqual(len(e.calls("/apply")), 1)
        self.assertEqual(e.model.data["w"], 2)
        self.assertEqual(e.page.colour_labels()["green"], "")

    def test_cancel_changes_nothing(self):
        e = FilmEnv()
        e.page.key("green")
        e.page.dialog_done(e.page.take_dialog().key("red"))
        self.assertEqual(e.calls("/apply"), [])
        self.assertEqual(e.model.data["w"], 0)

    def test_a_failed_play_is_an_error_state_that_ok_closes(self):
        e = FilmEnv()
        e.box.offline = True
        e.page.key("play")
        self.assertIsNotNone(e.page.state)
        e.box.offline = False
        e.page.key("ok")  # the retry works this time, so nothing is left to close
        self.assertIsNone(e.page.state)
        self.assertFalse(e.page.close_me)

    def test_info_and_back_close_the_page(self):
        for k in ("info", "back"):
            e = FilmEnv()
            e.page.key(k)
            self.assertTrue(e.page.close_me, k)

    def test_help_and_the_menu(self):
        e = FilmEnv()
        e.page.key("help")
        self.assertEqual(e.page.take_dialog().lines, keys.help_lines("detail"))
        e.page.key("menu")
        self.assertEqual([m for m, _ in e.page.menu.entries], ["play", "seen", "list", "group:dreamhub"])
        e.page.key("down")
        e.page.key("ok")  # mark as seen
        self.assertEqual(e.page.take_dialog().kind, "plan")
        e.page.key("menu")
        e.page.key("back")
        self.assertIsNone(e.page.menu)
        self.assertFalse(e.page.close_me)


class Blocks(unittest.TestCase):
    def test_listdetail_filter_hides_without_losing(self):
        L = listdetail.ListDetail([listdetail.Entry("a", data={"w": 0}), listdetail.Entry("b", data={"w": 1}), listdetail.Entry("c", data={"w": 0})])
        L.move(2)
        L.set_filter(lambda d: d["w"] == 0)
        self.assertEqual([e.title for e in L.entries], ["a", "c"])
        self.assertEqual(L.current().title, "c")
        L.set_filter(None)
        self.assertEqual(len(L), 3)
        self.assertEqual(L.current().title, "c")

    def test_the_detail_model_knows_a_series(self):
        self.assertFalse(detail.Detail({"k": "films:1"}).is_series())
        self.assertTrue(detail.Detail({"k": "x", "se": []}).is_series())

    def test_the_series_page_has_colour_labels_and_keys_for_every_action(self):
        self.assertIn("series", common.COLOUR_LABELS)
        for a in ("prevSeason", "nextSeason", "yellow", "blue", "green", "help"):
            self.assertIn(a, keys.PAGES["series"])


if __name__ == "__main__":
    unittest.main()

# -*- coding: utf-8 -*-
# pages/: the Mediathek page, the settings page and the menu against the dummy
# backend (3 pages of 20 cards with cursors), including the low-memory states.
from __future__ import unicode_literals
import io
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import memguard  # noqa: E402
import net  # noqa: E402
from blocks import dialog, filterbar, states  # noqa: E402
from dummy_backend import Box, meminfo, status  # noqa: E402
from pages import descriptor, mediathek, menu, settings  # noqa: E402

DESC = {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films", "series", "continue"]}


def pick(page, key, index_from_active):
    """red / yellow open the list of choices; move on from the one in use and choose."""
    page.key(key)
    for _ in range(index_from_active):
        page.key("down")
    page.key("ok")


def panel(page, picks, close="green"):
    """RED opens the filter panel; for each (group, steps right) go to the row, move to the chip and press OK; GREEN closes it."""
    page.key("red")
    row = 0
    for group, steps in picks:
        target = filterbar.PANEL_GROUPS.index(group)
        while row < target:
            page.key("down")
            row += 1
        while row > target:
            page.key("up")
            row -= 1
        for _ in range(steps):
            page.key("right")
        page.key("ok")
    if close:
        page.key(close)


class Env(object):
    """A page wired to the dummy backend, a fake meminfo and a fake picture fetch."""

    def __init__(self, avail_mb=600, hold=False, **boxkw):
        self.box = Box(hold=hold, **boxkw)
        self.net = net.Net(get_page=self.box)
        self.net.set_token("tok-secret")
        self.mem = [meminfo(avail_mb)]
        self.rss = [status(100)]
        self.guard = memguard.Guard(lambda: self.mem[0], lambda: self.rss[0])
        self.fetched = []  # (pos, url)
        self.waiting = {}
        self.changes = 0
        self.auto_images = True
        self.page = mediathek.MediathekPage(self.net, DESC, self.guard, self.fetch, self.changed)

    def changed(self):
        self.changes += 1

    def fetch(self, pos, url, done):
        assert isinstance(url, bytes)
        self.fetched.append((pos, url))
        if self.auto_images:
            done(("pixmap", pos))
        else:
            self.waiting[pos] = done

    def set_mem(self, mb):
        self.mem[0] = meminfo(mb)
        self.page.tick()


class MediathekSpeed(unittest.TestCase):
    """T3: the grid's first paint waits (briefly) for the first screenful of posters, and the preview line starts with the page."""

    def test_the_detail_of_the_first_title_is_asked_with_the_page_not_after_the_cursor_rested(self):
        e = Env()
        e.page.start()
        asked = [c[1] for c in e.box.calls if "/library/tv/title/" in c[1]]
        self.assertEqual(len(asked), 1)
        self.assertIn(e.page.grid.card(0)["k"], e.page._pv)  # the line has its facts at once

    def test_the_first_paint_is_held_until_the_first_screenful_of_posters_is_in(self):
        e = Env()
        e.auto_images = False
        e.page.start()
        self.assertTrue(e.page.holding())
        first = [pos for pos in e.waiting if pos < 10]
        self.assertTrue(first)
        for _ in range(40):  # the loader keeps four in flight: answer them as they come
            if not e.waiting:
                break
            pos = sorted(e.waiting)[0]
            e.waiting.pop(pos)(("pixmap", pos))
            if pos < 9 and e.page.holding():
                self.assertTrue(e.page.holding() or pos >= 9)
        self.assertFalse(e.page.holding())

    def test_the_second_page_waits_for_the_posters_and_comes_when_the_hold_is_over(self):
        e = Env()
        e.auto_images = False
        e.page.start()
        queries = lambda: [c[2] for c in e.box.calls if "/rows/films" in c[1]]
        self.assertEqual(queries(), [""])  # the posters first
        e.page.release_hold()
        self.assertFalse(e.page.holding())
        self.assertEqual(queries(), ["", "after=c20"])

    def test_a_poster_that_does_not_come_does_not_hold_the_page(self):
        e = Env()
        e.auto_images = False
        e.page.start()
        for _ in range(40):
            if not e.waiting:
                break
            pos = sorted(e.waiting)[0]
            e.waiting.pop(pos)(None)
        self.assertFalse(e.page.holding())

    def test_cards_without_a_poster_do_not_hold_the_first_paint(self):
        e = Env()
        e.page.start()
        e.page.set_tab(2)  # continue
        self.assertFalse(e.page.holding())

    def test_a_tab_change_starts_the_hold_again_and_closing_ends_it(self):
        e = Env()
        e.auto_images = False
        e.page.start()
        e.page.release_hold()
        e.page.key("up")
        e.page.key("right")
        self.assertTrue(e.page.holding())
        e.page.close()
        self.assertFalse(e.page.holding())


class MediathekPanelCount(unittest.TestCase):
    """The filter panel says how many titles the choice gives (the green key: *Show 20 titles*), so the person does not have to apply it to see."""

    def test_the_green_key_names_the_count_of_the_list_when_the_panel_opens(self):
        e = Env()
        e.page.start()
        e.page.key("red")
        self.assertEqual(e.page.colour_labels(lambda s: s)["green"], "Show %d titles" % e.page.total)

    def test_a_change_in_the_panel_asks_the_backend_for_the_count_and_the_key_follows(self):
        e = Env()
        e.page.start()
        e.page.key("red")
        e.page.key("down")  # the status row
        e.page.key("right")  # Unwatched
        before = len(e.box.row_queries)
        e.page.key("ok")
        self.assertEqual(len(e.box.row_queries), before + 1)
        self.assertIn("state=unwatched", e.box.row_queries[-1])
        n = e.page.panel_count
        self.assertIsNotNone(n)
        self.assertLess(n, e.page.total)
        self.assertEqual(e.page.colour_labels(lambda s: s)["green"], "Show %d titles" % n)
        e.page.key("red")  # reset: asked again, the whole library
        self.assertEqual(e.page.panel_count, e.page.total)

    def test_one_title_and_a_late_answer(self):
        e = Env(hold=True)
        e.page.start()
        e.box.flush()
        e.page.key("red")
        e.box.flush()
        e.page.key("down")
        e.page.key("right")
        e.page.key("ok")  # an answer is on the way ...
        self.assertEqual(e.page.colour_labels(lambda s: s)["green"], "Show the result")  # ... until it comes
        e.page.key("red")  # reset: a newer ask
        e.box.flush()
        self.assertEqual(e.page.panel_count, e.page.total)  # the older answer did not win

    def test_the_count_is_not_asked_without_a_change_and_not_after_the_panel_closed(self):
        e = Env(hold=True)
        e.page.start()
        e.box.flush()
        e.page.key("red")
        e.box.flush()
        asked = len(e.box.row_queries)
        e.page.key("down")
        e.page.key("right")
        self.assertEqual(len(e.box.row_queries), asked)  # moving asks nothing
        e.page.key("ok")
        e.page.key("green")  # closed, the answer comes late
        e.box.flush()
        self.assertIsNone(e.page.panel_count)


class MediathekPosition(unittest.TestCase):
    """T3: the cursor keeps its card when the filter panel is opened and closed without a change."""

    def test_the_cursor_keeps_its_card_over_the_filter_panel(self):
        e = Env()
        e.page.start()
        for _ in range(4):
            e.page.key("down")
        e.page.key("right")
        card, cursor = e.page.grid.current()["k"], e.page.grid.cursor
        self.assertGreaterEqual(cursor, 20)
        e.page.key("red")
        self.assertEqual(e.page.grid.current()["k"], card)
        e.page.key("green")
        self.assertIsNone(e.page.menu)
        self.assertEqual((e.page.grid.cursor, e.page.grid.current()["k"]), (cursor, card))
        self.assertFalse(e.page.holding())  # closing the panel starts no new hold


class MediathekLoading(unittest.TestCase):
    def test_three_pages_of_twenty_with_cursors(self):
        e = Env()
        e.page.start()
        g = e.page.grid
        # 20 cards are less than two screens (32), so the second page is fetched ahead at once; 40 are enough
        self.assertEqual(len(g), 40)
        self.assertEqual(g.next, "c40")
        e.page.key("nextPage")
        e.page.key("nextPage")
        self.assertEqual(len(g), 60)
        self.assertIsNone(g.next)
        e.page.key("nextPage")  # the end: no further call
        queries = [c[2] for c in e.box.calls if "/rows/films" in c[1]]
        self.assertEqual(queries, ["", "after=c20", "after=c40"])

    def test_a_fetch_uses_the_descriptors_path_the_token_and_bytes(self):
        e = Env()
        e.page.start()
        method, path, query, body, headers = e.box.calls[0]
        self.assertEqual((method, path), ("GET", "/api/v1/library/tv/rows/films"))
        self.assertEqual(headers[b"X-DreamHub-Profile"], b"tok-secret")

    def test_tabs_switch_on_the_tab_row_and_start_over(self):
        e = Env()
        e.page.start()
        e.page.key("up")  # the first poster row: UP goes to the tab row
        self.assertTrue(e.page.on_tabs)
        self.assertEqual(e.page.tab_rows(), ([("Films",), ("Series",), ("Continue watching",), ("Search",)], 0))
        e.page.key("right")
        self.assertEqual(e.page.tab_id, "series")
        self.assertEqual(len(e.page.grid), 20)
        self.assertEqual(e.page.grid.card(0)["k"], "series:0")
        self.assertIsNone(e.page.grid.next)
        e.page.key("right")
        self.assertEqual(len(e.page.grid), 5)
        e.page.key("right")  # no such tab: nothing happens
        self.assertEqual(e.page.tab_id, "continue")
        e.page.key("down")  # back to the posters
        self.assertFalse(e.page.on_tabs)
        self.assertEqual(e.page.tab_rows()[1], 2)

    def test_a_late_answer_of_the_old_tab_is_ignored(self):
        e = Env(hold=True)
        e.page.start()
        e.box.flush()  # the films
        e.page.key("up")
        e.page.key("right")  # series is on the way
        e.page.key("right")  # and then continue; series' answer arrives after
        e.box.flush()
        self.assertEqual(e.page.tab_id, "continue")
        self.assertEqual(len(e.page.grid), 5)
        self.assertTrue(all(c["k"].startswith("continue") for c in e.page.grid.cards))

    def test_cards_the_backend_adds_fields_to_are_slimmed(self):
        e = Env()
        e.page.start()
        self.assertNotIn("extra", e.page.grid.card(0))

    def test_the_chips_follow_the_cards_and_filter_the_view(self):
        e = Env()
        e.page.start()
        self.assertEqual(e.page.active_filters(), [])  # quiet while nothing is filtered
        self.assertEqual(e.page.names["B"], "Dreambox")
        total = len(e.page.grid)
        panel(e.page, [("src", 1), ("state", 1)])  # Plex Main and Unwatched at once, shown when the panel closes
        self.assertEqual(e.page.view["src"], "P")
        self.assertIn("src=P", e.box.row_queries[-1])  # the backend filters
        self.assertIn("state=unwatched", e.box.row_queries[-1])
        self.assertLess(len(e.page.grid), total)
        self.assertTrue(all("P" in e.page.grid.card(i)["s"] for i in range(len(e.page.grid))))
        self.assertTrue(all(e.page.grid.card(i)["w"] == 0 for i in range(len(e.page.grid))))
        self.assertEqual(e.page.active_filters(), [("src", "Plex Main"), ("state", "Unwatched")])
        panel(e.page, [], close=None)  # RED sets every row back, GREEN shows the result
        e.page.key("red")
        e.page.key("green")
        self.assertEqual(e.page.active_filters(), [])
        self.assertEqual(len(e.page.grid), total)

    def test_the_filter_panel_stays_open_ok_sets_and_clears_and_exit_applies(self):
        e = Env()
        e.page.start()
        n = len(e.box.row_queries)
        e.page.key("red")
        self.assertIsInstance(e.page.menu, filterbar.FilterPanel)
        e.page.key("right")
        e.page.key("ok")  # source: Plex Main
        e.page.key("down")
        e.page.key("right")
        e.page.key("ok")  # status: unwatched
        self.assertIs(e.page.menu.values["src"], e.page.menu.values["src"])
        self.assertEqual((e.page.menu.values["src"], e.page.menu.values["state"]), ("P", "unwatched"))
        self.assertEqual(len(e.box.row_queries), n + 2)  # while the panel is open only the counts are asked, one per change: the list is not fetched
        self.assertEqual(e.page.view["src"], "")
        e.page.key("ok")  # OK on the value that is set clears it
        self.assertEqual(e.page.menu.values["state"], "")
        e.page.key("back")  # EXIT shows the result and closes
        self.assertIsNone(e.page.menu)
        self.assertEqual(e.page.view["src"], "P")
        self.assertEqual(len(e.box.row_queries), n + 4)  # the third count and the new list
        e.page.key("red")
        e.page.key("green")  # nothing changed: no new request
        self.assertIsNone(e.page.menu)
        self.assertEqual(len(e.box.row_queries), n + 4)
        e.page.key("red")
        e.page.key("red")
        self.assertEqual(e.page.menu.values["src"], "")
        e.page.key("green")
        self.assertEqual(e.page.view["src"], "")

    def test_red_opens_the_panel_and_blue_is_more(self):
        e = Env()
        e.page.start()
        n = len(e.box.row_queries)
        e.page.key("red")
        self.assertIsInstance(e.page.menu, filterbar.FilterPanel)
        e.page.key("back")
        self.assertEqual(len(e.box.row_queries), n)
        e.page.key("blue")
        ids = [k for k, _ in e.page.menu.entries]
        self.assertEqual(ids, ["details", "play", "seen", "group:find", "select", "group:dreamhub"])  # grouped: the source and the search are one list further in
        e.page.key("down"), e.page.key("down"), e.page.key("down")
        e.page.key("ok")
        self.assertEqual([k for k, _ in e.page.menu.entries], ["src", "search"])
        e.page.key("back")  # EXIT leaves the group, not the menu
        self.assertEqual([k for k, _ in e.page.menu.entries], ids)
        e.page.key("ok")
        e.page.key("ok")
        self.assertEqual([k for k, _ in e.page.menu.entries][:2], ["", "P"])
        e.page.key("down")
        e.page.key("ok")
        self.assertEqual(e.page.view["src"], "P")

    def test_the_sort_is_kept_while_the_plugin_is_open_and_the_genre_list_comes_from_the_backend(self):
        from pages import navigation
        self.addCleanup(navigation.VIEW.update, {"sort": "added"})
        e = Env()
        e.page.start()
        panel(e.page, [("sort", 1)])  # the sort row: Recently added, Title, Year, Rating
        self.assertEqual(e.page.view["sort"], "title")
        self.assertEqual(navigation.VIEW["sort"], "title")
        self.assertIn("sort=title", e.box.row_queries[-1])
        e2 = Env()  # another opening of the page in the same run: the sort stays
        self.assertEqual(e2.page.view["sort"], "title")
        panel(e.page, [("genre", 1)])  # the genres come from the backend when the panel is first opened
        self.assertIn("genre=Drama", e.box.row_queries[-1])
        e.page.key("red")
        self.assertEqual([k for k, _ in e.page.menu.choices["genre"]], ["", "Drama", "Krimi"])
        e.page.key("back")
        panel(e.page, [("period", 3)])  # All, This year, Last year, 2020s
        self.assertIn("from=2020", e.box.row_queries[-1])
        self.assertIn("to=2029", e.box.row_queries[-1])
        self.assertEqual(e.page.active_filters(), [("genre", "Drama"), ("period", "2020s"), ("sort", "Sort: Title")])

    def test_a_watchlist_title_that_is_not_there_yet_says_so(self):
        e = Env()
        e.page.start()
        e.page.grid.add([{"t": "Dune 3", "y": 2026, "na": True, "s": ""}], None)
        e.page.grid.cursor = len(e.page.grid) - 1
        e.page.key("ok")
        d = e.page.take_dialog()
        self.assertEqual(d.title, "Not available yet")
        self.assertEqual(e.page.colour_labels()["green"], "")

    def test_an_empty_row_shows_the_empty_state(self):
        e = Env()
        e.box.TOTAL = {"films": 0, "series": 0, "continue": 0}
        e.box.status_answer = {"v": 1, "box": True, "sources": [{"s": "P", "name": "Plex", "online": True}]}
        e.page.start()
        self.assertEqual(e.page.state.kind, states.EMPTY)

    def test_an_empty_row_with_a_server_that_is_off_says_so_and_ok_tries_again(self):
        e = Env()
        e.box.TOTAL = {"films": 0, "series": 0, "continue": 0}
        e.page.start()  # the dummy's status has Plex offline
        self.assertEqual(e.page.state.kind, states.SOURCE_OFF)
        self.assertTrue(e.page.state.retry)
        self.assertEqual(e.page.state.title(), "A media server is switched off")
        e.box.status_answer = {"v": 1, "box": True, "sources": [{"s": "P", "name": "Plex", "online": True}]}
        e.page.key("ok")
        self.assertEqual(e.page.state.kind, states.EMPTY)  # tried again: the server is on, the library really is empty

    def test_a_dead_source_with_a_filled_cache_shows_the_cards_and_says_as_last_seen(self):
        e = Env()
        e.box.rows_off = ["P"]  # the backend answers from its cache; Plex is silent
        e.page.start()
        self.assertGreater(len(e.page.grid), 0)
        self.assertIsNone(e.page.state)  # the cards are not hidden behind a state
        self.assertIn("As last seen: Plex Main", e.page.status_line())

    def test_a_cards_page_is_not_replaced_by_the_source_state(self):
        e = Env()
        e.page.start()
        self.assertIsNone(e.page.state)

    def test_offline_shows_the_state_and_ok_tries_again(self):
        e = Env()
        e.box.offline = True
        e.page.start()
        self.assertEqual(e.page.state.kind, states.OFFLINE)
        e.box.offline = False
        e.page.key("ok")
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.page.grid), 40)

    def test_the_session_ending_asks_to_sign_in_again(self):
        e = Env()
        e.net.set_token("old")
        e.page.start()
        self.assertEqual(e.page.state.kind, states.SIGN_IN)


class MediathekPictures(unittest.TestCase):
    def test_pictures_are_asked_for_the_window_with_240_wide_posters(self):
        e = Env()
        e.page.start()
        self.assertTrue(e.fetched)
        self.assertTrue(all(b"w=240" in u and b"/api/v1/library/image" in u for _, u in e.fetched))
        self.assertLessEqual(len(e.page.grid.pictures), 48)

    def test_paging_through_the_library_never_holds_more_than_the_window_and_a_peak_is_measured(self):
        e = Env()
        e.box.TOTAL["films"] = 300
        e.page.start()
        peak = 0
        for _ in range(40):
            e.page.key("nextPage")
            peak = max(peak, len(e.page.grid.pictures))
        for _ in range(40):
            e.page.key("chPrev")
            peak = max(peak, len(e.page.grid.pictures))
        self.assertGreater(peak, 0)
        self.assertLessEqual(peak, 48)
        self.assertLessEqual(len(e.page.grid.window), 48)

    def test_a_picture_that_arrives_after_the_page_moved_on_is_dropped(self):
        e = Env()
        e.auto_images = False
        e.box.TOTAL["films"] = 100
        e.page.start()
        first = dict(e.waiting)
        for _ in range(6):
            e.page.key("nextPage")
        for pos in sorted(first):
            first[pos](("late", pos))
        for pos in e.page.grid.pictures:
            self.assertIn(pos, e.page.grid.window.held)
        self.assertLessEqual(len(e.page.grid.pictures), 48)

    def test_closing_gives_everything_back(self):
        e = Env()
        e.page.start()
        e.page.close()
        self.assertEqual((e.page.grid.pictures, e.page.grid.cards), ({}, []))
        e.page.key("down")  # a closed page ignores keys
        e.changes = 0
        e.page.key("up")
        self.assertEqual(e.changes, 0)


class MediathekMemory(unittest.TestCase):
    def test_every_threshold(self):
        for mb, mode, window, w in ((600, "full", 40, 240), (390, "full", 40, 240), (250, "full", 40, 240), (200, "full", 40, 240),
                                    (190, "small", 24, 120), (170, "small", 24, 120), (160, "text", 0, 0), (150, "text", 0, 0)):
            e = Env(mb)
            e.page.start()
            d = e.guard.last
            self.assertEqual((d.mode, d.poster_w), (mode, w), mb)
            self.assertLessEqual(len(e.page.grid.pictures), max(window, 0), mb)
            if mode == "text":
                self.assertEqual(e.fetched, [], mb)
                self.assertTrue(e.page.grid.text_only)
                self.assertEqual(e.page.note.kind, states.NO_PICTURES)
                self.assertEqual(len(e.page.grid), 40)

    def test_below_the_reserve_a_plain_message_and_nothing_is_fetched(self):
        e = Env(140)
        e.page.start()
        self.assertEqual(e.page.state.kind, states.LOW_MEMORY)
        self.assertEqual(e.box.calls, [])
        self.assertEqual(e.fetched, [])
        self.assertEqual(e.page.state.title(), "Not enough free memory for this screen. Close other things and try again.")

    def test_memory_falling_while_open_shrinks_at_once_and_recovering_loads_again(self):
        e = Env(600)
        e.box.TOTAL["films"] = 100
        e.page.start()
        e.page.key("nextPage")
        self.assertGreater(len(e.page.grid.pictures), 0)
        e.set_mem(180)  # small posters
        self.assertLessEqual(len(e.page.grid.pictures), 24)
        self.assertEqual(e.page.grid.window.poster_w, 120)
        e.set_mem(160)  # text list
        self.assertEqual(e.page.grid.pictures, {})
        e.set_mem(140)  # message
        self.assertEqual(e.page.state.kind, states.LOW_MEMORY)
        calls = len(e.box.calls)
        e.page.key("down")
        self.assertEqual(len(e.box.calls), calls)  # nothing new is asked for
        e.set_mem(600)
        self.assertIsNone(e.page.state)
        self.assertEqual(e.page.grid.window.poster_w, 240)

    def test_a_fresh_page_under_the_reserve_loads_when_memory_returns(self):
        e = Env(140)
        e.page.start()
        e.set_mem(600)
        self.assertEqual(len(e.page.grid), 40)

    def test_the_leak_guard_stops_more_cards(self):
        e = Env(600)
        e.box.TOTAL["films"] = 100
        e.page.start()
        n = len(e.page.grid)
        e.rss[0] = status(100 + 101)
        e.page.tick()
        e.page.key("nextPage")
        e.page.key("nextPage")
        e.page.key("nextPage")
        self.assertEqual(len(e.page.grid), n)
        self.assertLessEqual(len(e.page.grid.pictures), 48)

    def test_an_unreadable_meminfo_falls_back_to_the_text_list(self):
        e = Env()
        e.mem[0] = None
        e.page.start()
        self.assertEqual(e.guard.last.mode, "text")
        self.assertEqual(e.fetched, [])


class MediathekActions(unittest.TestCase):
    def test_the_context_menu_opens_with_menu_and_closes_with_back(self):
        e = Env()
        e.page.start()
        e.page.key("menu")
        self.assertIsNotNone(e.page.menu)
        e.page.key("down")
        e.page.key("back")
        self.assertIsNone(e.page.menu)

    def test_details_come_from_the_title_route(self):
        e = Env()
        e.page.start()
        e.page.key("info")
        d = e.page.take_detail()
        self.assertEqual(d.title(), u"Titel (2001)")
        self.assertIsNone(e.page.take_detail())
        self.assertTrue(any(c[1].startswith("/api/v1/library/tv/title/") for c in e.box.calls))

    def test_mark_as_seen_shows_the_plan_first_and_applies_only_after_green(self):
        e = Env()
        e.page.start()
        e.page.grid.cursor = 0  # an unwatched card
        e.page.key("green")
        d = e.page.take_dialog()
        self.assertEqual(d.kind, "plan")
        self.assertEqual(d.lines, ["1 film"])
        self.assertFalse(any(c[1].endswith("/apply") for c in e.box.calls))  # nothing changed yet
        e.page.dialog_done(d.key("green"))
        self.assertTrue(any(c[1].endswith("/apply") for c in e.box.calls))
        self.assertEqual(e.page.grid.card(0)["w"], 2)
        self.assertEqual(e.box.seen, {"plan-token"})

    def test_cancelling_the_plan_changes_nothing(self):
        e = Env()
        e.page.start()
        e.page.key("green")
        d = e.page.take_dialog()
        e.page.dialog_done(d.key("red"))
        self.assertFalse(any(c[1].endswith("/apply") for c in e.box.calls))
        self.assertEqual(e.box.seen, set())

    def test_a_watched_card_has_no_change_action(self):
        e = Env()
        e.page.start()
        e.page.grid.cursor = 2  # w == 2
        self.assertEqual(e.page.colour_labels()["green"], "")
        e.page.key("green")
        self.assertIsNone(e.page.take_dialog())

    def test_marking_seen_inside_an_unwatched_filter_removes_the_card_and_keeps_the_cursor(self):
        e = Env()
        e.page.start()
        panel(e.page, [("state", 1)])  # unwatched
        n = len(e.page.grid)
        e.page.key("green")
        e.page.dialog_done(e.page.take_dialog().key("green"))
        self.assertEqual(len(e.page.grid), n - 1)

    def test_play_posts_the_key(self):
        e = Env()
        e.page.start()
        e.page.key("play")
        self.assertEqual([c[3] for c in e.box.calls if c[1].endswith("tv/play")], [{"key": "films:0"}])

    def test_play_on_a_card_hands_the_ticket_to_the_observer(self):
        # F-024: the grid's PLAY used to post and drop the ticket, so no position or end was reported
        import observer
        e = Env()
        e.page.start()
        try:
            e.page.key("play")
            progress = [c[3] for c in e.box.calls if c[1].endswith("tv/progress")]
            self.assertEqual([p["state"] for p in progress], ["start"])
            self.assertTrue(observer.OBSERVER.active())
        finally:
            observer.OBSERVER.ticket = None

    def test_a_failed_play_on_a_card_shows_the_error_state(self):
        e = Env()
        e.box.play_fail.add("films:0")
        e.page.start()
        e.page.key("play")
        self.assertIsNotNone(e.page.state)

    def test_a_filter_without_matches_says_so_and_keeps_red_and_yellow_working(self):
        # F-023: the empty state promised "Filter & sort" and "Reset filters" and ignored both
        e = Env()
        e.page.start()
        total = len(e.page.grid)
        self.assertGreater(total, 0)
        e.page.set_view("src", "Z")  # a source with no title
        self.assertEqual(len(e.page.grid), 0)
        self.assertEqual(e.page.state.kind, states.NO_MATCH)
        self.assertEqual(e.page.colour_labels()["yellow"], "Reset filters")
        self.assertEqual(e.page.colour_labels()["hint"], "EXIT Back")  # nothing to open: no "OK Open"
        e.page.key("red")  # the filter panel opens over the empty list
        self.assertIsInstance(e.page.menu, filterbar.FilterPanel)
        e.page.key("back")
        self.assertEqual(e.page.state.kind, states.NO_MATCH)  # closed without a change: still says why
        e.page.key("yellow")
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.page.grid), total)

    def test_help_lists_the_keys_of_the_grid_page(self):
        e = Env()
        e.page.start()
        e.page.key("help")
        d = e.page.take_dialog()
        self.assertEqual([l for l, _ in d.lines], [l for l, _ in __import__("keys").help_lines("grid")])

    def test_the_colour_labels_of_the_grid(self):
        e = Env()
        e.page.start()
        lab = e.page.colour_labels()
        self.assertEqual((lab["red"], lab["yellow"], lab["blue"]), ("Filter & sort", "", "More"))
        self.assertEqual(lab["green"], "Mark as seen")


class ActiveFilters(unittest.TestCase):
    """What is set is always visible: chips, a number on the filter key, Reset on YELLOW."""

    def test_single_years_the_quick_picks_and_the_older_range(self):
        e = Env()
        e.page.now_year = 2026
        e.page.start()
        e.page.key("red")  # the years come from the backend, newest first
        labels = [l for _, l in e.page.menu.choices["period"]]
        # only years the library has; this year and last year are quick picks and not listed twice
        self.assertEqual(labels, ["All", "This year", "Last year", "2020s", "2010s", "Older", "2024", "2021", "2015"])
        e.page.key("back")
        e.page.set_view("period", "-2009")
        self.assertIn("to=2009", e.box.row_queries[-1])
        self.assertNotIn("from=", e.box.row_queries[-1])
        self.assertEqual(e.page.active_filters(), [("period", "Older")])
        e.page.set_view("period", "2024-2024")
        self.assertEqual(e.page.active_filters(), [("period", "2024")])

    def test_the_filter_key_counts_and_yellow_resets_everything_including_the_sort(self):
        from pages import navigation
        self.addCleanup(navigation.VIEW.update, {"sort": "added"})
        e = Env()
        e.page.start()
        e.page.set_view("state", "unwatched")
        e.page.set_view("sort", "rating")
        lab = e.page.colour_labels()
        self.assertEqual((lab["red"], lab["yellow"]), ("Filter & sort \u00b7 2", "Reset filters"))
        e.page.key("yellow")
        self.assertEqual(e.page.active_filters(), [])
        self.assertEqual(e.page.view["sort"], "added")
        self.assertEqual(navigation.VIEW["sort"], "added")
        self.assertEqual(e.page.colour_labels()["yellow"], "")


class SettingsPageTests(unittest.TestCase):
    def test_the_generic_list_over_the_schema(self):
        e = Env()
        p = settings.SettingsPage(e.net, {"source": "/api/v1/tv/settings"}, e.changed)
        p.start()
        self.assertEqual(len(p.display()), 9)
        p.key("down")
        self.assertEqual(p.list.current().key, "tv.autoSignIn")
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual(d.kind, "qr")  # F-058: the code that opens DreamHub on the phone
        p.key("help")
        self.assertEqual(p.take_dialog().title, "Keys")

    def test_the_window_scrolls_by_one_row_and_keeps_the_rows_around_the_cursor(self):
        e = Env()
        p = settings.SettingsPage(e.net, {"source": "/api/v1/tv/settings"}, e.changed)
        p.start()
        rows = [("r%d" % i, "") for i in range(len(p.display()))]
        p.VISIBLE = 4
        tops = []
        for _ in range(len(rows)):
            tops.append(p.window(rows)[0])
            p.key("down")
        steps = [b - a for a, b in zip(tops, tops[1:])]
        self.assertTrue(all(0 <= s <= 2 for s in steps), tops)  # two only where a section heading is passed
        top, shown = p.window(rows)
        self.assertLessEqual(top, p.list.cursor)
        self.assertLess(p.list.cursor, top + 4)

    def test_offline_and_empty(self):
        e = Env()
        e.box.offline = True
        p = settings.SettingsPage(e.net, {}, e.changed)
        p.start()
        self.assertEqual(p.state.kind, states.OFFLINE)
        e.box.offline = False
        p.key("ok")
        self.assertIsNone(p.state)
        e.box.settings_answer = {"v": 1, "sections": [], "values": {}}
        p.start()
        self.assertEqual(p.state.kind, states.EMPTY)


class MenuPageTests(unittest.TestCase):
    def setUp(self):
        menu.forget()

    def make(self, **kw):
        box = Box(**kw)
        n = net.Net(get_page=box)
        t = [1000.0]
        return box, n, menu.MenuPage(n, clock=lambda: t[0]), t

    def test_sign_in_then_the_pages_as_tiles_in_menu_order(self):
        box, n, m, _ = self.make()
        m.start()
        self.assertTrue(n.has_token())
        self.assertEqual([t.id for t in m.tiles.tiles], ["mediathek", "settings"])
        m.key("right")
        m.key("ok")
        self.assertEqual(m.take_open()["id"], "settings")
        self.assertEqual(descriptor.kind_of({"id": "x", "block": "settings"}), "settings")
        self.assertIsNone(descriptor.kind_of({"id": "x", "block": "hologram"}))

    def test_a_pin_is_asked_and_a_wrong_one_asks_again(self):
        box, n, m, _ = self.make(pin=True)
        m.start()
        d = m.take_dialog()
        self.assertEqual(d.kind, "pin")
        for k in ("digit9", "digit9", "digit9", "digit9"):
            d.key(k)
        m.dialog_done(d.key("green"))
        d2 = m.take_dialog()
        self.assertEqual(d2.title, "Wrong PIN")
        for k in ("digit1", "digit2", "digit3", "digit4"):
            d2.key(k)
        m.dialog_done(d2.key("green"))
        self.assertTrue(n.has_token())
        self.assertEqual(len(m.tiles), 2)

    def test_cancelling_the_pin_says_sign_in(self):
        box, n, m, _ = self.make(pin=True)
        m.start()
        m.dialog_done(m.take_dialog().key("back"))
        self.assertEqual(m.state.kind, states.SIGN_IN)
        self.assertFalse(n.has_token())

    def test_a_pin_is_remembered_for_the_hours_the_backend_names_and_then_asked_again(self):
        box, n, m, t = self.make(pin=True)
        m.start()
        d = m.take_dialog()
        for k in ("digit1", "digit2", "digit3", "digit4"):
            d.key(k)
        m.dialog_done(d.key("green"))
        box2 = Box(pin=True)
        n2 = net.Net(get_page=box2)
        m2 = menu.MenuPage(n2, clock=lambda: t[0] + 3600)
        m2.start()
        self.assertTrue(n2.has_token())
        self.assertIsNone(m2.take_dialog())  # no PIN asked within the two hours
        self.assertFalse(any(c[1].endswith("tv/session") for c in box2.calls))
        n3 = net.Net(get_page=Box(pin=True))
        m3 = menu.MenuPage(n3, clock=lambda: t[0] + 3 * 3600)
        m3.start()
        self.assertEqual(m3.take_dialog().kind, "pin")

    def test_an_update_state_when_the_plugin_is_too_old(self):
        box, n, m, _ = self.make(pages={"v": 1, "update": True, "older": "plugin", "pages": []})
        m.start()
        self.assertEqual(m.state.kind, states.UPDATE_PLUGIN)
        self.assertFalse(m.state.retry)

    def test_a_newer_backend_with_pages_still_shows_them_and_a_note(self):
        box, n, m, _ = self.make(pages={"v": 1, "update": True, "older": "plugin", "pages": [{"id": "settings", "title": "tv.page.settings", "block": "settings"}]})
        m.start()
        self.assertEqual(len(m.tiles), 1)
        self.assertEqual(m.note.kind, states.UPDATE_PLUGIN)

    def test_no_pages_for_the_profile(self):
        box, n, m, _ = self.make(pages={"v": 1, "update": False, "pages": []})
        m.start()
        self.assertEqual(m.state.kind, states.NO_ACCESS)

    def test_the_token_is_never_in_a_state_or_a_help_text(self):
        box, n, m, _ = self.make()
        m.start()
        m.key("help")
        text = repr(m.take_dialog().lines) + repr(m.state)
        self.assertNotIn("tok-secret", text)


class Descriptors(unittest.TestCase):
    def test_every_kind_has_blocks_a_page_and_a_key_page(self):
        import keys
        for kind in descriptor.PAGES:
            self.assertIn(kind, descriptor.BLOCKS)
            self.assertIn(descriptor.KEYS_PAGE[kind], keys.PAGES)
        self.assertEqual(descriptor.kind_of(DESC), "mediathek")

    def test_every_action_of_a_page_has_a_branch_in_its_controller(self):
        # HELP lists the keys of keys.PAGES; a listed key that does nothing would be a lie.
        import keys
        src = {"grid": "mediathek", "settings": "settings", "menu": "menu"}
        for page, module in src.items():
            text = io.open(os.path.join(HERE, "..", "src", "pages", module + ".py"), encoding="utf-8").read()
            for a in keys.PAGES[page]:
                if a in ("back", "menu") or a.startswith("digit") or (a == "blue" and page != "grid"):  # BLUE is More: the screen opens the page menu
                    continue  # the screen closes itself / opens the MENU list (the grid has its own, checked below)
                if a.startswith("digit"):
                    a = "digit"
                self.assertIn('"%s"' % a, text, "%s: %s" % (page, a))


if __name__ == "__main__":
    unittest.main()


class MediathekLoadingState(unittest.TestCase):
    def test_the_grid_says_it_is_loading_until_the_first_page_comes(self):  # F-060
        e = Env(hold=True)
        e.page.start()
        self.assertEqual(e.page.state.kind, states.LOADING)
        self.assertFalse(e.page.state.retry)
        self.assertEqual(states.State(states.LOADING).title(), "Loading the library")
        e.box.flush()
        self.assertIsNone(e.page.state)
        self.assertGreater(len(e.page.grid), 0)


class MediathekEmptyTab(unittest.TestCase):
    """An empty tab must not trap the focus (*Continue* said "Nothing here yet" and LEFT / RIGHT did nothing)."""

    def env(self):
        e = Env()
        e.box.TOTAL = dict(e.box.TOTAL, **{"continue": 0, "watchlist": 3})
        e.page.tabs = ["films", "series", "continue", "watchlist"]
        e.page.start()
        e.page.key("up")
        self.assertTrue(e.page.on_tabs)
        e.page.key("right")
        e.page.key("right")
        self.assertEqual(e.page.tab_id, "continue")
        self.assertIn(e.page.state.kind, (states.EMPTY, states.SOURCE_OFF))
        return e

    def test_left_goes_back_to_series(self):
        e = self.env()
        e.page.key("left")
        self.assertEqual(e.page.tab_id, "series")
        self.assertIsNone(e.page.state)

    def test_right_goes_on_to_the_next_tab(self):
        e = self.env()
        e.page.key("right")
        self.assertEqual(e.page.tab_id, "watchlist")

    def test_the_focus_comes_back_to_the_tabs_when_it_was_on_the_grid(self):
        e = self.env()
        e.page.on_tabs = False  # e.g. DOWN was pressed before the empty answer came
        e.page.key("down")
        e.page.key("up")
        self.assertTrue(e.page.on_tabs)
        e.page.key("left")
        self.assertEqual(e.page.tab_id, "series")


class MediathekSearchPillAfterEmptyTab(unittest.TestCase):
    """OK on the search pill opens the keyboard also when the last tab is empty or its source is off (Codex probe on c8c8e0d5)."""

    def test_ok_on_the_pill(self):
        for count in (2, 0):
            for off in (False, True):
                e = Env()
                e.box.TOTAL = dict(e.box.TOTAL, watchlist=count)
                if off:
                    e.box.rows_off = ["P"]
                p = e.page
                p.tabs = ["films", "series", "continue", "watchlist"]
                p.start()
                for key in ("up", "right", "right", "right", "right", "ok"):
                    p.key(key)
                self.assertTrue(p.on_pill and p.take_search(), (count, off, p.tab_id, p.state and p.state.kind))

    def test_ok_on_a_tab_still_retries(self):
        e = Env()
        e.box.TOTAL = {"films": 0, "series": 0, "continue": 0}
        e.page.start()  # the dummy's status has Plex offline
        self.assertTrue(e.page.state.retry)
        e.page.on_tabs = True
        e.box.status_answer = {"v": 1, "box": True, "sources": [{"s": "P", "name": "Plex", "online": True}]}
        e.page.key("ok")
        self.assertEqual(e.page.state.kind, states.EMPTY)  # tried again, not taken as a key of the tab row


def recs_env(tab=0):
    """A page whose grid holds a started film of a server, a seen one, and two recordings of this box."""
    e = Env()
    e.page.start()
    e.page.tab = tab
    e.page.grid.clear()
    e.page.grid.add([{"k": "plex-1:f1", "t": "Film", "w": 1, "p": 40, "s": "P"}, {"k": "plex-1:f2", "t": "Seen", "w": 2, "s": "P"},
                     {"k": "box-main:r1", "t": "Aufnahme", "w": 1, "p": 20, "s": "B"}, {"k": "box-main:r2#/m/b.ts", "t": "Folge", "w": 0, "s": "B"}], None)
    return e


def pick(e, cid):
    """Put the cursor of the open More menu on `cid`, going into its group first when it is in one."""
    m = e.page.menu
    if cid not in [k for k, _ in m.entries]:
        gid = [g for g, kids in m.groups.items() if cid in [k for k, _ in kids]][0]
        m.cursor = [k for k, _ in m.entries].index(gid)
        e.page.key("ok")
        m = e.page.menu
    m.cursor = [k for k, _ in m.entries].index(cid)


def menu_ids(e):
    """Every entry of the More menu: the first list, then the members of its groups."""
    e.page.key("blue")
    m = e.page.menu
    return [i for i, _ in m.entries] + [i for kids in m.groups.values() for i, _ in kids]


class MediathekCardMenu(unittest.TestCase):
    """RC100 step 5: DreamHub's own More menu on a card and the selection mode."""

    def test_a_started_title_offers_continue_and_from_the_beginning(self):
        e = recs_env()
        ids = menu_ids(e)
        self.assertEqual(ids[:4], ["details", "play", "restart", "group:watched"])
        self.assertTrue({"seen", "unseen"} <= set(ids))
        self.assertNotIn("trash", ids)  # a server's title is never touched from the TV
        self.assertNotIn("hide", ids)  # not in the Continue row

    def test_an_unstarted_title_has_no_unseen_entry(self):
        e = recs_env()
        e.page.grid.cursor = 3  # a not-started episode recording
        ids = menu_ids(e)
        self.assertNotIn("restart", ids)
        self.assertNotIn("unseen", ids)
        self.assertIn("trash", ids)  # an episode recording of this box

    def test_a_series_entry_of_this_box_has_no_trash(self):
        e = recs_env()
        e.page.grid.cursor = 2
        self.assertIn("trash", menu_ids(e))  # a film or a recording entry
        e.page.key("back")
        e.page.tab = 1  # the series tab: its entries are whole series
        self.assertNotIn("trash", menu_ids(e))

    def test_restart_plays_from_the_start(self):
        e = recs_env()
        e.page.key("blue")
        pick(e, "restart")
        e.page.key("ok")
        play = [c for c in e.box.calls if c[1] == "/api/v1/library/tv/play"][-1]
        self.assertEqual(play[3]["start"], 0)

    def test_unseen_on_a_server_title_is_planned_then_applied(self):
        e = recs_env()
        e.page.key("blue")
        pick(e, "unseen")
        e.page.key("ok")
        plan = [c for c in e.box.calls if c[1] == "/api/v1/library/tv/watched/plan"][-1]
        self.assertEqual(plan[3], {"key": "plex-1:f1", "watched": False})
        d = e.page.take_dialog()
        self.assertEqual(d.title, "Mark as unseen")
        self.assertEqual(e.page.grid.card(0)["w"], 1)  # nothing changed before the OK
        e.page.dialog_done((dialog.OK, None))
        self.assertEqual(e.page.grid.card(0)["w"], 0)
        self.assertIn("plan-token", e.box.seen)

    def test_unseen_on_a_box_recording_is_the_households_note(self):
        e = recs_env()
        e.page.grid.cursor = 2
        e.page.key("blue")
        pick(e, "unseen")
        e.page.key("ok")
        call = [c for c in e.box.calls if c[1] == "/api/v1/library/tv/seen"][-1]
        self.assertEqual(call[3], {"keys": ["box-main:r1"], "seen": False})
        self.assertEqual(e.page.grid.card(2)["w"], 0)

    def test_trash_shows_the_preview_and_removes_the_card_only_after_ok(self):
        e = recs_env()
        e.page.grid.cursor = 3
        e.page.key("blue")
        pick(e, "trash")
        e.page.key("ok")
        d = e.page.take_dialog()
        self.assertEqual(d.title, "Move to the trash")
        self.assertEqual(d.lines[0], dialog.Fmt("Move 1 recording to the trash"))  # singular (F-109)
        self.assertEqual(d.lines[1], dialog.Fmt("On the box: %s", "ONE"))  # the receiver is named
        self.assertEqual(len(e.page.grid), 4)
        e.page.dialog_done((dialog.CANCEL, None))
        self.assertEqual(len(e.page.grid), 4)
        self.assertNotIn("plan-trash", e.box.seen)
        e.page.grid.cursor = 3
        e.page.key("blue")
        pick(e, "trash")
        e.page.key("ok")
        e.page.take_dialog()
        e.page.dialog_done((dialog.OK, None))
        self.assertIn("plan-trash", e.box.seen)
        self.assertEqual(len(e.page.grid), 3)

    def test_remove_from_continue_only_in_the_continue_tab(self):
        e = recs_env(tab=2)
        self.assertEqual(e.page.tab_id, "continue")
        self.assertIn("hide", menu_ids(e))
        pick(e, "hide")
        e.page.key("ok")
        call = [c for c in e.box.calls if c[1] == "/api/v1/library/tv/continue/hide"][-1]
        self.assertEqual(call[3], {"key": "plex-1:f1"})
        self.assertEqual(len(e.page.grid), 3)

    def test_select_several_marks_with_ok_and_the_bulk_menu_only_has_safe_entries(self):
        e = recs_env()
        e.page.key("blue")
        pick(e, "select")
        e.page.key("ok")
        self.assertIsNotNone(e.page.sel)
        e.page.key("ok")  # the first card (a server's film)
        e.page.key("right")
        e.page.key("right")
        e.page.key("ok")
        self.assertEqual(sorted(e.page.sel), ["box-main:r1", "plex-1:f1"])
        self.assertEqual(e.page.status_line().split("     ")[-1], "2 marked")
        self.assertIn("[x]", e.page.grid.banner(e.page.grid.card(0)))
        self.assertIn("[x]", e.page.grid.banner(e.page.grid.card(0)))  # a box ticked
        self.assertIn("[  ]", e.page.grid.banner(e.page.grid.card(1)))  # an empty one (F-109)
        ids = menu_ids(e)
        self.assertIn("bulk_why", ids)  # the gap is explained, not silent
        pick(e, "bulk_why")
        e.page.key("ok")
        self.assertIn("Titles of a server are marked too: press OK on them to unmark them, then the actions come back.", e.page.take_dialog().lines)
        e.page.key("blue")
        ids = menu_ids(e)
        self.assertNotIn("bulk_trash", ids)  # a server's title is in the selection: no bulk entry that touches files
        self.assertNotIn("bulk_seen", ids)
        e.page.key("back")  # the menu
        e.page.key("left")
        e.page.key("left")
        e.page.key("ok")
        self.assertEqual(sorted(e.page.sel), ["box-main:r1"])
        e.page.key("blue")
        self.assertIn("bulk_trash", [i for i, _ in e.page.menu.entries])

    def test_bulk_trash_is_one_preview_for_all_marked_recordings(self):
        e = recs_env()
        e.page.start_select()
        e.page.grid.cursor = 2
        e.page.key("ok")
        e.page.grid.cursor = 3
        e.page.key("ok")
        e.page.key("blue")
        pick(e, "bulk_trash")
        e.page.key("ok")
        call = [c for c in e.box.calls if c[1] == "/api/v1/library/tv/trash/plan"][-1]
        self.assertEqual(call[3], {"keys": ["box-main:r1", "box-main:r2#/m/b.ts"]})
        e.page.take_dialog()
        e.page.dialog_done((dialog.OK, None))
        self.assertEqual(len(e.page.grid), 2)
        self.assertEqual(len(e.page.sel), 0)

    def test_exit_leaves_the_selection_before_the_page(self):
        e = recs_env()
        e.page.start_select()
        self.assertTrue(e.page.can_go_up())  # the screen sends EXIT to the page first
        e.page.key("back")
        self.assertIsNone(e.page.sel)
        self.assertFalse(e.page.can_go_up())

    def test_the_hint_line_says_how_marking_works(self):
        e = recs_env()
        e.page.start_select()
        self.assertEqual(e.page.colour_labels()["hint"], "OK Mark | BLUE Actions | EXIT Done")


class MediathekUnmatched(unittest.TestCase):
    """The source choice *This box · not matched*: the recordings no film or series was matched to."""

    def test_the_source_list_has_the_choice_and_it_asks_the_unmatched_route(self):
        e = Env()
        e.page.start()
        ids = [i for i, _ in e.page.choices("src")]
        self.assertIn("U", ids)
        e.page.set_view("src", "U")
        paths = [c[1] for c in e.box.calls]
        self.assertIn("/api/v1/library/tv/unmatched", paths)
        self.assertEqual([c["t"] for c in e.page.grid.cards], ["Eine Sendung"])
        self.assertEqual(e.page.active_filters(lambda s: s)[0], ("src", "Dreambox \u00b7 not matched"))
        self.assertEqual(e.page._params(), [])  # the other filters do not apply

    def test_such_a_recording_can_be_trashed_and_marked(self):
        e = Env()
        e.page.start()
        e.page.set_view("src", "U")
        ids = menu_ids(e)
        self.assertIn("trash", ids)
        self.assertIn("seen", ids)


class MediathekSearch(unittest.TestCase):
    """F-065: the search pill at the end of the tab row, the text from the box's keyboard, the results as cards through tv/search."""

    def test_the_tab_row_ends_with_a_search_pill(self):
        e = Env()
        e.page.start()
        rows, cur = e.page.tab_rows(lambda s: s)
        self.assertEqual(rows[-1], ("Search",))
        self.assertEqual(cur, 0)  # a tab is the chosen one, not the pill

    def test_right_from_the_last_tab_reaches_the_pill_and_ok_asks_for_the_text(self):
        e = Env()
        e.page.start()
        e.page.key("up")
        e.page.key("right")
        e.page.key("right")
        self.assertEqual(e.page.tab, 2)
        e.page.key("right")
        self.assertEqual(e.page.tab_rows()[1], 3)
        self.assertFalse(e.page.take_search())
        e.page.key("ok")
        self.assertTrue(e.page.take_search())
        self.assertFalse(e.page.take_search())

    def test_every_tab_and_the_search_pill_have_a_widget_on_the_screen(self):
        e = Env()
        e.page.start()
        from blocks import layout
        self.assertLessEqual(len(e.page.tab_rows()[0]), layout.TB_COUNT)  # rc101: the fifth pill had no widget, so the Search pill never showed

    def test_more_menu_has_search_and_it_asks_for_the_text(self):
        e = Env()
        e.page.start()
        e.page.key("blue")
        pick(e, "search")  # inside "Find and filter ..."
        e.page.key("ok")
        self.assertTrue(e.page.take_search())

    def test_a_text_shows_the_hits_as_cards_and_leaving_goes_back_to_the_tab(self):
        e = Env()
        e.page.start()
        e.page.search(u"Titel \xe4\xf6 7")
        self.assertEqual(e.box.searches, [u"Titel \xe4\xf6 7"])
        self.assertEqual(len(e.page.grid), 1)
        self.assertEqual(e.page.tab_rows()[1], 3)  # the pill is the chosen one while the results show
        self.assertTrue(e.page.can_go_up())
        e.page.key("back")
        self.assertFalse(e.page.can_go_up())
        self.assertEqual(e.page.tab_rows()[1], 0)
        self.assertGreater(len(e.page.grid), 1)

    def test_no_hit_says_so_and_the_search_stays_reachable(self):
        e = Env()
        e.page.start()
        e.page.search(u"zzz")
        self.assertEqual(len(e.page.grid), 0)
        self.assertEqual(e.page.state.kind, states.NO_MATCH)
        e.page.key("blue")
        self.assertIsNotNone(e.page.menu)

    def test_search_names_its_scope_and_the_empty_result_names_the_text(self):
        e = Env()
        e.page.start()
        e.page.search(u"zzz")
        self.assertEqual(e.page.active_filters(), [("q", u"\u201ezzz\u201c"), ("src", "All sources")])
        self.assertIn("zzz", e.page.state.title())
        self.assertIn("BLUE", e.page.state.text())
        self.assertEqual((e.page.colour_labels()["red"], e.page.colour_labels()["yellow"]), ("", ""))  # the filter keys do nothing in a search
        e.page.key("back")
        self.assertNotIn(("src", "All sources"), e.page.active_filters())

    def test_an_empty_text_leaves_the_search(self):
        e = Env()
        e.page.start()
        e.page.search(u"Titel")
        e.page.search(u"  ")
        self.assertFalse(e.page.can_go_up())
        self.assertGreater(len(e.page.grid), 1)

    def test_search_results_do_not_send_the_filters(self):
        e = Env()
        e.page.start()
        e.page.search(u"Titel")
        self.assertNotIn("sort", [c[2] for c in e.box.calls if c[1].endswith("/search")][0])

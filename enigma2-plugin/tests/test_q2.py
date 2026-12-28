# -*- coding: utf-8 -*-
# Q2 of docs/PLAN_TV_HOME_SHORTCUTS.md. F2 of the box walk: a tab hidden (or shown again) in the web is followed without reopening the plugin.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from pages import navigation  # noqa: E402
from test_h1 import LIB, fpage, mpage  # noqa: E402

ALL = ["films", "series", "recordings", "continue", "watchlist"]


def lib(*tabs, **kw):
    return dict(LIB, tabs=list(tabs), **kw)


class TabsOfTheAnswer(unittest.TestCase):
    def test_the_row_of_a_pages_answer(self):
        data = {"pages": [{"id": "home"}, {"id": "mediathek", "tabs": ["series", "recordings"]}]}
        self.assertEqual(navigation.tabs_of(data), ["series", "recordings"])

    def test_an_answer_without_a_row_changes_nothing(self):
        self.assertIsNone(navigation.tabs_of({"pages": [{"id": "mediathek"}]}))
        self.assertIsNone(navigation.tabs_of({"pages": []}))
        self.assertIsNone(navigation.tabs_of(None))

    def test_the_descriptor_every_later_entry_reads_follows(self):
        saved = navigation.pages()
        mine = {"id": "mediathek", "tabs": list(ALL)}
        navigation.set_pages([mine])
        try:
            navigation.set_tabs(["films", "recordings"])
            self.assertEqual(navigation.page("mediathek")["tabs"], ["films", "recordings"])
            self.assertEqual(navigation.pages()[0]["tabs"], ["films", "recordings"])
            self.assertEqual(mine["tabs"], ALL)  # the answer's own dict is not changed under whoever holds it
        finally:
            navigation.set_pages(saved)


class GridFollows(unittest.TestCase):
    def test_a_hidden_other_tab_leaves_the_open_one_where_it_is(self):
        _, p = mpage(lib(*ALL, start_tab="continue"))
        p.set_tabs(["films", "recordings", "continue", "watchlist"])  # Serien hidden
        self.assertEqual(p.tab_id, "continue")
        self.assertEqual([r[0] for r in p.tab_rows()[0]][:4], ["Films", "Recordings", "Continue watching", "Watchlist"])

    def test_the_open_tab_hidden_moves_to_the_first_visible_one(self):
        _, p = mpage(lib(*ALL, start_tab="series"))
        p.set_tabs(["films", "recordings", "continue", "watchlist"])
        self.assertEqual(p.tab_id, "films")
        self.assertIsNone(p.swap)
        self.assertFalse(p.grid.loading and not p.grid.cards and p.state is None)

    def test_only_aufnahmen_left_swaps_to_it(self):
        _, p = mpage(lib(*ALL, start_tab="series"))
        p.set_tabs(["recordings"])
        self.assertEqual(p.swap, "recordings")

    def test_the_tab_comes_back_and_keeps_the_open_one(self):
        _, p = mpage(lib("films", "recordings", "continue", start_tab="continue"))
        p.set_tabs(list(ALL))
        self.assertEqual(p.tabs, ALL)
        self.assertEqual(p.tab_id, "continue")
        p.key("up"), p.key("right")  # the new row is the one the keys walk: after Weiterschauen comes Merkliste
        self.assertEqual(p.tab_id, "watchlist")

    def test_the_same_row_does_nothing(self):
        box, p = mpage(lib(*ALL, start_tab="series"))
        n = len(box.calls)
        p.set_tabs(list(ALL))
        self.assertEqual(len(box.calls), n)


class CodexQ2(unittest.TestCase):
    def test_only_aufnahmen_left_leaves_a_row_that_can_be_drawn(self):
        _, p = mpage(lib(*ALL, start_tab="series"))
        p.set_tabs(["recordings"])
        self.assertEqual(p.swap, "recordings")
        self.assertEqual(p.tab_id, "recordings")  # no IndexError for the redraw before the swap is done
        p.tab_rows()

    def test_aufnahmen_first_after_the_change_is_swapped_to_not_continue(self):
        _, p = mpage(lib(*ALL, start_tab="films"))
        p.set_tabs(["recordings", "continue"])  # Filme and Serien hidden
        self.assertEqual(p.swap, "recordings")

    def test_a_probe_of_aufnahmen_that_was_on_its_way_is_dropped(self):
        _, p = mpage(lib(*ALL), empty=("films", "series"))
        p.swap, p.fall = None, True
        gen = p._fall_gen
        p.set_tabs(["films", "continue", "watchlist"])
        self.assertGreater(p._fall_gen, gen)
        p._probed(gen, 2, type(str("R"), (), {"ok": True, "data": {"items": [1]}})())
        self.assertIsNone(p.swap)  # the late answer does not ask for the hidden screen

    def test_the_folder_screen_with_aufnahmen_alone_survives_an_empty_answer(self):
        from test_k4 import fpage2
        _, f = fpage2(None, lib("recordings", "continue"), empty=True)
        f.swap, f.fall = None, True
        f.set_tabs(["recordings"])
        f.start()  # the empty answer comes after the row shrank: no tabs[1]
        self.assertIsNone(f.swap)


class CodexQ2Round2(unittest.TestCase):
    def test_a_fall_through_that_waited_for_a_dropped_probe_goes_on_in_the_new_row(self):
        from blocks import states
        _, p = mpage(lib(*ALL), empty=("films",))
        p.tab, p.fall, p.state = 0, True, states.empty()
        p.grid.loading = False
        p.set_tabs(["films", "continue", "watchlist"])  # Serien and Aufnahmen hidden while the probe was out
        self.assertEqual(p.tab_id, "continue")

    def test_a_swap_asked_under_the_old_row_is_dropped_when_the_tab_is_gone(self):
        _, f = fpage(lib(*ALL))
        f.swap, f.swap_fresh = "continue", True
        f.set_tabs(["recordings"])
        self.assertIsNone(f.swap)
        self.assertFalse(f.swap_fresh)

    def test_a_tile_names_its_tab_whatever_the_cache_said(self):
        from blocks import start
        tile = start.Tile({"id": "mediathek:series", "kind": "target", "page": "mediathek", "title": "tv.tab.series", "target": {"page": "mediathek", "tab": "series"}})
        d = tile.descriptor({"mediathek": lib(*ALL)})  # the cached row still has Serien: the server hid it after that
        self.assertEqual(d["put_back"], "series")


class CodexRc3(unittest.TestCase):
    def test_a_tab_refresh_never_wakes_a_screen_that_the_memory_guard_stopped(self):
        from blocks import states
        box, p = mpage(lib(*ALL))
        p.state = states.State(states.LOW_MEMORY, retry=False)
        n = len(box.calls)
        p.set_tabs(["series", "recordings", "continue", "watchlist"])  # Filme hidden
        self.assertEqual(p.state.kind, states.LOW_MEMORY)
        self.assertEqual(len(box.calls), n)  # no rows asked for
        self.assertEqual(p.tab_id, "series")

    def test_the_old_tabs_cards_are_gone_when_memory_comes_back(self):
        from blocks import states
        box, p = mpage(lib(*ALL))
        self.assertTrue(p.grid.cards)  # Filme is loaded
        p.state = states.State(states.LOW_MEMORY, retry=False)
        p.set_tabs(["series", "recordings", "continue", "watchlist"])
        self.assertFalse(p.grid.cards)  # the recovery fetches Serien because the grid is empty, it never shows Filme under Serien
        self.assertEqual(p.state.kind, states.LOW_MEMORY)

    def test_a_search_is_not_swapped_away_by_a_refresh_that_puts_aufnahmen_first(self):
        _, p = mpage(lib(*ALL))
        p.search("tatort")
        p.set_tabs(["recordings", "continue", "watchlist"])
        self.assertIsNone(p.swap)
        self.assertEqual(p.query, "tatort")

    def test_a_tab_refresh_keeps_the_title_search(self):
        _, p = mpage(lib(*ALL))
        p.search("tatort")
        p.set_tabs(["series", "recordings", "continue", "watchlist"])
        self.assertEqual(p.query, "tatort")
        self.assertEqual(p.grid.tab, "search")

    def test_a_fresh_entry_still_falls_through_after_the_row_changed(self):
        _, p = mpage(lib(*ALL), empty=("series",))
        p.fall = True
        p.set_tabs(["series", "recordings", "continue", "watchlist"])  # Filme hidden while the entry was opening
        self.assertEqual(p.swap, "recordings")  # empty Serien goes on to Aufnahmen


class FoldersFollow(unittest.TestCase):
    def test_the_row_follows_while_aufnahmen_stays(self):
        _, f = fpage(lib(*ALL))
        f.set_tabs(["films", "recordings", "watchlist"])
        self.assertEqual(f.tabs, ["films", "recordings", "watchlist"])
        self.assertIsNone(f.swap)

    def test_aufnahmen_hidden_swaps_to_the_first_visible_tab(self):
        _, f = fpage(lib(*ALL))
        f.set_tabs(["series", "continue"])
        self.assertEqual(f.swap, "series")


class EmptyTile(unittest.TestCase):
    """F5 of the rc1 box walk: a tile without a value (an empty Merkliste, Aufnahmen, Apps, Andere Boxen) looked like a finished heading."""
    def tile(self, **kw):
        from blocks import start
        return start.Tile(dict({"id": "mediathek:watchlist", "kind": "target", "page": "mediathek", "title": "tv.tab.watchlist",
                                "target": {"page": "mediathek", "tab": "watchlist"}}, **kw))

    def test_a_tile_without_a_fact_says_what_ok_does(self):
        self.assertEqual(self.tile().line(), "OK opens it")

    def test_a_count_of_zero_is_no_value_either(self):
        self.assertEqual(self.tile(fact={"kind": "count", "count": 0}).line(), "OK opens it")

    def test_a_fact_still_wins(self):
        self.assertEqual(self.tile(fact={"kind": "count", "count": 3}).line(), "3 titles")

    def test_the_words_are_translated(self):
        import io
        for lang, want in (("de", "OK öffnet es"), ("it", "OK lo apre")):
            with io.open(os.path.join(HERE, "..", "src", "locale", lang, "LC_MESSAGES", "DreamHub.po"), encoding="utf-8") as f:
                po = f.read()
            self.assertIn('msgid "OK opens it"\nmsgstr "%s"' % want, po)


if __name__ == "__main__":
    unittest.main()

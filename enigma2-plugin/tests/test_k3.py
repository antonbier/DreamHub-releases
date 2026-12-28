# -*- coding: utf-8 -*-
# K3 of docs/PLAN_TV_HOME_SHORTCUTS.md (D3, D4): the start page with up to six tiles. More than three tiles are a 2 x 3 grid beside the card, up to
# three keep the column; focus moves inside the grid; OK opens the target page or Mediathek tab (a hidden tab is shown as the active one for that visit);
# the page stays below, so EXIT comes back to the same tile; an old backend without `target` behaves as before.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import chips, layout, start as startblock  # noqa: E402
from dummy_backend import HOME  # noqa: E402
from pages import descriptor  # noqa: E402
from test_home import DESC, Env, TONIGHT  # noqa: E402

TABS = ["films", "series", "recordings", "continue", "watchlist"]
LIB = {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": TABS}
PAGES = {"tonight": TONIGHT, "mediathek": LIB, "photos": {"id": "photos", "block": "slideshow"}, "music": {"id": "music", "block": "player"}}


def tile(tid, page, tab=None, code="tv.tab.films", fact=None, kind="target"):
    t = {"id": tid, "kind": kind, "page": page, "title": code, "target": dict({"page": page}, **({"tab": tab} if tab else {}))}
    if fact:
        t["fact"] = fact
    return t


SIX = [tile("mediathek:films", "mediathek", "films", "tv.tab.films"), tile("mediathek:series", "mediathek", "series", "tv.tab.series"),
       tile("mediathek:recordings", "mediathek", "recordings", "tv.tab.recordings"),
       tile("mediathek:continue", "mediathek", "continue", "tv.tab.continue", {"kind": "count", "count": 3}),
       tile("photos", "photos", None, "tv.page.photos"), tile("music", "music", None, "tv.page.music")]


def env(tiles, descriptors=PAGES):
    e = Env()
    e.box.home_answer = dict(HOME, tiles=tiles)
    e.page.descriptors = dict(descriptors)
    e.page.start()
    return e


class Grid(unittest.TestCase):
    def test_three_tiles_are_the_column_and_more_are_the_grid(self):
        self.assertFalse(env(SIX[:3]).page.grid_tiles())
        self.assertTrue(env(SIX[:4]).page.grid_tiles())
        self.assertTrue(env(SIX).page.grid_tiles())
        self.assertEqual(env(SIX + SIX).page.tiles[5].id, "music")  # never more than six

    def test_focus_moves_inside_the_grid(self):
        e = env(SIX)
        p, z = e.page, e.page.zone
        p.key("right")  # hero -> first tile
        self.assertEqual((z(), p.tile_index()), ("tiles", 0))
        self.assertTrue(p.at_top())
        p.key("right")
        self.assertEqual(p.tile_index(), 1)
        self.assertTrue(p.at_top())  # the whole first row reaches the menu bar
        p.key("right")  # nothing right of the right column
        self.assertEqual(p.tile_index(), 1)
        p.key("down")
        self.assertEqual(p.tile_index(), 3)
        self.assertFalse(p.at_top())
        p.key("left")
        self.assertEqual(p.tile_index(), 2)
        p.key("left")  # LEFT from the left column goes to the card
        self.assertEqual((z(), p.tile_index()), ("hero", 2))
        p.key("right")
        self.assertEqual((z(), p.tile_index()), ("tiles", 2))
        p.key("down")
        self.assertEqual(p.tile_index(), 4)
        p.key("down")  # the last row: the row New
        self.assertEqual(z(), "new")
        p.key("up")  # UP from the row New goes to the card, as before
        self.assertEqual(z(), "hero")

    def test_five_tiles_leave_the_last_row_with_one_tile(self):
        e = env(SIX[:5])
        p = e.page
        p.key("right")
        p.key("right")
        p.key("down")
        self.assertEqual(p.tile_index(), 3)
        p.key("down")  # K5d, K-09: tile 5 does not exist, the last row is shorter: DOWN goes to its last tile
        self.assertEqual((p.zone(), p.tile_index()), ("tiles", 4))
        self.assertEqual(p.tile_index(), 4)
        p.key("down")  # the last row is reached: now the row New
        self.assertEqual(p.zone(), "new")

    def test_the_column_of_three_keeps_todays_keys(self):
        p = env(SIX[:3]).page
        p.key("right")
        p.key("right")  # nothing right of a column
        self.assertEqual(p.tile_index(), 0)
        p.key("down")
        p.key("down")
        self.assertEqual(p.tile_index(), 2)
        p.key("down")
        self.assertEqual(p.zone(), "new")
        p.key("up")
        p.key("left")
        self.assertEqual(p.zone(), "hero")


class Targets(unittest.TestCase):
    def open_tile(self, tiles, index, descriptors=PAGES):
        e = env(tiles, descriptors)
        p = e.page
        p.key("right")
        for _ in range(index):
            p.key("right" if p.tile_index() % 2 == 0 and index % 2 else "down")
        return e, p

    def test_ok_opens_the_mediathek_on_the_tab_of_the_tile(self):
        e = env(SIX)
        p = e.page
        p.key("right")
        p.key("right")  # series
        p.key("ok")
        d = p.take_open()
        self.assertEqual((d["id"], d["start_tab"], d["tabs"]), ("mediathek", "series", TABS))
        self.assertEqual(descriptor.entry_kind(d), "mediathek")
        self.assertNotIn("start_tab", LIB)  # the shared descriptor is never changed

    def test_aufnahmen_opens_the_folder_screen(self):
        p = env(SIX).page
        p.key("right")
        p.key("down")
        p.key("ok")
        d = p.take_open()
        self.assertEqual(d["start_tab"], "recordings")
        self.assertEqual(descriptor.entry_kind(d), "folders")

    def test_a_hidden_tab_is_shown_as_the_active_one_for_that_visit(self):
        hidden = dict(LIB, tabs=["films", "series"])  # the backend left recordings, continue, watchlist out
        pages = dict(PAGES, mediathek=hidden)
        p = env(SIX, pages).page
        p.key("right")
        p.key("down")  # recordings
        p.key("ok")
        d = p.take_open()
        self.assertEqual((d["tabs"], d["start_tab"]), (["films", "series", "recordings"], "recordings"))
        self.assertEqual(hidden["tabs"], ["films", "series"])
        q = env(SIX, dict(PAGES, mediathek=dict(LIB, tabs=["films", "watchlist"]))).page
        q.key("right")
        q.key("right")
        q.key("down")  # continue (index 3)
        q.key("ok")
        self.assertEqual(q.take_open()["tabs"], ["films", "continue", "watchlist"])  # at its place of the fixed order

    def test_a_page_tile_opens_that_page(self):
        p = env(SIX).page
        for k in ("right", "down", "down"):
            p.key(k)
        self.assertEqual(p.tile_index(), 4)
        p.key("ok")
        self.assertEqual(p.take_open()["id"], "photos")

    def test_back_returns_to_the_tile_it_was_opened_from(self):
        p = env(SIX).page
        for k in ("right", "right", "down", "ok"):
            p.key(k)
        self.assertIsNotNone(p.take_open())
        self.assertEqual((p.zone(), p.tile_index()), ("tiles", 3))  # the start page stays below the opened page: EXIT lands on the same tile

    def test_a_page_the_backend_did_not_name_opens_nothing(self):
        p = env(SIX, {"tonight": TONIGHT}).page
        p.key("right")
        p.key("ok")
        self.assertIsNone(p.take_open())

    def test_an_old_backend_without_target_behaves_as_before(self):
        old = [{"id": "evening", "kind": "evening", "page": "tonight", "count": 2},
               {"id": "app-x", "kind": "app", "page": "ext-x", "titles": {"en": "X"}, "status": {"code": "on", "text": "1"}}]
        e = env(old, dict(PAGES, **{"ext-x": {"id": "ext-x", "block": "month"}}))
        p = e.page
        self.assertFalse(p.grid_tiles())
        p.key("right")
        p.key("ok")
        self.assertEqual(p.take_open()["id"], "tonight")
        p.key("down")
        p.key("ok")
        self.assertEqual(p.take_open()["id"], "ext-x")

    def test_tonight_as_a_shortcut_keeps_its_count_line(self):
        t = {"id": "tonight", "kind": "evening", "page": "tonight", "count": 4, "target": {"page": "tonight"}, "title": "tv.page.tonight"}
        p = env([t]).page
        self.assertEqual(p.tile_rows()[0][1], "4 broadcasts tonight")


class Words(unittest.TestCase):
    def test_a_tile_works_without_a_fact_and_a_fact_is_a_short_line(self):
        rows = env(SIX).page.tile_rows()
        self.assertEqual(rows[0], ("Films", "OK opens it", ""))  # F5: no fact, so the line says what OK does
        self.assertEqual(rows[3], ("Continue watching", "3 titles", ""))
        self.assertEqual(rows[4][0], "Photos")

    def test_the_grid_cuts_a_long_line(self):
        self.assertEqual(startblock.cut("short"), "short")
        long = "x" * 80
        self.assertEqual(len(startblock.cut(long)), startblock.GRID_LINE)
        self.assertTrue(startblock.cut(long).endswith("..."))
        self.assertEqual(startblock.cut(long, 10), "xxxxxxx...")
        p = env(SIX[:3] + [{"id": "recording", "kind": "recording", "page": "tonight", "timer": {"begin": 1790000000, "end": 1790003600, "name": "A" * 90, "running": False}}]).page
        self.assertLessEqual(len(p.tile_rows()[3][1]), startblock.GRID_LINE)


class Geometry(unittest.TestCase):
    def test_the_grid_fills_the_place_of_the_column_beside_the_card(self):
        s = chips.start_grid()
        self.assertEqual((s.count, s.columns), (6, 2))
        x0, y0, w, h = s.rect(0)
        self.assertEqual((x0, y0), (layout.TILES_X, layout.BODY_TOP))
        x5, y5, _, _ = s.rect(5)
        self.assertEqual(x5 + w, layout.TILES_X + layout.TILES_W)  # the right edge is the column's
        self.assertEqual(y5 + h, layout.BODY_TOP + layout.START_TILES_H - layout.START_TILE_GAP)  # the same height as three tiles of the column
        self.assertEqual(h, chips.start_tiles().h)  # same tile height
        self.assertLess(x0, x5)
        self.assertGreaterEqual(x0, layout.MARGIN + layout.HERO_W)  # clear of the hero

    def test_the_page_names_the_grid_block(self):
        self.assertIn("chips_sg", descriptor.blocks_for("home"))
        self.assertIn("start_grid", chips.SPECS)


if __name__ == "__main__":
    unittest.main()

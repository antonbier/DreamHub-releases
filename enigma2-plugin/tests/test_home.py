# -*- coding: utf-8 -*-
# N6: the start page, the status line and the notifications against the dummy backend.
from __future__ import unicode_literals
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import compat  # noqa: E402
import facts  # noqa: E402
import net  # noqa: E402
import texts  # noqa: E402
from blocks import dialog, states  # noqa: E402
from dummy_backend import Box, HOME  # noqa: E402
from pages import descriptor, home, menu  # noqa: E402

DESC = {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"}
TONIGHT = {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"}
UTC = time.gmtime  # a fixed zone for the times


class Env(object):
    def __init__(self, notes=None, **boxkw):
        self.box = Box(**boxkw)
        self.box.inbox_notes = notes or []
        self.net = net.Net(get_page=self.box)
        self.net.set_token("tok-secret")
        self.now = [1790000000.0]
        self.changes = 0
        self.page = home.HomePage(self.net, DESC, {"tonight": TONIGHT}, self.changed, clock=lambda: self.now[0], localtime=UTC)

    def changed(self):
        self.changes += 1


def tr(s):
    return {"Planned": "Geplant"}.get(s, s)


class Rows(unittest.TestCase):
    def test_the_hero_is_the_first_continue_card_and_the_list_is_hero_then_new(self):
        e = Env()
        e.page.start()
        rows = e.page.rows()
        self.assertEqual([r[0] for r in rows], [u"Fortsetzung ä", "Neu", "Abend"])  # the other continue card is not on this page (the Mediathek's tab has it)
        self.assertEqual(rows[0][1], "40%")
        self.assertIsNone(e.page.state)
        self.assertIn(("GET", "/api/v1/tv/home"), [(c[0], c[1]) for c in e.box.calls])
        self.assertEqual(e.page.hero_lines(), (u"Fortsetzung ä", "2001", "PLAY  Resume at 40%", "OK  Details"))

    def test_a_fresh_install_gets_a_welcome_in_the_cards_place(self):
        fresh = {"v": 1, "rows": [{"id": "continue", "items": []}, {"id": "new", "items": []}, {"id": "evening", "items": []}], "tiles": [], "status": {"v": 1, "box": True, "nextTimer": None, "disk": None, "sources": []}}
        e = Env()
        e.box.home_answer = fresh
        e.page.start()
        # no evening tile to point at: the library is named as optional, not as the next step
        self.assertEqual(e.page.welcome_lines(), ("Welcome to DreamHub", "A media library is optional: set it up in the browser"))
        self.assertIsNone(e.page.hero_lines())
        # F-012: with the evening tile on the page the welcome points to it, a task that needs no server
        et = Env()
        et.box.home_answer = dict(fresh, tiles=[{"id": "evening", "kind": "evening", "page": "tonight"}])
        et.page.start()
        title, line = et.page.welcome_lines()
        self.assertEqual(line, "Open TV picks for today on the right to see what is on. A media library is optional.")
        self.assertNotIn("Set up your library", line)
        # a server that is connected, or anything to continue, takes the welcome away
        e2 = Env()
        e2.box.home_answer = dict(fresh, status=dict(fresh["status"], sources=[{"id": "plex", "online": True}]))
        e2.page.start()
        self.assertIsNone(e2.page.welcome_lines())
        e3 = Env()
        e3.page.start()
        self.assertIsNone(e3.page.welcome_lines())

    def test_the_hero_of_a_series_says_open_season_and_a_new_card_says_play(self):
        e = Env()
        e.box.home_answer = {"v": 1, "rows": [{"id": "continue", "items": [{"k": "series:1", "t": "Serie", "w": 0, "n": "S1E3", "i": "x"}]}]}
        e.page.start()
        self.assertEqual(e.page.hero_lines(), ("Serie", "S1E3", "PLAY", "OK  Open season"))

    def test_the_tiles_come_from_the_backend_with_a_line_each(self):
        e = Env()
        e.page.start()
        self.assertEqual([t.id for t in e.page.tiles], ["recording", "evening", "app-family-cal", "app-desk-plug"])
        rows = e.page.tile_rows()
        self.assertEqual(rows[0][:2], ("Next recording", u"14:13  Tatort äö"))
        self.assertEqual(rows[1][:2], ("TV picks for today", "2 broadcasts tonight"))
        self.assertEqual(rows[2][0], "Calendar")
        self.assertEqual(rows[2][1], u"Next: 14:35  Fußball")
        self.assertEqual(rows[3][:2], ("Desk plug", "On  212.5 W"))

    def test_the_parts_the_backend_names_are_the_only_ones_drawn(self):
        e = Env()
        e.box.home_answer = dict(HOME, parts=["new"])
        e.page.start()
        self.assertIsNone(e.page.hero)
        self.assertEqual(e.page.tiles, [])
        self.assertEqual([len(r) for r in e.page.board], [1, 1])
        e.box.home_answer = dict(HOME, parts=["tiles"])
        e.page.start()
        self.assertEqual((e.page.hero, len(e.page.tiles), [len(r) for r in e.page.board]), (None, 4, []))
        e.box.home_answer = {"v": 1, "rows": HOME["rows"]}  # an older backend: no parts, no tiles
        e.page.start()
        self.assertEqual((e.page.hero is not None, e.page.tiles, [len(r) for r in e.page.board]), (True, [], [1, 1]))

    def test_the_focus_moves_between_the_hero_the_tiles_and_the_row_new(self):
        e = Env()
        e.page.start()
        z = e.page.zone
        self.assertEqual(z(), "hero")
        self.assertTrue(e.page.at_top())
        e.page.key("right")  # RIGHT goes straight to the tiles beside the card
        self.assertEqual((z(), e.page.tile_index()), ("tiles", 0))
        self.assertTrue(e.page.at_top())  # the first tile is at the top as well
        e.page.key("down")  # four tiles are a 2 x 2 grid: DOWN moves a row
        self.assertEqual((z(), e.page.tile_index()), ("tiles", 2))
        self.assertFalse(e.page.at_top())
        e.page.key("down")  # the last row, then the row New
        self.assertEqual(z(), "new")
        self.assertEqual(e.page.index(), 0)
        e.page.key("right")  # one card only: stays
        self.assertEqual(e.page.index(), 0)
        e.page.key("up")
        self.assertEqual(z(), "hero")
        e.page.key("left")  # nothing left of the hero
        self.assertEqual(z(), "hero")
        e.page.key("down")
        self.assertEqual(z(), "new")
        self.assertEqual(e.page.list.current().data["t"], "Neu")

    def test_the_phone_tile_opens_a_dialog_with_the_qr_code(self):
        e = Env()
        e.box.home_answer = dict(HOME, tiles=[{"id": "phone", "kind": "phone", "icon": "phone", "url": "https://dreamhub.example.org"}])
        e.page.start()
        t = e.page.tiles[0]
        self.assertEqual((t.kind, t.title("de"), t.line()), ("phone", "Open on your phone", "OK shows the QR code"))
        e.page.focus.zone = "tiles"
        e.page.focus.tile = 0
        e.page.key("ok")
        d = e.page.take_dialog()
        self.assertEqual((d.kind, d.url, d.net is e.page.net), ("qr", "https://dreamhub.example.org", True))
        self.assertIn("https://dreamhub.example.org", d.lines)
        self.assertEqual(e.page.open, None)  # no page: a dialog

    def test_the_hero_marker_has_a_picture_for_every_position(self):
        import os
        e = Env()
        e.page.start()
        self.assertEqual(e.page.hero_nav_state(), (2, 0))
        for n in range(2, 7):
            for i in range(n):
                self.assertTrue(os.path.exists(os.path.join(os.path.dirname(__file__), "..", "src", "hnav_%d_%d.png" % (n, i))), (n, i))

    def _many(self, e, n=3):
        cards = [{"k": "p:%d" % i, "t": "Karte %d" % i, "w": 1, "p": 10 * i, "i": "i%d" % i, "s": "PB" if i == 1 else "P"} for i in range(1, n + 1)]
        e.box.home_answer = {"v": 1, "rows": [{"id": "continue", "items": cards}, {"id": "new", "items": [{"k": "n:1", "t": "Neu", "w": 0}]}],
                             "tiles": [{"id": "evening", "kind": "evening", "page": "tonight", "count": 3}], "names": {"P": "Unraid", "B": "Dreambox"}, "off": ["B"]}

    def test_ch_plus_and_minus_switch_the_continue_cards_and_right_goes_to_the_tiles(self):
        e = Env()
        self._many(e)
        e.page.start()
        self.assertEqual((e.page.hero.data["t"], e.page.hero_nav(), e.page.hero_keys()), ("Karte 1", "1 / 3  >", "CH-  Card  CH+"))
        e.page.key("chPrev")  # nothing before the first card
        self.assertEqual((e.page.zone(), e.page.hero.data["t"]), ("hero", "Karte 1"))
        e.page.key("chNext")
        self.assertEqual((e.page.zone(), e.page.hero.data["t"], e.page.hero_nav()), ("hero", "Karte 2", "<  2 / 3  >"))
        self.assertEqual(e.page.list.current().data["t"], "Karte 2")  # PLAY and OK read the card shown
        e.page.key("chNext")
        self.assertEqual(e.page.hero_nav(), "<  3 / 3")
        e.page.key("chNext")  # past the last card: stays
        self.assertEqual((e.page.zone(), e.page.hero.data["t"]), ("hero", "Karte 3"))
        e.page.key("left")  # LEFT does not change the card
        self.assertEqual(e.page.hero.data["t"], "Karte 3")
        e.page.key("right")  # RIGHT is one press to the tiles, from any card
        self.assertEqual(e.page.zone(), "tiles")
        e.page.key("left")
        self.assertEqual((e.page.zone(), e.page.hero.data["t"]), ("hero", "Karte 3"))  # and back to the card it left
        e.page.key("chPrev")
        e.page.key("chPrev")
        self.assertEqual(e.page.hero.data["t"], "Karte 1")

    def test_a_page_without_tiles_keeps_left_and_right_for_the_cards(self):
        e = Env()
        self._many(e)
        e.box.home_answer = dict(e.box.home_answer, tiles=[])
        e.page.start()
        e.page.key("right")
        self.assertEqual((e.page.zone(), e.page.hero.data["t"]), ("hero", "Karte 2"))
        e.page.key("left")
        self.assertEqual(e.page.hero.data["t"], "Karte 1")

    def test_ch_keys_do_nothing_off_the_hero_and_one_card_says_nothing(self):
        e = Env()
        self._many(e)
        e.page.start()
        e.page.key("right")  # the tiles
        e.page.key("chNext")
        self.assertEqual((e.page.zone(), e.page.hero.data["t"]), ("tiles", "Karte 1"))
        e2 = Env()
        self._many(e2, 1)
        e2.page.start()
        self.assertEqual(e2.page.hero_keys(), "")

    def test_the_poster_of_the_new_card_is_asked_for_and_one_card_shows_no_arrows(self):
        e = Env()
        self._many(e)
        e.page.start()
        e.page.put(-1, "pm1")
        self.assertEqual([w[2] for w in e.page.wants() if w[0] == -1], [])
        e.page.key("chNext")
        self.assertNotIn(-1, e.page.pix)
        self.assertEqual([w[2] for w in e.page.wants() if w[0] == -1], ["i2"])
        e2 = Env()
        self._many(e2, 1)
        e2.page.start()
        self.assertEqual(e2.page.hero_nav(), "")

    def test_the_hero_names_the_sources_that_hold_the_title(self):
        e = Env()
        self._many(e)
        e.page.start()
        self.assertEqual(e.page.hero_sources(), "On: Unraid, Dreambox (off)")
        e.page.key("chNext")
        self.assertEqual(e.page.hero_sources(), "On: Unraid")
        e.box.home_answer["names"] = {}
        e.page.start()
        self.assertEqual(e.page.hero_sources(), "On: P, B (off)")  # an older backend names none: the letters stay

    def test_a_second_row_for_the_evening_sits_under_new_and_up_down_move_between_the_rows(self):
        e = Env()
        e.page.start()
        self.assertEqual([len(r) for r in e.page.board], [1, 1])
        self.assertEqual(e.page.row_title(), "Recently added  -  Down: For the evening")
        e.page.key("right")  # the tiles
        for _ in range(2):
            e.page.key("down")
        self.assertEqual((e.page.zone(), e.page.index()), ("new", 0))
        e.page.key("down")  # the evening row: its cell is the first of the second row
        self.assertEqual((e.page.index(), e.page.row_title(), e.page.list.current().data["t"]), (home.COLS, "For the evening", "Abend"))
        self.assertFalse(e.page.at_top())
        e.page.key("down")  # nothing below it
        self.assertEqual(e.page.index(), home.COLS)
        self.assertEqual(len(e.page.cells()), 2 * home.COLS)
        e.page.key("up")
        self.assertEqual((e.page.index(), e.page.row_title()), (0, "Recently added  -  Down: For the evening"))
        e.page.key("up")
        self.assertEqual(e.page.zone(), "hero")

    def test_the_cursor_keeps_its_column_between_rows_of_different_length(self):
        e = Env()
        cards = lambda p, n: [{"k": "%s:%d" % (p, i), "t": "%s%d" % (p, i), "w": 0} for i in range(n)]
        e.box.home_answer = {"v": 1, "rows": [{"id": "new", "items": cards("n", 4)}, {"id": "evening", "items": cards("e", 2)}], "parts": ["new"]}
        e.page.start()
        for _ in range(3):
            e.page.key("right")
        self.assertEqual(e.page.index(), 3)
        e.page.key("down")
        self.assertEqual(e.page.index(), home.COLS + 1)  # the second row has two cards: the last one
        e.page.key("left")
        e.page.key("left")
        self.assertEqual(e.page.index(), home.COLS)
        e.page.key("up")
        self.assertEqual(e.page.index(), 0)

    def test_an_empty_new_row_leaves_the_evening_row_as_the_first(self):
        e = Env()
        e.box.home_answer = {"v": 1, "rows": [{"id": "new", "items": []}, {"id": "evening", "items": [{"k": "e:1", "t": "Abend", "w": 0}]}], "parts": ["new"]}
        e.page.start()
        self.assertEqual(([len(r) for r in e.page.board], e.page.row_title(), e.page.index()), ([1], "For the evening", 0))

    def test_ok_on_a_tile_opens_its_page(self):
        e = Env()
        e.page.descriptors = {"tonight": TONIGHT, "ext-family-cal": {"id": "ext-family-cal", "block": "month"}}
        e.page.start()
        e.page.key("right")  # the tiles
        e.page.key("right")  # (the recording tile opens the box's timer list: see the next test)
        e.page.key("ok")
        self.assertEqual(e.page.take_open(), TONIGHT)  # the evening tile opens the evening page
        e.page.key("left")
        e.page.key("down")
        e.page.key("ok")
        self.assertEqual(e.page.take_open()["id"], "ext-family-cal")
        self.assertIsNone(e.page.take_detail())

    def test_the_sentence_of_the_evening_is_a_line_of_its_own(self):
        e = Env()
        e.page.start()
        self.assertEqual(e.page.evening, u"Heute passt etwas Ruhiges ä")
        e.page.key("down")  # onto the card of the row New
        self.assertEqual(e.page.side()[0], "Neu")  # the card under the cursor, not the sentence

    def test_cells_hold_titles_and_badges(self):
        e = Env()
        e.page.start()
        cells = e.page.cells()
        self.assertEqual(len(cells), 14)  # two rows of seven
        self.assertEqual(cells[0][0], "Neu")
        self.assertEqual(cells[5], ("", None, "", None, ""))
        self.assertEqual(cells[0][4], "Film\nNeu")  # no poster yet: a tile with the kind over the title (F-066)
        e.page.put(0, "pixmap")
        self.assertEqual(e.page.cells()[0][4], "")

    def test_pictures_are_asked_for_once_and_given_back_in_the_text_modes(self):
        e = Env()
        e.page.start()
        for row in e.page.board:
            for en in row:
                if en.data["kind"] == "card":
                    en.data["i"] = en.data["k"]  # the dummy's cards carry no picture key
        wants = e.page.wants()
        self.assertEqual([w[1] for w in wants], ["poster", "poster"])
        for cell, kind, ref in wants:
            e.page.asked(cell)
        self.assertEqual(e.page.wants(), [])
        e.page.put(0, "pixmap")
        self.assertEqual(e.page.cells()[0][1], "pixmap")
        e.page.pictures_on = False
        e.page.drop_pictures()
        self.assertEqual(e.page.wants(), [])
        self.assertEqual(e.page.cells()[0][1], None)

    def test_tonight_is_the_evening_tile_and_green_still_opens_the_page(self):
        e = Env()
        e.page.start()
        self.assertEqual(len(e.page.tonight), 2)
        self.assertFalse(hasattr(e.page, "tonight_line"))

    def test_an_answer_without_a_row_or_the_broadcasts_still_draws(self):
        e = Env()
        e.box.home_answer = {"v": 1, "rows": [{"id": "continue", "items": []}, {"id": "tonight", "items": [], "link": "tonight"}], "future": 1}
        e.page.start()
        self.assertEqual(e.page.state, states.empty())
        e.box.home_answer = {"v": 1, "rows": [{"id": "new", "items": [{"k": "films:2", "t": "Neu"}]}]}
        e.page.start()
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.page.list), 1)

    def test_an_offline_box_is_a_state_and_ok_tries_again(self):
        e = Env()
        e.box.offline = True
        e.page.start()
        self.assertEqual(e.page.state, states.State(states.OFFLINE))
        e.box.offline = False
        e.page.key("ok")
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.page.list), 3)

    def test_a_late_answer_after_close_is_ignored(self):
        e = Env(hold=True)
        e.page.start()
        e.page.close()
        e.box.flush()
        self.assertEqual(len(e.page.list), 0)
        self.assertEqual(e.changes, 0)


class Keys(unittest.TestCase):
    def test_ok_on_a_card_asks_for_its_title_and_hands_a_detail_to_the_screen(self):
        e = Env()
        e.page.start()
        e.page.key("ok")
        d = e.page.take_detail()
        self.assertEqual(d.key, "films:1")
        self.assertIsNone(e.page.take_detail())
        self.assertEqual([c[1] for c in e.box.calls if "/title/" in c[1]], ["/api/v1/library/tv/title/films%3A1"])

    def test_ok_on_an_episode_card_opens_its_season_with_the_cursor_on_that_episode(self):
        from pages import series as seriespage  # F-055
        e = Env()
        ep = {"k": "series:1:s3e4", "t": "Serie", "w": 1, "p": 30, "s": "P", "n": "S3E4", "i": "series:1"}
        e.box.home_answer = {"v": 1, "rows": [{"id": "continue", "items": [ep]}, {"id": "new", "items": []}], "parts": ["continue", "new"]}
        e.page.start()
        e.page.key("ok")
        d = e.page.take_detail()
        asked = [c[1] + ("?" + c[2] if len(c) > 2 and c[2] else "") for c in e.box.calls if "/title/" in c[1]]
        self.assertTrue(all("series%3A1" in a for a in asked), asked)
        self.assertTrue(any("season=3" in str(c) for c in e.box.calls if "/title/" in c[1]), e.box.calls)
        self.assertEqual(d.focus, "S3E4")
        page = seriespage.SeriesPage(e.net, d)
        self.assertEqual(page.list.current().data["n"], "S3E4")  # not the first unseen one

    def test_a_card_that_offers_the_next_episode_says_so(self):
        from blocks import start as startblock
        card = {"t": "Serie", "n": "S2E5", "w": 0, "p": 0, "k": "series:1:s2e5", "nx": True}
        self.assertEqual(startblock.hero_lines(card)[2], "PLAY  Next episode")
        card["nx"] = False
        card["w"], card["p"] = 1, 40
        self.assertEqual(startblock.hero_lines(card)[2], "PLAY  Resume at 40%")

    def test_ok_on_the_recording_tile_names_the_timer_for_the_box_s_timer_list_and_without_a_timer_opens_the_evening(self):
        e = Env()
        e.page.descriptors = {"tonight": TONIGHT}
        e.page.start()
        e.page.key("right")  # the first tile: the next recording (HOME's timer)
        e.page.key("ok")
        self.assertEqual(e.page.take_native(), ("timers", 1790000000, u"Tatort \xe4\xf6"))
        self.assertIsNone(e.page.take_open())
        e.box.home_answer = dict(HOME, tiles=[{"id": "recording", "kind": "recording", "page": "tonight", "timer": None}])
        e.page.start()
        e.page.key("right")
        e.page.key("ok")
        self.assertIsNone(e.page.take_native())
        self.assertEqual(e.page.take_open(), TONIGHT)

    def test_green_opens_the_tonight_page(self):
        e = Env()
        e.page.start()
        e.page.key("green")
        self.assertEqual(e.page.take_open(), TONIGHT)
        self.assertIsNone(e.page.take_open())

    def test_play_continues_a_card(self):
        e = Env()
        e.page.start()
        e.page.key("play")
        plays = [c for c in e.box.calls if c[1] == "/api/v1/library/tv/play"]
        self.assertEqual(plays[0][3], {"key": "films:1"})
        self.assertEqual(len([c for c in e.box.calls if c[1] == "/api/v1/library/tv/play"]), 1)

    def test_a_failed_play_is_a_state_and_ok_closes_it(self):
        e = Env()
        e.page.start()
        orig = e.box.answer

        def answer(method, path, *a):
            if path == "/api/v1/library/tv/play":
                from dummy_backend import Failed
                raise Failed(409, "library_play_unavailable")
            return orig(method, path, *a)
        e.box.answer = answer
        e.page.key("play")
        self.assertEqual(e.page.state.kind, states.ERROR)
        e.page.key("ok")
        self.assertIsNone(e.page.state)
        self.assertEqual(len(e.page.list), 3)

    def test_help_lists_exactly_the_keys_of_the_page(self):
        import keys
        e = Env()
        e.page.start()
        e.page.key("help")
        d = e.page.take_dialog()
        labels = [l[0] for l in d.lines]
        self.assertEqual(labels, [l for l, _ in keys.help_lines("home")])
        self.assertEqual(labels, ["MENU", "OK", "PLAY", "ARROWS", "UP", "CH-", "CH+", "GREEN", "HELP", "EXIT", "BLUE", "1-9"])


class Status(unittest.TestCase):
    def line(self, status, **kw):
        return facts.status_line(status, kw.get("tr"), now=1790000000, localtime=UTC)

    def test_the_next_timer_the_free_time_and_a_source_that_is_off(self):
        e = Env()
        e.page.start()
        self.assertEqual(e.page.status_line(), u"Next recording: 14:13  Tatort äö   |   About 65 h of recording left   |   Plex offline")

    def test_a_running_recording_and_no_timer(self):
        s = {"box": True, "nextTimer": {"name": "Film", "running": True}, "disk": None, "sources": []}
        self.assertEqual(self.line(s), "Recording now: Film")
        self.assertEqual(self.line({"box": True, "nextTimer": None, "disk": None, "sources": []}), "No recording planned")

    def test_another_day_and_a_silent_box(self):
        s = {"box": True, "nextTimer": {"begin": 1790000000 + 86400, "name": "X"}, "disk": None, "sources": []}
        self.assertEqual(self.line(s), "Next recording: 22.09. 14:13  X")
        self.assertEqual(self.line({"box": False, "nextTimer": None, "disk": None, "sources": []}), "The box is not answering")
        self.assertEqual(self.line(None), "")

    def test_the_words_go_through_gettext_with_names_that_have_umlauts(self):
        german = {"Next recording: %s  %s": "Nächste Aufnahme: %s  %s", "About %d h of recording left": "Platz für %d Std."}
        got = facts.status_line(self.statusdict(), lambda s: facts.native(german.get(s, s)), now=1790000000, localtime=UTC)
        self.assertTrue(compat.text(got).startswith(u"Nächste Aufnahme: 14:13  Tatort äö"), got)

    def statusdict(self):
        from dummy_backend import STATUS
        return STATUS

    def test_the_default_time_zone_does_not_raise(self):
        self.assertTrue(facts.clock_text(1790000000))

    def test_the_status_is_read_again_every_minute_and_not_before(self):
        e = Env()
        e.page.start()
        n = len([c for c in e.box.calls if c[1] == "/api/v1/tv/status"])
        e.now[0] += 30
        e.page.tick()
        self.assertEqual(len([c for c in e.box.calls if c[1] == "/api/v1/tv/status"]), n)
        e.now[0] += 31
        e.box.status_answer = {"v": 1, "box": True, "nextTimer": None, "disk": None, "sources": []}
        e.page.tick()
        self.assertEqual(e.page.status_line(), "No recording planned")
        e.now[0] += 10
        e.page.tick()
        self.assertEqual(len([c for c in e.box.calls if c[1] == "/api/v1/tv/status"]), n + 1)


NOTES = [
    {"id": "n1", "code": "tv.note.recording.finished", "at": 1, "p": {"name": u"Tatort äö", "service": "ARD"}},
    {"id": "n2", "code": "tv.note.disk.aboveThreshold", "at": 2, "p": {"percent": 91}},
    {"id": "n3", "code": "tv.note.from.the.future", "at": 3},
]


class Notes(unittest.TestCase):
    def test_the_notes_are_shown_once_in_one_dialog_and_marked_seen_when_it_closes(self):
        e = Env(notes=NOTES)
        e.page.start()
        d = e.page.take_dialog()
        self.assertEqual(d.kind, "message")
        self.assertEqual(d.title, "Notice")
        self.assertEqual(d.lines, [u"Recording finished: Tatort äö", "The disk is 91% full"])  # the unknown code has no words
        self.assertFalse([c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"])  # not before they were shown
        e.page.dialog_done((dialog.OK, None))
        seen = [c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"]
        self.assertEqual(seen[0][3], {"ids": ["n1", "n2", "n3"]})
        self.assertEqual(seen[0][0], "POST")
        self.assertEqual(seen[0][4][b"X-DreamHub-Request"], b"1")
        e2 = Env(notes=NOTES)
        e2.box.notes_seen = e.box.notes_seen
        e2.page.start()
        self.assertIsNone(e2.page.take_dialog())  # shown once

    def test_a_help_dialog_before_the_notes_does_not_mark_them(self):
        e = Env(notes=NOTES)
        e.page.start()
        e.page.dialog_done(None)  # some other dialog ended
        self.assertFalse([c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"])
        d = e.page.take_dialog()
        self.assertIsNotNone(d)
        e.page.dialog_done((dialog.CANCEL, None))
        self.assertEqual(len([c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"]), 1)
        e.page.dialog_done((dialog.CANCEL, None))  # not twice
        self.assertEqual(len([c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"]), 1)

    def test_only_notes_nobody_can_word_are_marked_without_a_dialog(self):
        e = Env(notes=[NOTES[2]])
        e.page.start()
        self.assertIsNone(e.page.take_dialog())
        self.assertEqual([c[3] for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"], [{"ids": ["n3"]}])

    def test_a_failing_inbox_is_silent(self):
        e = Env(notes=NOTES)
        orig = e.box.answer

        def answer(method, path, *a):
            if path == "/api/v1/tv/inbox":
                from dummy_backend import Failed
                raise Failed(500, "boom")
            return orig(method, path, *a)
        e.box.answer = answer
        e.page.start()
        self.assertIsNone(e.page.state)
        self.assertIsNone(e.page.take_dialog())
        self.assertEqual(len(e.page.list), 3)

    def test_at_most_five_notes(self):
        many = [{"id": "x%d" % i, "code": "tv.note.recording.finished", "p": {"name": "N%d" % i}} for i in range(9)]
        self.assertEqual(len(facts.note_lines(many)), 5)
        self.assertEqual(len(facts.note_ids(many)), 5)

    def test_every_note_code_of_the_contract_has_its_words(self):
        for code in ("recording.finished", "timer.conflict", "disk.aboveThreshold", "library.requestAvailable"):
            self.assertIn("tv.note." + code, texts.CODES)
            self.assertTrue(facts.note_text({"code": "tv.note." + code, "p": {}}))


class Menu(unittest.TestCase):
    def test_the_menu_lists_only_pages_the_plugin_can_draw_and_the_start_page_is_one(self):
        box = Box(pages={"v": 1, "update": False, "pages": [
            {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"},
            {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"},
            {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/x"},
            {"id": "mystery", "title": "t", "block": "hologram", "source": "/y"},
            {"id": "settings", "title": "tv.page.settings", "block": "settings", "source": "/z"}]})
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        m = menu.MenuPage(n, can_open=lambda d: descriptor.kind_of(d) not in (None, "menu"))
        m.start()
        self.assertEqual([t.id for t in m.tiles.tiles], ["home", "tonight", "mediathek", "settings"])
        self.assertEqual(descriptor.kind_of({"id": "home", "block": "tiles"}), "home")
        self.assertEqual(texts.text("tv.page.home"), "Start")

    def test_the_start_page_opens_by_itself_and_names_what_each_page_is_for(self):
        box = Box(pages={"v": 1, "update": False, "pages": [
            {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"},
            {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/x"}]})
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        m = menu.MenuPage(n, can_open=lambda d: descriptor.kind_of(d) not in (None, "menu"))
        m.start()
        self.assertEqual(m.take_open()["id"], "home")  # the way in is the start page; the header row shows the rest
        self.assertIsNone(m.take_open())  # only once
        self.assertEqual(m.tiles.hint(), "Continue watching, tonight and what is new, on one page")
        m.key("right")
        m.key("ok")
        self.assertEqual(m.take_open()["id"], "mediathek")

    def test_the_new_words_are_in_the_descriptor_table(self):
        self.assertEqual(descriptor.blocks_for("home"), ("start", "chips_st", "chips_sg", "board", "states"))
        self.assertIs(descriptor.PAGES["home"], home.HomePage)


if __name__ == "__main__":
    unittest.main()

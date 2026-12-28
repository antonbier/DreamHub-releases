# -*- coding: utf-8 -*-
# blocks/: the skin fragments (well-formed, every widget of Python in the XML and back,
# the fallback), and the pure part of every block.
from __future__ import unicode_literals
import glob
import io
import copy
import os
import re
import sys
import unittest
import xml.etree.ElementTree as ET

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
sys.path.insert(0, SRC)
sys.path.insert(0, HERE)
from blocks import apps, board, common, detail, dialog, filterbar, grid, listdetail, settings, start, states, switch, tiles  # noqa: E402
import images  # noqa: E402
import keys  # noqa: E402
import memguard  # noqa: E402
import net  # noqa: E402

MODEL = {"tiles": tiles, "grid": grid, "filterbar": filterbar, "listdetail": listdetail, "detail": detail,
         "dialog": dialog, "settings": settings, "states": states, "apps": apps, "switch": switch, "start": start, "board": board}


def xml_path(name):
    return os.path.join(SRC, "blocks", name + ".xml")


class Skin(unittest.TestCase):
    def test_every_xml_is_well_formed(self):
        files = glob.glob(os.path.join(SRC, "blocks", "*.xml"))
        self.assertGreaterEqual(len(files), 10)
        for f in files:
            ET.parse(f)

    def test_every_block_has_a_model_and_an_xml_and_the_widget_names_match_both_ways(self):
        for name, mod in MODEL.items():
            names = common.widget_names(common.read_xml(name))
            if name == "states":
                self.assertEqual(set(mod.WIDGETS), names, name)
            else:
                self.assertEqual(set(mod.WIDGETS), names, name)

    def test_the_common_and_fallback_widgets_Python_uses_exist(self):
        have = common.widget_names(common.read_xml("common")) | common.widget_names(common.read_xml("fallback"))
        for n in ("key_red", "key_green", "key_yellow", "key_blue", "key_hint", "status", "fb_title"):
            self.assertIn(n, have)

    def test_every_widget_the_screens_name_in_python_is_in_some_xml(self):
        xml = set()
        for f in glob.glob(os.path.join(SRC, "blocks", "*.xml")):
            xml |= common.widget_names(io.open(f, encoding="utf-8").read())
        for path in ("tvscreen.py",):
            src = io.open(os.path.join(SRC, path), encoding="utf-8").read()
            for n in re.findall(r'self\["(\w+)"\]', src):
                if n == "actions":
                    continue
                self.assertIn(n, xml, "%s uses a widget no XML has: %s" % (path, n))
        for mod in MODEL.values():
            for n in mod.WIDGETS:
                self.assertIn(n, xml)

    def test_no_block_xml_has_a_widget_the_python_of_its_block_does_not_know(self):
        for name, mod in MODEL.items():
            for n in common.widget_names(common.read_xml(name)):
                self.assertIn(n, mod.WIDGETS, name)

    def test_colours_are_named_or_hex_never_a_raw_placeholder(self):
        for named in (True, False):
            skin = common.SkinInfo(common.LAYOUTS, common.COLOURS if named else ())
            xml = common.compose("T", ("grid", "filterbar", "states"), skin)
            self.assertNotIn("$", xml)
            ET.fromstring(xml)

    def test_titles_and_fonts_the_skin_has(self):
        text = io.open(xml_path("grid"), encoding="utf-8").read() + io.open(xml_path("common"), encoding="utf-8").read()
        self.assertIn("Regular;", text)
        self.assertIn("gFont", text)


class Fallback(unittest.TestCase):
    FAKE_WITH = '<skin><colors><color name="foreground" value="#fff"/></colors><layouts><layout name="Title"/><layout name="Big_4Color"/></layouts></skin>'
    FAKE_WITHOUT = '<skin><layouts><layout name="Other"/></layouts></skin>'

    def test_the_layouts_are_used_when_the_skin_has_both(self):
        info = common.skin_info_from_text(self.FAKE_WITH)
        self.assertTrue(info.has_layouts)
        xml = common.compose("T", ("states",), info)
        self.assertNotIn('<layout name="Title"', xml)  # the menu bar has its own title and clock (E4: the skin's showed through it)
        self.assertNotIn("Big_4Color", xml)  # the key bar is the plugin's own (common.xml), not the skin's
        self.assertNotIn("fb_title", xml)
        self.assertIn('<layout name="Title"', common.compose("T", ("dialog",), info))

    def test_fallback_xml_is_used_when_the_skin_lacks_them(self):
        info = common.skin_info_from_text(self.FAKE_WITHOUT)
        self.assertFalse(info.has_layouts)
        xml = common.compose("T", ("states",), info)
        self.assertNotIn("<layout", xml)
        self.assertNotIn("fb_title", xml)  # a screen with the menu bar has its title place there
        self.assertIn("global.CurrentTime", xml)  # the bar's clock
        self.assertEqual(xml.count("<eLabel"), 2 + 1)  # the bar's band, its line and the key bar's band
        self.assertIn("fb_title", common.compose("T", ("dialog",), info))  # a screen without the bar still draws its title

    def test_one_layout_is_not_enough(self):
        info = common.skin_info_from_text('<layouts><layout name="Title"/></layouts>')
        self.assertFalse(info.has_layouts)

    def test_the_four_key_squares_have_the_four_colours(self):
        xml = common.paint(common.read_xml("common"), False)
        for c in ("#e0453a", "#3fae6b", "#e3b13c", "#4a8be0"):
            self.assertIn(c, xml)

    def test_the_phone_dialog_is_a_message_with_a_tall_panel(self):
        from blocks import dialog as db, layout
        d = db.Dialog.phone("Open on your phone", ["a line"], url="https://x.example", net="net")
        self.assertEqual((d.kind, d.red, d.url, d.net), ("qr", "", "https://x.example", "net"))
        self.assertEqual(d.key("ok"), (db.OK, None))
        h, body = db.fit(db.Dialog.phone("t", ["a line"]))
        self.assertGreaterEqual(body, layout.DIALOG_QR)  # the panel holds the whole code
        self.assertLessEqual(h, layout.DIALOG_LBL1_H)

    def test_every_page_with_ok_and_exit_names_them_in_the_hint(self):
        for page in ("grid", "series", "home", "tonight", "photos", "music", "boxes", "month", "apps", "settings", "detail", "switch"):
            hint = common.colour_labels(page)["hint"]
            self.assertIn("EXIT", hint, page)
            self.assertLessEqual(len(hint), 28, page)  # it has to fit the right end of the bar
        self.assertEqual(common.colour_labels("dialog")["hint"], "")

    def test_settings_values_read_as_days_and_short_seconds(self):
        from blocks import settings as sb
        m = sb.SettingsList.__new__(sb.SettingsList)
        m._items = {"h": {"type": "number", "unit": "hours"}, "s": {"type": "number", "unit": "seconds"}}
        self.assertEqual([m.format("h", v) for v in (0, 24, 720, 5)], ["Always ask", "1 day", "30 days", "5 hours"])
        self.assertEqual(m.format("s", 10), "10 s")

    def test_draw_keys_shows_a_square_only_for_a_key_with_a_label(self):
        class W(object):
            def __init__(self):
                self.text, self.on = "", True

            def setText(self, t):
                self.text = t

            def show(self):
                self.on = True

            def hide(self):
                self.on = False
        screen = dict((n, W()) for n in common.KEY_WIDGETS)
        common.draw_keys(screen, {"red": "Cancel", "green": ""})
        self.assertEqual((screen["key_red"].text, screen["keysq_red"].on), ("Cancel", True))
        self.assertEqual((screen["key_green"].text, screen["keysq_green"].on), ("", False))
        self.assertFalse(screen["keysq_yellow"].on)

    def test_the_check_over_parsed_skins_and_over_nothing(self):
        dom = ET.fromstring(self.FAKE_WITH)
        self.assertTrue(common.skin_info_from_doms([("/skin", dom)]).has_layouts)
        self.assertFalse(common.skin_info_from_doms([]).has_layouts)  # unknown means the fallback
        self.assertFalse(common.skin_info_from_doms(None).has_layouts)  # not even iterable: no exception

    def test_named_colours_only_when_the_skin_defines_all(self):
        self.assertFalse(common.skin_info_from_text(self.FAKE_WITH).has_colours)
        full = "".join('<color name="%s" value="#000"/>' % n for n in common.COLOURS)
        self.assertTrue(common.skin_info_from_text(full).has_colours)


class KeyHandling(unittest.TestCase):
    def test_bindings_cover_a_pages_keys_with_a_handler_only(self):
        called = []
        h = {"ok": lambda: called.append("ok"), "digit": lambda n: called.append(n)}
        b = common.bindings("dialog", h)
        self.assertEqual(sorted(b), sorted(["ok"] + [str(n) for n in range(10)]))
        b["ok"]()
        b["7"]()
        self.assertEqual(called, ["ok", 7])

    def test_a_choice_dialog_moves_and_returns_the_index(self):
        from blocks import dialog
        d = dialog.Dialog.choice("DreamHub", ["The keys of this page", "DreamHub settings"])
        self.assertIsNone(d.key("down"))
        self.assertIsNone(d.key("down"))  # stops at the end
        self.assertEqual(d.key("ok"), (dialog.OK, 1))
        d = dialog.Dialog.choice("DreamHub", ["a", "b"])
        self.assertEqual(d.key("back"), (dialog.CANCEL, None))

    def test_the_poster_banner_names_the_source_and_the_progress(self):
        from blocks import grid
        g = grid.Grid()
        self.assertEqual(g.banner({"s": "P", "w": 1, "p": 45}), u"Plex  45%")
        self.assertEqual(g.banner({"s": "PB", "w": 2}), u"Plex+Box  100%")
        g.names = {"P": "Unraid", "B": "Dreambox"}  # the backend names the sources
        self.assertEqual(g.banner({"s": "PB"}), u"Unraid+Dreambox")
        self.assertEqual(g.banner({"s": "B", "nw": True}), u"New  Dreambox")
        self.assertEqual(g.banner({"s": "P", "nw": True, "w": 1, "p": 10}), u"Unraid  10%")  # progress beats *new*
        self.assertEqual(g.banner({"t": "X", "na": True}), u"")
        g.off = ["P"]  # a title only the server that is off has: shown as it was
        self.assertEqual(g.banner({"s": "P", "w": 1, "p": 10}), u"Offline  Unraid  10%")
        self.assertEqual(g.banner({"s": "PB"}), u"Unraid+Dreambox")  # the box has it too

    def test_dispatch_and_an_unbound_key(self):
        hit = []
        self.assertTrue(common.dispatch("menu", {"ok": lambda: hit.append(1)}, "ok"))
        self.assertFalse(common.dispatch("menu", {"ok": lambda: None}, "help"))

    def test_help_comes_from_the_key_table(self):
        self.assertEqual(common.help_for("grid"), keys.help_text("grid"))

    def test_a_hint_override_replaces_the_page_hint(self):
        # F-094: a programme that is on now opens a menu, the footer says so
        self.assertEqual(common.colour_labels("tonight")["hint"], "OK Plan | EXIT Back")
        self.assertEqual(common.colour_labels("tonight", hint=common.KEY_HINTS["tonight-now"])["hint"], "OK Options | EXIT Back")

    def test_the_recording_tile_says_running_for_a_running_timer(self):
        # F-092
        import facts, time
        from blocks import start
        running = start.Tile({"kind": "recording", "timer": {"name": "X", "running": True}})
        planned = start.Tile({"kind": "recording", "timer": {"name": "X", "begin": 1}})
        self.assertEqual(running.title("en"), "Running recording")
        self.assertEqual(planned.title("en"), "Next recording")

    def test_colour_labels(self):
        self.assertEqual(common.colour_labels("grid")["red"], "")
        self.assertEqual(common.colour_labels("grid")["blue"], "More")
        self.assertEqual(common.colour_labels("grid")["green"], "")
        self.assertEqual(common.colour_labels("grid", green="Mark as seen")["green"], "Mark as seen")
        self.assertEqual(common.colour_labels("dialog"), {"red": "Cancel", "green": "OK", "yellow": "", "blue": "", "hint": ""})
        self.assertEqual(common.colour_labels("grid", lambda s: "<%s>" % s)["yellow"], "<Filter & sort>")

    def test_context_menu(self):
        m = common.card_menu({"w": 0})
        self.assertEqual(m.current(), "details")
        m.move(1)
        self.assertEqual(m.current(), "play")
        m.move(99)
        self.assertEqual(m.current(), "settings")
        m.move(-99)
        self.assertEqual(m.current(), "details")
        self.assertNotIn("seen", [i for i, _ in common.card_menu({"w": 2}, can_change=False).entries])


def make_cards(n, row="films"):
    return [{"k": "%s:%d" % (row, i), "t": "T%d" % i, "y": 2000, "i": "img%d" % i, "w": i % 3, "p": 10, "s": "PJB"[i % 3], "junk": "x"} for i in range(n)]


class Tiles(unittest.TestCase):
    def test_from_pages_keeps_order_and_stops_at_the_ends(self):
        t = tiles.from_pages([{"id": "mediathek", "title": "tv.page.mediathek"}, {"id": "settings", "title": "tv.page.settings"}])
        self.assertEqual(t.current().id, "mediathek")
        t.move(-1)
        self.assertEqual(t.cursor, 0)
        t.move(5)
        self.assertEqual(t.current().id, "settings")
        self.assertEqual(t.rows(), [("Library",), ("Settings",)])

    def test_empty(self):
        t = tiles.Tiles()
        t.move(1)
        self.assertIsNone(t.current())
        self.assertEqual(t.hint(), "")


class FilterBarTests(unittest.TestCase):
    def test_chips_counts_and_the_predicate(self):
        cards = make_cards(9)
        fb = filterbar.FilterBar()
        fb.learn(cards)
        self.assertEqual(fb.sources(), ["all", "P", "J", "B"])
        self.assertIn("All 9", fb.line(cards))
        fb.cycle(filterbar.SOURCE)
        self.assertEqual(fb.active[filterbar.SOURCE], "P")
        p = fb.predicate()
        self.assertEqual(len([c for c in cards if p(c)]), 3)
        fb.cycle(filterbar.STATE)  # unwatched
        p = fb.predicate()
        self.assertEqual([c["k"] for c in cards if p(c)], ["films:0", "films:3", "films:6"])
        self.assertIn("Plex 3", fb.line(cards))
        self.assertNotIn("[", fb.line(cards))
        self.assertTrue(fb.is_active())
        fb.reset()
        self.assertFalse(fb.is_active())

    def test_cycle_wraps_and_learn_keeps_the_active_chip(self):
        fb = filterbar.FilterBar()
        fb.learn(make_cards(3))
        for _ in range(4):
            fb.cycle(filterbar.SOURCE)
        self.assertEqual(fb.active[filterbar.SOURCE], "all")
        fb.cycle(filterbar.SOURCE)
        fb.learn([{"s": "B"}])
        self.assertEqual(fb.active[filterbar.SOURCE], "P")


class FakeImages(object):
    """Stands for images.Window and counts the most it was asked to hold."""

    def __init__(self, win):
        self.win = win
        self.peak = 0

    def __getattr__(self, n):
        return getattr(self.win, n)

    def __len__(self):
        return len(self.win)

    def plan(self, c, t):
        p = self.win.plan(c, t)
        self.peak = max(self.peak, len(self.win))
        return p


def decision(avail_mb, held=None):
    return memguard.decide(avail_mb * 1024, held=held)


class GridTests(unittest.TestCase):
    def grid(self, window_size=48):
        w = FakeImages(images.Window(page=16, size=window_size))
        return grid.Grid(window=w), w

    def test_slim_keeps_only_what_the_grid_uses(self):
        g, _ = self.grid()
        g.add(make_cards(3), None)
        self.assertNotIn("junk", g.card(0))

    def test_paging_over_300_cards_never_holds_more_pictures_than_the_window(self):
        g, w = self.grid()
        g.apply(decision(600))
        for chunk in range(15):
            g.add(make_cards(20), "c%d" % chunk if chunk < 14 else None)
        self.assertEqual(len(g), 300)
        peak = 0
        for step in list(range(0, 300, 7)) + list(range(299, -1, -7)):
            g.cursor = step
            plan = g.plan()
            for pos, ref in plan.load:
                self.assertTrue(g.loaded(pos, object()))
            peak = max(peak, len(g.pictures))
            self.assertLessEqual(len(g.pictures), 48)
            self.assertLessEqual(len(g.pictures), w.win.size)
            self.assertTrue(set(g.pictures) <= set(w.held))
        self.assertGreater(peak, 16)
        self.assertLessEqual(w.peak, 48)

    def test_a_late_picture_of_a_card_that_left_the_window_is_refused(self):
        g, _ = self.grid()
        g.apply(decision(600))
        g.add(make_cards(100), None)
        g.plan()
        g.cursor = 90
        g.plan()
        self.assertFalse(g.loaded(0, object()))
        self.assertNotIn(0, g.pictures)

    def test_a_smaller_window_gives_pictures_back_at_once(self):
        g, _ = self.grid()
        g.apply(decision(600))
        g.add(make_cards(60), None)
        g.cursor = 20
        for pos, _ref in g.plan().load:
            g.loaded(pos, object())
        self.assertEqual(len(g.pictures), 40)
        gone = g.apply(decision(190))  # small posters, window 24
        self.assertEqual(len(g.pictures), 0)
        self.assertEqual(len(gone), 40)  # the width changed: every held picture is of the wrong size
        for pos, _ref in g.plan().load:
            g.loaded(pos, object())
        self.assertLessEqual(len(g.pictures), 24)

    def test_text_mode_and_message_mode_hold_no_pictures(self):
        for mb in (160, 140):
            g, _ = self.grid()
            g.apply(decision(600))
            g.add(make_cards(40), None)
            for pos, _ref in g.plan().load:
                g.loaded(pos, object())
            g.apply(decision(mb))
            self.assertEqual(g.pictures, {})
            self.assertEqual(g.plan().load, [])
            self.assertTrue(g.text_only)

    def test_the_cursor_moves_by_cards_rows_and_pages_and_stops_at_the_ends(self):
        g, _ = self.grid()
        g.add(make_cards(40), "c")
        g.move(dx=1)
        self.assertEqual(g.cursor, 1)
        g.move(dy=1)
        self.assertEqual(g.cursor, 1 + g.columns)
        g.page(1)
        self.assertEqual(g.cursor, 1 + g.columns + g.page_size)
        g.page(9)
        self.assertEqual(g.cursor, 39)
        g.page(-9)
        self.assertEqual(g.cursor, 0)
        g.move(dx=-1)
        self.assertEqual(g.cursor, 0)

    def test_the_next_page_of_cards_is_wanted_near_the_end_only_while_memory_allows(self):
        g, _ = self.grid()
        g.add(make_cards(15), "c15")
        g.apply(decision(600))
        self.assertTrue(g.needs_more())  # 20 cards, the cursor on the first: within two screens of the end
        g.add(make_cards(200), "c")
        self.assertFalse(g.needs_more())
        g.cursor = 205
        self.assertTrue(g.needs_more())
        g.apply(decision(140))
        self.assertFalse(g.needs_more())
        g.apply(decision(600))
        g.loading = True
        self.assertFalse(g.needs_more())

    def test_the_leak_guard_stops_more_cards(self):
        g, _ = self.grid()
        g.add(make_cards(20), "c")
        g.apply(memguard.decide(600 * 1024, held=0, rss_kb=300 * 1024, rss_open_kb=100 * 1024))
        self.assertFalse(g.needs_more())

    def test_a_filter_rebuilds_the_view_and_gives_the_pictures_back(self):
        g, _ = self.grid()
        g.apply(decision(600))
        g.add(make_cards(30), None)
        for pos, _ref in g.plan().load:
            g.loaded(pos, object())
        g.set_filter(lambda c: c["w"] == 0)
        self.assertEqual(g.pictures, {})
        self.assertEqual(len(g), 10)
        self.assertEqual(g.cursor, 0)
        g.add(make_cards(3), None)  # new cards pass through the same filter
        self.assertEqual(len(g), 11)

    def test_labels_and_badges(self):
        self.assertEqual(grid.Grid.label({"t": "A", "y": 1999}), u"A (1999)")
        self.assertEqual(grid.Grid.badge({"w": 1, "p": 40}), "40%")
        self.assertEqual(grid.Grid.badge({"w": 0}), "")
        g, _ = self.grid()
        g.add(make_cards(2), None)
        self.assertEqual(len(g.grid_rows()[0]), 5)
        self.assertEqual(len(g.text_rows()[0]), 2)

    def test_a_title_without_a_poster_is_a_card_with_its_kind(self):
        # F-066: the same-size tile carries the kind (film, series, recording) over the title, so a missing poster is not a hole
        g, _ = self.grid()
        g.KINDS = {"film": "Film", "series": "Series", "recording": "Recording"}
        g.add([{"k": "plex-1:1", "t": "Heat", "w": 0, "s": "P"}, {"k": "box-1:ref", "t": "News", "w": 0, "s": "B"}], None)
        self.assertEqual(g.grid_rows()[0][4], u"Film\nHeat")
        self.assertEqual(g.grid_rows()[1][4], u"Recording\nNews")
        g.tab = "series"
        self.assertEqual(g.grid_rows()[0][4], u"Series\nHeat")
        g.pictures[0] = object()  # with its poster the tile carries no text
        self.assertEqual(g.grid_rows()[0][4], u"")

    def test_close_gives_everything_back(self):
        g, _ = self.grid()
        g.apply(decision(600))
        g.add(make_cards(30), None)
        for pos, _ref in g.plan().load:
            g.loaded(pos, object())
        g.close()
        self.assertEqual((g.pictures, g.cards, g.view, len(g.window)), ({}, [], [], 0))


class LoaderTests(unittest.TestCase):
    def test_at_most_the_limit_in_flight_and_a_dropped_one_is_never_fetched(self):
        started, finish = [], {}

        def start(pos, url, done):
            started.append(pos)
            finish[pos] = done
        ld = grid.Loader(start, limit=2)
        got = []
        for p in range(5):
            ld.submit(p, "u%d" % p, got.append)
        self.assertEqual(started, [0, 1])
        ld.submit(0, "u0", got.append)  # asked twice: once
        ld.cancel(3)
        finish[0]("h0")
        self.assertEqual(started, [0, 1, 2])
        finish[1]("h1")
        finish[2]("h2")
        self.assertEqual(started, [0, 1, 2, 4])
        self.assertEqual(got, ["h0", "h1", "h2"])
        finish[4](None)
        self.assertEqual(ld.flying, set())
        finish[4]("again")  # a second answer is ignored
        self.assertEqual(got, ["h0", "h1", "h2", None])


class SettingsTests(unittest.TestCase):
    def setUp(self):
        from dummy_backend import SETTINGS
        self.s = settings.SettingsList(copy.deepcopy(SETTINGS))  # a test of another file edits the values in place

    def test_rows_headers_and_the_cursor_skips_headers(self):
        self.assertEqual([r.kind for r in self.s.rows], ["header", "item", "item", "item", "header", "item", "item", "header", "item"])
        self.assertEqual(self.s.current().key, "tv.profile")
        self.s.move(-1)
        self.assertEqual(self.s.current().key, "tv.profile")
        for _ in range(3):
            self.s.move(1)
        self.assertEqual(self.s.current().key, "tv.nextEpisode")  # the header between was skipped
        for _ in range(9):
            self.s.move(1)
        self.assertEqual(self.s.current().key, "tv.forYouAI")  # the last item: the cursor stays at the end

    def test_values_as_words(self):
        d = dict(self.s.display())
        self.assertEqual(d["Sign in automatically"], "On")
        self.assertEqual(d["Offer the next episode"], "Off")
        self.assertEqual(d["Wait before it plays"], "10 s")
        self.assertEqual(d["Profile on the TV"], "The only profile")
        self.assertIn("SIGNING IN", d)

    def test_a_choice_with_a_plain_name_and_a_missing_value(self):
        s = settings.SettingsList({"sections": [{"id": "a", "title": "t", "items": [
            {"key": "k", "type": "choice", "label": "l", "default": "3", "choices": [{"value": "3", "label": "Living room"}]}]}], "values": {}})
        self.assertEqual(s.value_text("k"), "Living room")

    def test_the_translation_function_is_used(self):
        d = settings.SettingsList({"sections": [{"id": "a", "title": "tv.settings.signin", "items": [
            {"key": "k", "type": "switch", "label": "tv.setting.autoSignIn"}]}], "values": {"k": True}}).display(lambda s: "<%s>" % s)
        self.assertEqual(d[1], ("<Sign in automatically>", "<On>"))

    def test_empty_schema(self):
        s = settings.SettingsList({})
        s.move(1)
        self.assertIsNone(s.current() if not s.rows else None)


class DialogTests(unittest.TestCase):
    def test_multitap(self):
        t = [0.0]
        m = dialog.MultiTap(clock=lambda: t[0])
        self.assertEqual(m.press("2"), u"a")
        t[0] += 0.3
        self.assertEqual(m.press("2"), u"b")
        t[0] += 0.3
        self.assertEqual(m.press("2"), u"c")
        t[0] += 0.3
        self.assertEqual(m.press("2"), u"\u00e4")  # the fourth letter of the strip
        t[0] += 0.3
        self.assertEqual(m.press("2"), u"2")  # then the digit itself
        t[0] += 0.3
        self.assertEqual(m.press("2"), u"A")  # then the capitals
        t[0] += 5
        self.assertEqual(m.press("2"), u"Aa")  # too slow: the next letter starts
        t[0] += 0.2
        self.assertEqual(m.press("3"), u"Aad")  # another key commits
        self.assertEqual(m.backspace(), u"Aa")

    def test_the_digit_comes_after_the_small_letters_in_every_strip(self):
        for k, s in dialog.STRIPS.items():
            self.assertIn(k, s)
        for k in "23456789":
            s = dialog.STRIPS[k]
            i = s.index(k)
            self.assertTrue(s[:i].islower() or not s[:i].isupper(), k)
            self.assertEqual(s[i + 1:], s[i + 1:].upper(), k)  # only capitals follow
        self.assertEqual(dialog.STRIPS["2"], u"abc\u00e42ABC\u00c4")

    def test_multitap_wraps_and_a_non_digit_is_ignored(self):
        t = [0.0]
        m = dialog.MultiTap(clock=lambda: t[0])
        for _ in range(len(dialog.STRIPS["5"]) + 1):
            m.press("5")
        self.assertEqual(m.text, u"j")  # all the way round
        m.press("5")
        self.assertEqual(m.text, u"k")
        self.assertEqual(m.press("x"), u"k")

    def test_the_pin_pad(self):
        d = dialog.Dialog.pin()
        self.assertIsNone(d.key("ok"))  # nothing typed
        for n in "1234":
            self.assertIsNone(d.key("digit" + n))
        self.assertEqual(d.input_text(), u"● " * 4)  # dots, never the PIN
        d.key("left")
        d.key("digit5")
        self.assertEqual(d.key("green"), (dialog.OK, "1235"))

    def test_the_pin_pad_is_capped_and_digits_only(self):
        p = dialog.PinPad(max_len=4)
        for n in "123456":
            p.press(n)
        self.assertEqual(p.digits, "1234")
        p.press("x")
        self.assertEqual(p.digits, "1234")

    def test_red_cancels_and_back_cancels(self):
        for key in ("red", "back"):
            d = dialog.Dialog.plan("Mark as seen", ["1 film"])
            self.assertEqual(d.key(key), (dialog.CANCEL, None))
            self.assertEqual(d.key("green"), (dialog.CANCEL, None))  # the first answer stays

    def test_green_confirms_a_plan_and_a_stray_ok_does_not(self):
        d = dialog.Dialog.plan("t", ["head", "restore"] + ["T%d" % i for i in range(50)])
        d.pinned = 2
        self.assertEqual(d.shown()[:2], ["head", "restore"])
        self.assertEqual(len(d.shown()), 10)
        self.assertEqual(d.more_text(), "1-8 / 50")
        for _ in range(100):
            self.assertIsNone(d.key("down"))  # the list scrolls, nothing is confirmed
        self.assertEqual(d.shown()[-1], "T49")
        self.assertEqual(d.more_text(), "43-50 / 50")
        self.assertIsNone(d.key("prevPage"))
        self.assertEqual(d.shown()[2], "T34")
        self.assertEqual(dialog.Dialog.plan("t", []).key("green"), (dialog.OK, None))
        d = dialog.Dialog.plan("t", [])
        self.assertEqual(d.focus, "red")  # a question that changes something starts on Cancel
        self.assertEqual(d.key("ok"), (dialog.CANCEL, None))

    def test_left_and_right_choose_the_button_and_ok_presses_it(self):
        d = dialog.Dialog.plan("t", [])
        self.assertEqual([k for k, _ in d.buttons()], ["green", "red"])  # Confirm on the left, Cancel on the right
        self.assertIsNone(d.key("left"))
        self.assertEqual(d.focus, "green")
        self.assertEqual(d.key("ok"), (dialog.OK, None))
        d = dialog.Dialog.confirm("t")
        d.key("left")
        d.key("right")
        self.assertEqual(d.focus, "red")
        self.assertEqual(d.key("ok"), (dialog.CANCEL, None))

    def test_a_countdown_and_a_message_press_ok_on_ok(self):
        self.assertEqual(dialog.Dialog.countdown("t", [], 5).key("ok"), (dialog.OK, None))
        self.assertEqual(dialog.Dialog.message("t", ["x"]).key("ok"), (dialog.OK, None))
        self.assertEqual(dialog.Dialog.pin().buttons(), [])

    def test_a_message_has_no_cancel_button_but_back_closes(self):
        d = dialog.Dialog.message("t", ["x"])
        self.assertIsNone(d.key("red"))
        self.assertEqual(d.key("back"), (dialog.CANCEL, None))


class StatesTests(unittest.TestCase):
    def test_from_failed_results(self):
        R = net.Result
        self.assertIsNone(states.for_result(R(True, {}, 200)))
        self.assertEqual(states.for_result(R(False, None, 0, "offline")).kind, states.OFFLINE)
        self.assertEqual(states.for_result(R(False, None, 0, "timeout")).kind, states.OFFLINE)
        self.assertEqual(states.for_result(R(False, None, 401, "session")).kind, states.SIGN_IN)
        self.assertEqual(states.for_result(R(False, None, 409, "tv_profile_unset")).kind, states.PROFILE_UNSET)
        self.assertEqual(states.for_result(R(False, None, 429, "pin_locked")).kind, states.PIN_LOCKED)
        self.assertEqual(states.for_result(R(False, None, 500, "http_500")).kind, states.ERROR)
        self.assertEqual(states.for_result(R(False, None, 404, "http_404")).kind, states.ERROR)  # not "DreamHub is not answering"
        self.assertFalse(states.for_result(R(False, None, 403, "http_403")).retry)

    def test_update_states(self):
        self.assertEqual(states.for_pages({"update": True, "older": "plugin"}).kind, states.UPDATE_PLUGIN)
        self.assertEqual(states.for_pages({"update": True, "older": "backend"}).kind, states.UPDATE_BACKEND)
        self.assertIsNone(states.for_pages({"update": False}))
        self.assertEqual(states.for_pages({"update": True}).title(), "Please update the plugin")

    def test_memory_states(self):
        self.assertEqual(states.for_decision(decision(140)).kind, states.LOW_MEMORY)
        self.assertIsNone(states.for_decision(decision(160)))
        self.assertEqual(states.note_for_decision(decision(160)).kind, states.NO_PICTURES)
        self.assertIsNone(states.note_for_decision(decision(600)))
        self.assertEqual(states.for_decision(decision(140)).title(), texts_low())

    def test_the_words(self):
        s = states.empty()
        self.assertEqual(s.title(), "Nothing here yet")
        self.assertEqual(s.text(), "")
        self.assertEqual(states.State(states.OFFLINE).text(lambda x: "<%s>" % x), "<Check that DreamHub is running, then press OK to try again>")


def texts_low():
    import texts
    return texts.text("tv.state.lowMemory")


class DetailTests(unittest.TestCase):
    def test_facts_where_and_actions(self):
        d = detail.Detail({"t": "A", "y": 2001, "d": "S", "g": ["Drama", "Crime"], "r": 7.9, "m": 123, "w": 0,
                           "src": [{"s": "P", "name": "Plex", "q": "1080", "z": 4.2e9, "on": True}, {"s": "J", "name": "Jelly", "on": False}]})
        self.assertEqual(d.title(), u"A (2001)")
        self.assertEqual(d.facts(), "123 min  |  Drama, Crime")  # the rating is drawn after a star picture
        self.assertEqual(d.rating(), "7.9")
        self.assertEqual(detail.Detail({"r": 0}).rating(), "")
        self.assertEqual(detail.Detail({"r": "x"}).rating(), "")
        self.assertEqual(d.where(), ["Plex  1080p  4.2 GB", "Jelly  (off)"])
        self.assertEqual(d.actions(), ["play", "seen"])
        self.assertEqual(d.green_label(), "Mark as seen")

    def test_a_watched_title_has_no_change_action_and_all_sources_off_no_play(self):
        d = detail.Detail({"w": 2, "src": [{"name": "x", "on": False}]})
        self.assertEqual(d.actions(), [])
        self.assertIsNone(d.green_label())
        self.assertEqual(detail.Detail(None).facts(), "")

    def test_episodes(self):
        d = detail.Detail({"ep": [{"n": "S1E1", "t": "Pilot", "w": 0}]})
        self.assertEqual(d.episodes(), [("S1E1  Pilot", "")])


class ListDetailTests(unittest.TestCase):
    def test_moves_and_side(self):
        ld = listdetail.ListDetail([listdetail.Entry("a", "x", "A", "text a"), listdetail.Entry("b")], page=1)
        self.assertEqual(ld.side(), ("A", "text a"))
        ld.page_move(1)
        self.assertEqual(ld.side(), ("b", ""))
        ld.move(5)
        self.assertEqual(ld.cursor, 1)
        self.assertEqual(ld.rows(), [("a", "x"), ("b", "")])
        self.assertEqual(listdetail.ListDetail().side(), ("", ""))


if __name__ == "__main__":
    unittest.main()


class CountdownDialog(unittest.TestCase):
    def test_it_counts_down_to_ok_and_red_cancels(self):
        d = dialog.Dialog.countdown("Next episode in %d seconds", ["S1E2"], 3)
        self.assertEqual((d.kind, d.left), ("countdown", 3))
        self.assertIsNone(d.tick())
        self.assertIsNone(d.tick())
        self.assertEqual(d.tick(), (dialog.OK, None))
        self.assertEqual(d.key("red"), (dialog.OK, None))  # decided already: stays
        e = dialog.Dialog.countdown("x", [], 10)
        self.assertEqual(e.key("red"), (dialog.CANCEL, None))
        self.assertEqual(e.tick(), (dialog.CANCEL, None))
        self.assertEqual(dialog.Dialog.countdown("x", [], 0).left, 1)  # never a zero wait
        f = dialog.Dialog.countdown("x", [], 5)
        self.assertEqual(f.key("ok"), (dialog.OK, None))  # OK now

    def test_other_dialogs_do_not_count(self):
        m = dialog.Dialog.message("t")
        self.assertIsNone(m.tick())


class DialogFit(unittest.TestCase):
    def test_a_line_that_is_a_code_counts_as_the_sentence_it_becomes(self):  # G6 / F7: the text sat on the buttons
        from blocks import dialog, layout
        d = dialog.Dialog.plan("tv.onboarding.phone", ["tv.onboarding.phone.text"], green="Show the code")
        sentence = lambda s: "Scan a code with your phone to open DreamHub there. The TV asks before the phone is signed in. " * 2
        plain = dialog.fit(d)
        words = dialog.fit(d, translate=sentence)
        self.assertEqual(plain[1], layout.DIALOG_LINE_H)  # the 24 letters of the code: one line
        self.assertGreater(words[1], plain[1])  # the sentence wraps: the panel grows by the lines it needs, the buttons stay clear of the text
        self.assertGreaterEqual(words[0] - words[1], plain[0] - plain[1])

    def test_the_panel_grows_with_its_content_and_never_past_the_full_size(self):
        from blocks import dialog, layout
        short = dialog.fit(dialog.Dialog.message("T", ["one line"]))[0]
        longer = dialog.fit(dialog.Dialog.plan("T", ["a line of the plan"] * 6))[0]
        huge = dialog.fit(dialog.Dialog.plan("T", ["x" * 500] * 30))[0]
        self.assertGreaterEqual(short, layout.DIALOG_MIN_H)
        self.assertGreater(longer, short)
        self.assertEqual(huge, layout.DIALOG_LBL1_H)
        self.assertGreater(dialog.fit(dialog.Dialog.pin())[0], layout.DIALOG_MIN_H - 1)
        self.assertEqual(dialog.fit(dialog.Dialog.choice("T", ["a", "b"]))[1], 2 * layout.DIALOG_DIALOG_LIST_ITEM_H)


class RecordingTileRoom(unittest.TestCase):
    def test_the_recording_tile_names_the_free_room(self):
        import facts, time
        from blocks import start
        t = start.Tile({"kind": "recording", "timer": {"begin": 1790000000, "name": "Tatort", "running": False}, "freeBytes": 14 * facts.BYTES_PER_HOUR})
        self.assertTrue(t.line(now=1790000000, localtime=time.gmtime).endswith("Room for 14 h"))
        self.assertTrue(start.Tile({"kind": "recording", "freeBytes": 14 * facts.BYTES_PER_HOUR}).line().endswith("Room for 14 h"))
        self.assertNotIn("Room", start.Tile({"kind": "recording"}).line())


class GroupedMenus(unittest.TestCase):
    """The More menus are short lists with groups (owner, rc101: too many entries at once)."""

    PLAN = [("watched", "Watched ...", ("seen", "unseen")), ("dh", "DreamHub ...", ("page:*", "keys", "settings"))]

    def test_members_go_into_a_group_at_the_place_of_the_first_and_a_single_one_stays_where_it_is(self):
        flat = [("details", "Details"), ("seen", "Seen"), ("unseen", "Unseen"), ("page:music", "Music"), ("keys", "Keys"), ("settings", "Settings")]
        m = common.grouped(flat, self.PLAN)
        self.assertEqual([i for i, _ in m.entries], ["details", "group:watched", "group:dh"])
        self.assertEqual([i for i, _ in m.groups["group:dh"]], ["page:music", "keys", "settings"])
        m2 = common.grouped([("details", "Details"), ("seen", "Seen"), ("keys", "Keys")], self.PLAN)
        self.assertEqual([i for i, _ in m2.entries], ["details", "seen", "keys"])  # one member alone is no group
        self.assertEqual(m2.groups, {})

    def test_ok_goes_in_and_exit_comes_back_to_the_same_place(self):
        flat = [("details", "Details"), ("seen", "Seen"), ("unseen", "Unseen"), ("keys", "Keys")]
        m = common.grouped(flat, self.PLAN)
        self.assertFalse(m.enter())  # "details" is no group
        m.move(1)
        self.assertTrue(m.enter())
        self.assertEqual(m.labels(), ["Seen", "Unseen"])
        m.move(1)
        self.assertEqual(m.current(), "unseen")
        self.assertFalse(m.enter())
        self.assertTrue(m.leave())
        self.assertEqual((m.current(), [i for i, _ in m.entries]), ("group:watched", ["details", "group:watched", "keys"]))
        self.assertFalse(m.leave())


class LongMessageScrolls(unittest.TestCase):
    """N-08: a 1,800-character synopsis is one line but far more rows than the text widget holds."""

    SYN = u" ".join(u"Sentence number %d of the synopsis." % i for i in range(1, 52)) + u" The very last sentence."

    def _msg(self):
        from blocks import dialog
        return dialog.Dialog.message("Details", [u"Title", self.SYN, u"Crumbs"])

    def test_the_last_sentence_is_reachable_and_the_top_again(self):
        from blocks import dialog, layout
        d = self._msg()
        self.assertGreater(len(self.SYN), 1800)
        self.assertTrue(d.scrolls())
        self.assertIn(u"Title", d.shown())
        self.assertLessEqual(len(d.shown()), d.MSG_ROWS)
        self.assertLessEqual(dialog.fit(d)[1], layout.DIALOG_DIALOG_TEXT_H)
        for _ in range(100):
            self.assertIsNone(d.key("down"))
        self.assertIn(u"Crumbs", d.shown())
        self.assertTrue(u"".join(d.shown()).endswith(u"Crumbs"))
        self.assertIn(u"last sentence.", u" ".join(d.shown()))
        self.assertLessEqual(len(d.shown()), d.MSG_ROWS)
        for _ in range(100):
            d.key("up")
        self.assertEqual(d.top, 0)
        self.assertIn(u"Title", d.shown())
        d.key("nextPage")
        self.assertEqual(d.top, d.MSG_ROWS)

    def test_explicit_line_breaks_count_scroll_and_size_like_the_rows_drawn(self):
        """W3-01: one line holding 20 explicit breaks is 20 rows, not the one row textwrap makes of it; blank rows stay."""
        from blocks import dialog, layout
        text = u"\n".join(u"line%02d" % i for i in range(20))
        d = dialog.Dialog.message("Details", [text])
        self.assertTrue(d.scrolls())
        self.assertEqual(len(d._all()), 20)
        self.assertLessEqual(len(d.shown()), d.MSG_ROWS)
        self.assertTrue(all(u"\n" not in r for r in d.shown()))
        self.assertLessEqual(dialog.fit(d)[1], layout.DIALOG_DIALOG_TEXT_H)
        for _ in range(45):
            self.assertIsNone(d.key("down"))
        self.assertEqual(d.shown()[-1], u"line19")
        self.assertLessEqual(len(d.shown()), d.MSG_ROWS)
        for _ in range(45):
            d.key("up")
        self.assertEqual(d.top, 0)
        self.assertEqual(d.shown()[0], u"line00")
        b = dialog.Dialog.message("t", [u"one\n\ntwo"])  # a blank row between: kept, and a short message stays unscrolled
        self.assertFalse(b.scrolls())
        self.assertEqual(b.shown(), [u"one", u"", u"two"])
        self.assertEqual(dialog.fit(b)[1], 3 * layout.DIALOG_LINE_H)

    def test_ok_and_back_keep_their_meaning_while_it_scrolls(self):
        from blocks import dialog
        d = self._msg()
        d.key("down")
        self.assertEqual(d.key("ok"), (dialog.OK, None))
        e = self._msg()
        self.assertEqual(e.key("back"), (dialog.CANCEL, None))

    def test_short_messages_and_plans_are_unchanged(self):
        from blocks import dialog
        d = dialog.Dialog.message("t", [u"a", u"b"])
        self.assertFalse(d.scrolls())
        self.assertEqual(d.shown(), [u"a", u"b"])
        p = dialog.Dialog.confirm("t", [u"x" * 500])
        self.assertFalse(p.scrolls())
        self.assertEqual(p.focus, "red")

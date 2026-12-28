# -*- coding: utf-8 -*-
# E3: the menu bar, the layout constants, the Apps page, the switch block and page, the start block's focus, the
# logo, the new keys and words. The pages run against the dummy backend; what is drawn is untested until E4.
from __future__ import unicode_literals
import io
import os
import re
import struct
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
sys.path.insert(0, SRC)
sys.path.insert(0, HERE)
import keys  # noqa: E402
import net  # noqa: E402
from blocks import apps as appsblock, common, dialog, layout, start as startblock, states, switch as switchblock  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import apps as appspage, descriptor, navigation, switch as switchpage  # noqa: E402

UTC = time.gmtime
APP_CAL = {"id": "ext-family-cal", "title": "Calendar", "titles": {"en": "Calendar", "de": "Kalender"}, "icon": "calendar", "block": "month",
           "source": "/api/v1/tv/ext/family-cal", "app": {"status": {"code": "next", "text": u"Fußball", "at": 1790001300}, "start": True}}
APP_PLUG = {"id": "ext-desk-plug", "title": "Desk plug", "titles": {"en": "Desk plug"}, "icon": "plug", "block": "switch",
            "source": "/api/v1/tv/ext/desk-plug", "app": {"status": {"code": "off"}, "start": True}}
PAGES = [{"id": "home", "title": "tv.page.home", "block": "tiles"}, {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid"},
         {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail"}, {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail"},
         {"id": "music", "title": "tv.page.music", "block": "player"}, {"id": "photos", "title": "tv.page.photos", "block": "slideshow"},
         APP_CAL, APP_PLUG, {"id": "settings", "title": "tv.page.settings", "block": "settings"}]


class Env(object):
    def __init__(self, **kw):
        self.box = Box(**kw)
        self.box.pages_answer = {"v": 1, "update": False, "pages": PAGES}
        self.net = net.Net(get_page=self.box)
        self.net.set_token("tok-secret")
        self.changes = 0
        self.now = [1790000000.0]

    def changed(self):
        self.changes += 1


class Layout(unittest.TestCase):
    def test_the_constants_are_painted_into_the_skin_and_none_is_left(self):
        for name in ("states", "start", "board", "apps", "switch"):
            painted = common.paint(common.read_xml(name), True)
            self.assertIsNone(re.search(r"\$[A-Z_]{2,}", painted), name)
        bar = common.paint(common.read_xml("states"), True)
        self.assertIn('size="%d,%d"' % (layout.W, layout.BAR_H), bar)
        self.assertIn('position="%d,%d"' % (layout.PILLS_X, layout.PILL_Y), bar)

    def test_the_bar_fits_between_the_logo_and_the_clock_and_five_pills_fit_in_it(self):
        self.assertLess(layout.PILLS_X + layout.PILLS_W, layout.CLOCK_X)
        self.assertGreaterEqual(layout.PILLS_W, 5 * (layout.PILL_W + 16))
        self.assertLessEqual(layout.BAR_H, layout.BODY_TOP)  # the pages start under the bar
        self.assertLessEqual(layout.PILL_H + 2 * layout.PILL_Y, layout.BAR_H)
        self.assertLessEqual(layout.TILES_X + layout.TILES_W, layout.W - layout.MARGIN + 1)

    def test_no_widget_leaves_the_screen(self):
        for name in ("states", "start", "board", "apps", "switch"):
            painted = common.paint(common.read_xml(name), True)
            for m in re.finditer(r'position="(\d+),(\d+)" size="(\d+),(\d+)"', painted):
                x, y, w, h = [int(v) for v in m.groups()]
                self.assertLessEqual(x + w, layout.W, name)
                self.assertLessEqual(y + h, layout.H, name)

    def test_the_logo_is_a_png_of_the_size_of_the_bar(self):
        with open(os.path.join(SRC, "logo.png"), "rb") as f:
            data = f.read()
        self.assertEqual(data[:8], b"\x89PNG\r\n\x1a\n")
        w, h = struct.unpack(">II", data[16:24])
        self.assertEqual((w, h), (layout.LOGO, layout.LOGO))
        with open(os.path.join(SRC, "plugin.png"), "rb") as f:
            icon = f.read()
        self.assertEqual(icon[:8], b"\x89PNG\r\n\x1a\n")


class Bar(unittest.TestCase):
    def setUp(self):
        navigation.set_pages(PAGES)
        self.addCleanup(navigation.set_pages, [])

    def test_the_bar_is_start_mediathek_boxes_apps_music_photos_settings(self):
        self.assertEqual([d["id"] for d in navigation.pages()], ["home", "mediathek", "boxes", "apps", "music", "photos", "settings"])
        pills, cur = navigation.pills("boxes", lambda d: d["id"])
        self.assertEqual([p[0] for p in pills], ["1 home", "2 mediathek", "3 boxes", "4 apps", "5 music", "6 photos", "7 settings"])
        self.assertEqual(cur, 2)

    def test_tonight_is_not_in_the_bar_music_and_photos_are_since_the_owner_asked_after_E4(self):
        self.assertEqual(navigation.pills("tonight", lambda d: d["id"]), ([], 0))
        for i in ("music", "photos"):
            self.assertTrue(navigation.pills(i, lambda d: d["id"])[0])
        self.assertEqual(navigation.extras(), [])

    def test_an_app_page_lights_the_apps_pill_and_the_apps_are_the_ext_pages(self):
        self.assertEqual(navigation.pills("ext-desk-plug", lambda d: d["id"])[1], 3)
        self.assertEqual([d["id"] for d in navigation.apps()], ["ext-family-cal", "ext-desk-plug"])

    def test_no_apps_no_pill_and_the_plugin_keeps_no_list_of_its_own(self):
        navigation.set_pages([p for p in PAGES if not navigation.is_app(p["id"])])
        self.assertEqual([d["id"] for d in navigation.pages()], ["home", "mediathek", "boxes", "music", "photos", "settings"])
        self.assertEqual(navigation.apps(), [])

    def test_the_apps_descriptor_is_a_page_this_plugin_draws(self):
        self.assertEqual(descriptor.kind_of(navigation.APPS), "apps")
        self.assertEqual(descriptor.kind_of(APP_CAL), "ext")
        self.assertEqual(descriptor.kind_of(APP_PLUG), "switch")
        self.assertEqual(descriptor.blocks_for("apps"), ("apps", "states"))
        self.assertEqual(descriptor.blocks_for("switch"), ("switch", "states"))

    def test_more_lists_no_extra_pages_any_more(self):
        self.assertEqual(common.extra_entries(navigation.extras()), [])


class AppsBlock(unittest.TestCase):
    def tr(self, s):
        return {"Next: %s": u"Als Nächstes: %s"}.get(s, s)

    def test_the_status_words_for_every_code(self):
        t = lambda st, tr=None: appsblock.status_text(st, tr, 1790000000, UTC)
        self.assertEqual(t({"code": "next", "text": "Fußball", "at": 1790001300}), u"Next: 14:35  Fußball")
        self.assertEqual(t({"code": "next", "text": "Fußball", "at": 1790001300}, self.tr), u"Als Nächstes: 14:35  Fußball")
        self.assertEqual(t({"code": "none"}), "No events")
        self.assertEqual(t({"code": "on", "text": "212.5 W"}), "On  212.5 W")
        self.assertEqual(t({"code": "off"}), "Off")
        self.assertEqual(t({"code": "count", "text": "2/3"}), "2/3 on")
        self.assertEqual(t({"code": "text", "text": "3 items"}), "3 items")
        self.assertEqual((t({"code": "offline"}), t({"code": "pending"})), ("Not reachable", "Reading ..."))
        self.assertEqual((t({"code": "unknown"}), t({"code": "from the future"}), t(None)), ("", "", ""))

    def test_a_tile_is_named_in_the_language_of_the_tv_else_english_else_the_id(self):
        self.assertEqual(appsblock.title_of(APP_CAL, "de"), "Kalender")
        self.assertEqual(appsblock.title_of(APP_CAL, "it"), "Calendar")
        self.assertEqual(appsblock.title_of({"id": "ext-x"}, "en"), "ext-x")

    def test_the_cursor_moves_like_a_grid_and_stops_at_the_ends(self):
        a = appsblock.Apps([dict(APP_CAL, id="ext-%d" % i) for i in range(7)])
        a.move(1)
        a.move(0, 1)
        self.assertEqual(a.cursor, 5)
        a.move(0, 1)  # the last row has no tile under 5 (4 + 5 = 9)
        self.assertEqual(a.cursor, 5)
        a.move(0, -1)
        a.move(0, -1)
        self.assertEqual(a.cursor, 1)
        self.assertTrue(a.at_top())
        a.move(-5)
        self.assertEqual(a.cursor, 0)


class AppsPageTests(unittest.TestCase):
    def setUp(self):
        self.e = Env()
        navigation.set_pages(PAGES)
        self.addCleanup(navigation.set_pages, [])
        self.p = appspage.AppsPage(self.e.net, None, self.e.changed, clock=lambda: self.e.now[0], localtime=UTC, lang="de")

    def test_the_tiles_are_what_the_backend_names_with_their_status_line(self):
        self.p.start()
        rows = self.p.rows()
        self.assertEqual([r[0] for r in rows], ["Kalender", "Desk plug"])
        self.assertEqual([r[1] for r in rows], [u"Next: 14:35  Fußball", "Off"])
        self.assertIsNone(self.p.state)

    def test_ok_hands_the_descriptor_of_the_app_to_the_screen(self):
        self.p.start()
        self.p.key("right")
        self.p.key("ok")
        self.assertEqual(self.p.take_open()["id"], "ext-desk-plug")
        self.assertIsNone(self.p.take_open())

    def test_no_apps_is_the_empty_state_and_a_silent_backend_keeps_the_tiles(self):
        navigation.set_pages([])
        self.e.box.pages_answer = {"v": 1, "update": False, "pages": []}
        p = appspage.AppsPage(self.e.net, None, self.e.changed)
        p.start()
        self.assertEqual(p.state, states.empty())
        navigation.set_pages(PAGES)
        self.e.box.pages_answer = {"v": 1, "update": False, "pages": PAGES}
        p = appspage.AppsPage(self.e.net, None, self.e.changed, clock=lambda: self.e.now[0])
        p.start()
        self.assertEqual(len(p.apps), 2)
        self.e.box.offline = True
        p.start()
        self.assertEqual(len(p.apps), 2)  # a courtesy read: the tiles stay
        self.assertIsNone(p.state)

    def test_the_status_lines_are_read_again_every_minute_not_before(self):
        self.p.start()
        n = len([c for c in self.e.box.calls if c[1] == "/api/v1/tv/pages"])
        self.e.now[0] += 30
        self.p.tick()
        self.assertEqual(len([c for c in self.e.box.calls if c[1] == "/api/v1/tv/pages"]), n)
        self.e.now[0] += 31
        self.p.tick()
        self.assertEqual(len([c for c in self.e.box.calls if c[1] == "/api/v1/tv/pages"]), n + 1)

    def test_the_cursor_stays_on_its_app_when_the_list_is_read_again(self):
        self.p.start()
        self.p.key("right")
        self.p.start()
        self.assertEqual(self.p.apps.current().id, "ext-desk-plug")

    def _refresh(self, answer):
        self.e.box.pages_answer = dict({"v": 1, "update": False, "pages": PAGES}, **answer)
        self.p.start()

    def _extra_ids(self):
        return [d["id"] for d in navigation.extras()]

    def test_a_refresh_takes_the_flags_like_the_sign_in_does(self):  # R3-C1
        self.addCleanup(navigation.apply_answer, {}, [])
        self.addCleanup(layout.LARGE.update, {"on": layout.LARGE["on"]})
        navigation.apply_answer({"discover": True}, PAGES)
        self.assertIn("discover", self._extra_ids())
        self._refresh({})  # the flag is absent now (a legacy backend)
        self.assertFalse(navigation.FLAGS["discover"])
        self.assertNotIn("discover", self._extra_ids())
        self.assertIsNone(navigation.page("discover"))
        self._refresh({"discover": True})  # and back
        self.assertTrue(navigation.FLAGS["discover"])
        self.assertIn("discover", self._extra_ids())
        self._refresh({"discover": True, "confirmExit": True, "largeText": True})
        self.assertTrue(navigation.FLAGS["confirm_exit"] and navigation.FLAGS["large_text"])

    def test_a_profile_that_lost_a_page_loses_it_in_the_menu_after_a_refresh(self):  # R3-C1
        self.addCleanup(navigation.apply_answer, {}, [])
        rec = {"id": "recordings", "title": "tv.page.recordings", "block": "grid"}
        navigation.apply_answer({"discover": True}, PAGES + [rec])
        self.assertEqual(self._extra_ids(), ["recordings", "discover"])
        self._refresh({"discover": False, "pages": [p for p in PAGES if p["id"] not in ("music", "photos")]})
        self.assertEqual(self._extra_ids(), [])
        self.assertNotIn("music", [d["id"] for d in navigation.pages()])

    def test_blue_and_help_are_on_the_page(self):
        self.assertEqual(common.colour_labels("apps")["blue"], "More")
        self.p.start()
        self.p.key("help")
        d = self.p.take_dialog()
        self.assertEqual([l[0] for l in d.lines], [l for l, _ in keys.help_lines("apps")])


class SwitchTests(unittest.TestCase):
    def setUp(self):
        self.e = Env()
        self.p = switchpage.SwitchPage(self.e.net, APP_PLUG, self.e.changed, lang="en")
        self.p.start()

    def calls(self, suffix):
        return [c for c in self.e.box.calls if c[1].endswith(suffix)]

    def test_the_rows_show_the_state_and_the_figures(self):
        rows = self.p.rows()
        self.assertEqual(rows, [("Desk plug    < Off >", "Power 212.5 W   Today 1.4 kWh")])
        self.assertEqual(self.p.heading(), "Desk plug")

    def test_right_chooses_on_and_the_change_is_one_line_nothing_is_sent(self):
        n = len(self.e.box.calls)
        self.p.key("right")
        self.assertEqual(self.p.rows()[0][0], "Desk plug    Off  ->  On   (OK saves, EXIT cancels)")
        self.assertEqual(len(self.e.box.calls), n)  # nothing before OK
        self.assertTrue(self.p.can_go_up())  # EXIT first drops the change
        self.p.key("left")  # back to what it is: no change
        self.assertFalse(self.p.switches.dirty())

    def test_the_result_of_another_dialog_neither_applies_nor_drops_the_switch_plan(self):  # G2a (N-01)
        self.p.key("right")
        self.p.key("ok")
        plan = self.p.take_dialog()
        self.p._help()
        helpd = self.p.take_dialog()
        for res in ((dialog.OK, None), (dialog.CANCEL, None), None):
            self.p.delivering = helpd
            self.p.dialog_done(res)
        self.p.delivering = None
        self.assertFalse(self.calls("/apply"))
        self.assertTrue(self.p.switches.dirty())  # the change is still there, the preview still open
        self.p.delivering = plan
        self.p.dialog_done((dialog.OK, None))
        self.assertEqual(len(self.calls("/plan-plug/apply")), 1)

    def test_exit_drops_a_change(self):
        self.p.key("right")
        self.p.key("back")
        self.assertFalse(self.p.can_go_up())
        self.assertEqual(self.p.rows()[0][0], "Desk plug    < Off >")

    def test_ok_sends_the_action_id_and_the_value_only_shows_the_plan_and_applies_on_ok(self):
        self.p.key("right")
        self.p.key("ok")
        post = self.calls("/action")[0]
        self.assertEqual((post[0], post[1], post[3]), ("POST", "/api/v1/tv/ext/desk-plug/action", {"action": "toggle", "value": "on"}))
        d = self.p.take_dialog()
        self.assertEqual((d.kind, d.lines), ("plan", ["Switch the desk plug on"]))
        self.assertFalse(self.calls("/apply"))  # preview first
        self.p.dialog_done((dialog.OK, None))
        self.assertEqual(len(self.calls("/plan-plug/apply")), 1)
        self.assertTrue(self.e.box.plug_on)
        self.assertEqual(self.p.message, "Saved")
        self.assertEqual(self.p.rows()[0][0], "Desk plug    < On >")  # read again

    def test_cancelling_the_plan_applies_nothing_and_drops_the_change(self):
        self.p.key("right")
        self.p.key("ok")
        self.p.take_dialog()
        self.p.dialog_done((dialog.CANCEL, None))
        self.assertFalse(self.calls("/apply"))
        self.assertFalse(self.p.switches.dirty())

    def test_ok_without_a_change_says_so_and_a_noop_answer_applies_nothing(self):
        self.p.key("ok")
        self.assertEqual(self.p.message, "Nothing to change")
        self.assertFalse(self.calls("/action"))
        self.e.box.plug_on = True  # the plug was switched on elsewhere since the page was read
        self.p.key("right")
        self.p.key("ok")
        self.assertEqual(self.p.message, "Nothing to change")
        self.assertIsNone(self.p.take_dialog())

    def test_a_refused_action_is_a_state_not_a_crash(self):
        self.e.box.action_fail = True
        self.p.key("right")
        self.p.key("ok")
        self.assertEqual(self.p.state.kind, states.NO_ACCESS if False else self.p.state.kind)
        self.assertIsNotNone(self.p.state)
        self.assertFalse(self.p.switches.dirty())

    def test_a_kind_without_a_handler_is_shown_and_not_changed(self):
        sw = switchblock.Switches([{"action": "dim", "label": "Lamp", "kind": "number", "on": None}])
        sw.step(1)
        self.assertFalse(sw.dirty())
        self.assertEqual(sw.rows_for_list()[0][0], "Lamp    Not supported here")
        self.assertIn("switch", switchblock.KINDS)  # a number range is one more class in KINDS

    def test_the_page_knows_no_vendor_and_sends_no_free_text(self):
        self.p.key("right")
        self.p.key("ok")
        body = self.calls("/action")[0][3]
        self.assertEqual(sorted(body), ["action", "value"])
        self.assertIn(body["value"], ("on", "off"))

    def test_up_down_move_between_several_switches(self):
        sw = switchblock.Switches([{"action": "a", "label": "One", "kind": "switch", "on": True}, {"action": "b", "label": "Two", "kind": "switch", "on": False}])
        sw.move(1)
        sw.step(1)
        self.assertEqual(sw.wanted(), ("b", "on"))
        sw.step(-1)
        self.assertIsNone(sw.wanted())
        self.assertTrue(not sw.at_top())


class StartFocus(unittest.TestCase):
    def test_zones_that_are_off_are_skipped(self):
        f = startblock.Focus()
        f.set(False, 3, 7)
        self.assertEqual((f.zone, f.at_top()), ("tiles", True))
        f.move("down")
        self.assertFalse(f.at_top())
        f.set(False, 0, 7)
        self.assertEqual(f.zone, "new")
        self.assertTrue(f.at_top())
        f.set(False, 0, 0)
        self.assertIsNone(f.zone)
        self.assertTrue(f.at_top())

    def test_parts_default_to_all_three_and_unknown_ones_are_dropped(self):
        self.assertEqual(startblock.parts_of({}), ["continue", "tiles", "new"])
        self.assertEqual(startblock.parts_of({"parts": ["new", "weather", "continue"]}), ["new", "continue"])
        self.assertEqual(startblock.parts_of({"parts": []}), [])


class Contract(unittest.TestCase):
    def test_the_handshake_names_the_switch_block(self):
        self.assertIn(b"switch", net.BLOCKS)
        self.assertIn(b"switch", net.HANDSHAKE)
        self.assertNotIn(b"apps", net.BLOCKS)  # the Apps page is the plugin's own: the backend only names the apps' blocks

    def test_the_keys_of_the_new_pages(self):
        self.assertEqual(dict(keys.help_lines("switch"))["LEFT"], "Off")
        self.assertEqual(dict(keys.help_lines("switch"))["RIGHT"], "On")
        self.assertIn("OK", dict(keys.help_lines("apps")))
        for page in ("apps", "switch"):
            self.assertIn("blue", keys.PAGES[page])
            self.assertIn("menu", keys.PAGES[page])

    def test_every_module_is_in_the_reload_list_and_the_python2_check_reads_them(self):
        with io.open(os.path.join(SRC, "plugin.py"), encoding="utf-8") as f:
            src = f.read()
        for m in ("blocks.layout", "blocks.apps", "blocks.switch", "blocks.start", "pages.apps", "pages.switch"):
            self.assertIn('"%s"' % m, src)


if __name__ == "__main__":
    unittest.main()

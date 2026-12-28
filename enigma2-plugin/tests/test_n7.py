# -*- coding: utf-8 -*-
# N7: the page *Heute Abend*, the settings page that can change the sofa list
# (with the plan preview), and the states *box offline*, *source off* and
# *plugin too old* — against the dummy backend, no enigma2.
from __future__ import unicode_literals
import re
import io
import copy
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import compat  # noqa: E402
import keys  # noqa: E402
import net  # noqa: E402
from blocks import dialog, settings as settingsblock, states  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import descriptor, menu, settings as settings_page, tonight  # noqa: E402

UTC = time.gmtime
TONIGHT = {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"}


def make(page_cls, desc, **kw):
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    log = []
    p = page_cls(n, desc, lambda: log.append(1), **kw)
    return box, p, log


class Tonight(unittest.TestCase):
    def make(self):
        return make(tonight.TonightPage, TONIGHT, clock=lambda: 1790000000.0, localtime=UTC)

    def test_the_broadcasts_in_time_order_with_kind_and_channel_beside_them(self):
        box, p, log = self.make()
        p.start()
        rows = [r for r in p.rows() if not re.match(r"^(\d+ broadcasts|1 broadcast)$", r[1])]  # the group rows say how many broadcasts they hold  # the hour rows say how many broadcasts they hold
        self.assertEqual(len(rows), 3)
        self.assertEqual(len(p.rows()), 4)  # three broadcasts and a group row
        self.assertEqual(rows[0], ("%s  %s" % ("%02d:%02d" % time.gmtime(1790001300)[3:5], "Tatort \xe4\xf6" if bytes is str else "Tatort äö"), rows[0][1]))
        self.assertTrue(compat.text(rows[0][1]).endswith("  Recording planned"))  # the channel first (D1: equal titles could not be told apart)
        self.assertEqual(rows[1][1], "ZDF")  # "Prime time" only in the group From 20:15 (F-107): this one is before 20:15
        self.assertTrue(rows[2][1].endswith("  A series you follow"))
        self.assertTrue(all(compat.text(r[1]).split("  ")[0] for r in rows))  # every row names its channel first
        self.assertTrue(log)
        self.assertEqual(p.heading(), "TV picks for today")
        self.assertEqual(p.status_line(), "LEFT / RIGHT or CH+ / CH-: time group")

    def test_the_side_has_channel_times_kind_and_series(self):
        box, p, _ = self.make()
        p.start()
        title, text = p.side()
        self.assertIn("Das Erste", text)
        self.assertIn(" - ", text)
        self.assertIn("Recording planned", text)
        self.assertIn("Tatort", compat.text(text).split("\n")[-1])
        p.key("down")
        self.assertEqual(p.side()[0], "Film")
        self.assertTrue(all(isinstance(x, str) for x in p.side()))  # native strings: Python 2 never mixes bytes and unicode

    def test_a_silent_box_is_the_box_offline_state_not_an_error(self):
        box, p, _ = self.make()
        box.tonight_answer = {"v": 1, "box": False, "items": []}
        p.start()
        self.assertEqual(p.state.kind, states.BOX_OFFLINE)
        self.assertEqual(p.state.title(), "The box is not answering")
        self.assertTrue(p.state.retry)
        box.tonight_answer = None
        p.key("ok")  # tries again
        self.assertIsNone(p.state)
        self.assertEqual(len(p.list), 4)  # one group row and the three broadcasts

    def test_nothing_tonight_is_the_empty_state_and_a_dead_backend_is_offline(self):
        box, p, _ = self.make()
        box.tonight_answer = {"v": 1, "box": True, "items": []}
        p.start()
        self.assertEqual(p.state.kind, states.EMPTY)
        box.offline = True
        p.start()
        self.assertEqual(p.state.kind, states.OFFLINE)

    def test_nothing_is_sent_before_ok_in_the_plan_dialog(self):
        box, p, _ = self.make()
        p.start()
        for a in keys.PAGES["tonight"]:
            if a not in ("ok", "green"):  # those two ask for a plan (tests/test_tonight_ux.py)
                p.key(a)
        self.assertFalse(any(c[0] != "GET" for c in box.calls))

    def test_help_lists_exactly_its_keys_and_a_late_answer_after_close_is_ignored(self):
        box, p, _ = self.make()
        p.start()
        p.key("help")
        d = p.take_dialog()
        self.assertEqual([l for l, _ in d.lines], [l for l, _ in keys.help_lines("tonight")])
        box2, p2, log = self.make()
        box2.hold = True
        p2.start()
        p2.close()
        box2.hold = False
        box2.flush()
        self.assertEqual(len(p2.list), 0)

    def test_the_page_is_in_the_tables_and_every_key_has_a_branch(self):
        self.assertEqual(descriptor.kind_of(TONIGHT), "tonight")
        self.assertEqual(descriptor.blocks_for("tonight"), ("listdetail", "chips_tb", "tgrid", "cover", "states"))
        self.assertEqual(descriptor.KEYS_PAGE["tonight"], "tonight")
        text = io.open(os.path.join(HERE, "..", "src", "pages", "tonight.py"), encoding="utf-8").read()
        for a in keys.PAGES["tonight"]:
            if a not in ("back", "menu", "blue", "navPrev", "navNext"):
                self.assertIn('"%s"' % a, text)


class Editing(unittest.TestCase):
    def make(self):
        box, p, log = make(settings_page.SettingsPage, {"source": "/api/v1/tv/settings"}, translate=lambda s: {"On": "An", "Off": "Aus"}.get(s, s))
        p.start()
        return box, p, log

    def goto(self, p, key):
        while p.list.current().key != key:
            p.key("down")

    def patches(self, box):
        return [c for c in box.calls if c[0] == "PATCH"]

    def test_ok_on_a_switch_asks_for_the_preview_and_saves_only_after_ok_in_it(self):
        box, p, _ = self.make()
        self.goto(p, "tv.nextEpisode")
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual(d.kind, "plan")
        self.assertEqual(d.title, "Change setting")
        self.assertEqual(d.lines, ["Offer the next episode: Aus -> An"])
        self.assertEqual(len(self.patches(box)), 1)
        self.assertNotIn("confirm", self.patches(box)[0][3])  # a preview changes nothing
        self.assertFalse(box.sofa_values.get("tv.nextEpisode"))
        p.dialog_done((dialog.OK, None))
        self.assertEqual(self.patches(box)[1][3], {"values": {"tv.nextEpisode": True}, "confirm": True})
        self.assertTrue(box.sofa_values["tv.nextEpisode"])
        self.assertEqual(p.list.value_text("tv.nextEpisode", lambda s: {"On": "An"}.get(s, s)), "An")

    def test_cancel_in_the_preview_changes_nothing(self):
        box, p, _ = self.make()
        self.goto(p, "tv.forYouAI")
        p.key("ok")
        p.take_dialog()
        p.dialog_done((dialog.CANCEL, None))
        p.dialog_done(None)
        self.assertEqual(len(self.patches(box)), 1)
        self.assertFalse(p.list.values.get("tv.forYouAI", False))

    def test_a_number_steps_with_left_and_right_inside_its_limits(self):
        box, p, _ = self.make()
        self.goto(p, "tv.nextEpisodeWait")
        p.key("right")
        d = p.take_dialog()
        self.assertEqual(d.lines, ["Wait before it plays: 10 s -> 12 s"])
        p.dialog_done((dialog.OK, None))
        self.assertEqual(p.list.value("tv.nextEpisodeWait"), 12)
        for _ in range(60):  # to the bottom: it stops at 3 and asks no more
            p.key("left")
            if p.take_dialog() is not None:
                p.dialog_done((dialog.OK, None))
        self.assertEqual(p.list.value("tv.nextEpisodeWait"), 3)
        n = len(self.patches(box))
        p.key("left")
        self.assertIsNone(p.take_dialog())
        self.assertEqual(len(self.patches(box)), n)

    def test_rows_say_before_any_key_what_can_be_changed_here_and_what_only_on_the_phone(self):
        box, p, _ = self.make()
        shown = dict(zip([r.key for r in p.list.rows], [d[1] for d in p.display()]))
        self.assertIn("set on the phone", shown["tv.profile"])  # web-only: marked in place, with where
        self.assertTrue(compat.text(shown["tv.nextEpisode"]).startswith(u"\u2039") and compat.text(shown["tv.nextEpisode"]).endswith(u"\u203a"))  # changeable here: arrows around the value
        self.assertNotIn("set on the phone", shown["tv.nextEpisode"])

    def test_what_the_tv_may_not_change_says_where_to_change_it(self):
        box, p, _ = self.make()
        self.assertEqual(p.list.current().key, "tv.profile")
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual(d.kind, "qr")  # F-058: OK on a row only the phone can change shows the code that opens DreamHub there
        self.assertIn("Scan the code", d.lines[0].text())
        p.key("right")  # stepping a value that is not on the sofa list does nothing, silently
        self.assertIsNone(p.take_dialog())
        self.assertEqual(self.patches(box), [])

    def test_a_refusal_or_a_dead_backend_is_a_state_and_the_value_stays(self):
        box, p, _ = self.make()
        self.goto(p, "tv.nextEpisode")
        p.key("ok")
        p.take_dialog()
        box.offline = True
        p.dialog_done((dialog.OK, None))
        self.assertEqual(p.state.kind, states.OFFLINE)
        self.assertFalse(p.list.value("tv.nextEpisode"))
        box.offline = False
        p.key("ok")  # tries again: the list is read once more
        self.assertIsNone(p.state)

    def test_a_choice_goes_on_and_round(self):
        box, p, _ = self.make()
        s = settingsblock.SettingsList(box.settings_answer or copy.deepcopy(__import__("dummy_backend").SETTINGS))
        self.assertEqual(s.proposal("tv.profile", 0), "3")
        s.set_value("tv.profile", "3")
        self.assertEqual(s.proposal("tv.profile", 0), "0")
        self.assertEqual(s.proposal("tv.profile", -1), "0")
        self.assertEqual(s.proposal("tv.nextEpisode", 0), True)  # the dummy's value is off
        self.assertEqual(s.proposal("tv.pinRemember", 0), 36)  # a wide range steps by a twentieth
        s.set_value("tv.pinRemember", 720)
        self.assertEqual(s.proposal("tv.pinRemember", 0), 0)  # OK at the top starts again
        self.assertIsNone(s.proposal("tv.pinRemember", 1))  # right stops at the top

    def test_keys_of_the_page_are_all_used(self):
        text = io.open(os.path.join(HERE, "..", "src", "pages", "settings.py"), encoding="utf-8").read()
        for a in keys.PAGES["settings"]:
            if a not in ("back", "menu", "blue") and not a.startswith("digit"):  # MENU is the screen's list (keys, settings), the digits jump in the header row
                self.assertIn('"%s"' % a, text)
        self.assertIn("ARROWS", [l for l, _ in keys.help_lines("settings")])  # up, down, left and right are one line


class UpdateStates(unittest.TestCase):
    def make(self, pages):
        menu.forget()
        box = Box(pages=pages)
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        m = menu.MenuPage(n, can_open=lambda d: descriptor.kind_of(d) not in (None, "menu"))
        m.start()
        return m

    def test_an_older_plugin_is_told_to_update_and_the_pages_it_knows_stay(self):
        m = self.make({"v": 1, "update": True, "older": "plugin", "pages": [
            {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/x"},
            {"id": "future", "title": "t", "block": "hologram", "source": "/y"}]})
        self.assertEqual([t.id for t in m.tiles.tiles], ["tonight"])
        self.assertEqual(m.note.kind, states.UPDATE_PLUGIN)
        self.assertEqual(m.note.title(), "Please update the plugin")
        self.assertEqual(m.note.text(), "Install the newest DreamHub package on the box")

    def test_an_older_backend_has_no_pages_and_says_so(self):
        m = self.make({"v": 2, "update": True, "older": "backend", "pages": []})
        self.assertEqual(m.state.kind, states.UPDATE_BACKEND)
        self.assertEqual(m.state.title(), "DreamHub on the box is older than this plugin")
        self.assertFalse(m.state.retry)

    def test_a_page_the_plugin_cannot_draw_is_no_tile(self):
        m = self.make({"v": 1, "update": False, "pages": [{"id": "x", "title": "t", "block": "hologram", "source": "/y"}]})
        self.assertEqual(m.state.kind, states.NO_ACCESS)

    def test_the_source_state_only_when_a_source_says_it_is_off(self):
        self.assertIsNone(states.for_sources(None))
        self.assertIsNone(states.for_sources([{"s": "P", "online": True}]))
        self.assertEqual(states.for_sources([{"s": "P", "online": True}, {"s": "J", "online": False}]).kind, states.SOURCE_OFF)


if __name__ == "__main__":
    unittest.main()

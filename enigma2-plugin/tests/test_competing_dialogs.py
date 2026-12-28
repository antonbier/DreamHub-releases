# -*- coding: utf-8 -*-
# H1 (W1-01 sweep): every page that opens more than one kind of dialog. A dialog's result acts only on the question that dialog
# was opened for. A stranger (the key help, a message, a superseded question) answering OK / CANCEL / None, before or after the
# real answer, causes no side effect; the page's own question still works afterwards, once.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import dialog  # noqa: E402
from pages import menu  # noqa: E402
import test_d1 as d1  # noqa: E402,F401
import test_home  # noqa: E402
import test_pages  # noqa: E402
import test_folders as tf  # noqa: E402
import test_n11  # noqa: E402
import test_n7  # noqa: E402
import test_recordings as tr  # noqa: E402
import test_tonight_ux as tt  # noqa: E402

OK, CANCEL = dialog.OK, dialog.CANCEL
STRANGER = ((OK, None), (OK, 0), (OK, 1), None, (CANCEL, None))


def answer(p, d, result):
    p.delivering = d
    try:
        p.dialog_done(result)
    finally:
        p.delivering = None


def stranger():
    return dialog.Dialog.message("Keys", ["x"])


class Competing(unittest.TestCase):
    def test_tonight_a_stranger_never_applies_the_timer_plan(self):
        for before in (True, False):
            for res in STRANGER:
                box, p = tt.make()
                p.key("down")
                p.key("ok")
                plan = p.take_dialog()
                self.assertEqual(plan.kind, "plan")
                applies = lambda: [c for c in box.calls if c[1].endswith("/apply")]
                if before:
                    answer(p, stranger(), res)
                    self.assertEqual(applies(), [], (before, res))
                answer(p, plan, (OK, None))
                self.assertEqual(len(applies()), 1, (before, res))
                if not before:
                    answer(p, stranger(), res)  # after the answer: still nothing more
                    self.assertEqual(len(applies()), 1, (before, res))

    def test_tonight_a_stranger_neither_zaps_nor_plans_from_the_watch_or_record_choice(self):
        for res in STRANGER:
            box, p = tt.make()
            p.key("down")
            cur = p.current()
            cur["start"], cur["end"] = int(tt.NOW) - 600, int(tt.NOW) + 1800  # on now
            p.key("ok")
            ask = p.take_dialog()
            self.assertEqual(ask.kind, "choice")
            answer(p, stranger(), res)
            self.assertIsNone(p.take_native(), res)
            self.assertFalse([c for c in box.calls if c[0] == "POST"], res)
            answer(p, ask, (OK, 0))
            self.assertEqual(p.take_native()[0], "zap")

    def test_tonight_a_stranger_does_not_choose_the_channel(self):
        box, p = tt.merged_box()
        p.key("ok")
        ask = p.take_dialog()
        for res in STRANGER:
            answer(p, stranger(), res)
        self.assertFalse([c for c in box.calls if c[0] == "POST"])
        answer(p, ask, (OK, 1))
        self.assertEqual(len([c for c in box.calls if c[0] == "POST"]), 1)

    def test_settings_a_stranger_never_saves_the_previewed_value(self):
        for before in (True, False):
            for res in STRANGER:
                t = test_n7.Editing("test_cancel_in_the_preview_changes_nothing")
                box, p, _ = t.make()
                t.goto(p, "tv.nextEpisode")
                p.key("ok")
                plan = p.take_dialog()
                n = len(t.patches(box))
                if before:
                    answer(p, stranger(), res)
                    self.assertEqual(len(t.patches(box)), n, (before, res))
                answer(p, plan, (OK, None))
                self.assertEqual(len(t.patches(box)), n + 1, (before, res))
                if not before:
                    answer(p, stranger(), res)
                    self.assertEqual(len(t.patches(box)), n + 1, (before, res))

    def test_photos_a_stranger_does_not_answer_the_jump_to_year_question(self):
        for res in STRANGER:
            box, p, _, _ = test_n11.make(view="timeline")
            p.start()
            p.key("yellow")
            ask = p.take_dialog()
            answer(p, stranger(), res)
            self.assertIsNone(p.take_dialog(), res)  # no second question (the month) from a stranger
            self.assertEqual(p._jump, "year", res)
            answer(p, ask, (OK, 1))
            self.assertEqual(p.take_dialog().lines[0], "Whole year")

    def test_menu_a_stranger_does_not_send_the_pin_or_cancel_the_question(self):
        for res in STRANGER:
            menu.forget()
            box = test_pages.Box(pin=True)
            n = test_pages.net.Net(get_page=box)
            m = menu.MenuPage(n, clock=lambda: 1000.0)
            m.start()
            ask = m.take_dialog()
            sessions = len([c for c in box.calls if c[1].endswith("/session")])
            answer(m, stranger(), res)
            self.assertEqual(len([c for c in box.calls if c[1].endswith("/session")]), sessions, res)
            self.assertIsNone(m.state, res)  # the PIN question is still open: no sign-in state from a stranger
            for k in ("digit1", "digit2", "digit3", "digit4"):
                ask.key(k)
            answer(m, ask, ask.key("green"))
            self.assertTrue(n.has_token(), res)

    def test_home_a_stranger_does_not_mark_the_notes_as_seen(self):
        for res in STRANGER:
            e = test_home.Env(notes=test_home.NOTES)
            e.page.start()
            notes = e.page.take_dialog()
            answer(e.page, stranger(), res)
            self.assertFalse([c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"], res)
            answer(e.page, notes, (CANCEL, None))
            self.assertEqual(len([c for c in e.box.calls if c[1] == "/api/v1/tv/inbox/seen"]), 1, res)


class Menus(unittest.TestCase):
    def test_recordings_a_stranger_keeps_the_pending_menu_and_does_nothing(self):
        for res in STRANGER:
            box, p = tr.make(1)
            p.key("blue")
            menu_dlg = p.take_dialog()
            answer(p, stranger(), res)
            self.assertIsNotNone(p._choose, res)  # BLUE then HELP, OK: the menu is still open and still its own
            self.assertFalse([c for c in box.calls if c[0] in ("POST", "PATCH", "DELETE")], res)
            answer(p, menu_dlg, (OK, len(p._choose[1]) - 1))  # trash: asks for the preview
            self.assertIsNone(p._choose)

    def test_folders_a_stranger_keeps_the_pending_menu_and_does_nothing(self):
        for res in STRANGER:
            box, p = tf.make(locations=1)
            p.key("down")
            p.key("down")
            p.key("blue")
            menu_dlg = p.take_dialog()
            answer(p, stranger(), res)
            self.assertIsNotNone(p._choose, res)
            self.assertFalse([c for c in box.calls if c[0] in ("POST", "PATCH", "DELETE")], res)
            answer(p, menu_dlg, None)
            self.assertIsNone(p._choose)


if __name__ == "__main__":
    unittest.main()

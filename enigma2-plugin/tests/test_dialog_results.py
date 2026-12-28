# -*- coding: utf-8 -*-
# G2a (N-01): a dialog result only ever acts on the dialog and the pending operation that created it. The pages that hold their
# own pending question (the box wake and bouquet list, the Library's seen plan) ignore the result of any other dialog.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import dialog  # noqa: E402
from pages import boxes, mediathek  # noqa: E402
import test_d1 as d1  # noqa: E402


class Strangers(unittest.TestCase):
    def test_a_message_result_does_not_wake_a_box(self):
        box, p, _ = d1.make()
        box.box_wake = True
        p.start()
        p.key("down")
        p.key("ok")
        mine, other = p.take_dialog(), dialog.Dialog.message("Keys", ["x"])
        for res in ((dialog.OK, None), None):
            d1.answer(p, other, res)
        self.assertEqual(box.woken, [])
        d1.answer(p, mine, (dialog.OK, None))
        self.assertEqual(box.woken, ["old"])

    def test_a_late_bouquet_list_replaces_the_wake_question_and_the_old_one_wakes_nothing(self):  # W1-01
        OK, CANCEL = dialog.OK, dialog.CANCEL
        for old_first in (False, True):
            for res in ((OK, 0), (OK, None), None, (CANCEL, None)):
                box, p, _ = d1.make()
                box.box_wake = True
                p.start()
                p.key("ok")  # the online box
                box.hold = True
                p.key("blue")  # asks for the bouquets; the reply is held
                p.key("back")
                p.key("down")
                p.key("ok")  # the wake question of Cellar
                wake = p.take_dialog()
                self.assertEqual(wake.title, "Switch on this box?")
                box.flush()  # the late bouquet reply opens its list over the wake question
                lst = p.take_dialog()
                self.assertEqual(lst.title, "Bouquet")
                for d in ((wake, lst) if old_first else (lst, wake)):
                    if d is wake:
                        d1.answer(p, wake, res)  # the superseded question: never a wake
                        box.flush()
                        self.assertEqual(box.woken, [], (old_first, res))
                    else:
                        d1.answer(p, lst, res)
                        box.flush()
                        self.assertEqual(box.woken, [], (old_first, res))
                self.assertEqual(box.woken, [])

    def test_the_genuine_wake_confirmation_still_wakes_once_after_a_stranger_answered(self):
        box, p, _ = d1.make()
        box.box_wake = True
        p.start()
        p.key("down")
        p.key("ok")
        wake = p.take_dialog()
        d1.answer(p, dialog.Dialog.message("Keys", ["x"]), (dialog.OK, None))
        d1.answer(p, wake, (dialog.OK, None))
        d1.answer(p, wake, (dialog.OK, None))  # a second delivery acts on nothing
        self.assertEqual(box.woken, ["old"])

    def test_a_message_result_does_not_apply_the_seen_plan_of_the_library(self):
        p = mediathek.MediathekPage.__new__(mediathek.MediathekPage)
        seen = []

        class A(object):
            def dialog_done(self, result):
                seen.append(result)
        p.actions = A()
        mine, other = dialog.Dialog.plan("Mark as seen", ["x"]), dialog.Dialog.message("Keys", ["x"])
        p._pending, p._pending_dlg = ("seen", "tok", "films:1"), mine
        p.delivering = other
        p.dialog_done((dialog.OK, None))
        self.assertEqual(p._pending, ("seen", "tok", "films:1"))  # still waiting for its own preview; no request was made
        self.assertEqual(seen, [(dialog.OK, None)])  # handed on to the actions, which check whose result it is


if __name__ == "__main__":
    unittest.main()

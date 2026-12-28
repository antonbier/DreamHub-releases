# -*- coding: utf-8 -*-
# D1: the entries of the EPG's event menu and the recording list's menu: the
# sentences of `tv/hook`, signing in without ever asking for a PIN.
from __future__ import unicode_literals
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import hooks  # noqa: E402
import net  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import menu  # noqa: E402


def run(box, begin=1790001300, token=True):
    n = net.Net(get_page=box)
    if token:
        n.set_token("tok-secret")
    got = []
    hooks.ask(n, "1:0:1:2EE3", begin, u"Tatort \xe4", lambda t, ls: got.append((t, ls)), localtime=time.gmtime)
    box.flush()
    return n, got


class Lines(unittest.TestCase):
    def test_the_facts_in_the_order_of_the_codes_with_the_repeats_named(self):
        ls = hooks.lines({"codes": ["seen", "recorded", "planned", "repeat", "library"], "recorded": 2, "box": True,
                          "repeats": [{"service": "ORF", "start": 1790001300}]}, localtime=time.gmtime, now=1790001300)
        self.assertEqual(ls[0], "You marked it as seen")
        self.assertEqual(ls[1], "Also recorded: 2")
        self.assertEqual(ls[2], "A recording is planned")
        self.assertTrue(ls[3].startswith("On again: ORF  "))
        self.assertEqual(ls[4], "In your library")

    def test_no_fact_says_so_and_a_silent_box_says_the_facts_are_partial(self):
        self.assertEqual(hooks.lines({"codes": [], "box": True}), ["Nothing known about this title"])
        self.assertEqual(hooks.lines({"codes": ["library"], "box": False})[-1], "The receiver did not answer: the facts are incomplete")

    def test_every_line_is_a_native_string(self):
        for x in hooks.lines({"codes": ["repeat"], "repeats": [{"service": u"Das Erste \xe4", "start": 1}], "box": True}):
            self.assertIsInstance(x, str)


class Ask(unittest.TestCase):
    def setUp(self):
        menu.forget()

    def test_a_signed_in_net_asks_the_hook_with_ref_begin_and_title(self):
        box = Box()
        n, got = run(box)
        self.assertEqual(len(got), 1)
        self.assertIn("Tatort", got[0][0])
        self.assertIn("You marked it as seen", got[0][1])
        call = [c for c in box.calls if c[1] == "/api/v1/tv/hook"][0]
        self.assertIn("ref=1%3A0%3A1%3A2EE3", call[2])
        self.assertIn("begin=1790001300", call[2])

    def test_a_recording_has_no_begin(self):
        box = Box()
        run(box, begin=None)
        self.assertNotIn("begin=", [c for c in box.calls if c[1] == "/api/v1/tv/hook"][0][2])

    def test_without_a_token_it_signs_in_without_a_pin(self):
        box = Box()
        n, got = run(box, token=False)
        self.assertTrue(n.has_token())
        self.assertIn("You marked it as seen", got[0][1])

    def test_a_pin_is_never_asked_here(self):
        box = Box()
        box.pin = True
        n, got = run(box, token=False)
        self.assertEqual(got[0][1], ["Open DreamHub TV once and enter the PIN"])
        self.assertFalse([c for c in box.calls if c[1] == "/api/v1/tv/hook"])

    def test_the_remembered_token_of_the_menu_is_used(self):
        box = Box()
        box.pin = True
        menu._REMEMBERED.update(token="tok-secret", until=time.time() + 100)
        n, got = run(box, token=False)
        self.assertIn("You marked it as seen", got[0][1])
        self.assertFalse([c for c in box.calls if c[1] == "/api/v1/tv/session"])

    def test_a_silent_backend_is_a_line_not_an_exception(self):
        box = Box()
        box.offline = True
        n, got = run(box)
        self.assertEqual(got[0][1], ["DreamHub is not answering"])


if __name__ == "__main__":
    unittest.main()

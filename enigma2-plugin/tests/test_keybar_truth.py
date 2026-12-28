# -*- coding: utf-8 -*-
# The key bar must not promise a key the page does not bind: every colour label and the OK / EXIT hint of a page has the
# key in that page's action list (keys.PAGES). Owner's finding 2026-12-10: the shown keys did not always match the function.
from __future__ import unicode_literals
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import compat  # noqa: E402,F401  (types.SimpleNamespace on Python 2)
sys.path.insert(0, os.path.join(HERE, "..", "src"))
import keys  # noqa: E402
from blocks import common  # noqa: E402

HINT_KEYS = {"OK": "ok", "EXIT": "back", "BLUE": "blue", "RED": "red", "GREEN": "green", "YELLOW": "yellow"}


class KeyBar(unittest.TestCase):
    def test_every_colour_label_has_its_key_on_the_page(self):
        bad = []
        for page, labels in common.COLOUR_LABELS.items():
            if page not in keys.PAGES:
                continue
            for colour, text in labels.items():
                if text and colour not in keys.PAGES[page]:
                    bad.append((page, colour, text))
        self.assertEqual(bad, [])

    def test_every_key_named_in_a_hint_is_on_the_page(self):
        bad = []
        for page, hint in common.KEY_HINTS.items():
            base = page.split("-")[0]
            if base not in keys.PAGES:
                continue
            for word in re.findall(r"[A-Z]{2,}", hint):
                action = HINT_KEYS.get(word)
                if action and action not in keys.PAGES[base]:
                    bad.append((page, word))
        self.assertEqual(bad, [])


class HintWidth(unittest.TestCase):
    """The OK / EXIT hint is the one text of the bar that must never be cut off, also in the large-text layout and with German or
    Italian words (a retest of rc111 saw the end of EXIT cut on the home page and the settings)."""

    def setUp(self):
        from blocks import layout
        self.layout = layout

    def tearDown(self):
        self.layout.LARGE["on"] = False

    def catalogue(self, loc):
        import io
        with io.open(os.path.join(HERE, "..", "src", "locale", loc, "LC_MESSAGES", "DreamHub.po"), encoding="utf-8") as f:
            return dict(re.findall(r'msgid "((?:[^"\\]|\\.)*)"\nmsgstr "((?:[^"\\]|\\.)*)"', f.read()))

    def hints(self):
        return set(common.KEY_HINTS.values()) | {"OK Choose | EXIT Back", "OK Mark | BLUE Actions | EXIT Done", "OK Details | EXIT Back"}

    def test_the_hint_has_room_beside_the_fourth_label_and_inside_the_margin(self):
        L = self.layout
        self.assertGreaterEqual(L.KEYHINT_X, L.KEYLBL_X3 + L.KEYLBL_BLUE_W)
        self.assertEqual(L.KEYHINT_X + L.KEYHINT_W, L.W - L.KEYSQ_X0)
        self.assertGreaterEqual(L.KEYHINT_W, 600)

    def test_every_hint_in_every_language_is_shown_whole_in_both_layouts(self):
        for loc in ("en", "de", "it"):
            cat = {} if loc == "en" else self.catalogue(loc)
            for large in (False, True):
                self.layout.LARGE["on"] = large
                for h in sorted(self.hints()):
                    text = cat.get(h) or h
                    size = common.hint_font(text)
                    self.assertGreaterEqual(size, 26, (loc, large, text))  # readable
                    self.assertLessEqual(common.text_width(text, size), self.layout.KEYHINT_W, (loc, large, text))

    def test_a_hint_that_fits_keeps_the_size_of_the_skin_token(self):
        self.assertEqual(common.hint_font("OK Open | EXIT Back"), self.layout.KEYHINT_FONT)
        self.layout.LARGE["on"] = True
        self.assertEqual(common.hint_font("OK Open | EXIT Back"), self.layout.tokens()["KEYHINT_FONT"])
        self.assertGreater(self.layout.tokens()["KEYHINT_FONT"], self.layout.KEYHINT_FONT)

    def test_a_long_hint_gets_a_smaller_font_set_on_the_widget_never_a_cut_one(self):
        import types
        calls = []
        fake = compat.ModuleType("enigma")
        fake.gFont = lambda name, size: (name, size)
        saved = sys.modules.get("enigma")
        sys.modules["enigma"] = fake
        try:
            widget = types.SimpleNamespace(instance=types.SimpleNamespace(setFont=calls.append))
            screen = {"key_hint": widget}
            long_hint = u"OK Markieren | BLAU Aktionen | EXIT Fertig"
            self.layout.LARGE["on"] = True
            common.fit_hint(screen, long_hint)
            self.assertEqual(calls[-1][0], "Regular")
            self.assertLess(calls[-1][1], self.layout.tokens()["KEYHINT_FONT"])
            self.assertLessEqual(common.text_width(long_hint, calls[-1][1]), self.layout.KEYHINT_W)
        finally:
            if saved is None:
                del sys.modules["enigma"]
            else:
                sys.modules["enigma"] = saved

    def test_no_widget_no_error(self):
        common.fit_hint({"key_hint": object()}, "OK Open | EXIT Back")  # a double without an instance keeps the XML's size


if __name__ == "__main__":
    unittest.main()

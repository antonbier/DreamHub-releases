# -*- coding: utf-8 -*-
# keys.py: the key map (docs/PLAN_TV.md, "Keys") and the HELP text built from it.
from __future__ import unicode_literals
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
import keys  # noqa: E402


class Map(unittest.TestCase):
    def test_every_key_maps_to_one_action_and_back(self):
        names = [v[0] for v in keys.KEYS.values()]
        self.assertEqual(len(names), len(set(names)), "a key name is used by two actions")
        for action in keys.KEYS:
            self.assertEqual(keys.KEYS[action][0], keys.key_of(action))

    def test_no_action_has_two_keys_on_a_page(self):
        for page, acts in keys.PAGES.items():
            self.assertEqual(len(acts), len(set(acts)), page)
            m = keys.action_map(page)
            self.assertEqual(sorted(m.values()), sorted(acts), page)  # as many keys as actions
            self.assertEqual(len(m), len(acts), page)

    def test_every_action_of_a_page_exists(self):
        for page, acts in keys.PAGES.items():
            for a in acts:
                self.assertIn(a, keys.KEYS, "%s: %s" % (page, a))

    def test_the_plan_table(self):
        k = keys.KEYS
        self.assertEqual(k["red"][0], "red")
        self.assertEqual(k["green"][0], "green")
        self.assertEqual(k["yellow"][0], "yellow")
        self.assertEqual(k["blue"][0], "blue")
        self.assertEqual(k["help"][1], "HELP")
        self.assertEqual(k["back"][1], "EXIT")
        self.assertEqual(k["prevSeason"][1], "PREVIOUS")
        self.assertEqual(k["chNext"][1], "CH+")

    def test_the_grid_has_the_colour_keys_and_the_series_page_the_seasons(self):
        for a in ("red", "green", "yellow", "blue", "prevPage", "nextPage", "menu", "info", "help", "back"):
            self.assertIn(a, keys.PAGES["grid"])
        self.assertIn("prevSeason", keys.PAGES["series"])
        self.assertNotIn("prevSeason", keys.PAGES["grid"])

    def test_in_a_dialog_red_cancels_and_green_is_ok(self):
        lines = dict(keys.help_lines("dialog"))
        self.assertEqual(lines["RED"], "Cancel")
        self.assertEqual(lines["GREEN"], "OK")


class Help(unittest.TestCase):
    def labels(self, page):
        return [l for l, _ in keys.help_lines(page)]

    def test_lists_exactly_the_keys_of_the_page(self):
        for page, acts in keys.PAGES.items():
            expected = []
            digits = False
            moves = all(m in acts for m in ("up", "down", "left", "right")) and page not in keys.SPLIT_ARROWS
            for a in acts:
                if a.startswith("digit"):
                    if not digits:
                        expected.append("0-9" if page == "dialog" else "1-9")  # the PIN pad has ten, the header row's pages nine
                        digits = True
                elif a in ("up", "down", "left", "right") and moves:
                    if "ARROWS" not in expected:  # the four arrows are one line
                        expected.append("ARROWS")
                elif a in ("chPrev", "chNext") and ("REW" if a == "chPrev" else "FF") in expected:  # CH-/CH+ share the line of REW/FF
                    expected[expected.index("REW" if a == "chPrev" else "FF")] += " " + keys.KEYS[a][1]
                else:
                    expected.append(keys.KEYS[a][1])
            if page in keys.HEADER_PAGES and "ARROWS" in expected:  # the header row is explained after the arrows
                expected.insert(expected.index("ARROWS") + 1, "UP")
            flat = [w for l in self.labels(page) for w in l.split()]  # keys that do the same share a line ("OK GREEN"): compare the keys
            self.assertEqual(sorted(flat), sorted(w for l in expected for w in l.split()), page)

    def test_two_keys_with_the_same_meaning_share_one_line(self):
        lines = dict(keys.help_lines("tonight"))
        self.assertEqual(lines["OK GREEN"], "Plan a recording")
        self.assertEqual(sum(1 for t in lines.values() if t == "Plan a recording"), 1)

    def test_the_colour_names_go_through_the_translation(self):
        labels = [l for l, _ in keys.help_lines("grid", lambda s: s.lower())]
        self.assertIn("green", labels)
        self.assertNotIn("GREEN", labels)

    def test_a_page_without_digits_does_not_print_them(self):
        self.assertNotIn("0-9", self.labels("detail"))
        self.assertIn("0-9", self.labels("dialog"))  # the PIN pad; the Mediathek switches tabs on its tab row

    def test_goes_through_the_translation(self):
        lines = keys.help_lines("detail", lambda s: "<" + s + ">")
        self.assertTrue(all(t.startswith("<") for _, t in lines))

    def test_text_has_one_line_per_key(self):
        for page in keys.PAGES:
            self.assertEqual(len(keys.help_text(page).split("\n")), len(keys.help_lines(page)))


if __name__ == "__main__":
    unittest.main()

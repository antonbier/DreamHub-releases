# -*- coding: utf-8 -*-
# D8 of docs/PLAN_TV_LIBRARY_FOLDERS.md (box walk rc126, second run): the title on a placeholder tile wraps at word boundaries,
# never mid-word across two lines, and never has more lines than the tile has; the last line ends with an ellipsis when cut.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import grid  # noqa: E402

BOX = "365. Ein Silvester-Geschenk fuer Juri und Fidi bei MACH MiT! Baumhaus Mehr auf kikaninchen.de (2024)"


class WrapText(unittest.TestCase):
    def test_the_box_title_does_not_split_a_word(self):
        lines = grid.wrap_text(BOX, 17, 5)
        self.assertTrue(lines)
        self.assertTrue(all(len(x) <= 17 for x in lines), lines)
        text = "\n".join(lines)
        self.assertNotIn("Gesche\nnk", text)
        self.assertLessEqual(len(lines), 5)

    def test_the_hyphen_split_keeps_both_parts(self):
        # CPython 2.7 ignores a zero-width re.split: the box title lost "Geschenk" there (Codex's check of D8)
        text = "\n".join(grid.wrap_text(BOX, 17, 6))
        self.assertIn("Silvester-", text)
        self.assertIn("Geschenk", text)
        self.assertEqual(grid._pieces("Silvester-Geschenk x-y"), [("Silvester-", True), ("Geschenk", False), ("x-", True), ("y", False)])

    def test_a_cut_title_ends_with_an_ellipsis_on_the_last_line(self):
        lines = grid.wrap_text(BOX, 17, 3)
        self.assertEqual(len(lines), 3)
        self.assertTrue(lines[-1].endswith("…"))
        self.assertLessEqual(len(lines[-1]), 17)

    def test_a_short_title_is_untouched(self):
        self.assertEqual(grid.wrap_text("Tatort (2024)", 17, 5), ["Tatort (2024)"])

    def test_a_word_longer_than_a_line_is_cut_with_an_ellipsis(self):
        lines = grid.wrap_text("Donaudampfschifffahrtsgesellschaft Kapitaen", 17, 5)
        self.assertEqual(lines[0], "Donaudampfschiff…")
        self.assertEqual(lines[1], "Kapitaen")

    def test_umlauts_count_as_one_character(self):
        lines = grid.wrap_text("Übergrößenträger Käsekuchen Müller", 17, 5)
        self.assertEqual(lines, ["Übergrößenträger", "Käsekuchen Müller"])

    def test_the_placeholder_uses_it(self):
        g = grid.Grid()
        ph = g.placeholder({"t": "365. Ein Silvester-Geschenk fuer Juri und Fidi bei MACH MiT! Baumhaus Mehr auf kikaninchen.de", "y": 2024})
        self.assertNotIn("Gesche\nnk", ph)
        self.assertTrue(all(len(x) <= 17 for x in ph.split("\n")[1:]), ph)


if __name__ == "__main__":
    unittest.main()

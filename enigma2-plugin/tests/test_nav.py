# -*- coding: utf-8 -*-
# The header row of the pages: the pages the overview learned from `tv/pages`, each with the digit that jumps to it.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))

from pages import navigation  # noqa: E402

PAGES = [{"id": "home"}, {"id": "tonight"}, {"id": "mediathek"}, {"id": "boxes"}]


class Navigation(unittest.TestCase):
    def setUp(self):
        navigation.set_pages(PAGES)

    def tearDown(self):
        navigation.set_pages([])

    def test_tonight_is_not_in_the_row(self):
        self.assertEqual([d["id"] for d in navigation.pages()], ["home", "mediathek", "boxes"])

    def test_the_pills_name_every_page_with_its_digit_and_the_current_one(self):
        self.assertEqual(navigation.pills("mediathek", lambda d: d["id"].upper()), ([(u"1 HOME",), (u"2 MEDIATHEK",), (u"3 BOXES",)], 1))

    def test_an_unknown_page_or_a_single_page_has_no_row(self):
        self.assertEqual(navigation.pills("music", lambda d: d["id"]), ([], 0))
        navigation.set_pages([{"id": "home"}])
        self.assertEqual(navigation.pills("home", lambda d: d["id"]), ([], 0))


if __name__ == "__main__":
    unittest.main()

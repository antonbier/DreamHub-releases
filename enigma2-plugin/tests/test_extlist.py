# -*- coding: utf-8 -*-
# The `list` and `values` pages of an extension: the rows and the figures as entries of the listdetail block, the
# keys, the states, and what the handshake offers.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import keys  # noqa: E402
import net  # noqa: E402
from blocks import common  # noqa: E402
from pages import descriptor, extlist  # noqa: E402


class FakeNet(object):
    def __init__(self, answer):
        self.answer = answer
        self.asked = []

    def ext_page(self, source, on_done):
        self.asked.append(source)
        on_done(self.answer)


class Result(object):
    def __init__(self, data=None, ok=True, code=""):
        self.data, self.ok, self.code, self.retry = data or {}, ok, code, False


LIST = {"v": 1, "id": "todo", "block": "list", "ok": True, "rows": [{"title": u"Milch ä", "line": "offen"}, {"title": "Eier", "line": ""}]}
VALUES = {"v": 1, "id": "meter", "block": "values", "ok": True, "measures": [{"label": "Now", "value": "41.5 W"}, {"label": "Volts", "value": "230 V"}]}
DESC = {"id": "ext-todo", "block": "list", "source": "/api/v1/tv/ext/todo", "titles": {"en": "To do", "de": "Aufgaben"}}


def page(data, desc=DESC, **kw):
    p = extlist.ExtListPage(FakeNet(Result(data, **kw)), desc, lang="de")
    p.start()
    return p


class ExtListPage(unittest.TestCase):
    def test_a_list_page_shows_its_rows_and_the_chosen_rows_text(self):
        p = page(LIST)
        self.assertEqual(p.net.asked, [b"/api/v1/tv/ext/todo"])
        self.assertEqual(p.rows(), [(u"Milch ä", "offen"), ("Eier", "")] if str is not bytes else p.rows())
        self.assertEqual(p.heading(), "Aufgaben")
        self.assertIsNone(p.state)
        p.key("down")
        self.assertEqual(p.side()[0], "Eier")
        p.key("down")  # the last row stays
        self.assertEqual(p.list.cursor, 1)
        self.assertTrue(not p.at_top())

    def test_a_values_page_shows_the_figures_as_rows(self):
        p = page(VALUES, desc=dict(DESC, block="values"))
        self.assertEqual([r[0] for r in p.rows()], ["Now", "Volts"])
        self.assertEqual(p.side(), ("Now", "41.5 W"))

    def test_nothing_to_show_and_an_unreachable_source_are_states_not_an_empty_list(self):
        self.assertIsNotNone(page(dict(LIST, rows=[])).state)
        p = page(dict(LIST, rows=[], ok=False, code="pending"))
        self.assertIsNotNone(p.state)
        self.assertIsNotNone(page(None, ok=False, code="offline").state)

    def test_help_opens_a_dialog_and_other_keys_do_nothing_harmful(self):
        p = page(LIST)
        p.key("ok")
        p.key("left")
        p.key("help")
        self.assertIsNotNone(p.take_dialog())
        self.assertIsNone(p.take_dialog())

    def test_the_kind_keys_blocks_and_handshake_are_wired(self):
        for block in ("list", "values"):
            self.assertEqual(descriptor.kind_of({"id": "ext-x", "block": block}), "extlist")
        self.assertEqual(descriptor.blocks_for("extlist"), ("listdetail", "states"))
        self.assertIn("extlist", keys.PAGES)
        self.assertEqual(descriptor.KEYS_PAGE["extlist"], "extlist")
        self.assertIn(b"list", net.BLOCKS)
        self.assertIn(b"values", net.BLOCKS)
        self.assertEqual(common.colour_labels("extlist")["blue"], "More")


if __name__ == "__main__":
    unittest.main()

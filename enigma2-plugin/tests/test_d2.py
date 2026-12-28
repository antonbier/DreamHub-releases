# -*- coding: utf-8 -*-
# D2 of docs/PLAN_TV_LIBRARY_FOLDERS.md (box walk rc126): a day written with its month name follows the language's own form
# ("18. Dezember 2026" in German), taken from the catalogue and not from a pattern in the code.
from __future__ import unicode_literals
import calendar
import io
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from pages import photos  # noqa: E402
import facts  # noqa: E402
from test_n11 import make  # noqa: E402

LOCALE = os.path.join(HERE, "..", "src", "locale")


def catalogue(lang):
    """msgid -> msgstr of a .po file (single line entries, as the plugin's catalogues are)."""
    out, cur = {}, None
    with io.open(os.path.join(LOCALE, lang, "LC_MESSAGES", "DreamHub.po"), encoding="utf-8") as f:
        for line in f:
            m = re.match(r'(msgid|msgstr) "(.*)"$', line.rstrip("\n"))
            if m and m.group(1) == "msgid":
                cur = m.group(2)
            elif m and cur is not None:
                out[cur] = m.group(2)
    return lambda s: out.get(s) or s


TS = calendar.timegm((2026, 12, 18, 12, 0, 0))


def day_title(lang):
    box, p, log, clock = make("timeline", translate=catalogue(lang))
    p.photos = [{"id": "a", "taken": TS}]
    return p._day_entries()[0].title


class DayTitles(unittest.TestCase):
    def test_german_puts_the_period_after_the_day(self):
        self.assertEqual(day_title("de"), "18. Dezember 2026")

    def test_english_and_italian_use_their_own_form(self):
        self.assertEqual(day_title("en"), "December 18, 2026")
        self.assertEqual(day_title("it"), "18 dicembre 2026")

    def test_a_language_without_a_catalogue_entry_gets_the_plain_order(self):
        self.assertEqual(facts.long_date(18, 12, 2026, lambda s: s), "18 December 2026")

    def test_no_date_stays(self):
        box, p, log, clock = make("timeline", translate=catalogue("de"))
        p.photos = [{"id": "a", "taken": 0}]
        e = p._day_entries()[0]
        self.assertEqual(e.title, "Ohne Datum")


if __name__ == "__main__":
    unittest.main()

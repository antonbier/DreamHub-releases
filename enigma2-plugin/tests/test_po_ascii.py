# -*- coding: utf-8 -*-
# F-061: on Python 2 (the box) gettext finds a message only when its msgid is ASCII (or looked up as unicode): a byte string
# with a middle dot never matched, so the German key strips stayed English. The key hints must be ASCII msgids with a translation.
from __future__ import unicode_literals
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
from blocks import common  # noqa: E402

LOCALE = os.path.join(HERE, "..", "src", "locale")


def catalogue(lang):
    s = open(os.path.join(LOCALE, lang, "LC_MESSAGES", "DreamHub.po"), "rb").read().decode("utf-8")
    return dict(re.findall(r'^msgid "(.*)"\nmsgstr "(.*)"$', s, re.M))


class KeyHints(unittest.TestCase):
    def test_the_key_hints_are_ascii_so_python_2_finds_their_translation(self):
        for page, hint in common.KEY_HINTS.items():
            if hint:
                hint.encode("ascii")  # raises for a middle dot

    def test_every_key_hint_is_translated_in_german_and_italian(self):
        for lang in ("de", "it"):
            cat = catalogue(lang)
            for hint in common.KEY_HINTS.values():
                if hint:
                    self.assertTrue(cat.get(hint), "%s: %r" % (lang, hint))


if __name__ == "__main__":
    unittest.main()


class EmptyText(unittest.TestCase):
    def test_an_empty_text_stays_empty_instead_of_the_catalogue_header(self):
        import texts

        def gettext_like(s):
            return "Project-Id-Version: DreamHub 0.1.0" if s == "" else s
        self.assertEqual(texts.text("", gettext_like), "")
        self.assertEqual(texts.text(u"", gettext_like), u"")
        self.assertEqual(texts.text("Close", gettext_like), "Close")

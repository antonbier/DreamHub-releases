# -*- coding: utf-8 -*-
# U3: one source of sizes. A skin fragment (blocks/*.xml) keeps no number of its own: every position, size, margin, font size,
# corner radius, list template position / size / font / colour and every hex colour is `$NAME` from blocks/layout.py.
from __future__ import unicode_literals
import glob
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
sys.path.insert(0, SRC)
from blocks import layout  # noqa: E402

LOOSE = [
    (re.compile(r'\b(?:position|size|margin)="(?:[^",]*,)*[1-9]\d*(?:,[^",]*)*"'), "position/size/margin"),
    (re.compile(r'\bfont="\w+;\d+"'), "font size"),
    (re.compile(r'cornerRadius="\d'), "corner radius"),
    (re.compile(r'(?:backgroundColor|foregroundColor)="#[0-9a-fA-F]'), "hex colour"),
    (re.compile(r'\b(?:pos|size)=\([^)]*\b[1-9]\d*\b[^)]*\)'), "template pos/size"),
    (re.compile(r'\b(?:color|backcolor|color_sel|backcolor_sel)=0x[0-9a-fA-F]'), "template colour"),
    (re.compile(r'gFont\("\w+",\s*\d'), "template font size"),
    (re.compile(r'"item(?:Width|Height)":\s*\d'), "template item size"),
]


def body_lines(path):
    text = open(path, "rb").read().decode("utf-8")
    text = re.sub(r"<!--.*?-->", "", text, flags=re.S)
    return text.split("\n")


def fragments():
    return sorted(glob.glob(os.path.join(SRC, "blocks", "*.xml")))


class OneSourceOfSizes(unittest.TestCase):
    def test_no_loose_number_in_a_fragment(self):
        found = []
        for path in fragments():
            for n, line in enumerate(body_lines(path), 1):
                for rx, what in LOOSE:
                    m = rx.search(line)
                    if m:
                        found.append("%s: %s: %s" % (os.path.basename(path), what, line.strip()[:90]))
        self.assertEqual(found, [], "loose numbers in fragments (put them into blocks/layout.py as $NAME):\n" + "\n".join(found))

    def test_every_token_used_exists(self):
        tokens = layout.tokens()
        missing = []
        for path in fragments():
            for name in re.findall(r"\$([A-Z][A-Z0-9_]*)\b", open(path, "rb").read().decode("utf-8")):
                if name not in tokens and name != "PLUGIN_DIR":  # the one token paint() fills from the file system
                    missing.append("%s: $%s" % (os.path.basename(path), name))
        self.assertEqual(missing, [])

    def test_the_checker_sees_a_loose_number(self):
        line = '<widget name="x" position="$A,12" size="$W,$H" font="Bold;$F"/>'
        self.assertTrue(LOOSE[0][0].search(line))




class LargeTextTest(unittest.TestCase):
    def tearDown(self):
        layout.LARGE["on"] = False

    def test_large_text_scales_the_small_fonts_only(self):
        layout.LARGE["on"] = False
        plain = layout.tokens()
        layout.LARGE["on"] = True
        big = layout.tokens()
        self.assertGreater(big["SMALL_FONT"], plain["SMALL_FONT"])  # 26 -> 31
        self.assertEqual(big["TITLE_FONT"], plain["TITLE_FONT"])  # a title already reads from the sofa
        self.assertEqual(big["BAR_H"], plain["BAR_H"])  # no size or position changes
        self.assertEqual(plain["SMALL_FONT"], 26)


if __name__ == "__main__":
    unittest.main()

# -*- coding: utf-8 -*-
# U1: the checker of dev/preview.py (Python 3 only, a development tool; the plugin itself is Python 2.7).
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "dev"))
if sys.version_info[0] == 2:
    pv = None  # dev/preview.py is a Python 3 tool (html.escape, ...); on the box's Python it is skipped on purpose
else:
    import preview as pv  # noqa: E402

SKIN = '<screen name="t" position="0,0" size="2560,1440">%s</screen>'


def boxes(inner):
    return pv.boxes_of(SKIN % inner)


def label(name, pos, size, font="Regular;32", extra=""):
    return '<widget name="%s" position="%s" size="%s" font="%s" %s/>' % (name, pos, size, font, extra)


@unittest.skipIf(pv is None, "dev/preview.py is a Python 3 development tool")
class Colours(unittest.TestCase):
    def test_alpha_is_inverted(self):
        self.assertEqual(pv.css_colour("#ff112233"), "rgba(17,34,51,0.000)")  # ff = fully transparent
        self.assertEqual(pv.css_colour("#00112233"), "rgba(17,34,51,1.000)")  # 00 = opaque
        self.assertEqual(pv.css_colour("#112233"), "#112233")


@unittest.skipIf(pv is None, "dev/preview.py is a Python 3 development tool")
class Checker(unittest.TestCase):
    def kinds(self, inner, bar=False):
        return [f.check for f in pv.check(boxes(inner), bar)]

    def test_clean(self):
        self.assertEqual(self.kinds(label("a", "100,300", "800,60") + label("b", "100,400", "800,60")), [])

    def test_overlap(self):
        pv.TEXT["a"] = pv.TEXT["b"] = u"long enough to reach the other text"
        try:
            self.assertIn("overlap", self.kinds(label("a", "100,300", "800,60") + label("b", "300,310", "800,60")))
        finally:
            del pv.TEXT["a"], pv.TEXT["b"]

    def test_overlap_uses_the_text_not_the_box(self):  # a short text in a tall box does not cover the next widget
        self.assertEqual(self.kinds(label("a", "100,300", "800,600") + label("b", "100,700", "800,60")), [])

    def test_filler_without_text_is_not_an_overlap(self):
        self.assertEqual(self.kinds('<widget name="box" position="90,290" size="900,100" backgroundColor="#161b21" cornerRadius="20"/>' + label("a", "100,300", "800,60")), [])

    def test_outside(self):
        self.assertIn("outside", self.kinds(label("a", "2400,300", "400,60")))
        self.assertIn("outside", self.kinds(label("a", "100,1400", "400,60")))

    def test_text_too_long(self):
        wide = pv.TEXT.setdefault("zz", u"x" * 200)
        self.assertEqual(wide, u"x" * 200)
        self.assertIn("text-too-long", self.kinds(label("zz", "100,300", "400,40")))
        del pv.TEXT["zz"]

    def test_text_that_wraps_into_a_tall_box_fits(self):
        pv.TEXT["zz"] = u"word " * 12
        try:
            self.assertEqual(self.kinds(label("zz", "100,300", "400,400")), [])
        finally:
            del pv.TEXT["zz"]

    def test_under_the_bar(self):
        self.assertIn("under-the-bar", self.kinds(label("a", "100,40", "800,60"), bar=True))
        self.assertEqual(self.kinds(label("a", "100,40", "800,60")), [])  # a screen without a bar may
        self.assertEqual(self.kinds(label("pill0", "100,40", "200,60"), bar=True), [])

    def test_allowed_pair(self):
        pv.TEXT["a"] = pv.TEXT["b"] = u"long enough to reach the other text"
        try:
            b = boxes(label("a", "100,300", "800,60") + label("b", "300,310", "800,60"))
            self.assertEqual(pv.check(b, False, [("a", "b")]), [])
        finally:
            del pv.TEXT["a"], pv.TEXT["b"]


@unittest.skipIf(pv is None, "dev/preview.py is a Python 3 development tool")
class Lists(unittest.TestCase):
    LIST = ('<widget source="apps" render="Listbox" position="100,200" size="1200,400" scrollbarMode="showNever" transparent="1">'
            '<convert type="TemplatedMultiContent">{"template": [MultiContentEntryText(pos=(0, 0), size=(1200, 90), font=0, flags=RT_HALIGN_LEFT|RT_VALIGN_CENTER, text=0),\n'
            'MultiContentEntryText(pos=(10, 50), size=(1100, 40), font=1, flags=RT_HALIGN_LEFT, text=1)], '
            '"fonts": [gFont("Bold", 40), gFont("Regular", 28)], "itemHeight": 100}</convert></widget>')

    def test_template_entries_and_rows(self):
        (b,) = boxes(self.LIST)
        self.assertEqual(len(b.listbox[1]), 8)  # 4 rows of 100 px, two entries each
        self.assertEqual(b.listbox[1][0][5], u"Calendar")
        self.assertEqual(pv.check([b], False), [])

    def test_a_cell_that_leaves_its_list(self):
        (b,) = boxes(self.LIST.replace('size="1200,400"', 'size="1000,400"'))
        self.assertIn("outside", [f.check for f in pv.check([b], False)])


@unittest.skipIf(pv is None, "dev/preview.py is a Python 3 development tool")
class WholePages(unittest.TestCase):
    def test_every_page_and_scene_composes_and_draws(self):
        for kind in pv.descriptor.BLOCKS:
            for scene, _ in pv.scenes_of(kind):
                html_text, bs, _bar = pv.render_page(kind, scene)
                self.assertIn("<div", html_text)
                self.assertTrue(bs)

    def test_known_good_pages_have_no_finding(self):
        for kind in ("menu", "apps", "switch"):
            _h, bs, bar = pv.render_page(kind)
            self.assertEqual([str(f) for f in pv.check(bs, bar)], [], kind)


if __name__ == "__main__":
    unittest.main()


@unittest.skipIf(pv is None, "dev/preview.py is a Python 3 development tool")
class WidgetBudget(unittest.TestCase):
    """Every widget costs about 9 ms when a screen opens (ARCHITECTURE.md, T3): the Mediathek's own skin has no filter panel
    in it, and no screen but the known one goes over the budget."""

    def test_the_mediathek_skin_is_small_and_the_panel_is_a_screen_of_its_own(self):
        import re
        mediathek = len(re.findall(r"<widget\b", pv.skin_for("mediathek")[0]))
        panel = len(re.findall(r"<widget\b", pv.skin_for("filterpanel")[0]))
        self.assertLess(mediathek, 80)
        self.assertGreater(panel, 60)  # the widgets that used to be in the Mediathek's skin

    def test_no_screen_goes_over_the_budget_but_the_known_one(self):
        import re
        for kind in pv.descriptor.BLOCKS:
            n = len(re.findall(r"<widget\b", pv.skin_for(kind)[0]))
            self.assertLessEqual(n, max(pv.WIDGET_BUDGET, pv.BUDGET_KNOWN.get(kind, 0)), kind)

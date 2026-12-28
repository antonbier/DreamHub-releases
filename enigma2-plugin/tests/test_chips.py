# -*- coding: utf-8 -*-
# U2: the pool of rounded labels (blocks/chips.py) with fake widgets: states, ring, window, the written skin fragment.
from __future__ import unicode_literals
from __future__ import print_function

import os
import sys
import unittest
import xml.etree.ElementTree as ET

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
from blocks import chips, common, layout  # noqa: E402


class Inst(object):
    def __init__(self):
        self.bg = self.fg = self.pos = self.size = None

    def setBackgroundColor(self, c):
        self.bg = c

    def setForegroundColor(self, c):
        self.fg = c

    def move(self, p):
        self.pos = p

    def resize(self, s):
        self.size = s


class W(object):
    def __init__(self):
        self.text, self.shown, self.instance = "", True, Inst()

    def setText(self, t):
        self.text = t

    def show(self):
        self.shown = True

    def hide(self):
        self.shown = False


class Ops(object):
    color = staticmethod(lambda css: css)
    point = staticmethod(lambda x, y: (x, y))
    size = staticmethod(lambda w, h: (w, h))
    text = staticmethod(lambda t: t)


def pool(spec):
    ws = dict((n, W()) for n in spec.widgets())
    return chips.Chips(spec, ws.__getitem__, Ops), ws


class Geometry(unittest.TestCase):
    def test_a_row_a_column_and_a_grid_are_placed_from_the_spec(self):
        row = chips.Spec("r", 3, 100, 50, 200, 80, gap=10)
        self.assertEqual([row.cell(i) for i in range(3)], [(100, 50), (310, 50), (520, 50)])
        self.assertEqual(row.extent(), (620, 80))
        col = chips.vertical(chips.Spec("c", 3, 100, 50, 200, 80, gap=10))
        self.assertEqual([col.cell(i) for i in range(3)], [(100, 50), (100, 140), (100, 230)])
        grid = chips.Spec("g", 5, 0, 0, 100, 50, gap=10, columns=2)
        self.assertEqual([grid.cell(i) for i in range(5)], [(0, 0), (110, 0), (0, 60), (110, 60), (0, 120)])
        self.assertEqual(grid.extent(), (210, 170))

    def test_the_widget_names_follow_the_lines(self):
        self.assertEqual(chips.Spec("a", 2, 0, 0, 10, 10).widgets(), ("a_ring", "a_b0", "a_c0", "a_l0", "a_t0", "a_b1", "a_c1", "a_l1", "a_t1"))
        self.assertEqual(chips.Spec("a", 1, 0, 0, 10, 10, lines=2).widgets(), ("a_ring", "a_b0", "a_c0", "a_l0", "a_t0", "a_s0"))


class Drawing(unittest.TestCase):
    def test_normal_current_and_cursor_have_their_own_colours_and_the_cursor_the_ring(self):
        spec = chips.Spec("a", 3, 100, 50, 200, 80, gap=10, style="pill")
        p, w = pool(spec)
        c = spec.colours()
        p.draw([(u"One",), (u"Two",), (u"Three",)], current=1, cursor=2)
        # the colour is a box of its own (a rounded widget keeps the skin's colour)
        self.assertEqual([w["a_c%d" % i].shown for i in range(3)], [False, True, False])
        self.assertEqual([w["a_l%d" % i].shown for i in range(3)], [False, False, True])
        self.assertEqual([w["a_b%d" % i].shown for i in range(3)], [True, False, False])  # one box per slot
        self.assertEqual([w["a_t%d" % i].instance.fg for i in range(3)], [c["fg_normal"], c["fg_current"], c["fg_cursor"]])
        self.assertEqual([w["a_t%d" % i].text for i in range(3)], [u"One", u"Two", u"Three"])
        r = spec.ring
        self.assertTrue(w["a_ring"].shown)
        self.assertEqual((w["a_ring"].instance.pos, w["a_ring"].instance.size), ((520 - r, 50 - r), (200 + 2 * r, 80 + 2 * r)))

    def test_no_cursor_hides_the_ring_and_a_cursor_on_the_current_one_keeps_the_ring(self):
        spec = chips.Spec("a", 2, 0, 0, 100, 40)
        p, w = pool(spec)
        p.draw([(u"A",), (u"B",)], current=0)
        self.assertFalse(w["a_ring"].shown)
        p.draw([(u"A",), (u"B",)], current=0, cursor=0)
        self.assertTrue(w["a_ring"].shown)
        self.assertTrue(w["a_c0"].shown and not w["a_l0"].shown)  # the chosen chip stays filled under the ring

    def test_unused_slots_are_hidden_and_emptied(self):
        spec = chips.Spec("a", 3, 0, 0, 100, 40)
        p, w = pool(spec)
        p.draw([(u"A",), (u"B",), (u"C",)], cursor=0)
        p.draw([(u"A",)], cursor=0)
        self.assertEqual([any(w["a_%s%d" % (k, i)].shown for k in "bcl") for i in range(3)], [True, False, False])
        self.assertEqual([w["a_t%d" % i].text for i in range(3)], [u"A", u"", u""])
        p.draw([])
        self.assertFalse(any(w["a_%s%d" % (k, i)].shown for i in range(3) for k in "bcl") or w["a_ring"].shown)

    def test_two_lines_fill_both_labels(self):
        spec = chips.Spec("a", 2, 0, 0, 100, 80, lines=2, style="tile")
        p, w = pool(spec)
        p.draw([(u"NEXT", u"Tagesschau"), (u"TONIGHT",)])
        self.assertEqual((w["a_t0"].text, w["a_s0"].text, w["a_t1"].text, w["a_s1"].text), (u"NEXT", u"Tagesschau", u"TONIGHT", u""))

    def test_more_items_than_slots_slide_a_window_after_the_cursor(self):
        spec = chips.Spec("a", 3, 0, 0, 100, 40)
        p, w = pool(spec)
        items = [(u"i%d" % i,) for i in range(8)]
        p.draw(items, cursor=0)
        self.assertEqual(p.view, (0, None, 0))
        p.draw(items, cursor=2)
        self.assertEqual(p.view[0], 0)  # still inside: the window stays
        p.draw(items, cursor=4)
        self.assertEqual(p.view, (2, None, 2))
        self.assertEqual([w["a_t%d" % i].text for i in range(3)], [u"i2", u"i3", u"i4"])
        p.draw(items, cursor=3)
        self.assertEqual(p.view[0], 2)  # going back inside does not move it
        p.draw(items, cursor=1)
        self.assertEqual(p.view[0], 1)
        p.draw(items, cursor=7)
        self.assertEqual(p.view, (5, None, 2))

    def test_the_current_one_outside_the_window_is_not_marked(self):
        spec = chips.Spec("a", 2, 0, 0, 100, 40)
        p, w = pool(spec)
        p.draw([(u"a",), (u"b",), (u"c",), (u"d",)], current=0, cursor=3)
        self.assertEqual(p.view, (2, None, 1))

    def test_a_widget_the_skin_lacks_is_skipped(self):
        spec = chips.Spec("a", 1, 0, 0, 100, 40)
        p = chips.Chips(spec, {}.__getitem__, Ops)
        p.draw([(u"A",)], cursor=0)
        p.hide()


class Fragments(unittest.TestCase):
    def test_every_pool_of_the_pages_is_written_and_composes(self):
        for key, make in chips.SPECS.items():
            spec = make()
            text = common.read_xml("chips_" + spec.name)
            self.assertEqual(common.widget_names(text), set(spec.widgets()), key)
            root = ET.fromstring(text.encode("utf-8"))
            boxes = [e for e in root.iter("widget") if e.get("name", "").startswith(spec.name + "_b")]
            self.assertEqual(len(boxes), spec.count)
            self.assertTrue(all(e.get("cornerRadius") for e in boxes))

    def test_the_geometry_comes_from_layout(self):
        spec = chips.start_tiles()
        self.assertEqual((spec.x, spec.y, spec.w, spec.count), (layout.TILES_X, layout.BODY_TOP, layout.TILES_W, layout.START_TILE_COUNT))
        self.assertEqual(spec.cell(1)[1] - spec.cell(0)[1], layout.START_TILE_H)  # the pitch of the old column
        self.assertEqual(chips.season_cards().count, layout.SEASON_COUNT)
        self.assertEqual(chips.detail_buttons().count, layout.DETAIL_BTN_COUNT)

    def test_a_pool_fits_the_screen(self):
        for make in chips.SPECS.values():
            spec = make()
            w, h = spec.extent()
            self.assertLessEqual(spec.x + w + spec.ring, layout.W, spec.name)
            self.assertLessEqual(spec.y + h + spec.ring, layout.H, spec.name)


if __name__ == "__main__":
    unittest.main()

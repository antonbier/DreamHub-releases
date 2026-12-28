# -*- coding: utf-8 -*-
# U4: the filter panel as board 4: the rows of the model, the drawing over fake widgets, the geometry against the screen.
from __future__ import unicode_literals
from __future__ import print_function

import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from blocks import chips, filterbar, filterpanel, layout  # noqa: E402
from test_chips import Ops, W  # noqa: E402

CHOICES = {
    "src": [("", "All"), ("P", "Plex"), ("J", "Jellyfin")],
    "state": [("", "All"), ("unwatched", "Unwatched"), ("started", "Started")],
    "genre": [("", "All")] + [(g, g) for g in ("Comedy", "Drama", "Crime", "Doc", "Action")],
    "period": [("", "All"), ("2020-2029", "2020s"), ("2010-2019", "2010s")],
    "sort": [("added", "Recently added"), ("title", "Title")],
}


def setup(values=None):
    panel = filterbar.FilterPanel(CHOICES, values or {})
    ws = dict((n, W()) for n in filterpanel.WIDGETS)
    pools = {}
    for g in range(layout.FP_ROWS):
        spec = chips.panel_row(g)
        pw = dict((n, W()) for n in spec.widgets())
        ws.update(pw)
        pools[filterpanel.POOLS[g]] = chips.Chips(spec, pw.__getitem__, Ops)
    return panel, ws, pools


class Panel(unittest.TestCase):
    def test_rows_mark_the_value_that_is_set_with_a_check_and_the_cursor_only_in_the_focused_row(self):
        panel, _, _ = setup({"src": "P", "genre": "Drama", "sort": "title"})
        rows = panel.rows()
        self.assertEqual([r[0] for r in rows], ["SOURCE", "STATUS", "GENRE", "PERIOD", "SORT"])
        self.assertEqual(rows[0][1][1], (u"• Plex",))
        self.assertEqual(rows[0][2], 1)
        self.assertIsNone(rows[1][2])  # nothing set: the *All* chip is no mark
        self.assertEqual(rows[4][1][1], ("Title",))  # a sort has no check, it is filled
        self.assertEqual(rows[4][2], 1)
        self.assertEqual([r[3] for r in rows], [1, None, None, None, None])
        panel.move(1)
        panel.side(1)
        self.assertEqual([r[3] for r in panel.rows()], [None, 1, None, None, None])

    def test_a_long_row_says_where_the_cursor_is(self):
        panel, _, _ = setup()
        panel.move(2)
        panel.side(3)
        self.assertEqual(panel.rows()[2][4], u"4 / 6")
        self.assertEqual(panel.rows()[0][4], u"")

    def test_draw_fills_headings_chips_and_hides_again(self):
        panel, ws, pools = setup({"src": "J"})
        get = ws.__getitem__
        filterpanel.draw(panel, get, pools, lambda s: s, lambda s: s)
        self.assertTrue(ws["fp_panel"].shown)
        self.assertEqual(ws["fp_title"].text, "Filter & sort")
        self.assertEqual(ws["fp_h2"].text, "GENRE")
        self.assertEqual(ws["fp0_t2"].text, u"• Jellyfin")
        self.assertTrue(ws["fp0_ring"].shown)
        self.assertEqual(ws["fp2_t2"].text, "Drama")
        filterpanel.draw(None, get, pools, lambda s: s, lambda s: s)
        self.assertFalse(ws["fp_panel"].shown)
        self.assertFalse(ws["fp0_b0"].shown)

    def test_geometry_fits_the_panel(self):
        self.assertLessEqual(layout.FP_X + layout.FP_W, layout.W - layout.MARGIN)
        self.assertLessEqual(layout.FP_Y + layout.FP_H, layout.KEYBAR_Y)
        row = chips.panel_row(layout.FP_ROWS - 1)
        w, h = row.extent()
        self.assertLessEqual(row.x + w, layout.FP_X + layout.FP_W - layout.FP_PAD)
        self.assertLessEqual(row.y + h, layout.FP_Y + layout.FP_H)
        self.assertEqual(layout.FP_CHIPS, filterbar.PANEL_CHIPS)


if __name__ == "__main__":
    unittest.main()

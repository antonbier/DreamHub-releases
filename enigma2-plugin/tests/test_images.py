# -*- coding: utf-8 -*-
# images.py: the window of pictures (docs/PLAN_TV.md, memory rules).
from __future__ import unicode_literals
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
import images  # noqa: E402

TOTAL = 300
PAGE = 16


def drive(win, cursors, total=TOTAL):
    """Apply plans the way a block does: give back first, then load. Yields the plan and the count in between."""
    for c in cursors:
        before = set(win.held)
        plan = win.plan(c, total)
        between = len(before) - len(plan.release)
        yield c, plan, between


class Paging(unittest.TestCase):
    def test_never_more_than_the_window_forwards_and_back_over_300_cards(self):
        win = images.Window(page=PAGE, size=48)
        path = list(range(0, TOTAL, 1)) + list(range(TOTAL - 1, -1, -1))
        for c, plan, between in drive(win, path):
            self.assertLessEqual(len(win), 48, c)
            self.assertLessEqual(between, 48)  # release first: the peak is below the window too
            self.assertLessEqual(between + len(plan.load), 48)

    def test_by_whole_pages_too(self):
        win = images.Window(page=PAGE, size=48)
        for c, plan, _ in drive(win, list(range(0, TOTAL, PAGE)) + list(range(TOTAL - 1, -1, -PAGE))):
            self.assertLessEqual(len(win), 48)

    def test_keeps_the_visible_page_and_one_each_side(self):
        win = images.Window(page=PAGE, size=48)
        for c, _, _ in drive(win, range(0, TOTAL)):
            start = (c // PAGE) * PAGE
            held = set(win.held)
            for i in range(max(0, start - PAGE), min(TOTAL, start + 2 * PAGE)):
                self.assertIn(i, held, "cursor %d card %d" % (c, i))

    def test_gives_the_oldest_back_first(self):
        win = images.Window(page=4, size=12)
        win.plan(0, 100)
        order = win.held
        plan = win.plan(40, 100)  # far away: everything goes
        self.assertEqual(plan.release, order)

    def test_a_smaller_budget_keeps_the_visible_page_first(self):
        win = images.Window(page=PAGE, size=20)
        win.plan(PAGE * 3, TOTAL)
        held = set(win.held)
        self.assertEqual(len(held), 20)
        for i in range(PAGE * 3, PAGE * 4):
            self.assertIn(i, held)
        # the next page comes before the one behind
        self.assertIn(PAGE * 4, held)
        self.assertNotIn(PAGE * 3 - 1, held)

    def test_edges(self):
        win = images.Window(page=PAGE, size=48)
        self.assertEqual(win.plan(0, 0).load, [])
        p = win.plan(5, 10)
        self.assertEqual(sorted(p.load), list(range(10)))
        self.assertEqual(win.plan(999, 10).release, [])  # a cursor past the end is the last card

    def test_nothing_is_loaded_twice(self):
        win = images.Window(page=PAGE, size=48)
        seen = set(win.plan(0, TOTAL).load)
        again = win.plan(1, TOTAL)
        self.assertFalse(seen & set(again.load))


class Resizing(unittest.TestCase):
    def test_a_smaller_window_gives_back_the_oldest_first(self):
        win = images.Window(page=PAGE, size=48)
        win.plan(0, TOTAL)
        order = win.held
        gone = win.resize(24)
        self.assertEqual(gone, order[: len(order) - 24])
        self.assertEqual(len(win), 24)

    def test_zero_window_holds_nothing(self):
        win = images.Window(page=PAGE, size=48)
        win.plan(0, TOTAL)
        win.resize(0)
        self.assertEqual(len(win), 0)
        self.assertEqual(win.plan(0, TOTAL).load, [])

    def test_a_new_poster_width_drops_every_picture(self):
        win = images.Window(page=PAGE, size=48, poster_w=240)
        win.plan(0, TOTAL)
        n = len(win)
        self.assertEqual(len(win.resize(24, poster_w=120)), n)
        self.assertEqual(len(win), 0)
        win.plan(0, TOTAL)
        self.assertEqual(len(win), 24)

    def test_close_gives_everything_back(self):
        win = images.Window(page=PAGE, size=48)
        win.plan(0, TOTAL)
        n = len(win)
        self.assertEqual(len(win.release_all()), n)
        self.assertEqual(len(win), 0)


if __name__ == "__main__":
    unittest.main()

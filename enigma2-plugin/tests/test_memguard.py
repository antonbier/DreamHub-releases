# -*- coding: utf-8 -*-
# memguard.py: every threshold of the memory rules (docs/PLAN_TV.md) with fake meminfo text.
from __future__ import unicode_literals
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
import memguard as mg  # noqa: E402


def meminfo(avail_mb):
    return "MemTotal:        2000000 kB\nMemFree:           22000 kB\nMemAvailable:   %d kB\nBuffers:  100 kB\n" % (avail_mb * 1024)


def status(rss_mb):
    return "Name:\tenigma2\nVmPeak:\t  900000 kB\nVmRSS:\t%d kB\nThreads:\t12\n" % (rss_mb * 1024)


def at(avail_mb, **kw):
    return mg.decide(mg.parse_available(meminfo(avail_mb)), **kw)


class Thresholds(unittest.TestCase):
    # MemAvailable (MB) -> (mode, window, poster width, may load more)
    TABLE = [
        (600, mg.FULL, 40, 240, True),
        (390, mg.FULL, 40, 240, True),
        (250, mg.FULL, 40, 240, True),
        (200, mg.FULL, 40, 240, True),
        (190, mg.SMALL, 24, 120, True),
        (170, mg.SMALL, 24, 120, True),
        (160, mg.TEXT, 0, 0, True),
        (150, mg.TEXT, 0, 0, True),
        (140, mg.MESSAGE, 0, 0, False),
    ]

    def test_every_threshold(self):
        for mb, mode, window, w, more in self.TABLE:
            d = at(mb)
            self.assertEqual((d.mode, d.window, d.poster_w, d.load_more), (mode, window, w, more), "%d MB" % mb)

    def test_budget_is_what_lies_above_the_reserve(self):
        self.assertEqual(at(600).budget_kb, 450 * 1024)
        self.assertEqual(at(200).budget_kb, 50 * 1024)
        self.assertEqual(at(150).budget_kb, 0)
        self.assertEqual(at(140).budget_kb, 0)  # never negative

    def test_the_window_never_exceeds_what_the_budget_pays_for(self):
        for mb in range(140, 700):
            d = at(mb)
            cost = mg.POSTER_KB.get(d.poster_w, 0)
            self.assertLessEqual(d.window * cost, d.budget_kb, "%d MB" % mb)
            self.assertLessEqual(d.window, 48)

    def test_the_boundary_is_exact(self):
        self.assertEqual(mg.decide(mg.FULL_FROM_KB).mode, mg.FULL)
        self.assertEqual(mg.decide(mg.FULL_FROM_KB - 1).mode, mg.SMALL)
        self.assertEqual(mg.decide(mg.SMALL_FROM_KB - 1).mode, mg.TEXT)
        self.assertEqual(mg.decide(mg.TEXT_FROM_KB - 1).mode, mg.MESSAGE)

    def test_a_failed_read_falls_back_to_a_mode_without_pictures(self):
        for bad in (None, "", "garbage", "MemTotal: 1 kB\n", "MemAvailable: lots kB\n"):
            self.assertIsNone(mg.parse_available(bad), repr(bad))
        d = mg.decide(None)
        self.assertEqual((d.mode, d.window, d.poster_w), (mg.TEXT, 0, 0))

    def test_old_kernels_without_memavailable(self):
        self.assertEqual(mg.parse_available("MemFree: 100 kB\nBuffers: 20 kB\nCached: 30 kB\n"), 150)

    def test_cma_free_memory_is_not_counted(self):
        # the One at the OOM kill of S1.4: plenty "available", all of the free memory CMA
        text = "MemAvailable: 358400 kB\nCmaTotal: 1196032 kB\nCmaFree: 204800 kB\n"
        self.assertEqual(mg.parse_available(text), 153600)
        self.assertEqual(mg.mode_for(mg.parse_available(text)), mg.TEXT)
        self.assertEqual(mg.parse_available("MemAvailable: 100 kB\nCmaFree: 500 kB\n"), 0)
        self.assertEqual(mg.parse_available("MemFree: 300 kB\nCmaFree: 100 kB\n"), 200)


class LeakGuard(unittest.TestCase):
    def test_growth_stops_at_100_mb_resident(self):
        ok = at(600, held=40, rss_kb=(300 + 100) * 1024, rss_open_kb=300 * 1024)
        self.assertFalse(ok.leaked)
        self.assertEqual(ok.window, 40)
        self.assertTrue(ok.load_more)
        bad = at(600, held=40, rss_kb=(300 + 101) * 1024, rss_open_kb=300 * 1024)
        self.assertTrue(bad.leaked)
        self.assertFalse(bad.load_more)
        self.assertEqual(bad.window, 40)  # may not grow beyond what is held

    def test_the_window_can_still_shrink_while_leaking(self):
        d = at(185, held=40, rss_kb=500 * 1024, rss_open_kb=300 * 1024)
        self.assertEqual(d.window, 24)

    def test_unknown_resident_size_does_not_trip_it(self):
        self.assertFalse(at(600, held=10, rss_kb=None, rss_open_kb=None).leaked)

    def test_parse_rss(self):
        self.assertEqual(mg.parse_rss(status(321)), 321 * 1024)
        self.assertIsNone(mg.parse_rss("Name: x\n"))
        self.assertIsNone(mg.parse_rss(None))


class GuardWatching(unittest.TestCase):
    def make(self, values, rss=300):
        box = {"avail": values}
        g = mg.Guard(lambda: None if box["avail"] is None else meminfo(box["avail"]), lambda: status(rss))
        return g, box

    def test_shrinks_at_once_and_grows_back_with_a_margin(self):
        g, box = self.make(300)
        self.assertEqual(g.check().mode, mg.FULL)
        box["avail"] = 199
        self.assertEqual(g.check().mode, mg.SMALL)
        box["avail"] = 205  # above the line, not above it by the margin
        self.assertEqual(g.check().mode, mg.SMALL)
        box["avail"] = 211
        self.assertEqual(g.check().mode, mg.FULL)

    def test_a_failed_read_while_open_gives_the_safe_mode(self):
        g, box = self.make(300)
        g.check()
        box["avail"] = None
        self.assertEqual(g.check().mode, mg.TEXT)

    def test_reads_the_real_proc_without_failing(self):
        d = mg.Guard().check()
        self.assertIn(d.mode, mg.MODES)

    def test_a_missing_file_is_none_not_an_exception(self):
        self.assertIsNone(mg.read_text("/nonexistent/meminfo"))


if __name__ == "__main__":
    unittest.main()

# -*- coding: utf-8 -*-
# B-7 of docs/PLAN_TV_LIBRARY_FOLDERS.md (B5): a synthetic fixture with the numbers of a large receiver walked through the folder page with the keys
# only: 781 recordings, 427 of them without a time, 40 the index does not know, one title in two folders, a folder over 300, a missing
# cover, one location that does not answer. Every recording must be reachable, undated ones placed last in both sorts, the paging stable,
# and what the page keeps bounded.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import test_folders as tf  # noqa: E402
from pages import folders  # noqa: E402

TREE = {"": ["Filme", "Serien", "Kinder"], "Filme": ["Alt"], "Serien": [], "Kinder": []}
# folder -> (dated, undated, unmatched among them)
COUNTS = {"": (30, 20, 5), "Filme": (260, 0, 0), "Filme/Alt": (14, 30, 10), "Serien": (50, 377, 25), "Kinder": (0, 0, 0)}


NOTE = u"Not matched to a film or series"
EXPECT = {}  # row key -> (the index does not know it, it has a cover): what the page must show for it


def cover(i):
    return "/api/v1/library/image?rc=%%2Fm%%2F%d.ts&w=240&fit=cover" % i


def fixture(sort_box):
    EXPECT.clear()
    files, i = {}, 0
    for path, (dated, undated, unmatched) in COUNTS.items():
        rows = []
        for n in range(dated + undated):
            i += 1
            r = tf.rec(i, folder="/" + path, ts=(tf.NOW - i * 3600) if n < dated else 0)
            if n % 7 == 0 and path != "Kinder":
                r["t"] = u"Doppelt"  # the same title in two folders (and more than once in one)
            if n < unmatched:
                r["u"] = True  # what the backend sends for a file the index does not know (it keeps its title and its actions)
            if n % 11 == 0:
                r["i"] = "" if n % 22 == 0 else None  # a missing cover: an empty string or not there at all
                if r["i"] is None:
                    del r["i"]
            else:
                r["i"] = cover(i)
            EXPECT[r["k"]] = (bool(r.get("u")), bool(r.get("i")))
            rows.append(r)
        files[("rAAA", path)] = rows
    sort_box.files = files
    sort_box.dirs = dict((("rAAA", p), n) for p, n in TREE.items())
    sort_box.dirs[("rAAA", "Filme/Alt")] = []
    return len(EXPECT)


def check_row(p, d):
    """The side text and the cover the page shows for the row it is on, against what the fixture put in it."""
    unmatched, has_cover = EXPECT[d["k"]]
    title, text = p.side()
    assert title == d["t"], (title, d["t"])
    assert (NOTE in text) == unmatched, (d["k"], text)
    assert p.cover_ref() == (d["i"] if has_cover else None), (d["k"], p.cover_ref())


def walk(p):
    """Every row under the open folder, by keys: down to the end, into each folder, EXIT back out. -> [row key]; also checks the bounds."""
    seen = []
    guard = 0
    while True:
        guard += 1
        assert guard < 5000
        assert len(p.pages) <= folders.MAX_PAGES
        assert len(p.list.entries) <= folders.MAX_PAGES * folders.PAGE_SIZE
        assert len(p._stack) < 6
        d = p.current()
        if d.get("k"):
            seen.append(d["k"])
            check_row(p, d)
        elif d.get("name") and d.get("kind") != "offline":
            p.key("ok")
            seen.extend(walk(p))
            p.key("back")
        last = p.list.cursor == len(p.list.entries) - 1 and not p.pages[-1].get("next")
        if last:
            return seen
        p.key("down")


class Fixture(unittest.TestCase):
    def setUp(self):
        self.box, self.p = tf.make(locations=2)
        self.total = fixture(self.box)
        self.p.start()

    def test_the_numbers_are_the_receivers(self):
        self.assertEqual(self.total, 781)
        self.assertEqual(sum(u for _, u, _ in COUNTS.values()), 427)
        self.assertEqual(sum(1 for r in self.box.files.values() for d in r if d.get("u")), 40)  # counted in the rows that were made
        self.assertEqual(sum(1 for u, _ in EXPECT.values() if u), 40)
        missing = sum(1 for _, c in EXPECT.values() if not c)
        self.assertTrue(0 < missing < 781)  # covers are mixed: some there, some missing

    def test_every_recording_is_reachable_by_the_keys_exactly_once(self):
        self.p.key("ok")  # the first location
        seen = walk(self.p)
        self.assertEqual(len(seen), 781)
        self.assertEqual(len(set(seen)), 781)

    def test_the_undated_come_last_in_both_orders_and_the_paging_is_stable(self):
        for sort in ("new", "old"):
            box, p = tf.make(locations=1)
            fixture(box)
            p.sort = sort
            p.start()
            p.key("ok") if p.loc is None else None
            # into the folder over 300 (Serien): 50 dated and 377 undated
            idx = [e.title.startswith(u"Serien") for e in p.list.entries].index(True)
            p.list.cursor = idx
            p.key("ok")
            rows = []
            for _ in range(p.total):
                d = p.current()
                if d.get("k"):
                    rows.append(d)
                p.key("down")
            self.assertEqual(len(set(d["k"] for d in rows)), len(rows))
            flags = [bool(d["ts"]) for d in rows]
            self.assertEqual(flags, sorted(flags, reverse=True), sort)  # dated first, then the undated
            self.assertEqual(len(rows), 427)

    def test_an_unreachable_location_leaves_the_other_one_usable(self):
        self.box.nas_off = True
        self.p.start()
        self.p.key("down")
        self.p.key("ok")
        self.assertEqual(self.p.current()["kind"], "offline")
        self.p.key("back")
        self.p.key("up")
        self.p.key("ok")
        self.assertTrue(tf.titles(self.p)[0].startswith("Filme"))

    def test_rows_without_a_cover_or_without_the_index_do_not_break_the_side(self):
        self.p.key("ok")
        covers, notes, gaps = set(), 0, 0
        for _ in range(60):
            d = self.p.current()
            if d.get("k"):
                check_row(self.p, d)
                unmatched, has_cover = EXPECT[d["k"]]
                notes += unmatched
                covers.add(has_cover)
                gaps += not has_cover
            self.p.key("down")
        self.assertEqual(covers, set([True, False]))  # both kinds were walked, and the cover follows the row
        self.assertTrue(notes and gaps)

    def test_the_unmatched_rows_keep_their_actions_and_say_so_in_the_side(self):
        self.p.key("ok")
        seen_unmatched = 0
        for _ in range(60):
            d = self.p.current()
            if d.get("u"):
                seen_unmatched += 1
                self.assertEqual(d["a"], ["play", "seen", "trash"])
                self.assertIn(NOTE, self.p.side()[1])
            self.p.key("down")
        self.assertGreater(seen_unmatched, 0)


if __name__ == "__main__":
    unittest.main()

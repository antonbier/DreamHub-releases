# -*- coding: utf-8 -*-
# L1 of docs/PLAN_TV_HOME_SHORTCUTS.md (D7): the Aufnahmen view's detail pane: the picture order (own cover, poster of the entry,
# the placeholder), the unseen dot, the progress bar and the description in the pane, one picture at a time, nothing held after close.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from pages import folders  # noqa: E402

IMG = "/api/v1/library/image?"


class Net(object):
    def get(self, *a, **k):
        pass


def page(rows):
    p = folders.FoldersPage(Net(), {"id": "folders", "tabs": []})
    p.loc = "rAAA"
    p.pages = [{"after": "", "next": None, "rows": rows}]
    p._rebuild(keep=False)
    return p


def row(n, **kw):
    d = {"k": "main:~#/m/r%03d.ts" % n, "t": "Sendung %03d" % n, "ts": 1790000000 - n, "w": 0, "kind": "rec", "a": ["play", "seen"]}
    d.update(kw)
    return d


class Picture(unittest.TestCase):
    def test_own_cover_before_poster(self):
        p = page([row(1, i=IMG + "rc=%2Fm%2Fr001.ts", po=IMG + "k=main%3A7")])
        self.assertEqual(p.cover_ref(), IMG + "rc=%2Fm%2Fr001.ts")

    def test_poster_when_no_cover(self):
        p = page([row(1, po=IMG + "k=main%3A7")])
        self.assertEqual(p.cover_ref(), IMG + "k=main%3A7")

    def test_foreign_address_is_no_picture(self):
        p = page([row(1, i="http://evil/x.png", po="/etc/passwd")])
        self.assertIsNone(p.cover_ref())

    def test_fallback_for_a_recording_without_picture_only(self):
        p = page([row(1)])
        self.assertIsNone(p.cover_ref())
        self.assertTrue(p.cover_fallback())
        p = page([row(1, po=IMG + "k=main%3A7")])
        self.assertFalse(p.cover_fallback())
        p = page([{"kind": "folder", "key": "f:a", "name": "a", "path": "a"}])
        self.assertFalse(p.cover_fallback())

    def test_sixty_lines_one_picture_and_released_on_close(self):
        p = page([row(i, po=IMG + "k=main%%3A%d" % i, i=IMG + "rc=%d" % i) for i in range(60)])
        refs = set()
        for _ in range(59):
            refs.add(p.cover_ref())
            p.list.move(1)
        self.assertEqual(len(refs), 59)  # one address at a time: the pane asks for the row under the cursor only
        self.assertIsNotNone(p.cover_ref())
        p.close()
        self.assertIsNone(p.cover_ref())
        self.assertFalse(p.cover_fallback())


class Lines(unittest.TestCase):
    def test_unseen_dot_only_for_unseen_recordings(self):
        p = page([row(1, w=0), row(2, w=1, p=40), row(3, w=2)])
        t = [r[0] for r in p.rows()]
        self.assertTrue(t[0].startswith("• "))
        self.assertFalse(t[1].startswith("•"))
        self.assertFalse(t[2].startswith("•"))

    def test_folder_has_no_dot(self):
        p = page([{"kind": "folder", "key": "f:a", "name": "Filme", "path": "Filme"}])
        self.assertEqual(p.rows()[0][0], "Filme /")

    def test_progress_bar_in_the_pane(self):
        p = page([row(1, w=1, p=50)])
        title, text = p.side()
        self.assertIn("[######......] 50%", text)

    def test_no_bar_without_progress(self):
        p = page([row(1, w=0)])
        self.assertNotIn("[", p.side()[1])

    def test_description_and_episode_in_the_pane(self):
        p = page([row(1, e="S2E5")])
        p._infos[p.current()["k"]] = {"d": "Ein langer Text", "m": 90}
        p._rebuild()
        text = p.side()[1]
        self.assertIn("S2E5", text)
        self.assertIn("Ein langer Text", text)
        self.assertIn("90 min", text)

    def test_description_is_cut(self):
        p = page([row(1)])
        p._infos[p.current()["k"]] = {"d": "x" * 5000}
        p._rebuild()
        self.assertLess(len(p.side()[1]), 800)


if __name__ == "__main__":
    unittest.main()


class Alternatives(unittest.TestCase):
    """R2 (L-01): the screen tries the poster when the own cover did not come."""

    def test_the_poster_follows_the_own_cover(self):
        own, po = IMG + "rc=1", IMG + "k=main%3A7"
        p = page([row(1, i=own, po=po)])
        self.assertEqual(p.cover_alts(own), [po])
        self.assertEqual(p.cover_alts(po), [])
        self.assertEqual(p.cover_alts("/x"), [])

    def test_the_same_address_twice_is_one_try(self):
        a = IMG + "k=main%3A7"
        p = page([row(1, i=a, po=a)])
        self.assertEqual(p.cover_alts(a), [])

    def test_no_alternatives_under_a_state(self):
        p = page([row(1, i=IMG + "rc=1", po=IMG + "k=main%3A7")])
        p.state = object()
        self.assertEqual(p.cover_alts(IMG + "rc=1"), [])

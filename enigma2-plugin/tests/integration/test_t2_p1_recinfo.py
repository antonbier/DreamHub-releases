# -*- coding: utf-8 -*-
# T2 scenario 7 (P1): exact recinfo and INFO intent. docs/REVIEW_TV_TESTPLAN.md, point 7.
import os
import unittest
import urllib.parse

from common import *  # noqa: F401,F403
from test_t2_p0_identity import into, on  # noqa: F401


def recinfo(env, key, role="admin"):
    return env.api(RECINFO_API + "?k=" + urllib.parse.quote(key, safe=""), role)


def row(env, loc, path, name, sort="new"):
    fo, it, _ = walk(env, loc, path, sort=sort)
    return [i for i in it if i["k"].endswith("/" + name)][0]


@needs_backend
class RecinfoExact(Case):
    def test_each_kind_answers_exactly_its_fields(self):
        env = self.fresh(extras=("extras_upper",))
        base = 1700000000
        r000 = row(env, "movie", "Big", "r000.ts")
        st, r = recinfo(env, r000["k"])
        self.assertEqual(st, 200)
        self.assertEqual(r, {"v": 1, "k": r000["k"], "t": "Film 319", "ts": base, "d": "Drama, USA 2011", "m": 88, "y": 2011, "g": ["Drama"]})
        e001 = row(env, "movie", "Series/Orbit/S01", "e001.ts")
        st, r = recinfo(env, e001["k"])
        self.assertEqual(r, {"v": 1, "k": e001["k"], "t": "Orbit", "ts": base + 60 * 321, "d": "Staffel 1 Folge 2 Familie, USA 2001", "m": 88, "e": "S1E2"})
        u0, u39 = row(env, "movie", "Loose", "20991231 2359 - u000.ts"), row(env, "movie", "Loose", "20991231 2359 - u039.ts")
        st, r = recinfo(env, u0["k"])
        self.assertEqual(set(r), {"v", "k", "t", "ts"}, r)
        self.assertEqual((r["t"], r["ts"]), ("Loose 000", base + 60 * 741))
        st, r = recinfo(env, u39["k"])
        self.assertEqual(set(r), {"v", "k", "t"}, r)
        one = row(env, "movie", "Clips", "One.mp4")
        st, r = recinfo(env, one["k"])
        self.assertEqual(r, {"v": 1, "k": one["k"], "t": "One"})
        for k in (r000["k"], e001["k"], u0["k"], one["k"]):
            self.assertNotIn("ch", recinfo(env, k)[1])
        self.assertNotIn("r", recinfo(env, r000["k"])[1])  # no saved plugin data

    def test_foreign_boxes_broken_keys_wrong_paths_and_vanished_files_are_404(self):
        env = self.fresh()
        r000 = row(env, "movie", "Big", "r000.ts")
        ref, path = r000["k"].split("#", 1)
        one = row(env, "movie", "Clips", "One.mp4")
        for k in (r000["k"].replace("box-main", "box-other"), ref, ref + "#", "nonsense", ref + "#" + path + "x",
                  ref.replace("rec-", "rec-0") + "#" + path,  # an entry that is not the file's
                  ref + "#" + env.path("movie/Big/r001.ts"),  # the right entry, another file's path
                  "box-main:~f#" + env.path("movie/Clips/Nope.mp4"), "box-main:~f#" + env.path("out/x.ts")):
            st, r = recinfo(env, k)
            self.assertEqual(st, 404, k)
        os.remove(env.path("movie/Clips/One.mp4"))
        self.assertEqual(recinfo(env, one["k"])[0], 404)


@needs_backend
class InfoIntent(Case):
    def test_info_five_times_with_a_held_lookup_is_one_get_and_one_message(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        box.hold = True
        go(p, "ok")  # into A (its listing held)
        box.release()
        before = len(box.asked(RECINFO_API))
        self.assertEqual(before, 1)  # the side lookup
        go(p, "info", 5)
        self.assertEqual(len(box.asked(RECINFO_API)), 1)
        box.release()
        d = take(p)
        self.assertEqual((d.kind, d.title), ("message", "Details"))
        self.assertIsNone(take(p))
        lines = lines_of(d)
        self.assertEqual(lines[0], "Twin")
        self.assertTrue(any("88" in l for l in lines), lines)  # the length from the cut list and AP

    def test_info_down_up_then_release_opens_nothing(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        box.hold = True
        into_clips(p)
        box.release()  # the listing of Clips; the side lookup of One goes out and stays held
        self.assertEqual(p.current()["t"], "One")
        p.key("info")
        go(p, "down"), go(p, "up")  # back on One: the intent belongs to the selection it was pressed on, not to the row it returned to
        box.release(len(box.queue))
        self.assertIsNone(take(p))

    def test_info_down_on_the_last_row_opens_once_after_release(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        into_clips(p)
        box.hold = True
        go(p, "down", 3)  # Clip.TS missing here: One, Two (the last row)
        box.flush()
        box.hold = True
        p.key("info")
        go(p, "down")  # the last row: the cursor stays
        box.flush()
        d = take(p)
        self.assertIsNotNone(d)
        self.assertEqual(d.title, "Details")
        self.assertIsNone(take(p))

    def test_a_failed_first_lookup_is_retried_by_the_next_info_once(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        box.hold = True
        into_clips(p)
        os.rename(env.path("movie/Clips/One.mp4"), env.path("movie/Clips/One.mp4.away"))  # after the listing was read, before the lookup
        box.release()  # the listing of Clips; the side lookup of One goes out (404) and is held
        self.assertEqual(p.current()["t"], "One")
        box.release()
        self.assertEqual(box.asked(RECINFO_API)[-1].status, 404)
        os.rename(env.path("movie/Clips/One.mp4.away"), env.path("movie/Clips/One.mp4"))
        box.hold = False
        n = len(box.asked(RECINFO_API))
        p.key("info")
        self.assertEqual(len(box.asked(RECINFO_API)), n + 1)  # one retry
        d = take(p)
        self.assertIsNotNone(d)
        self.assertEqual(lines_of(d)[0], "One")
        self.assertIsNone(take(p))


def lines_of(d):
    return [l.text() if hasattr(l, "text") else l for l in d.lines]


def into_big(p, box):
    i = [t.rstrip(" /") for t in titles(p)].index("Big")
    go(p, "down", i)
    go(p, "ok")


def into_clips(p):
    i = [t.rstrip(" /") for t in titles(p)].index("Clips")
    go(p, "down", i)
    go(p, "ok")


if __name__ == "__main__":
    unittest.main()

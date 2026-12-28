# -*- coding: utf-8 -*-
# T2 scenario 9 (P1): missing, offline and recovery. docs/REVIEW_TV_TESTPLAN.md, point 9.
import os
import unittest

from common import *  # noqa: F401,F403


@needs_backend
class Missing(Case):
    def test_a_missing_location_never_appears_ids_are_stable_and_one_location_is_entered_directly(self):
        env = self.fresh(missing=True, warm=False)
        st, r = env.api(FOLDERS_API)
        self.assertEqual(st, 200)
        self.assertEqual([l["name"] for l in r["locations"]], ["movie", "nas"])
        self.assertEqual({l["state"] for l in r["locations"]}, {"ok"})  # no `gone` on the wire
        ids = dict((l["name"], l["id"]) for l in r["locations"])
        self.assertFalse(os.path.exists(env.path("missing")))  # the tree never gets it
        env.restart(["nas", "missing", "movie"])  # reordered
        st, r = env.api(FOLDERS_API)
        self.assertEqual(dict((l["name"], l["id"]) for l in r["locations"]), ids)
        self.assertEqual([l["name"] for l in r["locations"]], ["nas", "movie"])
        env.restart(["movie", "missing"])  # two configured, one usable: the chooser lists the one that exists
        st, r = env.api(FOLDERS_API)
        self.assertEqual([l["name"] for l in r["locations"]], ["movie"])
        env.restart(["movie"])  # only movie configured: straight in
        st, r = env.api(FOLDERS_API)
        self.assertEqual((st, r.get("loc"), r["crumbs"][0]["name"]), (200, ids["movie"], "movie"))
        self.assertIn("A", [f["name"] for f in r["folders"]])
        box, p = env.folders_page()
        self.assertEqual(p.loc, ids["movie"])
        self.assertFalse(os.path.exists(env.path("missing")))

    def test_a_missing_configured_location_does_not_switch_off_the_library_index(self):
        """T2-1 / T4b-01, fixed in round U: the file index skips a configured location that is not there (ENOENT) and reads the
        rest, so the library keeps its 781 recordings with their metadata. Without the fix `recfs.Available` switched the whole
        index off and every row was `~f` with no start and no size."""
        env = self.fresh(missing=True, warm=False)
        st, r = env.api("/api/v1/library/tv/recordings")  # the first read builds the index
        self.assertEqual(st, 200)
        st, r = env.api("/api/v1/library/tv/recordings")
        self.assertEqual((st, r["total"]), (200, 781))
        # a nested recording (not a top-folder file) carries its metadata: indexed key, start and size
        e001 = env.row_of("movie/Series/Orbit/S01/e001.ts")
        self.assertIsNotNone(e001)
        self.assertNotIn(":~f#", e001["k"])
        self.assertEqual(e001["ts"], 1700000000 + 60 * 321)
        self.assertGreater(e001.get("sz", 0), 0)
        # the third read, from the cache, says the same
        st, r = env.api("/api/v1/library/tv/recordings")
        self.assertEqual((st, r["total"]), (200, 781))
        # and the missing location is still never created, nor offered file operations
        self.assertFalse(os.path.exists(env.path("missing")))


if __name__ == "__main__":
    unittest.main()

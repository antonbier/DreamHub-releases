# -*- coding: utf-8 -*-
# T2 scenario 5 (P0): reachability and the changing index. docs/REVIEW_TV_TESTPLAN.md, point 5.
import os
import re
import unittest

from common import *  # noqa: F401,F403

BIG = "movie/Big"


def disk_files(env):
    """{path: size} of every file the folder view may list: lower-case .ts recordings and .mp4 / .mkv videos under the two roots."""
    out = {}
    for loc in ("movie", "nas"):
        for root, dirs, files in os.walk(env.path(loc)):
            for f in files:
                if f.endswith(".ts") or f.endswith(".mp4") or f.endswith(".mkv"):
                    out[os.path.join(root, f)] = os.path.getsize(os.path.join(root, f))
    return out


def traverse(p, found, dirs_seen, trail):
    """Depth first by keys: every row from the first on by DOWN, every folder by OK, back by EXIT. `found`: [(dir trail, row dict)]."""
    rows = []
    for step in range(5000):
        c = p.current()
        rows.append(dict(c))
        if len(rows) >= p.total or c.get("kind") == "empty":
            break
        p.key("down")
        assert p.current() is not None
    here = "/".join(trail)
    dirs_seen[here] = (list(rows), p.total, [c.get("name") for c in p.crumbs])
    for r in rows:
        if r.get("kind") == "folder":
            # OK on this very folder: go to it from the first row (its cursor row is found by walking, no restoration assumed)
            go(p, "up", len(rows) + 5)
            while p.current().get("key") != r["key"]:
                p.key("down")
            p.key("ok")
            assert p.path.endswith(r["name"]), (p.path, r["name"])
            traverse(p, found, dirs_seen, trail + [r["name"]])
            p.key("back")
        elif r.get("kind") in ("rec", "video"):
            found.append((here, r))


@needs_backend
class Reach(Case):
    def test_both_roots_walked_by_keys_return_every_file_exactly_once_in_the_routes_order(self):
        env = self.fresh()
        box, p = env.folders_page()
        found, dirs = [], {}
        for loc in ("movie", "nas"):
            go(p, "up", 5)
            i = [t.rstrip(" /") for t in titles(p)].index(loc)
            go(p, "down", i)
            go(p, "ok")
            traverse(p, found, dirs, [loc])
            go(p, "back")
            self.assertIsNone(p.loc)
        keys = [path_of(r["k"]) for _, r in found]
        self.assertEqual(len(keys), 783)
        self.assertEqual(len(set(keys)), 783)
        want = disk_files(env)
        self.assertEqual(sorted(keys), sorted(want))
        kinds = dict((k, 0) for k in ("rec", "video"))
        for _, r in found:
            kinds[r["kind"]] += 1
        self.assertEqual(kinds, {"rec": 781, "video": 2})
        # T4b-03: the exact sets, not just counts. The 40 Loose recordings are the only unmatched (`~#`) rows, and the only
        # file-fallback (`~f`) rows are the two plain videos; every other row is an indexed recording.
        loose = set(os.path.join(env.T, "movie/Loose/20991231 2359 - u%03d.ts" % i) for i in range(40))
        self.assertEqual(set(path_of(r["k"]) for _, r in found if ":~#" in r["k"]), loose)
        self.assertEqual(set(path_of(r["k"]) for _, r in found if ":~f#" in r["k"]), set(env.path("movie/Clips/" + n) for n in ("One.mp4", "Two.mkv")))
        for _, r in found:
            path = path_of(r["k"])
            j = None
            if r["k"].startswith("box-main:~f#"):
                self.assertEqual(r.get("sz", 0), 0, path)  # a file the index does not know: no size
            elif ":~#" in r["k"]:
                self.assertEqual(r.get("sz", 0), 0, path)
            else:
                self.assertEqual(r["sz"], want[path], path)
            self.assertEqual(r["kind"], "video" if path.endswith((".mp4", ".mkv")) else "rec", path)
            self.assertEqual(bool(r.get("u")), (":~" in r["k"]), path)
            self.assertEqual(bool(r.get("ts")), r["k"].count(":~f#") == 0 and ("/Loose/" not in path or int(re.search(r"u(\d+)", path).group(1)) < 7) and not (BIG not in path and "Orbit" in path and int(re.search(r"e(\d+)\.ts", path).group(1)) >= 25), path)
        # every directory in order and its crumbs, against what the route says directly
        for trail, (rows, total, crumbs) in dirs.items():
            loc, _, rel = trail.partition("/")
            fo, it, _ = walk(env, loc, rel, n=40)
            self.assertEqual([r.get("key") or r["k"] for r in rows if r["kind"] != "empty"], ["f:" + f["path"] for f in fo] + [i["k"] for i in it], trail)
            self.assertEqual(total, len(fo) + len(it), trail)
            self.assertEqual(crumbs, [loc] + ([x for x in rel.split("/")] if rel else []), trail)
            self.assertEqual([f["name"] for f in fo], sorted([f["name"] for f in fo], key=lambda s: s.lower()), trail)  # A to Z, folders before files

    def test_the_big_folder_in_each_sort_walks_in_that_order(self):
        env = self.fresh()
        want = {"new": range(319, -1, -1), "old": range(0, 320), "az": range(319, -1, -1), "za": range(0, 320)}
        for sort, order in want.items():
            box, p = env.folders_page()
            go(p, "ok")  # movie
            i = [t.rstrip(" /") for t in titles(p)].index("Big")
            go(p, "down", i)
            go(p, "ok")
            if sort != "new":
                p.key("yellow")
                choose(p, dict(folders.SORTS)[sort])
            go(p, "up", 400)  # the sort keeps the row under the cursor: the walk starts at the first row
            self.assertEqual(p.list.cursor, 0)
            got = []
            for _ in range(320):
                got.append(int(re.search(r"r(\d+)\.ts", p.current()["k"]).group(1)))
                p.key("down")
            self.assertEqual(got, list(order), sort)

    def test_loose_has_seven_dated_first_then_the_undated_by_filename(self):
        env = self.fresh()
        for sort, dated in (("new", range(6, -1, -1)), ("old", range(7))):
            fo, it, _ = walk(env, "movie", "Loose", sort=sort, n=20)
            nums = [int(re.search(r"u(\d+)\.ts", i["k"]).group(1)) for i in it]
            self.assertEqual(nums, list(dated) + list(range(7, 40)), sort)
            self.assertEqual([bool(i.get("ts")) for i in it], [True] * 7 + [False] * 33, sort)  # no date from the name (2099!) or the mtime

    def test_the_cover_of_orbit_e001_is_cleared_on_e000(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        for name in ("Series", "Orbit", "S01"):
            i = [t.rstrip(" /") for t in titles(p)].index(name)
            go(p, "down", i)
            go(p, "ok")
        p.key("yellow")
        choose(p, "Oldest first")
        go(p, "up", 400)
        self.assertTrue(p.current()["k"].endswith("/e000.ts"))
        self.assertIsNone(p.cover_ref())
        p.key("down")
        self.assertTrue(p.current()["k"].endswith("/e001.ts"))
        self.assertTrue(p.cover_ref())
        p.key("up")
        self.assertTrue(p.current()["k"].endswith("/e000.ts"))
        self.assertIsNone(p.cover_ref())


@needs_backend
class ColdChain(Case):
    def test_a_chain_begun_cold_keeps_the_file_name_order_after_the_index_warms(self):
        for sort in ("new", "old", "az", "za"):
            env = self.fresh(warm=False)
            lid = env.loc("movie")
            st, r = env.api(FOLDERS_API + "?loc=%s&path=Big&sort=%s&n=40" % (lid, sort))
            self.assertEqual(st, 200)
            self.assertEqual(len(r["items"]), 40)
            self.assertTrue(all(i["k"].startswith("box-main:~f#") and not i.get("ts") and not i.get("sz") for i in r["items"]), sort)  # the cold page: no index yet
            env.warm()  # the committed warm snapshot, before page 2 is asked for
            rows = list(r["items"])
            pages = 1
            while r.get("next"):
                st, r = env.api(FOLDERS_API + "?loc=%s&path=Big&sort=%s&n=40&after=%s" % (lid, sort, r["next"]))
                self.assertEqual(st, 200, r)
                self.assertFalse(r.get("reset"), sort)
                rows += r["items"]
                pages += 1
            self.assertEqual(pages, 8)
            names = [path_of(i["k"]).rsplit("/", 1)[1] for i in rows]
            self.assertEqual(len(set(names)), 320)
            self.assertEqual(names, sorted(names, reverse=(sort == "za")), sort)  # cold filename order, descending only for za
            if sort in ("new", "old", "az"):
                self.assertEqual(names, sorted(names), sort)
            # a fresh chain after the warm-up is the warm order
            st, r2 = env.api(FOLDERS_API + "?loc=%s&path=Big&sort=%s&n=40" % (lid, sort))
            self.assertTrue(r2["items"][0].get("ts"), sort)


if __name__ == "__main__":
    unittest.main()

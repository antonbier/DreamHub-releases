# -*- coding: utf-8 -*-
# T2 scenario 8 (P1): negotiation and the cap of the legacy Recordings page. docs/REVIEW_TV_TESTPLAN.md, point 8.
import json
import os
import unittest

from common import *  # noqa: F401,F403
from test_t2_p0_trash import applies, lines_of, open_trash_menu  # noqa: F401
from test_t2_p0_walk import disk_files  # noqa: F401

PAGES = "/api/v1/tv/pages"
HS_NEW = net.HANDSHAKE.decode("ascii")
HS_OLD = HS_NEW.replace(",folders", "")
BASE = 1700000000


def pages(env, hs, role="admin"):
    st, r = env.backend.call("GET", PAGES, token=env.backend.admin if role == "admin" else env.backend.viewer, headers={"X-DreamHub-TV": hs} if hs else {})
    assert st == 200, (st, r)
    return r


def summary(r):
    return [(p["id"], p.get("tabs")) for p in r["pages"]]


@needs_backend
class Negotiation(Case):
    def test_old_new_old_answer_the_same_old_shape_and_the_new_one_has_no_separate_page(self):
        env = self.fresh()
        for role in ("admin", "viewer"):
            old1 = pages(env, HS_OLD, role)
            new = pages(env, HS_NEW, role)
            old2 = pages(env, HS_OLD, role)
            self.assertEqual(old1, old2, role)  # a new plugin in between changed nothing for the old one
            ids = [p["id"] for p in old1["pages"]]
            self.assertIn("recordings", ids, role)
            tabs = [p["tabs"] for p in old1["pages"] if p["id"] == "mediathek"][0]
            self.assertEqual(tabs, ["films", "series", "continue", "watchlist"], role)  # `discover` only where allowed (not in this setup)
            self.assertNotIn("discover", old1, role)
            self.assertNotIn("recordings", [p["id"] for p in new["pages"]], role)
            tabs = [p["tabs"] for p in new["pages"] if p["id"] == "mediathek"][0]
            self.assertEqual(tabs, ["recordings", "films", "series", "continue", "watchlist"], role)
            self.assertNotIn("discover", new, role)  # the flag only where the profile may open Discovery
            # a plugin that lacks one of the other blocks gets the old answer, too
            self.assertEqual(pages(env, HS_NEW.replace("grid,", ""), role), pages(env, HS_OLD.replace("grid,", ""), role), role)
            self.assertEqual(pages(env, HS_NEW.replace("states,", ""), role), pages(env, HS_OLD.replace("states,", ""), role), role)
        # the plugin's own handshake is what the backend answers the new shape to
        box, n = env.new_net("admin")
        got = []
        n.pages(got.append)
        self.assertEqual(summary(got[0].data), summary(pages(env, HS_NEW)))
        navigation.apply_answer(got[0].data)
        self.assertIsNone(navigation.page("recordings"))
        self.assertEqual(navigation.page("mediathek")["tabs"][0], "recordings")


@needs_backend
class LegacyCap(Case):
    def test_the_cap_total_unmatched_and_the_twin_group(self):
        env = self.fresh()
        st, r = env.api("/api/v1/library/tv/recordings")
        self.assertEqual((st, r["total"], len(r["items"])), (200, 781, 300))
        paths = [path_of(i["k"]) for i in r["items"]]
        self.assertEqual(len(set(paths)), 300)
        js = []
        for pth in paths:
            rel = os.path.relpath(pth, env.T)
            js.append(os.path.getsize(pth) - 1048576)
        # j = 747..741 (Loose dated), 740, 739 (Twins), 344..320 (Orbit dated), 319..54 (Big): descending, no gap
        self.assertEqual(js, list(range(747, 738, -1)) + list(range(344, 53, -1)))
        box, p = env.recordings_page()
        self.assertEqual(p.tab_id(), "all") if callable(getattr(p, "tab_id", None)) else None
        p.set_tab(0)
        self.assertEqual(len(p.list.entries), 7)  # Not matched: the seven dated ones, the global cap unchanged
        p.set_tab(1)
        names = titles(p)
        i = [n for n in names if n.startswith("Twin")]
        self.assertEqual(len(i), 1)
        go(p, "up", 400)
        go(p, "down", [n.startswith("Twin") for n in names].index(True))
        n_calls = len(box.log)
        p.key("play")  # a group: inert
        self.assertEqual(len([e for e in box.log[n_calls:] if e.method == "POST"]), 0)
        self.assertEqual(env.backend.plays(), [])
        p.key("ok")
        grp = titles(p)
        self.assertEqual(len(grp), 2)
        ks = [d["k"] for d in [e.data for e in p.list.entries]]
        self.assertEqual(sorted(path_of(k) for k in ks), sorted([env.path("movie/A/Twin.ts"), env.path("nas/B/Twin.ts")]))
        # one trash through the page: 299 of 780 locally
        on_a = [i for i, e in enumerate(p.list.entries) if path_of(e.data["k"]).endswith("movie/A/Twin.ts")][0]
        go(p, "down", on_a)
        open_trash_menu(p)
        pl = take(p)
        deliver(p, pl, press(pl, "green"))
        self.assertEqual(len(applies(box)), 1)
        self.assertFalse(exists(env, "movie/A/Twin.ts"))
        self.assertEqual((p.total, len(p.items)), (780, 299))

    def test_the_cut_with_only_270_dated_keeps_all_dated_and_fills_with_30_distinct_undated(self):
        env = self.fresh(warm=False)
        # all but the newest 270 starts become zero (rewriting the meta of the others), then the backend reads the tree afresh
        metas = []
        for root, _, files in os.walk(env.T):
            for f in files:
                if f.endswith(".ts.meta"):
                    metas.append(os.path.join(root, f))
        dated = []
        for m in metas:
            with open(m, "rb") as fh:
                lines = fh.read().decode("utf-8").split("\n")
            if int(lines[3]) > 0:
                dated.append((int(lines[3]), m, lines))
        dated.sort(reverse=True)
        self.assertEqual(len(dated), 354)
        for _, m, lines in dated[270:]:
            lines[3] = "0"
            with open(m, "wb") as fh:
                fh.write("\n".join(lines).encode("utf-8"))
        env.restart()
        env.warm()
        st, r = env.api("/api/v1/library/tv/recordings")
        self.assertEqual((r["total"], len(r["items"])), (781, 300))
        paths = [path_of(i["k"]) for i in r["items"]]
        self.assertEqual(len(set(paths)), 300)
        want_dated = set(os.path.splitext(m)[0] for _, m, _ in dated[:270])
        self.assertTrue(want_dated <= set(paths))
        self.assertEqual(len([i for i in r["items"] if i.get("ts")]), 270)
        self.assertEqual(len([i for i in r["items"] if not i.get("ts")]), 30)
        # T4b-03: the 30 undated are real recordings of this tree, indexed (never a `~f` fallback row), none of them a dated one
        undated = [path_of(i["k"]) for i in r["items"] if not i.get("ts")]
        on_disk = set(p for p in disk_files(env) if p.endswith(".ts"))
        self.assertTrue(set(undated) <= on_disk, sorted(set(undated) - on_disk))
        self.assertFalse(set(undated) & want_dated)
        self.assertEqual([i["k"] for i in r["items"] if ":~f#" in i["k"]], [])


if __name__ == "__main__":
    unittest.main()

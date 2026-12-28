# -*- coding: utf-8 -*-
# T2 scenario 4 (P0): exact identity and rights. docs/REVIEW_TV_TESTPLAN.md, point 4.
import os
import unittest
import urllib.parse

from common import *  # noqa: F401,F403

PLAY = "/api/v1/library/tv/play"
SEEN = "/api/v1/library/tv/seen"
TRASH = "/api/v1/library/tv/trash/plan"


def into(p, *names):
    """OK on the folder rows with these names (a location first), one level each."""
    for n in names:
        i = [t.rstrip(" /") for t in titles(p)].index(n)
        go(p, "up", 400)
        go(p, "down", i)
        go(p, "ok")


def on(p, title):
    """Moves the cursor onto the row with that title (from the top of the folder)."""
    go(p, "up", 400)
    for _ in range(400):
        c = p.current()
        if c and (c.get("t") == title or c.get("name") == title):
            return c
        go(p, "down")
    raise AssertionError("no row " + title)


def key_of(env, rel):
    return "box-main:~f#" + env.path(rel)


@needs_backend
class Identity(Case):
    def test_play_goes_to_exactly_that_file_with_the_right_player(self):
        env = self.fresh(extras=("extras_upper",))
        box, p = env.folders_page()
        into(p, "movie", "A")
        on(p, "Twin")
        self.assertEqual(p.current()["k"].split("#", 1)[1], env.path("movie/A/Twin.ts"))
        go(p, "ok")
        go(p, "back"), go(p, "back")
        into(p, "nas", "B")
        on(p, "Twin")
        go(p, "ok")
        go(p, "back"), go(p, "back")
        into(p, "movie", "Clips")
        on(p, "One"), go(p, "ok")
        on(p, "Two"), go(p, "ok")
        self.assertEqual([r for r, _ in env.backend.plays()], [
            "1:0:0:0:0:0:0:0:0:0:" + env.path("movie/A/Twin.ts"),
            "1:0:0:0:0:0:0:0:0:0:" + env.path("nas/B/Twin.ts"),
            "4097:0:0:0:0:0:0:0:0:0:" + env.path("movie/Clips/One.mp4"),
            "4097:0:0:0:0:0:0:0:0:0:" + env.path("movie/Clips/Two.mkv")])
        starts = [s for _, s in env.backend.plays()]
        self.assertEqual(starts[0], 2640000)  # Twin A stopped at 2,640 s (the cut list's resume mark, 237600000 / 90000)
        self.assertEqual(starts[1:], [0, 0, 0])

    def test_blue_restart_sends_start_zero_and_plays_from_the_beginning(self):
        env = self.fresh()
        box, p = env.folders_page()
        into(p, "movie", "A")
        on(p, "Twin")
        go(p, "blue")
        choose(p, "Start from the beginning")
        post = [e for e in box.log if e.path == PLAY][-1]
        self.assertEqual(post.body, {"key": p.current()["k"], "start": 0})
        self.assertEqual(env.backend.plays()[-1][1], 0)

    def test_covers_belong_to_their_own_file(self):
        env = self.fresh()
        a, b = env.row_of("movie/A/Twin.ts"), env.row_of("nas/B/Twin.ts")
        e1 = [i for i in walk(env, "movie", "Series/Orbit/S01", n=60)[1] if i["k"].endswith("/e001.ts")][0]
        e0 = [i for i in walk(env, "movie", "Series/Orbit/S01", n=60)[1] if i["k"].endswith("/e000.ts")][0]
        self.assertNotEqual(a["i"], b["i"])
        self.assertNotIn("i", e0)  # no art beside e000
        pics = {}
        for n, row in (("a", a), ("b", b), ("e1", e1)):
            st, body = env.api(row["i"], raw=True)
            self.assertEqual(st, 200, n)
            pics[n] = body
        self.assertEqual(pics["a"], pics["e1"])  # the same red JPEG, scaled the same
        self.assertNotEqual(pics["a"], pics["b"])  # B's picture is the blue PNG
        # (the colour itself is not decoded here: red = identical to the red JPEG of Orbit e001, blue = the other one)

    def test_green_twice_marks_seen_then_unseen_for_exactly_that_key(self):
        env = self.fresh()
        box, p = env.folders_page()
        into(p, "nas", "B")
        b = on(p, "Twin")
        self.assertEqual(b.get("w", 0), 0)
        go(p, "green")
        go(p, "green")
        posts = [e for e in box.log if e.path == SEEN]
        self.assertEqual([e.body for e in posts], [{"keys": [b["k"]], "seen": True}, {"keys": [b["k"]], "seen": False}])
        a = env.row_of("movie/A/Twin.ts")
        self.assertEqual((a["w"], a["p"]), (1, 50))  # A is unchanged

    def test_rights_trash_only_for_lower_case_ts_and_only_for_the_admin(self):
        env = self.fresh(extras=("extras_upper",))
        for role, want in (("admin", True), ("viewer", False)):
            _, items = walk(env, "movie", "Clips", role=role)[0:2]
            acts = dict((i["k"].rsplit("/", 1)[1], i["a"]) for i in items)
            self.assertNotIn("trash", acts["Clip.TS"], role)
            self.assertNotIn("trash", acts["One.mp4"], role)
            self.assertNotIn("trash", acts["Two.mkv"], role)
            a = env.row_of("movie/A/Twin.ts")
            if role == "viewer":
                st, r = env.api(FOLDERS_API + "?loc=%s&path=A" % env.loc("movie"), role)
                a = r["items"][0]
            self.assertEqual("trash" in a["a"], want, role)
            self.assertIn("play", a["a"])
            self.assertIn("seen", a["a"])
        # the page: BLUE has no trash for the viewer and nothing for Clip.TS, the plan is denied and gives no token
        box, p = env.folders_page("viewer")
        into(p, "movie", "A")
        on(p, "Twin")
        go(p, "blue")
        self.assertNotIn("Move to the trash", take(p).lines)
        st, r = env.api(TRASH, "viewer", "POST", {"keys": [env.row_of("movie/A/Twin.ts")["k"]]})
        self.assertIn(st, (401, 403))
        self.assertNotIn("token", r or {})
        box, p = env.folders_page("admin")
        into(p, "movie", "Clips")
        on(p, "Clip.TS")
        go(p, "blue")
        self.assertNotIn("Move to the trash", take(p).lines)
        st, r = env.api(TRASH, "admin", "POST", {"keys": [key_of(env, "movie/Clips/Clip.TS")]})
        self.assertNotEqual(st, 200)
        self.assertTrue(exists(env, "movie/Clips/Clip.TS"))


@needs_backend
class RawNames(Case):
    """a\\xff.ts and a\\ufffd.ts, d\\xff/ and d\\ufffd/: the JSON cannot carry the first of each pair, so it is never listed or reachable."""

    def setUp(self):
        self.env = self.fresh(extras=("extras_bad",))

    def test_az_walk_with_one_row_a_page(self):
        env = self.env
        lid = env.loc("movie")
        seen, after, total = [], "", None
        for _ in range(10):
            st, r = env.api(FOLDERS_API + "?loc=%s&path=Bad&sort=az&n=1%s" % (lid, after))
            self.assertEqual(st, 200, r)
            total = r["total"]
            seen += [f["name"] for f in r["folders"]] + [i["k"].rsplit("/", 1)[1] for i in r["items"]]
            if not r.get("next"):
                break
            after = "&after=" + r["next"]
        self.assertEqual(total, 3)
        self.assertEqual(seen, [u"d�", u"a�.ts", u"z.ts"])

    def test_the_valid_look_alike_and_the_raw_one_are_different_paths(self):
        env = self.env
        lid = env.loc("movie")
        st, r = env.api(FOLDERS_API + "?loc=%s&path=Bad/d%%FF" % lid)
        self.assertEqual(st, 404, r)
        st, r = env.api(FOLDERS_API + "?loc=%s&path=Bad/d%%EF%%BF%%BD" % lid)
        self.assertEqual(st, 200, r)
        self.assertEqual([i["k"].rsplit("/", 1)[1] for i in r["items"]], ["x.ts"])
        self.assertEqual(os.path.getsize(os.path.join(env.T, "movie/Bad/d�/x.ts")), 14)  # the valid one's file, not the raw one's (12 bytes)
        for raw in ("a%FF.ts", "d%FF/x.ts"):  # recinfo and play of a raw name: 404
            k = "box-main:~f#" + env.path("movie/Bad/") + raw
            st, r = env.api(RECINFO_API + "?k=" + urllib.parse.quote(k, safe="%/:#") .replace("#", "%23"))
            self.assertEqual(st, 404, raw)
            st, r = env.api(PLAY, "admin", "POST", {"key": k})
            self.assertEqual(st, 404, raw)

    def test_hidden_and_linked_files_are_neither_listed_nor_playable(self):
        env = self.env
        fo, items, _ = walk(env, "movie", "Bad")
        names = [f["name"] for f in fo] + [i["k"].rsplit("/", 1)[1] for i in items]
        for gone in ("Link", "link.ts", ".hide.ts", ".dir", "old.ts.trash", "note.txt"):
            self.assertNotIn(gone, names)
        for rel in ("movie/Bad/link.ts", "movie/Bad/.hide.ts", "movie/Bad/.dir/x.ts", "movie/Bad/Link/x.ts", "movie/Bad/old.ts.trash", "movie/Bad/note.txt", "out/x.ts"):
            st, r = env.api(PLAY, "admin", "POST", {"key": key_of(env, rel)})
            self.assertEqual(st, 404, rel)
        self.assertEqual(env.backend.plays(), [])
        st, r = env.api(FOLDERS_API + "?loc=%s&path=Bad/Link" % env.loc("movie"))
        self.assertNotEqual(st, 200)


@needs_backend
class LocationChanges(Case):
    def test_a_primed_key_stops_working_when_its_location_leaves_the_configuration(self):
        # T4b-02: this restarts the backend, which clears the roots cache, so it proves the persistent state only (a key does not
        # outlive its location after a restart). R2-03, the change *inside* a running process within the cache window, is proven
        # by backend/internal/hubs/media_folder_read_test.go TestFolderFile_RemovedLocationAuthorizesNothing; the harness has no
        # in-process location change.
        env = self.fresh(extras=("extras_upper",))
        k = key_of(env, "movie/Clips/One.mp4")
        st, r = env.api(PLAY, "admin", "POST", {"key": k})
        self.assertEqual(st, 200)
        env.restart(["nas"])  # the location is no longer configured; the disk is intact
        self.assertTrue(exists(env, "movie/Clips/One.mp4"))
        st, r = env.api(PLAY, "admin", "POST", {"key": k})
        self.assertEqual(st, 404)
        self.assertEqual(env.backend.plays(), [])

    def test_a_location_replaced_by_a_link_is_offline_and_nothing_is_read_through_it(self):
        for ancestor in (False, True):
            env = self.fresh(extras=("extras_upper",))
            k = key_of(env, "movie/Clips/One.mp4")
            lid = env.loc("movie")
            os.makedirs(env.path("sib"))
            if not ancestor:
                os.rename(env.path("movie"), env.path("sib/movie_real"))
                os.symlink(env.path("sib/movie_real"), env.path("movie"))
            else:  # a linked ancestor: T/up -> sibling, and the location is T/up/movie
                os.makedirs(env.path("sib/up_real"))
                os.rename(env.path("movie"), env.path("sib/up_real/movie"))
                os.symlink(env.path("sib/up_real"), env.path("up"))
                env.restart(["up/movie", "nas"])
                lid = env.loc("movie") if False else [l["id"] for l in env.api(FOLDERS_API)[1]["locations"] if l["name"] == "movie"][0]
                k = "box-main:~f#" + env.path("up/movie/Clips/One.mp4")
            st, r = env.api(FOLDERS_API)
            self.assertEqual(st, 200)
            states = dict((l["id"], l["state"]) for l in r.get("locations", []))
            self.assertNotEqual(states.get(lid), "ok", (ancestor, states))
            st, r = env.api(FOLDERS_API + "?loc=%s" % lid)
            self.assertEqual(st, 400, (ancestor, r))
            st, r = env.api(PLAY, "admin", "POST", {"key": k})
            self.assertEqual(st, 404, ancestor)
            self.assertEqual(env.backend.plays(), [], ancestor)


if __name__ == "__main__":
    unittest.main()

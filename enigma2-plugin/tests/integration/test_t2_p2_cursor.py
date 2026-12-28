# -*- coding: utf-8 -*-
# T2 scenario 10 (P2): cursor boundaries. docs/REVIEW_TV_TESTPLAN.md, point 10.
import base64
import json
import os
import unittest
import urllib.parse

from common import *  # noqa: F401,F403
from test_t2_p0_identity import on  # noqa: F401


def b64(raw):
    return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")


def unb64(s):
    return base64.urlsafe_b64decode(s + "=" * (-len(s) % 4))


def q(env, loc, path="", extra=""):
    return env.api(FOLDERS_API + "?loc=%s&path=%s%s" % (loc, urllib.parse.quote(path, safe="/"), extra))


@needs_backend
class Cursors(Case):
    def test_page_sizes_and_cursor_binding(self):
        env = self.fresh(extras=())
        movie, nas = env.loc("movie"), env.loc("nas")
        st, r = q(env, movie, "Big")
        self.assertEqual(len(r["items"]), 40)  # the default
        st, r = q(env, movie, "Big", "&n=100")
        self.assertEqual(len(r["items"]) + len(r["folders"]), 60)  # capped
        st, r = q(env, movie, "Big", "&n=40")
        nxt = r["next"]
        for what, extra in (("loc", "&loc=%s" % nas), ("path", ""), ("sort", "&sort=old")):
            if what == "loc":
                st, r2 = env.api(FOLDERS_API + "?loc=%s&path=Big&n=40&after=%s" % (nas, nxt))
            elif what == "path":
                st, r2 = q(env, movie, "Loose", "&n=40&after=" + nxt)
            else:
                st, r2 = q(env, movie, "Big", "&n=40&sort=old&after=" + nxt)
            self.assertEqual((st, r2["error"]["code"]), (400, "invalid_cursor"), what)
        # the box: a cursor that names another box (rewrite the "b" field)
        doc = json.loads(unb64(nxt))
        doc["b"] = "box-other"
        st, r2 = q(env, movie, "Big", "&n=40&after=" + b64(json.dumps(doc).encode("utf-8")))
        self.assertEqual((st, r2["error"]["code"]), (400, "invalid_cursor"))
        # several locations: no loc with a cursor or a path
        st, r2 = env.api(FOLDERS_API + "?path=Big")
        self.assertEqual((st, r2["error"]["code"]), (400, "invalid_path"))
        st, r2 = env.api(FOLDERS_API + "?after=" + nxt)
        self.assertEqual((st, r2["error"]["code"]), (400, "invalid_cursor"))
        # bad paths, even for an unknown (offline) location: the syntax is looked at first
        for bad in ("../bad", "a/../b", ".hidden", "a/.hid/b", "/abs", "a//b", "a/", "a/./b"):
            for loc in (movie, "rdeadbeef"):
                st, r2 = q(env, loc, bad)
                self.assertEqual((st, r2["error"]["code"]), (400, "invalid_path"), (bad, loc))

    def test_a_cursor_is_accepted_up_to_4096_characters_and_refused_beyond(self):
        env = self.fresh()
        movie = env.loc("movie")
        st, r = q(env, movie, "Big", "&n=40")
        raw = r["next"]
        doc = unb64(raw)
        for target, want in ((3072, 200), (3073, 400)):
            padded = doc + b" " * (target - len(doc))
            cur = b64(padded)
            self.assertEqual(len(cur), 4096 if target == 3072 else 4098)
            st, r2 = q(env, movie, "Big", "&n=40&after=" + cur)
            self.assertEqual(st, want, target)
            if want == 400:
                self.assertEqual(r2["error"]["code"], "invalid_cursor")

    def test_the_deepest_legal_folders_and_the_boundary_beyond(self):
        env = self.fresh(warm=False)
        movie = env.loc("movie")
        deep = "/".join(["d" * 250] * 8 + ["e" * 40])
        self.assertEqual(len(deep.encode()), 2048)
        os.makedirs(env.path("movie/" + deep))
        for name in ("<" * 250 + "1.ts", "<" * 250 + "2.ts"):
            with open(env.path("movie/" + deep + "/" + name), "wb") as f:
                f.write(b"x")
        shallow = "/".join(["x"] * 32)
        os.makedirs(env.path("movie/" + shallow))
        env.restart()
        env.warm()
        movie = env.loc("movie")
        seen, after = [], ""
        for _ in range(5):
            st, r = q(env, movie, deep, "&sort=az&n=1" + after)
            self.assertEqual(st, 200, r)
            seen += [i["k"].rsplit("/", 1)[1] for i in r["items"]]
            if r.get("next"):
                self.assertLessEqual(len(r["next"]), 4096)
                after = "&after=" + r["next"]
            else:
                break
        self.assertEqual(seen, ["<" * 250 + "1.ts", "<" * 250 + "2.ts"])
        st, r = q(env, movie, shallow)
        self.assertEqual(st, 200)  # 32 levels deep: still readable
        # a child y beyond both limits is listed with boundary, OK explains without a request, a direct request is refused
        os.makedirs(env.path("movie/" + deep + "/y"))
        os.makedirs(env.path("movie/" + shallow + "/y"))
        for path in (deep, shallow):
            st, r = q(env, movie, path)
            self.assertEqual(st, 200)
            self.assertTrue([f for f in r["folders"] if f["name"] == "y"][0].get("boundary"), path[:10])
            st, r = q(env, movie, path + "/y")
            self.assertEqual((st, r["error"]["code"]), (400, "invalid_path"))
        # the page: OK on a boundary folder explains without a request
        box, p = env.folders_page(start=False)
        p.loc, p.path = movie, shallow
        p._fetch_top()
        n = len(box.log)
        on(p, "y")
        go(p, "ok")
        self.assertEqual(len(box.log), n)
        d = take(p)
        self.assertEqual((d.kind, d.title), ("message", "Folder"))
        self.assertIn("too deep", lines_of(d)[0])


def lines_of(d):
    return [l.text() if hasattr(l, "text") else l for l in d.lines]


if __name__ == "__main__":
    unittest.main()

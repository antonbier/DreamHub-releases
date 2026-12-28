# -*- coding: utf-8 -*-
# T2 scenario 6 (P1): late reads, anchors and visits. docs/REVIEW_TV_TESTPLAN.md, point 6.
import os
import unittest

from common import *  # noqa: F401,F403
from test_t2_p0_identity import on  # noqa: F401


def enter(p, name):
    i = [t.rstrip(" /") for t in titles(p)].index(name)
    go(p, "up", 400)
    go(p, "down", i)
    go(p, "ok")


def rows_requests(box):
    return box.folders()


@needs_backend
class LateReads(Case):
    def test_keys_during_a_pending_child_read_do_nothing_and_a_stale_child_never_replaces_the_parent(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")  # movie
        go(p, "down", 2)
        sel = dict(p.current())
        posts = len([e for e in box.log if e.method == "POST"])
        box.hold = True
        go(p, "ok")  # the child's read goes out, its reply is held
        self.assertTrue(p.loading)
        for k in ("down", "down", "ok", "play", "green", "blue", "yellow", "info"):
            go(p, k)
            self.assertTrue(p.loading, k)
            self.assertIsNone(take(p), k)
        self.assertEqual(len([e for e in box.log if e.method == "POST"]), posts)  # no action started
        self.assertIsNone(p.cover_ref())
        go(p, "back")  # EXIT: back to the parent (its read is held, too)
        parent_reply, child_reply = box.queue[1], box.queue[0]
        box.queue[:] = [parent_reply, child_reply]  # the parent first, then the stale child
        box.release(2)
        self.assertEqual(p.path, "")
        self.assertEqual(p.current().get("key") or p.current().get("k"), sel.get("key") or sel.get("k"))

    def test_a_folder_removed_after_the_listing_answers_404_and_exit_goes_one_level_up(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        i = [t.rstrip(" /") for t in titles(p)].index("Empty")
        go(p, "down", i)
        os.rmdir(env.path("movie/Empty"))
        go(p, "ok")
        self.assertEqual(box.folders()[-1].status, 404)
        self.assertIsNotNone(p.state)
        go(p, "back")
        self.assertEqual((p.path, p.loc is not None), ("", True))
        self.assertNotIn("Empty", [t.rstrip(" /") for t in titles(p)] if titles(p) and titles(p)[0] != "Nothing here" else [])

    def test_a_forward_walk_holds_at_most_four_pages_and_sixteen_details(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        enter(p, "Big")
        for _ in range(153):
            p.key("down")
        box.hold = True
        p.key("down")
        go(p, "prevPage", 19)
        k = p.current()["k"]
        box.release(len(box.queue))
        self.assertEqual(p.current()["k"], k)  # the selection immediately before the release survives it
        self.assertLessEqual(len(p.pages), 4)
        self.assertLessEqual(len(p.list.entries), 160)
        self.assertLessEqual(len(p._infos), 16)

    def test_a_backward_walk_the_same(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        enter(p, "Big")
        for _ in range(200):
            p.key("down")
        box.hold = True
        go(p, "up", 116)
        go(p, "nextPage", 20)
        k = p.current()["k"]
        box.release(len(box.queue))
        self.assertEqual(p.current()["k"], k)
        self.assertLessEqual(len(p.pages), 4)
        self.assertLessEqual(len(p.list.entries), 160)
        self.assertLessEqual(len(p._infos), 16)

    def test_closing_with_replies_pending_leaves_nothing_behind(self):
        env = self.fresh()
        box, p = env.folders_page()
        go(p, "ok")
        enter(p, "Big")
        box.hold = True
        go(p, "down", 30)
        p.key("info")
        p.key("blue")
        self.assertTrue(box.queue)
        p.close()
        box.flush()
        self.assertEqual((p.list.entries, p.pages, p._infos, p.dialog, p.actions.dialog, p.state), ([], [], {}, None, None, None))
        self.assertIsNone(take(p))


@needs_backend
class Anchors(Case):
    def doors_55(self, env):
        box, p = env.folders_page()
        go(p, "ok")
        enter(p, "Doors")
        go(p, "down", 55)
        self.assertEqual(p.current()["name"], "D055")
        return box, p

    def test_visit_restore_and_exit_twice_comes_back_through_child_to_d055(self):
        env = self.fresh()
        box, p = self.doors_55(env)
        go(p, "ok")  # into D055 (its only row is Child)
        self.assertEqual(p.path, "Doors/D055")
        state = visit.capture(p)
        p.close()
        box2, p2 = env.folders_page(start=False)
        visit.start(p2, state)
        self.assertEqual((p2.path, p2.current()["name"]), ("Doors/D055", "Child"))
        go(p2, "ok")
        self.assertEqual(p2.path, "Doors/D055/Child")
        go(p2, "back")
        self.assertEqual(p2.current()["name"], "Child")
        go(p2, "back")
        self.assertEqual((p2.path, p2.current()["name"]), ("Doors", "D055"))

    def test_the_folder_removed_while_inside_lands_exit_on_a_neighbour(self):
        env = self.fresh()
        box, p = self.doors_55(env)
        go(p, "ok")
        os.rmdir(env.path("movie/Doors/D055/Child"))
        os.rmdir(env.path("movie/Doors/D055"))
        go(p, "back")
        self.assertIn(p.current()["name"], ("D054", "D056"))

    def test_two_real_400s_on_an_anchored_exit_give_one_cursorless_restart_and_no_loop(self):
        env = self.fresh()
        box, p = self.doors_55(env)
        go(p, "ok")
        n = len(box.folders())
        box.corrupt_after = True  # every continuation the plugin sends reaches the backend broken: real 400 invalid_cursor
        go(p, "back")
        asked = box.folders()[n:]
        self.assertEqual([("after=" in e.query, e.status) for e in asked], [(True, 400), (False, 200), (True, 400)])  # two real 400s, one restart without a cursor
        box.corrupt_after = False
        n = len(box.folders())
        self.assertEqual((p.path, p.loading, p.state), ("Doors", False, None))  # settled at the top of the folder: no loop, no error
        go(p, "down")
        self.assertEqual(len(box.folders()), n)


if __name__ == "__main__":
    unittest.main()

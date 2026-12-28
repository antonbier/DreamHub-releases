# -*- coding: utf-8 -*-
# T2 scenario 3 (P0): no accidental apply. docs/REVIEW_TV_TESTPLAN.md, point 3. Every case has its own copy of T.
import os
import unittest

from common import *  # noqa: F401,F403


def twin_a(env, role="admin", legacy=False):
    """A fresh screen on Twin A with the side lookup of the row held (the test releases it). `legacy`: the old Recordings page."""
    if legacy:
        return legacy_twin(env, role)
    box, p = env.folders_page(role)
    go(p, "ok")  # the location `movie`
    box.hold = True
    go(p, "ok")  # the folder A (its listing is held until released)
    box.release()  # the listing; the side lookup of Twin goes out and stays held
    assert p.current() and p.current()["t"] == "Twin", p.current()
    return box, p


def legacy_twin(env, role):
    box, p = env.recordings_page(role)
    return box, p


def lines_of(d):
    return [l.text() if hasattr(l, "text") else l for l in d.lines]


def applies(box):
    return [e for e in box.log if e.method == "POST" and e.path.startswith("/api/v1/plans/") and e.path.endswith("/apply")]


def plans(box):
    return [e for e in box.log if e.method == "POST" and e.path == "/api/v1/library/tv/trash/plan"]


def open_trash_menu(p):
    p.key("blue")
    return choose(p, "Move to the trash")


@needs_backend
class NoAccidentalApply(Case):
    def test_plan_and_info_in_either_order_give_exactly_one_plan_and_no_details_over_it(self):
        for plan_first in (True, False):
            env = self.fresh()
            before = disk(env)
            box, p = twin_a(env)
            p.key("info")  # the side lookup is held, INFO asks for the same
            open_trash_menu(p)
            self.assertEqual(len(box.queue), 2)  # the lookup and the plan
            if plan_first:
                box.release_last()
                box.release()
            else:
                box.release()
                box.release()
            self.assertEqual(len(plans(box)), 1, plan_first)
            twin = p.current()
            self.assertEqual(plans(box)[0].body, {"keys": [twin["k"]]})
            d = take(p)
            self.assertEqual((d.kind, d.green), ("plan", "To the trash"), plan_first)
            text = u" | ".join(lines_of(d))
            self.assertIn(u"Move 1 recording to the trash", text)
            self.assertIn(u"Dreambox", text)
            self.assertIn(u"Twin", text)
            self.assertIsNone(take(p), "a Details dialog came over the preview")
            self.assertEqual((applies(box), disk(env)), ([], before))

    def test_strangers_answering_never_apply_and_the_menu_stays_usable(self):
        stranger = lambda: dialog.Dialog.message("Keys", ["x"])  # noqa: E731
        for res in ((OK, None), (OK, 0), None, (CANCEL, None)):
            env = self.fresh()
            before = disk(env)
            box, p = twin_a(env)
            box.hold = False
            box.flush()
            p.key("blue")
            menu = take(p)
            deliver(p, stranger(), res)  # an unrelated HELP / message answers while the menu is open
            self.assertEqual(plans(box), [], res)
            # the menu is usable still: its own OK on "Move to the trash" asks for the plan, once
            menu.cursor = menu.lines.index("Move to the trash")
            deliver(p, menu, menu.key("ok"))
            self.assertEqual(len(plans(box)), 1, res)
            plan = take(p)
            self.assertEqual(plan.kind, "plan")
            for r in ((OK, None), None, (CANCEL, None), (OK, 0)):  # strangers over the preview: nothing applies
                deliver(p, stranger(), r)
                self.assertEqual(applies(box), [], (res, r))
            # an own preview: OK is Cancel by default, RED and EXIT cancel too
            for keys in (("ok",), ("red",), ("back",)):
                env2 = self.fresh()
                b2, p2 = twin_a(env2)
                b2.hold = False
                b2.flush()
                open_trash_menu(p2)
                d2 = take(p2)
                self.assertEqual(d2.focus, "red")
                deliver(p2, d2, press(d2, *keys))
                self.assertEqual(applies(b2), [], keys)
                self.assertTrue(exists(env2, "movie/A/Twin.ts"))
            self.assertEqual(disk(env), before)

    def test_a_stale_green_after_a_second_preview_applies_nothing_and_the_second_applies_once(self):
        env = self.fresh()
        box, p = twin_a(env)
        box.hold = False
        box.flush()
        open_trash_menu(p)
        first = take(p)
        open_trash_menu(p)  # a second preview over the first one's page (the first dialog is still alive in the screen)
        second = take(p)
        self.assertIsNot(first, second)
        deliver(p, first, press(first, "green"))  # the stale one
        self.assertEqual(applies(box), [])
        self.assertTrue(exists(env, "movie/A/Twin.ts"))
        deliver(p, second, press(second, "green"))
        self.assertEqual(len(applies(box)), 1)

    def test_positive_control_one_apply_only_twin_a_is_trashed(self):
        env = self.fresh()
        box, p = twin_a(env)
        box.hold = False
        box.flush()
        open_trash_menu(p)
        pl = take(p)
        token = box.log[-1].json()["token"]
        deliver(p, pl, press(pl, "green"))
        ap = applies(box)
        self.assertEqual([e.path for e in ap], ["/api/v1/plans/%s/apply" % token])
        self.assertFalse(exists(env, "movie/A/Twin.ts"))
        self.assertTrue(exists(env, "movie/A/Twin.ts.trash"))
        for side in (".ts.meta", ".jpg", ".eit", ".ts.sc", ".ts.ap", ".ts.cuts"):
            self.assertTrue(exists(env, "movie/A/Twin" + side), side)
        self.assertTrue(exists(env, "nas/B/Twin.ts"))
        self.assertEqual(titles(p), ["Nothing here"])  # only A's row disappeared from the list: it held nothing else
        st, r = env.api(FOLDERS_API + "?loc=%s&path=B" % env.loc("nas"))
        self.assertEqual([it["t"] for it in r["items"]], ["Twin"])

    def test_a_failed_apply_keeps_the_row_and_the_counts(self):
        env = self.fresh()
        box, p = twin_a(env)
        box.hold = False
        box.flush()
        total = p.total
        open_trash_menu(p)
        pl = take(p)
        os.rename(env.path("movie/A/Twin.ts"), env.path("movie/A/Twin.ts.hidden"))  # the file is gone when the plan is applied
        deliver(p, pl, press(pl, "green"))
        self.assertEqual(len(applies(box)), 1)
        self.assertNotEqual(applies(box)[0].status, 200)
        self.assertEqual(p.total, total)
        self.assertEqual(titles(p)[0], "Twin")  # the row stays


@needs_backend
class LegacyRecordings(Case):
    """The same questions on the old Recordings page, inside the Twin group."""

    def twin_a_row(self, env):
        box, p = env.recordings_page()
        names = titles(p)
        go(p, "down", [n.startswith("Twin") for n in names].index(True))
        go(p, "ok")  # the group's two rows
        i = [k for k, e in enumerate(p.list.entries) if path_of(e.data["k"]).endswith("movie/A/Twin.ts")][0]
        go(p, "down", i)
        self.assertTrue(path_of(p.current()["k"]).endswith("movie/A/Twin.ts"))
        return box, p

    def test_strangers_and_cancels_apply_nothing_and_green_applies_exactly_once(self):
        stranger = lambda: dialog.Dialog.message("Keys", ["x"])  # noqa: E731
        env = self.fresh()
        before = disk(env)
        box, p = self.twin_a_row(env)
        open_trash_menu(p)
        pl = take(p)
        self.assertEqual(pl.kind, "plan")
        self.assertEqual(len(plans(box)), 1)
        for r in ((OK, None), (OK, 0), None, (CANCEL, None)):
            deliver(p, stranger(), r)
        self.assertEqual((applies(box), disk(env)), ([], before))
        for keys in (("ok",), ("red",), ("back",)):
            env2 = self.fresh()
            b2, p2 = self.twin_a_row(env2)
            open_trash_menu(p2)
            d2 = take(p2)
            deliver(p2, d2, press(d2, *keys))
            self.assertEqual(applies(b2), [], keys)
            self.assertTrue(exists(env2, "movie/A/Twin.ts"))
        deliver(p, pl, press(pl, "green"))
        self.assertEqual(len(applies(box)), 1)
        self.assertTrue(exists(env, "movie/A/Twin.ts.trash") and not exists(env, "movie/A/Twin.ts") and exists(env, "nas/B/Twin.ts"))


if __name__ == "__main__":
    unittest.main()

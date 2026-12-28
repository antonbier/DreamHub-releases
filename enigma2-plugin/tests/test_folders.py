# -*- coding: utf-8 -*-
# The page *Recordings by folder* (B-4 of docs/PLAN_TV_LIBRARY_FOLDERS.md): locations, crumbs, folders, rows, paging with bounded
# retained pages, the sort, the actions a row has, EXIT one level up, an offline location, the nearest row after a disappearance.
from __future__ import unicode_literals
import json
import os
import sys
import time
import unittest
from compat import parse_qs  # noqa: E402

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import net  # noqa: E402
from blocks import dialog  # noqa: E402
from dummy_backend import Box, Failed  # noqa: E402
from pages import descriptor, folders, visit  # noqa: E402

DESC = {"id": "folders", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/folders"}
NOW = 1790000000


def rec(i, ts=None, folder="/a", **kw):
    d = {"k": "box-main:~#%s/r%03d.ts" % (folder, i), "t": u"Sendung ä %03d" % i, "ts": (NOW - i * 3600) if ts is None else ts, "w": 0, "sz": 1000000000, "kind": "rec", "a": ["play", "seen", "trash"]}
    d.update(kw)
    return d


class FolderBox(Box):
    """The folders route over a small tree: location rAAA with folders Filme and Serien and 130 recordings at the top; rBBB (offline or not)."""

    def __init__(self, locations=2, top=130, matched=None, **kw):
        Box.__init__(self, **kw)
        self.nloc, self.top = locations, top
        self.nas_off = False
        self.files = {("rAAA", ""): [rec(i) for i in range(top)] + [rec(900 + i, ts=0) for i in range(3)],
                      ("rAAA", "Filme"): [rec(500 + i, folder="/a/Filme") for i in range(5)],
                      ("rAAA", "Serien"): []}
        self.dirs = {("rAAA", ""): ["Filme", "Serien"]}
        for f in self.files[("rAAA", "")]:  # rows of a library entry: `matched` maps a row number to its ref (the others stay `~`, in no entry)
            for i, ref in (matched or {}).items():
                if f["k"].endswith("/r%03d.ts" % i):
                    f["k"] = f["k"].replace(":~#", ":%d#" % ref)
        self.bad = None
        self.info = {}  # key -> what the index knows (recinfo sends only the fields its kind has, see FIELDS; a missing key: 404)
        self.kinds = {}  # key -> "film" | "series" for a recording of a library entry (default film); `~` and `~f` keys have their own
        self.boundary = set()  # names of folders listed with `boundary: true`
        self.epoch = 0
        self.lag = False  # hands out cursors of generation 0 whatever the epoch (a server that refuses what it just gave)
        self.reset_next = 0  # the next n continuation requests answer the first page again with `reset: true`

    FIELDS = {"film": ("t", "ts", "d", "m", "y", "g", "r"), "series": ("t", "ts", "d", "m", "e"), "unmatched": ("t", "ts"), "file": ("t",)}

    @staticmethod
    def cursor(loc, path, sort, off, epoch=0):
        """A continuation as the route builds it: bound to the location, the folder and the sort (another binding: 400 invalid_cursor);
        `epoch` stands for the generation of the server's cursors (a bump makes the cursors handed out before it unusable)."""
        return "c%d|%s|%s|%s" % (off, loc, path, sort) + ("|e%d" % epoch if epoch else "")

    def kind_of(self, k):
        return "file" if ":~f#" in k else "unmatched" if ":~#" in k else self.kinds.get(k, "film")

    def answer(self, method, path, query, body, headers):
        j = lambda d: json.dumps(d).encode("utf-8")
        if path == "/api/v1/library/tv/recinfo":
            k = parse_qs(query)["k"][0]
            if k not in self.info:
                raise Failed(404, "not_found")
            allowed = self.FIELDS[self.kind_of(k)]
            return j(dict(dict((f, v) for f, v in self.info[k].items() if f in allowed), v=1, k=k))  # never a `ch`: the index keeps no channel
        if path != "/api/v1/library/tv/folders":
            return Box.answer(self, method, path, query, body, headers)
        q = dict((k, v[0]) for k, v in parse_qs(query).items())
        if self.bad:
            raise Failed(*self.bad)
        if not q.get("loc"):
            if self.nloc > 1:
                return j({"v": 1, "box": "ONE", "sort": "new", "locations": [{"id": "rAAA", "name": "Aufnahmen", "state": "ok"}, {"id": "rBBB", "name": "NAS", "state": "offline" if self.nas_off else "ok"}], "crumbs": [], "folders": [], "items": [], "total": 2})
            q["loc"], q["path"] = "rAAA", ""
        loc, p, sort = q["loc"], q.get("path", ""), q.get("sort", "new")
        crumbs = [{"name": "Aufnahmen", "path": ""}] + ([{"name": x, "path": x} for x in [p]] if p else [])
        if loc == "rBBB":
            return j({"v": 1, "box": "ONE", "sort": sort, "loc": loc, "path": p, "crumbs": [{"name": "NAS", "path": ""}], "folders": [], "items": [], "total": 0, "state": "offline"})
        names = self.dirs.get((loc, p), [])
        files = list(self.files.get((loc, p), []))
        dated = sorted([f for f in files if f["ts"]], key=lambda f: f["ts"], reverse=(sort == "new")) if sort in ("new", "old") else sorted([f for f in files if f["ts"]], key=lambda f: f["t"], reverse=(sort == "za"))
        rows = [("d", n) for n in sorted(names)] + [("f", f) for f in dated + sorted([f for f in files if not f["ts"]], key=lambda f: f["t"])]
        off, reset = 0, False
        if q.get("after"):
            head = q["after"].split("|")[0]
            if not head[1:].isdigit() or q["after"] != self.cursor(loc, p, sort, int(head[1:]), self.epoch):  # an old or unbound cursor, or one of another folder or sort
                raise Failed(400, "invalid_cursor")
            off = int(head[1:])
            if self.reset_next > 0:  # the index changed what orders the folder: its first page again
                self.reset_next -= 1
                off, reset = 0, True
        n = int(q.get("n", 40))
        page = rows[off:off + n]
        out = {"v": 1, "box": "ONE", "sort": sort, "loc": loc, "path": p, "crumbs": crumbs, "total": len(rows),
               "folders": [dict({"id": "f" + x[1], "name": x[1], "path": (p + "/" if p else "") + x[1]}, **({"boundary": True} if x[1] in self.boundary else {})) for x in page if x[0] == "d"],
               "items": [x[1] for x in page if x[0] == "f"], "next": self.cursor(loc, p, sort, off + n, 0 if self.lag else self.epoch) if off + n < len(rows) else ""}
        if reset:
            out["reset"] = True
        return j(out)


def make(**kw):
    box = FolderBox(**kw)
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    p = folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
    p.start()
    return box, p


def calls(box):
    return [c for c in box.calls if c[1] == "/api/v1/library/tv/folders"]


def q(c):
    return dict((k, v[0]) for k, v in parse_qs(c[2]).items())


def titles(p):
    return [e.title for e in p.list.entries]


def go(p, key, times=1):
    for _ in range(times):
        p.key(key)


class Locations(unittest.TestCase):
    def test_several_locations_list_their_names_first(self):
        box, p = make()
        self.assertEqual(titles(p), ["Aufnahmen", "NAS"])
        self.assertEqual(p.heading(), u"Recordings  ›  ONE")
        self.assertEqual(q(calls(box)[0]).get("loc"), None)

    def test_one_location_goes_straight_in(self):
        box, p = make(locations=1)
        self.assertEqual(p.loc, "rAAA")
        self.assertTrue(titles(p)[0].startswith("Filme"))
        self.assertFalse(p.can_go_up())  # at the top of the only location EXIT is the screen's own

    def test_an_offline_location_says_so_and_retry_asks_again_while_the_others_work(self):
        box, p = make()
        box.nas_off = True
        p.start()
        self.assertEqual(p.list.entries[1].subtitle, "Not reachable")
        go(p, "down")
        go(p, "ok")
        self.assertEqual(titles(p), ["Not reachable"])
        self.assertEqual(p.current()["kind"], "offline")
        n = len(calls(box))
        go(p, "ok")  # retry
        self.assertEqual(len(calls(box)), n + 1)
        self.assertEqual(q(calls(box)[-1])["loc"], "rBBB")
        go(p, "back")  # back to the list: the other location is usable
        go(p, "up")
        go(p, "ok")
        self.assertTrue(titles(p)[0].startswith("Filme"))

    def test_the_request_names_the_location_by_its_stable_id_and_the_path(self):
        box, p = make()
        go(p, "ok")
        self.assertEqual((q(calls(box)[-1])["loc"], q(calls(box)[-1]).get("path", ""), q(calls(box)[-1])["n"]), ("rAAA", "", "40"))
        go(p, "ok")  # into Filme
        self.assertEqual((q(calls(box)[-1])["loc"], q(calls(box)[-1])["path"]), ("rAAA", "Filme"))
        self.assertEqual(p.heading(), u"Recordings  ›  ONE  ›  Aufnahmen  ›  Filme")


class Browsing(unittest.TestCase):
    def setUp(self):
        self.box, self.p = make(locations=1)

    def test_folders_come_first_then_recordings(self):
        t = titles(self.p)
        self.assertEqual(t[:2], ["Filme /", "Serien /"])
        self.assertTrue(t[2].startswith(u"\u2022 Sendung"))  # L1: the dot of an unseen recording
        self.assertEqual(self.p.rows()[0][1], "Folder")
        self.assertEqual(len(t), 40)  # one page

    def test_exit_goes_one_folder_up_and_the_row_is_under_the_cursor_again(self):
        self.p.key("down")
        self.p.key("ok")  # Serien (empty)
        self.assertEqual(titles(self.p), ["Nothing here"])
        self.assertTrue(self.p.can_go_up())
        self.p.key("back")
        self.assertEqual(self.p.current()["name"], "Serien")
        self.assertEqual(self.p.path, "")

    def test_exit_returns_to_a_folder_far_down_by_reading_on_until_it_is_found(self):
        box, p = make(locations=1)
        box.dirs[("rAAA", "")] = ["D%03d" % i for i in range(100)]
        box.dirs[("rAAA", "D077")] = []
        p.start()
        for _ in range(77):
            p.key("down")
        self.assertEqual(p.current()["name"], "D077")
        p.key("ok")
        self.assertEqual(p.path, "D077")
        p.key("back")
        self.assertEqual(p.current()["name"], "D077")
        self.assertEqual(p.path, "")

    def test_ok_on_a_recording_plays_exactly_that_key(self):
        self.p.key("down"), self.p.key("down")
        d = self.p.current()
        self.p.key("ok")
        plays = [c for c in self.box.calls if c[1] == "/api/v1/library/tv/play"]
        self.assertEqual(plays[-1][3]["key"], d["k"])

    def test_the_list_of_the_folder_is_empty_says_nothing_here(self):
        self.p.key("down"), self.p.key("ok")
        self.assertEqual(self.p.current()["kind"], "empty")
        self.assertEqual(self.p.colour_labels()["green"], "")

    def test_the_status_line_counts_the_entries_and_names_the_sort(self):
        self.assertEqual(self.p.status_line(), u"135 entries  ·  Newest first")


class Paging(unittest.TestCase):
    def setUp(self):
        self.box, self.p = make(locations=1, top=300)

    def test_the_next_page_is_asked_for_when_the_cursor_nears_the_end(self):
        n = len(calls(self.box))
        for _ in range(34):
            self.p.key("down")
        self.assertEqual(len(calls(self.box)), n + 1)
        self.assertEqual(q(calls(self.box)[-1])["after"], FolderBox.cursor("rAAA", "", "new", 40))
        self.assertEqual(len(self.p.list.entries), 80)

    def test_retained_pages_are_bounded_in_both_directions_and_every_row_is_reachable(self):
        seen = []
        for _ in range(400):
            self.p.key("down")
            self.assertLessEqual(len(self.p.pages), folders.MAX_PAGES)
            self.assertLessEqual(len(self.p.list.entries), folders.MAX_PAGES * folders.PAGE_SIZE)
            seen.append(self.p.current().get("k") or self.p.current().get("key"))
        self.assertEqual(self.p.list.cursor, len(self.p.list.entries) - 1)
        self.assertEqual(self.p.total, 305)
        self.assertEqual(self.p.current()["t"], u"Sendung ä 902")  # the last undated row, by name
        for _ in range(400):
            self.p.key("up")
            self.assertLessEqual(len(self.p.pages), folders.MAX_PAGES)
        self.assertEqual(self.p.list.cursor, 0)
        self.assertEqual(self.p.current()["name"], "Filme")
        self.assertEqual(self.p.dropped_front, [])

    def test_the_rows_are_never_repeated_or_skipped_while_paging(self):
        keys_ = []
        for _ in range(310):
            d = self.p.current()
            keys_.append(d.get("k") or d.get("key"))
            self.p.key("down")
        self.assertEqual(len(keys_), 310)
        self.assertEqual(len(set(keys_)), 305)

    def test_a_failing_next_page_leaves_the_rows_and_asks_again_on_the_next_move(self):
        for _ in range(33):
            self.p.key("down")
        self.box.bad = (500, "boom")
        self.p.key("down")
        self.assertIsNone(self.p.state)
        self.assertEqual(len(self.p.list.entries), 40)
        self.box.bad = None
        self.p.key("down")
        self.assertEqual(len(self.p.list.entries), 80)

    def test_a_stale_answer_after_leaving_the_folder_is_dropped(self):
        self.box.hold = True
        self.p.key("ok")  # Filme, answer on hold
        self.p.key("back")  # one up
        self.box.hold = False
        while self.box.queue:
            self.box.queue.pop().fire()  # the newest answer first, the stale one after it
        self.assertEqual(self.p.path, "")
        self.assertEqual(self.p.current()["name"], "Filme")
        self.assertEqual(self.p.total, 305)


class Sorting(unittest.TestCase):
    def setUp(self):
        self.box, self.p = make(locations=1)

    def test_yellow_opens_the_sorts_and_a_choice_reads_the_folder_again_sorted(self):
        self.p.key("yellow")
        d = self.p.take_dialog()
        self.assertEqual(d.lines, ["Newest first", "Oldest first", "A to Z", "Z to A"])
        self.p.dialog_done((dialog.OK, 1))
        self.assertEqual(q(calls(self.box)[-1])["sort"], "old")
        self.assertEqual(self.p.sort, "old")
        self.assertEqual(self.p.status_line().split(u"  ·  ")[1], "Oldest first")

    def test_a_folder_row_has_only_the_sort_in_its_menu(self):
        self.p.key("blue")
        self.assertEqual(self.p.take_dialog().lines, ["Sort", "Search"])

    def test_the_cursor_stays_on_its_row_by_path_after_a_sort_change(self):
        for _ in range(5):
            self.p.key("down")
        k = self.p.current()["k"]
        self.p._set_sort("old")
        self.assertEqual(self.p.current()["k"], k)  # the row is read again and found by its path


class Actions(unittest.TestCase):
    def setUp(self):
        self.box, self.p = make(locations=1)
        self.p.key("down"), self.p.key("down")  # first recording

    def test_blue_offers_what_the_row_has_and_the_trash_goes_through_the_preview(self):
        self.p.key("blue")
        d = self.p.take_dialog()
        self.assertEqual(d.lines, ["Play", "Mark as seen", "Move to the trash", "Sort", "Search"])
        self.p.dialog_done((dialog.OK, 2))
        trash = [c for c in self.box.calls if c[1] == "/api/v1/library/tv/trash/plan"]
        self.assertEqual(len(trash), 1)
        self.assertEqual(trash[0][3]["keys"], [self.p.current()["k"]])

    def test_a_row_without_the_trash_action_does_not_offer_it(self):
        self.box.files[("rAAA", "")][0]["a"] = ["play", "seen"]
        self.box.files[("rAAA", "")][0]["kind"] = "video"
        self.p.start(), self.p.key("down"), self.p.key("down")
        self.p.key("blue")
        d = self.p.take_dialog()
        self.assertNotIn("Move to the trash", d.lines)

    def test_green_marks_seen_and_back(self):
        k = self.p.current()["k"]
        self.p.key("green")
        self.assertEqual(self.p.current()["w"], 2)
        self.assertEqual([c for c in self.box.calls if c[1] == "/api/v1/library/tv/seen"][-1][3]["keys"], [k])
        self.p.key("green")
        self.assertEqual(self.p.current()["w"], 0)

    def test_green_on_a_folder_does_nothing(self):
        self.p.key("up"), self.p.key("up")
        n = len(self.box.calls)
        self.p.key("green")
        self.assertEqual(len(self.box.calls), n)
        self.assertEqual(self.p.colour_labels()["green"], "")

    def test_info_shows_the_details_of_a_recording_and_nothing_for_a_folder(self):
        self.p.key("info")
        d = self.p.take_dialog()
        self.assertIn(self.p.current()["t"], d.lines)
        self.p.key("up"), self.p.key("up")
        self.p.key("info")
        self.assertIsNone(self.p.take_dialog())

    def test_after_the_trash_the_cursor_takes_the_nearest_remaining_row(self):
        before = self.p.list.cursor
        k = self.p.current()["k"]
        self.p.actions._on_gone([k])
        self.assertEqual(self.p.list.cursor, before)
        self.assertNotIn(k, [e.data.get("k") for e in self.p.list.entries])
        self.assertEqual(self.p.total, 134)


class StatesAndKeys(unittest.TestCase):
    def test_a_conflict_off_the_box_is_a_state_with_retry(self):
        box = FolderBox(locations=1)
        box.bad = (409, "file_ops_unavailable")
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = folders.FoldersPage(n, DESC, lambda: None)
        p.start()
        self.assertIsNotNone(p.state)
        box.bad = None
        p.key("ok")
        self.assertIsNone(p.state)

    def test_the_cover_is_the_one_of_the_row_under_the_cursor(self):
        box, p = make(locations=1)
        self.assertIsNone(p.cover_ref())
        box.files[("rAAA", "")][0]["i"] = "/api/v1/library/image?rc=x&w=240"
        p.start(), p.key("down"), p.key("down")
        self.assertEqual(p.cover_ref(), "/api/v1/library/image?rc=x&w=240")

    def test_the_page_is_in_the_table_with_its_keys_and_a_skin(self):
        self.assertEqual(descriptor.kind_of(DESC), "folders")
        self.assertIn("listdetail", descriptor.blocks_for("folders"))
        self.assertEqual(descriptor.KEYS_PAGE["folders"], "folders")
        import keys
        for a in ("ok", "back", "yellow", "blue", "info", "green", "play"):
            self.assertIn(a, keys.PAGES["folders"])

    def test_closing_drops_the_answers_on_their_way(self):
        box = FolderBox(locations=1, hold=True)
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = folders.FoldersPage(n, DESC, lambda: None)
        p.start()
        p.close()
        box.hold = False
        box.flush()
        self.assertEqual(p.list.entries, [])


TABS = ["recordings", "films", "series"]
TDESC = dict(DESC, tabs=TABS)


def make_held(**kw):
    box = FolderBox(locations=1, **kw)
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    p = folders.FoldersPage(n, TDESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
    p.start()
    return box, p


def plays(box):
    return [c for c in box.calls if c[1].endswith("/play")]


class RoundF2Exit(unittest.TestCase):
    """R3-A1: EXIT after a failed nested read goes one level up."""

    def test_exit_after_a_failed_nested_read_goes_up(self):
        box, p = make(locations=1)
        box.bad = (500, "boom")
        p.key("ok")  # Filme
        self.assertIsNotNone(p.state)
        box.bad = None
        self.assertTrue(p.can_go_up())
        p.key("back")
        self.assertIsNone(p.state)
        self.assertEqual(p.path, "")
        self.assertEqual(p.current()["name"], "Filme")

    def test_exit_after_a_non_retryable_failure_goes_up_too(self):
        box, p = make(locations=1)
        box.bad = (403, None)
        p.key("ok")
        self.assertFalse(p.state.retry)
        box.bad = None
        p.key("back")
        self.assertIsNone(p.state)
        self.assertEqual(p.path, "")

    def test_a_failed_location_returns_to_the_list_of_locations(self):
        box, p = make(locations=2)
        box.bad = (500, "boom")
        p.key("ok")
        self.assertIsNotNone(p.state)
        box.bad = None
        p.key("back")
        self.assertIsNone(p.state)
        self.assertIsNone(p.loc)
        self.assertEqual(titles(p), ["Aufnahmen", "NAS"])

    def test_exit_at_the_top_after_a_failed_first_read_still_closes_the_screen(self):
        box = FolderBox(locations=1)
        box.bad = (500, "boom")
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = folders.FoldersPage(n, DESC, lambda: None)
        p.start()
        self.assertFalse(p.can_go_up())


class RoundF2Loading(unittest.TestCase):
    """R3-A2: a replacement read shows loading at once; the old rows do nothing."""

    def setUp(self):
        self.box, self.p = make_held()
        self.box.flush()
        self.p.key("ok") if False else None

    def _in_held(self):
        self.box.hold = True
        self.p.key("ok")  # Filme, the answer is held

    def test_the_loading_state_is_there_at_once_and_the_old_rows_are_gone(self):
        self._in_held()
        self.assertEqual(self.p.current()["kind"], "loading")
        self.assertEqual(len(self.p.list.entries), 1)
        self.assertIsNone(self.p.cover_ref())
        self.assertEqual(self.p.side()[1], u"")

    def test_ok_down_and_play_do_nothing_while_the_read_is_on_its_way(self):
        self._in_held()
        n = len(self.box.calls)
        for k in ("down", "down", "ok", "play", "green", "blue", "yellow", "info"):
            self.p.key(k)
        self.assertEqual(len(self.box.calls), n)
        self.assertEqual(plays(self.box), [])
        self.assertIsNone(self.p.take_dialog())
        self.box.hold = False
        self.box.flush()
        self.assertEqual(self.p.path, "Filme")
        self.assertEqual(len(self.p.list.entries), 5)

    def test_exit_works_while_loading_and_the_late_answer_is_dropped(self):
        self._in_held()
        self.assertTrue(self.p.can_go_up())
        self.p.key("back")
        self.box.hold = False
        self.box.flush()
        self.assertEqual(self.p.path, "")
        self.assertEqual(self.p.current()["name"], "Filme")

    def test_up_during_loading_reaches_the_tabs(self):
        self._in_held()
        self.p.key("up")
        self.assertTrue(self.p.on_tabs)

    def test_answers_in_reverse_order_leave_the_last_request(self):
        self._in_held()
        self.p.key("back")  # the root again, held
        self.p.key("down")
        self.p.key("ok")  # nothing (loading)
        self.box.queue.reverse()
        self.box.hold = False
        self.box.flush()
        self.assertEqual(self.p.path, "")
        self.assertEqual(self.p.current()["name"], "Filme")

    def test_a_prefetch_keeps_the_rows_actionable(self):
        box, p = make_held()
        for _ in range(35):
            p.key("down")
        box.hold = True
        p.key("down")
        self.assertNotEqual(p.current()["kind"], "loading")
        p.key("ok")
        self.assertEqual(len(plays(box)), 1)


class RoundF2Anchors(unittest.TestCase):
    """R3-A3: deep and vanished anchors."""

    def test_exit_from_a_directory_far_down_lands_on_it(self):
        box, p = make(locations=1)
        box.dirs[("rAAA", "")] = ["D%03d" % i for i in range(430)]
        box.dirs[("rAAA", "D400")] = []
        p.start()
        go(p, "down", 400)
        self.assertEqual(p.current()["name"], "D400")
        p.key("ok")
        p.key("back")
        self.assertEqual(p.current()["name"], "D400")
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)

    def test_a_vanished_directory_lands_on_a_neighbour(self):
        box, p = make(locations=1)
        box.dirs[("rAAA", "")] = ["D%03d" % i for i in range(90)]
        box.dirs[("rAAA", "D055")] = []
        p.start()
        go(p, "down", 55)
        self.assertEqual(p.current()["name"], "D055")
        p.key("ok")
        box.dirs[("rAAA", "")].remove("D055")
        p.key("back")
        self.assertIn(p.current()["name"], ("D054", "D056"))

    def test_a_sort_change_finds_a_row_far_down_the_other_order(self):
        box, p = make(locations=1, top=500)
        go(p, "down", 2)  # the first recording
        want = p.current()["k"]
        p._set_sort("old")
        box.flush()
        self.assertEqual(p.current()["k"], want)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)

    def test_taking_over_the_navigation_cancels_the_search(self):
        box, p = make(locations=1, top=500)
        go(p, "down", 2)
        box.hold = True
        p._set_sort("old")
        box.flush()
        p.key("down")
        self.assertIsNone(p._want)


def fresh(box):
    """A second folder screen on the same box (what a swap round trip builds)."""
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    return folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)


def round_trip(box, p):
    state = visit.capture(p)
    q = fresh(box)
    visit.start(q, state)
    box.flush()
    return q


class RoundG2Restored(unittest.TestCase):
    """N-02: a restored visit goes up through its saved parents, and the chooser keeps its sort and row."""

    def test_a_restored_root_of_several_locations_goes_back_to_the_chooser(self):
        box, p = make(locations=2)
        p.key("ok")  # Aufnahmen
        box.flush()
        q = round_trip(box, p)
        self.assertEqual((q.loc, q.path), ("rAAA", ""))
        self.assertTrue(q.can_go_up())
        q.key("back")
        box.flush()
        self.assertIsNone(q.loc)
        self.assertEqual(q.current()["key"], "l:rAAA")

    def test_a_restored_root_whose_read_failed_still_goes_back_to_the_chooser(self):
        box, p = make(locations=2)
        p.key("ok")
        box.flush()
        state = visit.capture(p)
        box.bad = (500, "boom")
        q = fresh(box)
        visit.start(q, state)
        box.flush()
        self.assertIsNotNone(q.state)
        self.assertTrue(q.can_go_up())
        box.bad = None
        q.key("back")
        box.flush()
        self.assertIsNone(q.loc)
        self.assertEqual(q.current()["key"], "l:rAAA")

    def test_the_chooser_keeps_its_sort_and_the_row_of_a_swap_round_trip(self):
        box, p = make(locations=2)
        p._set_sort("old")
        p.key("down")
        self.assertEqual(p.current()["key"], "l:rBBB")
        q = round_trip(box, p)
        self.assertEqual((q.sort, q.loc), ("old", None))
        self.assertEqual(q.current()["key"], "l:rBBB")

    def test_a_new_descent_after_a_swap_returns_each_level_to_its_own_row(self):  # N-03
        box, p = make(locations=1)
        box.dirs[("rAAA", "")] = ["D%03d" % i for i in range(90)]
        box.dirs[("rAAA", "D055")] = ["Child"]
        box.dirs[("rAAA", "D055/Child")] = []
        p.start()
        go(p, "down", 55)
        self.assertEqual(p.current()["name"], "D055")
        p.key("ok")
        box.flush()
        q = round_trip(box, p)
        self.assertEqual(q.path, "D055")
        q.key("ok")  # into Child
        box.flush()
        self.assertEqual(q.path, "D055/Child")
        q.key("back")
        box.flush()
        self.assertEqual((q.path, q.current()["name"]), ("D055", "Child"))
        q.key("back")
        box.flush()
        self.assertEqual((q.path, q.current()["name"]), ("", "D055"))

    def test_a_swap_while_the_row_is_still_searched_keeps_the_row_it_looks_for(self):  # N-04
        box, p = make(locations=1, top=500)
        go(p, "down", 2)
        want = p.current()["k"]
        box.hold = True
        p._set_sort("old")
        box.queue.pop(0).fire()  # only the first page of the new order is there; the continuation is pending
        self.assertTrue(p._want)
        self.assertEqual(visit.capture(p)["key"], folders._nav(want))
        box.hold = False
        box.queue[:] = []
        q = fresh(box)
        visit.start(q, visit.capture(p))
        box.flush()
        self.assertEqual(q.current()["k"], want)

    def test_a_cancelled_search_captures_the_row_the_person_stands_on(self):  # N-04
        box, p = make(locations=1, top=500)
        go(p, "down", 2)
        box.hold = True
        p._set_sort("old")
        box.queue.pop(0).fire()
        p.key("down")  # the person takes over
        self.assertIsNone(p._want)
        self.assertEqual(visit.capture(p)["key"], folders._entry_key(p.current()))

    def test_a_deep_restored_recording_gets_its_side_details(self):  # N-05
        box, p = make(locations=1, top=500, matched=MATCHED)
        box.info = {K0: {"m": 88}}
        box.kinds[K0] = "film"
        state = {"loc": "rAAA", "path": "", "sort": "old", "key": K0, "stack": []}
        box.hold = True
        q = fresh(box)
        visit.start(q, state)
        while box.queue:  # one answer at a time, as the network delivers them
            box.queue.pop(0).fire()
        self.assertEqual(q.current()["k"], K0)
        self.assertEqual([c for c in box.calls if c[1].endswith("/recinfo")] != [], True)
        self.assertIn(u"88 min", q.side()[1])

class RoundG2Info(unittest.TestCase):
    """N-06: INFO shares the lookup in flight, one INFO is one dialog, and a miss is not remembered as an answer."""

    def setUp(self):
        self.box = FolderBox(locations=1, matched=MATCHED)
        n = net.Net(get_page=self.box)
        n.set_token("tok-secret")
        self.p = folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
        self.p.start()

    def asked(self):
        return [parse_qs(c[2])["k"][0] for c in self.box.calls if c[1].endswith("/recinfo")]

    def test_five_infos_while_the_answer_is_on_its_way_are_one_request_and_one_dialog(self):
        self.box.info[K0] = {"d": u"Krimi"}
        self.box.kinds[K0] = "film"
        self.box.hold = True
        go(self.p, "down", 2)
        n = len(self.asked())
        go(self.p, "info", 5)
        self.assertEqual(len(self.asked()) - n, 0)  # the side lookup of this row is the one request
        self.box.hold = False
        self.box.flush()
        self.assertEqual(self.asked().count(K0), 1)
        d = self.p.take_dialog()
        self.assertIsNotNone(d)
        self.assertIsNone(self.p.take_dialog())

    def test_a_miss_is_not_kept_the_next_info_asks_again(self):
        go(self.p, "down", 2)
        self.assertEqual(self.asked(), [K0])  # the side lookup missed (404)
        self.box.info[K0] = {"d": u"jetzt da"}
        self.box.kinds[K0] = "film"
        self.p.key("info")
        self.assertEqual(self.asked(), [K0, K0])
        self.assertIn(u"jetzt da", u"\n".join(self.p.take_dialog().lines))

    def test_a_miss_does_not_start_a_retry_loop(self):
        go(self.p, "down", 2)
        self.box.flush()
        self.assertEqual(self.asked(), [K0])

    def test_closing_during_the_burst_opens_nothing(self):
        self.box.hold = True
        go(self.p, "down", 2)
        go(self.p, "info", 3)
        self.p.close()
        self.box.hold = False
        self.box.flush()
        self.assertIsNone(self.p.take_dialog())

    def test_another_dialog_opened_meanwhile_cancels_the_pending_info(self):
        self.box.info[K0] = {"d": u"Krimi"}
        self.box.kinds[K0] = "film"
        self.box.hold = True
        go(self.p, "down", 2)
        self.p.key("info")
        self.p.key("blue")
        menu = self.p.take_dialog()
        self.box.hold = False
        self.box.flush()
        self.assertIsNone(self.p.take_dialog())  # no details message above the menu


class ColdBox(FolderBox):
    """The route over a cold index: the first read lists the files without metadata (no start, a `~f` key). A continuation then meets the
    refreshed index and answers what the new order says after that cursor: nothing (N-07). A read from the top is warm."""

    stale = False

    def answer(self, method, path, query, body, headers):
        if path != "/api/v1/library/tv/folders":
            return FolderBox.answer(self, method, path, query, body, headers)
        q = dict((k, v[0]) for k, v in parse_qs(query).items())
        files = self.files[("rAAA", "")]
        head = {"v": 1, "box": "ONE", "sort": "new", "loc": "rAAA", "path": "", "crumbs": [{"name": "Aufnahmen", "path": ""}], "total": len(files), "folders": []}
        if q.get("after") and self.stale:
            return json.dumps(dict(head, items=[])).encode("utf-8")
        if not q.get("after") and not self.stale:
            return FolderBox.answer(self, method, path, query, body, headers)
        if not q.get("after"):
            cold = [dict(f, ts=0, k=f["k"].replace(":~#", ":~f#")) for f in files[:40]]
            self.cold_served = True
            return json.dumps(dict(head, items=cold, next=FolderBox.cursor("rAAA", "", "new", 40))).encode("utf-8")
        return FolderBox.answer(self, method, path, query, body, headers)


class RoundG2Identity(unittest.TestCase):
    """N-07 (plugin side): a row is followed by its box and exact path, the key only goes to the actions; a contradictory end is read again once."""

    def walk(self, p, n):
        seen = set()
        for _ in range(n):
            c = p.current()
            seen.add(folders._entry_key(c))
            p.key("down")
        return seen

    def test_a_cold_to_warm_index_does_not_hide_the_rest_of_the_folder(self):
        box = ColdBox(locations=1, top=100)
        box.dirs[("rAAA", "")] = []
        box.stale = True
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
        p.start()
        box.flush()
        self.assertEqual(len(p.list.entries), 40)
        orig = box.answer

        def answer(method, path, query, body, headers):
            if path.endswith("/tv/folders") and not parse_qs(query).get("after"):
                box.stale = False  # a read from the top meets the refreshed index
            return orig(method, path, query, body, headers)
        box.answer = answer
        seen = self.walk(p, 110)
        self.assertGreaterEqual(len(seen), 100)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)

    def test_a_row_whose_key_and_sort_class_changed_is_still_found_by_its_path(self):
        box, p = make(locations=1, top=500)
        go(p, "down", 2 + 358)
        old = p.current()
        self.assertEqual(old["k"], "box-main:~#/a/r%03d.ts" % 358)
        path = old["k"].split("#", 1)[1]
        for f in box.files[("rAAA", "")]:  # the index learned the file: a real entry, a new title and start
            if f["k"].endswith("#" + path):
                f["k"], f["t"], f["ts"] = "box-main:123#" + path, u"New", NOW + 5
        p._set_sort("az")
        box.flush()
        self.assertEqual(p.current()["t"], u"New")
        self.assertEqual(p.current()["k"], "box-main:123#" + path)  # the actions get the key the backend gave now

    def test_a_folder_that_keeps_contradicting_itself_is_read_again_only_once(self):
        box = ColdBox(locations=1, top=100)
        box.dirs[("rAAA", "")] = []
        box.stale = True  # the continuation always answers nothing
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
        p.start()
        go(p, "down", 60)
        tops = [c for c in calls(box) if not q(c).get("after")]
        self.assertEqual(len(tops), 2)  # the first read and one restart
        self.assertFalse(p.loading)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)

    def test_an_empty_end_after_pages_were_dropped_is_read_again(self):
        box, p = make(locations=1, top=300)
        go(p, "down", 170)  # pages were dropped at the front
        self.assertTrue(p.dropped_front)
        orig = box.answer
        state = {"n": 0}

        def answer(method, path, query, body, headers):
            if path.endswith("/tv/folders") and parse_qs(query).get("after") and state["n"] == 0:
                state["n"] = 1
                return json.dumps({"v": 1, "box": "ONE", "sort": "new", "loc": "rAAA", "path": "", "crumbs": [], "total": 305, "folders": [], "items": []}).encode("utf-8")
            return orig(method, path, query, body, headers)
        box.answer = answer
        go(p, "down", 30)
        self.assertGreaterEqual(len([c for c in calls(box) if not q(c).get("after")]), 2)

    def test_the_navigation_key_is_the_path_the_action_key_is_untouched(self):
        d = {"k": "box-main:~f#/a/x.ts", "kind": "rec"}
        self.assertEqual(folders._entry_key(d), folders._entry_key(dict(d, k="box-main:77#/a/x.ts")))
        self.assertNotEqual(folders._entry_key(d), folders._entry_key(dict(d, k="box-main:~f#/a/y.ts")))

    def test_a_sort_change_finds_a_row_at_the_far_end_of_a_big_folder(self):  # R3-A3 residual
        box, p = make(locations=1, top=2700)
        go(p, "down", 2)
        want = p.current()["k"]
        box.hold = True
        p._set_sort("old")
        while box.queue:  # one answer at a time
            box.queue.pop(0).fire()
        self.assertEqual(p.current()["k"], want)
        self.assertFalse(p.loading)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)

    def test_a_key_that_is_gone_lands_on_the_top_not_on_the_end_of_the_folder(self):  # R3-A3 residual
        box, p = make(locations=1, top=500)
        state = {"loc": "rAAA", "path": "", "sort": "new", "key": "box-main:~#/a/gone.ts", "stack": []}
        pg = fresh(box)
        visit.start(pg, state)
        box.flush()
        self.assertFalse(pg.loading)
        self.assertEqual(pg.list.cursor, 0)
        self.assertEqual(pg.current()["kind"], "folder")  # the first row of the folder, as a fresh visit
        self.assertLessEqual(len(pg.pages), folders.MAX_PAGES)
        tops = [c for c in calls(box) if not q(c).get("after")]
        self.assertLessEqual(len(tops), 3)


class RoundF2Restored(unittest.TestCase):
    def test_a_stack_restored_without_anchors_finds_the_row_by_its_key(self):
        box, p = make(locations=1)
        box.dirs[("rAAA", "")] = ["D%03d" % i for i in range(100)]
        box.dirs[("rAAA", "D077")] = []
        p.start()
        p._stack = [(u"rAAA", u"", u"f:D077")]  # what pages/visit.py puts back: three scalars, no anchor
        p.loc, p.path = u"rAAA", u"D077"
        p._fetch_top(want=None)
        p.key("back")
        self.assertEqual(p.current()["name"], "D077")


class RoundF2Prefetch(unittest.TestCase):
    """R3-A4: a late page never evicts the selected row."""

    def test_a_late_forward_page_after_reversal_does_not_move_the_cursor(self):
        box, p = make(locations=1, top=500)
        go(p, "down", 153)
        box.hold = True
        p.key("down")
        go(p, "prevPage", 19)
        key = p.current()["k"] if p.current().get("k") else p.current()["key"]
        box.hold = False
        box.flush()
        cur = p.current()
        self.assertEqual(cur.get("k") or cur.get("key"), key)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)

    def test_a_late_backward_page_after_moving_on_does_not_move_the_cursor(self):
        box, p = make(locations=1, top=500)
        go(p, "down", 200)
        box.hold = True
        go(p, "up", 40)
        go(p, "down", 40)
        go(p, "nextPage", 12)
        cur = p.current()
        key = cur.get("k") or cur.get("key")
        box.hold = False
        box.flush()
        cur = p.current()
        self.assertEqual(cur.get("k") or cur.get("key"), key)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)


class RoundF2Close(unittest.TestCase):
    """R3-A5: close releases the heavy state at once."""

    def test_close_releases_the_page_without_a_collection(self):
        import gc
        import weakref
        gc.disable()
        try:
            box, p = make(locations=1, top=130)
            go(p, "down", 100)
            ref = weakref.ref(p)
            p._on_change = None
            p.close()
            del p
            self.assertIsNone(ref())
        finally:
            gc.enable()

    def test_close_empties_the_heavy_containers_while_a_reply_is_outstanding(self):
        box, p = make(locations=1, top=130)
        go(p, "down", 30)
        box.hold = True
        p.key("down")
        p.close()
        self.assertEqual(p.pages, [])
        self.assertEqual(p.list.entries, [])
        self.assertEqual(p._stack, [])
        self.assertIsNone(p.dialog)
        box.hold = False
        box.flush()
        self.assertEqual(p.pages, [])


K0, K1, K2 = "box-main:123#/a/r000.ts", "box-main:124#/a/r001.ts", "box-main:125#/a/r002.ts"
MATCHED = {0: 123, 1: 124, 2: 125}  # rows of library entries: richer details are only for these (a `~` key has a title and a time, a `~f` key a title)


class RoundF2Info(unittest.TestCase):
    """R3-A6: INFO and the side panel show the details of the exact recording."""

    def setUp(self):
        self.box = FolderBox(locations=1, matched=MATCHED)
        self.box.info = {K0: {"d": u"Ein Krimi über ä", "m": 90, "g": [u"Krimi"], "y": 2019, "ch": u"ZDF"}, K1: {"d": u"zweite Folge", "e": u"S01E02"}}
        self.box.kinds = {K0: "film", K1: "series"}
        n = net.Net(get_page=self.box)
        n.set_token("tok-secret")
        self.p = folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
        self.p.start()
        self.p.key("down"), self.p.key("down")  # past the two folders: the first recording

    def test_info_shows_the_synopsis_of_the_exact_recording(self):
        self.assertEqual(self.p.current()["k"], K0)
        self.p.key("info")
        text = u"\n".join(self.p.take_dialog().lines)
        self.assertIn(u"Ein Krimi über ä", text)
        self.assertIn(u"Krimi", text)
        self.assertNotIn(u"ZDF", text)  # the route sends no channel and the plugin shows none

    def test_two_episodes_show_their_own_details(self):
        self.p.key("down")
        self.p.key("info")
        text = u"\n".join(self.p.take_dialog().lines)
        self.assertIn(u"zweite Folge", text)
        self.assertNotIn(u"Krimi", text)
        self.p.key("up")
        self.p.key("info")
        text = u"\n".join(self.p.take_dialog().lines)
        self.assertIn(u"Krimi", text)
        self.assertNotIn(u"zweite", text)

    def test_the_details_ask_for_the_exact_key(self):
        asked = [parse_qs(c[2])["k"][0] for c in self.box.calls if c[1].endswith("/recinfo")]
        self.assertEqual(asked, [K0])

    def test_an_unknown_file_falls_back_to_what_the_row_has(self):
        self.box.info = {}
        self.p.key("down"), self.p.key("down")
        self.p.key("info")
        d = self.p.take_dialog()
        self.assertIn(self.p.current()["t"], d.lines)

    def test_a_changed_selection_drops_the_late_answer(self):
        self.box.info[K2] = {"d": u"spät"}
        self.box.kinds[K2] = "film"
        self.box.hold = True
        self.p.key("down"), self.p.key("down")
        self.p.key("info")
        self.p.key("down")
        self.box.hold = False
        self.box.flush()
        self.assertIsNone(self.p.take_dialog())

    def test_a_closed_page_ignores_the_late_answer(self):
        self.box.info[K2] = {"d": u"spät"}
        self.box.kinds[K2] = "film"
        self.box.hold = True
        self.p.key("down"), self.p.key("down")
        self.p.key("info")
        self.p.close()
        self.box.hold = False
        self.box.flush()
        self.assertIsNone(self.p.take_dialog())

    def test_a_channel_in_an_answer_is_not_shown_the_route_has_none(self):
        self.p._infos[K0] = {"ch": u"ZDF", "m": 90}
        self.p._rebuild()
        self.assertIn(u"90 min", self.p.side()[1])
        self.assertNotIn(u"ZDF", self.p.side()[1])

    def test_the_side_panel_loads_the_details_of_the_row_under_the_cursor(self):
        side = self.p.side()[1]
        self.assertIn(u"Krimi", side)
        self.assertIn(u"90 min", side)


def tops(box):
    return [c for c in calls(box) if not q(c).get("after")]


def continuations(box):
    return [c for c in calls(box) if q(c).get("after")]


class RoundG2fDummy(unittest.TestCase):
    """G2f: the dummy answers like the real routes (a continuation is bound to its folder, recinfo sends the fields of the key kind)."""

    def raw(self, box, route, **params):
        """The answer's data, or the error code of a refusal."""
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        got = []
        n.get(route.encode("utf-8"), sorted(params.items()), got.append)
        return got[0].data if got[0].ok else got[0].code

    def test_a_cursor_of_another_folder_or_an_old_one_is_refused(self):
        box = FolderBox(locations=1, top=100)
        first = self.raw(box, "/api/v1/library/tv/folders", loc="rAAA", path="", n=40)
        self.assertEqual(self.raw(box, "/api/v1/library/tv/folders", loc="rAAA", path="", n=40, after=first["next"])["sort"], "new")
        self.assertEqual(self.raw(box, "/api/v1/library/tv/folders", loc="rAAA", path="Filme", n=40, after=first["next"]), "invalid_cursor")
        self.assertEqual(self.raw(box, "/api/v1/library/tv/folders", loc="rAAA", path="", n=40, after="c40"), "invalid_cursor")

    def test_recinfo_sends_the_fields_of_the_key_kind_and_never_a_channel(self):
        box = FolderBox(locations=1)
        full = {"t": "T", "ts": 1, "d": "D", "m": 5, "y": 2000, "g": ["G"], "r": 7, "e": "E", "ch": "ZDF"}
        for k, kind, want in (("box-main:x1#/a.ts", "film", "d g m r t ts y"), ("box-main:x2#/b.ts", "series", "d e m t ts"), ("box-main:~#/c.ts", None, "t ts"), ("box-main:~f#/d.ts", None, "t")):
            box.info[k] = full
            if kind:
                box.kinds[k] = kind
            got = self.raw(box, "/api/v1/library/tv/recinfo", k=k)
            self.assertEqual(" ".join(sorted(x for x in got if x not in ("v", "k"))), want, k)


class RoundG2fReset(unittest.TestCase):
    """N-01 (V2), plugin side: `reset: true` is the first page again; the rows held for the folder are dropped and the row found again by its path."""

    def walk_to(self, p, box, row):
        while p.current().get("k") != "box-main:~#/a/r%03d.ts" % row:
            p.key("down")
            box.flush()

    def test_a_reset_drops_the_rows_held_and_continues_from_the_first_page(self):
        box, p = make(locations=1)
        self.walk_to(p, box, 30)
        box.reset_next = 1
        self.walk_to(p, box, 36)  # the page asked for here answers the first page again, reset
        box.flush()
        self.assertEqual(p.current()["k"], "box-main:~#/a/r036.ts")  # re-anchored by its path
        paths = [d["k"] for d in p._all_rows() if d.get("k")]
        self.assertEqual(len(paths), len(set(paths)))  # no row twice
        self.assertFalse(p.dropped_front)
        self.assertLessEqual(len(p.pages), folders.MAX_PAGES)
        self.assertEqual(p.pages[0]["after"], "")

    def test_the_reset_page_is_the_first_page_even_when_the_row_is_not_in_it(self):
        box, p = make(locations=1)
        self.walk_to(p, box, 70)
        box.reset_next = 1
        self.walk_to(p, box, 76)
        box.flush()
        for _ in range(20):
            box.flush()
        self.assertEqual(p.current()["k"], "box-main:~#/a/r076.ts")
        self.assertFalse(p.loading)

    def test_a_server_that_keeps_resetting_does_not_loop(self):
        box, p = make(locations=1)
        self.walk_to(p, box, 30)
        box.reset_next = 10 ** 6
        for _ in range(60):
            p.key("down")
            box.flush()
        self.assertLess(len(continuations(box)), 20)
        self.assertFalse(p.loading)
        self.assertIsNotNone(p.current())


class RoundG2fBoundary(unittest.TestCase):
    """A folder with `boundary: true` is shown, OK does not open it and says why."""

    def test_ok_does_not_open_a_boundary_folder_and_says_why(self):
        box, p = make(locations=1)
        box.boundary = {"Filme"}
        p.start(), box.flush()
        self.assertEqual(p.current()["name"], "Filme")
        n = len(calls(box))
        p.key("ok")
        box.flush()
        self.assertEqual(len(calls(box)), n)  # nothing was asked for
        self.assertEqual((p.loc, p.path), ("rAAA", u""))
        d = p.take_dialog()
        self.assertIsNotNone(d)
        self.assertIn(u"too deep", u" ".join(d.lines))
        self.assertIn(u"Filme /", titles(p)[0])  # still listed

    def test_another_folder_still_opens(self):
        box, p = make(locations=1)
        box.boundary = {"Filme"}
        p.start(), box.flush()
        p.key("down"), p.key("ok")
        box.flush()
        self.assertEqual(p.path, "Serien")

    def test_the_message_is_in_german_english_and_italian(self):
        here = os.path.join(HERE, "..", "src", "locale")
        for lang, word in (("de", u"tief"), ("en", u"too deep"), ("it", u"profond")):
            text = io_read(os.path.join(here, lang, "LC_MESSAGES", "DreamHub.po"))
            self.assertIn(folders.BOUNDARY_TEXT, text)
            i = text.index(u'msgid "%s"' % folders.BOUNDARY_TEXT)
            self.assertIn(word, text[i:i + 300], lang)


def io_read(path):
    import io
    with io.open(path, encoding="utf-8") as f:
        return f.read()


class RoundG2fOldCursor(unittest.TestCase):
    """V3 N-07: a continuation the server refuses with 400 invalid_cursor is not asked for again; the folder starts from the top once."""

    @staticmethod
    def num(p):
        return int(p.current()["k"][-6:-3])

    def test_a_refused_continuation_reads_the_folder_from_the_top_once_and_keeps_the_row(self):
        box, p = make(locations=1)
        for _ in range(40):
            p.key("down")
            box.flush()
        was = self.num(p)
        box.epoch = 1  # every continuation the page holds is now an old one
        before, asked = len(tops(box)), len(continuations(box))
        for _ in range(70):
            p.key("down")
            box.flush()
        self.assertEqual(len(tops(box)) - before, 1)  # one read from the top, no retry loop
        self.assertEqual(len([c for c in continuations(box)[asked:] if not q(c)["after"].endswith("|e1")]), 1)  # the old continuation was asked for once (the one the page held)
        self.assertFalse(p.loading)
        self.assertGreater(self.num(p), was)  # the cursor went on from its row

    def test_a_restart_that_is_refused_again_stops_there(self):
        box, p = make(locations=1)
        for _ in range(40):
            p.key("down")
            box.flush()
        box.epoch = 1
        box.lag = True
        before, asked = len(tops(box)), len(continuations(box))
        for _ in range(200):
            p.key("down")
            box.flush()
        self.assertEqual(len(tops(box)) - before, 1)
        self.assertLess(len(continuations(box)) - asked, 6)  # the refused edge is given up, not asked for on every move
        self.assertFalse(p.loading)

    def test_up_with_a_refused_anchor_lands_on_the_row_by_its_path(self):
        box, p = make(locations=1)
        p.key("ok"), box.flush()
        self.assertEqual(p.path, "Filme")
        p._anchors[-1] = {"after": "c40", "chain": [], "key": "f:Filme", "near": [], "idx": 0}
        p.key("back")
        box.flush()
        self.assertEqual(p.path, "")
        self.assertEqual(p.current()["key"], "f:Filme")
        self.assertEqual(len(tops(box)), 3)  # the folder from the top once: no second try with the same cursor


if __name__ == "__main__":
    unittest.main()


def settled(box, p):
    box.flush()
    return p


class RoundH2Residuals(unittest.TestCase):
    """H2 (W1-02 to W1-06 of docs/REVIEW_TV_ROUND4.md)."""

    def deep(self, **kw):
        box, p = make(locations=1, **kw)
        box.dirs[("rAAA", "")] = ["D%03d" % i for i in range(90)]
        box.dirs[("rAAA", "D055")] = []
        p.start()
        go(p, "down", 55)
        self.assertEqual(p.current()["name"], "D055")
        p.key("ok")
        box.flush()
        self.assertEqual(p.path, "D055")
        return box, p

    def test_a_reset_during_an_anchored_return_finds_the_row_through_the_first_page(self):  # W1-02
        box, p = self.deep()
        box.reset_next = 1
        p.key("back")
        box.flush()
        self.assertEqual(p.current()["name"], "D055")
        self.assertEqual(p.pages[0]["after"], "")  # the first page is the first page, not the saved second one
        self.assertEqual(p.dropped_front, [])
        self.assertFalse(p.loading)

    def test_a_server_that_keeps_resetting_an_anchored_return_ends_bounded(self):  # W1-02
        box, p = self.deep()
        box.reset_next = 50
        p.key("back")
        box.flush()
        self.assertFalse(p.loading)
        self.assertLessEqual(len(continuations(box)), 12)
        self.assertEqual(p.path, "")

    def test_a_refused_anchor_spends_the_one_restart(self):  # W1-05
        box, p = self.deep()
        box.epoch, box.lag = 1, True  # the anchor is refused, and so is every cursor the replacement hands out
        n = len(tops(box))
        p.key("back")
        box.flush()
        self.assertEqual(len(tops(box)) - n, 1)
        self.assertFalse(p.loading)
        self.assertEqual(p.current()["name"], "D000")

    def test_details_after_a_cancelled_search_come_for_the_row_the_person_stands_on(self):  # W1-03
        box, p = make(locations=1, top=500, matched={0: 123, 499: 124})
        box.dirs = {}
        box.info = {"box-main:123#/a/r000.ts": {"m": 88}, "box-main:124#/a/r499.ts": {"m": 88}}
        for k in box.info:
            box.kinds[k] = "film"
        p.start()
        box.flush()
        box.hold = True
        p._set_sort("old")
        box.queue.pop(0).fire()
        p.key("down")  # the person takes over
        box.hold = False
        box.flush()
        self.assertEqual(p.current()["k"], "box-main:124#/a/r499.ts")
        self.assertIn(u"88 min", p.side()[1])

    def test_an_info_press_is_not_kept_for_a_row_the_person_left_and_came_back_to(self):  # W1-04
        box = FolderBox(locations=1, matched=MATCHED)
        box.info = {K0: {"d": u"Krimi"}}
        box.kinds[K0] = "film"
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = folders.FoldersPage(n, DESC, lambda: None, clock=lambda: NOW + 0.0, localtime=time.gmtime)
        p.start()
        box.hold = True
        go(p, "down", 2)
        p.key("info")
        p.key("down")
        p.key("up")
        box.hold = False
        box.flush()
        self.assertEqual(p.current()["k"], K0)
        self.assertIsNone(p.take_dialog())

    def test_an_info_press_survives_a_key_that_keeps_the_same_row(self):  # X-01
        k = "box-main:902#/a/r902.ts"
        box, p = make(locations=1, top=1, matched={902: 902})
        box.info = {k: {"d": u"Krimi"}}
        box.kinds[k] = "film"
        box.hold = True
        go(p, "down", 5)
        self.assertEqual(p.current()["k"], k)
        p.key("info")
        p.key("down")  # on the last row: the selection does not change
        self.assertEqual(p.current()["k"], k)
        box.hold = False
        box.flush()
        self.assertIsNotNone(p.take_dialog())

    def test_an_unmatched_row_gets_only_its_title_and_time(self):  # W1-06
        box, p = make(locations=1)
        box.info = {"box-main:~#/a/r000.ts": {"t": u"Titel", "ts": NOW, "m": 88, "d": u"Handlung", "y": 2001}}
        go(p, "down", 2)
        box.flush()
        self.assertNotIn(u"88 min", p.side()[1])
        p.key("info")
        self.assertNotIn(u"Handlung", u"\n".join(p.take_dialog().lines))

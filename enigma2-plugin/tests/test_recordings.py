# -*- coding: utf-8 -*-
# The page *Recordings* (rc104): every recording of this box as a list; play, seen, the trash with its preview.
from __future__ import unicode_literals
import io
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import net  # noqa: E402
from blocks import dialog  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import recordings  # noqa: E402

DESC = {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/recordings"}


def make(tab=0):  # 0 = Not matched, 1 = All
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    p = recordings.RecordingsPage(n, DESC, lambda: None, clock=lambda: 1790000000.0, localtime=time.gmtime)
    p.start()
    p.set_tab(tab)  # the page opens on *All*; most tests start in *Not matched*
    return box, p


def calls(box, part):
    return [c for c in box.calls if part in c[1]]


class Recordings(unittest.TestCase):
    def test_the_page_opens_on_all_with_the_titles_first(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        self.assertEqual(p.tab_id, "all")
        self.assertIsNone(p.group)
        self.assertEqual(p.list.entries[1].data["kind"], "group")  # the first row (Tatort) is one recording: its own row

    def test_there_is_no_clean_up_tab_no_marks_and_no_bulk_entry(self):
        box, p = make()
        self.assertEqual([t[0] for t in recordings.TABS], ["unmatched", "all"])
        self.assertEqual(p.tab_id, "unmatched")
        for name in ("MARK_MAX", "sel"):
            self.assertFalse(hasattr(recordings, name) or hasattr(p, name), name)
        for tab in (0, 1):
            p.set_tab(tab)
            if tab == 1:
                p.key("ok")  # into the first title
            for e in p.list.entries:
                self.assertFalse(e.title.startswith(("[x]", "[  ]")), e.title)
            self.assertNotIn("marked", p.status_line())
            self.assertNotIn("Mark", " ".join(p.colour_labels().values()))
            p.key("ok") if tab == 0 else None
        self.assertEqual(calls(box, "trash/plan"), [])
        for line in recordings.LABELS.values():
            self.assertNotIn("marked", line)
            self.assertNotIn("oldest", line)

    def test_the_hidden_mark_sequence_cannot_reach_the_trash_plan(self):
        # A2 reproduction (Codex): on the old three-tab page, mark the first row of *Clean up*, go to *All*, DOWN OK DOWN GREEN,
        # come back: only the unmatched x.ts is visible, yet BLUE OK on the first entry posted the hidden c.ts. Written by tab id so
        # it runs on the old page too: no key that is not on the screen may ever reach a trash plan.
        box, p = make(tab=recordings.DEFAULT_TAB)
        ids = [t[0] for t in recordings.TABS]
        first = ids[0]  # "clean" on the old page, "unmatched" now
        p.set_tab(ids.index(first))
        p.key("ok")  # the old page marks the first row; the new one plays it
        p.set_tab(ids.index("all"))
        for action in ("down", "ok", "down", "green"):
            p.key(action)
        p.set_tab(ids.index(first))
        visible = [e.data["k"] for e in p.list.entries if e.data.get("k")]
        self.assertEqual(visible, ["box-main:~#/m/x.ts"])
        p.take_dialog()
        p.key("blue")
        p.take_dialog()
        p.dialog_done((dialog.OK, 0))  # the first entry of the menu
        p.take_dialog()
        sent = [k for c in calls(box, "trash/plan") for k in c[3]["keys"]]
        self.assertTrue(set(sent) <= set(visible), sent)
        self.assertNotIn("box-main:r2#/m/c.ts", sent)

    def apply_trash(self, box, p, row_key):
        """BLUE on the current row, the last entry (the trash), OK on the preview: returns the preview's lines as text."""
        self.assertEqual(p.current()["k"], row_key)
        p.key("blue")
        p.take_dialog()
        p.dialog_done((dialog.OK, len(p._choose[1]) - 1))
        pv = p.take_dialog()
        lines = [l.text() if hasattr(l, "text") else l for l in pv.lines]
        p.dialog_done((dialog.OK, None))
        return lines

    def test_a_singleton_row_in_all_goes_to_the_trash_alone_and_its_preview_names_it(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        lines = self.apply_trash(box, p, "box-main:r1#/m/a.ts")  # Tatort: one recording, one row
        self.assertIn("Tatort", lines)
        self.assertEqual([(c[1], c[3]) for c in box.calls if c[0] == "POST"],
                         [("/api/v1/library/tv/trash/plan", {"keys": ["box-main:r1#/m/a.ts"]}), ("/api/v1/plans/plan-trash/apply", {})])
        self.assertNotIn("box-main:r1#/m/a.ts", [d["k"] for d in p.items])

    def test_an_episode_inside_a_title_goes_to_the_trash_alone_and_its_preview_names_it(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.key("down")
        p.key("ok")  # Eine Serie: Folge zwei, Folge eins
        p.key("down")
        lines = self.apply_trash(box, p, "box-main:r2#/m/c.ts")
        self.assertIn("Folge eins", lines)
        self.assertNotIn("Folge zwei", lines)
        self.assertEqual([(c[1], c[3]) for c in box.calls if c[0] == "POST"],
                         [("/api/v1/library/tv/trash/plan", {"keys": ["box-main:r2#/m/c.ts"]}), ("/api/v1/plans/plan-trash/apply", {})])
        self.assertEqual([d["k"] for d in p.items if d.get("g") == "Eine Serie"], ["box-main:r2#/m/b.ts"])

    def test_the_trash_menu_names_exactly_the_row_and_cancel_applies_nothing(self):
        box, p = make()
        p.key("blue")
        d = p.take_dialog()
        self.assertEqual(d.title, "Eine Sendung")
        self.assertEqual(d.lines, ["Play", "Mark as unseen", "Move to the trash"])
        p.dialog_done((dialog.OK, 2))
        pv = p.take_dialog()
        self.assertEqual(calls(box, "trash/plan")[0][3], {"keys": ["box-main:~#/m/x.ts"]})
        self.assertIn("Eine Sendung", [l.text() if hasattr(l, "text") else l for l in pv.lines])  # the preview names the row
        p.dialog_done((dialog.CANCEL, None))  # cancel: nothing applied, the row stays
        self.assertEqual([c for c in box.calls if "apply" in c[1]], [])
        self.assertEqual([r[0] for r in p.rows()], ["Eine Sendung"])
        p.key("blue")
        p.take_dialog()
        p.dialog_done((dialog.OK, 2))
        p.take_dialog()
        p.dialog_done((dialog.OK, None))  # confirm: applied once
        self.assertEqual(len(calls(box, "apply")), 1)
        self.assertEqual(len(calls(box, "trash/plan")), 2)

    def test_the_title_row_has_no_menu_and_the_menu_follows_the_row(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.key("down")  # the title *Eine Serie* (two recordings)
        p.key("blue")
        self.assertIsNone(p.take_dialog())  # a title row of *All* has no actions
        p.key("ok")
        p.key("down")
        want = p.current()["k"]
        p.key("blue")
        p.take_dialog()
        p.dialog_done((dialog.OK, len(p._choose[1]) - 1 if p._choose else 0))
        for c in calls(box, "trash/plan"):
            self.assertEqual(c[3], {"keys": [want]})

    def test_the_episode_label_is_not_twice_in_a_row_and_an_old_year_is_shown(self):
        box, p = make()
        d = {"k": "k", "t": "Show - S08E17 - Name", "g": "Show", "e": "S08E17", "ts": 1790000000 - 400 * 86400, "w": 2}
        self.assertEqual(p._episode_name(d), "Name")
        self.assertRegex(p._when(d["ts"]), r"^\d\d\.\d\d\.\d\d \d\d:\d\d$")

    def test_episode_label_with_other_zero_padding_is_not_twice(self):
        box, p = make()
        base = {"k": "k", "g": "FBI", "e": "S8E17", "ts": 1790000000, "w": 2}
        same = dict(base, t="FBI - S8E17 - Glaube")
        padded = dict(base, t="S08E17 - Glaubensbekenntnis")
        plain = dict(base, t="Glaubensbekenntnis")
        other = dict(base, t="S08E18 - Anderes")
        self.assertEqual(p._episode_name(same), "Glaube")
        self.assertEqual(p._episode_name(padded), "Glaubensbekenntnis")
        self.assertEqual(p._episode_name(plain), "Glaubensbekenntnis")
        self.assertEqual(p._episode_name(other), "S08E18 - Anderes")

    def test_a_tab_keeps_its_open_title_and_row_and_the_heading_names_the_title(self):
        box, p = make()
        p.set_tab(1)
        p.key("down")
        first = p.list.entries[1].data["group"]
        p.key("ok")
        self.assertEqual(p.group, first)
        self.assertTrue(p.heading().endswith(first))
        p.list.cursor = len(p.list.entries) - 1
        key = p.current()["k"]
        p.set_tab(0)
        self.assertIsNone(p.group)
        p.set_tab(1)
        self.assertEqual(p.group, first)
        self.assertEqual(p.current()["k"], key)

    def test_not_matched_lists_those_and_ok_plays(self):
        box, p = make()
        self.assertEqual([r[0] for r in p.rows()], ["Eine Sendung"])
        self.assertIn("Not matched to a film or series", p.list.entries[0].side_text)
        p.key("ok")
        self.assertEqual([c[3] for c in calls(box, "tv/play")], [{"key": "box-main:~#/m/x.ts"}])

    def test_all_groups_by_title_and_ok_opens_one(self):
        box, p = make()
        p.key("right")
        self.assertEqual([r[0] for r in p.rows()], ["Tatort", "Eine Serie", "Eine Sendung"])
        self.assertEqual(p.rows()[1][1], "2 recordings  \u00b7  1 not seen")
        p.key("down")
        p.key("ok")
        self.assertTrue(p.can_go_up())
        self.assertEqual([r[0] for r in p.rows()], ["S1E2  Folge zwei", "S1E1  Folge eins"])
        p.key("ok")  # plays the first
        self.assertEqual([c[3] for c in calls(box, "tv/play")], [{"key": "box-main:r2#/m/b.ts"}])
        p.key("back")
        self.assertFalse(p.can_go_up())
        self.assertEqual(p.list.cursor, 1)  # back on the title it came from

    def test_the_menu_of_a_recording_offers_restart_for_a_started_one(self):
        box, p = make()
        p.key("right")  # Tatort: one recording, its own row, the one left part-way
        p.key("blue")
        d = p.take_dialog()
        self.assertEqual(d.lines, ["Continue", "Start from the beginning", "Mark as seen", "Move to the trash"])
        p.dialog_done((dialog.OK, 1))
        self.assertEqual([c[3] for c in calls(box, "tv/play")], [{"key": "box-main:r1#/m/a.ts", "start": 0}])

class ExitOnAnError(unittest.TestCase):
    """A1: EXIT on a failed playback only drops the error; OK / GREEN try again, once."""
    KEY = "box-main:~#/m/x.ts"

    def failed(self, tab=0):
        box, p = make(tab=tab)
        box.play_fail.add(self.KEY)
        if tab == 1:
            p.key("down")
            p.key("down")  # *Eine Sendung*: one recording, so its own row (A3)
        p.key("ok")
        self.assertIsNotNone(p.state)
        self.assertEqual(len(calls(box, "tv/play")), 1)
        box.play_fail.clear()
        return box, p

    def test_exit_drops_the_error_and_starts_nothing(self):
        for tab in (0, 1):
            box, p = self.failed(tab)
            cursor = p.list.cursor
            self.assertTrue(p.can_go_up(), tab)  # the screen hands EXIT to the page instead of closing
            p.key("back")
            self.assertIsNone(p.state)
            self.assertEqual(len(calls(box, "tv/play")), 1, tab)
            self.assertEqual(p.list.cursor, cursor)
            self.assertFalse(p.can_go_up(), tab)  # the next EXIT backs out normally (the screen's own EXIT)
            p.key("ok")  # a later OK is a new playback, not a retry of the old one
            self.assertEqual(len(calls(box, "tv/play")), 2)

    def test_ok_and_green_retry_exactly_once_with_the_same_key_and_start(self):
        for action in ("ok", "green"):
            box, p = self.failed()
            p.key(action)
            self.assertEqual([c[3] for c in calls(box, "tv/play")], [{"key": self.KEY}] * 2, action)
            self.assertIsNone(p.state)

    def test_a_second_failure_after_exit_retries_only_on_ok(self):
        box, p = self.failed()
        p.key("back")
        box.play_fail.add(self.KEY)
        p.key("ok")  # fails again
        self.assertIsNotNone(p.state)
        box.play_fail.clear()
        p.key("back")
        self.assertEqual(len(calls(box, "tv/play")), 2)
        box.play_fail.add(self.KEY)
        p.key("ok")
        box.play_fail.clear()
        p.key("ok")  # now OK retries
        self.assertEqual(len(calls(box, "tv/play")), 4)

    def test_a_group_title_keeps_its_place_when_exit_drops_the_error(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.key("down")
        p.key("ok")  # inside *Eine Serie*
        self.assertEqual(p.group, "Eine Serie")
        box.play_fail.add("box-main:r2#/m/b.ts")
        p.key("ok")
        box.play_fail.clear()
        self.assertTrue(p.can_go_up())
        p.key("back")
        self.assertEqual(p.group, "Eine Serie")  # still inside the title, error gone
        self.assertEqual(len(calls(box, "tv/play")), 1)
        p.key("back")
        self.assertIsNone(p.group)

    def test_the_second_exit_inside_a_title_leaves_it_and_plays_nothing(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.key("down")
        p.key("ok")
        box.play_fail.add("box-main:r2#/m/b.ts")
        p.key("ok")
        box.play_fail.clear()
        p.key("back")  # drops the error
        self.assertEqual((p.group, p.state), ("Eine Serie", None))
        p.key("back")  # leaves the title
        self.assertEqual((p.group, p.state), (None, None))
        self.assertEqual(len(calls(box, "tv/play")), 1)
        self.assertFalse(p.can_go_up())  # the third EXIT closes the screen

    def test_a_list_that_did_not_load_is_loaded_again_by_ok_and_plays_nothing(self):
        box = Box()
        box.offline = True
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = recordings.RecordingsPage(n, DESC, lambda: None, clock=lambda: 1790000000.0, localtime=time.gmtime)
        p.start()
        self.assertIsNotNone(p.state)
        self.assertFalse(p.actions.will_retry())  # no playback is waiting
        box.offline = False
        before = len(calls(box, "tv/recordings"))
        p.key("ok")
        self.assertEqual(len(calls(box, "tv/recordings")), before + 1)
        self.assertEqual(calls(box, "tv/play"), [])
        self.assertIsNone(p.state)
        self.assertTrue(p.items)

    def test_an_error_that_replaced_the_playback_error_or_may_not_be_retried_is_only_closed(self):
        box, p = self.failed()
        p.actions.state = recordings.states.State(recordings.states.ERROR)  # another failure took its place
        p.state = p.actions.state
        p.key("ok")
        self.assertEqual(len(calls(box, "tv/play")), 1)
        self.assertIsNone(p.state)
        box, p = make()
        box.play_forbidden = set([self.KEY])
        p.key("ok")
        self.assertIsNotNone(p.state)
        box.play_forbidden = set()
        p.key("green")
        self.assertEqual(len(calls(box, "tv/play")), 1)
        self.assertIsNone(p.state)


class RecordingsCover(unittest.TestCase):
    """The cover file of the recording under the cursor (the backend's `i`): one picture at a time, from the image route only."""

    def test_two_distinct_titles_each_name_their_own_cover(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        img = lambda n: "/api/v1/library/image?rc=%%2Fm%%2F%s.ts&w=240&fit=cover" % n
        p.items = [
            {"k": "k1", "t": "A eins", "g": "Serie A", "e": "S1E2", "ts": 300, "w": 0},  # the newest has no cover file: the next one's stands in
            {"k": "k2", "t": "A zwei", "g": "Serie A", "e": "S1E1", "ts": 200, "w": 0, "i": img("a")},
            {"k": "k3", "t": "B eins", "g": "Serie B", "e": "S1E2", "ts": 150, "w": 0, "i": img("b1")},
            {"k": "k4", "t": "B zwei", "g": "Serie B", "e": "S1E1", "ts": 100, "w": 0, "i": img("b2")}]
        p._rebuild(keep=False)
        refs = {}
        for i, e in enumerate(p.list.entries):
            p.list.cursor = i
            refs[e.data.get("group")] = p.cover_ref()
        self.assertEqual(refs, {"Serie A": img("a"), "Serie B": img("b1")})

    def test_the_row_with_a_cover_file_names_its_picture_and_the_others_none(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        titles = [e.data.get("group") for e in p.list.entries]
        p.list.cursor = titles.index("Eine Serie")  # the title: the picture of its newest recording that has one
        self.assertEqual(p.cover_ref(), "/api/v1/library/image?rc=%2Fm%2Fb.ts&w=240&fit=cover")
        p.list.cursor = 0  # Tatort: its own row, a recording without a cover file
        self.assertIsNone(p.cover_ref())

    def test_inside_a_title_each_recording_has_its_own(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        titles = [e.data.get("group") for e in p.list.entries]
        p.list.cursor = titles.index("Eine Serie")
        p.key("ok")  # open the title
        refs = []
        for n in range(len(p.list.entries)):
            p.list.cursor = n
            refs.append(p.cover_ref())
        self.assertEqual(refs.count(None), 1)  # one of the two episodes has a cover file
        self.assertEqual([r for r in refs if r], ["/api/v1/library/image?rc=%2Fm%2Fb.ts&w=240&fit=cover"])

    def test_no_picture_while_the_page_shows_a_state_or_for_a_foreign_address(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        titles = [e.data.get("group") for e in p.list.entries]
        p.list.cursor = titles.index("Eine Serie")
        p.items[1]["i"] = "http://evil.example/x.jpg"  # an address that is no route of ours is never drawn
        p._rebuild()
        p.list.cursor = [e.data.get("group") for e in p.list.entries].index("Eine Serie")
        self.assertIsNone(p.cover_ref())
        p.state = object()
        self.assertIsNone(p.cover_ref())


class SingleRecordingRows(unittest.TestCase):
    """A3: a title with exactly one recording is that recording's row (no one-item intermediary); the *Nothing here* note is no recording."""

    def test_a_title_with_one_recording_is_the_recording_row_and_ok_plays_it(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        self.assertEqual([r[0] for r in p.rows()], ["Tatort", "Eine Serie", "Eine Sendung"])
        self.assertNotEqual(p.list.entries[0].data.get("kind"), "group")
        self.assertEqual(p.list.entries[1].data["kind"], "group")
        p.key("ok")  # on Tatort: plays, no group opened
        self.assertIsNone(p.group)
        self.assertEqual([c[3] for c in calls(box, "tv/play")], [{"key": "box-main:r1#/m/a.ts"}])
        p.key("blue")  # its menu
        self.assertEqual(p.take_dialog().lines, ["Continue", "Start from the beginning", "Mark as seen", "Move to the trash"])

    def test_mixed_rows_show_the_right_hints_and_no_inert_colour_label(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        one = p.colour_labels()
        self.assertEqual(one["green"], "Seen / not seen")
        self.assertEqual(one["blue"], "Actions")
        self.assertIn("Play", one["hint"])
        p.key("down")  # the title with two recordings
        grp = p.colour_labels()
        self.assertEqual((grp["green"], grp["blue"]), ("", ""))
        self.assertIn("Open", grp["hint"])
        p.key("down")
        self.assertEqual(p.colour_labels()["blue"], "Actions")

    def test_the_nothing_here_row_is_not_counted_and_has_no_blue_label(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.set_tab(0)
        for d in p.items:
            d["u"] = False
        p._rebuild(keep=False)
        self.assertEqual(p.list.entries[0].data["kind"], "empty")
        self.assertEqual(p.status_line(), "")
        labels = p.colour_labels()
        self.assertEqual((labels["green"], labels["blue"]), ("", ""))

    def test_inside_a_title_each_row_shows_its_own_cover_or_none(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.list.cursor = 1
        p.key("ok")
        covers = {}
        for n, e in enumerate(p.list.entries):
            p.list.cursor = n
            covers[e.data["k"]] = p.cover_ref()
        self.assertIsNone(covers["box-main:r2#/m/c.ts"])  # never the other episode's picture
        self.assertIn("b.ts", covers["box-main:r2#/m/b.ts"])

    def test_a_title_whose_newest_recording_has_no_cover_takes_the_first_that_has_one(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        for d in p.items:
            if d["k"] == "box-main:r2#/m/b.ts":
                d.pop("i")
            if d["k"] == "box-main:r2#/m/c.ts":
                d["i"] = "/api/v1/library/image?rc=%2Fm%2Fc.ts&w=240&fit=cover"
        p._rebuild(keep=False)
        p.list.cursor = 1
        self.assertIn("c.ts", p.cover_ref())
        p.key("ok")  # inside, the episode without a cover shows none, not its neighbour's
        self.assertIsNone(p.cover_ref())

    def test_deleting_down_to_one_then_exit_lands_on_that_recording(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.list.cursor = 1
        p.key("ok")
        p._gone(["box-main:r2#/m/b.ts"])
        self.assertEqual(p.group, "Eine Serie")
        p.key("back")
        self.assertIsNone(p.group)
        self.assertEqual(p.current()["k"], "box-main:r2#/m/c.ts")


class Counted(Box):
    """A box whose recordings list has `n` items and the given `total` (None: an old backend that sends none)."""

    def __init__(self, n, total, unmatched=None, **kw):
        Box.__init__(self, **kw)
        self.n, self.total, self.unmatched = n, total, unmatched  # unmatched: how many of the n are (None: all)

    def answer(self, method, path, query, body, headers):
        if path == "/api/v1/library/tv/recordings" and headers.get(b"X-DreamHub-Profile") == b"tok-secret":
            import json
            items = [{"k": "box-main:~#/m/%d.ts" % i, "t": "Sendung %d" % i, "ts": 1790000000 - i * 60, "u": self.unmatched is None or i < self.unmatched} for i in range(self.n)]
            out = {"v": 1, "box": "ONE", "items": items}
            if self.total is not None:
                out["total"] = self.total
            return json.dumps(out).encode("utf-8")
        return Box.answer(self, method, path, query, body, headers)


def counted(n, total, tab=0, unmatched=None):
    box = Counted(n, total, unmatched)
    nt = net.Net(get_page=box)
    nt.set_token("tok-secret")
    p = recordings.RecordingsPage(nt, DESC, lambda: None, clock=lambda: 1790000000.0, localtime=time.gmtime)
    p.start()
    p.set_tab(tab)
    p.fake = box  # the dummy backend behind it
    return p


class Cap(unittest.TestCase):
    """A5: the page says what its list holds; the 300 are the newest of all the box's recordings."""

    def test_nothing_is_said_while_the_list_is_whole(self):
        for n in (0, 1, 299, 300):
            for tab in (0, 1):
                p = counted(n, n, tab)
                self.assertNotIn("von", p.status_line(), (n, tab))
                self.assertNotIn("newest", p.status_line(), (n, tab))

    def test_300_of_781_is_said_in_both_tabs(self):
        for tab in (0, 1):
            p = counted(300, 781, tab)
            self.assertIn("300 of 781 indexed recordings", p.status_line())
            self.assertIn("newest first", p.status_line())

    def test_301_total_with_300_items(self):
        self.assertIn("300 of 301 indexed recordings", counted(300, 301).status_line())

    def test_no_total_and_300_rows_explains_the_cap_without_a_denominator(self):
        line = counted(300, None).status_line()
        self.assertIn("Up to 300 recordings, newest first", line)
        self.assertNotIn(" of ", line)
        for n in (0, 1, 299):
            self.assertNotIn("newest", counted(n, None).status_line())

    def test_the_unmatched_count_stays_separate_from_the_cap(self):
        p = counted(300, 781, tab=0)
        self.assertTrue(p.status_line().startswith("300 recordings"))  # the tab's own count first, then the cap
        self.assertIn("300 of 781", p.status_line())

    def test_the_tab_count_is_the_filtered_rows_and_the_note_stays_global(self):  # R1-06
        p = counted(300, 781, tab=0, unmatched=7)
        self.assertEqual(len(p.items), 300)
        self.assertEqual(p.status_line(), "7 recordings  \u00b7  300 of 781 indexed recordings \u00b7 newest first")
        p = counted(300, 781, tab=0, unmatched=1)
        self.assertTrue(p.status_line().startswith("1 recording  \u00b7  300 of 781"), p.status_line())
        p = counted(300, 781, tab=0, unmatched=0)  # nothing unmatched among the 300: no count of the tab, the note is the same
        self.assertEqual(p.status_line(), "300 of 781 indexed recordings \u00b7 newest first")
        self.assertEqual([e for e in p.list.entries if e.data.get("kind") != "empty"], [])
        p = counted(300, None, tab=0, unmatched=7)
        self.assertEqual(p.status_line(), "7 recordings  \u00b7  Up to 300 recordings, newest first")

    def test_a_total_below_the_rows_says_nothing(self):  # e.g. after a deletion the backend's count can be the smaller
        self.assertNotIn("indexed", counted(300, 250).status_line())

    def test_german_and_italian_say_it(self):
        de = {"%d of %d indexed recordings": "%d von %d erfassten Aufnahmen", "newest first": "neueste zuerst"}
        p = counted(300, 781)
        line = p.status_line(lambda s: de.get(s, s))
        self.assertIn("300 von 781 erfassten Aufnahmen", line)
        self.assertIn("neueste zuerst", line)

    def test_the_help_says_the_web_shows_all(self):
        p = counted(300, 781)
        p._help()
        d = p.take_dialog()
        self.assertTrue(any("web" in v.lower() for _, v in d.lines))


def catalogue(lang):
    """{msgid: msgstr} of src/locale/<lang>/LC_MESSAGES/DreamHub.po (the real catalogue, no compiled file needed)."""
    out, cur, key = {}, {"id": None, "str": None}, None
    path = os.path.join(HERE, "..", "src", "locale", lang, "LC_MESSAGES", "DreamHub.po")
    for raw in io.open(path, encoding="utf-8"):
        line = raw.strip()
        if line.startswith("msgid "):
            if cur["id"] is not None and cur["str"] is not None:
                out[cur["id"]] = cur["str"]
            cur, key = {"id": "", "str": None}, "id"
            line = line[6:]
        elif line.startswith("msgstr "):
            cur["str"], key = "", "str"
            line = line[7:]
        elif not line.startswith('"'):
            continue
        if line.startswith('"'):
            cur[key] += line[1:-1].encode("utf-8").decode("unicode_escape").encode("latin-1").decode("utf-8")
    if cur["id"] is not None and cur["str"] is not None:
        out[cur["id"]] = cur["str"]
    return out


def byte_gettext(lang):
    """enigma2's gettext on Python 2: UTF-8 bytes, also for a msgid that has no translation."""
    cat = catalogue(lang)
    return lambda s: (cat.get(s) or s).encode("utf-8")


def trash_current(p):
    p.key("blue")
    p.take_dialog()
    p.dialog_done((dialog.OK, len(p._choose[1]) - 1))
    p.take_dialog()


class CapAfterTrash(unittest.TestCase):
    """A5r: what the page says it holds follows a confirmed trash; cancel and failure change nothing."""

    def confirm(self, p):
        trash_current(p)
        p.dialog_done((dialog.OK, None))

    def test_a_complete_list_stays_complete_after_a_trash(self):
        p = counted(300, 300)
        self.confirm(p)
        self.assertEqual(len(p.items), 299)
        self.assertNotIn(" of ", p.status_line())
        self.assertNotIn("indexed", p.status_line())

    def test_the_known_total_falls_by_the_removed_recordings(self):
        p = counted(300, 781)
        self.confirm(p)
        self.assertIn("299 of 780 indexed recordings", p.status_line())

    def test_the_last_recording_of_one_leaves_no_zero_of_one(self):
        p = counted(1, 1)
        self.confirm(p)
        self.assertNotIn("0 of 1", p.status_line())
        self.assertEqual(p.total, 0)

    def test_an_old_backend_keeps_its_cap_evidence_after_a_trash(self):
        p = counted(300, None)
        self.confirm(p)
        self.assertIn("Up to 300 recordings, newest first", p.status_line())
        self.assertNotIn("Showing", p.status_line())  # R1-04: "Showing the newest 300" next to "299 recordings" was a false count
        self.assertNotIn(" of ", p.status_line())

    def test_an_old_backend_never_claims_a_current_count_in_the_cap_note_after_repeated_trashes(self):  # R1-04
        p = counted(300, None)
        for _ in range(3):
            self.confirm(p)
        self.assertEqual(len(p.items), 297)
        line = p.status_line()
        self.assertTrue(line.startswith("297 recordings"), line)
        self.assertIn("Up to 300 recordings, newest first", line)  # a limit, not a number of rows that are shown
        self.assertNotIn("Showing", line)
        for lang, want in (("de", "Bis zu 300"), ("it", "Fino a 300")):
            cat = catalogue(lang)
            tr = lambda s: cat.get(s) or s
            line = p.status_line(tr)
            self.assertIn(want, line, (lang, line))
            self.assertNotIn("300 von", line)

    def test_an_old_backend_below_the_cap_says_nothing_before_or_after(self):
        p = counted(40, None)
        self.confirm(p)
        self.assertNotIn("newest", p.status_line())

    def test_cancel_changes_no_count(self):
        p = counted(300, 781)
        before = p.status_line()
        trash_current(p)
        p.dialog_done((dialog.CANCEL, None))
        self.assertEqual((p.status_line(), p.total, len(p.items)), (before, 781, 300))

    def test_a_failed_apply_changes_no_count(self):
        p = counted(300, 781)
        p.fake.apply_fail = True
        before = p.status_line()
        self.confirm(p)
        self.assertIsNotNone(p.state)  # the error
        p.key("back")
        self.assertEqual((p.total, len(p.items)), (781, 300))
        self.assertEqual(p.status_line(), before)


class Texts(unittest.TestCase):
    """A5r: Python 2's gettext gives UTF-8 bytes. Text is composed from decoded parts; HELP is translated once, by the screen."""

    def test_both_locales_with_byte_returning_gettext(self):
        for lang, want in (("de", u"300 von 781 erfassten Aufnahmen"), ("it", u"300 di 781 registrazioni rilevate")):
            p = counted(300, 781)
            tr = byte_gettext(lang)
            line = p.status_line(tr)
            self.assertIsInstance(line, type(u""))
            self.assertIn(want, line, lang)
            p2 = counted(300, None)
            self.assertIsInstance(p2.status_line(tr), type(u""))

    def test_the_catalogue_loader_reads_the_umlaut_and_the_accent(self):
        self.assertIn(u"Weboberfl\u00e4che", catalogue("de")["The web interface shows all recordings."])
        self.assertIn(u"pi\u00f9", u" ".join(catalogue("it").values()))

    def test_help_keeps_the_raw_msgid_so_it_is_translated_once(self):
        p = counted(300, 781)
        p._tr = lambda s: catalogue("de").get(s, s)
        p._help()
        d = p.take_dialog()
        self.assertEqual(d.lines[-1][1], "The web interface shows all recordings.")

    def test_help_fits_the_text_widget_in_every_locale(self):
        from blocks import layout
        for lang in ("en", "de", "it"):
            cat = catalogue(lang)
            p = counted(300, 781)
            p._help()
            d = p.take_dialog()
            d.lines = [(k, cat.get(v) or v) for k, v in d.lines]
            h, body = dialog.fit(d)
            self.assertLessEqual(body, layout.DIALOG_DIALOG_TEXT_H, (lang, len(d.lines), body))

    def test_help_does_not_promise_play_opens_a_title(self):  # R1-05
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.key("down")  # the title *Eine Serie*
        self.assertEqual(p.current().get("kind"), "group")
        n = len(box.calls)
        p.key("play")  # PLAY on a title row does nothing ...
        self.assertIsNone(p.group)
        self.assertEqual(len(box.calls), n)
        p._help()
        d = p.take_dialog()
        play_rows = [v for k, v in d.lines if "PLAY" in k]
        self.assertTrue(play_rows, d.lines)
        for v in play_rows:  # ... so no row that names PLAY may say it opens a title
            self.assertNotIn("open", v.lower(), d.lines)
        p.key("ok")  # OK does open it
        self.assertEqual(p.group, "Eine Serie")

    def test_the_help_says_what_the_recordings_keys_do(self):
        p = counted(300, 781)
        p._help()
        d = p.take_dialog()
        text = u"\n".join(u"%s %s" % (k, v) for k, v in d.lines)
        self.assertNotIn("Choose, open", text)
        self.assertNotIn("Context menu", text)
        for word in ("Play", "Seen", "trash", "tabs"):
            self.assertIn(word, text)


class States(unittest.TestCase):
    """A3: under an error the key bar names what the keys do now."""

    def labels(self, p):
        return p.colour_labels()

    def test_a_retryable_playback_error_offers_try_again_and_nothing_else(self):
        p = counted(3, 3, tab=1)
        p.fake.play_fail = set(["box-main:~#/m/0.ts"])
        p.key("ok")
        self.assertIsNotNone(p.state)
        self.assertTrue(p.actions.will_retry())
        lab = self.labels(p)
        self.assertEqual(lab["hint"], "OK Try again | EXIT Back")
        self.assertEqual(lab["green"], "Try again")
        self.assertEqual(lab["blue"], "")
        self.assertNotIn("Seen", " ".join(lab.values()))
        self.assertNotIn("Play", " ".join(lab.values()))

    def test_an_error_that_is_not_retried_says_close(self):
        p = counted(3, 3, tab=1)
        p.fake.play_fail = set(["box-main:~#/m/0.ts"])
        p.key("ok")
        p.actions._retry = None
        lab = self.labels(p)
        self.assertEqual(lab["hint"], "OK Close | EXIT Back")
        self.assertEqual(lab["green"], "Close")

    def test_a_list_that_did_not_load_offers_only_ok(self):
        p = counted(3, 3)
        p.state = recordings.states.box_offline()
        lab = self.labels(p)
        self.assertEqual(lab["hint"], "OK Try again | EXIT Back")
        self.assertEqual((lab["green"], lab["blue"]), ("", ""))

    def test_an_empty_list_offers_only_exit(self):
        p = counted(0, 0)
        self.assertEqual(self.labels(p)["hint"], "EXIT Back")

    def test_the_normal_bar_is_back_after_the_error(self):
        p = counted(3, 3, tab=1)
        p.fake.play_fail = set(["box-main:~#/m/0.ts"])
        p.key("ok")
        p.key("back")
        self.assertIsNone(p.state)
        self.assertEqual(self.labels(p)["hint"], "OK Play | EXIT Back")


class Counts(unittest.TestCase):
    def test_one_recording_and_one_title_are_singular(self):
        p = counted(1, 1)
        self.assertEqual(p.status_line(), "1 recording")
        p.set_tab(1)
        self.assertEqual(p.status_line(), "1 title")  # the tab *All* counts titles; the one is the recording's own row
        box, q = make(tab=recordings.DEFAULT_TAB)
        q.items = [d for d in q.items if d.get("g") == "Tatort"]
        q._rebuild()
        self.assertEqual(q.status_line(), "1 title")
        q.set_tab(0)
        q.items = [dict(d, u=True) for d in q.items]
        q._rebuild()
        self.assertEqual(q.status_line(), "1 recording")
        q.set_tab(1)
        q.items = [dict(d, g="Zwei", e="S1E%d" % n, k="k%d" % n) for n, d in enumerate([q.items[0]] * 2)]
        q._rebuild()
        self.assertEqual(q.status_line(), "1 title")

    def test_the_other_tab_after_unmatched_keeps_its_survivor(self):
        box, p = make(tab=recordings.DEFAULT_TAB)
        p.list.cursor = 1
        p.key("ok")
        p._gone(["box-main:r2#/m/b.ts"])
        p.key("back")
        p.set_tab(0)
        p.set_tab(1)
        self.assertEqual(p.current()["k"], "box-main:r2#/m/c.ts")


if __name__ == "__main__":
    unittest.main()

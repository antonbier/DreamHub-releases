# -*- coding: utf-8 -*-
# UX round 2026-11-27, session 3: *Heute Abend* as a time line (hours, a cursor that skips them) and as a grid,
# and the timer dialog: plan first, nothing changes before OK.
from __future__ import unicode_literals
import calendar
import re
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import facts  # noqa: E402
import keys  # noqa: E402
import net  # noqa: E402
from blocks import dialog, states  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import tonight  # noqa: E402

UTC = time.gmtime
DESC = {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"}
NOW = 1790000000.0


def make():
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    p = tonight.TonightPage(n, DESC, lambda: None, clock=lambda: NOW, localtime=UTC)
    p.start()
    return box, p


def hhmm(ts):
    t = time.gmtime(ts)
    return "%02d:%02d" % (t.tm_hour, t.tm_min)


class TimeLine(unittest.TestCase):
    def test_groups_are_separators_and_the_cursor_never_rests_on_one(self):
        box, p = make()
        rows = p.rows()
        seps = [r for r in rows if re.match(r"^(\d+ broadcasts|1 broadcast)$", r[1])]
        groups = set(p.group_of(d) for d in p.items)
        self.assertEqual(len(seps), len(groups))
        self.assertIn(rows[0][0], ("On now", "Before 20:15", "From 20:15", "Later this evening"))
        self.assertEqual(p.side()[0], facts.native(u"Tatort \xe4\xf6"))  # the first broadcast has the cursor
        seen = []
        for _ in range(8):
            p.key("down")
            seen.append(p.list.current().data["kind"])
        for _ in range(8):
            p.key("up")
            seen.append(p.list.current().data["kind"])
        self.assertEqual(set(seen), set(["broadcast"]))

    def test_the_chips_are_the_time_groups_and_yellow_switches_the_view(self):
        box, p = make()
        ids = p.group_ids()
        self.assertEqual(len(p.tab_rows()[0]), len(ids))
        p.key("left")  # no group before the first
        self.assertEqual(p.tab_rows()[1], 0)
        p.key("yellow")
        self.assertEqual(p.view, tonight.GRID)
        p.key("right")  # in the grid the arrows move between the cards
        self.assertEqual(p.grid_cursor(), 1)
        p.key("left")
        p.key("left")
        self.assertEqual(p.grid_cursor(), 0)
        p.key("yellow")
        self.assertEqual(p.view, tonight.LINE)
        self.assertEqual(p.current()["t"], facts.native(u"Tatort \xe4\xf6"))  # the time line has the cursor where the grid left it

    def test_the_side_says_when_it_is_on_now(self):
        box, p = make()
        box.tonight_answer = {"v": 1, "box": True, "items": [{"ref": "1:0:1", "id": 1, "title": "Jetzt", "service": "ZDF", "start": 1789999000, "end": 1790001000, "kind": "prime"}]}
        p.start()
        self.assertIn("On now", p.side()[1])


class Grid(unittest.TestCase):
    def test_the_grid_has_a_cell_per_broadcast_four_to_a_row_and_a_cursor(self):
        box, p = make()
        p.key("yellow")
        cells = p.grid_cells()
        self.assertEqual(len(cells), 3)
        self.assertEqual(cells[0], (facts.native(u"Tatort \xe4\xf6"), facts.native(u"%s  Das Erste \xe4" % hhmm(1790001300))))
        self.assertEqual(p.grid_cursor(), 0)
        p.key("right")
        p.key("right")
        self.assertEqual(p.grid_cursor(), 2)
        p.key("right")  # the last cell
        self.assertEqual(p.grid_cursor(), 2)
        p.key("down")  # no second row
        self.assertEqual(p.grid_cursor(), 2)
        p.key("left")
        self.assertEqual(p.grid_cursor(), 1)
        self.assertEqual(p.side()[0], "Film")

    def test_a_long_evening_scrolls_by_rows(self):
        box, p = make()
        items = [{"ref": "1:0:%d" % i, "id": i, "title": "T%d" % i, "service": "S", "start": 1790001000 + 600 * i, "end": 1790001500 + 600 * i, "kind": "prime"} for i in range(30)]
        box.tonight_answer = {"v": 1, "box": True, "items": items}
        p.start()
        p.key("yellow")
        self.assertEqual(len(p.grid_cells()), tonight.GRID_COLS * tonight.GRID_ROWS)
        for _ in range(5):
            p.key("down")
        self.assertEqual(p.grid_cursor() // tonight.GRID_COLS, tonight.GRID_ROWS - 1)  # the window follows the row of the cursor
        self.assertEqual(p.grid_cells()[p.grid_cursor()][0], "T20")


class GridList(unittest.TestCase):
    """T3: the grid is one native grid list (a widget), not a pool of 16 cards (about 80 widgets): the page gives every card
    and the cursor's place in the whole list; the list scrolls itself."""

    def test_grid_all_gives_every_card_and_the_cursor_in_the_whole_list(self):
        box, p = make()
        items = [{"ref": "1:0:%d" % i, "id": i, "title": "T%d" % i, "service": "S", "start": 1790001000 + 600 * i, "end": 1790001500 + 600 * i, "kind": "prime"} for i in range(30)]
        box.tonight_answer = {"v": 1, "box": True, "items": items}
        p.start()
        p.key("yellow")
        self.assertEqual(len(p.grid_all()), 30)
        self.assertEqual(p.grid_all()[3][0], "T3")
        self.assertEqual(p.grid_index(), 0)
        for _ in range(5):
            p.key("down")
        self.assertEqual(p.grid_index(), 20)
        self.assertEqual(p.grid_all()[p.grid_index()][0], "T20")


class Timer(unittest.TestCase):
    def test_ok_plans_the_timer_and_shows_what_will_be_made_then_apply_on_ok(self):
        box, p = make()
        p.key("down")  # the prime time broadcast: not planned yet
        p.key("ok")
        posts = [c for c in box.calls if c[0] == "POST"]
        self.assertEqual([c[1] for c in posts], ["/api/v1/timers/plan"])
        self.assertEqual(posts[0][3], {"serviceReference": "1:0:20", "serviceName": "ZDF", "name": "Film", "begin": 1790003000, "end": 1790008000, "eventId": 2})
        d = p.take_dialog()
        self.assertEqual(d.kind, "plan")
        self.assertEqual(d.lines[0], dialog.Fmt("Record: %s", "Film"))
        self.assertIn("ZDF", d.lines)
        self.assertIn(dialog.Fmt("Recording %s - %s", hhmm(1790003000 - 300), hhmm(1790008000 + 600)), d.lines)
        self.assertFalse([c for c in box.calls if c[1].endswith("/apply")])  # nothing before OK
        p.dialog_done((dialog.OK, None))
        self.assertEqual([c[1] for c in box.calls if c[1].endswith("/apply")], ["/api/v1/plans/plan-timer/apply"])

    def test_cancel_changes_nothing(self):
        box, p = make()
        p.key("down")
        p.key("ok")
        p.take_dialog()
        p.dialog_done((dialog.CANCEL, None))
        self.assertFalse([c for c in box.calls if c[1].endswith("/apply")])

    def test_a_planned_broadcast_says_so_and_asks_nothing(self):
        box, p = make()
        p.key("ok")  # the first one is planned
        self.assertFalse([c for c in box.calls if c[0] == "POST"])
        d = p.take_dialog()
        self.assertEqual(d.kind, "message")
        self.assertIn("A recording is planned already", d.lines)

    def test_the_grid_plans_too_and_the_warnings_are_in_the_preview(self):
        box, p = make()
        box.timer_warnings = [{"code": "timer.conflict", "params": {"with": [{"name": "Nachrichten"}, {"name": "Krimi"}]}}, {"code": "timer.duplicate", "params": {"name": "Film"}}, {"code": "other"}]
        p.key("yellow")  # the grid
        p.key("right")  # the second card: Film, not planned
        p.key("ok")
        d = p.take_dialog()
        self.assertIn(dialog.Fmt("Clashes with another timer: %s", "Nachrichten, Krimi"), d.lines)
        self.assertIn(dialog.Fmt("A timer for this exists already: %s", "Film"), d.lines)
        self.assertEqual(len(d.lines), 6)  # title, channel, broadcast time, recording time, the two warnings it has words for

    def test_a_refused_plan_is_a_state_and_the_green_key_does_the_same_as_ok(self):
        box, p = make()
        box.timer_plan_error = 403
        p.key("down")
        p.key("green")
        self.assertEqual(p.state.kind, states.NO_ACCESS)
        box2, p2 = make()
        p2.key("down")
        p2.key("green")
        self.assertEqual(p2.take_dialog().kind, "plan")

    def test_the_keys_of_the_page_and_a_list_that_reloads_after_the_apply(self):
        self.assertIn("green", keys.PAGES["tonight"])
        box, p = make()
        p.key("down")
        p.key("ok")
        p.take_dialog()
        before = len([c for c in box.calls if c[1] == "/api/v1/tv/tonight"])
        p.dialog_done((dialog.OK, None))
        self.assertEqual(len([c for c in box.calls if c[1] == "/api/v1/tv/tonight"]), before + 1)


def merged_box():
    box, p = make()
    s = 1790003000
    box.tonight_answer = {"v": 1, "box": True, "items": [
        {"ref": "1:0:1", "id": 11, "title": "Tagesschau", "service": "Das Erste", "start": s, "end": s + 900, "kind": "prime"},
        {"ref": "1:0:2", "id": 12, "title": "tagesschau", "service": "ZDF", "start": s, "end": s + 900, "kind": "prime"},
        {"ref": "1:0:3", "id": 13, "title": "Tagesschau", "service": "RBB", "start": s, "end": s + 900, "kind": "planned", "planned": True},
        {"ref": "1:0:4", "id": 14, "title": "Tagesschau", "service": "NDR", "start": s + 3600, "end": s + 4500, "kind": "prime"},
        {"ref": "1:0:5", "id": 15, "title": "Film", "service": "ZDF", "start": s + 60, "end": s + 7000, "kind": "prime"}]}
    p.start()
    return box, p


class Merged(unittest.TestCase):
    def test_one_row_per_title_and_start_time_with_the_channel_count(self):
        box, p = merged_box()
        self.assertEqual(len(p.items), 3)  # Tagesschau x3 at the same time, one later, a film
        rows = [r for r in p.rows() if not re.match(r"^(\d+ broadcasts|1 broadcast)$", r[1])]  # the group rows say how many broadcasts they hold
        self.assertEqual(rows[0][1], "3 channels, planned: RBB")
        self.assertEqual(rows[1][1].split("  ")[0], "NDR")  # alone: the channel as before
        self.assertEqual(p.grid_cells()[0][1].split("  ", 1)[1], "3 channels, planned: RBB")

    def test_the_side_lists_the_channels(self):
        box, p = merged_box()
        title, text = p.side()
        self.assertEqual(title, "Tagesschau")
        for name in ("Das Erste", "ZDF", "RBB"):
            self.assertIn(name, text)

    def test_a_planned_channel_of_a_merged_programme_is_marked_in_row_grid_and_details(self):
        box, p = merged_box()
        rows = [r for r in p.rows() if not re.match(r"^(\d+ broadcasts|1 broadcast)$", r[1])]  # the group rows say how many broadcasts they hold
        self.assertIn("3 channels", rows[0][1])
        self.assertIn("RBB", rows[0][1])  # the overview says which channel is planned
        self.assertIn("RBB", p.grid_cells()[0][1])
        self.assertIn("RBB", p.grid_all()[0][1])
        self.assertIn("Planned on RBB", p.side()[1].split("\n"))
        # a merged programme with nothing planned stays as it was
        p.key("down")
        self.assertNotIn("Planned on", p.side()[1])

    def test_record_asks_which_channel_first_and_plans_that_broadcast(self):
        box, p = merged_box()
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual(d.kind, "choice")
        self.assertFalse([c for c in box.calls if c[0] == "POST"])  # nothing before the choice
        self.assertEqual(len(d.lines), 3)
        p.dialog_done((dialog.OK, 1))  # ZDF
        posts = [c for c in box.calls if c[0] == "POST"]
        self.assertEqual(posts[0][3]["serviceReference"], "1:0:2")
        self.assertEqual(posts[0][3]["eventId"], 12)
        self.assertEqual(p.take_dialog().kind, "plan")
        self.assertFalse([c for c in box.calls if c[1].endswith("/apply")])

    def test_a_cancelled_choice_does_nothing_and_a_planned_channel_says_so(self):
        box, p = merged_box()
        p.key("ok")
        p.take_dialog()
        p.dialog_done((dialog.CANCEL, None))
        self.assertFalse([c for c in box.calls if c[0] == "POST"])
        p.key("ok")
        p.take_dialog()
        p.dialog_done((dialog.OK, 2))  # RBB is planned
        self.assertFalse([c for c in box.calls if c[0] == "POST"])
        self.assertIn("A recording is planned already", p.take_dialog().lines)

    def test_a_single_channel_still_plans_without_asking(self):
        box, p = merged_box()
        p.key("down")
        p.key("ok")
        self.assertEqual(p.take_dialog().kind, "plan")


class PanelsFollowText(unittest.TestCase):
    def test_a_short_summary_gives_a_short_panel_and_the_rest_moves_up(self):
        from blocks import detail
        short = detail.fit(u"One line.", 2)
        long_ = detail.fit(u"word " * 400, 2)
        self.assertLess(short["panel_h"], long_["panel_h"])
        self.assertEqual(long_["panel_h"], detail.PANEL_MAX_H)  # never taller than before
        self.assertEqual(short["btn_y"], 370 + short["panel_h"] + detail.BTN_GAP)
        self.assertLess(short["wpanel_y"], long_["wpanel_y"])
        self.assertGreaterEqual(short["panel_h"], detail.PANEL_MIN_H)

    def test_no_text_no_places(self):
        from blocks import detail
        f = detail.fit("", 0)
        self.assertEqual((f["panel_h"], f["wpanel_h"]), (detail.PANEL_MIN_H, 0))
        self.assertGreater(detail.fit("", 3)["wpanel_h"], detail.fit("", 1)["wpanel_h"])
        self.assertEqual(detail.fit("", 40)["wpanel_h"], detail.WHERE_MAX_H)

    def test_lines_are_counted_by_width_and_paragraph(self):
        from blocks import detail
        self.assertEqual(detail.line_count("a\nb\n\nc"), 4)
        self.assertGreater(detail.line_count("x" * 500), 4)

    def test_the_series_side_uses_the_top_when_there_is_no_still(self):
        from blocks import episodes
        with_still, without = episodes.side_ys(True), episodes.side_ys(False)
        self.assertEqual(with_still[0], 760)
        self.assertEqual(without[0], episodes.SIDE_TOP)
        self.assertGreater(without[3], with_still[3])
        self.assertEqual(without[2] + without[3], with_still[2] + with_still[3])

    def test_a_pool_moves_all_its_widgets(self):
        from blocks import chips
        moved = []

        class W(object):
            def __init__(self, n):
                self.instance = self
                self.n = n

            def move(self, pt):
                moved.append((self.n, pt))

        class Ops(object):
            point = staticmethod(lambda x, y: (x, y))
        spec = chips.detail_buttons()
        ch = chips.Chips(spec, lambda n: W(n), Ops)
        ch.move_to(500)
        self.assertEqual(len(moved), spec.count * 4)
        self.assertTrue(all(pt[1] == 500 for n, pt in moved))


if __name__ == "__main__":
    unittest.main()


class WatchNow(unittest.TestCase):
    """F-062: a programme that is on now is first something to watch; GREEN still records."""

    def _running(self, p):
        p.key("down")  # the second broadcast: the first one is planned already
        cur = p.current()
        cur["start"], cur["end"] = int(NOW) - 600, int(NOW) + 1800  # on now (the evening clock is fixed at NOW)
        return cur

    def test_ok_on_a_running_programme_offers_watch_now_and_record(self):
        box, p = make()
        cur = self._running(p)
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual((d.kind, d.lines), ("choice", ["Watch now", "Record this broadcast"]))
        p.dialog_done((dialog.OK, 0))
        self.assertEqual(p.take_native(), ("zap", cur["ref"], cur["service"]))
        self.assertIsNone(p.take_native())

    def test_the_second_choice_records_with_the_plan_shown_first(self):
        box, p = make()
        self._running(p)
        p.key("ok")
        p.take_dialog()
        p.dialog_done((dialog.OK, 1))
        d = p.take_dialog()
        self.assertEqual(d.title, "Record this broadcast")  # the plan preview, nothing is written before its OK

    def test_green_records_and_a_programme_that_is_not_running_keeps_ok_as_record(self):
        box, p = make()
        self._running(p)
        p.key("green")
        self.assertEqual(p.take_dialog().kind, "plan")
        box2, p2 = make()  # the second broadcast starts later than NOW
        p2.key("down")
        p2.key("ok")
        self.assertEqual(p2.take_dialog().kind, "plan")


if __name__ == "__main__":
    unittest.main()


class Groups(unittest.TestCase):
    def test_a_broadcast_belongs_to_the_group_of_its_start(self):
        box, p = make()
        at = lambda h, m: calendar.timegm((2026, 9, 23, h, m, 0))
        p.clock = lambda: at(19, 30)
        for (h, m), want in (((19, 0), tonight.GROUP_NOW), ((20, 0), tonight.GROUP_EARLY), ((20, 15), tonight.GROUP_PRIME),
                             ((21, 59), tonight.GROUP_PRIME), ((22, 0), tonight.GROUP_LATE), ((0, 30), tonight.GROUP_LATE)):
            self.assertEqual(p.group_of({"start": at(h, m) + (86400 if h == 0 else 0)}), want, (h, m))


class TonightRound4(unittest.TestCase):
    """rc103 device report: jump between the time groups, one way to switch the view, a short text, planned in the grid."""

    def spread(self):
        box, p = make()
        base = int(NOW)
        mk = lambda i, t, s, **kw: dict({"ref": "1:0:%d" % i, "id": i, "title": t, "service": "CH%d" % i, "start": s, "end": s + 3000, "kind": "prime"}, **kw)
        # group of each: now (start <= NOW), early/prime/late by the clock of the day (UTC here)
        day = base - base % 86400
        raw = [mk(1, "A", base - 600), mk(2, "B", day + 19 * 3600, desc="Short text of B."), mk(3, "C", day + 20 * 3600 + 1800, planned=True), mk(4, "D", day + 23 * 3600)]
        p.items = tonight.merge([p._one(b) for b in raw])
        p._build()
        return p

    def test_ch_keys_jump_from_group_to_group(self):
        p = self.spread()
        firsts = []
        for _ in range(3):
            p.key("chNext")
            firsts.append(p.current()["t"])
        self.assertEqual(firsts, ["B", "C", "D"])
        p.key("chNext")  # no group after the last one: stays
        self.assertEqual(p.current()["t"], "D")
        p.key("chPrev")
        self.assertEqual(p.current()["t"], "C")

    def test_left_and_right_jump_the_groups_in_the_time_line_and_ch_keys_in_the_grid(self):
        p = self.spread()
        p.key("right")
        self.assertEqual(p.current()["t"], "B")
        self.assertEqual(p.tab_rows()[1], 1)
        p.key("yellow")
        p.key("chNext")
        self.assertEqual(p.items[p.cur]["t"], "C")
        p.key("chPrev")
        p.key("chPrev")
        self.assertEqual(p.items[p.cur]["t"], "A")

    def test_yellow_switches_the_view_both_ways_and_keeps_the_broadcast(self):
        p = self.spread()
        p.key("chNext")
        p.key("yellow")
        self.assertEqual(p.view, tonight.GRID)
        self.assertEqual(p.current()["t"], "B")
        self.assertEqual(p.colour_labels()["yellow"], "Time line")
        p.key("right")
        p.key("yellow")
        self.assertEqual((p.view, p.current()["t"]), (tonight.LINE, "C"))
        self.assertEqual(p.colour_labels()["yellow"], "Grid")

    def test_the_side_text_has_the_guide_text_and_prime_time_only_in_its_group(self):
        p = self.spread()
        p.key("chNext")  # B, 19:00: before 20:15
        text = p.side()[1]
        self.assertIn("Short text of B.", text)
        self.assertNotIn("Prime time", text)
        p.key("chNext")  # C at 20:30
        self.assertIn("Prime time", p.side()[1])

    def test_a_planned_single_broadcast_says_so_in_the_grid(self):
        p = self.spread()
        cells = dict((t, s) for t, s in p.grid_all())
        self.assertTrue(cells["C"].startswith("REC "))  # a short mark in front of the time
        self.assertNotIn("REC", cells["B"])


class OpensAtPrimeTime(unittest.TestCase):
    def test_the_first_view_puts_the_cursor_on_the_first_broadcast_from_20_15(self):
        box = Box()
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        p = tonight.TonightPage(n, DESC, lambda: None, clock=lambda: NOW, localtime=UTC)
        p.start()
        second = p.items[1]["start"]
        real = p.group_of
        p.group_of = lambda d: tonight.GROUP_PRIME if d["start"] >= second else real(d)  # the evening reaches 20:15 at the second entry
        p._placed = False
        p.list.set_entries([])  # a first load: nothing to keep
        p._build()
        self.assertEqual(p.current()["start"], second)
        p.key("down")
        moved = p.current()["start"]
        p._build()  # a reload keeps the broadcast the cursor is on, it does not jump back to 20:15
        self.assertEqual(p.current()["start"], moved)

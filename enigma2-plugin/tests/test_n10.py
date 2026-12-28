# -*- coding: utf-8 -*-
# N10: the `month` block (pure) and the extension page controller against the
# dummy backend; the keys, words and Python 2 syntax of the new modules.
from __future__ import unicode_literals
import datetime
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import keys  # noqa: E402
import net  # noqa: E402
from blocks import common, month  # noqa: E402
from dummy_backend import Box, EXT  # noqa: E402
from pages import extension  # noqa: E402

UTC = time.gmtime
NOW = EXT["now"]  # 2026-11-23 12:00 UTC (a Monday)
D = datetime.date


def ev(start, end=None, all_day=False, title="x"):
    return {"start": start, "end": end or start + 3600, "allDay": all_day, "title": title}


class MonthBlock(unittest.TestCase):
    def test_the_grid_is_six_weeks_monday_first_with_today_and_the_cursor_marked(self):
        m = month.Month(NOW, [], UTC)
        w = m.weeks()
        self.assertEqual((len(w), [len(r) for r in w]), (6, [7] * 6))
        self.assertEqual(w[0][0].date, D(2026, 10, 26))  # 1 November 2026 is a Sunday: the grid starts the Monday before
        self.assertFalse(w[0][0].in_month)
        self.assertTrue(w[0][6].in_month)
        today = [c for r in w for c in r if c.today]
        self.assertEqual([c.date for c in today], [D(2026, 11, 23)])
        self.assertEqual([c.date for r in w for c in r if c.selected], [D(2026, 11, 23)])
        self.assertEqual(w[0][0].label, "26")

    def test_moving_by_day_week_and_month_and_back_to_today(self):
        m = month.Month(NOW, [], UTC)
        m.move_day(10)
        self.assertEqual(m.cursor, D(2026, 12, 3))
        self.assertEqual(m.heading(), "December 2026")  # the month follows the cursor
        m.move_week(-1)
        self.assertEqual(m.cursor, D(2026, 11, 26))
        m.cursor = D(2026, 1, 31)
        m.move_month(1)
        self.assertEqual(m.cursor, D(2026, 2, 28))  # a day the month lacks becomes its last
        m.move_month(-2)
        self.assertEqual(m.cursor, D(2025, 12, 28))
        m.move_month(1)
        m.go_today()
        self.assertEqual(m.cursor, D(2026, 11, 23))

    def test_events_are_on_their_days_whole_days_first_and_a_two_day_event_on_both(self):
        e = EXT["events"]
        m = month.Month(NOW, e, UTC)
        self.assertEqual([m.count(D(2026, 11, d)) for d in (23, 24, 25, 26, 27)], [0, 1, 2, 1, 0])
        m.cursor = D(2026, 11, 25)
        self.assertEqual([x.title for x in m.day_events()], ["Trip", "Dentist"])
        self.assertEqual(m.day_lines(), ["All day  Trip", "10:00  Dentist"])
        m.cursor = D(2026, 11, 23)
        self.assertEqual(m.day_lines(), ["No events on this day"])
        self.assertEqual(m.day_title(), "Mon 23.11.2026")

    def test_an_event_that_crosses_midnight_is_on_both_days_but_one_that_ends_at_midnight_is_not(self):
        late = 1795561200  # 24.11. 23:00 UTC
        m = month.Month(NOW, [ev(late, late + 7200, title="late"), ev(late - 3600, late + 3600, title="to midnight")], UTC)
        self.assertEqual(m.count(D(2026, 11, 24)), 2)
        self.assertEqual([x.title for x in m.day_events(D(2026, 11, 25))], ["late"])

    def test_a_broken_event_is_skipped_and_the_number_and_span_are_capped(self):
        m = month.Month(NOW, [{"title": "no start"}, None, {"start": "x"}, ev(NOW, NOW + 3600 * 24 * 400, True, "year")], UTC)
        self.assertEqual(len(m.events), 1)
        self.assertEqual(sum(1 for d in m._days), month.MAX_SPAN_DAYS + 1)  # not 400 days
        many = [ev(NOW + i, title="e%d" % i) for i in range(1000)]
        self.assertEqual(len(month.Month(NOW, many, UTC).events), month.MAX_EVENTS)

    def test_the_words_go_through_translate(self):
        m = month.Month(NOW, [], UTC)
        tr = lambda s: s.upper()
        self.assertEqual(m.heading(tr), "NOVEMBER 2026")
        self.assertEqual(m.weekday_names(tr)[0], "MON")
        self.assertEqual(m.day_lines(tr), ["NO EVENTS ON THIS DAY"])

    def test_a_zone_east_of_utc_moves_a_late_evening_to_the_next_day(self):
        plus2 = lambda ts: time.gmtime(ts + 7200)
        m = month.Month(NOW, [ev(1795561200)], plus2)  # 24.11. 23:00 UTC = 25.11. 01:00 local
        self.assertEqual((m.count(D(2026, 11, 24)), m.count(D(2026, 11, 25))), (0, 1))


def make(desc=None, **kw):
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    log = []
    d = desc or {"id": "ext-family-cal", "title": "Calendar", "titles": {"en": "Calendar", "de": u"Kalender"}, "block": "month", "source": "/api/v1/tv/ext/family-cal"}
    p = extension.ExtensionPage(n, d, lambda: log.append(1), clock=lambda: float(NOW), localtime=UTC, **kw)
    return box, p, log


class Page(unittest.TestCase):
    def test_the_events_load_and_the_cursor_starts_on_the_boxs_today(self):
        box, p, log = make()
        p.start()
        self.assertIsNone(p.state)
        self.assertTrue(log)
        self.assertEqual(p.month_heading(), "November 2026")
        self.assertEqual(p.month.count(D(2026, 11, 25)), 2)
        self.assertEqual(p.side()[0], "Mon 23.11.2026")

    def test_the_title_follows_the_language_and_falls_back_to_english(self):
        self.assertEqual(make(lang="de")[1].heading(), "Kalender")
        self.assertEqual(make(lang="it")[1].heading(), "Calendar")
        self.assertEqual(make({"title": "Only", "source": "x"})[1].heading(), "Only")
        self.assertTrue(isinstance(make(lang="de")[1].heading(), str))  # native str on Python 2 and 3

    def test_keys_move_by_day_week_and_month_and_yellow_goes_to_today(self):
        box, p, _ = make()
        p.start()
        p.key("right")
        p.key("down")
        self.assertEqual(p.month.cursor, D(2026, 12, 1))
        p.key("chPrev")
        self.assertEqual(p.month.cursor, D(2026, 11, 1))
        p.key("nextPage")
        p.key("yellow")
        self.assertEqual(p.month.cursor, D(2026, 11, 23))
        p.key("left")
        p.key("up")
        self.assertEqual(p.month.cursor, D(2026, 11, 15))

    def test_ok_shows_the_days_events_in_a_dialog_and_help_lists_the_keys(self):
        box, p, _ = make()
        p.start()
        p.month.cursor = D(2026, 11, 25)
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual(d.title, "Wed 25.11.2026")
        self.assertEqual(list(d.lines), ["All day  Trip", "10:00  Dentist"])
        self.assertIsNone(p.take_dialog())
        p.key("help")
        h = p.take_dialog()
        self.assertEqual(h.title, "Keys")
        self.assertIn(("YELLOW", "Today"), [tuple(l) for l in h.lines])

    def test_titles_from_the_feed_are_native_strings(self):
        box, p, _ = make()
        p.start()
        p.month.cursor = D(2026, 11, 24)
        t = p.side()[1]
        self.assertTrue(isinstance(t, str))
        self.assertIn(u"Fu\xdfball \xe4\xf6" if str is not bytes else u"Fu\xdfball \xe4\xf6".encode("utf-8"), t)

    def test_a_page_that_is_gone_a_silent_feed_and_an_offline_backend_are_states_not_crashes(self):
        box, p, _ = make({"id": "ext-gone", "title": "G", "block": "month", "source": "/api/v1/tv/ext/gone"})
        p.start()
        self.assertEqual(p.state.kind, "empty")
        box, p, _ = make()
        box.ext_answer = dict(EXT, ok=False, code="http_status", events=[])
        p.start()
        self.assertEqual(p.state.kind, "error")
        box.ext_answer = dict(EXT, ok=False, code="pending", events=[])
        p.key("ok")
        self.assertEqual(p.state.kind, "offline")
        box.ext_answer = dict(EXT, ok=False, code="timeout")  # last known events stay on screen
        p.key("ok")
        self.assertIsNone(p.state)
        self.assertEqual(p.month.count(D(2026, 11, 25)), 2)
        box, p, _ = make()
        box.offline = True
        p.start()
        self.assertEqual(p.state.kind, "offline")

    def test_a_late_answer_after_close_changes_nothing(self):
        box, p, log = make()
        box.hold = True
        p.start()
        p.close()
        box.flush()
        self.assertEqual(log, [])
        self.assertEqual(p.month.events, [])
        p.key("right")  # a closed page ignores keys
        self.assertEqual(p.month.cursor, D(2026, 11, 23))

    def test_the_page_never_holds_more_than_the_cap(self):
        box, p, _ = make()
        box.ext_answer = dict(EXT, events=[ev(NOW + i) for i in range(2000)])
        p.start()
        self.assertEqual(len(p.month.events), month.MAX_EVENTS)


class Words(unittest.TestCase):
    def test_the_month_page_has_keys_without_a_double_binding_and_the_yellow_label_is_today(self):
        m = keys.action_map("month")
        self.assertEqual(len(m), len(keys.PAGES["month"]))
        self.assertEqual(common.colour_labels("month")["yellow"], "Today")
        self.assertIn(("YELLOW", "Today"), keys.help_lines("month"))
        self.assertNotIn(("YELLOW", "Filter"), keys.help_lines("month"))


if __name__ == "__main__":
    unittest.main()

# -*- coding: utf-8 -*-
# The month block (N10, docs/PLAN_TV.md stage 6): a calendar month with the
# days that have events and, beside it, the events of the day under the cursor.
# Pure model over the events `tv/ext/{id}` sends (start, end in UTC seconds,
# allDay, title); no enigma2 and no layout. What it draws is untested until D1
# (the skin fragment is written there). Python 2.7 and 3.
#
# Days are the TV's local days (`localtime` is injectable): the backend reads a
# whole-day event in the box's zone, so its start is the box's local midnight.
# A timed event that crosses midnight is on both days; one that ends exactly at
# midnight is not on the next. Nothing here holds more than MAX_EVENTS events
# or spreads one over more than MAX_SPAN_DAYS days (memory, T-D13).
from __future__ import print_function

import datetime
import time

from ._imp import facts

WIDGETS = ("month_panel", "side_panel", "day_ring", "month_title", "weeks", "side_title", "side_text")
MAX_EVENTS = 400
MAX_SPAN_DAYS = 62
WEEKDAYS = ("Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December")
ALL_DAY = "All day"
TODAY = "Today"
NO_EVENTS = "No events on this day"

_DAY = datetime.timedelta(days=1)


def _date(tm):
    return datetime.date(tm.tm_year, tm.tm_mon, tm.tm_mday)


def _add_months(d, n):
    """The same day number n months on; a day the month does not have becomes its last day."""
    m = d.year * 12 + (d.month - 1) + n
    y, mo = divmod(m, 12)
    mo += 1
    last = (datetime.date(y + (mo == 12), mo % 12 + 1, 1) - _DAY).day
    return datetime.date(y, mo, min(d.day, last))


class Event(object):
    def __init__(self, start, end, all_day, title):
        self.start, self.end, self.all_day, self.title = start, end, all_day, title


class Cell(object):
    """One day of the grid."""

    def __init__(self, date, in_month, count, today, selected):
        self.date, self.in_month, self.count, self.today, self.selected = date, in_month, count, today, selected

    @property
    def label(self):
        return "%2d" % self.date.day


class Month(object):
    def __init__(self, now, events=(), localtime=time.localtime):
        self.localtime = localtime
        self.today = _date(localtime(now))
        self.cursor = self.today
        self.events = []
        self._days = {}
        self.set_events(events)

    # --- the data ---
    def set_events(self, events):
        """`events` are the dicts of the backend; a broken one is skipped. The cursor stays where it is."""
        parsed = []
        for e in list(events or [])[:MAX_EVENTS]:
            try:
                start, end = int(e["start"]), int(e.get("end") or e["start"])
                title = e.get("title") or ""
                parsed.append(Event(start, max(end, start), bool(e.get("allDay")), title))
            except (KeyError, TypeError, ValueError, AttributeError):
                continue
        parsed.sort(key=lambda ev: (ev.start, not ev.all_day, ev.title))
        self.events = parsed
        days = {}
        for ev in parsed:
            first = _date(self.localtime(ev.start))
            last = _date(self.localtime(max(ev.start, ev.end - 1)))
            span = min((last - first).days, MAX_SPAN_DAYS)
            for i in range(span + 1):
                days.setdefault(first + datetime.timedelta(days=i), []).append(ev)
        self._days = days

    def count(self, date):
        return len(self._days.get(date, ()))

    def day_events(self, date=None):
        """The events of a day (default: under the cursor), whole-day ones first."""
        evs = list(self._days.get(date or self.cursor, ()))
        evs.sort(key=lambda ev: (not ev.all_day, ev.start, ev.title))
        return evs

    # --- moving ---
    def move_day(self, n):
        self.cursor = self.cursor + datetime.timedelta(days=n)

    def move_week(self, n):
        self.move_day(7 * n)

    def move_month(self, n):
        self.cursor = _add_months(self.cursor, n)

    def go_today(self):
        self.cursor = self.today

    # --- the grid ---
    def weeks(self):
        """Six rows of seven Cells, Monday first, for the month of the cursor."""
        first = self.cursor.replace(day=1)
        start = first - datetime.timedelta(days=first.weekday())
        rows = []
        for w in range(6):
            row = []
            for i in range(7):
                d = start + datetime.timedelta(days=7 * w + i)
                row.append(Cell(d, d.month == first.month, self.count(d), d == self.today, d == self.cursor))
            rows.append(row)
        return rows

    # --- words ---
    def heading(self, translate=None):
        tr = facts.texty(translate)
        return u"%s %d" % (tr(MONTHS[self.cursor.month - 1]), self.cursor.year)

    def weekday_names(self, translate=None):
        tr = facts.texty(translate)
        return [tr(w) for w in WEEKDAYS]

    def day_title(self, translate=None):
        tr = facts.texty(translate)
        d = self.cursor
        return u"%s %02d.%02d.%d" % (tr(WEEKDAYS[d.weekday()]), d.day, d.month, d.year)

    def day_lines(self, translate=None):
        """The day's events as `time  title` lines; a day with none says so."""
        tr = facts.texty(translate)
        out = []
        for ev in self.day_events():
            if ev.all_day:
                when = tr(ALL_DAY)
            else:
                t = self.localtime(ev.start)
                when = "%02d:%02d" % (t.tm_hour, t.tm_min)
            out.append(u"%s  %s" % (when, facts.text(ev.title)))
        return out or [tr(NO_EVENTS)]

# -*- coding: utf-8 -*-
# The settings block: one generic list over the schema of `GET /tv/settings`
# (sections, items, types, choices) plus the values. Nothing per setting is
# coded here. In version 1 the list is read-only on the TV: changing a value
# is the web's job until `PATCH tv/settings` exists (stage 2 of the plan).
from __future__ import print_function

from ._imp import texts

WIDGETS = ("settings_panel", "settings")

HEADER = "header"
ITEM = "item"


class Row(object):
    def __init__(self, kind, label, value="", key=None):
        self.kind = kind
        self.label = label  # a code or a plain name
        self.value = value
        self.key = key


class SettingsList(object):
    def __init__(self, answer):
        self.schema = answer.get("sections") or []
        self.values = answer.get("values") or {}
        self.rows = []
        for s in self.schema:
            self.rows.append(Row(HEADER, s.get("title", "")))
            for it in s.get("items") or []:
                self.rows.append(Row(ITEM, it.get("label", it.get("key", "")), key=it.get("key"), value=None))
        self._items = dict((it.get("key"), it) for s in self.schema for it in (s.get("items") or []))
        # The cursor rests on items only; headers are skipped.
        self.cursor = self._first_item()
        self.rev = 0  # counts the changes of a value, so the screen draws the list again

    def set_value(self, key, value):
        self.values[key] = value
        self.rev += 1

    def _first_item(self):
        for i, r in enumerate(self.rows):
            if r.kind == ITEM:
                return i
        return 0

    def move(self, d):
        """up/down: to the next item in that direction, headers skipped; stays at the ends."""
        i = self.cursor
        while True:
            j = i + (1 if d > 0 else -1)
            if j < 0 or j >= len(self.rows):
                return
            i = j
            if self.rows[i].kind == ITEM:
                self.cursor = i
                return

    def current(self):
        return self.rows[self.cursor] if self.rows else None

    def value_text(self, key, translate=None):
        """The value of an item as words: On / Off, the number with its unit, the label of the choice."""
        it = self._items.get(key) or {}
        return self.format(key, self.values.get(key, it.get("default")), translate)

    def format(self, key, v, translate=None):
        """Any value of an item as words (the plan preview shows the old and the new one)."""
        tr = translate or (lambda s: s)
        it = self._items.get(key) or {}
        kind = it.get("type")
        if kind == "switch":
            return tr("On") if v else tr("Off")
        if kind == "choice":
            for c in it.get("choices") or []:
                if str(c.get("value")) == str(v):
                    return texts.text(c.get("label", ""), translate)
            return str(v)
        if kind == "number":
            unit = it.get("unit")
            if not unit:
                return "%s" % (v,)
            if unit == "hours" and isinstance(v, int) and v % 24 == 0:  # 0 asks every time, 720 hours read better as 30 days
                return tr("Always ask") if v == 0 else "%d %s" % (v // 24, tr("day") if v == 24 else tr("days"))
            if unit == "seconds":
                return "%s s" % (v,)
            return "%s %s" % (v, tr(unit) if unit in _UNITS else unit)
        return "" if v is None else "%s" % (v,)

    def item(self, key):
        return self._items.get(key) or {}

    def value(self, key):
        it = self.item(key)
        return self.values.get(key, it.get("default"))

    def proposal(self, key, direction=1):
        """The value one step on from the current one (a switch flips, a choice goes to the next
        choice and round, a number steps and stays within min and max; OK on a number at its top
        starts again at the bottom; left and right clamp). `direction` is 0 for OK, -1 and 1 for
        left and right. None when there is nothing to change."""
        it = self.item(key)
        kind, cur = it.get("type"), self.value(key)
        if kind == "switch":
            return not bool(cur)
        if kind == "choice":
            vals = [c.get("value") for c in it.get("choices") or []]
            if not vals:
                return None
            at = [str(v) for v in vals].index(str(cur)) if str(cur) in [str(v) for v in vals] else -1
            return vals[(at + (-1 if direction < 0 else 1)) % len(vals)]
        if kind == "number":
            lo, hi = int(it.get("min", 0)), int(it.get("max", 0))
            step = number_step(lo, hi)
            cur = int(cur or 0)
            if direction == 0:  # OK: up, and round to the bottom after the top
                return lo if cur >= hi else min(hi, cur + step)
            nxt = max(lo, min(hi, cur + (step if direction > 0 else -step)))
            return None if nxt == cur else nxt
        return None

    def display(self, translate=None):
        """The list source: (text, value) per row; a section header has no value."""
        out = []
        for r in self.rows:
            if r.kind == HEADER:
                out.append((texts.text(r.label, translate).upper(), ""))
            else:
                out.append((texts.text(r.label, translate), self.value_text(r.key, translate)))
        return out


def number_step(lo, hi):
    """One press moves a small range by 1, a wide one by about a twentieth (3 to 60 seconds: 1; 0 to 720 hours: 36)."""
    return max(1, (hi - lo) // 20)


# Unit words the backend sends as codes; they are in the catalogues as plain words.
_UNITS = ("hours", "seconds")

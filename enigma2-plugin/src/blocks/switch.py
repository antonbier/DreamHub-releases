# -*- coding: utf-8 -*-
# The switch block (E3): the switches of an app (`tv/ext/<id>` of block `switch`), one row each with its figures. LEFT and
# RIGHT choose the wanted state (nothing is sent), the change shows as one line in the row, OK saves it through the
# action route (the backend answers with a plan; the TV shows it and applies on OK), EXIT drops the change. The value
# kind is read from the action (`kind`): a kind is one small class in KINDS, so a number range (a dimmer) or a choice
# follows without a change to the page or the screen; a kind this block has no class for is shown, not changed.
# Pure model, no enigma2.
from __future__ import print_function

from ._imp import facts

WIDGETS = ("switch_title", "switch_line", "sw_panel_l", "sw_panel_r", "sw_cap_l", "sw_name", "sw_arrow_l", "sw_ring", "sw_state", "sw_arrow_r", "sw_change", "sw_hint", "sw_cap_r") + tuple("mv%d" % i for i in range(6)) + tuple("ml%d" % i for i in range(6))


class SwitchKind(object):
    """on / off. `value()` is what the action route is sent."""

    kind = "switch"

    @staticmethod
    def initial(row):
        return row.get("on")

    @staticmethod
    def step(current, delta):
        """RIGHT is on, LEFT is off (a key that already is the state changes nothing)."""
        return True if delta > 0 else False

    @staticmethod
    def value(v):
        return "on" if v else "off"

    @staticmethod
    def text(v, tr):
        if v is None:
            return facts.text(tr("Unknown"))
        return facts.text(tr("On" if v else "Off"))


KINDS = {"switch": SwitchKind}  # later: "number" (min, max, step), "choice"


class Row(object):
    def __init__(self, d):
        self.action = d.get("action") or ""
        self.label = facts.text(d.get("label"))
        self.kind = d.get("kind") or "switch"
        self.on = d.get("on")
        self.measures = [(facts.text(m.get("label")), facts.text(m.get("value"))) for m in d.get("measures") or [] if isinstance(m, dict)]
        self.handler = KINDS.get(self.kind)
        self.pending = None  # the wanted value, None = no change

    @property
    def editable(self):
        return self.handler is not None and bool(self.action)

    def dirty(self):
        return self.pending is not None and self.pending != self.handler.initial({"on": self.on})


class Switches(object):
    def __init__(self, rows=()):
        self.rows = [Row(d) for d in rows if isinstance(d, dict)]
        self.cursor = 0

    def __len__(self):
        return len(self.rows)

    def current(self):
        return self.rows[self.cursor] if self.rows else None

    def move(self, d):
        if self.rows:
            self.cursor = max(0, min(len(self.rows) - 1, self.cursor + d))

    def step(self, delta):
        """LEFT / RIGHT on the row under the cursor."""
        r = self.current()
        if r is not None and r.editable:
            r.pending = r.handler.step(r.pending if r.pending is not None else r.handler.initial({"on": r.on}), delta)

    def dirty(self):
        return any(r.dirty() for r in self.rows)

    def drop(self):
        for r in self.rows:
            r.pending = None

    def at_top(self):
        return self.cursor == 0

    def wanted(self):
        """(action, value) the current row would save, or None when it has no change."""
        r = self.current()
        if r is None or not r.dirty():
            return None
        return r.action, r.handler.value(r.pending)

    def rows_for_list(self, translate=None):
        """The list source: (name and state line, figures line) per row. The change is one line in the row: `Off -> On`."""
        tr = translate or (lambda s: s)
        out = []
        for r in self.rows:
            h = r.handler or SwitchKind
            state = h.text(r.on, tr) if r.handler else facts.text(tr("Not supported here"))
            if r.dirty():
                state = u"%s  ->  %s   (%s)" % (state, h.text(r.pending, tr), facts.text(tr("OK saves, EXIT cancels")))
            elif r.editable:
                state = u"< %s >" % state if r is self.current() else state
            figures = u"   ".join(u"%s %s" % (a, b) if a and b else (a or b) for a, b in r.measures)
            out.append((u"%s    %s" % (r.label, state), figures))
        return out

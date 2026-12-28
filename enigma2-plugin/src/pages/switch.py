# -*- coding: utf-8 -*-
# The page of an app with switches (E3): `tv/ext/<id>` of block `switch`. LEFT / RIGHT choose the wanted state, OK sends
# the action id and the value to `POST tv/ext/<id>/action` (nothing else: no command, no address, no credential), shows
# the plan the backend answers with and applies it on the person's OK (preview and confirm, as everywhere). EXIT drops a
# change that was not saved, then leaves. The page knows no vendor.
from __future__ import print_function

import time

from ._imp import common, dialog, facts, keys, net, states, switch as switchblock
from . import navigation
from .extension import title_for


class SwitchPage(object):
    keys_page = "switch"

    def __init__(self, net_, descriptor, on_change=None, clock=None, localtime=time.localtime, lang="en", translate=None):
        self.net = net_
        self.desc = descriptor or {}
        self.clock = clock or time.time
        self.lang = lang
        self._tr = translate or (lambda s: s)
        self.switches = switchblock.Switches()
        self.state = None
        self.dialog = None
        self.closed = False
        self.message = ""  # one line under the list (saved, nothing to change, ...)
        self._on_change = on_change
        self._gen = 0
        self._plan = None  # the id of the plan the dialog shows
        self._plan_dlg = None  # that dialog: only its own result may apply or drop the plan (N-01)
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1

    def start(self):
        self.state = None
        self._gen += 1
        gen = self._gen
        source = self.desc.get("source")
        if not source:
            self.state = states.empty()
            self._changed()
            return
        self.net.ext_page(net.to_bytes(source), lambda r: self._got(gen, r))

    def _got(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.state = states.empty() if r.code == "tv_page_unknown" else states.for_result(r)
        else:
            d = r.data
            cur = self.switches.cursor
            self.switches = switchblock.Switches(d.get("switches") or [])
            self.switches.cursor = min(cur, max(0, len(self.switches) - 1))
            if not d.get("ok", True) and not len(self.switches):
                self.state = states.State(states.OFFLINE if d.get("code") == "pending" else states.ERROR)
            elif not len(self.switches):
                self.state = states.empty()
        self._changed()

    # --- what the screen shows ---
    def heading(self, translate=None):
        return title_for(self.desc, self.lang)

    def rows(self, translate=None):
        return self.switches.rows_for_list(translate or self._tr)

    def line(self, translate=None):
        return self.message

    def view(self, translate=None):
        """What the screen draws for the switch under the cursor (the mock's two panels, board 6): its name, the state box,
        the change line, the hint and up to six figures."""
        tr = translate or self._tr
        r = self.switches.current()
        if r is None:
            return None
        h = r.handler or switchblock.SwitchKind
        state = h.text(r.on, tr) if r.handler else facts.native(tr("Not supported here"))
        change = ""
        if r.dirty():
            change = u"%s:  %s  ->  %s" % (r.label, state, h.text(r.pending, tr))
            state = h.text(r.pending, tr)
        return {"name": r.label, "state": state, "editable": r.editable, "change": change or self.message,
                "hint": facts.native(tr("OK saves, EXIT cancels")) if r.editable else "",
                "measures": r.measures[:6], "caption": facts.native(tr("Switch")), "measures_caption": facts.native(tr("Measurements"))}

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        return common.colour_labels("switch", translate)

    def tick(self):
        """The screen's timer calls every page; this page has nothing to do on a tick."""

    def at_top(self):
        return self.switches.at_top()

    def can_go_up(self):
        """EXIT first drops a change that is not saved (the screen asks before it closes)."""
        return self.switches.dirty()

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action == "ok" and self.state.retry:
                self.start()
            elif action == "help":
                self._help()
            return
        s = self.switches
        if action == "up":
            s.move(-1)
        elif action == "down":
            s.move(1)
        elif action == "left":
            s.step(-1)
            self.message = ""
        elif action == "right":
            s.step(1)
            self.message = ""
        elif action == "back":
            s.drop()
        elif action == "ok":
            self._save()
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    def _save(self):
        w = self.switches.wanted()
        if w is None:
            self.message = facts.native(self._tr("Nothing to change"))
            self._changed()
            return
        ext = (self.desc.get("id") or "")[len("ext-"):]
        gen = self._gen
        action, value = w
        self.net.post(net.API + b"/tv/ext/" + net.to_bytes(ext) + b"/action", {"action": action, "value": value}, lambda r: self._planned(gen, r))

    def _planned(self, gen, r):
        if gen != self._gen or self.closed:
            return
        if not r.ok:
            self.switches.drop()
            self.state = states.for_result(r)
            self._changed()
            return
        plan = r.data.get("plan") or {}
        if r.data.get("noop") or not plan.get("id"):
            self.switches.drop()
            self.message = facts.native(self._tr("Nothing to change"))
            self._changed()
            return
        self._plan = plan["id"]
        lines = [facts.native(plan.get("summary"))] + [facts.native(c) for c in (plan.get("changes") or []) if isinstance(c, (str, type(u"")))]
        self.dialog = self._plan_dlg = dialog.Dialog.plan("Switch", [l for l in lines if l])
        self._changed()

    def dialog_done(self, result):
        if self._plan is None or (self.delivering is not None and self.delivering is not self._plan_dlg):
            return  # nothing asked, or the result of another dialog (the help)
        pid, self._plan, self._plan_dlg = self._plan, None, None
        if not pid or result is None or result[0] != dialog.OK:
            self.switches.drop()
            self._changed()
            return
        gen = self._gen

        def applied(r):
            if gen != self._gen or self.closed:
                return
            self.switches.drop()
            if r.ok:
                self.message = facts.native(self._tr("Saved"))
                self.start()  # read the state again
                return
            self.state = states.for_result(r)
            self._changed()
        self.net.post(net.API + b"/plans/" + net.to_bytes(pid) + b"/apply", {}, applied)

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

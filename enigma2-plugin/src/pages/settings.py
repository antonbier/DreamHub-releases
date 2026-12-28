# -*- coding: utf-8 -*-
# The settings page: the generic list over `GET /tv/settings`. The sofa list
# (EDITABLE: the next-episode offer, its wait, the evening sentence) can be
# changed here: OK steps a value (a switch flips, a choice goes on, a number
# goes up), LEFT and RIGHT step a number or a choice down and up; the change is
# a `PATCH tv/settings` without `confirm` first, its preview is shown, and only
# OK in that dialog saves it (`confirm: true`). Everything else says where to
# change it (who the TV is and the PIN are the web's).
from __future__ import print_function

from ._imp import common, dialog, facts, keys, net, settings, states, texts


EDITABLE = ("tv.nextEpisode", "tv.nextEpisodeWait", "tv.confirmExit", "tv.largeText", "tv.forYouAI")  # the backend refuses any other key


class SettingsPage(object):
    keys_page = "settings"

    def __init__(self, net_, descriptor, on_change=None, translate=None):
        self.net = net_
        self.desc = descriptor
        self.list = None
        self.state = None
        self.dialog = None
        self.closed = False
        self._on_change = on_change
        self._tr = translate or (lambda s: s)
        self._pending = None  # (key, value) waiting for the person's OK in the preview
        self._ask_dlg = None  # the preview dialog `_pending` belongs to: only its own result may save it (H1)
        self.delivering = None  # the dialog whose result is being delivered (set by the screen)
        self._busy = False

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def start(self):
        self.state = None
        self.net.get(net.to_bytes(self.desc.get("source") or "/api/v1/tv/settings"), None, self._got)

    def _got(self, r):
        if self.closed:
            return
        if not r.ok:
            self.state = states.for_result(r)
        elif not (r.data.get("sections") or []):
            self.state = states.empty()
        else:
            self.list = settings.SettingsList(r.data)
        self._changed()

    def close(self):
        self.closed = True
        self.list = None

    def display(self, translate=None):
        """(label, value) per row. The value says what the row allows before any key is pressed: arrows around it where the TV can change it, a note where only the phone can."""
        if not self.list:
            return []
        tr = translate or self._tr
        out = []
        for r, (label, value) in zip(self.list.rows, self.list.display(translate)):
            if r.kind != settings.HEADER:
                if r.key in EDITABLE:
                    value = "%s %s %s" % (facts.native(u"\u2039"), facts.native(value), facts.native(u"\u203a"))
                else:
                    value = "%s  (%s)" % (facts.native(value), facts.native(tr("set on the phone")))
            out.append((label, value))
        return out

    VISIBLE = 10  # rows the list shows at once (the panel's height / its row height)
    _top = 0

    def window(self, rows, size=None):
        """(first row, the rows to show): the list scrolls by as little as the cursor needs, so the rows around it stay in view instead of the
        whole list jumping a page (F-120). The header above the first shown item stays with it."""
        size = size or self.VISIBLE
        cur = self.list.cursor if self.list is not None else 0
        top = min(self._top, max(0, len(rows) - size))
        if cur < top:
            top = cur
        elif cur >= top + size:
            top = cur - size + 1
        if top > 0 and top == cur and self.list.rows[top - 1].kind == settings.HEADER:
            top -= 1  # the cursor is on the first row of a section: show its heading
        self._top = top
        return top, rows[top:top + size]

    def at_top(self):
        return self.list is None or self.list.cursor <= self.list._first_item()

    def status_line(self, translate=None):
        return ""

    def colour_labels(self, translate=None):
        row = self.list.current() if self.list else None
        # on a row only the phone can change, OK shows the code (F-058): say so instead of "Change"
        hint = "OK On the phone | EXIT Close" if row is not None and row.kind != settings.HEADER and row.key not in EDITABLE else None
        return common.colour_labels("settings", translate, hint=hint)

    def tick(self):
        pass

    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action in ("ok",) and self.state.retry:
                self.start()
            elif action == "help":
                self._help()
            return
        if action == "up":
            self.list.move(-1)
        elif action == "down":
            self.list.move(1)
        elif action in ("ok", "left", "right"):
            self._change({"ok": 0, "left": -1, "right": 1}[action])
            return
        elif action == "help":
            self._help()
            return
        self._changed()

    def _change(self, direction):
        row = self.list.current() if self.list else None
        if row is None or self._busy:
            return
        if row.key not in EDITABLE:
            if direction == 0:
                # A row only the phone can change: OK shows the code to open DreamHub there (review finding F-058).
                self.dialog = dialog.Dialog.phone_default(self.net)
                self._changed()
            return
        value = self.list.proposal(row.key, direction)
        if value is None:
            return
        self._busy = True

        def got(r):
            self._busy = False
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                lines = self._preview_lines(r.data.get("changes") or [])
                if lines:
                    self._pending = (row.key, value)
                    self.dialog = self._ask_dlg = dialog.Dialog.plan("Change setting", lines)
            self._changed()
        self.net.patch_settings({row.key: value}, False, got)

    def _preview_lines(self, changes):
        out = []
        for c in changes:
            k = c.get("key")
            label = texts.text(c.get("label") or (self.list.item(k).get("label") if k else "") or k or "", self._tr)
            out.append("%s: %s -> %s" % (facts.native(label), facts.native(self.list.format(k, c.get("from"), self._tr)),
                                         facts.native(self.list.format(k, c.get("to"), self._tr))))
        return out

    def dialog_done(self, result):
        """The preview ended: OK saves exactly what it showed, anything else leaves the setting as it was."""
        if self.delivering is not None and self.delivering is not self._ask_dlg:
            return  # the result of another dialog (the key help, the phone code): it never saves the previewed value (H1)
        pending, self._pending = self._pending, None
        if pending is None or result is None or result[0] != dialog.OK:
            return
        key, value = pending
        self._busy = True

        def got(r):
            self._busy = False
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            elif r.data.get("applied"):
                self.list.set_value(key, value)
            self._changed()
        self.net.patch_settings({key: value}, True, got)

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

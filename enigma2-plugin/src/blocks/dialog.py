# -*- coding: utf-8 -*-
# The dialog block: a message, a plan preview (lines from a `plan` call, green
# applies, red cancels) and a PIN pad. The multi-tap strip is the same one
# PlexDream uses for text (docs/ARCHITECTURE.md, "Number-key input"): the digit
# key gives the first letter on a first press, the next on a quick second one,
# the digit itself last.
from __future__ import print_function

import textwrap
import time

WIDGETS = ("dialog_panel", "dialog_keys", "dialog_title", "dialog_text", "dialog_list", "dialog_input", "dialog_strip", "dialog_qr", "dialog_btn_a", "dialog_btn_b")

PIN_GAP = 10
OK = "ok"
CANCEL = "cancel"

# The digit comes after the lower-case letters and before the capitals (as in PlexDream).
STRIPS = {
    "0": u" 0",
    "1": u".,-_@1",
    "2": u"abc\u00e42ABC\u00c4",
    "3": u"def\u00e93DEF\u00c9",
    "4": u"ghi4GHI",
    "5": u"jkl5JKL",
    "6": u"mno\u00f66MNO\u00d6",
    "7": u"pqrs\u00df7PQRS",
    "8": u"tuv\u00fc8TUV\u00dc",
    "9": u"wxyz9WXYZ",
}
TAP_WINDOW = 1.0  # seconds within which the same key goes on to the next letter


class MultiTap(object):
    """Text from the number keys. `clock` is injectable (the tests)."""

    def __init__(self, clock=None, window=TAP_WINDOW, max_len=64):
        self.clock = clock or time.time
        self.window = window
        self.max_len = max_len
        self.text = u""
        self._key = None
        self._n = 0
        self._at = 0.0

    def press(self, key):
        key = str(key)
        strip = STRIPS.get(key)
        if strip is None:
            return self.text
        now = self.clock()
        if key == self._key and now - self._at <= self.window and self.text:
            self._n = (self._n + 1) % len(strip)
            self.text = self.text[:-1] + strip[self._n]
        elif len(self.text) < self.max_len:
            self._key, self._n = key, 0
            self.text += strip[0]
        self._at = now
        return self.text

    def strip(self, key=None):
        """The strip of the key last pressed (or of `key`), the letter now chosen shown in [ ]."""
        k = str(key) if key is not None else self._key
        s = STRIPS.get(k)
        if s is None:
            return u""
        return u"".join(u"[%s]" % ch if i == self._n and key is None else ch for i, ch in enumerate(s))

    def backspace(self):
        self.text = self.text[:-1]
        self._key = None
        return self.text

    def commit(self):
        self._key = None


class PinPad(object):
    """A PIN is digits: a digit key enters the digit at once (the strip is shown
    only as a hint for what the same key types elsewhere); left deletes one."""

    def __init__(self, max_len=8, min_len=1):
        self.max_len = max_len
        self.min_len = min_len
        self.digits = ""

    def press(self, d):
        d = str(d)
        if d.isdigit() and len(d) == 1 and len(self.digits) < self.max_len:
            self.digits += d
        return self.digits

    def backspace(self):
        self.digits = self.digits[:-1]
        return self.digits

    def shown(self):
        """What the screen shows: a dot per digit (never the PIN itself)."""
        return u"● " * len(self.digits)

    def ready(self):
        return len(self.digits) >= self.min_len


def _text(x):
    return x.decode("utf-8", "replace") if isinstance(x, bytes) else x


class Fmt(object):
    """A line with numbers or names in it: the screen translates `msgid` and fills the `args` in."""

    def __init__(self, msgid, *args):
        self.msgid = msgid
        self.args = args

    def __eq__(self, other):
        return isinstance(other, Fmt) and (self.msgid, self.args) == (other.msgid, other.args)

    def __ne__(self, other):
        return not self == other

    def __hash__(self):
        return hash((self.msgid, self.args))

    def text(self, translate=None):
        """The line as text. The translation is UTF-8 bytes on Python 2 (a German catalogue) and so are names from the native `str` world:
        both are decoded before the format meets them (`u"%s" % bytes` raises on the first umlaut); numbers stay numbers (`%d`)."""
        fmt = _text((translate or (lambda s: s))(self.msgid))
        return fmt % tuple(_text(a) if isinstance(a, bytes) else a for a in self.args)


class Dialog(object):
    """One dialog: `kind` message, plan or pin. `key(action)` returns None while
    it stays open, or a result: (OK, value) / (CANCEL, None). `value` is the PIN for a pin."""

    def __init__(self, kind, title, lines=(), green=None, red=None, pad=None):
        self.kind = kind
        self.title = title  # a code or a plain text
        self.lines = list(lines)
        self.green = green if green is not None else "OK"
        self.red = red if red is not None else "Cancel"
        self.pad = pad
        self.result = None
        # Which button OK presses: a question that changes something starts on Cancel, so a stray OK does nothing (owner, 2026-12-07).
        self.focus = "red" if kind == "plan" else "green"
        self.undrawn = False  # the screen could not draw the body: nothing that confirms works (see `key`, `tick`, `buttons`)
        self.pinned = 0  # a long plan scrolls with UP / DOWN: the first `pinned` lines stay (what it does), the rest is the list (F-114)
        self.top = 0
        self._rows = None

    @classmethod
    def message(cls, title, lines=()):
        return cls("message", title, lines, red="")

    SCAN = "Scan the code with your phone's camera, or open this address in its browser:"
    LOOKING = "Looking for the address ..."
    NO_ADDRESS = ("No address a phone can use was found.", "Connect the box to your home network, then press OK to try again.")
    NO_PICTURE = ("The picture could not be loaded. Open this address in your phone's browser:", "Press OK to try again.")

    @classmethod
    def phone(cls, title, lines, url="", net=None):
        """*Open on your phone*: a big QR code beside the address. `url` is the household's own address (a reverse proxy)
        or empty for the box's LAN address; `net` fetches the picture (the screen asks it). `state` is what the dialog says:
        loading (the address is being asked, or its picture is on the way: the address when it is known, no scan
        instruction yet), ready (the picture is there: the scan instruction and the address), nopicture (the address,
        the picture failed) or noaddress (the box names none: no scan instruction, no picture); in the last two OK
        tries again (`retry`), once per press, never by itself."""
        d = cls("qr", title, lines, red="")
        d.url = url
        d.net = net
        d.state = "ready"
        d.address = url
        d.retry = False
        return d

    def phone_state(self, state, address=None):
        """Say what the phone dialog says now (see `phone`): the lines follow the state."""
        self.state = state
        if getattr(self, "pair_path", None) is not None:  # the pairing code: the code stays on the screen in every state
            self.retry = False
            self.green = "OK" if state == "expired" else ""  # OK is offered (and works) only to ask for a fresh code
            if state == "expired":  # the code is dead: it is not shown any more, OK asks for a new one
                self.lines = [Fmt(self.PAIR_EXPIRED), Fmt(self.PAIR_RENEW)]
                return
            self.lines = [self.code] if state == "loading" else ([Fmt(self.PAIR_NOPICTURE), self.code] if state == "nopicture" else [Fmt(self.PAIR_SCAN), self.code])
            return
        if address:
            self.address = address
        self.retry = False
        if state == "loading":
            self.lines = [self.address] if self.address else [self.LOOKING]
        elif state == "ready":
            self.lines = [Fmt(self.SCAN), self.address]
        elif state == "nopicture":
            self.lines = [self.NO_PICTURE[0], self.address, self.NO_PICTURE[1]]
        elif state == "noaddress":
            self.lines = list(self.NO_ADDRESS)

    @classmethod
    def phone_default(cls, net, url=""):
        """The phone dialog as every page opens it: the code, what to do with it and the address (the screen adds the box's own)."""
        return cls.phone("Open on your phone", [Fmt(cls.SCAN)] + ([url] if url else []), url=url, net=net)

    PAIR_SCAN = "Scan the code with your phone's camera, then enter this code if it asks:"
    PAIR_NOPICTURE = "The picture could not be loaded. Open DreamHub on your phone, then enter this code:"
    PAIR_EXPIRED = "This code has run out."
    PAIR_RENEW = "Press OK for a new code."

    @classmethod
    def pair(cls, net, title, code, attempt, base=""):
        """*Connect a phone* (the first-start wizard): the QR code of the pairing page and the one-time `code` under it. The picture is asked
        for with the `attempt` (the box puts the code into the address it encodes, for its own address or for `base` when the household has
        its own); the code itself is only ever on the screen, never in a request. `poll` (set by the wizard) is called every two seconds by
        the screen: the dialog closes with the request that came in (`wake`). When the code has run out the dialog says so (`expire`) and OK
        asks for a fresh one. The code never goes into a log."""
        d = cls("qr", title, [Fmt(cls.PAIR_SCAN), code], green="", red="")  # no OK in the footer: only an expired code has one to give (G1)
        d.url = ""
        d.net = net
        d.state = "ready"
        d.address = ""
        d.retry = False
        d.code = code
        d.pair_path = (attempt, base)
        d.poll = None
        d.wake = None
        d.redraw = None
        return d

    @classmethod
    def plan(cls, title, lines, green="OK"):
        """A preview of what will change: nothing happens before green (`green` names the action when "OK" is too vague)."""
        return cls("plan", title, lines, green=green, red="Cancel")

    @classmethod
    def confirm(cls, title, lines=()):
        """A yes / no question (green is yes, red is no)."""
        return cls("plan", title, lines, green="Yes", red="No")

    @classmethod
    def pin(cls, title="Enter the PIN", max_len=8):
        return cls("pin", title, (), pad=PinPad(max_len=max_len))

    @classmethod
    def choice(cls, title, entries):
        """A short list (the MENU key of a page): up/down move, OK returns (OK, index of the entry)."""
        d = cls("choice", title, entries, green="OK", red="Cancel")
        d.cursor = 0
        return d

    @classmethod
    def countdown(cls, title, lines, seconds):
        """*Next episode in n seconds*: OK starts now, red cancels, and the end of the
        count is OK (the offer was the person's setting: tv.nextEpisode)."""
        d = cls("countdown", title, lines, green="OK", red="Cancel")
        d.left = max(1, int(seconds))
        return d

    def buttons(self):
        """[(key, label)] of the visible buttons, the first on the left: the answers of a plan, a question and the countdown
        (Confirm, Cancel), or the one OK of a message. A PIN pad and a list have none (their own keys do it)."""
        if self.undrawn and self.kind in self.CONFIRMS:
            return [("red", self.red)] if self.red else []  # no confirm button for a body that was not seen
        if self.kind in ("plan", "countdown"):
            return [("green", self.green), ("red", self.red)] if self.red else [("green", self.green)]
        if self.kind == "message":
            return [("green", self.green)]
        return []

    CONFIRMS = ("plan", "countdown", "choice", "pin")  # what a green / OK answers with a value or a go-ahead (a message only closes)

    def tick(self):
        """One second passed (a countdown); the result when it reaches zero, else None."""
        if self.kind != "countdown" or self.result is not None or self.undrawn:
            return self.result
        self.left -= 1
        if self.left <= 0:
            self.result = (OK, None)
        return self.result

    PLAN_ROWS = 10  # lines of a plan the panel shows at once
    MSG_ROWS = 12  # wrapped rows of a message the text widget shows at once (570 px / 46 px)
    WRAP = 60  # characters per row (the estimate `fit` makes too)

    def _all(self):
        """What scrolls: the lines of a plan, or the wrapped rows of a long message (N-08: one 1,800-character synopsis is one line
        but thirty rows). Non-text lines (a key column of the help, a Fmt) stay one row each."""
        if self.kind != "message":
            return self.lines
        if self._rows is None or self._rows[0] != self.lines:
            rows = []
            for line in self.lines:
                if not isinstance(line, (str, type(u""))):
                    rows.append(line)
                    continue
                for part in line.split(u"\n") if isinstance(line, type(u"")) else line.split("\n"):  # explicit breaks first: a blank line stays a row
                    rows += textwrap.wrap(part, self.WRAP) or [part.strip()]
            self._rows = (list(self.lines), rows)
        return self._rows[1]

    def _room(self):
        return max(1, (self.MSG_ROWS if self.kind == "message" else self.PLAN_ROWS) - self.pinned)

    def scrolls(self):
        if self.kind == "message":
            return len(self._all()) > self.MSG_ROWS
        return self.kind == "plan" and len(self.lines) > self.PLAN_ROWS

    def shown(self):
        """The lines the panel draws: all of them, or the pinned head and a window of the rest."""
        if self.kind == "message":
            rows = self._all()  # the same rows for sizing, drawing and scrolling
            if len(rows) <= self.MSG_ROWS:
                return list(rows)
        elif not self.scrolls():
            return list(self.lines)
        else:
            rows = self._all()
        room = self._room()
        return rows[:self.pinned] + rows[self.pinned + self.top:self.pinned + self.top + room]

    def more_text(self):
        """`3-12 of 50` while the list scrolls, else empty."""
        if not self.scrolls():
            return u""
        room = self._room()
        total = len(self._all()) - self.pinned
        return u"%d-%d / %d" % (self.top + 1, min(total, self.top + room), total)

    def key(self, action):
        if self.result is not None:
            return self.result
        if self.undrawn and self.kind in self.CONFIRMS and action in ("ok", "green"):
            return None  # preview and confirm: what was not shown cannot be agreed to (T4a-01)
        if self.scrolls() and action in ("up", "down", "prevPage", "nextPage", "chPrev", "chNext"):
            room = self._room()
            step = room if action in ("prevPage", "nextPage", "chPrev", "chNext") else 1
            d = step if action in ("down", "nextPage", "chNext") else -step
            self.top = max(0, min(len(self._all()) - self.pinned - room, self.top + d))
            return None
        if self.kind == "choice" and action in ("up", "down"):
            self.cursor = max(0, min(len(self.lines) - 1, self.cursor + (1 if action == "down" else -1)))
            return None
        if action in ("left", "right") and len(self.buttons()) == 2:
            self.focus = "red" if action == "right" else "green"  # the buttons stand side by side: Confirm left, Cancel right
            return None
        if self.kind == "qr" and getattr(self, "state", "ready") == "expired" and action in ("ok", "green"):
            self.result = (OK, {"renew": True})  # the wizard asks the box for a fresh code; EXIT still closes
            return self.result  # at once: the screen closes on a result, a None here needed a second press
        if self.kind == "qr" and getattr(self, "pair_path", None) is not None and action in ("ok", "green"):
            return None  # a live pairing code has no phone behind it yet: OK does nothing (the poll closes the dialog with a real request)
        if self.kind == "qr" and getattr(self, "state", "ready") in ("noaddress", "nopicture") and action in ("ok", "green"):
            self.retry = True  # the screen asks again; EXIT still closes
            return None
        if action == "ok" and self.buttons():
            action = self.focus if self.focus in dict(self.buttons()) else "green"
        if action in ("back", "red"):
            if action == "red" and not self.red:
                return None
            self.result = (CANCEL, None)
        elif action in ("green", "ok"):
            if self.kind == "pin" and not self.pad.ready():
                return None
            self.result = (OK, self.pad.digits if self.kind == "pin" else (self.cursor if self.kind == "choice" else None))
        elif action == "left" and self.kind == "pin":
            self.pad.backspace()
        elif action.startswith("digit") and self.kind == "pin":
            self.pad.press(action[len("digit"):])
        return self.result

    def input_text(self):
        return self.pad.shown() if self.kind == "pin" else u""

    def strip_text(self):
        return u"" if self.kind != "pin" else u"0-9 \u00b7 LEFT: delete a digit"


def fit(model, wrap=60, translate=None):
    """The size of the dialog's rounded panel: (height, extra) where `extra` is the height the text body needs.
    The panel fits its content (a short message is a small panel in the middle, a long plan is as tall as it needs, at most the full 900).
    `translate` turns a line's code into the words the screen draws (a line that is a code counts as the sentence it becomes, not as its 24 letters: G6)."""
    from . import layout
    head = layout.DIALOG_DIALOG_LIST_Y - layout.DIALOG_LBL1_Y
    if model.kind == "choice":
        body = len(model.lines) * layout.DIALOG_DIALOG_LIST_ITEM_H
    else:
        n = 0
        for line in (model.shown() if not model.scrolls() or model.kind == "message" else model.lines[:model.PLAN_ROWS]):  # a scrolling plan keeps one height
            t = line.text(translate) if isinstance(line, Fmt) else (u"%-10s %s" % tuple(line[:2]) if isinstance(line, (tuple, list)) else (_text(translate(line)) if translate and line else line))
            n += max(1, -(-len(t) // wrap))
        body = max(1, n) * layout.DIALOG_LINE_H if model.lines else 0
    pin = layout.DIALOG_PIN_H if model.kind == "pin" else 0
    if model.kind == "qr":
        body = max(body, layout.DIALOG_QR)
    btn = layout.DIALOG_BTN_H + layout.DIALOG_BTN_GAP if model.buttons() else 0  # the row of buttons under the text
    h = head + body + pin + btn + layout.DIALOG_PAD
    return max(layout.DIALOG_MIN_H, min(layout.DIALOG_LBL1_H, h)), body

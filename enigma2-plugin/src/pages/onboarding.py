# -*- coding: utf-8 -*-
# The first-start wizard of the TV (docs/PLAN_TV_HOME_SHORTCUTS.md, D8; contract: "Onboarding and pairing").
# The backend describes the steps (`GET /tv/onboarding`); every step is one of the dialogs the plugin already
# draws: a list to choose from, a question, the QR code, the plan preview. Nothing is written before the summary's
# plan is applied (preview and confirm). EXIT goes one step back, on the first page it is *Later*.
#
# It starts only when the backend says `due` and enigma2 has no queued notices of its own to show (the first-start
# screens of the box come first); the TV settings reopen it any time (`start(reopen=True)`). An old backend has no
# such route: the wizard is silent then.
from __future__ import print_function

from ._imp import dialog, facts, layout, net, texts
from . import navigation

API = net.API

WELCOME_NOW = "Set up now"
WELCOME_LARGE_OFF = "Large text: off (OK switches)"
WELCOME_LARGE_ON = "Large text: on (OK switches)"
WELCOME_LATER = "Later"
WELCOME_NEVER = "Don't show again"
WELCOME_CLOSE = "Close"
KEEP = "Keep it as it is"
PHONE_SHOW = "Show the code"
PHONE_SKIP = "Skip"
PAIR_TITLE = "Connect a phone"
PAIR_SCAN = "Scan the code with your phone's camera, then enter this code if it asks:"
PAIR_NOPICTURE = "The picture could not be loaded. Open DreamHub on your phone, then enter this code:"
PAIR_ALLOW = "%s wants to connect to this TV."
PAIR_ANON = "A phone"
PAIR_ASK = "Allow this phone?"
PAIR_ALLOWED = "Allow"
PAIR_DENIED = "Deny"
PAIR_DONE = "The phone is connected."
PAIR_FAILED = "The phone could not be connected."
SAVE = "Save"
BACK = "Back"
NOTHING = "Nothing to change"
FAILED = "The setup could not be saved."
UNPREPARED = "The setup could not be prepared."
LINE_LARGE_ON = "Large text: on"
LINE_LARGE_OFF = "Large text: off"
LINE_PROFILE = "Profile on the TV: %s"
LINE_LAYOUT = "Start page: %s"
PIN_TITLE = "PIN of the profile"
PIN_WRONG = "Wrong PIN"
PIN_LOCKED = "Too many wrong PINs. Try again later."

POLL_SECONDS = 2


def real_id(x):
    """An id the box handed out: a non-empty text or number that is not the word a missing value turns into (a path `.../None/...` is never asked)."""
    if not x or isinstance(x, (dict, list, bool)):
        return False
    return net.to_bytes(x).strip() not in (b"", b"None", b"null")


# Whether the server has the wizard and the pairing switched on (DREAMHUB_TV_WIZARD): None until a backend answered, False when it said
# `enabled: false` (the settings page then hides "Set up this TV again"), True otherwise. An old backend (404) does not decide.
STATE = {"enabled": None}


class Wizard(object):
    """The controller. The screen asks `take_dialog()` after every change and hands the result back to `dialog_done`."""

    def __init__(self, net_, on_change=None, busy=None, on_finish=None, translate=None):
        self.net = net_
        self._tr = translate or (lambda s: s)
        self._on_change = on_change
        self._busy = busy or (lambda: False)  # enigma2's queued notices: the wizard never goes over them
        self._on_finish = on_finish
        self.answer = None
        self.dialog = None
        self.delivering = None
        self.closed = False
        self.reopen = False
        self.waiting = False  # due, but enigma2's notices are still on screen
        self.active = False
        self._dlg = None
        self._mode = None
        self.history = []
        self.large = None  # the choice of the welcome page (None: not touched)
        self.profile = None  # the choice of the profile page (the profile id; None: not touched)
        self.pin = ""
        self.preset = None  # the id of the chosen preset (None: keep it)
        self.applied = False
        self._polling = False
        self._attempt = None  # the pairing attempt (one showing of a code) the TV's dialog is on

    # --- plumbing ---
    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self._cancel_pair()  # the wizard goes away: its code and the phones waiting on it go with it
        self.closed = True
        self._on_change = None
        self._dlg = None

    def _cancel_pair(self):
        """Tell the box the pairing dialog is gone, so its code is dropped and a request that came in on it can no longer be answered."""
        attempt, self._attempt = self._attempt, None
        if attempt is not None and self.net is not None:
            self.net.post(API + b"/tv/pair/cancel", {"attempt": attempt}, lambda r: None)

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

    def _ask(self, d, mode):
        self.dialog = self._dlg = d
        self._mode = mode
        self._changed()

    # --- start ---
    def start(self, reopen=False):
        if self.active or self.closed:
            return
        self.reopen = bool(reopen)
        params = [("reopen", "1")] if reopen else None
        self.net.get(API + b"/tv/onboarding", params, self._got)

    def _got(self, r):
        if self.closed or self.active:
            return
        d = r.data if r.ok and isinstance(r.data, dict) else None
        if d is not None:
            STATE["enabled"] = d.get("enabled") is not False  # an answer without the flag is a server that has the wizard
        if d is None or not d.get("due") or not d.get("steps"):
            return  # not due, an old backend (404) or an answer this plugin does not understand: no wizard
        self.answer = d
        self.waiting = True
        self.tick()

    def tick(self):
        """Once the box's own notices are gone, the wizard comes up (a reopening does not wait)."""
        if not self.waiting or self.closed:
            return
        if not self.reopen and self._busy():
            return
        self.waiting = False
        self.active = True
        self.large = None
        self.profile = None
        self.pin = ""
        self.preset = None
        self.applied = False
        self.history = []
        self._show(0)

    # --- the steps ---
    def _steps(self):
        """The backend's steps; a `phone` step that comes before the `summary` (a backend from before P2) is moved behind it: a phone is signed in as the profile the TV has saved."""
        steps = list(self.answer.get("steps") or [])
        ids = [x.get("id") for x in steps]
        if "phone" in ids and "summary" in ids and ids.index("phone") < ids.index("summary"):
            phone = steps.pop(ids.index("phone"))
            steps.insert([x.get("id") for x in steps].index("summary") + 1, phone)
        return steps

    def _show(self, i, push=True):
        steps = self._steps()
        while i < len(steps) and not self._wanted(steps[i]):
            i += 1
        if i >= len(steps):
            return self._finish()
        if push and (not self.history or self.history[-1] != i):
            self.history.append(i)
        step = steps[i]
        getattr(self, "_step_" + step["id"])(step, i)

    def _wanted(self, step):
        sid = step.get("id")
        if sid not in ("welcome", "profile", "preset", "phone", "summary"):
            return False  # a step of a newer backend that this plugin cannot draw
        if sid == "profile":
            return len(self._profile_choices(step)) > 1  # one profile only: nothing to choose
        return True

    def _back(self):
        """One step back; on the first page it is *Later*."""
        if len(self.history) > 1:
            self.history.pop()
            return self._show(self.history[-1], push=False)
        self._leave("later")

    def _next(self, i):
        self._show(i + 1)

    def _current(self, key, default=None):
        return (self.answer.get("current") or {}).get(key, default)

    def _large_now(self):
        return bool(self.large if self.large is not None else self._current("tv.largeText", False))

    # welcome
    def _step_welcome(self, step, i, cursor=0):
        large = self._large_now()
        entries = [WELCOME_NOW, WELCOME_LARGE_ON if large else WELCOME_LARGE_OFF]
        entries += [WELCOME_CLOSE] if self.answer.get("onboarded") else [WELCOME_LATER, WELCOME_NEVER]
        d = dialog.Dialog.choice(step.get("title") or "Welcome", entries)
        d.cursor = cursor
        d.step = i
        self._ask(d, "welcome")

    def _welcome_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            return self._leave("later")
        n = result[1]
        if n == 0:
            return self._next(i)
        if n == 1:
            self.large = not self._large_now()
            layout.LARGE["on"] = self.large  # the next dialog is drawn with the larger small texts at once
            return self._step_welcome(self._steps()[i], i, cursor=1)
        if self.answer.get("onboarded"):
            return self._leave(None)
        self._leave("later" if n == 2 else "never")

    # profile
    def _profile_choices(self, step):
        items = step.get("items") or []
        return (items[0].get("choices") or []) if items else []

    def _step_profile(self, step, i):
        choices = self._profile_choices(step)
        d = dialog.Dialog.choice(step.get("title") or "Profile", [c.get("label") or "" for c in choices])
        now = str(self.profile if self.profile is not None else self._current("tv.profile", 0))
        for n, c in enumerate(choices):
            if str(c.get("value")) == now:
                d.cursor = n
        d.step = i
        self._ask(d, "profile")

    def _profile_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            return self._back()
        choices = self._profile_choices(self._steps()[i])
        value = str(choices[result[1]].get("value"))
        was = str(self._current("tv.profile", 0))
        self.profile = int(value) if value != was else None
        self.pin = ""
        self._next(i)

    # preset
    def _presets(self, step):
        return step.get("presets") or []

    def _step_preset(self, step, i):
        presets = self._presets(step)
        d = dialog.Dialog.choice(step.get("title") or "Start page", [p.get("label") or p.get("id") for p in presets] + [KEEP])
        want = self.preset if self.preset is not None else self._current("preset", "")
        d.cursor = len(presets)
        for n, p in enumerate(presets):
            if p.get("id") == want:
                d.cursor = n
        d.step = i
        self._ask(d, "preset")

    def _preset_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            return self._back()
        presets = self._presets(self._steps()[i])
        self.preset = presets[result[1]]["id"] if result[1] < len(presets) else None
        self._next(i)

    # phone
    def _step_phone(self, step, i):
        d = dialog.Dialog.plan(step.get("title") or PAIR_TITLE, [step.get("text") or ""], green=PHONE_SHOW)
        d.red = PHONE_SKIP
        d.step = i
        self._ask(d, "phone")

    def _phone_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            return self._next(i)
        self._pair(i)

    def _pair(self, i):
        def got(r):
            if self.closed:  # the wizard went away while the code was made: nobody will show it, so it must not live its five minutes
                late = r.data.get("attempt") if r.ok and isinstance(r.data, dict) else None
                if late and self.net is not None:
                    self.net.post(API + b"/tv/pair/cancel", {"attempt": late}, lambda x: None)
                return
            if not r.ok or not r.data.get("code"):
                return self._note(PAIR_FAILED, "after_pair", i)
            self._attempt = r.data.get("attempt")
            if not self._attempt:
                return self._note(PAIR_FAILED, "after_pair", i)
            d = dialog.Dialog.pair(self.net, PAIR_TITLE, r.data.get("code"), self._attempt, r.data.get("base") or "")
            d.poll = self._poll
            d.step = i
            self._ask(d, "pair")
        self.net.post(API + b"/tv/pair", {}, got)

    def _poll(self, d):
        """The pairing dialog's timer (every POLL_SECONDS): has a phone sent the right code?"""
        if self._polling or self.closed or d is not self._dlg or d.result is not None or d.state == "expired":
            return  # an expired code is not asked about again: only OK (a fresh code) or EXIT is left
        self._polling = True

        def got(r):
            self._polling = False
            if self.closed or d is not self._dlg or d.result is not None:
                return
            data = (r.data or {}) if r.ok else {}
            if not r.ok and r.code == "session":  # the profile session ended (a PIN change): no phone can be let in on it, the dialog ends instead of asking for ever
                d.result = (dialog.CANCEL, None)
                if getattr(d, "wake", None) is not None:
                    d.wake()
                return
            if not r.ok and r.status == 404 and d.state != "expired":  # the server no longer has the pairing (restarted with it switched off): no phone can answer
                d.phone_state("expired")
                if getattr(d, "redraw", None) is not None:
                    d.redraw()
                return
            rows = data.get("requests")
            if rows:
                d.result = (dialog.OK, rows[0])
                if getattr(d, "wake", None) is not None:
                    d.wake()
            elif data.get("open") is False and d.state != "expired":  # the code ran out (an old backend does not say: nothing changes)
                d.phone_state("expired")
                if getattr(d, "redraw", None) is not None:
                    d.redraw()
        self.net.get(API + b"/tv/pair/waiting", [("attempt", net.to_bytes(d.pair_path[0]))], got)

    def _pair_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            self._cancel_pair()  # EXIT: the code is dropped now, not by its expiry
            return self._next(i)
        req = result[1] if isinstance(result[1], dict) else {}
        if req.get("renew"):
            self._cancel_pair()
            return self._pair(i)  # the code had run out: a fresh one
        rid = req.get("id")
        if not real_id(rid):  # no request of a real phone: nothing to allow, and the code goes (G1)
            self._cancel_pair()
            return self._next(i)
        name = facts.text(req.get("name")) or self._tr(PAIR_ANON)  # the unnamed phone is said in the TV's language too (G4)
        d = dialog.Dialog.plan(PAIR_ASK, [dialog.Fmt(PAIR_ALLOW, name)], green=PAIR_ALLOWED)
        d.red = PAIR_DENIED
        d.request = rid
        d.attempt = self._attempt
        d.step = i
        self._ask(d, "allow")

    def _allow_done(self, result, i, req, attempt=None):
        yes = result is not None and result[0] == dialog.OK
        if not real_id(req):  # no request to answer (never a request "None"): the attempt just ends
            self._cancel_pair()
            return self._next(i)
        path = API + b"/tv/pair/" + net.to_bytes(req) + (b"/confirm" if yes else b"/deny")

        def got(r):
            self._cancel_pair()  # whatever the box said, the attempt ends with the answer: its code is dropped (a confirmed request lives on for its phone)
            if self.closed:
                return
            if not yes:
                return self._next(i)
            self._note(PAIR_DONE if r.ok else PAIR_FAILED, "after_pair", i)
        self.net.post(path, {"attempt": attempt}, got)

    def _note(self, text, mode, i, title=None):
        d = dialog.Dialog.message(title or PAIR_TITLE, [text])  # the pairing's notes are titled *Connect a phone*, the summary's are not (G3)
        d.step = i
        self._ask(d, mode)

    # summary
    def _plan_body(self):
        body = {}
        if self.large is not None:
            body["largeText"] = bool(self.large)
        if self.profile is not None:
            body["profile"] = int(self.profile)
            if self.pin:
                body["pin"] = self.pin
        if self.preset is not None:
            body["preset"] = self.preset
        return body

    def _step_summary(self, step, i):
        def got(r):
            if self.closed:
                return
            if not r.ok:
                if r.code in ("pin_required", "pin_wrong"):
                    pd = dialog.Dialog.pin(PIN_WRONG if r.code == "pin_wrong" else PIN_TITLE)
                    pd.step = i
                    return self._ask(pd, "pin")
                if r.code == "pin_locked":
                    self.profile, self.pin = None, ""
                    return self._note(PIN_LOCKED, "back", i, step.get("title") or "Summary")
                return self._note(UNPREPARED, "finish", i, step.get("title") or "Summary")
            plan = r.data.get("plan")
            if not plan:
                return self._note(NOTHING, "nothing", i, step.get("title") or "Summary")  # nothing to save, but the phone can still be paired (the profile is saved already)
            lines = self._lines(plan, step)
            self._plan_id = plan.get("id")
            d = dialog.Dialog.plan(step.get("title") or "Summary", lines, green=SAVE)
            d.red = BACK
            d.step = i
            self._ask(d, "summary")
        self.net.post(API + b"/tv/onboarding/plan", self._plan_body(), got)

    _plan_id = None

    def _label_of(self, key, value):
        if key == "tv.profile":
            for c in self._profile_choices(self._step("profile") or {}):
                if str(c.get("value")) == str(value):
                    return c.get("label") or ""
        return None

    def _step(self, sid):
        for s in self._steps():
            if s.get("id") == sid:
                return s
        return None

    def _lines(self, plan, step):
        out, layout_done = [], False
        for c in plan.get("changes") or []:
            after = c.get("after") or {}
            key, value = after.get("key"), after.get("value")
            if key == "tv.largeText":
                out.append(LINE_LARGE_ON if value else LINE_LARGE_OFF)
            elif key == "tv.profile":
                out.append(dialog.Fmt(LINE_PROFILE, self._label_of(key, value) or ""))
            elif key in ("tv.home.tiles", "tv.mediathek.hidden") and not layout_done:
                layout_done = True
                label = ""
                for p in self._presets(self._step("preset") or {}):
                    if p.get("id") == self.preset:
                        label = p.get("label") or ""
                out.append(dialog.Fmt(LINE_LAYOUT, texts.text(label, self._tr)))
        return out or [NOTHING]

    def _summary_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            return self._back()
        plan_id = self._plan_id
        if not real_id(plan_id):  # a plan without an id cannot be applied (never ".../plans/None/apply")
            return self._note(FAILED, "finish", i, (self._step("summary") or {}).get("title") or "Summary")

        def got(r):
            if self.closed:
                return
            if r.ok:
                self.applied = True
                if self.large is not None:
                    navigation.FLAGS["large_text"] = bool(self.large)
                # Saved. The phone step (if the backend has one after the summary) comes now: a phone is signed in as the profile the TV has
                # saved, which is the chosen one only from here on (P2).
                self.history = []
                return self._next(i)
            self._note(FAILED, "finish", i, (self._step("summary") or {}).get("title") or "Summary")
        self.net.post(API + b"/plans/" + net.to_bytes(plan_id) + b"/apply", {}, got)

    def _pin_done(self, result, i):
        if result is None or result[0] != dialog.OK:
            self.profile, self.pin = None, ""
            return self._back()
        self.pin = result[1]
        self._show(i, push=False)

    # --- leaving ---
    def _leave(self, mode):
        """`later` / `never`: the wizard's own bookkeeping; None: leave a reopened wizard without writing anything."""
        if mode is None or self.applied or self.answer.get("onboarded"):  # P2: saved already, nothing to postpone; M-11: a reopened wizard never writes a dismissal
            return self._finish()
        self.net.post(API + b"/tv/onboarding/dismiss", {"mode": mode}, lambda r: None)
        self._finish()

    def _finish(self):
        if not self.applied:
            layout.LARGE["on"] = navigation.FLAGS["large_text"]  # a larger text that was only tried comes back to what is saved
        self.active = False
        self.dialog = self._dlg = None
        applied, self.applied = self.applied, False
        if self._on_finish is not None and not self.closed:
            self._on_finish(applied)

    # --- results ---
    def dialog_done(self, result):
        if self.delivering is not None and self.delivering is not self._dlg:
            return  # the key help or another message ended: it does not answer the wizard's question
        d, self._dlg = self._dlg, None
        if d is None:
            return
        i, mode = getattr(d, "step", 0), self._mode
        if mode == "welcome":
            self._welcome_done(result, i)
        elif mode == "profile":
            self._profile_done(result, i)
        elif mode == "preset":
            self._preset_done(result, i)
        elif mode == "phone":
            self._phone_done(result, i)
        elif mode == "pair":
            self._pair_done(result, i)
        elif mode == "allow":
            self._allow_done(result, i, getattr(d, "request", None), getattr(d, "attempt", None))
        elif mode == "after_pair":
            self._next(i)
        elif mode == "summary":
            self._summary_done(result, i)
        elif mode == "pin":
            self._pin_done(result, i)
        elif mode == "back":
            self._back()
        elif mode == "nothing":
            self._next(i)
        elif mode == "finish":
            self._finish()

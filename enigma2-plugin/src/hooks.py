# -*- coding: utf-8 -*-
# The entries the plugin adds to the EPG's event menu and the recording list's
# menu (D1, docs/PLAN_TV.md stage 4): *seen? recorded? planned? on again? in the
# library?* for the one thing under the cursor. The backend answers facts and
# codes (`GET tv/hook`, read only, docs/TV_CONTRACT.md); this module signs in
# the way the TV menu does (the remembered token, or no PIN), asks, and writes
# the sentences. Pure: no enigma2; the screen that shows them is tvscreen.py.
# Python 2.7 and 3.
from __future__ import print_function

import time

try:
    from . import facts, net as netmod
    from .pages import menu
except (ImportError, ValueError):
    import facts  # noqa: F401
    import net as netmod  # noqa: F401
    from pages import menu  # noqa: F401

# the words (msgids); the catalogues translate them
SEEN = "You marked it as seen"
ALSO_RECORDED = "Also recorded: %d"
PLANNED = "A recording is planned"
ON_AGAIN = "On again: %s  %s"
IN_LIBRARY = "In your library"
NOTHING = "Nothing known about this title"
PARTIAL = "The receiver did not answer: the facts are incomplete"
NEEDS_PIN = "Open DreamHub TV once and enter the PIN"
OFFLINE = "DreamHub is not answering"
TITLE_FALLBACK = "DreamHub"


def lines(answer, translate=None, now=None, localtime=time.localtime):
    """The sentences of one answer, in the order of its `codes`; at least one line."""
    tr = translate or (lambda s: s)
    out = []
    for code in answer.get("codes") or []:
        if code == "seen":
            out.append(tr(SEEN))
        elif code == "recorded":
            out.append(tr(ALSO_RECORDED) % int(answer.get("recorded") or 0))
        elif code == "planned":
            out.append(tr(PLANNED))
        elif code == "repeat":
            for r in (answer.get("repeats") or [])[:5]:
                out.append(facts.text(tr(ON_AGAIN)) % (facts.text(r.get("service")), facts.clock_text(int(r.get("start") or 0), now, localtime)))
        elif code == "library":
            out.append(tr(IN_LIBRARY))
    if not out:
        out.append(tr(NOTHING))
    if answer.get("box") is False:
        out.append(tr(PARTIAL))
    return [facts.native(x) for x in out]


def ask(net_, ref, begin, title, on_result, translate=None, clock=None, localtime=time.localtime):
    """Signs in if need be, asks `tv/hook`, calls `on_result(title, lines)` once. A broadcast has a
    `begin` (UTC seconds), a recording has none (None)."""
    tr = translate or (lambda s: s)
    clock = clock or time.time
    shown = facts.native(title) or tr(TITLE_FALLBACK)

    def fail(msg):
        on_result(shown, [facts.native(tr(msg))])

    def asked(r):
        if not r.ok:
            return fail(NEEDS_PIN if r.code in ("session", "profile_required") else OFFLINE)
        a = r.data or {}
        on_result(facts.native(a.get("title")) or shown, lines(a, translate, clock(), localtime))

    def go():
        net_.hook(ref, begin, title, asked)

    def signed(r):
        if r.ok and r.data.get("pin"):
            return fail(NEEDS_PIN)  # a hook never asks for a PIN: the TV menu does, once
        if not r.ok:
            return fail(OFFLINE)
        go()

    if net_.has_token():
        return go()
    rem = menu._REMEMBERED
    if rem["token"] and clock() < rem["until"]:
        net_.set_token(rem["token"])
        return go()
    net_.session(signed)

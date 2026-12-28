# -*- coding: utf-8 -*-
# Development probe for the measuring session on a real box (docs/TV_PROGRESS.md,
# S1.4). Copied into the throw-away plugin only by dev/deploy.sh, started by
# plugin.openTV() while the dev flag exists; never part of the real package.
# It writes /tmp/tvprobe.log: every 5 s the lateness of a 50 ms GUI timer, MemAvailable
# and enigma2's resident memory; the events open, first cards, first poster, first paint,
# close; and, while the file /tmp/tvsoak holds a number of minutes, drives the
# Mediathek through the whole library forward and back (the paging soak).
from __future__ import print_function

import gc
import os
import sys
import time

LOG = "/tmp/tvprobe.log"
SOAK = "/tmp/tvsoak"
T0 = time.time()
_PKG = sys.modules[__package__]
# the state lives on the package, so a probe imported afresh (the screen modules are reloaded while developing) keeps one timer
S = getattr(_PKG, "_probe_state", None)
if S is None:
    S = _PKG._probe_state = {"timer": None, "last": None, "late": [], "page": None, "soak": None, "ev": {}}


def _kb(path, key):
    try:
        with open(path) as f:
            for line in f:
                if line.startswith(key):
                    return int(line.split()[1])
    except (IOError, OSError, ValueError):
        pass
    return -1


def avail():
    return _kb("/proc/meminfo", "MemAvailable:") // 1024


def rss():
    return _kb("/proc/self/status", "VmRSS:") // 1024


def cma_free():
    return _kb("/proc/meminfo", "CmaFree:") // 1024


def log(msg):
    with open(LOG, "a") as f:
        f.write("%8.2f avail=%dMB cmafree=%dMB rss=%dMB %s\n" % (time.time() - T0, avail(), cma_free(), rss(), msg))


def _tick():
    now = time.time()
    if S["last"] is not None:
        S["late"].append(max(0.0, now - S["last"] - 0.05) * 1000.0)
        if S["late"][-1] > 250:  # one long stop of the GUI thread: when, and how long (T3)
            log("GUI thread stopped for %.0f ms (until +%.0f ms after open)" % (S["late"][-1], (now - S["ev"].get("open", now)) * 1000))
    S["last"] = now
    n = len(S["late"])
    if n >= 100:  # 5 s
        late = sorted(S["late"])
        S["late"] = []
        p = S["page"]
        extra = ""
        if p is not None and getattr(p, "grid", None) is not None:
            g = p.grid
            extra = " cards=%d pics=%d cursor=%d mode=%s" % (len(g.cards), len(g.pictures), g.cursor, "text" if g.text_only else getattr(g.window, "poster_w", "?"))
        log("lateness max=%.0fms p99=%.0fms over100=%d n=%d%s" % (late[-1], late[int(n * 0.99) - 1], sum(1 for x in late if x > 100), n, extra))


def _soak_step():
    p = S["page"]
    if p is None or p.closed:
        return
    start, minutes, state = S["soak"]
    if time.time() - start > minutes * 60:
        log("soak done")
        S["soak"] = None
        S["soaktimer"][0].stop()
        return
    g = p.grid
    last_row = len(g.cards) - 1
    if state["dir"] == "fwd":
        if g.cursor >= last_row and not g.next and not g.loading:
            state["dir"] = "back"
            state["laps"] += 1
            log("soak turn at the end, lap %d" % state["laps"])
        else:
            p.key("nextPage")
    else:
        if g.cursor <= 0:
            state["dir"] = "fwd"
            log("soak turn at the start")
        else:
            p.key("prevPage")


BALLAST = "/tmp/tvballast"


def _virtual_ballast(memguard):
    """A pretend ballast: while /tmp/tvballast holds a number of MB, the memory rules read MemAvailable that much lower.
    A real ballast of the size the thresholds need would risk the kernel's OOM killer (the One's free memory is
    mostly CMA, which the kernel cannot use for its own allocations); the memory the pictures really cost is still
    measured for real."""
    if getattr(memguard, "_probe_wrapped", False):
        return
    real = memguard.read_text

    def read_text(path):
        text = real(path)
        if path == "/proc/meminfo" and text and os.path.exists(BALLAST):
            try:
                mb = int(open(BALLAST).read().strip() or "0")
            except ValueError:
                mb = 0
            out = []
            for line in text.splitlines():
                if line.startswith("MemAvailable:"):
                    line = "MemAvailable: %d kB" % (int(line.split()[1]) - mb * 1024)
                out.append(line)
            text = "\n".join(out)
        return text
    memguard.read_text = read_text
    memguard._probe_wrapped = True


GCFLAG = "/tmp/tvgc"


def census(tag, session=None):
    """How many TVScreen objects and pixmap objects are alive (Q1, F1): a count of gc's tracked objects, nothing is collected.
    While /tmp/tvgc exists, gc.collect() runs after the count and what it found is logged, with the count after it."""
    tvscreen = sys.modules[__package__ + ".tvscreen"]

    def count():
        screens, pix = 0, {}
        count.cls = {}
        for o in gc.get_objects():
            if isinstance(o, tvscreen.TVScreen):
                screens += 1
            else:
                if hasattr(o, "onClose") and hasattr(o, "skinName"):
                    count.cls[type(o).__name__] = count.cls.get(type(o).__name__, 0) + 1
                n = type(o).__name__
                if "ixmap" in n:
                    pix[n] = pix.get(n, 0) + 1
        return screens, pix
    try:
        screens, pix = count()
        st = "stack=%s queue=%s summ=%s" % tuple(len(getattr(session, a, ())) for a in ("dialog_stack", "dialog_queue", "summary_stack")) if session is not None else ""
        log("census %s: %s allscreens=%s screens=%d fading=%s pixmaps=%s" % (tag, st, sorted(count.cls.items()), screens, len(getattr(session, "fading_dialogs", [])) if session is not None else "?", sorted(pix.items())))
        if os.path.exists(GCFLAG):
            found = gc.collect()
            screens, pix = count()
            log("census %s after gc.collect() found %d: screens=%d fading=%s pixmaps=%s" % (tag, found, screens, len(getattr(session, "fading_dialogs", [])) if session is not None else "?", sorted(pix.items())))
    except Exception as e:
        log("census failed: %r" % (e,))


def install():
    # tvscreen calls this at its own end, while it is still being imported: take the module from sys.modules
    tvscreen = sys.modules[__package__ + ".tvscreen"]
    mediathek = sys.modules.get(__package__ + ".pages.mediathek") or __import__(__package__ + ".pages.mediathek", fromlist=["x"])
    _virtual_ballast(sys.modules[__package__ + ".memguard"])
    if S["timer"] is None:
        S["timer"] = tvscreen._timer(_tick, 50)
        log("probe started")
    if getattr(tvscreen.TVScreen, "_probed", False):
        return
    tvscreen.TVScreen._probed = True
    start, draw, closing = tvscreen.TVScreen._start, tvscreen.TVScreen._draw_mediathek, tvscreen.TVScreen._closing

    def _start(self):
        S["ev"] = {"open": time.time()}
        S["page"] = self.page
        log("open kind=%s" % self.kind)
        start(self)
        census("open " + self.kind, self.session)
        if self.kind == "mediathek" and os.path.exists(SOAK):
            try:  # "minutes [milliseconds between two page steps]"
                parts = open(SOAK).read().split()
                minutes = float(parts[0] if parts else "10")
                step = int(parts[1]) if len(parts) > 1 else 1500
            except ValueError:
                minutes, step = 10.0, 1500
            S["soak"] = (time.time(), minutes, {"dir": "fwd", "laps": 0})
            S["soaktimer"] = tvscreen._timer(_soak_step, step)
            log("soak started for %.1f min, a page step every %d ms" % (minutes, step))

    def _draw(self):
        ev = S["ev"]
        g = self.page.grid
        if "paint" not in ev and len(g.cards) > 0 and not getattr(self.page, "holding", lambda: False)():  # T3: the grid is set once the hold is over
            ev["paint"] = time.time()
            if "cards" in ev:
                log("first paint %.0f ms after the first page arrived (open +%.0f ms)" % ((ev["paint"] - ev["cards"]) * 1000, (ev["paint"] - ev["open"]) * 1000))
        draw(self)

    def _closing(self):
        log("close")
        t = time.time()
        closing(self)
        log("closed (the screen's own closing took %.0f ms)" % ((time.time() - t) * 1000))

    tvscreen.TVScreen._start, tvscreen.TVScreen._draw_mediathek, tvscreen.TVScreen._closing = _start, _draw, _closing

    # Q1: variants of the swap, chosen by the file /tmp/tvswap ("late": close first, open from a timer, the old fallback branch)
    replace = tvscreen.TVScreen._replace

    def _replace(self, kind, target, pages, pushed=False, handoff=None):
        mode = open("/tmp/tvswap").read().strip() if os.path.exists("/tmp/tvswap") else ""
        if mode == "noanim":  # no show / hide animation on either screen of the swap
            orig = self.session.instantiateDialog

            def inst(*a, **k):
                d = orig(*a, **k)
                try:
                    d.neverAnimate()
                except Exception as e:
                    log("neverAnimate failed: %r" % (e,))
                return d
            try:
                self.neverAnimate()
            except Exception as e:
                log("neverAnimate failed: %r" % (e,))
            self.session.instantiateDialog = inst
            try:
                return replace(self, kind, target, pages, pushed, handoff)
            finally:
                del self.session.instantiateDialog
        if mode != "late":
            return replace(self, kind, target, pages, pushed, handoff)
        session, net_obj = self.session, self.net
        self.close()
        holder = []

        def later():
            if holder:
                tvscreen._LATER.remove(holder[0])
            want_kind, want_target = kind, target
            if handoff is not None:
                handoff["done"] = True
                want_kind, want_target = handoff["kind"], handoff["target"]
            session.open(tvscreen.TVScreen, want_kind, net_obj, want_target, pages, True) if pushed else session.open(tvscreen.TVScreen, want_kind, net_obj, want_target, pages)
        holder.append(tvscreen._timer(later, 40, repeat=False))
        tvscreen._LATER.append(holder[0])
    tvscreen.TVScreen._replace = _replace

    def _timed(cls, name, label):
        fn = getattr(cls, name)

        def wrapped(self, *a, **kw):
            t = time.time()
            try:
                return fn(self, *a, **kw)
            finally:
                ms = (time.time() - t) * 1000
                if ms >= 30:
                    log("%s took %.0f ms (+%.0f ms after open)" % (label, ms, (time.time() - S["ev"].get("open", t)) * 1000))
        setattr(cls, name, wrapped)
    for n in ("_set_logo", "_start_page", "_redraw", "_draw_bar"):
        _timed(tvscreen.TVScreen, n, "screen." + n)
    sp = tvscreen.TVScreen._start_page

    def _start_page(self):
        log("page starts +%.0f ms after open" % ((time.time() - S["ev"].get("open", time.time())) * 1000))
        sp(self)
        log("page started +%.0f ms after open" % ((time.time() - S["ev"].get("open", time.time())) * 1000))
    tvscreen.TVScreen._start_page = _start_page
    for n in ("start", "tick", "_got", "_pictures"):
        _timed(mediathek.MediathekPage, n, "page." + n)

    got, pic = mediathek.MediathekPage._got, mediathek.MediathekPage._picture

    def _got(self, gen, r):
        ev = S["ev"]
        if "cards" not in ev and r.ok:
            ev["cards"] = time.time()
            log("first page arrived %.0f ms after open" % ((ev["cards"] - ev["open"]) * 1000))
        got(self, gen, r)

    def _picture(self, gen, pos, handle):
        ev = S["ev"]
        if ev.get("npic", 0) < 14:
            ev["npic"] = ev.get("npic", 0) + 1
            log("poster callback pos=%d handle=%s hold=%s +%.0f ms" % (pos, "none" if handle is None else "ok", self.holding(), (time.time() - ev["open"]) * 1000))
        if "pic" not in ev and handle is not None:
            ev["pic"] = time.time()
            log("first poster %.0f ms after open" % ((ev["pic"] - ev["open"]) * 1000))
        pic(self, gen, pos, handle)
        _rows_done(self)

    def _rows_done(page):
        g = page.grid
        if "rows" not in ev_() and len(g.cards) > 0:
            want = [i for i in range(min(g.page_size, len(g.view))) if g.card(i).get("i")]
            if all(i in g.pictures for i in want):
                ev_()["rows"] = time.time()
                log("posters of the first screenful (%d) complete %.0f ms after open" % (len(want), (ev_()["rows"] - ev_()["open"]) * 1000))

    def ev_():
        return S["ev"]

    gp = mediathek.MediathekPage._got_preview

    def _got_preview(self, key, r):
        gp(self, key, r)
        ev = S["ev"]
        if "line" not in ev and r.ok:
            ev["line"] = time.time()
            log("preview line (detail of the first title) %.0f ms after open" % ((ev["line"] - ev["open"]) * 1000))
    mediathek.MediathekPage._got_preview = _got_preview

    mediathek.MediathekPage._got, mediathek.MediathekPage._picture = _got, _picture

    op = mediathek.MediathekPage._open_panel
    pd = getattr(tvscreen, "TVFilterPanel", None)

    def _open_panel(self):
        S["panel_t"] = time.time()
        op(self)
    mediathek.MediathekPage._open_panel = _open_panel
    if pd is not None:
        draw_p = pd.draw

        def draw_panel(self):
            draw_p(self)
            if S.get("panel_t"):
                log("filter panel drawn %.0f ms after RED" % ((time.time() - S["panel_t"]) * 1000))
                S["panel_t"] = None
        pd.draw = draw_panel

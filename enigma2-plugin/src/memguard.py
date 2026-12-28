# -*- coding: utf-8 -*-
# The memory rules of the TV screens (docs/PLAN_TV.md, "Memory rules"; T-D13).
# Pure logic, no enigma2: the screens feed it the text of /proc/meminfo and
# /proc/self/status and get back how much they may hold. Written for Python
# 2.7 (the box) and 3 (the tests).
#
#   avail  = MemAvailable - CmaFree     (CMA is free but the kernel cannot use it, S1.4)
#   budget = avail - RESERVE             (the reserve of 150 MB must stay free)
#   MemAvailable >= 200 MB   full         posters w=270, window up to 40
#   MemAvailable >= 170 MB   small        posters w=120, window up to 24
#   MemAvailable >= 150 MB   text         a list without pictures
#   MemAvailable <  150 MB   message      nothing is loaded, a plain message
#   unreadable meminfo       text         no pictures can be justified blind
#   resident growth > 100 MB since open   no further growth (a leak guard)
#
# The first guesses of the spike; the numbers are constants in this one place
# and are tuned by the measurements of S1.4.
from __future__ import print_function

KB = 1024
MB = 1024 * 1024

RESERVE_KB = 150 * 1024
FULL_FROM_KB = 200 * 1024
SMALL_FROM_KB = 170 * 1024
TEXT_FROM_KB = 150 * 1024
LEAK_CAP_KB = 100 * 1024
HYSTERESIS_KB = 10 * 1024  # to go back up a mode, this much more is needed
CHECK_EVERY = 5  # seconds between two looks at MemAvailable

FULL_W = 240  # the poster width of the full mode: the Mediathek grid's cell (band row, 240 x 360 poster, caption) fits two rows
BOARD_W = 270  # the start page's board cards are wider (blocks/layout.py BOARD_GRID_E1)
POSTER_KB = {FULL_W: 843, 120: 170}  # about 0.65 MB at 240 x 360 (measured), ; a quarter at 120
WINDOW_MAX = {FULL_W: 40, 120: 24}

FULL = "full"
SMALL = "small"
TEXT = "text"
MESSAGE = "message"
# From the most to the least that is shown.
MODES = (FULL, SMALL, TEXT, MESSAGE)


class Decision(object):
    """What a screen may do right now."""

    def __init__(self, mode, window, poster_w, budget_kb, load_more, leaked=False):
        self.mode = mode
        self.window = window  # pixmaps that may be held at once
        self.poster_w = poster_w  # the w= of the image route, 0 without pictures
        self.budget_kb = budget_kb  # MemAvailable minus the reserve, never below 0
        self.load_more = load_more  # False: fetch nothing new (message mode, or the leak guard)
        self.leaked = leaked

    def __eq__(self, other):
        return isinstance(other, Decision) and self.__dict__ == other.__dict__

    def __ne__(self, other):
        return not self == other

    def __repr__(self):
        return "Decision(%s, window=%d, w=%d, budget=%dkB, more=%s, leaked=%s)" % (
            self.mode, self.window, self.poster_w, self.budget_kb, self.load_more, self.leaked)


def _kb(text, key):
    """The number (kB) of a 'Key:   123 kB' line, or None."""
    for line in text.splitlines():
        if line.startswith(key + ":"):
            parts = line.split(":", 1)[1].split()
            if parts:
                try:
                    return int(parts[0])
                except ValueError:
                    return None
    return None


def parse_available(meminfo_text):
    """The memory a screen may count on, in kB, from the text of /proc/meminfo:
    MemAvailable (kernels without it: MemFree + Buffers + Cached) minus CmaFree
    when the kernel has CMA. The One keeps most of its free memory in CMA, which
    the kernel cannot use for its own allocations: with 300 MB "available" and
    all of the free memory in CMA the OOM killer fired (S1.4). None when the text
    is of no use."""
    if not meminfo_text:
        return None
    try:
        avail = _kb(meminfo_text, "MemAvailable")
        if avail is None:
            free = _kb(meminfo_text, "MemFree")
            if free is None:
                return None
            avail = free + (_kb(meminfo_text, "Buffers") or 0) + (_kb(meminfo_text, "Cached") or 0)
        return max(0, avail - (_kb(meminfo_text, "CmaFree") or 0))
    except Exception:
        return None


def parse_rss(status_text):
    """VmRSS in kB from the text of /proc/self/status, or None."""
    if not status_text:
        return None
    try:
        return _kb(status_text, "VmRSS")
    except Exception:
        return None


def read_text(path):
    """The text of a /proc file, or None (never an exception)."""
    try:
        with open(path) as f:
            return f.read()
    except Exception:
        return None


def mode_for(avail_kb):
    """The mode MemAvailable (kB, or None for unknown) allows, without hysteresis."""
    if avail_kb is None:
        return TEXT
    if avail_kb >= FULL_FROM_KB:
        return FULL
    if avail_kb >= SMALL_FROM_KB:
        return SMALL
    if avail_kb >= TEXT_FROM_KB:
        return TEXT
    return MESSAGE


def decide(avail_kb, held=None, rss_kb=None, rss_open_kb=None, mode=None):
    """The rules above for one reading. `held`: pixmaps the screen holds now
    (the leak guard never lets the window grow beyond it); `rss_kb` and
    `rss_open_kb`: resident size now and when the screen opened; `mode`: the
    mode to use instead of the one MemAvailable gives (the Guard's, with
    hysteresis)."""
    if mode is None:
        mode = mode_for(avail_kb)
    budget = 0 if avail_kb is None else max(0, avail_kb - RESERVE_KB)
    leaked = rss_kb is not None and rss_open_kb is not None and rss_kb - rss_open_kb > LEAK_CAP_KB
    if mode in (FULL, SMALL):
        w = FULL_W if mode == FULL else 120
        window = max(0, min(WINDOW_MAX[w], budget // POSTER_KB[w]))
        load_more = True
    elif mode == TEXT:
        w, window, load_more = 0, 0, True
    else:
        w, window, load_more = 0, 0, False
    if leaked:
        # Growth stops: nothing new is fetched and the window may not grow.
        load_more = False
        if held is not None:
            window = min(window, held)
    return Decision(mode, window, w, budget, load_more, leaked)


class Guard(object):
    """Looks at memory for a screen: once on opening, then every CHECK_EVERY
    seconds. Shrinks at once, grows back only with a margin (no flapping at
    a threshold). `read_meminfo` and `read_status` return text or None; both
    are injectable so the tests need no /proc."""

    def __init__(self, read_meminfo=None, read_status=None):
        self._meminfo = read_meminfo or (lambda: read_text("/proc/meminfo"))
        self._status = read_status or (lambda: read_text("/proc/self/status"))
        self.rss_open_kb = parse_rss(self._status())
        self.mode = None
        self.last = None

    def check(self, held=None):
        avail = parse_available(self._meminfo())
        rss = parse_rss(self._status())
        mode = mode_for(avail)
        if self.mode is not None and avail is not None and MODES.index(mode) < MODES.index(self.mode):
            # Better than before: only believe it with the margin.
            mode = mode_for(avail - HYSTERESIS_KB)
            if MODES.index(mode) > MODES.index(self.mode):
                mode = self.mode
        self.mode = mode
        self.last = decide(avail, held=held, rss_kb=rss, rss_open_kb=self.rss_open_kb, mode=mode)
        return self.last

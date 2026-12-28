# -*- coding: utf-8 -*-
# The player block (N12, docs/PLAN_TV.md stage 7, optional package *Music*): the
# queue of songs one album plays, which one is on, what comes after it (repeat,
# shuffle), how far it is and what to do when the box's player says a song
# ended. Pure model over the tracks `library/tv/music/{key}` sends (`k`, `t`,
# `a`, `n`, `d` in seconds); no enigma2 and no layout. The box's own player makes
# the sound and keeps the pause and seek keys; this block only decides *which*
# song is next and when to stop. What it draws is untested until D1. Python 2.7
# and 3.
#
# Memory (T-D13): only the tracks of one album (at most 500) are held, no
# pictures.
from __future__ import print_function

import random

MAX_TRACKS = 500
MAX_FAILS = 3  # songs in a row that could not be started: the queue stops
REPEAT_OFF, REPEAT_ALL, REPEAT_ONE = "off", "all", "one"
REPEATS = (REPEAT_OFF, REPEAT_ALL, REPEAT_ONE)
STOPPED, PLAYING, PAUSED = "Stopped", "Playing", "Paused"
SEEK_STEP = 10  # seconds one FF / REW press moves inside a song
BAR_WIDTH = 24
BACK_RESTART = 3  # seconds: "previous" after this long into a song starts it again


def clock_text(seconds):
    """`3:05` or `1:02:03`; numbers only."""
    try:
        s = max(0, int(seconds))
    except (TypeError, ValueError):
        return ""
    if s >= 3600:
        return "%d:%02d:%02d" % (s // 3600, (s // 60) % 60, s % 60)
    return "%d:%02d" % (s // 60, s % 60)


class Queue(object):
    def __init__(self, tracks=(), rand=None):
        self.random = rand or random.Random()
        self.repeat = REPEAT_OFF
        self.shuffled = False
        self.tracks = []
        self.order = []  # track indexes in play order
        self.pos = -1  # the place in `order` of the song that is on (-1 = none)
        self.fails = 0
        self._started_at = None
        self._paused_at = None  # the clock of the moment the song was paused (None: it runs)
        self.set_tracks(tracks)

    # --- the album ---
    def set_tracks(self, tracks):
        self.tracks = [t for t in list(tracks)[:MAX_TRACKS] if isinstance(t, dict) and t.get("k")]
        self.pos = -1
        self.fails = 0
        self._started_at = None
        self._paused_at = None
        self._reorder(None)

    def __len__(self):
        return len(self.tracks)

    def _reorder(self, keep):
        order = list(range(len(self.tracks)))
        if self.shuffled and len(order) > 1:
            self.random.shuffle(order)
            if keep is not None and keep in order:  # the song that is on stays first
                order.remove(keep)
                order.insert(0, keep)
        self.order = order
        self.pos = order.index(keep) if keep is not None and keep in order else (-1 if keep is None else 0)

    # --- what is on ---
    @property
    def index(self):
        """The track index of the song that is on (-1 when none)."""
        return self.order[self.pos] if 0 <= self.pos < len(self.order) else -1

    def current(self):
        i = self.index
        return self.tracks[i] if i >= 0 else None

    @property
    def active(self):
        return self.index >= 0

    @property
    def paused(self):
        return self.active and self._paused_at is not None

    def state_text(self):
        if not self.active:
            return STOPPED
        return PAUSED if self.paused else PLAYING

    def number_text(self):
        """`3 / 12`, numbers only."""
        return "%d / %d" % (self.pos + 1, len(self.order)) if self.active else ""

    def repeat_code(self):
        return self.repeat

    # --- starting ---
    def start_at(self, track_index, now=None):
        """Play from this track (the album order, or a shuffled one that starts with it)."""
        if not 0 <= track_index < len(self.tracks):
            return None
        self._reorder(track_index)
        self.pos = self.order.index(track_index)
        self.fails = 0
        self._started_at = now
        self._paused_at = None
        return self.current()

    def mark_started(self, now):
        self._started_at = now
        self._paused_at = None

    def stop(self):
        self.pos = -1
        self._started_at = None
        self._paused_at = None

    # --- the way on ---
    def _step(self, d, wrap):
        p = self.pos + d
        if 0 <= p < len(self.order):
            return p
        if wrap and self.order:
            return p % len(self.order)
        return None

    def next(self, now=None, auto=False):
        """The next song (a key press, or `auto` when the song ended); None at the end of the
        queue, which then stops. Repeat one only holds for an ended song, a key still moves on."""
        if not self.active:
            return None
        if auto and self.repeat == REPEAT_ONE:
            p = self.pos
        else:
            p = self._step(1, self.repeat == REPEAT_ALL or (not auto and self.repeat == REPEAT_ONE))
        if p is None:
            self.stop()
            return None
        self.pos = p
        self._started_at = now
        self._paused_at = None
        return self.current()

    def prev(self, now=None):
        """Into a song: its beginning again; at the beginning: the song before (the first one stays)."""
        if not self.active:
            return None
        if self._started_at is not None and now is not None and now - self._started_at > BACK_RESTART:
            self._started_at = now
            self._paused_at = None
            return self.current()
        p = self._step(-1, self.repeat != REPEAT_OFF)
        if p is None:
            p = self.pos
        self.pos = p
        self._started_at = now
        self._paused_at = None
        return self.current()

    def failed(self):
        """The song could not be started: the next one is tried, and after MAX_FAILS the queue stops."""
        self.fails += 1
        if self.fails >= MAX_FAILS:
            self.stop()
            return None
        return self.next(None, auto=True) if self.repeat != REPEAT_ONE else self._skip_one()

    def _skip_one(self):
        p = self._step(1, True)
        self.pos = p if p is not None else self.pos
        return self.current()

    def worked(self):
        self.fails = 0

    def ended(self, now=None):
        """The player said the song is over: what plays next (None = the queue is done)."""
        return self.next(now, auto=True)

    # --- modes ---
    def cycle_repeat(self):
        self.repeat = REPEATS[(REPEATS.index(self.repeat) + 1) % len(REPEATS)]
        return self.repeat

    def toggle_shuffle(self):
        self.shuffled = not self.shuffled
        keep = self.index if self.active else None
        self._reorder(keep)
        return self.shuffled

    # --- how far ---
    def pause(self, now):
        """The song is held: its time stands still until `resume`."""
        if self.active and self._paused_at is None and now is not None:
            self._paused_at = now

    def resume(self, now):
        if self.paused and self._started_at is not None and now is not None:
            self._started_at += now - self._paused_at
        self._paused_at = None

    def seek(self, delta, now):
        """Move inside the song by `delta` seconds (never before its start, never past its end); the new position in seconds, None when nothing plays."""
        if not self.active or self._started_at is None or now is None:
            return None
        d = int((self.current() or {}).get("d") or 0)
        pos = max(0, self.elapsed(now) + int(delta))
        if d > 0:
            pos = min(pos, max(0, d - 1))
        self.sync(pos, now)
        return pos

    def sync(self, position, now):
        """Take the position the box's player reports (seconds) as the truth: the clock follows it, paused or not."""
        if not self.active or now is None:
            return
        ref = self._paused_at if self._paused_at is not None else now
        self._started_at = ref - max(0, position)

    def elapsed(self, now):
        if not self.active or self._started_at is None or now is None:
            return 0
        if self._paused_at is not None:
            now = self._paused_at
        return max(0, int(now - self._started_at))

    def bar_text(self, now, width=BAR_WIDTH):
        """A time bar in plain characters, `[=====>.......]`; empty while the length of the song is not known."""
        c = self.current()
        if c is None or int(c.get("d") or 0) <= 0:
            return ""
        n = self.progress(now) * (width - 1) // 100
        return "[" + "=" * n + ">" + "." * (width - 1 - n) + "]"

    def progress(self, now):
        """0..100 of the song that is on (0 when its length is not known)."""
        c = self.current()
        d = int((c or {}).get("d") or 0)
        if d <= 0:
            return 0
        return max(0, min(100, self.elapsed(now) * 100 // d))

    def time_text(self, now):
        c = self.current()
        if c is None:
            return ""
        d = int(c.get("d") or 0)
        return "%s / %s" % (clock_text(self.elapsed(now)), clock_text(d)) if d > 0 else clock_text(self.elapsed(now))

# -*- coding: utf-8 -*-
# The nowplaying block (redo of the music player, docs/PLAN_RC100_TV.md step 1): what the open album shows besides the song list: a time bar
# (a track and a fill whose width follows the song), the elapsed and the total time and the keys that work. Pure: the numbers come from the
# page, tvscreen moves and resizes the widgets (`bar_width`).
from __future__ import print_function

WIDGETS = ("np_back", "np_fill", "np_elapsed", "np_total", "np_hint")


def bar_width(full, percent):
    """The pixel width of the fill for 0..100 per cent of a track `full` pixels wide; at least the round end's width (the bar's height) once a song runs."""
    percent = max(0, min(100, int(percent or 0)))
    if percent <= 0:
        return 0
    return max(36, full * percent // 100)

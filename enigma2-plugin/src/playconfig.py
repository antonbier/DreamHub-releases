# -*- coding: utf-8 -*-
# How the box's movie player starts and stops what DreamHub plays (review finding F-057). The player asks "Do you want to resume
# this playback?" by itself (config.usage.on_movie_start = ask) on top of DreamHub's own Resume / Play choice, and STOP opens its
# menu with "Return to movie list" and two delete actions (config.usage.on_movie_stop = ask). For what DreamHub starts, the
# player is told not to ask: it starts where DreamHub says (resume) or at the beginning, and STOP just closes it, which brings
# back the DreamHub page under it. The values are changed in memory only (never saved) and put back when the start is over
# and when the player closes. Pure: `usage` is config.usage (any object whose attributes have `.value`).
from __future__ import print_function


class PlayerConfig(object):
    def __init__(self, usage_getter):
        self._usage = usage_getter  # a function, so the enigma2 config is read when needed
        self.saved = {}

    def _set(self, name, value):
        try:
            item = getattr(self._usage(), name)
            if name not in self.saved:
                self.saved[name] = item.value
            item.value = value
        except Exception as e:
            print("[DreamHub] %s could not be set to %r: %r" % (name, value, e))

    def apply(self, resume):
        """Before a title starts: no resume question (start at the position DreamHub gives or at the beginning), STOP closes the player."""
        self._set("on_movie_start", "resume" if resume else "beginning")
        self._set("on_movie_stop", "quit")

    def restore(self, names=None):
        """Put the person's own values back (all, or only these)."""
        for name in list(names or self.saved):
            if name in self.saved:
                try:
                    getattr(self._usage(), name).value = self.saved.pop(name)
                except Exception as e:
                    print("[DreamHub] %s could not be put back: %r" % (name, e))

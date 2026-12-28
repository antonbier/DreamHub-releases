# -*- coding: utf-8 -*-
# F-057: DreamHub's own start and stop behaviour for the box's movie player, and the person's values put back.
from __future__ import unicode_literals
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
import playconfig  # noqa: E402


class Item(object):
    def __init__(self, value):
        self.value = value


class Usage(object):
    def __init__(self):
        self.on_movie_start = Item("ask")
        self.on_movie_stop = Item("ask")


class PlayerConfigTests(unittest.TestCase):
    def test_a_resume_starts_silently_where_dreamhub_says_and_stop_just_closes(self):
        u = Usage()
        p = playconfig.PlayerConfig(lambda: u)
        p.apply(True)
        self.assertEqual((u.on_movie_start.value, u.on_movie_stop.value), ("resume", "quit"))
        p.apply(False)  # the next start of the same player
        self.assertEqual(u.on_movie_start.value, "beginning")

    def test_the_persons_own_values_come_back_even_after_two_starts(self):
        u = Usage()
        u.on_movie_start.value = "resume"
        p = playconfig.PlayerConfig(lambda: u)
        p.apply(True)
        p.apply(False)  # the second start must not take the first one's value for the person's
        p.restore(("on_movie_start",))
        self.assertEqual((u.on_movie_start.value, u.on_movie_stop.value), ("resume", "quit"))  # the stop value stays until the player closes
        p.restore()
        self.assertEqual((u.on_movie_start.value, u.on_movie_stop.value), ("resume", "ask"))
        p.restore()  # nothing left to put back
        self.assertEqual(u.on_movie_stop.value, "ask")

    def test_a_box_without_these_settings_is_left_alone(self):
        class Bare(object):
            pass
        p = playconfig.PlayerConfig(lambda: Bare())
        p.apply(True)  # no exception: the player just asks as it did
        p.restore()


if __name__ == "__main__":
    unittest.main()

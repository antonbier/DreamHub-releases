# -*- coding: utf-8 -*-
# The screen-less observer (S2.3): a report every 30 s, the end counted once
# however often evEOF repeats, the next-episode offer from the backend's
# answer, the old service's evEnd right after the start ignored, a title
# replaced by another one. All with fake events and a fake clock.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import net  # noqa: E402
import observer  # noqa: E402
from dummy_backend import Box  # noqa: E402


class Clock(object):
    def __init__(self):
        self.t = 1000.0

    def __call__(self):
        return self.t


class ObserverTests(unittest.TestCase):
    def setUp(self):
        self.box = Box()
        self.net = net.Net(get_page=self.box)
        self.net.set_token("tok-secret")
        self.clock = Clock()
        self.pos = [0]
        self.offers = []
        self.obs = observer.Observer(clock=self.clock)
        self.obs.position = lambda: self.pos[0]
        self.obs.offer = lambda nxt, wait: self.offers.append((nxt, wait))

    def progress_calls(self):
        return [c[3] for c in self.box.calls if c[1] == "/api/v1/tv/progress"]

    def start(self, key="series:1:s1e2", start=None):
        observer.play(self.net, key, start=start, observer=self.obs)

    def test_play_posts_the_key_and_the_observer_reports_the_start(self):
        self.start(start=90000)
        play = [c for c in self.box.calls if c[1] == "/api/v1/library/tv/play"][0]
        self.assertEqual(play[3], {"key": "series:1:s1e2", "start": 90000})
        self.assertTrue(self.obs.active())
        p = self.progress_calls()
        self.assertEqual(len(p), 1)
        self.assertEqual((p[0]["state"], p[0]["ms"]), ("start", 90000))
        self.assertTrue(p[0]["t"].startswith("ticket-"))

    def test_a_failed_play_starts_no_session_and_reports_the_error(self):
        errors = []
        self.box.offline = True
        observer.play(self.net, "x:1", on_error=errors.append, observer=self.obs)
        self.assertFalse(self.obs.active())
        self.assertEqual(len(errors), 1)
        self.assertEqual(errors[0].code, "offline")

    def test_progress_every_30_seconds_with_the_players_position(self):
        self.start()
        for step in range(1, 7):  # six ticks of 10 s: two reports
            self.clock.t += 10
            self.pos[0] = step * 10000
            self.obs.tick()
        p = [c for c in self.progress_calls() if c["state"] == "progress"]
        self.assertEqual([c["ms"] for c in p], [30000, 60000])

    def test_a_position_that_cannot_be_read_keeps_the_last_one(self):
        self.start(start=5000)
        self.obs.position = lambda: None
        self.clock.t += 31
        self.obs.tick()
        self.assertEqual(self.progress_calls()[-1]["ms"], 5000)
        self.obs.position = lambda: 1 / 0  # a failing read is no crash
        self.clock.t += 31
        self.obs.tick()
        self.assertEqual(self.progress_calls()[-1]["ms"], 5000)

    def test_the_end_counts_once_however_often_evEOF_repeats(self):
        self.start()
        self.clock.t += 600
        for _ in range(8):  # about once a second
            self.obs.event("eof")
            self.clock.t += 1
        ends = [c for c in self.progress_calls() if c["state"] == "end"]
        self.assertEqual(len(ends), 1)
        self.assertEqual(ends[0]["ms"], 2700000)  # the backend's duration
        self.assertEqual(len(self.offers), 1)
        self.assertEqual(self.offers[0][0]["k"], "series:1:s1e3")
        self.assertEqual(self.offers[0][1], 7)  # the wait comes from the backend

    def test_no_report_after_the_end_and_a_later_end_event_is_quiet(self):
        self.start()
        self.clock.t += 600
        self.obs.event("eof")
        n = len(self.progress_calls())
        self.clock.t += 100
        self.obs.tick()
        self.obs.event("end")
        self.assertEqual(len(self.progress_calls()), n)

    def test_nothing_is_offered_when_the_backend_names_no_next_episode(self):
        self.box.next_episode = None
        self.start()
        self.clock.t += 600
        self.obs.event("eof")
        self.assertEqual(self.offers, [])

    def test_a_failing_offer_or_a_failed_report_never_raises(self):
        self.obs.offer = lambda n, w: 1 / 0
        self.start()
        self.clock.t += 600
        self.obs.event("eof")  # the offer raises: swallowed
        self.start()
        self.box.offline = True
        self.clock.t += 40
        self.obs.tick()
        self.obs.event("eof")

    def test_the_old_services_end_right_after_the_start_is_ignored(self):
        self.start()
        self.clock.t += 1
        self.obs.event("end")  # the live channel that went away
        self.assertTrue(self.obs.active())
        self.assertEqual([c["state"] for c in self.progress_calls()], ["start"])

    def test_a_skip_long_after_the_start_does_not_count_as_the_player_being_closed(self):
        # Found on the One (rc100): the box starts the next song before it answers, the old song's end arrives after the grace
        # of its own start and stopped the whole queue. The page says *a replacement is coming* and the grace starts again.
        self.start()
        self.clock.t += 60
        self.obs.replacing()
        self.clock.t += 1
        stopped = []
        self.obs.on_stop = stopped.append
        self.obs.event("end")
        self.assertTrue(self.obs.active())
        self.assertEqual(stopped, [])
        self.clock.t += 10
        self.obs.event("end")  # a real close later on still counts
        self.assertEqual(len(stopped), 1)

    def test_closing_the_player_reports_stopped_at_the_last_position(self):
        self.start()
        self.clock.t += 120
        self.pos[0] = 777000
        self.obs.event("end")
        last = self.progress_calls()[-1]
        self.assertEqual((last["state"], last["ms"]), ("stopped", 777000))
        self.assertFalse(self.obs.active())
        self.obs.event("end")  # a second one: nothing more
        self.assertEqual(len([c for c in self.progress_calls() if c["state"] == "stopped"]), 1)

    def test_a_title_replaced_by_another_reports_stopped_for_the_first(self):
        self.start()
        first = self.progress_calls()[0]["t"]
        self.clock.t += 50
        self.pos[0] = 1000
        self.obs.last_ms = 42000
        self.start("series:1:s1e3")
        states = [(c["t"], c["state"]) for c in self.progress_calls()]
        self.assertEqual(states[1], (first, "stopped"))
        self.assertEqual(states[2][1], "start")
        self.assertNotEqual(states[2][0], first)

    def test_the_next_episode_after_an_end_starts_a_fresh_session_without_a_stopped(self):
        self.start()
        self.clock.t += 600
        self.obs.event("eof")
        self.start("series:1:s1e3")
        self.assertEqual([c["state"] for c in self.progress_calls()], ["start", "end", "start"])
        self.clock.t += 600
        self.obs.event("eof")  # the new title's end counts again
        self.assertEqual(len([c for c in self.progress_calls() if c["state"] == "end"]), 2)

    def test_a_box_recording_plays_and_reports_like_a_server_title(self):
        # N2: the key of a recording (entry and path) goes through tv/play as it is;
        # the box's own player keeps the position, the observer still reports it.
        key = u"box-main:rec-abc#/media/hdd/movie/Grüße.ts"
        self.start(key.encode("utf-8") if str is bytes else key, start=1200000)
        play = [c for c in self.box.calls if c[1] == "/api/v1/library/tv/play"][0]
        self.assertEqual(play[3]["start"], 1200000)
        self.assertTrue(self.obs.active())
        self.pos[0] = 1300000
        self.clock.t += 600
        self.obs.event("eof")
        self.assertEqual([c["state"] for c in self.progress_calls()], ["start", "end"])

    def test_events_without_a_session_and_unknown_events_do_nothing(self):
        self.obs.event("eof")
        self.obs.event("end")
        self.obs.tick()
        self.start()
        self.obs.event("dancing")
        self.assertEqual(len(self.progress_calls()), 1)

    def test_no_report_carries_unicode_names_or_the_token(self):
        self.start()
        for c in self.box.calls:
            self.assertNotIn("tok-secret", repr(c[3]))


if __name__ == "__main__":
    unittest.main()

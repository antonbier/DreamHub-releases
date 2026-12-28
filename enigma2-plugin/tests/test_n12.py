# -*- coding: utf-8 -*-
# N12: the `player` block (the queue, pure), the music page against the dummy
# backend with the real observer, keys, words and the end-of-song hook.
from __future__ import unicode_literals
import os
import random
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import compat  # noqa: E402
import keys  # noqa: E402
import net  # noqa: E402
import observer  # noqa: E402
from blocks import common, player  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import music  # noqa: E402


def tracks(n=4, d=180):
    return [{"k": "s:t%d" % i, "t": "T%d" % i, "a": "A", "n": i + 1, "d": d} for i in range(n)]


class Queue(unittest.TestCase):
    def test_album_order_next_and_the_end_of_the_queue(self):
        q = player.Queue(tracks(3))
        self.assertFalse(q.active)
        self.assertEqual(q.start_at(1, 0)["k"], "s:t1")
        self.assertEqual(q.number_text(), "2 / 3")
        self.assertEqual(q.ended(10)["k"], "s:t2")
        self.assertIsNone(q.ended(20))  # the last song ended: the queue stops
        self.assertFalse(q.active)
        self.assertEqual(q.state_text(), player.STOPPED)

    def test_repeat_all_wraps_repeat_one_holds_an_ended_song_but_a_key_moves_on(self):
        q = player.Queue(tracks(3))
        q.start_at(2, 0)
        q.repeat = player.REPEAT_ALL
        self.assertEqual(q.ended(1)["k"], "s:t0")
        q.repeat = player.REPEAT_ONE
        self.assertEqual(q.ended(2)["k"], "s:t0")
        self.assertEqual(q.next(3)["k"], "s:t1")
        self.assertEqual([q.cycle_repeat() for _ in range(3)], [player.REPEAT_OFF, player.REPEAT_ALL, player.REPEAT_ONE])

    def test_previous_restarts_a_song_that_has_run_a_while_else_goes_back(self):
        q = player.Queue(tracks(3))
        q.start_at(1, 100)
        self.assertEqual(q.prev(110)["k"], "s:t1")  # 10 s in: the same song again
        self.assertEqual(q.prev(111)["k"], "s:t0")  # 1 s in: the one before
        self.assertEqual(q.prev(112)["k"], "s:t0")  # the first stays
        q.repeat = player.REPEAT_ALL
        self.assertEqual(q.prev(113)["k"], "s:t2")

    def test_shuffle_keeps_the_song_on_first_and_plays_every_song_once(self):
        q = player.Queue(tracks(8), rand=random.Random(3))
        q.start_at(4, 0)
        q.toggle_shuffle()
        self.assertEqual(q.current()["k"], "s:t4")
        self.assertEqual(sorted(q.order), list(range(8)))
        seen = [q.current()["k"]]
        while True:
            t = q.ended(1)
            if t is None:
                break
            seen.append(t["k"])
        self.assertEqual(len(seen), 8)
        self.assertEqual(len(set(seen)), 8)
        q.toggle_shuffle()
        self.assertEqual(q.order, list(range(8)))

    def test_three_songs_that_cannot_start_stop_the_queue(self):
        q = player.Queue(tracks(6))
        q.start_at(0, 0)
        self.assertIsNotNone(q.failed())
        self.assertIsNotNone(q.failed())
        self.assertIsNone(q.failed())
        self.assertFalse(q.active)
        q.start_at(0, 0)
        q.failed()
        q.worked()
        q.failed()
        self.assertTrue(q.active)  # a song that played resets the count

    def test_time_progress_and_clock_text(self):
        q = player.Queue(tracks(2, d=200))
        q.start_at(0, 1000)
        self.assertEqual(q.time_text(1065), "1:05 / 3:20")
        self.assertEqual(q.progress(1100), 50)
        self.assertEqual(q.progress(9999), 100)
        self.assertEqual(player.clock_text(3723), "1:02:03")
        self.assertEqual(player.clock_text("x"), "")
        q2 = player.Queue([{"k": "a", "t": "x"}])
        q2.start_at(0, 0)
        self.assertEqual(q2.progress(50), 0)
        self.assertEqual(q2.time_text(50), "0:50")

    def test_pause_holds_the_time_seek_moves_it_and_the_bar_follows(self):
        q = player.Queue(tracks(2, d=200))
        q.start_at(0, 1000)
        q.pause(1050)
        self.assertTrue(q.paused)
        self.assertEqual(q.state_text(), player.PAUSED)
        self.assertEqual(q.elapsed(1500), 50)  # stands still
        q.resume(1100)
        self.assertEqual(q.elapsed(1110), 60)  # the pause is not counted
        self.assertEqual(q.seek(10, 1110), 70)
        self.assertEqual(q.seek(-999, 1110), 0)
        self.assertEqual(q.seek(999, 1110), 199)  # never past the end
        q.start_at(0, 0)
        self.assertEqual(q.bar_text(0), "[>" + "." * 23 + "]")
        self.assertEqual(q.bar_text(100), "[" + "=" * 11 + ">" + "." * 12 + "]")
        q.next(5)
        q.pause(6)
        q.next(7)  # a new song runs again
        self.assertFalse(q.paused)
        self.assertEqual(player.Queue([{"k": "a"}]).bar_text(0), "")

    def test_only_tracks_with_a_key_and_never_more_than_the_cap(self):
        self.assertEqual(len(player.Queue([{"t": "no key"}, None, {"k": "a"}])), 1)
        self.assertEqual(len(player.Queue(tracks(player.MAX_TRACKS + 50))), player.MAX_TRACKS)


class Clock(object):
    def __init__(self):
        self.t = 1000.0

    def __call__(self):
        return self.t


def make():
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    log = []
    clock = Clock()
    obs = observer.Observer(clock=clock)
    d = {"id": "music", "title": "tv.page.music", "block": "player", "source": "/api/v1/library/tv/music"}
    p = music.MusicPage(n, d, lambda: log.append(1), clock=clock, obs=obs, rand=random.Random(1))
    return box, p, log, clock, obs


def plays(box):
    return [c[3]["key"] for c in box.calls if c[1] == "/api/v1/library/tv/play"]


class Page(unittest.TestCase):
    def test_albums_are_listed_native_and_paged_near_the_end(self):
        box, p, log, _, _ = make()
        p.start()
        self.assertIsNone(p.state)
        rows = p.rows()
        self.assertEqual(len(rows), 40)
        self.assertTrue(all(isinstance(r[0], str) and isinstance(r[1], str) for r in rows))
        self.assertEqual(p.heading(), "Music")
        self.assertIn("1990", rows[0][1])
        for _ in range(34):
            p.key("down")
        self.assertEqual(len(p.rows()), 40)  # 5 before the end is not yet reached
        p.key("down")
        self.assertEqual(len(p.rows()), 45)
        self.assertEqual(p.list.cursor, 35)
        asked = [c for c in box.calls if c[1] == "/api/v1/library/tv/music"]
        self.assertEqual(len(asked), 2)  # asked once, not on every key

    def test_a_failed_next_page_keeps_the_cursor_says_so_and_is_asked_again(self):
        # F-021: the failure ate the paging cursor and showed nothing, so the loaded prefix looked like the whole collection
        box, p, log, _, _ = make()
        p.start()
        box.offline = True
        for _ in range(35):
            p.key("down")
        self.assertEqual(len(p.rows()), 40)
        self.assertIsNone(p.state)  # what is loaded stays on screen
        self.assertIn("could not be loaded", p.status_line())
        box.offline = False
        p.key("down")  # the next key asks for the same page again
        self.assertEqual(len(p.rows()), 45)
        self.assertNotIn("could not be loaded", p.status_line())

    def test_an_empty_first_library_does_not_hide_the_next_one(self):
        box, p, _, _, _ = make()
        box.empty_first = True
        p.start()
        self.assertIsNone(p.state)
        self.assertEqual(len(p.rows()), 40)

    def test_a_silent_server_is_named_and_with_nothing_listed_the_state_says_so(self):
        box, p, _, _, _ = make()
        box.music_off = ["J"]
        p.start()
        self.assertEqual(p.status_line(), "A media server is not answering")
        box, p, _, _, _ = make()
        box.albums_total, box.music_off = 0, ["J"]
        p.start()
        self.assertEqual(p.state.kind, "sourceOff")
        box, p, _, _, _ = make()
        box.albums_total = 0
        p.start()
        self.assertEqual(p.state.kind, "empty")
        box, p, _, _, _ = make()
        box.offline = True
        p.start()
        self.assertEqual(p.state.kind, "offline")

    def open(self, **kw):
        box, p, log, clock, obs = make()
        p.start()
        p.key("ok")
        return box, p, log, clock, obs

    def test_an_album_lists_its_songs_and_ok_plays_from_there(self):
        box, p, _, clock, obs = self.open()
        self.assertEqual(p.mode, music.ALBUM)
        self.assertEqual(p.keys_page, "player")
        self.assertEqual(len(p.rows()), 4)
        p.key("down")
        p.key("ok")
        self.assertEqual(plays(box), ["plex-x:t2"])
        self.assertEqual(box.calls[-2][3], {"key": "plex-x:t2", "start": 0, "audio": True})  # F-059: a song plays without the movie player's screen
        self.assertTrue(obs.active())
        self.assertTrue(compat.text(p.rows()[1][0]).startswith("> "))
        self.assertIn("2 / 4", p.status_line())
        clock.t += 65
        self.assertEqual(p.now_playing(), (36, "1:05", "3:00"))
        self.assertNotIn("1:05", p.side()[1])  # the time and the bar have widgets of their own

    def test_the_time_bar_follows_the_box_player_not_the_clock_of_the_request(self):
        box, p, _, clock, obs = self.open()
        p.key("ok")
        clock.t += 10  # ten seconds by the clock ...
        p.sync_position(7000)  # ... but the player is at 7 s (it needed three to start)
        self.assertEqual(p.now_playing()[1], "0:07")
        clock.t += 5
        self.assertEqual(p.now_playing()[1], "0:12")
        p.sync_position(None)  # no player position: nothing changes
        self.assertEqual(p.now_playing()[1], "0:12")
        p.sync_position(600000)  # another service (the channel): far from the song, not taken
        self.assertEqual(p.now_playing()[1], "0:12")
        p.key("pause")
        before = p.now_playing()[1]
        p.sync_position(1000)
        self.assertEqual(p.now_playing()[1], before)  # paused: the bar stands

    def test_a_player_position_is_not_taken_while_the_next_song_is_asked_for(self):
        box, p, _, clock, obs = self.open()
        p.key("ok")
        p.queue.start_at(1, clock.t)
        p._starting = True
        clock.t += 2
        p.sync_position(150000)  # the song before still plays on the box
        self.assertEqual(p.now_playing()[1], "0:02")

    def test_a_song_that_ends_starts_the_next_and_the_last_one_stops(self):
        box, p, _, clock, obs = self.open()
        for i in range(4):
            if i == 0:
                p.key("ok")
            clock.t += 200
            obs.event("eof")
            obs.event("eof")  # repeated about once a second: counted once
        self.assertEqual(plays(box), ["plex-x:t%d" % i for i in range(1, 5)])
        self.assertFalse(p.queue.active)
        self.assertIn("Stopped", p.status_line())

    def test_next_and_previous_song_also_on_ch_and_the_skip_keys(self):
        box, p, _, clock, obs = self.open()
        p.key("ok")
        clock.t += 1
        p.key("nextSeason")  # the NEXT key
        p.key("chNext")
        self.assertEqual(p.queue.index, 2)
        clock.t += 1
        p.key("chPrev")
        p.key("prevSeason")
        self.assertEqual(p.queue.index, 0)

    def test_the_highlighted_row_and_the_mark_follow_a_skip(self):
        box, p, _, clock, obs = self.open()
        p.key("ok")
        p.key("right")
        self.assertEqual(p.list.cursor, 1)
        self.assertTrue(compat.text(p.rows()[1][0]).startswith("> "))
        clock.t += 1
        p.key("left")
        self.assertEqual(p.list.cursor, 0)

    def test_a_skip_tells_the_observer_before_the_box_replaces_the_song(self):
        # On the box the old song's end arrives before the answer of `tv/play`; the observer must already expect it
        box, p, _, clock, obs = self.open()
        p.key("ok")
        calls = []
        real = obs.replacing
        obs.replacing = lambda: (calls.append(1), real())
        clock.t += 60
        p.key("right")
        self.assertEqual(calls, [1])

    def test_repeat_shuffle_next_previous_and_stop_keys(self):
        box, p, _, clock, obs = self.open()
        p.key("ok")
        p.key("right")
        self.assertEqual(plays(box)[-1], "plex-x:t2")
        clock.t += 1
        p.key("left")
        self.assertEqual(plays(box)[-1], "plex-x:t1")
        p.key("green")
        self.assertIn("Repeat all", p.status_line())
        p.key("yellow")
        self.assertIn("Shuffle on", p.status_line())
        n = len(plays(box))
        self.assertFalse(p.take_stop())  # a song is on, nobody stopped it
        p.key("stop")  # stop: the queue ends, nothing more is started
        self.assertFalse(p.queue.active)
        self.assertTrue(p.take_stop())  # and the screen stops the song and brings the channel back (F-059)
        self.assertFalse(p.take_stop())
        obs.event("eof")
        self.assertEqual(len(plays(box)), n)
        p.key("play")  # and play again from the cursor
        self.assertEqual(len(plays(box)), n + 1)

    def test_pause_stop_and_seek_keys_ask_the_player_and_show_the_state(self):
        box, p, _, clock, obs = self.open()
        p.key("ok")
        self.assertIn("Playing", p.side()[1])
        self.assertEqual(p.now_playing()[0], 0)
        clock.t += 20
        p.key("pause")
        self.assertEqual(p.take_transport(), ["pause"])
        self.assertIn("Paused", p.side()[1])
        self.assertIn("Paused", p.status_line())
        clock.t += 100
        self.assertEqual(p.now_playing(), (11, "0:20", "3:00"))
        self.assertTrue(compat.text(p.rows()[0][0]).startswith("|| "))  # the row says paused
        p.key("play")  # PLAY continues a held song
        self.assertEqual(p.take_transport(), ["resume"])
        n = len(plays(box))
        p.key("play")  # and does not stop or restart a running one
        self.assertEqual((p.take_transport(), len(plays(box))), ([], n))
        p.key("nextPage")
        self.assertEqual(p.take_transport(), [("seek", 30000)])
        p.key("prevPage")
        self.assertEqual(p.take_transport(), [("seek", 20000)])
        p.key("nextPage")
        p.take_transport()
        self.assertIn("REW / FF", p.hint_text())
        p.seek_failed()  # a source that cannot seek: the time goes back and the hint says so
        self.assertEqual(p.now_playing()[1], "0:20")
        self.assertNotIn("REW / FF", p.hint_text())
        self.assertIn("cannot jump", p.hint_text())
        p.key("stop")
        self.assertFalse(p.queue.active)
        self.assertTrue(p.take_stop())
        p.key("nextPage")  # nothing plays: the keys page the list again
        self.assertEqual(p.take_transport(), [])

    def test_closing_the_players_window_stops_the_queue_and_starts_nothing(self):
        # found on the box in D1: the page kept saying *playing* after the person closed the player
        box, p, _, clock, obs = self.open()
        p.key("ok")
        n = len(plays(box))
        self.assertTrue(p.queue.active)
        clock.t += 30  # long after the start: not the old service going away
        obs.event("end")
        self.assertFalse(p.queue.active)
        self.assertEqual(len(plays(box)), n)
        self.assertNotIn("Playing", p.status_line())

    def test_a_song_of_another_ticket_does_not_move_the_queue(self):
        box, p, _, _, obs = self.open()
        p.key("ok")
        n = len(plays(box))
        p._on_end("some-film-ticket")
        self.assertEqual(len(plays(box)), n)

    def test_a_song_that_cannot_start_is_skipped_and_three_fails_stop(self):
        box, p, _, _, _ = self.open()
        box.play_fail = set(["plex-x:t%d" % i for i in range(1, 5)])
        p.key("ok")
        self.assertEqual(plays(box), ["plex-x:t1", "plex-x:t2", "plex-x:t3"])
        self.assertFalse(p.queue.active)
        self.assertIn("could not be played", p.status_line())

    def test_a_silent_server_or_a_gone_album_says_so_and_back_returns_to_the_list(self):
        box, p, _, _, _ = make()
        p.start()
        box.album_off = True
        p.key("ok")
        self.assertEqual(p.state.kind, "sourceOff")
        box.album_off = False
        p.key("ok")  # tries again
        self.assertIsNone(p.state)
        self.assertEqual(len(p.rows()), 4)
        p.key("down")
        p.key("back")
        self.assertEqual(p.mode, music.ALBUMS)
        self.assertEqual(len(p.rows()), 40)
        p.key("down")
        p.key("down")
        self.assertEqual(p.list.cursor, 2)
        p.key("ok")
        p.key("back")
        self.assertEqual(p.list.cursor, 2)  # the cursor is where it was

    def test_closing_gives_back_the_hook_and_ends_the_queue(self):
        box, p, log, _, obs = self.open()
        p.key("ok")
        self.assertIsNotNone(obs.on_end)
        n = len(plays(box))
        p.close()
        self.assertIsNone(obs.on_end)
        obs.event("eof")
        self.assertEqual(len(plays(box)), n)
        p.key("ok")
        p.tick()

    def test_a_hook_failing_never_breaks_the_observer(self):
        box = Box()
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        obs = observer.Observer(clock=Clock())
        obs.on_end = lambda t: 1 / 0
        obs.start(n, {"t": "x", "duration": 1000})
        obs.event("eof")
        self.assertTrue(obs.ended)


class Keys(unittest.TestCase):
    def test_help_lists_exactly_the_keys_of_each_page(self):
        for page in ("music", "player"):
            for a in keys.PAGES[page]:
                self.assertIn(a, keys.KEYS)
            self.assertEqual(len(set(keys.PAGES[page])), len(keys.PAGES[page]))
            lines = keys.help_lines(page)
            self.assertTrue(lines)
        self.assertEqual(set(common.COLOUR_LABELS["player"]), set(["red", "green", "yellow", "blue"]))


if __name__ == "__main__":
    unittest.main()


def album(k, t, a, y=None, n=4):
    d = {"k": k, "t": t, "a": a, "n": n}
    if y:
        d["y"] = y
    return d


class Views(unittest.TestCase):
    """Artists / Albums, a sort, one artist (UX round 2026-11-27)."""

    def page(self):
        box, p, log, _, _ = make()
        p.start()
        p.items = [album("s:1", "Zebra", "Bea", 2001), album("s:2", "Apfel", "Ann", 1999), album("s:3", "Mond", "Bea", 2010), album("s:4", "Loose", None)]
        p.next_cursor = None  # no more pages
        p._rebuild()
        return p

    def test_albums_by_title_then_artist_then_year(self):
        p = self.page()
        self.assertEqual([r[0] for r in p.rows()], ["Apfel", "Loose", "Mond", "Zebra"])
        p.key("yellow")
        self.assertEqual([r[0] for r in p.rows()], ["Apfel", "Mond", "Zebra", "Loose"])  # no artist last
        p.key("yellow")
        self.assertEqual([r[0] for r in p.rows()], ["Mond", "Zebra", "Apfel", "Loose"])  # newest first, no year last
        self.assertEqual(p.active_filters(), [("sort", "Sort: Year")])
        self.assertEqual(p.colour_labels()["yellow"], "Sort: Year")

    def test_an_album_without_a_title_gets_a_name_and_sorts_last(self):
        p = self.page()
        p.items = p.items + [album("s:5", "", "Cid", 2005)]
        p._rebuild()
        self.assertEqual([r[0] for r in p.rows()], ["Apfel", "Loose", "Mond", "Zebra", "Untitled album"])
        p.key("yellow")
        p.key("yellow")
        self.assertEqual([r[0] for r in p.rows()][:3], ["Mond", "Untitled album", "Zebra"])  # newest first
        self.assertEqual(p.side()[0], "Mond")

    def test_the_artists_view_groups_and_ok_shows_that_artists_albums(self):
        p = self.page()
        p.key("right")
        self.assertEqual(p.tab_rows()[1], 1)
        self.assertEqual(p.rows(), [("Ann", "1 album"), ("Bea", "2 albums"), ("Unknown artist", "1 album")])
        self.assertEqual(p.colour_labels()["yellow"], "")  # a sort is for albums
        p.key("down")
        p.key("ok")
        self.assertEqual((p.view, p.artist), ("albums", "Bea"))
        self.assertEqual([r[0] for r in p.rows()], ["Mond", "Zebra"])
        self.assertEqual(p.active_filters(), [("artist", "Artist: Bea")])
        self.assertEqual(p.colour_labels()["red"], "All artists")
        self.assertTrue(p.can_go_up())
        p.key("back")  # one level up: the artists
        self.assertEqual((p.view, p.artist), ("artists", None))
        self.assertFalse(p.can_go_up())
        p.key("left")
        self.assertEqual(len(p.rows()), 4)

    def test_red_clears_the_artist(self):
        p = self.page()
        p.show_artist("Ann")
        self.assertEqual([r[0] for r in p.rows()], ["Apfel"])
        p.key("red")
        self.assertEqual(len(p.rows()), 4)
        self.assertEqual(p.active_filters(), [])

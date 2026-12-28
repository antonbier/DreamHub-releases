# -*- coding: utf-8 -*-
# D1: the page *Other boxes* against the dummy backend: the boxes with their tuner
# hint, the choice, the channels and recordings (paged), playing a url, going back.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import compat  # noqa: E402
import net  # noqa: E402
from dummy_backend import Box  # noqa: E402
from blocks import dialog  # noqa: E402
from pages import boxes, descriptor  # noqa: E402


def answer(p, d, result):
    """Deliver one dialog's result the way the screen does (the page learns which dialog is answering)."""
    p.delivering = d
    try:
        p.dialog_done(result)
    finally:
        p.delivering = None


def make():
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    played = []
    p = boxes.BoxesPage(n, {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail"}, lambda: None, play=lambda u, t: played.append((u, t)))
    return box, p, played


class Boxes(unittest.TestCase):
    def test_the_page_is_known_to_the_table(self):
        self.assertEqual(descriptor.kind_of({"id": "boxes", "block": "listdetail"}), "boxes")
        self.assertIn("boxes", descriptor.BLOCKS)

    def test_boxes_with_the_hint_and_an_offline_one(self):
        box, p, _ = make()
        p.start()
        rows = p.rows()
        self.assertEqual([r[0] for r in rows], [u"Wohnzimmer \xe4" if str is not bytes else u"Wohnzimmer \xe4".encode("utf-8"), "Cellar"])
        self.assertEqual(rows[0][1], "A tuner is free")
        self.assertEqual(rows[1][1], "Offline")
        self.assertEqual(p.heading(), "Other boxes")
        self.assertIn("Das Erste HD", p.side()[1])

    def test_an_offline_box_says_so_and_does_not_open(self):
        box, p, _ = make()
        p.start()
        p.key("down")
        self.assertEqual(p.colour_labels()["hint"], "OK Check again | EXIT Back")  # F-119: the footer says what OK does
        p.key("ok")
        self.assertIsNone(p.take_dialog())  # no second message over the page's own explanation: OK checks again
        self.assertEqual(p.mode, boxes.BOXES)
        self.assertEqual(p.list.current().data["id"], p.list.entries[1].data["id"])

    def test_a_box_that_is_off_is_switched_on_only_after_the_preview_and_only_with_an_address(self):
        box, p, _ = make()
        box.box_wake = True
        p.start()
        p.key("down")
        p.key("ok")
        d = p.take_dialog()
        self.assertEqual(d.kind, "plan")  # the preview first: nothing is sent yet
        self.assertEqual(box.woken, [])
        answer(p, d, (dialog.CANCEL, None))
        self.assertEqual(box.woken, [])
        p.key("ok")
        answer(p, p.take_dialog(), (dialog.OK, None))
        self.assertEqual(box.woken, ["old"])
        self.assertIsNotNone(p.take_dialog())  # says the signal is on its way
        box.box_wake = False  # no address held: the old message, no offer
        p.start()
        p.key("down")
        p.key("ok")
        self.assertIsNone(p.take_dialog())  # F-119: OK checks again instead of repeating the status

    def test_a_box_opens_on_live_and_pages_and_plays_the_url(self):
        box, p, played = make()
        p.start()
        p.key("ok")
        self.assertEqual(p.mode, boxes.LIVE)
        self.assertEqual([r[0] for r in p.tab_rows()[0]], ["Live TV", "Programme", "Recordings", "Timers"])
        self.assertEqual(len(p.rows()), 20)
        self.assertEqual(p.rows()[1][1], "Watching now")
        for _ in range(15):
            p.key("down")
        self.assertEqual(len(p.rows()), 30)  # the next page came near the end, once
        self.assertEqual(len([c for c in box.calls if c[1].endswith("/live")]), 2)
        p.key("ok")
        self.assertEqual(played[-1][0], "http://h:8001/1:0:1:15")

    def test_recordings_show_service_time_and_length_and_back_goes_up(self):
        box, p, played = make()
        p.start()
        p.key("ok")
        p.key("up")  # the tab row
        self.assertTrue(p.on_tabs)
        self.assertTrue(p.at_top())  # the next UP reaches the header row
        p.key("right"), p.key("right")  # Programme, Recordings
        p.key("down")
        self.assertEqual(p.mode, boxes.RECS)
        self.assertIn("ORF", p.rows()[0][1])
        self.assertIn("90 min", p.rows()[0][1])
        p.key("ok")
        self.assertEqual(played[-1][0], "http://h/file?file=0")
        p.key("back")
        self.assertEqual(p.mode, boxes.BOXES)
        self.assertFalse(p._up())  # the top: the screen closes

    def to_tab(self, p, n):
        """From the list of a box's first tab to tab n (the tab row, then back to the list)."""
        p.key("up")
        for _ in range(n):
            p.key("right")
        p.key("down")

    def test_programme_lists_channels_then_the_day_of_one_and_left_right_change_the_day(self):
        box, p, _ = make()
        p.start()
        p.key("ok")
        self.to_tab(p, 1)
        self.assertEqual(p.mode, boxes.EPG)
        p.key("down")
        p.key("ok")  # the second channel
        self.assertEqual(p.mode, boxes.DAY)
        self.assertEqual(p.heading(), u"Kanal 1 \xe4  -  Today" if str is not bytes else u"Kanal 1 \xe4  -  Today".encode("utf-8"))
        self.assertEqual(len(p.rows()), 6)
        self.assertTrue(compat.text(p.rows()[0][0]).endswith("Sendung 0 \xe4"))
        self.assertIn("sref=1%3A0%3A1%3A1", [q for k, q in box.box_queries if k == "epg"][-1])
        p.key("right")
        self.assertEqual(p.day, 1)
        self.assertEqual(compat.text(p.heading()).split("  -  ")[1], "Tomorrow")
        self.assertIn("day=1", [q for k, q in box.box_queries if k == "epg"][-1])
        p.key("left"), p.key("left")  # not before today
        self.assertEqual(p.day, 0)
        p.key("back")  # the channels again, with the cursor where it was
        self.assertEqual(p.mode, boxes.EPG)
        self.assertEqual(p.list.cursor, 1)

    def test_an_empty_tab_keeps_the_tab_row_navigable(self):
        # F-016: with an empty list (a state) LEFT / RIGHT on the tab row did nothing and UP left the box
        box, p, _ = make()
        box.box_empty.add("recordings")
        p.start()
        p.key("ok")
        p.key("up")
        p.key("right"), p.key("right")  # Programme, Recordings: empty
        self.assertEqual(p.mode, boxes.RECS)
        self.assertIsNotNone(p.state)
        self.assertTrue(p.on_tabs)
        p.key("right")
        self.assertEqual(p.mode, boxes.TIMERS)
        p.key("left"), p.key("left")
        self.assertEqual(p.mode, boxes.EPG)
        p.key("right")
        self.assertEqual(p.mode, boxes.RECS)
        p.key("down")  # the focus goes back to the (empty) list ...
        self.assertFalse(p.on_tabs)
        p.key("up")  # ... and UP reaches the tab row again, not the header row
        self.assertTrue(p.on_tabs)

    def test_retrying_a_failed_day_keeps_the_channel_and_the_day(self):
        # F-017: OK on the error reloaded the channel list and dropped the open day
        box, p, _ = make()
        p.start()
        p.key("ok")
        p.key("up"), p.key("right"), p.key("down")
        self.assertEqual(p.mode, boxes.EPG)
        box.offline = False
        p.key("ok")  # a channel's day
        self.assertEqual(p.mode, boxes.DAY)
        p.key("right")  # tomorrow
        day, name = p.day, p.channel["name"]
        box.offline = True
        p.key("right")  # the day after: fails
        self.assertIsNotNone(p.state)
        box.offline = False
        n = len([c for c in box.calls if c[1].endswith("/epg")])
        p.key("ok")
        self.assertEqual((p.mode, p.channel["name"], p.day), (boxes.DAY, name, day + 1))
        self.assertIsNone(p.state)
        self.assertEqual(len([c for c in box.calls if c[1].endswith("/epg")]), n + 1)
        self.assertEqual(len(p.rows()), 6)

    def test_timers_are_a_read_only_list(self):
        box, p, played = make()
        p.start()
        p.key("ok")
        self.to_tab(p, 3)
        self.assertEqual(p.mode, boxes.TIMERS)
        self.assertEqual(len(p.rows()), 2)
        self.assertIn("ORF1", p.rows()[0][1])
        self.assertIn("Off", p.rows()[1][1])
        p.key("ok")  # nothing to do with a timer of another box
        self.assertEqual(played, [])

    def test_blue_picks_a_bouquet_of_that_box_and_the_list_follows(self):
        box, p, _ = make()
        p.start()
        p.key("ok")
        p.key("blue")
        d = p.take_dialog()
        self.assertEqual((d.kind, d.lines), ("choice", ["Favoriten", "Alle"]))
        d.key("down")
        answer(p, d, d.key("ok"))
        self.assertEqual(p.bouquet, "b2")
        self.assertIn("bouquet=b2", [q for k, q in box.box_queries if k == "live"][-1])
        self.assertEqual(p.colour_labels()["blue"], "Bouquet")

    def test_a_recording_with_a_poster_names_it_and_one_without_does_not(self):
        box, p, _ = make()
        p.start()
        p.key("ok")
        self.to_tab(p, 2)
        self.assertEqual(p.cover_ref(), "/api/v1/library/image?instance=tmdb&kind=poster&ref=/abc0.jpg&w=240")
        p.key("down")
        self.assertIsNone(p.cover_ref())

    def test_a_box_that_goes_silent_is_a_state_and_a_failure_is_one_too(self):
        box, p, _ = make()
        p.start()
        p.key("ok")
        box.offline = True
        p.key("back")
        p.key("ok")  # the live list again: nothing answers
        self.assertIsNotNone(p.state)


class Preview(unittest.TestCase):
    def make(self):
        box = Box()
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        log = []
        p = boxes.BoxesPage(n, {"id": "boxes"}, lambda: None, play=lambda u, t: log.append(("play", u)),
                            preview=lambda u, t: log.append(("preview", u)))
        p.start()
        return p, log

    def test_nothing_is_previewed_outside_the_live_list(self):
        p, log = self.make()
        self.assertIsNone(p.want_preview())
        p.key("ok")  # live: the picture of the channel under the cursor
        self.assertIsNotNone(p.want_preview())
        p.key("up")  # on the tab row nothing is previewed
        self.assertIsNone(p.want_preview())
        p.key("right"), p.key("right")  # recordings
        p.key("down")
        self.assertIsNone(p.want_preview())
        p.dwell()
        self.assertEqual(log, [])

    def test_a_channel_that_rests_is_previewed_once_and_given_back_on_leaving(self):
        p, log = self.make()
        p.key("ok")  # live
        self.assertEqual(p.want_preview()[0], "http://h:8001/1:0:1:0")
        p.dwell()
        p.dwell()  # the same channel again: nothing new
        self.assertEqual(log, [("preview", "http://h:8001/1:0:1:0")])
        p.key("down")
        p.dwell()
        self.assertEqual(log[-1], ("preview", "http://h:8001/1:0:1:1"))
        p.key("back")  # up to the boxes: the Pig window is given back
        self.assertEqual(log[-1], ("preview", None))
        self.assertIsNone(p.want_preview())

    def test_ok_gives_the_pig_back_before_the_player_opens_and_close_does_too(self):
        p, log = self.make()
        p.key("ok")
        p.dwell()
        p.key("ok")
        self.assertEqual([x[0] for x in log[-2:]], ["preview", "play"])
        self.assertEqual(log[-2], ("preview", None))
        p.dwell()
        p.close()
        self.assertEqual(log[-1], ("preview", None))
        n = len(log)
        p.close()
        self.assertEqual(len(log), n)  # nothing left to give back


class Cover(unittest.TestCase):
    def test_the_cover_is_the_one_of_the_album_under_the_cursor_or_the_open_one(self):
        import test_n12
        _, mp, _, _, _ = test_n12.make()
        mp.start()
        first = mp.list.current().data.get("i")
        self.assertEqual(mp.cover_ref(), first or None)
        mp.list.entries[0].data["i"] = "/library/image/a"
        self.assertEqual(mp.cover_ref(), "/library/image/a")
        mp.key("ok")  # the songs of that album
        self.assertEqual(mp.cover_ref(), mp.album.get("i") or None)
        mp.album = {}
        self.assertIsNone(mp.cover_ref())


class ImageUrl(unittest.TestCase):
    def test_only_the_backends_own_picture_paths_are_fetched(self):
        n = net.Net(base=b"http://127.0.0.1:8765")
        ok = u"/api/v1/library/image?w=240&kind=poster&ref=%2Flibrary%2Fmetadata%2F1%2Fthumb"
        self.assertEqual(n.image_url(ok), b"http://127.0.0.1:8765" + ok.encode("ascii"))
        for bad in ("/api/v1/library/stream/x", "http://evil/x", "/api/v1/library/image", "/api/v1/library/image?x y"):
            self.assertIsNone(n.image_url(bad), bad)


class Back(unittest.TestCase):
    def test_exit_goes_up_a_level_before_the_screen_closes(self):
        # found on the box in D1: EXIT closed the whole page from the second level
        box, p, _ = make()
        p.start()
        self.assertFalse(p.can_go_up())
        p.key("ok")
        self.assertTrue(p.can_go_up())
        p.key("ok")
        self.assertTrue(p.can_go_up())
        p.key("back")
        p.key("back")
        self.assertFalse(p.can_go_up())

    def test_the_music_and_photo_pages_say_so_too(self):
        import random
        from pages import music, photos
        import test_n12
        _, mp, _, _, _ = test_n12.make()
        mp.start()
        self.assertFalse(mp.can_go_up())
        mp.key("ok")
        self.assertTrue(mp.can_go_up())
        box = Box()
        n = net.Net(get_page=box)
        n.set_token("tok-secret")
        pp = photos.PhotosPage(n, {"id": "photos", "source": "/api/v1/tv/photos"}, lambda: None)
        pp.start()
        self.assertFalse(pp.can_go_up())
        pp.key("ok")
        self.assertTrue(pp.can_go_up())


if __name__ == "__main__":
    unittest.main()

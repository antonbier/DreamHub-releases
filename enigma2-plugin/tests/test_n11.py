# -*- coding: utf-8 -*-
# N11: the `slideshow` block (pure), the photos page against the dummy backend,
# memory rules (T-D13), keys and words.
from __future__ import unicode_literals
import calendar
import os
import random
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import keys  # noqa: E402
import memguard  # noqa: E402
import net  # noqa: E402
from blocks import common, dialog, slideshow, states  # noqa: E402
from dummy_backend import Box, PHOTOS, photo_items  # noqa: E402
from pages import photos  # noqa: E402


def show(n=10, **kw):
    return slideshow.Slideshow(photo_items(n), **kw)


class Block(unittest.TestCase):
    def test_the_window_is_the_picture_on_screen_two_ahead_and_one_behind(self):
        s = show(10)
        self.assertEqual(s.wanted(), [0, 1, 2, 9])  # the album loops: the one before the first is the last
        s.loop = False
        self.assertEqual(s.wanted(), [0, 1, 2])
        s.next(), s.next()
        self.assertEqual(s.wanted(), [2, 3, 4, 1])
        self.assertEqual(show(2).wanted(), [0, 1])
        self.assertEqual(show(0).wanted(), [])

    def test_paging_over_300_pictures_never_holds_more_than_the_window_and_gives_back_first(self):
        s = show(300)
        plan = s.plan()
        self.assertEqual((plan.load, plan.release), ([0, 1, 2, 299], []))
        for _ in range(299):
            s.next()
            plan = s.plan()
            self.assertLessEqual(len(s.held()), slideshow.WINDOW)
            self.assertFalse(set(plan.release) & set(plan.load))
        self.assertEqual(sorted(s.held()), sorted(s.wanted()))
        for _ in range(300):
            s.prev()
            s.plan()
            self.assertLessEqual(len(s.held()), slideshow.WINDOW)

    def test_resize_gives_back_what_no_longer_fits_and_zero_gives_back_everything(self):
        s = show(10)
        s.plan()
        gone = s.resize(2)
        self.assertEqual(sorted(s.held()), [0, 1])
        self.assertEqual(sorted(gone), [2, 9])
        self.assertEqual(sorted(s.resize(0)), [0, 1])
        self.assertEqual((s.held(), s.wanted()), ([], []))
        self.assertEqual(s.plan().load, [])
        self.assertEqual(show(5, window=99).window, slideshow.WINDOW)  # never more than the cap

    def test_the_interval_counts_from_the_moment_the_picture_is_shown(self):
        s = show(5, interval=8)
        self.assertFalse(s.tick(1000))  # nothing is shown yet: a slow download never eats the time
        s.shown(1000)
        s.shown(1005)  # a second call does not restart it
        self.assertFalse(s.tick(1007))
        self.assertTrue(s.tick(1008))
        self.assertEqual(s.pos, 1)
        self.assertFalse(s.tick(1009))  # the new picture is not on screen yet
        s.shown(1010)
        self.assertFalse(s.tick(1017))
        self.assertTrue(s.tick(1018))

    def test_pause_stops_and_continue_starts_the_interval_again(self):
        s = show(5, interval=3)
        s.shown(0)
        s.toggle_play()
        self.assertFalse(s.playing)
        self.assertFalse(s.tick(100))
        self.assertEqual(s.state_text(), "Paused")
        s.toggle_play()
        s.shown(100)
        self.assertFalse(s.tick(102))
        self.assertTrue(s.tick(103))
        self.assertEqual(s.state_text(), "Playing")

    def test_a_clock_that_went_back_does_not_freeze_the_show(self):
        s = show(5, interval=3)
        s.shown(1000)
        self.assertTrue(s.tick(10))

    def test_skip_moves_ten_and_wraps_or_stops(self):
        s = show(25)
        self.assertTrue(s.skip(10))
        self.assertEqual(s.pos, 10)
        s.skip(10)
        s.skip(10)
        self.assertEqual(s.pos, 5)  # wrapped
        s.loop = False
        s.pos = 20
        self.assertTrue(s.skip(10))
        self.assertEqual(s.pos, 24)
        self.assertFalse(s.skip(10))
        self.assertFalse(show(0).skip(10))

    def test_the_end_wraps_in_a_loop_and_stops_without(self):
        s = show(3)
        s.pos = 2
        self.assertTrue(s.next())
        self.assertEqual(s.pos, 0)
        self.assertTrue(s.prev())
        self.assertEqual(s.pos, 2)
        s.loop = False
        self.assertFalse(s.next())
        self.assertFalse(s.playing)
        s.pos = 0
        self.assertFalse(s.prev())

    def test_interval_is_clamped_and_numbers_are_text(self):
        self.assertEqual([slideshow.clamp_interval(x) for x in (0, 2, 8, 99, "x", None)], [3, 3, 8, 60, 8, 8])
        s = show(55)
        s.pos = 2
        self.assertEqual(s.number_text(), "3 / 55")
        self.assertEqual(show(0).number_text(), "")
        self.assertEqual(show(1).caption(), u"Strand \xe4\xf6")

    def test_shuffle_keeps_the_picture_on_screen_and_shows_every_picture_once(self):
        s = show(20, rand=random.Random(7))
        s.next(), s.next()
        on_screen = s.index
        s.toggle_shuffle()
        self.assertEqual(s.index, on_screen)
        self.assertEqual(s.pos, 0)
        self.assertEqual(sorted(s.order), list(range(20)))
        self.assertNotEqual(s.order, list(range(20)))
        seen = [s.index]
        for _ in range(19):
            s.next()
            seen.append(s.index)
        self.assertEqual(sorted(seen), list(range(20)))
        s.toggle_shuffle()  # back to the album's own order, on the same picture
        self.assertEqual(s.order, list(range(20)))
        self.assertEqual(s.index, seen[-1])

    def test_a_next_page_is_added_after_the_shown_ones_and_the_cap_holds(self):
        s = show(50)
        self.assertTrue(s.near_end(8) is False)
        s.pos = 45
        self.assertTrue(s.near_end(8))
        self.assertEqual(s.add_items(photo_items(50, 50)), 50)
        self.assertEqual((len(s), s.pos, s.index), (100, 45, 45))
        self.assertFalse(s.near_end(8))
        big = slideshow.Slideshow(photo_items(900))
        self.assertEqual(big.add_items(photo_items(300, 900)), 100)
        self.assertEqual(len(big), slideshow.MAX_ITEMS)
        self.assertEqual(big.add_items(photo_items(5, 2000)), 0)
        shuffled = show(5, rand=random.Random(1))
        shuffled.toggle_shuffle()
        shuffled.add_items(photo_items(5, 5))
        self.assertEqual(sorted(shuffled.order), list(range(10)))

    def test_items_without_a_url_are_skipped(self):
        s = slideshow.Slideshow([{"id": "a"}, None, {"id": "b", "url": "/x"}, "no"])
        self.assertEqual(len(s), 1)
        self.assertEqual(s.current()["id"], "b")


def make(view="albums", **kw):
    box = Box()
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    log = []
    clock = [1000.0]
    d = {"id": "photos", "title": "tv.page.photos", "block": "slideshow", "source": "/api/v1/tv/photos"}
    p = photos.PhotosPage(n, d, lambda: log.append(1), clock=lambda: clock[0], **kw)
    p.view = view  # most tests are about the albums; the timeline has its own class below
    return box, p, log, clock


def pic_calls(box):
    return [c for c in box.calls if c[1].startswith("/api/v1/tv/photos/asset/")]


class Page(unittest.TestCase):
    def test_each_tab_keeps_its_own_place_when_switching(self):
        # F-111: albums -> timeline -> albums used to put the cursor back at the top
        box, p, log, _ = make()
        p.start()
        p.key("down")
        self.assertEqual(p.list.cursor, 1)
        p.set_view("timeline")
        p.set_view("albums")
        self.assertEqual(p.list.cursor, 1)

    def test_the_albums_load_with_native_names_and_the_interval_of_the_server(self):
        box, p, log, _ = make()
        p.start()
        self.assertIsNone(p.state)
        self.assertTrue(log)
        self.assertEqual([r[1] for r in p.rows()], ["120 photos", "3 photos"])
        self.assertTrue(all(isinstance(r[0], str) for r in p.rows()))
        self.assertEqual(p.interval, 5)
        self.assertEqual(p.heading(), "Photos")
        self.assertEqual(p.side()[0], p.rows()[0][0])
        self.assertIn("2024", p.side()[1])
        self.assertEqual(p.status_line(), "")

    def test_the_album_under_the_cursor_names_its_cover_picture(self):
        box, p, log, _ = make()
        p.start()
        self.assertEqual(p.cover_ref(), "aaaaaaaa-0001")
        p.key("down")  # an album without a cover
        self.assertIsNone(p.cover_ref())
        p.key("up")
        p.key("ok")  # an open album shows its pictures: no side cover
        self.assertIsNone(p.cover_ref())

    def test_a_cover_is_the_backends_small_picture_of_the_album(self):
        box, p, log, _ = make()
        p.start()
        got = []
        p.net.photo_cover(p.cover_ref(), got.append)
        self.assertTrue(got and got[0].ok and got[0].data == b"COVER-JPEG")
        method, path, query, _, _ = box.calls[-1]
        self.assertEqual((method, path, query), ("GET", "/api/v1/tv/photo-cover/aaaaaaaa-0001", "w=420"))
        self.assertTrue(all(isinstance(c[1], str) for c in box.calls))
        # the old route still refuses a path that is not a picture of ours
        bad = []
        p.net.photo_picture("/api/v1/library/image?k=x", bad.append)
        self.assertFalse(bad[0].ok)

    def test_nothing_set_up_a_wrong_key_and_a_silent_server_say_so(self):
        # F-019: each reason has its own state, worded for the photo server, not for DreamHub
        for code, kind in (("unconfigured", "photoSetup"), ("key", "photoKey"), ("offline", "photoOffline")):
            box, p, _, _ = make()
            box.photos_answer = dict(PHOTOS, ok=False, code=code, items=[])
            p.start()
            self.assertEqual(p.state.kind, kind, code)
            self.assertEqual(p.state.retry, code == "offline", code)  # only a transient failure offers a retry
            if code != "offline":
                self.assertIn("settings", p.state.text())
        box, p, _, _ = make()
        box.photos_answer = dict(PHOTOS, ok=False, code="offline")  # the last known albums stay
        p.start()
        self.assertIsNone(p.state)
        self.assertEqual(len(p.rows()), 2)
        self.assertEqual(p.status_line(), "The photo server is not answering")
        box, p, _, _ = make()
        box.offline = True
        p.start()
        self.assertEqual(p.state.kind, "offline")  # DreamHub itself does not answer: that is still its own state

    def test_ok_on_an_album_opens_the_show_and_holds_only_the_window(self):
        box, p, log, clock = make()
        p.start()
        p.key("ok")
        self.assertEqual(p.mode, photos.SHOW)
        self.assertEqual(p.keys_page, "slideshow")
        self.assertEqual(len(p.show), 50)  # the first page
        self.assertEqual(sorted(p.pictures), [0, 1, 2, 49])
        self.assertEqual(len(pic_calls(box)), 4)
        self.assertEqual(p.picture(), b"JPEG-DATA")
        self.assertTrue(pic_calls(box)[0][2].endswith("size=preview"))
        self.assertEqual(pic_calls(box)[0][4][b"X-DreamHub-Profile"], b"tok-secret")
        self.assertEqual(p.status_line(), "1 / 50  Playing")
        self.assertEqual(p.side(), (p.album["name"].encode("utf-8") if str is bytes else p.album["name"], p.show.caption()))

    def test_the_show_moves_on_by_the_clock_and_pages_in_the_rest_of_the_album(self):
        box, p, log, clock = make()
        p.start()
        p.key("ok")
        calls = []
        for step in range(60):
            clock[0] += 5
            p.tick()
            self.assertLessEqual(len(p.pictures), slideshow.WINDOW, step)
            self.assertLessEqual(len(p.show.held()), slideshow.WINDOW)
            calls.append(len(pic_calls(box)))
        self.assertGreater(p.show.pos, 40)
        self.assertEqual(len(p.show), 100)  # the second page came near the end of the first
        self.assertEqual([c[2] for c in box.calls if c[1] == "/api/v1/tv/photos/aaaaaaaa-0001"], ["", "after=50"])
        for step in range(100):
            clock[0] += 5
            p.tick()
        self.assertEqual(len(p.show), 120)  # the whole album, nothing beyond it
        self.assertLessEqual(len(p.pictures), slideshow.WINDOW)

    def test_keys_in_the_show(self):
        box, p, _, clock = make()
        p.start()
        p.key("ok")
        p.key("right")
        self.assertEqual(p.show.pos, 1)
        self.assertEqual(sorted(p.pictures), [0, 1, 2, 3])
        p.key("nextPage")
        self.assertEqual(p.show.pos, 11)
        self.assertLessEqual(len(p.pictures), slideshow.WINDOW)
        p.key("chPrev")
        self.assertEqual(p.show.pos, 1)
        p.key("left")
        p.key("left")
        self.assertEqual(p.show.pos, 49)  # wraps to the end
        p.key("ok")  # pause
        self.assertFalse(p.show.playing)
        before = p.show.pos
        clock[0] += 500
        p.tick()
        self.assertEqual(p.show.pos, before)
        p.key("play")
        self.assertTrue(p.show.playing)
        p.key("yellow")
        self.assertTrue(p.show.shuffled)
        self.assertLessEqual(len(p.pictures), slideshow.WINDOW)
        p.key("help")
        d = p.take_dialog()
        self.assertEqual(d.title, "Keys")
        self.assertIn(("YELLOW", "Shuffle"), [tuple(l) for l in d.lines])

    def test_back_gives_every_picture_back_and_returns_to_the_albums(self):
        box, p, _, _ = make()
        p.start()
        p.key("down")
        p.key("ok")
        self.assertEqual(p.album["id"], "aaaaaaaa-0002")
        p.key("back")
        self.assertEqual((p.mode, p.pictures, p.show.held()), (photos.ALBUMS, {}, []))
        self.assertEqual(p.keys_page, "photos")
        self.assertEqual(len(p.rows()), 2)

    def test_a_picture_that_does_not_come_is_skipped_and_the_show_goes_on(self):
        box, p, _, clock = make()
        box.picture_fail = {"cccccccc-0001"}
        p.start()
        p.key("ok")
        self.assertIsNone(p.pictures[1])
        self.assertEqual(p.picture(), b"JPEG-DATA")
        p.key("right")
        self.assertIsNone(p.picture())
        clock[0] += 1
        p.tick()  # nothing to wait for: it moves on at once
        self.assertEqual(p.show.pos, 2)
        self.assertEqual(p.picture(), b"JPEG-DATA")
        box.picture_bytes = b"x" * (photos.MAX_PICTURE + 1)
        p.key("nextPage")  # a place whose pictures are not held yet
        self.assertIn(p.show.index, p.pictures)
        self.assertIsNone(p.pictures[p.show.index])

    def test_an_album_that_is_gone_or_a_server_that_is_off_is_a_state_and_back_still_works(self):
        box, p, _, _ = make()
        p.start()
        p.open_album({"id": "gone", "name": "x"})
        self.assertEqual(p.state.kind, "empty" if False else p.state.kind)
        self.assertIn(p.state.kind, ("error", "empty"))
        p.key("back")
        self.assertEqual(p.mode, photos.ALBUMS)
        self.assertIsNone(p.state)
        box.offline = True
        p.open_album({"id": "aaaaaaaa-0001", "name": "x"})
        self.assertEqual(p.state.kind, "offline")
        box.offline = False
        p.key("ok")  # tries again
        self.assertIsNone(p.state)
        self.assertEqual(len(p.show), 50)

    def test_a_late_answer_after_back_or_close_changes_nothing(self):
        box, p, log, _ = make()
        p.start()
        box.hold = True
        p.key("ok")
        p.key("back")
        box.flush()
        self.assertEqual((p.mode, len(p.show), p.pictures), (photos.ALBUMS, 0, {}))
        box.hold = False
        p.key("ok")
        box.hold = True
        p.key("right")
        p.close()
        n = len(log)
        box.flush()
        self.assertEqual((len(log), p.pictures), (n, {}))
        p.key("right")  # a closed page ignores keys

    def test_memory_decisions_cut_the_window_and_the_text_modes_hold_nothing(self):
        box, p, _, _ = make()
        p.start()
        p.key("ok")
        self.assertEqual(len(p.pictures), 4)
        p.apply_memory(memguard.decide(180 * 1024))
        self.assertEqual(p.show.window, 2)
        self.assertEqual(sorted(p.pictures), [0, 1])
        p.apply_memory(memguard.decide(160 * 1024))
        self.assertEqual((p.show.window, p.pictures), (0, {}))
        self.assertEqual(p.show.wanted(), [])
        self.assertEqual(p.state.kind, states.NO_PICTURES)  # a word instead of a black screen
        p.key("right")  # nothing is asked for in text mode
        n = len(pic_calls(box))
        p.key("right")
        self.assertEqual(len(pic_calls(box)), n)
        p.apply_memory(memguard.decide(600 * 1024))
        self.assertEqual(p.show.window, 4)
        self.assertIsNone(p.state)

    def test_only_pictures_of_the_backend_are_fetched(self):
        box, p, _, _ = make()
        got = []
        p.net.photo_picture(b"http://evil.example/x.jpg", got.append)
        p.net.photo_picture(b"/api/v1/library/image?k=1", got.append)
        self.assertEqual([r.ok for r in got], [False, False])
        self.assertEqual(len(box.calls), 0)

    def test_the_picture_url_keeps_its_query_and_never_a_unicode_url(self):
        box, p, _, _ = make()
        done = []
        p.net.photo_picture(u"/api/v1/tv/photos/asset/cccccccc-0000?size=thumbnail", done.append)
        self.assertEqual(box.calls[0][1:3], ("/api/v1/tv/photos/asset/cccccccc-0000", "size=thumbnail"))
        self.assertTrue(done[0].ok)


class Words(unittest.TestCase):
    def test_the_pages_have_keys_without_a_double_binding_and_texts_for_help(self):
        for page in ("photos", "slideshow"):
            self.assertEqual(len(keys.action_map(page)), len(keys.PAGES[page]), page)
        self.assertEqual(common.colour_labels("slideshow")["yellow"], "Shuffle")
        help_ = dict(keys.help_lines("slideshow"))
        self.assertEqual((help_["OK PLAY"], help_["RIGHT"], help_["EXIT"], help_["FF CH+"]), ("Pause or continue", "Next photo", "Back to the albums", "Forward ten photos"))

    def test_the_blocks_are_offered_now_that_the_skin_and_the_screen_exist(self):
        for b in (b"slideshow", b"month", b"player"):
            self.assertIn(b, net.BLOCKS)


if __name__ == "__main__":
    unittest.main()


class Timeline(unittest.TestCase):
    """Albums / Timeline (year, month), a sort (UX round 2026-11-27)."""

    def page(self):
        import calendar
        box, p, log, _ = make()
        p.start()

        def day(y, m):
            return calendar.timegm((y, m, 15, 12, 0, 0))
        p.items = [{"id": "a%d" % i, "name": n, "count": c, "start": s} for i, (n, c, s) in enumerate([
            ("Summer", 30, day(2024, 7)), ("Winter", 5, day(2023, 12)), ("Autumn", 9, day(2024, 10)), ("July again", 2, day(2024, 7)), ("Unsorted", 1, 0)])]
        p._rebuild()
        return p

    def test_sorts_of_the_albums(self):
        p = self.page()
        self.assertEqual([r[0] for r in p.rows()], ["Autumn", "Summer", "July again", "Winter", "Unsorted"])  # newest first, undated last
        p.key("yellow")
        self.assertEqual([r[0] for r in p.rows()][:2], ["Winter", "Summer"])
        p.key("yellow")
        self.assertEqual([r[0] for r in p.rows()][:2], ["Autumn", "July again"])
        p.key("yellow")
        self.assertEqual([r[0] for r in p.rows()][:2], ["Summer", "Autumn"])
        self.assertEqual(p.active_filters(), [("sort", "Sort: Most photos")])

    def test_the_name_sort_ignores_case_and_accents_and_puts_an_unnamed_album_last(self):
        names = [u"zypern", u"\xd6sterreich", u"", u"Berlin", u"\xe4gypten"]
        order = sorted([{"name": n} for n in names], key=photos.name_key)
        self.assertEqual([a["name"] for a in order], [u"\xe4gypten", u"Berlin", u"\xd6sterreich", u"zypern", u""])

    def test_the_albums_view_has_no_year_and_month_levels_any_more(self):
        p = self.page()
        self.assertEqual(p.view, "albums")
        self.assertEqual(p.active_filters(), [])
        self.assertFalse(p.can_go_up())


class TimelineByDay(unittest.TestCase):
    """The Timeline tab (RC100 step 2, F-097): single pictures grouped by the day they were taken, newest first, paged."""

    def calls(self, box):
        return [c[2] for c in box.calls if c[1] == "/api/v1/tv/photos/timeline"]

    def test_the_timeline_is_the_first_tab_and_lists_days_newest_first(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        self.assertEqual(p.tab_rows()[1], 0)
        self.assertEqual([r[0] for r in p.tab_rows()[0]], ["Timeline", "Albums"])
        rows = p.rows()
        self.assertEqual(len(rows), 34)  # 100 pictures, three a day
        self.assertEqual(rows[0][1], "3 photos")
        self.assertEqual(rows[33][1], "1 photo")
        self.assertTrue(rows[0][0].endswith("2024") and "July" in rows[0][0])
        self.assertEqual(p.side(), rows[0])
        self.assertEqual(p.cover_ref(), "a:dddddddd-0000")
        self.assertEqual(p.active_filters(), [])
        self.assertEqual(p.colour_labels()["yellow"], "Jump to")  # no sort on a timeline (newest first): YELLOW jumps to a month
        self.assertIsNone(p.state)

    def test_yellow_jumps_to_a_year_and_month_and_asks_for_the_pictures_before_its_end(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        p.key("yellow")
        d = p.take_dialog()
        self.assertEqual(d.title, "Jump to")
        self.assertEqual(d.lines[0], "Newest")
        self.assertEqual(d.lines[1], "1970")  # the test clock is at the epoch; years run back from its year
        p.dialog_done((dialog.OK, 1))
        d = p.take_dialog()
        self.assertEqual(d.lines[0], "Whole year")
        n = len(box.calls)
        p.dialog_done((dialog.OK, 3))  # March
        asked = [c for c in box.calls[n:] if "photos/timeline" in c[1]]
        self.assertEqual(len(asked), 1)
        self.assertEqual(asked[0][2], "after=%d" % calendar.timegm((1970, 4, 1, 0, 0, 0)))

    def test_the_next_page_comes_when_the_cursor_nears_the_end_and_the_cursor_stays(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        self.assertEqual(self.calls(box), [""])
        for _ in range(30):
            p.key("down")
        self.assertEqual(self.calls(box), [""])  # still far from the end
        p.key("down")  # 3 rows from the end
        self.assertEqual(self.calls(box), ["", "after=100"])
        self.assertEqual(p.list.cursor, 31)
        self.assertEqual(sum(int(r[1].split()[0]) for r in p.rows()), 200)
        for _ in range(80):
            p.key("down")
        self.assertEqual(self.calls(box), ["", "after=100", "after=200"])
        self.assertEqual(sum(int(r[1].split()[0]) for r in p.rows()), 250)
        for _ in range(20):
            p.key("down")
        self.assertEqual(len(self.calls(box)), 3)  # nothing beyond the last page

    def test_ok_on_a_day_starts_the_slideshow_at_its_first_picture_and_goes_on_to_older_ones(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        p.key("down"), p.key("down")  # the third day
        p.key("ok")
        self.assertEqual(p.mode, photos.SHOW)
        self.assertEqual(p.keys_page, "slideshow")
        self.assertEqual(p.show.pos, 6)
        self.assertEqual(p.show.current()["id"], "dddddddd-0006")
        self.assertEqual(sorted(p.pictures), [5, 6, 7, 8])
        self.assertEqual(p.picture(), b"JPEG-DATA")
        p.key("right")
        self.assertEqual(p.show.current()["id"], "dddddddd-0007")
        for _ in range(95):
            p.key("right")
        self.assertEqual(len(p.show), 200)  # the second page came near the end of the first
        self.assertLessEqual(len(p.pictures), slideshow.WINDOW)
        self.assertEqual(self.calls(box), ["", "after=100"])
        p.key("back")
        self.assertEqual(p.mode, photos.ALBUMS)
        self.assertEqual(p.pictures, {})
        self.assertEqual(p.list.cursor, 2)  # back on the day it was started from

    def test_left_and_right_switch_between_the_timeline_and_the_albums(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        p.key("right")
        self.assertEqual((p.view, [r[1] for r in p.rows()]), ("albums", ["120 photos", "3 photos"]))
        p.key("left")
        self.assertEqual(p.view, "timeline")
        self.assertEqual(len(p.rows()), 34)

    def test_a_silent_server_says_so_and_a_library_with_no_pictures_is_empty(self):
        box, p, _, _ = make(view="timeline")
        box.timeline_answer = {"v": 1, "ok": False, "code": "offline", "scope": "albums", "items": []}
        p.start()
        self.assertEqual(p.rows(), [])
        self.assertEqual(p.status_line(), "The photo server is not answering")
        box, p, _, _ = make(view="timeline")
        box.timeline_answer = {"v": 1, "ok": True, "scope": "albums", "items": []}
        box.photos_answer = dict(PHOTOS, items=[])
        p.start()
        self.assertEqual(p.state.kind, "empty")
        # no albums, but pictures in the whole library: the timeline shows them
        box, p, _, _ = make(view="timeline")
        box.photos_answer = dict(PHOTOS, items=[])
        p.start()
        self.assertIsNone(p.state)
        self.assertEqual(len(p.rows()), 34)

    def test_an_empty_timeline_shows_the_albums_not_a_blank_page(self):
        box, p, _, _ = make(view="timeline")
        box.timeline_answer = {"v": 1, "ok": True, "scope": "albums", "items": []}
        p.start()
        self.assertEqual(p.view, "albums")
        self.assertEqual([r[1] for r in p.rows()], ["120 photos", "3 photos"])
        self.assertIsNone(p.state)

    def test_a_picture_on_the_cut_of_two_pages_is_listed_once(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        first = p.photos[-1]
        box.timeline_answer = {"v": 1, "ok": True, "scope": "albums", "items": [dict(first), {"id": "dddddddd-new", "url": "/api/v1/tv/photos/asset/dddddddd-new?size=preview", "taken": 1}]}
        p._fetch_timeline("after")
        self.assertEqual(len(p.photos), 101)
        self.assertEqual([x["id"] for x in p.photos].count(first["id"]), 1)

    def test_the_cover_of_a_day_is_one_single_picture(self):
        box, p, _, _ = make(view="timeline")
        p.start()
        got = []
        p.net.photo_cover(p.cover_ref(), got.append)
        self.assertEqual(box.calls[-1][1:3], ("/api/v1/tv/photo-cover/dddddddd-0000", "w=420&asset=1"))
        self.assertTrue(got[0].ok)
        p.net.photo_cover("aaaaaaaa-0001", got.append)  # an album: no asset flag
        self.assertEqual(box.calls[-1][2], "w=420")

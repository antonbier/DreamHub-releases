# -*- coding: utf-8 -*-
# T1: bytes and text on Python 2.7. gettext answers UTF-8 *bytes* there (a German catalogue has umlauts), a JSON answer is *unicode*, and the
# screens compose rows from both. `u"%s" % some_bytes` raises UnicodeDecodeError on the first umlaut, so a page that does it is empty or dead on
# a box set to German. The tests use the translator the box has (native str: bytes on 2, text on 3) and data with umlauts; on Python 3 they are
# plain checks, under dev/py2check.sh they are what the box does.
from __future__ import unicode_literals
import os
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import compat  # noqa: E402
import facts  # noqa: E402
import net  # noqa: E402
from blocks import apps as appsblock, start as startblock  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import boxes, music, tonight  # noqa: E402

UTC = time.gmtime
GERMAN = {
    "Next: %s": "Als Nächstes: %s", "%s on": "%s an", "On": "Ein", "Next recording: %s  %s": "Nächste Aufnahme: %s  %s",
    "Recording now: %s": "Aufnahme läuft: %s", "Room for %d h": "Platz für %d Std.", "No recording planned": "Keine Aufnahme geplant",
    "%d channels": "%d Kanäle", "planned: %s": "geplant: %s", "Planned on %s": "Geplant auf %s", "On now": "Läuft gerade", "REC": "AUFN",
    "Today": "Heute", "Tomorrow": "Morgen", "%d songs": "%d Lieder", "1 song": "1 Lied", "Sort": "Sortierung", "Artist": "Künstler",
    "Play from here": "Ab hier spielen", "Pause or continue": "Pause oder weiter", "Stop": "Stopp", "Previous song": "Voriges Lied",
    "Next song": "Nächstes Lied", "Back ten seconds": "Zehn Sekunden zurück", "Forward ten seconds": "Zehn Sekunden vor", "Off": "Aus",
    "Untitled album": "Album ohne Titel", "until %s": "bis %s",
}


def gettext_like(msgid):
    """What the box's `_()` gives: native str, UTF-8 bytes on Python 2."""
    return facts.native(GERMAN.get(msgid, msgid))


class Bytes(unittest.TestCase):
    def test_the_translator_of_this_test_is_what_gettext_is(self):
        self.assertIsInstance(gettext_like("Next: %s"), str)
        if bytes is str:
            self.assertEqual(gettext_like("Today"), "Heute")
            self.assertEqual(gettext_like("Next: %s"), b"Als N\xc3\xa4chstes: %s")  # bytes with an umlaut: the thing that must not meet text unprepared

    def test_the_apps_status_words(self):
        t = lambda st: appsblock.status_text(st, gettext_like, 1790000000, UTC)
        self.assertEqual(compat.text(t({"code": "next", "text": "Fußball ä", "at": 1790001300})), "Als Nächstes: 14:35  Fußball ä")
        self.assertEqual(compat.text(t({"code": "on", "text": "Küche"})), "Ein  Küche")
        self.assertEqual(compat.text(t({"code": "count", "text": "3 Lämpchen"})), "3 Lämpchen an")

    def test_the_start_tile_line(self):
        tile = lambda **kw: startblock.Tile(dict(kind="recording", **kw))
        line = lambda t: compat.text(t.line(gettext_like, 1790000000, UTC))
        self.assertEqual(line(tile(timer={"name": "Tatort äö", "begin": 1790001300}, freeBytes=65 * 3600 * 10 ** 7)).split("  |  ")[0], "14:35  Tatort äö")
        self.assertTrue(line(tile(timer={"name": "Tatort äö", "running": True}, freeBytes=10 ** 9)).startswith("Aufnahme läuft: Tatort äö"))
        self.assertTrue(line(tile(freeBytes=10 ** 9)).startswith("Keine Aufnahme geplant  |  Platz für"))

    def test_tonight_side_strip_and_grid_with_a_german_catalogue(self):
        b = Box()
        n = net.Net(get_page=b)
        n.set_token("tok-secret")
        p = tonight.TonightPage(n, {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"}, lambda: None,
                                clock=lambda: 1790000000.0, localtime=UTC)
        p.start()
        title, text = p.side(gettext_like)
        self.assertIn("Tatort äö", compat.text(title))
        self.assertIn("Das Erste ä", compat.text(text))
        self.assertIsInstance(title, str)
        self.assertIsInstance(text, str)
        stitle, strip = p.strip(gettext_like)
        self.assertIsInstance(strip, str)
        self.assertIn("Das Erste ä", compat.text(strip))
        cells = p.grid_cells(gettext_like)
        self.assertTrue(cells and all("ä" in compat.text(c[0]) or compat.text(c[0]) for c in cells))
        self.assertIn("Das Erste ä", compat.text(cells[0][1]))
        # a programme on two channels, one of them planned: the count and the planned channel in German
        d = dict(p.items[0])
        d["alts"] = [{"service": "Das Erste ä", "planned": True}, {"service": "ZDF ö", "planned": False}]
        self.assertEqual(compat.text(p._channels(d, gettext_like)), "2 Kanäle, geplant: Das Erste ä")

    def test_a_day_of_a_channel_in_the_boxes_page(self):
        b = Box()
        n = net.Net(get_page=b)
        n.set_token("tok-secret")
        p = boxes.BoxesPage(n, {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail"}, lambda: None, translate=gettext_like, clock=lambda: 1790000000.0, localtime=UTC)
        p.channel = {"name": "Kanal 1 ä", "ref": "1:0:1"}
        p.day = 0
        p.box = {"name": "Wohnzimmer ä"}
        p.mode = boxes.DAY
        self.assertEqual(compat.text(p.heading()), "Kanal 1 ä  -  Heute")
        e = p._entry(boxes.DAY, {"start": 1790001300, "end": 1790004900, "title": "Tatort äö", "desc": "Köln"})
        self.assertEqual(compat.text(e.title), "14:35  Tatort äö")
        self.assertIsInstance(e.title, str)
        e = p._entry(boxes.TIMERS, {"service": "Das Erste ä", "start": 1790001300, "end": 1790004900, "title": "Tatort äö", "desc": "Köln", "off": True})
        self.assertTrue(compat.text(e.subtitle).startswith("Das Erste ä  "))
        self.assertIn("Aus", compat.text(e.subtitle))
        self.assertIsInstance(e.subtitle, str)

    def test_music_rows_and_hints_with_a_german_catalogue(self):
        b = Box()
        n = net.Net(get_page=b)
        n.set_token("tok-secret")
        p = music.MusicPage(n, {"id": "music", "title": "tv.page.music", "block": "player", "source": "/api/v1/library/tv/music"}, lambda: None, translate=gettext_like)
        p.start()
        rows = p.rows()
        self.assertEqual(len(rows), 40)
        self.assertEqual(compat.text(rows[0][1]), "Künstler  1990  ·  4 Lieder")
        self.assertTrue(all(isinstance(r[0], str) and isinstance(r[1], str) for r in rows))
        hints = compat.text(p.hint_text(gettext_like))
        self.assertIn("Ab hier spielen", hints)
        self.assertIn("Nächstes Lied", hints)

    def test_the_screen_hands_the_pages_a_translator_that_answers_text(self):
        import importlib
        import test_tvscreen as stubs
        saved = stubs.install()
        try:
            sys.modules["dhpkg"]._ = gettext_like  # the plugin's `_`: bytes on Python 2
            tv = importlib.import_module("dhpkg.tvscreen")
            self.assertIsInstance(tv.tr("Next song"), type(""))
            self.assertEqual(tv.tr("Next song"), "Nächstes Lied")
            self.assertEqual(tv._s(tv.tr("Next song")), gettext_like("Next song"))  # and `str` again at the Label
        finally:
            stubs.restore(saved)


if __name__ == "__main__":
    unittest.main()

# -*- coding: utf-8 -*-
# U2: every page kind, the film / series screens and the extension screens drawn the way a box set to German draws them: the translator answers
# UTF-8 *bytes* on Python 2 and every text field the dummy backend returns holds an umlaut. A redraw that raises, or a Label that is not given
# a native `str`, fails the test (FakeLabel.setText asserts it). Under dev/py2check.sh this is the real 2.7; on Python 3 it is a plain check.
from __future__ import unicode_literals
import importlib
import json
import sys
import traceback
import os
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
import test_tvscreen as stubs  # noqa: E402
from dummy_backend import Box, meminfo  # noqa: E402
import facts  # noqa: E402
import hooks  # noqa: E402
import net  # noqa: E402
from dummy_backend import SWITCH  # noqa: E402
from pages import boxes, extension, home, music, recordings, switch  # noqa: E402

TEXT_KEYS = set(["t", "title", "name", "a", "service", "desc", "d", "text", "label", "series", "g", "e", "n", "rec", "now", "next", "summary", "lines"])
UML = " Köln"


def umlaut(d, key=None):
    """The same answer with an umlaut in every text field (not in ids, references, codes or the numbers)."""
    if isinstance(d, dict):
        out = {}
        for k, v in d.items():
            if k == "names" and isinstance(v, dict):
                out[k] = dict((a, b + UML) for a, b in v.items())
            else:
                out[k] = umlaut(v, k)
        return out
    if isinstance(d, list):
        return [umlaut(x, key) for x in d]
    if isinstance(d, type("")) and key in TEXT_KEYS and d and not d.startswith("tv.") and d[:1].isalpha() and not d[:1].isdigit() \
            and not (key == "n" and d[:1] == "S" and d[1:2].isdigit()):
        return d + UML
    return d


class UmlautBox(Box):
    """The dummy backend with umlauts in its text fields (a German library, German titles)."""

    def answer(self, method, path, query, body, headers):
        r = Box.answer(self, method, path, query, body, headers)
        if isinstance(r, bytes) and r[:1] in (b"{", b"["):
            return json.dumps(umlaut(json.loads(r.decode("utf-8")))).encode("utf-8")
        return r


def german(msgid):
    """What the box's `_()` gives for a German catalogue: native str (UTF-8 bytes on 2) and an umlaut in every entry."""
    return facts.native(msgid + " ä")


PAGES = [
    {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"},
    {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"},
    {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films", "series", "continue", "watchlist"]},
    {"id": "settings", "title": "tv.page.settings", "block": "settings", "source": "/api/v1/tv/settings"},
    {"id": "music", "title": "tv.page.music", "block": "player", "source": "/api/v1/library/tv/music"},
    {"id": "photos", "title": "tv.page.photos", "block": "slideshow", "source": "/api/v1/tv/photos"},
    {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"},
    {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/recordings",
     "tabs": ["recordings", "films"]},
    {"id": "folders", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["recordings", "films", "series"]},
    {"id": "apps", "title": "tv.page.apps", "block": "apps"},
    {"id": "ext-desk-plug", "title": "B\u00fcro", "titles": {"en": "B\u00fcro"}, "block": "switch", "source": "/api/v1/tv/ext/desk-plug",
     "app": {"status": {"code": "off"}, "start": True}},
    {"id": "ext-family-cal", "title": "B\u00fcro", "titles": {"en": "B\u00fcro"}, "block": "month", "source": "/api/v1/tv/ext/family-cal",
     "app": {"status": {"code": "none"}}},
]
KIND = {"home": "home", "tonight": "tonight", "mediathek": "mediathek", "settings": "settings", "music": "music", "photos": "photos", "boxes": "boxes",
        "recordings": "recordings", "folders": "folders", "apps": "apps", "ext-desk-plug": "switch", "ext-family-cal": "ext"}
LEAVE = ("exit", "back", "power", "menu")  # the keys that leave the screen


class German(unittest.TestCase):
    maxDiff = None

    def setUp(self):
        self.saved = stubs.install()
        sys.modules["dhpkg"]._ = german  # before the plugin modules bind it
        stubs.FakeScreen.instances = []
        stubs.FakeTimer.instances = []
        self.tv = importlib.import_module("dhpkg.tvscreen")
        self.tv.DECODE_GAP_MS = 0
        self.tv.START_DELAY_MS = 0
        self.tv.REDRAW_GAP = 0.0
        self.box = UmlautBox()
        self.net = self.tv.net.Net(get_page=self.box)
        self.net.set_token("tok-secret")
        from dhpkg.pages import menu
        menu.forget()
        self.session = stubs.FakeSession()
        self.tv.ensure_observer(self.session)
        stubs.FakeTimer.instances = []
        self.orig_guard = self.tv.memguard.Guard
        mem = [meminfo(600)]
        self.tv.memguard.Guard = lambda: self.orig_guard(lambda: mem[0], lambda: "VmRSS: 1000 kB\n")
        self.drawn = set()
        self.swallowed = []  # a callback enigma2 calls is guarded: the fault only goes to the journal (blocks.common.guarded), the page stays half drawn
        import traceback as tb_
        orig = tb_.print_exc
        tb_.print_exc = lambda *a, **k: self.swallowed.append(_where_tb())
        self.addCleanup(setattr, tb_, "print_exc", orig)
        self.tv.navigation.set_pages(PAGES)
        self.addCleanup(self.tv.navigation.set_pages, [])

    def tearDown(self):
        self.tv.memguard.Guard = self.orig_guard
        stubs.restore(self.saved)

    def run_keys(self, screen, label, failures, keys=None):
        """Every key of the screen once, the timers it started fired after each: whatever raises is recorded."""
        actions = screen["actions"].actions
        for name in sorted(actions, key=str):
            if name in LEAVE or not callable(actions[name]) or getattr(screen, "page", 1) is None or getattr(screen, "_closed", False):
                continue  # a screen that swapped itself away or closed has no page to press keys on
            try:
                if name.startswith("digit"):
                    continue
                actions[name]()
                self.box.flush()
                self.draw_dialogs(label, failures)
                if not getattr(screen, "_closed", False) and hasattr(screen, "_redraw"):
                    screen._redraw()
            except Exception:
                failures.append("%s key %s: %s" % (label, name, traceback.format_exc().strip().splitlines()[-1] + " @ " + _where()))

    def draw_dialogs(self, label, failures):
        """A plan, a question or a message a key opened is drawn as well (the screen itself is the fake session's `opened` list)."""
        for entry in self.session.opened:
            if entry[0] is self.tv.TVDialog and id(entry[1][0]) not in self.drawn:
                self.drawn.add(id(entry[1][0]))
                try:
                    dlg = self.tv.TVDialog(self.session, entry[1][0])
                    for f in dlg.onLayoutFinish:
                        f()
                except Exception:
                    failures.append("%s dialog %s: %s" % (label, entry[1][0].kind, _where_tb()))

    def test_every_page_kind_draws_with_a_german_translator_and_umlaut_data(self):
        failures = []
        for d in PAGES:
            kind = KIND[d["id"]]
            label = d["id"]
            try:
                s = self.tv.TVScreen(self.session, kind, self.net, d)
                for f in s.onLayoutFinish:
                    f()
                self.box.flush()
                s.refresh() if hasattr(s, "refresh") else None
            except Exception:
                failures.append("%s open: %s" % (label, _where_tb()))
                continue
            self.run_keys(s, label, failures)
            failures.extend("%s guarded: %s" % (label, w) for w in self.swallowed)
            del self.swallowed[:]
        self.assertEqual(failures, [])

    def test_the_film_and_series_screens(self):
        failures = []
        for key, cls in (("series:1", "TVSeries"), ("films:1", "TVDetail")):
            out = []
            self.net.title(key, out.append)
            self.box.flush()
            model = self.tv.detailblock.Detail(out[0].data)
            try:
                s = getattr(self.tv, cls)(self.session, model, self.net)
                for f in s.onLayoutFinish:
                    f()
                self.box.flush()
            except Exception:
                failures.append("%s open: %s" % (cls, _where_tb()))
                continue
            self.run_keys(s, cls, failures)
            failures.extend("%s guarded: %s" % (cls, w) for w in self.swallowed)
            del self.swallowed[:]
        self.assertEqual(failures, [])


def _t(x):
    return facts.text(x)


NOW = 1795435200
UTC = time.gmtime


def _net(box):
    n = net.Net(get_page=box)
    n.set_token("tok-secret")
    return n


class Findings(unittest.TestCase):
    """Round 6, T4a-03 to T4a-08: one reproduction each, with the translator and the data of the report. Under Python 2 each of these raised."""

    def test_t4a_03_the_start_page_with_a_series_card_a_named_source_and_a_posterless_card(self):
        box = Box()
        box.home_answer = {"v": 1, "names": {"K": "K\u00fcche"}, "off": ["K"], "parts": ["continue", "new"], "rows": [
            {"id": "continue", "items": [{"k": "series:1:s1e3", "t": "Serie", "n": "S1E3", "w": 1, "p": 40, "s": "K"}]},
            {"id": "new", "items": [{"k": "films:9", "t": "K\u00f6ln", "w": 0, "s": "K"}]}]}
        page = home.HomePage(_net(box), {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"}, {}, lambda: None, clock=lambda: float(NOW), localtime=UTC)
        page.start()
        lines = page.hero_lines(german)
        self.assertEqual(_t(lines[3]), "OK  Open season \u00e4")
        self.assertIn("K\u00fcche", _t(page.hero_sources(german)))
        cells = page.cells(german)
        self.assertTrue(any("K\u00f6ln" in _t(c[4]) for r in cells for c in [r]))

    def test_t4a_04_the_calendar_and_the_switch(self):
        box = Box()
        box.ext_answer = {"v": 1, "ok": True, "now": NOW, "events": [{"start": NOW, "end": NOW + 86400, "allDay": True, "title": "K\u00f6ln"}]}
        d = {"id": "ext-family-cal", "title": "B\u00fcro", "block": "month", "source": "/api/v1/tv/ext/family-cal"}
        p = extension.ExtensionPage(_net(box), d, lambda: None, clock=lambda: float(NOW), localtime=UTC, translate=german)
        p.start()
        self.assertIn("B\u00fcro", _t(p.heading(german)))
        side = p.side(german)
        self.assertIn("K\u00f6ln", _t(side[1]))
        self.assertIn("All day", _t(side[1]))
        self.assertIsInstance(side[1], str)
        sw = Box()
        sw_answer = dict(SWITCH, title="B\u00fcro", switches=[dict(SWITCH["switches"][0], label="K\u00fcche")])
        sw.ext_answer = sw_answer
        sp = switch.SwitchPage(_net(sw), {"id": "ext-desk-plug", "title": "B\u00fcro", "block": "switch", "source": "/api/v1/tv/ext/x"}, lambda: None, translate=german)
        sp.start()
        sp.key("right")  # a pending change: the line names the switch, the old and the new state
        v = sp.view(german)
        self.assertIn("K\u00fcche", _t(v["change"]))
        self.assertIn("B\u00fcro", _t(sp.heading(german)))

    def test_t4a_05_the_music_side_panel_joins_an_artist_with_the_track_count(self):
        box = Box()
        p = music.MusicPage(_net(box), {"id": "music", "title": "tv.page.music", "block": "player", "source": "/api/v1/library/tv/music"}, lambda: None, translate=german)
        p.start()
        title, text = p.side(german)
        self.assertIn("K\u00fcnstler", _t(text))
        self.assertIn("tracks", _t(text))
        self.assertIsInstance(text, str)

    def test_t4a_06_a_programme_and_a_recording_on_another_box(self):
        p = boxes.BoxesPage(_net(Box()), {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail"}, lambda: None, translate=german, clock=lambda: float(NOW), localtime=UTC)
        side = p._now_text({"now": {"t": "K\u00f6ln", "s": NOW, "e": NOW + 3600, "n": "K\u00fcche"}})
        self.assertIn("K\u00f6ln", _t(side))
        self.assertIn("K\u00fcche", _t(side))
        p.start()
        p.list.cursor = 0
        p.mode = boxes.BOXES
        e = p.list.current()
        e.data = dict(e.data, online=True, tuners=2, busy=1, rec=["K\u00f6ln"])
        title, text = p.side(german)
        self.assertIn("K\u00f6ln", _t(text))
        self.assertIsInstance(text, str)

    def test_t4a_07_the_repeat_of_a_broadcast_on_a_channel_with_an_umlaut(self):
        box = Box()
        box.hook_answer = {"v": 1, "kind": "broadcast", "title": "Tatort", "codes": ["repeat"], "box": True,
                           "repeats": [{"ref": "r", "service": "K\u00f6ln", "start": 1790001300, "end": 1790004900}]}
        got = []
        hooks.ask(_net(box), "1:0:1", 1790000000, "Tatort", lambda t, ls: got.append((t, ls)), translate=facts.texty(german), localtime=UTC)
        self.assertEqual(len(got), 1)
        self.assertIn("K\u00f6ln", _t(got[0][1][0]))
        self.assertTrue(all(isinstance(x, str) for x in got[0][1]))

    def test_t4a_08_the_legacy_recordings_page_with_a_group_an_episode_and_a_box(self):
        box = Box()
        recs = [{"k": "box-main:r2#/m/b.ts", "t": "Folge zwei", "ts": NOW - 86400, "w": 0, "e": "S01E01", "sz": 800000000, "g": "K\u00f6ln"},
                {"k": "box-main:r3#/m/c.ts", "t": "Folge drei", "ts": NOW - 2 * 86400, "w": 0, "e": "S01E02", "sz": 800000000, "g": "K\u00f6ln"}]
        orig = box.answer

        def answer(method, path, query, body, headers):
            if path == "/api/v1/library/tv/recordings":
                return json.dumps({"v": 1, "box": "K\u00fcche", "items": recs}).encode("utf-8")
            return orig(method, path, query, body, headers)
        box.answer = answer
        p = recordings.RecordingsPage(_net(box), {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/recordings"}, lambda: None,
                                      translate=german, clock=lambda: float(NOW), localtime=UTC)
        p.start()
        p.set_tab(1)
        self.assertIn("K\u00fcche", _t(p.heading(german)))
        self.assertTrue(any("K\u00f6ln" in _t(e.title) for e in p.list.entries))
        p.key("ok")  # into the group: the rows read `S01E01  Folge zwei`
        self.assertIn("K\u00f6ln", _t(p.heading(german)))
        self.assertTrue(p.list.entries)
        for e in p.list.entries:
            _t(e.title), _t(e.subtitle)


def _where_tb():
    return traceback.format_exc().strip().splitlines()[-1] + " @ " + _where()


def _where():
    tb = sys.exc_info()[2]
    last = None
    while tb is not None:
        last = tb
        tb = tb.tb_next
    return "%s:%d" % (last.tb_frame.f_code.co_filename.rsplit("/", 1)[-1], last.tb_lineno) if last else "?"


if __name__ == "__main__":
    unittest.main()

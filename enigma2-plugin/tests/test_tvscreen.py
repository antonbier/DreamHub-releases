# -*- coding: utf-8 -*-
# tvscreen.py with fake enigma2 modules: the screens open against the dummy
# backend, draw their models into the widgets, send keys to the page and give
# everything back on close. Only the glue is faked here; the logic has its own tests.
from __future__ import unicode_literals
import importlib
import io
import os
import sys
import time
import types
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import compat  # noqa: E402,F401  (types.SimpleNamespace on Python 2)
SRC = os.path.abspath(os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from dummy_backend import Box, SETTINGS, meminfo  # noqa: E402

FAKE_NAMES = ["Components", "Components.ActionMap", "Components.Label", "Components.Pixmap", "Components.Sources",
              "Components.Sources.List", "Screens", "Screens.Screen", "Tools", "Tools.LoadPixmap", "enigma", "skin", "dhpkg"]


class FakeScreen(object):
    instances = []

    def __init__(self, session):
        self.session = session
        self.widgets = {}
        self.onClose = []
        self.onLayoutFinish = []
        self.title = None
        FakeScreen.instances.append(self)

    def __setitem__(self, k, v):
        self.widgets[k] = v

    def __getitem__(self, k):
        return self.widgets[k]

    def setTitle(self, t):
        assert isinstance(t, str), "setTitle wants str"
        self.title = t

    def close(self, *a):
        for f in self.onClose:
            f()


class FakeLabel(object):
    def __init__(self, text=""):
        self.text = text

    def setText(self, t):
        assert isinstance(t, str), "setText wants str, got %r" % type(t)
        self.text = t

    shown = True

    def show(self):
        self.shown = True

    def hide(self):
        self.shown = False


class FakeList(object):
    def __init__(self, l=None, **kw):
        self.list = l or []
        self.index = 0

    def setList(self, l):
        self.list = l

    def setIndex(self, i):
        self.index = i


class FakePixmap(object):
    instance = None
    visible = True

    def hide(self):
        self.visible = False

    def show(self):
        self.visible = True


class FakeActionMap(object):
    def __init__(self, contexts, actions, prio=0):
        self.actions = actions


class FakeTimer(object):
    instances = []

    def __init__(self):
        self.stopped = False
        FakeTimer.instances.append(self)

        class T(object):
            def connect(s, fn):
                self.fn = fn
                return object()
        self.timeout = T()

    def start(self, ms, once=False):
        self.ms = ms

    def stop(self):
        self.stopped = True


class FakeEvents(list):
    pass


class FakeSession(object):
    def __init__(self):
        self.opened = []
        self.nav = types.SimpleNamespace(event=FakeEvents())

    def open(self, cls, *a, **kw):
        self.opened.append((cls, a))

    def openWithCallback(self, cb, cls, *a, **kw):
        self.opened.append((cls, a, cb))


def install():
    saved = dict((n, sys.modules.get(n)) for n in FAKE_NAMES)

    def mod(name, **attrs):
        m = compat.ModuleType(name)
        m.__dict__.update(attrs)
        sys.modules[name] = m
        return m
    mod("Components")
    mod("Components.ActionMap", ActionMap=FakeActionMap)
    mod("Components.Label", Label=FakeLabel)
    mod("Components.Pixmap", Pixmap=FakePixmap)
    mod("Components.Sources")
    mod("Components.Sources.List", List=FakeList)
    mod("Screens")
    mod("Screens.Screen", Screen=FakeScreen)
    mod("Tools")
    mod("Tools.LoadPixmap", LoadPixmap=lambda path, cached=False, size=None: ("pixmap", path))
    mod("enigma", eSize=lambda w, h: (w, h), ePoint=lambda x, y: (x, y), eTimer=FakeTimer,
        iPlayableService=types.SimpleNamespace(evStart=0, evEnd=1, evEOF=6, evUpdatedInfo=7))
    mod("skin", dom_skins=[])
    pkg = mod("dhpkg", _=lambda s: s, PluginVersion="test")
    pkg.__path__ = [SRC]
    return saved


def restore(saved):
    for n in list(sys.modules):
        if n.startswith("dhpkg"):
            del sys.modules[n]
    for n, m in saved.items():
        if m is None:
            sys.modules.pop(n, None)
        else:
            sys.modules[n] = m


class Screens(unittest.TestCase):
    def setUp(self):
        self.saved = install()
        FakeScreen.instances = []
        FakeTimer.instances = []
        self.tv = importlib.import_module("dhpkg.tvscreen")
        self.tv.DECODE_GAP_MS = 0  # decode at once
        self.tv.START_DELAY_MS = 0  # start at once
        self.tv.REDRAW_GAP = 0.0  # draw at once; the burst test below sets its own gap
        self.box = Box()
        self.net = self.tv.net.Net(get_page=self.box)
        real = self.tv.TVScreen.__init__

        def init(screen, session, kind="menu", net_obj=None, descriptor=None, *a, **kw):
            if descriptor and descriptor.get("id") == "mediathek" and descriptor.get("tabs"):
                self.box.pages_tabs = list(descriptor["tabs"])  # the server's row is the one the screen is built with (F2: a screen asks again when it opens)
            real(screen, session, kind, net_obj, descriptor, *a, **kw)
        self.tv.TVScreen.__init__ = init
        from dhpkg.pages import menu
        menu.forget()
        self.tv.net.Net.__init__  # the module under test
        self.mem = [meminfo(600)]
        self.session = FakeSession()
        self.tv.ensure_observer(self.session)  # its timer and connection come first, once
        self.observer_timers = len(FakeTimer.instances)
        FakeTimer.instances = []
        self.orig_guard = self.tv.memguard.Guard
        mem = self.mem
        self.tv.memguard.Guard = lambda: self.orig_guard(lambda: mem[0], lambda: "VmRSS: 1000 kB\n")


    def test_the_positions_and_sizes_the_code_hands_to_enigma2_follow_the_desktop(self):
        from dhpkg.blocks import scale
        try:
            self.assertEqual((self.tv.ePoint(100, 40), self.tv.eSize(760, 150)), ((100, 40), (760, 150)))  # the design grid: untouched
            scale.set_desktop(1920, 1080)
            self.assertEqual((self.tv.ePoint(100, 40), self.tv.eSize(760, 150)), ((75, 30), (570, 113)))
            scale.set_desktop(1280, 720)
            self.assertEqual(self.tv.eSize(2560, 1440), (1280, 720))
        finally:
            scale.set_desktop(None, None)

    def test_a_picture_for_a_list_cell_is_decoded_at_the_size_the_desktop_has(self):
        from dhpkg.blocks import scale
        seen = []
        self.tv.LoadPixmap = lambda path, cached=False, size=None: seen.append((cached, size)) or ("pm", size)
        try:
            self.assertEqual(self.tv._load_scaled("/x.jpg", None), ("pm", None))  # the design grid: as it always was
            scale.set_desktop(1920, 1080)
            self.assertEqual(self.tv._load_scaled("/x.jpg", scale.size(240, 360)), ("pm", (180, 270)))
            self.tv.LoadPixmap = lambda path, cached=False: ("old loader", path)  # a loader without a size: the picture as it is
            self.assertEqual(self.tv._load_scaled("/x.jpg", (180, 270)), ("old loader", "/x.jpg"))
        finally:
            scale.set_desktop(None, None)

    def test_a_song_that_cannot_seek_is_not_asked_to_and_the_page_hears_of_it(self):
        class Seeker(object):
            def __init__(self, flag):
                self.flag, self.to = flag, []

            def isCurrentlySeekable(self):
                return self.flag

            def seekTo(self, pts):
                self.to.append(pts)

        def session_for(sk):
            service = types.SimpleNamespace(seek=lambda: sk, pause=lambda: None)
            return types.SimpleNamespace(nav=types.SimpleNamespace(getCurrentService=lambda: service))
        good, bad = Seeker(1), Seeker(0)
        self.assertTrue(self.tv._run_transport(session_for(good), [("seek", 30000)]))
        self.assertEqual(good.to, [30000 * 90])
        self.assertFalse(self.tv._run_transport(session_for(bad), [("seek", 30000)]))
        self.assertEqual(bad.to, [])
    def tearDown(self):
        self.tv.memguard.Guard = self.orig_guard
        restore(self.saved)

    def open(self, kind, descriptor=None):
        s = self.tv.TVScreen(self.session, kind, self.net, descriptor)
        for f in s.onLayoutFinish:
            f()
        return s

    def swapped(self):
        """The sign-in screen has closed and, a moment later, opens the first page in its place."""
        later = [t for t in FakeTimer.instances if t.ms == 40]
        self.assertTrue(later)
        later[-1].fn()
        return self.session.opened[-1]

    def test_the_menu_signs_in_and_opens_the_first_page_by_itself(self):
        s = self.open("menu")
        self.assertEqual(s.title, "DreamHub")
        self.assertEqual(s["state_title"].text, "")
        cls, args = self.swapped()[:2]
        self.assertIs(cls, self.tv.TVScreen)
        self.assertEqual(args[0], "mediathek")

    def test_the_skin_has_the_fallback_when_the_fake_skin_has_no_layouts(self):
        s = self.open("menu")
        self.assertNotIn("fb_title", s.skin)  # the menu bar has the title's place; a screen without it (a dialog) draws the title itself
        self.assertIn('name="logo"', s.skin)
        self.assertNotIn("<layout", s.skin)

    def test_the_recordings_page_loads_the_cover_file_of_the_row_after_the_cursor_rested(self):
        # S1 of the metadata plan: one picture at a time, fetched only after COVER_DWELL_MS, from the image route
        d = {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/recordings"}
        self.net.set_token("tok-secret")
        s = self.open("recordings", d)
        titles = [e.data.get("group") for e in s.page.list.entries]
        s.page.list.cursor = 0  # a recording without a cover file
        s.page.list.rev += 1
        s._redraw()
        self.assertIsNone(s._cover_ref)
        FakeTimer.instances[:] = [t for t in FakeTimer.instances if getattr(t, "ms", None) != self.tv.COVER_DWELL_MS]
        s.page.list.cursor = titles.index("Eine Serie")  # its newest recording has one
        s.page.list.rev += 1
        s._redraw()
        want = "/api/v1/library/image?rc=%2Fm%2Fb.ts&w=240&fit=cover"
        self.assertEqual(s._cover_ref, want)
        dwell = [t for t in FakeTimer.instances if getattr(t, "ms", None) == self.tv.COVER_DWELL_MS]
        self.assertEqual(len(dwell), 1, "the picture is not fetched before the cursor rested")
        s.page.list.cursor = 0  # the cursor moves on: the picture is not wanted any more
        s.page.list.rev += 1
        s._redraw()
        self.assertIsNone(s._cover_ref)
        self.assertTrue(dwell[0].stopped)

    # --- A4: no old cover or title under an error ---
    def cover_screen(self):
        """The recordings page with the cursor on a title that has a cover; every fetch of a picture is kept, none is answered."""
        d = {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/recordings"}
        self.net.set_token("tok-secret")
        s = self.open("recordings", d)
        titles = [e.data.get("group") for e in s.page.list.entries]
        s.page.list.cursor = titles.index("Eine Serie")
        s.page.list.rev += 1
        s._redraw()
        self.fetches = []
        self.set_pixmaps = []
        self.addCleanup(setattr, self.tv, "make_fetch_image", self.tv.make_fetch_image)
        self.tv.make_fetch_image = lambda net: (lambda i, url, cb: self.fetches.append(cb))
        s["cover"].instance = types.SimpleNamespace(setPixmap=self.set_pixmaps.append)
        return s

    def dwell_timers(self):
        return [t for t in FakeTimer.instances if getattr(t, "ms", None) == self.tv.COVER_DWELL_MS]

    def to_state(self, s):
        s.page.state = self.tv.states.box_offline()
        s._redraw()

    def test_a_state_stops_the_cover_dwell_and_hides_the_cover(self):
        s = self.cover_screen()
        pending = self.dwell_timers()[-1]
        self.assertFalse(pending.stopped)
        s["cover"].show()
        self.to_state(s)
        self.assertTrue(pending.stopped)
        self.assertFalse(s["cover"].visible)
        self.assertIsNone(s._cover_ref)

    def test_a_cover_that_arrives_late_is_not_drawn_under_a_state(self):
        s = self.cover_screen()
        self.dwell_timers()[-1].fn()  # the cursor rested: the fetch is on its way
        self.assertEqual(len(self.fetches), 1)
        self.to_state(s)
        self.fetches[0](object())
        self.assertEqual(self.set_pixmaps, [])
        self.assertFalse(s["cover"].visible)

    def test_after_a_state_the_same_row_loads_its_cover_again_and_the_old_callback_stays_dead(self):
        s = self.cover_screen()
        self.dwell_timers()[-1].fn()
        old = self.fetches[0]
        self.to_state(s)
        s.page.state = None
        s._redraw()  # the same row is selected again
        fresh = self.dwell_timers()[-1]
        self.assertFalse(fresh.stopped)
        old(object())  # the answer of the request from before the state
        self.assertEqual(self.set_pixmaps, [])
        fresh.fn()
        self.assertEqual(len(self.fetches), 2)
        pm = object()
        self.fetches[1](pm)
        self.assertEqual(self.set_pixmaps, [pm])
        self.assertTrue(s["cover"].visible)

    def test_every_kind_of_state_and_a_close_leave_no_late_cover(self):
        for make in (self.tv.states.empty, self.tv.states.box_offline, lambda: self.tv.states.no_hits(u"x")):
            s = self.cover_screen()
            self.dwell_timers()[-1].fn()
            s.page.state = make()
            s._redraw()
            self.fetches[-1](object())
            self.assertEqual(self.set_pixmaps, [], make)
            self.assertFalse(s["cover"].visible)
        s = self.cover_screen()
        self.dwell_timers()[-1].fn()
        s.close()
        self.fetches[-1](object())
        self.assertEqual(self.set_pixmaps, [])

    def test_a_state_clears_the_side_title_and_text(self):
        s = self.cover_screen()
        self.assertNotEqual(s["side_title"].text, "")
        self.to_state(s)
        self.assertEqual(s["side_title"].text, "")
        self.assertEqual(s["side_text"].text, "")

    # --- A5r (A4): the cover is invalidated at once, not at the next drawing ---
    def test_a_held_callback_does_not_survive_a_tab_round_trip(self):
        s = self.cover_screen()
        self.dwell_timers()[-1].fn()
        old = self.fetches[0]
        s.page.key("left")  # the other tab, then back to the same row: the reference matches again
        s.page.key("right")
        self.assertEqual(s._cover_ref, "/api/v1/library/image?rc=%2Fm%2Fb.ts&w=240&fit=cover")
        old(object())
        self.assertEqual(self.set_pixmaps, [])
        self.assertFalse(s["cover"].visible)
        self.dwell_timers()[-1].fn()  # the new dwell loads it once
        pm = object()
        self.fetches[-1](pm)
        self.assertEqual(self.set_pixmaps, [pm])

    def into_the_group(self):
        s = self.cover_screen()
        s.page.key("ok")  # into Eine Serie: the first episode (b.ts) has the cover file
        self.assertIsNotNone(s.page.group)
        self.assertEqual(s._cover_ref, "/api/v1/library/image?rc=%2Fm%2Fb.ts&w=240&fit=cover")
        return s

    def hold_the_redraw(self, s):
        """The next drawing waits (REDRAW_GAP 0.15 in the box): the window between a page's change and its painting."""
        self.tv.REDRAW_GAP = 60.0
        s._last_draw = time.time()

    def test_a_failure_before_the_deferred_redraw_kills_the_callback_and_the_side_text(self):
        s = self.into_the_group()
        self.dwell_timers()[-1].fn()
        old = self.fetches[-1]
        self.assertIn("Folge zwei", s["side_title"].text)
        self.hold_the_redraw(s)
        s.page.state = self.tv.states.box_offline()  # the playback failed on b.ts
        s.page._changed()
        self.assertIsNotNone(s._pending)  # nothing is painted yet
        old(object())
        self.assertEqual(self.set_pixmaps, [])
        self.assertFalse(s["cover"].visible)
        self.tv.REDRAW_GAP = 0.0
        s._redraw_later()
        self.assertEqual(s["side_title"].text, "")
        self.assertEqual(self.set_pixmaps, [])

    def test_recovery_inside_the_deferred_window_loads_the_cover_again_and_the_old_dwell_stays_dead(self):
        s = self.into_the_group()
        old_dwell = self.dwell_timers()[-1]
        self.hold_the_redraw(s)
        s.page.state = self.tv.states.box_offline()
        s.page._changed()
        s.page.state = None  # recovered before anything was painted
        s.page._changed()
        self.tv.REDRAW_GAP = 0.0
        s._redraw_later()
        fresh = self.dwell_timers()[-1]
        self.assertIsNot(fresh, old_dwell)
        self.assertFalse(fresh.stopped)
        n = len(self.fetches)
        old_dwell.fn()  # the dwell timer of before the failure fires late
        self.assertEqual(len(self.fetches), n)
        fresh.fn()
        self.assertEqual(len(self.fetches), n + 1)
        pm = object()
        self.fetches[-1](pm)
        self.assertEqual(self.set_pixmaps, [pm])

    def test_a_dwell_of_a_row_that_was_left_loads_nothing(self):
        s = self.cover_screen()
        old_dwell = self.dwell_timers()[-1]
        s.page.key("left")
        s.page.key("right")
        n = len(self.fetches)
        old_dwell.fn()
        self.assertEqual(len(self.fetches), n)

    # --- F1 (R1-01, R3-B4): a painted cover does not stay on a row without artwork ---
    def painted_cover(self):
        """Into the group, the dwell fired and the picture of Folge zwei painted."""
        s = self.into_the_group()
        self.dwell_timers()[-1].fn()
        pm = object()
        self.fetches[-1](pm)
        self.assertTrue(s["cover"].visible)
        self.assertIn("Folge zwei", s["side_title"].text)
        return s

    def test_a_painted_cover_is_hidden_on_the_next_row_without_artwork_and_comes_back(self):
        s = self.painted_cover()
        s.page.key("down")  # Folge eins has no cover file
        self.assertIsNone(s.page.cover_ref())
        self.assertFalse(s["cover"].visible)
        self.assertIsNone(s._cover_ref)
        n = len(self.fetches)
        s.page.key("up")  # back on the row with the cover: loaded again after the dwell, not shown before
        self.assertFalse(s["cover"].visible)
        self.dwell_timers()[-1].fn()
        self.assertEqual(len(self.fetches), n + 1)
        self.fetches[-1](object())
        self.assertTrue(s["cover"].visible)

    def test_a_painted_cover_is_hidden_at_once_when_the_row_changes_with_the_redraw_held(self):
        s = self.painted_cover()
        self.hold_the_redraw(s)
        s.page.key("down")
        self.assertIsNotNone(s._pending)  # the list is not painted yet
        self.assertFalse(s["cover"].visible)

    def test_a_late_answer_for_a_row_that_was_left_paints_nothing_after_a_painted_cover(self):
        s = self.painted_cover()
        s.page.key("down")
        n = len(self.set_pixmaps)
        s.page.key("up")
        self.dwell_timers()[-1].fn()
        stale = self.fetches[-1]
        s.page.key("down")
        stale(object())
        self.assertEqual(len(self.set_pixmaps), n)
        self.assertFalse(s["cover"].visible)

    def test_closing_during_the_dwell_and_during_the_fetch_leaves_no_picture(self):
        s = self.into_the_group()
        dwell = self.dwell_timers()[-1]
        s.close()
        self.assertTrue(dwell.stopped)
        s = self.into_the_group()
        self.dwell_timers()[-1].fn()
        s.close()
        self.fetches[-1](object())
        self.assertEqual(self.set_pixmaps, [])

    # --- F1 (R1-02): a state clears the cover and the side labels synchronously ---
    def test_a_real_playback_failure_clears_cover_and_side_labels_before_the_deferred_redraw(self):
        s = self.painted_cover()
        self.hold_the_redraw(s)
        self.box.play_fail.add("box-main:r2#/m/b.ts")
        s.page.key("ok")
        self.assertIsNotNone(s.page.state)
        self.assertIsNotNone(s._pending)
        self.assertFalse(s["cover"].visible)
        self.assertEqual(s["side_title"].text, "")
        self.assertEqual(s["side_text"].text, "")

    def test_every_state_including_loading_clears_cover_and_side_labels_at_once(self):
        makers = (self.tv.states.empty, self.tv.states.box_offline, lambda: self.tv.states.no_hits(u"x"), lambda: self.tv.states.State(self.tv.states.LOADING))
        for make in makers:
            self.tv.REDRAW_GAP = 0.0
            s = self.painted_cover()
            self.hold_the_redraw(s)
            s.page.state = make()
            s.page._changed()
            self.assertFalse(s["cover"].visible, make)
            self.assertEqual(s["side_title"].text, "", make)

    def test_a_state_on_a_row_without_a_reference_still_clears_the_side_labels(self):
        s = self.painted_cover()
        s.page.key("down")  # Folge eins: no reference, but its title stands at the side
        self.assertNotEqual(s["side_title"].text, "")
        self.hold_the_redraw(s)
        s.page.state = self.tv.states.box_offline()
        s.page._changed()
        self.assertEqual(s["side_title"].text, "")

    def header_screen(self):
        navigation = self.tv.navigation  # the screen's own copy of the module (the tests load it as a package)
        navigation.set_pages([{"id": "mediathek", "title": "tv.page.mediathek", "block": "grid"}, {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"}])
        self.addCleanup(navigation.set_pages, [])
        self.net.set_token("tok-secret")
        return self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})

    def test_up_reaches_the_header_row_and_ok_opens_the_page(self):
        s = self.header_screen()
        s["actions"].actions["up"]()
        self.assertTrue(s.nav_focus)
        s["actions"].actions["right"]()
        self.assertEqual(s.nav_cursor, 1)
        s["actions"].actions["right"]()  # stops at the last page
        self.assertEqual(s.nav_cursor, 1)
        s["actions"].actions["ok"]()
        self.assertEqual(self.swapped()[1][0], "boxes")

    def test_up_reaches_the_header_row_from_the_first_entry_of_every_page_of_the_row(self):
        # E1: one rule in the screen base (`_can_focus_nav`); this walks every kind of page.
        navigation = self.tv.navigation
        rows = [("home", "tiles", "/api/v1/tv/home"), ("mediathek", "grid", "/api/v1/library/tv/rows/{id}"), ("boxes", "listdetail", "/api/v1/tv/boxes"),
                ("apps", "apps", "/api/v1/tv/pages"), ("ext-ics", "month", "/api/v1/ext/ics/month"), ("ext-plug", "switch", "/api/v1/tv/ext/plug"),
                ("settings", "settings", "/api/v1/tv/settings")]  # Music and Photos are no part of the bar: they open from the Start page
        descs = [{"id": i, "title": "tv.page." + i, "block": b, "source": src} for i, b, src in rows]
        navigation.set_pages(descs)
        self.addCleanup(navigation.set_pages, [])
        self.box.pages_answer = {"v": 1, "update": False, "pages": descs}  # the Apps page asks again when it opens
        self.net.set_token("tok-secret")
        for d in descs:
            kind = self.tv.pagetable.kind_of(d)
            self.assertIsNotNone(kind, d["id"])
            s = self.open(kind, d)
            p = s.page
            # the first entry (what the page says when it is on its first row)
            p.state, p.menu, p.dialog = None, None, None
            if kind == "ext":
                p.month.cursor = p.month.cursor.replace(day=3)  # the first week of the month
            elif kind == "mediathek":
                p.on_tabs = True
            self.assertTrue(s._can_focus_nav(), d["id"] + " first entry")
            s["actions"].actions["up"]()
            self.assertTrue(s.nav_focus, d["id"] + " UP lands in the header row")
            s.nav_focus = False
            # an empty or offline page has nothing to move in: UP still lands there
            p.state = self.tv.states.empty()
            self.assertTrue(s._can_focus_nav(), d["id"] + " empty")
            p.state = None
            # an open dialog or context menu keeps the key
            p.dialog = object()
            self.assertFalse(s._can_focus_nav(), d["id"] + " dialog")
            p.dialog = None
        # pages that are not in the row (the menu, the evening page, one film or series) have no header row to reach
        for kind, d in (("menu", None), ("tonight", {"id": "tonight", "source": "/api/v1/tv/tonight"})):
            s = self.open(kind, d)
            self.assertFalse(s._can_focus_nav(), kind)

    def test_blue_is_more_on_every_page(self):
        self.net.set_token("tok-secret")
        pages = [("home", "tiles", "/api/v1/tv/home"), ("music", "player", "/api/v1/library/tv/music"), ("photos", "slideshow", "/api/v1/tv/photos"),
                 ("ext-ics", "month", "/api/v1/ext/ics/month"), ("settings", "settings", "/api/v1/tv/settings")]
        for i, b, src in pages:
            d = {"id": i, "title": "tv.page." + i, "block": b, "source": src}
            s = self.open(self.tv.pagetable.kind_of(d), d)
            s.page.state = None  # a page that shows a state keeps the key for its retry
            before = len(self.session.opened)
            s["actions"].actions["blue"]()
            self.assertEqual(len(self.session.opened), before + 1, i)  # the page menu (the keys, the settings)
            self.assertIs(self.session.opened[-1][0], self.tv.TVDialog)

    LIBRARY = {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/api/v1/library/tv/rows/{id}",
               "tabs": ["recordings", "films", "series", "continue", "watchlist"]}

    def library_env(self):
        navigation = self.tv.navigation
        navigation.set_pages([self.LIBRARY, {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"}])
        navigation.LIBRARY["tab"] = None
        self.addCleanup(navigation.set_pages, [])
        self.addCleanup(navigation.LIBRARY.update, {"tab": None})
        self.net.set_token("tok-secret")

    def test_the_library_opens_aufnahmen_on_a_fresh_entry_from_the_bar_and_the_grid_after_a_swap(self):
        self.library_env()
        s = self.open("boxes", {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"})
        s._swap(self.LIBRARY)
        self.assertEqual(self.swapped()[1][0], "folders")
        # a second ordinary visit starts on Aufnahmen again, whatever the last visit left on the grid (F1, R3-B2): nothing is reset by hand
        g = self.open("mediathek", dict(self.LIBRARY, start_tab="series"))
        self.assertEqual(g.page.tab_id, "series")
        s = self.open("boxes", {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"})
        s._swap(self.LIBRARY)
        self.assertEqual(self.swapped()[1][0], "folders")

    def test_a_search_opens_the_grid_and_not_aufnahmen(self):
        self.library_env()
        s = self.open("home", {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"})
        s._open_page(self.LIBRARY, search=True)
        self.assertEqual(self.session.opened[-1][1][0], "mediathek")

    def test_the_folders_screen_draws_the_library_tabs_and_swaps_to_the_grid_with_the_focus_on_the_tabs(self):
        self.library_env()
        s = self.open("folders", self.LIBRARY)
        self.assertEqual(s.page.desc["source"], "/api/v1/library/tv/folders")
        self.assertEqual(s.page.tab_rows()[1], 0)
        s["actions"].actions["up"]()  # a state or the first row: the tab row first (the header row after it)
        self.assertTrue(s.page.on_tabs)
        self.assertFalse(s.nav_focus)
        s["actions"].actions["right"]()
        s["actions"].actions["ok"]()  # no OK replay
        cls, args = self.swapped()[:2]
        self.assertEqual(args[0], "mediathek")
        d = args[2]
        self.assertEqual((d["id"], d["start_tab"], d["focus_tabs"], d["source"]), ("mediathek", "films", True, "/api/v1/library/tv/rows/{id}"))
        self.assertEqual(len([o for o in self.session.opened if o[0] is self.tv.TVScreen]), 1)

    # --- F1 (R3-B2): one Library visit keeps its folder over the swaps; a second visit starts fresh ---
    def test_a_tab_hidden_in_the_web_is_followed_when_a_screen_opens(self):  # F2 of the rc1 box walk
        self.library_env()
        stale = dict(self.LIBRARY, tabs=["films", "series", "recordings", "continue", "watchlist"])
        s = self.tv.TVScreen(self.session, "mediathek", self.net, stale)
        self.box.pages_tabs = ["films", "recordings", "continue", "watchlist"]  # Serien was hidden in the web after the plugin read its pages
        for f in s.onLayoutFinish:
            f()
        self.assertEqual(s.page.tabs, ["films", "recordings", "continue", "watchlist"])
        self.assertEqual(self.tv.navigation.page("mediathek")["tabs"], ["films", "recordings", "continue", "watchlist"])
        self.keyname(s, "up")()
        self.keyname(s, "right")()
        self.assertEqual(self.swapped()[1][2]["tabs"], ["films", "recordings", "continue", "watchlist"])  # the swap carries the row as it is now
        again = self.tv.TVScreen(self.session, "mediathek", self.net, self.tv.navigation.page("mediathek"))
        self.box.pages_tabs = ["films", "series", "recordings", "continue", "watchlist"]  # shown again
        for f in again.onLayoutFinish:
            f()
        self.assertEqual(again.page.tabs, ["films", "series", "recordings", "continue", "watchlist"])

    def laid_out(self, kind, descriptor, **kw):
        s = self.tv.TVScreen(self.session, kind, self.net, descriptor, **kw)
        for f in s.onLayoutFinish:
            f()
        return s

    def test_the_discover_page_keeps_its_own_row(self):  # Q2 Codex: the refresh replaced Discover by Films
        self.library_env()
        self.box.discover_tab = True
        s = self.laid_out("mediathek", dict(self.tv.navigation.DISCOVER, tabs=["discover"]))
        self.box.pages_tabs = ["films", "series", "recordings", "continue", "watchlist"]
        s2 = self.laid_out("mediathek", dict(self.tv.navigation.DISCOVER))
        self.assertEqual(s2.page.tabs, ["discover"])
        self.assertEqual(s.page.tabs, ["discover"])

    def test_a_tab_a_tile_puts_back_stays_for_that_visit(self):  # Q2 Codex: the refresh took it out again (D5)
        self.library_env()
        from dhpkg.blocks import start as startblock
        shown = dict(self.LIBRARY)  # the row the plugin cached still has Serien; the server hid it after that
        tile = startblock.Tile({"id": "mediathek:series", "kind": "target", "page": "mediathek", "title": "tv.tab.series", "target": {"page": "mediathek", "tab": "series"}})
        d = tile.descriptor({"mediathek": shown})
        s = self.tv.TVScreen(self.session, "mediathek", self.net, d)
        self.box.pages_tabs = ["films", "recordings", "continue", "watchlist"]
        for f in s.onLayoutFinish:
            f()
        self.assertEqual(s.page.tabs, ["films", "series", "recordings", "continue", "watchlist"])
        self.assertEqual(s.page.tab_id, "series")

    def test_aufnahmen_hidden_under_the_folder_screen_swaps_at_once(self):  # Q2 Codex: it waited for a key
        self.library_env()
        self.folder_library()
        s = self.tv.TVScreen(self.session, "folders", self.net, self.LIBRARY)
        self.box.pages_tabs = ["films", "series", "continue", "watchlist"]
        for f in s.onLayoutFinish:
            f()
        self.assertTrue(s._leaving)
        self.assertEqual(self.swapped()[1][0], "mediathek")

    def test_only_aufnahmen_left_under_the_grid_swaps_at_once_and_draws_without_error(self):
        self.library_env()
        self.folder_library()
        s = self.tv.TVScreen(self.session, "mediathek", self.net, dict(self.LIBRARY, start_tab="series"))
        self.box.pages_tabs = ["recordings"]
        for f in s.onLayoutFinish:
            f()
        self.assertTrue(s._leaving)
        s.refresh()
        self.assertEqual(self.swapped()[1][0], "folders")

    def folder_library(self):
        from test_folders import FolderBox
        self.library_env()
        self.fbox = self.box = FolderBox(locations=1)
        self.net = self.tv.net.Net(get_page=self.fbox)
        self.net.set_token("tok-secret")

    def build(self, args):
        """The screen a swap opens, drawn and started the way the box does it."""
        s = self.tv.TVScreen(self.session, *args)
        for f in s.onLayoutFinish:
            f()
        return s

    # --- R2 (L-01, L-02): the Aufnahmen pane's one picture ---
    IMG = "/api/v1/library/image?"

    def pane_screen(self, rows):
        """The folders screen with these rows; every fetch of a picture is kept (cb), none is answered; setPixmap is recorded."""
        self.folder_library()
        s = self.open("folders", self.LIBRARY)
        s.page.pages = [{"after": "", "next": None, "rows": rows}]
        s.page._rebuild(keep=False)
        s.page.list.cursor = 0
        s.page.list.rev += 1
        s._redraw()
        self.fetches, self.set_pixmaps = [], []
        self.addCleanup(setattr, self.tv, "make_fetch_image", self.tv.make_fetch_image)
        self.tv.make_fetch_image = lambda net: (lambda i, url, cb: self.fetches.append((url, cb)))
        s["cover"].instance = types.SimpleNamespace(setPixmap=self.set_pixmaps.append)
        return s

    def rec_row(self, n, **kw):
        d = {"k": "main:~#/m/r%03d.ts" % n, "t": "Sendung %03d" % n, "ts": 1790000000 - n, "w": 0, "kind": "rec", "a": ["play", "seen"]}
        d.update(kw)
        return d

    def test_a_broken_own_cover_falls_to_the_poster_and_then_to_the_placeholder(self):
        s = self.pane_screen([self.rec_row(1, i=self.IMG + "rc=%2Fm%2Fr001.ts", po=self.IMG + "k=main%3A7")])
        self.dwell_timers()[-1].fn()
        self.assertEqual(len(self.fetches), 1)
        self.assertIn(b"rc=", self.fetches[0][0])
        self.fetches[0][1](None)  # the own cover did not come
        self.assertEqual(len(self.fetches), 2)
        self.assertIn(b"k=main%3A7", self.fetches[1][0])
        self.assertEqual(self.set_pixmaps, [])
        self.fetches[1][1](None)  # nor the poster: the placeholder
        self.assertEqual(len(self.set_pixmaps), 1)
        self.assertTrue(s["cover"].visible)

    def test_a_good_own_cover_asks_for_nothing_else(self):
        s = self.pane_screen([self.rec_row(1, i=self.IMG + "rc=%2Fm%2Fr001.ts", po=self.IMG + "k=main%3A7")])
        self.dwell_timers()[-1].fn()
        pm = object()
        self.fetches[0][1](pm)
        self.assertEqual((len(self.fetches), self.set_pixmaps), (1, [pm]))

    def test_an_answer_after_the_cursor_moved_or_the_page_closed_draws_nothing(self):
        rows = [self.rec_row(1, i=self.IMG + "rc=1", po=self.IMG + "k=a%3A1"), self.rec_row(2, i=self.IMG + "rc=2")]
        s = self.pane_screen(rows)
        self.dwell_timers()[-1].fn()
        old = self.fetches[0][1]
        s.page.list.cursor = 1  # the cursor moves on while the picture is on its way
        s.page.list.rev += 1
        s._redraw()
        old(object())
        old(None)  # not even the poster or the placeholder of the row left
        self.assertEqual((self.set_pixmaps, len(self.fetches)), ([], 1))
        s.page.list.cursor = 0  # and back to the first row: the old answer stays dead, a fresh load is started
        s.page.list.rev += 1
        s._redraw()
        old(object())
        self.assertEqual(self.set_pixmaps, [])
        self.dwell_timers()[-1].fn()
        self.assertEqual(len(self.fetches), 2)
        s.close()
        self.fetches[1][1](object())
        self.fetches[1][1](None)
        self.assertEqual((self.set_pixmaps, len(self.fetches)), ([], 2))

    def test_a_swap_round_trip_keeps_folder_sort_cursor_and_the_way_up_and_a_second_visit_starts_fresh(self):
        self.folder_library()
        s = self.open("folders", self.LIBRARY)
        self.keyname(s, "ok")()  # into Filme
        self.assertEqual(s.page.path, "Filme")
        self.keyname(s, "yellow")()
        dlg = [o for o in self.session.opened if o[0] is self.tv.TVDialog][-1]
        dlg[2]((self.tv.dialogblock.OK, 1))  # oldest first
        self.assertEqual(s.page.sort, "old")
        for _ in range(2):
            self.keyname(s, "down")()
        want = self.tv.folders_page._entry_key(s.page.list.current().data)
        self.assertGreater(s.page.list.cursor, 0)
        s.page.on_tabs = True  # the tab row has the focus; the list keeps its cursor
        self.keyname(s, "right")()
        grid = self.build(self.swapped()[1])
        self.assertEqual((grid.kind, grid.page.tab_id), ("mediathek", "films"))
        self.keyname(grid, "left")()  # back to Aufnahmen
        back = self.build(self.swapped()[1])
        self.assertEqual(back.kind, "folders")
        self.assertEqual((back.page.loc, back.page.path, back.page.sort), ("rAAA", "Filme", "old"))
        self.assertEqual(self.tv.folders_page._entry_key(back.page.list.current().data), want)
        self.assertTrue(back.page.can_go_up())  # the way up through the root is kept
        # ... a second ordinary visit from the bar: the root, newest first, no inheritance, nothing reset by hand
        boxes = self.open("boxes", {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"})
        boxes._swap(self.LIBRARY)
        args = self.swapped()[1]
        fresh = self.build(args)
        self.assertEqual(fresh.kind, "folders")
        self.assertEqual((fresh.page.path, fresh.page.sort), ("", "new"))
        self.assertNotIn("visit", args[2])

    def test_a_round_trip_through_the_location_list_keeps_the_sort(self):  # R3-B2
        from test_folders import FolderBox
        self.library_env()
        self.fbox = self.box = FolderBox(locations=2)
        self.net = self.tv.net.Net(get_page=self.fbox)
        self.net.set_token("tok-secret")
        s = self.open("folders", self.LIBRARY)
        self.keyname(s, "ok")()  # into the first location
        self.assertIsNotNone(s.page.loc)
        self.keyname(s, "yellow")()
        dlg = [o for o in self.session.opened if o[0] is self.tv.TVDialog][-1]
        dlg[2]((self.tv.dialogblock.OK, 1))  # oldest first
        self.assertEqual(s.page.sort, "old")
        self.keyname(s, "back")()  # out to the list of locations
        self.assertIsNone(s.page.loc)
        self.assertEqual(s.page.sort, "old")
        self.keyname(s, "up")()
        self.keyname(s, "right")()  # Films
        grid = self.build(self.swapped()[1])
        self.assertEqual(grid.kind, "mediathek")
        self.keyname(grid, "left")()
        back = self.build(self.swapped()[1])
        self.assertEqual((back.kind, back.page.loc, back.page.sort), ("folders", None, "old"))

    # --- F1 (R3-B3): held arrows accumulate to a final tab; OK is never queued ---
    def library_swap_window(self, dialogs):
        """A folder screen on the Library; `dialogs`: the session builds the new screen first and runs it behind the close (DreamOS), else the timer way."""
        self.folder_library()
        self.built, self.pending_exec, self.shown = [], [], []
        if dialogs:
            def inst(cls, *a):
                d = cls(self.session, *a)
                self.built.append(d)
                return d
            self.session.instantiateDialog = inst
            self.session.execDialog = lambda d, isTmp=False: self.pending_exec.append(d)
        s = self.open("folders", self.LIBRARY)
        self.keyname(s, "up")()
        return s

    def flush(self):
        """The close has gone through: the queued screens run (one after the other, a redirect queues the next)."""
        while self.pending_exec:
            d = self.pending_exec.pop(0)
            self.shown.append(d)
            for f in d.onLayoutFinish:
                f()

    def final(self, dialogs):
        if dialogs:
            self.flush()
            d = self.shown[-1]
            return d.kind, d.page.tab_id if d.kind == "mediathek" else "recordings", len(self.shown)
        later = [t for t in FakeTimer.instances if t.ms == 40]
        later[-1].fn()
        args = self.session.opened[-1][1]
        return args[0], args[2]["start_tab"], len([o for o in self.session.opened if o[0] is self.tv.TVScreen])

    def test_held_arrows_reach_the_final_tab_in_both_replacement_branches(self):
        for dialogs in (False, True):
            s = self.library_swap_window(dialogs)
            for a in ("right", "right", "ok", "right"):
                self.keyname(s, a)()  # OK is never queued
            self.assertEqual(self.final(dialogs), ("mediathek", "continue", 1), dialogs)

    def test_a_reversal_to_the_origin_ends_on_the_origin_in_both_branches(self):
        for dialogs in (False, True):
            s = self.library_swap_window(dialogs)
            for a in ("right", "left"):
                self.keyname(s, a)()
            kind, tab, screens = self.final(dialogs)
            self.assertEqual((kind, tab), ("folders", "recordings"), dialogs)
            self.assertEqual(screens, 2 if dialogs else 1)  # (the built grid hands over at once; the timer way builds nothing early)

    def test_held_arrows_stop_at_the_ends_of_the_tab_row_and_the_second_swap_keeps_the_visit(self):
        for dialogs in (False, True):
            s = self.library_swap_window(dialogs)
            for a in ("left", "right", "right", "right", "right", "right", "right"):
                self.keyname(s, a)()
            self.assertEqual(self.final(dialogs)[:2], ("mediathek", "watchlist"), dialogs)

    def test_a_pushed_library_keeps_its_caller_when_a_held_arrow_changes_the_destination(self):
        self.folder_library()
        s = self.tv.TVScreen(self.session, "folders", self.net, self.LIBRARY, pushed=True)
        for f in s.onLayoutFinish:
            f()
        self.keyname(s, "up")()
        self.keyname(s, "right")()
        self.keyname(s, "right")()
        later = [t for t in FakeTimer.instances if t.ms == 40]
        later[-1].fn()
        args = self.session.opened[-1][1]
        self.assertEqual((args[0], args[2]["start_tab"], args[4]), ("mediathek", "series", True))

    def test_a_header_digit_while_the_swap_is_on_its_way_opens_no_second_screen(self):  # N-01
        for dialogs in (False, True):
            s = self.library_swap_window(dialogs)
            for a in ("right",):
                self.keyname(s, a)()
            s["actions"].actions["2"]()
            for a in ("right", "ok"):
                self.keyname(s, a)()
            kind, tab, screens = self.final(dialogs)
            self.assertEqual((kind, screens), ("mediathek", 1), dialogs)

    # --- G2a (N-01): a dialog result acts only on the dialog that created it; only the trash preview's own OK applies ---
    def trash_with_a_late_details_message(self, late_first):
        """Hold the box; INFO and the menu's trash are asked for; the plan answers first, the two details requests after it (or the other way round)."""
        self.folder_library()
        self.session.opened[:] = []
        s = self.open("folders", self.LIBRARY)
        self.fbox.hold = True
        for _ in range(2):
            self.keyname(s, "down")()
        self.keyname(s, "info")()
        self.keyname(s, "blue")()
        menu = [o for o in self.session.opened if o[0] is self.tv.TVDialog][-1]
        ids = s.page._choose[2]
        menu[2]((self.tv.dialogblock.OK, ids.index("trash")))
        queue = list(self.fbox.queue)
        self.assertGreaterEqual(len(queue), 2)
        plan = queue[-1]
        order = (queue[:-1] + [plan]) if late_first else [plan] + queue[:-1]
        shown = lambda: [o for o in self.session.opened if o[0] is self.tv.TVDialog]
        for d in order:
            self.fbox.queue.remove(d)
            d.fire()
        self.keyname(s, "help")()  # and a second message (the key help) above the plan: its result must not answer the plan either
        applies = lambda: [c for c in self.fbox.calls if c[1].endswith("/apply")]
        return s, shown(), applies

    def test_ok_or_exit_on_a_late_details_message_never_applies_the_trash_plan(self):
        OK, CANCEL = self.tv.dialogblock.OK, self.tv.dialogblock.CANCEL
        for late_first in (False, True):
            for result in ((OK, None), None, (CANCEL, None)):
                s, dialogs, applies = self.trash_with_a_late_details_message(late_first)
                self.assertGreaterEqual(len(dialogs), 3, (late_first, result))  # the menu, the plan, the help (the details are dropped: another dialog opened meanwhile)
                for o in dialogs[1:]:
                    if o[1][0].title != "Move to the trash":  # the messages
                        o[2](result)
                self.assertEqual(applies(), [], (late_first, result))
                plan = [o for o in dialogs if o[1][0].title == "Move to the trash"][0]
                plan[2]((OK, None))  # the real confirmation still applies, once
                self.assertEqual(len(applies()), 1, (late_first, result))

    def test_a_second_up_on_the_folders_tab_row_reaches_the_header_row(self):
        self.library_env()
        s = self.open("folders", self.LIBRARY)
        s["actions"].actions["up"]()
        s["actions"].actions["up"]()
        self.assertTrue(s.nav_focus)

    def test_the_header_digits_work_on_the_default_library_screen(self):  # R3-D1
        self.library_env()
        s = self.open("folders", self.LIBRARY)
        for n in range(1, 10):
            self.assertIn(str(n), s["actions"].actions, n)  # the same numbered header is drawn: the keys must be there
        n = len(self.tv.navigation.pages())
        self.assertGreaterEqual(n, 2)
        s["actions"].actions["2"]()  # through the normal dispatcher
        self.assertEqual(self.swapped()[1][0], self.tv.navigation.pages()[1]["id"])

    def test_the_folders_help_names_the_digits_and_fits_in_every_locale(self):  # R3-D1
        keymod = self.tv.keys
        dlg, layout = self.tv.dialogblock, self.tv.layout
        self.assertIn("1-9", [l for l, _ in keymod.help_lines("folders")])
        for lang in ("en", "de", "it"):
            cat = {}
            cur = None
            for raw in io.open(os.path.join(HERE, "..", "src", "locale", lang, "LC_MESSAGES", "DreamHub.po"), encoding="utf-8"):
                line = raw.strip()
                if line.startswith("msgid "):
                    cur = line[7:-1]
                elif line.startswith("msgstr ") and cur:
                    cat[cur] = line[8:-1]
            d = dlg.Dialog.message("Keys", [(k, cat.get(v) or v) for k, v in keymod.help_lines("folders")])
            h, body = dlg.fit(d)
            self.assertLessEqual(body, layout.DIALOG_DIALOG_TEXT_H, (lang, body))

    def test_the_grid_swaps_back_to_aufnahmen_and_carries_its_caller(self):
        self.library_env()
        s = self.open("mediathek", self.LIBRARY)
        s["actions"].actions["up"]()
        s["actions"].actions["left"]()
        cls, args = self.swapped()[:2]
        self.assertEqual(args[0], "folders")
        self.assertTrue(args[2]["focus_tabs"])

    def test_a_pushed_library_keeps_its_caller_over_the_swap(self):
        self.library_env()
        s = self.tv.TVScreen(self.session, "folders", self.net, self.LIBRARY, pushed=True)
        for f in s.onLayoutFinish:
            f()
        s["actions"].actions["up"]()
        s["actions"].actions["right"]()
        args = self.swapped()[1]
        self.assertEqual(args[0], "mediathek")
        self.assertTrue(args[4])

    def test_ext_page_is_at_the_top_only_in_the_first_week_of_the_month(self):
        navigation = self.tv.navigation
        d = {"id": "ext-ics", "title": "x", "block": "month", "source": "/api/v1/ext/ics/month"}
        navigation.set_pages([d])
        self.addCleanup(navigation.set_pages, [])
        s = self.open("ext", d)
        s.page.state = None
        c = s.page.month.cursor
        s.page.month.cursor = c.replace(day=20)
        self.assertFalse(s.page.at_top())
        s.page.month.cursor = c.replace(day=7)
        self.assertTrue(s.page.at_top())

    def test_exit_on_another_page_goes_to_the_start_page_and_only_there_it_ends_the_plugin(self):
        navigation = self.tv.navigation
        navigation.set_pages([{"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"},
                              {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid"}])
        self.addCleanup(navigation.set_pages, [])
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        closed = []
        real = s.close
        s.close = lambda *a: (closed.append(1), real(*a))
        s["actions"].actions["cancel"]()
        self.assertEqual(closed, [1])  # this screen closes ...
        cls, args = self.swapped()[:2]
        self.assertEqual(args[0], "home")  # ... and the start page opens in its place

    APPS = [{"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"},
            {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid"},
            {"id": "music", "title": "tv.page.music", "block": "player", "source": "/api/v1/library/tv/music"},
            {"id": "photos", "title": "tv.page.photos", "block": "slideshow", "source": "/api/v1/tv/photos"},
            {"id": "ext-desk-plug", "title": "Desk plug", "titles": {"en": "Desk plug"}, "block": "switch", "source": "/api/v1/tv/ext/desk-plug",
             "app": {"status": {"code": "off"}, "start": True}},
            {"id": "ext-family-cal", "title": "Calendar", "titles": {"en": "Calendar"}, "block": "month", "source": "/api/v1/tv/ext/family-cal",
             "app": {"status": {"code": "none"}}}]

    def apps_env(self):
        navigation = self.tv.navigation
        navigation.set_pages(self.APPS)
        self.addCleanup(navigation.set_pages, [])
        self.box.pages_answer = {"v": 1, "update": False, "pages": self.APPS}
        self.net.set_token("tok-secret")
        return navigation

    def test_the_apps_screen_draws_the_tiles_and_ok_opens_the_app_in_its_place(self):
        navigation = self.apps_env()
        s = self.open("apps", navigation.APPS)
        self.assertEqual(s.title, "Apps")
        self.assertEqual([r[:2] for r in s["apps"].list], [("Desk plug", "Off"), ("Calendar", "No events")])
        self.assertTrue(all(isinstance(a, str) for r in s["apps"].list for a in r[:4]))  # the fifth is the rounded tile (a pixmap)
        self.assertEqual([r[0] for r in s.bar_pills][2], "3 Apps")
        self.keyname(s, "ok")()
        cls, args = self.swapped()[:2]
        self.assertEqual((args[0], args[2]["id"]), ("switch", "ext-desk-plug"))
        self.assertFalse(len(args) > 4 and args[4])  # replaces the Apps page: not pushed, the bar stays

    def test_the_switch_screen_saves_a_change_through_the_plan_dialog(self):
        navigation = self.apps_env()
        s = self.open("switch", self.APPS[4])
        self.assertEqual(s["switch_title"].text, "Apps  \u203a  Desk plug" if bytes is not str else u"Apps  \u203a  Desk plug".encode("utf-8"))
        self.assertEqual((s["sw_name"].text, s["sw_state"].text), ("Desk plug", "Off"))
        self.keyname(s, "right")()
        self.assertIn("Off  ->  On", s["sw_change"].text)
        self.assertEqual(s["sw_state"].text, "On")
        self.keyname(s, "ok")()
        dlg = [o for o in self.session.opened if o[0] is self.tv.TVDialog][-1]
        self.assertEqual(dlg[1][0].kind, "plan")
        dlg[2]((self.tv.dialogblock.OK, None))
        self.assertTrue(self.box.plug_on)
        self.assertEqual(s["sw_state"].text, "On")
        self.assertEqual(s["sw_change"].text, "Saved")

    def test_exit_on_an_app_drops_a_change_first_then_goes_back_to_the_apps_page(self):
        navigation = self.apps_env()
        s = self.open("switch", self.APPS[4])
        closed = []
        real = s.close
        s.close = lambda *a: (closed.append(1), real(*a))
        self.keyname(s, "right")()
        self.keyname(s, "back")()
        self.assertEqual(closed, [])  # the change is dropped, the screen stays
        self.assertEqual(s["sw_state"].text, "Off")
        self.keyname(s, "back")()
        self.assertEqual(closed, [1])
        self.assertEqual(self.swapped()[1][0], "apps")

    def test_a_page_opened_over_another_has_no_menu_bar_and_exit_closes_it(self):
        navigation = self.apps_env()
        s = self.tv.TVScreen(self.session, "switch", self.net, self.APPS[4], {}, True)
        for f in s.onLayoutFinish:
            f()
        self.assertEqual(s.bar_pills, [])
        self.assertFalse(s._can_focus_nav())
        closed = []
        real = s.close
        s.close = lambda *a: (closed.append(1), real(*a))
        self.keyname(s, "back")()
        self.assertEqual(closed, [1])
        self.assertFalse([t for t in FakeTimer.instances if t.ms == 40])  # nothing opens in its place

    def test_music_and_photos_are_in_the_bar_and_more_does_not_list_them(self):
        navigation = self.apps_env()
        s = self.open("home", self.APPS[0])
        self.assertIn("5 Photos", [p[0] for p in s.bar_pills])  # (the test box lists no music page)
        self.keyname(s, "blue")()
        menu = [o for o in self.session.opened if o[0] is self.tv.TVDialog][-1]
        self.assertNotIn("Music", menu[1][0].lines)
        self.assertNotIn("Photos", menu[1][0].lines)

    def test_a_start_tile_opens_its_app_over_the_start_page(self):
        navigation = self.apps_env()
        s = self.open("home", self.APPS[0])
        s.page.descriptors = dict((d["id"], d) for d in self.APPS)
        s.page.tiles = self.tv.startblock.tiles_of({"tiles": [{"id": "app-desk-plug", "kind": "app", "page": "ext-desk-plug", "titles": {"en": "Desk plug"}, "status": {"code": "off"}}]})
        s.page.focus.set(s.page.hero is not None, 1, 0)
        s.page.focus.zone = "tiles"
        self.keyname(s, "ok")()
        cls, args = self.session.opened[-1][:2]
        self.assertEqual((args[0], args[2]["id"], args[-1]), ("switch", "ext-desk-plug", True))

    def tabs_screen(self, pushed=False):
        navigation = self.tv.navigation
        navigation.set_pages([{"id": "mediathek", "title": "tv.page.mediathek", "block": "grid"}, {"id": "boxes", "title": "tv.page.boxes", "block": "listdetail", "source": "/api/v1/tv/boxes"}])
        self.addCleanup(navigation.set_pages, [])
        self.net.set_token("tok-secret")
        self.box.TOTAL = dict(self.box.TOTAL, **{"continue": 0, "watchlist": 0})
        d = {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films", "series", "continue", "watchlist"]}
        s = self.tv.TVScreen(self.session, "mediathek", self.net, d, pushed=pushed)
        for f in s.onLayoutFinish:
            f()
        return s

    def test_an_empty_tab_keeps_the_tabs_and_the_search_in_reach(self):
        # an empty *Continue* trapped the focus; then the search pill after an empty last tab did not open
        for pushed in (False, True):
            s = self.tabs_screen(pushed)
            p, a = s.page, s["actions"].actions
            a["up"]()
            self.assertTrue(p.on_tabs, pushed)
            self.assertFalse(s.nav_focus, pushed)
            a["right"]()
            a["right"]()
            self.assertEqual(p.tab_id, "continue")
            self.assertIsNotNone(p.state)
            p.on_tabs = False  # as if DOWN had gone to the posters before the empty answer came
            a["up"]()  # UP reaches the tab row first, not the header
            self.assertTrue(p.on_tabs, pushed)
            self.assertFalse(s.nav_focus, pushed)
            a["left"]()
            self.assertEqual(p.tab_id, "series")
            a["right"]()
            a["right"]()
            a["right"]()  # the last tab, empty, then the search pill
            self.assertEqual(p.tab_id, "watchlist")
            self.assertIsNotNone(p.state)
            self.assertTrue(p.on_pill, pushed)
            p.ask_search = lambda: setattr(p, "asked", True)
            a["ok"]()
            self.assertTrue(getattr(p, "asked", False), pushed)
            if not pushed:
                drawn = []
                real = s.pools["tabs"].draw
                s.pools["tabs"].draw = lambda items, current=None, cursor=None, **kw: (drawn.append(cursor), real(items, current=current, cursor=cursor, **kw))[1]
                a["up"]()  # from the tab row, the next UP is the header
                self.assertTrue(s.nav_focus)
                self.assertTrue(drawn and drawn[-1] is None, "no ring on a tab while the header has the keys: %r" % (drawn,))

    def test_up_from_search_results_rings_the_browsed_tab(self):
        s = self.header_screen()
        p = s.page
        p.tabs = ["recordings", "films", "series", "continue", "watchlist"]  # the five-tab row: Search is no pill
        p.search("Titel")
        drawn = []
        real = s.pools["tabs"].draw
        s.pools["tabs"].draw = lambda items, current=None, cursor=None, **kw: (drawn.append((current, cursor)), real(items, current=current, cursor=cursor, **kw))[1]
        p.on_tabs = True
        s._draw_state_tabs()
        self.assertEqual(drawn[-1], (None, p.tab))  # no tab is open while results show, yet UP has a visible target
        p.on_tabs = False
        s._draw_state_tabs()
        self.assertIsNone(drawn[-1][1])

    def test_up_from_search_results_with_posters_rings_the_browsed_tab(self):  # G5 (rc3 box walk): the grid's own draw left the ring out
        s = self.header_screen()
        p = s.page
        p.tabs = ["recordings", "films", "series", "continue", "watchlist"]
        p.search("Titel")
        drawn = []
        real = s.pools["tabs"].draw
        s.pools["tabs"].draw = lambda items, current=None, cursor=None, **kw: (drawn.append((current, cursor)), real(items, current=current, cursor=cursor, **kw))[1]
        p.on_tabs = True
        s._draw_mediathek()
        self.assertEqual(drawn[-1], (None, p.tab))
        p.on_tabs = False
        s._draw_mediathek()
        self.assertIsNone(drawn[-1][1])

    def test_the_header_and_the_tabs_stay_when_a_page_is_empty(self):
        s = self.header_screen()
        s.page.state = self.tv.states.empty()  # e.g. an empty watchlist
        s._redraw()
        self.assertEqual(s["state_title"].text, "Nothing here yet")
        self.assertTrue(s.bar_pills)
        self.assertTrue(s.pools["tabs"].view is not None)

    def test_down_or_exit_leave_the_header_row_without_leaving_the_page(self):
        s = self.header_screen()
        s["actions"].actions["up"]()
        s["actions"].actions["cancel"]()
        self.assertFalse(s.nav_focus)
        self.assertFalse(s._closed)
        s["actions"].actions["up"]()
        s["actions"].actions["down"]()
        self.assertFalse(s.nav_focus)

    def test_a_digit_jumps_to_the_page(self):
        s = self.header_screen()
        s["actions"].actions["2"]()
        self.assertEqual(self.swapped()[1][0], "boxes")

    def test_the_page_it_opens_gets_its_descriptor(self):
        self.open("menu")
        cls, args = self.swapped()[:2]
        self.assertEqual(args[2]["id"], "mediathek")

    def test_the_mediathek_draws_cards_and_pictures_and_pages(self):
        desc = self.box.answer("GET", "/api/v1/tv/pages", "", None, {b"X-DreamHub-Profile": b"tok-secret", b"X-DreamHub-TV": b"v=1; blocks=x"})
        import json
        d = json.loads(desc.decode("utf-8"))["pages"][0]
        self.net.set_token("tok-secret")
        s = self.open("mediathek", d)
        rows = s["grid"].list
        self.assertEqual(len(rows), 40)
        self.assertTrue(all(isinstance(r[0], str) for r in rows))  # str for enigma2, not unicode
        self.assertEqual([s["tb_t%d" % i].text for i in range(3)], ["Films", "Series", "Continue watching"])
        self.assertTrue(s["tb_c0"].shown and not s["tb_c1"].shown)  # the open tab is filled
        self.assertFalse(s["tb_ring"].shown)  # the focus is on the grid
        self.assertFalse(s["af_c0"].shown or s["af_b0"].shown)  # no filter set: no chips
        self.assertEqual(s["key_red"].text, "Filter & sort")  # no source shortcut: BLUE is More, RED the filter panel
        self.assertEqual(s["key_yellow"].text, "")
        self.assertEqual(s["key_blue"].text, "More")
        s["actions"].actions["seekFwd"]()
        self.assertGreater(s["grid"].index, 0)
        self.assertEqual(s["state_title"].text, "")
        self.assertIn(5000, [t.ms for t in FakeTimer.instances])
        # the preview line asks for the focused title's detail only once the cursor has rested
        rested = [t for t in FakeTimer.instances if t.ms == self.tv.COVER_DWELL_MS]
        self.assertGreaterEqual(len(rested), 1)
        self.assertTrue(s["preview_title"].text)
        before = len(self.box.calls)
        rested[-1].fn()  # the last one belongs to the title now under the cursor
        self.assertEqual(len(self.box.calls), before + 1)
        self.assertIn("/library/tv/title/", self.box.calls[-1][1])

    def test_a_burst_of_changes_is_drawn_once_per_gap(self):
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        self.tv.REDRAW_GAP = 60.0
        draws = []
        real = s._redraw
        s._redraw = lambda: (draws.append(1), real())
        s._last_draw = self.tv.time.time()  # a drawing has just happened
        before = len(FakeTimer.instances)
        for _ in range(5):
            s.refresh()
        self.assertEqual(draws, [])  # waiting for its turn
        self.assertEqual(len(FakeTimer.instances), before + 1)  # one timer for the whole burst
        FakeTimer.instances[-1].fn()
        self.assertEqual(draws, [1])
        s._pending = (FakeTimer.instances[-1], None)  # a draw that is still waiting when the screen closes
        s.close()
        self.assertTrue(FakeTimer.instances[-1].stopped)

    def test_pictures_are_decoded_one_per_tick(self):
        self.tv.DECODE_GAP_MS = 25
        self.net.set_token("tok-secret")
        got = []
        fetch = self.tv.make_fetch_image(self.net)
        n = len(FakeTimer.instances)
        for i in range(3):
            fetch(i, self.net.poster_url("k", 240), got.append)
        self.assertEqual(got, [])  # nothing decoded yet
        self.assertEqual(len(FakeTimer.instances), n + 1)  # one timer for the queue
        t = FakeTimer.instances[-1]
        for want in (1, 2, 3):
            t.fn()
            self.assertEqual(len(got), want)
        self.assertTrue(t.stopped)

    def test_the_mediathek_opens_in_two_steps(self):
        self.tv.START_DELAY_MS = 100
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        self.assertEqual(s["grid"].list, [])  # the skin is up, the page has not started
        self.assertEqual(s._first[0].ms, 100)
        s._first[0].fn()
        self.assertEqual(len(s["grid"].list), 40)

    def test_exit_closes_an_open_context_menu_before_the_screen(self):
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        s["actions"].actions["blue"]()
        self.assertEqual(len(s["textlist"].list), 6)  # the menu is drawn in place of the grid (grouped: the first list only)
        self.assertEqual(s["grid"].list, [])
        s["actions"].actions["cancel"]()
        self.assertIsNone(s.page.menu)
        self.assertEqual(len(s["grid"].list), 40)  # the grid is back
        s["actions"].actions["cancel"]()
        self.assertIsNone(s.page)  # now the screen closed

    def test_the_filter_panel_is_a_screen_of_its_own_over_the_grid(self):
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        # T3: the Mediathek's own skin carries no panel widgets (about 77 widgets cost 0.7 s at every opening)
        self.assertFalse([n for n in ("fp_panel", "fp_title", "fp0_t0") if n in s.skin])
        s["actions"].actions["red"]()
        cls, args, cb = self.session.opened[-1]
        self.assertIs(cls, self.tv.TVFilterPanel)
        self.assertEqual(len(s["grid"].list), 40)  # the grid stays beside the panel ...
        self.assertEqual(s.page.grid.columns, self.tv.layout.GRID_PANEL_COLUMNS)  # ... with the columns that fit left of it
        pn = cls(self.session, *args)
        for f in pn.onLayoutFinish:
            f()
        self.assertEqual(pn["fp_title"].text, "Filter & sort")
        self.assertEqual(pn["fp_h0"].text, "SOURCE")
        self.assertEqual(pn["fp0_t0"].text, "All")
        self.assertEqual((pn["key_red"].text, pn["key_green"].text, pn["key_yellow"].text, pn["key_blue"].text), ("Reset", "Show %d titles" % s.page.total, "", ""))
        pn["actions"].actions["down"]()
        self.assertEqual(s.page.menu.cursor, 1)
        closed = []
        pn.close = lambda *a: closed.append(a)
        pn["actions"].actions["cancel"]()  # EXIT closes the panel, not the screen
        self.assertIsNone(s.page.menu)
        self.assertEqual(len(closed), 1)
        cb(None)  # the Mediathek takes its columns back
        self.assertEqual(len(s["grid"].list), 40)
        self.assertEqual(s.page.grid.columns, self.tv.grid.COLUMNS)  # all the columns are back
        self.assertIsNotNone(s.page)  # the screen itself is still there

    def test_what_is_set_shows_as_chips_and_the_rating_as_a_star(self):
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        self.assertIn(s.page.grid.card(0)["k"], s.page._pv)  # T3: the detail of the first title came with the page, not after the dwell
        s.page.set_view("state", "unwatched")
        s.page.set_view("sort", "rating")
        s.refresh()
        self.assertEqual([s["af_t%d" % i].text for i in range(2)], ["Unwatched", "Sort: Rating"])
        self.assertTrue(s["af_c0"].shown and s["af_c1"].shown and not s["af_c2"].shown)
        self.assertEqual((s["key_red"].text, s["key_yellow"].text), ("Filter & sort \u00b7 2", "Reset filters"))
        s["actions"].actions["yellow"]()
        s.refresh()
        self.assertFalse(s["af_c0"].shown)

    def test_low_memory_shows_the_message_and_the_timer_recovers(self):
        self.mem[0] = meminfo(140)
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        self.assertIn("Not enough free memory", s["state_title"].text)
        self.assertEqual(s["grid"].list, [])
        self.mem[0] = meminfo(600)
        FakeTimer.instances[0].fn()
        self.assertEqual(s["state_title"].text, "")
        self.assertEqual(len(s["grid"].list), 40)

    def test_a_text_list_without_pictures(self):
        self.mem[0] = meminfo(160)
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        self.assertEqual(s["grid"].list, [])
        self.assertEqual(len(s["textlist"].list), 40)
        self.assertIn("Pictures are off", s["status"].text)

    def test_close_gives_everything_back(self):
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        page = s.page
        s.close()
        self.assertIsNone(s.page)
        self.assertTrue(FakeTimer.instances[0].stopped)
        self.assertEqual(s["grid"].list, [])
        self.assertEqual((page.grid.pictures, page.grid.cards), ({}, []))
        s.refresh()  # drawing after close is ignored

    # --- the series page and the film page (S2.2) ---
    def title_model(self, key):
        self.net.set_token("tok-secret")
        out = []
        self.net.title(key, out.append)
        return self.tv.detailblock.Detail(out[0].data)

    def keyname(self, screen, action):
        return screen["actions"].actions[self.tv.keys.key_of(action)]

    def test_the_mediathek_opens_a_series_on_the_series_screen_and_a_film_on_the_film_screen(self):
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films"]})
        s.page.detail = self.title_model("series:1")
        s.refresh()
        self.assertIs(self.session.opened[-1][0], self.tv.TVSeries)
        s.page.detail = self.title_model("films:1")
        s.refresh()
        self.assertIs(self.session.opened[-1][0], self.tv.TVDetail)

    def test_the_series_screen_draws_seasons_chips_episodes_and_side(self):
        s = self.tv.TVSeries(self.session, self.title_model("series:1"), self.net)
        for f in s.onLayoutFinish:
            f()
        self.assertEqual([s["sc_t%d" % i].text for i in range(4)], ["All", "Season 1", "Season 2", "Season 3"])
        self.assertEqual([any(s["sc_%s%d" % (k, i)].shown for k in "bcl") for i in range(5)], [True] * 4 + [False])  # four cards of the pool of ten
        self.assertEqual(s.pools["season_cards"].view[1], 1)  # the first season; the next unseen episode is under the cursor
        self.assertTrue(compat.text(s["chips"].text).startswith("All 5"))
        self.assertEqual(len(s["list"].list), 5)
        self.assertTrue(all(isinstance(a, str) for r in s["list"].list for a in r))
        self.assertEqual(s["status"].text, "2 / 5")  # on the next unseen episode: the second (the first is seen)
        self.keyname(s, "down")()
        self.assertEqual(compat.text(s["side_title"].text), "Folge \u00e4\u00f6 3")
        self.keyname(s, "nextSeason")()
        self.assertEqual(s.pools["season_cards"].view[1], 2)
        self.assertEqual(s["key_green"].text, "Mark as seen")

    def test_the_series_screen_opens_the_plan_dialog_and_closes_with_exit(self):
        s = self.tv.TVSeries(self.session, self.title_model("series:1"), self.net)
        for f in s.onLayoutFinish:
            f()
        self.keyname(s, "down")()
        self.keyname(s, "green")()
        cls = self.session.opened[-1]
        self.assertIs(cls[0], self.tv.TVDialog)
        self.keyname(s, "menu")()
        self.assertEqual(len(s["list"].list), 6)  # the menu replaces the episode list (grouped)
        self.keyname(s, "back")()  # the first EXIT closes the menu only
        self.assertEqual(len(s["list"].list), 5)
        self.keyname(s, "back")()
        self.assertTrue(s._closed)
        self.assertEqual(s["list"].list, [])

    def test_the_film_screen_draws_the_actions_and_plays(self):
        s = self.tv.TVDetail(self.session, self.title_model("films:1"), self.net)
        for f in s.onLayoutFinish:
            f()
        self.assertEqual([s["db_t%d" % i].text for i in range(3)], ["Play", "Mark as seen", "Watchlist"])
        self.assertEqual(s.pools["detail_buttons"].view, (0, None, 0))  # the cursor is on Play: the ring is shown
        self.assertTrue(s["db_ring"].shown and s["db_b2"].shown)
        self.assertEqual(s["detail_label"].text, "Where it lies")
        self.assertEqual(s["detail_text"].text, "A summary")
        self.keyname(s, "ok")()
        self.assertEqual(len([c for c in self.box.calls if c[1].endswith("tv/play")]), 1)
        self.keyname(s, "green")()
        self.assertIs(self.session.opened[-1][0], self.tv.TVDialog)
        self.keyname(s, "back")()
        self.assertTrue(s._closed)

    def test_exit_on_the_film_screens_failed_play_drops_the_error_twice_over_and_never_plays_again(self):
        # A5r (A1): the screen binds EXIT to page.key; the first EXIT drops the error, the second closes
        self.box.play_fail.add("films:1")
        s = self.tv.TVDetail(self.session, self.title_model("films:1"), self.net)
        for f in s.onLayoutFinish:
            f()
        plays = lambda: len([c for c in self.box.calls if c[1].endswith("tv/play")])
        self.keyname(s, "ok")()
        self.assertEqual(plays(), 1)
        self.assertIsNotNone(s.page.state)
        self.box.play_fail.clear()
        self.keyname(s, "back")()
        self.assertFalse(s._closed)
        self.assertIsNone(s.page.state)
        self.assertEqual(plays(), 1)  # EXIT did not start the playback
        self.keyname(s, "back")()
        self.assertTrue(s._closed)
        self.assertEqual(plays(), 1)

    def test_the_film_screens_button_cursor_survives_a_failed_play_and_its_dismissal(self):
        # F1 (R1-03): the focus stays on the chosen button; the first EXIT drops the error and keeps it, the second closes
        self.box.play_fail.add("films:1")
        s = self.tv.TVDetail(self.session, self.title_model("films:1"), self.net)
        for f in s.onLayoutFinish:
            f()
        self.assertGreater(len(s.page.detail.button_ids()), 1)
        self.keyname(s, "right")()
        want = s.page.cursor
        self.assertEqual(want, 1)
        self.keyname(s, "play")()  # PLAY fails (the cursor is on another button)
        self.assertIsNotNone(s.page.state)
        self.assertEqual(s.page.cursor, want)
        self.box.play_fail.clear()
        self.keyname(s, "back")()
        self.assertFalse(s._closed)
        self.assertIsNone(s.page.state)
        self.assertEqual(s.page.cursor, want, "the first EXIT only drops the error: the focus stays")
        self.keyname(s, "back")()
        self.assertTrue(s._closed)

    # --- F1 (R3-B1): a menu over an empty grid is drawn ---
    def empty_library(self):
        nav = self.tv.navigation
        nav.set_pages([{"id": "mediathek", "title": "tv.page.mediathek", "block": "grid"}])
        nav.FLAGS["discover"] = True
        self.addCleanup(nav.set_pages, [])
        self.addCleanup(nav.FLAGS.update, discover=False)
        self.net.set_token("tok-secret")
        s = self.open("mediathek", {"id": "mediathek", "source": "/api/v1/library/tv/rows/{id}", "tabs": ["films", "series", "continue", "watchlist"]})
        s.page.grid.cards, s.page.grid.view = [], []
        s.page.state = self.tv.states.empty()
        s.page._changed()
        self.assertEqual(s["state_title"].text, "Nothing here yet")
        return s

    def test_blue_on_an_empty_grid_shows_the_menu_and_exit_brings_the_state_back(self):
        s = self.empty_library()
        self.keyname(s, "blue")()
        labels = [row[0] for row in s["textlist"].list]
        self.assertTrue(labels, "the menu is drawn, not an empty list")
        self.assertEqual(s["state_title"].text, "", "the state does not stay above the menu")
        ids = [e[0] for e in s.page.menu.entries]
        self.assertIn("page:discover", ids)
        self.keyname(s, "down")()  # the selection is visible in the drawn list
        self.assertEqual(s["textlist"].index, s.page.menu.cursor)
        self.assertEqual(s["textlist"].index, 1)
        self.keyname(s, "back")()
        self.assertIsNone(s.page.menu)
        self.assertEqual(s["state_title"].text, "Nothing here yet")
        self.assertEqual(s["textlist"].list, [])

    def test_discover_opens_from_the_menu_over_an_empty_grid_and_the_screen_stays_consistent(self):
        s = self.empty_library()
        self.keyname(s, "blue")()
        ids = [e[0] for e in s.page.menu.entries]
        s.page.menu.cursor = ids.index("page:discover")
        self.keyname(s, "ok")()
        self.assertIsNone(s.page.menu)
        self.assertEqual(s["textlist"].list, [])
        self.assertEqual(s["state_title"].text, "Nothing here yet")

    def test_the_observer_connects_once_and_turns_player_events_into_names(self):
        events = self.session.nav.event
        got = []
        self.tv.observer.OBSERVER.event = got.append
        try:
            self.tv.ensure_observer(self.session)
            self.tv.ensure_observer(self.session)  # the second call connects nothing more
            self.assertEqual(len(events), 1)
            for ev in (6, 6, 1, 99):
                events[0](ev)
            self.assertEqual(got, ["eof", "eof", "end"])  # an unknown event is dropped
            # a reloaded module takes the old connection off first
            self.tv._OBS.update(session=None, cb=None)
            self.tv.ensure_observer(self.session)
            self.assertEqual(len(events), 1)
        finally:
            del self.tv.observer.OBSERVER.event
            self.tv.observer.OBSERVER.position = self.tv.observer.OBSERVER.offer = None

    def test_the_end_menu_and_the_movie_player_are_closed_one_after_the_other_before_the_next_episode_dialog(self):
        # E1: at the end of a file the player's own menu (a ChoiceBox) sits over the player. enigma2 pops a closed screen from
        # a timer, so `current_dialog` changes a moment after `close()`: the fake stack pops when the test says so.
        import types
        infobar, choicebox = compat.ModuleType("Screens.InfoBar"), compat.ModuleType("Screens.ChoiceBox")
        stack = []
        log = []

        class Screen(object):
            def close(self, *result):
                log.append((self.__class__.__name__, result))

        class MoviePlayer(Screen):
            pass

        class ChoiceBox(Screen):
            pass
        infobar.MoviePlayer, choicebox.ChoiceBox = MoviePlayer, ChoiceBox
        saved = dict((n, sys.modules.get(n)) for n in ("Screens.InfoBar", "Screens.ChoiceBox"))
        sys.modules["Screens.InfoBar"], sys.modules["Screens.ChoiceBox"] = infobar, choicebox

        def pop():
            stack.pop()
            self.session.current_dialog = stack[-1] if stack else None

        def run_timer():
            later = [t for t in FakeTimer.instances if getattr(t, "ms", None) == 60 and not t.stopped]
            self.assertTrue(later)
            later[-1].stopped = True
            later[-1].fn()
        try:
            stack.extend([MoviePlayer(), ChoiceBox()])
            self.session.current_dialog = stack[-1]
            opened = len(self.session.opened)
            self.tv._offer_next(self.session, {"k": "k", "n": "S1E3", "t": "x"}, 3)
            self.assertEqual(log, [("ChoiceBox", (None,))])  # the menu first, with None (its callback does nothing)
            self.assertEqual(len(self.session.opened), opened)  # the dialog waits until both are gone
            pop()
            run_timer()
            self.assertEqual(log[-1], ("MoviePlayer", ()))
            self.assertEqual(len(self.session.opened), opened)
            pop()
            run_timer()
            self.assertIs(self.session.opened[-1][0], self.tv.TVDialog)
            # a player alone on top: closed, then the dialog
            stack[:] = [MoviePlayer()]
            self.session.current_dialog = stack[0]
            del log[:]
            opened = len(self.session.opened)
            self.tv._offer_next(self.session, {"k": "k", "n": "S1E3", "t": "x"}, 3)
            self.assertEqual(log, [("MoviePlayer", ())])
            pop()
            run_timer()
            self.assertEqual(len(self.session.opened), opened + 1)
            # something else on top: left alone, the dialog opens at once
            self.session.current_dialog = object()
            del log[:]
            opened = len(self.session.opened)
            self.tv._offer_next(self.session, {"k": "k", "n": "S1E3", "t": "x"}, 3)
            self.assertEqual(log, [])
            self.assertEqual(len(self.session.opened), opened + 1)
        finally:
            self.session.current_dialog = None
            for n, m in saved.items():
                if m is None:
                    sys.modules.pop(n, None)
                else:
                    sys.modules[n] = m

    def test_the_next_episode_dialog_counts_down_plays_on_ok_and_stops_its_timer(self):
        played = []
        self.tv.observer.play = lambda n, k, **kw: played.append(k)
        self.tv.observer.OBSERVER.net = self.net
        try:
            self.tv._offer_next(self.session, {"k": "series:1:s1e3", "n": "S1E3", "t": u"Folge"}, 3)
            cls, args, cb = self.session.opened[-1]
            self.assertIs(cls, self.tv.TVDialog)
            d = cls(self.session, *args)
            for f in d.onLayoutFinish:
                f()
            self.assertEqual(d["dialog_title"].text, "Next episode in 3 seconds")
            self.assertIn("S1E3", d["dialog_text"].text)
            self.assertEqual(d["key_red"].text, "Cancel")
            d._second()
            self.assertEqual(d["dialog_title"].text, "Next episode in 2 seconds")
            d._second()
            d._second()  # zero: OK
            cb((self.tv.dialogblock.OK, None))
            self.assertEqual(played, ["series:1:s1e3"])
            cb((self.tv.dialogblock.CANCEL, None))
            cb(None)
            self.assertEqual(played, ["series:1:s1e3"])  # red and a dismissed dialog play nothing
            d.close(None)
            self.assertTrue(d._count is None)
        finally:
            self.tv.observer.OBSERVER.net = None

    def test_the_settings_screen_draws_before_its_list_has_loaded_and_a_fault_never_leaves_a_callback(self):
        # Found on the box in S2.4: _draw_settings read page.list.cursor while the list was
        # None, and the exception aborted enigma2. Held answers keep the list unloaded.
        self.box.hold = True
        s = self.open("settings", {"id": "settings", "title": "tv.page.settings", "source": "/api/v1/tv/settings"})
        self.assertIsNone(s.page.list)
        self.assertEqual(s["settings"].list, [])
        # whatever a screen callback does wrong, nothing is raised into enigma2
        s._redraw = lambda: 1 / 0
        for f in s.onLayoutFinish:
            f()  # guarded
        for t in FakeTimer.instances:
            if getattr(t, "fn", None):
                t.fn()  # a timer callback: guarded
        s["actions"].actions["ok"]()  # a key handler: guarded
        self.box.hold = False
        self.box.flush()

    def _phone_dialog(self, url=""):
        """A phone dialog with a net that records what is asked and answers health when told; (dialog, asked urls, pictures asked, answer)."""
        asked, pictures, waiting = [], [], []
        build_url = self.tv.net.build_url

        class Net(object):
            def url(self, path, params=None):
                return build_url(b"http://127.0.0.1:8765", path, params)

            def get(self, path, params, cb):
                asked.append(path)
                waiting.append(cb)
        self.tv.make_fetch_png = lambda n: (lambda u, done: pictures.append((u, done)))
        d = self.tv.TVDialog(self.session, self.tv.dialogblock.Dialog.phone_default(Net(), url=url))
        d["dialog_qr"].instance = self.qr = types.SimpleNamespace(calls=[], setPixmap=lambda pm: self.qr.calls.append(("set", pm)), show=lambda: self.qr.calls.append(("show",)), hide=lambda: self.qr.calls.append(("hide",)))
        d._phone_code()

        def answer(data, ok=True):
            waiting.pop(0)(types.SimpleNamespace(ok=ok, data=data))
        return d, asked, pictures, answer

    def test_the_qr_picture_is_of_the_address_the_dialog_names(self):
        d, asked, pictures, answer = self._phone_dialog()
        self.assertEqual((asked, pictures), ([b"/api/v1/health"], []))  # the address first, no picture before it
        answer({"address": "http://192.168.10.8:8765"})
        self.assertEqual(len(pictures), 1)
        self.assertIn(b"text=http%3A%2F%2F192.168.10.8%3A8765", pictures[0][0])
        self.assertIn("http://192.168.10.8:8765", d.model.lines)  # the line under the text is the same address
        d._phone_code()
        self.assertEqual((len(asked), len(pictures)), (1, 1))  # asked once

    def test_no_address_means_no_picture_at_all(self):
        for data, ok in (({"address": ""}, True), ({}, True), ({"address": "http://x:1"}, False), (None, True)):
            d, asked, pictures, answer = self._phone_dialog()
            answer(data, ok)
            self.assertEqual(pictures, [], data)

    def test_the_households_own_address_needs_no_health_call(self):
        d, asked, pictures, answer = self._phone_dialog(url="https://dreamhub.example.org")
        self.assertEqual(asked, [])
        self.assertIn(b"text=https%3A%2F%2Fdreamhub.example.org", pictures[0][0])

    def test_a_late_health_answer_after_close_asks_for_no_picture(self):
        d, asked, pictures, answer = self._phone_dialog()
        d._dialog_gone()
        answer({"address": "http://192.168.10.8:8765"})
        self.assertEqual(pictures, [])

    def _texts(self, d):
        return [l.text() if hasattr(l, "text") else l for l in d.model.lines]

    def test_the_phone_dialog_says_what_it_is_doing(self):
        D = self.tv.dialogblock.Dialog
        d, asked, pictures, answer = self._phone_dialog()
        self.assertEqual(self._texts(d), [D.LOOKING])  # asked, nothing to scan yet
        answer({"address": "http://192.168.10.8:8765"})
        self.assertEqual(self._texts(d), ["http://192.168.10.8:8765"])  # named, picture on its way: no instruction yet
        pictures[-1][1]("pm")
        self.assertEqual(self._texts(d), [D.SCAN, "http://192.168.10.8:8765"])

    def test_a_failed_picture_keeps_the_address_and_offers_a_retry(self):
        D = self.tv.dialogblock.Dialog
        d, asked, pictures, answer = self._phone_dialog()
        answer({"address": "http://192.168.10.8:8765"})
        pictures[-1][1](None)  # the picture did not come, or did not decode
        t = self._texts(d)
        self.assertEqual(t, [D.NO_PICTURE[0], "http://192.168.10.8:8765", D.NO_PICTURE[1]])
        self.assertNotIn(D.SCAN, t)

    def test_no_address_removes_the_scan_instruction_and_says_what_to_do(self):
        D = self.tv.dialogblock.Dialog
        for data, ok in (({"address": ""}, True), ({}, True), (None, False)):  # none named, or the backend does not answer
            d, asked, pictures, answer = self._phone_dialog()
            answer(data, ok)
            self.assertEqual(self._texts(d), list(D.NO_ADDRESS))
            self.assertEqual(pictures, [])

    def test_ok_asks_again_once_per_press_and_exit_closes(self):
        d, asked, pictures, answer = self._phone_dialog()
        answer({"address": ""})
        self.assertEqual(len(asked), 1)
        d._key("ok")  # one press: one new request, the dialog stays open
        self.assertEqual(len(asked), 2)
        self.assertEqual(d.model.result, None)
        d.draw()
        d.draw()
        self.assertEqual(len(asked), 2)  # no loop of its own
        answer({"address": "http://192.168.10.8:8765"})
        self.assertEqual(len(pictures), 1)
        pictures[-1][1]("pm")
        self.assertEqual(d.model.state, "ready")
        d._key("ok")  # a working dialog: OK is the plain OK of a message, it closes
        self.assertIsNotNone(d.model.result)

    def test_an_answer_of_an_earlier_attempt_changes_nothing(self):
        d, asked, pictures, answer = self._phone_dialog()
        first = d.model
        answer({"address": ""})
        d._key("ok")  # attempt 2 is waiting
        # attempt 1's picture arriving late cannot happen here (it never started); give attempt 2 a picture, then a stale callback of attempt 1's
        answer({"address": "http://192.168.10.8:8765"})
        pictures[-1][1](None)
        self.assertEqual(first.state, "nopicture")
        d._key("ok")  # attempt 3
        stale = pictures[-1][1]
        answer({"address": "http://192.168.10.9:8765"})
        stale(None)  # the picture of attempt 2 answers late: the dialog is on attempt 3
        self.assertEqual(first.state, "loading")  # not "nopicture": the late answer changed nothing
        pictures[-1][1]("pm")
        self.assertEqual(first.state, "ready")
        self.assertIn("http://192.168.10.9:8765", self._texts(d))

    def _label(self, d):
        return d["dialog_text"].text

    def test_a_successful_retry_replaces_the_error_on_the_screen_explicit_address(self):
        # R3: the label itself, not only the model's lines
        D = self.tv.dialogblock.Dialog
        d, asked, pictures, answer = self._phone_dialog(url="https://dreamhub.example.org")
        d.draw()
        self.assertEqual(len(pictures), 1)
        self.assertNotIn(D.SCAN, self._label(d))  # the picture is not there yet: no instruction
        pictures[-1][1](None)
        self.assertIn(D.NO_PICTURE[0], self._label(d))
        d._key("ok")  # retry: one more request, and the label stops showing the error at once
        self.assertEqual(len(pictures), 2)
        self.assertNotIn(D.NO_PICTURE[0], self._label(d))
        self.assertNotIn(D.NO_PICTURE[1], self._label(d))
        self.assertNotIn(D.SCAN, self._label(d))
        self.assertIn("https://dreamhub.example.org", self._label(d))
        pictures[-1][1]("pm2")
        self.assertEqual([c[0] for c in self.qr.calls if c[0] == "set"], ["set"])  # the picture of the retry
        self.assertEqual(self.qr.calls[-2:], [("set", "pm2"), ("show",)])
        self.assertIn(D.SCAN, self._label(d))
        self.assertNotIn(D.NO_PICTURE[0], self._label(d))
        self.assertEqual(d.model.state, "ready")
        d._key("ok")  # a ready dialog: OK closes
        self.assertIsNotNone(d.model.result)

    def test_the_scan_instruction_waits_for_the_picture_automatic_address(self):
        D = self.tv.dialogblock.Dialog
        d, asked, pictures, answer = self._phone_dialog()
        d.draw()
        self.assertEqual(self._label(d), D.LOOKING)  # the address is being asked: not the scan instruction
        answer({"address": "http://192.168.10.8:8765"})
        self.assertEqual(self._label(d), "http://192.168.10.8:8765")
        pictures[-1][1]("pm")
        self.assertEqual(self._label(d), D.SCAN + "\nhttp://192.168.10.8:8765")

    def test_retrying_after_an_empty_address_shows_the_request_not_the_old_error(self):
        D = self.tv.dialogblock.Dialog
        d, asked, pictures, answer = self._phone_dialog()
        answer({"address": ""})
        self.assertEqual(self._label(d), "\n".join(D.NO_ADDRESS))
        d._key("ok")
        self.assertEqual(len(asked), 2)
        self.assertEqual(self._label(d), D.LOOKING)  # while the next request runs

    def test_a_picture_widget_that_throws_is_a_failed_picture(self):
        D = self.tv.dialogblock.Dialog
        d, asked, pictures, answer = self._phone_dialog(url="https://dreamhub.example.org")
        self.qr.setPixmap = lambda pm: 1 / 0
        pictures[-1][1]("pm")
        self.assertEqual(d.model.state, "nopicture")
        self.assertIn(D.NO_PICTURE[0], self._label(d))
        self.assertIsNone(d.model.result)  # OK retries, never closes
        self.assertIsNone(d.model.key("ok"))

    def test_callbacks_that_answer_synchronously_do_not_loop_or_double_ask(self):
        # a net that answers inside the call: one health request, one picture, a ready dialog
        asked, pictures = [], []
        build_url = self.tv.net.build_url

        class Net(object):
            def url(self, path, params=None):
                return build_url(b"http://127.0.0.1:8765", path, params)

            def get(self, path, params, cb):
                asked.append(path)
                cb(types.SimpleNamespace(ok=True, data={"address": "http://192.168.10.8:8765"}))
        self.tv.make_fetch_png = lambda n: (lambda u, done: (pictures.append(u), done("pm")))
        d = self.tv.TVDialog(self.session, self.tv.dialogblock.Dialog.phone_default(Net()))
        d["dialog_qr"].instance = types.SimpleNamespace(setPixmap=lambda pm: None, show=lambda: None, hide=lambda: None)
        d.draw()
        d.draw()
        self.assertEqual((len(asked), len(pictures)), (1, 1))
        self.assertEqual(d.model.state, "ready")
        self.assertIn(self.tv.dialogblock.Dialog.SCAN, d["dialog_text"].text)

    def test_the_failed_states_are_never_a_result_of_a_stray_ok(self):
        d, asked, pictures, answer = self._phone_dialog()
        answer({"address": ""})
        self.assertIsNone(d.model.key("ok"))
        self.assertEqual(d.model.key("back"), ("cancel", None))

    def test_every_layout_finish_callback_is_a_bound_method(self):
        # Found on the box in S2.4: this enigma2 runs `exec(f)` on an onLayoutFinish entry that
        # is not a bound method (GUISkin.createGUIScreen), a TypeError that aborts enigma2.
        import types as t
        screens = [self.tv.TVScreen(self.session, "menu", self.net),
                   self.tv.TVDialog(self.session, self.tv.dialogblock.Dialog.message("x"))]
        for s in screens:
            self.assertTrue(s.onLayoutFinish)
            for f in s.onLayoutFinish:
                self.assertIsInstance(f, t.MethodType)

    def test_exit_on_a_failed_playback_drops_the_error_instead_of_closing_or_retrying(self):
        # A1: the real EXIT dispatch, at the root of *All*, in *Unmatched* and inside a title
        d = {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/recordings"}
        self.net.set_token("tok-secret")
        for tab, downs, enter in ((0, 0, False), (1, 0, False), (1, 1, True)):
            s = self.open("recordings", d)
            closed = []
            s.close = lambda *a: closed.append(1)
            s.page.set_tab(tab)
            for _ in range(downs):
                s.page.key("down")
            if enter:
                s.page.key("ok")
            row = s.page.current()
            key = row.get("k") or "box-main:r2#/m/b.ts"
            self.box.play_fail.add(key)
            plays = lambda: [c for c in self.box.calls if c[1].endswith("tv/play")]
            before = len(plays())
            if tab == 0 or enter:
                s.page.key("ok")
            else:
                s.page.actions.play(key)  # the root of *All* holds titles; a playback can still be pending there
            self.assertIsNotNone(s.page.state, tab)
            self.box.play_fail.clear()
            cursor, group = s.page.list.cursor, s.page.group
            s._back()
            self.assertEqual(closed, [], tab)
            self.assertIsNone(s.page.state)
            self.assertEqual(len(plays()), before + 1, tab)  # one failed request stays one
            self.assertEqual((s.page.list.cursor, s.page.group), (cursor, group))
            s._back()  # the next EXIT backs out normally
            self.assertEqual(len(plays()), before + 1)
            if not enter:
                self.assertEqual(closed, [1])  # at the root of the tab the second EXIT leaves

    def test_exit_on_the_start_page_asks_first_only_when_the_setting_is_on(self):
        desc = {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"}
        self.net.set_token("tok-secret")
        s = self.open("home", desc)
        closed = []
        s.close = lambda *a: closed.append(1)
        self.tv.navigation.FLAGS["confirm_exit"] = False
        s._back()
        self.assertEqual(closed, [1])  # off: EXIT just closes
        self.tv.navigation.FLAGS["confirm_exit"] = True
        self.addCleanup(self.tv.navigation.FLAGS.update, {"confirm_exit": False})
        s._back()
        self.assertEqual(closed, [1])  # on: a question first
        cls, args, cb = self.session.opened[-1]
        self.assertIs(cls, self.tv.TVDialog)
        self.assertEqual((args[0].green, args[0].red), ("Yes", "No"))
        cb((self.tv.dialogblock.CANCEL, None))
        self.assertEqual(closed, [1])
        cb((self.tv.dialogblock.OK, None))
        self.assertEqual(closed, [1, 1])

    def test_cancelling_the_keyboard_of_a_search_from_the_start_page_goes_back(self):
        kb = compat.ModuleType("Screens.VirtualKeyBoard")
        kb.VirtualKeyBoard = object
        sys.modules["Screens.VirtualKeyBoard"] = kb
        try:
            class P(object):
                closed = False
                query = u""
                got = []

                def search(self, text):
                    self.got.append(text)
            gone = []
            p = P()
            self.tv.ask_search(self.session, p, lambda: gone.append(1))
            cb = self.session.opened[-1][2]
            cb(None)
            self.assertEqual((gone, p.got), ([1], []))  # cancelled: the bare Mediathek closes
            self.tv.ask_search(self.session, p, lambda: gone.append(1))
            self.session.opened[-1][2](u"tatort")
            self.assertEqual((gone, p.got), ([1], [u"tatort"]))
        finally:
            del sys.modules["Screens.VirtualKeyBoard"]

    def test_the_start_page_draws_rows_heading_status_and_the_notes_dialog(self):
        from dummy_backend import HOME
        self.box.pages_answer = {"v": 1, "update": False, "pages": [
            {"id": "home", "title": "tv.page.home", "block": "tiles", "source": "/api/v1/tv/home"},
            {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"},
            {"id": "mediathek", "title": "tv.page.mediathek", "block": "grid", "source": "/x", "tabs": ["films"]}]}
        self.box.inbox_notes = [{"id": "n1", "code": "tv.note.recording.finished", "p": {"name": "Tatort"}}]
        m = self.open("menu")
        cls, args = self.swapped()[:2]
        self.assertEqual(args[0], "home")
        self.assertIn("tonight", args[-1])  # the menu hands its pages on: *All of tonight* opens the page from them (found on the box in rc56)
        s = self.tv.TVScreen(self.session, *args)
        for f in s.onLayoutFinish:
            f()
        self.assertEqual(s["row_a"].text, "Recently added  -  Down: For the evening")
        self.assertEqual(compat.text(s["hero_title"].text), "Fortsetzung \u00e4")
        self.assertEqual((s["hero_play"].text, s["hero_open"].text), ("PLAY  Resume at 40%", "OK  Details"))
        self.assertTrue(s["hero_play"].shown and s["hero_open"].shown)
        self.assertEqual(s.page.hero_nav_state(), (2, 0))  # two continue cards: LEFT / RIGHT switch
        self.assertTrue(s["hero_focus"].shown and s["hero_box"].shown)  # the card has the cursor: its white ring is drawn behind it
        self.assertEqual([s["sg_b%d" % i].shown for i in range(4)], [True] * 4)  # four tiles: the 2 x 3 grid, four of its six slots
        self.assertEqual([s["sg_b%d" % i].shown for i in (4, 5)], [False] * 2)
        self.assertEqual([s["st_b%d" % i].shown for i in range(3)], [False] * 3)  # the column is off
        self.assertFalse(s["sg_ring"].shown)  # no ring while the cursor is elsewhere
        self.assertEqual(s["sg_t0"].text, "Next recording")
        self.assertEqual(len(s["grid"].list), 14)  # two rows of seven cells (new, for the evening)
        self.assertTrue(all(isinstance(r[0], str) and isinstance(r[2], str) for r in s["grid"].list))
        self.assertTrue(compat.text(s["status"].text).startswith("Next recording:"), s["status"].text)
        self.assertEqual(s["focus_title"].text, "")  # the big card says it itself
        self.assertEqual(compat.text(s["evening"].text), "Heute passt etwas Ruhiges \u00e4")
        notes = [o for o in self.session.opened if o[0] is self.tv.TVDialog]
        self.assertEqual(notes[-1][1][0].title, "Notice")
        notes[-1][2]((self.tv.dialogblock.OK, None))
        self.assertEqual([c[3] for c in self.box.calls if c[1] == "/api/v1/tv/inbox/seen"], [{"ids": ["n1"]}])
        self.keyname(s, "right")()  # RIGHT goes to the tiles beside the card
        self.assertEqual(s.pools["start_grid"].view[2], 0)  # the cursor went to the grid of tiles
        self.assertTrue(s["sg_ring"].shown)
        self.assertFalse(s["hero_focus"].shown)
        self.keyname(s, "left")()
        self.keyname(s, "down")()
        self.assertEqual(s["grid"].index, 0)  # the row New
        self.keyname(s, "up")()
        self.keyname(s, "ok")()
        self.assertTrue(self.session.opened[-1][0] in (self.tv.TVDetail, self.tv.TVSeries))
        self.keyname(s, "help")()
        self.assertIs(self.session.opened[-1][0], self.tv.TVDialog)

    def test_the_start_page_shows_a_state_when_the_box_is_offline_and_closes_clean(self):
        self.box.offline = True
        s = self.tv.TVScreen(self.session, "home", self.net, {"id": "home", "title": "tv.page.home", "source": "/api/v1/tv/home"}, {})
        for f in s.onLayoutFinish:
            f()
        self.assertEqual(s["state_title"].text, "DreamHub is not answering")
        s.close()
        self.assertIsNone(s.page)

    def _home(self):
        self.net.set_token("tok-secret")
        s = self.tv.TVScreen(self.session, "home", self.net, {"id": "home", "title": "tv.page.home", "source": "/api/v1/tv/home"}, {})
        for f in s.onLayoutFinish:
            f()
        return s

    def test_a_due_wizard_opens_as_a_dialog_over_the_start_page_and_its_result_goes_to_it(self):
        from test_m3 import ANSWER
        self.box.onboarding_answer = ANSWER
        self.tv.notices_pending = lambda: False
        s = self._home()
        opened = [o for o in self.session.opened if o[0] is self.tv.TVDialog]
        self.assertEqual(len(opened), 1)
        model = opened[0][1][0]
        self.assertEqual((model.kind, model.title), ("choice", "tv.onboarding.welcome"))
        self.assertIs(s.wizard.dialog, None)  # taken once, not shown twice
        opened[0][2]((self.tv.dialogblock.OK, 3))  # Don't show again
        self.assertEqual([c[3] for c in self.box.calls if c[1] == "/api/v1/tv/onboarding/dismiss"], [{"mode": "never"}])
        s.close()

    def _notifications(self, **attrs):
        """A `Tools.Notifications` as an image has it (R2, M-13): only the names given exist."""
        fake = types.ModuleType(str("Tools.Notifications"))
        for k, v in attrs.items():
            setattr(fake, k, v)
        tools = sys.modules["Tools"]
        had = getattr(tools, "Notifications", None)
        tools.Notifications = fake

        def restore():
            if had is None:
                del tools.Notifications
            else:
                tools.Notifications = had
        self.addCleanup(restore)

    def test_notices_pending_reads_the_list_of_the_older_images(self):
        self._notifications(notifications=[("a",)], current_notifications=[])
        self.assertTrue(self.tv.notices_pending())
        self._notifications(notifications=[], current_notifications=[])
        self.assertFalse(self.tv.notices_pending())

    def test_notices_pending_reads_the_queue_object_of_the_newer_images(self):
        self._notifications(notificationQueue=types.SimpleNamespace(queue=[("a",)]), current_notifications=[])
        self.assertTrue(self.tv.notices_pending())
        self._notifications(notificationQueue=types.SimpleNamespace(queue=[]), current_notifications=[])
        self.assertFalse(self.tv.notices_pending())

    def test_notices_pending_sees_the_notice_that_is_on_screen(self):
        self._notifications(notificationQueue=types.SimpleNamespace(queue=[]), current_notifications=[("shown",)])
        self.assertTrue(self.tv.notices_pending())

    def test_notices_pending_survives_names_an_image_does_not_have(self):
        self._notifications()
        self.assertFalse(self.tv.notices_pending())
        self._notifications(notificationQueue=None, notifications=None)
        self.assertFalse(self.tv.notices_pending())
        self._notifications(notificationQueue=types.SimpleNamespace(), notifications=[("a",)])  # one name is missing, the other counts
        self.assertTrue(self.tv.notices_pending())

    def test_the_wizard_waits_while_enigma2_has_notices_queued(self):
        from test_m3 import ANSWER
        self.box.onboarding_answer = ANSWER
        pending = [True]
        self.tv.notices_pending = lambda: pending[0]
        s = self._home()
        self.assertFalse([o for o in self.session.opened if o[0] is self.tv.TVDialog])
        pending[0] = False
        s._tick()
        self.assertTrue([o for o in self.session.opened if o[0] is self.tv.TVDialog])
        s.close()

    def test_an_old_backend_opens_no_wizard_and_the_settings_page_can_reopen_it(self):
        s = self._home()
        self.assertFalse([o for o in self.session.opened if o[0] is self.tv.TVDialog])
        s.close()
        from test_m3 import ANSWER
        self.box.onboarding_answer = dict(ANSWER, due=False, onboarded=True)
        st = self.open("settings", {"id": "settings", "title": "tv.page.settings", "source": "/api/v1/tv/settings"})
        self.assertFalse([o for o in self.session.opened if o[0] is self.tv.TVDialog])  # settings never start it by themselves
        st.wizard.start(reopen=True)
        self.assertTrue([o for o in self.session.opened if o[0] is self.tv.TVDialog])
        self.assertIn(("setup", "Set up this TV again"), [self.tv.common.SETUP_ENTRY] + [self.tv.common.PHONE_ENTRY])
        st.close()

    def test_the_settings_menu_hides_the_setup_entry_when_the_server_has_the_wizard_off(self):
        from test_m3 import ANSWER
        onboarding = self.tv.onboarding
        self.box.onboarding_answer = dict(ANSWER, due=False, onboarded=True)
        try:
            for enabled, shown in ((None, True), (True, True), (False, False)):
                onboarding.STATE["enabled"] = enabled
                st = self.open("settings", {"id": "settings", "title": "tv.page.settings", "source": "/api/v1/tv/settings"})
                self.session.opened = []
                st.page.dialog = None
                st.page.state = None
                st._page_menu()
                self.assertTrue(self.session.opened, "the menu did not open")
                menu = self.session.opened[-1][1][0]
                labels = [l if isinstance(l, str) else l[0] for l in getattr(menu, "lines", [])]
                self.assertEqual("Set up this TV again" in labels, shown, enabled)
                self.assertIn(self.tv.common.PHONE_ENTRY[1], labels)  # the plain QR entry stays
                st.close()
        finally:
            onboarding.STATE["enabled"] = None

    def test_the_settings_page_lists_the_schema(self):
        self.net.set_token("tok-secret")
        s = self.open("settings", {"id": "settings", "title": "tv.page.settings", "source": "/api/v1/tv/settings"})
        self.assertEqual(len(s["settings"].list), 9)
        self.assertEqual(s.title, "Settings")
        self.assertIn(("Sign in automatically", "On  (set on the phone)"), s["settings"].list)

    def test_the_settings_page_shows_the_profile_the_wizard_saved(self):  # G2 (rc3 box walk): a list read again drew as the old one
        self.net.set_token("tok-secret")
        s = self.open("settings", {"id": "settings", "title": "tv.page.settings", "source": "/api/v1/tv/settings"})
        before = list(s["settings"].list)
        self.box.sofa_values = dict(SETTINGS["values"], **{"tv.profile": 3})
        s._wizard_done(True)  # the wizard saved another profile
        self.box.flush()
        s._redraw()
        after = list(s["settings"].list)
        self.assertNotEqual(before, after)
        self.assertTrue(any("Living room" in b for a, b in after))

    def test_the_tonight_grid_is_one_list_widget_with_a_row_per_card(self):
        self.net.set_token("tok-secret")
        s = self.open("tonight", {"id": "tonight", "title": "tv.page.tonight", "source": "/api/v1/tv/tonight"})
        self.assertFalse([n for n in s.widgets if n.startswith("tg_")])  # no pool of 16 cards (about 80 widgets)
        self.keyname(s, "yellow")()  # the grid view
        self.assertEqual(len(s["tgrid"].list), 3)
        self.assertTrue(all(isinstance(a, str) for r in s["tgrid"].list for a in r[:2]))
        self.assertEqual(s["list"].list, [])
        self.keyname(s, "right")()
        self.assertEqual(s["tgrid"].index, 1)

    def test_the_tonight_screen_draws_the_list_and_a_silent_box_is_a_state(self):
        self.net.set_token("tok-secret")
        s = self.open("tonight", {"id": "tonight", "title": "tv.page.tonight", "source": "/api/v1/tv/tonight"})
        self.assertEqual(s.title, "TV picks for today")
        self.assertEqual(len(s["list"].list), 4)  # three broadcasts and the group row
        self.assertTrue(all(isinstance(a, str) for r in s["list"].list for a in r))
        self.assertEqual(s["seasons"].text, "TV picks for today")
        self.assertIn("Das Erste", s["side_text"].text)
        self.keyname(s, "down")()
        self.assertEqual(s["side_title"].text, "Film")
        self.keyname(s, "help")()
        self.assertIs(self.session.opened[-1][0], self.tv.TVDialog)
        self.box.tonight_answer = {"v": 1, "box": False, "items": []}
        s2 = self.open("tonight", {"id": "tonight", "title": "tv.page.tonight", "source": "/api/v1/tv/tonight"})
        self.assertEqual(s2["state_title"].text, "The box is not answering")
        s2.close()
        self.assertIsNone(s2.page)

    def test_a_setting_is_changed_through_the_preview_dialog_and_the_list_is_drawn_again(self):
        self.net.set_token("tok-secret")
        s = self.open("settings", {"id": "settings", "title": "tv.page.settings", "source": "/api/v1/tv/settings"})
        for _ in range(3):
            self.keyname(s, "down")()
        self.assertEqual(s.page.list.current().key, "tv.nextEpisode")
        self.keyname(s, "ok")()
        cls, args, cb = self.session.opened[-1]
        self.assertIs(cls, self.tv.TVDialog)
        self.assertEqual(args[0].kind, "plan")
        self.assertIn(("Offer the next episode", "‹ Off ›"), s["settings"].list)
        cb((self.tv.dialogblock.OK, None))  # a callback of enigma2: guarded
        self.assertIn(("Offer the next episode", "‹ On ›"), s["settings"].list)

    def test_a_dialog_opens_for_a_pin_and_its_keys_reach_the_model(self):
        self.box.pin = True
        s = self.open("menu")
        cls, args, cb = self.session.opened[-1]
        self.assertIs(cls, self.tv.TVDialog)
        d = cls(self.session, *args)
        for f in d.onLayoutFinish:
            f()
        for n in "1234":
            d["actions"].actions[n]()
        self.assertEqual(d["dialog_input"].text, u"● ".encode("utf-8") * 4 if bytes is str else u"● " * 4)
        closed = []
        d.close = lambda r=None: closed.append(r)
        d["actions"].actions["green"]()
        self.assertEqual(closed, [("ok", "1234")])
        cb(closed[0])
        self.assertEqual(self.swapped()[1][0], "mediathek")

    def test_left_deletes_the_last_pin_digit_and_the_strip_says_so(self):
        # F-022: the model had a backspace, the dialog bound no key to it
        self.box.pin = True
        self.open("menu")
        cls, args, cb = self.session.opened[-1]
        d = cls(self.session, *args)
        for f in d.onLayoutFinish:
            f()
        for n in "123":
            d["actions"].actions[n]()
        d["actions"].actions[self.tv.keys.key_of("left")]()
        self.assertEqual(d["dialog_input"].text, u"● ".encode("utf-8") * 2 if bytes is str else u"● " * 2)
        self.assertIn("LEFT", d["dialog_strip"].text)

    def test_the_picture_fetch_writes_loads_and_deletes_the_temporary_file(self):
        loaded = []
        self.net.set_token("tok-secret")
        sys.modules["Tools.LoadPixmap"].LoadPixmap = lambda path, cached=False: (loaded.append(os.path.exists(path)), "pm")[1]
        self.tv.LoadPixmap = sys.modules["Tools.LoadPixmap"].LoadPixmap
        got = []
        self.tv.make_fetch_image(self.net)(0, self.net.poster_url("k", 240), got.append)
        self.assertEqual(loaded, [True])
        self.assertEqual(got, ["pm"])
        self.assertEqual([f for f in os.listdir("/tmp") if f.startswith("dreamhub-tv-") and f.endswith(".jpg")], [])

    def test_a_failed_picture_is_none(self):
        self.box.offline = True
        got = []
        self.tv.make_fetch_image(self.net)(0, b"http://127.0.0.1:8765/api/v1/library/image?k=x&w=240", got.append)
        self.assertEqual(got, [None])


if __name__ == "__main__":
    unittest.main()

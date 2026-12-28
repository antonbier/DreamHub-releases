# -*- coding: utf-8 -*-
# U1 (T4a-01, T4a-02): a plan or question whose body did not draw cannot be confirmed, and on Python 2 a German catalogue (UTF-8 bytes) with an
# umlaut in a title or a channel no longer breaks the body. The pages are driven with the translator the box has and umlaut data.
from __future__ import unicode_literals
import os
import re
import sys
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "src"))
import compat  # noqa: E402
from dummy_backend import Box  # noqa: E402
import test_tvscreen as T  # noqa: E402

GERMAN = {"Record: %s": "Aufnehmen: %s", "Clashes with another timer: %s": "Kollidiert mit einem Timer: %s", "On the box: %s": "Auf der Box: %s",
          "Move %d recordings to the trash": "%d Aufnahmen in den Papierkorb", "Record this broadcast": "Diese Sendung aufnehmen",
          "The preview could not be shown.": "Die Vorschau konnte nicht angezeigt werden. Es wurde nichts geändert."}
UTC = time.gmtime
DESC = {"id": "tonight", "title": "tv.page.tonight", "block": "listdetail", "source": "/api/v1/tv/tonight"}


def umlauts():
    box = Box()
    box.tonight_answer = {"v": 1, "box": True, "items": [
        {"ref": "1:0:1", "id": 1, "title": "Tatort äö", "service": "Das Erste ä", "start": 1790003000, "end": 1790008000, "kind": "prime"},
        {"ref": "1:0:2", "id": 1, "title": "Tatort äö", "service": "ZDF ö", "start": 1790003000, "end": 1790008000, "kind": "prime"}]}
    return box


class Drawn(unittest.TestCase):
    def setUp(self):
        self.saved = T.install()
        T.FakeScreen.instances = []
        import importlib
        self.tv = importlib.import_module("dhpkg.tvscreen")
        self.session = T.FakeSession()
        self.dialog = self.tv.dialogblock  # the modules of the package the screen uses (one `Fmt` class, not two)
        self.net = self.tv.net
        self.tonight = importlib.import_module("dhpkg.pages.tonight")
        native = self.tv.facts.native
        self.tv._ = lambda s: native(GERMAN.get(s, s))

    def tearDown(self):
        T.restore(self.saved)

    def screen(self, model):
        d = self.tv.TVDialog(self.session, model)
        for f in d.onLayoutFinish:
            f()
        return d

    def text(self, d):
        return compat.text(d["dialog_text"].text)

    def page(self, box=None, warnings=()):
        box = box or umlauts()
        box.timer_warnings = list(warnings)
        n = self.net.Net(get_page=box)
        n.set_token("tok-secret")
        p = self.tonight.TonightPage(n, DESC, lambda: None, clock=lambda: 1790000000.0, localtime=UTC)
        p.start()
        return box, p

    # --- T4a-01: bytes with an umlaut meet a translated format

    def test_the_timer_preview_draws_with_a_german_catalogue_and_an_umlaut_title(self):
        box, p = self.page()
        p.key("ok")
        d = p.take_dialog() if p.dialog is None or p.dialog.kind != "choice" else None
        if d is None:  # two channels air it: the first channel is chosen
            p.take_dialog()
            p.dialog_done((self.dialog.OK, 0))
            d = p.take_dialog()
        scr = self.screen(d)
        self.assertEqual(d.kind, "plan")
        self.assertIn("Aufnehmen: Tatort äö", self.text(scr))
        self.assertFalse(d.undrawn)

    def test_a_format_with_bytes_and_numbers(self):
        tr = self.tv.tr
        self.assertEqual(compat.text(self.dialog.Fmt("Record: %s", "Tatort äö".encode("utf-8")).text(tr)), "Aufnehmen: Tatort äö")
        self.assertEqual(compat.text(self.dialog.Fmt("Move %d recordings to the trash", 3).text(tr)), "3 Aufnahmen in den Papierkorb")

    def test_the_trash_preview_names_a_box_with_an_umlaut(self):
        d = self.dialog.Dialog.plan("Move to the trash", [self.dialog.Fmt("On the box: %s", "Küche".encode("utf-8")), "Tatort äö"])
        self.assertIn("Auf der Box: Küche", self.text(self.screen(d)))

    # --- the guard: a body that did not draw cannot be confirmed

    def broken(self, model):
        """A catalogue with a wrong placeholder count: formatting the line raises, as an undrawn body does on the box."""
        native = self.tv.facts.native
        bad = dict(GERMAN, **{"Record: %s": "Aufnehmen: %s %s", "On the box: %s": "%s %s"})
        self.tv._ = lambda s: native(bad.get(s, s))
        return self.screen(model)

    def test_every_kind_that_confirms_refuses_the_confirm_key_after_a_failed_draw(self):
        fmt = [self.dialog.Fmt("Record: %s", "Tatort äö".encode("utf-8"))]
        for make in (lambda: self.dialog.Dialog.plan("Record this broadcast", fmt, green="Plan recording"), lambda: self.dialog.Dialog.confirm("Record this broadcast", fmt),
                     lambda: self.dialog.Dialog.countdown("Record this broadcast", fmt, 3)):
            m = make()
            scr = self.broken(m)
            self.assertTrue(m.undrawn)
            self.assertIn("Die Vorschau konnte nicht angezeigt werden. Es wurde nichts geändert.", self.text(scr))
            for action in ("ok", "green"):
                self.assertIsNone(m.key(action), (m.kind, action))
            if m.kind == "countdown":
                for _ in range(5):
                    m.tick()
            self.assertIsNone(m.result)
            self.assertEqual([k for k, _ in m.buttons()], ["red"])  # no confirm button either
            self.assertEqual(m.key("red"), (self.dialog.CANCEL, None))  # cancelling stays possible

    def test_the_tonight_page_never_applies_an_undrawn_preview(self):
        box, p = self.page()
        p.key("ok")
        p.take_dialog()
        p.dialog_done((self.dialog.OK, 0))
        d = p.take_dialog()
        scr = self.broken(d)
        self.assertIsNone(d.key("green"))
        self.assertIsNone(d.key("ok"))
        self.assertFalse([c for c in box.calls if c[1].endswith("/apply")])
        self.assertTrue(scr.model.undrawn)

    def test_no_page_builds_a_confirming_dialog_around_the_guard(self):
        """Every plan / question is made by Dialog.plan / Dialog.confirm (guarded in the model); nothing else makes kind plan."""
        src = os.path.join(HERE, "..", "src")
        offenders = []
        for root, _, files in os.walk(src):
            for f in files:
                path = os.path.join(root, f)
                if f.endswith(".py") and not path.endswith(os.path.join("blocks", "dialog.py")):
                    with compat.open_text(path) as fh:
                        for n, line in enumerate(fh, 1):
                            if re.search(r"Dialog\(\s*[\"']plan[\"']", line):
                                offenders.append("%s:%d" % (path, n))
        self.assertEqual(offenders, [])

    # --- T4a-02: the channel choice and the warnings with umlauts

    def test_the_channel_choice_and_the_warnings_of_a_merged_broadcast(self):
        box, p = self.page(warnings=[{"code": "timer.conflict", "params": {"with": [{"name": "Köln"}, {"name": "Küche"}]}}])
        p.key("ok")
        choice = p.take_dialog()
        self.assertEqual(choice.kind, "choice")
        self.assertIn("Das Erste ä", compat.text(choice.lines[0]))
        self.screen(choice)
        p.dialog_done((self.dialog.OK, 0))
        plan = p.take_dialog()
        scr = self.screen(plan)
        self.assertIn("Kollidiert mit einem Timer: Köln, Küche", self.text(scr))
        self.assertFalse(plan.undrawn)


if __name__ == "__main__":
    unittest.main()

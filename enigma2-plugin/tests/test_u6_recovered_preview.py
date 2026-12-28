# -*- coding: utf-8 -*-
# U6 (U4a-01): a plan / question / countdown whose body failed to draw stays cancel-only until a later draw of the WHOLE preview (every line,
# not just the visible window) succeeded. Scrolling away from a broken line does not unlock it.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "src"))
import test_u1_undrawn_plan as U  # noqa: E402


class Recovered(U.Drawn):
    def failing_once(self, model):
        """A screen whose first text write raises (a transient failure), drawn once."""
        d = self.tv.TVDialog(self.session, model)
        widget = d["dialog_text"]
        real = widget.setText
        state = {"n": 0}

        def flaky(text):
            state["n"] += 1
            if state["n"] == 1:
                raise RuntimeError("transient")
            return real(text)
        widget.setText = flaky
        for f in d.onLayoutFinish:
            f()
        return d

    def fmt(self):
        return [self.dialog.Fmt("Record: %s", "Tatort äö".encode("utf-8"))]

    def test_a_transient_failure_recovers_after_one_complete_draw(self):
        for make in (lambda: self.dialog.Dialog.plan("Record this broadcast", self.fmt(), green="Plan recording"),
                     lambda: self.dialog.Dialog.confirm("Record this broadcast", self.fmt()),
                     lambda: self.dialog.Dialog.countdown("Next in %d", self.fmt(), 3)):
            m = make()
            scr = self.failing_once(m)
            self.assertTrue(m.undrawn, m.kind)
            self.assertIsNone(m.key("green"))
            scr.draw()  # the retry draws the whole preview
            self.assertFalse(m.undrawn, m.kind)
            self.assertIn("Aufnehmen: Tatort äö", self.text(scr))
            self.assertEqual([k for k, _ in m.buttons()][0], "green")
            if m.kind == "countdown":
                for _ in range(3):
                    m.tick()
            else:
                m.key("green")
            self.assertEqual(m.result[0] if m.result else None, self.dialog.OK, m.kind)

    def test_scrolling_away_from_a_broken_line_does_not_unlock(self):
        lines = ["line %d" % n for n in range(15)]
        lines[2] = self.dialog.Fmt("Record: %s", "Tatort äö".encode("utf-8"))
        m = self.dialog.Dialog.plan("Record this broadcast", lines, green="Plan recording")
        scr = self.broken(m)  # a catalogue that breaks the Fmt line, which sits in the first window
        self.assertTrue(m.undrawn)
        for _ in range(6):  # the window now shows lines 5-14: the broken line is out of sight
            scr._key("down")
        self.assertEqual(m.top, 5)
        self.assertNotIn("Tatort", self.text(scr))
        self.assertTrue(m.undrawn)
        self.assertIsNone(m.key("green"))
        self.assertIsNone(m.key("ok"))
        self.assertEqual([k for k, _ in m.buttons()], ["red"])
        self.assertIn("Die Vorschau konnte nicht angezeigt werden", self.text(scr))

    def test_a_fixed_catalogue_unlocks_only_after_the_whole_list_converts(self):
        lines = ["line %d" % n for n in range(15)]
        lines[12] = self.dialog.Fmt("Record: %s", "Tatort äö".encode("utf-8"))
        m = self.dialog.Dialog.plan("Record this broadcast", lines, green="Plan recording")
        m.undrawn = True
        scr = self.broken(m)  # the window (0-9) is fine, line 12 is broken: still locked
        self.assertTrue(m.undrawn)
        native = self.tv.facts.native
        self.tv._ = lambda s: native(U.GERMAN.get(s, s))
        scr.draw()
        self.assertFalse(m.undrawn)
        self.assertEqual(m.key("green"), (self.dialog.OK, None))


if __name__ == "__main__":
    unittest.main()

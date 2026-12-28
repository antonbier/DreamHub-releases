# -*- coding: utf-8 -*-
# The launcher screen (src/DreamHubScreen.py): the scan instruction is said only while a code is on the screen,
# and an answer that arrives after the screen is closed touches no widget. No enigma2 here: the framework is faked.
from __future__ import unicode_literals
import json
import os
import sys
import types
import unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import compat  # noqa: E402

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.abspath(os.path.join(HERE, "..", "src"))


class Label(object):
    def __init__(self, text=""):
        self.text = text
        self.writes = 0

    def setText(self, t):
        self.writes += 1
        self.text = t


class Pixmap(object):
    def __init__(self):
        self.instance = types.SimpleNamespace(set=[], setPixmap=lambda pm: self.instance.set.append(pm))


class Screen(object):
    def __init__(self, session):
        self.onClose, self.onLayoutFinish, self.session = [], [], session
        self.widgets = {}

    def setTitle(self, t):
        pass

    def __setitem__(self, k, v):
        self.widgets[k] = v

    def __getitem__(self, k):
        return self.widgets[k]

    def close(self):
        for f in self.onClose:
            f()


class Launcher(unittest.TestCase):
    NAMES = ["Components", "Components.ActionMap", "Components.Label", "Components.Pixmap", "Screens", "Screens.Screen",
             "Tools", "Tools.LoadPixmap", "dhl", "dhl.backend", "dhl.DreamHubScreen"]

    def setUp(self):
        self.saved = dict((n, sys.modules.get(n)) for n in self.NAMES)

        def mod(name, **attrs):
            m = compat.ModuleType(name)
            m.__dict__.update(attrs)
            sys.modules[name] = m
            return m
        mod("Components")
        mod("Components.ActionMap", ActionMap=lambda *a, **k: None)
        mod("Components.Label", Label=Label)
        mod("Components.Pixmap", Pixmap=Pixmap)
        mod("Screens")
        mod("Screens.Screen", Screen=Screen)
        mod("Tools")
        self.pixmap = "pm"
        mod("Tools.LoadPixmap", LoadPixmap=lambda path, cached=False: self.pixmap)
        pkg = mod("dhl", PluginVersion="1.0", _=lambda s: s)
        pkg.__path__ = [SRC]
        self.asked = []
        mod("dhl.backend", fetchHealth=lambda ok, bad: self.asked.append(("health", ok, bad)),
            fetchQR=lambda ok, bad, text=None: self.asked.append(("qr", ok, bad, text)))
        self.mod = compat.load_module("dhl.DreamHubScreen", os.path.join(SRC, "DreamHubScreen.py"))
        self.mod.QR_TMP_PATH = os.path.join(os.environ.get("TMPDIR", "/tmp"), "dreamhub_qr_test.png")
        self.mod.LOG_PATH = os.devnull
        self.mod.unicode = type(str("unicode"), (), {})  # a Python 2 builtin the screen names; never an instance here
        self.s = self.mod.DreamHubScreen(object())
        self.s.start()

    def tearDown(self):
        for n, m in self.saved.items():
            if m is None:
                sys.modules.pop(n, None)
            else:
                sys.modules[n] = m

    def health(self, address="http://192.168.10.8:8765", version="1.0"):
        d = {"version": version}
        if address is not None:
            d["address"] = address
        self.s.gotHealth(json.dumps(d))

    def hint(self):
        return self.s["hint"].text

    def test_no_scan_instruction_before_a_code_is_there(self):
        self.assertEqual(self.hint(), "")  # opened: the backend is still asked
        self.health()
        self.assertEqual(self.hint(), "")  # the address is known, the picture is on its way
        self.assertEqual([a[0] for a in self.asked], ["health", "qr"])
        self.s.gotQR(b"png")
        self.assertIn("Scan this code", self.hint())
        self.assertEqual(self.s["qr"].instance.set, ["pm"])

    def test_no_address_says_so_and_asks_for_no_picture(self):
        self.health(address=None)
        self.assertIn("No address a phone can use", self.s["address"].text)
        self.assertEqual(self.hint(), "")
        self.assertEqual([a[0] for a in self.asked], ["health"])

    def test_a_failed_picture_request_clears_the_instruction_and_keeps_the_address(self):
        self.health()
        self.s.qrFailed("boom")
        self.assertEqual(self.hint(), "")
        self.assertIn("http://192.168.10.8:8765", self.s["address"].text)

    def test_an_undecodable_picture_clears_the_instruction(self):
        self.health()
        self.pixmap = None
        self.s.gotQR(b"not a png")
        self.assertEqual(self.hint(), "")
        self.assertEqual(self.s["qr"].instance.set, [])
        self.assertIn("http://192.168.10.8:8765", self.s["address"].text)

    def test_an_unreachable_backend_shows_no_instruction(self):
        self.s.healthFailed(None)
        self.assertEqual(self.hint(), "")
        self.assertIn("not reachable", self.s["status"].text)

    def test_nothing_is_written_after_close(self):
        for call in (lambda: self.health(), lambda: self.s.healthFailed("x"), lambda: self.s.qrFailed("x"), lambda: self.s.gotQR(b"png")):
            self.setUp()
            self.s.close()
            before = dict((k, w.writes) for k, w in self.s.widgets.items() if isinstance(w, Label))
            call()
            after = dict((k, w.writes) for k, w in self.s.widgets.items() if isinstance(w, Label))
            self.assertEqual(before, after)
            self.assertEqual(self.s["qr"].instance.set, [])
        self.setUp()
        self.s.close()
        self.health()
        self.assertEqual([a[0] for a in self.asked], ["health"])  # and no picture is asked for


if __name__ == "__main__":
    unittest.main()

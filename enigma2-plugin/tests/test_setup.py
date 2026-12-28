# -*- coding: utf-8 -*-
# DreamHubSetup: the switches are edited on copies and reach the global settings only by a successful save (rc5, Codex round 2/3).
from __future__ import unicode_literals
import importlib
import os
import sys
import types
import unittest

SRC = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src")
NAMES = ("Components", "Components.ActionMap", "Components.config", "Components.ConfigList", "Components.Label", "enigma", "Screens", "Screens.MessageBox", "Screens.Screen", "dhs", "dhs.portcfg", "dhs.DreamHubScreen")


class Elem(object):
    def __init__(self, default=False):
        self.default, self.value, self.saved, self.saved_value = default, default, default, default

    def save(self):
        self.saved = self.saved_value = self.value


class Number(Elem):
    pass


class Box(object):
    TYPE_ERROR, TYPE_YESNO = 1, 2


class Fixture(unittest.TestCase):
    def setUp(self):
        self.saved = dict((n, sys.modules.get(n)) for n in NAMES)

        def mod(name, **kw):
            m = types.ModuleType(str(name))
            m.__dict__.update(kw)
            sys.modules[name] = m
            return m
        self.cfgfile = types.SimpleNamespace(fail=False, saves=0)

        def save():
            if self.cfgfile.fail:
                raise IOError("disk full")
            self.cfgfile.saves += 1
        dh = types.SimpleNamespace(fileWrite=Elem(False), settingsWrite=Elem(False), mainMenu=Elem(True), save=lambda: None)
        self.dh = dh
        mod("Components")
        mod("Components.ActionMap", ActionMap=lambda *a, **k: None)
        mod("Components.config", ConfigNumber=Number, ConfigYesNo=Elem, config=types.SimpleNamespace(plugins=types.SimpleNamespace(dreamhub=dh)),
            configfile=types.SimpleNamespace(save=save), getConfigListEntry=lambda label, e: (label, e))
        mod("Components.ConfigList", ConfigListScreen=type(str("CLS"), (), {"__init__": lambda self, *a, **k: None}))
        mod("Components.Label", Label=lambda t: t)
        mod("enigma", eConsoleAppContainer=type(str("C"), (), {"execute": lambda self, c: None}))
        mod("Screens")
        mod("Screens.MessageBox", MessageBox=Box)
        mod("Screens.Screen", Screen=type(str("S"), (), {"__init__": lambda self, session: setattr(self, "session", session), "setTitle": lambda self, t: None, "__setitem__": lambda self, k, v: None}))
        pkg = mod("dhs", _=lambda s: s)
        pkg.__path__ = [SRC]
        self.written = []
        mod("dhs.portcfg", RESTART_CMD="x", readPort=lambda: 8765, writePort=lambda p: self.written.append(p))
        mod("dhs.DreamHubScreen", KEY_RED="#f00", KEY_GREEN="#0f0")
        self.mod = importlib.import_module("dhs.DreamHubSetup")
        self.opened = []
        self.session = types.SimpleNamespace(open=lambda *a, **k: self.opened.append(a), openWithCallback=lambda cb, *a, **k: self.opened.append((cb,) + a))
        self.screen = self.mod.DreamHubSetup(self.session)
        self.screen.close = lambda: self.opened.append("closed")
        self.copy = dict((name, copy) for name, copy, real in self.screen.copies)

    def tearDown(self):
        for n in list(sys.modules):
            if n.startswith("dhs"):
                del sys.modules[n]
        for n, m in self.saved.items():
            if m is None:
                sys.modules.pop(n, None)
            else:
                sys.modules[n] = m

    def test_a_toggle_is_not_live_until_it_is_saved(self):
        self.copy["fileWrite"].value = True
        self.copy["mainMenu"].value = False
        self.assertFalse(self.dh.fileWrite.value)  # the web side reads this: nothing live yet
        self.assertTrue(self.dh.mainMenu.value)
        self.screen.keyCancel()
        self.assertFalse(self.dh.fileWrite.value)
        self.assertTrue(self.dh.mainMenu.value)

    def test_the_copies_start_from_the_saved_values_not_the_defaults(self):
        self.assertTrue(self.copy["mainMenu"].value)
        self.dh.settingsWrite.value = True
        again = self.mod.DreamHubSetup(self.session)
        self.assertTrue(dict((n, c) for n, c, r in again.copies)["settingsWrite"].value)

    def test_save_keeps_the_switches(self):
        self.copy["fileWrite"].value = True
        self.copy["mainMenu"].value = False
        self.screen.port.value = 8765
        self.screen.keySave()
        self.assertTrue(self.dh.fileWrite.saved)
        self.assertFalse(self.dh.mainMenu.saved)
        self.assertEqual(self.cfgfile.saves, 1)
        self.assertEqual(self.opened[-1], "closed")

    def test_a_wrong_port_keeps_nothing(self):
        self.copy["fileWrite"].value = True
        self.screen.port.value = 80
        self.screen.keySave()
        self.assertFalse(self.dh.fileWrite.value)
        self.assertEqual(self.cfgfile.saves, 0)

    def test_a_new_port_keeps_nothing_before_the_yes(self):
        self.copy["settingsWrite"].value = True
        self.screen.port.value = 9000
        self.screen.keySave()
        self.assertFalse(self.dh.settingsWrite.value)
        self.screen.portConfirmed(False)  # a no
        self.assertFalse(self.dh.settingsWrite.value)
        self.assertEqual(self.written, [])
        self.screen.portConfirmed(True)
        self.assertEqual(self.written, [9000])
        self.assertTrue(self.dh.settingsWrite.saved)

    def test_a_failed_save_puts_the_old_values_back_and_says_so(self):
        self.copy["fileWrite"].value = True
        self.screen.port.value = 8765
        self.cfgfile.fail = True
        self.screen.keySave()
        self.assertFalse(self.dh.fileWrite.value)  # never live after a failed save
        self.assertFalse(self.dh.fileWrite.saved_value)  # and not what the next flush of the settings writes
        self.assertNotIn("closed", self.opened)
        self.assertTrue(any(isinstance(o, tuple) and "could not be saved" in str(o[1]) for o in self.opened))

    def test_a_confirmed_port_with_a_failed_switch_save_still_restarts_and_keeps_the_error_on_screen(self):
        self.copy["fileWrite"].value = True
        self.screen.port.value = 9000
        self.screen.keySave()
        self.cfgfile.fail = True
        restarted = []
        self.screen.console = None
        self.screen.portConfirmed(True)
        self.assertEqual(self.written, [9000])  # the port is written: no way back
        self.assertNotIn("closed", self.opened)  # the error stays
        self.assertFalse(self.dh.fileWrite.value)
        # a retry: back to the old port number must be written again (the backend runs on 9000 now), the same number is no change
        self.cfgfile.fail = False
        self.screen.port.value = 8765
        self.screen.keySave()
        self.assertEqual(self.opened[-1][0], self.screen.portConfirmed)  # a confirmation is asked


if __name__ == "__main__":
    unittest.main()

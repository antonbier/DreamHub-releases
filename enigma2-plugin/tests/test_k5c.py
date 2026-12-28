# -*- coding: utf-8 -*-
# K5c of docs/PLAN_TV_HOME_SHORTCUTS.md (K-03, K-04): the targets `apps` and `discover` resolve to the plugin's own pages; the Aufnahmen shortcut
# opens the separate Recordings page when there is no folder mode (K-04).
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from pages import descriptor, navigation  # noqa: E402
from test_k3 import PAGES, env, tile  # noqa: E402

APP = {"id": "ext-x", "title": "X", "block": "month"}


def open_first(tiles, descriptors):
    p = env(tiles, descriptors).page
    p.key("right")
    p.key("ok")
    return p.take_open()


class Own(unittest.TestCase):
    def tearDown(self):
        navigation.set_pages([])
        navigation.FLAGS["discover"] = False

    def test_apps_opens_the_apps_page(self):
        navigation.set_pages([APP])
        d = open_first([tile("apps", "apps", None, "tv.page.apps")], PAGES)
        self.assertEqual(d["id"], "apps")
        self.assertEqual(descriptor.kind_of(d), "apps")

    def test_discover_opens_the_discover_page_when_negotiated(self):
        navigation.FLAGS["discover"] = True
        d = open_first([tile("discover", "discover", None, "tv.page.discover")], PAGES)
        self.assertEqual(d["id"], "discover")
        self.assertEqual(descriptor.kind_of(d), "mediathek")

    def test_discover_opens_nothing_when_not_negotiated(self):
        self.assertIsNone(open_first([tile("discover", "discover", None, "tv.page.discover")], PAGES))


class RecordingsWithoutFolders(unittest.TestCase):
    def test_the_separate_recordings_page_is_opened(self):
        rec = {"id": "recordings", "block": "list"}
        d = open_first([tile("mediathek:recordings", "mediathek", "recordings", "tv.tab.recordings")], dict(PAGES, recordings=rec))
        self.assertEqual(d["id"], "recordings")
        self.assertEqual(descriptor.entry_kind(d), "recordings")

    def test_with_folder_mode_it_is_the_folder_screen(self):
        d = open_first([tile("mediathek:recordings", "mediathek", "recordings", "tv.tab.recordings")], PAGES)
        self.assertEqual(descriptor.entry_kind(d), "folders")


if __name__ == "__main__":
    unittest.main()

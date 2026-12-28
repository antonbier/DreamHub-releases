# -*- coding: utf-8 -*-
# piconset.py: the TV's active picon set first, and the file names the TV's own list tries (R5).
from __future__ import unicode_literals
import os
import shutil
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
import piconset as ps  # noqa: E402


class Names(unittest.TestCase):
    def test_a_tuner_channel(self):
        n = ps.names("1:0:19:283D:3FB:1:C00000:0:0:0:")
        self.assertIn("1_0_19_283D_3FB_1_C00000_0_0_0.png", n)

    def test_an_internet_entry_with_an_identity_of_its_own(self):
        n = ps.names("4097:0:1:5A:7B:1:D1AB0000:0:0:0:http%3a//x.example/a.m3u8:Name")
        self.assertIn("1_0_1_5A_7B_1_D1AB0000_0_0_0.png", n)
        self.assertIn("4097_0_1_5A_7B_1_D1AB0000_0_0_0.png", n)

    def test_dvb_t_and_flags(self):
        n = ps.names("1:64:1:3E9:1F4:1:EEEE0A1B:0:0:0:")
        self.assertIn("1_0_1_3E9_1F4_1_EEEE0000_0_0_0.png", n)

    def test_nothing_for_no_reference(self):
        self.assertEqual(ps.names(""), [])


class Folders(unittest.TestCase):
    def setUp(self):
        self.d = tempfile.mkdtemp()

    def tearDown(self):
        shutil.rmtree(self.d)

    def make(self, *parts):
        p = os.path.join(self.d, *parts)
        os.makedirs(p)
        return p + "/"

    def test_the_active_set_comes_first_and_only_when_it_exists(self):
        active = self.make("pool", "active")
        other = self.make("pool", "aaa")
        gp = os.path.join(self.d, "gpsettings")
        with open(gp, "w") as f:
            f.write("config.a=1\nconfig.gwidgets.picon_channel=%s\n" % active.rstrip("/"))
        dirs = ps.folders(gp, standard=[], pool=os.path.join(self.d, "pool"))
        self.assertEqual(dirs[0], active)
        self.assertIn(other, dirs)
        self.assertEqual(len(dirs), len(set(dirs)))
        with open(gp, "w") as f:
            f.write("config.gwidgets.picon_channel=/nonexistent/x\n")
        self.assertEqual(ps.folders(gp, standard=[], pool=os.path.join(self.d, "pool"))[0], other)

    def test_find_prefers_the_active_set(self):
        active = self.make("pool", "zzz")
        other = self.make("pool", "aaa")
        for d in (active, other):
            open(d + "1_0_19_283D_3FB_1_C00000_0_0_0.png", "w").close()
        gp = os.path.join(self.d, "gp")
        with open(gp, "w") as f:
            f.write("config.gwidgets.picon_channel=%s/\n" % active.rstrip("/"))
        dirs = ps.folders(gp, standard=[], pool=os.path.join(self.d, "pool"))
        self.assertEqual(ps.find("1:0:19:283D:3FB:1:C00000:0:0:0:", dirs), active + "1_0_19_283D_3FB_1_C00000_0_0_0.png")
        self.assertIsNone(ps.find("1:0:19:9999:1:1:C00000:0:0:0:", dirs))

    def test_the_merlin_layout_a_folder_that_is_a_link_with_files_that_are_links(self):
        # reported for the Merlin image: /data/picon is a link to /data/picon_220x132, and a pack's files may be links
        pool = self.make("pool_files")
        real = self.make("picon_220x132")
        open(pool + "x.png", "w").close()
        os.symlink(pool + "x.png", real + "1_0_19_283D_3FB_1_C00000_0_0_0.png")
        link = os.path.join(self.d, "picon")
        os.symlink(real.rstrip("/"), link)
        dirs = ps.folders(os.path.join(self.d, "none"), standard=[link + "/"], pool=os.path.join(self.d, "nopool"))
        self.assertEqual(dirs, [link + "/"])
        self.assertEqual(ps.find("1:0:19:283D:3FB:1:C00000:0:0:0:", dirs), link + "/1_0_19_283D_3FB_1_C00000_0_0_0.png")

    def test_a_dangling_link_is_not_a_picon(self):
        d = self.make("set")
        os.symlink(os.path.join(self.d, "gone.png"), d + "1_0_19_283D_3FB_1_C00000_0_0_0.png")
        self.assertIsNone(ps.find("1:0:19:283D:3FB:1:C00000:0:0:0:", [d]))


if __name__ == "__main__":
    unittest.main()

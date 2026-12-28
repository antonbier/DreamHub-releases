# -*- coding: utf-8 -*-
# rc5: the screens are laid out on 2560 x 1440 and drawn on the desktop of the skin that is on (a Merlin user's Full HD skin
# showed a corner of them). blocks/scale.py multiplies every number of a composed skin; at 2560 x 1440 nothing changes.
from __future__ import unicode_literals
import os
import re
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
SRC = os.path.join(HERE, "..", "src")
sys.path.insert(0, SRC)
from blocks import common, layout, scale  # noqa: E402
from pages import descriptor  # noqa: E402

KINDS = sorted(descriptor.BLOCKS)
OWN = {"film": ("detail", "chips_db"), "series": ("episodes", "filterbar", "chips_sc")}
SKIN = common.SkinInfo(common.LAYOUTS, common.COLOURS)


def compose(kind):
    blocks = OWN[kind] if kind in OWN else descriptor.blocks_for(kind)
    return common.compose("T_" + kind, blocks, SKIN)


class Desktop(unittest.TestCase):
    def tearDown(self):
        scale.set_desktop(None, None)

    def test_the_factor_of_the_three_desktops(self):
        for size, f in (((2560, 1440), 1.0), ((1920, 1080), 0.75), ((1280, 720), 0.5), ((3840, 2160), 1.5)):
            scale.set_desktop(*size)
            self.assertEqual(scale.factor(), f, size)
            self.assertEqual(scale.screen_size(), size)

    def test_nonsense_reads_leave_the_grid_alone(self):
        for size in ((0, 0), (100, 100), (-5, 1080)):
            scale.set_desktop(*size)
            self.assertEqual(scale.factor(), 1.0, size)
        scale.set_desktop(20000, 20000)
        self.assertEqual(scale.factor(), scale.MAX_FACTOR)  # never a jump back to the design grid
        self.assertEqual(scale.factor_for(None, 1080), 1.0)

    def test_a_desktop_that_is_not_16_to_9_fits_in_both_directions(self):
        scale.set_desktop(1920, 1200)
        self.assertEqual(scale.factor(), 0.75)
        scale.set_desktop(1600, 1080)
        self.assertEqual(scale.factor(), 0.625)

    def test_rounding_is_half_up_on_both_pythons_and_a_size_never_vanishes(self):
        self.assertEqual(scale.px(5, 0.5), 3)  # 2.5 rounds up (Python 2.7's and 3's round() differ here)
        self.assertEqual(scale.px(1, 0.4), 1)
        self.assertEqual(scale.px(0, 0.5), 0)
        self.assertEqual(scale.px(-5, 0.5), -2)  # a negative offset (floor of -2.5 + 0.5)

    def test_fonts_are_rounded_down_and_stay_readable(self):
        self.assertEqual(scale.font(46, 0.75), 34)  # 34.5: a text must not outgrow its scaled box
        self.assertEqual(scale.font(16, 0.5), 10)
        self.assertEqual(scale.font(32, 1.0), 32)

    def test_at_the_design_size_nothing_is_touched(self):
        scale.set_desktop(2560, 1440)
        text = '<screen size="2560,1440"><widget position="1,2" size="3,4" font="Regular;30"/>MultiContentEntryPixmapAlphaTest(pos=(1, 2), size=(3, 4), png=1)</screen>'
        self.assertIs(scale.scale_skin(text), text)
        self.assertEqual(scale.point(7, 9), (7, 9))
        self.assertEqual(scale.picture("ring_apps.png"), "ring_apps.png")
        for kind in KINDS + sorted(OWN):
            xml = compose(kind)
            self.assertIsNone(re.search(r"(ring|tile)_[a-z]+@\d+", xml), kind)
            self.assertIn('size="2560,1440"', xml, kind)

    def test_every_number_of_a_skin_is_scaled(self):
        text = ('<widget position="100,20" size="760,150" font="Bold;32" cornerRadius="8" margin="10,4" zPosition="5" backgroundColor="#10141a"/>\n'
                '<convert>MultiContentEntryText(pos=(10, 0), size=(300, 40), font=0, flags=RT_HALIGN_LEFT, text=1, color=0xffffff), '
                'MultiContentEntryPixmapAlphaTest(pos=(1, 2), size=(8, 4), png=4), "fonts": [gFont("Bold", 34), gFont("Regular", 26)], '
                '"itemWidth": 400, "itemHeight": 150 selectionPixmap="/x/ring_apps.png"</convert>')
        out = scale.scale_skin(text, 0.5)
        self.assertIn('position="50,10" size="380,75" font="Bold;16" cornerRadius="4" margin="5,2" zPosition="5" backgroundColor="#10141a"', out)
        self.assertIn("pos=(5, 0), size=(150, 20), font=0, flags=RT_HALIGN_LEFT, text=1, color=0xffffff", out)
        self.assertIn("pos=(1, 1), size=(4, 2), png=4)", out)  # a picture of a cell is decoded at the scaled size, no flag is added (tvscreen._load_scaled)
        self.assertNotIn("BT_SCALE", out)
        self.assertIn('gFont("Bold", 17), gFont("Regular", 13)', out)
        self.assertIn('"itemWidth": 200, "itemHeight": 75', out)
        self.assertIn("/x/ring_apps@1280.png", out)

    def test_the_picture_variants_follow_the_desktop(self):
        self.assertEqual(scale.picture("ring_apps.png", 0.75), "ring_apps@1920.png")
        self.assertEqual(scale.picture("tile_apps.png", 0.5), "tile_apps@1280.png")
        self.assertEqual(scale.picture("tile_apps.png", 1.5), "tile_apps@3840.png")
        self.assertEqual(scale.picture("ring_apps.png", 0.62), "ring_apps.png")  # no picture made for it: the design one
        for name in ("ring_apps", "ring_board", "ring_grid", "ring_tonight", "tile_apps", "tile_tonight"):
            for width in scale.VARIANT_WIDTHS:
                self.assertTrue(os.path.exists(os.path.join(SRC, "%s@%d.png" % (name, width))), (name, width))

    def test_the_variants_have_the_size_the_cell_has(self):
        import struct

        def png_size(path):
            with open(path, "rb") as f:
                return struct.unpack(">II", f.read(24)[16:24])
        for width in scale.VARIANT_WIDTHS:
            scale.set_desktop(width, width * 9 // 16)
            for ring, kind in (("ring_apps", "apps"), ("ring_board", "home"), ("ring_grid", "mediathek"), ("ring_tonight", "tonight")):
                xml = compose(kind)
                self.assertIn(ring + "@%d.png" % width, xml)
                lists = [x for x in xml.split("</widget>") if ring + "@" in x]
                iw = int(re.search(r'"itemWidth": (\d+)', lists[0]).group(1))
                ih = int(re.search(r'"itemHeight": (\d+)', lists[0]).group(1))
                self.assertEqual(png_size(os.path.join(SRC, "%s@%d.png" % (ring, width))), (iw, ih), (ring, width))  # the ring of the composed cell, to the pixel

    def test_the_size_of_a_picture_is_read_from_its_bytes(self):
        import struct
        png = b"\x89PNG\r\n\x1a\n" + struct.pack(">I", 13) + b"IHDR" + struct.pack(">II", 240, 360) + b"\x08\x06\x00\x00\x00"
        self.assertEqual(scale.image_size(png), (240, 360))
        # a JPEG: SOI, an APP0 segment, then SOF0 (height 360, width 240)
        jpg = b"\xff\xd8" + b"\xff\xe0" + struct.pack(">H", 16) + b"JFIF\x00" + b"\x01\x01\x00\x00\x01\x00\x01\x00\x00" + b"\xff\xc0" + struct.pack(">HBHHB", 11, 8, 360, 240, 3) + b"\x00" * 12
        self.assertEqual(scale.image_size(jpg), (240, 360))
        for junk in (b"", b"GIF89a", b"\xff\xd8\xff", b"\x89PNG\r\n\x1a\n"):
            self.assertIsNone(scale.image_size(junk))
        scale.set_desktop(1920, 1080)
        self.assertEqual(scale.scaled_image_size(png), (180, 270))
        scale.set_desktop(3840, 2160)
        self.assertIsNone(scale.scaled_image_size(png))  # never decoded larger than it comes (memory)
        scale.set_desktop(2560, 1440)
        self.assertIsNone(scale.scaled_image_size(png))  # at the design size the picture is decoded as it always was

    def test_the_small_first_start_screens_follow_a_1280_grid(self):
        text = '<screen position="center,center" size="760,480"><widget position="30,30" size="260,260" font="Regular;24" itemHeight="48"/></screen>'
        scale.set_desktop(1280, 720)
        self.assertEqual(scale.legacy_skin(text), text)
        scale.set_desktop(1920, 1080)
        out = scale.legacy_skin(text)
        self.assertIn('position="center,center" size="1140,720"', out)
        self.assertIn('position="45,45" size="390,390" font="Regular;36" itemHeight="72"', out)

    def test_every_screen_stays_inside_the_desktop_and_the_fonts_scale(self):
        for size in ((1920, 1080), (1280, 720), (3840, 2160)):
            scale.set_desktop(*size)
            w, h = scale.screen_size()
            design_fonts = None
            for kind in KINDS + sorted(OWN):
                xml = compose(kind)
                self.assertIn('size="%d,%d"' % (w, h), xml.split(">", 1)[0], (size, kind))
                for m in re.finditer(r'<(?:widget|eLabel)\b[^>]*?position="(-?\d+),(-?\d+)"[^>]*?size="(\d+),(\d+)"', xml):
                    x, y, ww, hh = [int(v) for v in m.groups()]
                    self.assertLessEqual(x + ww, w + 2, (size, kind, m.group(0)[:90]))
                    self.assertLessEqual(y + hh, h + 2, (size, kind, m.group(0)[:90]))
                    self.assertGreaterEqual(x, 0)
                for m in re.finditer(r'font="[A-Za-z]+;(\d+)"', xml):
                    self.assertGreaterEqual(int(m.group(1)), 10)
            scale.set_desktop(2560, 1440)
            design_fonts = sorted(set(int(v) for k in KINDS for v in re.findall(r'font="[A-Za-z]+;(\d+)"', compose(k))))
            scale.set_desktop(*size)
            seen = sorted(set(int(v) for k in KINDS for v in re.findall(r'font="[A-Za-z]+;(\d+)"', compose(k))))
            self.assertEqual(seen, sorted(set(scale.font(v) for v in design_fonts)), size)

    def test_list_item_heights_and_template_entries_scale(self):
        scale.set_desktop(2560, 1440)
        base = compose("apps")
        scale.set_desktop(1920, 1080)
        small = compose("apps")
        h_base = int(re.search(r'"itemHeight": (\d+)', base).group(1))
        self.assertEqual(int(re.search(r'"itemHeight": (\d+)', small).group(1)), scale.px(h_base, 0.75))
        self.assertEqual(h_base, layout.APPS_APPS_ITEM_H)
        self.assertIn("gFont(", small)
        self.assertIn("ring_apps@1920.png", small)
        self.assertNotIn("ring_apps.png", small)

    def test_the_pictures_get_a_scale_flag_only_when_the_desktop_is_not_the_design_size(self):
        for block, name in (("start", "hero_navpic"), ("states", "logo"), ("detail", "detail_star"), ("grid", "preview_star")):
            scale.set_desktop(2560, 1440)
            design = re.findall(r'<widget[^>]*name="%s"[^>]*>' % name, common.compose("T_" + block, ("states", block), SKIN))
            self.assertTrue(design, name)
            self.assertNotIn("scale=", design[0], name)  # byte for byte the skin of before
            scale.set_desktop(1920, 1080)
            found = re.findall(r'<widget[^>]*name="%s"[^>]*>' % name, common.compose("T_" + block, ("states", block), SKIN))
            self.assertEqual(found[0].count('scale="1"'), 1, name)

    def test_a_list_keeps_its_columns_and_rows(self):
        # the Apps list: 2360 wide, cells 590 wide: four to a row; 1770 / 443 would give three (found by Codex, rc5 round 1)
        scale.set_desktop(1920, 1080)
        xml = compose("apps")
        box = re.search(r'<widget[^>]*render="Listbox"[^>]*size="(\d+),(\d+)"', xml)
        iw = int(re.search(r'"itemWidth": (\d+)', xml).group(1))
        ih = int(re.search(r'"itemHeight": (\d+)', xml).group(1))
        self.assertEqual(int(box.group(1)) // iw, 4)
        scale.set_desktop(2560, 1440)
        design = compose("apps")
        dh = int(re.search(r'"itemHeight": (\d+)', design).group(1))
        dbox = re.search(r'<widget[^>]*render="Listbox"[^>]*size="(\d+),(\d+)"', design)
        self.assertEqual(int(box.group(2)) // ih, int(dbox.group(2)) // dh)  # the same rows as the design

    def test_every_list_has_as_many_columns_and_rows_as_on_the_design_grid(self):
        def lists(xml):
            out = []
            for m in re.finditer(r'<widget[^>]*render="Listbox"[^>]*>', xml):
                tag = m.group(0)
                if tag.endswith("/>"):
                    continue
                size = re.search(r'size="(\d+),(\d+)"', tag)
                margin = re.search(r'margin="(\d+),(\d+)"', tag)
                body = xml[m.end():xml.index("</widget>", m.end())]
                iw, ih = re.search(r'"itemWidth": (\d+)', body), re.search(r'"itemHeight": (\d+)', body)
                mx, my = (int(margin.group(1)), int(margin.group(2))) if margin and 'mode="grid"' in tag else (0, 0)
                w, h = int(size.group(1)), int(size.group(2))
                cols = (w + mx) // (int(iw.group(1)) + mx) if iw and 'mode="grid"' in tag else 1
                rows = (h + my) // (int(ih.group(1)) + my) if ih else 1
                out.append((re.search(r'source="(\w+)"', tag).group(1), cols, rows))
            return out
        for kind in KINDS + sorted(OWN):
            scale.set_desktop(2560, 1440)
            design = lists(compose(kind))
            for size in ((1920, 1080), (1280, 720), (3840, 2160), (1600, 900), (1366, 768)):
                scale.set_desktop(*size)
                self.assertEqual(lists(compose(kind)), design, (kind, size))

    def test_the_legacy_screens_only_grow_and_never_jump_back(self):
        text = '<screen position="center,center" size="760,480"><widget position="30,30" size="260,260" font="Regular;24"/><widget name="qr" position="1,1" size="2,2" alphatest="blend" /></screen>'
        sizes = []
        for size in ((1280, 720), (1920, 1080), (2560, 1440), (3840, 2160)):
            scale.set_desktop(*size)
            out = scale.legacy_skin(text)
            sizes.append(int(re.search(r'size="(\d+),', out).group(1)))
            if size == (1280, 720):
                self.assertNotIn("scale=", out)
            else:
                self.assertEqual(len(re.findall(r'name="qr"[^>]*scale="1"', out)), 1, size)
        self.assertEqual(sizes, sorted(sizes))
        self.assertEqual(sizes[0], 760)
        self.assertEqual(sizes[-1], 2280)

    def test_the_fonts_of_a_scaled_skin_are_still_replaced_for_a_skin_without_bold(self):
        from blocks import common as c
        info = c.SkinInfo(c.LAYOUTS, c.COLOURS, ["Regular"])
        scale.set_desktop(1920, 1080)
        xml = c.compose("T_apps", descriptor.blocks_for("apps"), info)
        self.assertNotIn("Bold", xml)


if __name__ == "__main__":
    unittest.main()

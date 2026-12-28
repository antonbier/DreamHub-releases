# -*- coding: utf-8 -*-
# The skin font check (src/skinfonts.py): a skin without the font the plugin names must never get a
# screen built (a Dreambox Two froze on the C++ `map::at` of enigma2's text renderer). No enigma2 here.
from __future__ import unicode_literals
import io
import os
import re
import sys
import types
import unittest
import xml.etree.ElementTree as ET

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import compat  # noqa: E402,F401  (types.SimpleNamespace on Python 2)
SRC = os.path.abspath(os.path.join(HERE, "..", "src"))
sys.path.insert(0, SRC)
sys.path.insert(0, os.path.join(SRC, "blocks"))
import skinfonts  # noqa: E402
from blocks import common  # noqa: E402

GFONT_RX = re.compile(r"""(\bgFont\s*\(\s*["'])Bold(?=["'])""")
LAYOUTS = '<layouts><layout name="Title"/><layout name="Big_4Color"/></layouts>'


def skin_xml(*fonts):
    return "<skin><fonts>%s</fonts>%s</skin>" % ("".join('<font filename="x.ttf" name="%s" scale="100"/>' % f for f in fonts), LAYOUTS)


def dom(*fonts):
    return ("/skin.xml", ET.fromstring(skin_xml(*fonts)))


class Decide(unittest.TestCase):
    def test_both_fonts_keep(self):
        self.assertEqual(skinfonts.decide({"Regular", "Bold", "Icon"})[0], skinfonts.KEEP)

    def test_only_regular_substitutes(self):
        self.assertEqual(skinfonts.decide({"Regular"})[0], skinfonts.SUBSTITUTE)

    def test_only_bold_refuses(self):
        self.assertEqual(skinfonts.decide({"Bold"})[0], skinfonts.REFUSE)

    def test_other_fonts_only_refuse(self):
        self.assertEqual(skinfonts.decide({"Body", "Icon"})[0], skinfonts.REFUSE)

    def test_no_font_seen_is_unknown_and_unchanged(self):
        self.assertEqual(skinfonts.decide(set())[0], skinfonts.KEEP)


class Reading(unittest.TestCase):
    def test_fonts_across_several_loaded_skins(self):
        names, ok = skinfonts.fonts_from_doms([dom("Regular"), dom("Bold")])
        self.assertEqual((names, ok), ({"Regular", "Bold"}, True))

    def test_empty_and_none(self):
        self.assertEqual(skinfonts.fonts_from_doms([]), (set(), True))
        self.assertEqual(skinfonts.fonts_from_doms(None), (set(), False))

    def test_malformed_entries_are_unreadable_not_missing(self):
        names, ok = skinfonts.fonts_from_doms([("/x", None), dom("Regular", "Bold")])
        self.assertEqual(names, {"Regular", "Bold"})
        self.assertFalse(ok)
        self.assertEqual(skinfonts.fonts_from_doms([42]), (set(), False))

    def test_minidom_document_and_element(self):
        import xml.dom.minidom as minidom
        doc = minidom.parseString(skin_xml("Regular", "Bold"))
        self.assertEqual(skinfonts.fonts_from_doms([("/x", doc)])[0], {"Regular", "Bold"})
        self.assertEqual(skinfonts.fonts_from_doms([("/x", doc.documentElement)])[0], {"Regular", "Bold"})

    def test_text(self):
        self.assertEqual(skinfonts.fonts_from_text(skin_xml("Regular", "Bold"), None), {"Regular", "Bold"})
        self.assertEqual(skinfonts.fonts_from_text('<screen><widget font="Bold;20"/></screen>'), set())  # a widget's font is not a declaration


class Substitution(unittest.TestCase):
    def test_bold_becomes_regular_and_nothing_else_changes(self):
        src = '<widget name="a" font="Bold;34" halign="left"/><widget font="Regular;22"/><widget font="Boldish;1"/>'
        out = skinfonts.substitute_bold(src)
        self.assertEqual(out, '<widget name="a" font="Regular;34" halign="left"/><widget font="Regular;22"/><widget font="Boldish;1"/>')


class Templates(unittest.TestCase):
    def test_gfont_calls_in_either_quote_and_spacing(self):
        src = """<convert type="TemplatedMultiContent">{"fonts": [gFont("Bold", 34), gFont( 'Bold' ,28), gFont("Regular", 22), gFont("BoldItalic", 20)], "x": "Bold"}</convert>"""
        out = skinfonts.substitute_bold(src)
        self.assertEqual(out, src.replace('gFont("Bold", 34)', 'gFont("Regular", 34)').replace("gFont( 'Bold' ,28)", "gFont( 'Regular' ,28)"))

    def test_the_reproducer_of_the_review_every_page_kind_has_no_bold_left_on_a_regular_only_skin(self):
        from pages.descriptor import BLOCKS
        info = common.skin_info_from_doms([("demo", ET.fromstring('<skin><fonts><font name="Regular"/></fonts></skin>'))])
        for kind, blocks in sorted(BLOCKS.items()):
            root = ET.fromstring(common.compose("DreamHubTV_" + kind, blocks, info))
            self.assertEqual([w.get("name") for w in root.iter() if w.get("font", "").split(";")[0] == "Bold"], [], kind)
            for c in root.iter("convert"):
                self.assertIsNone(GFONT_RX.search(c.text or ""), kind)

    def test_both_fonts_leave_every_page_kind_byte_for_byte(self):
        from pages.descriptor import BLOCKS
        both = common.SkinInfo(common.LAYOUTS, common.COLOURS, {"Regular", "Bold"})
        unknown = common.SkinInfo(common.LAYOUTS, common.COLOURS)
        for kind, blocks in sorted(BLOCKS.items()):
            self.assertEqual(common.compose("T", blocks, both), common.compose("T", blocks, unknown), kind)

    def test_the_plugins_own_converter_templates_name_only_the_two_fonts(self):
        names = set()
        for root, _d, files in os.walk(SRC):
            for f in files:
                if f.endswith((".xml", ".py")):
                    with io.open(os.path.join(root, f), encoding="utf-8") as fh:
                        names.update(re.findall(r"""\bgFont\s*\(\s*["']([A-Za-z]+)["']""", fh.read()))
        self.assertEqual(names - {"Regular", "Bold"}, set())


class Compose(unittest.TestCase):
    BLOCKS = ("states", "grid", "dialog")

    def info(self, *fonts, **kw):
        return common.skin_info_from_text(skin_xml(*fonts))

    def test_both_fonts_leave_the_xml_as_before(self):
        with_fonts = common.compose("T", self.BLOCKS, self.info("Regular", "Bold"))
        unknown = common.compose("T", self.BLOCKS, common.SkinInfo(common.LAYOUTS, common.COLOURS))
        self.assertIn("Bold;", with_fonts)
        self.assertEqual(with_fonts.count("Bold;"), unknown.count("Bold;"))
        ET.fromstring(with_fonts)

    def test_only_regular_has_no_bold_left_anywhere_and_keeps_every_size(self):
        base = common.compose("T", self.BLOCKS, self.info("Regular", "Bold"))
        out = common.compose("T", self.BLOCKS, self.info("Regular"))
        self.assertNotIn("Bold;", out)
        self.assertEqual(out, GFONT_RX.sub(r"\1Regular", base.replace("Bold;", "Regular;")))  # attributes and templates
        ET.fromstring(out)

    def test_the_fallback_title_and_an_overlay_are_covered_too(self):
        nolayouts = common.skin_info_from_text('<skin><fonts><font name="Regular"/></fonts></skin>')
        self.assertFalse(nolayouts.has_layouts)
        for kw in ({}, {"overlay": True}):
            out = common.compose("T", ("dialog",), nolayouts, **kw)
            self.assertNotIn("Bold;", out)
        self.assertIn("fb_title", common.compose("T", ("dialog",), nolayouts))

    def test_without_regular_nothing_is_composed(self):
        for fonts in (("Bold",), ("Body",)):
            with self.assertRaises(skinfonts.SkinUnsupported):
                common.compose("T", self.BLOCKS, self.info(*fonts))

    def test_every_xml_of_the_plugin_names_only_the_two_fonts(self):
        import re
        names = set()
        for root, _d, files in os.walk(SRC):
            for f in files:
                if f.endswith((".xml", ".py")):
                    with io.open(os.path.join(root, f), encoding="utf-8") as fh:
                        names.update(re.findall(r'font="([A-Za-z]+);', fh.read()))
        self.assertEqual(names - {"Regular", "Bold"}, set())

    def test_one_unreadable_skin_entry_does_not_hide_the_fonts_of_the_others(self):
        # the entry-point check and the composed XML must agree (a review of 94f54ed8 found nine Bold left)
        info = common.skin_info_from_doms([dom("Regular"), ("/bad", None)])
        self.assertEqual(info.fonts, {"Regular"})
        self.assertTrue(info.has_layouts)
        out = common.compose("T", self.BLOCKS, info)
        self.assertNotIn("Bold;", out)
        info = common.skin_info_from_doms([("/bad", None), dom("Bold")])
        with self.assertRaises(skinfonts.SkinUnsupported):
            common.compose("T", self.BLOCKS, info)

    def test_skin_info_from_doms_carries_the_fonts(self):
        self.assertEqual(common.skin_info_from_doms([dom("Regular")]).fonts, {"Regular"})
        self.assertEqual(common.skin_info_from_doms(None).fonts, set())


class Check(unittest.TestCase):
    def setUp(self):
        skinfonts._LOGGED.clear()
        self.lines = []

    def run_check(self, doms):
        return skinfonts.check(doms, version="9.9", skin_name="Some-Skin", log=self.lines.append)

    def test_decisions(self):
        self.assertEqual(self.run_check([dom("Regular", "Bold")])[0], skinfonts.KEEP)
        self.assertEqual(self.run_check([dom("Regular")])[0], skinfonts.SUBSTITUTE)
        self.assertEqual(self.run_check([dom("Bold")])[0], skinfonts.REFUSE)
        self.assertEqual(self.run_check([])[0], skinfonts.KEEP)
        self.assertEqual(self.run_check(None)[0], skinfonts.KEEP)
        self.assertEqual(self.run_check([("/x", None)])[0], skinfonts.KEEP)  # unreadable is not "confirmed missing"

    def test_one_log_line_per_decision_with_version_skin_and_fonts(self):
        self.run_check([dom("Bold")])
        self.run_check([dom("Bold")])
        self.assertEqual(len(self.lines), 1)
        line = self.lines[0]
        for part in ("9.9", "Some-Skin", "Regular False", "Bold True", "refuse"):
            self.assertIn(part, line)

    def test_unreadable_data_beside_a_missing_regular_still_refuses(self):
        # the deliberate decision (top of skinfonts.py): the readable skins decide, and the log line says so
        self.assertEqual(self.run_check([("/x", None), dom("Bold")])[0], skinfonts.REFUSE)
        self.assertIn("could not be read", self.lines[-1])

    def test_unreadable_alone_or_empty_is_unknown_and_keeps(self):
        self.assertEqual(self.run_check([("/x", None)])[0], skinfonts.KEEP)
        self.assertEqual(self.run_check([("/y", None), dom()])[0], skinfonts.KEEP)

    def test_a_broken_environment_never_raises(self):
        self.assertEqual(skinfonts.check(object(), log=self.lines.append)[0], skinfonts.KEEP)


class EntryPoints(unittest.TestCase):
    """plugin.py: every way in asks the same check first, and a refused skin builds no screen."""

    def setUp(self):
        self.saved = {}
        names = {
            "Plugins": compat.ModuleType("Plugins"),
            "Plugins.Plugin": compat.ModuleType("Plugins.Plugin"),
            "dhp": compat.ModuleType("dhp"),
        }
        names["Plugins.Plugin"].PluginDescriptor = type(str("PluginDescriptor"), (), {"WHERE_MENU": 1, "WHERE_PLUGINMENU": 2, "WHERE_EVENTVIEW": 3, "WHERE_MOVIELIST": 4, "WHERE_SESSIONSTART": 5, "__init__": lambda self, **k: None})
        names["dhp"].__path__ = [SRC]
        names["dhp"]._ = lambda s: s
        names["dhp"].PluginVersion = "test"
        for n, m in names.items():
            self.saved[n] = sys.modules.get(n)
            sys.modules[n] = m
        self.opened = []
        tv = compat.ModuleType("dhp.tvscreen")
        tv.TVScreen = "TVScreen"
        tv.open_hook = lambda *a: self.opened.append(("hook", a))
        sys.modules["dhp.tvscreen"] = tv
        scr = compat.ModuleType("dhp.DreamHubScreen")
        scr.DreamHubScreen = "DreamHubScreen"
        sys.modules["dhp.DreamHubScreen"] = scr
        import importlib
        self.plugin = importlib.import_module("dhp.plugin")
        self.plugin._dev = lambda: False
        self.plugin._first_start = lambda: False
        self.session = types.SimpleNamespace(open=lambda *a, **k: self.opened.append(("open", a)),
                                             openWithCallback=lambda *a, **k: self.opened.append(("cb", a)))

    def tearDown(self):
        for n in list(sys.modules):
            if n.startswith("dhp"):
                del sys.modules[n]
        for n, m in self.saved.items():
            if m is None:
                sys.modules.pop(n, None)
            else:
                sys.modules[n] = m

    def verdict(self, ok):
        self.plugin._skin_ok = lambda: ok

    def with_setting(self, value):
        """A Components.config whose main menu switch has `value` (None: the module does not exist, as in a plain Python)."""
        saved = dict((n, sys.modules.get(n)) for n in ("Components", "Components.config"))
        if value is not None:
            comp, cfg = compat.ModuleType("Components"), compat.ModuleType("Components.config")
            cfg.config = types.SimpleNamespace(plugins=types.SimpleNamespace(dreamhub=types.SimpleNamespace(mainMenu=types.SimpleNamespace(value=value))))
            sys.modules["Components"], sys.modules["Components.config"] = comp, cfg
        else:
            sys.modules["Components"], sys.modules["Components.config"] = None, None  # an import of it fails
        self.addCleanup(lambda: [sys.modules.pop(n, None) if m is None else sys.modules.__setitem__(n, m) for n, m in saved.items()])

    def test_the_main_menu_entry_follows_the_setting(self):
        self.with_setting(True)
        entries = self.plugin.menu("mainmenu")
        self.assertEqual([e[2] for e in entries], ["dreamhub_tv"])
        self.with_setting(False)
        self.assertEqual(self.plugin.menu("mainmenu"), [])  # off: no entry
        self.with_setting(True)
        self.assertEqual(self.plugin.menu("mainmenu"), entries)  # back on at the next open of the menu, no restart of this module

    def test_no_other_menu_ever_gets_an_entry_and_a_box_that_cannot_say_keeps_it(self):
        self.with_setting(True)
        self.assertEqual(self.plugin.menu("setup"), [])
        self.with_setting(None)
        self.assertEqual(len(self.plugin.menu("mainmenu")), 1)

    def test_the_settings_are_reachable_from_the_plugin_browser(self):
        # after the first start nothing else opens DreamHubSetup (Codex, rc5 round 1)
        made = []
        self.plugin.PluginDescriptor = type(str("PD"), (), {"WHERE_MENU": 1, "WHERE_PLUGINMENU": 2, "WHERE_EVENTVIEW": 3, "WHERE_MOVIELIST": 4, "WHERE_SESSIONSTART": 5,
                                                          "__init__": lambda me, **k: made.append(k)})
        self.plugin.Plugins()
        setup = [k for k in made if k.get("fnc") is self.plugin.openSetup]
        self.assertEqual(len(setup), 1)
        self.assertEqual(setup[0]["where"], 2)
        self.assertEqual(setup[0]["name"], "DreamHub Settings")

    def test_the_plugin_list_entry_does_not_depend_on_the_setting(self):
        self.with_setting(False)
        self.assertEqual(len(self.plugin._tv_entries()), 4)  # the main menu descriptor is always registered; it answers [] when switched off

    def test_a_refused_skin_opens_nothing_from_any_entry(self):
        self.verdict(False)
        self.plugin.openTV(self.session)
        self.plugin._first_start = lambda: True
        self.plugin.openTV(self.session)
        self.plugin.main(self.session)
        self.plugin.openSetup(self.session)  # the settings screen names Regular too
        self.plugin.hook_movie(self.session, "1:0:0", )
        self.assertEqual(self.opened, [])

    def test_a_good_skin_opens_as_before(self):
        self.verdict(True)
        self.plugin.openTV(self.session)
        self.assertEqual(self.opened, [("open", ("TVScreen", "menu"))])

    def test_the_real_check_refuses_on_a_skin_without_regular(self):
        e2 = compat.ModuleType("skin")
        e2.dom_skins = [dom("Bold")]
        prev = sys.modules.get("skin")
        sys.modules["skin"] = e2
        skinfonts._LOGGED.clear()
        try:
            self.assertFalse(self.plugin._skin_ok())
            e2.dom_skins = [dom("Regular", "Bold")]
            self.assertTrue(self.plugin._skin_ok())
        finally:
            if prev is None:
                sys.modules.pop("skin", None)
            else:
                sys.modules["skin"] = prev


if __name__ == "__main__":
    unittest.main()


class DreamOSRule(unittest.TestCase):
    """What counts as a declaration is what DreamOS registers (skin.py: `skin.findall("fonts")`, then `findall("font")`,
    `name` defaulting to Regular). Every case is checked with ElementTree, minidom and the text reader."""

    def names(self, xml):
        import xml.dom.minidom as minidom
        et = skinfonts.fonts_from_doms([("/x", ET.fromstring(xml))])
        md = skinfonts.fonts_from_doms([("/x", minidom.parseString(xml))])
        self.assertEqual(et, md, "ElementTree and minidom disagree")
        self.assertEqual(skinfonts.fonts_from_text(xml), et[0], "text reader disagrees")
        return et[0]

    def test_an_unnamed_font_is_regular(self):
        self.assertEqual(self.names('<skin><fonts><font filename="a.ttf"/><font name="Bold" filename="b.ttf"/></fonts></skin>'), {"Regular", "Bold"})
        # so Regular is not missing and Bold is declared: keep
        self.assertEqual(skinfonts.decide(self.names('<skin><fonts><font filename="a.ttf"/><font name="Bold"/></fonts></skin>'))[0], skinfonts.KEEP)

    def test_listboxcontent_font_names_are_roles_not_registrations(self):
        xml = '<skin><fonts><font filename="a.ttf" name="Regular"/></fonts><listboxcontent><font name="Bold" font="Bold;20"/><font name="string" font="Regular;20"/></listboxcontent></skin>'
        self.assertEqual(self.names(xml), {"Regular"})
        self.assertEqual(skinfonts.decide(self.names(xml))[0], skinfonts.SUBSTITUTE)
        # an unnamed registration beside a role named string: Regular only
        xml = '<skin><fonts><font filename="a.ttf"/></fonts><listboxcontent><font name="string" font="Regular;20"/></listboxcontent></skin>'
        self.assertEqual(self.names(xml), {"Regular"})

    def test_a_font_deeper_in_the_skin_is_not_a_registration(self):
        self.assertEqual(self.names('<skin><screen><fonts><font name="Bold"/></fonts></screen><fonts><font name="Regular"/></fonts></skin>'), {"Regular"})

    def test_empty_name_is_a_font_with_an_empty_name_not_regular(self):
        self.assertEqual(self.names('<skin><fonts><font name="" filename="a.ttf"/></fonts></skin>'), {""})
        self.assertEqual(skinfonts.decide({""})[0], skinfonts.REFUSE)

    def test_several_fonts_sections_all_count(self):
        self.assertEqual(self.names('<skin><fonts><font name="Regular"/></fonts><fonts><font name="Bold"/></fonts></skin>'), {"Regular", "Bold"})

    def test_text_between_and_non_font_siblings_do_not_matter(self):
        self.assertEqual(self.names('<skin><fonts>text<comment/><font name="Regular"/><!-- c --><other name="Bold"/></fonts></skin>'), {"Regular"})

    def test_a_malformed_skin_text_declares_nothing(self):
        self.assertEqual(skinfonts.fonts_from_text("<skin><fonts>", skin_xml("Regular")), {"Regular"})

    def test_installed_style_skin_with_more_font_nodes_than_declarations(self):
        # Shadow-WQHD on the reference box: six declarations although nine `<font name>` strings appear in the file
        xml = ('<skin><fonts><font name="Regular" filename="r.ttf"/><font name="Bold" filename="b.ttf"/></fonts>'
               '<listboxcontent><font name="string" font="Regular;20"/><font name="config_description" font="Regular;18"/><font name="config_value" font="Bold;18"/></listboxcontent>'
               '<screen><font name="Other"/></screen></skin>')
        self.assertEqual(self.names(xml), {"Regular", "Bold"})

# -*- coding: utf-8 -*-
# The fonts of the active skin and what the plugin does about them. The plugin's own
# screens name only two fonts, "Regular" and "Bold" (blocks/*.xml, the launcher and
# settings screens). A skin that lacks one of them makes enigma2's text renderer throw a
# C++ `map::at` in the render thread (a Dreambox Two report, 2026-12-13): the thread dies
# and the whole GUI hangs, which no Python `except` can catch afterwards. So the check
# runs *before* a screen is built:
#
#   Regular and Bold          -> keep (nothing changes)
#   Regular only              -> every Bold of the plugin's own skin XML becomes Regular, both as font="Bold;34"
#                                and as gFont("Bold", 34) inside a list's converter template
#   Regular missing           -> refuse: nothing of the plugin is drawn, one line goes to the log
#   no font found in any skin -> keep (what the plugin did before; see the limits below)
#
# What counts as a declaration is what DreamOS itself registers (/usr/lib/enigma2/python/skin.py, the
# loop over `skin.findall("fonts")`): the `<font>` children of a top-level `<fonts>` section, each named by
# its `name` attribute, and *Regular when the attribute is omitted* (an empty `name=""` registers a font
# with an empty name). A `<font name="string">` inside `<listboxcontent>` is a style role, not a
# registration, and is not counted; nor is any other `<font>` deeper in the skin.
#
# Limits, stated plainly: the only source used is the parsed skin XML (`skin.dom_skins`). No runtime font
# registry of DreamOS is known (not confirmed on a box), so a font that is declared there but failed to load
# is not seen, and a font registered another way is not seen either. Three situations are kept apart:
#   - nothing declared in any readable skin, or the skin data as a whole cannot be read: *unknown* -> keep
#     (what the plugin did before this check), never refuse on every box that loads its fonts differently;
#   - some entries readable, Regular declared by none of them: *confirmed missing* -> refuse and log. An
#     entry that could not be read does not lift this: the readable skins are what DreamOS declared, and
#     leaving a screen unbuilt costs a closed plugin, leaving it built on a missing font costs a frozen GUI.
#     This is the deliberate compatibility decision (S1); it is not a claim that every skin is safe, and an
#     unreadable entry is named in the log line;
#   - a font declared but failing to load is not seen at all.

# Pure Python (no enigma2 import at module level), Python 2.7 and 3.
from __future__ import print_function

import re
import sys

try:
    import xml.etree.cElementTree as ET
except ImportError:  # Python 3
    import xml.etree.ElementTree as ET

REGULAR = "Regular"
BOLD = "Bold"

KEEP, SUBSTITUTE, REFUSE = "keep", "substitute", "refuse"

_BOLD_RX = re.compile(r"""(\bfont\s*=\s*["'])Bold(?=;)""")  # font="Bold;34"
# the font objects of a TemplatedMultiContent are in the converter's text: gFont("Bold", 34) (either quote, any spacing)
_BOLD_GFONT_RX = re.compile(r"""(\bgFont\s*\(\s*["'])Bold(?=["'])""")


class SkinUnsupported(Exception):
    """The active skin has no font the plugin's screens could be drawn with."""


def _declared_etree(root):
    """The names DreamOS would register from an ElementTree element or tree: direct `<font>` children of the
    top-level `<fonts>` sections (every section counts), a missing `name` meaning Regular."""
    names = set()
    for section in root.findall("fonts"):
        for font in section.findall("font"):
            names.add(font.get("name", REGULAR))
    return names


def _declared_minidom(dom):
    """The same over an xml.dom.minidom document or element."""
    top = dom.documentElement if getattr(dom, "documentElement", None) is not None else dom
    names = set()
    for section in top.childNodes:
        if getattr(section, "nodeType", None) != 1 or section.tagName != "fonts":
            continue
        for font in section.childNodes:
            if getattr(font, "nodeType", None) == 1 and font.tagName == "font":
                names.add(font.getAttribute("name") if font.hasAttribute("name") else REGULAR)
    return names


def declared_fonts(dom):
    """The font names a parsed skin declares, by DreamOS's rule (see the top of this file). Raises when `dom` is
    neither an ElementTree element/tree nor a minidom node."""
    if hasattr(dom, "findall"):
        return _declared_etree(dom)
    if hasattr(dom, "childNodes"):
        return _declared_minidom(dom)
    raise TypeError("not a parsed skin")


def fonts_from_text(*texts):
    """The font names declared in skin XML text (each text one skin, as a skin.xml file). A text that does not
    parse declares nothing."""
    found = set()
    for t in texts:
        if not t:
            continue
        try:
            found.update(_declared_etree(ET.fromstring(t.encode("utf-8") if not isinstance(t, bytes) else t)))
        except Exception:
            continue
    return found


def fonts_from_doms(doms):
    """(names, readable): the fonts declared by the parsed skins of enigma2 (`skin.dom_skins`: pairs of
    (path, dom), several when skins include or inherit others). `readable` is False when the data, or any one
    entry of it, was not what was expected (so an empty set means "unknown", not "none", and a name that is
    absent may still be declared by the entry that could not be read)."""
    names = set()
    try:
        entries = list(doms)
    except TypeError:
        return names, False
    readable = True
    for entry in entries:
        try:
            dom = entry[1] if isinstance(entry, (tuple, list)) else entry
            names.update(declared_fonts(dom))
        except Exception:
            readable = False
    return names, readable


def decide(fonts):
    """(mode, reason) for a set of font names found in the loaded skins."""
    if not fonts:
        return KEEP, "no font declarations seen: unchanged behaviour"
    if REGULAR not in fonts:
        return REFUSE, "font Regular is not declared by the skin"
    if BOLD not in fonts:
        return SUBSTITUTE, "font Bold is not declared by the skin: Regular is used for it"
    return KEEP, "Regular and Bold are declared"


def substitute_bold(xml_text):
    """Every `font="Bold;size"` attribute and every `gFont("Bold", size)` of a converter template in a skin XML text
    with Regular; sizes, indices, other font names and everything else stay. The template text is only matched,
    never evaluated."""
    xml_text = _BOLD_RX.sub(lambda m: m.group(1) + REGULAR, xml_text)
    return _BOLD_GFONT_RX.sub(lambda m: m.group(1) + REGULAR, xml_text)


# --- the glue (enigma2) -----------------------------------------------------

_LOGGED = set()


def _active_skin_name():
    try:
        from Components.config import config
        return str(config.skin.primary_skin.value)
    except Exception:
        return "unknown"


def _log(line):
    try:
        print(line)
        sys.stdout.flush()
    except Exception:
        pass  # logging is best-effort and must never break a screen


def check(doms=None, version="?", skin_name=None, log=_log):
    """The compatibility decision for the skin in use, logged once per distinct decision: version, skin,
    method, which fonts, what happens. `doms` None means enigma2's own `skin.dom_skins`. Never raises.
    Returns (mode, reason)."""
    try:
        if doms is None:
            import skin as e2skin
            doms = getattr(e2skin, "dom_skins", [])
        fonts, readable = fonts_from_doms(doms)
        mode, reason = decide(fonts)
        if not readable and mode != REFUSE:
            reason = "skin data not fully readable; " + reason
        elif not readable:
            reason = "a skin entry could not be read, the readable ones decide; " + reason
    except Exception as e:
        fonts, mode, reason = set(), KEEP, "check failed (%s): unchanged behaviour" % e
    name = skin_name if skin_name is not None else _active_skin_name()
    key = (name, mode, reason)
    if key not in _LOGGED:
        _LOGGED.add(key)
        log("[DreamHub] skin check: plugin %s, skin %s, method skin.dom_skins <font> entries, Regular %s, Bold %s -> %s (%s)" % (
            version, name, REGULAR in fonts, BOLD in fonts, mode, reason))
    return mode, reason


def safe_to_open(version="?"):
    """False when the plugin must not draw anything on this skin (Regular is missing); the reason is in the log."""
    return check(version=version)[0] != REFUSE

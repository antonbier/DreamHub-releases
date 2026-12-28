# -*- coding: utf-8 -*-
# What every block shares: the skin check and the composing of a screen's skin
# from block fragments, the key handling (the table of keys.py bound to the
# handlers of a page), the colour key labels, HELP and the context menu.
# Pure Python (no enigma2), Python 2.7 and 3.
from __future__ import print_function

import os
import re
import xml.etree.ElementTree as ET

from ._imp import keys
from . import chips, layout, scale

try:
    from .. import skinfonts
except (ImportError, ValueError):
    import skinfonts  # the tests have src/ on the path

HERE = os.path.dirname(os.path.abspath(__file__))

# The two layouts of the skin the screens use (ARCHITECTURE.md, "The TV screen toolkit").
LAYOUTS = ("Title", "Big_4Color")

# The named colours of the generated skin and what to write when a skin lacks them.
COLOURS = {
    "foreground": "#ffffff",
    "background": "#10141a",
    "Tile": "#1c222b",
    "CursorBackground": "#2f6fed",
    "Heading": "#8fb4ff",
    "Progress": "#43a047",
}

SCREEN_SIZE = (2560, 1440)


def read_xml(name):
    if name.startswith("chips_"):  # the pools of chips are written from their spec (blocks/chips.py)
        return chips.fragment_names()[name]
    with open(os.path.join(HERE, name + ".xml"), "rb") as f:
        return f.read().decode("utf-8")


# --- the skin check ---------------------------------------------------------

_LAYOUT_RX = re.compile(r"""<layout\s+name\s*=\s*["']([^"']+)["']""")
_COLOUR_RX = re.compile(r"""<color\s+name\s*=\s*["']([^"']+)["']""")


class SkinInfo(object):
    """What the active skin offers: `layouts` and `colours` are sets of names."""

    def __init__(self, layouts=(), colours=(), fonts=()):
        self.layouts = set(layouts)
        self.colours = set(colours)
        self.fonts = set(fonts)  # the fonts the skins declare, DreamOS's rule; empty means unknown (skinfonts.py)

    @property
    def has_layouts(self):
        return all(n in self.layouts for n in LAYOUTS)

    @property
    def has_colours(self):
        return all(n in self.colours for n in COLOURS)


def skin_info_from_text(*texts):
    """The check over the XML text of a skin (a fake one in the tests)."""
    layouts, colours = set(), set()
    for t in texts:
        layouts.update(_LAYOUT_RX.findall(t or ""))
        colours.update(_COLOUR_RX.findall(t or ""))
    return SkinInfo(layouts, colours, skinfonts.fonts_from_text(*texts))


def skin_info_from_doms(doms):
    """The check over the parsed skins of enigma2 (`skin.dom_skins`: pairs of
    (path, dom)); anything unexpected counts as 'the skin has nothing', which
    makes the screen draw its own title and key bars (safe, never missing).
    An entry that cannot be read is skipped on its own: what the readable skins
    declare still counts (so the fonts seen by the entry-point check and the
    XML composed afterwards cannot disagree)."""
    layouts, colours = set(), set()
    try:
        entries = list(doms)
    except TypeError:
        return SkinInfo()
    for entry in entries:
        try:
            dom = entry[1] if isinstance(entry, (tuple, list)) else entry
            one = {}
            for tag in ("layout", "color"):
                try:
                    names = [n.get("name") for n in dom.iter(tag)]
                except AttributeError:
                    names = [n.getAttribute("name") for n in dom.getElementsByTagName(tag)]
                one[tag] = set(n for n in names if n)
        except Exception:
            continue
        layouts.update(one["layout"])
        colours.update(one["color"])
    return SkinInfo(layouts, colours, skinfonts.fonts_from_doms(entries)[0])


# --- composing a skin -------------------------------------------------------


def _children(xml_text):
    root = ET.fromstring(xml_text.encode("utf-8") if not isinstance(xml_text, bytes) else xml_text)
    out = []
    for c in list(root):
        s = ET.tostring(c)
        if not isinstance(s, str):
            s = s.decode("utf-8")
        out.append(s)
    return "\n".join(out)


PLUGIN_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def paint(xml_text, named):
    """Replace $name by the skin's named colour, or by its hex when the skin lacks them; $NAME (upper case)
    by the number of blocks/layout.py (`$BAR_H`, so the pages share one grid)."""
    grid = layout.tokens()

    def one(m):
        name = m.group(1)
        if name in grid:
            return str(grid[name])
        if name == "PLUGIN_DIR":
            return PLUGIN_DIR  # the pictures that sit beside the modules (the focus rings, the rounded tile)
        return name if named else COLOURS.get(name, "#ffffff")
    return re.sub(r"\$(\w+)", one, xml_text)


# fragments drawn on the grid of stage 8 (written with $TOKENS): everything else was drawn under the E3 bar and is moved down
STAGE8 = ("states", "common", "start", "apps", "switch", "board", "chips_st", "chips_sg", "filterpanel", "chips_tb", "chips_af", "tgrid", "listdetail", "settings", "month", "pig", "cover", "nowplaying", "slideshow") + tuple("chips_fp%d" % _g for _g in range(layout.FP_ROWS))


def _shift_down(xml_text, by):
    """The widgets of an older fragment moved down by the taller bar: every position below the old bar's top edge."""
    def one(m):
        x, y = int(m.group(1)), int(m.group(2))
        return 'position="%d,%d"' % (x, y + by) if LEGACY_TOP <= y < KEYBAR else m.group(0)
    return re.sub(r'position="(\d+),(\d+)"', one, xml_text)


LEGACY_TOP, KEYBAR = 100, 1360


def compose(screen_name, blocks, skin, overlay=False):
    """The skin XML of one screen: the common widgets, the blocks' widgets and
    either the skin's own Title / Big_4Color layouts or fallback.xml (drawn
    by the plugin) when the skin lacks them. `skin` is a SkinInfo. `overlay`: a screen that lies over another one
    (the filter panel): no title of its own and a transparent background, so the page below stays visible."""
    mode = skinfonts.decide(skin.fonts)[0]
    if mode == skinfonts.REFUSE:
        # before anything is built: a screen on a skin without the font would kill enigma2's render thread
        raise skinfonts.SkinUnsupported("the skin has no font Regular")
    parts = []
    if "states" not in blocks and not overlay:  # the menu bar has its own title and clock: the skin's would show through it (E4)
        if skin.has_layouts:
            parts.append('<layout name="Title"/>')
        else:
            parts.append(_children(read_xml("fallback")))
    # the four colour keys are drawn by the plugin (common.xml: the mock's key bar), not by the skin's Big_4Color
    parts.append(_children(read_xml("common")))
    for b in blocks:
        frag = paint(_children(read_xml(b)), skin.has_colours)  # the numbers first: the shift below reads positions
        if "states" in blocks and b not in STAGE8:
            frag = _shift_down(frag, layout.BAR_SHIFT)
        parts.append(frag)
    body = paint("\n".join(parts), skin.has_colours)
    scale.refresh()  # the desktop of the skin that is on now (one screen = one reading)
    w, h = SCREEN_SIZE
    xml = (
        '<screen name="%s" position="0,0" size="%d,%d" flags="wfNoBorder" backgroundColor="%s">\n%s\n</screen>'
        % (screen_name, w, h, "#ff000000" if overlay else paint("$background", skin.has_colours), body)
    )
    xml = scale.scale_skin(xml)  # last, so every number of every fragment (and the screen itself) is on the desktop's grid
    if mode == skinfonts.SUBSTITUTE:  # the final XML, so every widget of the plugin is covered, the fallback title too
        xml = skinfonts.substitute_bold(xml)
    return xml


KEY_COLOURS = ("red", "green", "yellow", "blue")
KEY_WIDGETS = tuple("key_" + c for c in KEY_COLOURS) + tuple("keysq_" + c for c in KEY_COLOURS) + ("key_hint",)


def draw_keys(screen, labels, to_text=None):
    """The key bar: each label, and its colour square only while the key has a label. `labels` is {colour: text}."""
    for c in KEY_COLOURS:
        text = labels.get(c) or ""
        screen["key_" + c].setText(to_text(text) if to_text else text)
        try:
            sq = screen["keysq_" + c]
            if text:
                sq.show()
            else:
                sq.hide()
        except Exception:
            pass
    if "hint" in labels:
        screen["key_hint"].setText(to_text(labels["hint"]) if to_text else labels["hint"])
        fit_hint(screen, labels["hint"])


HINT_MIN_FONT = 22  # below this the hint is no longer readable from the sofa; none of the shipped hints needs it


def text_width(text, font):
    """A cautious estimate of the width of `text` at font size `font`, in pixels: capitals and digits wide, lower case a
    little narrower, spaces and bars narrow. Wider than a real sans font, so what passes here fits on the screen."""
    em = 0.0
    for ch in text:
        if ch == " ":
            em += 0.30
        elif ch in u"|\u00b7.,:;!'":
            em += 0.36
        elif ch.isupper() or ch.isdigit():
            em += 0.68
        else:
            em += 0.57
    return int(em * font + 0.999)


def hint_font(text, width=None, base=None):
    """The font size at which the whole OK / EXIT hint fits the room it has: the size of the skin's token (larger with the
    *large text* setting) while it fits, else the largest smaller size that does, never below HINT_MIN_FONT."""
    width = layout.KEYHINT_W if width is None else width
    size = layout.tokens()["KEYHINT_FONT"] if base is None else base
    while size > HINT_MIN_FONT and text_width(text, size) > width:
        size -= 1
    return size


def fit_hint(screen, text):
    """Put the hint at the size where it is shown whole. Best-effort: a skin or a test double without a real widget keeps the XML's size."""
    try:
        from enigma import gFont
        size = hint_font(text if isinstance(text, type(u"")) else text.decode("utf-8", "replace"))
        screen["key_hint"].instance.setFont(gFont("Regular", scale.font(size)))
    except Exception:
        pass


def widget_names(xml_text):
    """The names of the widgets of a fragment: name="x" and source="x" (a
    global source such as global.CurrentTime is the skin's, not ours)."""
    names = set()
    root = ET.fromstring(xml_text.encode("utf-8"))
    for el in root.iter():
        if el.tag == "widget":
            n = el.get("name") or el.get("source")
            if n and not n.startswith(("global.", "session.")):
                names.add(n)
    return names


# --- keys -------------------------------------------------------------------

DIGIT_PREFIX = "digit"


def guarded(fn):
    """A callback enigma2 calls (a timer, onLayoutFinish, a key) must never raise: an
    exception that leaves a Python function called from C++ aborts the whole of enigma2
    (found on the box in S1.4 and S2.4; the TV picture restarts). The fault goes to the
    journal and the screen stays up."""
    def run(*a, **kw):
        try:
            return fn(*a, **kw)
        except Exception:
            try:
                import traceback
                traceback.print_exc()
            except Exception:
                pass
    return run


def bindings(page, handlers):
    """{enigma2 key name: callable} for an ActionMap: the keys of the page that
    have a handler. `handlers` is {action: callable()}; for the ten digits one
    entry "digit" takes the number. An action with no handler is simply not
    bound (the key keeps doing what the box does with it)."""
    out = {}
    for action in keys.PAGES[page]:
        if action.startswith(DIGIT_PREFIX):
            h = handlers.get("digit")
            if h is not None:
                n = int(action[len(DIGIT_PREFIX):])
                out[keys.key_of(action)] = guarded(lambda n=n, h=h: h(n))
        elif action in handlers:
            out[keys.key_of(action)] = guarded(handlers[action])
    return out


def dispatch(page, handlers, key_name):
    """What the ActionMap does for a key name: call the handler. Returns True when one ran."""
    b = bindings(page, handlers)
    if key_name in b:
        b[key_name]()
        return True
    return False


# The colour key labels of a page: what each colour does there (msgids), '' = unused.
COLOUR_LABELS = {
    "grid": {"red": "", "green": "", "yellow": "Filter & sort", "blue": "More"},
    "series": {"red": "", "green": "", "yellow": "Filter", "blue": "More"},
    "home": {"red": "", "green": "TV picks for today", "yellow": "", "blue": "More"},
    "tonight": {"red": "", "green": "Record", "yellow": "", "blue": "More"},
    "photos": {"red": "", "green": "", "yellow": "", "blue": "More"},
    "music": {"red": "", "green": "", "yellow": "", "blue": "More"},
    "boxes": {"red": "", "green": "", "yellow": "", "blue": ""},
    "recordings": {"red": "", "green": "Seen / not seen", "yellow": "", "blue": "Actions"},
    "folders": {"red": "", "green": "Seen / not seen", "yellow": "Sort", "blue": "Actions"},
    "player": {"red": "", "green": "Repeat", "yellow": "Shuffle", "blue": ""},
    "slideshow": {"red": "", "green": "", "yellow": "Shuffle", "blue": ""},
    "month": {"red": "", "green": "", "yellow": "Today", "blue": "More"},
    "apps": {"red": "", "green": "", "yellow": "", "blue": "More"},
    "extlist": {"red": "", "green": "", "yellow": "", "blue": "More"},
    "switch": {"red": "", "green": "", "yellow": "", "blue": "More"},
    "menu": {"red": "", "green": "", "yellow": "", "blue": ""},
    "settings": {"red": "", "green": "", "yellow": "", "blue": "More"},
    "detail": {"red": "", "green": "Change", "yellow": "", "blue": ""},
    "dialog": {"red": "Cancel", "green": "OK", "yellow": "", "blue": ""},
}


# The fixed hint at the right end of the key bar: the two keys that are not colours and that every page needs (msgids; '' = none).
KEY_HINTS = {
    "grid": "OK Open | EXIT Back",
    "series": "OK Open | EXIT Back",
    "home": "OK Open | EXIT Close",
    "tonight": "OK Plan | EXIT Back",
    "tonight-now": "OK Options | EXIT Back",  # F-094: the entry is on now, OK opens a menu
    "photos": "OK Open | EXIT Back",
    "music": "OK Open | EXIT Back",
    "boxes": "OK Open | EXIT Back",
    "recordings": "OK Play | EXIT Back",
    "folders": "OK Open | EXIT Back",
    "month": "OK Open | EXIT Back",
    "apps": "OK Open | EXIT Close",
    "extlist": "EXIT Back",
    "switch": "OK Save | EXIT Drop",
    "settings": "OK Change | EXIT Close",
    "detail": "OK Choose | EXIT Back",
}


def is_box_key(key):
    """A key of this box's recordings (`box-<id>:<ref>`): marked seen / not seen through DreamHub's own note, never by a server."""
    return bool(key) and str(key).startswith("box-")


def colour_labels(page, translate=None, green=None, hint=None):
    """{'red': text, ...} for the four key labels. `green` overrides the green label
    (the page's change action, shown only when there is one)."""
    tr = translate or (lambda s: s)
    labels = dict(COLOUR_LABELS.get(page, {}))
    if green is not None:
        labels["green"] = green
    out = dict((c, tr(labels.get(c, "")) if labels.get(c) else "") for c in ("red", "green", "yellow", "blue"))
    hint = hint if hint is not None else KEY_HINTS.get(page)
    out["hint"] = tr(hint) if hint else ""
    return out


def menu_open_labels(translate=None):
    """The key bar while a list menu is open over a page: the page's colour keys do nothing then (owner's finding 2026-12-10: the
    filter menu was open and the bar still offered *Mark as seen*), only OK and EXIT count."""
    tr = translate or (lambda s: s)
    return {"red": "", "green": "", "yellow": "", "blue": "", "hint": tr("OK Choose | EXIT Back")}


def help_for(page, translate=None):
    return keys.help_text(page, translate)


# --- the context menu -------------------------------------------------------


GROUP = "group:"  # an entry that opens a shorter list of its own (the More menus are grouped, not one long list)


class ContextMenu(object):
    """MENU on an item: a short list; the same behaviour on every page. An entry `group:<name>` opens the list of its members
    (`enter`), EXIT comes back to the first list (`leave`) before the menu closes."""

    def __init__(self, entries, groups=None):
        self.entries = list(entries)  # [(id, msgid)]
        self.groups = groups or {}  # group id -> [(id, msgid)]
        self.cursor = 0
        self._stack = []

    def move(self, d):
        if self.entries:
            self.cursor = max(0, min(len(self.entries) - 1, self.cursor + d))

    def current(self):
        return self.entries[self.cursor][0] if self.entries else None

    def enter(self):
        """OK on a group: its members are the list now. False for any other entry (the page handles it)."""
        kids = self.groups.get(self.current())
        if kids is None:
            return False
        self._stack.append((self.entries, self.cursor))
        self.entries, self.cursor = list(kids), 0
        return True

    def leave(self):
        """EXIT inside a group: back to the list it came from. False when this is the first list."""
        if not self._stack:
            return False
        self.entries, self.cursor = self._stack.pop()
        return True

    def labels(self, translate=None):
        tr = translate or (lambda s: s)
        return [tr(m) for _, m in self.entries]


def grouped(entries, plan):
    """A long list as a short one with groups: `plan` is [(name, msgid, (ids...))] (an id ending in `*` matches a prefix). A group takes the place
    of its first member and is only made when it has two members or more (one stays where it is, as itself)."""
    def member(cid, ids):
        return any(cid == i or (i.endswith("*") and cid.startswith(i[:-1])) for i in ids)

    kids = [[e for e in entries if member(e[0], ids)] for _, _, ids in plan]
    top, groups, done = [], {}, set()
    for e in entries:
        k = next((n for n, (_, _, ids) in enumerate(plan) if member(e[0], ids)), None)
        if k is None or len(kids[k]) < 2:
            top.append(e)
        elif k not in done:
            done.add(k)
            gid = GROUP + plan[k][0]
            groups[gid] = kids[k]
            top.append((gid, plan[k][1]))
    return ContextMenu(top, groups)


# What the More menus group: the same words on every page (the shared tail is DreamHub's own: the keys, the phone, the settings)
TAIL_GROUP = ("dreamhub", "DreamHub ...", ("keys", "phone", "settings"))
LIBRARY_GROUPS = [
    ("watched", "Watched status ...", ("seen", "unseen", "hide")),
    ("organise", "Organise ...", ("select", "trash")),
    ("find", "Find and filter ...", ("src", "search")),
    TAIL_GROUP,
]


PHONE_ENTRY = ("phone", "Open DreamHub on your phone")  # the same shortcut in the More menu of every page (F-098)
SETUP_ENTRY = ("setup", "Set up this TV again")  # the settings page's MENU: the first-start wizard, any time
SETTINGS_ENTRY = ("settings", "DreamHub settings")  # the last entry of every MENU list


def _w(card):
    return int(card.get("w") or 0)


def card_menu(card, can_change=True, tab=None):
    """The entries of a card's context menu (DreamHub's own: nothing of another plugin is called).
    Play (or Continue / From the beginning), seen and unseen, Remove from Continue watching, and the trash for this box's recordings."""
    box = is_box_key(card.get("k"))
    entries = [("details", "Details")]
    if _w(card) == 1:
        entries += [("play", "Continue"), ("restart", "Start from the beginning")]
    else:
        entries.append(("play", "Play"))
    if can_change and not box:
        entries.append(("seen", "Mark as seen"))
    elif box and _w(card) != 2:
        entries.append(("seen", "Mark as seen"))
    if _w(card) in (1, 2) and not card.get("nx"):  # a card that offers the next episode has nothing marked to take back
        entries.append(("unseen", "Mark as unseen"))
    if tab == "continue":
        entries.append(("hide", "Remove from Continue watching"))
    if can_trash(card, tab):
        entries.append(("trash", "Move to the trash"))
    entries.append(("keys", "The keys of this page"))
    entries.append(PHONE_ENTRY)
    entries.append(SETTINGS_ENTRY)
    return ContextMenu(entries)


def can_trash(card, tab=None):
    """Only recordings of this box go to the trash from the TV: one recording or a film's one, never a whole series
    (the series tab lists series), never a title of a server."""
    k = str(card.get("k") or "")
    if not is_box_key(k):
        return False
    return "#" in k or (tab != "series" and not card.get("n"))


def selection_entries(cards, tab=None):
    """The bulk entries of *Select several*, only where they are safe: the household's note on this box's
    recordings (seen / unseen), the trash for this box's recordings, and taking titles out of Continue watching."""
    entries = []
    if cards and all(is_box_key(c.get("k")) for c in cards):
        entries += [("bulk_seen", "Mark as seen"), ("bulk_unseen", "Mark as unseen")]
        if all(can_trash(c, tab) for c in cards):
            entries.append(("bulk_trash", "Move to the trash"))
    if cards and tab == "continue":
        entries.append(("bulk_hide", "Remove from Continue watching"))
    if cards and not selection_actions_complete(cards, tab):
        entries.append(("bulk_why", "Why are some actions missing?"))  # a silent gap looked like a bug (F-109)
    entries += [("select_all", "Mark all shown"), ("select_done", "Leave selection")]
    return entries


def selection_actions_complete(cards, tab=None):
    """True when the marked cards allow the seen marks and the trash (all recordings of this box, none a whole series)."""
    return bool(cards) and all(is_box_key(c.get("k")) for c in cards) and all(can_trash(c, tab) for c in cards)


def selection_why(cards, tab=None):
    """The lines that say why the bulk entries of a mixed selection are fewer."""
    servers = [c for c in cards if not is_box_key(c.get("k"))]
    if len(servers) == len(cards):  # only titles of servers are marked
        return ["Seen marks and the trash only work for recordings of this box.", "Mark recordings of this box instead: press OK on a title to unmark it."]
    if servers:
        return ["Seen marks and the trash only work for recordings of this box.", "Titles of a server are marked too: press OK on them to unmark them, then the actions come back."]
    return ["A whole series cannot go to the trash from the TV.", "Unmark it and mark single recordings instead."]


PAGE_PREFIX = "page:"


def extra_entries(descriptors):
    """The entries of *More* that open a page which is not in the menu bar (Music, Photos): [(`page:<id>`, msgid)]."""
    try:
        from . import _imp
        codes = _imp.texts.CODES
    except Exception:
        codes = {}
    return [(PAGE_PREFIX + d["id"], codes.get(d.get("title"), d.get("title") or d["id"])) for d in descriptors if d.get("id")]


def page_menu_entries():
    """MENU on a page that has no item menu of its own (the start page, the lists): the keys, then the settings."""
    return [("keys", "The keys of this page"), PHONE_ENTRY, SETTINGS_ENTRY]

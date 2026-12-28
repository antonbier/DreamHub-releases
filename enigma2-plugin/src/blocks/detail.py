# -*- coding: utf-8 -*-
# The detail block: the hero picture, the facts, the summary, the actions and
# where the title lies. Pure model over the `Detail` of the compact view
# (docs/LIBRARY_MODEL.md): Card + d (summary), g (genres), r (rating), m
# (minutes), src (where it lies: s, name, q, z size, on).
from __future__ import print_function

from ._imp import texts  # noqa: F401

WIDGETS = ("detail_star", "detail_rating", "detail_panel", "detail_wpanel", "hero", "detail_title", "detail_facts", "detail_text", "detail_where", "detail_label", "menu_list")

# The actions of the page; the keys.py "detail" page binds them (OK / PLAY play, GREEN changes).
PLAY = "play"
SEEN = "seen"
CONTINUE = "continue"
RESTART = "restart"  # "Start from the beginning", beside Continue
LIST = "list"  # the Merkliste (watchlist): add, or take off when it is on it


def _gb(size):
    try:
        return "%.1f GB" % (float(size) / 1e9)
    except (TypeError, ValueError):
        return ""


class Detail(object):
    def __init__(self, data):
        self.data = data or {}
        self.focus = ""  # the episode code ("S5E17") a series page puts its cursor on, when the page was opened for one

    @property
    def key(self):
        return self.data.get("k")

    def title(self):
        t = self.data.get("t") or ""
        y = self.data.get("y")
        return u"%s (%s)" % (t, y) if y else t

    def facts(self):
        """One line: minutes, age rating, genres (the rating has its own star, `rating()`). Numbers only, no sentences with grammar."""
        parts = []
        if self.data.get("m"):
            parts.append("%d min" % self.data["m"])
        if self.data.get("cr"):
            parts.append(self.data["cr"])  # the age rating, as the backend writes it (FSK 12, PG-13)
        if self.data.get("g"):
            parts.append(", ".join(self.data["g"]))
        return "  |  ".join(parts)

    def rating(self):
        """The rating as text ("7.9"), u"" when there is none. The screen draws it after a star picture (src/star.png): the box
        skins' fonts (nmsbd, Droid, Roboto) have no star glyph, U+2605 draws as a gap."""
        try:
            r = float(self.data.get("r") or 0)
        except (TypeError, ValueError):
            return u""
        return u"%.1f" % r if r > 0 else u""

    def summary(self):
        return self.data.get("d") or ""

    def where(self):
        """The lines of 'where it lies': name, quality, size, and a mark when the server is off."""
        lines = []
        for s in self.data.get("src") or []:
            bits = [s.get("name") or s.get("s") or ""]
            if s.get("q"):
                bits.append("%sp" % s["q"])
            if s.get("z"):
                bits.append(_gb(s["z"]))
            line = "  ".join(b for b in bits if b)
            if s.get("on") is False:
                line += "  (off)"
            lines.append(line)
        return lines

    def sources(self):
        return list(self.data.get("src") or [])

    def playable_sources(self):
        """Where it can be played from, in the backend's order (this box first): a source that answers and names its key."""
        return [x for x in self.sources() if x.get("on", True) and x.get("k")]

    @staticmethod
    def source_label(x):
        bits = [x.get("name") or x.get("s") or ""]
        if x.get("q"):
            bits.append("%sp" % x["q"])
        if x.get("z"):
            bits.append(_gb(x["z"]))
        return u"  ".join(b for b in bits if b)

    def playable(self):
        """Play works when there is no source listed or one of them answers."""
        srcs = self.data.get("src") or []
        return not srcs or any(s.get("on", True) for s in srcs)

    def actions(self):
        """The ids of what can be done: play (or continue, when it was started) while a source is on, mark as seen when it is not yet."""
        acts = []
        if self.playable():
            acts.append(CONTINUE if int(self.data.get("w") or 0) == 1 else PLAY)
        if int(self.data.get("w") or 0) != 2 and not (self.key or "").startswith("box-"):
            acts.append(SEEN)
        return acts

    def green_label(self):
        """The green key's words: the change action, only when there is one."""
        return "Mark as seen" if SEEN in self.actions() else None

    def on_list(self):
        return bool(self.data.get("wl"))

    def button_ids(self):
        """The buttons under the facts: the actions, then the watchlist (any title the library knows)."""
        acts = self.actions()
        if CONTINUE in acts:
            acts.insert(acts.index(CONTINUE) + 1, RESTART)
        return acts + ([LIST] if self.key else [])

    def button_rows(self, translate=None):
        """[(id, label)] of the buttons under the facts: what OK can do here."""
        tr = translate or (lambda s: s)
        labels = {PLAY: "Play", CONTINUE: "Continue", RESTART: "Start from the beginning", SEEN: "Mark as seen", LIST: "Remove from the watchlist" if self.on_list() else "Watchlist"}
        return [(a, tr(labels[a])) for a in self.button_ids()]

    def actions_line(self, translate=None):
        """'OK Play    GREEN Mark as seen': what the keys do on this page."""
        tr = translate or (lambda s: s)
        out = []
        acts = self.actions()
        for a in acts:
            if a in (PLAY, CONTINUE):
                out.append("OK  " + tr("Continue" if a == CONTINUE else "Play"))
            elif a == SEEN:
                out.append("GREEN  " + tr("Mark as seen"))
        if not self.playable():
            out.append(tr("The source is switched off"))
        return "      ".join(out)

    # --- a series ---
    def is_series(self):
        return "se" in self.data or "ep" in self.data

    def seasons(self):
        """[{n, k, w, c}] of a series, in the backend's order."""
        return list(self.data.get("se") or [])

    def season(self):
        return self.data.get("sn")

    def season_label(self, translate=None):
        tr = translate or (lambda s: s)
        return u"%s %s" % (tr("Season"), self.data.get("sn", ""))

    def episode_list(self):
        """The episodes as dicts (n, t, w, p, m, d, k, src)."""
        return list(self.data.get("ep") or [])

    def episodes(self):
        """[(title, subtitle)] of a series' short episode list for a listdetail block."""
        return [("%s  %s" % (e.get("n", ""), e.get("t", "")), "" if not e.get("w") else ("%d" % e["w"])) for e in self.data.get("ep") or []]


# The panels follow their text (T2): the heights come from the line count, the buttons and the places panel move up with them.
PANEL_Y, PANEL_MAX_H, PANEL_MIN_H, PANEL_PAD = 370, 470, 130, 30
TEXT_W, TEXT_FONT, TEXT_LINE_H = 1740, 32, 42
WHERE_FONT, WHERE_LINE_H, WHERE_HEAD_H, WHERE_PAD, WHERE_MAX_H = 30, 38, 80, 24, 270
BTN_GAP = 30


def line_count(text, width=TEXT_W, font=TEXT_FONT):
    """How many lines `text` takes in a box `width` wide (an average glyph is about 0.53 of the font size; every paragraph starts a line)."""
    per = max(1, int(width / (font * 0.53)))
    return sum(max(1, -(-len(par) // per)) for par in (text or u"").split("\n"))


def fit(summary, n_where):
    """{'panel_h', 'btn_y', 'wpanel_y', 'wpanel_h', 'label_y', 'where_y', 'where_h'} for a summary text and a number of places;
    `wpanel_h` is 0 without places (the panel and its label are hidden)."""
    lines = line_count(summary) if summary else 0
    panel_h = max(PANEL_MIN_H, min(PANEL_MAX_H, 2 * PANEL_PAD + lines * TEXT_LINE_H))
    btn_y = PANEL_Y + panel_h + BTN_GAP
    wpanel_y = btn_y + 90 + BTN_GAP  # the buttons are 90 high
    wh = min(WHERE_MAX_H, WHERE_HEAD_H + n_where * WHERE_LINE_H + WHERE_PAD) if n_where else 0
    return {"panel_h": panel_h, "btn_y": btn_y, "wpanel_y": wpanel_y, "wpanel_h": wh, "label_y": wpanel_y + 22, "where_y": wpanel_y + WHERE_HEAD_H,
            "where_h": max(0, wh - WHERE_HEAD_H - WHERE_PAD)}

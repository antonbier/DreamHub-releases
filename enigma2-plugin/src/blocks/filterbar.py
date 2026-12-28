# -*- coding: utf-8 -*-
# The filterbar block: chips with counts that act on the page below. Two
# groups on the Mediathek: the source chips (red cycles them) and the state
# chips (yellow cycles them). Pure model: chips, active chip, a predicate for cards.
from __future__ import print_function

from ._imp import texts  # noqa: F401

WIDGETS = ("chips",)

# The letters of a card's `s` (docs/LIBRARY_MODEL.md) and their names. Names of
# servers belong to the household and are not translated.
SOURCE_NAMES = {"P": "Plex", "J": "Jellyfin", "B": "Box"}
SOURCE_ORDER = "PJB"

SOURCE = "source"
STATE = "state"
ALL = "all"
# state chip -> (msgid, the card's `w`: 0 unwatched, 1 started, 2 watched)
STATES = (("all", "All", None), ("unwatched", "Unwatched", 0), ("started", "Started", 1), ("watched", "Watched", 2))


class FilterBar(object):
    def __init__(self):
        self.groups = {SOURCE: [ALL], STATE: [c[0] for c in STATES]}
        self.names = {}  # source letter -> name, when the page knows the servers by name
        self.active = {SOURCE: ALL, STATE: ALL}

    def sources(self):
        return self.groups[SOURCE]

    def learn(self, cards):
        """Add the source letters of new cards to the chips (in the fixed order); the
        active chip is never lost."""
        seen = set(self.groups[SOURCE][1:])
        for c in cards:
            for ch in c.get("s", "") or "":
                seen.add(ch)
        self.groups[SOURCE] = [ALL] + sorted(seen, key=lambda ch: (SOURCE_ORDER.find(ch) if ch in SOURCE_ORDER else 99, ch))

    def cycle(self, group):
        """The next chip of a group; returns True when the filter changed."""
        chips = self.groups[group]
        i = chips.index(self.active[group]) if self.active[group] in chips else 0
        self.active[group] = chips[(i + 1) % len(chips)]
        return True

    def reset(self):
        self.active = {SOURCE: ALL, STATE: ALL}

    def is_active(self):
        return self.active[SOURCE] != ALL or self.active[STATE] != ALL

    def predicate(self):
        src, st = self.active[SOURCE], self.active[STATE]
        want_w = dict((c[0], c[2]) for c in STATES)[st]

        def match(card):
            if src != ALL and src not in (card.get("s") or ""):
                return False
            if want_w is not None and int(card.get("w") or 0) != want_w:
                return False
            return True
        return match

    def counts(self, cards):
        """{chip: n} per group over the loaded cards (`all` counts everything of the other group's filter)."""
        by_src = dict((c, 0) for c in self.groups[SOURCE])
        by_state = dict((c, 0) for c in self.groups[STATE])
        want_src = self.active[SOURCE]
        want_state = dict((c[0], c[2]) for c in STATES)[self.active[STATE]]
        for c in cards:
            w = int(c.get("w") or 0)
            if want_state is None or w == want_state:
                by_src[ALL] += 1
                for ch in c.get("s", "") or "":
                    if ch in by_src:
                        by_src[ch] += 1
            if want_src == ALL or want_src in (c.get("s") or ""):
                by_state[ALL] += 1
                for name, _, ww in STATES[1:]:
                    if w == ww:
                        by_state[name] += 1
        return {SOURCE: by_src, STATE: by_state}

    def label(self, group, chip, translate=None):
        """The name of one chip (a server keeps its own name)."""
        tr = translate or (lambda s: s)
        if group == SOURCE:
            return tr("All") if chip == ALL else self.names.get(chip) or SOURCE_NAMES.get(chip, chip)
        return tr(dict((c[0], c[1]) for c in STATES)[chip])

    def line(self, cards, translate=None):
        """The counts of the bar, no brackets: 'All 60 · Plex 40 · Jellyfin 20      All 60 · Unwatched 12 …'.
        What is chosen now is on the red and yellow key labels, so the line only counts."""
        tr = translate or (lambda s: s)
        n = self.counts(cards)
        out = []
        for group in (SOURCE, STATE):
            if group == SOURCE and len(self.groups[SOURCE]) < 3:
                continue  # all and one source: the same count twice says nothing
            chips = []
            for chip in self.groups[group]:
                if group == SOURCE:
                    label = tr("All") if chip == ALL else self.names.get(chip) or SOURCE_NAMES.get(chip, chip)
                else:
                    label = tr(dict((c[0], c[1]) for c in STATES)[chip])
                text = "%s %d" % (label, n[group].get(chip, 0))
                chips.append(text)
            out.append(u"  \u00b7  ".join(chips))
        return u"          ".join(out)


# --- the filter panel (E1, the mock's board 4) ------------------------------------------------------------------

PANEL_GROUPS = ("src", "state", "genre", "period", "sort")  # the rows of the panel, top to bottom
PANEL_TITLES = {"src": "Source", "state": "Status", "genre": "Genre", "period": "Period", "sort": "Sort"}
PANEL_DEFAULTS = {"src": "", "state": "", "genre": "", "period": "", "sort": "added"}
PANEL_CHIPS = 3  # chips of one row shown at a time (a long genre list scrolls around the focused chip; layout.FP_CHIPS)


class FilterPanel(object):
    """YELLOW on the Mediathek: one panel for every filter and the sort, open while the person sets values.
    A row is a choice list (source, status, genre, period, sort); the cursor is a row and a chip. OK sets the chip's
    value or, on the value that is set, clears it; several rows can be set at once. The page applies the values
    when the panel closes (GREEN or EXIT), RED sets every row back to its default. Pure model: `labels` is what the
    screen draws (one text line per row), `cursor` the focused row (so the panel is drawn like a context menu)."""

    def __init__(self, choices, values):
        self.choices = dict((g, list(choices.get(g) or [])) for g in PANEL_GROUPS)  # group -> [(id, label)]
        self.values = dict((g, str(values.get(g, PANEL_DEFAULTS[g]) or "")) for g in PANEL_GROUPS)
        self.opened = dict(self.values)  # to know on close whether anything changed
        self.cursor = 0  # the focused row
        self.col = dict((g, 0) for g in PANEL_GROUPS)  # the focused chip of each row
        for g in PANEL_GROUPS:
            ids = [c[0] for c in self.choices[g]]
            self.col[g] = ids.index(self.values[g]) if self.values[g] in ids else 0

    @property
    def group(self):
        return PANEL_GROUPS[self.cursor]

    def move(self, d):
        """UP / DOWN: another row."""
        self.cursor = max(0, min(len(PANEL_GROUPS) - 1, self.cursor + d))

    def side(self, d):
        """LEFT / RIGHT: another chip of the row."""
        g = self.group
        n = len(self.choices[g])
        if n:
            self.col[g] = max(0, min(n - 1, self.col[g] + d))

    def current(self):
        """(group, id) of the focused chip."""
        g = self.group
        c = self.choices[g]
        return g, (c[self.col[g]][0] if c else "")

    def ok(self):
        """Set the focused chip's value; on the value that is set, clear it (a sort has no clear: it stays)."""
        g, v = self.current()
        if g == "sort":
            self.values[g] = v or PANEL_DEFAULTS[g]
        else:
            self.values[g] = "" if self.values[g] == v else v
        return g

    def reset(self):
        self.values = dict(PANEL_DEFAULTS)
        for g in PANEL_GROUPS:
            ids = [c[0] for c in self.choices[g]]
            self.col[g] = ids.index(self.values[g]) if self.values[g] in ids else 0

    def changed(self):
        return self.values != self.opened

    def rows(self, translate=None):
        """What the panel draws, one entry per row: (heading, [(label,)], index of the chip that is set or None, index of the cursor
        or None when the row has none, the "3 / 12" of a long row or u"")."""
        tr = translate or (lambda s: s)
        out = []
        for i, g in enumerate(PANEL_GROUPS):
            chips = self.choices[g]
            cur = None
            items = []
            for n, (cid, label) in enumerate(chips):
                on = self.values[g] == cid and not (cid == "" and g != "sort")  # the *All* chip is the empty value, not a mark
                if on:
                    cur = n
                items.append((((u"\u2022 " if g != "sort" else u"") + label) if on else label,))
            pos = u"%d / %d" % (self.col[g] + 1, len(chips)) if len(chips) > PANEL_CHIPS and i == self.cursor else u""  # only where the cursor is
            out.append((tr(PANEL_TITLES[g]).upper(), items, cur, self.col[g] if i == self.cursor and chips else None, pos))
        return out

    def labels(self, translate=None):
        tr = translate or (lambda s: s)
        out = []
        for i, g in enumerate(PANEL_GROUPS):
            chips = self.choices[g]
            col = self.col[g]
            first = max(0, min(col - PANEL_CHIPS // 2, len(chips) - PANEL_CHIPS))
            parts = []
            for n in range(first, min(len(chips), first + PANEL_CHIPS)):
                cid, label = chips[n]
                on = self.values[g] == cid and not (cid == "" and g != "sort")  # the *All* chip is the empty value, not a mark
                text = (u"• " if on else u"") + label
                parts.append(u"[%s]" % text if (i == self.cursor and n == col) else text)
            more_l = u"‹ " if first > 0 else u""
            more_r = u" ›" if first + PANEL_CHIPS < len(chips) else u""
            out.append(u"%s:   %s%s%s" % (tr(PANEL_TITLES[g]), more_l, u"   ".join(parts), more_r))
        return out

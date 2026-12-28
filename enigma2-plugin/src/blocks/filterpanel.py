# -*- coding: utf-8 -*-
# U4: the Mediathek's filter panel as the mock's board 4: a rounded panel at the right (title, five rows: a small heading in
# capitals, a row of rounded chips with a check on the value that is set, a ring on the chip with the cursor). The model is
# `filterbar.FilterPanel` (`rows()`); the chips are the pools `panel_0` .. `panel_4` of blocks/chips.py. No enigma2 here:
# `draw` gets the widgets through `get(name)`, the pools by key and the native string through `text`.
from __future__ import print_function

try:
    from . import layout
except (ImportError, ValueError):
    import layout  # noqa: F401

ROWS = layout.FP_ROWS
POOLS = tuple("panel_%d" % g for g in range(ROWS))
PANEL = ("fp_panel", "fp_title") + tuple("fp_h%d" % g for g in range(ROWS)) + tuple("fp_n%d" % g for g in range(ROWS))
WIDGETS = PANEL


def draw(panel, get, pools, translate, text):
    """Show the panel (a FilterPanel) or, with None, hide everything of it."""
    if panel is None:
        for n in PANEL:
            get(n).hide()
        for k in POOLS:
            pools[k].hide()
        return
    get("fp_panel").show()
    title = get("fp_title")
    title.setText(text(translate("Filter & sort")))
    title.show()
    for g, (head, items, cur, cursor, pos) in enumerate(panel.rows(translate)):
        for name, value in (("fp_h%d" % g, head), ("fp_n%d" % g, pos)):
            w = get(name)
            w.setText(text(value))
            w.show()
        pools[POOLS[g]].draw(items, current=cur, cursor=cursor)

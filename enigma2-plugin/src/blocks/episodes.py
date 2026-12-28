# -*- coding: utf-8 -*-
# The episodes block (the series page): the seasons line and the filter chips above, the episode
# list left, the episode's still picture, title, facts and text right. The layout of listdetail
# plus one picture; a single pixmap, fetched after the cursor rested (T-D13).
from __future__ import print_function

WIDGETS = ("list_panel", "side_panel", "chips", "list", "side_title", "side_facts", "side_text", "still")


SIDE_TOP, SIDE_BOTTOM = 395, 1230  # the side panel's inside (the title starts at the top when there is no still picture)


def side_ys(still_shown, title_y=760, facts_y=864, text_y=930):
    """(title_y, facts_y, text_y, text_h): with a still the text lies under it; without one the empty top of the panel is used
    (the title moves up to the panel's top and the text gets the height)."""
    if still_shown:
        return title_y, facts_y, text_y, SIDE_BOTTOM - text_y
    dy = title_y - SIDE_TOP
    return SIDE_TOP, facts_y - dy, text_y - dy, SIDE_BOTTOM - (text_y - dy)

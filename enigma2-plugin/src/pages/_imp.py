# -*- coding: utf-8 -*-
from __future__ import print_function

try:
    from .. import facts, keys, memguard, net, observer, texts
    from ..blocks import apps, layout, common, dialog, detail, filterbar, grid, listdetail, month, player, settings, slideshow, start, states, switch, tiles
except (ImportError, ValueError):
    import facts, keys, memguard, net, observer, texts  # noqa: F401,E401
    from blocks import apps, layout, common, dialog, detail, filterbar, grid, listdetail, month, player, settings, slideshow, start, states, switch, tiles  # noqa: F401

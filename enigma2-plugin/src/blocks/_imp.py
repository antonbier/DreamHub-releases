# -*- coding: utf-8 -*-
# One place that finds the flat modules of the plugin, both inside the
# package (on the box) and with src/ on the path (the tests).
from __future__ import print_function

try:
    from .. import facts, images, keys, memguard, net, texts
except (ImportError, ValueError):
    import facts, images, keys, memguard, net, texts  # noqa: F401,E401

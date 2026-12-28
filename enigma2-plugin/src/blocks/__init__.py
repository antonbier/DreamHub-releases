# -*- coding: utf-8 -*-
# The building blocks of the TV screens (docs/PLAN_TV.md, "The plugin"): each
# block is a pure model (<name>.py: data, paging, key handling, no enigma2)
# and a skin fragment (<name>.xml). tvscreen.py is the one place that turns a
# model into widgets.
from __future__ import print_function

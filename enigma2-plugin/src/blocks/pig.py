# -*- coding: utf-8 -*-
# The pig block (D1, docs/PLAN_TV.md stage 5): a window with the picture of the
# service the box is playing (the skin's own `Pig` renderer over
# `session.VideoPicture`). Its one widget of ours is a plain area that hides the picture
# outside the live list. The page decides what plays (the other box's channel).
from __future__ import print_function

WIDGETS = ("pig_cover",)

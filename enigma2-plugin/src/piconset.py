# -*- coding: utf-8 -*-
# piconset.py: which picon file the TV shows for a service reference (docs/CHANNEL_PROGRESS.md, R5).
# The TV shows the set Gemini names in /etc/enigma2/gpsettings (`config.gwidgets.picon_channel`) and
# enigma2's PiconResolver finds a picture by the first ten fields of the reference, not by name. DreamHub's
# own screens do the same: the active set first, then the other folders. No enigma2 import: tested alone.
# Written for Python 2.7 (the box) and 3.
from __future__ import print_function

import os

GPSETTINGS = "/etc/enigma2/gpsettings"
KEY = "config.gwidgets.picon_channel="
STANDARD = ["/data/picon/", "/usr/share/enigma2/picon/", "/media/hdd/picon/"]
POOL = "/data/piconpool"


def read_active(path=GPSETTINGS):
    """The folder Gemini's settings name as the TV's channel picons (with a closing /), or None."""
    try:
        with open(path) as f:
            for line in f:
                line = line.strip()
                if line.startswith(KEY):
                    d = line[len(KEY):].strip().rstrip("/")
                    if d.startswith("/") and os.path.isdir(d):
                        return d + "/"
    except (IOError, OSError):
        pass
    return None


def names(ref):
    """The file names a picture of `ref` may have, as the resolver tries them: the whole reference (an
    address makes that one unlikely), the first ten fields, and the same with `1_` first (internet types),
    the flags field 0 and a DVB-T namespace as EEEE0000."""
    if not ref:
        return []
    out = []
    full = ref.replace(":", "_").rstrip("_") + ".png"
    fields = ref.split(":")[:10]
    if len(fields) == 10:
        fields = [f.upper() for f in fields]
        fields[1] = "0"
        if len(fields[6]) == 8 and fields[6].startswith("EEEE"):
            fields[6] = "EEEE0000"
        out.append("_".join(fields) + ".png")
        out.append("1_" + "_".join(fields[1:]) + ".png")
    out.insert(0, full)
    seen = []
    for n in out:
        if n not in seen:
            seen.append(n)
    return seen


def folders(gpsettings=GPSETTINGS, standard=None, pool=POOL):
    """The folders to look in, the TV's active set first."""
    dirs = []
    active = read_active(gpsettings)
    if active:
        dirs.append(active)
    dirs += list(STANDARD if standard is None else standard)
    try:
        dirs += [os.path.join(pool, d) + "/" for d in sorted(os.listdir(pool))]
    except OSError:
        pass
    out = []
    for d in dirs:
        if d not in out and os.path.isdir(d):
            out.append(d)
    return out


def find(ref, dirs):
    """The first existing picture file of `ref` in `dirs` (folders in order), or None."""
    for d in dirs:
        for n in names(ref):
            p = d + n
            if os.path.exists(p):
                return p
    return None

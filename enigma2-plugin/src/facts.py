# -*- coding: utf-8 -*-
# The facts of the status line and the small notifications of the start page,
# as text (docs/TV_CONTRACT.md: `tv/status`, `tv/inbox`). The backend sends
# facts and codes; the words and the arithmetic (free recording time) are
# here. Pure Python, no enigma2, Python 2.7 and 3.
#
# On Python 2 the gettext function returns `str` (bytes) and JSON gives
# `unicode`: `native()` brings both to the native string type before they are
# put together, so a German "ä" next to a name with an umlaut never raises.
from __future__ import print_function

import time

try:
    from . import texts
except (ImportError, ValueError):
    import texts  # noqa: F401  (the tests load the flat modules)

# What an hour of recording takes: an assumption (an HD stream of a satellite channel is
# about 4 GB an hour); the line says "about".
BYTES_PER_HOUR = 4 * 1000 * 1000 * 1000
MAX_NOTES = 5


def native(x):
    """`x` as the native `str` of this Python (bytes on 2, text on 3)."""
    if x is None:
        return ""
    if str is bytes:
        return x.encode("utf-8") if not isinstance(x, str) and hasattr(x, "encode") else str(x)
    return x.decode("utf-8") if isinstance(x, bytes) else str(x)


def text(x):
    """`x` as text (`unicode` on 2, `str` on 3): bytes are UTF-8 (a gettext answer on Python 2), None is empty. Compose a row from text(...) parts:
    `u"%s" % some_bytes` raises UnicodeDecodeError on Python 2 as soon as the bytes hold an umlaut (a German catalogue, a title with an a-umlaut)."""
    if x is None:
        return u""
    if isinstance(x, bytes):
        return x.decode("utf-8", "replace")
    return x if hasattr(x, "encode") else u"%s" % (x,)


def texty(translate):
    """A translator whose answers are text, whatever it gives (the box's gettext: UTF-8 bytes on Python 2): rows are composed from text."""
    tr = translate or (lambda s: s)
    return lambda msgid: text(tr(msgid))


MONTH_NAMES = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December")


def long_date(day, month, year, translate=None):
    """A day with its month written out, in the language's own form (D2): the pattern is a catalogue entry (`{day}`, `{month}`,
    `{month_lower}`, `{year}`), so German reads `18. Dezember 2026`, English `December 18, 2026`, Italian `18 dicembre 2026`; a language with
    no entry gets the day first."""
    tr = texty(translate)
    name = tr(MONTH_NAMES[month - 1])
    out = tr("{day} {month} {year}")
    for key, value in (("{day}", u"%d" % day), ("{month_lower}", name.lower()), ("{month}", name), ("{year}", u"%d" % year)):
        out = out.replace(key, value)
    return out


def clock_text(ts, now=None, localtime=time.localtime):
    """`20:15` for today, `24.11. 20:15` for another day (numbers only: no language of the box's libc)."""
    t = localtime(ts)
    n = localtime(time.time() if now is None else now)
    if (t.tm_year, t.tm_yday) == (n.tm_year, n.tm_yday):
        return "%02d:%02d" % (t.tm_hour, t.tm_min)
    return "%02d.%02d. %02d:%02d" % (t.tm_mday, t.tm_mon, t.tm_hour, t.tm_min)


def hours_free(free_bytes):
    return int(free_bytes // BYTES_PER_HOUR)


def status_parts(status, translate=None, now=None, localtime=time.localtime):
    """The status line as a list of short texts: the recording now or the next one, the free
    recording time, the sources that are off. [] when there is nothing to say."""
    tr = translate or (lambda s: s)
    if not status:
        return []
    if status.get("box") is False:
        return [native(tr("The box is not answering"))]
    parts = []
    nt = status.get("nextTimer")
    if nt:
        name = native(nt.get("name"))
        if nt.get("running"):
            parts.append(native(tr("Recording now: %s")) % name)
        else:
            parts.append(native(tr("Next recording: %s  %s")) % (clock_text(int(nt.get("begin") or 0), now, localtime), name))
    else:
        parts.append(native(tr("No recording planned")))
    disk = status.get("disk")
    if disk and disk.get("freeBytes") is not None:
        parts.append(native(tr("About %d h of recording left")) % hours_free(int(disk["freeBytes"])))
    for s in status.get("sources") or []:
        if s.get("online") is False:
            parts.append(native(tr("%s offline")) % native(s.get("name") or s.get("s")))
    return parts


def status_line(status, translate=None, now=None, localtime=time.localtime):
    return "   |   ".join(status_parts(status, translate, now, localtime))


def note_text(note, translate=None):
    """One notification as a sentence, or None for a code this plugin does not know (a newer backend)."""
    tr = translate or (lambda s: s)
    code = note.get("code") or ""
    msgid = texts.CODES.get(code)
    if msgid is None:
        return None
    p = note.get("p") or {}
    if code == "tv.note.disk.aboveThreshold":
        try:
            arg = int(p.get("percent") or 0)
        except (TypeError, ValueError):
            arg = 0
    elif code == "tv.note.library.requestAvailable":
        arg = native(p.get("title"))
    else:
        arg = native(p.get("name"))
    return native(tr(msgid)) % arg


def note_lines(notes, translate=None):
    """The lines of the notification dialog (at most five, those this plugin can word)."""
    out = []
    for n in (notes or [])[:MAX_NOTES]:
        t = note_text(n, translate)
        if t:
            out.append(t)
    return out


def note_ids(notes):
    """Every id of the notes, also the ones with no words here: they are marked as shown too."""
    return [n["id"] for n in (notes or [])[:MAX_NOTES] if n.get("id")]

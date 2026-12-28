# -*- coding: utf-8 -*-
# The fixture tree T of docs/REVIEW_TV_TESTPLAN.md (T2), built exactly from the manifest there: sparse files, .ts.meta, covers,
# sidecars. The location `T/missing` is never created. `build(T)` is the 781-recording index plus the two videos; `extras_*`
# add the edge fixtures the plan says to keep separate (they would change the 781).
import base64
import os
import struct

MTIME = 1600000000
BASE = 1700000000
# 1x1 pictures, encoded once with Go's image encoders: a red JPEG and a blue PNG (the backend decodes and scales them)
RED_JPEG = base64.b64decode("/9j/2wCEAAIBAQEBAQIBAQECAgICAgQDAgICAgUEBAMEBgUGBgYFBgYGBwkIBgcJBwYGCAsICQoKCgoKBggLDAsKDAkKCgoBAgICAgICBQMDBQoHBgcKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCgoKCv/AABEIAAEAAQMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/APi+iiiv5TP9/D//2Q==")
BLUE_PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/AgAA/wMAAQsBAovLOX0AAAAASUVORK5CYII=")


def _make(path, size=0, data=None):
    d = os.path.dirname(path)
    if not os.path.isdir(d):
        os.makedirs(d)
    with open(path, "wb") as f:
        if data is not None:
            f.write(data)
        elif size:
            f.truncate(size)
    os.utime(path, (MTIME, MTIME))


def rec(T, rel, j, title, desc, dated):
    """One recording: the sparse .ts of 1 MiB + j bytes and its .ts.meta (UTF-8, LF, four lines, final LF)."""
    p = os.path.join(T, rel)
    _make(p, 1048576 + j)
    start = BASE + 60 * j if dated else 0
    meta = u"1:0:1:1:1:1:0:0:0:0:\n%s\n%s\n%d\n" % (title, desc, start)
    _make(p + ".meta", data=meta.encode("utf-8"))
    return p


def build(T):
    """The core manifest; returns {"indexed": 781, "dated": 354, ...} counted from what was written."""
    n = dated_n = 0
    for i in range(320):
        rec(T, "movie/Big/r%03d.ts" % i, i, u"Film %03d" % (319 - i), u"Drama, USA 2011", True)
        n, dated_n = n + 1, dated_n + 1
    for i in range(419):
        s, e = 1 + i // 50, 1 + i % 50
        rec(T, "movie/Series/Orbit/S%02d/e%03d.ts" % (s, i), 320 + i, u"Orbit", u"Staffel %d Folge %d Familie, USA 2001" % (s, e), i < 25)
        n, dated_n = n + 1, dated_n + (1 if i < 25 else 0)
    rec(T, "movie/A/Twin.ts", 739, u"Twin", u"Drama, USA 2011", True)
    rec(T, "nas/B/Twin.ts", 740, u"Twin", u"Drama, USA 2011", True)
    n, dated_n = n + 2, dated_n + 2
    for i in range(40):
        rec(T, "movie/Loose/20991231 2359 - u%03d.ts" % i, 741 + i, u"Loose %03d" % i, u"", i < 7)
        n, dated_n = n + 1, dated_n + (1 if i < 7 else 0)
    for i in range(90):
        os.makedirs(os.path.join(T, "movie/Doors/D%03d" % i))
    os.makedirs(os.path.join(T, "movie/Doors/D055/Child"))
    os.makedirs(os.path.join(T, "movie/Empty"))
    # covers: red JPEG at Twin A and Orbit e001, blue PNG at Twin B; no e000 art
    _make(os.path.join(T, "movie/A/Twin.jpg"), data=RED_JPEG)
    _make(os.path.join(T, "nas/B/Twin.png"), data=BLUE_PNG)
    _make(os.path.join(T, "movie/Series/Orbit/S01/e001.jpg"), data=RED_JPEG)
    # sidecars of Twin A
    a = os.path.join(T, "movie/A/Twin")
    _make(a + ".eit", data=b"e")
    _make(a + ".ts.sc", data=b"s")
    ap = struct.pack(">QQQQ", 0, 0, 188, 475200000)
    _make(a + ".ts.ap", data=ap)
    _make(a + ".ts.cuts", data=struct.pack(">QI", 237600000, 3))
    for rel in ("movie/Big/r000.ts", "movie/Big/r319.ts", "movie/Series/Orbit/S01/e001.ts"):
        _make(os.path.join(T, rel) + ".ap", data=ap)
    # plain videos
    _make(os.path.join(T, "movie/Clips/One.mp4"), size=201)
    _make(os.path.join(T, "movie/Clips/Two.mkv"), size=202)
    return {"indexed": n, "dated": dated_n, "undated": n - dated_n, "unmatched": 40, "videos": 2}


def extras_bad(T):
    """Names the JSON cannot carry, hidden and linked things (scenario 4), under movie/Bad plus T/out."""
    bad = os.path.join(T, "movie/Bad")
    bb = bad.encode("utf-8")
    os.makedirs(bad)
    os.makedirs(os.path.join(T, "movie/Bad/d�"))
    for raw, size in ((bb + b"/a\xff.ts", 11), (bb + b"/d\xff/x.ts", 12), (bb + b"/a\xef\xbf\xbd.ts", 13), (bb + b"/d\xef\xbf\xbd/x.ts", 14), (bb + b"/z.ts", 15)):
        d = os.path.dirname(raw)
        if not os.path.isdir(d):
            os.makedirs(d)
        with open(raw, "wb") as f:
            f.truncate(size)
    for rel in ("movie/Bad/.hide.ts", "movie/Bad/.dir/x.ts", "movie/Bad/old.ts.trash", "movie/Bad/note.txt", "out/x.ts"):
        _make(os.path.join(T, rel), size=1)
    os.symlink(os.path.join(T, "out"), os.path.join(T, "movie/Bad/Link"))
    os.symlink(os.path.join(T, "out/x.ts"), os.path.join(T, "movie/Bad/link.ts"))


def extras_upper(T):
    _make(os.path.join(T, "movie/Clips/Clip.TS"), size=203)

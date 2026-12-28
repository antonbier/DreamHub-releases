# -*- coding: utf-8 -*-
# Shared pieces of the T2 scenarios: the environment (a fresh tree T from the manifest, the backend on it, the plugin's pages on an
# HTTP adapter) and the helpers that drive a page the way tvscreen does (keys, dialogs, results delivered with `delivering`).
#
# Skipped unless DREAMHUB_T2_BACKEND names a backend binary built from this tree (dev/run_t2.sh builds it).
import os
import shutil
import sys
import tempfile
import time
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
for sub in ("..", "../../src"):
    sys.path.insert(0, os.path.normpath(os.path.join(HERE, sub)))
sys.path.insert(0, HERE)
import adapter  # noqa: E402
import manifest  # noqa: E402
import net  # noqa: E402
import server  # noqa: E402
from blocks import dialog  # noqa: E402
from pages import folders, mediathek, navigation, recordings, visit  # noqa: E402

BINARY = os.environ.get("DREAMHUB_T2_BACKEND", "")
needs_backend = unittest.skipUnless(BINARY and os.path.isfile(BINARY), "set DREAMHUB_T2_BACKEND to a backend built from this tree (enigma2-plugin/dev/run_t2.sh)")
OK, CANCEL = dialog.OK, dialog.CANCEL
NOW = 1700000000 + 60 * 800 + 7200
FOLDERS = {"id": "folders", "title": "tv.page.recordings", "block": "listdetail", "source": "/api/v1/library/tv/folders"}
RECORDINGS = {"id": "recordings", "title": "tv.page.recordings", "block": "listdetail+states", "source": "/api/v1/library/tv/recordings"}
FOLDERS_API = "/api/v1/library/tv/folders"
RECINFO_API = "/api/v1/library/tv/recinfo"


class Env(object):
    """One tree T, one backend on it. `missing` adds the location that is never created; `extras` are manifest functions."""

    def __init__(self, missing=False, extras=(), locations=("movie", "nas")):
        self.T = tempfile.mkdtemp(prefix="dh-t2-T-")
        self.summary = manifest.build(self.T)
        for x in extras:
            getattr(manifest, x)(self.T)
        locs = [os.path.join(self.T, l) for l in locations] + ([os.path.join(self.T, "missing")] if missing else [])
        self.backend = server.Backend(BINARY, locs)
        self.backend.start()
        self.boxes = []

    def close(self):
        self.backend.cleanup()
        shutil.rmtree(self.T, ignore_errors=True)

    def restart(self, locations=None):
        """A new backend (new port, empty data, a fresh index and mock player) on the same tree; `locations` names the locations
        again (names under T, a name not created stays missing)."""
        self.backend.cleanup()
        if locations is not None:
            self.backend.locations = [os.path.join(self.T, l) for l in locations]
        self.backend = server.Backend(BINARY, self.backend.locations)
        self.backend.start()
        self.boxes = []

    def path(self, rel):
        return os.path.join(self.T, rel)

    # --- the plugin's side
    def new_net(self, role="admin", hold=False):
        box = adapter.HttpBox(self.backend, hold=hold)
        n = net.Net(base=self.backend.base.encode("ascii"), get_page=box)
        n.set_token(self.backend.admin if role == "admin" else self.backend.viewer)
        self.boxes.append(box)
        return box, n

    def folders_page(self, role="admin", hold=False, start=True, sort=None):
        box, n = self.new_net(role, hold)
        p = folders.FoldersPage(n, dict(FOLDERS), lambda: None, clock=lambda: float(NOW), localtime=time.gmtime)
        if sort:
            p.sort = sort
        if start:
            p.start()
        return box, p

    def recordings_page(self, role="admin", hold=False):
        box, n = self.new_net(role, hold)
        p = recordings.RecordingsPage(n, dict(RECORDINGS), lambda: None, clock=lambda: float(NOW), localtime=time.gmtime)
        p.start()
        return box, p

    # --- the backend's side, as a person with a browser would ask
    def api(self, path, role="admin", method="GET", body=None, raw=False):
        return self.backend.call(method, path, body, self.backend.admin if role == "admin" else self.backend.viewer, raw=raw)

    def warm(self, rel="movie/A/Twin.ts", timeout=30):
        """Waits until the library index has been read (the folders route never waits for it): a recording of the tree has its start."""
        t0 = time.time()
        while time.time() - t0 < timeout:
            self.api("/api/v1/library/tv/recordings")
            ok = self.row_of(rel)
            if ok and ok.get("ts"):
                return
            time.sleep(0.2)
        raise AssertionError("the index did not warm up")

    def loc(self, name):
        st, r = self.api(FOLDERS_API)
        assert st == 200, (st, r)
        for l in r["locations"]:
            if l["name"] == name:
                return l["id"]
        raise AssertionError("no location " + name)

    def row_of(self, rel):
        """The folders route's row of one file of T (rel like movie/A/Twin.ts), asked directly."""
        loc_name, _, rest = rel.partition("/")
        folder = rest.rpartition("/")[0]
        import urllib.parse
        q = "?loc=%s&path=%s&n=60" % (self.loc(loc_name), urllib.parse.quote(folder, safe="/"))
        after = ""
        while True:
            st, r = self.api(FOLDERS_API + q + after)
            if st != 200:
                return None
            for it in r["items"]:
                if it["k"].split("#", 1)[1] == self.path(rel):
                    return it
            if not r.get("next"):
                return None
            after = "&after=" + r["next"]


# ---------------------------------------------------------------- driving a page
def titles(p):
    return [e.title for e in p.list.entries]


def go(p, key, times=1):
    for _ in range(times):
        p.key(key)


def take(p):
    return p.take_dialog()


def deliver(p, d, result):
    """The result of dialog `d` reaches the page the way tvscreen delivers it: both `delivering` set to the originating dialog, then cleared."""
    targets = [p, getattr(p, "actions", None)]
    for t in targets:
        if t is not None:
            t.delivering = d
    try:
        p.dialog_done(result)
    finally:
        for t in targets:
            if t is not None:
                t.delivering = None


def press(d, *keys):
    """Real Dialog keys; the result of the last one (None while the dialog stays open)."""
    r = None
    for k in keys:
        r = d.key(k)
    return r


def choose(p, label, expect_kind="choice"):
    """Opens nothing: takes the open menu and answers it with the entry named `label`, chosen with arrows and OK. Returns the dialog."""
    d = take(p)
    assert d is not None and d.kind == expect_kind, d
    names = list(d.lines)
    assert label in names, (label, names)
    target = names.index(label)
    while d.cursor < target:
        d.key("down")
    while d.cursor > target:
        d.key("up")
    res = d.key("ok")
    deliver(p, d, res)
    return d


def path_of(key):
    return key.split("#", 1)[1]


def exists(env, rel):
    return os.path.lexists(env.path(rel))


def disk(env):
    """Everything under T: {relative path: (size, mtime, link target)}; the oracle for "unchanged disk"."""
    out = {}
    for root, dirs, files in os.walk(env.T):
        for n in dirs + files:
            p = os.path.join(root, n)
            st = os.lstat(p)
            out[os.path.relpath(p, env.T)] = (st.st_size, int(st.st_mtime), os.readlink(p) if os.path.islink(p) else None)
    return out


class Case(unittest.TestCase):
    """A test case that makes its environments through `fresh()` and closes them afterwards (a destructive case gets its own copy of T)."""

    def fresh(self, warm=True, **kw):
        env = Env(**kw)
        self.addCleanup(env.close)
        if warm:
            env.warm()
        return env


def walk(env, loc, path="", sort="new", n=60, role="admin", limit=100):
    """Every page of one folder through the route: (folders, items, pages). `loc` is a location name."""
    import urllib.parse
    lid = env.loc(loc) if not loc.startswith("r") or len(loc) != 9 else loc
    after, fo, it, pages = "", [], [], 0
    while pages < limit:
        st, r = env.api(FOLDERS_API + "?loc=%s&path=%s&sort=%s&n=%d%s" % (lid, urllib.parse.quote(path, safe="/%"), sort, n, after), role)
        assert st == 200, (st, r)
        fo += r["folders"]
        it += r["items"]
        pages += 1
        if not r.get("next"):
            return fo, it, pages
        after = "&after=" + r["next"]
    raise AssertionError("no end")

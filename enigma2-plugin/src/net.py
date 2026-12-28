# -*- coding: utf-8 -*-
# The plugin's side of the TV contract (docs/TV_CONTRACT.md): URLs, header
# names and values as byte strings, the session token (in memory only), the
# version handshake header, and fetches that never raise into the GUI thread.
# Written for Python 2.7 and 3.
#
# The reason for the byte strings: on Python 2 twisted's getPage refuses a
# `unicode` url ("url must be bytes, not unicode") and JSON gives `unicode`,
# so everything is encoded to UTF-8 and percent-escaped before it gets there.
from __future__ import print_function

import json

try:  # Python 2
    from urllib import quote as _quote
    text_type = unicode  # noqa: F821
except ImportError:  # Python 3
    from urllib.parse import quote as _quote
    text_type = str

CONTRACT_VERSION = 1
PHOTO_PREFIX = b"/api/v1/tv/photos/asset/"
IMAGE_PREFIX = b"/api/v1/library/image?"
BLOCKS = (b"tiles", b"grid", b"listdetail", b"detail", b"filterbar", b"dialog", b"settings", b"states", b"month", b"slideshow", b"player", b"switch", b"list", b"values", b"folders", b"shortcuts")
HANDSHAKE = b"v=" + str(CONTRACT_VERSION).encode("ascii") + b"; blocks=" + b",".join(BLOCKS)
API = b"/api/v1"
DEFAULT_BASE = b"http://127.0.0.1:8765"


def to_bytes(x):
    """Any text or number as UTF-8 bytes (`str` on Python 2)."""
    if isinstance(x, bytes):
        return x
    if not isinstance(x, text_type):
        x = text_type(x)
    return x.encode("utf-8")


def build_url(base, path, params=None):
    """base + path + ?query as bytes; every part is encoded, so a title with
    a non-ASCII letter or a cursor with odd characters is safe. `params` is a
    list of pairs (order kept) or a dict (sorted by name)."""
    url = to_bytes(base).rstrip(b"/") + to_bytes(path)
    if params:
        pairs = sorted(params.items()) if isinstance(params, dict) else list(params)
        url += b"?" + b"&".join(
            to_bytes(_quote(to_bytes(k), safe=b"")) + b"=" + to_bytes(_quote(to_bytes(v), safe=b""))
            for k, v in pairs
        )
    return url


def _quote_part(x):
    """One path part, escaped."""
    return to_bytes(_quote(to_bytes(x), safe=b""))


def _log_fault():
    """A fault inside a screen callback goes to enigma2's log (journalctl), never up to twisted."""
    try:
        import traceback
        traceback.print_exc()
    except Exception:
        pass


class Result(object):
    """What a fetch hands back, always; a failure is a value, not an exception.
    `code` is the contract's error code or one of ours: offline (nothing
    answered), session (401: ask for a new token), timeout, bad_answer,
    http_<status>."""

    def __init__(self, ok, data=None, status=0, code=None):
        self.ok = ok
        self.data = data
        self.status = status
        self.code = code

    def __repr__(self):
        return "Result(ok=%r, status=%r, code=%r)" % (self.ok, self.status, self.code)


def _parse(body):
    try:
        if isinstance(body, bytes):
            body = body.decode("utf-8")
        data = json.loads(body)
    except Exception:
        return Result(False, None, 200, "bad_answer")
    if not isinstance(data, dict):
        return Result(False, None, 200, "bad_answer")
    return Result(True, data, 200)


def _from_failure(failure):
    """A twisted Failure (or anything) as a Result."""
    value = getattr(failure, "value", failure)
    status = getattr(value, "status", None)
    try:
        status = int(status)
    except (TypeError, ValueError):
        status = 0
    if status:
        code = None
        body = getattr(value, "response", None)
        try:
            err = json.loads(body.decode("utf-8") if isinstance(body, bytes) else body)
            code = err["error"]["code"]
        except Exception:
            code = None
        if not code:
            code = "session" if status == 401 else "http_%d" % status
        elif status == 401 and code == "profile_session_invalid":
            code = "session"
        return Result(False, None, status, str(code))
    name = value.__class__.__name__
    if "Timeout" in name:
        return Result(False, None, 0, "timeout")
    return Result(False, None, 0, "offline")


class Net(object):
    """One per plugin. `get_page` is twisted.web.client.getPage on the box,
    anything with the same call in the tests; it is looked up late so the
    module imports without twisted."""

    def __init__(self, base=DEFAULT_BASE, get_page=None, timeout=15):
        self.base = to_bytes(base)
        self._get_page = get_page
        self.timeout = timeout
        self._token = None  # in memory only, never written, never logged

    def set_token(self, token):
        self._token = None if token is None else to_bytes(token)

    def has_token(self):
        return self._token is not None

    def headers(self, handshake=False, post=False):
        h = {b"Accept": b"application/json"}
        if self._token is not None:
            h[b"X-DreamHub-Profile"] = self._token
        if handshake:
            h[b"X-DreamHub-TV"] = HANDSHAKE
        if post:
            h[b"X-DreamHub-Request"] = b"1"
            h[b"Content-Type"] = b"application/json"
        return h

    def url(self, path, params=None):
        return build_url(self.base, path, params)

    def _page(self):
        if self._get_page is None:
            from twisted.web.client import getPage
            self._get_page = getPage
        return self._get_page

    def request(self, path, params=None, on_done=None, handshake=False, method=b"GET", body=None):
        """Ask the backend; `on_done(Result)` is called once, later, and
        never with an exception. Nothing here raises into the caller."""
        done = [False]

        def finish(result):
            if done[0]:
                return
            done[0] = True
            if on_done is not None:
                try:
                    on_done(result)
                except Exception:
                    _log_fault()  # a broken screen callback must not break twisted's loop

        try:
            post = method in (b"POST", b"PATCH")
            kw = {"method": method, "headers": self.headers(handshake, post), "timeout": self.timeout}
            if post:
                kw["postdata"] = to_bytes(json.dumps(body if body is not None else {}))
            d = self._page()(self.url(path, params), **kw)
            d.addCallbacks(lambda b: finish(_parse(b)), lambda f: finish(_from_failure(f)))
        except Exception as e:
            finish(_from_failure(e))

    def get(self, path, params=None, on_done=None, handshake=False):
        self.request(path, params, on_done, handshake)

    def session(self, on_done, pin=None):
        """POST /tv/session (no token yet); keeps the token it gets."""
        def got(r):
            if r.ok and r.data.get("token"):
                self.set_token(r.data["token"])
            on_done(r)
        self.request(API + b"/tv/session", None, got, method=b"POST", body={"pin": pin} if pin else {})

    def hook(self, ref, begin, title, on_done):
        """`tv/hook`: the facts about one broadcast (`begin` UTC seconds) or one recording (`begin` None)."""
        params = [("ref", to_bytes(ref)), ("title", to_bytes(title or ""))]
        if begin is not None:
            params.append(("begin", to_bytes(int(begin))))
        self.get(API + b"/tv/hook", params, on_done)

    def pages(self, on_done):
        self.get(API + b"/tv/pages", None, on_done, handshake=True)

    def rows(self, row, after=None, on_done=None):
        self.get(API + b"/library/tv/rows/" + _quote_part(row), [("after", after)] if after else None, on_done)

    def get_raw(self, url, on_done):
        """A picture (or any body): `on_done(Result)` with `data` = the bytes. `url` is
        the full byte-string URL (poster_url). Never raises."""
        done = [False]

        def finish(result):
            if done[0]:
                return
            done[0] = True
            try:
                on_done(result)
            except Exception:
                _log_fault()

        try:
            d = self._page()(to_bytes(url), method=b"GET", headers=self.headers(), timeout=self.timeout)
            d.addCallbacks(lambda b: finish(Result(True, b, 200)), lambda f: finish(_from_failure(f)))
        except Exception as e:
            finish(_from_failure(e))

    def settings(self, on_done):
        self.get(API + b"/tv/settings", None, on_done)

    def status(self, on_done):
        self.get(API + b"/tv/status", None, on_done)

    def inbox(self, on_done):
        self.get(API + b"/tv/inbox", None, on_done)

    def inbox_seen(self, ids, on_done=None):
        """The notes were shown: they are not listed again for this profile."""
        self.post(API + b"/tv/inbox/seen", {"ids": list(ids)}, on_done or (lambda r: None))

    def tonight(self, path, on_done):
        self.get(path or API + b"/tv/tonight", None, on_done)

    def ext_page(self, path, on_done):
        """The data of an extension's page (`tv/ext/{id}`; `path` is the descriptor's source)."""
        self.get(path, None, on_done)

    def photos(self, path, on_done):
        """The albums (`tv/photos`; `path` is the descriptor's source)."""
        self.get(path or API + b"/tv/photos", None, on_done)

    def photo_album(self, album, after, on_done):
        """The pictures of one album, 50 a page (`after` = the `next` of the page before)."""
        self.get(API + b"/tv/photos/" + _quote_part(album), [("after", after)] if after else None, on_done)

    def photo_timeline(self, after, on_done):
        """One page of single pictures, newest first (`after` = the `next` of the page before)."""
        self.get(API + b"/tv/photos/timeline", [("after", after)] if after else None, on_done)

    def photo_picture(self, rel, on_done):
        """The bytes of a resized picture; `rel` is the `url` / `cover` the backend sent (a path of
        its own). Any other path is refused here, not fetched."""
        rel = to_bytes(rel)
        if not rel.startswith(PHOTO_PREFIX):
            on_done(Result(False, None, 0, "bad_answer"))
            return
        path, _, query = rel.partition(b"?")
        params = [tuple(p.split(b"=", 1)) for p in query.split(b"&") if b"=" in p]
        self.get_raw(self.url(path, params), on_done)

    def photo_cover(self, album, on_done):
        """The bytes of an album's cover: one small square JPEG made by the backend (the server's own
        thumbnails are WebP, which the box cannot show). `a:<id>` names a single picture of the timeline, not an album."""
        album = to_bytes(album)
        params = [("w", 420)]
        if album.startswith(b"a:"):
            album, params = album[2:], params + [("asset", 1)]
        self.get_raw(self.url(API + b"/tv/photo-cover/" + _quote_part(album), params), on_done)

    def music(self, path, after, on_done):
        """The albums (`library/tv/music`; `path` is the descriptor's source; `after` = the `next` before)."""
        self.get(path or API + b"/library/tv/music", [("after", after)] if after else None, on_done)

    def music_album(self, key, on_done):
        """The songs of one album (`key` = the album's `k`)."""
        self.get(API + b"/library/tv/music/" + _quote_part(key), None, on_done)

    def patch_settings(self, values, confirm, on_done):
        """`PATCH /tv/settings`: without `confirm` the answer only lists what would change (the
        preview), with it the values are saved."""
        body = {"values": values}
        if confirm:
            body["confirm"] = True
        self.request(API + b"/tv/settings", None, on_done, method=b"PATCH", body=body)

    def title(self, key, on_done, season=None, extra=None):
        """The detail of a title; for a series `season` (a number, or "all") asks for that season's episodes.
        `extra` are more query pairs (state, after) of the all-seasons list."""
        q = []
        if season is not None:
            q.append(("season", season if season == "all" else int(season)))
        q.extend(extra or [])
        self.get(API + b"/library/tv/title/" + _quote_part(key), q or None, on_done)

    def season_requests(self, key, on_done):
        """The request manager's view of a series: `can` and the state of each season (`se`)."""
        self.get(API + b"/library/tv/request/" + _quote_part(key), None, on_done)

    def post(self, path, body, on_done):
        self.request(path, None, on_done, method=b"POST", body=body)

    def image_url(self, rel):
        """The URL of a picture path the backend itself sent (`i` of a music album, already with its
        query); any other path is no picture of ours and gives None."""
        rel = to_bytes(rel)
        if not rel.startswith(IMAGE_PREFIX) or b"\n" in rel or b" " in rel:
            return None
        return self.base + rel

    def still_url(self, ref, w=720):
        """An episode's still: `ref` is the `i` of the episode (instance:driver ref); the backend checks it."""
        return self.url(API + b"/library/image", [("e", ref), ("w", int(w))])

    def backdrop_url(self, key, w=1280):
        """The wide picture behind a title's page (the index knows it by the card key)."""
        return self.url(API + b"/library/image", [("k", key), ("kind", "backdrop"), ("w", int(w))])

    def poster_url(self, key, w=240):
        # fit=cover: a wide picture comes cropped to a poster's shape (the screens show a picture at its own size)
        if to_bytes(key).startswith(b"tmdb:/"):  # a title of the request manager's Discover: its TMDB picture, through DreamHub
            return self.url(API + b"/library/image", [("instance", "tmdb"), ("ref", to_bytes(key)[5:]), ("kind", "poster"), ("w", int(w))])
        return self.url(API + b"/library/image", [("k", key), ("w", int(w)), ("fit", "cover")])

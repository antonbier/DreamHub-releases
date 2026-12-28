# -*- coding: utf-8 -*-
# An HTTP adapter with the interface of tests/dummy_backend.Box (the callable twisted's getPage stands for in net.Net, `hold`,
# `queue`, `calls`, `flush()`), but every call goes to the real backend over loopback. The request is made when the plugin asks;
# the *reply* is held when `hold` is set and handed to the plugin one at a time by `release()` (or all by `flush()`), so the
# order of replies can be chosen. `log` keeps what happened: method, path, query, the status, whether the reply was delivered.
import json
import urllib.error
import urllib.request


class Failed(Exception):
    """What a twisted web Error looks like to net._from_failure: `status` and the body in `response`."""

    def __init__(self, status, body):
        Exception.__init__(self, "http %d" % status)
        self.status = status
        self.response = body


class Offline(Exception):
    pass


class Entry(object):
    def __init__(self, method, path, query, body, headers):
        self.method, self.path, self.query, self.body, self.headers = method, path, query, body, headers
        self.status = None
        self.reply = None  # bytes
        self.error = None
        self.delivered = False
        self.cbs = None
        self.dropped = False

    def json(self):
        return json.loads(self.reply.decode("utf-8")) if self.reply else None


class Done(object):
    def __init__(self, box, entry):
        self.box, self.entry = box, entry
        box.queue.append(self)

    def addCallbacks(self, ok, bad):
        self.entry.cbs = (ok, bad)
        if not self.box.hold:
            self.box.flush()
        return self

    def fire(self):
        e = self.entry
        e.delivered = True
        if e.cbs is None:
            return
        if e.error is not None:
            e.cbs[1](e.error)
        elif e.status >= 400:
            e.cbs[1](Failed(e.status, e.reply))
        else:
            e.cbs[0](e.reply)


class HttpBox(object):
    def __init__(self, backend, hold=False, timeout=30):
        self.backend = backend
        self.hold = hold
        self.queue = []
        self.log = []  # [Entry] in the order asked
        self.timeout = timeout
        self.corrupt_after = False  # every `after=` of a request is broken on its way (to get a real 400 invalid_cursor)

    @property
    def calls(self):  # the shape of the dummy's: (method, path, query, body, headers)
        return [(e.method, e.path, e.query, e.body, e.headers) for e in self.log]

    def __call__(self, url, method=b"GET", headers=None, timeout=None, postdata=None):
        assert isinstance(url, bytes), "unicode url"
        hdr = {}
        for k, v in (headers or {}).items():
            assert isinstance(k, bytes) and isinstance(v, bytes), (k, v)
            hdr[k.decode("latin-1")] = v.decode("latin-1")
        u = url.decode("ascii")
        assert u.startswith(self.backend.base), u  # the plugin must reach the backend under test, nothing else
        rel = u[len(self.backend.base):]
        path, _, query = rel.partition("?")
        body = json.loads(postdata.decode("utf-8")) if postdata else None
        if self.corrupt_after and "after=" in query:
            query = "&".join("after=!!corrupt!!" if q.startswith("after=") else q for q in query.split("&"))
            u = self.backend.base + path + "?" + query
        e = Entry(method.decode(), path, query, body, hdr)
        self.log.append(e)
        req = urllib.request.Request(u, data=postdata, method=method.decode(), headers=hdr)
        try:
            with urllib.request.urlopen(req, timeout=self.timeout) as r:
                e.status, e.reply = r.status, r.read()
        except urllib.error.HTTPError as x:
            e.status, e.reply = x.code, x.read()
        except Exception as x:  # nothing answered
            e.error = Offline(str(x))
        return Done(self, e)

    def flush(self):
        while self.queue:
            self.queue.pop(0).fire()

    def release(self, n=1):
        """Hands the oldest held reply(ies) to the plugin, one at a time (a reply may start new requests: those queue behind)."""
        for _ in range(n):
            if self.queue:
                self.queue.pop(0).fire()

    def release_last(self):
        if self.queue:
            self.queue.pop().fire()

    def drop(self):
        """Forgets the held replies (the screen was closed with replies pending)."""
        out, self.queue = self.queue, []
        return out

    def asked(self, path=None, method=None):
        return [e for e in self.log if (path is None or e.path == path) and (method is None or e.method == method)]

    def folders(self):
        return self.asked("/api/v1/library/tv/folders")

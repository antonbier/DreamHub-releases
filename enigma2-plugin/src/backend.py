# -*- coding: utf-8 -*-
# Talks to DreamHub's own backend on 127.0.0.1 — no business logic here,
# just the two calls this launcher needs (CONCEPT.md: "a launcher, not a
# second UI"; PRINCIPLES.md: no re-implementing what already exists
# elsewhere). Both endpoints are deliberately public/unauthenticated on the
# backend side (backend/internal/api's handleHealth, handleQR), so no
# credentials are needed here.
#
# Uses Twisted's getPage, the same non-blocking HTTP mechanism the rest of
# Enigma2 uses (e.g. Screens.Ipkg, SoftwareManager) — a slow or unreachable
# backend must never freeze the GUI thread.
from twisted.web.client import getPage

try:
    from urllib import quote
except ImportError:  # Python 3
    from urllib.parse import quote

from .portcfg import readPort


def backendURL(path):
    return "http://127.0.0.1:%d%s" % (readPort(), path)


def fetchHealth(onSuccess, onError):
    getPage(backendURL("/api/v1/health")).addCallback(onSuccess).addErrback(onError)


def fetchQR(onSuccess, onError, text=None):
    """The QR picture of `text` (the address the screen names under it) or, without, of the box's own address."""
    path = "/api/v1/qr.png"
    if text:
        if not isinstance(text, bytes):
            text = text.encode("utf-8")
        path += "?text=" + quote(text, safe="")
    getPage(backendURL(path)).addCallback(onSuccess).addErrback(onError)

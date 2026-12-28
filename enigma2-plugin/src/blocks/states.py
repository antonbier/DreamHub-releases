# -*- coding: utf-8 -*-
# The states block: what a screen says when it cannot show its content: the
# source is offline, nothing is there yet, the plugin or DreamHub is too old,
# memory is low. A state is data (codes); words come from texts.py.
from __future__ import print_function

from ._imp import memguard, texts

WIDGETS = ("state_title", "state_text", "logo", "pill_ring", "pill_on", "pill_dark") + tuple("pill%d" % k for k in range(8))

OFFLINE = "offline"
EMPTY = "empty"
UPDATE_PLUGIN = "updatePlugin"
UPDATE_BACKEND = "updateBackend"
LOW_MEMORY = "lowMemory"
NO_PICTURES = "noPictures"
SIGN_IN = "signIn"
PROFILE_UNSET = "profileUnset"
PIN_LOCKED = "pinLocked"
NO_ACCESS = "noAccess"
ERROR = "error"
BOX_OFFLINE = "boxOffline"
SOURCE_OFF = "sourceOff"
NO_MATCH = "noMatch"
PHOTO_SETUP = "photoSetup"
PHOTO_KEY = "photoKey"
PHOTO_OFFLINE = "photoOffline"
LOADING = "loading"
REQUEST_OFF = "requestOff"

# kind -> (title code, text code)
KINDS = {
    OFFLINE: ("tv.state.offline", "tv.state.offlineHint"),
    EMPTY: ("tv.state.empty", None),
    LOADING: ("tv.state.loading", None),
    UPDATE_PLUGIN: ("tv.state.updatePlugin", "tv.state.updatePluginHint"),
    UPDATE_BACKEND: ("tv.state.updateBackend", None),
    LOW_MEMORY: ("tv.state.lowMemory", None),
    NO_PICTURES: ("tv.state.noPictures", None),
    SIGN_IN: ("tv.state.signIn", None),
    PROFILE_UNSET: ("tv.state.profileUnset", None),
    PIN_LOCKED: ("tv.state.pinLocked", None),
    NO_ACCESS: ("tv.state.noAccess", None),
    NO_MATCH: ("tv.state.noMatch", "tv.state.noMatchHint"),
    PHOTO_SETUP: ("tv.state.photoSetup", "tv.state.photoSetupHint"),
    PHOTO_KEY: ("tv.state.photoKey", "tv.state.photoKeyHint"),
    PHOTO_OFFLINE: ("tv.state.photoOffline", "tv.state.photoOfflineHint"),
    ERROR: ("tv.state.error", "tv.state.errorHint"),
    BOX_OFFLINE: ("tv.state.boxOffline", "tv.state.boxOfflineHint"),
    SOURCE_OFF: ("tv.state.sourceOff", "tv.state.sourceOffHint"),
    REQUEST_OFF: ("tv.state.requestOff", "tv.state.requestOffHint"),
}

# What a failed fetch (net.Result.code) says; offline, timeout and unreadable answers say offline, any other code an error.
_BY_CODE = {
    "offline": OFFLINE,
    "timeout": OFFLINE,
    "bad_answer": OFFLINE,
    "session": SIGN_IN,
    "tv_profile_unset": PROFILE_UNSET,
    "tv_profile_missing": PROFILE_UNSET,
    "pin_locked": PIN_LOCKED,
    "tv_handshake_missing": UPDATE_PLUGIN,
    "tv_handshake_invalid": UPDATE_PLUGIN,
    "forbidden": NO_ACCESS,
}


class State(object):
    def __init__(self, kind, retry=True):
        self.kind = kind
        self.retry = retry  # the green or OK key tries again

    query = None  # a search that found nothing: the state names it (F-112)

    def title(self, translate=None):
        if self.query:
            return (translate or (lambda s: s))("Nothing found for \"%s\"") % self.query
        return texts.text(KINDS[self.kind][0], translate)

    def text(self, translate=None):
        if self.query:
            return (translate or (lambda s: s))("Press BLUE to change the search, or EXIT to go back")
        code = KINDS[self.kind][1]
        return texts.text(code, translate) if code else ""

    def __eq__(self, other):
        return isinstance(other, State) and (self.kind, self.retry) == (other.kind, other.retry)

    def __ne__(self, other):
        return not self == other

    def __repr__(self):
        return "State(%s)" % self.kind


def for_result(result):
    """A failed net.Result as a state; None for a good one."""
    if result.ok:
        return None
    code = result.code or "offline"
    if code in _BY_CODE:
        return State(_BY_CODE[code])
    if code.startswith("http_403"):
        return State(NO_ACCESS, retry=False)
    return State(ERROR)


def for_pages(answer):
    """The state a `tv/pages` answer asks for, or None: `update` with `older`
    saying who is older."""
    if not answer.get("update"):
        return None
    if answer.get("older") == "backend":
        return State(UPDATE_BACKEND, retry=False)
    return State(UPDATE_PLUGIN, retry=False)


def box_offline():
    """The Dreambox did not answer the backend (the backend itself did): not an error."""
    return State(BOX_OFFLINE)


def for_sources(sources):
    """*Source switched off*: a media server is offline while the backend answers. `sources` are
    the entries of `tv/status`; None when every source is on (or there are none)."""
    if any(s.get("online") is False for s in sources or []):
        return State(SOURCE_OFF)
    return None


def empty():
    return State(EMPTY, retry=False)


def for_photo_code(code):
    """Why the photo server gave no albums: not set up, refused the key, or not answering (only that one retries)."""
    if code == "unconfigured":
        return State(PHOTO_SETUP, retry=False)
    if code == "key":
        return State(PHOTO_KEY, retry=False)
    return State(PHOTO_OFFLINE)


def no_match():
    """A filter or sort that leaves no title: not an empty library; the filter keys stay."""
    return State(NO_MATCH, retry=False)


def no_hits(query):
    """A title search that found nothing: the same state as a filter without hits, but it names the text searched for."""
    st = State(NO_MATCH, retry=False)
    st.query = query
    return st


def for_decision(decision):
    """The memory states: the plain message below the reserve (nothing is
    loaded), a one-line note when pictures are off to save memory, else None."""
    if decision is None:
        return None
    if decision.mode == memguard.MESSAGE:
        return State(LOW_MEMORY)
    return None


def note_for_decision(decision):
    """The status line (not a full state) when pictures are off."""
    if decision is not None and decision.mode == memguard.TEXT:
        return State(NO_PICTURES, retry=False)
    return None

# -*- coding: utf-8 -*-
# A stand-in for the box's DreamHub backend, as twisted's getPage would see it:
# the routes the TV pages use (docs/TV_CONTRACT.md), the library rows in pages
# of 20 cards with cursors, plain bytes for pictures. No network; answers
# at once, or when flush() is called with hold=True.
from __future__ import unicode_literals
import json
from compat import parse_qs
import re
import sys

PAGE = 20


class Failed(Exception):
    def __init__(self, status, code=None):
        Exception.__init__(self, "http")
        self.status = status
        self.response = json.dumps({"error": {"code": code or "x", "message": "m"}}).encode("utf-8") if code else b""


class Offline(Exception):
    pass


class Done(object):
    """The deferred: addCallbacks gets one of the two at once or later."""

    def __init__(self, box, run):
        self.box = box
        self.run = run
        self.cbs = None
        self.box.queue.append(self)

    def addCallbacks(self, ok, bad):
        self.cbs = (ok, bad)
        if not self.box.hold:
            self.box.flush()
        return self

    def fire(self):
        try:
            body = self.run()
        except Exception as e:
            self.cbs[1](e)
        else:
            self.cbs[0](body)


def cards(row, start, n, total):
    out = []
    for i in range(start, min(start + n, total)):
        out.append({
            "k": "%s:%d" % (row, i), "t": u"Titel äö %d" % i, "y": 1990 + i % 30, "i": "img-%s-%d" % (row, i),
            "w": i % 3, "p": 40 if i % 3 == 1 else 0, "s": ["P", "PJ", "B", "J"][i % 4], "extra": "ignored",
        })
    return out


RECORDINGS = [
    {"k": "box-main:r1#/m/a.ts", "t": "Tatort", "ts": 1790000000 - 86400, "w": 1, "p": 40, "sz": 1200000000, "g": "Tatort"},
    {"k": "box-main:r2#/m/b.ts", "t": "Folge zwei", "ts": 1790000000 - 2 * 86400, "w": 0, "e": "S1E2", "sz": 800000000, "g": "Eine Serie", "i": "/api/v1/library/image?rc=%2Fm%2Fb.ts&w=240&fit=cover"},
    {"k": "box-main:~#/m/x.ts", "t": "Eine Sendung", "ts": 1790000000 - 3 * 86400, "w": 2, "u": True},
    {"k": "box-main:r2#/m/c.ts", "t": "Folge eins", "ts": 1790000000 - 4 * 86400, "w": 2, "e": "S1E1", "sz": 1000000000, "g": "Eine Serie"}]

# 2026-11-23 12:00 UTC is "now" of the box; events are in UTC seconds.
EXT = {"v": 1, "id": "family-cal", "block": "month", "title": "Calendar", "titles": {"en": "Calendar", "de": u"Kalender"}, "ok": True,
       "age": 3, "now": 1795435200, "events": [
           {"start": 1795546800, "end": 1795550400, "allDay": False, "title": u"Fu\u00dfball \u00e4\u00f6"},      # 24.11. 19:00
           {"start": 1795564800, "end": 1795737600, "allDay": True, "title": u"Trip"},                          # 25.11. and 26.11. (whole days)
           {"start": 1795600800, "end": 1795604400, "allDay": False, "title": u"Dentist"}]}                     # 25.11. 10:00


SWITCH = {"v": 1, "id": "desk-plug", "block": "switch", "title": "Desk plug", "titles": {"en": "Desk plug", "de": "Schreibtisch"}, "ok": True, "age": 1, "now": 1795435200,
          "switches": [{"action": "toggle", "label": "Desk plug", "kind": "switch", "on": False,
                        "measures": [{"label": "Power", "value": "212.5 W"}, {"label": "Today", "value": "1.4 kWh"}]}]}


def photo_items(n, first=0):
    return [{"id": "cccccccc-%04d" % i, "title": (u"Strand \u00e4\u00f6" if i == 0 else ""), "taken": 1719828000 + i, "url": "/api/v1/tv/photos/asset/cccccccc-%04d?size=preview" % i} for i in range(first, first + n)]


def timeline_items(n, first=0):
    """Newest first, three pictures a day (a day is 86400 s; noon UTC of 2024-07-10 and back)."""
    out = []
    for i in range(first, first + n):
        out.append({"id": "dddddddd-%04d" % i, "title": "", "taken": 1720612800 - (i // 3) * 86400 - (i % 3) * 60, "url": "/api/v1/tv/photos/asset/dddddddd-%04d?size=preview" % i})
    return out


PHOTOS = {"v": 1, "ok": True, "age": 0, "interval": 5, "items": [
    {"id": "aaaaaaaa-0001", "name": u"Urlaub \u00e4", "count": 120, "cover": "/api/v1/tv/photos/asset/cccccccc-0000?size=thumbnail", "start": 1719828000, "end": 1720951200},
    {"id": "aaaaaaaa-0002", "name": "Garten", "count": 3, "start": 0, "end": 0}]}


class Box(object):
    TOTAL = {"films": 60, "series": 20, "continue": 5}

    def __init__(self, hold=False, pin=False, pages=None):
        self.hold = hold
        self.queue = []
        self.calls = []  # (method, path, query, body)
        self.offline = False
        self.pin = pin
        self.pages_answer = pages
        self.seen = set()
        self.searches = []  # the texts of the title search asked
        self.row_queries = []  # the query strings of the rows asked
        self.box_empty = set()  # kinds of the other boxes' pages that answer with no items
        self.box_queries = []  # (what, query) of the other boxes' pages asked
        self.notes_seen = set()
        self.settings_answer = None
        self.home_answer = None
        self.tonight_answer = None
        self.ext_answer = None
        self.plug_on = False  # the desk plug of the apps; `plans/plan-plug/apply` flips it
        self.action_fail = False
        self.hook_answer = None
        self.photos_answer = None
        self.timeline_answer = None
        self.timeline_total = 250  # pictures of the timeline, 3 per day (100 a page)
        self.album_total = 120  # pictures of the album aaaaaaaa-0001
        self.picture_bytes = b"JPEG-DATA"
        self.picture_fail = set()
        self.albums_total = 45  # albums of the music page (40 a page)
        self.rows_off = []  # source letters the rows name as not answering
        self.music_off = []  # source letters the albums answer names as silent
        self.album_off = False
        self.play_fail = set()  # track keys the play route refuses
        self.sofa_values = None  # the values PATCH tv/settings keeps (a copy of SETTINGS' on first use)
        self.inbox_notes = []
        self.status_answer = None
        self.box_wake = False  # the box that is off holds a Wake-on-LAN address
        self.woken = []  # the boxes the TV asked to switch on
        self.next_episode = {"k": "series:1:s1e3", "n": "S1E3", "t": u"Folge äö 3"}

    onboarding_answer = None  # None: an old backend (404); else the answer of GET /tv/onboarding
    plan_answer = None  # the answer of POST /tv/onboarding/plan (None: a plan that changes the large text and the layout)
    plan_error = None  # (status, code): the plan route refuses
    pair_waiting = ()  # the requests GET /tv/pair/waiting lists
    pair_error = None
    pair_poll_error = None  # (status, code): GET /tv/pair/waiting fails
    pair_open = True  # whether the code of the shown attempt is still good

    def onboarding_route(self, method, path, query, body, j):
        if self.onboarding_answer is None:
            raise Failed(404, "not_found")
        if path == "/api/v1/tv/onboarding":
            return j(dict(self.onboarding_answer, due=self.onboarding_answer["due"] or "reopen=1" in query))
        if path == "/api/v1/tv/onboarding/dismiss":
            return j({"v": 1, "mode": body["mode"]})
        if path == "/api/v1/tv/onboarding/plan":
            if self.plan_error:
                raise Failed(*self.plan_error)
            return j(self.plan_answer or {"v": 1, "plan": {"id": "plan-setup", "changes": [
                {"type": "tv.setting", "after": {"key": "tv.largeText", "value": True}},
                {"type": "tv.setting", "after": {"key": "tv.home.tiles", "value": "a,b"}},
                {"type": "tv.setting", "after": {"key": "tv.mediathek.hidden", "value": "films"}},
                {"type": "tv.setting", "after": {"key": "tv.onboarded", "value": True}}]}})
        if path == "/api/v1/tv/pair":
            if self.pair_error:
                raise Failed(*self.pair_error)
            self.pair_made = getattr(self, "pair_made", 0) + 1
            return j({"v": 1, "code": "ABCD-EFGH", "attempt": "att%d" % self.pair_made, "base": "", "expiresIn": 300})
        if path == "/api/v1/tv/pair/cancel":
            return j({"v": 1})
        if path == "/api/v1/tv/pair/waiting":
            if self.pair_poll_error:
                raise Failed(*self.pair_poll_error)
            return j({"v": 1, "requests": list(self.pair_waiting), "open": self.pair_open})
        if path.endswith("/confirm") or path.endswith("/deny"):
            if getattr(self, "pair_answer_status", None):
                raise Failed(self.pair_answer_status, "tv_pair_not_found")
            return j({"v": 1, "confirmed": path.endswith("/confirm")})
        raise Failed(404, "not_found")

    def flush(self):
        while self.queue:
            self.queue.pop(0).fire()

    def __call__(self, url, method=b"GET", headers=None, timeout=None, postdata=None):
        assert isinstance(url, bytes), "unicode url"
        for k, v in (headers or {}).items():
            assert isinstance(k, bytes) and isinstance(v, bytes), (k, v)
        m = url.decode("ascii").split("?", 1)
        path, query = str(m[0].replace("http://127.0.0.1:8765", "")), str(m[1] if len(m) > 1 else "")  # native str (the URL is ASCII)
        body = json.loads(postdata.decode("utf-8")) if postdata else None
        self.calls.append((method.decode(), path, query, body, dict(headers or {})))
        return Done(self, lambda: self.answer(method.decode(), path, query, body, headers or {}))

    def answer(self, method, path, query, body, headers):
        if self.offline:
            raise Offline()
        j = lambda d: json.dumps(d).encode("utf-8")
        if path == "/api/v1/tv/session":
            if self.pin and not (body or {}).get("pin"):
                return j({"v": 1, "pin": True})
            if self.pin and body.get("pin") != "1234":
                raise Failed(403, "pin_wrong")
            return j({"v": 1, "pin": False, "token": "tok-secret", "profile": {"id": 1}, "expiresIn": 100, "pinRememberHours": 2})
        if headers.get(b"X-DreamHub-Profile") != b"tok-secret":
            raise Failed(401, "profile_session_invalid")
        if path == "/api/v1/tv/pages":
            assert headers.get(b"X-DreamHub-TV", b"").startswith(b"v=1; blocks=")
            return j(self.pages_answer or {"v": 1, "update": False, "pages": [
                {"id": "mediathek", "title": "tv.page.mediathek", "icon": "library", "block": "grid",
                 "source": "/api/v1/library/tv/rows/{id}", "tabs": getattr(self, "pages_tabs", None) or (["films", "series", "continue"] + (["discover"] if getattr(self, "discover_tab", False) else [])),
                 "needs": {"v": 1, "blocks": ["grid"]}, "rights": ["watch"]},
                {"id": "settings", "title": "tv.page.settings", "icon": "settings", "block": "settings",
                 "source": "/api/v1/tv/settings", "needs": {"v": 1, "blocks": ["settings"]}, "rights": ["watch"]}]})
        if path == "/api/v1/tv/home":
            return j(self.home_answer or HOME)
        if path.startswith("/api/v1/tv/onboarding") or path.startswith("/api/v1/tv/pair"):
            return self.onboarding_route(method, path, query, body, j)
        if path == "/api/v1/tv/status":
            return j(self.status_answer or STATUS)
        if path == "/api/v1/tv/inbox":
            return j({"v": 1, "notes": [n for n in self.inbox_notes if n["id"] not in self.notes_seen]})
        if path == "/api/v1/tv/inbox/seen":
            self.notes_seen.update(body["ids"])
            return j({"v": 1, "ok": True})
        if path.startswith("/api/v1/tv/ext/"):
            if path == "/api/v1/tv/ext/gone":
                raise Failed(404, "tv_page_unknown")
            if path == "/api/v1/tv/ext/desk-plug":
                return j(dict(SWITCH, switches=[dict(SWITCH["switches"][0], on=self.plug_on)] + SWITCH["switches"][1:]))
            if path == "/api/v1/tv/ext/desk-plug/action":
                if self.action_fail:
                    raise Failed(403, "tv_action_not_allowed")
                if body["action"] != "toggle" or body["value"] not in ("on", "off"):
                    raise Failed(400, "tv_action_value")
                if (body["value"] == "on") == self.plug_on:
                    return j({"v": 1, "noop": True})
                return j({"v": 1, "noop": False, "plan": {"id": "plan-plug", "summary": "Switch the desk plug %s" % body["value"], "changes": []}})
            return j(self.ext_answer or EXT)
        if path == "/api/v1/tv/photos":
            return j(self.photos_answer or PHOTOS)
        if path == "/api/v1/tv/photos/timeline":
            if self.timeline_answer is not None:
                return j(self.timeline_answer)
            after = int(dict(q.split("=", 1) for q in query.split("&") if "=" in q).get("after", "0") or 0)
            n = min(100, self.timeline_total - after)
            out = {"v": 1, "ok": True, "scope": "albums", "interval": 5, "items": timeline_items(n, after)}
            if after + n < self.timeline_total:
                out["next"] = str(after + n)
            return j(out)
        if path.startswith("/api/v1/tv/photo-cover/"):
            if path.rsplit("/", 1)[1] in self.picture_fail:
                raise Failed(404, "tv_photo_unknown")
            return b"COVER-JPEG"
        if path.startswith("/api/v1/tv/photos/asset/"):
            if path.rsplit("/", 1)[1] in self.picture_fail:
                raise Failed(502, "tv_photo_offline")
            return self.picture_bytes
        if path.startswith("/api/v1/tv/photos/"):
            if path.endswith("gone"):
                raise Failed(404, "tv_photo_unknown")
            after = int(dict(q.split("=", 1) for q in query.split("&") if "=" in q).get("after", "0"))
            n = min(50, self.album_total - after)
            out = {"v": 1, "ok": True, "id": path.rsplit("/", 1)[1], "name": u"Urlaub \u00e4", "count": self.album_total, "interval": 5, "items": photo_items(n, after)}
            if after + n < self.album_total:
                out["next"] = str(after + n)
            return j(out)
        if path == "/api/v1/tv/hook":
            q = dict(x.split("=", 1) for x in query.split("&") if "=" in x)
            if "ref" not in q:
                raise Failed(400, "tv_hook_ref")
            return j(self.hook_answer or {"v": 1, "kind": "broadcast", "title": u"Tatort \u00e4", "seen": True, "recorded": 2, "planned": True, "library": False,
                                          "repeats": [{"ref": "r", "service": "ORF", "start": 1790001300, "end": 1790004900}], "codes": ["seen", "recorded", "planned", "repeat"], "box": True})
        if path == "/api/v1/tv/boxes":
            return j({"v": 1, "items": [
                {"id": "solo2", "name": u"Wohnzimmer \u00e4", "online": True, "hint": "free", "tuners": 2, "busy": 1, "rec": ["Das Erste HD"]},
                dict({"id": "old", "name": "Cellar", "online": False, "hint": "unknown", "tuners": 0, "busy": 0, "rec": []}, **({"wake": True} if self.box_wake else {}))]})
        if method == "POST" and path.endswith("/wake"):
            assert headers.get(b"X-DreamHub-Request") == b"1", "a mutating call needs the CSRF header"
            self.woken.append(path.split("/")[-2])
            return j({"v": 1, "sent": True})
        if path.startswith("/api/v1/tv/boxes/"):
            _, _, _, _, _, bid, kind = path.split("/")
            if bid == "gone":
                raise Failed(404, "tv_box_unknown")
            self.box_queries.append((kind, query))
            if kind in self.box_empty:
                return j({"v": 1, "box": True, "items": []})
            if kind == "bouquets":
                return j({"v": 1, "box": True, "items": [{"ref": "b1", "name": "Favoriten"}, {"ref": "b2", "name": "Alle"}]})
            if kind == "epg":
                qs = dict(q.split("=", 1) for q in query.split("&") if "=" in q)
                day = int(qs.get("day", "0"))
                base = 1790000000 + day * 86400
                return j({"v": 1, "box": True, "items": [{"id": i, "title": u"Sendung %d \u00e4" % i, "start": base + i * 3600, "end": base + (i + 1) * 3600, "desc": u"Text %d" % i} for i in range(6)]})
            if kind == "timers":
                return j({"v": 1, "box": True, "items": [{"title": u"Tatort \u00e4", "service": "ORF1", "start": 1790001300, "end": 1790004900, "desc": "Krimi"}, {"title": "Quiz", "service": "ZDF", "start": 1790090000, "end": 1790093600, "off": True}]})
            after = int(dict(q.split("=", 1) for q in query.split("&") if "=" in q).get("after", "0"))
            total = 30
            n = min(20, total - after)
            if kind == "live":
                items = [{"ref": "1:0:1:%d" % i, "name": u"Kanal %d \u00e4" % i, "url": "http://h:8001/1:0:1:%d" % i, "on": "live" if i == 1 else ""} for i in range(after, after + n)]
            else:
                items = [{"ref": "r%d" % i, "title": u"Film %d" % i, "service": "ORF", "start": 1790001300, "length": 5400, "size": 1, "url": "http://h/file?file=%d" % i, "p": "/abc%d.jpg" % i if i == 0 else ""} for i in range(after, after + n)]
            out = {"v": 1, "box": True, "items": items}
            if after + n < total:
                out["next"] = str(after + n)
            return j(out)
        if path == "/api/v1/tv/tonight":
            return j(self.tonight_answer or TONIGHT)
        if path == "/api/v1/timers/plan" and method == "POST":
            assert headers.get(b"X-DreamHub-Request") == b"1", "a mutating call needs the CSRF header"
            if getattr(self, "timer_plan_error", None):
                raise Failed(self.timer_plan_error, "forbidden")
            return j({"plan": {"id": "plan-timer", "action": "timer.create", "warnings": list(getattr(self, "timer_warnings", [])),
                               "changes": [{"type": "timer.create", "after": {"serviceReference": body["serviceReference"], "serviceName": body.get("serviceName") or "", "name": body["name"],
                                                                           "begin": body["begin"], "end": body["end"], "marginBefore": 5, "marginAfter": 10,
                                                                           "recordBegin": body["begin"] - 300, "recordEnd": body["end"] + 600}}]}})
        if path == "/api/v1/tv/settings" and method == "PATCH":
            assert headers.get(b"X-DreamHub-Request") == b"1", "a mutating call needs the CSRF header"
            base = self.settings_answer or SETTINGS
            if self.sofa_values is None:
                self.sofa_values = dict(base["values"])
            ok = ("tv.nextEpisode", "tv.nextEpisodeWait", "tv.forYouAI")
            for k in body["values"]:
                if k not in ok:
                    raise Failed(403, "tv_setting_not_allowed")
            items = dict((it["key"], it) for sec in base["sections"] for it in sec["items"])
            changes = [{"key": k, "label": items[k]["label"], "from": self.sofa_values.get(k, items[k].get("default")), "to": v}
                       for k, v in body["values"].items() if self.sofa_values.get(k, items[k].get("default")) != v]
            if body.get("confirm"):
                self.sofa_values.update(body["values"])
            return j({"v": 1, "changes": changes, "applied": bool(body.get("confirm"))})
        if path == "/api/v1/tv/settings":
            base = self.settings_answer or SETTINGS
            if self.sofa_values is not None:
                base = dict(base, values=self.sofa_values)
            return j(base)
        if path == "/api/v1/library/tv/years":
            return j({"v": 1, "items": [2026, 2025, 2024, 2021, 2015]})
        if path == "/api/v1/library/tv/genres":
            return j({"v": 1, "items": ["Drama", "Krimi"]})
        if path == "/api/v1/library/tv/search":
            try:
                from urllib.parse import unquote_plus
            except ImportError:
                from urllib import unquote_plus
            q = re.search(r"q=([^&]*)", query)
            text = unquote_plus(q.group(1)) if q else ""
            if not isinstance(text, type(u"")):
                text = text.decode("utf-8")
            self.searches.append(text)
            hits = [c for c in cards("films", 0, 60, 60) if text and text.lower() in c["t"].lower()]
            return j({"v": 1, "items": hits[:12]})
        mrow = re.match(r"^/api/v1/library/tv/rows/(\w+)$", path)
        if mrow:
            row = mrow.group(1)
            total = self.TOTAL[row]
            after = re.search(r"after=(\w+)", query)
            start = int(after.group(1)[1:]) if after else 0
            nxt = "c%d" % (start + PAGE) if start + PAGE < total else None
            d = {"v": 1, "items": cards(row, start, PAGE, total)}
            if nxt:
                d["next"] = nxt
            want_state = re.search(r"state=(\w+)", query)
            want_src = re.search(r"src=(\w+)", query)
            if want_state or want_src:  # filtered by the backend: the whole answer in one page
                items = cards(row, 0, total, total)
                if want_state:
                    w = {"unwatched": 0, "started": 1, "watched": 2}[want_state.group(1)]
                    items = [c for c in items if c["w"] == w]
                if want_src:
                    items = [c for c in items if want_src.group(1) in c["s"]]
                d = {"v": 1, "items": items}
                total = len(items)  # the real backend counts the filtered list
            if not after:
                d["names"], d["off"], d["total"] = {"P": "Plex Main", "J": "Jellyfin", "B": "Dreambox"}, list(self.rows_off), total
            self.row_queries.append(query)
            return j(d)
        if path.startswith("/api/v1/library/tv/title/") and path.split("/")[-1].startswith("series"):
            q = re.search(r"season=(\w+)", query)
            if q and q.group(1) == "all":  # every episode of the series, the state filter and the paging done here
                alleps = []
                for sn_ in (1, 2, 3):
                    for i in range(1, 6):
                        k = "series:1:s%de%d" % (sn_, i)
                        w = 2 if k in self.seen or (sn_ == 1 and i == 1) else (1 if i == 2 else 0)
                        alleps.append({"n": "S%dE%d" % (sn_, i), "t": u"Folge äö %d" % i, "w": w, "p": 30 if w == 1 else 0, "m": 45,
                                       "d": u"Inhalt %d" % i, "k": k, "src": "P"})
                st = re.search(r"state=(\w+)", query)
                if st:
                    want = {"unseen": 0, "started": 1, "watched": 2}[st.group(1)]
                    alleps = [e for e in alleps if e["w"] == want]
                af = re.search(r"after=(\d+)", query)
                start = int(af.group(1)) if af else 0
                page = alleps[start:start + 6]
                out = {"k": "series:1", "t": "Serie", "ep": page}
                if start + 6 < len(alleps):
                    out["next"] = str(start + 6)
                return j(out)
            if q and not q.group(1).isdigit():
                raise Failed(400, "invalid_season")
            sn = int(q.group(1)) if q else 1
            if sn > 3:
                sn = 1
            eps = []
            for i in range(1, 6):
                k = "series:1:s%de%d" % (sn, i)
                w = 2 if k in self.seen or (sn == 1 and i == 1) else (1 if i == 2 else 0)
                eps.append({"n": "S%dE%d" % (sn, i), "t": u"Folge äö %d" % i, "w": w, "p": 30 if w == 1 else 0, "m": 45,
                            "d": u"Inhalt %d" % i, "k": k, "src": "PJ" if i == 3 else "P"})
            return j({"k": "series:1", "t": "Serie", "y": 2010, "d": "About", "g": ["Drama"], "r": 8.1, "i": "img-series-1", "w": 1,
                      "src": [{"s": "P", "name": "Plex Main", "q": "1080", "on": True}],
                      "se": [{"n": n, "k": "series:1:s%d" % n, "w": 2 if n == 1 and False else 0, "c": 5, "v": 1 if n == 1 else 0} for n in (1, 2, 3)], "sn": sn, "ep": eps})
        if path.startswith("/api/v1/library/tv/title/"):
            return j({"k": "films:1", "t": "Titel", "y": 2001, "d": "A summary", "g": ["Drama"], "r": 7.9, "m": 123, "i": "img-films-1", "w": 0,
                      "src": [{"s": "P", "name": "Plex Main", "q": "1080", "z": 4.2e9, "on": True}]})
        if path == "/api/v1/library/tv/watchlist":
            return j({"v": 1, "wl": bool((body or {}).get("on"))})
        if path == "/api/v1/library/tv/seen":
            return j({"v": 1, "n": len((body or {}).get("keys") or [])})
        if path == "/api/v1/library/tv/discover/genres":
            kind = parse_qs(query).get("kind", [""])[0]
            return j({"v": 1, "configured": True, "items": [{"id": 28, "name": "Action"}, {"id": 35, "name": "Comedy"}] if kind == "film" else [{"id": 10759, "name": "Action & Adventure"}]})
        if path == "/api/v1/library/tv/discover":
            q = parse_qs(query)
            row = q.get("row", ["trending"])[0]
            if getattr(self, "discover_off", None) == "unconfigured":
                return j({"v": 1, "configured": False, "items": [], "next": ""})
            if getattr(self, "discover_off", None) == "down":
                return j({"v": 1, "configured": True, "unreachable": True, "items": [], "next": ""})
            films = [{"k": "film:603", "t": "The Matrix", "y": 1999, "i": "tmdb:/abc.jpg", "ty": "film", "ov": "A hacker learns the truth about his world."},
                     {"k": "film:604", "t": "Asked Film", "y": 2024, "ty": "film", "rs": "pending"}]
            series = [{"k": "series:1399", "t": "Some Series", "y": 2010, "ty": "series", "rs": "partial"}]
            items = {"films": films, "series": series, "upcoming": films[:1], "requests": films[1:]}.get(row, films + series)
            if q.get("genre"):
                items = items[:1]
            return j({"v": 1, "configured": True, "items": items, "next": ""})
        if path == "/api/v1/library/tv/continue/hide":
            return j({"v": 1})
        if path.startswith("/api/v1/library/tv/request/") and path.endswith("/plan"):
            return j({"v": 1, "token": "plan-request", "n": 1, "season": (body or {}).get("season"), "lines": ["Serie", str((body or {}).get("season"))]})
        if path.startswith("/api/v1/library/tv/request/"):
            if getattr(self, "request_off", False):
                return j({"v": 1, "can": False, "se": []})
            return j({"v": 1, "can": True, "se": [{"n": 1, "s": "available"}, {"n": 2, "s": "pending"}, {"n": 3, "s": "none"}]})
        if path == "/api/v1/library/tv/trash/plan":
            keys = (body or {}).get("keys") or []
            names = dict((d["k"], d["t"]) for d in RECORDINGS)
            return j({"v": 1, "token": "plan-trash", "n": len(keys), "box": "ONE", "lines": ["Moved %d recording(s) to the trash" % len(keys)] + [names.get(k, k) for k in keys]})  # the preview names exactly the keys it was asked for
        if path == "/api/v1/library/tv/recordings":
            return j({"v": 1, "box": "ONE", "items": RECORDINGS})
        if path == "/api/v1/library/tv/unmatched":
            return j({"v": 1, "items": [{"k": "box-main:~#/m/x.ts", "t": "Eine Sendung", "w": 0, "s": "B"}]})
        if path == "/api/v1/library/tv/watched/plan":
            if getattr(self, "plan_counts", False):  # the backend that also says how many and where (UX5)
                return j({"lines": ["Marked as watched on Plex Main: Titel (1 episodes)", "Titel"], "token": "plan-token", "n": 1, "server": "Plex Main"})
            return j({"lines": ["1 film"], "token": "plan-token"})
        if path.startswith("/api/v1/plans/") and path.endswith("/apply"):
            if getattr(self, "apply_fail", False):
                raise Failed(500, "plan_apply_failed")
            self.seen.add(path.split("/")[4])
            if path.split("/")[4] == "plan-plug":
                self.plug_on = not self.plug_on
            return j({"ok": True})
        if path == "/api/v1/library/tv/music":
            if getattr(self, "empty_first", False) and "after=" not in (query or ""):
                return j({"v": 1, "items": [], "next": "0|1:0", "off": [], "servers": 1})
            after = int(dict(q.split("=", 1) for q in query.split("&") if "=" in q).get("after", "0|0").replace("%7C", "|").replace("%3A", ":").split("|")[-1].split(":")[-1] or 0) if query else 0
            n = min(40, self.albums_total - after)
            out = {"v": 1, "items": [{"k": "plex-x:al%d" % i, "t": u"Album \u00e4 %d" % i, "a": u"K\u00fcnstler", "y": 1990 + i % 5, "n": 4, "s": "P"} for i in range(after, after + max(n, 0))],
                   "next": ("0|%d" % (after + n)) if after + n < self.albums_total else "", "off": list(self.music_off), "servers": 1}
            return j(out)
        if path.startswith("/api/v1/library/tv/music/"):
            if path.endswith("gone"):
                raise Failed(404, "library_not_found")
            if self.album_off:
                return j({"v": 1, "k": "x", "items": [], "off": True})
            return j({"v": 1, "k": "x", "off": False, "items": [{"k": "plex-x:t%d" % i, "t": u"Lied \u00e4 %d" % i, "a": u"K\u00fcnstler", "n": i, "d": 180} for i in range(1, 5)]})
        if path == "/api/v1/library/tv/play" and (body or {}).get("key") in getattr(self, "play_forbidden", ()):
            raise Failed(403)  # a bare 403: no access, not to be tried again
        if path == "/api/v1/library/tv/play" and (body or {}).get("key") in self.play_fail:
            raise Failed(409, "library_play_unavailable")
        if path == "/api/v1/library/tv/play":
            return j({"v": 1, "t": "ticket-%d" % len(self.calls), "name": "Titel", "duration": 2700000, "start": (body or {}).get("start", 0)})
        if path == "/api/v1/tv/progress":
            if (body or {}).get("state") == "end" and self.next_episode:
                return j({"v": 1, "ok": True, "next": self.next_episode, "wait": 7})
            return j({"v": 1, "ok": True})
        if path == "/api/v1/library/image":
            return b"\xff\xd8 jpeg bytes"
        raise Failed(404, "not_found")


SETTINGS = {"v": 1, "sections": [
    {"id": "signin", "title": "tv.settings.signin", "items": [
        {"key": "tv.profile", "type": "choice", "label": "tv.setting.profile", "default": 0,
         "choices": [{"value": "0", "label": "tv.settings.profileOnly"}, {"value": "3", "label": "Living room"}]},
        {"key": "tv.autoSignIn", "type": "switch", "label": "tv.setting.autoSignIn", "default": True},
        {"key": "tv.pinRemember", "type": "number", "label": "tv.setting.pinRemember", "default": 0, "min": 0, "max": 720, "unit": "hours"}]},
    {"id": "playback", "title": "tv.settings.playback", "items": [
        {"key": "tv.nextEpisode", "type": "switch", "label": "tv.setting.nextEpisode", "default": True},
        {"key": "tv.nextEpisodeWait", "type": "number", "label": "tv.setting.nextEpisodeWait", "default": 10, "min": 3, "max": 60, "unit": "seconds"}]},
    {"id": "assistant", "title": "tv.settings.assistant", "items": [
        {"key": "tv.forYouAI", "type": "switch", "label": "tv.setting.forYouAI", "default": False}]}],
    "values": {"tv.profile": 0, "tv.autoSignIn": True, "tv.pinRemember": 0, "tv.nextEpisode": False, "tv.nextEpisodeWait": 10}}


TONIGHT = {"v": 1, "from": 1790000000, "to": 1790030400, "box": True, "items": [
    {"ref": "1:0:19", "id": 1, "title": u"Tatort \u00e4\u00f6", "service": u"Das Erste \u00e4", "start": 1790001300, "end": 1790006700, "kind": "planned", "planned": True, "series": "Tatort"},
    {"ref": "1:0:20", "id": 2, "title": "Film", "service": "ZDF", "start": 1790003000, "end": 1790008000, "kind": "prime"},
    {"ref": "1:0:21", "id": 3, "title": "Serie", "service": "RTL", "start": 1790004000, "end": 1790009000, "kind": "followed", "series": "Serie"}]}


def meminfo(avail_mb):
    return "MemTotal: 2000000 kB\nMemFree: 1000 kB\nMemAvailable: %d kB\n" % (avail_mb * 1024)


def status(rss_mb=100):
    return "VmRSS:\t%d kB\n" % (rss_mb * 1024)


STATUS = {"v": 1, "box": True, "nextTimer": {"begin": 1790000000, "end": 1790003600, "name": u"Tatort \u00e4\u00f6", "service": "Das Erste", "running": False},
          "disk": {"freeBytes": 263900000000, "totalBytes": 1000000000000}, "sources": [{"s": "P", "name": "Plex", "online": False}, {"s": "J", "name": "Jellyfin", "online": True}]}

HOME = {"v": 1, "rows": [
    {"id": "continue", "items": [{"k": "films:1", "t": u"Fortsetzung \u00e4", "w": 1, "p": 40, "s": "P", "y": 2001}, {"k": "series:1", "t": "Serie", "w": 0, "s": "J"}]},
    {"id": "tonight", "items": [], "link": "tonight", "broadcasts": [
        {"ref": "1:0:19", "id": 1, "title": u"Tatort \u00e4\u00f6", "service": "Das Erste", "start": 1790001300, "end": 1790006700, "kind": "planned", "planned": True, "series": "Tatort"},
        {"ref": "1:0:20", "id": 2, "title": "Film", "service": "ZDF", "start": 1790003000, "end": 1790008000, "kind": "prime"}]},
    {"id": "new", "items": [{"k": "films:2", "t": "Neu", "w": 0, "s": "P"}]},
    {"id": "evening", "items": [{"k": "films:3", "t": "Abend", "w": 0, "s": "P"}], "sentence": {"text": u"Heute passt etwas Ruhiges \u00e4", "title": "x"}}],
    "status": STATUS,
    "parts": ["continue", "tiles", "new"],
    "tiles": [
        {"id": "recording", "kind": "recording", "page": "tonight", "status": {"code": "text"}, "timer": {"begin": 1790000000, "end": 1790003600, "name": u"Tatort \u00e4\u00f6", "running": False}},
        {"id": "evening", "kind": "evening", "page": "tonight", "status": {"code": "text"}, "count": 2},
        {"id": "app-family-cal", "kind": "app", "page": "ext-family-cal", "titles": {"en": "Calendar", "de": "Kalender"}, "status": {"code": "next", "text": u"Fu\u00dfball", "at": 1790001300}},
        {"id": "app-desk-plug", "kind": "app", "page": "ext-desk-plug", "titles": {"en": "Desk plug"}, "status": {"code": "on", "text": "212.5 W"}}]}

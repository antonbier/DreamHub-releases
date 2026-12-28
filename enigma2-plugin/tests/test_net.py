# -*- coding: utf-8 -*-
# net.py: byte strings only, the exact handshake, failures as values (docs/TV_CONTRACT.md).
from __future__ import unicode_literals
import json
import os
import sys
import unittest

sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "src"))
import net  # noqa: E402
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import compat  # noqa: E402


class FakeDeferred(object):
    def __init__(self):
        self.ok = self.bad = None

    def addCallbacks(self, ok, bad):
        self.ok, self.bad = ok, bad
        return self


class FakePage(object):
    """Stands for getPage; keeps every call so the test can look at the types."""

    def __init__(self):
        self.calls = []
        self.d = None

    def __call__(self, url, **kw):
        self.calls.append((url, kw))
        self.d = FakeDeferred()
        return self.d


class HttpError(Exception):
    def __init__(self, status, response=b""):
        Exception.__init__(self, "http")
        self.status = status
        self.response = response


class Failure(object):
    def __init__(self, value):
        self.value = value


def all_bytes(x):
    if isinstance(x, dict):
        return all(all_bytes(k) and all_bytes(v) for k, v in x.items())
    return isinstance(x, bytes)


class Bytes(unittest.TestCase):
    def test_no_unicode_reaches_getpage_with_non_ascii_titles_and_a_cursor(self):
        page = FakePage()
        n = net.Net(get_page=page)
        n.set_token(u"tokén")
        titles = [u"Tatort – München", u"日本語", u"Café & Bar/2", "plain"]
        for t in titles:
            n.get(net.API + b"/library/tv/search", [("q", t)], lambda r: None, handshake=True)
        n.rows(u"films", after=u"ü|cursor=1&x", on_done=lambda r: None)
        n.rows(u"séries/../x", on_done=lambda r: None)
        n.poster_url(u"kéy", 240)
        self.assertEqual(len(page.calls), 6)
        for url, kw in page.calls:
            self.assertIsInstance(url, bytes)
            self.assertTrue(all_bytes(kw["headers"]), kw["headers"])
            url.decode("ascii")  # percent-escaped: pure ASCII on the wire
        self.assertIn(b"q=Tatort%20%E2%80%93%20M%C3%BCnchen", page.calls[0][0])
        self.assertIn(b"after=%C3%BC%7Ccursor%3D1%26x", page.calls[4][0])
        self.assertNotIn(b"../", page.calls[5][0])

    def test_post_body_is_bytes_too(self):
        page = FakePage()
        net.Net(get_page=page).session(lambda r: None, pin=u"12é34")
        url, kw = page.calls[0]
        self.assertIsInstance(url, bytes)
        self.assertIsInstance(kw["postdata"], bytes)
        self.assertEqual(kw["method"], b"POST")
        self.assertEqual(kw["headers"][b"X-DreamHub-Request"], b"1")

    def test_poster_url(self):
        n = net.Net(base=u"http://127.0.0.1:8765/")
        self.assertEqual(n.poster_url("abc", 120), b"http://127.0.0.1:8765/api/v1/library/image?k=abc&w=120&fit=cover")


class Handshake(unittest.TestCase):
    def test_header_is_exact(self):
        self.assertEqual(net.HANDSHAKE, b"v=1; blocks=tiles,grid,listdetail,detail,filterbar,dialog,settings,states,month,slideshow,player,switch,list,values,folders,shortcuts")

    def test_pages_send_it_with_the_token(self):
        page = FakePage()
        n = net.Net(get_page=page)
        n.set_token("T0K")
        n.pages(lambda r: None)
        url, kw = page.calls[0]
        self.assertEqual(url, b"http://127.0.0.1:8765/api/v1/tv/pages")
        self.assertEqual(kw["headers"][b"X-DreamHub-TV"], net.HANDSHAKE)
        self.assertEqual(kw["headers"][b"X-DreamHub-Profile"], b"T0K")

    def test_other_calls_do_not_carry_it_and_the_session_call_no_token(self):
        page = FakePage()
        n = net.Net(get_page=page)
        n.rows("films", on_done=lambda r: None)
        self.assertNotIn(b"X-DreamHub-TV", page.calls[0][1]["headers"])
        self.assertNotIn(b"X-DreamHub-Profile", page.calls[0][1]["headers"])


class Failures(unittest.TestCase):
    def run_one(self, outcome, ok=True):
        page = FakePage()
        got = []
        net.Net(get_page=page).get(b"/api/v1/x", None, got.append)
        (page.d.ok if ok else page.d.bad)(outcome)
        self.assertEqual(len(got), 1)
        return got[0]

    def test_good_answer(self):
        r = self.run_one(json.dumps({"v": 1, "pages": []}).encode("utf-8"))
        self.assertTrue(r.ok)
        self.assertEqual(r.data["v"], 1)

    def test_bad_answers_are_values(self):
        for body in (b"", b"<html>", b"[1,2]", b"\xff\xfe"):
            r = self.run_one(body)
            self.assertFalse(r.ok)
            self.assertEqual(r.code, "bad_answer")

    def test_http_errors_carry_the_contract_code(self):
        body = json.dumps({"error": {"code": "tv_handshake_missing", "message": "x"}}).encode("utf-8")
        r = self.run_one(Failure(HttpError(400, body)), ok=False)
        self.assertEqual((r.ok, r.status, r.code), (False, 400, "tv_handshake_missing"))

    def test_401_means_ask_for_a_new_session(self):
        for body in (b"", json.dumps({"error": {"code": "profile_session_invalid"}}).encode("utf-8")):
            self.assertEqual(self.run_one(Failure(HttpError(401, body)), ok=False).code, "session")

    def test_status_without_a_body(self):
        self.assertEqual(self.run_one(Failure(HttpError(502, b"nope")), ok=False).code, "http_502")

    def test_nothing_answering(self):
        self.assertEqual(self.run_one(Failure(compat.ConnectionRefusedError("x")), ok=False).code, "offline")

        class TimeoutError_(Exception):
            pass
        self.assertEqual(self.run_one(Failure(TimeoutError_()), ok=False).code, "timeout")

    def test_an_exception_while_starting_the_call_becomes_a_value(self):
        def boom(url, **kw):
            raise RuntimeError("no twisted")
        got = []
        net.Net(get_page=boom).get(b"/x", None, got.append)
        self.assertEqual((got[0].ok, got[0].code), (False, "offline"))

    def test_a_broken_screen_callback_does_not_escape(self):
        page = FakePage()

        def bad(r):
            raise ValueError("screen bug")
        net.Net(get_page=page).get(b"/x", None, bad)
        page.d.ok(b'{"v":1}')  # must not raise

    def test_the_callback_runs_once(self):
        page = FakePage()
        got = []
        net.Net(get_page=page).get(b"/x", None, got.append)
        page.d.ok(b'{"v":1}')
        page.d.bad(Failure(HttpError(500)))
        self.assertEqual(len(got), 1)

    def test_the_session_keeps_the_token_but_does_not_print_it(self):
        page = FakePage()
        n = net.Net(get_page=page)
        got = []
        n.session(got.append)
        page.d.ok(b'{"v":1,"pin":false,"token":"SECRET"}')
        self.assertTrue(n.has_token())
        self.assertNotIn("SECRET", repr(got[0]))
        self.assertNotIn("SECRET", repr(n.__dict__.get("base")))

    def test_the_pin_step_keeps_no_token(self):
        page = FakePage()
        n = net.Net(get_page=page)
        n.session(lambda r: None)
        page.d.ok(b'{"v":1,"pin":true}')
        self.assertFalse(n.has_token())


if __name__ == "__main__":
    unittest.main()

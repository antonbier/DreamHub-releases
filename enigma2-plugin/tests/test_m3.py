# -*- coding: utf-8 -*-
# M3 of docs/PLAN_TV_HOME_SHORTCUTS.md: the first-start wizard (pages/onboarding.py): it starts only when the backend says `due` and enigma2's own
# notices are gone, large text changes the view at once, the preset step is only values of D2 / D5 that the summary's plan carries, nothing is written
# before the plan is applied, the pairing step shows the QR code and asks the TV's yes before the phone is signed in, the TV settings reopen it.
from __future__ import unicode_literals
import os
import sys
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, os.path.join(HERE, "..", "src"))
sys.path.insert(0, HERE)
from blocks import dialog, layout  # noqa: E402
from dummy_backend import Box  # noqa: E402
from pages import navigation, onboarding  # noqa: E402
import net  # noqa: E402

ANSWER = {
    "v": 1, "enabled": True, "due": True, "onboarded": False, "current": {"tv.largeText": False, "tv.profile": 0, "preset": ""},
    "steps": [
        {"id": "welcome", "block": "settings", "title": "tv.onboarding.welcome", "items": [{"key": "tv.largeText", "type": "switch"}]},
        {"id": "profile", "block": "settings", "title": "tv.onboarding.profile", "items": [
            {"key": "tv.profile", "type": "choice", "choices": [{"value": "0", "label": "tv.settings.profileOnly"}, {"value": "7", "label": "Anna"}]}]},
        {"id": "preset", "block": "tiles", "title": "tv.onboarding.preset", "presets": [
            {"id": "films", "label": "tv.onboarding.preset.films"}, {"id": "series", "label": "tv.onboarding.preset.series"}]},
        {"id": "summary", "block": "dialog", "title": "tv.onboarding.summary", "actions": ["apply", "back"]},
        {"id": "phone", "block": "dialog", "title": "tv.onboarding.phone", "text": "tv.onboarding.phone.text", "optional": True},
    ],
}


class Env(object):
    def __init__(self, answer=ANSWER, busy=False):
        self.box = Box()
        self.box.onboarding_answer = answer
        self.net = net.Net(get_page=self.box)
        self.net.set_token("tok-secret")
        self.busy = [busy]
        self.changes, self.finished = [], []
        self.w = onboarding.Wizard(self.net, lambda: self.changes.append(1), busy=lambda: self.busy[0], on_finish=self.finished.append)

    def go(self, reopen=False):
        self.w.start(reopen)
        self.box.flush()
        return self

    def dlg(self):
        return self.w.take_dialog()

    def answer(self, d, value=None, ok=True):
        self.w.delivering = d
        self.w.dialog_done((dialog.OK, value) if ok else (dialog.CANCEL, None))
        self.w.delivering = None
        self.box.flush()

    def calls(self, path):
        return [c for c in self.box.calls if c[1] == path]


class Start(unittest.TestCase):
    def tearDown(self):
        layout.LARGE["on"] = False
        navigation.FLAGS["large_text"] = False

    def test_an_old_backend_shows_no_wizard(self):
        self.assertIsNone(Env(None).go().dlg())

    def test_not_due_shows_no_wizard(self):
        self.assertIsNone(Env(dict(ANSWER, due=False)).go().dlg())

    def test_it_waits_for_the_queued_notices_of_enigma2(self):
        e = Env(busy=True).go()
        self.assertIsNone(e.dlg())
        e.w.tick()
        self.assertIsNone(e.dlg())  # still busy: never over them
        e.busy[0] = False
        e.w.tick()
        self.assertEqual(e.dlg().kind, "choice")

    def test_a_reopening_does_not_wait_and_asks_for_it(self):
        e = Env(dict(ANSWER, due=False, onboarded=True), busy=True).go(reopen=True)
        self.assertEqual(e.dlg().kind, "choice")
        self.assertIn("reopen=1", e.calls("/api/v1/tv/onboarding")[0][2])


class Steps(unittest.TestCase):
    def tearDown(self):
        layout.LARGE["on"] = False
        navigation.FLAGS["large_text"] = False

    def test_large_text_changes_the_view_at_once_and_is_not_saved_by_itself(self):
        e = Env().go()
        d = e.dlg()
        self.assertEqual(d.lines[1], onboarding.WELCOME_LARGE_OFF)
        e.answer(d, 1)
        self.assertTrue(layout.LARGE["on"])  # the next dialog is drawn larger
        d2 = e.dlg()
        self.assertEqual((d2.cursor, d2.lines[1]), (1, onboarding.WELCOME_LARGE_ON))
        self.assertEqual(e.calls("/api/v1/tv/onboarding/plan"), [])

    def test_exit_on_the_welcome_page_is_later_and_brings_the_text_back(self):
        e = Env().go()
        d = e.dlg()
        e.answer(d, 1)
        e.answer(e.dlg(), ok=False)
        self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss")[0][3], {"mode": "later"})
        self.assertFalse(layout.LARGE["on"])
        self.assertEqual(e.finished, [False])

    def test_later_and_never_are_two_entries(self):
        for n, mode in ((2, "later"), (3, "never")):
            e = Env().go()
            e.answer(e.dlg(), n)
            self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss")[0][3], {"mode": mode})

    def test_exit_on_a_reopened_wizard_writes_nothing(self):
        e = Env(dict(ANSWER, onboarded=True)).go(reopen=True)
        e.answer(e.dlg(), ok=False)
        self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss"), [])
        self.assertEqual(e.finished, [False])

    def test_a_reopened_wizard_offers_close_not_later(self):
        e = Env(dict(ANSWER, onboarded=True)).go(reopen=True)
        d = e.dlg()
        self.assertEqual(d.lines[2:], [onboarding.WELCOME_CLOSE])
        e.answer(d, 2)
        self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss"), [])

    def test_a_single_profile_is_not_asked(self):
        steps = [dict(s) for s in ANSWER["steps"]]
        steps[1] = dict(steps[1], items=[{"key": "tv.profile", "choices": [{"value": "0", "label": "tv.settings.profileOnly"}]}])
        e = Env(dict(ANSWER, steps=steps)).go()
        e.answer(e.dlg(), 0)
        self.assertEqual(e.dlg().title, "tv.onboarding.preset")

    def test_exit_goes_one_step_back(self):
        e = Env().go()
        e.answer(e.dlg(), 0)
        d = e.dlg()
        self.assertEqual(d.title, "tv.onboarding.profile")
        e.answer(d, ok=False)
        self.assertEqual(e.dlg().title, "tv.onboarding.welcome")

    def test_an_unknown_step_of_a_newer_backend_is_skipped(self):
        steps = list(ANSWER["steps"][:1]) + [{"id": "teleport", "block": "x", "title": "x"}] + list(ANSWER["steps"][3:])
        e = Env(dict(ANSWER, steps=steps)).go()
        e.answer(e.dlg(), 0)
        self.assertEqual(e.w._mode, "summary")


def to_summary(e, preset=0, large=False, profile=1):
    e.answer(e.dlg(), 1) if large else None
    d = e.dlg() if large else None
    if large:
        e.answer(d, 0)
    else:
        e.answer(e.dlg(), 0)
    e.answer(e.dlg(), profile)  # the profile list: 0 the only profile, 1 Anna
    e.answer(e.dlg(), preset)  # the preset list: 0 films, 1 series, 2 keep
    return e.dlg()


class Summary(unittest.TestCase):
    def tearDown(self):
        layout.LARGE["on"] = False
        navigation.FLAGS["large_text"] = False

    def test_the_plan_body_carries_only_what_was_chosen(self):
        e = Env().go()
        d = to_summary(e, preset=1)
        body = e.calls("/api/v1/tv/onboarding/plan")[0][3]
        self.assertEqual(body, {"profile": 7, "preset": "series"})
        self.assertEqual(d.kind, "plan")
        self.assertEqual(d.focus, "red")  # a stray OK goes back, it saves nothing

    def test_nothing_is_written_before_the_plan_is_applied(self):
        e = Env().go()
        to_summary(e)
        self.assertEqual(e.calls("/api/v1/plans/plan-setup/apply"), [])
        self.assertEqual([c for c in e.box.calls if c[0] == "PATCH"], [])

    def test_back_returns_to_the_preset_without_applying(self):
        e = Env().go()
        d = to_summary(e)
        e.answer(d, ok=False)
        self.assertEqual(e.dlg().title, "tv.onboarding.preset")
        self.assertEqual(e.calls("/api/v1/plans/plan-setup/apply"), [])

    def test_save_applies_the_plan_once_and_the_screen_is_told(self):
        e = Env().go()
        d = to_summary(e, large=True)
        e.answer(d, None)
        self.assertEqual(len(e.calls("/api/v1/plans/plan-setup/apply")), 1)
        self.assertEqual(e.dlg().title, "tv.onboarding.phone")  # P2: the phone is asked after the summary is saved
        self.assertEqual(e.finished, [])
        e.answer(e.dlg() or e.w._dlg, ok=False)
        self.assertEqual(e.finished, [True])
        self.assertTrue(navigation.FLAGS["large_text"])  # saved: the view stays large
        self.assertTrue(layout.LARGE["on"])

    def test_the_summary_lines_name_the_layout_by_its_preset(self):
        e = Env().go()
        d = to_summary(e, preset=1)
        texts = [l.text(lambda s: s) if hasattr(l, "text") else l for l in d.lines]
        self.assertIn("Start page: Series first", texts)
        self.assertTrue(any(t.startswith("Start page:") for t in texts))
        self.assertFalse(any("tv.onboarded" in t for t in texts))

    def test_nothing_to_change_is_said_and_the_phone_is_still_offered(self):
        e = Env()
        e.box.plan_answer = {"v": 1, "plan": None, "changes": []}
        e.go()
        d = to_summary(e, preset=2)
        self.assertEqual(d.lines, [onboarding.NOTHING])
        e.answer(d, None)
        self.assertEqual(e.finished, [])  # a reopened wizard that changes nothing can still pair a phone (the profile is saved already)
        phone = e.dlg()
        self.assertEqual(phone.title, "tv.onboarding.phone")
        e.answer(phone, ok=False)
        self.assertEqual(e.finished, [False])
        self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss"), [])

    def test_nothing_to_change_and_no_phone_step_ends(self):
        e = Env(dict(ANSWER, steps=ANSWER["steps"][:4]))
        e.box.plan_answer = {"v": 1, "plan": None, "changes": []}
        e.go()
        d = to_summary(e, preset=2)
        e.answer(d, None)
        self.assertEqual(e.finished, [False])

    def test_a_failed_apply_says_so_and_ends(self):
        e = Env().go()
        d = to_summary(e)
        e.box.apply_fail = True
        e.answer(d, None)
        self.assertEqual(e.dlg().lines, [onboarding.FAILED])
        self.assertFalse(layout.LARGE["on"])

    def test_another_profile_with_a_pin_asks_for_it(self):
        e = Env().go()
        e.box.plan_error = (403, "pin_required")
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 1)
        e.answer(e.dlg(), 2)
        pin = e.dlg()
        self.assertEqual(pin.kind, "pin")
        e.box.plan_error = None
        e.answer(pin, "1234")
        self.assertEqual(e.calls("/api/v1/tv/onboarding/plan")[-1][3]["pin"], "1234")
        self.assertEqual(e.dlg().kind, "plan")

    def test_a_locked_profile_goes_back_to_the_choice(self):
        e = Env().go()
        e.box.plan_error = (429, "pin_locked")
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 1)
        e.answer(e.dlg(), 2)
        msg = e.dlg()
        self.assertEqual(msg.lines, [onboarding.PIN_LOCKED])
        e.box.plan_error = None
        e.answer(msg, None)
        self.assertEqual(e.dlg().title, "tv.onboarding.preset")
        self.assertIsNone(e.w.profile)


class Pairing(unittest.TestCase):
    def phone_step(self):
        """The wizard up to the phone question: the summary is applied first (P2)."""
        e = Env().go()
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 2)
        e.answer(e.dlg(), None)  # the summary: save
        return e, e.dlg()

    def test_the_phone_step_is_a_question_that_starts_on_skip(self):
        e, d = self.phone_step()
        self.assertEqual((d.kind, d.focus), ("plan", "red"))
        self.assertEqual(d.buttons(), [("green", onboarding.PHONE_SHOW), ("red", onboarding.PHONE_SKIP)])

    def test_skip_asks_for_no_code(self):
        e, d = self.phone_step()
        e.answer(d, ok=False)
        self.assertEqual(e.calls("/api/v1/tv/pair"), [])
        self.assertEqual(e.finished, [True])

    def test_the_code_dialog_shows_the_qr_for_the_pairing_path_and_the_code(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        self.assertEqual(q.kind, "qr")
        self.assertEqual(q.pair_path, ("att1", ""))  # the picture is asked for with the attempt, not the code
        self.assertIn("ABCD-EFGH", q.lines)
        q.phone_state("nopicture")
        self.assertIn("ABCD-EFGH", q.lines)  # the code stays when the picture does not come
        self.assertNotIn("ABCDEFGH", repr(e.box.calls[-1]))  # nothing asked of the backend carries the code in a query
        self.assertNotIn("ABCDEFGH", repr(e.box.calls))

    def test_a_phone_that_sent_the_right_code_is_asked_before_it_is_signed_in(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.w._poll(q)
        e.box.flush()
        self.assertIsNone(q.result)  # nobody yet
        e.box.pair_waiting = [{"id": "r1", "name": "Anna's phone", "at": 1}]
        woke = []
        q.wake = lambda: woke.append(1)
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(q.result[0], dialog.OK)
        self.assertEqual(woke, [1])
        self.assertEqual(e.calls("/api/v1/tv/pair/r1/confirm"), [])  # asking is not confirming
        e.answer(q, q.result[1])
        ask = e.dlg()
        self.assertEqual((ask.kind, ask.focus), ("plan", "red"))  # a stray OK denies
        self.assertEqual(ask.lines[0].text(lambda s: s), "Anna's phone wants to connect to this TV.")
        e.answer(ask, None)
        self.assertEqual(len(e.calls("/api/v1/tv/pair/r1/confirm")), 1)
        self.assertEqual(e.calls("/api/v1/tv/pair/r1/confirm")[0][3], {"attempt": "att1"})  # bound to this dialog's attempt
        self.assertEqual(e.dlg().lines, [onboarding.PAIR_DONE])

    def test_no_denies(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.answer(q, {"id": "r2", "name": ""})
        ask = e.dlg()
        e.answer(ask, ok=False)
        self.assertEqual(len(e.calls("/api/v1/tv/pair/r2/deny")), 1)
        self.assertEqual(e.calls("/api/v1/tv/pair/r2/confirm"), [])
        self.assertEqual(e.finished, [True])

    def test_exit_on_the_code_ends_the_wizard_and_writes_no_dismissal(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.answer(e.dlg(), ok=False)
        self.assertEqual(e.finished, [True])
        self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss"), [])  # already saved: not a "later"

    def test_a_refused_code_says_so_and_goes_on(self):
        e, d = self.phone_step()
        e.box.pair_error = (429, "tv_pair_rate_limited")
        e.answer(d, None)
        self.assertEqual(e.dlg().lines, [onboarding.PAIR_FAILED])

    def test_the_poll_is_one_request_at_a_time_and_stops_with_the_dialog(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.box.hold = True  # the answer is on its way
        e.w._poll(q)
        e.w._poll(q)
        self.assertEqual(len(e.calls("/api/v1/tv/pair/waiting")), 1)
        e.box.hold = False
        e.box.flush()
        e.answer(q, ok=False)
        n = len(e.calls("/api/v1/tv/pair/waiting"))
        e.w._poll(q)
        self.assertEqual(len(e.calls("/api/v1/tv/pair/waiting")), n)

    # R1 (M-04, M-12)
    def test_the_poll_asks_for_its_own_attempt(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.w._poll(e.dlg())
        e.box.flush()
        self.assertIn("att1", e.calls("/api/v1/tv/pair/waiting")[0][2])

    # G1 (rc3 box walk): OK on a live code without a waiting phone opened the allow dialog for a phone that does not exist.
    def test_ok_on_a_live_code_without_a_phone_does_nothing(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        for key in ("ok", "green"):
            self.assertIsNone(q.key(key))
            self.assertIsNone(q.result)
        self.assertEqual(q.green, "")  # the footer does not offer it
        self.assertEqual(q.buttons(), [])
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel"), [])
        q.key("back")
        self.assertEqual(q.result[0], dialog.CANCEL)  # EXIT still leaves

    def test_the_footer_offers_ok_again_when_the_code_ran_out(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        q.phone_state("expired")
        self.assertEqual(q.green, "OK")
        q.phone_state("ready")
        self.assertEqual(q.green, "")

    def test_a_result_without_a_request_id_is_no_phone(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.answer(e.dlg(), None)  # an (OK, None) that got through: no allow dialog, the attempt is cancelled
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel")[0][3], {"attempt": "att1"})
        self.assertEqual(e.calls("/api/v1/tv/pair/None/deny"), [])
        self.assertEqual(e.calls("/api/v1/tv/pair/None/confirm"), [])
        nxt = e.dlg()
        self.assertTrue(nxt is None or nxt.title != onboarding.PAIR_ASK)

    def test_a_request_without_an_id_does_not_open_the_allow_dialog(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.answer(e.dlg(), {"name": "Ghost"})
        self.assertEqual(len(e.calls("/api/v1/tv/pair/cancel")), 1)
        nxt = e.dlg()
        self.assertTrue(nxt is None or nxt.title != onboarding.PAIR_ASK)

    def test_an_allow_dialog_without_a_request_asks_nothing_of_the_box(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.w._attempt = "att1"
        ask = dialog.Dialog.plan(onboarding.PAIR_ASK, ["x"])
        ask.request, ask.attempt, ask.step = None, "att1", 0
        e.w._dlg, e.w._mode = ask, "allow"
        e.answer(ask, None)
        self.assertEqual([c for c in e.box.calls if "/deny" in c[1] or "/confirm" in c[1]], [])
        self.assertEqual(len(e.calls("/api/v1/tv/pair/cancel")), 1)

    def test_no_on_the_allow_dialog_cancels_the_attempt(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.answer(e.dlg(), {"id": "r2", "name": ""})
        e.answer(e.dlg(), ok=False)
        self.assertEqual(len(e.calls("/api/v1/tv/pair/r2/deny")), 1)
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel")[0][3], {"attempt": "att1"})  # the code does not live on after a no

    def test_a_request_that_vanishes_while_the_allow_dialog_is_open_ends_cleanly(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.answer(e.dlg(), {"id": "r3", "name": "Anna"})
        ask = e.dlg()
        e.box.pair_answer_status = 404
        e.answer(ask, None)  # yes, but the box no longer knows it
        self.assertEqual(e.dlg().lines, [onboarding.PAIR_FAILED])
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel")[0][3], {"attempt": "att1"})

    def test_a_plan_without_an_id_is_not_applied(self):
        e = Env()
        e.box.plan_answer = {"v": 1, "plan": {"changes": [{"type": "tv.setting", "after": {"key": "tv.largeText", "value": True}}]}}
        e.go()
        d = to_summary(e, preset=2)
        e.answer(d, None)
        self.assertEqual([c for c in e.box.calls if c[1].endswith("/apply")], [])
        self.assertEqual(e.dlg().lines, [onboarding.FAILED])

    def test_a_code_that_arrives_after_the_wizard_closed_is_cancelled(self):  # Codex check of G1
        e, d = self.phone_step()
        e.box.hold = True
        e.w.delivering = d
        e.w.dialog_done((dialog.OK, None))  # "Show the code": the box is asked, its answer is held
        e.w.delivering = None
        e.w.close()
        e.box.hold = False
        e.box.flush()
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel")[0][3], {"attempt": "att1"})

    def test_an_id_that_is_the_word_none_is_no_request(self):  # Codex check of G1
        for bad in ("None", "null", " ", 0):
            e, d = self.phone_step()
            e.answer(d, None)
            e.answer(e.dlg(), {"id": bad, "name": "Ghost"})
            self.assertEqual([c for c in e.box.calls if "/confirm" in c[1] or "/deny" in c[1]], [], bad)
            nxt = e.dlg()
            self.assertTrue(nxt is None or nxt.title != onboarding.PAIR_ASK, bad)

    def test_a_plan_whose_id_is_the_word_none_is_not_applied(self):  # Codex check of G1
        e = Env()
        e.box.plan_answer = {"v": 1, "plan": {"id": "None", "changes": [{"type": "tv.setting", "after": {"key": "tv.largeText", "value": True}}]}}
        e.go()
        e.answer(to_summary(e, preset=2), None)
        self.assertEqual([c for c in e.box.calls if c[1].endswith("/apply")], [])

    def test_exit_on_the_code_cancels_the_attempt(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.answer(e.dlg(), ok=False)
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel")[0][3], {"attempt": "att1"})

    def test_closing_the_wizard_on_the_code_cancels_the_attempt(self):
        e, d = self.phone_step()
        e.answer(d, None)
        e.w.close()
        self.assertEqual(len(e.calls("/api/v1/tv/pair/cancel")), 1)

    def test_a_code_that_ran_out_says_so_and_ok_gives_a_fresh_one(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.box.pair_open = False
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(q.state, "expired")
        self.assertEqual([l.text(lambda s: s) for l in q.lines], [dialog.Dialog.PAIR_EXPIRED, dialog.Dialog.PAIR_RENEW])
        self.assertNotIn("ABCD-EFGH", repr(q.lines))  # the dead code is not shown any more
        q.key("ok")
        self.assertEqual(q.result, (dialog.OK, {"renew": True}))
        e.box.pair_open = True
        e.answer(q, q.result[1])
        fresh = e.dlg()
        self.assertEqual(fresh.pair_path[0], "att2")
        self.assertEqual(e.calls("/api/v1/tv/pair/cancel")[0][3], {"attempt": "att1"})  # the old one is dropped on the box
        self.assertIn("ABCD-EFGH", fresh.lines)

    def test_a_backend_that_does_not_say_open_changes_nothing(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.box.pair_open = None
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(q.state, "ready")


    # P2: the phone is paired as the profile the person chose, so only after the summary's plan is applied
    def test_nothing_is_paired_before_the_plan_is_applied(self):
        e = Env().go()
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 1)
        e.answer(e.dlg(), 1)
        summary = e.dlg()
        self.assertEqual(summary.title, "tv.onboarding.summary")
        self.assertEqual(e.calls("/api/v1/tv/pair"), [])
        e.answer(summary, None)
        phone = e.dlg()
        self.assertEqual(phone.title, "tv.onboarding.phone")
        e.answer(phone, None)
        paths = [c[1] for c in e.box.calls]
        self.assertLess(paths.index("/api/v1/plans/plan-setup/apply"), paths.index("/api/v1/tv/pair"))

    def test_skipping_the_phone_after_saving_is_not_a_dismissal(self):
        e, d = self.phone_step()
        e.answer(d, ok=False)
        self.assertEqual(e.calls("/api/v1/tv/onboarding/dismiss"), [])
        self.assertEqual(e.finished, [True])

    def test_a_failed_apply_offers_no_phone(self):
        e = Env().go()
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 1)
        e.answer(e.dlg(), 1)
        e.box.apply_fail = True
        e.answer(e.dlg(), None)
        self.assertEqual(e.dlg().lines, [onboarding.FAILED])
        self.assertEqual(e.calls("/api/v1/tv/pair"), [])


    def test_a_backend_that_stops_answering_the_poll_with_404_ends_the_code_dialog(self):
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.box.pair_poll_error = (404, "tv_pair_unavailable")  # the server was restarted with the wizard switched off
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(q.state, "expired")
        n = len(e.calls("/api/v1/tv/pair/waiting"))
        e.w._poll(q)
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(len(e.calls("/api/v1/tv/pair/waiting")), n)  # not asked again once it ran out

    def test_a_session_that_a_pin_change_ended_ends_the_code_dialog(self):  # Q2: it did not poll on a 401 for ever
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        e.box.pair_poll_error = (401, "profile_session_invalid")
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(q.result[0], dialog.CANCEL)
        n = len(e.calls("/api/v1/tv/pair/waiting"))
        e.w._poll(q)
        e.box.flush()
        self.assertEqual(len(e.calls("/api/v1/tv/pair/waiting")), n)  # not asked again

    def test_ok_on_an_expired_code_gives_the_renewal_with_the_first_press(self):  # Q2: it needed a second press
        e, d = self.phone_step()
        e.answer(d, None)
        q = e.dlg()
        q.phone_state("expired")
        self.assertEqual(q.key("ok"), (dialog.OK, {"renew": True}))
        g = dialog.Dialog.pair(None, "t", "ABCD-EFGH", "att9")
        g.phone_state("expired")
        self.assertEqual(g.key("green"), (dialog.OK, {"renew": True}))


class OldBackendOrder(unittest.TestCase):
    """A backend of the release candidate before P2 sends the phone step before the summary: this plugin pairs only after the summary is saved."""

    def test_the_phone_step_is_moved_behind_the_summary(self):
        old = list(ANSWER["steps"][:3]) + [ANSWER["steps"][4], ANSWER["steps"][3]]
        e = Env(dict(ANSWER, steps=old)).go()
        e.answer(e.dlg(), 0)
        e.answer(e.dlg(), 1)
        e.answer(e.dlg(), 1)
        self.assertEqual(e.dlg().title, "tv.onboarding.summary")
        self.assertEqual(e.calls("/api/v1/tv/pair"), [])


class Switch(unittest.TestCase):
    """P2: the server can switch the wizard and the pairing off (DREAMHUB_TV_WIZARD=0)."""

    def setUp(self):
        onboarding.STATE["enabled"] = None

    tearDown = setUp

    def test_a_switched_off_server_gives_no_wizard_and_hides_the_entry(self):
        off = dict(ANSWER, enabled=False, due=False, steps=[])
        e = Env(off).go(reopen=True)
        self.assertIsNone(e.dlg())
        self.assertFalse(e.w.active)
        self.assertIs(onboarding.STATE["enabled"], False)

    def test_an_answer_without_the_flag_or_with_it_on_keeps_the_entry(self):
        Env().go()
        self.assertIs(onboarding.STATE["enabled"], True)
        onboarding.STATE["enabled"] = None
        Env({k: v for k, v in ANSWER.items() if k != "enabled"}).go()
        self.assertIs(onboarding.STATE["enabled"], True)

    def test_an_old_backend_does_not_decide(self):
        Env(None).go()
        self.assertIsNone(onboarding.STATE["enabled"])


class Foreign(unittest.TestCase):
    def test_the_key_help_ending_does_not_answer_the_question(self):
        e = Env().go()
        d = e.dlg()
        e.w.delivering = object()
        e.w.dialog_done((dialog.OK, 0))
        e.w.delivering = None
        self.assertIs(e.w._dlg, d)
        self.assertEqual(e.calls("/api/v1/tv/onboarding/plan"), [])


if __name__ == "__main__":
    unittest.main()

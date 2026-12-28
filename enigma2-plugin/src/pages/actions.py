# -*- coding: utf-8 -*-
# What a page does with one title or episode: play it, and mark it as seen
# through plan and confirm (the lines are shown, nothing changes before the
# person confirms). Shared by the series page and the film page.
from __future__ import print_function

from ._imp import dialog, facts, net, observer, states


class Actions(object):
    def __init__(self, net_, on_change=None, on_marked=None, on_listed=None, on_unmarked=None, on_gone=None, on_requested=None):
        self.net = net_
        self.dialog = None  # a Dialog the screen should open
        self.state = None  # a states.State that replaces the content
        self.closed = False
        self._on_change = on_change
        self._on_marked = on_marked  # called with the key once it is applied
        self._on_listed = on_listed  # called with (key, on) once the watchlist was changed
        self._on_unmarked = on_unmarked  # called with the keys once they are marked as not seen
        self._on_gone = on_gone  # called with the keys once they were moved to the trash or taken out of Continue watching
        self._on_requested = on_requested  # called with the season number once its request was applied
        self._pending = None
        self._list = None  # (key, on) while the watchlist preview is open
        self._choices = None  # ([keys], start) while the list of sources is open
        self._owner = None  # the Dialog the open question belongs to: only its own result may answer it (N-01)
        self.delivering = None  # the Dialog whose result is being delivered right now (set by the screen)
        self._retry = None  # (state, key, start) of the playback that failed; OK on its error starts it again

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def _expect(self, dlg, pending=None, listed=None, choices=None):
        """`dlg` is the one dialog whose result may answer a question now, with that question; every older question is dropped, so a
        late result of another dialog (a details message, an older preview) can neither apply nor answer it (N-01)."""
        self._pending, self._list, self._choices = pending, listed, choices
        self.dialog = self._owner = dlg
        return dlg

    def choose_source(self, title, labels, keys, start=None):
        """The title lies in several places: a small list asks which one; the first (this box) is chosen."""
        self._expect(dialog.Dialog.choice(title, labels), choices=(list(keys), start))
        self._changed()

    def play(self, key, start=None):
        """Starts playback through the backend (a server title; the observer takes over
        the report of the position) and shows an error state when it fails."""
        if not key:
            return

        def failed(r):
            if not self.closed:
                self.state = states.for_result(r)
                self._retry = (self.state, key, start)
                self._changed()
        observer.play(self.net, key, on_error=failed, start=start)

    def mark_seen(self, key):
        if not key:
            return

        def got(r):
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                lines = list(r.data.get("lines") or [])
                if r.data.get("n"):  # the first line in the TV's language (the backend's summary is English); the titles follow
                    lines = [dialog.Fmt("Mark as seen on %s: %d", r.data.get("server") or "", int(r.data["n"]))] + lines[1:]
                self._expect(dialog.Dialog.plan("Mark as seen", lines), pending=(r.data.get("token"), key))
            self._changed()
        self.net.post(net.API + b"/library/tv/watched/plan", {"key": key}, got)

    def mark_unseen(self, key):
        """The way back of *Mark as seen*: the same plan and confirm, for a title of a server."""
        if not key:
            return

        def got(r):
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                lines = list(r.data.get("lines") or [])
                if r.data.get("n"):
                    lines = [dialog.Fmt("Mark as unseen on %s: %d", r.data.get("server") or "", int(r.data["n"]))] + lines[1:]
                self._expect(dialog.Dialog.plan("Mark as unseen", lines), pending=(r.data.get("token"), key, "unseen"))
            self._changed()
        self.net.post(net.API + b"/library/tv/watched/plan", {"key": key, "watched": False}, got)

    def request_season(self, key, season, title=u""):
        """Asks the request manager for one missing season of a series: the preview says a download
        starts somewhere else; nothing is asked before the person's OK."""
        if not key or not season:
            return

        def got(r):
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                lines = [dialog.Fmt("Request season %d", int(season))]
                if title:
                    lines.append(title)
                lines.append(dialog.Fmt("A download starts on another server."))
                self._expect(dialog.Dialog.plan("Request a season", lines), pending=(r.data.get("token"), season, "request"))
            self._changed()
        self.net.post(net.API + b"/library/tv/request/plan", {"key": key, "season": int(season)}, got)

    def request_title(self, key, title, seasons):
        """Asks the request manager for a title outside the library (a film, or the seasons of a series): the preview says a
        download starts somewhere else; nothing is asked before the person's OK."""
        if not key:
            return

        def got(r):
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                lines = [title] if title else []
                if seasons:
                    lines.append(dialog.Fmt("Seasons: %s", u", ".join(u"%d" % n for n in seasons)))
                lines.append(dialog.Fmt("A download starts on another server."))
                self._expect(dialog.Dialog.plan("Request", lines), pending=(r.data.get("token"), key, "request"))
            self._changed()
        body = {"key": key, "title": title}
        if seasons:
            body["seasons"] = [int(n) for n in seasons]
        self.net.post(net.API + b"/library/tv/request/plan", body, got)

    def box_seen(self, keys, seen):
        """Recordings of this box: the household's own note, seen or not seen (no preview, nothing changes on the box)."""
        keys = [k for k in keys if k]
        if not keys:
            return

        def got(r):
            if self.closed:
                return
            if r.ok:
                if seen:
                    for k in keys:
                        if self._on_marked is not None:
                            self._on_marked(k)
                elif self._on_unmarked is not None:
                    self._on_unmarked(keys)
            else:
                self.state = states.for_result(r)
            self._changed()
        self.net.post(net.API + b"/library/tv/seen", {"keys": keys, "seen": bool(seen)}, got)

    def trash(self, keys):
        """Recordings of this box to the trash: the preview names them, nothing moves before the person's OK."""
        keys = [k for k in keys if k]
        if not keys:
            return

        def got(r):
            if self.closed:
                return
            if not r.ok:
                self.state = states.for_result(r)
            else:
                lines = list(r.data.get("lines") or [])
                if r.data.get("n"):
                    n = int(r.data["n"])
                    head = [dialog.Fmt("Move %d recordings to the trash", n) if n != 1 else dialog.Fmt("Move 1 recording to the trash")]
                    if r.data.get("box"):
                        head.append(dialog.Fmt("On the box: %s", facts.native(r.data["box"])))
                    lines = head + lines[1:]
                lines.insert(len(head) if r.data.get("n") else 1, dialog.Fmt("You can restore it later on the phone."))  # the TV has no restore: DreamHub on the phone has
                self._expect(dialog.Dialog.plan("Move to the trash", lines, green="To the trash"), pending=(r.data.get("token"), keys, "trash"))
                self.dialog.pinned = (len(head) if r.data.get("n") else 1) + 1  # the list of names scrolls under these
            self._changed()
        self.net.post(net.API + b"/library/tv/trash/plan", {"keys": keys}, got)

    def hide_continue(self, keys):
        """Takes titles out of the Continue watching row (DreamHub's own note; nothing changes on a server)."""
        keys = [k for k in keys if k]
        todo = [len(keys)]
        if not keys:
            return

        def got(r):
            if self.closed:
                return
            todo[0] -= 1
            if not r.ok:
                self.state = states.for_result(r)
            if todo[0] == 0:
                if self._on_gone is not None:
                    self._on_gone(keys)
                self._changed()
        for k in keys:
            self.net.post(net.API + b"/library/tv/continue/hide", {"key": k}, got)

    def watchlist(self, key, title, on):
        """The *Merkliste*: shows what will change and asks; nothing is written before the person's OK."""
        if not key:
            return
        self._expect(dialog.Dialog.plan("Watchlist", ["Add to the watchlist" if on else "Remove from the watchlist", title]), listed=(key, bool(on)))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

    def dialog_done(self, result):
        """The screen reports how the dialog it opened ended: (OK|CANCEL, value). A result of any dialog but the one that asked is no answer."""
        if self.delivering is not None and self.delivering is not self._owner:
            return
        ch, self._choices = self._choices, None
        if ch is not None:
            if result is not None and result[0] == dialog.OK and result[1] is not None and 0 <= result[1] < len(ch[0]):
                self.play(ch[0][result[1]], ch[1])
            return
        lst, self._list = self._list, None
        if lst is not None:
            if result is None or result[0] != dialog.OK:
                return
            key, on = lst

            def listed(r):
                if self.closed:
                    return
                if r.ok:
                    if self._on_listed is not None:
                        self._on_listed(key, on)
                else:
                    self.state = states.for_result(r)
                self._changed()
            self.net.post(net.API + b"/library/tv/watchlist", {"key": key, "on": on}, listed)
            return
        pending, self._pending = self._pending, None
        if pending is None or result is None or result[0] != dialog.OK:
            return
        token, key = pending[0], pending[1]
        if not token:  # no plan token: nothing to apply (never ".../plans/None/apply")
            return
        kind = pending[2] if len(pending) > 2 else "seen"

        def got(r):
            if self.closed:
                return
            if r.ok:
                if kind == "request":
                    if self._on_requested is not None:
                        self._on_requested(key)
                elif kind == "trash":
                    if self._on_gone is not None:
                        self._on_gone(key)
                elif kind == "unseen":
                    if self._on_unmarked is not None:
                        self._on_unmarked([key])
                elif self._on_marked is not None:
                    self._on_marked(key)
            else:
                self.state = states.for_result(r)
            self._changed()
        self.net.post(net.API + b"/plans/" + net.to_bytes(token) + b"/apply", {}, got)

    def dismiss(self):
        """EXIT on an error state: drop the error and any pending retry, nothing is started. True when there was an error."""
        if self.state is None:
            return False
        self._retry = None
        self.state = None
        self._changed()
        return True

    def will_retry(self):
        """True when OK or GREEN on the shown error starts the failed playback again (not when it only closes the message)."""
        return self.state is not None and self._retry is not None and self._retry[0] is self.state and bool(self.state.retry)

    def retry(self):
        """OK or green on an error state closes it (the page keeps what it had); after a failed playback whose error may be
        retried, it starts that playback again. Never called for EXIT (that is `dismiss`)."""
        if self.state is not None:
            again, self._retry = self._retry, None
            if again is not None and (again[0] is not self.state or not self.state.retry):
                again = None  # another failure replaced the playback's one, or it may not be retried
            self.state = None
            self._changed()
            if again is not None:
                self.play(*again[1:])
            return True
        return False

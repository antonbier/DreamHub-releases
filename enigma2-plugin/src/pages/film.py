# -*- coding: utf-8 -*-
# The film page: the detail block with its actions. OK and PLAY start the film
# (or continue it where it stopped), green marks it as seen after a preview,
# INFO and EXIT close the page. The screen reads `detail`, `actions` and calls key().
from __future__ import print_function

from ._imp import common, detail, dialog, keys
from .actions import Actions

PLAYS = (detail.PLAY, detail.CONTINUE)


class FilmPage(object):
    keys_page = "detail"

    def __init__(self, net_, model, on_change=None):
        self.detail = model
        self.dialog = None
        self.state = None
        self.menu = None
        self.close_me = False  # the screen closes itself when this is set
        self.closed = False
        self._on_change = on_change
        self.net = net_
        self.actions = Actions(net_, self._changed, self._marked, self._listed)

    def _changed(self):
        self.state = self.actions.state
        if self._on_change is not None and not self.closed:
            self._on_change()

    def _marked(self, key):
        self.detail.data["w"] = 2
        self.detail.data.pop("p", None)

    def _play(self, start=None, ask=False):
        """Plays from this box when the title lies there; asks first when it lies in several places and `ask` is set
        (the first choice, the box, is the one preselected). `start` 0 begins from the start."""
        srcs = self.detail.playable_sources()
        if len(srcs) > 1 and ask:
            self.actions.choose_source("Play from", [self.detail.source_label(x) for x in srcs], [x["k"] for x in srcs], start)
            return
        key = srcs[0]["k"] if srcs else self.detail.key
        self.actions.play(key, start)

    def _listed(self, key, on):
        self.detail.data["wl"] = bool(on)

    def close(self):
        self.closed = True
        self.actions.closed = True

    def colour_labels(self, translate=None):
        if getattr(self, "menu", None) is not None:
            return common.menu_open_labels(translate)
        return common.colour_labels("detail", translate, green="")  # the button beside it says the same

    def actions_line(self, translate=None):
        return self.detail.actions_line(translate)

    # the buttons under the facts: LEFT / RIGHT choose one, OK does it
    cursor = 0

    def button_rows(self, translate=None):
        return self.detail.button_rows(translate)

    def _clamp(self):
        self.cursor = max(0, min(len(self.detail.button_ids()) - 1, self.cursor))

    def key(self, action):
        if self.closed:
            return
        if self.menu is not None:
            return self._menu_key(action)
        if self.state is not None:
            if action in ("ok", "green"):
                self.actions.retry()
            elif action == "back":
                self.actions.dismiss()  # EXIT only drops the error; it never starts the playback again
            return
        acts = self.detail.actions()
        self._clamp()
        if action in ("left", "right"):
            self.cursor += 1 if action == "right" else -1
            self._clamp()
            self._changed()
        elif action == "ok" and self.detail.button_ids():
            # OK does the button the cursor is on
            what = self.detail.button_ids()[self.cursor]
            if what == detail.SEEN:
                self.actions.mark_seen(self.detail.key)
            elif what == detail.LIST:
                self.actions.watchlist(self.detail.key, self.detail.title(), not self.detail.on_list())
            elif what == detail.RESTART:
                self._play(start=0, ask=True)
            else:
                self._play(ask=True)
        elif action == "play":
            if any(a in PLAYS for a in acts):
                self._play(ask=True)
        elif action == "green":
            if detail.SEEN in acts:
                self.actions.mark_seen(self.detail.key)
        elif action == "menu":
            entries = []
            if any(a in PLAYS for a in acts):
                entries.append(("play", "Continue" if detail.CONTINUE in acts else "Play"))
                if detail.CONTINUE in acts:
                    entries.append(("restart", "Start from the beginning"))
                if len(self.detail.playable_sources()) > 1:
                    entries.append(("source", "Choose the source ..."))
            if detail.SEEN in acts:
                entries.append(("seen", "Mark as seen"))
            entries.append(("list", "Remove from the watchlist" if self.detail.on_list() else "Watchlist"))
            entries.append(("keys", "The keys of this page"))
            entries.append(common.PHONE_ENTRY)
            entries.append(common.SETTINGS_ENTRY)
            self.menu = common.grouped(entries, [common.TAIL_GROUP])
            self._changed()
        elif action == "help":
            self._help()
        elif action in ("info", "back"):
            self.close_me = True
            self._changed()

    def _menu_key(self, action):
        m = self.menu
        if action == "up":
            m.move(-1)
        elif action == "down":
            m.move(1)
        elif action in ("back", "menu"):
            if not m.leave():
                self.menu = None
        elif action == "ok":
            if m.enter():
                self._changed()
                return
            choice, self.menu = m.current(), None
            if choice == "play":
                self.key("play")
            elif choice == "seen":
                self.key("green")
            elif choice == "keys":
                self._help()
            elif choice == "restart":
                self._play(start=0, ask=True)
            elif choice == "source":
                self._play(ask=True)
            elif choice == "list":
                self.actions.watchlist(self.detail.key, self.detail.title(), not self.detail.on_list())
            elif choice == "phone":
                self.dialog = dialog.Dialog.phone_default(self.net)
            elif choice == "settings":
                self.want_settings = True
        self._changed()

    want_settings = False

    def take_settings(self):
        w, self.want_settings = self.want_settings, False
        return w

    def _help(self):
        self.actions.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        return self.actions.take_dialog()

    def dialog_done(self, result):
        self.actions.dialog_done(result)

# -*- coding: utf-8 -*-
# The page *Music* (N12, docs/PLAN_TV.md stage 7, optional package): the albums of
# the media servers' music libraries (`library/tv/music`, block `listdetail`) and,
# on OK, the songs of one album with the queue (block `player`). A song plays
# through `library/tv/play` on the box's own movie player (pause and seek stay the
# player's keys); the observer reports it like a film and, when the song ran to
# its end, tells this page, which starts the next one (repeat, shuffle).
# Read only: nothing is written to a server but the play position.
#
# Assumption: the queue lives as long as this page; leaving the music page ends it
# after the song that is on. No pictures (the covers wait for D1).
#
# NOT YET OFFERED TO THE BACKEND: `net.BLOCKS` does not name `player` until the
# skin fragment and the screen exist (D1), so `tv/pages` never lists this page to
# this plugin and the menu never opens this controller.
from __future__ import print_function

import time

from ._imp import common, dialog, facts, keys, listdetail, net, observer, player, states, texts

BLOCK = "player"
ALBUMS, ALBUM = "albums", "album"
MORE_AT = 5  # entries before the end of the list at which the next page is asked for
MAX_ALBUMS = 2000  # the list never holds more (T-D13)
# What the data gives (`library/tv/music`: title `t`, artist `a`, year `y`, songs `n`, cover `i`; no genre, no date added): the view (the albums or the
# artists they belong to), and for the albums a sort. LEFT / RIGHT switch the view, YELLOW the sort, OK on an artist shows that artist's albums.
VIEWS = (("albums", "Albums"), ("artists", "Artists"))
SORTS = (("title", "Title"), ("artist", "Artist"), ("year", "Year"))


class MusicPage(object):
    def __init__(self, net_, descriptor, on_change=None, clock=None, obs=None, rand=None, translate=None):
        self._tr = facts.texty(translate)
        self.net = net_
        self.stop_wanted = False  # see take_stop
        self._last_seek = None
        self.can_seek = True  # until a seek fails: the source (an mp3 stream) may not seek, then the hint says so
        self.transport = []  # what the box's player is asked to do (see take_transport)
        self.desc = descriptor or {}
        self.clock = clock or time.time
        self.obs = obs or observer.OBSERVER
        self.list = listdetail.ListDetail(page=8)
        self.queue = player.Queue(rand=rand)
        self.mode = ALBUMS
        self.state = None
        self.dialog = None
        self.closed = False
        self.album = None
        self.list_albums = ([], 0)
        self.items = []  # the albums as the server gave them (raw), the list is built from them
        self.view = "albums"
        self.sort = "title"
        self.artist = None  # the artist whose albums are shown (None: all); "" is the albums without an artist
        self.off = False  # a server did not answer (the list is what the others gave)
        self.problem = False  # the last song could not be started
        self.next_cursor = None
        self._on_change = on_change
        self._gen = 0
        self._album_gen = 0
        self._more = False
        self._ticket = None
        self._starting = False  # a song was asked for and the box has not answered: its player may still run the song before

    @property
    def keys_page(self):
        return "player" if self.mode == ALBUM else "music"

    def _changed(self):
        if self._on_change is not None and not self.closed:
            self._on_change()

    def close(self):
        self.closed = True
        self._gen += 1
        self._album_gen += 1
        if self.obs.on_end == self._on_end:
            self.obs.on_end = None
        if self.obs.on_stop == self._on_stop:
            self.obs.on_stop = None
        self._stop_queue()
        self.list.set_entries([])

    # --- the albums ---
    more_failed = False  # the last request for more albums failed; the loaded ones stay

    def start(self):
        self.more_failed = False
        self.state = None
        self._gen += 1
        gen = self._gen
        self.next_cursor = None
        self.net.music(net.to_bytes(self.desc["source"]) if self.desc.get("source") else None, None, lambda r: self._got_albums(gen, None, r))

    def _got_albums(self, gen, after, r):
        if gen != self._gen or self.closed:
            return
        self._more = False
        if not r.ok:
            if after is None:
                self.state = states.for_result(r)
            else:
                self.next_cursor = after  # the page was not read: the next key at the end asks for it again
                self.more_failed = True
            self._changed()
            return
        self.more_failed = False
        d = r.data or {}
        items = [] if after is None else list(self.items)
        for a in d.get("items") or []:
            if isinstance(a, dict) and a.get("k") and len(items) < MAX_ALBUMS:
                items.append(a)
        self.items = items
        entries = self._build(items)
        keep = self.list.cursor
        self.list.set_entries(entries)
        self.list.cursor = min(keep, max(0, len(entries) - 1)) if after is not None else 0
        self.next_cursor = d.get("next") or None
        self.off = bool(d.get("off"))
        if not entries and self.next_cursor and not self.off:
            # an empty first library (a music library with no albums) hides the next one: keep asking
            self._changed()
            self._more_albums()
            return
        if not entries:
            self.state = states.State(states.SOURCE_OFF) if self.off else states.empty()
        else:
            self.state = None
        self._changed()

    # --- the views: albums, artists, a sort, one artist ---
    def _name(self, a):
        return facts.native(a.get("a")) or u""

    def _build(self, items):
        """The entries of the list for the view, the sort and the artist chosen now."""
        tr = self._tr
        if self.view == "artists":
            groups = {}
            for a in items:
                g = groups.setdefault(self._name(a), [])
                g.append(a)
            out = []
            for name in sorted(groups, key=lambda n: (n == u"", n.lower())):
                albums = groups[name]
                n = len(albums)
                sub = tr("1 album") if n == 1 else tr("%d albums") % n
                cover = next((x.get("i") for x in albums if x.get("i")), None)
                out.append(listdetail.Entry(name or tr("Unknown artist"), sub, data={"artist": name, "albums": n, "i": cover, "kind": "artist"}))
            return out
        albums = [a for a in items if self.artist is None or self._name(a) == self.artist]
        if self.sort == "artist":
            albums.sort(key=lambda a: (self._name(a) == u"", self._name(a).lower(), -int(a.get("y") or 0), facts.native(a.get("t")).lower()))
        elif self.sort == "year":
            albums.sort(key=lambda a: (not a.get("y"), -int(a.get("y") or 0), facts.native(a.get("t")).lower()))
        else:
            albums.sort(key=lambda a: self._title_key(facts.native(a.get("t"))))  # an untitled album sorts last
        out = []
        for a in albums:
            sub = facts.native(a.get("a"))
            if a.get("y"):
                sub = "%s  %d" % (sub, int(a["y"])) if sub else "%d" % int(a["y"])
            if a.get("n"):  # two editions of one album differ by their songs (F-096)
                n = int(a["n"])
                songs = facts.text(tr("1 song")) if n == 1 else facts.text(tr("%d songs")) % n
                sub = u"%s  \u00b7  %s" % (facts.text(sub), songs) if sub else songs
            out.append(listdetail.Entry(facts.native(a.get("t")) or facts.native(tr("Untitled album")), facts.native(sub), data=a))
        return out

    def _rebuild(self):
        self.list.set_entries(self._build(self.items))
        self.list.cursor = 0
        self._changed()

    def set_view(self, view):
        if view == self.view or view not in dict(VIEWS):
            return
        self.view = view
        self.artist = None  # a view of its own: all the albums, or all the artists
        self._rebuild()

    @staticmethod
    def _title_key(t):
        """Untitled last, then titles that start with a symbol (`+`, `#3`) after the letters and digits."""
        return (not t, bool(t) and not t[:1].isalnum(), t.lower())

    def cycle_sort(self):
        ids = [k for k, _ in SORTS]
        self.sort = ids[(ids.index(self.sort) + 1) % len(ids)]
        if self.view == "albums":
            self._rebuild()

    def show_artist(self, name):
        self.view, self.artist = "albums", name
        self._rebuild()

    def clear_artist(self):
        self.artist = None
        self._rebuild()

    def tab_rows(self, translate=None):
        """([(name,) per view], the one open): the chips next to the heading."""
        tr = facts.texty(translate) if translate else self._tr
        return [(tr(label),) for _, label in VIEWS], [k for k, _ in VIEWS].index(self.view)

    def active_filters(self, translate=None):
        """[(group, label)] of what is set: the artist and a sort that is not the default (shown as chips; nothing preselected unseen)."""
        if self.mode != ALBUMS:
            return []
        tr = facts.texty(translate) if translate else self._tr
        out = []
        if self.artist is not None:
            out.append(("artist", u"%s: %s" % (facts.text(tr("Artist")), facts.text(self.artist or tr("Unknown artist")))))
        if self.view == "albums" and self.sort != "title":
            out.append(("sort", u"%s: %s" % (facts.text(tr("Sort")), facts.text(tr(dict(SORTS)[self.sort])))))
        return out

    def _more_albums(self):
        if self._more or not self.next_cursor or len(self.list.all) >= MAX_ALBUMS:
            return
        if len(self.list.entries) - self.list.cursor > MORE_AT:
            return
        self._more = True
        cursor, self.next_cursor = self.next_cursor, None
        gen = self._gen
        self.net.music(net.to_bytes(self.desc["source"]) if self.desc.get("source") else None, cursor, lambda r: self._got_albums(gen, cursor, r))

    # --- one album ---
    def _stop_queue(self):
        """The queue ends; a song that is playing stops with it (the screen asks `take_stop`, the page itself has no player)."""
        if self.queue.active or self._ticket is not None:
            self.stop_wanted = True
        self.queue.stop()

    def take_stop(self):
        """True once after the music was stopped by the person (or by leaving the page): the screen stops the song then."""
        w, self.stop_wanted = self.stop_wanted, False
        if w:
            self._ticket = None
        return w

    def take_transport(self):
        """The commands for the box's player since the last call: "pause", "resume" and ("seek", position in ms). The screen runs them; when
        the source cannot seek it says so (`seek_failed`) and the time bar goes back."""
        t, self.transport = self.transport, []
        return t

    def seek_failed(self):
        """The source cannot seek: the time goes back to where the song really is."""
        self.can_seek = False
        if self._last_seek is not None:
            self.queue.seek(-self._last_seek, self.clock())
            self._last_seek = None
        self._changed()

    def _pause_toggle(self):
        q = self.queue
        if not q.active:
            return
        if q.paused:
            q.resume(self.clock())
            self.transport.append("resume")
        else:
            q.pause(self.clock())
            self.transport.append("pause")

    def _seek(self, delta):
        before = self.queue.elapsed(self.clock())
        pos = self.queue.seek(delta, self.clock())
        if pos is not None:
            self._last_seek = pos - before
            self.transport.append(("seek", pos * 1000))

    def open_album(self, data):
        self.album = data
        if self.mode == ALBUMS:  # a retry from inside the album keeps the list saved the first time
            self.list_albums = (list(self.list.all), self.list.cursor)
        self.mode = ALBUM
        self._stop_queue()
        self.queue.set_tracks([])
        self.list.set_entries([])
        self.state = None
        self.problem = False
        self._album_gen += 1
        gen = self._album_gen
        self.net.music_album(net.to_bytes(data["k"]), lambda r: self._got_tracks(gen, r))
        self._changed()

    def _got_tracks(self, gen, r):
        if gen != self._album_gen or self.closed or self.mode != ALBUM:
            return
        if not r.ok:
            self.state = states.for_result(r)
        elif (r.data or {}).get("off"):
            self.state = states.State(states.SOURCE_OFF)
        else:
            tracks = []
            for t in (r.data or {}).get("items") or []:
                if isinstance(t, dict) and t.get("k"):
                    tracks.append(dict((k, (facts.native(v) if k in ("t", "a") else v)) for k, v in t.items()))
            self.queue.set_tracks(tracks)
            self._fill_tracks()
            if not tracks:
                self.state = states.empty()
        self._changed()

    def _fill_tracks(self):
        self.list.set_entries([listdetail.Entry(t.get("t", ""), player.clock_text(t.get("d")), data=t) for t in self.queue.tracks])

    def can_go_up(self):
        """EXIT leaves the songs for the albums before it closes the page (found on the box in D1)."""
        return self.mode == ALBUM or self.artist is not None

    def leave(self):
        """Back from the songs to the albums; the queue ends after the song that is on. From one artist's albums back to the artists."""
        if self.mode == ALBUMS:
            self.view, self.artist = "artists", None
            self._rebuild()
            return
        self._album_gen += 1
        self._stop_queue()
        self.mode = ALBUMS
        self.state = None
        self.album = None
        all_, cur = self.list_albums
        self.list.set_entries(all_)
        self.list.cursor = min(cur, max(0, len(all_) - 1))
        self._changed()

    # --- playing ---
    def _follow(self):
        """After a skip the highlighted row goes to the song now playing, so the list and the details agree (F-096)."""
        q = self.queue
        if q.active and self.mode == ALBUM and 0 <= q.index < len(self.list.entries):
            self.list.cursor = q.index

    def _play(self, track):
        """Start one song on the box's player and the observer's session for it."""
        if track is None:
            if self._ticket is not None:
                self.stop_wanted = True  # the last song ended: the channel comes back
            self._changed()
            return
        self.problem = False
        self.obs.on_end = self._on_end
        self.obs.on_stop = self._on_stop
        key = track.get("k")
        gen = self._album_gen

        def got(r):
            if gen != self._album_gen or self.closed or not self.queue.active:
                return
            self._starting = False
            if r.ok:
                self.queue.worked()
                self.queue.mark_started(self.clock())
                self._ticket = (r.data or {}).get("t")
                self.obs.start(self.net, r.data or {})
            else:
                self.problem = True
                self._play(self.queue.failed())
                return
            self._changed()
        self.stop_wanted = False
        self._starting = True
        self.obs.replacing()  # the box plays the new song before it answers: the old song's end is not a close
        self.net.post(net.API + b"/library/tv/play", {"key": key, "start": 0, "audio": True}, got)

    def _on_end(self, ticket):
        """The observer: a song ran to its end. Only ours moves the queue on."""
        if self.closed or not self.queue.active or ticket is None or ticket != self._ticket:
            return
        self._play(self.queue.ended(self.clock()))
        self._changed()

    def _on_stop(self, ticket):
        """The observer: the person closed the box's player. The queue stops (found on the box in D1: it said *playing* on)."""
        if self.closed or ticket is None or ticket != self._ticket:
            return
        self.queue.stop()
        self._changed()

    SYNC_WITHIN = 30  # seconds: a player position further from the clock than this is not this song's (the channel, a timeshift)

    def sync_position(self, ms):
        """The box's player position (ms, None when it has none): the time bar follows the player and not the clock of the moment the
        song was asked for, so buffering, the start delay and a seek made elsewhere do not leave it behind (owner, rc101)."""
        q = self.queue
        if ms is None or self.closed or self._starting or not q.active or q.paused or self.mode != ALBUM:
            return
        now = self.clock()
        pos = ms / 1000.0
        d = int((q.current() or {}).get("d") or 0)
        if pos < 0 or (d > 0 and pos > d + 3) or abs(pos - q.elapsed(now)) > self.SYNC_WITHIN:
            return
        q.sync(pos, now)

    def tick(self):
        """Once a second: the time of the song moves."""
        if not self.closed and self.mode == ALBUM and self.queue.active:
            self._changed()

    # --- what the screen shows ---
    def cover_ref(self):
        """The picture path of the album under the cursor (its cover), or of the open album; None without one."""
        if self.mode == ALBUM:
            ref = (self.album or {}).get("i")
        else:
            e = self.list.current()
            ref = e.data.get("i") if e is not None else None
        return ref or None

    def heading(self, translate=None):
        return texts.text("tv.page.music", translate)

    def rows(self, translate=None):
        if self.mode == ALBUMS:
            return [(e.title, e.subtitle) for e in self.list.entries]
        cur = self.queue.index if self.queue.active else -1
        tr = facts.texty(translate) if translate else self._tr
        out = []
        for i, e in enumerate(self.list.entries):
            mark = (("|| " if self.queue.paused else "> ") if i == cur else "   ")
            n = e.data.get("n")
            sub = e.subtitle
            if i == cur:
                sub = facts.native(u"%s  %s" % (tr(self.queue.state_text()), facts.text(sub)) if sub else tr(self.queue.state_text()))
            out.append(("%s%s%s" % (mark, ("%02d  " % int(n)) if n else "", e.title), sub))
        return out

    def side(self, translate=None):
        tr = facts.texty(translate)
        if self.mode == ALBUM:
            c = self.queue.current() or {}
            if c:
                return (facts.native(c.get("t", "")), "\n".join(x for x in (facts.native(c.get("a", "")), facts.native(tr(self.queue.state_text()))) if x))
            a = self.album or {}
            return (facts.native(a.get("t")), facts.native(a.get("a")))
        e = self.list.current()
        if e is None:
            return ("", "")
        d = e.data
        if d.get("kind") == "artist":
            n = int(d.get("albums") or 0)
            return (e.title, facts.native(tr("1 album") if n == 1 else tr("%d albums") % n))
        lines = [facts.text(d.get("a"))] if d.get("a") else []
        if d.get("n"):
            lines.append(tr("1 track") if int(d["n"]) == 1 else tr("%d tracks") % int(d["n"]))
        return (e.title, facts.native(u"\n".join(lines)))

    def now_playing(self):
        """(per cent 0..100 or None while the length is not known, elapsed text, total text) of the song that is on; (None, "", "") when none is."""
        q = self.queue
        if self.mode != ALBUM or not q.active or q.current() is None:
            return (None, "", "")
        now = self.clock()
        d = int(q.current().get("d") or 0)
        return (q.progress(now) if d > 0 else None, player.clock_text(q.elapsed(now)), player.clock_text(d) if d > 0 else "")

    def hint_text(self, translate=None):
        """The keys that work in the open album, one line each (the keys are what is printed on the remote)."""
        tr = facts.texty(translate) if translate else self._tr
        lines = [u"OK  %s" % tr("Play from here"), u"PAUSE  %s    STOP  %s" % (tr("Pause or continue"), tr("Stop")),
                 u"LEFT / RIGHT  %s / %s" % (tr("Previous song"), tr("Next song"))]
        lines.append(u"REW / FF  %s / %s" % (tr("Back ten seconds"), tr("Forward ten seconds")) if self.can_seek else tr("This source cannot jump inside a song"))
        return u"\n".join(lines)

    def at_top(self):
        return self.mode == ALBUMS and self.list.cursor == 0

    def status_line(self, translate=None):
        tr = facts.texty(translate)
        if self.mode == ALBUM:
            parts = [self.queue.number_text(), tr(self.queue.state_text())]
            if self.queue.repeat == player.REPEAT_ALL:
                parts.append(tr("Repeat all"))
            elif self.queue.repeat == player.REPEAT_ONE:
                parts.append(tr("Repeat one"))
            if self.queue.shuffled:
                parts.append(tr("Shuffle on"))
            if self.problem:
                parts.append(tr("This song could not be played"))
            return "  ".join(p for p in parts if p)
        if self.more_failed and self.mode == ALBUMS:
            return tr("More albums could not be loaded. Scroll down to try again")
        return tr("A media server is not answering") if self.off else ""

    def colour_labels(self, translate=None):
        if self.mode == ALBUM:
            return common.colour_labels(self.keys_page, translate)
        tr = facts.texty(translate) if translate else self._tr
        yellow = u"%s: %s" % (facts.text(tr("Sort")), facts.text(tr(dict(SORTS)[self.sort]))) if self.view == "albums" else ""
        return {"red": tr("All artists") if self.artist is not None else "", "green": "", "yellow": yellow, "blue": tr("More")}

    # --- keys ---
    def key(self, action):
        if self.closed:
            return
        if self.state is not None:
            if action == "ok" and self.state.retry:
                self.start() if self.mode == ALBUMS else self.open_album(self.album)
            elif action == "back" and self.mode == ALBUM:
                self.leave()
            elif action == "help":
                self._help()
            return
        if action == "help":
            self._help()
            return
        if self.mode == ALBUM:
            self._key_album(action)
            return
        if action == "up":
            self.list.move(-1)
        elif action == "down":
            self.list.move(1)
        elif action == "prevPage":
            self.list.page_move(-1)
        elif action == "nextPage":
            self.list.page_move(1)
        elif action in ("left", "right"):
            self.set_view("albums" if action == "left" else "artists")
            return
        elif action == "yellow":
            self.cycle_sort()
            return
        elif action == "red":
            if self.artist is not None:
                self.clear_artist()
            return
        elif action == "back":
            if self.artist is not None:
                self.leave()
            return
        elif action == "ok":
            e = self.list.current()
            if e is not None and e.data.get("kind") == "artist":
                self.show_artist(e.data.get("artist", ""))
            elif e is not None:
                self.open_album(e.data)
            return
        self._more_albums()
        self._changed()

    def _key_album(self, action):
        q = self.queue
        if action == "up":
            self.list.move(-1)
        elif action == "down":
            self.list.move(1)
        elif action in ("prevPage", "nextPage"):
            if q.active:
                self._seek(-player.SEEK_STEP if action == "prevPage" else player.SEEK_STEP)
            else:
                self.list.page_move(-1 if action == "prevPage" else 1)
        elif action == "ok":
            if q.start_at(self.list.cursor, self.clock()) is not None:
                self._play(q.current())
            return
        elif action == "play":
            if q.paused:
                self._pause_toggle()
            elif not q.active and q.start_at(self.list.cursor, self.clock()) is not None:
                self._play(q.current())
                return
        elif action == "pause":
            self._pause_toggle()
        elif action == "stop":
            self._stop_queue()  # the queue ends and the song stops (the screen asks take_stop)
        elif action in ("right", "nextSeason", "chNext"):
            if q.active:
                self._play(q.next(self.clock()))
                self._follow()
                if not q.active:
                    self._changed()
                return
        elif action in ("left", "prevSeason", "chPrev"):
            if q.active:
                self._play(q.prev(self.clock()))
                self._follow()
                return
        elif action == "green":
            q.cycle_repeat()
        elif action == "yellow":
            q.toggle_shuffle()
        elif action == "back":
            self.leave()
            return
        else:
            return
        self._changed()

    def _help(self):
        self.dialog = dialog.Dialog.message("Keys", keys.help_lines(self.keys_page))
        self._changed()

    def take_dialog(self):
        d, self.dialog = self.dialog, None
        return d

    def dialog_done(self, result):
        pass

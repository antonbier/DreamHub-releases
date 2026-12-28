# -*- coding: utf-8 -*-
# The one place where the models of blocks/ and pages/ become enigma2 widgets
# (docs/PLAN_TV.md, "The plugin"). A screen hosts one page controller, draws
# its models, sends the keys to it and gives everything back on close. No
# logic of its own beyond that; the logic is tested without enigma2 in tests/.
#
# Written for Python 2.7 (the box) and 3. Importing it needs enigma2.
from __future__ import print_function

import os
import sys
import time

from Components.ActionMap import ActionMap
from Components.Label import Label
from Components.Pixmap import Pixmap
from Components.Sources.List import List
from Screens.Screen import Screen
from Tools.LoadPixmap import LoadPixmap
from enigma import ePoint as _ePoint, eSize as _eSize, eTimer

import skin as e2skin

from . import _
from . import facts, hooks, keys, memguard, net, observer, piconset, texts
from .blocks import scale, layout, chips as chipsblock, apps as appsblock, common, cover as coverblock, nowplaying as nowplayingblock, dialog as dialogblock, detail as detailblock, filterbar, filterpanel as filterpanelblock, grid, listdetail, board as boardblock, episodes as episodesblock, month as monthblock, pig as pigblock, tgrid as tgridblock, settings as settingsblock, slideshow as slideshowblock, start as startblock, states, switch as switchblock, tiles
from .pages import descriptor as pagetable, extension as extensionpage, film as filmpage, folders as folders_page, navigation, onboarding, series as seriespage, visit as visitstate
from .portcfg import readPort

BLOCK_MODULES = {
    "tiles": tiles, "grid": grid, "filterbar": filterbar, "filterpanel": filterpanelblock, "listdetail": listdetail,
    "detail": detailblock, "dialog": dialogblock, "settings": settingsblock, "states": states,
    "month": monthblock, "slideshow": slideshowblock, "pig": pigblock, "cover": coverblock, "nowplaying": nowplayingblock, "board": boardblock, "episodes": episodesblock,
    "apps": appsblock, "switch": switchblock, "start": startblock, "tgrid": tgridblock,
}
BLOCK_MODULES.update(chipsblock.modules())

# Widgets that are list sources (everything else of a block is a Label, `hero` a Pixmap).
SOURCES = ("apps", "tgrid", "tiles", "grid", "textlist", "list", "settings", "weeks", "menu_list", "dialog_list")
PIXMAPS = ("hero", "hero_pic", "hero_navpic", "dialog_qr", "photo", "cover", "still", "logo", "preview_star", "detail_star")

# The action contexts the keys of keys.py live in (names confirmed on the box in S1.4).
CONTEXTS = [
    "OkCancelActions", "DirectionActions", "ColorActions", "NumberActions", "MenuActions",
    "HelpActions", "InfobarMenuActions", "InfobarEPGActions", "InfobarChannelSelection",
    "InfobarSeekActions", "MediaPlayerActions", "MoviePlayerActions", "EPGSelectActions",
]

def ePoint(x, y):
    """A position of the design grid (2560 x 1440) on this desktop (blocks/scale.py)."""
    return _ePoint(*scale.point(x, y))


def eSize(w, h):
    return _eSize(*scale.size(w, h))


TMP = "/tmp"
REDRAW_GAP = 0.15  # seconds between two drawings of the same screen
DECODE_GAP_MS = 25  # between two decoded pictures
PREVIEW_DWELL_MS = 1200  # the cursor rests this long on a live channel before its picture comes
COVER_DWELL_MS = 400  # the cursor rests this long on an album before its cover is fetched
START_DELAY_MS = 100  # the page starts this long after the skin is up (opening in two steps)
_counter = [0]


def _s(x):
    """enigma2's setText wants `str`, JSON gives `unicode` (Python 2)."""
    if isinstance(x, bytes):
        return x
    try:
        return x.encode("utf-8") if bytes is str else x
    except Exception:
        return str(x)


def tr(text):
    """A code or an English msgid through the plugin's gettext, as text: gettext gives UTF-8 bytes on Python 2 and a page composes rows
    with `u"%s" % ...`, which raises UnicodeDecodeError on the first umlaut of a German catalogue. `_s` makes it a native `str` again at the Label."""
    return facts.text(_(text))


def _path(title, head=u""):
    """'Library  >  title': the skin title of a page opened from the Library (the way back). Text first, bytes last: gettext gives bytes on Python 2."""
    lib = tr("Library")
    if isinstance(lib, bytes):
        lib = lib.decode("utf-8")
    if isinstance(title, bytes):
        title = title.decode("utf-8")
    if isinstance(head, bytes):
        head = head.decode("utf-8")
    return _s(u"\u2039  %s  |  %s" % (lib, head) if head else u"\u2039  %s" % lib)  # the page's own heading names the title: the path only says where EXIT goes


def words(code_or_text):
    return _s(texts.text(code_or_text, tr))


def _language():
    """The two letters of the box's language (`de`), for the texts an extension gives in several."""
    try:
        from Components.Language import language
        return language.getLanguage()[:2]
    except Exception:
        return "en"


def make_net():
    return net.Net(base=("http://127.0.0.1:%d" % readPort()).encode("ascii"))


def skin_info():
    return common.skin_info_from_doms(getattr(e2skin, "dom_skins", []))


guarded = common.guarded


def dialog_result(p, d):
    """The callback of one dialog a page asked for: while it runs the page (and its actions) know which dialog is answering (N-01),
    so a result only ever acts on the operation the dialog was opened for."""
    def done(result):
        targets = [p] + [getattr(p, "actions", None)]
        for t in targets:
            if t is not None:
                t.delivering = d
        try:
            p.dialog_done(result)
        finally:
            for t in targets:
                if t is not None:
                    t.delivering = None
    return guarded(done)


def _timer(fn, ms, repeat=True):
    """An eTimer that works with either of the two APIs of the enigma2 forks; (timer, connection)."""
    t = eTimer()
    fn = guarded(fn)
    try:
        conn = t.timeout.connect(fn)
    except AttributeError:
        t.callback.append(fn)
        conn = None
    t.start(ms, not repeat)
    return t, conn


# --- the observer's glue (observer.py has the logic) ---
_OBS = {"session": None, "timer": None, "cb": None}
OBSERVER_TICK_MS = 5000


def _player_position(session):
    """The position of the current service in ms (the player counts in 90 kHz ticks), or None."""
    service = session.nav.getCurrentService()
    seek = service.seek() if service is not None else None
    if seek is None:
        return None
    r = seek.getPlayPosition()
    if r[0] != 0:
        return None
    return int(r[1] // 90)


def open_hook(session, ref, begin, title):
    """The facts about one broadcast or recording in a dialog (the EPG's event menu and the recording
    list's menu entries, plugin.py). `begin` None for a recording."""
    def shown(t, ls):
        session.openWithCallback(guarded(lambda result: None), TVDialog, dialogblock.Dialog.message(t, ls))
    hooks.ask(make_net(), ref, begin, title, guarded(shown), translate=tr)


_PLAYER_LATER = []  # the timers of `_after_player` (a screen closes a moment after `close()`: enigma2 pops it from a timer)


def _after_player(session, then, rounds=4):
    """Runs `then` once the box's movie player and its menu are gone. At the end of a file the player opens its own
    menu (*Beenden / Zurück zur Videoliste / ...*) as a ChoiceBox *over* the player, and the next-episode dialog would
    sit under it (found on the box in S2.4, and the third run closed only a player on top). enigma2 closes a screen from
    a timer, `current_dialog` changes a moment after `close()`: so one screen is closed per step (the menu with None, its
    callback then does nothing, then the player, whose own end brings the service it replaced back) and the next step looks
    again. Anything else on top is left alone and `then` runs at once. At most `rounds` steps."""
    try:
        from Screens.InfoBar import MoviePlayer
    except ImportError:
        return then()
    try:
        from Screens.ChoiceBox import ChoiceBox
    except ImportError:
        ChoiceBox = ()
    top = getattr(session, "current_dialog", None)
    closing = isinstance(top, MoviePlayer) or (ChoiceBox != () and isinstance(top, ChoiceBox))
    if not closing or rounds <= 0:
        return then()
    if isinstance(top, MoviePlayer):
        top.close()
    else:
        top.close(None)
    holder = []

    def again():
        if holder:
            _PLAYER_LATER.remove(holder[0])
        _after_player(session, then, rounds - 1)
    holder.append(_timer(again, 60, repeat=False))
    _PLAYER_LATER.append(holder[0])


def _offer_next(session, nxt, wait):
    """The *Next episode in n seconds* dialog over whatever is on the screen: OK (or the
    end of the count) plays it, red cancels."""
    line = ("%s  %s" % (_s(nxt.get("n") or ""), _s(nxt.get("t") or ""))).strip()
    model = dialogblock.Dialog.countdown("Next episode in %d seconds", [line], wait)

    def done(result):
        if result and result[0] == dialogblock.OK and observer.OBSERVER.net is not None:
            observer.play(observer.OBSERVER.net, nxt["k"])
    _after_player(session, lambda: session.openWithCallback(guarded(done), TVDialog, model))


def ensure_observer(session):
    """Connects the observer to the player's events once per session (and once per
    reload of this module while developing: the old connection is taken off first)."""
    if _OBS["session"] is session and _OBS["cb"] is not None:
        return
    old = getattr(session, "dreamhub_observer", None)
    if old is not None:
        try:
            session.nav.event.remove(old[0])
        except Exception:
            pass
        try:
            old[1].stop()
        except Exception:
            pass
    from enigma import iPlayableService
    names = {}
    for name, attr in (("start", "evStart"), ("end", "evEnd"), ("eof", "evEOF"), ("info", "evUpdatedInfo")):
        if hasattr(iPlayableService, attr):
            names[getattr(iPlayableService, attr)] = name

    def on_event(ev):
        n = names.get(ev)
        if n:
            observer.OBSERVER.event(n)
    session.nav.event.append(on_event)
    observer.OBSERVER.position = lambda: _player_position(session)
    observer.OBSERVER.offer = lambda nxt, wait: _offer_next(session, nxt, wait)
    timer, conn = _timer(observer.OBSERVER.tick, OBSERVER_TICK_MS)
    _OBS.update(session=session, cb=on_event, timer=(timer, conn))
    session.dreamhub_observer = (on_event, timer, conn)


def play_url(session, url, title):
    """A stream of another box (its `url` from `tv/boxes`) in the normal movie player; closing it
    goes back to this screen. Not a library title: no ticket, no position reports."""
    from enigma import eServiceReference
    from Screens.InfoBar import MoviePlayer
    ref = eServiceReference(4097, 0, _s(url))
    ref.setName(_s(title))
    if isinstance(session.current_dialog, MoviePlayer):
        session.nav.playService(ref)
    else:
        session.open(MoviePlayer, ref)


def preview_url(session, saved, url, title):
    """The Pig window: the other box's channel replaces what plays (a Pig shows the playing service),
    `url` None puts the channel back that the person watched. `saved` is the screen's own dict."""
    from enigma import eServiceReference
    if url is None:
        ref, saved["ref"] = saved.get("ref"), None
        if ref is not None:
            session.nav.playService(ref)
        return
    if saved.get("ref") is None:
        saved["ref"] = session.nav.getCurrentlyPlayingServiceReference()
    ref = eServiceReference(4097, 0, _s(url))
    ref.setName(_s(title))
    session.nav.playService(ref)


_PICON_DIRS = []
_PICON_STAMP = [None]


def picon_path(ref):
    """The channel logo file of a service reference: the set the TV shows (Gemini's gpsettings) first, then
    the picon folders enigma2's renderer searches and the pools under /data/piconpool (this box keeps its
    sets there); None when there is none. The names are the ones the TV's own list tries (piconset.names),
    so a picture DreamHub wrote for an internet entry is found too. The folder list is built again when
    gpsettings changed."""
    if not ref:
        return None
    try:
        stamp = os.stat(piconset.GPSETTINGS).st_mtime
    except OSError:
        stamp = None
    if not _PICON_DIRS or stamp != _PICON_STAMP[0]:
        _PICON_STAMP[0] = stamp
        _PICON_DIRS[:] = piconset.folders() or ["/nonexistent/"]
    return piconset.find(_s(ref), _PICON_DIRS)


class Decoder(object):
    """Decodes one picture per tick of a timer: the bytes of several posters arrive together, and
    decoding them in one go made the GUI timer 120 to 190 ms late (S1.4). With a gap of 0 each
    picture is decoded at once (the tests)."""

    def __init__(self):
        self.queue = []
        self.timer = None

    def submit(self, job):
        if DECODE_GAP_MS <= 0:
            return job()
        self.queue.append(job)
        if self.timer is None:
            self.timer = _timer(self._tick, DECODE_GAP_MS)

    def _tick(self):
        if self.queue:
            self.queue.pop(0)()
        if not self.queue and self.timer is not None:
            self.timer[0].stop()
            self.timer = None

    def clear(self):
        self.queue = []


DECODER = Decoder()


def make_fetch_image(net_obj):
    """The glue's picture fetch for the Loader: the bytes through twisted, a temporary
    file in /tmp, a pixmap of the size the poster has, the file deleted at once."""
    def fetch(pos, url, done):
        def decode(data):
            _counter[0] += 1
            path = "%s/dreamhub-tv-%d.jpg" % (TMP, _counter[0] % 64)
            pixmap = None
            try:
                with open(path, "wb") as f:
                    f.write(data)
                pixmap = _load_scaled(path, scale.scaled_image_size(data))
            except Exception:
                pixmap = None
            finally:
                try:
                    os.remove(path)
                except OSError:
                    pass
            done(pixmap)

        def got(r):
            if not r.ok or not r.data:
                return done(None)
            DECODER.submit(lambda: decode(r.data))
        net_obj.get_raw(url, got)
    return fetch


def _load_scaled(path, wh, cached=False):
    """A picture for a list cell: the list draws it at its own size, so on a desktop other than 2560 x 1440 it is decoded at its
    size times the factor (`wh`, from blocks/scale.py). A loader that does not take a size gives the picture as it is."""
    if wh:
        try:
            return LoadPixmap(path, cached=cached, size=_eSize(*wh))
        except TypeError:
            pass
    return LoadPixmap(path, cached=cached)


def make_fetch_png(net_obj):
    """The bytes of a PNG through twisted, a file in /tmp (the box's RAM disk), a pixmap, the file deleted at once: `done(pixmap or None)`."""
    def fetch(url, done):
        def decode(data):
            _counter[0] += 1
            path = "%s/dreamhub-tv-qr-%d.png" % (TMP, _counter[0] % 4)
            pixmap = None
            try:
                with open(path, "wb") as f:
                    f.write(data)
                pixmap = LoadPixmap(path, cached=False)
            except Exception:
                pixmap = None
            finally:
                try:
                    os.remove(path)
                except OSError:
                    pass
            done(pixmap)

        def got(r):
            if not r.ok or not r.data:
                return done(None)
            DECODER.submit(lambda: decode(r.data))
        net_obj.get_raw(url, got)
    return fetch


_NAV_CACHE = {}  # the marker pictures of the big card (at most 20 small files), loaded once each
_BAND = []


def _band_pixmap():
    """A small translucent dark picture (written once to /tmp, the box's RAM disk) that a card's figure is drawn on."""
    if _BAND and _BAND[0] != scale.factor():
        del _BAND[:]  # another desktop: the picture of the other size goes
    if not _BAND:
        _BAND.append(scale.factor())
        path = "/tmp/dreamhub-tv-band3.png"
        try:
            if not os.path.exists(path):
                import struct
                import zlib

                def chunk(t, d):
                    c = struct.pack(">I", len(d)) + t + d
                    return c + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
                row = b"\x00" + b"\x1c\x22\x2b\xd8" * 270  # 270 x 34, the size it is drawn at: no scaling needed
                png = b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", 270, 34, 8, 6, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(row * 34)) + chunk(b"IEND", b"")
                with open(path, "wb") as f:
                    f.write(png)
            _BAND.append(_load_scaled(path, scale.size(270, 34) if scale.scaled() else None))
        except Exception:
            _BAND.append(None)
    return _BAND[1]


_TILE = {}


def _picture_path(name):
    """A picture that sits beside the modules, in the variant made for this desktop when there is one (blocks/scale.py)."""
    here = os.path.dirname(os.path.abspath(__file__))
    path = os.path.join(here, scale.picture(name))
    return path if os.path.exists(path) else os.path.join(here, name)


def _tile_pixmap(name="tile_apps.png"):
    """A rounded tile picture (src/tile_*.png, made by dev/make_rings.py), loaded once: the Apps tile, the *Heute Abend* card."""
    key = (name, scale.factor())  # a picture of another desktop's size is another picture (the skin can change while enigma2 runs)
    if key not in _TILE:
        for old in [k for k in _TILE if k[0] == name]:
            del _TILE[old]  # never two sizes of the same picture in memory
        try:
            path = _picture_path(name)
            wh = None
            if scale.scaled() and "@" not in os.path.basename(path):  # a picture with no variant for this desktop: decoded at its size times the factor
                with open(path, "rb") as f:
                    wh = scale.scaled_image_size(f.read(32))
            _TILE[key] = _load_scaled(path, wh, cached=True)
        except Exception:
            _TILE[key] = None
    return _TILE[key]


_LATER = []  # timers that must outlive the screen that started them (switching pages)


def _page_name(d):
    t = d.get("titles")
    if t:
        return _s(t.get(_language()) or t.get("en") or d.get("title", ""))
    return words(d.get("title", ""))


def ask_search(session, page, on_cancel=None):
    """The title search (F-065): the box's own on-screen keyboard (the number keys type as in every enigma2 text field); the text goes to the page."""
    try:
        from Screens.VirtualKeyBoard import VirtualKeyBoard
    except ImportError:
        return

    def done(text=None):
        if text is not None and not page.closed:
            page.search(text if isinstance(text, type(u"")) else text.decode("utf-8", "replace"))
        elif text is None and on_cancel is not None:
            on_cancel()  # the keyboard was cancelled: nothing was asked for
    # Python 2: the keyboard hands both to eLabel.setText, which takes byte strings only; a `unicode` query crashed enigma2 on the first letter (F-100)
    session.openWithCallback(guarded(done), VirtualKeyBoard, title=_s(_("Search")), text=_s(page.query or u""))


def open_settings(session, net_obj):
    """The last entry of every MENU list: the DreamHub settings page of this TV."""
    def got(r):
        pages = (r.data or {}).get("pages") if r.ok else None
        for d in pages or []:
            if pagetable.kind_of(d) == "settings":
                session.open(TVScreen, "settings", net_obj, d, dict((x.get("id"), x) for x in pages))
                return
    net_obj.pages(got)


def notices_pending():
    """enigma2's own queued notices (the first-start messages of the box, a restart question): the wizard never goes over them.
    The queue has had two shapes: the list `Notifications.notifications` (older images) and `Notifications.notificationQueue.queue`
    (newer ones, the DM One's included); the notice on screen is `current_notifications`. Any of them with an entry is a notice; a name
    the image does not have is simply not asked."""
    try:
        from Tools import Notifications
    except Exception:
        return False
    queue = getattr(Notifications, "notificationQueue", None)
    for owner, name in ((Notifications, "notifications"), (queue, "queue"), (Notifications, "current_notifications")):
        try:
            if owner is not None and len(getattr(owner, name, None) or ()) > 0:
                return True
        except Exception:
            continue
    return False


def _stop_audio(session):
    """The song of the music page ends and the channel that was on comes back (webplay.py plays a song without the movie player)."""
    try:
        try:
            from .webplay import stop_audio
        except ImportError:  # a throw-away copy (DreamHubTVDev<N>) has no webplay of its own: the real plugin's holds the channel to go back to
            from Plugins.Extensions.DreamHub.webplay import stop_audio
        stop_audio(session)
    except Exception as e:
        print("[DreamHubTV] the music could not be stopped: %r" % (e,))


def _seekable(seeker):
    """False when the box's player says the song cannot jump (`isCurrentlySeekable` is 0); a player that does not say is asked to try."""
    try:
        flag = seeker.isCurrentlySeekable()
    except Exception:
        return True
    print("[DreamHubTV] the song is seekable: %r" % (flag,))
    return bool(flag)


def _run_transport(session, commands):
    """Pause, continue and seek of a song on the box's player (webplay.py plays it without the movie player's screen). Returns False when a
    seek was asked and the source cannot seek (the page then takes the time bar back), else True."""
    ok = True
    try:
        service = session.nav.getCurrentService()
        pauser = service.pause() if service is not None else None
        seeker = service.seek() if service is not None else None
        for c in commands:
            if c == "pause" and pauser is not None:
                pauser.pause()
            elif c == "resume" and pauser is not None:
                pauser.unpause()
            elif isinstance(c, tuple) and c[0] == "seek":
                if seeker is None or not _seekable(seeker):
                    ok = False  # an mp3 stream of a media server cannot jump (found on the One): the page says so
                else:
                    seeker.seekTo(int(c[1]) * 90)  # pts: a 90 kHz clock
    except Exception as e:
        print("[DreamHubTV] the music transport failed: %r" % (e,))
        ok = False
    return ok


def open_timers(session, begin, name):
    """The box's own timer list with the planned recording the Start tile shows chosen (EXIT comes back to the start page). When the
    timer cannot be found in it, or the list cannot be steered, the list simply opens as it is."""
    try:
        from Screens.TimerEdit import TimerEditList
    except Exception as e:
        print("[DreamHubTV] the box's timer list is not there: %r" % (e,))
        return
    try:
        session.open(TimerEditList)
        screen = session.current_dialog
        for i, entry in enumerate(getattr(screen, "list", None) or []):
            t = entry[0]
            if int(getattr(t, "begin", 0)) == int(begin) and (not name or facts.native(getattr(t, "name", "")) == name):
                screen["timerlist"].instance.moveSelectionTo(i)
                screen.updateState()
                break
    except Exception as e:
        print("[DreamHubTV] the timer list could not be steered: %r" % (e,))


def _renderer_of(source):
    """The widget behind a list source: the source feeds a converter, the converter the renderer (the Listbox), which owns `instance`."""
    el = source
    for _ in range(4):
        if getattr(el, "instance", None) is not None:
            return el
        down = getattr(el, "downstream_elements", None)
        if not down:
            break
        el = down[0]
    return None


class TVScreen(Screen):
    """kind: menu, home, tonight, mediathek, settings, music, photos or ext (an extension's month)."""
    _closed = True  # until __init__ says otherwise, and again when enigma2 has torn the screen down: a late picture then finds it closed

    def __init__(self, session, kind="menu", net_obj=None, descriptor=None, pages=None, pushed=False, search=False):
        self.kind = kind
        self._search_first = search  # opened by *Search* on the start page: the keyboard comes up at once
        self.pushed = pushed  # opened over another page (a start tile, More): no menu bar, EXIT closes
        self.pages = pages or {}  # the descriptors of tv/pages (the start page opens the *tonight* page from them)
        self.net = net_obj or make_net()
        self.descriptor = descriptor or {}
        self._library = self.descriptor  # the Library's descriptor as the backend gave it (the folder screen reads another source)
        if kind == "folders" and self.descriptor.get("id") == "mediathek":
            self.descriptor = dict(self.descriptor, source=folders_page.SOURCE)
        self._leaving = False  # a swap of the Library's two screens is on its way: held arrows change where it goes, nothing else is taken
        self._handoff = None  # the swap's destination while it is on its way (F1, R3-B3)
        self._redirect = None  # a built screen that must hand over to another kind when it starts (a held key changed the destination)
        self._started = False
        blocks = pagetable.blocks_for(kind)
        self.skin = common.compose("DreamHubTV_" + kind, blocks, skin_info())
        Screen.__init__(self, session)
        ensure_observer(session)
        self._closed = False
        self._rev = None
        self._last_draw = 0.0
        self._pending = None  # (timer, connection) of a draw that is waiting for its turn
        # every widget the blocks name, so the skin finds all of them
        for b in blocks:
            for w in _widgets_of(b):
                if w in SOURCES:
                    self[w] = List([])
                elif w in PIXMAPS:
                    self[w] = Pixmap()
                else:
                    self[w] = Label("")
        for w in common.KEY_WIDGETS + ("status", "fb_title"):
            self[w] = Label("")
        self.pools = _make_pools(self, blocks)
        self._panel_screen = None  # the open filter panel (a screen of its own over this one)
        self._tg_rows = None  # the cards the *Heute Abend* grid shows
        self.setTitle(_s(self._title()))
        self["fb_title"].setText(_s(self._title()))
        self.page = self._make_page()
        self.wizard = None
        if kind in ("home", "settings") and not pushed:  # the first-start wizard: the start page starts it when it is due, the settings reopen it
            self.wizard = onboarding.Wizard(self.net, self.refresh, busy=notices_pending, on_finish=self._wizard_done, translate=tr)
        if self._search_first and self.kind == "mediathek":
            self.page.want_search = True
        h = dict((a, (lambda a=a: self.page.key(a))) for a in keys.PAGES[pagetable.KEYS_PAGE[kind]] if not a.startswith("digit"))
        if kind in ("mediathek", "folders"):
            h = dict((a, (lambda a=a: self._library_key(a))) for a in h)
        h["digit"] = lambda n: self.page.key("digit%d" % n)
        h["back"] = self._back
        if "menu" in h and kind not in ("mediathek", "recordings", "folders"):
            h["menu"] = self._page_menu  # a page without an item menu: the keys, then the settings
        if "blue" in h and kind not in ("mediathek", "boxes", "recordings", "folders"):
            h["blue"] = self._page_menu  # BLUE is *More* on every page (the Mediathek's own list, the boxes' bouquet key aside)
        self.bar_pills = []
        self.nav_focus = False  # the focus is on the header row (UP from the top of a page)
        self.nav_cursor = 0
        if kind != "menu" and not pushed:
            for a in ("up", "down", "left", "right", "ok", "back"):  # the header row takes these while it has the focus
                if a in h:
                    h[a] = self._nav_wrap(a, h[a])
            if "digit" in h:
                h["digit"] = self._digit
        bound = common.bindings(pagetable.KEYS_PAGE[kind], h)
        extra = pagetable.KEYS_EXTRA.get(kind)  # music and photos: the keys change when an album is open
        if extra is not None:
            h2 = dict((a, (lambda a=a: self.page.key(a))) for a in keys.PAGES[extra] if not a.startswith("digit"))
            h2["back"] = self._back
            for k, fn in common.bindings(extra, h2).items():
                bound.setdefault(k, fn)
        self["actions"] = ActionMap(CONTEXTS, bound, -1)
        self._guard = memguard.Guard() if kind == "photos" else None
        self._shown = None  # the picture on screen (photos)
        self._preview_saved = {}  # the channel the person watched before a preview (boxes)
        self._dwell = None  # the timer of the preview
        self._cover_ref = None  # the cover on screen or on its way (music)
        self._cover_gen = 0  # bumped whenever the cover is dropped: an answer of an older request is not drawn (A4)
        self._cover_seen = None  # the cover the page named at its last change (see _watch_cover)
        self._cover_timer = None
        self._np_album = None  # music: the open album's arrangement (cover, text, time bar) is on screen (None: not drawn yet)
        self._hold_timer = None  # the Mediathek's first paint waits for its first posters at most this long
        self._preview_key = None  # the title whose detail the preview line shows (the Mediathek)
        self._preview_timer = None
        self._timer, self._conn = None, None
        self.onClose.append(self._closing)
        self.onLayoutFinish.append(self._start)

    def _nav_wrap(self, action, fn):
        def run():
            if self.nav_focus:
                return self._nav_key(action)
            if action == "up" and self._can_focus_nav():
                self.nav_focus = True
                self.nav_cursor = navigation.index_of(self.descriptor.get("id")) or 0
                return self.refresh()
            return fn()
        return run

    def _library_key(self, action):
        """A key of one of the Library's two screens: the page may answer it with a swap to the other screen (B-5)."""
        if self._leaving:
            return self._retarget(action)
        self.page.key(action)
        self._take_swap()

    def _take_swap(self):
        """The page asks for the Library's other screen (a key, or a fresh entry on an empty first tab that falls through to *Aufnahmen*)."""
        tab = getattr(self.page, "swap", None)
        if tab and not self._leaving:
            self._leaving = True
            kept = visitstate.capture(self.page) if self.kind == "folders" else self._library.get("visit")  # the folder the visit stood in
            self._handoff = {"tab": tab, "tabs": list(getattr(self.page, "tabs", None) or []), "visit": kept, "new": None, "done": False}
            self._hand_over()

    def _library_target(self, tab, kept):
        target = dict(self._library, start_tab=tab, focus_tabs=True)
        if getattr(self.page, "swap_fresh", False):  # a fresh entry that found *Aufnahmen* empty goes on to the next tab with content (K4)
            target["fall"], target["focus_tabs"] = True, False
        if kept:
            target["visit"] = kept
        return target

    def _hand_over(self):
        h = self._handoff
        h["kind"] = "folders" if h["tab"] == "recordings" else "mediathek"
        h["target"] = self._library_target(h["tab"], h["visit"])
        self._replace(h["kind"], h["target"], getattr(self.page, "descriptors", None) or self.pages, self.pushed, h)

    def _retarget(self, action):
        """Arrows held while the swap is on its way move its destination along the tab row (a reversal included, bounded by the row); OK and
        every other key are dropped, never replayed on the new screen (F1, R3-B3)."""
        h = self._handoff
        if h is None or h["done"] or action not in ("left", "right") or h["tab"] not in h["tabs"]:
            return
        i = h["tabs"].index(h["tab"]) + (1 if action == "right" else -1)
        if not 0 <= i < len(h["tabs"]):
            return
        h["tab"] = h["tabs"][i]
        h["kind"] = "folders" if h["tab"] == "recordings" else "mediathek"
        h["target"] = self._library_target(h["tab"], h["visit"])
        if h["new"] is not None:  # the screen is built already: it is turned to the new destination, or hands over when it starts
            h["new"].retarget(h["kind"], h["target"])

    def retarget(self, kind, target):
        if self._started or self._closed:
            return
        if kind != self.kind:
            self._redirect = (kind, target)
            return
        self._redirect = None
        self.descriptor = dict(target, source=folders_page.SOURCE) if kind == "folders" else target
        self._library = target
        getattr(self.page, "preselect", lambda tab: None)(target.get("start_tab"))

    def _can_focus_nav(self):
        """The one rule of the header row (E1): UP reaches it from the first entry of every page of the row. A page that shows a
        state (empty, offline) has nothing to move in, so it is at the top; a page without `at_top` has no list above the first
        entry; an open dialog or context menu keeps the key."""
        p = self.page
        if self.pushed or navigation.index_of(self.descriptor.get("id")) is None:
            return False
        if getattr(p, "menu", None) is not None or getattr(p, "dialog", None) is not None:
            return False
        at_top = getattr(p, "at_top", None)
        if getattr(p, "state", None) is not None:
            # Nothing to move in, so the page is at the top; but the Mediathek's tab row comes first (an empty tab must
            # not hide the other tabs: UP reaches the tabs, the next UP the header)
            return bool(at_top()) if self.kind in ("mediathek", "folders") and at_top is not None else True
        return True if at_top is None else bool(at_top())

    def _nav_key(self, action):
        pages = navigation.pages()
        if action == "left":
            self.nav_cursor = max(0, self.nav_cursor - 1)
        elif action == "right":
            self.nav_cursor = min(len(pages) - 1, self.nav_cursor + 1)
        elif action in ("down", "back"):
            self.nav_focus = False
        elif action == "ok":
            self.nav_focus = False
            self._go(pages[self.nav_cursor])
            return
        self.refresh()

    def _digit(self, n):
        if self._leaving:  # a swap of the Library's two screens is on its way: only held arrows retarget it (N-01)
            return
        pages = navigation.pages()
        if navigation.index_of(self.descriptor.get("id")) is not None and 1 <= n <= len(pages):
            self.nav_focus = False
            self._go(pages[n - 1])

    def _go(self, target):
        """Another page of the header row: this screen closes and the other opens in its place."""
        if self._leaving:
            return
        if target.get("id") == self.descriptor.get("id"):
            self.refresh()
            return
        self._swap(target)

    def _swap(self, target):
        kind = pagetable.entry_kind(target)
        if kind is None or kind == "menu":
            return
        # the menu holds the descriptors of every page (the start page opens *Heute Abend* from them), its own `pages` is empty
        pages = getattr(self.page, "descriptors", None) or self.pages
        self._replace(kind, target, pages)

    def _replace(self, kind, target, pages, pushed=False, handoff=None):
        """Another screen in this one's place, without the TV picture between the two. The new screen is built while this one is still
        on the glass (building the skin takes 0.3 to 0.6 s on the box: opened after the close, that was the picture of the channel flashing
        up at every switch) and is queued behind the close (DreamOS runs a dialog executed while a close is pending as soon as it is done)."""
        session, net_obj = self.session, self.net
        try:
            new = session.instantiateDialog(TVScreen, kind, net_obj, target, pages, pushed) if pushed else session.instantiateDialog(TVScreen, kind, net_obj, target, pages)
            execute = session.execDialog
        except AttributeError:  # an image without the two calls: the plain way, open it a moment after this one is gone
            new = execute = None
        if new is not None:
            new.e2internal_is_dialog = False
            if handoff is not None:
                handoff["new"] = new
            self.close()
            execute(new, isTmp=True)
            return
        self.close()
        holder = []

        def later():
            if holder:
                _LATER.remove(holder[0])
            want_kind, want_target = kind, target
            if handoff is not None:  # a held key may have moved the destination since
                handoff["done"] = True
                want_kind, want_target = handoff["kind"], handoff["target"]
            session.open(TVScreen, want_kind, net_obj, want_target, pages, True) if pushed else session.open(TVScreen, want_kind, net_obj, want_target, pages)
        holder.append(_timer(later, 40, repeat=False))
        _LATER.append(holder[0])

    def _nav_pills(self):
        if self.kind == "menu" or self.pushed:
            return [], 0
        pills, cur = navigation.pills(self.descriptor.get("id"), lambda d: _page_name(d))
        return [(_s(n),) for n, in pills], cur

    def _tint(self, name, colour):
        """The text colour of a label (the pills of the bar change theirs); a screen without it is left alone."""
        try:
            self[name].instance.setForegroundColor(e2skin.parseColor(colour))
        except Exception:
            pass

    def _put(self, name, slot, grow=0):
        """Move one of the rounded boxes of the bar under the pill of `slot` (`grow` pixels bigger on every side)."""
        try:
            w = self[name]
            w.instance.move(ePoint(layout.pill_x(slot) - grow, layout.PILL_Y - grow))
            w.instance.resize(eSize(layout.PILL_W + 2 * grow, layout.PILL_H + 2 * grow))
            w.show()
        except Exception:
            pass

    def _draw_bar(self, pills, cur, focus):
        """The menu bar as the mock: the labels, the current page filled, the cursor with a white ring."""
        n = min(len(pills), layout.PILL_SLOTS)
        for k in range(layout.PILL_SLOTS):
            w = "pill%d" % k
            try:
                if k < n:
                    self[w].setText(pills[k][0])
                    self._tint(w, "#07121f" if k == cur else ("#ffffff" if focus == k else "#9BA4AE"))
                else:
                    self[w].setText("")
            except KeyError:
                return
        for w in ("pill_on", "pill_dark", "pill_ring"):
            try:
                self[w].hide()
            except Exception:
                pass
        if not n:
            return
        self._put("pill_on", cur)
        if focus is not None:
            self._put("pill_ring", focus, layout.RING)
            if focus != cur:
                self._put("pill_dark", focus)

    def _watch_now(self, ref):
        """The running programme: switch to its channel and leave the evening page, so the picture is what is on the TV."""
        try:
            from enigma import eServiceReference
            self.session.nav.playService(eServiceReference(_s(ref)))
        except Exception as e:
            print("[DreamHubTV] switching the channel failed: %r" % (e,))
            return
        self.close()

    def _page_menu(self):
        if getattr(self.page, "dialog", None) is not None or getattr(self.page, "state", None) is not None:
            return
        entries = common.page_menu_entries()
        if self.kind == "settings":
            entries = entries[:1] + [common.PHONE_ENTRY] + ([] if onboarding.STATE["enabled"] is False else [common.SETUP_ENTRY])  # the server may have the wizard off
        elif self.kind == "home":  # Music and Photos open from the Start page, not from the menu bar; the evening, the planned recordings and the phone code are here too (F-063, F-058)
            entries[0:0] = [("search", "Search")] + common.extra_entries(navigation.extras()) + [("tonight", "TV picks for today"), ("timers", "Planned recordings")]
        d = dialogblock.Dialog.choice("DreamHub", [m for _, m in entries])
        ids = [i for i, _ in entries]

        def done(result):
            if result is None or result[0] != dialogblock.OK:
                return
            if ids[result[1]] == "settings":
                open_settings(self.session, self.net)
            elif ids[result[1]] == "setup" and self.wizard is not None:
                self.wizard.start(reopen=True)
            elif ids[result[1]] == "phone":
                self.page.dialog = dialogblock.Dialog.phone_default(self.net)  # the page hands it to the screen like its own dialogs
                self.page._changed()
            elif ids[result[1]] == "timers":
                open_timers(self.session, 0, "")
            elif ids[result[1]] == "search":
                d = (getattr(self.page, "descriptors", None) or {}).get("mediathek")
                if d is not None:
                    self._open_page(d, search=True)
            elif ids[result[1]] == "tonight":
                d = (getattr(self.page, "descriptors", None) or {}).get("tonight")
                if d is not None:
                    self._open_page(d)
            elif ids[result[1]].startswith(common.PAGE_PREFIX):
                d = navigation.page(ids[result[1]][len(common.PAGE_PREFIX):])
                if d is not None:
                    self._open_page(d)
            else:
                self.page.key("help")
        self.session.openWithCallback(guarded(done), TVDialog, d)

    def _back(self):
        """EXIT closes an open context menu first (found on the box in S1.4: it closed the whole screen), then the screen."""
        up = getattr(self.page, "can_go_up", None)
        if getattr(self.page, "menu", None) is not None or (up is not None and up()):
            self.page.key("back")
        elif self.kind == "home" and navigation.FLAGS["confirm_exit"] and getattr(self.page, "dialog", None) is None:
            # the setting *ask before quitting*: EXIT on the start page asks first
            def done(result):
                if result is not None and result[0] == dialogblock.OK:
                    self.close()
            self.session.openWithCallback(guarded(done), TVDialog, dialogblock.Dialog.confirm("Quit DreamHub TV?"))
        elif self.kind != "home" and self._to_start():
            pass  # EXIT on another page of the header row goes to the start page; only there it ends the plugin
        else:
            self.close()

    def _to_start(self):
        """Another page of the menu bar: go to the start page (an app's page goes back to the Apps page). False when this is not
        one of them (a hook's screen, a page opened over another)."""
        if self.pushed or navigation.index_of(self.descriptor.get("id")) is None:
            return False
        want = "apps" if navigation.is_app(self.descriptor.get("id")) else "home"
        for d in navigation.pages():
            if d.get("id") == want:
                self._swap(d)
                return True
        return False

    def _title(self):
        if self.kind == "menu":
            return _("DreamHub")
        if self.kind in ("ext", "switch", "extlist"):  # an extension names its page in several languages
            return _s(extensionpage.title_for(self.descriptor, _language()))
        return texts.text(self.descriptor.get("title", ""), tr) or _("DreamHub")

    def _make_page(self):
        if self.kind == "menu":
            return pagetable.PAGES["menu"](self.net, self.refresh, can_open=_can_open)
        if self.kind == "home":
            return pagetable.PAGES["home"](self.net, self.descriptor, self.pages, self.refresh, translate=tr, guard=memguard.Guard(), lang=_language())
        if self.kind == "mediathek":
            return pagetable.PAGES["mediathek"](self.net, self.descriptor, memguard.Guard(), make_fetch_image(self.net), self.refresh, translate=tr)
        if self.kind == "tonight":
            return pagetable.PAGES["tonight"](self.net, self.descriptor, self.refresh)
        if self.kind == "music":
            return pagetable.PAGES["music"](self.net, self.descriptor, self.refresh, translate=tr)
        if self.kind == "photos":
            return pagetable.PAGES["photos"](self.net, self.descriptor, self.refresh, translate=tr)
        if self.kind == "boxes":
            return pagetable.PAGES["boxes"](self.net, self.descriptor, self.refresh, play=lambda url, title: play_url(self.session, url, title), translate=tr,
                                               preview=lambda url, title: preview_url(self.session, self._preview_saved, url, title))
        if self.kind in ("ext", "switch", "apps", "extlist", "recordings", "folders"):
            return pagetable.PAGES[self.kind](self.net, self.descriptor, self.refresh, lang=_language(), translate=tr)
        return pagetable.PAGES["settings"](self.net, self.descriptor, self.refresh, tr)

    def _set_logo(self):
        """The logo in the menu bar (the PNG next to this file; a screen without the bar has no such widget)."""
        try:
            pm = LoadPixmap(os.path.join(os.path.dirname(os.path.abspath(__file__)), "logo.png"), cached=True)
            if pm is not None:
                self["logo"].instance.setPixmap(pm)
        except Exception:
            pass

    @guarded
    def _start(self):
        if self._redirect is not None:  # a held key moved the destination of the swap that built this screen: hand over at once
            kind, target = self._redirect
            self._redirect = None
            self._started = True
            self._replace(kind, target, self.pages, self.pushed)
            return
        self._started = True
        # Two steps: the skin is drawn first, the page (its requests, the first cards) a moment later
        self._set_logo()
        if START_DELAY_MS > 0 and self.kind == "mediathek":
            self._first = _timer(self._start_page, START_DELAY_MS, repeat=False)
        else:
            self._start_page()

    def _start_page(self):
        self._first = None
        if self._closed:
            return
        if self.kind == "folders":
            visitstate.start(self.page, self._library.get("visit"))  # a swap back into the folder the visit left
        else:
            self.page.start()
            if self.wizard is not None and self.kind == "home":
                self.wizard.start()
        if self.kind in ("mediathek", "folders"):
            self._read_tabs()
        # the music page counts the time of the song: once a second (the memory check of the others is every 5 s)
        self._timer, self._conn = _timer(self._tick, 1000 if self.kind == "music" else memguard.CHECK_EVERY * 1000)
        self.refresh()

    def _read_tabs(self):
        """F2: the tab row is asked again when the screen opens, so a tab hidden (or shown) in the web is followed without reopening the plugin."""
        if self.descriptor.get("id") != "mediathek":  # the Discover page (a screen of its own) has its own one-tab row
            return

        def got(r):
            tabs = navigation.tabs_of(r.data) if r.ok else None
            if tabs and not self._closed:
                navigation.set_tabs(tabs)
                kept = self.descriptor.get("put_back")  # a tile that names a hidden tab shows it for this visit (D5)
                if kept and kept not in tabs:
                    tabs = startblock._with_tab(tabs, kept)
                self._library = dict(self._library, tabs=list(tabs))
                self.page.set_tabs(tabs)
                self._take_swap()  # *Aufnahmen* hidden under the folder screen, or all that is left under the grid: the other screen opens now
                self.refresh()
        self.net.pages(got)

    def _tick(self):
        if self.kind == "music":  # follow the box's player, draw only the time bar and the two times (not the whole page each second)
            p = self.page
            p.sync_position(_player_position(self.session))
            if p.mode == "album" and p.queue.active:
                self._draw_nowplaying()
            return
        if self._guard is not None:  # photos: the window of pictures follows the memory rules
            self.page.apply_memory(self._guard.check(held=len(self.page.pictures)))
        self.page.tick()
        if self.wizard is not None:
            self.wizard.tick()

    def _wizard_done(self, applied):
        """The wizard ended. What it saved (the start tiles, the tabs, the text size) is read again: the start page is built anew."""
        if self._closed or not applied:
            return
        if self.kind == "home":
            self._replace("home", self.descriptor, self.pages)
        else:
            self.page.start()

    # --- drawing ---
    def refresh(self):
        """The page changed. A burst of changes (pictures arriving one after the other) is drawn once per
        REDRAW_GAP: setting the whole list again for every picture made the GUI timer 200 ms late (S1.4)."""
        if self._closed:
            return
        if self.kind == "mediathek" and not self._leaving and getattr(self.page, "swap", None):
            self._take_swap()
        self._watch_cover()  # at once: the painting may wait for REDRAW_GAP, a picture on its way must not
        if getattr(self.page, "state", None) is not None:
            self._clear_cover()  # a state shows no cover and no side text of the row it replaced, also before it is painted (F1, R1-02)
        wait = self._last_draw + REDRAW_GAP - time.time()
        if wait <= 0:
            self._redraw()
        elif self._pending is None:
            self._pending = _timer(self._redraw_later, int(wait * 1000) + 1, repeat=False)

    def _watch_cover(self):
        """A page change that moves the cover (another row, another tab, a state) ends the cover's generation at once, before it is
        painted: the dwell on its way and any answer in flight are dead, and the next drawing loads the cover again, also
        when the same row is selected afterwards (A5r, review A4)."""
        f = getattr(self.page, "cover_ref", None)
        if f is None:
            return
        ref = f()
        if ref == self._cover_seen:
            return
        self._cover_seen = ref
        self._cover_gen += 1
        self._cover_ref = None
        self._hide_cover()  # the picture of the row left is not wanted on the next one, not even for the time of a held redraw (F1, R1-01)
        if self._cover_timer is not None:
            self._cover_timer[0].stop()
            self._cover_timer = None

    def _redraw_later(self):
        self._pending = None
        self._redraw()

    def _redraw(self):
        if self._closed:
            return
        self._last_draw = time.time()
        p = self.page
        labels = p.colour_labels(tr)
        common.draw_keys(self, labels, _s)
        state = getattr(p, "state", None)
        self["status"].setText(_s(self._status_line()))
        try:
            pills, cur = self._nav_pills()
            focus = self.nav_focus and bool(pills)
            self.bar_pills = pills  # (the labels the bar shows: what the tests read)
            self._draw_bar(pills, cur, self.nav_cursor if focus else None)
        except KeyError:
            pass
        if state is not None and self.kind == "mediathek" and getattr(p, "menu", None) is not None:
            # An open menu comes before the empty-state paint: BLUE on an empty grid (Discover, settings) takes the keys, so it must be
            # seen. The state comes back when the menu is dismissed (F1, R3-B1).
            state = None
        if state is not None:
            if self.kind == "home":
                for w in ("hero_title", "hero_sub", "hero_play", "hero_open", "hero_src", "hero_keys", "focus_title", "focus_text", "evening", "row_a"):
                    self[w].setText("")
                for w in ("hero_box", "hero_focus"):
                    self[w].hide()
                self._hero_nav_picture(None)
            self._clear_lists()
            self._clear_cover()
            if self.kind == "mediathek":  # the title of the last result must not stay above an empty state (F-112)
                self["preview_title"].setText("")
                self["preview_facts"].setText("")
                _show_rating(self, "preview", u"")
            self["state_title"].setText(_s(state.title(tr)))
            self["state_text"].setText(_s(state.text(tr)))
            self._draw_state_tabs()
        else:
            self["state_title"].setText("")
            self["state_text"].setText("")
            getattr(self, "_draw_" + self.kind)()
        d = p.take_dialog() if hasattr(p, "take_dialog") else None
        if d is not None:
            self.session.openWithCallback(dialog_result(p, d), TVDialog, d)
        elif self.wizard is not None:
            wd = self.wizard.take_dialog()
            if wd is not None:
                self.session.openWithCallback(dialog_result(self.wizard, wd), TVDialog, wd)
        if self.kind in ("menu", "home", "apps") and p.state is None:
            chosen = p.take_open()
            if chosen is not None:
                if self.kind in ("menu", "apps"):
                    self._swap(chosen)  # the sign-in screen is not left behind: EXIT on the start page ends the plugin; an app replaces the Apps page (EXIT comes back to it)
                else:
                    self._open_page(chosen)
        if self.kind == "home":
            native = p.take_native()
            if native is not None and native[0] == "timers":
                open_timers(self.session, native[1], native[2])
        if self.kind == "tonight" and hasattr(p, "take_native"):
            native = p.take_native()
            if native is not None and native[0] == "zap":
                self._watch_now(native[1])
        if self.kind == "mediathek" and p.take_search():
            # A Mediathek opened by *Search* on the start page has no menu bar: cancelling its first keyboard goes back to
            # the start page instead of leaving a bare Mediathek (owner's finding 2026-12-10).
            first, self._search_first = self._search_first, False
            ask_search(self.session, p, self.close if first and not p.query else None)
        if self.kind == "mediathek" and p.take_settings():
            open_settings(self.session, self.net)
        if self.kind in ("mediathek", "folders"):
            chosen = p.take_page()
            if chosen is not None:
                taker = getattr(p, "take_page_search", None)
                search = bool(taker and taker())
                self._open_page(self._library if search else chosen, search=search)  # the Library's own descriptor, not the folder screen's source
        if self.kind in ("mediathek", "home"):
            dt = p.take_detail()
            if dt is not None:
                self.session.open(TVSeries if dt.is_series() else TVDetail, dt, self.net)

    def _status_line(self):
        p = self.page
        parts = [p.status_line(tr)]
        note = getattr(p, "note", None)
        if note is not None:
            parts.append(note.title(tr))
        return "   |   ".join(x for x in parts if x)

    KEEP_LISTS = ()

    def _fit_grid(self, panel_open):
        """While the filter panel is open the grid has fewer columns (the panel covers the end side); the cards keep their place in the list."""
        g = self.page.grid
        cols = layout.GRID_PANEL_COLUMNS if panel_open else grid.COLUMNS
        if g.columns == cols:
            return
        g.columns = cols
        w = layout.GRID_PANEL_W if panel_open else layout.GRID_GRID_W
        try:
            lb = _renderer_of(self["grid"])
            if lb is not None:
                lb.instance.resize(eSize(w, layout.GRID_GRID_H))
        except Exception as e:
            print("[DreamHubTV] fit_grid failed: %r" % (e,))
        g.rev += 1

    def _set_tabs(self, rows, cur, focused, ring=None):
        """The tab row as rounded chips: the open tab filled, a ring while the row has the focus."""
        focused = focused and not getattr(self, "nav_focus", False)  # the header row has the keys: no ring on a tab at the same time
        self.pools["tabs"].draw([(_s(n),) for n, in rows], current=cur if rows else None, cursor=(cur if ring is None else ring) if focused and rows else None)

    def _draw_state_tabs(self):
        p = self.page
        if self.kind in ("mediathek", "folders"):
            rows, cur = p.tab_rows(tr)
            # while search results show no tab is the open one; UP still lands on the row, so the ring sits on the tab LEFT / RIGHT would leave from
            ring = p.tab if cur is None and getattr(p, "query", None) else None
            self._set_tabs(rows, cur, p.on_tabs, ring)
        elif self.kind == "boxes":
            rows, cur = p.tab_rows(tr) if p.mode != "boxes" and p.box is not None else ([], 0)
            self._set_tabs(rows, cur, p.on_tabs)

    def _hide_cover(self):
        try:
            self["cover"].hide()
        except (AttributeError, KeyError):
            pass

    def _clear_cover(self):
        """A state (error, empty, loading) shows no picture and no text of the row it replaced: the dwell stops, answers on their way
        are dead (a new generation), the cover is hidden and the side text is empty. The next row draw loads the cover again."""
        self._cover_gen += 1
        self._cover_ref = None
        if self._cover_timer is not None:
            self._cover_timer[0].stop()
            self._cover_timer = None
        self._hide_cover()
        if self.kind in ("recordings", "folders", "music", "photos", "tonight", "boxes", "extlist"):
            for w in ("side_title", "side_text"):
                try:
                    self[w].setText("")
                except (AttributeError, KeyError):
                    pass

    def _clear_lists(self):
        for pool in getattr(self, "pools", {}).values():
            pool.hide()
        for w in SOURCES:
            if w in self.KEEP_LISTS:
                continue
            try:
                self[w].setList([])
            except (KeyError, AttributeError):
                pass
        self._rev = None

    def _draw_menu(self):
        t = self.page.tiles
        self["tiles"].setList([(self._tile_name(x),) for x in t.tiles])
        self["tiles"].setIndex(t.cursor)
        self["tile_hint"].setText(_s(t.hint(tr)))

    @staticmethod
    def _tile_name(tile):
        if tile.titles:
            return _s(tile.titles.get(_language()) or tile.titles.get("en") or tile.title)
        return words(tile.title)

    def _draw_home(self):
        """Start page B: the big card, the tiles of the column, the row *New* with its pictures, one line about the card."""
        p = self.page
        zone = p.zone()
        hero = p.hero_lines(tr)
        welcome = p.welcome_lines(tr)  # a fresh install: the card says where to start, nothing in it can be opened
        for w in ("hero_box", "hero_focus"):  # the card is always there, the white ring behind it shows the cursor
            shown = (hero is not None or welcome is not None) and (w == "hero_box" or (zone == startblock.HERO and hero is not None))
            self[w].show() if shown else self[w].hide()
        self._hero_picture(hero is not None and p.pix.get(-1))
        title, sub, play, opn = hero if hero is not None else (welcome[0], welcome[1], "", "") if welcome else ("", "", "", "")
        for w, text in (("hero_title", title), ("hero_sub", sub), ("hero_play", play), ("hero_open", opn)):
            self[w].setText(_s(text))
            if w in ("hero_play", "hero_open"):  # a button is a coloured block: without its label (first paint, a fresh install) it stays hidden (F-091)
                self[w].show() if text else self[w].hide()
        self["hero_src"].setText(_s(p.hero_sources(tr)))
        self["hero_keys"].setText(_s(p.hero_keys(tr)))
        self._hero_nav_picture(p.hero_nav_state())
        grid_tiles = p.grid_tiles()  # more than three tiles: the 2 x 3 grid, else the column
        self.pools["start_tiles"].hide() if grid_tiles else self.pools["start_grid"].hide()
        self.pools["start_grid" if grid_tiles else "start_tiles"].draw([(a, b) for a, b, _c in p.tile_rows(tr)], cursor=p.tile_index() if zone == startblock.TILES else None)
        self["row_a"].setText(_s(p.row_title(tr)))
        if p.rev != self._rev:
            band = _band_pixmap()  # the dark foot behind a figure (progress, time): readable on a light poster too
            self["grid"].setList([(_s(a), pm, _s(b), pm2, band if b else None, _s(ph)) for a, pm, b, pm2, ph in p.cells(tr)])
            self._rev = p.rev
        self["grid"].setIndex(p.index())
        self._grid_ring(zone == startblock.NEW)  # one white ring on the page: the card's only while the cursor is in the row
        title, text = p.side(tr)
        self["focus_title"].setText("")  # the card's title is under its poster already: the foot line only repeated it and ran over the captions (seen on the One, 2026-11-27)
        self["focus_text"].setText(_s("  |  ".join(l for l in text.split("\n") if l) if text else ""))
        self["evening"].setText(_s(p.evening))
        for cell, kind, ref in p.wants()[:6]:  # a few at a time: each arrival draws again and asks for the next
            p.asked(cell)
            if kind == "poster":
                make_fetch_image(self.net)(cell, self.net.poster_url(ref, p.poster_w), lambda pm, cell=cell: self._board_picture(cell, pm))
            else:
                path = picon_path(ref)
                if path:
                    DECODER.submit(lambda cell=cell, path=path: self._board_picon(cell, path))

    def _grid_ring(self, on):
        """Show or hide the selection ring of the start page's card row (the native list draws it on the current card whether or not the cursor is there).
        The list's source feeds a converter that feeds the renderer: the renderers are found down the chain (seen on the One, 2026-11-27)."""
        def walk(el, depth=0):
            for r in list(getattr(el, "downstream_elements", None) or []):
                inst = getattr(r, "instance", None)
                if inst is not None:
                    inst.setSelectionEnable(1 if on else 0)
                if depth < 4:
                    walk(r, depth + 1)
        try:
            walk(self["grid"])
        except Exception as e:
            print("[DreamHubTV] grid ring failed: %r" % (e,))

    def _hero_nav_picture(self, state):
        """The marker under the big card's top line: round arrows and one dot per continue card (state = (n, i) or None for one card)."""
        try:
            inst = self["hero_navpic"].instance
            if state is None:
                inst.hide()
                return
            key = "hnav_%d_%d" % state
            pm = _NAV_CACHE.get(key)
            if pm is None:
                pm = _NAV_CACHE[key] = LoadPixmap(os.path.join(common.PLUGIN_DIR, key + ".png"), cached=True)
            inst.setPixmap(pm)
            inst.show()
        except Exception as e:
            print("[DreamHubTV] hero marker failed: %r" % (e,))

    def _hero_picture(self, pm):
        """The poster of the continue card inside the big card (a picture the page holds under the cell -1)."""
        try:
            inst = self["hero_pic"].instance
            if pm:
                inst.setPixmap(pm)
                inst.show()
            else:
                inst.hide()
        except Exception:
            pass

    def _board_picture(self, cell, pixmap):
        if pixmap is not None and not self._closed and self.page is not None:
            self.page.put(cell, pixmap)

    def _board_picon(self, cell, path):
        if self._closed or self.page is None:
            return
        try:
            pm = LoadPixmap(path, cached=False, size=eSize(170, 102) if scale.factor() < 1.0 else _eSize(170, 102))
        except Exception:
            pm = None
        self._board_picture(cell, pm)

    def _draw_list(self):
        p = self.page
        self["seasons"].setText(_s(p.heading(tr)))
        L = p.list
        q = getattr(p, "queue", None)
        sig = (L.rev, q.index if q is not None else None, (q.active, q.paused) if q is not None else None)  # the playing mark moves with the queue (F-096) and follows pause and stop
        if sig != self._rev:
            self["list"].setList([(_s(a), _s(b)) for a, b in p.rows(tr)])
            self._rev = sig
        self["list"].setIndex(L.cursor)
        t, x = p.side(tr)
        self["side_title"].setText(_s(t))
        self["side_text"].setText(_s(x))

    def _tonight_arrange(self, mode):
        """*TV picks for today* has two arrangements of the same widgets: the time line (the text box beside the list, the small channel logo under it)
        and the grid (the detail strip under the cards). Done once per change of the view."""
        if getattr(self, "_tonight_mode", None) == mode:
            return
        self._tonight_mode = mode
        L = layout
        if mode == "grid":
            self._np_move("side_panel", L.MARGIN, L.TG_STRIP_Y, L.W - 2 * L.MARGIN, L.TG_STRIP_H)
            self._np_move("side_title", L.MARGIN + 30, L.TG_STRIP_Y + 14, L.W - 2 * L.MARGIN - 60, 56)
            self._np_move("side_text", L.MARGIN + 30, L.TG_STRIP_Y + 74, L.W - 2 * L.MARGIN - 60, L.TG_STRIP_H - 88)
        else:
            self._np_move("side_panel", L.LISTDETAIL_RPANEL_X, L.LISTDETAIL_RPANEL_Y, L.LISTDETAIL_RPANEL_W, L.LISTDETAIL_RPANEL_H)
            self._np_move("side_title", L.LISTDETAIL_SIDE_TITLE_X, L.LISTDETAIL_SIDE_TITLE_Y, L.LISTDETAIL_SIDE_TITLE_W, L.TONIGHT_TITLE_H)
            self._np_move("side_text", L.LISTDETAIL_SIDE_TEXT_X, L.TONIGHT_TEXT_Y, L.LISTDETAIL_SIDE_TEXT_W, L.TONIGHT_TEXT_H)
            self._np_move("cover", L.COVER_COVER_X, L.TONIGHT_LOGO_Y, L.TONIGHT_LOGO_SIZE, L.TONIGHT_LOGO_SIZE)

    def _draw_tonight(self):
        """The time line (the list with the side text and the logo of the channel under the cursor) or the grid of cards; the two views are chips."""
        p = self.page
        self._set_tabs(*p.tab_rows(tr), focused=False)
        grid = p.view == "grid"
        self["list_panel"].hide() if grid else self["list_panel"].show()
        if not grid:
            self["side_panel"].show()
        if grid:
            self["seasons"].setText(_s(p.heading(tr)))
            self["list"].setList([])
            self._rev = None
            self._tonight_arrange("grid")
            self["side_panel"].show()
            t, x = p.strip(tr)  # the detail strip: what the card under the cursor is
            self["side_title"].setText(_s(t))
            self["side_text"].setText(_s(x))
            self["cover"].hide()
            self._cover_ref = None
            tile = _tile_pixmap("tile_tonight.png")
            rows = [(_s(a), _s(b), tile) for a, b in p.grid_all(tr)]
            if self._tg_rows != rows:
                self["tgrid"].setList(rows)
                self._tg_rows = rows
            self["tgrid"].setIndex(p.grid_index())
            return
        if self._tg_rows:  # the time line again: the cards go
            self["tgrid"].setList([])
            self._tg_rows = None

        self._draw_list()
        self._tonight_arrange("line")
        ref = self.page.service_ref() if self.page.state is None else None
        if ref == self._cover_ref:
            return
        self._cover_ref = ref
        path = picon_path(ref) if ref else None
        if path is None:
            self["cover"].hide()
            return
        try:
            pm = LoadPixmap(path, cached=False)
        except Exception:
            pm = None
        if pm is not None and self["cover"].instance is not None:
            self["cover"].instance.setPixmap(pm)
            self["cover"].show()
    def _draw_views(self):
        """The views of a page as the tab chips (the open one filled) and what is set as chips next to them (Music, Photos); nothing while a list of songs or pictures is open."""
        p = self.page
        shown = p.mode in ("albums", "year", "month", "all")
        if not shown:
            self.pools["tabs"].hide()
            self.pools["active"].hide()
            return
        rows, cur = p.tab_rows(tr)
        self._set_tabs(rows, cur, False)
        self.pools["active"].draw([(_s(label),) for _, label in p.active_filters(tr)], all_current=True)

    def _np_move(self, name, x, y, w=None, h=None):
        try:
            inst = self[name].instance
            inst.move(ePoint(x, y))
            if w is not None:
                inst.resize(eSize(w, h))
        except Exception:
            pass

    def _np_arrange(self, album):
        """The open album: the cover top left of the right panel, the song and artist beside it, the time bar and the keys under them;
        the list of albums: the cover and the text where the list / detail pair has them. Done once per change."""
        if album == self._np_album:
            return
        self._np_album = album
        L = layout
        if album:
            self._np_move("cover", L.NOWPLAYING_COVER_X, L.NOWPLAYING_COVER_Y)
            self._np_move("side_title", L.NOWPLAYING_TITLE_X, L.NOWPLAYING_TITLE_Y, L.NOWPLAYING_TITLE_W, L.NOWPLAYING_TITLE_H)
            self._np_move("side_text", L.NOWPLAYING_TEXT_X, L.NOWPLAYING_TEXT_Y, L.NOWPLAYING_TEXT_W, L.NOWPLAYING_TEXT_H)
        else:
            self._np_move("cover", L.COVER_COVER_X, L.COVER_COVER_Y)
            self._np_move("side_title", L.LISTDETAIL_SIDE_TITLE_X, L.LISTDETAIL_SIDE_TITLE_Y, L.LISTDETAIL_SIDE_TITLE_W, L.LISTDETAIL_SIDE_TITLE_H)
            self._np_move("side_text", L.LISTDETAIL_SIDE_TEXT_X, L.LISTDETAIL_SIDE_TEXT_Y, L.LISTDETAIL_SIDE_TEXT_W, L.LISTDETAIL_SIDE_TEXT_H)
        for w in nowplayingblock.WIDGETS:
            try:
                self[w].show() if album else self[w].hide()
            except Exception:
                pass

    def _draw_nowplaying(self):
        p = self.page
        album = p.mode == "album"
        self._np_arrange(album)
        if not album:
            return
        pct, elapsed, total = p.now_playing()
        full = layout.NOWPLAYING_BAR_W
        width = nowplayingblock.bar_width(full, pct)
        try:
            if width > 0:
                self["np_fill"].instance.resize(eSize(width, layout.NOWPLAYING_BAR_H))
                self["np_fill"].show()
            else:
                self["np_fill"].hide()
        except Exception:
            pass
        self["np_elapsed"].setText(_s(elapsed))
        self["np_total"].setText(_s(total))
        self["np_hint"].setText(_s(p.hint_text(tr)))

    def _draw_music(self):
        """The albums or the songs (the song's time as a bar) and the cover of the album."""
        self._draw_list()
        self._draw_views()
        self._draw_nowplaying()
        if self.page.take_stop():
            _stop_audio(self.session)  # the music stopped (or the person left the songs): the song ends, the channel comes back
        else:
            cmds = self.page.take_transport()
            if cmds:
                if not _run_transport(self.session, cmds):
                    self.page.seek_failed()
        ref = self.page.cover_ref()
        if ref != self._cover_ref:
            self._cover_ref = ref
            if self._cover_timer is not None:
                self._cover_timer[0].stop()
                self._cover_timer = None
            if ref is None:
                self["cover"].hide()
            else:
                self._cover_timer = _timer(lambda gen=self._cover_gen: self._load_cover(ref, gen), COVER_DWELL_MS, repeat=False)

    def _load_cover(self, ref, gen):
        self._cover_timer = None
        if self._closed or ref != self._cover_ref or gen != self._cover_gen:  # the generation of the moment the dwell was scheduled (A5r)
            return
        alts = list(self.page.cover_alts(ref)) if self.kind == "folders" and hasattr(self.page, "cover_alts") else []

        def fetch(addr, rest):
            def done(pixmap):
                if self._closed or ref != self._cover_ref or gen != self._cover_gen:
                    return  # the cursor moved on or the page closed while the picture was on its way (R2, L-02): nothing is drawn
                if pixmap is None and self.kind == "folders":
                    if rest:
                        return fetch(rest[0], rest[1:])  # R2 (L-01): the own cover did not come: the poster of the entry, then the placeholder
                    pixmap = _tile_pixmap("ph_poster.png")
                if pixmap is not None and self["cover"].instance is not None:
                    self["cover"].instance.setPixmap(pixmap)
                    self["cover"].show()
            url = self.net.image_url(addr)
            if url is not None:
                make_fetch_image(self.net)(0, url, done)
            elif rest:
                fetch(rest[0], rest[1:])
        fetch(ref, alts)

    def _draw_boxes(self):
        self._draw_list()
        p = self.page
        # the tabs of an open box, as pills (blue while the focus is on them)
        rows, cur = p.tab_rows(tr) if p.mode != "boxes" and p.box is not None and p.mode != "day" else ([], 0)
        self._set_tabs(rows, cur, p.on_tabs)
        # the picture of the box shows in the live list only; elsewhere an empty area hides it
        try:
            self["pig_cover"].hide() if p.mode == "live" else self["pig_cover"].show()
        except (AttributeError, KeyError):
            pass
        # the poster of the recording under the cursor, after the cursor rested
        ref = p.cover_ref()
        if ref != self._cover_ref:
            self._cover_ref = ref
            if self._cover_timer is not None:
                self._cover_timer[0].stop()
                self._cover_timer = None
            try:
                self["cover"].hide()
            except AttributeError:
                pass
            if ref is not None:
                self._cover_timer = _timer(lambda gen=self._cover_gen: self._load_cover(ref, gen), COVER_DWELL_MS, repeat=False)
        if self._dwell is not None:
            self._dwell[0].stop()
            self._dwell = None
        if p.want_preview() is not None:
            self._dwell = _timer(self._dwelled, PREVIEW_DWELL_MS, repeat=False)
        else:
            p.stop_preview()

    def _dwelled(self):
        self._dwell = None
        if not self._closed and self.page is not None:
            self.page.dwell()  # the albums or the songs, the song's time in the status line

    def _draw_photos(self):
        p = self.page
        if p.mode == "show":
            self.pools["tabs"].hide()
            self.pools["active"].hide()
        else:
            self._draw_views()
        if p.mode != "show":
            if self._shown is not None:
                self._shown = None
                self["photo"].hide()
                self["caption"].setText("")
            self._slideshow_chrome(True)
            self._draw_list()
            self._draw_photo_cover()
            return
        # one album: the picture over the whole screen, no list, no panels and no bar (found on the box in U7)
        self._slideshow_chrome(False)
        if self._cover_ref is not None:
            self._cover_ref = None
            try:
                self["cover"].hide()
            except (AttributeError, KeyError):
                pass
        self["list"].setList([])
        self._rev = None
        self["seasons"].setText("")
        self["side_title"].setText("")
        self["side_text"].setText("")
        t, c = p.side(tr)
        self["caption"].setText(_s(c or t))
        data = p.picture()
        if data is not None and data is not self._shown:
            self._shown = data
            self._decode_photo(data)

    def _draw_photo_cover(self):
        """The album's own picture in the side panel, fetched after the cursor rested (one picture, never a window of them)."""
        ref = self.page.cover_ref()
        if ref == self._cover_ref:
            return
        self._cover_ref = ref
        if self._cover_timer is not None:
            self._cover_timer[0].stop()
            self._cover_timer = None
        try:
            self["cover"].hide()
        except (AttributeError, KeyError):
            return
        if ref is not None:
            self._cover_timer = _timer(lambda gen=self._cover_gen: self._load_photo_cover(ref, gen), COVER_DWELL_MS, repeat=False)

    def _load_photo_cover(self, ref, gen):
        self._cover_timer = None
        if self._closed or ref != self._cover_ref or gen != self._cover_gen:
            return

        def got(r):
            data = r.data if r.ok else None
            if not isinstance(data, bytes) or not 0 < len(data) <= 400000 or self._closed or ref != self._cover_ref or gen != self._cover_gen or self["cover"].instance is None:
                return
            _counter[0] += 1
            path = "%s/dreamhub-tv-cover-%d.jpg" % (TMP, _counter[0] % 4)
            try:
                with open(path, "wb") as f:
                    f.write(data)
                pm = LoadPixmap(path, cached=False)
            except Exception:
                pm = None
            finally:
                try:
                    os.remove(path)
                except OSError:
                    pass
            if pm is not None and not self._closed and ref == self._cover_ref and gen == self._cover_gen:
                self["cover"].instance.setPixmap(pm)
                self["cover"].show()
        self.net.photo_cover(ref, got)

    def _slideshow_chrome(self, on):
        """The panels, the logo and the bar's pills and boxes are hidden while a picture fills the screen."""
        names = ["list_panel", "side_panel", "logo", "pill_on", "pill_dark", "pill_ring"] + ["pill%d" % k for k in range(layout.PILL_SLOTS)]
        try:
            self["photo_back"].show() if not on else self["photo_back"].hide()
        except Exception:
            pass
        for w in names:
            try:
                if on:
                    if w in ("list_panel", "side_panel", "logo") or w.startswith("pill") and w[4:].isdigit():
                        self[w].show()
                else:
                    self[w].hide()
            except Exception:
                pass

    def _decode_photo(self, data):
        def decode():
            if self._closed or self._shown is not data or self["photo"].instance is None:
                return
            _counter[0] += 1
            path = "%s/dreamhub-tv-photo-%d.jpg" % (TMP, _counter[0] % 4)
            try:
                with open(path, "wb") as f:
                    f.write(data)
                pm = LoadPixmap(path, cached=False)
            except Exception:
                pm = None
            finally:
                try:
                    os.remove(path)
                except OSError:
                    pass
            if pm is not None:
                self["photo"].instance.setPixmap(pm)
                self["photo"].show()
        DECODER.submit(decode)

    def _draw_ext(self):
        p = self.page
        self["month_title"].setText(_s(u"%s   %s" % (facts.text(p.heading(tr)), facts.text(p.month_heading(tr)))))
        rows = [tuple(_s(n) for n in p.weekday_names(tr))]
        for week in p.weeks():
            rows.append(tuple(_s(self._day_text(c)) for c in week))
        sig = tuple(rows)
        if sig != self._rev:
            self["weeks"].setList(rows)
            self._rev = sig
        self._put_day_ring(p.weeks())
        t, x = p.side(tr)
        self["side_title"].setText(_s(t))
        self["side_text"].setText(_s(x))

    def _put_day_ring(self, weeks):
        """The chosen day: one rounded accent box moved under its cell of the grid (a list cell cannot round)."""
        try:
            w = self["day_ring"]
            for r, week in enumerate(weeks):
                for c, cell in enumerate(week):
                    if cell.selected:
                        x = layout.MONTH_WEEKS_X + c * layout.MONTH_WEEKS_E2_POS_X + (layout.MONTH_WEEKS_E2_SIZE_W - layout.MONTH_DAY_W) // 2
                        y = layout.MONTH_WEEKS_Y + (r + 1) * layout.MONTH_WEEKS_ITEM_H + (layout.MONTH_WEEKS_E2_SIZE_H - layout.MONTH_DAY_H) // 2
                        w.instance.move(ePoint(x, y))
                        w.show()
                        return
            w.hide()
        except Exception:
            pass

    @staticmethod
    def _day_text(c):
        """The day number; `[12]` is the chosen day, `*` marks today, `+` a day with events (ASCII only: no glyph risk on the box)."""
        if not c.in_month:
            return ""
        t = ("%d" % c.date.day) + ("+" if c.count else "") + ("*" if c.today else "")
        return "[%s]" % t if c.selected else t

    def _draw_recordings(self):
        self._set_tabs(*self.page.tab_rows(tr), focused=getattr(self.page, "on_tabs", False))
        self._draw_list()
        # the cover file of the recording under the cursor, after the cursor rested (one picture at a time)
        ref = self.page.cover_ref()
        if ref != self._cover_ref:
            self._cover_ref = ref
            self._cover_gen += 1  # R2 (L-02): a picture on its way for the row left is dead whichever path got us here
            if self._cover_timer is not None:
                self._cover_timer[0].stop()
                self._cover_timer = None
            self._recs_fb_shown = False
            try:
                self["cover"].hide()
            except (AttributeError, KeyError):
                pass
            if ref is not None:
                L = layout
                self._np_move("cover", L.RECS_COVER_X, L.RECS_COVER_Y, L.RECS_COVER_W, L.RECS_COVER_H)  # a poster's shape, not the album's square
                self._cover_timer = _timer(lambda gen=self._cover_gen: self._load_cover(ref, gen), COVER_DWELL_MS, repeat=False)
        self._recs_fallback(ref)

    def _recs_fallback(self, ref):
        """L1 (D7): a recording with no picture shows the designed placeholder in the pane's one picture widget (never a second picture)."""
        fb = getattr(self.page, "cover_fallback", None)
        want = ref is None and fb is not None and fb()
        if want == getattr(self, "_recs_fb_shown", False):
            return
        self._recs_fb_shown = want
        try:
            if want:
                L = layout
                self._np_move("cover", L.RECS_COVER_X, L.RECS_COVER_Y, L.RECS_COVER_W, L.RECS_COVER_H)
                pm = _tile_pixmap("ph_poster.png")
                if pm is not None and self["cover"].instance is not None:
                    self["cover"].instance.setPixmap(pm)
                    self["cover"].show()
            else:
                self["cover"].hide()
        except (AttributeError, KeyError):
            pass

    def _draw_folders(self):
        self._draw_recordings()

    def _draw_extlist(self):
        """An extension's list or figures: the rows left, the chosen row's text right (the listdetail block)."""
        self._draw_list()

    def _draw_apps(self):
        tile = _tile_pixmap()
        rows = [(_s(a), _s(b), "", _s(a[:1].upper()), tile) for a, b, _c in self.page.rows(tr)]
        sig = tuple(rows)
        if sig != self._rev:
            self["apps"].setList(rows)
            self._rev = sig
        self["apps"].setIndex(self.page.apps.cursor)

    def _draw_switch(self):
        """The two panels of the mock: the switch (name, state box with the ring, the change, the hint) and its figures."""
        p = self.page
        head = _page_name(navigation.page("apps") or {"id": "apps", "title": "tv.page.apps"})
        if isinstance(head, bytes):
            head = head.decode("utf-8")
        self["switch_title"].setText(_s(u"%s  \u203a  %s" % (head, facts.text(p.heading(tr)))))
        v = p.view(tr)
        names = ("sw_panel_l", "sw_panel_r", "sw_cap_l", "sw_name", "sw_arrow_l", "sw_ring", "sw_state", "sw_arrow_r", "sw_change", "sw_hint", "sw_cap_r")
        try:
            self["photo_back"].show() if not on else self["photo_back"].hide()
        except Exception:
            pass
        for w in names:
            try:
                self[w].show() if v else self[w].hide()
            except Exception:
                pass
        if v:
            self["sw_cap_l"].setText(_s(v["caption"].upper()))
            self["sw_cap_r"].setText(_s(v["measures_caption"].upper()))
            self["sw_name"].setText(_s(v["name"]))
            self["sw_state"].setText(_s(v["state"]))
            self["sw_arrow_l"].setText(_s(u"\u2039") if v["editable"] else "")
            self["sw_arrow_r"].setText(_s(u"\u203a") if v["editable"] else "")
            self["sw_change"].setText(_s(v["change"]))
            self["sw_hint"].setText(_s(v["hint"]))
        for i in range(6):
            m = v["measures"][i] if v and i < len(v["measures"]) else None
            self["mv%d" % i].setText(_s(m[1]) if m else "")
            self["ml%d" % i].setText(_s(m[0]) if m else "")
        self["switch_line"].setText("" if v else _s(p.line(tr)))

    def _draw_settings(self):
        rows = self.page.display(tr)
        top, shown = self.page.window(rows)
        sig = (len(rows), top, self.page.list.rev if self.page.list is not None else 0, id(self.page.list))  # a list read again starts at rev 0 again: its identity tells it apart (G2)
        if sig != self._rev:
            self["settings"].setList([(_s(a), _s(b)) for a, b in shown])
            self._rev = sig
        if self.page.list is not None:  # not loaded yet (found on the box in S2.4: the exception aborted enigma2)
            self["settings"].setIndex(self.page.list.cursor - top)

    def _draw_mediathek(self):
        p = self.page
        g = p.grid
        rows, cur = p.tab_rows(tr)
        self._set_tabs(rows, cur, p.on_tabs, p.tab if cur is None and getattr(p, "query", None) else None)  # blue while the focus is on the tab row; no tab is open under search results, the ring sits where LEFT / RIGHT would leave from (G5)
        panel_open = isinstance(p.menu, filterbar.FilterPanel)
        if panel_open:
            self.pools["active"].hide()  # the panel covers that corner and shows the values itself
        else:
            self.pools["active"].draw([(_s(label),) for _, label in p.active_filters(tr)], all_current=True)  # what is set, as filled chips
        t, line = p.preview(tr)
        self["preview_title"].setText(_s(t))
        self["preview_facts"].setText(_s(line))
        _show_rating(self, "preview", p.preview_rating())
        key = p.preview_key()
        if key != self._preview_key:  # the cursor moved: ask for the detail once it has rested
            self._preview_key = key
            if self._preview_timer is not None:
                self._preview_timer[0].stop()
                self._preview_timer = None
            if key is not None:
                self._preview_timer = _timer(lambda: self._load_preview(key), COVER_DWELL_MS, repeat=False)
        panel = p.menu if isinstance(p.menu, filterbar.FilterPanel) else None
        if panel is not None:  # the panel is a screen of its own over this one: the grid stays, with the columns that fit beside it
            self._fit_grid(True)
            if self._panel_screen is None:
                self._panel_screen = True
                dlg = open_over(self.session, guarded(self._panel_closed), TVFilterPanel, p, self)
                if dlg is not None:
                    self._panel_screen = dlg
            elif self._panel_screen is not True:
                self._panel_screen.draw()  # the count of titles came in: the green key says it
        if p.menu is not None and panel is None:
            # the context menu is a short list drawn in place of the grid (found on the box in S1.4: it was modelled, never drawn)
            self["grid"].setList([])
            self["textlist"].setList([(_s(x), "") for x in p.menu.labels(tr)])
            self["textlist"].setIndex(p.menu.cursor)
            self._rev = None
            return
        if p.holding():  # the first paint waits for the first posters (at most HOLD_MS), then the grid comes in one go
            if self._hold_timer is None:
                self._hold_timer = _timer(self._hold_over, p.HOLD_MS, repeat=False)
            if self._rev is not None:  # what the list showed before (another tab) goes now
                self["grid"].setList([])
                self["textlist"].setList([])
                self._rev = None
            return
        if self._hold_timer is not None:
            self._hold_timer[0].stop()
            self._hold_timer = None
        if g.rev != self._rev:
            if g.text_only:
                self["grid"].setList([])
                self["textlist"].setList([(_s(a), _s(b)) for a, b in g.text_rows()])
            else:
                self["textlist"].setList([])
                ph = _tile_pixmap("ph_poster.png")  # a card with no poster yet (or at all): the placeholder picture over its title tile
                self["grid"].setList([(_s(a), pm if pm is not None or not d else ph, _s(b), _s(c), _s(d)) for a, pm, b, c, d in g.grid_rows()])
            self._rev = g.rev
        self["textlist" if g.text_only else "grid"].setIndex(g.cursor)

    def _panel_closed(self, *_):
        """The filter panel is gone: the grid takes its columns back."""
        self._panel_screen = None
        if not self._closed:
            self._fit_grid(False)
            self.refresh()

    def _hold_over(self):
        self._hold_timer = None
        if not self._closed:
            self.page.release_hold()

    def _load_preview(self, key):
        self._preview_timer = None
        if not self._closed and key == self._preview_key:
            self.page.preview_load(key)

    # --- opening and closing ---
    def _open_page(self, descriptor, search=False):
        kind = pagetable.entry_kind(descriptor, search)
        if kind is None or kind == "menu":
            return
        pages = getattr(self.page, "descriptors", None) or self.pages
        self.session.open(TVScreen, kind, self.net, descriptor, pages, True, **({"search": True} if search else {}))  # over this page: no menu bar, EXIT comes back

    def _closing(self):
        self._closed = True
        DECODER.clear()
        if getattr(self, "_first", None) is not None:
            self._first[0].stop()
            self._first = None
        if self._pending is not None:
            self._pending[0].stop()
            self._pending = None
        if self._dwell is not None:
            self._dwell[0].stop()
            self._dwell = None
        if self._cover_timer is not None:
            self._cover_timer[0].stop()
            self._cover_timer = None
        if self._hold_timer is not None:
            self._hold_timer[0].stop()
            self._hold_timer = None
        if self._preview_timer is not None:
            self._preview_timer[0].stop()
            self._preview_timer = None
        if self._timer is not None:
            self._timer.stop()
        self._timer, self._conn = None, None
        if self.wizard is not None:
            self.wizard.close()
        try:
            self.page.close()
            if self.kind == "music" and self.page.take_stop():
                _stop_audio(self.session)
            self.page._on_change = None  # the page holds the screen's refresh: break the cycle, so no full collection is needed
        except Exception:
            pass
        for w in SOURCES:
            try:
                self[w].setList([])
            except (KeyError, AttributeError):
                pass
        self.page = None


def _can_open(descriptor):
    """The menu lists the pages this plugin can draw."""
    return pagetable.kind_of(descriptor) not in (None, "menu")


class _Ops(object):
    """The few enigma2 calls the chips block needs (blocks/chips.py)."""
    @staticmethod
    def color(css):
        return e2skin.parseColor(css)

    @staticmethod
    def point(x, y):
        return ePoint(x, y)

    @staticmethod
    def size(w, h):
        return eSize(w, h)

    @staticmethod
    def text(t):
        return _s(t)


def _show_rating(screen, prefix, rating):
    """A star picture (src/star.png) and the number after it, or nothing when the title has no rating (`prefix`: the `<prefix>_star` and
    `<prefix>_rating` widgets). The skin fonts have no star glyph, so it is a picture."""
    star, number = screen[prefix + "_star"], screen[prefix + "_rating"]
    if not rating:
        star.hide()
        number.hide()
        return
    if not getattr(screen, "_star_set_" + prefix, False):
        setattr(screen, "_star_set_" + prefix, True)
        try:
            pm = LoadPixmap(os.path.join(os.path.dirname(os.path.abspath(__file__)), "star.png"), cached=True)
            if pm is not None:
                star.instance.setPixmap(pm)
        except Exception:
            pass
    number.setText(_s(rating))
    star.show()
    number.show()


def _make_pools(screen, blocks):
    """{key of chips.SPECS: Chips} for the pools among the screen's blocks."""
    out = {}
    for key, make in chipsblock.SPECS.items():
        spec = make()
        if "chips_" + spec.name in blocks:
            out[key] = chipsblock.Chips(spec, lambda n: screen[n], _Ops)
    return out


def _widgets_of(block):
    """The widget names of a block (the model module's WIDGETS)."""
    return BLOCK_MODULES[block].WIDGETS


class TVDialog(Screen):
    """A dialog over the screen (a message, the plan preview, the PIN pad)."""

    def __init__(self, session, model):
        self.skin = common.compose("DreamHubTVDialog", ("dialog",), skin_info())
        Screen.__init__(self, session)
        self.model = model
        for w in dialogblock.WIDGETS + common.KEY_WIDGETS + ("status", "fb_title"):
            self[w] = List([]) if w in SOURCES else (Pixmap() if w in PIXMAPS else Label(""))
        h = dict((a, (lambda a=a: self._key(a))) for a in keys.PAGES["dialog"] if not a.startswith("digit"))
        h["digit"] = lambda n: self._key("digit%d" % n)
        self["actions"] = ActionMap(CONTEXTS, common.bindings("dialog", h), -1)
        self._count = None
        self._closed_dialog = False
        self.onClose.append(self._dialog_gone)
        if model.kind == "countdown":
            self._count = _timer(self._second, 1000)
            self.onClose.append(self._stop_count)
        self._poller = None
        if getattr(model, "poll", None) is not None:  # the pairing dialog of the wizard asks every two seconds whether a phone answered
            model.wake = self._wake
            model.redraw = self._refresh
            self._poller = _timer(lambda: model.poll(model), 2000)
            self.onClose.append(self._stop_poll)
        self.onLayoutFinish.append(self.draw)

    def _dialog_gone(self):
        self._closed_dialog = True

    def _second(self):
        res = self.model.tick()
        if res is not None:
            self.close(res)
        else:
            self.draw()

    def _refresh(self):
        """The model changed from outside (the pairing code ran out): take its picture away and draw the new words."""
        if not self._closed_dialog:
            if getattr(self.model, "state", None) == "expired":
                self._hide_qr()
            self.draw()

    def _wake(self):
        """The model got its result from outside (a phone sent the right code): close with it."""
        if not self._closed_dialog and self.model.result is not None:
            self.close(self.model.result)

    def _stop_poll(self):
        if self._poller is not None:
            self._poller[0].stop()
            self._poller = None

    def _stop_count(self):
        if self._count is not None:
            self._count[0].stop()
            self._count = None

    def _key(self, action):
        res = self.model.key(action)
        if res is not None:
            self.close(res)
        else:
            self.draw()

    @guarded
    def draw(self):
        """Draws the dialog. A body that fails to draw is never confirmed: the model is marked `undrawn` (its confirm keys do nothing, its
        confirm button is gone, a countdown does not run out) and the dialog says it could not show the preview; cancel still works (T4a-01).
        A marked dialog is unlocked only by a later draw that converted EVERY line of the preview (not just the visible window) and drew the
        body without error; scrolling a broken line out of sight does not unlock it (U4a-01)."""
        m = self.model
        try:
            if m.undrawn:
                self._convert_lines(m.lines if m.kind == "choice" else m._all())  # raises while any line is still broken
                m.undrawn = False  # tentatively: the draw below puts it back when it fails
            self._draw_body()
        except Exception:
            m.undrawn = True
            try:
                import traceback
                traceback.print_exc()
            except Exception:
                pass
            self._draw_undrawn()

    def _convert_lines(self, source):
        """The text of each line for the widgets (and the key column of a help): (lines, keycol). Raises when a line cannot be formatted."""
        lines = []
        keycol = []
        for line in source:
            if isinstance(line, dialogblock.Fmt):
                lines.append(_s(line.text(tr)))
            elif isinstance(line, (tuple, list)):  # the help: key names in their own column, what they do beside it
                keycol.append(words(line[0]) if line[0] in ("ARROWS", "UP") else _s(line[0]))
                lines.append(words(line[1]))
            else:
                lines.append(words(line))
        return lines, keycol

    def _draw_undrawn(self):
        m = self.model
        try:
            m.focus = "red"
            self["dialog_keys"].setText("")
            self["dialog_text"].setText(words("The preview could not be shown."))
            self["dialog_input"].setText("")
            self["dialog_strip"].setText("")
            self._draw_buttons()
            common.draw_keys(self, {"red": words(m.red) if m.red else "", "green": ""})
        except Exception:
            pass

    def _draw_body(self):
        m = self.model
        title = words(m.title)
        if m.kind == "countdown":
            title = title % m.left
        if m.scrolls():
            title = _s(u"%s   %s" % (title.decode("utf-8") if isinstance(title, bytes) else title, m.more_text()))  # where the list stands; str again for setTitle on Python 2
        self.setTitle(title)
        self["fb_title"].setText(title)
        self["dialog_title"].setText(title)
        self._phone_code()  # first: the state of this attempt is set before the lines below are collected from it
        if m.kind == "choice":  # a list with the row bar, like the other lists of the box
            self["dialog_list"].setList([(words(x),) for x in m.lines])
            self["dialog_list"].setIndex(m.cursor)
            lines, keycol = [], []
        else:
            lines, keycol = self._convert_lines(m.shown())
        self["dialog_keys"].setText("\n".join(keycol))
        self._text_column(bool(keycol), m.kind == "qr")
        self["dialog_text"].setText("\n".join(lines))
        self["dialog_input"].setText(_s(m.input_text()))
        self["dialog_strip"].setText(words(m.strip_text()))
        self._draw_buttons()
        common.draw_keys(self, {"red": words(m.red) if m.red else "", "green": words(m.green) if m.green else ""})
        self._fit()

    def _draw_buttons(self):
        """The buttons of a question under the text: the one OK presses is white with dark text, the other dark with light text."""
        m = self.model
        btns = m.buttons()
        for n, name in enumerate(("dialog_btn_a", "dialog_btn_b")):
            try:
                w = self[name]
                if n >= len(btns):
                    w.hide()
                    continue
                key, label = btns[n]
                w.setText(words(label))
                on = (m.focus == key)
                w.instance.setBackgroundColor(e2skin.parseColor("#ffffff" if on else "#3a4350"))
                w.instance.setForegroundColor(e2skin.parseColor("#07121f" if on else "#ffffff"))
                w.show()
            except Exception:
                pass

    def _phone_code(self):
        """The phone dialog: the address first (the household's own, or the one the box says a phone can use), then the QR picture
        of exactly that address. What the dialog says follows from what arrived (blocks/dialog.py `phone_state`): looking, the code
        and the address, the address alone when the picture failed, or no scan instruction at all when the box names no address.
        One request per attempt; OK tries again once per press; an answer of an earlier attempt or after the close changes nothing."""
        m = self.model
        if m.kind != "qr":
            self._hide_qr()  # the picture belongs to the phone dialog only
            return
        if getattr(m, "net", None) is None:
            return
        if getattr(m, "retry", False):
            m.retry = False
            m.asked = False
            self._hide_qr()  # never the picture of the attempt before
        if getattr(m, "asked", False):
            return
        m.asked = True
        m.attempt = getattr(m, "attempt", 0) + 1
        mine = m.attempt
        if getattr(m, "pair_path", None) is not None:
            return self._pair_picture(m, mine)
        m.address = m.url  # the household's own address, or none until the box has named one
        m.phone_state("loading")  # no scan instruction and no old error until the picture is there

        def current():
            return not self._closed_dialog and m.attempt == mine

        def failed():
            m.phone_state("nopicture")
            self._hide_qr()
            self.draw()

        def done(pm):
            if not current():
                return
            if pm is None:
                failed()
                return
            try:
                self["dialog_qr"].instance.setPixmap(pm)
                self["dialog_qr"].instance.show()
            except Exception as e:
                print("[DreamHubTV] qr picture failed: %r" % (e,))
                failed()
                return
            m.phone_state("ready")  # only now: the code is on the screen, so the instruction to scan it is true
            self.draw()

        def picture(text):
            # always with the address the dialog names: the picture and the line under it cannot disagree
            make_fetch_png(m.net)(m.net.url(b"/api/v1/qr.png", [("size", 512), ("text", text)]), done)

        if m.url:  # an address of the household's own (the home tile)
            picture(m.url)
            return

        # the box's own address: ask the backend once which one a phone can use (health), name it under the text
        # and encode exactly that one. None (no address to name, or the backend does not answer): no picture, never one of the loopback.
        def address(r):
            if not current():
                return
            a = r.data.get("address") if r.ok and isinstance(r.data, dict) else None
            if not a:
                m.phone_state("noaddress")
                self._hide_qr()
                self.draw()
                return
            m.phone_state("loading", a)  # the address is named now; the instruction waits for the picture
            self.draw()
            picture(a)
        m.net.get(b"/api/v1/health", None, address)

    def _pair_picture(self, m, mine):
        """The QR picture of the pairing page: the backend encodes the pairing address with the code of `attempt` for the box's own address, or for `text` (the household's address)."""
        attempt, base = m.pair_path
        m.phone_state("loading")

        def done(pm):
            if self._closed_dialog or m.attempt != mine or m.state == "expired":
                return
            if pm is None:
                m.phone_state("nopicture")
                self._hide_qr()
                self.draw()
                return
            try:
                self["dialog_qr"].instance.setPixmap(pm)
                self["dialog_qr"].instance.show()
            except Exception as e:
                print("[DreamHubTV] qr picture failed: %r" % (e,))
                m.phone_state("nopicture")
                self._hide_qr()
                self.draw()
                return
            m.phone_state("ready")
            self.draw()
        query = [("size", 512), ("pair", attempt)] + ([("text", base)] if base else [])  # the attempt, never the code
        make_fetch_png(m.net)(m.net.url(b"/api/v1/qr.png", query), done)

    def _hide_qr(self):
        try:
            self["dialog_qr"].instance.hide()
        except Exception:
            pass

    def _text_column(self, beside, qr=False):
        try:
            dx = layout.DIALOG_KEYS_W if beside else 0
            if qr:
                dx = layout.DIALOG_QR + layout.DIALOG_QR_GAP
            self["dialog_text"].instance.move(ePoint(layout.DIALOG_DIALOG_TEXT_X + dx, layout.DIALOG_DIALOG_TEXT_Y))
            self["dialog_text"].instance.resize(eSize(layout.DIALOG_DIALOG_TEXT_W - dx, layout.DIALOG_DIALOG_TEXT_H))
        except Exception:
            pass

    def _fit(self):
        """The panel fits its content (its top stays: the list widget cannot be moved); the PIN dots and strip follow the text."""
        h, body = dialogblock.fit(self.model, translate=words)
        try:
            y = layout.DIALOG_DIALOG_TEXT_Y + body + dialogblock.PIN_GAP
            self["dialog_input"].instance.move(ePoint(layout.DIALOG_DIALOG_INPUT_X, y))
            self["dialog_strip"].instance.move(ePoint(layout.DIALOG_DIALOG_STRIP_X, y + layout.DIALOG_DIALOG_INPUT_H + dialogblock.PIN_GAP))
            self["dialog_panel"].instance.resize(eSize(layout.DIALOG_LBL1_W, h))
            by = layout.DIALOG_LBL1_Y + h - layout.DIALOG_PAD // 2 - layout.DIALOG_BTN_H  # the row of buttons sits at the foot of the panel
            for n, name in enumerate(("dialog_btn_a", "dialog_btn_b")):
                self[name].instance.move(ePoint(layout.DIALOG_DIALOG_TEXT_X + n * (layout.DIALOG_BTN_W + layout.DIALOG_BTN_GAP), by))
        except Exception:
            pass


def open_over(session, callback, cls, *args):
    """Open a screen that lies over the one below it. enigma2 hides the screen below a new one unless the new one is
    a *dialog* (mytest.py: `execEnd(is_dialog)` disables instead of hides): `Session.open` only passes that on when the
    desktop is dimmable, so the dialog is set up here by hand. Without these calls (the tests) it is a plain open."""
    if not (hasattr(session, "instantiateDialog") and hasattr(session, "execDialog")):
        return session.openWithCallback(callback, cls, *args)
    dlg = session.instantiateDialog(cls, *args)
    dlg.e2internal_is_dialog = True
    session.execDialog(dlg, isTmp=True)
    dlg.callback = callback
    return dlg


class TVFilterPanel(Screen):
    """The Mediathek's filter panel (source, status, genre, period, sort) as a screen of its own over the grid: a transparent
    screen with a rounded side panel from the header to the key bar. Its widgets (about 77) are not part of the
    Mediathek's own skin, because every widget costs about 9 ms when a screen opens (ARCHITECTURE.md). The model is
    `page.menu` (filterbar.FilterPanel); the keys go to the page, which applies the values when the panel closes."""
    _closed = True
    IS_DIALOG = True  # the Mediathek below stays on screen (see open_over)

    def __init__(self, session, page, parent=None):  # parent: the Mediathek below (not needed any more, kept for the call)
        blocks = ("filterpanel",) + tuple("chips_fp%d" % g for g in range(layout.FP_ROWS))
        self.skin = common.compose("DreamHubTVPanel", blocks, skin_info(), overlay=True)
        Screen.__init__(self, session)
        self.page = page
        self._closed = False
        for b in blocks:
            for w in _widgets_of(b):
                self[w] = Label("")
        for w in common.KEY_WIDGETS + ("status", "fb_title"):
            self[w] = Label("")
        self.pools = _make_pools(self, blocks)
        h = dict((a, (lambda a=a: self._key(a))) for a in keys.PAGES["grid"] if not a.startswith("digit"))
        h["digit"] = lambda n: None
        h["back"] = lambda: self._key("back")
        self["actions"] = ActionMap(CONTEXTS, common.bindings("grid", h), -1)
        self.onClose.append(self._gone)
        self.onLayoutFinish.append(self.draw)

    def _gone(self):
        self._closed = True

    def _key(self, action):
        if self._closed:
            return
        self.page.key(action)
        if not isinstance(self.page.menu, filterbar.FilterPanel):  # GREEN, EXIT ...: the values are applied, the panel is done
            self.close(None)
        else:
            self.draw()

    @guarded
    def draw(self):
        panel = self.page.menu if isinstance(self.page.menu, filterbar.FilterPanel) else None
        if panel is None or self._closed:
            return
        filterpanelblock.draw(panel, lambda n: self[n], self.pools, tr, _s)
        common.draw_keys(self, self.page.colour_labels(tr), _s)


class TVDetail(Screen):
    """The film page: the detail block and its actions (the page controller is pages/film.py)."""
    _closed = True  # see TVScreen

    def __init__(self, session, model, net_obj):
        self.skin = common.compose("DreamHubTVDetail", ("detail", "chips_db"), skin_info())
        Screen.__init__(self, session)
        ensure_observer(session)
        self.net = net_obj
        blocks = ("detail", "chips_db")
        for b in blocks:
            for w in _widgets_of(b):
                self[w] = List([]) if w in SOURCES else (Pixmap() if w in PIXMAPS else Label(""))
        for w in common.KEY_WIDGETS + ("status", "fb_title"):
            self[w] = Label("")
        self.pools = _make_pools(self, blocks)
        self.page = filmpage.FilmPage(net_obj, model, self.draw)
        self._closed = False
        h = dict((a, (lambda a=a: self.page.key(a))) for a in keys.PAGES["detail"])
        self["actions"] = ActionMap(CONTEXTS, common.bindings("detail", h), -1)
        self.onClose.append(self._closing)
        self.onLayoutFinish.append(self._first_draw)

    @guarded
    def _first_draw(self):
        self.draw()
        ref = self.page.detail.data.get("i")
        if ref:
            make_fetch_image(self.net)(0, self.net.poster_url(ref, 240), self._poster)

    @guarded
    def draw(self):
        if self._closed:
            return
        p = self.page
        m = p.detail
        self.setTitle(_path(m.title()))  # the path is the way back: EXIT leaves to the Library
        self["fb_title"].setText(_s(m.title()))
        self["detail_title"].setText(_s(m.title()))
        self["detail_facts"].setText(_s(m.facts()))
        _show_rating(self, "detail", m.rating())
        rows = p.button_rows(tr)
        plain = p.state is None and p.menu is None
        self._fit_panels(m.summary() if plain else u"x" * 4000, len(m.where()) if plain else 5)
        self.pools["detail_buttons"].draw([(label,) for _, label in rows], cursor=p.cursor)
        self["detail_label"].setText(_s(tr("Where it lies")) if m.where() else "")
        labels = p.colour_labels(tr)
        common.draw_keys(self, labels, _s)
        if p.state is not None:
            self["menu_list"].setList([])
            self["detail_text"].setText(_s(p.state.title(tr) + "\n" + p.state.text(tr)))
            self["detail_where"].setText("")
            self["detail_label"].setText("")
        elif p.menu is not None:
            self["detail_text"].setText("")
            self["menu_list"].setList([(_s(x),) for x in p.menu.labels(tr)])
            self["menu_list"].setIndex(p.menu.cursor)
            self["detail_where"].setText("")
            self["detail_label"].setText("")
        else:
            self["menu_list"].setList([])
            self["detail_text"].setText(_s(m.summary()))
            self["detail_where"].setText(_s("\n".join(m.where())))
        d = p.take_dialog()
        if d is not None:
            self.session.openWithCallback(dialog_result(p, d), TVDialog, d)
        if p.take_settings():
            open_settings(self.session, self.net)
        if p.close_me:
            self.close()

    def _fit_panels(self, summary, n_where):
        """The summary and the places panels follow their text (blocks/detail.fit): heights from the line count, the buttons and the places move up."""
        f = detailblock.fit(summary, n_where)
        if f == getattr(self, "_fit_last", None):
            return
        self._fit_last = f
        try:
            def put(name, x, y, w=None, h=None):
                inst = self[name].instance
                if inst is None:
                    return
                inst.move(ePoint(x, y))
                if w is not None:
                    inst.resize(eSize(w, h))
            put("detail_panel", layout.DETAIL_PANEL_X, layout.DETAIL_PANEL_Y, layout.DETAIL_PANEL_W, f["panel_h"])
            put("detail_wpanel", layout.DETAIL_WPANEL_X, f["wpanel_y"], layout.DETAIL_WPANEL_W, max(1, f["wpanel_h"]))
            put("detail_label", layout.DETAIL_DETAIL_LABEL_X, f["label_y"])
            put("detail_where", layout.DETAIL_DETAIL_WHERE_X, f["where_y"], layout.DETAIL_DETAIL_WHERE_W, max(1, f["where_h"]))
            self.pools["detail_buttons"].move_to(f["btn_y"])
            if f["wpanel_h"]:
                self["detail_wpanel"].show()
            else:
                self["detail_wpanel"].hide()
        except Exception as e:
            print("[DreamHubTV] fit_panels failed: %r" % (e,))

    def _poster(self, pixmap):
        if pixmap is not None and not self._closed and self["hero"].instance is not None:
            self["hero"].instance.setPixmap(pixmap)

    def _closing(self):
        self._closed = True
        DECODER.clear()
        try:
            self.page.close()
            self.page._on_change = None
        except Exception:
            pass


class TVSeries(Screen):
    """The series page: seasons, filter bar, the episodes and their text (pages/series.py)."""
    _closed = True  # see TVScreen

    def __init__(self, session, model, net_obj):
        blocks = ("episodes", "filterbar", "chips_sc")
        self.skin = common.compose("DreamHubTVSeries", blocks, skin_info())
        Screen.__init__(self, session)
        ensure_observer(session)
        self.net = net_obj
        for b in blocks:
            for w in _widgets_of(b):
                self[w] = List([]) if w in SOURCES else (Pixmap() if w in PIXMAPS else Label(""))
        for w in common.KEY_WIDGETS + ("status", "fb_title"):
            self[w] = Label("")
        self.pools = _make_pools(self, blocks)
        self._still_ref = None  # the still on screen or on its way
        self._still_timer = None
        self.page = seriespage.SeriesPage(net_obj, model, self.draw, translate=tr)
        self._closed = False
        self._rev = None
        h = dict((a, (lambda a=a: self.page.key(a))) for a in keys.PAGES["series"])
        self["actions"] = ActionMap(CONTEXTS, common.bindings("series", h), -1)
        self.onClose.append(self._closing)
        self.onLayoutFinish.append(self.draw)

    @guarded
    def draw(self):
        if self._closed:
            return
        p = self.page
        self.setTitle(_path(p.title(), p.header(tr)))  # the way back and the heading: the series page has no heading of its own (F-067)
        self["fb_title"].setText(_s(p.header(tr)))
        labels = p.colour_labels(tr)
        common.draw_keys(self, labels, _s)
        self["status"].setText(_s(p.status_line(tr)))
        rows, cur = p.season_tiles(tr)
        self.pools["season_cards"].draw(rows, current=cur)
        self["chips"].setText(_s(p.chips_line(tr)))
        if p.state is not None:
            self["list"].setList([])
            self["side_title"].setText(_s(p.state.title(tr)))
            self["side_text"].setText(_s(p.state.text(tr)))
            self._rev = None
        elif p.menu is not None:
            self["list"].setList([(_s(x), "") for x in p.menu.labels(tr)])
            self["list"].setIndex(p.menu.cursor)
            self._rev = None
        else:
            L = p.list
            sig = (L.rev, p.loading, tuple(sorted(p._names().items())))
            if sig != self._rev:
                self["list"].setList([(_s(a), _s(b)) for a, b in p.rows(tr)])
                self._rev = sig
            self["list"].setIndex(L.cursor)
            t, x = L.side()
            self["side_title"].setText(_s(t))
            self["side_facts"].setText(_s(p.facts()))
            self["side_text"].setText(_s(x or p.empty_text(tr)))
        self._draw_still(p.still_ref())
        self._fit_side(p.still_ref() is not None)  # the room is kept while the picture is on its way: the text does not jump
        d = p.take_dialog()
        if d is not None:
            self.session.openWithCallback(dialog_result(p, d), TVDialog, d)
        if p.take_settings():
            open_settings(self.session, self.net)
        if p.close_me:
            self.close()

    def _fit_side(self, still):
        """Without a still picture the side text uses the top of its panel (blocks/episodes.side_ys)."""
        if still == getattr(self, "_side_still", None):
            return
        self._side_still = still
        ty, fy, xy, xh = episodesblock.side_ys(still)
        try:
            for name, y, h in (("side_title", ty, layout.EPISODES_SIDE_TITLE_H), ("side_facts", fy, layout.EPISODES_SIDE_FACTS_H), ("side_text", xy, xh)):
                inst = self[name].instance
                if inst is not None:
                    inst.move(ePoint(layout.EPISODES_SIDE_TITLE_X, y))
                    inst.resize(eSize(layout.EPISODES_SIDE_TITLE_W, h))
        except Exception as e:
            print("[DreamHubTV] fit_side failed: %r" % (e,))

    def _draw_still(self, ref):
        """One picture of the episode under the cursor, fetched after the cursor rested (never a window of them)."""
        if ref == self._still_ref:
            return
        self._still_ref = ref
        if self._still_timer is not None:
            self._still_timer[0].stop()
            self._still_timer = None
        try:
            self["still"].hide()
        except AttributeError:
            pass
        if ref is not None:
            self._still_timer = _timer(lambda: self._load_still(ref), COVER_DWELL_MS, repeat=False)

    def _load_still(self, ref):
        self._still_timer = None
        if self._closed or ref != self._still_ref:
            return

        def done(pixmap):
            if pixmap is not None and not self._closed and ref == self._still_ref and self["still"].instance is not None:
                self["still"].instance.setPixmap(pixmap)
                self["still"].show()
        make_fetch_image(self.net)(0, self.net.still_url(ref, 720), done)

    def _closing(self):
        self._closed = True
        if self._still_timer is not None:
            self._still_timer[0].stop()
            self._still_timer = None
        try:
            self.page.close()
            self.page._on_change = None
        except Exception:
            pass
        for w in ("list",):
            try:
                self[w].setList([])
            except (KeyError, AttributeError):
                pass


# Development only: dev/deploy.sh puts a probe.py next to this module (the throw-away
# plugin); it measures while the flag file exists. A real install has no probe.py.
if os.path.exists("/tmp/dreamhub-tv-probe"):
    try:
        from . import probe
        try:
            from importlib import reload as _reload_probe
        except ImportError:  # Python 2
            _reload_probe = reload
        probe = _reload_probe(probe)  # a probe edited while enigma2 runs is taken afresh (its state lives on the package)
        if hasattr(memguard, "_probe_wrapped"):  # memguard was just reloaded: wrap its meminfo reader again
            del memguard._probe_wrapped
        probe.install()
    except Exception:  # development only: say why, never break the screen
        import traceback
        open("/tmp/tvprobe.err", "a").write(traceback.format_exc())

# -*- coding: utf-8 -*-
# Registration only — no logic here (see __init__.py for gettext/config,
# DreamHubScreen.py for the actual launcher screen). Two menu locations,
# same screen: the plugin browser (PluginDescriptor's classic entry) and
# the Extensions ("blue") menu, matching where AutoTimer/AdvancedMovieSelection
# and the other Extensions plugins referenced in ARCHITECTURE.md put
# themselves. A third, at session start, registers /dreamhub/play on the
# box's web server (webplay.py).
#
# The TV screens (docs/PLAN_TV.md) add two entries, the main menu (WHERE_MENU,
# as the Browser plugin does it) and the plugin browser, both with
# needsRestart=False so a box that already runs enigma2 can load them with
# GET /web/pluginlistread. While the environment variable DREAMHUB_TV_DEV or
# the file /tmp/dreamhub-tv-dev exists, the TV modules are reloaded on every
# open (development only, enigma2-plugin/dev/deploy.sh). A copy of the plugin
# in a directory called DreamHubTVDev (the throw-away plugin of that script)
# registers the TV entries only.
import os
import sys

from Plugins.Plugin import PluginDescriptor

from . import _

try:
    reload
except NameError:  # Python 3
    from importlib import reload

DEV_FLAG = "/tmp/dreamhub-tv-dev"
DEV_DIR = "DreamHubTVDev"

# Dependencies first: this is the order the modules are reloaded in.
TV_MODULES = (
    "skinfonts", "net", "playconfig", "piconset", "memguard", "images", "keys", "texts", "facts", "observer", "hooks",
    "blocks._imp", "blocks.scale", "blocks.common", "blocks.states", "blocks.tiles", "blocks.filterbar", "blocks.filterpanel", "blocks.grid",
    "blocks.settings", "blocks.listdetail", "blocks.detail", "blocks.dialog", "blocks.month", "blocks.slideshow", "blocks.player", "blocks.pig", "blocks.cover", "blocks.nowplaying", "blocks.board", "blocks.episodes", "blocks.layout", "blocks.chips", "blocks.apps", "blocks.switch", "blocks.start", "blocks.tgrid",
    "pages._imp", "pages.actions", "pages.mediathek", "pages.navigation", "pages.menu", "pages.home", "pages.tonight", "pages.settings", "pages.film", "pages.series", "pages.extension", "pages.extlist", "pages.apps", "pages.switch", "pages.photos", "pages.music", "pages.boxes", "pages.recordings", "pages.folders", "pages.visit", "pages.onboarding", "pages.descriptor",
    "tvscreen",
)


def _dev():
    return bool(os.environ.get("DREAMHUB_TV_DEV")) or os.path.exists(DEV_FLAG)


def _reload():
    pkg = __name__.rsplit(".", 1)[0]
    for name in TV_MODULES:
        mod = sys.modules.get(pkg + "." + name)
        if mod is not None:
            reload(mod)


SEEN_FLAG = "/data/dreamhub/.tv-seen"  # written when the QR screen was shown once: the first start shows it, later starts open the TV screens


def _first_start():
    try:
        return not os.path.exists(SEEN_FLAG)
    except Exception:
        return False


def _mark_seen():
    try:
        with open(SEEN_FLAG, "w") as f:
            f.write("1\n")
    except Exception:
        pass  # a read-only /data: the QR screen is shown again next time, which is harmless


def _skin_ok():
    """False when the active skin lacks the font Regular: nothing of the plugin is drawn then (src/skinfonts.py;
    a screen on such a skin kills enigma2's render thread and the box stops answering its remote). One check for
    every way in: the menu entry, the first-start screen, the settings, the hooks. Never raises."""
    try:
        from . import PluginVersion
        from .skinfonts import safe_to_open

        return safe_to_open(PluginVersion)
    except Exception:
        return True  # the check itself failed: behave as before it existed


def openTV(session, **kwargs):
    # An exception that leaves a function enigma2 called aborts enigma2 itself (S1.4,
    # S2.4): log it and stay up.
    try:
        if _dev():
            _reload()
        if not _skin_ok():
            return
        from .tvscreen import TVScreen

        if _first_start() and not _dev():
            # first start: the QR code and the address first, then the TV screens (the same screen is in Settings, MENU)
            from .DreamHubScreen import DreamHubScreen

            _mark_seen()
            session.openWithCallback(lambda *a: session.open(TVScreen, "menu"), DreamHubScreen)
            return
        session.open(TVScreen, "menu")
    except Exception:
        import traceback

        print("[DreamHub] the TV screens could not open:")
        traceback.print_exc()
        sys.stdout.flush()
        sys.stderr.flush()


def _in_main_menu():
    """The setting *Show DreamHub in the main menu* (DreamHubSetup.py, on by default). A box that cannot say keeps the entry."""
    try:
        from Components.config import config

        return bool(config.plugins.dreamhub.mainMenu.value)
    except Exception:
        return True


def menu(menuid, **kwargs):
    if menuid == "mainmenu" and _in_main_menu():
        return [(_("DreamHub"), openTV, "dreamhub_tv", 45)]
    return []


def openSetup(session, **kwargs):
    """The plugin's own settings (port, the three switches): from the plugin browser, so they can be reached after the first start too."""
    if not _skin_ok():  # the screen names the font Regular like every other one
        return
    from .DreamHubSetup import DreamHubSetup

    session.open(DreamHubSetup)


def main(session, **kwargs):
    if not _skin_ok():
        return
    from .DreamHubScreen import DreamHubScreen

    session.open(DreamHubScreen)


def _hook(call):
    # a callback enigma2 runs must never raise (S2.4): log and stay up
    try:
        if _dev():
            _reload()
        if not _skin_ok():
            return
        from .tvscreen import open_hook

        call(open_hook)
    except Exception:
        import traceback

        print("[DreamHub] the hook entry failed:")
        traceback.print_exc()
        sys.stdout.flush()
        sys.stderr.flush()


def hook_event(session, event, ref, **kwargs):
    """The EPG's event menu (EventView): seen? recorded? planned? on again?"""
    _hook(lambda open_hook: open_hook(session, str(ref.toString() if hasattr(ref, "toString") else ref), event.getBeginTime(), event.getEventName()))


def hook_movie(session, service, **kwargs):
    """The recording list's menu: the same facts for a recording."""
    _hook(lambda open_hook: open_hook(session, str(service.toString() if hasattr(service, "toString") else service), None, service.getName()))


def sessionstart(reason, session=None, **kwargs):
    if reason != 0 or session is None:
        return
    try:
        from .webplay import register
    except ImportError:
        return  # no WebInterface on this box: nothing to register with
    register(session)


def _tv_entries():
    name = "DreamHub TV Dev" if os.path.basename(os.path.dirname(os.path.abspath(__file__))).startswith(DEV_DIR) else "DreamHub"  # the throw-away copy has its own entry
    return [
        PluginDescriptor(
            name=name,
            description=_("Your library on the TV"),
            where=PluginDescriptor.WHERE_MENU,
            fnc=menu,
            needsRestart=False,
        ),
        PluginDescriptor(
            name=name,
            description=_("Your library on the TV"),
            where=PluginDescriptor.WHERE_PLUGINMENU,
            icon="plugin.png",
            fnc=openTV,
            needsRestart=False,
        ),
        PluginDescriptor(
            name="DreamHub",
            description=_("DreamHub: seen? recorded? on again?"),
            where=PluginDescriptor.WHERE_EVENTVIEW,
            fnc=hook_event,
            needsRestart=False,
        ),
        PluginDescriptor(
            name="DreamHub",
            description=_("DreamHub: seen? recorded? on again?"),
            where=PluginDescriptor.WHERE_MOVIELIST,
            fnc=hook_movie,
            needsRestart=False,
        ),
    ]


def Plugins(**kwargs):
    if os.path.basename(os.path.dirname(os.path.abspath(__file__))) .startswith(DEV_DIR):  # DreamHubTVDev, or DreamHubTVDev2 ...: a module of an old copy stays cached in a running enigma2
        return _tv_entries()
    return _tv_entries() + [
        PluginDescriptor(
            name=_("DreamHub Settings"),
            description=_("Port, main menu entry and the switches of DreamHub"),
            where=PluginDescriptor.WHERE_PLUGINMENU,
            icon="plugin.png",
            fnc=openSetup,
            needsRestart=False,
        ),
        PluginDescriptor(where=PluginDescriptor.WHERE_SESSIONSTART, fnc=sessionstart),
    ]

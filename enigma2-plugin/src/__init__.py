# -*- coding: utf-8 -*-
# Gettext wiring and the plugin's own settings — the two things every other
# module in this package needs, so they live here rather than in plugin.py
# (which only exists to register the PluginDescriptor).
#
# Localization mechanism confirmed against DreamOS/opendreambox's own
# convention (PROJECT_PLAN.md, "Enigma2 plugin localization mechanism
# confirmed"): PluginLanguageDomain/PluginLanguagePath, bindtextdomain(),
# re-run on every language.addCallback() so the plugin follows
# config.osd.language automatically — no separate language setting for the
# user to maintain (CLAUDE.md's multilingual requirement). .po files here
# compile to .mo via msgfmt at package build time (WP9); only the .po
# sources are committed.
import gettext
import os
import time

from Components.Language import language
from Tools.Directories import SCOPE_PLUGINS, resolveFilename

# Kept in sync by hand with backend/internal/api.Version — DreamHubScreen
# shows a mismatch warning rather than silently assuming compatibility.
PluginVersion = "0.15.0"

PluginLanguageDomain = "DreamHub"
PluginLanguagePath = "Extensions/DreamHub/locale"


def localeInit():
    lang = language.getLanguage()  # e.g. "de_DE" (confirmed format, PROJECT_PLAN.md)
    os.environ["LANGUAGE"] = lang[:2]
    gettext.bindtextdomain(PluginLanguageDomain, resolveFilename(SCOPE_PLUGINS, PluginLanguagePath))


# The catalogue is read from this plugin's own file, not through the process-wide gettext domain: enigma2
# keeps one table of loaded catalogues for the whole process (and an update of the package does not
# reach it before enigma2 restarts), the TV screens showed English on a box that is set to German
# (D1 box test, rc62). The file is read again when the language or the file changes (looked at most
# every 5 seconds).
_CAT = {"lang": None, "mtime": None, "cat": None, "checked": 0.0}


def _catalogue():
    now = time.time()
    if _CAT["cat"] is not None and now - _CAT["checked"] < 5:
        return _CAT["cat"]
    _CAT["checked"] = now
    lang = language.getLanguage()[:2]
    path = os.path.join(resolveFilename(SCOPE_PLUGINS, PluginLanguagePath), lang, "LC_MESSAGES", PluginLanguageDomain + ".mo")
    try:
        mtime = os.stat(path).st_mtime
    except OSError:
        mtime = None
    if _CAT["cat"] is None or (lang, mtime) != (_CAT["lang"], _CAT["mtime"]):
        cat = None
        if mtime is not None:
            try:
                with open(path, "rb") as f:
                    cat = gettext.GNUTranslations(f)
            except Exception:
                cat = None
        _CAT["lang"], _CAT["mtime"], _CAT["cat"] = lang, mtime, cat if cat is not None else gettext.NullTranslations()
    return _CAT["cat"]


def _(txt):
    try:
        return _catalogue().gettext(txt)
    except Exception:
        return gettext.dgettext(PluginLanguageDomain, txt)


localeInit()
language.addCallback(localeInit)

# The plugin's own settings. The port is not stored here: portcfg.py reads
# and writes the one place the backend itself reads it from
# (/etc/default/dreamhub). Everything else stays the web UI's job
# (PRINCIPLES.md, "one central menu"). authEnabled is no longer offered on
# the settings screen (it never did anything); the entry stays so an
# existing enigma2 settings file keeps loading.
from Components.config import ConfigSubsection, ConfigYesNo, config  # noqa: E402

config.plugins.dreamhub = ConfigSubsection()
config.plugins.dreamhub.authEnabled = ConfigYesNo(default=False)
# The switch for the one file write (webfiles.py): off until it is turned on
# at the TV, so nothing on the network can change Netcast's lists before.
config.plugins.dreamhub.fileWrite = ConfigYesNo(default=False)
# The switch for changing the box's settings from DreamHub (websettings.py): off until it is turned on at the TV.
config.plugins.dreamhub.settingsWrite = ConfigYesNo(default=False)
# Whether DreamHub has an entry in the main menu (plugin.py menu()). On, so nothing changes for a box that already has it;
# the Extensions / plugin list entry stays either way. enigma2 asks the plugins for their menu entries every time the main menu opens.
config.plugins.dreamhub.mainMenu = ConfigYesNo(default=True)

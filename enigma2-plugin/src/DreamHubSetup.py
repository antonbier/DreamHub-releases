# -*- coding: utf-8 -*-
# The launcher's one setting (CONCEPT.md): which port DreamHub's backend
# listens on. Anything beyond this — recordings, timers, passwords,
# everything else — is the web UI's job, not this screen's (PRINCIPLES.md,
# "Settings: one central menu"). The "backend requires a password" switch
# the first version had here did nothing (the plugin makes no
# authenticated calls), so it is gone rather than left to confuse.
from Components.ActionMap import ActionMap
from Components.config import ConfigNumber, ConfigYesNo, config, configfile, getConfigListEntry
from Components.ConfigList import ConfigListScreen
from Components.Label import Label
from enigma import eConsoleAppContainer
from Screens.MessageBox import MessageBox
from Screens.Screen import Screen

from . import _
from .blocks import scale
from .DreamHubScreen import KEY_GREEN, KEY_RED
from .portcfg import RESTART_CMD, readPort, writePort

MIN_PORT = 1024
MAX_PORT = 65535


class DreamHubSetup(Screen, ConfigListScreen):
    skin = """
    <screen name="DreamHubSetup" position="center,center" size="760,490" title="DreamHub Settings">
        <widget name="config" position="30,30" size="700,200" itemHeight="48" scrollbarMode="showOnDemand" />
        <widget name="hint" position="30,240" size="700,170" font="Regular;22" valign="top" />
        <eLabel position="30,425" size="8,40" backgroundColor="%s" />
        <widget name="key_red" position="48,425" size="320,40" font="Regular;24" halign="left" valign="center" />
        <eLabel position="390,425" size="8,40" backgroundColor="%s" />
        <widget name="key_green" position="408,425" size="320,40" font="Regular;24" halign="left" valign="center" />
    </screen>
    """ % (KEY_RED, KEY_GREEN)

    def __init__(self, session):
        self.skin = scale.legacy_skin(self.skin)  # written for 1280 x 720, drawn at the size of the skin that is on
        Screen.__init__(self, session)
        self.setTitle(_("DreamHub Settings"))
        self.oldPort = readPort()
        # Not an enigma2 setting: the port is read from and written to
        # /etc/default/dreamhub (portcfg.py), where the backend reads it too.
        # ConfigNumber shows "8765", not the zero-padded "08765" a
        # ConfigInteger of five digits does.
        self.port = ConfigNumber(default=self.oldPort)
        # The switches are edited on copies and handed to the global settings only by a successful save: the write switches are
        # read by the web side the moment they change, so an unsaved toggle must never be live.
        self.copies = [(name, ConfigYesNo(default=getattr(config.plugins.dreamhub, name).default), getattr(config.plugins.dreamhub, name))
                       for name in ("fileWrite", "settingsWrite", "mainMenu")]
        for name, copy, real in self.copies:
            copy.value = real.value
        mine = dict((name, copy) for name, copy, real in self.copies)
        self.list = [
            getConfigListEntry(_("Backend port"), self.port),
            getConfigListEntry(_("Edit Netcast sources"), mine["fileWrite"]),
            getConfigListEntry(_("Change box settings from DreamHub"), mine["settingsWrite"]),
            getConfigListEntry(_("Show DreamHub in the main menu"), mine["mainMenu"]),
        ]
        ConfigListScreen.__init__(self, self.list, session=session)
        self["hint"] = Label(_("The port DreamHub listens on (%d to %d). Changing it restarts DreamHub for a few seconds.") % (MIN_PORT, MAX_PORT) + "\n" + _("The main menu entry changes the next time the main menu opens, enigma2 needs no restart. DreamHub stays in the plugin list."))
        self["key_red"] = Label(_("Cancel"))
        self["key_green"] = Label(_("Save"))
        self["actions"] = ActionMap(
            ["OkCancelActions", "ColorActions"],
            {
                "cancel": self.keyCancel,
                "red": self.keyCancel,
                "green": self.keySave,
            },
            -1,
        )

    def keyCancel(self):
        self.close()  # the copies are dropped with the screen: nothing was live

    def keySave(self):
        port = self.port.value
        if not MIN_PORT <= port <= MAX_PORT:  # nothing is kept while the port is wrong
            self.session.open(MessageBox, _("The port must be between %d and %d.") % (MIN_PORT, MAX_PORT), MessageBox.TYPE_ERROR)
            return
        if port == self.oldPort:
            if self.saveSwitches():
                self.close()
            return
        # Preview and confirm: a new port restarts DreamHub and changes the
        # address everyone uses, so say so and wait for a yes. Nothing is kept before that.
        self.session.openWithCallback(
            self.portConfirmed,
            MessageBox,
            _("Change the DreamHub port to %d?\n\nDreamHub restarts for a few seconds. Browsers and bookmarks need the new address (http://<box>:%d).") % (port, port),
            MessageBox.TYPE_YESNO,
        )

    def saveSwitches(self):
        """Hand the copies to the global settings and keep them; on a failure the old values are back and the person is told. True when kept."""
        before = [(real, real.value, getattr(real, "saved_value", None)) for name, copy, real in self.copies]
        try:
            for name, copy, real in self.copies:
                real.value = copy.value
                real.save()
            config.plugins.dreamhub.save()
            configfile.save()
            return True
        except Exception as e:
            for real, value, saved in before:
                real.value = value  # a write switch that was not kept must not stay live ...
                if hasattr(real, "saved_value"):
                    real.saved_value = saved  # ... nor be written by the next flush of the settings
            self.session.open(MessageBox, _("The settings could not be saved: %s") % e, MessageBox.TYPE_ERROR)
            return False

    def portConfirmed(self, yes):
        if not yes:
            return
        try:
            writePort(self.port.value)
        except (IOError, OSError) as e:
            self.session.open(MessageBox, _("The port could not be saved: %s") % e, MessageBox.TYPE_ERROR)
            return
        self.oldPort = self.port.value  # written: a retry compares against what is in force now
        kept = self.saveSwitches()  # the port is written already: DreamHub restarts either way
        self.console = eConsoleAppContainer()
        self.console.execute(RESTART_CMD)
        if kept:
            self.close()

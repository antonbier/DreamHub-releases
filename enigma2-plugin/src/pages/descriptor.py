# -*- coding: utf-8 -*-
# A descriptor of `tv/pages` to a block and a page controller. No logic: a
# table. A page whose id or block is unknown is not opened (the backend only
# lists pages the plugin's handshake said it can draw, so this is a second net).
from __future__ import print_function

from . import navigation
from . import apps, boxes, extension, extlist, home, folders, mediathek, menu, music, photos, recordings, settings as settings_page, switch, tonight

# the blocks (skin fragments) each kind of screen needs
BLOCKS = {
    "menu": ("tiles", "states"),
    "home": ("start", "chips_st", "chips_sg", "board", "states"),
    "tonight": ("listdetail", "chips_tb", "tgrid", "cover", "states"),
    "mediathek": ("grid", "chips_tb", "chips_af", "states"),  # the filter panel is a screen of its own (tvscreen.TVFilterPanel): its widgets would cost the opening about 0.7 s
    "settings": ("settings", "states"),
    "music": ("listdetail", "chips_tb", "chips_af", "cover", "nowplaying", "states"),  # the block `player`: the albums and the songs as the list, the time in the status line
    "photos": ("listdetail", "chips_tb", "chips_af", "cover", "slideshow", "states"),  # the albums as the list, one album as a full-screen picture
    "ext": ("month", "states"),
    "extlist": ("listdetail", "states"),
    "apps": ("apps", "states"),
    "switch": ("switch", "states"),
    "boxes": ("listdetail", "chips_tb", "cover", "pig", "states"),
    "folders": ("listdetail", "chips_tb", "cover", "states"),  # B-4: the recordings by folder; the tab row is the Library's (B-5)
    "recordings": ("listdetail", "chips_tb", "cover", "states"),  # the cover file of the recording under the cursor, one picture at a time
}

PAGES = {"menu": menu.MenuPage, "home": home.HomePage, "tonight": tonight.TonightPage, "mediathek": mediathek.MediathekPage, "settings": settings_page.SettingsPage,
         "music": music.MusicPage, "photos": photos.PhotosPage, "ext": extension.ExtensionPage, "apps": apps.AppsPage, "switch": switch.SwitchPage, "boxes": boxes.BoxesPage, "extlist": extlist.ExtListPage, "recordings": recordings.RecordingsPage, "folders": folders.FoldersPage}

# the key page of keys.py each kind uses
KEYS_PAGE = {"menu": "menu", "home": "home", "tonight": "tonight", "mediathek": "grid", "settings": "settings", "music": "music", "photos": "photos", "ext": "month", "apps": "apps", "switch": "switch", "boxes": "boxes", "extlist": "extlist", "recordings": "recordings", "folders": "folders"}

# the second key page of a kind whose page changes its keys (the albums, then one album)
KEYS_EXTRA = {"music": "player", "photos": "slideshow"}

# descriptor block -> the controller kind that draws it
BY_BLOCK = {"grid": "mediathek", "settings": "settings", "tiles": "menu", "player": "music", "slideshow": "photos", "month": "ext", "switch": "switch", "apps": "apps", "list": "extlist", "values": "extlist"}


def kind_of(descriptor):
    """The kind of screen for a descriptor, or None when this plugin cannot draw it."""
    kind = descriptor.get("id") if descriptor.get("id") in PAGES else BY_BLOCK.get(descriptor.get("block"))
    return kind if kind in PAGES else None


def entry_kind(descriptor, search=False):
    """The screen the Library opens on (B-5): with the tab `recordings` first the list of folders (Aufnahmen), unless the person left the
    Library on another tab (`start_tab` of a swap: nothing is remembered between visits) or a search opens it; any other descriptor as `kind_of`."""
    kind = kind_of(descriptor)
    tabs = descriptor.get("tabs") or []
    if kind == "mediathek" and not search:
        start = descriptor.get("start_tab")
        if tabs[:1] == ["recordings"] and start in (None, "recordings"):
            return "folders"
        if start == "recordings" and "recordings" in tabs:  # a start tile *Aufnahmen* (K3): the folder screen is that tab
            return "folders"
    return kind


def blocks_for(kind):
    return BLOCKS[kind]

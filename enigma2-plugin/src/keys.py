# -*- coding: utf-8 -*-
# The key map of the TV screens as data (docs/PLAN_TV.md, "Keys") and the HELP
# text built from it. A page lists the actions it has; the map says which key
# does what, the same on every page. Pure data, no enigma2: the blocks bind
# `KEYS[action]` to the ActionMap, so this table is the one place to change.
# The words are gettext codes; `help_lines` takes the translation function.
from __future__ import print_function

# action -> (the name of the enigma2 ActionMap action the key is mapped to in keymap.xml (confirmed on the One, S1.4: REW/FF are seekBack/seekFwd, CH-/CH+ prevBouquet/nextBouquet), the label shown in HELP, the gettext msgid of what it does)
# "label" is what is printed on the remote, so it is not translated. One key is one
# action: CH-/CH+ do what REW/FF do, but they are their own actions (the block
# gives both the same handler), so the table never binds two actions to one key.
KEYS = {
    "ok": ("ok", "OK", "Choose, open"),
    "play": ("play", "PLAY", "Play, continue where you stopped"),
    "pause": ("pause", "PAUSE", "Pause or continue"),
    "stop": ("stop", "STOP", "Stop"),
    "prevPage": ("seekBack", "REW", "Previous page"),
    "nextPage": ("seekFwd", "FF", "Next page"),
    "chPrev": ("prevBouquet", "CH-", "Previous page"),
    "chNext": ("nextBouquet", "CH+", "Next page"),
    "prevSeason": ("previous", "PREVIOUS", "Previous season"),
    "nextSeason": ("next", "NEXT", "Next season"),
    "info": ("info", "INFO", "Details"),
    "menu": ("menu", "MENU", "Context menu"),
    "help": ("displayHelp", "HELP", "The keys of this page"),
    "back": ("cancel", "EXIT", "Back, close"),
    "red": ("red", "RED", "Reset"),
    "green": ("green", "GREEN", "Change"),
    "yellow": ("yellow", "YELLOW", "Filter & sort"),
    "blue": ("blue", "BLUE", "More"),
    "up": ("up", "UP", "Up"),
    "down": ("down", "DOWN", "Down"),
    "left": ("left", "LEFT", "Left"),
    "right": ("right", "RIGHT", "Right"),
}
for _n in range(10):
    KEYS["digit%d" % _n] = (str(_n), str(_n), "Jump to a page")

# What the colour keys mean inside a dialog (PLAN_TV: red cancels, green is OK).
DIALOG_KEYS = {"red": "Cancel", "green": "OK"}

COLOUR_KEYS = ("red", "green", "yellow", "blue")

# Pages: the actions each one reacts to, in the order HELP prints them.
_MOVE = ("up", "down", "left", "right")
_DIGITS = tuple("digit%d" % n for n in range(10))
HEADER_PAGES = ("home", "grid", "boxes", "music", "photos", "settings", "month", "apps", "switch", "extlist", "recordings")  # the pages the header row is reached from

PAGES = {
    "menu": ("menu", "ok", "left", "right", "help", "back"),  # the menu is a row of tiles
    "home": ("menu", "ok", "play", "up", "down", "left", "right", "chPrev", "chNext", "green", "help", "back", "blue") + _DIGITS,  # the start page: rows of cards
    "apps": ("menu", "ok", "up", "down", "left", "right", "help", "back", "blue") + _DIGITS,  # the tiles of the apps
    "extlist": ("menu", "ok", "up", "down", "prevPage", "nextPage", "chPrev", "chNext", "help", "back", "blue") + _DIGITS,  # an extension's list or figures: read only
    "recordings": ("menu", "ok", "play", "up", "down", "left", "right", "prevPage", "nextPage", "chPrev", "chNext", "green", "help", "back", "blue") + _DIGITS,  # every recording of this box: OK plays, GREEN toggles seen, BLUE the menu (trash)
    "folders": ("menu", "ok", "play", "up", "down", "left", "right", "prevPage", "nextPage", "chPrev", "chNext", "info", "green", "yellow", "help", "back", "blue") + _DIGITS,  # the recordings by folder (B-4): OK opens or plays, EXIT one folder up, YELLOW the sort, GREEN seen, BLUE the actions
    "switch": ("menu", "ok", "up", "down", "left", "right", "help", "back", "blue") + _DIGITS,  # an app's switches: LEFT off, RIGHT on, OK saves, EXIT drops the change
    "tonight": ("menu", "ok", "up", "down", "left", "right", "prevPage", "nextPage", "chPrev", "chNext", "green", "yellow", "help", "back", "blue"),  # the time line and the grid; OK or GREEN plans a recording (the plan is shown first)
    "month": ("menu", "ok", "up", "down", "left", "right", "prevPage", "nextPage", "chPrev", "chNext", "yellow", "help", "back", "blue") + _DIGITS,  # an extension's calendar page: days, weeks (REW/FF) and months (CH-/CH+)
    "photos": ("menu", "ok", "up", "down", "left", "right", "prevPage", "nextPage", "yellow", "help", "back", "blue") + _DIGITS,  # the timeline and the albums of the photo server
    "slideshow": ("ok", "play", "left", "right", "prevPage", "nextPage", "chPrev", "chNext", "yellow", "help", "back"),  # one album: pause, next, before, shuffle
    "boxes": ("menu", "ok", "up", "down", "left", "right", "blue", "prevPage", "nextPage", "help", "back") + _DIGITS,  # the other boxes, then one box's channels or recordings
    "music": ("menu", "ok", "up", "down", "left", "right", "prevPage", "nextPage", "red", "yellow", "help", "back", "blue") + _DIGITS,  # the albums of the media servers
    "player": ("ok", "play", "pause", "stop", "up", "down", "left", "right", "prevSeason", "nextSeason", "chPrev", "chNext", "prevPage", "nextPage", "green", "yellow", "help", "back"),  # one album: the songs, next, before, repeat, shuffle
    "grid": ("ok", "play") + _MOVE + ("prevPage", "nextPage", "chPrev", "chNext", "info", "menu", "help", "back", "red", "green", "yellow", "blue") + _DIGITS,  # UP from the first row goes to the tabs, LEFT / RIGHT there switch them
    "series": ("ok", "play") + _MOVE + ("prevSeason", "nextSeason", "prevPage", "nextPage", "chPrev", "chNext", "menu", "help", "back", "green", "yellow", "blue", "info"),  # INFO: the whole description of the episode
    "detail": ("ok", "play", "up", "down", "left", "right", "info", "menu", "help", "back", "green"),
    "settings": ("menu", "ok", "up", "down", "left", "right", "help", "back", "blue") + _DIGITS,  # a list; OK and left/right change a value of the sofa list
    "dialog": ("ok", "back", "red", "green", "up", "down", "left", "right", "prevPage", "nextPage") + _DIGITS,  # the page keys scroll a long preview
}


# Pages whose arrows mean different things (the switch: UP / DOWN choose a row, LEFT / RIGHT set it): HELP lists them one by one.
SPLIT_ARROWS = ("switch", "series")

# What a key says in HELP on one page when it differs from the table (a colour key means a different thing per page).
PAGE_TEXT = {("folders", "arrows"): "Move; UP at the top: the header row", ("folders", "ok"): "Open a folder; on a recording: play", ("folders", "play"): "Play the recording", ("folders", "back"): "One folder up, close", ("folders", "yellow"): "Sort", ("folders", "green"): "Seen / not seen", ("folders", "menu"): "Actions: from the start, seen, trash, sort", ("folders", "blue"): "Actions: from the start, seen, trash, sort", ("folders", "info"): "Details of the recording", ("recordings", "ok"): "Play; on a title: open", ("recordings", "play"): "Play the recording", ("recordings", "arrows"): "Move; LEFT and RIGHT: the tabs", ("recordings", "green"): "Seen / not seen", ("recordings", "menu"): "Actions: from the start, seen, trash", ("recordings", "blue"): "Actions: from the start, seen, trash", ("home", "chPrev"): "Previous continue card", ("home", "chNext"): "Next continue card", ("series", "up"): "Previous episode", ("series", "down"): "Next episode", ("series", "left"): "Previous season", ("series", "right"): "Next season", ("dialog", "left"): "PIN: delete the last digit; a question: the left button", ("dialog", "right"): "A question: the right button", ("switch", "left"): "Off", ("switch", "right"): "On", ("switch", "ok"): "Save the change", ("switch", "back"): "Drop the change, back", ("apps", "ok"): "Open the app", ("grid", "red"): "In the filter panel: reset", ("grid", "green"): "Mark as seen; in the filter panel: show the result", ("series", "yellow"): "Filter", ("series", "info"): "Whole description", ("home", "green"): "TV picks for today", ("tonight", "left"): "Time line", ("tonight", "right"): "Grid", ("tonight", "chPrev"): "Previous time group", ("tonight", "chNext"): "Next time group", ("tonight", "yellow"): "Switch the view", ("tonight", "ok"): "Plan a recording", ("tonight", "green"): "Plan a recording", ("photos", "left"): "Timeline", ("photos", "right"): "Albums", ("photos", "yellow"): "Sort; on the timeline: jump to a month", ("photos", "ok"): "Open the album or the day", ("music", "left"): "Albums", ("music", "right"): "Artists", ("music", "yellow"): "Sort", ("music", "red"): "All artists", ("music", "ok"): "Open the album or the artist", ("player", "ok"): "Play from here", ("player", "play"): "Play or continue", ("player", "pause"): "Pause or continue", ("player", "stop"): "Stop", ("player", "prevPage"): "Back ten seconds", ("player", "nextPage"): "Forward ten seconds", ("player", "left"): "Previous song", ("player", "prevSeason"): "Previous song", ("player", "nextSeason"): "Next song", ("player", "chPrev"): "Previous song", ("player", "chNext"): "Next song", ("player", "right"): "Next song", ("player", "green"): "Repeat", ("player", "yellow"): "Shuffle", ("player", "back"): "Back to the albums", ("month", "yellow"): "Today", ("slideshow", "yellow"): "Shuffle", ("slideshow", "ok"): "Pause or continue", ("slideshow", "play"): "Pause or continue", ("slideshow", "left"): "Previous photo", ("slideshow", "right"): "Next photo", ("slideshow", "prevPage"): "Back ten photos", ("slideshow", "nextPage"): "Forward ten photos", ("slideshow", "chPrev"): "Back ten photos", ("slideshow", "chNext"): "Forward ten photos", ("slideshow", "back"): "Back to the albums"}


def actions(page):
    return PAGES[page]


def key_of(action):
    return KEYS[action][0]


def action_map(page):
    """{enigma2 key name: action} for the ActionMap of a page; a key name
    never appears twice (checked by the tests)."""
    return dict((KEYS[a][0], a) for a in PAGES[page])


def help_lines(page, translate=None):
    """The lines of the HELP dialog of a page: [(key label, what it does)],
    the ten digits as one line "0-9". `translate` is the gettext function."""
    tr = translate or (lambda s: s)
    lines = []
    digits_done = False
    for a in PAGES[page]:
        label, text = KEYS[a][1], KEYS[a][2]
        if a in COLOUR_KEYS:
            label = tr(label)  # the colour's own word (ROT, GRÜN ...): the bar shows squares, the help names them
        if a.startswith("digit"):
            if digits_done:
                continue
            digits_done = True
            if page == "dialog":
                label = "0-9"  # the PIN pad
            else:
                label, text = "1-9", "Jump to a page"  # the header row's pages
        if page == "dialog" and a in DIALOG_KEYS:
            text = DIALOG_KEYS[a]
        text = PAGE_TEXT.get((page, a), text)
        text = tr(text)
        if a in _MOVE and all(m in PAGES[page] for m in _MOVE) and page not in SPLIT_ARROWS:  # the four arrows are one line: the dialog is only so tall
            if any(l == "ARROWS" for l, _ in lines):
                continue
            label, text = "ARROWS", tr(PAGE_TEXT.get((page, "arrows"), "Move"))
        elif any(t == text for _, t in lines) and not a.startswith("digit"):  # two keys that do the same (CH-/CH+ as REW/FF, OK as GREEN): one line
            i = [t for _, t in lines].index(text)
            lines[i] = (lines[i][0] + " " + label, text)
            continue
        lines.append((label, text))
    if page in HEADER_PAGES:
        up = [n for n, (l, _) in enumerate(lines) if l == "UP"]
        if up:  # the arrows are listed one by one: UP says it
            lines[up[0]] = ("UP", tr("Up; at the top: the header row of the pages"))
        else:  # the four arrows are one line: the header row gets its own after it
            i = max([n for n, (l, _) in enumerate(lines) if l == "ARROWS"] or [len(lines) - 1])
            lines.insert(i + 1, ("UP", tr("At the top: the header row of the pages")))
    return lines


def help_text(page, translate=None):
    return "\n".join("%-9s %s" % (k, v) for k, v in help_lines(page, translate))

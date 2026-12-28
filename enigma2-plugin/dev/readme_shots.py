# -*- coding: utf-8 -*-
# The pictures of the TV screens for the public README (Python 3, a development tool: never copied to the box).
#
# They are RENDERED PREVIEWS, not photos and not grabs of a box: dev/preview.py composes the real skin of a screen
# (position, size, colours of every widget) and this file fills it with invented test data and draws the covers as simple
# posters of its own (plain shapes and the invented title). The README says so in the caption.
#
#   DREAMHUB_CHROME=/path/to/chrome-headless-shell python3 dev/readme_shots.py --out ../public/img
#
# Output: tv-home.png, tv-library.png, tv-recordings.png, 1920 x 1080. Nothing in them is real: the titles, the channel,
# the numbers and the posters are made up (`TITLES`).
from __future__ import print_function

import argparse
import base64
import os
import subprocess
import sys
import urllib.parse

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import preview as P  # noqa: E402

# --- the invented data -------------------------------------------------------

TITLES = [  # (title, shapes, colours) - a film or series each, none of them real
    (u"The Beacon Keeper", "lighthouse", ("#1d3b5c", "#3f7ab0")),
    (u"Midnight on the Pier", "moon", ("#2a2250", "#7a5fb0")),
    (u"Coast Inspector", "ship", ("#164a49", "#3fa59f")),
    (u"Over the Pass", "mountains", ("#4a2f2a", "#c4774a")),
    (u"Quay Row", "city", ("#2b3a2f", "#79a06a")),
    (u"Island Hearts", "sun", ("#5a2540", "#d0678a")),
    (u"The Quiet Valley", "forest", ("#1f4030", "#5cae7a")),
    (u"Northern Lights Club", "moon", ("#14304a", "#4aa3c9")),
    (u"Pepper Street", "city", ("#4a3b1c", "#d1a847")),
    (u"The Frozen Lantern", "mountains", ("#2d3552", "#8d9bd1")),
]
POSTER_OF = {t[0]: t for t in TITLES}
STATUS = u"Next recording: 20:15  Island Hearts International   |   About 218 h of recording left"  # facts.status_parts, with hours_free(872 GB)


def _wrap(title, width=13):
    lines, cur = [], u""
    for w in title.split():
        if cur and len(cur) + 1 + len(w) > width:
            lines.append(cur)
            cur = w
        else:
            cur = (cur + u" " + w).strip()
    return lines + [cur]


def _shapes(kind, w, h):
    f = "#ffffff"
    if kind == "lighthouse":
        return ('<rect x="%d" y="%d" width="%d" height="%d" fill="%s" opacity=".9"/><polygon points="%d,%d %d,%d %d,%d" fill="#d8453a"/>'
                '<rect x="0" y="%d" width="%d" height="%d" fill="#0e2237" opacity=".7"/>' % (w * .42, h * .28, w * .16, h * .34, f, w * .40, h * .28, w * .5, h * .18, w * .60, h * .28, h * .6, w, h * .4))
    if kind == "moon":
        return ('<circle cx="%d" cy="%d" r="%d" fill="#f4f0d6"/><circle cx="%d" cy="%d" r="%d" fill="#000" opacity=".25"/>'
                '<rect x="0" y="%d" width="%d" height="%d" fill="#000" opacity=".3"/>' % (w * .6, h * .28, w * .16, w * .66, h * .26, w * .14, h * .55, w, h * .2))
    if kind == "ship":
        return ('<polygon points="%d,%d %d,%d %d,%d %d,%d" fill="#fff" opacity=".9"/><rect x="%d" y="%d" width="%d" height="%d" fill="#fff" opacity=".9"/>'
                '<polygon points="%d,%d %d,%d %d,%d" fill="#e9e2c8" opacity=".95"/><rect x="0" y="%d" width="%d" height="%d" fill="#000" opacity=".25"/>' % (
                    w * .2, h * .5, w * .8, h * .5, w * .7, h * .6, w * .3, h * .6, w * .45, h * .4, w * .1, h * .1, w * .5, h * .12, w * .5, h * .42, w * .8, h * .42, h * .58, w, h * .42))
    if kind == "mountains":
        return ('<polygon points="0,%d %d,%d %d,%d" fill="#000" opacity=".28"/><polygon points="%d,%d %d,%d %d,%d" fill="#fff" opacity=".85"/>'
                '<polygon points="%d,%d %d,%d %d,%d" fill="#000" opacity=".4"/>' % (
                    h * .7, w * .35, h * .3, w * .7, h * .7, w * .3, h * .7, w * .62, h * .28, w, h * .7, w * .5, h * .7, w * .85, h * .42, w * 1.2, h * .7))
    if kind == "city":
        out = ""
        for i, (x, hh) in enumerate([(.05, .3), (.2, .45), (.36, .25), (.5, .5), (.68, .35), (.82, .28)]):
            out += '<rect x="%d" y="%d" width="%d" height="%d" fill="#000" opacity="%s"/>' % (w * x, h * (.72 - hh), w * .12, h * hh, ".35" if i % 2 else ".5")
        return out
    if kind == "sun":
        return ('<circle cx="%d" cy="%d" r="%d" fill="#ffe9a8"/><rect x="0" y="%d" width="%d" height="%d" fill="#000" opacity=".3"/>' % (w * .5, h * .42, w * .26, h * .52, w, h * .3))
    if kind == "forest":
        out = ""
        for x in (.1, .3, .5, .7):
            out += '<polygon points="%d,%d %d,%d %d,%d" fill="#000" opacity=".4"/>' % (w * x, h * .7, w * (x + .14), h * .3, w * (x + .28), h * .7)
        return out
    return ""


def poster_svg(title, kind, colours, w=270, h=405, title_size=0):  # no title in the picture: the card's caption says it
    lines = _wrap(title)
    text = "" if not title_size else "".join('<text x="%d" y="%d" font-family="DejaVu Sans, sans-serif" font-weight="700" font-size="%d" fill="#fff" text-anchor="middle">%s</text>' % (
        w // 2, h - 22 - (len(lines) - 1 - i) * (title_size + 6), title_size, l.replace("&", "&amp;")) for i, l in enumerate(lines))
    return ('<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" preserveAspectRatio="xMidYMid slice">'
            '<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="%s"/><stop offset="1" stop-color="%s"/></linearGradient>'
            '<linearGradient id="s" x1="0" y1="0" x2="0" y2="1"><stop offset=".55" stop-color="#000" stop-opacity="0"/><stop offset="1" stop-color="#000" stop-opacity=".65"/></linearGradient></defs>'
            '<rect width="%d" height="%d" fill="url(#g)"/>%s<rect width="%d" height="%d" fill="url(#s)"/>%s</svg>' % (
                w, h, w, h, colours[0], colours[1], w, h, _shapes(kind, w, h), w, h, text))


def _css(svg, fit="cover"):
    return "url('data:image/svg+xml;base64,%s') center/%s no-repeat" % (base64.b64encode(svg.encode("utf-8")).decode("ascii"), fit)


STAR = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><polygon points="12,2 15,9 22,9.3 16.5,14 18.3,21 12,17 5.7,21 7.5,14 2,9.3 9,9" fill="#f5c542"/></svg>'


def cell_pixmap(row, e, w, h):
    if e.get("png") == 4:
        return _css(STAR, "contain") if len(row) > 4 and row[4] else "transparent"  # the board's cards have none (row[4] is empty)
    title = row[0] if row else u""
    t = POSTER_OF.get(title)
    if t is None:
        return None
    return _css(poster_svg(t[0], t[1], t[2], w, h))


COVER = {"title": None}


def box_pixmap(b):
    if b.name == "hero_pic":
        t = TITLES[0]
        return _css(poster_svg(t[0], t[1], t[2], b.w, b.h))
    if b.name == "cover":
        t = COVER["title"] or TITLES[2]
        return _css(poster_svg(t[0], t[1], t[2], b.w, b.h))
    if b.name in ("preview_star",):
        return _css(STAR, "contain")
    if b.name == "logo":
        with open(os.path.join(HERE, "..", "src", "logo.png"), "rb") as f:
            return "url('data:image/png;base64,%s') center/contain no-repeat" % base64.b64encode(f.read()).decode("ascii")
    return None


# --- one page at a time -------------------------------------------------------

P.CELL_PIXMAP = cell_pixmap
P.BOX_PIXMAP = box_pixmap


def keys(page, hint_page=None):
    from blocks import common
    labels = dict(common.COLOUR_LABELS.get(page, {}))
    hint = common.KEY_HINTS.get(hint_page or page, u"")
    for c in common.KEY_COLOURS:
        P.TEXT["key_" + c] = labels.get(c) or u""  # the bar shows the label only; the colour is the square beside it
    P.TEXT["key_hint"] = hint


def real_bar(current):
    """The menu bar as the plugin builds it: the pages the backend lists in `tv/pages` (asked with the plugin's handshake), run through
    `pages/navigation.py` (the bar's order, *Apps* for the pages named `ext-<id>`, the digits). Returns ([label], index of `current`)."""
    import json
    import urllib.request
    from pages import navigation
    from blocks import common as _c  # noqa: F401
    import texts
    url = os.environ.get("DREAMHUB_DEMO_URL", "http://127.0.0.1:8765") + "/api/v1/tv/pages"
    req = urllib.request.Request(url, headers={"X-DreamHub-TV": "v=1; blocks=" + HANDSHAKE_BLOCKS})
    data = json.load(urllib.request.urlopen(req, timeout=10))
    # A fully set up box: the demo has one box, no music server, no photo server. The pages those setups add are the backend's own
    # catalogue entries (backend/internal/tv/tv.go: boxes, photos, music), put into the answer here.
    have = {p["id"] for p in data["pages"]}
    cat = {"boxes": ("tv.page.boxes", "listdetail"), "photos": ("tv.page.photos", "slideshow"), "music": ("tv.page.music", "player")}
    for i, (title, block) in cat.items():
        if i not in have:
            data["pages"].insert(-1, {"id": i, "title": title, "block": block})  # before Settings
    navigation.apply_answer(data)
    pills, cur = navigation.pills(current, lambda d: texts.text(d.get("title", "")))
    return [p[0] for p in pills], cur


HANDSHAKE_BLOCKS = "tiles,grid,listdetail,detail,filterbar,dialog,settings,states,month,slideshow,player,switch,list,values,folders,shortcuts"


def draw_bar(boxes, labels, cur):
    """`_draw_bar` of tvscreen.py: the labels, the current page's pill filled (dark text on the blue), the others in grey; no ring and no
    dark pill, because the focus is not on the bar."""
    for b in boxes:
        if b.name.startswith("pill") and b.name[4:].isdigit():
            k = int(b.name[4:])
            b.text = labels[k] if k < len(labels) else u""
            b.fg = "#07121f" if k == cur else "#9BA4AE"
    slot = [b for b in boxes if b.name == "pill%d" % cur][0]
    out = []
    for b in boxes:
        if b.name in ("pill_dark", "pill_ring"):
            continue
        if b.name == "pill_on":
            b.x, b.w = slot.x, slot.w
        out.append(b)
    return out


def drop(boxes, names=(), prefixes=(), empty_square=()):
    out = []
    for b in boxes:
        if b.name in names or any(b.name.startswith(p) for p in prefixes):
            continue
        if b.name in empty_square:
            continue
        out.append(b)
    return out


def _font_css():
    """Source Sans 3 (the web interface's font, narrower than the stock fonts of this machine): the box's own skin font is not known here."""
    d = os.path.join(HERE, "..", "..", "docs", "design", "website-sketch", "fonts")
    out = ""
    for w in (400, 700):
        f = os.path.join(d, "source-sans-3-latin-%d-normal.woff2" % w)
        if os.path.exists(f):
            out += "@font-face{font-family:'Source Sans 3';font-weight:%d;src:url('file://%s') format('woff2')}" % (w, os.path.abspath(f))
    return out


FONT_CSS = _font_css()
RINGS = []  # the ring round a card: a border over the picture, put into the page at the end of `render`
CLOCK = (u"19:50", u"Wed 23.09.")  # the demo evening of the web pictures, so the pictures tell one story


def mark_first(boxes, what, index=0):
    """The cursor: a row's highlight under the list's text, or the ring round the first card of a grid (the preview draws neither)."""
    i = [n for n, b in enumerate(boxes) if b.listbox is not None][0]
    lst = boxes[i]
    if what == "row":
        x, y, w, h = lst.x - 10, lst.y - 4 + 100 * index, lst.w + 20, 100
        box = P.Box("widget", "sel", x, y, w, h)
        box.bg, box.radius = "#2a3441", 16
    else:
        cx, cy, cw, ch = lst.listbox[1][0][:4]
        L = P.layout  # the selection ring is the whole card (band, poster and caption): the cell of the grid, `ring_grid.png`
        RINGS.append((cx - L.GRID_GRID_E1_POS_X, cy - L.GRID_GRID_E1_POS_Y, L.GRID_GRID_ITEM_W, L.GRID_GRID_ITEM_H))
        return boxes
    box.z = lst.z
    boxes.insert(i, box)
    return boxes


def render(kind, scene, pills, hide=(), tabs=None, tab_active=None, cursor=None, cursor_index=0, cover=None):
    html, boxes, bar = P.render_page(kind, scene)
    for b in boxes:
        if b.name == "global.CurrentTime":
            b.text = CLOCK[0] if b.size > 30 else CLOCK[1]
    if cursor:
        boxes = mark_first(boxes, cursor, cursor_index)
    boxes = draw_bar(boxes, pills[0], pills[1])
    if cover:  # the folder screen puts the picture of the focused recording under the side text, a poster's shape (layout.RECS_COVER_*)
        for b in boxes:
            if b.name == "cover":
                b.x, b.y, b.w, b.h = P.layout.RECS_COVER_X, P.layout.RECS_COVER_Y, P.layout.RECS_COVER_W, P.layout.RECS_COVER_H
    boxes = drop(boxes, names=hide)
    # the key squares only where a key has a label
    live = {c for c in ("red", "green", "yellow", "blue") if P.TEXT.get("key_" + c)}
    boxes = [b for b in boxes if not (b.name.startswith("keysq_") and b.name[6:] not in live)]
    for b in boxes:
        if b.name.startswith("tb_t") and b.name[4:].isdigit():
            b.size = 24  # a long tab name ("Continue watching") stays on one line in the chip
    if tabs is not None:
        shown = len([t for t in tabs if t])
        boxes = [b for b in boxes if not (b.name.startswith("tb_") and b.name[3] in "bt" and int(b.name[4:]) >= shown)]
        for b in boxes:
            if b.name == "tb_ring":
                b.x = [bb for bb in boxes if bb.name == "tb_b%d" % tab_active][0].x - 6
    if tab_active is not None:
        for b in boxes:
            if b.name == "tb_ring":
                b.bg = None  # no focus ring on the tab row: the focus is in the list
            if b.name == "tb_b%d" % tab_active:
                b.bg = "#3a4350"  # the open tab is the lit chip
    page = P.to_html("DreamHub TV %s" % kind, P.common.COLOURS["background"], boxes)
    page = page.replace("</style>", FONT_CSS + "#s div{white-space:pre-line}</style>", 1)  # a text widget keeps its line breaks
    rings = "".join('<div style="position:absolute;left:%dpx;top:%dpx;width:%dpx;height:%dpx;border:5px solid #fff;border-radius:22px;box-sizing:border-box;z-index:999"></div>' % r for r in RINGS)
    del RINGS[:]
    assert page.endswith("\n</div>")
    return page[:-len("</div>")] + rings + "</div>"  # inside the screen's own box, after its last widget


def screenshot(chrome, html_path, png_path):
    env = dict(os.environ)
    cmd = [chrome, "--headless", "--no-sandbox", "--disable-gpu", "--hide-scrollbars", "--force-device-scale-factor=0.75",
           "--window-size=%d,%d" % (P.W, P.H), "--screenshot=" + png_path, "file://" + os.path.abspath(html_path)]
    r = subprocess.run(cmd, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=120)
    if r.returncode != 0 or not os.path.exists(png_path):
        raise RuntimeError("screenshot failed: " + r.stderr.decode("utf-8", "replace")[:300])


def pages():
    """name -> html of each picture."""
    import facts
    out = {}
    # 1. the start page: the hero card (a continue card), six shortcut tiles, the row New. The facts on the tiles are the ones the plugin
    # draws from what the backend delivers (blocks/start.py `Tile.line`): a shortcut without a value says "OK opens it", *Continue watching*
    # and *TV picks for today* carry a count, *Next recording* the timer and the room left (hours_free of 872 GB).
    room = facts.hours_free(872307857817)
    P.TEXT.update({
        "hero_src": u"On: Home server", "hero_keys": u"", "hero_sub": u"Resume at 40%", "hero_title": u"The Beacon Keeper",
        "hero_play": u"Play", "hero_open": u"Details", "row_a": u"New", "status": STATUS, "evening": u"", "focus_title": u"", "focus_text": u"",
    })
    tiles = [(u"Continue watching", u"3 titles"), (u"TV picks for today", u"9 broadcasts tonight"),
             (u"Next recording", u"20:15  Island Hearts International  |  Room for %d h" % room), (u"Desk plug", u"On"),
             (u"Films", u"OK opens it"), (u"Photos", u"OK opens it")]  # an app tile carries its status, a shortcut only a count where the backend has one
    from blocks import start as startblock
    for i, (a, b) in enumerate(tiles):
        P.TEXT["sg_t%d" % i], P.TEXT["sg_s%d" % i] = a, startblock.cut(b)  # a half-width tile cuts its line (blocks/start.py `cut`)
    # the cards of *New*: (title, picture, badge, -, -): a badge only for a started title (the progress), no rating
    P.ROWS["grid"] = [(t[0], None, bdg, None, u"", u"") for t, bdg in zip(TITLES[:7], [u"40%", u"", u"", u"", u"", u"", u""])]
    keys("home")
    out["tv-home"] = render("home", "grid", real_bar("home"), hide=("hero_navpic", "sg_ring"))
    # 2. the Library: tabs as the plugin lists them (tv.tab.*), a poster grid; a card's label is `Title (year)`, the band over it names
    # the sources and the progress (blocks/grid.py `banner`)
    P.TEXT.update({"preview_title": u"The Beacon Keeper", "preview_facts": u"2023  \u00b7  Drama  \u00b7  1 h 48 min  \u00b7  Plex", "preview_rating": u"8.1"})
    tab_names = [u"Films", u"Series", u"Recordings", u"Continue watching", u"Watchlist"]
    for i, t in enumerate(tab_names + [u""]):
        P.TEXT["tb_t%d" % i] = t
    for i, t in enumerate([u"Plex", u"Unwatched", u"Drama", u"2020s"]):
        P.TEXT["af_t%d" % i] = t
    bands = [u"Plex+Box  40%", u"New  Plex", u"Jellyfin", u"Plex", u"Plex+Jellyfin", u"Box", u"New  Plex", u"Plex", u"Jellyfin  100%", u"Plex"]
    years = [2023, 2024, 2025, 2021, 2022, 2024, 2025, 2020, 2019, 2023]
    P.ROWS["grid"] = [(u"%s (%d)" % (t[0], y), None, u"", bd, u"", u"") for t, y, bd in zip(TITLES, years, bands)]
    # the poster hook finds the picture by the plain title
    for t in TITLES:
        POSTER_OF.setdefault(u"%s (%d)" % (t[0], years[TITLES.index(t)]), t)
    keys("grid")
    P.TEXT["status"] = u"1 / 10"  # pages/mediathek.py status_line: the cursor and the number of cards
    out["tv-library"] = render("mediathek", "grid", real_bar("mediathek"), hide=("af_ring",), tabs=tab_names, tab_active=0, cursor="card")
    # 3. Library, tab *Recordings*: the folder screen (pages/folders.py): folders first, then the recordings (a dot while not seen), the
    # focused one on the right with the picture, the date, the state, the size, the progress bar and the description (as `_entry` writes them)
    P.TEXT.update({"seasons": u"Recordings  \u203a  Living room", "side_title": u"Vesper Chimes",
                   "side_text": u"18.09. 20:15\nResume at 40%\n3.9 GB\n[#####.......] 40%\nA village choir on a night tour of three islands."})
    for i, t in enumerate(tab_names + [u""]):
        P.TEXT["tb_t%d" % i] = t
    P.ROWS["list"] = [(u"Coast Inspector /", u"Folder"), (u"Fjord Diaries /", u"Folder"),
                      (u"\u2022 The Island of Lighthouses", u"21.09. 20:15  \u00b7  Not seen  \u00b7  4.2 GB"),
                      (u"The Big Baking Duel", u"20.09. 20:15  \u00b7  Seen  \u00b7  5.1 GB"),
                      (u"Vesper Chimes", u"18.09. 20:15  \u00b7  Resume at 40%  \u00b7  3.9 GB"),
                      (u"The Frozen Lantern", u"15.09. 17:30  \u00b7  Seen  \u00b7  2.1 GB"),
                      (u"By Train Through the Alps", u"14.09. 18:30  \u00b7  Seen  \u00b7  2.8 GB"),
                      (u"Pepper Street", u"12.09. 20:15  \u00b7  Seen  \u00b7  3.3 GB")]
    P.TEXT["status"] = u"8 entries  \u00b7  Newest first"
    COVER["title"] = TITLES[1]
    keys("folders")
    P.TEXT["key_green"] = u"Seen / not seen"
    P.TEXT["key_hint"] = u"OK Play | EXIT Back"
    out["tv-recordings"] = render("folders", "page", real_bar("mediathek"), tabs=tab_names, tab_active=2, cursor="row", cursor_index=4, cover=True)
    return out


def main(argv=None):
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    a = ap.parse_args(argv)
    chrome = os.environ.get("DREAMHUB_CHROME") or P.find_chrome()
    if not chrome:
        sys.exit("no Chromium found (set DREAMHUB_CHROME)")
    os.makedirs(a.out, exist_ok=True)
    work = os.path.join(a.out, ".work")
    os.makedirs(work, exist_ok=True)
    for name, page in pages().items():
        hp = os.path.join(work, name + ".html")
        with open(hp, "w", encoding="utf-8") as f:
            f.write(page)
        screenshot(chrome, hp, os.path.join(a.out, name + ".png"))
        print(name)
    for f in os.listdir(work):
        os.remove(os.path.join(work, f))
    os.rmdir(work)


if __name__ == "__main__":
    main()

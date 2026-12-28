# -*- coding: utf-8 -*-
# The one place of the spacing and type grid of the TV screens (E3, written for 2560 x 1440; other desktops are
# scaled at the last step of composing a skin, blocks/scale.py). A skin fragment names a value as `$NAME` (upper case: a colour is
# written `$name`), `common.paint` puts the number in, so the menu bar and the pages built in stage 8
# (start, apps, switch) share one grid. The older fragments keep their numbers; they were written
# for the same margin (100) and start below the bar (BAR_H).
from __future__ import print_function

W, H = 2560, 1440
MARGIN = 100  # the left and right edge of every page
LEGACY_BAR_H = 96  # the bar of E3; the older fragments were drawn under it and are shifted down by BAR_H - LEGACY_BAR_H (common.compose)
BAR_H = 152  # the menu bar over the top of every page (the mock's 76 px at 1280 x 720, doubled)
PILL_SLOTS = 8  # the most pills the bar has room for
PILL_W, PILL_H = 270, 92  # one page in the bar (equal widths: the cursor's ring is placed by index)
PILL_GAP = 14
PILL_FONT = 32
LOGO = 72  # the logo's square in the bar
CLOCK_W = 200
GAP = 24  # between neighbouring tiles
TILE_H = 150  # one small tile (the start page's right column, an app)
TILE_W = 760
BODY_TOP = 186  # the first line under the bar
TITLE_FONT = 48
TEXT_FONT = 32
SMALL_FONT = 26
KEYBAR_Y = 1365  # the four colour key labels (common.xml)

# the bar's pills fill what is left between the logo and the clock
PILLS_X = MARGIN + LOGO + 30
PILLS_W = W - MARGIN - CLOCK_W - GAP - PILLS_X
CLOCK_X = W - MARGIN - CLOCK_W
PILL_Y = (BAR_H - PILL_H) // 2
LOGO_Y = (BAR_H - LOGO) // 2
RING = 6  # the white ring round the pill that has the cursor
BAR_SHIFT = BAR_H - LEGACY_BAR_H


def pill_x(slot):
    return PILLS_X + slot * (PILL_W + PILL_GAP)


for _k in range(PILL_SLOTS):
    globals()["PILL_X%d" % _k] = pill_x(_k)

# the start page B
HERO_W, HERO_H = 1400, 560
START_TILE_H = 187  # a tile of the start page's column (three of them next to the hero, the mock's right column)
HERO_Y = BODY_TOP
HERO_PIC_W, HERO_PIC_H = 360, 540
HERO_PIC_X = MARGIN + HERO_W - HERO_PIC_W - 20
HERO_PIC_Y = HERO_Y + 10
HERO_TEXT_X = MARGIN + 44
HERO_TEXT_W = HERO_PIC_X - HERO_TEXT_X - 30
HERO_TITLE_Y = HERO_Y + 200
HERO_BTN_Y = HERO_Y + HERO_H - 120
HERO_BTN_W, HERO_BTN_H = 360, 76
HERO_OPEN_X = HERO_TEXT_X + HERO_BTN_W + 20
START_TILES_H = 3 * START_TILE_H  # three tiles in the column
START_TILE_BG = START_TILE_H - 14
TILES_X = MARGIN + HERO_W + GAP
TILES_W = W - MARGIN - TILES_X
START_TILE_TEXT_W = TILES_W - 68
HERO_TEXT_Y = HERO_Y + 140
HERO_SRC_Y = HERO_Y + 56  # the line of the sources that hold the title, and the position among the continue cards
HERO_SRC_H = 56
HERO_NAV_W, HERO_NAV_H = 366, 64  # the position marker of the big card: a picture (hnav_<n>_<i>.png, dev/make_hero_nav.py)
HERO_NAV_X = HERO_PIC_X - 30 - HERO_NAV_W
HERO_NAV_Y = HERO_SRC_Y - 4
HERO_SRC_W = HERO_NAV_X - HERO_TEXT_X - 20
HERO_KEYS_Y, HERO_KEYS_H = HERO_Y + 8, 44  # the words over the marker: how to change the card
NEW_HEAD_Y = BODY_TOP + HERO_H + 16  # the heading of the row *New*
NEW_Y = NEW_HEAD_Y + 70  # its cards


# *Heute Abend* as a grid: cards, four to a row
TG_COLS, TG_ROWS, TG_GAP = 4, 3, 40  # three rows: the detail strip under the cards (TG_STRIP_*)
TG_X, TG_Y = MARGIN, 390
TG_W = (W - 2 * MARGIN - (TG_COLS - 1) * TG_GAP) // TG_COLS
TG_H = 140  # (170 before the detail strip: the strip needs the room for the guide text)
TG_STRIP_Y = TG_Y + TG_ROWS * (TG_H + TG_GAP) + 10  # the detail strip under the cards: a panel with the title and two lines
TG_STRIP_H = 1250 - TG_STRIP_Y
# the grid as one native grid list (blocks/tgrid.xml): a cell is a card and half the gap round it; the list draws the ring and scrolls
TGRID_PAD = TG_GAP // 2
TGRID_TGRID_X = TG_X - TGRID_PAD
TGRID_TGRID_Y = TG_Y - TGRID_PAD
TGRID_TGRID_ITEM_W = TG_W + 2 * TGRID_PAD
TGRID_TGRID_ITEM_H = TG_H + 2 * TGRID_PAD
TGRID_TGRID_W = TG_COLS * TGRID_TGRID_ITEM_W
TGRID_TGRID_H = TG_ROWS * TGRID_TGRID_ITEM_H
TGRID_TGRID_E2_POS_X = TGRID_PAD  # the rounded card (tile_tonight.png) sits inside the ring's cell
TGRID_TGRID_E2_POS_Y = TGRID_PAD
TGRID_TGRID_E2_SIZE_W = TG_W
TGRID_TGRID_E2_SIZE_H = TG_H
TGRID_TGRID_E3_POS_X = TGRID_PAD + 24
TGRID_TGRID_E3_POS_Y = TGRID_PAD + 14
TGRID_TGRID_E3_SIZE_W = TG_W - 48
TGRID_TGRID_E3_SIZE_H = 46
TGRID_TGRID_E4_POS_X = TGRID_PAD + 24
TGRID_TGRID_E4_POS_Y = TGRID_PAD + 14 + 46
TGRID_TGRID_E4_SIZE_W = TG_W - 48
TGRID_TGRID_E4_SIZE_H = TG_H - 14 - 46 - 14
TGRID_TGRID_FONT1 = 34
TGRID_TGRID_FONT2 = 28


# rounded building blocks (blocks/chips.py): the pools of chips, tiles, buttons and cards (U2)
CHIP_RADIUS = 28  # the corner of a tile, a button and a card (a pill of the bar has its own, see states.xml)
START_TILE_COUNT = 3  # the tiles of the start page's column
START_TILE_GAP = START_TILE_H - START_TILE_BG  # between two tiles, also between the two columns of the grid
START_GRID_COLS, START_GRID_COUNT = 2, 6  # PLAN_TV_HOME_SHORTCUTS D3: more than three tiles are a 2 x 3 grid beside the hero (the tiles are half as wide, as high)
START_GRID_W = (TILES_W - START_TILE_GAP) // START_GRID_COLS
DETAIL_BTN_X, DETAIL_BTN_Y = 680, 870  # the film page's buttons under the summary panel
DETAIL_BTN_W, DETAIL_BTN_H, DETAIL_BTN_GAP = 520, 90, 20
DETAIL_BTN_COUNT = 3  # play or continue, mark as seen, the watchlist
SEASON_Y = 150  # the series page's strip of season cards
SEASON_W, SEASON_H, SEASON_GAP = 300, 112, 16
SEASON_COUNT = 7  # cards shown at once (a window of the strip follows the cursor)

# the filter panel (U4, the mock's board 4): a rounded panel at the right with the title and five rows (a small heading, a row of chips)
FP_W = 860  # the mock's 430
FP_X = W - MARGIN - FP_W
FP_Y = BODY_TOP
FP_H = H - BODY_TOP - 108 - 24  # the panel runs down to the key bar (108 high) with a small gap: a side panel over the whole height
FP_PAD = 40
FP_TITLE_Y = FP_Y + 28
FP_TITLE_H = 64
FP_ROW0_Y = FP_Y + 110  # the heading of the first row
FP_ROW_H = 200  # one group: heading, chips, space (the panel is as tall as the screen allows)
FP_HEAD_H = 34
FP_CHIPS_DY = 40  # the chips start this far under the heading
FP_CHIP_H = 72
FP_CHIP_W = 252
FP_CHIP_GAP = 12
FP_CHIPS = 3  # chips of a row shown at a time (the row slides round the cursor)
FP_ROWS = 5  # source, status, genre, decade, sort
# the tab row (Mediathek, other boxes): rounded chips under the header
TB_X = MARGIN
TB_Y = 296  # (the old tab list's 240 and the bar's shift)
TB_W, TB_H, TB_GAP = 222, 56, 10
TB_COUNT = 6  # the most tabs a page has (the Mediathek: five tabs, Discover being the last, and the Search pill; a box has four); more would slide round the cursor. Every widget costs about 9 ms when the screen opens
TB_FONT = 27
# the active filters of the Mediathek: rounded chips right of the tab row (the value of every filter that is set, the sort when it is not the default)
AF_X = TB_X + TB_COUNT * (TB_W + TB_GAP) + 20  # behind the last tab slot, so the chips never cover the Search pill (F-110)
AF_Y = TB_Y
AF_W, AF_H, AF_GAP = 226, TB_H, 10
AF_COUNT = 4
AF_FONT = 24
# while the filter panel is open the grid gives up the columns the panel covers: as many as fit left of it (the panel sits at the end side)
GRID_PANEL_GAP = 40
STAR_SIZE = 48  # src/star.png
STAR_X = 2284  # the rating of the focused title and of the film page: a star and the number, right-hand end of the title row
STAR_RATING_X = STAR_X + STAR_SIZE + 6
STAR_RATING_W = 2460 - STAR_RATING_X
FP_Z = 4  # over the grid, under the chips (their pool sits at FP_Z + 2)
FP_COUNT_W = 200
FP_CHIP_FONT = 26  # "Zuletzt hinzugefügt" has to fit one line
FP_CHIP_PAD = 6  # the right-hand "3 / 12" of a long row
FP_TITLE_FONT = 44
FP_HEAD_FONT = 24

# the colours of the three states of a chip, per style: normal, current (the chosen one, filled) and cursor (lit, with the ring);
# `fg` is the one line (or the lower of two), `fg2` the upper line of a two-line chip
STYLES = {
    "pill": {"normal": "#262e39", "current": "#6AA6E8", "cursor": "#3a4756", "ring": "#ffffff",
             "fg_normal": "#9BA4AE", "fg_current": "#07121f", "fg_cursor": "#ffffff",
             "fg2_normal": "#9BA4AE", "fg2_current": "#07121f", "fg2_cursor": "#ffffff"},
    "tile": {"normal": "#161b21", "current": "#2e4666", "cursor": "#2e4666", "ring": "#ffffff",
             "fg_normal": "#ffffff", "fg_current": "#ffffff", "fg_cursor": "#ffffff",
             "fg2_normal": "#9ba4ae", "fg2_current": "#dfe8ff", "fg2_cursor": "#dfe8ff"},
    "button": {"normal": "#262e39", "current": "#2f6fed", "cursor": "#2f6fed", "ring": "#ffffff",
               "fg_normal": "#ffffff", "fg_current": "#ffffff", "fg_cursor": "#ffffff",
               "fg2_normal": "#ffffff", "fg2_current": "#ffffff", "fg2_cursor": "#ffffff"},
    "card": {"normal": "#262e39", "current": "#6AA6E8", "cursor": "#3a4756", "ring": "#ffffff",
             "fg_normal": "#cfd8e8", "fg_current": "#07121f", "fg_cursor": "#ffffff",
             "fg2_normal": "#ffffff", "fg2_current": "#07121f", "fg2_cursor": "#ffffff"},
}


# --- every number and colour of the skin fragments (U3): `<FRAGMENT>_<WIDGET>_<PART>`, the mock's value doubled for the 2560 x 1440 skin
# (docs/design/TV_LAYOUT_TABLE.md maps them to the mock); a fragment writes `$NAME`, `common.paint` puts the value in. A new loose number in a
# fragment fails tests/test_layout_tokens.py. Colours: COL_* as `#rrggbb` (a widget), COLX_* as `0xrrggbb` (a list template).
COLX_ACCENT = '0x6aa6e8'
COLX_BLUE = '0x2f6fed'
COLX_DFE8FF = '0xdfe8ff'
COLX_GOLD = '0xffd24a'
COLX_HEADING = '0x8fb4ff'
COLX_MUTED = '0x9ba4ae'
COLX_PANEL = '0x161b21'
COLX_TAB_CURSOR = '0x46566e'
COLX_TAB_TEXT = '0x9aa7b8'
COLX_TILE = '0x1c222b'
COLX_TILE_CURSOR = '0x2e4666'
COLX_TILE_EDGE = '0x28343b'
COLX_WHITE = '0xffffff'
COL_ACCENT = '#6AA6E8'
COL_BACKGROUND = '#10141a'
COL_BAR = '#0c0f13'
COL_BAR_LINE = '#1d232b'
COL_BLACK_TEXT = '#111111'
COL_PHOTO_BACK = '#000000'
COL_BUTTON2 = '#3a4350'
COL_CHIP = '#262e39'
COL_HERO = '#18202b'
COL_KEY_BLUE = '#1e88e5'
COL_KEY_GREEN = '#43a047'
COL_KEY_RED = '#e53935'
COL_KEY_YELLOW = '#fdd835'
COL_MUTED = '#9BA4AE'
COL_ORANGE = '#E0A23B'
COL_PANEL = '#161b21'
COL_STATE_TEXT = '#e6e9ec'
COL_WHITE = '#ffffff'

# apps.xml
APPS_APPS_W = 2360
APPS_APPS_H = 920
APPS_APPS_E2_POS_X = 15  # the rounded tile (tile_apps.png) sits inside the ring's cell
APPS_APPS_E2_POS_Y = 10
APPS_APPS_E2_SIZE_W = 560
APPS_APPS_E2_SIZE_H = 420
APPS_APPS_E3_POS_X = 36
APPS_APPS_E3_POS_Y = 34
APPS_APPS_E3_SIZE_W = 140
APPS_APPS_E3_SIZE_H = 130
APPS_APPS_E4_POS_X = 36
APPS_APPS_E4_POS_Y = 196
APPS_APPS_E4_SIZE_W = 488
APPS_APPS_E4_SIZE_H = 64
APPS_APPS_E5_POS_X = 36
APPS_APPS_E5_POS_Y = 266
APPS_APPS_E5_SIZE_W = 488
APPS_APPS_E5_SIZE_H = 120
APPS_APPS_FONT1 = 46
APPS_APPS_FONT2 = 32
APPS_APPS_FONT3 = 96
APPS_APPS_ITEM_W = 590
APPS_APPS_ITEM_H = 440

# board.xml
BOARD_ROW_A_W = 2300
BOARD_ROW_A_H = 50
BOARD_ROW_A_FONT = 40
BOARD_GRID_X = 90
BOARD_GRID_W = 2330
BOARD_GRID_H = 470
BOARD_GRID_E1_POS_X = 30
BOARD_GRID_E1_SIZE_W = 270
BOARD_GRID_E1_SIZE_H = 405
BOARD_GRID_E2_POS_X = 10
BOARD_GRID_E2_POS_Y = 408
BOARD_GRID_E2_SIZE_W = 310
BOARD_GRID_E2_SIZE_H = 58
BOARD_GRID_E3_POS_X = 30
BOARD_GRID_E3_POS_Y = 371
BOARD_GRID_E3_SIZE_W = 270
BOARD_GRID_E3_SIZE_H = 34
BOARD_GRID_E4_POS_X = 34
BOARD_GRID_E4_POS_Y = 371
BOARD_GRID_E4_SIZE_W = 262
BOARD_GRID_E4_SIZE_H = 34
BOARD_GRID_FONT1 = 25  # two caption lines end above the ring (4 px) at the cell edge
BOARD_GRID_FONT2 = 30
BOARD_GRID_ITEM_W = 330
BOARD_GRID_ITEM_H = 470
BOARD_EVENING_Y = 1196
BOARD_EVENING_W = 2360
BOARD_EVENING_H = 36
BOARD_EVENING_FONT = 28
BOARD_FOCUS_TITLE_Y = 1236
BOARD_FOCUS_TITLE_W = 1400
BOARD_FOCUS_TITLE_H = 54
BOARD_FOCUS_TITLE_FONT = 40
BOARD_FOCUS_TEXT_X = 1500
BOARD_FOCUS_TEXT_Y = 1236
BOARD_FOCUS_TEXT_W = 960
BOARD_FOCUS_TEXT_H = 54
BOARD_FOCUS_TEXT_FONT = 30

# common.xml
# The key bar of the mock (docs/design/tv-mock-2.html, ".keys": a dark band, a small rounded colour square and the label per key; 54 px
# at 1280 x 720, doubled). The square shows only while its key has a label. Four colour slots 480 apart and a right-aligned hint (OK / EXIT).
KEYBAR_H = 108
KEYBAR_BAND_Y = H - KEYBAR_H
KEYSQ = 28
KEYSQ_RADIUS = 8
KEYSQ_Y = KEYBAR_BAND_Y + (KEYBAR_H - KEYSQ) // 2
KEYLBL_H = 60
KEYLBL_Y = KEYBAR_BAND_Y + (KEYBAR_H - KEYLBL_H) // 2
KEYLBL_W = 430
KEYLBL_FONT = 36
KEYHINT_FONT = 32
KEYLBL_DX = 46  # label right of its square
KEYSLOT = 480  # four colour slots, the fifth (right) holds the fixed OK / EXIT hint
KEYSQ_X0 = 72  # the mock's 36 px page margin, doubled
KEYSQ_X1 = KEYSQ_X0 + KEYSLOT
KEYSQ_X2 = KEYSQ_X0 + 2 * KEYSLOT
KEYSQ_X3 = KEYSQ_X0 + 3 * KEYSLOT
KEYLBL_X0 = KEYSQ_X0 + KEYLBL_DX
KEYLBL_X1 = KEYSQ_X1 + KEYLBL_DX
KEYLBL_X2 = KEYSQ_X2 + KEYLBL_DX
KEYLBL_X3 = KEYSQ_X3 + KEYLBL_DX
KEYLBL_BLUE_W = 260  # the fourth label is always short (More, Actions, Bouquet; Mehr, Aktionen ...), so the hint may start sooner
KEYHINT_X = KEYLBL_X3 + KEYLBL_BLUE_W + 30  # the OK / EXIT hint takes all the room right of the fourth label: it is the one text of the bar that must never be cut
KEYHINT_W = W - KEYSQ_X0 - KEYHINT_X  # right-aligned to the page margin
COL_KEYSQ_RED = '#e0453a'
COL_KEYSQ_GREEN = '#3fae6b'
COL_KEYSQ_YELLOW = '#e3b13c'
COL_KEYSQ_BLUE = '#4a8be0'
COMMON_STATUS_X = 100
COMMON_STATUS_Y = 1300
COMMON_STATUS_W = 2360
COMMON_STATUS_H = 32
COMMON_STATUS_FONT = 26

# cover.xml
COVER_COVER_X = 1400
COVER_COVER_Y = 710
COVER_COVER_W = 420
COVER_COVER_H = 420

# nowplaying.xml (the open album of the music page): the cover top left of the right panel, the song and its artist beside it, under them the
# time bar (a track and a fill that tvscreen resizes), the two times and the keys that work. The albums list keeps the cover and the text where they were.
NOWPLAYING_COVER_X, NOWPLAYING_COVER_Y = 1400, 410
NOWPLAYING_TITLE_X, NOWPLAYING_TITLE_Y, NOWPLAYING_TITLE_W, NOWPLAYING_TITLE_H = 1860, 410, 560, 170
NOWPLAYING_TEXT_X, NOWPLAYING_TEXT_Y, NOWPLAYING_TEXT_W, NOWPLAYING_TEXT_H = 1860, 600, 560, 230
NOWPLAYING_BAR_X, NOWPLAYING_BAR_Y, NOWPLAYING_BAR_W, NOWPLAYING_BAR_H = 1400, 868, 1020, 36
NOWPLAYING_BAR_RADIUS = 18
NOWPLAYING_ELAPSED_X, NOWPLAYING_ELAPSED_Y, NOWPLAYING_ELAPSED_W, NOWPLAYING_ELAPSED_H, NOWPLAYING_TIME_FONT = 1400, 918, 300, 56, 44
NOWPLAYING_TOTAL_X, NOWPLAYING_TOTAL_Y, NOWPLAYING_TOTAL_W, NOWPLAYING_TOTAL_H = 2120, 918, 300, 56
NOWPLAYING_HINT_X, NOWPLAYING_HINT_Y, NOWPLAYING_HINT_W, NOWPLAYING_HINT_H, NOWPLAYING_HINT_FONT = 1400, 1010, 1020, 210, 28

# detail.xml
# the rounded panels of the film and series pages (U5): the summary, the places, the episode list, the episode's text
PANEL_RADIUS = 28
DETAIL_PANEL_X, DETAIL_PANEL_Y, DETAIL_PANEL_W, DETAIL_PANEL_H = 640, 370, 1820, 470
DETAIL_WPANEL_X, DETAIL_WPANEL_Y, DETAIL_WPANEL_W, DETAIL_WPANEL_H = 640, 990, 1820, 270
EPISODES_LPANEL_X, EPISODES_LPANEL_Y, EPISODES_LPANEL_W, EPISODES_LPANEL_H = 100, 350, 1220, 900
EPISODES_RPANEL_X, EPISODES_RPANEL_Y, EPISODES_RPANEL_W, EPISODES_RPANEL_H = 1360, 350, 1100, 900
# U6: the list / detail pair (boxes, tonight, music, photos): a rounded panel each side under the tab row
LISTDETAIL_LPANEL_X, LISTDETAIL_LPANEL_Y, LISTDETAIL_LPANEL_W, LISTDETAIL_LPANEL_H = 100, 370, 1220, 880
LISTDETAIL_RPANEL_X, LISTDETAIL_RPANEL_Y, LISTDETAIL_RPANEL_W, LISTDETAIL_RPANEL_H = 1360, 370, 1100, 880
# The Recordings page: the cover file of the recording under the cursor, a poster's shape (2:3) under the side text.
RECS_COVER_X, RECS_COVER_Y, RECS_COVER_W, RECS_COVER_H = 1400, 800, 260, 390
# U6: the settings list in one rounded panel
SETTINGS_PANEL_X, SETTINGS_PANEL_Y, SETTINGS_PANEL_W, SETTINGS_PANEL_H = 100, 196, 2360, 1054
# U6: the month: the grid and the day's events in rounded panels, the chosen day as a rounded ring
MONTH_LPANEL_X, MONTH_LPANEL_Y, MONTH_LPANEL_W, MONTH_LPANEL_H = 100, 290, 1220, 860
MONTH_RPANEL_X, MONTH_RPANEL_Y, MONTH_RPANEL_W, MONTH_RPANEL_H = 1360, 290, 1100, 860
MONTH_DAY_W, MONTH_DAY_H, MONTH_DAY_RADIUS = 163, 112, 24  # the ring of the chosen day (a cell is 171 x 120)
DETAIL_HERO_X = 100
DETAIL_HERO_Y = 150
DETAIL_HERO_W = 480
DETAIL_HERO_H = 720
DETAIL_DETAIL_TITLE_X = 640
DETAIL_DETAIL_TITLE_Y = 150
DETAIL_DETAIL_TITLE_W = 1820
DETAIL_DETAIL_TITLE_H = 110
DETAIL_DETAIL_TITLE_FONT = 56
DETAIL_DETAIL_FACTS_X = 640
DETAIL_DETAIL_FACTS_Y = 270
DETAIL_DETAIL_FACTS_W = STAR_X - DETAIL_DETAIL_FACTS_X - 24
DETAIL_DETAIL_FACTS_H = 80
DETAIL_DETAIL_FACTS_FONT = 32
DETAIL_STAR_X = STAR_X
DETAIL_STAR_Y = DETAIL_DETAIL_FACTS_Y - 4
DETAIL_RATING_X = STAR_RATING_X
DETAIL_RATING_W = STAR_RATING_W
DETAIL_RATING_FONT = 32
DETAIL_DETAIL_TEXT_X = 680
DETAIL_DETAIL_TEXT_Y = 400
DETAIL_DETAIL_TEXT_W = 1740
DETAIL_DETAIL_TEXT_H = 410
DETAIL_DETAIL_TEXT_FONT = 32
DETAIL_DETAIL_LABEL_X = 680
DETAIL_DETAIL_LABEL_Y = 1012
DETAIL_DETAIL_LABEL_W = 1740
DETAIL_DETAIL_LABEL_H = 50
DETAIL_DETAIL_LABEL_FONT = 34
DETAIL_MENU_LIST_X = 680
DETAIL_MENU_LIST_Y = 392
DETAIL_MENU_LIST_W = 1740
DETAIL_MENU_LIST_H = 420
DETAIL_MENU_LIST_E1_POS_X = 14
DETAIL_MENU_LIST_E1_SIZE_W = 1700
DETAIL_MENU_LIST_E1_SIZE_H = 62
DETAIL_MENU_LIST_FONT1 = 36
DETAIL_MENU_LIST_ITEM_H = 66
DETAIL_DETAIL_WHERE_X = 680
DETAIL_DETAIL_WHERE_Y = 1070
DETAIL_DETAIL_WHERE_W = 1740
DETAIL_DETAIL_WHERE_H = 170
DETAIL_DETAIL_WHERE_FONT = 30

# dialog.xml
DIALOG_LBL1_X = 560
DIALOG_LBL1_Y = 300
DIALOG_LBL1_W = 1440
DIALOG_LBL1_H = 900
DIALOG_LBL1_RADIUS = 32
DIALOG_LINE_H = 46  # one line of the text body (font 34)
DIALOG_PIN_H = 150  # the PIN dots and the multi-tap strip
DIALOG_KEYS_W = 260  # the key column of the help dialog (key names left, what they do right)
DIALOG_PAD = 50  # under the last line
DIALOG_MIN_H = 300
DIALOG_QR = 620  # the QR code of the phone dialog, large enough to scan from the sofa (the picture is asked for at 512 and scaled up, square)
DIALOG_QR_X, DIALOG_QR_Y = 620, 430
DIALOG_BTN_W, DIALOG_BTN_H, DIALOG_BTN_GAP = 400, 76, 30  # the buttons of a question: two side by side, the row under the text
DIALOG_QR_GAP = 40  # between the code and the text beside it
DIALOG_DIALOG_TITLE_X = 620
DIALOG_DIALOG_TITLE_Y = 330
DIALOG_DIALOG_TITLE_W = 1320
DIALOG_DIALOG_TITLE_H = 90
DIALOG_DIALOG_TITLE_FONT = 48
DIALOG_DIALOG_TEXT_X = 620
DIALOG_DIALOG_TEXT_Y = 430
DIALOG_DIALOG_TEXT_W = 1320
DIALOG_DIALOG_TEXT_H = 570
DIALOG_DIALOG_TEXT_FONT = 34
DIALOG_DIALOG_LIST_X = 620
DIALOG_DIALOG_LIST_Y = 430
DIALOG_DIALOG_LIST_W = 1320
DIALOG_DIALOG_LIST_H = 570
DIALOG_DIALOG_LIST_E1_POS_X = 14
DIALOG_DIALOG_LIST_E1_SIZE_W = 1290
DIALOG_DIALOG_LIST_E1_SIZE_H = 66
DIALOG_DIALOG_LIST_FONT1 = 38
DIALOG_DIALOG_LIST_ITEM_H = 72
DIALOG_DIALOG_INPUT_X = 620
DIALOG_DIALOG_INPUT_Y = 1010
DIALOG_DIALOG_INPUT_W = 1320
DIALOG_DIALOG_INPUT_H = 70
DIALOG_DIALOG_INPUT_FONT = 56
DIALOG_DIALOG_STRIP_X = 620
DIALOG_DIALOG_STRIP_Y = 1085
DIALOG_DIALOG_STRIP_W = 1320
DIALOG_DIALOG_STRIP_H = 60
DIALOG_DIALOG_STRIP_FONT = 30

# episodes.xml
EPISODES_CHIPS_X = 100
EPISODES_CHIPS_Y = 290
EPISODES_CHIPS_W = 2360
EPISODES_CHIPS_H = 46
EPISODES_CHIPS_FONT = 30
EPISODES_LIST_X = 110
EPISODES_LIST_Y = 370
EPISODES_LIST_W = 1200
EPISODES_LIST_H = 880
EPISODES_LIST_E1_POS_X = 10
EPISODES_LIST_E1_SIZE_W = 1180
EPISODES_LIST_E1_SIZE_H = 56
EPISODES_LIST_E2_POS_X = 10
EPISODES_LIST_E2_POS_Y = 56
EPISODES_LIST_E2_SIZE_W = 1180
EPISODES_LIST_E2_SIZE_H = 36
EPISODES_LIST_FONT1 = 34
EPISODES_LIST_FONT2 = 26
EPISODES_LIST_ITEM_H = 100
EPISODES_STILL_X = 1400
EPISODES_STILL_Y = 380
EPISODES_STILL_W = 640
EPISODES_STILL_H = 360
EPISODES_SIDE_TITLE_X = 1400
EPISODES_SIDE_TITLE_Y = 760
EPISODES_SIDE_TITLE_W = 1020
EPISODES_SIDE_TITLE_H = 100
EPISODES_SIDE_TITLE_FONT = 44
EPISODES_SIDE_FACTS_X = 1400
EPISODES_SIDE_FACTS_Y = 864
EPISODES_SIDE_FACTS_W = 1020
EPISODES_SIDE_FACTS_H = 50
EPISODES_SIDE_FACTS_FONT = 32
EPISODES_SIDE_TEXT_X = 1400
EPISODES_SIDE_TEXT_Y = 930
EPISODES_SIDE_TEXT_W = 1020
EPISODES_SIDE_TEXT_H = 300
EPISODES_SIDE_TEXT_FONT = 32

# fallback.xml
FALLBACK_LBL1_H = 110
FALLBACK_FB_TITLE_X = 100
FALLBACK_FB_TITLE_Y = 20
FALLBACK_FB_TITLE_W = 1700
FALLBACK_FB_TITLE_H = 70
FALLBACK_FB_TITLE_FONT = 48
FALLBACK_GLOBAL_CURRENTTIME_X = 2160
FALLBACK_GLOBAL_CURRENTTIME_Y = 20
FALLBACK_GLOBAL_CURRENTTIME_W = 300
FALLBACK_GLOBAL_CURRENTTIME_H = 70
FALLBACK_GLOBAL_CURRENTTIME_FONT = 48

# fallback_keys.xml

# filterbar.xml
FILTERBAR_CHIPS_X = 100
FILTERBAR_CHIPS_Y = 258
FILTERBAR_CHIPS_W = 2360
FILTERBAR_CHIPS_H = 42
FILTERBAR_CHIPS_FONT = 28

# grid.xml
GRID_PREVIEW_TITLE_X = 100
GRID_PREVIEW_TITLE_Y = 104
GRID_PREVIEW_TITLE_W = STAR_X - GRID_PREVIEW_TITLE_X - 24  # the rating sits at the end of the row
GRID_PREVIEW_TITLE_H = 54
GRID_PREVIEW_TITLE_FONT = 44
GRID_PREVIEW_STAR_X = STAR_X
GRID_PREVIEW_STAR_Y = GRID_PREVIEW_TITLE_Y + 3
GRID_PREVIEW_RATING_X = STAR_RATING_X
GRID_PREVIEW_RATING_W = STAR_RATING_W
GRID_PREVIEW_RATING_FONT = 36
GRID_PREVIEW_FACTS_X = 100
GRID_PREVIEW_FACTS_Y = 176
GRID_PREVIEW_FACTS_W = 2360
GRID_PREVIEW_FACTS_H = 46
GRID_PREVIEW_FACTS_FONT = 32
GRID_GRID_X = 100
GRID_GRID_Y = 344
GRID_GRID_W = 2360
GRID_GRID_H = 904  # two rows of GRID_GRID_ITEM_H: ends above the status line
GRID_GRID_MARGIN_X = 20
GRID_GRID_E1_POS_X = 108  # the poster is 240 x 360: band, poster and caption fit two rows above the status line (U-fix: the band no longer covers the poster)
GRID_GRID_E1_POS_Y = 36  # 6 px under the ring's top edge: band 6..34, poster 36..396, caption 396..448 (the ring is 4 px at the cell's edge)
GRID_GRID_E1_SIZE_W = 240
GRID_GRID_E1_SIZE_H = 360
GRID_GRID_E2_POS_X = 20
GRID_GRID_E2_POS_Y = 396
GRID_GRID_E2_SIZE_W = 416
GRID_GRID_E2_SIZE_H = 52
GRID_GRID_E3_POS_X = 108
GRID_GRID_E3_SIZE_W = 240
GRID_GRID_E3_POS_Y = 6
GRID_GRID_E3_SIZE_H = 28
GRID_GRID_FONT1 = 23
GRID_GRID_FONT2 = 24
GRID_GRID_ITEM_W = 456
GRID_GRID_ITEM_H = 452
GRID_PANEL_COLUMNS = (FP_X - GRID_GRID_X - GRID_PANEL_GAP) // GRID_GRID_ITEM_W  # the columns left of the open filter panel
GRID_PANEL_W = GRID_PANEL_COLUMNS * GRID_GRID_ITEM_W + 2 * GRID_GRID_MARGIN_X
GRID_TEXTLIST_X = 100
GRID_TEXTLIST_Y = 304
GRID_TEXTLIST_W = 2360
GRID_TEXTLIST_H = 976
GRID_TEXTLIST_E1_POS_X = 10
GRID_TEXTLIST_E1_SIZE_W = 1900
GRID_TEXTLIST_E1_SIZE_H = 72
GRID_TEXTLIST_E2_POS_X = 1920
GRID_TEXTLIST_E2_SIZE_W = 400
GRID_TEXTLIST_E2_SIZE_H = 72
GRID_TEXTLIST_FONT1 = 38
GRID_TEXTLIST_ITEM_H = 72

# listdetail.xml
LISTDETAIL_SEASONS_X = 100
LISTDETAIL_SEASONS_Y = 196
LISTDETAIL_SEASONS_W = 2360
LISTDETAIL_SEASONS_H = 60
LISTDETAIL_SEASONS_FONT = 38
LISTDETAIL_LIST_X = 110
LISTDETAIL_LIST_Y = 390
LISTDETAIL_LIST_W = 1200
LISTDETAIL_LIST_H = 840
LISTDETAIL_LIST_E1_POS_X = 10
LISTDETAIL_LIST_E1_SIZE_W = 1180
LISTDETAIL_LIST_E1_SIZE_H = 56
LISTDETAIL_LIST_E2_POS_X = 10
LISTDETAIL_LIST_E2_POS_Y = 56
LISTDETAIL_LIST_E2_SIZE_W = 1180
LISTDETAIL_LIST_E2_SIZE_H = 36
LISTDETAIL_LIST_FONT1 = 34
LISTDETAIL_LIST_FONT2 = 26
LISTDETAIL_LIST_ITEM_H = 100
LISTDETAIL_SIDE_TITLE_X = 1400
LISTDETAIL_SIDE_TITLE_Y = 395
LISTDETAIL_SIDE_TITLE_W = 1020
LISTDETAIL_SIDE_TITLE_H = 100
LISTDETAIL_SIDE_TITLE_FONT = 44
LISTDETAIL_SIDE_TEXT_X = 1400
LISTDETAIL_SIDE_TEXT_Y = 505
LISTDETAIL_SIDE_TEXT_W = 1020
LISTDETAIL_SIDE_TEXT_H = 190
LISTDETAIL_SIDE_TEXT_FONT = 32
# *TV picks for today*: the text box is taller (facts and the guide text), the channel logo smaller under it, inside the right panel
TONIGHT_TITLE_H = 140  # room for a title of two lines (it ran into the facts under it)
TONIGHT_TEXT_Y = LISTDETAIL_SIDE_TITLE_Y + TONIGHT_TITLE_H + 6
TONIGHT_LOGO_SIZE = 150
TONIGHT_LOGO_Y = LISTDETAIL_RPANEL_Y + LISTDETAIL_RPANEL_H - TONIGHT_LOGO_SIZE - 20
TONIGHT_TEXT_H = TONIGHT_LOGO_Y - TONIGHT_TEXT_Y - 10

# month.xml
MONTH_MONTH_TITLE_X = 100
MONTH_MONTH_TITLE_Y = 196
MONTH_MONTH_TITLE_W = 1200
MONTH_MONTH_TITLE_H = 70
MONTH_MONTH_TITLE_FONT = 48
MONTH_WEEKS_X = 110
MONTH_WEEKS_Y = 300
MONTH_WEEKS_W = 1200
MONTH_WEEKS_H = 840
MONTH_WEEKS_E1_SIZE_W = 171
MONTH_WEEKS_E1_SIZE_H = 120
MONTH_WEEKS_E2_POS_X = 171
MONTH_WEEKS_E2_SIZE_W = 171
MONTH_WEEKS_E2_SIZE_H = 120
MONTH_WEEKS_E3_POS_X = 342
MONTH_WEEKS_E3_SIZE_W = 171
MONTH_WEEKS_E3_SIZE_H = 120
MONTH_WEEKS_E4_POS_X = 513
MONTH_WEEKS_E4_SIZE_W = 171
MONTH_WEEKS_E4_SIZE_H = 120
MONTH_WEEKS_E5_POS_X = 684
MONTH_WEEKS_E5_SIZE_W = 171
MONTH_WEEKS_E5_SIZE_H = 120
MONTH_WEEKS_E6_POS_X = 855
MONTH_WEEKS_E6_SIZE_W = 171
MONTH_WEEKS_E6_SIZE_H = 120
MONTH_WEEKS_E7_POS_X = 1026
MONTH_WEEKS_E7_SIZE_W = 171
MONTH_WEEKS_E7_SIZE_H = 120
MONTH_WEEKS_FONT1 = 38
MONTH_WEEKS_ITEM_H = 120
MONTH_SIDE_TITLE_X = 1390
MONTH_SIDE_TITLE_Y = 320
MONTH_SIDE_TITLE_W = 1040
MONTH_SIDE_TITLE_H = 100
MONTH_SIDE_TITLE_FONT = 44
MONTH_SIDE_TEXT_X = 1390
MONTH_SIDE_TEXT_Y = 440
MONTH_SIDE_TEXT_W = 1040
MONTH_SIDE_TEXT_H = 700
MONTH_SIDE_TEXT_FONT = 32

# pig.xml
PIG_SESSION_VIDEOPICTURE_X = 1400
PIG_SESSION_VIDEOPICTURE_Y = 710
PIG_SESSION_VIDEOPICTURE_W = 942
PIG_SESSION_VIDEOPICTURE_H = 500
PIG_PIG_COVER_X = 1400
PIG_PIG_COVER_Y = 710
PIG_PIG_COVER_W = 942
PIG_PIG_COVER_H = 500

# settings.xml
SETTINGS_SETTINGS_X = 120
SETTINGS_SETTINGS_Y = 215
SETTINGS_SETTINGS_W = 2320
SETTINGS_SETTINGS_H = 1020
SETTINGS_SETTINGS_E1_POS_X = 20
SETTINGS_SETTINGS_E1_SIZE_W = 1500
SETTINGS_SETTINGS_E1_SIZE_H = 100
SETTINGS_SETTINGS_E2_POS_X = 1560
SETTINGS_SETTINGS_E2_SIZE_W = 740
SETTINGS_SETTINGS_E2_SIZE_H = 100
SETTINGS_SETTINGS_FONT1 = 38
SETTINGS_SETTINGS_FONT2 = 38
SETTINGS_SETTINGS_ITEM_H = 102

# slideshow.xml
SLIDESHOW_CAPTION_X = 100
SLIDESHOW_CAPTION_Y = 1230
SLIDESHOW_CAPTION_W = 2360
SLIDESHOW_CAPTION_H = 60
SLIDESHOW_CAPTION_FONT = 36

# start.xml
START_HERO_FOCUS_X = 92
START_HERO_FOCUS_Y = 178
START_HERO_FOCUS_W = 1416
START_HERO_FOCUS_H = 576
START_HERO_FOCUS_RADIUS = 38
START_HERO_BOX_RADIUS = 32
START_HERO_SUB_H = 44
START_HERO_TITLE_H = 190
START_HERO_TITLE_FONT = 66
START_HERO_PLAY_FONT = 36
START_HERO_PLAY_RADIUS = 38
START_HERO_OPEN_FONT = 36
START_HERO_OPEN_RADIUS = 38

# states.xml
STATES_STATE_TITLE_X = 400
STATES_STATE_TITLE_Y = 400
STATES_STATE_TITLE_W = 1760
STATES_STATE_TITLE_H = 240
STATES_STATE_TITLE_FONT = 56
STATES_STATE_TEXT_X = 400
STATES_STATE_TEXT_Y = 620
STATES_STATE_TEXT_W = 1760
STATES_STATE_TEXT_H = 300
STATES_STATE_TEXT_FONT = 38
STATES_LBL2_H = 2
STATES_PILL_RING_RADIUS = 50
STATES_PILL_ON_RADIUS = 46
STATES_PILL_DARK_RADIUS = 46
STATES_GLOBAL_CURRENTTIME_Y = 34
STATES_GLOBAL_CURRENTTIME_H = 52
STATES_GLOBAL_CURRENTTIME_FONT = 46
STATES_GLOBAL_CURRENTTIME__Y_2 = 86
STATES_GLOBAL_CURRENTTIME__H_2 = 34
STATES_GLOBAL_CURRENTTIME_FONT_2 = 26

# switch.xml
SWITCH_SWITCH_TITLE_W = 2360
SWITCH_SWITCH_TITLE_H = 76
SWITCH_SW_PANEL_L_Y = 290
SWITCH_SW_PANEL_L_W = 1030
SWITCH_SW_PANEL_L_H = 450
SWITCH_SW_PANEL_L_RADIUS = 28
SWITCH_SW_PANEL_R_X = 1174
SWITCH_SW_PANEL_R_Y = 290
SWITCH_SW_PANEL_R_W = 1286
SWITCH_SW_PANEL_R_H = 450
SWITCH_SW_PANEL_R_RADIUS = 28
SWITCH_SW_CAP_L_X = 150
SWITCH_SW_CAP_L_Y = 316
SWITCH_SW_CAP_L_W = 800
SWITCH_SW_CAP_L_H = 36
SWITCH_SW_CAP_L_FONT = 26
SWITCH_SW_NAME_X = 150
SWITCH_SW_NAME_Y = 360
SWITCH_SW_NAME_W = 900
SWITCH_SW_NAME_H = 56
SWITCH_SW_NAME_FONT = 44
SWITCH_SW_ARROW_L_X = 146
SWITCH_SW_ARROW_L_Y = 444
SWITCH_SW_ARROW_L_W = 60
SWITCH_SW_ARROW_L_H = 120
SWITCH_SW_ARROW_L_FONT = 72
SWITCH_SW_RING_X = 212
SWITCH_SW_RING_Y = 438
SWITCH_SW_RING_W = 256
SWITCH_SW_RING_H = 132
SWITCH_SW_RING_RADIUS = 42
SWITCH_SW_STATE_X = 220
SWITCH_SW_STATE_Y = 446
SWITCH_SW_STATE_W = 240
SWITCH_SW_STATE_H = 116
SWITCH_SW_STATE_FONT = 52
SWITCH_SW_STATE_RADIUS = 36
SWITCH_SW_ARROW_R_X = 474
SWITCH_SW_ARROW_R_Y = 444
SWITCH_SW_ARROW_R_W = 60
SWITCH_SW_ARROW_R_H = 120
SWITCH_SW_ARROW_R_FONT = 72
SWITCH_SW_CHANGE_X = 150
SWITCH_SW_CHANGE_Y = 596
SWITCH_SW_CHANGE_W = 940
SWITCH_SW_CHANGE_H = 40
SWITCH_SW_CHANGE_FONT = 30
SWITCH_SW_HINT_X = 150
SWITCH_SW_HINT_Y = 646
SWITCH_SW_HINT_W = 940
SWITCH_SW_HINT_H = 40
SWITCH_SW_HINT_FONT = 28
SWITCH_SW_CAP_R_X = 1224
SWITCH_SW_CAP_R_Y = 316
SWITCH_SW_CAP_R_W = 800
SWITCH_SW_CAP_R_H = 36
SWITCH_SW_CAP_R_FONT = 26
SWITCH_MV0_X = 1224
SWITCH_MV0_Y = 372
SWITCH_MV0_W = 560
SWITCH_MV0_H = 60
SWITCH_MV0_FONT = 52
SWITCH_ML0_X = 1224
SWITCH_ML0_Y = 430
SWITCH_ML0_W = 560
SWITCH_ML0_H = 38
SWITCH_ML0_FONT = 28
SWITCH_MV1_X = 1824
SWITCH_MV1_Y = 372
SWITCH_MV1_W = 560
SWITCH_MV1_H = 60
SWITCH_MV1_FONT = 52
SWITCH_ML1_X = 1824
SWITCH_ML1_Y = 430
SWITCH_ML1_W = 560
SWITCH_ML1_H = 38
SWITCH_ML1_FONT = 28
SWITCH_MV2_X = 1224
SWITCH_MV2_Y = 484
SWITCH_MV2_W = 560
SWITCH_MV2_H = 60
SWITCH_MV2_FONT = 52
SWITCH_ML2_X = 1224
SWITCH_ML2_Y = 542
SWITCH_ML2_W = 560
SWITCH_ML2_H = 38
SWITCH_ML2_FONT = 28
SWITCH_MV3_X = 1824
SWITCH_MV3_Y = 484
SWITCH_MV3_W = 560
SWITCH_MV3_H = 60
SWITCH_MV3_FONT = 52
SWITCH_ML3_X = 1824
SWITCH_ML3_Y = 542
SWITCH_ML3_W = 560
SWITCH_ML3_H = 38
SWITCH_ML3_FONT = 28
SWITCH_MV4_X = 1224
SWITCH_MV4_Y = 596
SWITCH_MV4_W = 560
SWITCH_MV4_H = 60
SWITCH_MV4_FONT = 52
SWITCH_ML4_X = 1224
SWITCH_ML4_Y = 654
SWITCH_ML4_W = 560
SWITCH_ML4_H = 38
SWITCH_ML4_FONT = 28
SWITCH_MV5_X = 1824
SWITCH_MV5_Y = 596
SWITCH_MV5_W = 560
SWITCH_MV5_H = 60
SWITCH_MV5_FONT = 52
SWITCH_ML5_X = 1824
SWITCH_ML5_Y = 654
SWITCH_ML5_W = 560
SWITCH_ML5_H = 38
SWITCH_ML5_FONT = 28
SWITCH_SWITCH_LINE_Y = 740
SWITCH_SWITCH_LINE_W = 2360
SWITCH_SWITCH_LINE_H = 60


# tiles.xml
TILES_TILES_X = 100
TILES_TILES_Y = 300
TILES_TILES_W = 2360
TILES_TILES_H = 760
TILES_TILES_MARGIN_X = 10
TILES_TILES_MARGIN_Y = 10
TILES_TILES_E1_SIZE_W = 350
TILES_TILES_E1_SIZE_H = 340
TILES_TILES_FONT1 = 44
TILES_TILES_ITEM_W = 360
TILES_TILES_ITEM_H = 360
TILES_TILE_HINT_X = 100
TILES_TILE_HINT_Y = 1090
TILES_TILE_HINT_W = 2360
TILES_TILE_HINT_H = 60
TILES_TILE_HINT_FONT = 32

# filterpanel.xml
FILTERPANEL_PANEL_X = FP_X
FILTERPANEL_PANEL_Y = FP_Y
FILTERPANEL_PANEL_W = FP_W
FILTERPANEL_PANEL_H = FP_H
FILTERPANEL_PANEL_RADIUS = 28
FILTERPANEL_PANEL_Z = FP_Z
FILTERPANEL_TITLE_X = FP_X + FP_PAD
FILTERPANEL_TITLE_Y = FP_TITLE_Y
FILTERPANEL_TITLE_W = FP_W - 2 * FP_PAD
FILTERPANEL_TITLE_H = FP_TITLE_H
FILTERPANEL_TITLE_FONT = FP_TITLE_FONT
FILTERPANEL_TITLE_Z = FP_Z + 4
FILTERPANEL_HEAD_X = FP_X + FP_PAD
FILTERPANEL_HEAD_W = FP_W - 2 * FP_PAD - FP_COUNT_W
FILTERPANEL_HEAD_H = FP_HEAD_H
FILTERPANEL_HEAD_FONT = FP_HEAD_FONT
FILTERPANEL_HEAD_Z = FP_Z + 4
FILTERPANEL_COUNT_X = FP_X + FP_W - FP_PAD - FP_COUNT_W
FILTERPANEL_COUNT_W = FP_COUNT_W
FILTERPANEL_HEAD0_Y = FP_ROW0_Y + 0 * FP_ROW_H
FILTERPANEL_HEAD1_Y = FP_ROW0_Y + 1 * FP_ROW_H
FILTERPANEL_HEAD2_Y = FP_ROW0_Y + 2 * FP_ROW_H
FILTERPANEL_HEAD3_Y = FP_ROW0_Y + 3 * FP_ROW_H
FILTERPANEL_HEAD4_Y = FP_ROW0_Y + 4 * FP_ROW_H


LARGE = {"on": False}  # the TV setting *large text* (tv.largeText): set by the menu page from the backend's answer
LARGE_FACTOR = 1.2  # the small texts (a font token up to LARGE_UP_TO) are drawn this much larger
LARGE_UP_TO = 34  # titles and headings (bigger) already read from the sofa and keep their size


def tokens():
    """{NAME: number} of every constant the fragments may use. With *large text* on, the small
    fonts (a token with FONT in its name, at most LARGE_UP_TO) are scaled by LARGE_FACTOR."""
    out = dict((k, v) for k, v in globals().items() if (k.isupper() or k in ("W", "H")) and isinstance(v, (int, str)))
    if LARGE["on"]:
        for k, v in list(out.items()):
            if "FONT" in k and isinstance(v, int) and 0 < v <= LARGE_UP_TO:
                out[k] = int(round(v * LARGE_FACTOR))
    return out

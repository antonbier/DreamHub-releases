# enigma2-plugin/

The DreamHub plugin for the Dreambox's TV screen (Enigma2, DreamOS). It is written for **Python 2.7**, the only interpreter on the box, and it is a thin client: it holds no business logic and talks only to the local DreamHub program on `127.0.0.1:<port>` (default 8765).

What it does today:

- **The TV screens.** One *DreamHub* entry in the box's main menu, the plugin list (and on the VIDEO key where EasyMedia is installed) opens screens driven by the remote: a start page with up to six tiles of your choice, the Library with posters (films, series, recordings by folder, continue watching, watchlist), Tonight, Music, Photos, Other boxes, Apps and the settings, plus entries in the programme and recording menus. The pages come from the program (`GET /api/v1/tv/pages`); the plugin draws them. Memory is tight on the box, so the plugin keeps hard limits (a few pages and pictures at a time).
- **A first-start wizard** and a **QR code** that opens DreamHub on a phone (rendered by the program, `GET /api/v1/qr.png`), or pairs a phone with the TV after the TV's *Allow*.
- **The launcher screen** with the program's status and version (a message if plugin and program versions differ) and a settings screen (*DreamHub Settings*): the port DreamHub listens on (written to `/etc/default/dreamhub`) and three switches, *Edit Netcast sources*, *Change box settings from DreamHub* (both off by default) and *Show DreamHub in the main menu*.
- **Routes on the box's own web server** (next to `/web/*`, same login), used by the program: `/dreamhub/play` (open a film in the movie player), `/dreamhub/settings/*` (read the box's setup menus; changing one only with the switch *Change box settings from DreamHub*, off by default), `/dreamhub/files/*` (write Netcast lists, off by default).

The plugin version must equal the program's; `packaging/build-deb.sh` refuses a package otherwise. The web interface's language and the TV's follow different rules: the plugin follows DreamOS's own language (`config.osd.language`) with gettext catalogues (`src/locale/<lang>/LC_MESSAGES/DreamHub.po`; German, English, French, Spanish, Italian, Dutch, Polish and Turkish).

## Layout

```
src/                        # becomes Extensions/DreamHub/ at install time
  __init__.py                # gettext wiring + config.plugins.dreamhub (authEnabled, kept only so an old settings file loads); portcfg.py (the port, in /etc/default/dreamhub)
  plugin.py                  # PluginDescriptor registration only
  DreamHubScreen.py          # the launcher screen: QR code + backend status
  DreamHubSetup.py           # the settings screen (the port)
  backend.py                 # the two HTTP calls to 127.0.0.1, via Twisted's getPage (non-blocking)
  webplay.py                 # /dreamhub/play on the box's web server: opens the movie player (PlexHub's films); also registers /dreamhub/settings
  boxsettings.py             # the box's settings (docs/BOXSETTINGS_PLAN.md, S2): setup.xml sections and the whole config tree with types, limits and choices (the reading half; the write is in websettings.py)
  boxfiles.py                # the file writes (Netcast's lists in /etc/enigma2): path allowlist, JSON check, size cap, atomic replace, Host check; pure Python, tests/test_boxfiles.py
  webfiles.py                # /dreamhub/files/{info,write}: the switch config.plugins.dreamhub.fileWrite (off by default, set on the TV settings screen), header and Host guards
  websettings.py             # GET /dreamhub/settings/{info,sections,roots,items,item}: JSON, application errors as HTTP 200 {"ok": false, "error": …}; POST /dreamhub/settings/set changes one setting only with the switch settingsWrite on, the X-DreamHub-Request header and a Host check
  net.py memguard.py images.py keys.py texts.py   # the foundation of the TV screens (docs/PLAN_TV.md, TV_PROGRESS.md S1.2): the contract client (bytes only, handshake, failures as values), the memory rules, the window of pictures, the key map and HELP, the codes of the words; pure Python, no enigma2, readable by Python 2.7 (tests/test_tv_python2.py); the words are in the same DreamHub.po (de, en, it)
  blocks/                    # the TV screens' building blocks (S1.3): <name>.py = the pure model (data, paging, filter and chip state, keys, PIN pad), <name>.xml = its skin fragment (named colours $name, fonts, the two layouts); tiles grid listdetail detail filterbar dialog settings states, common (skin check, compose, key bindings, context menu), fallback.xml (title, clock, four key bars when the skin lacks Title / Big_4Color; `fallback_keys.xml` is the key bars only, for the screens that have the menu bar); stage 8 (E3): `layout.py` (the one spacing and type grid: margin, bar height, pill, tile and hero sizes; a fragment writes `$BAR_H` and `common.paint` puts the number in; U3: **every** number and colour of every fragment is such a `$NAME` (`<FRAGMENT>_<WIDGET>_<X|Y|W|H|FONT|RADIUS>`, `COL_*`), `tests/test_layout_tokens.py` fails on a loose one, `dev/layout_table.py` writes `docs/design/TV_LAYOUT_TABLE.md`, the table mock to layout), `states.xml` also holds the **menu bar** (translucent band, logo, the pages with the digits 1 to 5, the clock), `start` (start page B: the big continue card, the tiles beside it as a column of up to three or, from four, a 2 x 3 grid (`chips` pool `sg`; K3), OK opens a tile's `target`, the focus between the zones), `apps` (the Apps tiles and the words of an app's status code), `chips` (U2: one block for every row or grid of rounded labels: a `Spec` from `layout.py` names a pool of widgets `<name>_b<i>` (rounded box), `_t<i>`/`_s<i>` (one or two text lines) and `<name>_ring`; `xml(spec)` writes the fragment (`common.read_xml("chips_<name>")`), `Chips.draw(items, current, cursor)` colours normal / current / cursor, moves the ring and slides a window; used by the start tiles `st`, the film buttons `db` and the season cards `sc`; tests with fake widgets in `tests/test_chips.py`), `filterpanel` (U4: the Mediathek's filter panel as the mock's board 4: a rounded panel at the right with five rows, each a small heading and three rounded chips from the pools `panel_0` to `panel_4` of `chips` (the value that is set filled with a dot, the cursor chip lit with the ring, a long row slides and says `6 / 25`); it lies over the grid; also holds `filter_line`, the line of the active filters right of the tab row; the tab row itself is the chips pool `tabs` (`tb`, Mediathek and Boxes)), `switch` (the switches of an app; one small class per value kind in `KINDS`: only `switch` is changed, a number range is one more class); `star.png` (48 x 48, the rating star: the skin fonts have no star glyph; made by `dev/make_star.py`), the `chips` pool `af` (the Mediathek's, Music's and Photos' active filters as filled chips right of the tab row; `Chips.draw(..., all_current=True)`), `filterpanel` holds the *Period* row (quick picks and single years; the grid gives columns to the open panel: `layout.GRID_PANEL_COLUMNS`), `logo.png` (72 x 72, the bar) and `plugin.png` (100 x 40, the plugin list) are made by `dev/make_logo.py` from the mock's logo 1 (pure Python, no image tool)
  pages/                     # a descriptor of tv/pages to a block and a controller, no widgets: menu (sign-in, PIN, tiles), home (the start page: the hero switches between up to six continue cards with LEFT / RIGHT and names the sources that hold the title, the rows *New* and *For the evening* as a two-row board, the rows of tv/home as one list, the status line, the notifications shown once and then marked seen), mediathek (grid over /library/tv/rows/{tab}), tonight (*Heute Abend*: the broadcasts of the evening as a time line with hour rows or, RIGHT, a grid of cards; OK / GREEN asks `POST timers/plan` and shows the plan (times with margins, clash and duplicate warnings), only OK in that dialog applies it; the box-offline state), settings (the generic list; the sofa list can be changed there: OK / LEFT / RIGHT, a `PATCH tv/settings` preview first, then the confirm), descriptor (the table), series (the seasons, chips and episodes of a series, `listdetail`) and film (the detail with play/continue/mark seen), actions (the play and plan-apply calls both share) `photos` (N11: the albums of `tv/photos`; UX round 2026-11-27: LEFT / RIGHT *Albums* or *Timeline* (year, month: by each album's first day), YELLOW the sort, EXIT / RED one level up, and, on OK, the slideshow of one album over `blocks/slideshow.py`: window of four pictures, interval, pause, shuffle, ten on or back, offered since D1: `net.BLOCKS` names `slideshow`, the skin is `blocks/slideshow.xml`, a `Pixmap` over the whole screen), `music` (N12: the albums of `library/tv/music`; UX round 2026-11-27: LEFT / RIGHT *Albums* or *Artists*, YELLOW the sort, OK on an artist shows that artist's albums, all built here from the loaded albums (the data has artist, year and songs, no genre), OK opens the songs, OK on a song plays from there on the box player; the queue of `blocks/player.py` (repeat, shuffle, next, previous) moves on when the observer hook `on_end` says the song ended, offered since D1: the page is drawn as the `listdetail` list, `player` needs no skin of its own), `apps` (E3: the tiles of the pages `tv/pages` names `ext-<id>`, one status line each, OK opens the app in the Apps page's place, EXIT comes back), `switch` (E3: an app's switches: LEFT / RIGHT choose, OK sends the action id and the value, the plan is shown and applied on OK, EXIT drops an unsaved change), `extension` (N10: an extension's page, block `month`, over `blocks/month.py`: the calendar month and the day's events, offered since D1: `blocks/month.xml`, the month as a list of seven columns).
  onboarding.py (pages/)    # the first-start wizard (M3 of docs/PLAN_TV_HOME_SHORTCUTS.md): the steps of `GET /tv/onboarding` as the existing dialogs (choice lists, a question, the pairing QR `Dialog.pair`, the plan preview); starts from the start page when due and enigma2's queued notices are gone, reopened from the settings page's MENU; nothing is written before the plan is applied; the phone step (pairing) comes after the summary is saved, so the phone gets the chosen profile; `STATE["enabled"]` remembers a server that has the wizard switched off (`DREAMHUB_TV_WIZARD=0`), then the settings menu hides the entry; EXIT goes one step back
  folders.py (pages/)        # *Recordings by folder* (B-4 of docs/PLAN_TV_LIBRARY_FOLDERS.md, `library/tv/folders`): locations, crumbs, folders first, rows with the actions each row has, 40 a page with at most 4 pages held (T-D13), YELLOW the sort, BLUE the actions, INFO the details, EXIT one folder up with the row restored, an offline location as a row with retry; not offered to the backend yet (`net.BLOCKS` names `folders` with the tab row, B-5)
  boxes.py (pages/)          # *Other boxes* (D1): the boxes with the tuner hint, then Live / Recordings of one; OK plays the url in the movie player; on the live list a Pig preview after the cursor rested (`blocks/pig.xml`)
  hooks.py                   # the entries in the EPG event window and the recording list menu (D1): `tv/hook` as sentences; signs in without a PIN
  observer.py                # the screen-less observer: position every 30 s to POST /tv/progress, the end counted once, the next-episode offer (pure; the glue is in tvscreen.py)
  facts.py                   # the status line (next timer, free recording time as arithmetic on freeBytes, sources that are off) and the words of the notifications of tv/inbox; pure, native strings on Python 2
  tvscreen.py                # the one place that turns the models into enigma2 widgets (TVScreen, TVDialog, TVDetail); entries in plugin.py (main menu and plugin browser, needsRestart=False)
dev/deploy.sh                # packs the TV screens as a throw-away plugin DreamHubTVDev and prints the three commands that load it on a box (no credentials)
dev/preview.py              # U1: the layout preview without a box (Python 3, a development tool, never copied to the box): composes each page's skin exactly as the plugin does, draws every widget (position, size, inverted-alpha ARGB colours, `cornerRadius`, fonts, list templates from sample rows) to HTML and a PNG (headless Chromium: `~/.cache/ms-playwright/chromium-*`, `DREAMHUB_CHROME`, `LD_LIBRARY_PATH=/tmp/libs/root/usr/lib/x86_64-linux-gnu` when the libraries were unpacked there) and a checker (overlap, outside 2560 x 1440, text too long for its box, under the bar). `python3 dev/preview.py --out /tmp/tv-preview [--page home switch] [--no-png]`; one PNG per page and scene (a page that shows different things at different times has scenes: `SCENES`), `report.txt`, exit code 1 on a finding. Sample data is in the file (`TEXT`, `ROWS`); tests: `tests/test_preview.py`
dev/readme_shots.py         # the pictures of the TV screens for the public README (`public/img/tv-*.png`): the same composition as `preview.py` with invented test data and posters of its own, 1920 x 1080; rendered previews, not photos of a box. `DREAMHUB_CHROME=<chrome-headless-shell> python3 dev/readme_shots.py --out ../public/img`. The web pictures come from `scripts/readme-images.cjs`
dev/probe.py                 # the measuring probe of S1.4 (copied only into the throw-away plugin, started while /tmp/dreamhub-tv-probe exists): /tmp/tvprobe.log with the lateness of a 50 ms GUI timer, MemAvailable, CmaFree and enigma2's resident memory every 5 s, the events open / first page / first paint / first poster / close, a paging soak driver (/tmp/tvsoak: minutes and ms per step) and a pretend ballast (/tmp/tvballast: MB taken off MemAvailable for the memory rules only)
tests/                       # dummy_backend.py (the box's routes without a network), test_blocks.py, test_pages.py, test_tvscreen.py (the glue with fake enigma2 modules); Python 3 tests of boxsettings.py/websettings.py against the box's real Components/config.py (not in the repo; see tests/test_boxsettings.py)
  locale/<lang>/LC_MESSAGES/DreamHub.po   # translation sources; en is gettext's own source text
```

Calls `127.0.0.1:<port>` (the local Go backend, default port 8765) only. No business logic of its own. One addition since 0.1.7: at session start it registers `/dreamhub/play` on the box's own web server (WebInterface's `addExternalChild`, like AutoTimer's API, same login as `/web/*`) — it opens Enigma2's movie player for a reference. `/web/zap` only does that for a file path starting with `/`, so a Plex stream URL would otherwise play like a channel, without seeking. Follows DreamOS's configured system language (`config.osd.language.value`, format `de_DE`) via gettext, confirmed against `PROJECT_PLAN.md`'s researched convention: `PluginLanguageDomain`/`PluginLanguagePath`, `gettext.bindtextdomain()`, re-initialized on every `language.addCallback()` — no separate language setting for the user to maintain.

## Building and installing by hand (the `.deb` does this for you)

`.po` files compile to `.mo` via `msgfmt`, into the same `locale/<lang>/LC_MESSAGES/` layout:

```sh
msgfmt src/locale/de/LC_MESSAGES/DreamHub.po -o src/locale/de/LC_MESSAGES/DreamHub.mo
msgfmt src/locale/it/LC_MESSAGES/DreamHub.po -o src/locale/it/LC_MESSAGES/DreamHub.mo   # and so on for each language
```

Then copy `src/` (including the compiled `.mo` files, not the `.po` sources) to `/usr/lib/enigma2/python/Plugins/Extensions/DreamHub/` on the box and restart Enigma2 (`init 4 && init 3`, or the GUI restart from the menu) to pick it up.

## Tests, and the box's Python 2.7 (`dev/py2check.sh`)

The suite runs on Python 3 as it always did: `python3 -m unittest discover -s enigma2-plugin/tests`.

DreamOS runs the plugin on Python 2.7.9, so the same test files also run on a real CPython 2.7 (any 2.7; `dev/py2check.sh` takes `python2` from the PATH or
the interpreter named by `PYTHON2`):

```sh
enigma2-plugin/dev/py2check.sh                  # all three steps below
PYTHON2=/path/to/python2 enigma2-plugin/dev/py2check.sh -p 'test_n12*'   # another interpreter; only some test files
```

1. `py_compile` of every file under `src/`.
2. The import of every module of `plugin.TV_MODULES` with the enigma2 stubs (`tests/test_import_all.py`).
3. The whole suite through `tests/py2run.py`, which runs the same test files. It compares the plugin's native `str` (UTF-8 bytes on 2) with
   the text the tests write, and gives Python 2 the few assertion names Python 3 added. Tests that cannot run on 2.7 are skipped with a
   reason (`dev/preview.py` is a Python 3 tool); the Python 3 run skips only the tests that need the box's `config.py`.

What the 2.7 run is for: the screens compose rows from gettext answers (UTF-8 *bytes* on 2, one German catalogue entry with an umlaut is
enough) and JSON answers (*unicode*); `u"%s" % some_bytes` raises on the first umlaut. Use `facts.text(x)` for the text of anything and
`facts.native(x)` for the `str` a Label gets; `tests/test_py2_text.py` drives the pages with such a translator. `tests/test_py2_pages.py` (U2) is the generic net: it opens every page kind of `pages/descriptor.PAGES`, the film and series screens and the dialogs a key opens, with a German byte translator and an umlaut in every text field the dummy backend returns (`UmlautBox`), presses every key and fails on a redraw that raised (also the ones `common.guarded` only logs) or a Label that did not get `str`; a new page is covered by adding its descriptor to `PAGES` there. Test files start with
`from __future__ import unicode_literals` (text literals on 2 as on 3) and use `tests/compat.py` for what differs (`parse_qs`, `open`
with an encoding, `types.SimpleNamespace`, loading a module from a file).

Python 2 writes `.pyc` files next to the sources; the script removes them first (a stale one after a quick edit hides the change).

## Integration tests against the real backend (round T, step T2)

`tests/integration/` drives the plugin's page controllers (folders, recordings, mediathek negotiation, visit, actions) over HTTP
against the backend built from this tree, in mock mode, on a real temporary directory. The normal suite (`python3 -m unittest
discover -s tests`) does not see it; the tests skip themselves unless `DREAMHUB_T2_BACKEND` names a backend binary.

    enigma2-plugin/dev/run_t2.sh                  # builds the backend, runs everything (about 70 s)
    enigma2-plugin/dev/run_t2.sh test_t2_p0_trash # one module

What it builds, per test case (a destructive case gets its own copy): the tree **T** of `docs/REVIEW_TV_TESTPLAN.md` (`manifest.py`:
781 recordings as sparse files with `.ts.meta`, folders, covers, sidecars; `extras_*` add the edge fixtures that would change the 781),
a backend on a free loopback port (never 8090 or 8765) with an empty data directory and two profiles, the admin (PIN `4711`, the
"test login") and a viewer (`server.py`). Two **test-only hooks** in the mock box make that possible; both are unset in every normal
run: `DREAMHUB_MOCK_LOCATIONS` (`:`-separated real directories reported as the box's recording locations; MediaHub then works on the
real disk) and `DREAMHUB_MOCK_PLAYLOG` (a file the mock player appends `<service reference>\t<start ms>` to, the "player sink").
`adapter.py` is the HTTP adapter: the same call as `dummy_backend.Box` (so `net.Net` is unchanged), the request is made at once and
the **reply is held** when `box.hold` is set and handed over one at a time (`release()`, `release_last()`, `flush()`, `drop()`);
`box.corrupt_after` breaks every continuation on its way to get a real `400 invalid_cursor`. `common.py` drives a page like
`tvscreen` does: real page and Dialog keys, a dialog result delivered with `page.delivering` and `actions.delivering` set to the
originating dialog and cleared after.

**Not verified here** (the harness cannot reach it): a blocked file-system read of a sleeping NAS (an HTTP delay cannot simulate it);
the real library refresh that publishes a new generation between two pages (`reset: true` by a rebuilt index: only the Go tests
cover it, the HTTP chain cannot force a rebuild); the empty-index gate before publication; seeded plugin data (`r`); the Discovery
flag and the Discover page (no request manager in the mock); the exact colour of the two covers (checked by identity with the red
reference, not decoded); native remote repeat, painted pixmaps, real mounts, the real player, mixed installed versions and the memory
walk (point 11 of the test plan: box only). The wall clock cannot be moved, so the index age branches stay with the Go tests.

## Known gaps

- Plugin icon: `src/plugin.png` (100×40 with transparency, the Plugin Browser's classic size), the DreamHub logo (play triangle, star, blue-violet), made by `dev/make_logo.py`; `art/plugin-icon.svg` is its vector source. Not yet seen in the box's own Plugin Browser: skins that expect a different size scale it.
- Checked on one skin only (the Gemini/AIO image of a Dreambox One); it doesn't appear in that image's own "Gemini BluePanel" quick launcher, which keeps its own category list.

## Box settings route (S2)

`GET /dreamhub/settings/*` on the box's own web server, next to `/dreamhub/play` (same login as `/web/*`): the DreamHub backend asks it for what a Dreambox's WebControl cannot tell — the box's setup menus (`Screens/Setup.py`'s `setup.xml`, each setting described: kind, value, limits, choices, whether it is a secret) and the whole `config.*` tree by key name, plus the Gemini plugins' second store when Gemini is loaded. Reading has no side effect: the read functions assign and save nothing. Changing one setting is a separate `POST /dreamhub/settings/set` (field `store`, `path`, `value` as JSON, `rev`), refused unless the switch *Change box settings from DreamHub* is on (off by default), the header `X-DreamHub-Request: 1` is sent and the `Host` is one the box answers to; any other POST route answers 404. A password or PIN comes with `secret: true` and no value. Nothing is `eval`ed; no getter with side effects is called. Checked on the Dreambox One (2026-10-23): 10 menus, 1052 settings in 73 groups, 292 in the Gemini store, the whole tree in 0.22 s, `/etc/enigma2/settings` and `gpsettings` untouched by reading. The off-box tests need the box's `Components/config.py` (Dream Property's, so not in this repository):

```sh
scp -O root@<dreambox>:/usr/lib/enigma2/python/Components/config.py /tmp/e2config.py
DREAMHUB_E2_CONFIG_PY=/tmp/e2config.py python3 -m unittest discover -s enigma2-plugin/tests
```

A failure of the route's registration is printed to enigma2's log (`journalctl -u enigma2`) and leaves `/dreamhub/play` working.

# DreamHub

**Your Dreambox, in the browser and on the TV.** Recordings, timers and the TV guide on your phone or computer — tidied up, searchable, and never changed without showing you first what will happen. A plugin brings the library and your recordings to the TV screen.

[Manual](docs/USER_GUIDE.md) · [Handbuch (Deutsch)](docs/User_Guide_de.md) · [Latest release](../../releases/latest) · [Questions and ideas](../../discussions) · [Issues](../../issues)

**Current release: 0.15.0**

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/web-dashboard-dark.png">
  <img src="img/web-dashboard-light.png" alt="The DreamHub dashboard in the browser: what is on now, the next timers and episodes, the newest recordings and what is on each channel now and next" width="860">
</picture>

*The web interface with made-up demo data. Channel and programme names in the pictures are invented; any likeness to real ones is by chance.*

## What it does

- **Everything in one place.** Recordings, timers, the guide, series, radio and the remote in one web interface. One search across the guide, timers, recordings and series. A recommendation becomes a timer, the timer a recording, the recording a clean name.
- **Nothing important changes without a preview.** Renaming, moving, deleting, timers, channel lists, box settings: DreamHub shows exactly what will change and waits for your confirmation. A batch rename or move can be undone for a day, as long as the files have not changed since.
- **Your box, everywhere.** Live TV and radio in the browser on the phone, the laptop or the TV in the other room, and your box as a source (playlist, guide, Xtream) for Plex, Jellyfin, Emby, Kodi and TiviMate.
- **For the whole family.** Admin and viewer profiles with PINs, and a simple view with large type, "continue watching" and one tap to play on the TV.
- **On the big screen, with the remote.** The DreamHub plugin adds its own screens to the box's TV menu: a start page with up to six tiles of your choice, the Library with posters (films, series, recordings, continue watching, watchlist), Tonight, Music and Photos. A first-start wizard on the TV and a QR code to pair your phone.
- **Internet channels, series, Docker apps, an assistant.** Playlists and Netcast as tiles, series you follow, apps like AdGuard Home or Pi-hole from a form, and an optional assistant (also via MCP for outside assistants) that proposes — you apply.

## A look around

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/web-recordings-dark.png">
  <img src="img/web-recordings-light.png" alt="The recordings page: free space on the recording disk, folders for series and the recordings with size, date and the actions rename, move and trash" width="860">
</picture>

**Recordings**: how much room is left, your series in folders, and the actions (rename, move, trash) that always show a preview first.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/web-guide-dark.png">
  <img src="img/web-guide-light.png" alt="The TV guide as a time grid: five channels with their programmes over the evening and a line for the current time" width="860">
</picture>

**TV guide**: the evening at a glance; open a programme to see details or plan a recording.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/web-phone-guide-dark.png">
  <img src="img/web-phone-guide-light.png" alt="The same guide on a phone: for each channel what is on now with a progress bar, what comes next and a Change TV channel button" width="300">
</picture>

**On the phone**: the same pages, laid out for a small screen; *Change TV channel* changes the channel on the box.

### On the TV

These three pictures are **rendered previews** of the plugin's screens, drawn from the plugin's real layout, its real menu bar and its real texts, with invented test data and posters of our own, not photos of a TV (the font is an approximation). The pictures show a fully set up box: *Other boxes*, *Apps*, *Music* and *Photos* appear in the menu bar when they are set up.

![The TV start page: the menu bar (Start, Library, Other boxes, Apps, Music, Photos, Settings), a card to continue watching, six tiles: continue watching, TV picks for today, the next recording, a smart plug with its state, films and photos, and a row of new posters](img/tv-home.png)

![The Library on the TV: the tabs Films, Series, Recordings, Continue watching and Watchlist above a grid of posters, each with a band that names where the title is (Plex, Jellyfin, the box) and its progress](img/tv-library.png)

![The Recordings tab of the Library on the TV: the recording folders first, then the recordings (a dot marks one not seen yet), and on the right the picture, date, progress and description of the focused recording](img/tv-recordings.png)

## What you need

- A **Dreambox One or Two** (DreamOS) — developed and tested on a Dreambox One. The DM920 UHD (`armhf`) is reported working by a user (no in-depth test); the DM900 UHD is the same family and untested.
- A phone, tablet or computer in the same network.
- Other receivers (**VU+ Solo2 with VTi** checked, other OpenWebif boxes expected to work) can be added as a second, *Basic* box — the manual has the table of what works where.

## Install on the Dreambox

**The easy way — the package feed** (on the box's shell; the terminal in WebAdmin works too):

```sh
echo "deb [trusted=yes] https://antonbier.github.io/DreamHub-releases/apt/arm64 ./" > /etc/apt/sources.list.d/dreamhub-feed.list
apt-get update && apt-get install dreamhub
```

(DM900 / DM920 UHD: `armhf` instead of `arm64` in the address.) `apt` also fetches `ffmpeg` when your image's feeds have it (DreamHub runs without it; ad finding and lossless cutting need it, and DreamHub uses an `ffmpeg` that is already on the box; to keep a hand-installed one untouched through `apt`, add `--no-install-recommends`). (The package adds this feed by itself the first time it is installed, so a box that got DreamHub by hand updates from it too.) Then open `http://<box IP>:8765` and follow the first-steps assistant. The feed is not signed (`[trusted=yes]`, like the other Dreambox plugin feeds), so add only this address.

**Or by hand:** download `dreamhub_0.15.0_arm64.deb` (`armhf` for a DM900 / DM920 UHD) from the [latest release](../../releases/latest), copy it to the box (say into `/tmp`) and run `dpkg -i /tmp/dreamhub_0.15.0_arm64.deb`; `ffmpeg` is wanted but not required, so the installation no longer stops at it; if `dpkg` complains about another missing package, `apt-get update && apt-get -f install` finishes it.

Installing never restarts enigma2: the TV launcher plugin loads at the next restart (`systemctl restart enigma2`) when it suits you; DreamHub itself works in the browser at once.

## On a Raspberry Pi or a server

DreamHub does not have to run on the box: install **`dreamhub-server`** (`arm64` / `armhf` for a Raspberry Pi, `amd64` for a normal PC with Debian or Ubuntu) with `sudo apt install ./dreamhub-server_*.deb`, then `sudo dreamhub-setup <box address>`. It controls the Dreambox over the network. What needs DreamHub on the box itself (renaming and moving recordings, picon folders, services, Docker apps) is not available this way. Details in the [manual](docs/USER_GUIDE.md).

See also [SERVER.md](SERVER.md): which file fits which machine, and what has and has not been tried (a Raspberry Pi or PC has not been tried on real hardware; the container image has run on Unraid for weeks, but is not published yet).

## On Unraid or another Docker host

DreamHub can run as a container on Unraid or another Docker host. **A ready-made image is not published with 0.15.0.** A container image follows later (so does the Unraid template: the Docker tab's form is filled in by hand, see [SERVER.md](SERVER.md)); whoever wants it now can build it from the source with `(cd frontend && npm ci && npm run build)` and then `IMAGE=dreamhub sh packaging/build-image.sh` (needs Go, Node and Docker). Details, ports and what is missing in this flavour are in the [manual](docs/USER_GUIDE.md).

## Update and go back

- **Update:** in DreamHub itself — **Settings → System & backup → About DreamHub** shows a newer version and what is new in it, and installs it after a preview (DreamHub restarts for about half a minute; the page reloads by itself). With the feed also `apt-get update && apt-get install dreamhub` (not `apt-get upgrade`, which would update every package of the box). By hand: install the newer `.deb` the same way. Only the DreamHub service restarts, never enigma2.
- **Go back:** an update can change DreamHub's database in a way an older version refuses to read (it says so and does not start). So before an update that you might want to undo, keep the previous `.deb` **and**, with DreamHub stopped (`systemctl stop dreamhub`), a copy of the whole folder `/data/dreamhub`. To go back: install the old `.deb` (that starts DreamHub again), `systemctl stop dreamhub`, put the copied folder back and `systemctl start dreamhub`. A *Settings → System & backup → Backup & restore* file is no substitute for the folder, but is a good extra.
- **Remove:** `dpkg -r dreamhub` keeps your data, `dpkg -P dreamhub` removes it.

## Good to know

- It runs alongside the box's own web interface; it does not replace or modify it.
- **Container apps** (Apps → Container apps) are a **beta**: simple containers work; fixed ports, mounting folders and some compose files are still limited.
- Your data stays on your box. DreamHub looks on GitHub for a newer version of itself (twice a day, and it only tells you; it never installs by itself); cover pictures are fetched from TMDB by default, without a key (Settings → Recordings & library → TMDB → *Load missing pictures from TMDB* → *Off* stops it); the optional AI assistant and the other outside services (TV guide data, fanart.tv, OMDb and so on) only when you switch them on.

## Source code

This repository holds the source of each release, published together with the packages. It is built from the maintainer's working repository, so the history here is one commit per release. Build instructions: [backend/README.md](backend/README.md) and [frontend/README.md](frontend/README.md); everything runs against a built-in mock box, no Dreambox is needed. Bug reports and ideas are welcome as [issues](../../issues); pull requests cannot be merged for now ([CONTRIBUTING.md](CONTRIBUTING.md)). Security problems: [SECURITY.md](SECURITY.md).

## About

DreamHub is an independent hobby project — **not made by or affiliated with Dream Multimedia** or any of the makers whose names appear here. It was written with the help of an AI assistant (Claude) and checked by hand on real boxes. The software and data it builds on are listed in [THIRD_PARTY.md](THIRD_PARTY.md) (fanart.tv, OMDb and the other outside services are used only if you switch them on, with your own key; TMDB cover pictures work as described above).

## License

**DreamHub** is copyright © 2026 **antonbier** and free software under the **[GNU General Public License, version 3](LICENSE)** (GPL-3.0-only), with additional terms under section 7 of that license ([NOTICE](NOTICE)).

- You may use it, change it and share it, commercial use included. If you pass it on, changed or not, you must give the recipient the source and the same license.
- The additional terms: keep the NOTICE, say in your documentation and, if the program has an *About* screen, there, that your work is based on DreamHub by antonbier with a link to this project, and mark modified versions as modified so nobody takes them for the original.
- `LICENSE` is the license's own, unchanged text (its "name of author" lines are the Free Software Foundation's sample, not ours); who made DreamHub is in `NOTICE`. The libraries inside and their licenses are in [THIRD_PARTY.md](THIRD_PARTY.md) and [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt), and every package carries these files in `/usr/share/doc/`.
- Releases up to and including 0.13.1 were made under the Creative Commons Attribution-NonCommercial-ShareAlike 3.0 license and stay under it for whoever received them under it (that license came with a rider about Dream Property hardware; the text is with those releases).

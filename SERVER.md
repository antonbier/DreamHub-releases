# DreamHub on a Raspberry Pi or a server

> **What was tried.** The container (not published as an image yet, see below) has run on Unraid for weeks. The `dreamhub-server` packages are built with every release and the program was tried against a real Dreambox, but **a Raspberry Pi or a PC installed from the package has not been tried by us on real hardware**. If you do, please tell us how it went.

DreamHub does not have to run on the Dreambox. **`dreamhub-server`** runs on a machine in your network — a Raspberry Pi, a mini PC, a home server — and controls the Dreambox over its web interface.

## Which file

From the assets of the [latest release](../../releases/latest):

| Your machine | File |
| --- | --- |
| Raspberry Pi with a 64-bit system (Pi 3, 4, 5) | `dreamhub-server_<version>_arm64.deb` |
| Raspberry Pi with the 32-bit Raspberry Pi OS | `dreamhub-server_<version>_armhf.deb` |
| A normal PC or mini PC (Debian, Ubuntu) | `dreamhub-server_<version>_amd64.deb` |

## Install

```sh
sudo apt install ./dreamhub-server_*.deb      # brings ffmpeg along
sudo dreamhub-setup 192.168.1.50              # your Dreambox's address
```

Then open `http://<this machine>:8765` in a browser. If you forget the web sign-in or a profile's PIN: `sudo systemctl stop dreamhub`, `sudo dreamhub reset-auth` (or `sudo dreamhub reset-pin <name>`), `sudo systemctl start dreamhub`; in the container `docker exec -it dreamhub dreamhub reset-auth --force`, then `docker restart dreamhub`. An administrator's PIN is replaced by a new one shown on the screen when there are several profiles. DreamHub only **reads** at first; to let it change things on the box (every change still shows a preview first): `sudo dreamhub-setup 192.168.1.50 --writes` (and `--no-writes` back to reading only). The container flavour below is the other way round: it may change the box from the start, each change after a preview you confirm; set `DREAMHUB_ENABLE_DEVICE_WRITES` to `0` to make it read-only. If the Dreambox asks for a login, put the login into the address: `sudo dreamhub-setup http://<user>:<password>@<address>` (the address is checked with it, and the login is never printed back); or write it into `/etc/default/dreamhub` yourself (`DREAMHUB_WEBCONTROL_URL=http://<user>:<password>@<address>`), then `sudo systemctl restart dreamhub`; the login can be changed later under *Settings → Boxes → Box sign-in*. `dreamhub-setup` checks the address only when `curl` is installed (`sudo apt install curl`).

## What is missing this way

Everything that needs DreamHub on the box itself: renaming, moving and deleting recordings, finding and cutting ads, the box's picon folders, the DreamHub screens on the TV, its services and Docker apps. The self-test shows those lines as notes. If you want them, install the normal `dreamhub` package on the box as well and pair the two. The server package replaces the box package: do not install both on one machine.

## More

The [manual](docs/USER_GUIDE.md) ([Deutsch](docs/User_Guide_de.md)) has a section *On a Raspberry Pi or a server*. Remove with `sudo apt remove dreamhub-server` (your data stays) or `sudo apt purge dreamhub-server` (data goes too).

## On Unraid or another Docker host

There is a container flavour too, for Unraid or another Docker host (amd64). **A ready-made image is not published with 0.15.0.** A container image follows later; whoever wants it now can build it from the source with `(cd frontend && npm ci && npm run build)` and then `IMAGE=dreamhub sh packaging/build-image.sh` (needs Go, Node and Docker). In Unraid: Docker tab → Add Container, name the image `dreamhub:latest`, map ports 8765 (and 8766 for the secure page) and the folder `/config` (the container runs as user 99:100, Unraid's *nobody:users*; on another Docker host give that folder to 99:100 first), set the box's address in the variable `DREAMHUB_WEBCONTROL_URL` (or leave it empty and the setup assistant asks), Apply, open `http://<server>:8765`. The image has to exist on that Docker host itself: build it there, or on another machine and move it with `docker save dreamhub:latest | ssh <server> docker load`. The Unraid template is not part of the release either, so the Docker tab's form is filled in by hand. Keep the appdata folder in your backup. Details, the secure page and reverse proxies: the [manual](docs/USER_GUIDE.md), *On Unraid or another Docker host*. It has run on an Unraid machine for weeks; other Docker hosts have not been tried by us — please tell us how it went.

### Take over from the box

Already running DreamHub on the box? The container can take it over — settings, the dashboard, IPTV, feeds and, with a password, the secrets (TMDB, Plex, AI keys, IPTV logins), the profiles with their PINs and, if you tick it, the certificate authority, so devices that trust the box's secure page trust the container too. Either by file (*Settings → System & backup → Backup & restore* on the box: password, ticks, download; then *Restore from file…* in the container) or in one step: pair the container's box with the DreamHub on it (*Settings → Boxes → the box → DreamHub on …*, code from the box), then *Backup & restore → Take over from …*. An administrator on the box has to confirm the request; the file is handed over once, within ten minutes, encrypted with your password. The container keeps its own push topic and Plex identity unless you tick *This installation replaces the other one*. Update both to the same release first; an older one says so if it cannot take part. Details: the [manual](docs/USER_GUIDE.md), *Moving to another installation*. Treat the take-over as new: please tell us how it went.

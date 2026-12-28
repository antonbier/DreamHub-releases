# packaging/

Builds `dreamhub_<version>_<arch>.deb` (docs/archive/V1_PLAN.md, WP9): the backend binary, its systemd unit, an avahi mDNS service file, and the Enigma2 launcher plugin (`../enigma2-plugin/`), in one installable package. Built by `.github/workflows/package.yml` (both architectures, uploaded as a workflow artifact) when something that goes into the package changed, on a release tag and on demand; released packages are attached to the GitHub releases and put into the apt feed (`scripts/publish-feed.sh`).

```sh
# from the repo root
sh packaging/build-deb.sh                # dist/dreamhub_<version>_arm64.deb
ARCH=armhf sh packaging/build-deb.sh     # dist/dreamhub_<version>_armhf.deb
```

| `ARCH` | Boxes | Status |
| --- | --- | --- |
| `arm64` (default) | Dreambox One, Two | tested on a Dreambox One (DreamOS 2.6) |
| `armhf` | DM900 UHD, DM920 UHD | built; smoke-tested on the One's 32-bit compatibility, not on such a box |
| — | DM7080, DM820, DM520, DM525 (`mipsel`) | can't be built: `modernc.org/sqlite` has no `linux/mipsle` port |

The version comes from `backend/internal/api/router.go` (`Version`); the TV plugin's `PluginVersion` (`enigma2-plugin/src/__init__.py`) must match it, or the plugin reports a version mismatch.

Requires `go`, `msgfmt` (Debian/Ubuntu: `apt install gettext`) and `dpkg-deb`/`fakeroot` (already present on most Debian-family systems, including the CI image). Build the frontend first (`npm run build` in `../frontend`) — the binary embeds whatever is in `backend/internal/webui/dist`.

## What it installs

| File | Purpose |
| --- | --- |
| `/usr/bin/dreamhub` | the backend binary (frontend embedded via `go:embed`) |
| `/usr/bin/dreamhub-dockerd-helper` | the helper that alone holds the Docker socket for the Apps page; its units (`dreamhub-docker.service`, `dreamhub-dockerd-helper.service`) stay disabled until "Set up Docker" |
| `/lib/systemd/system/dreamhub.service` | the systemd unit, enabled and started by `postinst` |
| `/usr/share/doc/dreamhub/` | the license and the notices of the libraries (see below) |
| `/etc/default/dreamhub` | optional, not shipped: `DREAMHUB_LISTEN_ADDR=:<port>` read by the unit |
| `/etc/avahi/services/dreamhub.service` | mDNS advertisement (`<box>.local:8765`) |
| `/usr/lib/enigma2/python/Plugins/Extensions/DreamHub/` | the TV launcher plugin, `.po` files pre-compiled to `.mo` |

`postinst` never restarts `enigma2`: when the launcher plugin changed (it keeps a checksum) it prints that the plugin loads at the next enigma2 restart, because a package script cannot ask whether someone is watching or a recording is about to start. It also copies the port from `/etc/default/dreamhub` (`DREAMHUB_LISTEN_ADDR=:<port>`, optional; the TV plugin's settings write it) into the avahi file, and says so if the service did not start (usually a taken port). `postrm` only removes `/data/dreamhub` (the SQLite database and its settings) on `purge`, never on a plain removal, so reinstalling later picks up where the user left off. Install and in-place upgrades are confirmed on the reference box (ARCHITECTURE.md).

## Making a release

See `docs/RELEASE.md` — the checklist, including the build order that keeps the embedded web UI intact.

## The other packages

- `FLAVOR=server ARCH=amd64 sh packaging/build-deb.sh` (`ARCH` is `arm64`, `armhf` or `amd64`) builds `dreamhub-server_<version>_<arch>.deb` for a Raspberry Pi, a mini PC or a server (`packaging/server/`: no TV plugin and no Docker helper; `dreamhub-setup <box address>` sets it up).
- `packaging/build-image.sh` (`FLAVOR=docker scripts/build-release.sh`) builds the container image from `packaging/docker/`; the Unraid template (`packaging/docker/dreamhub.xml`) is not part of the published source until an image is published.
- `extension-template/` is the starting point for packaging an extension (see `docs/BUILDING_EXTENSIONS.md`).

## The license

Every package carries the license where Debian looks for it: `/usr/share/doc/<package>/` holds `copyright`, `LICENSE` (the GPL-3.0 text), `NOTICE` (author and the additional terms) and, for the program packages and the image, `THIRD_PARTY.md` and `THIRD_PARTY_LICENSES.txt` (the libraries inside and their notices). `../scripts/check-package-legal.sh` opens a built `.deb` and checks that they are there; `../scripts/build-release.sh` runs it.

## What's still open

- MIPS packages (see above).
- Uninstall and purge (`dpkg -r`, `dpkg -P`) have not been run on a real box: the reference box keeps DreamHub installed.

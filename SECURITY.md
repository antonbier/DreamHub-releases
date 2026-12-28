# Security

DreamHub runs inside a home network and controls a TV box, so please treat a vulnerability seriously and report it privately.

## Reporting

Use GitHub's **private vulnerability reporting**: in this repository open **Security** and choose **Report a vulnerability**. Please do not open a public issue for a security problem.

If that button is missing, open an issue that says only "security contact wanted" (no details) and a private way will be arranged.

Include the version (Settings → System & backup → About DreamHub), what you found, how to reproduce it and what an attacker would gain. Remove real addresses, passwords and tokens from what you send.

You will get an answer as soon as the maintainer can; this is a hobby project run by one person, so please allow some days. A fix is published as a new release, and the reporter is credited if they wish.

## How DreamHub is protected

What a report is measured against:

- **Login and roles.** With the login switched on, every `/api/v1` route needs credentials: Basic Auth or an API token (`Authorization: Bearer dh_…`; only a hash of a token is stored). Profiles are *admin* or *viewer*, and a profile can have a PIN; wrong PINs are answered with a growing pause. There is deliberately no "forgot password" route: a forgotten sign-in or PIN is reset on the machine itself, by root or the account that owns the data folder, with the service stopped (in the container, where the service cannot be stopped, `docker exec -it dreamhub dreamhub reset-auth --force` and then a restart of the container) (`dreamhub reset-auth`, `dreamhub reset-pin`; see the user guide), which opens nothing the network could use, because whoever can run it can already read the database. An administrator's PIN is replaced, not emptied, when there are several profiles. A few things are public on purpose: `/api/v1/health`, the QR image, the certificate of DreamHub's own certificate authority, the pairing handshake between two DreamHubs (it needs the code shown on the other box), the TV's own sign-in (it only answers the box itself, from the loopback address) and its phone pairing (the one-time code, then the TV's *Allow*), the media-stream addresses the box's player or a relay fetches (a short-lived ticket in the path), an extension's own process registering itself (from the loopback address only), and the page shell a browser loads before it signs in. The assistant (MCP) endpoint and the webhooks that outside services call use their own tokens instead of a browser session.
- **Cross-site requests.** Every browser request that changes something (POST, PUT, PATCH, DELETE) needs the `X-DreamHub-Request` header and is checked against `Origin` and `Host`; the few routes called by programs rather than browsers (MCP, webhooks, the tuner scan, the feed doors) are the documented exceptions and carry their own key or token.
- **Preview and confirm.** Changes to recordings, timers, channel lists, box settings and the system are made in two steps (a plan you can read, then apply; a channel's logo is the one change that is written at once, and says so); the assistant, and an outside one over MCP, can only propose.
- **Pairing a phone with the TV.** The TV shows a one-time code (a QR code with the code in it, valid five minutes); the phone sends it, and the TV has to confirm with *Allow* before the phone gets a session of the TV's profile. Wrong codes lock the source out for a while.
- **Pairing two DreamHubs** (taking over from the box, playing on another box) uses a code shown on the other box; what is handed over for a take-over is encrypted with a password you choose.
- **HTTPS.** DreamHub can also serve its pages over HTTPS on port 8766, with its own certificate authority; the plain port 8765 stays.
- **Secrets** (box login, API keys, tokens) are masked when settings are shown.
- **Addresses without the login, on purpose:** the feed addresses (`/feeds/<key>/…` and the Xtream-style `/player_api.php`, `/xmltv.php`, `/live/…`) that players such as Plex, Jellyfin, Kodi or TiviMate read. They carry their own random key and serve only what you switched on for that feed; treat such an address like a password.

## What counts

- Getting past the login, the roles (admin / viewer) or the PIN lock.
- Cross-site requests that change something.
- Pairing a phone or another DreamHub without the confirmation.
- Reading or writing files outside what DreamHub is meant to touch.
- Secrets (box login, API keys, tokens) shown or stored in the clear where they should not be.

## What does not

DreamHub is meant for a trusted home network. Putting it on the open internet without a reverse proxy and its own login is not a supported setup. The box's own web interface (port 80) belongs to the receiver's maker, not to this project. The package feed (`apt`) is not signed (`[trusted=yes]`, like the other Dreambox plugin feeds); each release lists its packages with checksums in `SHA256SUMS`, and when DreamHub's own update downloads a package from the release it checks it against them. An update that comes through the feed is installed by `apt` from that unsigned feed, so it rests on trusting the `DreamHub-releases` repository.

## Supported versions

Only the latest release gets fixes.

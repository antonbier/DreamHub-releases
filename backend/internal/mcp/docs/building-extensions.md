# Building a DreamHub extension

This is for anyone who wants to add something to DreamHub that isn't already there — a bridge to another system (a smart switch, a sensor, another box), or a self-hosted app you'd like to see in AppsHub's catalog. It explains the two different ways to do that, and walks through building and packaging a real extension.

## Which one do you want?

DreamHub has four ways something new can show up in it, and they're not interchangeable:

| You want to… | Build | Where |
| --- | --- | --- |
| Show values, a short list, a calendar, or buttons for a device or web service that speaks plain HTTP or JSON (a plug, Home Assistant, a weather API) | **A declarative extension**: one JSON manifest, no code, no process. Start with [`EXTENSION_MANIFEST.md`](EXTENSION_MANIFEST.md) and the files in [`examples/`](examples) | Apps → Extensions |
| Talk to something that needs its own code (discovery, a custom protocol, encryption) | **A process extension** (the rest of this document) | Apps → Extensions |
| Run a self-hosted app (your own, or one you'd like added) as a container | **Nothing — it's curated** | Apps → Apps |
| Add a genuinely new area of DreamHub itself (a new hub) | **A core contribution** | talk to the maintainers first |

Try the declarative kind first: most things people want fit it, it is safer for the person installing it (they read exactly which hosts and requests it uses before saying yes), and nothing has to be packaged. The two kinds share one renderer and one preview-and-confirm flow; they differ in how they are described (`manifest: 1` for a manifest, `schemaVersion` for a process) and where they run.

**Process extensions** are what the rest of this document covers (declarative ones are in `EXTENSION_MANIFEST.md`): a separate process you write and run, registering with DreamHub and describing a small widget-based UI. This is the real, open plugin mechanism — nobody has to ask permission to write one, and it never touches DreamHub's own code.

**AppsHub's curated catalog** is *not* an extension mechanism, on purpose: the list (`backend/internal/appcatalog`) is plain, hand-maintained project data, deliberately lean, with no submission API. If you want your own self-hosted app added to it, open an issue with its Docker Hub image, confirmed architectures, container port and config path (it becomes an entry in `appcatalog.Apps`; pull requests cannot be merged for now, see `CONTRIBUTING.md`) — it is not a separate process to build. Free search in that same tab already lets anyone check whether *any* Docker Hub image would run on a given box's processor; only installing one is still curated-only today.

A genuinely new **hub** (its own nav entry, its own page, its own backend package) is a much bigger thing — it means contributing to DreamHub's own core, following the project's rules (preview and confirm, hubs reach data only through connectors; see `CONTRIBUTING.md`). Open an issue and talk it through before writing code; this document doesn't cover that path.

The rest of this guide is about the **process extension**: a program you write and run. For a declarative one, [`EXTENSION_MANIFEST.md`](EXTENSION_MANIFEST.md) is the whole guide.

## What an extension actually is

A separate OS process — your own binary, your own small HTTP server, bound to `127.0.0.1` only, never reachable from the LAN or the internet. DreamHub's own backend is the only thing that ever calls it; it never calls out anywhere else DreamHub proxies for it. **An extension never ships any frontend code** — `frontend/src/components/extensions/ExtensionWidgets.vue` is the one generic renderer every extension's widgets go through, the same component for all of them.

At a high level:

1. On startup, it registers itself with DreamHub once.
2. From then on, DreamHub's backend calls it, never the other way around: "what do you look like right now" (polled fresh on every page load, no push/webhook mechanism today) and "do this" (through the same preview-then-confirm flow every built-in hub's own actions use).
3. If your process isn't running, or answers something DreamHub doesn't understand, its card shows "unavailable" with a reason — it doesn't break anything else.

## 1. Register

```
POST http://127.0.0.1:8765/api/v1/extensions/register
Content-Type: application/json
X-DreamHub-Request: 1

{
  "id": "my-extension",
  "name": "My Extension",
  "icon": "control",
  "admin": false,
  "schemaVersion": 1,
  "baseUrl": "http://127.0.0.1:9100"
}
```

- `id` — stable and unique across extensions, e.g. `"ewelink"`.
- `name` — shown next to your widgets, literal text (an extension owns no DreamHub locale file, unlike a built-in hub's label — there's no i18n key to localize this into).
- `icon` — one of the names `frontend/src/components/Icon.vue` recognizes; anything else falls back to the dashboard icon.
- `admin` — `true` if only admins should see your card (the same binary on/off choice a built-in hub's own permission makes — there's no finer-grained permission an extension can ask for).
- `schemaVersion` — the widget schema version you're writing against; `1`, `2` (settings), `3` (start-page tiles, `info`/`link` settings) or `4` (more widget types) today (see "Versioning" below).
- `baseUrl` — where DreamHub should reach *you*, e.g. `http://127.0.0.1:9100`. Must itself be a loopback address — DreamHub checks this and the request's own origin, and refuses anything else, the same loopback-only check `PlexHub`'s own box-side media handoff uses.

The call answers `200 {"registered": true, "coreSchemaVersion": 4}` (the number grows with the core) on success. There's no DreamHub login involved — the handshake is public but gated entirely by the fact that only a process already running on this device can reach `127.0.0.1`.

Registration isn't persisted by DreamHub across a restart (the same as your own process restarting loses nothing either way) — register again on startup, every time, and repeat it now and then (eWeLink does so every minute) so a restart of DreamHub does not lose you.

## 2. Answer DreamHub's three calls

All under your own `baseUrl`:

### `GET /widgets` → `200`, a JSON array

Called fresh on every `GET /api/v1/extensions` — no caching on DreamHub's side, so answer quickly (DreamHub itself gives up after 5 seconds and shows your card unreachable). Each element is one widget, one of four shapes:

| Type | Fields used | What it shows |
| --- | --- | --- |
| `"status"` | `label`, `value`, `tone` (`"good"`, `"warn"`, `"bad"`) | A one-line colored status, e.g. "Switch: On" |
| `"meter"` | `label`, `current`, `max`, `unit` | A bar/gauge, e.g. battery or signal level |
| `"list"` | `label`, `rows: [{label, value, icon?}]` | A short table of rows |
| `"action"` | `label`, `actionId`, `buttonLabel` | A button; pressing it starts the preview→confirm flow below, calling your `actionId` |

```json
[
  {"type": "status", "label": "Switch", "value": "On", "tone": "good"},
  {"type": "action", "label": "Switch", "actionId": "toggle", "buttonLabel": "Turn off"}
]
```

Every field not used by a given `type` is simply omitted — the renderer only looks at the ones its type defines, and it skips a widget of a `type` it doesn't recognize (a newer extension against an older DreamHub) rather than showing it broken.

### `POST /actions/{actionId}/plan` → `200`, an `ActionPreview`

Called when someone presses your action button, *before* anything happens — this is the "preview" half of preview-and-confirm. Return what pressing it would actually do, in words, plus a fingerprint of your current state:

```json
{"summary": "Turn the switch off.", "fingerprint": "on-7"}
```

`fingerprint` is yours to define (a revision counter, a hash of your state — anything that changes whenever the thing this action would affect changes). It's shown to the user as part of the preview and sent back unchanged on apply.

### `POST /actions/{actionId}/apply` with `{"fingerprint": "..."}` → `200`, or `409`

Called only after the person confirms. **Check the fingerprint against your current state before doing anything** — if it doesn't match what you'd hand out right now, your own state moved since the preview (someone else flipped the switch from its own app, say), and the honest answer is `409` — DreamHub shows this as "that changed since you looked, try again," never silently reapplying a now-stale preview. Apply the change and return `200` only once it's actually done.

```go
// Pseudocode for the toggle example above
func applyToggle(fingerprint string) (status int) {
    if fingerprint != currentFingerprint() {
        return 409 // stale — refuse, don't guess
    }
    flipTheSwitch()
    return 200
}
```

## Start-page tiles (schema version 3, optional)

An extension decides for itself whether anything of it is worth a glance on DreamHub's start page. Any `status`, `meter` or `list` widget it flags with `"tile": true` is shown in the start page's **Extensions** tile, under the extension's name; an extension that flags nothing has no block there, and with no extension flagging anything the tile does not appear at all. `action` widgets are never shown on the start page (switching keeps its preview on the Apps page). Register with `"schemaVersion": 3` to use it; an older DreamHub (schema 2) shows the unknown field's extension as unsupported, so the package should depend on the DreamHub version that brought it (0.8.0).

```json
{"type": "list", "label": "Plug · Consumption", "tile": true,
 "rows": [{"label": "Power", "value": "212.5 W"}, {"label": "Today", "value": "1.42 kWh"}, {"label": "This month", "value": "18.30 kWh"}]}
```

## Settings (schema version 2, optional)

An extension that needs something typed in — a device key, a name, a language — says so by registering with `"settings": true` and `"schemaVersion": 2`. Its card then gets a **Settings** button (admins only) that opens one generic form; the extension ships no frontend code for it. DreamHub stores nothing: **the extension keeps its own values** (it already owns a config file), and the form is just a view onto them.

### `GET /settings` → `200 {"fields": [...]}`

```json
{"fields": [
  {"key": "lang", "label": "Language", "type": "select", "value": "de", "options": [{"value": "de", "label": "Deutsch"}, {"value": "en", "label": "English"}]},
  {"key": "key:1000000001", "label": "Device key · 1000000001", "type": "secret", "set": true, "help": "Fetched once from your eWeLink account."}
]}
```

- `type` is `"text"`, `"secret"` (a password input; **never send its value** — `"set": true` only says one is stored), `"bool"` (`"true"`/`"false"`) or `"select"` (with `options`). Schema 3 adds `"info"` (a sentence, its `value`, nothing to enter) and `"link"` (an address opened in a new tab, its `value`, e.g. a login page — useful when a value has to be fetched from a service by logging in there; the person pastes the result into a text field). Neither is ever sent back.
- `help` is one plain sentence under the input: where the value comes from.
- The list may differ from call to call — eWeLink lists one group of fields per device it has seen.

### `PUT /settings` with `{"values": {key: value}}` → `200` (or `204`), or `400 {"error": "..."}`

Only the keys the person changed are sent; an untouched or empty secret is not sent at all. Answer `400` with a sentence in your own words to refuse a value — it is shown as is. DreamHub then asks `GET /settings` again for the form's new state.

## Widgets of schema 4

Schema 4 adds eight widget shapes and a few fields to the four above. They are what a [declarative extension](EXTENSION_MANIFEST.md) (no process, only a manifest) uses, and a process extension can answer them too; the renderer is the same one. Fields not used by a type are omitted. Every text is shown as **plain text** — no HTML, no links, whatever a device or webhook put into it.

| Type | Fields | Shows |
| --- | --- | --- |
| `value` | `label`, `value`, `unit`, `trend` (`up`/`down`/`flat`) | a large number with its unit and an optional marker |
| `toggle` | `label`, `checked` (absent = unknown), `actionId` | on/off; pressing it starts the usual preview with `actionId` |
| `buttons` | `buttons: [{actionId, label}]` | a row of action buttons, each with the preview |
| `table` | `label`, `head: [text]`, `body: [[text]]` | a few columns and rows |
| `chips` | `chips: [{label, value, tone?}]` | a row of small status marks |
| `text` | `text` | a short paragraph |
| `qr` | `text` (≤ 200 characters) | a QR code made in the browser (a guest Wi-Fi, a link); the text is not shown beside it |
| `timeline` | `entries: [{at, label, value?}]`, newest first | the last events with their times |

Fields for every type: `section` (consecutive widgets with the same section share a small heading), `tile` (start page; only `value`, `toggle`, `status`, `meter`, `list`, read-only there), and for a value read from a source that cannot be reached right now `stale: true` with `age` in seconds — the last known value is shown dimmed with "last known value, 5 minutes ago". `meter` also takes `min` (default 0). A declarative card may carry `columns` (1–3; one column on narrow screens); a process extension cannot.

A declarative extension does not send these: its manifest names the widgets (`source`, `showIf`, `section`, `layout.columns`, see the plan) and DreamHub resolves them against the last values it read (`extdecl.Render`). A widget whose `showIf` does not hold, or whose value was never read, is left out. [`examples/declarative-demo.json`](examples/declarative-demo.json) is a manifest that uses every type once; a test keeps it valid.

DreamHub reads a declarative extension's devices only while its card or start-page tile is on screen: the page asks again about every 30 seconds, and each ask keeps the polling alive for a minute.

## A page on the TV (declarative extensions)

A declarative extension can add one page to the DreamHub screens on the TV (the native Enigma2 plugin). It adds **data, never layout and never code**: the manifest names a block the plugin can draw and the source that fills it; the plugin draws it with the remote.

```json
"sources": [{"id": "cal", "format": "ics", "http": {"url": "https://calendar.example.com/family.ics"}, "every": 900}],
"tv": {"title": {"en": "Calendar", "de": "Kalender"}, "icon": "calendar", "block": "month", "source": "cal"}
```

- `tv.title`: the page's name per language (two lowercase letters, at most 8, each up to 60 characters); **`en` is required** and is shown for every language without its own entry.
- `tv.icon`: optional, a short lowercase name; a plugin that does not know it draws a generic icon.
- `tv.block`: `month` (a calendar month with the days that have events, and the day's events beside it), `switch` (an on/off switch with its figures), `list` (up to 40 rows, a title and a line each: requests, a to-do list, the entries of a feed) or `values` (a few large figures: a plug's power, a server's state).
- `tv.source`: the id of a source of this manifest. For `month` it must be an **`ics` source**, for `list` a source with a **`rows`** spec (`"rows": {"items": "$.results", "title": "$.title", "line": "$.status"}`: the array of the answer and the paths inside each element), for `values` any source whose fields the measures name.
- `tv.status` (optional): `"source.field"`, a text field shown as the app tile's one line. Without it the calendar's line is its next event and a switch's line its state.
- `tv.start` (optional, default false): the app also has a tile on the TV's start page.
- `tv.switch` (block `switch`): `{"action": "<action id>", "state": "source.field"}`. The action must have the value kind `switch`; the field is `true`/`false`, `"on"`/`"off"` or `1`/`0`.
- `tv.measures` (optional for `switch`, required for `values`, at most 6): `[{"label": "Power", "source": "power.watts", "unit": "W"}]`, read-only figures shown with the switch.

An extension with a `tv` object is an **app**: a tile on the TV's Apps page with one status line, and (with `start`) a tile on the start page. The plugin has no list of apps and no code for yours: it draws the page the backend names. A registered extension (a separate process) becomes an app by registering with `"tv": true`: its status widget with `"checked": true|false` plus the action widget with the same label are the switch, and its `list` widgets whose label starts with the same name are the figures.

**An action that takes a value** (the TV's switch):

```json
{"id": "set", "title": "Switch the plug", "preview": "The plug is switched {value}.",
 "params": {"channel": "0"}, "value": {"kind": "switch"},
 "steps": [{"http": {"method": "POST", "url": "http://plug.lan/rpc?id={param:channel}&to={value}"}}]}
```

`value.kind` is `switch` (the value is the text `on` or `off`), `number` (`min`, `max`, optional `step` and `unit`) or `choice` (`choices`, at least two). **Only a switch is run today**; the other two are valid manifests, so one written for a dimmer stays valid, but planning them is refused (`value_kind_unsupported`). `{value}` is replaced in the URL, the header values, the body and the `preview`; `params` are fixed parameters (letters, digits and `. _ : -` only, up to 8) that a step names as `{param:name}`. Neither may stand in a URL's scheme or host, so no value can change where a request goes. The preview sentence is shown with the plan; without one the plan says "Ran action …". The TV sends only the action id and `on` or `off`; the plan, its preview and its apply are the same as for a button in the web.

An **`ics` source** (`"format": "ics"`, HTTP only, **no `pick`**) reads an iCalendar feed. DreamHub keeps the events from 31 days back to 120 days ahead (at most 400): start, end, whole-day or not, and the title. Recurring events (`DAILY`, `WEEKLY` with `BYDAY`, `MONTHLY`, `YEARLY`, with `INTERVAL`, `COUNT`, `UNTIL` and `EXDATE`) are expanded on the box; cancelled events and anything unreadable are skipped. Titles are plain text, cut at 120 characters. The usual source rules hold: only the listed hosts, `every` 10 seconds to a day, read only while someone looks at the page. The page is read-only; the TV cannot change the calendar. An extension that is paused has no page. A full example is [`examples/tv-calendar.json`](examples/tv-calendar.json) (a test keeps it valid); the answer the TV gets is part of the box's TV contract (an internal document, not published).

### Ready-made ones: weather, Shelly, Home Assistant

Three examples in `docs/examples/` come in English (`<name>.json`), German (`<name>.de.json`) and Italian (`<name>.it.json`); the three files of one example share the id, so install only one. Each is attached to the release too. Open the file, change the addresses named below, and import it under Apps → Extensions (file or paste); the preview names every host before anything is saved.

**Weather.**
`docs/examples/weather.json` (labels in English), `weather.de.json` and `weather.it.json` are the same extension (`id` `weather`) with today's weather from [Open-Meteo](https://open-meteo.com): no account, no key, `internet: true` for the one host `api.open-meteo.com`, read every 30 minutes. It shows the temperature now and how it feels, today's high and low, the chance of rain and tomorrow's high as a `values` page on the TV with a start-page tile, and the same figures plus the wind on its card in the web. To use it: open the file, change `latitude` and `longitude` in the source's address to your place (the example is Frankfurt), and import it in DreamHub under Apps → Extensions (file or paste); the preview names the host and the address before anything is saved. Install only one of the three files: they share the id. Figures are shown with a decimal point (`11.7 °C`) in every language, since an extension's values are plain text. Open-Meteo's data is CC BY 4.0, and the card says so; its free tier is for non-commercial use.

**Shelly plug** (`shelly.json`, id `shelly`): a Shelly plug or relay of generation 2 or newer (Plus, Pro, Gen3, Gen4), in the LAN, no cloud. It reads `GET /rpc/Switch.GetStatus?id=0` every 15 seconds (on/off, power, voltage, energy, temperature); the TV's switch sends `GET /relay/0?turn=on|off` (the HTTP endpoint the Switch component documents), the web card's toggle `GET /rpc/Switch.Set?id=0&on=true|false`. Replace `shelly.lan` everywhere by the device's address; for another channel of a relay change `id=0` and the `channel` parameter. The device's own password must be off: DreamHub sends no digest login. Generation 1 devices answer a different status call and are not covered.

**Home Assistant** (`homeassistant.json`, id `homeassistant`): one switch and two sensors through Home Assistant's REST API. Replace `homeassistant.lan` (the host name alone in `hosts`, with the port `:8123` in the address of every request) and the entity ids `switch.living_room_lamp`, `sensor.living_room_temperature`, `sensor.living_room_humidity` by yours (for a light use `light.…` and the `light/turn_{value}` service); after the import enter a long-lived access token (Home Assistant: your profile → Security) as the secret `token`. The switch sends `POST /api/services/switch/turn_on|turn_off` with the entity id.

Both switch only after the preview and a confirmation, on the TV and in the web; neither is marked `safeToAutomate`. The preview shows the new state as `on` or `off` in every language, since an action's value is a fixed word.

## Versioning: additive only

`schemaVersion` only ever grows when DreamHub's core adds a new, *optional* widget type or field — it never removes or redefines one. Write your extension against the version you need; it keeps working against every newer DreamHub forever, because a newer core still understands the older shape, it just also understands more now. If you ever see DreamHub advertise a `coreSchemaVersion` higher than what you wrote against, there's nothing to do — your extension still works exactly as before, there's just more available if you want it.

## A minimal worked example

[`extensions/ewelink/`](../extensions/ewelink) is a complete, real extension — its own Go module, its own `.deb` built from the template, discovery, encryption, a fingerprint-checked switch action; start there. `backend/internal/extension/mock/mock.go` in this repo is a smaller, in-process implementation of exactly this contract — a one-socket "smart switch" with a status widget and a toggle action, fingerprint-checked apply included. Reading it is the fastest way to see the whole contract in ~70 lines of Go; the shape translates directly to any language, since it's all just JSON over HTTP.

## 3. Package it (optional, but the convention for distribution)

`packaging/extension-template/` has everything to build your extension as its own installable `.deb`, matching how DreamHub packages itself:

- `control.template` — the `.deb`'s own control file (fill in your id, version, architecture, maintainer).
- `extension.service` — a systemd unit that runs your process as its **own dedicated system user** (created by `postinst.template`, removed only on purge), hardened (`NoNewPrivileges`, a read-only view of the system outside its own state directory, every Linux capability dropped, network restricted to loopback only via `RestrictAddressFamilies`/`IPAddressAllow=localhost`). This isn't optional boilerplate — it's what makes "an extension can only ever reach `127.0.0.1`" actually true at the OS level, not just a convention your code happens to follow.
- `postinst.template` / `prerm.template` / `postrm.template` — install/remove lifecycle, matching DreamHub's own packaging conventions (a plain removal keeps your extension's own state; only a purge deletes it).

See `packaging/extension-template/README.md` for the exact placeholders and how to fill each one in — it's the authoritative reference for packaging, this document only summarizes it.

Extensions are meant to eventually live on their own apt feed (`dreamhub-extensions-feed`, already recognized by DreamHub's own feed list and package browser via the `X-DreamHub-Category` control-file field) — standing up that feed is an operational step, not something your own `.deb` needs to do.

## 4. Try it against a mock DreamHub

You don't need a real Dreambox to develop against — run DreamHub itself in mock mode (`DREAMHUB_MODE=mock`, see `backend/README.md`) and point your extension's registration call at it, the same `127.0.0.1:8765` it would use on a real box. The core doesn't distinguish a mock-mode session from a real one for extensions, except that mock mode already shows a demo socket.

## What this doesn't cover yet

- **Nothing pushes (process extensions).** (A declarative extension can take a webhook.) DreamHub polls `GET /widgets` on each page load; there's no way for your extension to proactively tell DreamHub something changed. If that turns out to matter, it'd be a later, additive addition to the schema (SSE or similar), not something you need to work around today.
- **Permissions are binary.** `admin: true/false` is the whole vocabulary — an extension can't ask for one of DreamHub's finer-grained permissions (`channels.manage`, say). If your extension genuinely needs that kind of integration, it's a sign you might actually want the "core contribution" path from the table above instead.

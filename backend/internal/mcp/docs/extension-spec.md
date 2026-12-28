# Declarative extension manifest

The format of a declarative extension: one JSON document that DreamHub itself interprets. It holds data, never code, and never a secret value. This page is also the MCP resource `dreamhub://docs/extension-spec`. `examples/declarative-demo.json` uses every widget type once.

Anything outside this vocabulary is refused with a list of problems (path and message). A person always confirms the result in DreamHub; an assistant can only propose it (`extension_propose`).

## Top level

| Field | Meaning |
| --- | --- |
| `manifest` | Always `1`. |
| `id` | `a-z`, digits and `-`, 2–40 characters, starts with a letter. Never changes after creation. |
| `name`, `description` | Shown to people; plain text. |
| `hosts` | Every host or IP the extension may contact (at most 8). A URL to any other host is refused. |
| `internet` | `true` allows the listed hosts to be public addresses (a cloud API). Default: private LAN hosts only. |
| `acceptSelfSigned` | `true` switches certificate checking off for these hosts (self-signed or wrong name alike, also for public hosts): use it only for a device on your own network. |
| `secrets` | Secret **names** (a lower-case letter first, then `a-z`, digits, `_`; at most 32 characters; at most 8 names). Values are entered by a person in DreamHub and used as `{secret:name}` in header values and bodies. Never put a value in the manifest. |
| `sources`, `events`, `actions`, `webhook`, `widgets`, `layout`, `tv` | See below. |

The whole document is at most 32 KB; at most 20 extensions are installed at once. `name` is up to 100 characters, `description` and other texts up to 300, a URL up to 500 characters, at most 6 headers per request (`Accept`, `Content-Type`, `User-Agent`, `Authorization` and `X-…` only; an `Authorization` or other credential header must use a `{secret:name}`). A request waits 5 seconds, reads at most 64 KB, at most 2 redirects to the same origin are followed, and one extension makes at most 20 requests a minute. A public address needs `internet` **and** HTTPS. Ids of sources, actions, events, picked fields, parameters and secret names are `a-z`, digits and `_`, starting with a letter. A manifest with problems answers with at most 20 of them. Never targeted: the box itself (WebControl, DreamHub's own API), loopback and link-local addresses.

## sources: what to read

```json
{"id": "power", "http": {"method": "GET", "url": "http://192.168.1.40/status", "headers": {"Authorization": "Bearer {secret:token}"}},
 "every": 30, "pick": {"on": "$.output", "watts": "$.apower"}}
```

- `id` (`a-z`, digits, `_`), at most 8 sources.
- Exactly one of `http` (a source only reads: `method` is `GET` (the default), `url`, `headers`, and no `body`; only an action's step may POST or PUT with a `body` up to 2 KB) or `capability` (`{"id": "<catalog read>", "input": {…}}`, read as the person who owns the extension).
- `format`: `json` (default), `text` (HTTP only; `pick` values are regular expressions with exactly one capture group) or `ics` (HTTP only, an iCalendar feed; **no `pick`**: its events are the one field `events`, shown on a TV page).
- `every`: seconds between reads, 10 to 86400. Sources are only read while a page, tile or rule needs them.
- `rows` (json and capability sources, for a `list` page): `{"items": "$.results", "title": "$.title", "line": "$.status"}`. `items` is the path of an array in the answer; `title` and the optional `line` are paths inside each element. DreamHub keeps up to 40 rows as plain text (cut at 120 characters; an element without a title is skipped) in the one field `rows`. A source with `rows` needs no `pick`.
- `pick`: field name → path `$.a.b[0]` (no expressions), up to 12 fields. Later widgets and events refer to `source.field`.

## events

`{"id": "plug_off", "when": {"source": "power", "field": "on", "becomes": false}, "debounce": 60}`. Exactly one of `becomes`, `above`, `below`. They become catalog events `ext.<id>.<event>` (hyphens in the id become `_`: `my-plug` gives `ext.my_plug.<event>`) that rules can use. At most 8.

## actions: what the buttons send

```json
{"id": "restart", "title": "Restart", "permission": "control", "safeToAutomate": false,
 "steps": [{"http": {"method": "GET", "url": "http://192.168.1.40/off"}}, {"wait": 10}, {"http": {"url": "http://192.168.1.40/on"}}]}
```

One to five steps per action, at most 6 actions. A step is exactly one of `http` (as above, but `method` may also be `POST` or `PUT`, and only then a `body` of up to 2 KB), `wol` (`{"mac": "aa:bb:cc:dd:ee:ff", "broadcast": "<IP address of a listed host>"}`; without `broadcast` the packet goes to the local broadcast address, UDP port 9), `wait` (seconds, at most 60; at most 120 per action) or `notify` (text for a DreamHub notice). `permission` is `control` (default) or `system`. `safeToAutomate` says a rule's run stage may use it (default false). An action is a plan a person applies; the only way it runs without a person at that moment is a rule the person confirmed with the *run* stage, and only for an action marked `safeToAutomate` that is not `system`. Optional on an action: `preview` (a plain sentence shown with the plan), `params` (fixed parameters, `{param:name}` in a step) and `value` (`{"kind": "switch"}`; `number` with `min`/`max`/`step`/`unit` and `choice` with `choices` are valid but not run yet), and `{value}` in a step's URL path or query, header values or body. See `BUILDING_EXTENSIONS.md`, *A page on the TV*.

## webhook

`{"event": "doorbell", "params": ["who"]}`. DreamHub generates the URL secret and shows it once to a person. A call with a JSON body raises the event `ext.<id>.<event>` with the named fields as text parameters; they are untrusted.

## widgets and layout

`{"type": "value", "label": "Power", "source": "power.watts", "unit": "W", "tile": true}`. At most 16. Types: `status`, `value`, `meter` (`min`, `max`), `toggle` (`on`, optional `off`: action ids), `buttons` and `action` (`actions`: action ids), `table` and `chips` (`items`: `{label, source}`), `text` and `qr` (`text`, or `source` for a read value), `timeline` (`events`), `list`. Optional on every widget: `section`, `tile` (only on `value`, `toggle`, `status`, `meter` and `list`) and `showIf` `{"source": "power.on", "op": "eq|ne|gt|lt", "value": …}`. `layout` is `{"columns": 1–3}`. All widget texts are shown as plain text.

## tv: a page on the TV

`{"title": {"en": "Calendar", "de": "Kalender"}, "icon": "calendar", "block": "month", "source": "cal", "start": true}`. Optional, one per extension. `title` has one text per language (two lowercase letters) and always `en`; `block` is `month` (a calendar; `source` names an `ics` source), `list` (rows of text; `source` names a source with a `rows` spec, see *sources*), `values` (a few large figures: `"measures": [{"label": "Power", "source": "st.watts", "unit": "W"}]`, at most 6) or `switch` (`"switch": {"action": "set", "state": "st.on"}` and optional `"measures": [{"label": "Power", "source": "st.watts", "unit": "W"}]`); `status` (a `source.field` text) is the app tile's line and `start: true` adds a start-page tile. The app appears in the TV's menu and on the Apps page while the extension is enabled; a calendar is read-only, a switch is changed through its action with a preview. See `BUILDING_EXTENSIONS.md`, *A page on the TV*.

## Installing one yourself

In DreamHub open Apps → Extensions → add: choose the `.json` file or paste its text. DreamHub validates it, shows a preview (every host, every secret name, every request and widget, and what an update would widen) and saves nothing until an admin confirms; then enter the secret values yourself. There is no import from a web address on purpose: you read what you install.

## Working with the tools (assistant / MCP)

1. `extension_validate` with the manifest: fix every listed problem; read the summary and, for an installed id, what the change would widen.
2. `extension_dry_run` (only if the token is allowed to): reads each source once without secrets; use it to get `pick` paths right.
3. `extension_propose`: saves a proposal. A person opens it in DreamHub (AI Center → Inbox), reads the hosts, secrets, requests and widgets in plain lists, confirms, and then enters the secret values themselves.

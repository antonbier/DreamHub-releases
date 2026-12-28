# Contributing

Thanks for looking at DreamHub. A few honest words about how this project works.

## Issues are welcome, pull requests are not (yet)

A question, a first try that did not work out, or an idea you are not sure about: start a [discussion](https://github.com/antonbier/DreamHub-releases/discussions). A bug with steps to repeat it: an issue.

DreamHub is developed by one maintainer in a private working repository; this repository is a published snapshot of it, updated with each release. That is why **pull requests cannot be merged here for now** — a change made here would have no way back into the working copy. This may change later.

What helps most:

- **Bug reports.** Say which box (Dreambox One / Two, DM900 / DM920, a VU+ …), which DreamHub version (Settings → System & backup → About DreamHub) and what you did. The self-test (Box admin → Diagnostics) output helps; **remove addresses, passwords and tokens from anything you paste**.
- **Feature ideas.** Tell what you want to do, not only what button you want. Keep in mind the ground rules below.
- **"It works on my receiver" reports.** Which box, which image, what worked — this is how the list of supported devices grows.
- **An extension.** The open way to add something to DreamHub today: a small JSON file, no code, that shows values or buttons for a device or web service. See [`docs/BUILDING_EXTENSIONS.md`](docs/BUILDING_EXTENSIONS.md) and the ready-made examples in [`docs/examples/`](docs/examples). Tell us about one you made; a good one may become a published example.
- **Translations.** The web interface has German, English and Italian; the TV plugin more. A wrong or awkward string is a fine issue.

**Easy ways to start** (no code needed): correct a wrong or awkward translation, test the install on a receiver not yet on the list, tell where the manual lost you, write or try an extension.

**A security problem is not an issue.** Report it privately as described in [`SECURITY.md`](SECURITY.md). Everyone taking part is asked to follow the [code of conduct](CODE_OF_CONDUCT.md).

## Ground rules of the project

- **Preview and confirm.** Nothing changes recordings, timers, bouquets or the box without showing exactly what will change and asking for a confirmation.
- **Alongside, not instead.** DreamHub never modifies the box's own web interface.
- **Home network only, no cloud.** Outside services are used only when you switch them on.

## A note on the source comments

Comments in the code sometimes point to planning documents (`docs/*_PLAN.md`, `ARCHITECTURE.md`) or to issue numbers (`#44`). Those belong to the maintainer's working repository and are not published; the comment still says why the code is the way it is.

## Building it yourself

[`backend/README.md`](backend/README.md) and [`frontend/README.md`](frontend/README.md) explain how to run and test each half. Everything works against a built-in mock box, no Dreambox is needed. Before you send a suggestion in the form of code (as an issue with a patch or a link to your fork): run the checks, `cd backend && go vet ./... && go test ./...` and `cd frontend && npm run build && npm test`; code, comments, commit messages and docs are in English, and every user-visible string goes through the translation files.

You may of course fork the project under the terms of the [GPL-3.0](LICENSE) and the additional terms in [`NOTICE`](NOTICE).

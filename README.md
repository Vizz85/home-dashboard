# Home Dashboard

A family wall display served from a Raspberry Pi to a tablet: calendar
agenda, weather, checklists before leaving home, daily routines and a photo
slideshow. Family members tick items and upload photos from their phones
through a small web app.

The screen and the web app speak Italian; code, configuration and docs are
in English.

## Status

Early development.

| Phase | Scope | State |
| --- | --- | --- |
| 0 | Project skeleton, CI, Pi setup | done (Pi setup pending) |
| 1 | Read-only dashboard: clock, weather, agenda from ICS calendars | done |
| 2 | Checklists and routines, web app, live updates | done |
| 3 | Photo upload and slideshow, automatic screen modes | in progress |
| 4 | Presence sensor (ESP32), remote access, portrait mode | ideas |

## Architecture

A modular monolith in Go: one static binary, ports and adapters, server-side
HTML with Server-Sent Events for live updates. Small state (ticks, sessions)
lives in JSON files for now; SQLite comes with the photos (ADR 0009).

```text
cmd/home-dashboard/   entry point: serve, validate, version
internal/
  app/                wiring: creates adapters, registers widgets and conditions
  domain/             rules and ports; imports nothing from web/ or adapter/
  adapter/            ICS calendars, Open-Meteo weather, JSON file store
  web/                display page, web app, JSON API, SSE
  platform/           config, clock, event bus, scheduler
docs/adr/             architecture decision records
examples/             example configuration, calendars and secrets for local development
```

Decisions and their reasons are recorded in [docs/adr](docs/adr/README.md).

Family-specific data lives elsewhere:

- **Configuration** (list templates, calendar names, location) in a separate
  private repository, validated in CI with `home-dashboard validate`.
- **Secrets** (private calendar addresses, web app PINs) in
  `/etc/home-dashboard/secrets.toml` on the device, never in a repository.

## Development

Requirements: Go (see `go.mod`) and optionally [Task](https://taskfile.dev).

```sh
task test                 # run the tests
task run                  # serve with examples/config on http://localhost:8080
task validate-examples    # validate the example configuration
task build-pi             # build bin/home-dashboard-linux-arm64 for the Pi
task deploy               # build and install on the Pi over SSH
```

Without Task, the same commands are in [Taskfile.yml](Taskfile.yml).

## Web app

`/app` is for phones. Each person in `[users]` of `settings.toml` signs in
with a personal PIN from the secrets file; the phone then stays signed in.
It shows today's event lists (for example the swimming checklist) from the
moment the day starts, not only when they appear on the display. Ticking an
item updates every screen and phone at once; ticks are cleared at midnight.
Routines (schedule lists) are shown on the display only and cannot be ticked.

`/app/photos` uploads photos from the phone (JPEG or PNG). The server keeps
the original, a copy that fits the screen (EXIF orientation applied) and a
thumbnail. When no list is shown and no event is in progress or starts within
`display.upcoming_window`, the display shows the photos one after another
(`display.photo_interval`) with the time, the temperature and the next event
at the bottom; a tap brings the agenda back for two minutes. Photos can be
hidden from the slideshow or deleted. The nightly backup copies the originals
once to `<share>/photos`.

`/status` shows the health of the device and of every source (calendars,
weather, templates) and the latest warnings and errors, so most problems can
be checked without SSH. Add the app to the home screen to use it like an app.

## Screens

Every screen is a browser pointed at the Pi. `/display` uses the defaults;
profiles in `[screens.<id>]` of `settings.toml` are served at
`/display/<id>` with their own number of agenda days and text size. The page
scales to the screen and switches to a stacked layout in portrait, so the same
server can drive several screens, for example a tablet in the hallway and a
second one in the kitchen.
All screens update together.

## Target hardware

- Raspberry Pi 4 Model B (1 GB is enough), Raspberry Pi OS Lite 64-bit, headless,
  on a network cable
- Screens: an Android tablet with Chrome full screen (added to the home screen)
  over Wi-Fi, or any other browser

Setup and updates: [docs/raspberry-pi.md](docs/raspberry-pi.md) for the Pi,
[docs/tablet.md](docs/tablet.md) for the wall tablet.
- Nightly backup to an SMB share on the home router

## License

[MIT](LICENSE)

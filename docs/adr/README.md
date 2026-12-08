# Architecture Decision Records

Each file records one significant decision: its context, the decision and its
consequences. Accepted records are not edited; a changed decision gets a new
record that supersedes the old one.

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](0001-modular-monolith.md) | Modular monolith in a single binary | Accepted |
| [0002](0002-sqlite-pure-go.md) | SQLite with a pure-Go driver | Accepted |
| [0003](0003-server-side-html.md) | Server-side HTML with minimal JavaScript | Accepted |
| [0004](0004-sse-for-display-updates.md) | Server-Sent Events to update the display | Accepted |
| [0005](0005-calendars-via-private-ics.md) | Read calendars via private ICS addresses | Accepted |
| [0006](0006-single-list-model.md) | One list model for checklists and routines | Accepted |
| [0007](0007-compile-time-extensions.md) | Extensions registered at compile time | Accepted |
| [0008](0008-separate-config-repository.md) | Templates and settings in a separate private repository | Accepted |
| [0009](0009-small-state-in-json-files.md) | Small state in JSON files until photos need a database | Accepted |

New records: copy [template.md](template.md), take the next number.

# 9. Small state in JSON files until photos need a database

Status: Accepted (2026-12-08)

## Context

The first state the service keeps is tiny: today's ticks on event lists
(reset at midnight) and a few web app sessions. ADR 0002 chose SQLite for
state, but at this size a database adds a dependency and migrations without
buying anything. The development sandbox used to write this code also could
not download `modernc.org/sqlite`, so it could not have been built and tested
there.

## Decision

Keep each piece of state in its own JSON file in the data directory
(`/var/lib/home-dashboard`): `ticks.json`, `sessions.json`. Files are written
atomically (temporary file, fsync, rename) with mode 0600. Domain code only
sees a `Load`/`Save` port, so the storage can change without touching it.

SQLite (ADR 0002) comes in with the photo index, the first state that is
queried rather than read whole. Ticks and sessions move there at that point.

## Consequences

+ No new dependency; the binary and CI stay as they are.
+ The files are readable by hand when debugging.
+ A power cut leaves the old or the new file, never half of one.
- Every change rewrites the whole file: fine for a few kilobytes, not for
  history or photos.
- No transactions across files; nothing needs them yet.

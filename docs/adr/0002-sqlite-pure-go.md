# 2. SQLite with a pure-Go driver

Status: Accepted (2026-12-05)

## Context

The system stores list state, the photo index and web app settings. It runs
on a single device, with a handful of users. The binary is cross-compiled
from macOS, Windows/WSL and CI for linux/arm64.

## Decision

Use SQLite through a pure-Go driver (for example `modernc.org/sqlite`), in WAL
mode, with numbered SQL migrations embedded in the binary and run at startup.

## Consequences

+ No database server to administer; real transactions.
+ `CGO_ENABLED=0` cross-compilation keeps working.
+ Backups are a single `VACUUM INTO` file.
- The pure-Go driver is slower than the C one; irrelevant at this scale.

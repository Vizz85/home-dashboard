# 7. Extensions registered at compile time

Status: Accepted (2026-12-05)

## Context

Extensibility is a primary quality goal: new display widgets, condition
types, calendar sources and weather providers will be added over time.

## Decision

Each extension point is a small interface (`display.Widget`,
`lists.Condition`, `agenda.EventSource`, `weather.Provider`). Implementations
are registered explicitly in `internal/app`. Configuration decides which
instances are active. No runtime plugins.

## Consequences

+ Adding a feature means a new package and one registration line.
+ Everything is type-checked and testable; no version skew at runtime.
- Extensions require a rebuild and redeploy (a single binary, so cheap).

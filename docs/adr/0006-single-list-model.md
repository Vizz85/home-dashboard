# 6. One list model for checklists and routines

Status: Accepted (2026-12-05)

## Context

Checklists appear before calendar events ("swimming: towel, cap"); routines
appear at fixed times ("before school"). Both are lists of items, some of
which depend on the day.

## Decision

Model both as list templates with a trigger (`schedule`, `event`, `date`) and
items with optional conditions (`weekdays`, `event-today`, `all`, `not`, …).

## Consequences

+ One condition engine; a new condition type works for every list.
+ One file format in the configuration repository.
- Triggers must cover both cases, which makes the trigger type slightly richer.

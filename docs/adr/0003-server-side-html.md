# 3. Server-side HTML with minimal JavaScript

Status: Accepted (2026-12-05)

## Context

The display runs in Chromium kiosk mode on a Raspberry Pi; the web app runs
on family phones. Both are simple pages. A JavaScript framework would add a
toolchain, dependencies and memory use.

## Decision

Render pages and fragments on the server with `html/template`. Use a small
amount of plain JavaScript (or htmx) to swap fragments when the server
announces a change.

## Consequences

+ No Node.js toolchain or bundler to maintain.
+ Light pages; Chromium stays well within the Pi's memory.
- Rich client-side interactions need more care; none are planned.

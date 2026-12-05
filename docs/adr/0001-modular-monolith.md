# 1. Modular monolith in a single binary

Status: Accepted (2026-12-05)

## Context

The system runs on one Raspberry Pi 4 and is maintained by one person in
spare time. It needs clear module boundaries so features can be added without
touching unrelated code, but it must stay simple to deploy and operate.

## Decision

Build one Go binary with modules separated by package: `domain/*` for rules,
`adapter/*` for external systems, `web/*` for HTTP, `platform/*` for shared
infrastructure, and `app` for wiring. Dependencies point towards `domain`.

## Consequences

+ One process and one file to deploy, no containers or orchestration.
+ Module boundaries are enforced by package imports and reviewed in code.
- Modules cannot be scaled or deployed independently (not needed here).

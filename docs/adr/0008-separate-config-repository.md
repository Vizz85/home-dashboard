# 8. Templates and settings in a separate private repository

Status: Accepted (2026-12-05)

## Context

Family data (list templates, calendar names, location) changes on a
different rhythm than the application, and must stay private while the
application code is public.

## Decision

Keep templates and non-secret settings in a private repository
(`home-dashboard-config`). The device pulls it periodically with a read-only
deploy key and reloads without restarting. Its CI runs
`home-dashboard validate .` on every push. The web app shows templates
read-only with a per-day preview. Secrets stay in a file on the device.

## Consequences

+ History, review and backup of the configuration for free.
+ Application and configuration are released independently; files declare a
  `schema` version so both sides can evolve.
- Editing a template needs a commit (from a computer or GitHub's editor),
  not a form in the web app.

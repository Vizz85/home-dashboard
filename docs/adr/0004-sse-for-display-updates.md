# 4. Server-Sent Events to update the display

Status: Accepted (2026-12-05)

## Context

The display must reflect changes (a new calendar event, a checked item)
within 2 seconds. Updates flow only from the server to the browser.

## Decision

Expose Server-Sent Events on `/events`. The server publishes a topic per
change (`agenda`, `weather`, …); the display reloads only the affected
fragment. On reconnect, the display reloads all fragments.

## Consequences

+ No extra library; browsers reconnect automatically.
+ Works through the existing HTTP server and proxies.
- One-way only: if the display ever needs to send data, revisit (WebSocket).

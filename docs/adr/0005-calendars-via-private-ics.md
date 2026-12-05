# 5. Read calendars via private ICS addresses

Status: Accepted (2026-12-05)

## Context

The family uses several Google calendars. The dashboard only needs to read
them. The Google Calendar API requires OAuth, a Google Cloud project and token
refresh.

## Decision

Read each calendar from its private ICS address ("secret address in iCal
format"), polled every 10 minutes. Addresses are stored in the secrets file on
the device, never in a repository. The ICS adapter sits behind the
`agenda.EventSource` interface.

## Consequences

+ No OAuth, no tokens to renew, works with any provider that offers ICS.
+ Changes appear within the polling interval, which is acceptable.
- Read-only; writing events would need CalDAV or the Google API (a new adapter).
- A leaked address exposes the calendar until it is reset in Google Calendar.

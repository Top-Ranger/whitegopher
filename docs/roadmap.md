# Roadmap

Ordered by what I would do next. This is a high-level priority list, not a
work-package plan. See [features.md](features.md) for current behavior and
[time-handling.md](time-handling.md) for the time-handling architecture and
limits.

## Next: prove it with real clients

Before adding more features, complete repeatable runs for DAVx5, iOS/macOS
Calendar and Contacts, Thunderbird, Kontact and Evolution: account setup via
`.well-known`, create/edit/delete, sync after offline edits, invitations
(accept/decline), sharing and free-busy. Use the checklist, test data and seed
script in [client-testing.md](client-testing.md), record exact client/OS
versions, and link the results to issues or other evidence. Fix whatever
surfaces. This is the biggest open risk (scheduling and Apple sharing
especially), and the results decide the order of everything below.

Time handling is already implemented in the current code rather than waiting as
a future work package: filtering, occurrence indexing, expansion, limiting,
free/busy, and scheduling share `internal/icaltime`. Automated `19d.8`
conformance passes, but real-client evidence and release approval remain open
in [timezone-results.md](client-testing/timezone-results.md).

## Phase 3: arbitrary embedded zones and the full time-range matrix

**On hold by explicit user decision. The design was not approved and no
implementation has started.**

The proposal covers custom `STANDARD`/`DAYLIGHT` observance transitions,
historical and open-ended rules, `TZURL`, territory-specific Exchange behavior,
strict expansion output, and the remaining `19d.26` component, property, and
recurrence cases. Its detailed architecture, compatibility matrix, work
packages, and estimate are retained in
[time-handling-phase3.md](time-handling-phase3.md).

The current matrix evidence is incomplete: 4 profiles passed, 1 was adaptively
skipped, 1 failed at `vtodo-start-duration/start-at-end`, and 34 were not
reached. The recurrence fixtures also split same-UID masters and overrides
across resources contrary to RFC 4791 §4.1 and the server's UID uniqueness
check. The proposal keeps that RFC resource model and requires an external
fixture correction rather than cross-resource recurrence support.

Do not start this work while the hold remains. Restarting requires an explicit
user decision lifting the hold and approving the design, matrix, estimate, and
scope.

## Not planned

- Generic arbitrary dead-property storage: RFC 4918 §9.2 makes it a SHOULD,
  and the additional schema plus namespace-aware XML storage and
  canonicalization would add complexity and security surface for an optional
  capability.
- SQLite or Postgres as the server's database.
- Built-in TLS or ACME: use a reverse proxy.
- A Docker image (deployment is a static binary plus MariaDB).

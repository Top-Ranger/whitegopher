# Roadmap

Ordered by what I would do next. This is a high-level priority list; the WP10
names link to the detailed work packages in
[time-handling-phase3.md](time-handling-phase3.md). See
[features.md](features.md) for current behavior and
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

## Phase 3: embedded zones first, full matrix after that maybe

**Roadmap scope selected; WP10.3, WP10.4, WP10.5, WP10.6, WP10.1, and WP10.2
are implemented — the zones-only slice, the component/property matrix, and the
recurrence matrix are complete.** The real-client gate above remains first, and
its findings can reorder this plan.

### WP10 zones-only slice (complete)

WP10.3 (zone API and observance parser), WP10.4 (lazy transition engine),
WP10.5 (consumer/index integration), and WP10.6 (TZURL/Exchange hardening)
are implemented: the `Zone` interface, observance parser, onset generation,
fixed/IANA/embedded adapters, embedded-definition precedence, `zone-coverage`
status, occurrence-index version 3 with MariaDB backfill evidence, the lazy
prefix-deterministic onset cache with sticky exhaustion and per-zone/per-
evaluator work caps, no-network TZURL handling, and territory-divergent
Exchange fixtures are current behavior. All seven recommendation tests in
`zone_recommendations_test.go` pass.

- **WP10.3:** zone API and observance parser. **Done.**
- **WP10.4:** lazy historical/open-ended transition engine, folds/gaps,
  coverage results, deterministic bounded caches, and adversarial caps.
  **Done.**
- **WP10.5:** query, index/backfill, existing expansion, free/busy, scheduling,
  and sharing integration; occurrence-index version 3 with MariaDB backfill,
  version-mismatch candidacy, and concurrent-writer evidence. **Done.**
- **WP10.6:** no-network `TZURL` across PUT/REPORT/indexing/expansion/free-busy/
  scheduling, territory-divergent Exchange fixtures, metrics, and
  documentation. **Done.**

### WP10.1 component/property matrix (complete)

WP10.1 implements the RFC 4791 §9.9 component/property time-range tables:
`Evaluator.MatchComponent` (VEVENT, VTODO with its inclusive boundaries,
VJOURNAL, VFREEBUSY), `Evaluator.MatchAlarm` (absolute, START/END-relative,
and bounded REPEAT triggers), and `Evaluator.MatchProperty` (raw values plus
effective DTEND/DUE from DTSTART+DURATION). Inclusive VTODO/VFREEBUSY
boundaries survive occurrence generation and the SQL candidate prefilter;
the occurrence-index version stays 3. Focused filter-, predicate-, and
REPORT-level tests mirror every non-recurrence matrix profile; the external
`19d.26` checkpoint is run separately against caldavtest. Recurrence
profiles are completed by WP10.2 below.

### WP10.2 recurrence matrix (complete)

WP10.2 implements the recurrence profiles of the RFC 4791 §9.9 matrix with the
master and its overrides in one calendar object resource (RFC 4791 §4.1):
per-instance DTSTART/DTEND/DUE property matching across recurrence sets,
strict expansion (RFC 4791 §9.6.5: only intersecting instances, no recurrence
properties, UTC DATE-TIME values without TZID/VTIMEZONE references, DATE
values preserved, RECURRENCE-ID only on non-initial instances with their
original identity, original bytes returned on incomplete evaluation),
limiting (RFC 4791 §9.6.6: master always retained, overrides retained by
current or original time), and `RANGE=THISANDFUTURE` (RFC 5545 §3.8.4.4:
later master-sourced identities shift by the exact instant difference and
inherit the override's timing, identities stay original, separate later
overrides are not altered). Range-overridden objects receive NULL occurrence
bounds; the index version stays 3 because range overrides were rejected at PUT
validation before WP10.2. Multiple, cancelled, or DTSTART-less range overrides
remain typed unsupported and fail open, retained rather than silently
misexpanded. Strict expansion's output changes are client-visible and were
reviewed as such. Focused filter-, predicate-, expansion-, and limiting-level
tests mirror every recurrence profile; the external `19d.26` checkpoint is run
separately against caldavtest once the external fixture correction lands.

Targeted verification means focused tests for every selected zone behavior and
every affected consumer, MariaDB index-backfill evidence, offline/static and
host-independence checks, generated-data freshness, race tests, and the existing
timezone conformance profiles. It does **not** claim the full `19d.26` matrix.

### after that maybe

- **WP10.0:** external correction of the caldavtest recurrence resources and
  expected hrefs (in progress externally; the server-side recurrence work is
  complete and tested against the corrected single-resource model).
- **WP10.7:** final full-matrix conformance and release evidence.

The recurrence part of the full-matrix evidence remains blocked on the
external fixture: the recurrence fixtures split same-UID masters and overrides
across resources contrary to RFC 4791 §4.1 and the server's UID uniqueness
check. Keep that RFC resource model; correct the external fixture rather than
adding cross-resource recurrence support. All matrix profiles are implemented
server-side with focused tests as described above; only the external
checkpoint and release evidence remain.

The [server comparison](time-handling-phase3.md#10-server-comparison-and-recommendations)
records why embedded zones come first and why the remaining WP10 packages are
deferred.

## Not planned

- Generic arbitrary dead-property storage: RFC 4918 §9.2 makes it a SHOULD,
  and the additional schema plus namespace-aware XML storage and
  canonicalization would add complexity and security surface for an optional
  capability.
- SQLite or Postgres as the server's database.
- Built-in TLS or ACME: use a reverse proxy.
- A Docker image (deployment is a static binary plus MariaDB).

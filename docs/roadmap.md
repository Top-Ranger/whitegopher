# Roadmap

Ordered by what I would do next. See [features.md](features.md) for what
exists and for the limits that motivate these items.

## Next: prove it with real clients

Before adding more features, complete repeatable runs for DAVx5, iOS/macOS
Calendar and Contacts, Thunderbird, Kontact and Evolution: account setup via
`.well-known`, create/edit/delete, sync after offline edits, invitations
(accept/decline), sharing and free-busy. Use the checklist, test data and seed
script in [client-testing.md](client-testing.md), record exact client/OS
versions, and link the results to issues or other evidence. Fix whatever
surfaces. This is the biggest open risk (scheduling and Apple sharing
especially), and the results decide the order of everything below.

## Maybe sometime later

### Floating-time and `VTIMEZONE`-aware filtering

The architecture is in [time-handling.md](time-handling.md). Work packages 1–7
are implemented. Package 8 has enabled `19d.8` and added automated release
gates, but its real-client evidence gate remains open; packages 9–10 are still
proposals. Production `calendar-query` filtering uses the shared evaluator after
sharing projection and the version-aware SQL prefilter. Query/collection
timezone fallbacks are parsed once per report and applied to each projected
object. The first phase covers floating `DATE` and `DATE-TIME` values, IANA
zones, fixed-offset `VTIMEZONE` components, common Windows aliases, occurrence
indexing, and `calendar-query` filtering.

The query `timezone` element is parsed, validated, and applied to floating and
DATE values. Explicit UTC and `TZID` values ignore fallbacks; unknown,
unsupported, and incomplete evaluations fail open. `19d.8` passes in CI with an
explicit PASS check. Real-client evidence and release approval remain package 8;
see [timezone-results.md](client-testing/timezone-results.md). The chosen subset
does not require forking `go-ical`;
[go-ical issue #10](https://github.com/emersion/go-ical/issues/10) remains
relevant to full embedded-zone support.

#### Phase 1 work packages

Packages 1–3 left existing production call paths unchanged. Package 4 versions
occurrence metadata and converts writers without enabling the new filtering.
Package 5 adds the version-aware prefilter and background backfill, still
without changing precise query evaluation. Package 6 parses query and
collection timezone context without connecting it to matching. Package 7
connects that context and the shared evaluator to precise query filtering.
Packages 4–7 can be separate pull requests but form **one release train**: do
not release version-2 occurrence bounds or the new filtering until every writer,
the backfill, the SQL prefilter, and the query path are integrated and package 8
passes.

**1. Pin and generate the timezone data (completed)**

- Scope: add the pinned CLDR XML and Go IANA ZIP, source metadata and license
  notices, offline generators, the generated Windows-alias map, and
  `make generate` / `make check-generated` with a CI freshness check.
- Depends on: nothing.
- Done when: a clean checkout builds offline without running generation; the
  generated Go file, ZIP and metadata are committed and reproducible; every
  default Windows-alias target resolves against the vendored ZIP; and release
  archives contain all required notices. Missing generated Go or ZIP inputs
  fail the build, missing metadata fails generation, and neither case selects
  an empty map or host timezone data.

**2. Implement wall-time values and zone resolution (completed)**

- Scope: add `internal/icaltime` value forms, typed evaluation results,
  fixed-offset/IANA/`X-LIC-LOCATION`/Windows resolution, the deterministic ZIP
  loader, explicit DST gap/fold handling, and per-evaluator caches.
- Depends on: package 1.
- Done when: unit tests cover resolution precedence, query/collection/UTC
  fallback inputs, `-000000`, unknown zones without UTC substitution, DATE
  boundaries, and DST gaps/folds. Results are identical with different host
  `ZONEINFO` settings; existing server paths still use their old code.

**3. Implement recurrence, overrides, and durations (completed)**

- Scope: adapt `rrule-go` to naive wall time and implement `COUNT`, `UNTIL`,
  `RDATE`, `EXDATE`, recurrence identity, moved overrides, exact versus nominal
  durations, and the existing work cap in the shared evaluator.
- Depends on: package 2.
- Done when: DST, fold/gap, `COUNT`/`UNTIL`, override and duration tests pass;
  unsupported forms such as unimplemented `RDATE` PERIOD or
  `RANGE=THISANDFUTURE` return an explicit incomplete result. Cap exhaustion
  and unsupported forms never produce an authoritative partial result.

**4. Version occurrence indexes and convert every writer (completed)**

- Scope: add migration `0021_time_index_version.sql`, versioned store/object
  metadata, shared-evaluator occurrence bounds, conservative `NULL` bounds, and
  recurrence-ID validation. Convert PUT, COPY/MOVE, collection copy, import,
  scheduling and sharing write paths.
- Depends on: package 3.
- Done when: old rows remain version 1; every new or copied row either has
  bounds computed by the current evaluator or current-version `NULL` bounds;
  no path copies old bounds into a row marked current; and migration plus write
  path tests pass. This package is not a standalone feature release.

**5. Backfill safely and version the SQL prefilter (completed)**

- Scope: add the bounded, idempotent background reindexer with small batches
  and compare-and-swap updates, and make `QueryObjects` treat every mismatched
  index version as a candidate.
- Depends on: package 4.
- Done when: tests cover old/new/mismatched versions, concurrent writes,
  repeated backfills and evaluation failures. Failures leave rows at their old
  version, unevaluated rows are never marked current, and stale bounds cannot
  hide a matching object.

**6. Parse query and collection timezone context (completed)**

- Scope: parse zero or one `calendar-query` `timezone` element, including
  escaped XML and CDATA, and construct the query-over-collection-over-UTC
  fallback once per report. Reuse the collection `calendar-timezone` parser.
- Depends on: package 2; it can run in parallel with packages 3–5.
- Done when: duplicate or structurally invalid query zones return `403` with
  `<C:valid-calendar-data/>`, valid unsupported zones remain typed unknown
  results, and tests prove explicit UTC and `TZID` values ignore fallbacks.

**7. Connect the shared evaluator to `calendar-query` (completed)**

- Scope: pass the evaluator through component, property and time-range matching
  in `internal/dav/calfilter.go`; remove its direct UTC recurrence calls and
  apply precise filtering after sharing projection and the SQL prefilter.
- Depends on: packages 5 and 6.
- Done when: fallback, fixed-offset, IANA, Windows-alias, floating/date and
  recurrence href-set tests pass. Unknown, unsupported and incomplete
  evaluations fail open, existing filter tests remain green, and no raw TZID is
  added to metric labels.

**8. Prove conformance and release phase 1 (in progress; real-client evidence pending)**

- Scope: enable only `19d.8-floating-time-filter-timezone`, add low-cardinality
  operational metrics, exercise real clients, measure candidate scans and
  binary size, and update feature, client-testing, architecture and roadmap
  documentation with the exact support boundary.
- Depends on: package 7.
- Done when: `19d.8` passes with exact href sets and its CI exclusion is
  removed while `19d.26` remains excluded; `make test`, targeted race tests and
  static/host-independence builds pass; DAVx5, Apple, Thunderbird/Kontact,
  Evolution and Outlook/Exchange-style fixtures have recorded results; and
  documentation no longer describes phase 1 as merely proposed.
- Current status: `19d.8` is enabled and passes with an explicit CI PASS check;
  `19d.26` remains excluded. Metrics, static/race gates, binary/candidate
  measurements, and automated fixtures pass in
  [CI run 53218367528](https://github.com/Top-Ranger/whitegopher/actions/runs/53218367528).
  Real-client rows are explicitly **Not run** in
  [timezone-results.md](client-testing/timezone-results.md), so this package is
  not complete and phase 1 is not client-verified.

#### Later work packages

**9. Make expansion, free/busy and scheduling consistent (completed)**

- Scope: convert `expand`, `limit-recurrence-set`, free/busy and the remaining
  scheduling paths to the same evaluator; preserve per-user sharing variants.
  Enable applicable `19d.26` profiles only as their behavior lands.
- Depends on: package 7 and the package-8 automated gates. Package 8's separate
  real-client evidence remains open and is not a prerequisite for this work.
- Done when: filtering, expansion and availability agree across DST and
  floating/date cases; incomplete expansion returns original data; and each
  newly enabled conformance profile has passing tests. This is not implicitly
  included in the phase-1 release.
- Current status: expansion, recurrence/period limiting, collection and
  direct-object free/busy, sharing projection, recurrence identity, override
  inheritance, declines, notification text, outbox resolution and iTIP
  recurrence validation use `internal/icaltime`. Database-free tests cover DST,
  floating/DATE fallback, exact versus nominal durations, incomplete results,
  and per-source availability behavior. The full MariaDB, static,
  host-independence and race job passed in
  [CI run 53221822855](https://github.com/Top-Ranger/whitegopher/actions/runs/53221822855).
  A full-matrix checkpoint in the same run reached the remaining WP10
  `vtodo-start-duration/start-at-end` boundary case and failed only
  `19d.26` (640 total, 289 pass, 1 fail, 348 skip, error=2). That profile
  remains excluded; no full-matrix or real-client pass is claimed. The
  checkpoint's two strict-scheduling ERROR entries were a WP4 regression, not
  unrelated failures: recurrence-ID validation rejected overrides attached to
  masters with neither `RRULE` nor `RDATE`. Commit `fa8d0f1` restores the
  previous acceptance for that form while retaining RRULE/RDATE validation.
  [CI run 53223672101](https://github.com/Top-Ranger/whitegopher/actions/runs/53223672101)
  then passed both `19d.13` and `19d.14a`, with 639 total, 291 pass, 0 fail,
  348 skip, error=0.

**10. Evaluate arbitrary embedded zones and the full time-range matrix (phase 3)**

- Scope: design custom `STANDARD`/`DAYLIGHT` observance transitions, historical
  rules, `TZURL`, territory-specific Exchange behavior and the remaining
  `19d.26` component/property/recurrence cases.
- Depends on: package 9 and a separate architecture review.
- Done when: a new design, compatibility matrix and estimate are approved
  before implementation. Do not pull this scope into phase 1 or claim full
  `VTIMEZONE` support from Windows aliases alone.
- Current status: **ON HOLD by explicit user decision. The design was not
  approved and implementation must not start.** The WP9 full-matrix checkpoint
  stopped at `vtodo-start-duration/start-at-end`, where the VTODO DURATION end
  boundary is inclusive but the generic overlap path excludes it. Of the 40 matrix
  profiles, 4 passed, 1 was adaptively skipped, 1 failed, and 34 were not
  reached. The recurrence fixtures also place same-UID masters and overrides
  in separate resources despite RFC 4791 §4.1 and the server's UID uniqueness
  check; the proposal keeps the RFC resource model and requires an external
  fixture correction rather than cross-resource recurrence support.
- Design gate: [phase-3 architecture, compatibility matrix, work packages and
  estimate](time-handling-phase3.md). The proposal covers embedded observance
  transitions, historical and open-ended rules, no-network `TZURL` handling,
  territory-specific Exchange behavior, strict expansion output, index version
  3, and a 24-40 engineering-day estimate for the full scope. After reviewing
  the gate, the user selected **Hold WP10**. The proposal is retained for later
  review only; restarting requires an explicit decision lifting the hold and
  approving the scope.

## Not planned

- Generic arbitrary dead-property storage: RFC 4918 §9.2 makes it a SHOULD,
  and the additional schema plus namespace-aware XML storage and
  canonicalization would add complexity and security surface for an optional
  capability.
- SQLite or Postgres as the server's database.
- Built-in TLS or ACME: use a reverse proxy.
- A Docker image (deployment is a static binary plus MariaDB).

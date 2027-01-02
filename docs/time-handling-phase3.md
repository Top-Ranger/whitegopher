# Phase 3 time handling: embedded zones and the full time-range matrix

**Status: WP10.3 (zone API and observance parser), WP10.4 (lazy transition
engine), WP10.5 (consumer/index integration), WP10.6 (TZURL/Exchange
hardening), WP10.1 (component/property matrix), and WP10.2 (recurrence matrix,
strict expansion, limiting, and `THISANDFUTURE`) are implemented. WP10.0 (the
external caldavtest fixture correction) is handled separately from this
repository, and WP10.7 (final full-matrix conformance) remains open.
The WP8 real-client gate remains open.**

This document records the original proposal, the subsequent server comparison,
and the narrower roadmap selection. It does not record implemented behavior or
move the real-client gate. WP1-WP9 behavior remains as described in
[time-handling.md](time-handling.md), and WP8 real-client testing remains unrun.

## 1. Original proposal recommendation

The original proposal recommended two related but separately reviewable work
streams:

1. **General embedded `VTIMEZONE` evaluation.** Interpret the observances in
   the supplied component instead of identifying a zone only by its TZID.
   Support `STANDARD` and `DAYLIGHT` onsets from `DTSTART`, `RRULE`, and local
   `RDATE` values, including historical rule changes and open-ended rules.
   Keep evaluation deterministic, offline, host-independent, and bounded.
2. **RFC 4791 time-range conformance.** Replace the generic overlap shortcut
   with component- and property-specific predicates, then finish recurrence
   expansion and limiting, including `RANGE=THISANDFUTURE`.

Use an internal zone interface and a lazy observance-transition engine. Reuse
`go-ical` for parsing and `rrule-go` for recurrence expansion. Do not add a
timezone dependency, fork either package, generate TZif at runtime, or fetch
`TZURL` resources.

Keep the RFC 4791 resource model: a recurrence master and its overrides belong
in one calendar object resource. Correct the external conformance fixtures
that currently put them in separate resources; do not weaken UID uniqueness or
add a cross-resource recurrence engine to accommodate those fixtures.

For strict expansion output, follow RFC 4791 section 9.6.5 and the conformance
oracle: returned DATE-TIME values are UTC, expanded data has no `TZID`
references or `VTIMEZONE` components, and only non-initial instances carry a
new `RECURRENCE-ID`. Floating DATE-TIME values use the selected query or
collection fallback before conversion to UTC. DATE values remain DATE values.
Incomplete expansion still returns the original bytes as the established
fail-safe deviation.

These output rules change WP9 behavior and its tests; they are not merely
internal refactoring.

## 2. Evidence and compatibility matrix

The WP9 checkpoint is CI run
[53221822855](https://github.com/Top-Ranger/whitegopher/actions/runs/53221822855).
The matrix contains 40 component/property/recurrence profiles in
`strictTimeRangeSpecs()`. The original checkpoint stopped at the first error,
so later profiles were not evaluated:

- **4 profiles passed** before the failure.
- **1 profile was adaptively skipped** after all its variants were refused.
- **1 profile failed** at `vtodo-start-duration/start-at-end`.
- **34 profiles were not reached** and must not be described as passing or
  failing.

WP10.1 has since implemented every non-recurrence row server-side with focused
filter-, predicate-, and REPORT-level tests mirroring each profile; the
external `19d.26` checkpoint is run separately against caldavtest and its
updated counts are recorded there, not here.

| Profile group | Current evidence | Original full-matrix work |
|---|---|---|
| `vevent-dtend`, `vevent-duration`, `vevent-date-time-no-end`, `vevent-date-no-end` | Passed in the checkpoint; preserved by WP10.1 tests | Preserve with focused boundary, floating, DATE, and request-zone tests |
| `vevent-zero-duration` | All variants refused with `valid-calendar-data`; the adaptive profile skipped them | Retain positive DURATION validation; no server change is needed for this adaptive skip |
| `vtodo-start-duration` | **Implemented in WP10.1**: inclusive effective-DUE boundary matches; occurrence generation keeps window-edge instances | Implement the RFC 4791 VTODO predicate and prevent generic window pruning from discarding the match |
| `vtodo-start-due`, `vtodo-start-only`, `vtodo-due-only`, `vtodo-completed-created`, `vtodo-completed-only`, `vtodo-created-only`, `vtodo-no-temporal-properties` | **Implemented in WP10.1**: each table row evaluated directly and authoritatively | Implement each table row directly; a fail-open result is not evidence of authoritative matching, especially for the always-true no-temporal row |
| `vjournal-date-time`, `vjournal-date`, `vjournal-no-start` | **Implemented in WP10.1**: DATE-TIME instant, DATE one-day, authoritative no-DTSTART false | Implement DATE-TIME instant, DATE one-day, and authoritative no-DTSTART false semantics |
| `vfreebusy-start-end`, `vfreebusy-periods`, `vfreebusy-no-periods`, `vfreebusy-duration-ignored` | **Implemented in WP10.1**: DTSTART+DTEND priority with inclusive DTEND boundary, FREEBUSY/DURATION ignored; otherwise periods | When DTSTART and DTEND exist, use them with the inclusive DTEND boundary and ignore FREEBUSY/DURATION; otherwise evaluate periods |
| `valarm-absolute`, `valarm-relative-start`, `valarm-relative-end`, `valarm-repeat` | **Implemented in WP10.1**: absolute and START/END-relative triggers, all REPEAT occurrences with a bounded trigger count | Evaluate absolute and relative triggers and all REPEAT occurrences with work caps instead of failing open through unsupported occurrence expansion |
| `property-dtstart`, `property-dtend`, `property-dtstamp`, `property-last-modified`, `property-due`, `property-completed`, `property-created`, `property-absent` | **Implemented in WP10.1** for raw values; **per-instance recurring property matching implemented in WP10.2** | Verify raw and recurring property semantics; absent properties must remain absent |
| `property-dtend-effective`, `property-due-effective` | **Implemented in WP10.1**: effective end derived from DTSTART+DURATION when the explicit property is absent | Derive the effective end from DTSTART+DURATION when the explicit property is absent |
| `vevent-recurrence`, `vevent-recurrence-effective-end`, `vtodo-recurrence`, `vtodo-recurrence-effective-due`, `vjournal-recurrence` | **Implemented in WP10.2**: same-resource master/override filtering, per-instance effective-property matching, strict expansion, and current-or-original limiting, tested against the corrected single-resource model | After fixture correction, verify master/override filtering, effective-property matching, expansion, and current-or-original limiting |
| `vevent-recurrence-thisandfuture` | **Implemented in WP10.2**: range-wide instant-difference rescheduling with timing inheritance, original identities, and original-or-shifted limit impact; multiple/cancelled/DTSTART-less range overrides remain typed unsupported and fail open | Implement range-wide rescheduling/duration inheritance and current-or-original limit impact |

### Existing DST passes are not arbitrary-zone evidence

`19d.35` through `19d.35d` pass in CI. Their zone is named
`America/New_York`, and the current resolver can satisfy them through the
vendored IANA location without interpreting the embedded observances
(`Evaluator.resolveDefinition` in `internal/icaltime/zone.go`). They remain
useful regression tests, but WP10 must add custom zones and an IANA-named zone
whose embedded rules deliberately differ from the vendored IANA rules.

## 3. Standards constraints that affect the design

### 3.1 Recurrence resources

RFC 4791 section 4.1 requires components with the same UID in a collection to
be in the same calendar object resource so that a recurrence set is kept
together. `strictTimeRangeRecurrenceResources` currently creates separate
master and override resources
(`strictTimeRangeRecurrenceResources` in
`caldavtest/internal/groups/strict_time_range_recurrence.go`). White Gopher
already rejects that second PUT with `no-uid-conflict` in `Store.putObject`.

**Decision:** keep that standards-compliant behavior. The external fixture
must place the master and overrides in one resource and adjust its expected
hrefs accordingly. Until that external correction exists, the recurrence part
of `19d.26` is blocked by the test fixture, not by a demonstrated server bug.
No push or PR to the separate caldavtest repository is assumed by this plan.

### 3.2 Expansion output

RFC 4791 section 9.6.5 requires expanded components to omit recurrence
properties and `VTIMEZONE` references and to convert zone-referenced local
times to UTC. It requires `RECURRENCE-ID` on non-initial instances. The
conformance oracle additionally expects no initial `RECURRENCE-ID`, no `TZID`
anywhere in the expanded response, and UTC DATE-TIME output for its floating
variants using the collection zone.

Current tests intentionally preserve floating values, emit an initial
`RECURRENCE-ID`, and retain a zone needed by a pass-through component. WP10
must update those tests and the architecture document if the strict output
contract above is approved. `limit-recurrence-set` is different: it preserves
the master and selected overrides in their original forms.

### 3.3 Normative references

- [RFC 5545 section 3.6.5](https://www.rfc-editor.org/rfc/rfc5545#section-3.6.5):
  observances, onset rules, and `TZOFFSETFROM`.
- [RFC 5545 section 3.8.3.5](https://www.rfc-editor.org/rfc/rfc5545#section-3.8.3.5):
  `TZURL` as a retrieval hook for an updated definition.
- [RFC 5545 section 3.8.4.4](https://www.rfc-editor.org/rfc/rfc5545#section-3.8.4.4):
  `RANGE=THISANDFUTURE` identity, shift, and duration semantics.
- [RFC 4791 section 4.1](https://www.rfc-editor.org/rfc/rfc4791#section-4.1):
  calendar object resource and recurrence-set placement.
- [RFC 4791 section 9.6.5](https://www.rfc-editor.org/rfc/rfc4791#section-9.6.5)
  and [section 9.6.6](https://www.rfc-editor.org/rfc/rfc4791#section-9.6.6):
  expansion and limiting.
- [RFC 4791 section 9.9](https://www.rfc-editor.org/rfc/rfc4791#section-9.9):
  component- and property-specific time-range predicates.

## 4. Options considered

| Option | Assessment | Decision |
|---|---|---|
| Keep resolving embedded zones by IANA/Windows name | Small, but custom rules and historical/territory differences are silently ignored | Reject for WP10 |
| Compile every zone to TZif and call `time.LoadLocationFromTZData` | Reuses `*time.Location`, but open-ended rules need a POSIX footer or huge finite transition tables; coverage errors and resource caps become awkward | Reject as the primary design |
| Add a full VTIMEZONE/TZif Go dependency | Could reduce parser work, but adds supply-chain and maintenance risk and still needs deterministic caps and integration with wall-time identity | Do not add unless a later review demonstrates a concrete saving |
| **Internal zone interface plus lazy observance transitions** | Reuses existing parsing/recurrence code, supports custom rules and explicit coverage failures, and avoids host dependence | **Choose** |
| Fetch `TZURL` on demand | Introduces SSRF, network dependence, privacy, caching, and supply-chain problems; results would no longer be determined by the stored object | Reject; preserve but do not dereference |
| Support master/override split across resources | Contradicts RFC 4791 and the existing UID uniqueness check; affects storage, sharing, scheduling, and indexing | Reject; correct the external fixture |
| Weaken strict expansion to preserve WP9 output | Avoids test changes but cannot satisfy the required conformance output contract | Reject if strict matrix conformance is the goal |

## 5. Embedded-zone architecture

### 5.1 Resolution order

For an explicit TZID:

1. If the object or selected fallback contains that `VTIMEZONE`, evaluate its
   embedded observances. A supported embedded definition wins even when its
   TZID is also an IANA or Windows name.
2. If there is no embedded definition, retain the existing bare-name order:
   direct IANA name from the vendored ZIP, explicit IANA hint, generated
   Windows default alias, then typed unknown zone.
3. Never fall back to an IANA/Windows approximation merely because an embedded
   definition is unsupported, outside its covered interval, or over a work
   cap. That would hide the payload's actual rules. Return an incomplete
   result instead.

The existing exact fixed-offset behavior remains a compatibility special case:
one observance with identical known `TZOFFSETFROM` and `TZOFFSETTO` applies
that offset at all supported instants. `-000000` remains unknown, not UTC.

### 5.2 Observance parsing and onset generation

Parse each `STANDARD`/`DAYLIGHT` into an immutable definition containing:

- floating local `DTSTART`;
- known second-resolution `TZOFFSETFROM` and `TZOFFSETTO`;
- optional `TZNAME` and STANDARD/DAYLIGHT kind;
- at most one RRULE and any number of local DATE-TIME RDATE values.

For every onset, calculate its UTC transition instant as:

```text
onset UTC = local onset fields - TZOFFSETFROM
```

Do not use `TZOFFSETTO` for this calculation and do not recursively resolve the
observance through itself. RRULE evaluation remains in naive local fields.
Observance `UNTIL` is UTC and inclusive; compare it with the calculated onset
instant. RDATE values are local onsets relative to `TZOFFSETFROM`; PERIOD values
are not valid observance onsets.

Include DTSTART in the onset set, union RRULE and RDATE onsets, sort them, and
deduplicate identical onsets. Conflicting definitions for the same onset are
invalid rather than silently ordered by input position. The offset in effect
at an instant comes from the latest onset at or before that instant.

Structural violations are invalid calendar data. Valid but unsupported rule
forms and resource-limit exhaustion are incomplete evaluations, not permission
to substitute another zone.

### 5.3 Lazy transition cache and wall-time resolution

Replace `*time.Location` in the evaluator's internal resolution path with a
small zone interface providing offset lookup, candidate offsets, and local
wall-time formatting. Adapters preserve the existing fixed and vendored-IANA
behavior. Embedded zones keep per-observance onset iterators and sorted
caches.

A lookup extends an open-ended rule only far enough to answer the requested
instant, then binary-searches the cached onsets. Finite rules are marked
exhausted. Cache extension is prefix-deterministic; request order must not
change an authoritative answer. Once a budget is exhausted, the affected
zone/evaluator remains incomplete rather than producing order-dependent
answers.

Use explicit per-zone and per-evaluator limits for observance count, generated
onsets, and iterator work. Start with limits aligned to
`MaxRecurrenceInstances`, then benchmark and document the final values. There
is no global unbounded TZID cache. Query/collection definitions may be parsed
once per report and shared read-only; mutable transition caches are either per
evaluator or protected request-scoped caches.

Wall resolution tests every distinct candidate offset:

- an exact candidate maps back to the requested local fields; choose the
  earliest instant in a fold;
- with `GapReject`, no exact candidate means the local time does not exist;
- with `GapUsePreTransitionOffset`, choose the same nearest post-gap mapping
  as the existing policy, which corresponds to applying the offset from before
  the transition.

Carry zone context in resolved values so start/end wall fields and expansion
formatting do not depend on the `time.Time` value happening to contain a
`*time.Location`.

### 5.4 Coverage and failure semantics

A multi-observance zone does not define an offset before its first onset.
Return a fixed, typed `zone-coverage` incomplete status rather than inventing
an offset. Add that fixed label to metrics; never export raw TZIDs or error
strings as labels.

The established consumer behavior remains:

- unknown, unsupported, coverage-incomplete, limit-exceeded, and ordinary
  evaluation failures fail open for filtering;
- uncertain occurrence bounds are `NULL` and remain SQL candidates;
- incomplete expansion returns original object bytes;
- incomplete limiting retains affected data;
- potentially busy incomplete availability marks the request window busy;
- malformed stored payloads and malformed query timezones keep their existing
  validation preconditions.

### 5.5 `TZURL`

Preserve `TZURL` as data but do not dereference it during PUT, REPORT,
indexing, expansion, free/busy, or scheduling. Evaluate the embedded definition
that accompanies it. Add a test with an unreachable or loopback-sensitive URL
proving that evaluation performs no network request and does not let the URL
override the embedded rules.

Automatic retrieval would make results depend on a remote server and create an
SSRF surface. Updating a definition remains an explicit client/user operation.
This is a documented deviation from a client that expects automatic `TZURL`
refresh, not a claim of `TZURL` retrieval support.

### 5.6 Windows and territory-specific Exchange behavior

Embedded Exchange observances take precedence over aliases, so their actual
historical and territory-specific rules can be evaluated without guessing a
region. Tests must include an Exchange-style zone whose embedded rules differ
from the CLDR default mapping.

A bare Windows TZID contains no reliable territory or historical rule set.
Keep the generated CLDR `territory="001"` default mapping as the documented
approximation. Do not add hardcoded country mappings. A deployment that needs
territory-specific bare-alias behavior must supply an explicit IANA hint or a
separately designed calendar/user setting. Real Outlook/Exchange payload
capture remains a WP8 client-testing activity.

## 6. Deferred time-range and recurrence architecture

WP10.1 implemented the non-recurrence part of §6.1 as `Evaluator.MatchComponent`,
`Evaluator.MatchAlarm`, and `Evaluator.MatchProperty` in
`internal/icaltime/match.go`; WP10.2 implemented §6.2-§6.4 as recorded below.

### 6.1 Typed component and property predicates

Add shared evaluation APIs that return a typed result rather than a bare bool:

- `MatchComponent(component, window)` implements the RFC 4791 section 9.9 table
  for VEVENT, VTODO, VJOURNAL, VFREEBUSY, and VALARM;
- `MatchProperty(component, name, window)` handles raw properties and effective
  DTEND/DUE values, including recurrence instances;
- occurrence generation accepts the relevant predicate so inclusive VTODO and
  VFREEBUSY boundaries are not removed by generic `Window.overlaps` pruning.

DAV remains responsible for XML filter-tree logic, fail-open policy, and
metrics. Indexing, expansion, availability, and scheduling reuse the same
underlying occurrence and duration primitives rather than creating another
timezone path.

Implement the VTODO table exactly, including its unusual inclusive boundaries,
DUE-only behavior, CREATED/COMPLETED combinations, and always-true row when no
temporal properties exist. VFREEBUSY gives DTSTART+DTEND priority over FREEBUSY
periods. VJOURNAL without DTSTART is authoritatively false. VALARM evaluates
absolute triggers, START/END-relative triggers, and initial plus REPEAT
triggers with a bounded work count.

### 6.2 Recurrence expansion and property matching

**Implemented in WP10.2.** The design below is current behavior:

Evaluate the master and overrides in one object as one recurrence set. Apply
EXDATE, moved/cancelled overrides, exact versus nominal duration inheritance,
and wall-form recurrence identity before matching. Property filters for
DTSTART, DTEND, and DUE must evaluate effective values for every occurrence,
not just the master's literal property.

RDATE PERIOD remains outside the current supported recurrence subset unless a
separate package adds it. It must remain typed unsupported and fail open; WP10
does not claim all RFC 5545 recurrence forms merely because the matrix passes.

### 6.3 Strict expansion

**Implemented in WP10.2.** The output rules below are current behavior and
changed WP9 output and its tests; the change is client-visible and was
reviewed as such in the WP10.2 pull request:

- emit only instances matching the same component-aware predicate as filtering;
- remove RRULE, RDATE, EXRULE, and EXDATE from expanded instances;
- convert UTC, zoned, and floating DATE-TIME values to UTC, using the selected
  fallback for floating values; preserve DATE values as DATE;
- omit `TZID` parameters and `VTIMEZONE` components from expanded output;
- omit the new `RECURRENCE-ID` on the initial master instance and include the
  original identity on every subsequent or overridden instance;
- return original bytes if any required evaluation is incomplete.

The WP9 tests that required the opposite output were updated in WP10.2, and
the correction is recorded as client-visible in the WP10.2 pull request.

### 6.4 Limiting and `THISANDFUTURE`

**Implemented in WP10.2.** The rules below are current behavior:

Limiting retains the master and every override whose current or original
scheduled time affects the window. For `RANGE=THISANDFUTURE`:

- determine subsequent instances by recurrence identity, not moved start time;
- apply the range override's start shift and duration to affected master
  instances;
- do not alter earlier instances or later separate override components;
- include the range override when any affected original or shifted instance
  impacts the requested window;
- preserve the original component and RANGE parameter in limited output.

DST, fold/gap, cancelled override, separate later override, open-window, and
work-cap tests were added in WP10.2 (`internal/icaltime/range_test.go`,
`internal/icaltime/match_recurrence_test.go`,
`internal/dav/time_range_recurrence_matrix_test.go`). Unsupported complex
range forms remain incomplete and retained rather than silently misexpanded.

## 7. Index and client consequences

WP10.5 changed `CurrentIndexVersion` from **2 to 3** when persisted occurrence
bounds changed. The matrix packages kept the index version at **3**: WP10.1
changed only predicate semantics, and WP10.2 gives range-overridden objects
`NULL` bounds, which is safe without a bump because range overrides were
rejected at PUT validation before WP10.2, so no existing row carries computed
bounds for them. Embedded rules can change bounds even for an IANA-named
zone; deferred VTODO/property semantics can also change which objects need
authoritative bounds. Version-mismatch rows must remain candidates and the
existing backfill must reindex older rows. Add MariaDB integration evidence; a
unit-only run is not enough.

Selected-slice client-visible consequences are:

- embedded custom rules can produce different instants from the old IANA or
  Windows approximation;
- bare Windows aliases and missing query/collection zones retain their current
  documented approximations;
- `TZURL` is not fetched, and real-client behavior remains unverified until
  WP8 testing is performed.

The matrix packages (WP10.1/WP10.2, now implemented) added these separate
client-visible consequences:

- exact-boundary filter result sets changed to the RFC predicates;
- strict expansion output changed to UTC DATE-TIME values, removes zone
  references, and omits the initial recurrence ID;
- floating DATE-TIME values no longer retain their floating form in expanded
  output, and nonrecurring components outside the expand window are dropped.

## 8. Work packages and estimate

Estimates are focused engineering days for one engineer, including tests and
review fixes but excluding waiting for other people. They are deliberately
ranged because 34 profiles have not yet executed.

| Package | Scope and done condition | Estimate |
|---|---|---:|
| **10.0 External fixture prerequisite** | Correct caldavtest recurrence resources and expected hrefs; confirm the revised matrix reaches all profiles. No push or PR to caldavtest is assumed; the correction must be supplied separately | External dependency |
| **10.1 Component/property matrix** | Implement VTODO, VJOURNAL, VFREEBUSY, VALARM, raw/effective property predicates and focused tests; full matrix checkpoint recorded | 4-7 days | **Done** (focused server tests mirror every non-recurrence profile; the external checkpoint is run separately) |
| **10.2 Recurrence matrix** | After 10.0, finish same-resource override filtering, strict expansion, limiting, effective recurrence properties, and THISANDFUTURE | 4-7 days | **Done** (implemented and tested against the corrected single-resource model; the external checkpoint follows the fixture correction) |
| **10.3 Zone API and observance parser** | Introduce the zone interface, parse/validate observances, implement onset generation and fixed/IANA adapters with tests | 3-5 days |
| **10.4 Transition engine** | Add lazy historical/open-ended lookup, folds/gaps, coverage status, deterministic caches, and adversarial caps | 5-8 days |
| **10.5 Consumer/index integration** | Connect query, index, existing expansion, free/busy, scheduling and sharing; bump index to 3; prove backfill and host independence; strict output remains in 10.2 | 3-5 days |
| **10.6 TZURL/Exchange hardening** | Add no-network TZURL tests, territory-divergent Exchange fixtures, metrics and documentation | 2-3 days |
| **10.7 Final conformance and release evidence** | Run the complete matrix repeatedly, enable `19d.26` only on explicit PASS, run MariaDB/race/static suites, update all evidence | 3-5 days |
| **Original full-scope total** | 10.1-10.7; 10.0 is an external prerequisite | **24-40 engineering days** |

The selected roadmap scope is **10.3-10.6 plus targeted verification**,
approximately **15-25 days**, after the WP8 real-client gate. The original full
scope and the matrix-only alternative (10.1, 10.2, and targeted verification,
after 10.0; approximately **10-18 days**) are retained only under
**after that maybe**.
Adding cross-resource recurrence support is not included and would require a
new design and estimate.

## 9. Verification required for completion

### 9.1 Selected zones-only slice

Targeted verification for WP10.3-WP10.6 includes:

- Turn every recommendation test in
  [zone_recommendations_test.go](../internal/icaltime/zone_recommendations_test.go)
  into passing behavior; its current failures are design evidence, not
  conformance evidence.
- Cover historical RRULE/RDATE changes, open-ended futures beyond 2038,
  pre-first coverage, folds, gaps, second-resolution offsets,
  duplicate/conflicting onsets, malformed rules, and cap exhaustion.
- Prove embedded precedence with a custom TZID, an `America/New_York` definition
  that deliberately disagrees with vendored IANA data, and a Windows/Exchange
  definition that disagrees with the CLDR default alias.
- Exercise query/filter, occurrence index and backfill, expansion, limiting,
  collection/direct free/busy, scheduling, notifications, and per-user sharing
  projection independently of the deferred component/property matrix.
- Bump the occurrence index to version 3 when persisted bounds change and prove
  MariaDB backfill, version-mismatch candidacy, and concurrent-writer behavior.
- Run offline/static builds, `ZONEINFO=/nonexistent`, generated-data freshness,
  race tests, full non-database tests, and GitHub MariaDB integration jobs.
- Run and record the existing automated timezone profiles. Do not remove the
  `19d.26` exclusion or claim full-matrix conformance as part of this slice.
- Keep the WP8 real-client gate separate and first. Keep every real-client row
  **Not run** unless separately executed with exact client/OS versions and
  evidence.

### 9.2 Remaining full-matrix scope

WP10.1 and WP10.2 are implemented with focused server tests for every matrix
profile and separate review of strict expansion's client-visible output
changes. The remaining WP10.0/WP10.7 completion additionally requires:

- The external recurrence-fixture correction (WP10.0, handled separately)
  before the external recurrence-matrix checkpoint.
- A full `19d.26` checkpoint, with exact
  passed/skipped/failed/not-reached counts. Remove the CI exclusion and require
  an explicit PASS only when the complete required profile passes.
- The final MariaDB/race/static/conformance release evidence (WP10.7).

## 10. Server comparison and recommendations

### 10.1 Parsing levels

The comparison uses these levels:

- **L0:** structural parse/preserve/generate only.
- **L1:** TZID or alias resolution through external IANA/system data; embedded
  observances are not authoritative.
- **L2:** embedded fixed-offset or single-observance evaluation.
- **L3:** actual STANDARD/DAYLIGHT transition evaluation using DTSTART, RDATE,
  and RRULE.
- **L4:** robust arbitrary zones with embedded precedence, object isolation,
  historical/open-ended coverage, explicit unsupported/coverage behavior, and
  bounded fold/gap handling.

| Server | Level found | Evidence and important limits |
|---|---|---|
| Radicale | **L3+, closest to L4** | Current `vobject` evaluates real observances; embedded definitions beat IANA names and are object-scoped. Its engine is restricted to yearly rules with at most one onset per year, guesses an offset before the first onset, and uses input order for equal onsets. The dependency range is version-sensitive: `vobject>=0.9.11,!=0.9.14`. |
| Rustical | **L1** | `caldata 0.20.0` parses observance structure but converts it to `Option<chrono_tz::Tz>` using X-LIC-LOCATION, an IANA TZID, or proprietary mappings. Unknown custom zones become `InvalidTZID`; some property filtering still has `TODO: Respect timezones`. |
| Xandikos | **L3 for otherwise-unknown custom TZIDs; L1 for known names and query/collection fallback** | Uses `dateutil.tz.tzical` for custom zones, but known IANA/Windows names bypass embedded rules. Its global cache keeps the first custom definition process-wide. Query/collection handling extracts TZID and calls `ZoneInfo(tzid)`; recurrence indexing falls back to full-file evaluation for unresolvable custom TZIDs. |
| DAViCal | **L1, provisional** | Available evidence indicates TZID-to-Olson mapping rather than embedded transition evaluation. Official GitLab source could not be accessed during this review, so this row is not source-verified to the same standard as the others. |
| Baikal | **L1** | Through sabre-vobject it uses PHP/IANA identifiers, Windows/Exchange/Lotus maps, X-LIC-LOCATION, and Microsoft hints. It does not evaluate observance offsets, RRULE, or RDATE. Fixed offsets work when encoded in the TZID itself, such as `GMT+0100`; failure can use PHP's default timezone. |
| White Gopher current | **L2 + L1 fallback** | Exact fixed embedded definitions win. Otherwise resolution tries IANA, X-LIC-LOCATION, then Windows aliases. A non-fixed embedded IANA-named zone uses the named-location approximation; an unknown custom DST zone remains unknown. |

Local probes against current Radicale/vobject and Xandikos/icalendar showed why
these distinctions matter:

- Radicale honored an embedded `America/New_York` definition with a +09:00
  offset; Xandikos/icalendar returned -04:00 from `ZoneInfo`.
- Two objects sharing a custom TZID but carrying different offsets remained
  independent in Radicale/vobject. Xandikos reused the first +09:00 definition
  for the second object's +03:00 definition.
- Open-ended custom DST rules worked in 2040 in both engines; Xandikos must not
  be described as capping them at 2038.
- Both engines invented offsets before the first onset in the probes. Radicale
  also rejected a monthly observance rule with `UnsupportedError`; that result
  must not be generalized to every allowed deployed vobject version.

### 10.2 Recommendations for White Gopher

1. **Embedded definitions are authoritative**, including when their TZID is an
   IANA or Windows name.
2. **Never silently substitute a named zone after failed embedded evaluation.**
   Unsupported rules, inadequate coverage, conflicting onsets, and exhausted
   caps need explicit invalid or incomplete results.
3. **Definitions and mutable caches are object/evaluator-scoped.** Equal TZID
   strings in different objects must not share transitional state.
4. **Reuse naive-local recurrence and existing wall-time policies.** Calculate
   `onset UTC = local onset fields - TZOFFSETFROM`, choose the earliest instant
   in a fold, and retain the pre-transition-offset gap policy.
5. **Label valid unsupported forms honestly.** A restricted increment must
   return an explicit incomplete result, not invalid-value, unknown-zone, or a
   named-location approximation, and must document its supported subset.
6. **Preserve TZURL but never dereference it.** Evaluation remains offline and
   deterministic across PUT, REPORT, indexing, expansion, free/busy, and
   scheduling.
7. **Keep zone work and index versioning independent of the RFC 4791 matrix.**
   Change persisted bounds with index version 3 and backfill, and test each
   consumer without requiring the full component/property/recurrence matrix.

There is one focused test per recommendation in
[zone_recommendations_test.go](../internal/icaltime/zone_recommendations_test.go).
The tests describe the selected future behavior; they are not evidence that the
current implementation already satisfies it.

### 10.3 Scope decision

The scope selected at that gate was **less than full phase 3, and not more**.
After the WP8 real-client gate, do **WP10.3-WP10.6 plus targeted verification**;
WP10.0, WP10.1, WP10.2, and WP10.7 were **after that maybe** at that point
(WP10.1 and WP10.2 were approved and implemented later, see section 11). This
kept embedded-zone
correctness independent of the blocked recurrence fixtures and the much broader
component/property matrix.

The selection did not add cross-resource recurrence support, TZURL retrieval,
a runtime timezone service, or a new timezone dependency. Strict expansion and
full-matrix conformance were deferred at that gate rather than being smuggled
into the zones-only slice.

## 11. Decision record

At the original design gate, the user explicitly selected **Hold WP10**. After
the server comparison and scope discussion, the user selected the narrower
**WP10.3-WP10.6 plus targeted verification** stream for the roadmap and marked
the other WP10 packages **after that maybe**. This supersedes the earlier
no-scope decision for roadmap planning.

WP10.3-WP10.6 were implemented and merged, completing the zones-only slice.
The user then approved **WP10.1** out of the deferred set: the RFC 4791 §9.9
component/property predicates are implemented as typed `icaltime` APIs
(`MatchComponent`, `MatchAlarm`, `MatchProperty`) with the DAV layer keeping
filter-tree logic, fail-open policy, and metrics. Inclusive VTODO/VFREEBUSY
boundaries are preserved through occurrence generation and the SQL candidate
prefilter; the occurrence-index version stays 3. Recurrence profiles,
strict expansion, limiting, and `THISANDFUTURE` remain **WP10.2** scope after
the external fixture correction, and WP10.7 remains the final conformance
gate. The WP8 real-client gate remains first.

The user then approved **WP10.2** without waiting for the external fixture
correction, accepting the corrected single-resource recurrence model (RFC 4791
§4.1) as the test target while the caldavtest fix is finished independently.
WP10.2 implemented same-resource override filtering, per-instance effective
property matching, strict expansion (RFC 4791 §9.6.5), limiting
(§9.6.6), and `RANGE=THISANDFUTURE` (RFC 5545 §3.8.4.4) with the DST, fold/gap,
cancelled-override, separate-later-override, open-window, and work-cap tests
required by §6.4. Strict expansion's output changes are client-visible: UTC
DATE-TIME values without zone references, no recurrence properties, no
RECURRENCE-ID on the initial instance, floating values converted through the
selected fallback, and nonrecurring components outside the expand window
dropped; the WP9 tests requiring the opposite output were updated. Multiple,
cancelled, or DTSTART-less range overrides remain typed unsupported and fail
open, retained rather than silently misexpanded. Range-overridden objects
receive `NULL` occurrence bounds and the index version stays 3 because range
overrides were rejected at PUT validation before WP10.2. WP10.0 (the external
fixture correction) is handled separately, and WP10.7 remains the final
conformance gate. The WP8 real-client gate remains first.

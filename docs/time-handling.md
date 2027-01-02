# Time handling architecture

**Current status:** the shared evaluator described here is implemented in
filtering, occurrence indexing, expansion, recurrence/period limiting,
free/busy, and scheduling. **WP10.3 (zone API and observance parser), WP10.4
(lazy transition engine), WP10.5 (consumer/index integration), WP10.6
(TZURL/Exchange hardening), WP10.1 (component/property matrix), and WP10.2
(recurrence matrix, strict expansion, limiting, and `THISANDFUTURE`) are
implemented**: embedded `VTIMEZONE` observances
are parsed and evaluated through an internal `Zone` interface with a lazy,
prefix-deterministic onset cache, embedded definitions take precedence over
IANA/Windows names, `TZURL` is preserved but never dereferenced, the RFC 4791
§9.9 component/property/recurrence predicates are authoritative, and the
occurrence index version is 3 with MariaDB backfill evidence. Real-client
verification remains open. WP10.0 (the external caldavtest fixture correction,
handled separately) and WP10.7 (final full-matrix conformance) remain open.

This document describes current behavior and the reasons for the design. It is
not an implementation roadmap. The selected zones-only slice, deferred matrix
proposal, compatibility matrix, work packages, and estimate are retained in
[time-handling-phase3.md](time-handling-phase3.md).

## 1. Decision and alternatives

White Gopher uses one bounded `internal/icaltime` evaluator for calendar time
semantics. It supports:

- UTC, floating, DATE, and TZID-referenced values;
- query-over-collection-over-UTC fallback for floating and DATE values;
- embedded `VTIMEZONE` observance evaluation through the `Zone` interface
  (WP10.3), with precedence over IANA/Windows names;
- exact fixed-offset embedded `VTIMEZONE` definitions;
- IANA names loaded only from a vendored ZIP;
- common Windows/Exchange names through generated CLDR default mappings;
- naive-wall-time recurrence, overrides, exact and nominal durations, and
  explicit incomplete results instead of silent approximation.

| Alternative | Reason for the decision |
|---|---|
| Leave filtering UTC-only | Supplied query and collection zones would be ignored, producing wrong filtered views and free/busy results. |
| Floating time + IANA only | Useful, but insufficient for fixed-offset conformance fixtures and common Windows/Exchange identifiers. |
| Floating + IANA + fixed-offset zones + Windows aliases | Covered the common cases before WP10.3; superseded by embedded observance evaluation. |
| **Floating + IANA + embedded VTIMEZONE observances + Windows aliases** | Embedded definitions are authoritative, custom rules and historical changes are evaluated, and deterministic data keeps a static pure-Go build. **This is the current design (WP10.3).** |
| Fork or replace `go-ical` and `rrule-go` | Mixes parser migration with timezone semantics and adds maintenance without removing the need for a wall-time adapter. |
| Add a Windows-mapping module | Adds dependency and data-version risk while retaining CLDR notice and semantic-testing obligations. The generated internal table is smaller and auditable. |

The design deliberately prefers an explicit unknown or incomplete result over a
plausible but wrong instant. Filtering can consequently return extra objects;
that is preferred over silently losing an event.

[go-ical issue #10](https://github.com/emersion/go-ical/issues/10) remains
relevant to full embedded-zone support, but the current evaluator bypasses
those helpers rather than forking the parser.

## 2. Semantic contract

### 2.1 Value forms and fallback precedence

| Value form | Current resolution |
|---|---|
| UTC `DATE-TIME` ending in `Z` | Always UTC; query and collection zones do not affect it. |
| Explicit `TZID` | Resolve that TZID as below; query and collection fallback zones do not override it. |
| Floating `DATE-TIME` | Query `timezone`, else collection `calendar-timezone`, else UTC. |
| `DATE` / all-day value | The same fallback precedence, while retaining calendar-date and exclusive-end semantics. |

RFC 4791 §9.8 lets a query zone replace the collection zone for floating and
DATE values. It does not authorize reinterpreting explicit UTC or TZID values.

### 2.2 Explicit TZID resolution

The current order in `internal/icaltime` is:

1. **Embedded `VTIMEZONE` definition.** When the object or selected fallback
   contains a `VTIMEZONE` for the TZID with evaluable observances, its
   `STANDARD`/`DAYLIGHT` onsets are evaluated through the internal `Zone`
   interface. This wins over an IANA or Windows name even when the embedded
   rules differ. The compatibility special case remains: one observance with
   identical known `TZOFFSETFROM` and `TZOFFSETTO`, no RRULE/RDATE, applies
   that fixed offset at all supported instants. `-000000` means unknown, not
   UTC, and does not make a zone evaluable.
2. **Direct IANA name.** Load only from the vendored ZIP, never from host
   zoneinfo. Used only when no evaluable embedded definition exists.
3. **Embedded IANA hint.** A valid `X-LIC-LOCATION` can select an IANA location
   when the TZID itself is not a direct IANA match.
4. **Windows alias.** Use the generated CLDR `territory="001"` default mapping,
   then load its IANA target from the vendored ZIP.
5. **Unknown.** Return a typed unknown-zone result; never substitute UTC.

An embedded definition that is unsupported, outside its covered interval
(`zone-coverage`), over a work cap (`limit-exceeded`), or structurally invalid
(`invalid-value`) returns that typed result. The resolver **never** falls back
to an IANA/Windows approximation after failed embedded evaluation.

### 2.3 Support and failure behavior

| Input or result | Current behavior |
|---|---|
| Supported floating/date fallback | Resolve exactly for the supplied supported zone. |
| Fixed-offset embedded zone | Exact within the definition above. |
| Embedded STANDARD/DAYLIGHT observances | Evaluated through the `Zone` interface: DTSTART, RRULE (supported subset), and local RDATE onsets; `onset UTC = local onset - TZOFFSETFROM`. Historical rules, open-ended futures, folds, gaps, and second-resolution offsets are supported. |
| IANA name | Exact relative to the pinned vendored data. |
| Windows alias | CLDR default region plus vendored rules; approximate for other territories and some history. |
| Embedded zone before first onset | Typed `zone-coverage` incomplete result; no offset is invented. |
| Embedded zone with unsupported RRULE parts | Typed `unsupported` incomplete result (BYSECOND, BYMINUTE, BYHOUR, BYYEARDAY, BYWEEKNO, BYSETPOS). |
| Embedded zone over work cap | Typed `limit-exceeded` incomplete result. |
| Unknown, unsupported, cap-limited, or ordinary evaluation failure | Filtering fails open where the current evaluator reports these states; uncertain index bounds remain `NULL`. |
| Invalid stored payload or query timezone | Use the existing validation preconditions rather than silently reinterpreting the data. |

Consumer behavior for incomplete evaluation is deliberate:

- occurrence bounds are conservative and mismatched-version rows remain SQL
  candidates;
- incomplete expansion returns the original object bytes;
- incomplete recurrence/period limiting retains affected data;
- potentially busy incomplete availability marks the requested window busy;
- transparent, cancelled, and declined objects do not create that conservative
  busy period.

These are compatibility behaviors, not claims of full RFC conformance.

### 2.4 Lazy transition engine (WP10.4)

Embedded zones generate onsets lazily through a k-way merge across
per-observance cursors. Each cursor merges its observance's three onset
sources (DTSTART, RRULE, local RDATE) into one sorted stream; RRULE onsets are
pulled from the iterator one buffered head at a time, with the observance's
UTC-inclusive UNTIL and COUNT enforced against the calculated onset instant.

- **Lazy extension.** A lookup extends the cached onset prefix only far enough
  to answer the requested instant, then binary-searches the cache. An
  open-ended rule is never materialized in full; a lookup near DTSTART pays
  only for the prefix it needs.
- **Prefix-deterministic cache.** The cache is an append-only sorted prefix of
  the merged onset stream. Request order never changes an authoritative
  answer: looking up a later instant first and then an earlier one returns the
  same earlier answer as the reverse order.
- **Sticky exhaustion.** Once a zone exceeds its onset budget, hits the shared
  iterator-work budget, or finds conflicting onsets, it keeps a sticky error
  and remains incomplete for all subsequent lookups rather than producing
  order-dependent answers.
- **Finite rules exhaust.** When every cursor is consumed, the zone is marked
  exhausted and further lookups perform no work.
- **Bounded work.** Per-zone caps cover observance count and cached onsets
  (`MaxZoneOnsets`, aligned to `MaxRecurrenceInstances`); a per-evaluator
  counter caps total RRULE iterator steps across all embedded zones
  (`MaxZoneWorkPerEvaluator`, aligned to `MaxRecurrenceWorkPerObject`). Zones
  whose onsets come only from DTSTART/RDATE perform no iterator work and are
  unaffected by the iterator budget. Both caps align to the recurrence caps
  as a starting point — they bound what one object can pin in memory and CPU,
  and no real-world VTIMEZONE approaches them (daily transitions would need
  ~27 years of distinct onsets to reach `MaxZoneOnsets`); tuning against
  real-world calendar data remains open.
- **Coverage-aware wall resolution.** Wall-time resolution skips candidate
  offsets that map outside the zone's covered interval instead of aborting;
  when every candidate falls outside coverage the result is `zone-coverage`.
  Fold and gap policies are unchanged: the earliest instant wins a fold, and
  `GapUsePreTransitionOffset` applies the offset from before the transition.
- **Exhaustive candidate windows.** `CandidateOffsets` implementations
  collect offsets across a ±72h window around the wall time's naive UTC
  approximation. This is exhaustive, not a heuristic: embedded offsets are
  bounded to ±23:59:59 by RFC 5545 (enforced by `parseUTCOffset`), so every
  candidate instant lies within 24h of the naive approximation and its
  governing offset is collected; the IANA adapter samples at six-hour steps,
  which cannot miss a regime in the vendored data (shortest regime ~95.7h,
  largest absolute offset 15h56m08s — see §5.2). Callers still verify each
  candidate by mapping back to local fields.

### 2.5 Consumer integration (WP10.5)

All consumers reach embedded-zone evaluation through the shared evaluator's
public API, so the WP10.3/WP10.4 engine applies uniformly. WP10.5 verified
each consumer with embedded-zone tests and fixed two `zone-coverage` gaps in
the DAV filter:

- **Query/filter** (`internal/dav/calfilter.go`): `zone-coverage` now fails
  open at the property level (`timeEvaluationFailsOpen`) and is recorded under
  its own fixed metrics label (`filterStats.observe`) instead of being
  misrecorded as `error`. The component-level path already failed open for any
  incomplete result. Embedded definitions are confirmed to beat IANA names and
  to resolve custom zones at their embedded offsets.
- **Occurrence index** (`internal/index`): bounds are computed from embedded
  observances; a custom zone that was previously unknown now yields
  authoritative bounds, while zone-coverage and other incomplete evaluations
  keep conservative NULL bounds.
- **Expansion/limiting** (`internal/dav/caldata.go`): expansion converts
  embedded-zone local times to UTC across transitions; incomplete expansion
  (including zone-coverage) returns the original bytes; limiting evaluates
  overrides against embedded rules and preserves original component forms.
- **Free/busy** (`internal/sched/freebusy.go`): busy periods are computed from
  embedded rules across transitions; incomplete (including zone-coverage)
  potentially busy availability conservatively marks the request window busy.
- **Sharing** (`internal/sharing`): per-user projection strips only
  TRANSP/VALARM data and preserves the embedded VTIMEZONE and time fields, so
  projected objects evaluate to the same instants and bounds.

### 2.6 TZURL and Exchange hardening (WP10.6)

- **TZURL is preserved but never dereferenced.** A `TZURL` property on a
  `VTIMEZONE` is retained as data and ignored during PUT, REPORT, indexing,
  expansion, limiting, free/busy, and scheduling. Evaluation always uses the
  embedded observances that accompany the URL; the URL neither overrides them
  nor triggers a fetch. This is deliberate: automatic retrieval would make
  results depend on a remote server and create an SSRF surface, so updating a
  definition remains an explicit client/user operation. This is a documented
  deviation from clients that expect automatic `TZURL` refresh, not a claim of
  retrieval support. Loopback-sensitive tests (`internal/icaltime/zone_tzurl_test.go`,
  `internal/dav/timezone_tzurl_test.go`, `internal/sched/time_handling_test.go`)
  prove zero network requests across every operation.
- **Embedded Exchange observances beat Windows aliases.** An Exchange-style
  Windows TZID whose embedded rules diverge from the generated CLDR
  `territory="001"` default mapping is evaluated from its embedded rules,
  including territory-specific historical offsets. A bare Windows TZID with no
  embedded definition keeps the documented CLDR default approximation; no
  hardcoded country mappings are added. Tests:
  `TestExchangeEmbeddedZonePrecedesCLDRAlias`,
  `TestExchangeEmbeddedHistoricalRulesDiverseFromAlias`, and
  `TestExchangeDivergentZoneServerQuery`.

### 2.7 Component/property time-range matrix (WP10.1)

Component and property time-range filters implement the RFC 4791 section 9.9
tables exactly through typed predicates in `internal/icaltime/match.go`;
`internal/dav/calfilter.go` keeps the XML filter-tree logic, the fail-open
policy, and metrics.

- **`Evaluator.MatchComponent`** implements the VEVENT, VTODO, VJOURNAL, and
  VFREEBUSY rows. VEVENT rows reduce to the generic occurrence overlap.
  VTODO rows are selected by the presence of DTSTART, DURATION, DUE,
  COMPLETED, and CREATED and keep their unusual inclusive boundaries: a
  range starting exactly at an effective DUE (DTSTART+DURATION) matches,
  while a range starting exactly at an explicit DUE does not; DUE-only and
  COMPLETED-only rows are inclusive at the range end; CREATED-only matches
  any range ending after CREATED; a VTODO with no temporal properties
  matches every range. Property combinations the table does not define are
  invalid-value. VJOURNAL without DTSTART is authoritatively false, and
  VFREEBUSY gives DTSTART+DTEND priority with an inclusive DTEND boundary,
  ignoring FREEBUSY periods and DURATION; otherwise each FREEBUSY period is
  tested with strict boundaries irrespective of FBTYPE.
- **Inclusive boundaries survive occurrence generation.** VTODO rows are
  evaluated per recurrence instance through a builder that keeps instances
  by the row predicate and stops expansion only once an instance starts
  after the window end, so the generic window overlap cannot prune an
  instance that touches the window edge.
- **`Evaluator.MatchAlarm`** implements the VALARM condition
  `(start <= trigger-time) AND (end > trigger-time)` for absolute
  (VALUE=DATE-TIME) triggers and START/END-relative duration triggers
  against the parent component, with every REPEAT occurrence tested and the
  trigger count bounded by `MaxRecurrenceInstances` (exhaustion is
  limit-exceeded and fails open). Per RFC 5545 3.6.6, an alarm missing
  either REPEAT or DURATION does not repeat beyond the initial trigger.
- **`Evaluator.MatchProperty`** implements the property condition
  `(start <= date-time) AND (end > date-time)` for raw values and, when the
  literal property is absent, the effective DTEND of a VEVENT or DUE of a
  VTODO derived from DTSTART+DURATION. An absent property with no effective
  value is authoritatively false. For the recurrence-timing properties
  DTSTART, DTEND, and DUE on a component that belongs to a recurrence series,
  the effective value of every instance is tested (WP10.2, see section 2.8).
- **Fail-open policy is unchanged**: unknown-zone, unsupported,
  limit-exceeded, zone-coverage, and error results fail open; invalid-value
  and authoritative non-matches do not. The SQL candidate prefilter remains
  conservative (`last_occ >= start`, `first_occ <= end`, NULL bounds always
  candidates), so inclusive-boundary matches are never pruned before the
  precise predicate runs; the occurrence-index version stays 3 because
  persisted bounds are unchanged.

Focused tests mirror every non-recurrence matrix profile at the filter level
(`internal/dav/time_range_matrix_test.go`), the predicate level
(`internal/icaltime/match_test.go`), and the REPORT level including SQL
prefilter interaction (`internal/dav/time_range_matrix_report_test.go`).
The external `19d.26` checkpoint is run separately against caldavtest.

### 2.8 Recurrence matrix, strict expansion, and limiting (WP10.2)

Recurrence sets are evaluated as one object: the master and its same-UID
overrides in a single calendar object resource (RFC 4791 section 4.1).
Focused tests mirror every recurrence matrix profile at the filter,
predicate, expansion, and limiting levels
(`internal/dav/time_range_recurrence_matrix_test.go`,
`internal/icaltime/match_recurrence_test.go`,
`internal/icaltime/range_test.go`).

- **Per-instance property matching.** For DTSTART, DTEND, and DUE on a
  series member, `Evaluator.MatchProperty` tests the effective value of every
  recurrence instance rather than the master's literal property. Instance
  ends come from each instance's own source component, including master
  timing inheritance; a moved-away original slot defines no instance.
- **Typed instance and impact predicates.** `Evaluator.MatchInstances`
  returns the instance list satisfying the component row, including
  override-sourced instances. `Evaluator.MatchOriginalOccurrence` tests an
  override's pre-override scheduled span against the master's row, and
  `Evaluator.MatchRangeImpact` tests a `RANGE=THISANDFUTURE` override through
  every affected instance's original and shifted span.
- **`RANGE=THISANDFUTURE` (RFC 5545 3.8.4.4).** A single well-formed range
  override per series reschedules every later master-sourced identity by the
  exact instant difference between the override's DTSTART and its identity's
  original start; affected instances inherit the override's timing when it
  defines one. Recurrence identities stay original, earlier instances and
  separate later override components are not altered, and window stop uses
  shifted starts. Gap identities resolve with the pre-transition offset and
  fold identities with the earliest instant when the shift is computed.
  Multiple range overrides in one series, cancelled range overrides, range
  overrides without DTSTART, and RECURRENCE-ID/DTSTART form or zone
  mismatches remain typed unsupported or invalid-value and fail open.
- **Strict expansion and limiting** follow RFC 4791 sections 9.6.5 and 9.6.6
  as described in sections 7.1 and 7.2. Unsupported complex range forms stay
  incomplete and retained rather than silently misexpanded.
- **Index bounds.** Objects containing a range override receive `NULL`
  occurrence bounds because the shift can move affected instances outside
  every original span. The occurrence-index version stays 3: range overrides
  were rejected at PUT validation before WP10.2, so no existing row carries
  computed bounds for them.

## 3. Component architecture

```text
calendar-query REPORT
  ├─ query timezone, else collection calendar-timezone, else UTC
  └─ object after per-user sharing projection
                    │
                    ▼
            internal/icaltime.Evaluator
                    │
                    ├─ fixed / vendored-IANA / hint / Windows zone resolution
                    └─ naive-wall-time recurrence and duration evaluation
                    │
                    ├─ precise component/property filtering
                    ├─ expansion and recurrence/period limiting
                    └─ free/busy and scheduling

object writes and background reindexing
                    │
                    ▼
       same evaluator → versioned occurrence bounds → SQL prefilter
```

| Area | Current responsibility |
|---|---|
| `internal/icaltime` | Value forms, the `Zone` interface (offset lookup, candidate offsets, wall-time formatting, abbreviations), zone resolution (embedded observances, fixed, vendored-IANA, hint, Windows), wall-time mapping, recurrence, durations, periods, and typed results. It does not import DAV, store, index, or scheduling packages. |
| `internal/dav/report.go`, `calfilter.go` | Parse query context, construct evaluators after sharing projection and SQL prefiltering, and apply XML filter logic. |
| `internal/dav/caldata.go` | Apply expansion and recurrence/FREEBUSY limiting with the same evaluator. |
| `internal/index`, `internal/store` | Validate objects, compute conservative bounds, version metadata, prefilter candidates, and backfill older rows. |
| `internal/sched` | Use shared occurrence and duration semantics for availability, scheduling, declines, notifications, and outbox processing. |
| `internal/sharing/data.go` | Own shared calendar strip/merge projection without introducing a DAV/scheduling package cycle. |
| `internal/obs` | Export fixed-cardinality query evaluation metrics without raw calendar identifiers. |

A query accepts zero or one direct `C:timezone` child. Escaped XML and CDATA are
supported; duplicate elements, nested XML, and structurally invalid iCalendar
payloads fail with `403 <C:valid-calendar-data/>`. A valid query zone
short-circuits collection parsing. Structural parsing does not resolve the TZID,
so a well-formed but unsupported zone can remain valid input and later produce a
typed unknown result.

Loaded IANA locations and lookup failures are cached per evaluator. The generated
Windows map is read-only. There is no unbounded global cache keyed by untrusted
TZID strings.

## 4. Wall time, recurrence, and durations

### 4.1 Wall time is distinct from an instant

`WallTime` retains calendar fields, value form, and TZID. Recurrence fields are
evaluated before conversion to an instant; converting a daily 09:00 series to
UTC first would incorrectly turn it into a fixed-UTC-time series across DST.
`WallTime.Naive` uses UTC only as a zone-free field container.

`ResolveWall` verifies candidate instants against the original fields rather
than relying on `time.Date`'s transition choice:

- a repeated local time selects the **first** occurrence;
- an explicit local value in a gap uses the offset from **before** the gap;
- an RRULE-generated nonexistent local time is omitted with `GapReject` rather
  than normalized into a different wall time.

DATE spans resolve each midnight separately, preserving 23-, 24-, and 25-hour
calendar days and an exclusive end.

### 4.2 Current recurrence behavior

`rrule-go` iterates naive calendar fields; `go-ical.Component.RecurrenceSet` is
not used for zoned values. The shared evaluator:

1. Parses DTSTART and normalizes UNTIL according to its value form. Zoned series
   compare a UTC UNTIL as an instant; floating series compare wall time.
2. Resolves each generated wall time through the zone resolver.
3. Omits nonexistent RRULE instances **before applying COUNT**. Invalid values
   return an error rather than being silently discarded.
4. Adds RDATE values, applies EXDATE after COUNT, deduplicates, and sorts while
   retaining wall-form recurrence identity.
5. Applies same-object overrides by UID, component, and recurrence identity.
   Moved and cancelled overrides suppress their original instances; orphan
   overrides remain independent instances.
6. Applies a single `RANGE=THISANDFUTURE` override (WP10.2): later
   master-sourced identities shift by the exact instant difference between
   the override's DTSTART and its identity's original start and inherit the
   override's timing when it defines one. Identities, earlier instances, and
   separate later overrides are unchanged.
7. Stops at the recurrence work limit, currently 10,000. Date-list and override
   collection also have 10,000-entry limits. Partial results are not
   authoritative when the result is incomplete.

COUNT and UNTIL are enforced by the adapter rather than delegated to
`rrule-go`. EXDATE therefore does not change which instances COUNT generates,
while RDATE remains independent of COUNT.

Recurrence-ID validation checks value form and, when the master has RRULE or
RDATE, membership in its recurrence set. A master with neither property does
not constrain an attached override's recurrence ID; this preserves accepted
scheduling behavior while retaining checks for actual recurrence rules.

Explicit unsupported forms include RDATE PERIOD values, recurrence rules on
an override, and complex range forms: multiple `RANGE=THISANDFUTURE`
overrides in one series, a cancelled range override, or a range override
without DTSTART. A single well-formed range override is supported (WP10.2).
Unsupported forms return `StatusUnsupported`; they do not receive approximate
authoritative behavior.

### 4.3 Ends and durations

- DTEND/DUE supplies an **exact duration** reused by each recurrence instance.
- DURATION weeks and days are **nominal**: calendar fields are advanced first,
  then clock time is added exactly. A single fixed `time.Duration` would be
  wrong across DST.
- DATE values retain calendar-date semantics and exclusive ends.
- An override with its own end or duration uses it; otherwise the master timing
  is inherited according to the shared exact/nominal rules.

## 5. Timezone data and dependencies

### 5.1 Windows aliases

| Approach | Reason for the decision |
|---|---|
| Handwritten common-name map | Incomplete, difficult to audit, and unclear in provenance. |
| Parse CLDR XML at runtime | Adds runtime error paths and ships data that the current default-only resolver does not need. |
| **Offline generation from pinned CLDR XML** | Deterministic builds, a small read-only runtime map, reproducible updates, and CI drift detection. **Current choice.** |
| External mapping module | Does not remove notice or semantic-testing obligations and adds dependency/version risk. |

The current input is pinned CLDR release 49. Only default `territory="001"`
mappings are generated; this is intentionally not territory-specific Exchange
history. The complete source XML and provenance remain vendored for a possible
future territory-aware design.

Generation verifies the input checksum, rejects ambiguous defaults, validates
targets against the vendored IANA ZIP, and writes deterministic sorted Go.
Generated source and the ZIP are committed compile-time inputs. A clean build
does not run generation and works offline; missing generated inputs fail the
build rather than selecting an empty map or host data. `make check-generated`
detects drift.

### 5.2 IANA data

The server embeds a pinned 408,467-byte `zoneinfo.zip` and reads entries with
`archive/zip` plus `time.LoadLocationFromTZData`. It does not extract files or
fall back to host zoneinfo. Source metadata records the Go version, source
commit, and SHA-256.

A blank `time/tzdata` import is insufficient for this design: Go can prefer host
zoneinfo, making results and persisted bounds host-dependent. Intentional IANA
updates must review the archive, metadata, and alias targets together and
increment the occurrence-index version when bounds can change.

Measured extremes of the pinned archive (598 zones, 27,735 explicit
transitions), which the `CandidateOffsets` sampling bound in §2.4 relies on:
the largest absolute UTC offset is 15h56m08s (Asia/Manila LMT) and the
shortest offset regime is ~95.7h (Africa/Freetown, September 1939). IANA
updates must re-measure these extremes; if the shortest regime ever approaches
the six-hour sampling step or the largest offset approaches the ±72h window,
the `ianaZoneAdapter.CandidateOffsets` sampling must be revisited.

### 5.3 Package choices

| Package or approach | Current decision and reason |
|---|---|
| Standard-library ZIP loader | **Use.** Loads a specific TZif entry without host dependence. |
| `time/tzdata` blank import | **Do not rely on it.** Host data can take precedence. |
| `go-ical` | **Keep for parsing/encoding.** Its date-time and recurrence helpers do not implement this zone model. |
| `teambition/rrule-go` | **Keep as a naive-field iterator** behind the shared adapter. |
| Evaluated external Windows-mapping modules | **Do not add.** Their maintenance, data freshness, API, or global-state trade-offs did not justify a new dependency. |
| `golang.org/x/text` | Already present; it does not supply the required mapping or recurrence semantics. |

The current design adds no new module dependency.

### 5.4 Notices

CLDR is under Unicode License v3 (`Unicode-3.0`); the IANA database is public
domain, and Go's archive/tooling carries BSD-3-Clause terms. The corresponding
notices are in `docs/licenses/`, source metadata records provenance, and
generated headers retain the required notices. These notices must accompany distributed
data and associated documentation; public-domain IANA data does not eliminate
Go's notice obligations.

## 6. Occurrence indexing

### 6.1 Current bound rules

The SQL prefilter is only an optimization; precise evaluation is authoritative.
Bounds must never exclude a possible match.

| Object/evaluation | `first_occ` | `last_occ` |
|---|---|---|
| Complete, finite, resolved occurrences across all indexed components | Minimum instance start | Maximum instance end |
| No bounded occurrences | `NULL` | `NULL` |
| Floating DATE-TIME or DATE | `NULL` | `NULL` |
| Unknown, unsupported, unbounded, cap-limited, or otherwise incomplete evaluation | `NULL` | `NULL` |
| Objects with a `RANGE=THISANDFUTURE` override | `NULL` | `NULL` |
| VFREEBUSY | `NULL` | `NULL` |

The current implementation takes the conservative `NULL`/`NULL` branch for an
incomplete aggregate rather than publishing partial bounds. Range-overridden
objects take the same branch because the shift can move affected instances
outside every original span; the index version stays 3 because range
overrides were rejected at PUT validation before WP10.2, so no existing row
carries computed bounds for them. Its temporal
pre-scan also prevents an unresolvable indexed RECURRENCE-ID, RDATE, or EXDATE
from leaving misleading authoritative bounds. Floating/date rows remain
unindexed even when a collection fallback exists because a later query can
override that fallback.

VFREEBUSY remains unindexed because its filtering and limiting operate on
periods rather than one ordinary occurrence span. This is a correctness and
simplicity trade-off, not a claim that all VFREEBUSY time-range semantics are
complete; see section 8.

### 6.2 Versions and backfill

`CurrentIndexVersion` is **3** (bumped from 2 in WP10.3 when embedded-zone
evaluation changed persisted occurrence bounds). WP10.5 added MariaDB
integration evidence that backfill reindexes stale rows to version 3 with
bounds derived from embedded observances (`TestReindexTimeIndexEmbeddedZoneBounds`
in `internal/store/reindex_integration_test.go`), that version-mismatch rows
remain query candidates, and that a concurrent writer wins over reindexing.
Every row records the semantics that produced
its bounds, including rows whose bounds are `NULL`. Persistence normalization
does not allow zero, old, or future version metadata to relabel stale bounds as
current; mismatched writes receive current-version `NULL` bounds.

The SQL prefilter treats **every different version** as a candidate, not only
older versions. This protects both upgrades and downgrades. The server-side
backfill selects older rows, uses bounded keyset batches and compare-and-swap
updates, and leaves failed rows at their old version. A concurrent writer wins
rather than being overwritten by reindexing. CLI maintenance commands do not
start the server worker.

Increment the index version whenever evaluator semantics, vendored IANA rules,
or CLDR mappings can change persisted bounds. Changing only a collection's
`calendar-timezone` does not require reindexing: floating/date rows are `NULL`
and explicit-zone bounds do not consume that fallback.

### 6.3 Sharing projection

Filtering runs after `objectForUser`, on the exact per-user projected data.
Current sharing projection changes private TRANSP/VALARM data rather than the
shared event's time fields, so base-object bounds remain applicable. If a future
variant gains independent time fields, it needs its own bounds or must bypass
the base-object prefilter.

## 7. Expansion, free/busy, and scheduling

### 7.1 Current expansion output

Recurring VEVENT, VTODO, and VJOURNAL components use shared occurrence
evaluation. Strict expansion (RFC 4791 section 9.6.5, WP10.2) emits every
instance that satisfies the same RFC 4791 section 9.9 component predicate used
by time-range filters, as its own component:

- RRULE, RDATE, EXRULE, and EXDATE are removed from expanded instances.
- UTC, zoned, and floating DATE-TIME values become UTC DATE-TIME values;
  floating values resolve through the selected query/collection fallback
  first. DATE values remain DATE values with calendar-date ends.
- No TZID parameters or VTIMEZONE components remain; any remaining
  zone-referenced values, including nested VALARM triggers, are converted to
  UTC.
- Only non-initial instances carry a RECURRENCE-ID, holding their original
  recurrence identity; the initial master instance omits it. Moved overrides
  appear at their current time with their original identity.
- VTODO instances emit DUE when the instance source or series master defines
  DUE or DURATION, and DTEND otherwise.
- Nonrecurring components outside the expand window are dropped; components
  whose row matches without defining instances (a VTODO with no temporal
  properties) are retained unchanged.
- Any incomplete required evaluation returns the original object bytes rather
  than synthesized partial output.

These output rules changed the WP9 behavior and its tests in WP10.2; the
change is client-visible and recorded in the WP10.2 pull request.

### 7.2 Current limiting

`limit-recurrence-set` retains the master always and every override whose
current **or original** scheduled time impacts the window under the same
RFC 4791 section 9.9 predicates used by filters (RFC 4791 section 9.6.6). A
`RANGE=THISANDFUTURE` override is retained when any affected instance impacts
the window by its original or shifted time, and it keeps its original
component form and RANGE parameter. Incomplete evaluations retain the
affected entries; unsupported complex range forms such as multiple range
overrides are retained rather than silently misexpanded.
`limit-freebusy-set` evaluates FREEBUSY periods with the same zone and
duration rules and retains periods whose evaluation is
incomplete. Limiting preserves the original component forms rather than applying
expansion's output conversion.

### 7.3 Current free/busy behavior

Collection and direct-object availability use the shared evaluator with the
applicable query/collection fallback. Occurrences are evaluated per source
component, with TRANSP, STATUS, and ATTENDEE participation applied to that
source. Per-user sharing variants are consumed through the shared projection in
`internal/sharing/data.go`.

Incomplete potentially busy availability conservatively marks the request
window busy. This avoids falsely reporting free time, but can produce extra
busy time and is not a full conformance claim.

### 7.4 Current scheduling behavior

Scheduling uses wall-form recurrence identity, shared recurrence validation,
calendar-aware exact/nominal inheritance, zone-aware declines and notification
text, and calendar-date exclusive ends. iTIP preserves the original DATE,
floating, UTC, or TZID value forms instead of applying expansion's UTC output
rule. Outbox resolution uses the same evaluator.

## 8. Current conformance limits

The shared evaluator does **not** imply that every RFC 4791 time-range case is
implemented. The current code has these explicit boundaries:

| Area | Current code behavior |
|---|---|
| Arbitrary embedded zones | **Implemented in WP10.3/WP10.4.** STANDARD/DAYLIGHT observance transitions are evaluated through the `Zone` interface with DTSTART, RRULE (supported subset), and RDATE onsets via a lazy, prefix-deterministic transition cache with per-zone and per-evaluator work caps. Embedded definitions take precedence over IANA/Windows names. |
| Component time-range matrix | **Implemented in WP10.1/WP10.2.** Every RFC 4791 §9.9 component row (VEVENT, VTODO with its inclusive boundaries, VJOURNAL, VFREEBUSY) and the recurrence profiles are evaluated authoritatively; see sections 2.7 and 2.8. |
| Property time ranges | **Implemented in WP10.1/WP10.2.** Literal values, effective DTEND/DUE from DTSTART+DURATION, and per-instance DTSTART/DTEND/DUE matching across recurrence sets; absent properties remain absent. |
| VFREEBUSY component filtering | **Implemented in WP10.1.** DTSTART+DTEND priority with the inclusive DTEND boundary; otherwise FREEBUSY periods, with DURATION ignored. |
| VALARM filtering | **Implemented in WP10.1.** Authoritative absolute, START/END-relative, and bounded REPEAT trigger evaluation. |
| Special VTODO/VJOURNAL rows | **Implemented in WP10.1.** CREATED/COMPLETED combinations, the always-true no-temporal VTODO row, and authoritative no-DTSTART VJOURNAL false. |
| Recurrence forms | RDATE PERIOD and recurrence rules on overrides remain unsupported. A single `RANGE=THISANDFUTURE` override per series is **implemented in WP10.2** (instant-difference shift, timing inheritance, original identities); multiple, cancelled, or DTSTART-less range overrides remain typed unsupported and fail open. |
| Split recurrence resources | Masters and overrides are evaluated within one object. Collection-wide UID uniqueness rejects splitting the same recurrence set across resources, consistent with RFC 4791 §4.1. |

The server-side predicates for every `19d.26` profile are implemented
(WP10.1/WP10.2) with focused tests, but `19d.26-time-range-component-matrix`
remains excluded from CI until the external caldavtest recurrence-fixture
correction (WP10.0, handled separately) lands and the complete checkpoint is
run under WP10.7. Its detailed profile matrix and the external fixture
conflict are recorded in the phase-3 proposal. Later profiles must not be
inferred from the first failure.

### Current evidence

- The final pre-documentation code run
  [53224118327](https://github.com/Top-Ranger/whitegopher/actions/runs/53224118327)
  passed both CI jobs, with 639 total, 291 pass, 0 fail, 348 skip, error=0 and
  an explicit `19d.8-floating-time-filter-timezone` PASS.
- `19d.35`–`19d.35d` pass, but their IANA-named New York fixtures can be
  satisfied by the named-location approximation; they are not arbitrary-zone
  evidence.
- Automated tests are not real-client evidence. DAVx5, Apple Calendar,
  Thunderbird, Kontact, Evolution, and real Outlook testing remain unrun; see
  [timezone-results.md](client-testing/timezone-results.md).

## 9. Performance and observability

Floating/date, unknown-zone, unbounded, and incomplete objects intentionally
have `NULL` bounds and are scanned more often. The component SQL prefilter and
per-object work caps limit the cost, but candidate scans are an accepted
correctness trade-off.

Process-local metrics cover query reports, SQL candidates, unknown-zone and
incomplete evaluations, and evaluation duration. Incomplete evaluations are
exported under a fixed set of status labels — `unsupported`, `limit-exceeded`,
`invalid-value`, `zone-coverage`, and `error` — maintained in
`internal/obs`'s exposition allowlist. Labels have fixed cardinality: no raw
TZID, collection, object, or user name is exported, and unrecognized
incomplete-status keys are discarded by the allowlist. Embedded-zone
evaluations feed the same counters: an unresolvable embedded reference counts
as unknown-zone, while unsupported rules, exhausted caps, coverage gaps, and
conflicting onsets count under their respective incomplete labels.

Measure before optimizing. Any future cache or zone-aware index must be bounded
and versioned; an unbounded global TZID cache or runtime timezone service is not
an acceptable substitute for correct invalidation.

## 10. Risks and review triggers

- **Alias approximation:** territory or historical errors require an explicit
  hint or embedded-zone handling, not more hardcoded aliases.
- **Recurrence adapter bugs:** COUNT, UNTIL, folds, gaps, and override identity
  are high-risk; incomplete results must never become authoritative partial
  answers.
- **Index version omitted during a rules update:** stale bounds can hide events.
  Version-mismatch candidates and backfill tests are mandatory.
- **Fail-open results:** extra results avoid silent loss but remain a
  conformance limitation. Use client fixtures and fixed-cardinality metrics to
  prioritize coverage, not raw production TZID collection.
- **Candidate-scan cost:** measure before optimizing and preserve deterministic
  invalidation in any cache.
- **Scope confusion:** WP10.3-WP10.6, WP10.1, and WP10.2 are implemented;
  WP10.0 (the external caldavtest fixture correction, handled separately) and
  WP10.7 (final full-matrix conformance and release evidence) remain open and
  must not be documented as current behavior.

## 11. Selected phase-3 scope

[time-handling-phase3.md](time-handling-phase3.md) records the server comparison,
selected observance-transition engine, targeted verification, deferred
compatibility matrix, work packages, and estimate. The user selected
**WP10.3-WP10.6 plus targeted verification** for the roadmap after the WP8
real-client gate, with WP10.0, WP10.1, WP10.2, and WP10.7 deferred under
**after that maybe** at that gate; WP10.1 and WP10.2 were approved and
implemented later, as recorded below and in the phase-3 decision record.

**WP10.3 (zone API and observance parser), WP10.4 (lazy transition engine),
WP10.5 (consumer/index integration), and WP10.6 (TZURL/Exchange hardening) are
implemented.** The `Zone` interface, observance parser, onset generation,
fixed/IANA/embedded adapters, embedded-definition precedence, `zone-coverage`
status, index version 3, the lazy prefix-deterministic transition cache with
sticky exhaustion and per-zone/per-evaluator work caps, per-consumer
integration with MariaDB backfill evidence, no-network TZURL handling, and
territory-divergent Exchange fixtures are current behavior. The selected
zones-only slice (WP10.3-WP10.6) is complete.

**WP10.1 (component/property matrix) and WP10.2 (recurrence matrix, strict
expansion, limiting, and `THISANDFUTURE`) are implemented** as described in
sections 2.7, 2.8, 7.1, and 7.2. WP10.0 (the external caldavtest recurrence
fixture correction) is handled separately from this repository, and WP10.7
(final full-matrix conformance and release evidence) remains open.

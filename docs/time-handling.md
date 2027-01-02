# Time handling architecture

**Status: work packages 1–7 and 9 implemented; package 8 awaits real-client evidence; package 10 is on hold by user decision.**
Production `calendar-query` filtering uses the shared evaluator after sharing
projection and the version-aware SQL prefilter. Old rows are backfilled in the
background, and query/collection timezone fallbacks are parsed once per report
and applied to each projected object. WP9 applies the same evaluator to
expansion, recurrence/period limiting, free/busy and scheduling. `19d.8` is
enabled and passes in CI; `19d.26` remains excluded after a full-matrix
checkpoint reached the remaining VTODO boundary work in WP10. Phase 1 is not
client-verified or released while the real-client gates in
[timezone-results.md](client-testing/timezone-results.md) remain open.

## 1. Decision

Implement a shared time evaluator for this compatibility subset:

- UTC date-times;
- floating `DATE-TIME` and `DATE` values;
- IANA time zone names, using a vendored IANA `zoneinfo.zip` and
  `time.LoadLocationFromTZData`;
- exactly supported fixed-offset `VTIMEZONE` components;
- common Windows/Exchange names through a generated CLDR alias table;
- recurrence evaluation for the forms White Gopher already accepts, with an
  explicit unknown/unsupported result instead of silently wrong answers.

The first implementation phase covered **`calendar-query` time-range filtering,
the occurrence index, and validation needed to make those correct**. WP9 extends
the same evaluator to expansion, recurrence/period limiting, free/busy and
scheduling; these are not separate timezone implementations.

Arbitrary custom DST-bearing `VTIMEZONE` rules, territory-specific Exchange
history, and the complete RFC 4791 time-range matrix remain outside phases 1
and 2. In particular, `19d.26` remains a separate WP10 conformance project.

### Why this approach

This subset covers the common floating-time, Apple/IANA, fixed-offset test, and
Microsoft-generated cases without forking `go-ical`, adding a runtime timezone
service, or making White Gopher depend on the host's zoneinfo installation. It
also has a safe upgrade path: old occurrence indexes cannot hide events after
the semantics change.

Full embedded-`VTIMEZONE` support remains valuable, but it is a substantially
different project involving observance transitions, historical rules, and
recurrence edge cases. Combining it with this compatibility work would make
review and regression isolation unnecessarily difficult.

## 2. Options considered

| Option | Assessment | Decision |
|---|---|---|
| Leave the current UTC behavior | Ordinary sync/display often works, but supplied query/collection zones are ignored; filtered views and free/busy can be wrong | Reject as the target, acceptable only as a temporary state |
| Floating time + IANA only | Useful, but does not cover fixed-offset `19d.8` fixtures or common Windows/Exchange identifiers | Reject as insufficient |
| **Floating + IANA + fixed-offset `VTIMEZONE` + Windows aliases** | Covers the common cases with a small, auditable data table and no `go-ical` fork | **Choose** |
| Full arbitrary `VTIMEZONE` | Best eventual interoperability, but requires a real observance/transition engine and much broader recurrence work | Defer to a later phase |
| Fork or replace `go-ical` and the recurrence package | Adds maintenance and mixes parser/recurrence migration with timezone semantics | Reject for this phase |
| Add a Windows-mapping Go package | Possible, but the evaluated modules add maintenance/version risks without removing the need for CLDR notices or semantic tests | Reject; generate a small internal table instead |

## 3. Problems the design fixes

- `go-ical`'s `Prop.DateTime` resolves `TZID` with `time.LoadLocation`; it does
  not resolve an embedded `VTIMEZONE`. Its `RecurrenceSet` accepts only a
  default `*time.Location`.
- The legacy `internal/index/index.go` occurrence bounds used `time.UTC` and
  received components after `VTIMEZONE` had been removed. WP4 replaces those
  bounds with the shared evaluator and the full calendar context. WP9 removes
  the now-unused legacy `Span` and `ParsePeriod` helpers after converting their
  last callers.
- `internal/dav/calfilter.go` repeated UTC parsing and recurrence evaluation.
  WP7 replaces those calls with the shared evaluator for component and
  property time-range matching.
- `internal/dav/report.go` parses zero or one query `timezone` element and
  selects query-over-collection-over-UTC context once per report. WP7 constructs
  an evaluator for each projected object with that selected fallback.
- `internal/dav/caldata.go` and `internal/sched/freebusy.go` formerly had their
  own UTC recurrence paths. WP9 converts expansion, limiting and availability
  to the same occurrence and duration semantics as filtering.
- `internal/store/objects.go` uses persisted `first_occ`/`last_occ` values as a
  SQL prefilter. WP5 makes every mismatched version a candidate and backfills
  old rows; WP7 applies precise shared-evaluator filtering after that prefilter.
- Fixed-offset parsing was private to validation. It now belongs to the shared
  resolver, and recurrence-ID validation uses the same evaluator as indexing.

## 4. Semantic contract

### 4.1 Value forms and fallback precedence

| Value form | Resolution |
|---|---|
| UTC `DATE-TIME` ending in `Z` | Always UTC; never affected by a fallback zone |
| Explicit `TZID` | Resolve the referenced object zone as described below; query and collection fallback zones do not override it |
| Floating `DATE-TIME` (no `Z`, no `TZID`) | Query `timezone`, else collection `calendar-timezone`, else UTC |
| `DATE` / all-day value | Same fallback precedence as floating `DATE-TIME`; preserve calendar-date and end-exclusive semantics |

RFC 4791 §9.8 requires a query `timezone` to replace the collection
`calendar-timezone` for floating/date values. It does not authorize
reinterpreting explicit UTC or `TZID` values.

A missing query and collection zone retains the current UTC fallback, which RFC
4791 permits when no timezone information is supplied.

### 4.2 Explicit `TZID` resolution order

1. **Exact embedded fixed-offset definition.** Reuse and generalize the current
   fixed-zone rules: one `STANDARD` or `DAYLIGHT` observance with a valid
   `DTSTART`, no `RRULE` or `RDATE`, and identical, known `TZOFFSETFROM` and
   `TZOFFSETTO` values. `-000000` means an unknown offset, not fixed UTC. This
   definition wins over an IANA or Windows name, including when its offset
   differs from the alias target.
2. **Direct IANA name.** Resolve only through the internal loader backed by the
   vendored IANA ZIP, never through host-dependent `time.LoadLocation`.
3. **Embedded IANA hint.** A valid `X-LIC-LOCATION` or equivalent explicit IANA
   hint may select the location when the TZID itself is not IANA. This is an
   interoperability hint, not a new arbitrary-zone parser, and it must not
   override a direct IANA match from step 2.
4. **Windows alias.** Resolve the exact Windows identifier through the generated
   CLDR default (`territory="001"`) mapping, then load the resulting IANA name.
5. **Unknown.** Return a typed unknown-zone result. Never substitute UTC.

For a full DST-bearing embedded zone whose name is also IANA or a Windows
alias, steps 2–4 are a **documented approximation**: White Gopher uses the
named location rather than interpreting the embedded observances. A fixed
embedded definition remains exact because step 1 takes precedence.

### 4.3 Support and failure matrix

| Zone/form | Semantics | If resolution fails |
|---|---|---|
| UTC | Exact | Existing payload validation applies |
| Supported floating/date fallback | Exact for the supplied supported zone | Unknown; do not use UTC silently |
| Fixed-offset embedded zone | Exact | Unknown |
| IANA | Exact relative to the vendored IANA ZIP version | Unknown |
| Windows alias | CLDR default region plus vendored IANA rules; approximate for region/history | Unknown |
| Arbitrary custom DST `VTIMEZONE` | Not implemented; WP10 is on hold | Unknown |

The evaluator distinguishes at least **resolved**, **unknown zone**,
**unsupported recurrence form**, and **limit exceeded**. Callers must not
collapse these into the current ambiguous `ok == false` behavior.

- A structurally invalid query timezone fails with `403` and
  `<C:valid-calendar-data/>`, as required by RFC 4791 §7.8.
- A valid but unsupported query or collection zone produces an unknown result
  for affected floating/date values. Filtering fails open (the object remains a
  candidate), which can cause extra results but avoids silently dropping events.
- An unknown object zone is unindexed and fails open during filtering.
- An unsupported recurrence or exceeded evaluation cap is incomplete: the
  object is unindexed or its affected bound is `NULL`, filtering fails open,
  and expansion returns the original data rather than synthesized instances.
- Recurrence and period limiting retain data whose evaluation is incomplete.
  A potentially busy object with incomplete availability evaluation marks the
  requested window busy instead of falsely reporting free time; transparent,
  cancelled and declined objects do not trigger that conservative period.
- Invalid stored payload data continues through the existing validation
  preconditions.

These are explicit compatibility deviations, not claims of full RFC support.

## 5. Component architecture

Add `internal/icaltime`, owned by no HTTP or database layer. It may import
`go-ical`, `rrule-go`, and the Go standard library. It must not import
`internal/index`, `internal/dav`, `internal/sched`, or `internal/store`; those
packages import it, preventing cycles.

```text
calendar-query REPORT
  ├─ parsed query timezone (highest-priority fallback)
  ├─ parsed collection calendar-timezone
  └─ object calendar after per-user sharing projection
                    │
                    ▼
            internal/icaltime.Evaluator
                    │
                    ├─ zone resolver
                    │   ├─ embedded fixed-offset zones
                    │   ├─ vendored IANA zoneinfo.zip
                    │   └─ generated CLDR Windows aliases
                    │
                    └─ naive wall-clock recurrence adapter
                            └─ rrule-go

object writes / reindexer ───────► same evaluator, without query fallback
```

The public API is expressed in calendar semantics rather than XML or SQL types.
Work package 2 provides:

```go
const CurrentIndexVersion = 2

type Fallback struct {
    Zone   *ical.Component // exactly one parsed VTIMEZONE; nil means UTC
    Source ZoneSource      // query, collection, or none
}

func SelectFallback(query, collection *Fallback) *Fallback
func NewEvaluator(object *ical.Calendar, fallback *Fallback) (*Evaluator, error)
func ParseWallTime(p *ical.Prop) (WallTime, error)
func ResolveWall(w WallTime, loc *time.Location, gap GapPolicy) (time.Time, error)
func (e *Evaluator) Resolve(p *ical.Prop) (ResolvedValue, error)
func (e *Evaluator) DateTime(p *ical.Prop) (time.Time, error)
func (e *Evaluator) DateSpan(start, end *ical.Prop) (Span, error)
func (e *Evaluator) Occurrences(c *ical.Component, w Window) Result
func (e *Evaluator) Period(p *ical.Prop, value string) (Span, error)
func (e *Evaluator) InstanceForStart(c *ical.Component, start WallTime) (Instance, error)
func (e *Evaluator) OriginalOccurrence(c *ical.Component, id WallTime, w Window) Result
```

`ResolvedValue` retains the original `WallTime` and its resolved instant.
`DateSpan` accepts only DATE values and returns an exclusive end, using the next
calendar date when the end is omitted. `StatusOf` preserves resolved, invalid,
unknown-zone, unsupported, limit-exceeded, and ordinary-error outcomes.

`Occurrences` returns a `Result` containing `Instance` values with start, end,
wall-time recurrence identity, and source component. `Window` uses an inclusive
start and exclusive end; its zero value is unbounded. `Result.Complete()` is
true only for an authoritative resolved result. Unknown zones, unsupported
forms, and cap exhaustion return `Complete() == false` with the status and
diagnostic error in `Result.Err`; any partial instances are not authoritative.
Call it on a master component to evaluate the whole family. The single-override
path evaluates an independent or orphan override. WP7 evaluates each component
for its own property filters and selects only instances whose `Source` is that
component. Master evaluation suppresses moved and cancelled originals, while
separate override evaluation supplies the moved instance without reintroducing
the original-time false positive.

WP9 adds wall-form start/end fields to `Instance` for output formatting.
`Period` resolves FREEBUSY start/end and start/duration values with the same
zone and nominal-duration rules. `OriginalOccurrence` resolves an original
recurrence ID on demand for limiting, without adding recurrence-ID resolution
to the normal occurrence builder or changing its work accounting.
`InstanceForStart` supplies one resolved instance for scheduling inheritance
and notification text. Expansion and iTIP use different formatters: expanded
zone-referenced values become UTC, while scheduling preserves the original
DATE, floating, UTC or TZID form.

Parse a query or collection zone document once per report, not once per object.
WP6 accepts zero or one direct `C:timezone` child of `calendar-query`. XML
character data handles escaped payloads and CDATA; duplicate elements, nested
XML elements, and structurally invalid iCalendar objects fail with `403` and
`<C:valid-calendar-data/>`. A valid query zone short-circuits collection
parsing. Without one, the stored collection `calendar-timezone` is parsed with
the same `parseTimezone` helper used by MKCALENDAR and PROPPATCH. The selected
`*icaltime.Fallback` is stored on `calendarQueryReq` and passed to each
projected object's evaluator; `nil` represents the UTC fallback.

Structural parsing does not resolve the TZID. A well-formed custom or otherwise
unsupported zone therefore remains valid input and produces
`StatusUnknownZone` when the evaluator resolves an affected floating value.
Explicit UTC and `TZID` values never consume either fallback.

Location and parsed-zone caches are per evaluator/request. Do not add an
unbounded global cache keyed by untrusted TZID strings. The generated Windows
map is read-only and safe for concurrent use.

A blank `time/tzdata` import is **not sufficient** for this design: Go prefers
host zoneinfo when it exists and uses the embedded copy only as a fallback.
That would make results and persisted bounds depend on the deployment host.

The work package 2 loader reads Go's vendored `lib/time/zoneinfo.zip` with
`archive/zip`. It parses the central directory once with `sync.OnceValues`,
looks up entries by exact name in memory, and calls
`time.LoadLocationFromTZData`; it never extracts files or falls back to host
data. Each evaluator caches loaded locations and lookup failures independently.
The approximately 408 KB ZIP gives every host and test the same rules.

## 6. Date-time and recurrence algorithm

### 6.1 Wall time is distinct from an instant

`WallTime` contains calendar fields, the value form, and any TZID. A floating or
zoned local time is not converted to UTC before recurrence fields are evaluated:
doing so would turn a daily 09:00 rule into a fixed UTC-time rule across DST.
UTC is used only as a zone-free field container in `WallTime.Naive`.

`ResolveWall` maps those fields to an instant without relying on `time.Date`'s
unspecified transition choice. It verifies candidate instants against the
original fields and applies these rules:

- for a repeated local time, select the **first** occurrence as RFC 5545 §3.3.5
  requires;
- for an explicit local value in a gap, use the offset in force **before** the
  gap;
- for an RRULE-generated nonexistent local time, omit that occurrence as the
  recurrence rules require. `GapReject` returns `ErrNonexistentWallTime` so work
  package 3 can distinguish this from normalizing an explicit property value.

Instant arithmetic is used only where the RFC requires exact duration. DATE
spans resolve each midnight separately, preserving 23-, 24-, and 25-hour calendar
days and an exclusive end.

### 6.2 Recurrence sets

Use `rrule-go` only as a calendar-field iterator over **naive wall times** (UTC
is used as a zone-free field container, not as the event's actual timezone).
Do not call `go-ical.Component.RecurrenceSet` for zoned values.

The work package 3 adapter must:

1. Parse `DTSTART` into wall fields and construct the rule set directly through
   the public `rrule-go` API.
2. Normalize `UNTIL` according to the `DTSTART` form. A UTC `UNTIL` for a zoned
   series is compared as an instant; a floating `UNTIL` is compared as wall
   time.
3. Resolve each generated wall time through the zone resolver.
4. Remove invalid/nonexistent RRULE occurrences **before applying `COUNT`**.
   Allowing `rrule-go` to consume `COUNT` before this filtering would produce
   too few valid instances.
5. Merge `RDATE`, remove `EXDATE`, deduplicate, and sort by instant while
   retaining recurrence identity.
6. Apply recurrence overrides by recurrence identity, not only Unix seconds.
   The key retains value form and wall fields so folds and local/UTC forms are
   not confused. A moved override suppresses its original instance; the current
   documented original-time false positive must not be copied into the new
   evaluator.
7. Stop at the existing bounded work limit (currently 10,000 instances) and
   return `incomplete` rather than an authoritative partial answer.

COUNT and UNTIL are removed from the `rrule-go` options and enforced by the
shared evaluator. EXDATE is applied after COUNT, while RDATE remains independent
of COUNT. Date-list parsing and override collection share the same work cap.
Overrides are applied after EXDATE; orphan overrides remain independent
instances, consistent with the server's existing acceptance behavior. A master
with neither `RRULE` nor `RDATE` does not constrain an attached override's
recurrence ID, matching the previous scheduling behavior and caldavtest's valid
source fixtures. RRULE and RDATE membership checks remain enforced.

`RDATE` PERIOD values and `RANGE=THISANDFUTURE` return `StatusUnsupported`
before expansion. They never silently receive approximate behavior or an
authoritative partial result.

### 6.3 Ends and durations

- For `DATE-TIME` components with `DTEND` or `DUE`, RFC 5545 §3.8.5.3 applies
  the same **exact duration** to each recurrence instance.
- `DURATION` weeks and days are **nominal**. Add days/weeks as calendar-field
  arithmetic first, then hours, minutes, and seconds as exact duration, in the
  order required by RFC 5545 §3.3.6. A single `time.Duration` is insufficient
  across DST.
- `DATE` values retain calendar-date semantics and an exclusive end date; do
  not reduce them to a fixed 24-hour duration across DST.
- Overrides and `RDATE` PERIOD values can supply their own end and therefore
  override the master duration.

## 7. Windows alias data

### 7.1 Data-format decision

| Approach | Assessment | Decision |
|---|---|---|
| Handwritten common-name map | Small, but incomplete, hard to audit, and unclear provenance | Reject |
| Parse CLDR XML at runtime with `go:embed` | Avoids generated Go, but adds startup/lazy error paths and ships all territory data even though phase 1 uses defaults | Reject for now |
| **`go generate` from vendored, pinned XML** | Deterministic offline builds, tiny read-only runtime map, reproducible updates, CI can detect drift | **Choose** |
| External Go mapping module | Removes local generator work but adds dependency and data-version risk | Reject after evaluation below |

The generated table contains only the default `territory="001"` mappings in
phase 1. The complete source XML remains vendored so territory-aware generation
can be added later without changing the runtime architecture.

### 7.2 Generation workflow

Work package 1 adds:

- `internal/icaltime/testdata/windowsZones.xml`: the exact pinned CLDR input;
- `internal/icaltime/testdata/windowsZones.source.json`: source URL, immutable
  CLDR commit/release, and expected SHA-256;
- `internal/gen/windowszones/main.go`: a standard-library-only generator;
- `internal/icaltime/windows_zones_gen.go`: deterministic, sorted generated
  output;
- `go:generate` directives in `internal/icaltime` for both data generators.

The generator verifies the input checksum, requires exactly one default mapping
per Windows name, rejects empty or ambiguous default targets, validates target
names with the same vendored IANA ZIP used by the server, and formats sorted Go
source. Normal builds and generation require **no network access**.

Commit `windows_zones_gen.go`, `zoneinfo.zip`, and `zoneinfo.source.json` as
source artifacts. The generated Go file and ZIP are compile-time inputs;
metadata is required by generation. `go build` does not run `go generate`: a
clean checkout builds offline without generation. Missing generated Go source
or a missing `go:embed` input causes a compile error, and missing metadata fails
generation. Neither case falls back to an empty alias map or host timezone data.

`make generate` verifies the IANA archive and regenerates the Windows map.
In CI, `make check-generated` fails if regeneration changes the generated map,
ZIP, or IANA metadata; it runs before tests. CLDR updates consist of replacing
the pinned XML and metadata, running `make generate`, reviewing the diff, and
running all target tests. Do not fetch `main` during CI or release builds.

### 7.3 IANA data workflow

The pinned `internal/icaltime/testdata/zoneinfo.zip` and
`internal/icaltime/testdata/zoneinfo.source.json` record the Go toolchain
version, immutable source commit and URL, and ZIP SHA-256. Normal generation
only verifies the committed archive, metadata, and ZIP entries; it does not copy
the active toolchain's archive. Go patch-version differences therefore cannot
change the vendored rules.

An intentional update uses
`make update-tzdata GO_TZ_SOURCE_COMMIT=<full-go-source-commit>`. The command
copies the active Go toolchain's `lib/time/zoneinfo.zip` byte-for-byte, records
`runtime.Version()` and the supplied commit, verifies the result, and
regenerates the Windows map. It performs no network access; the maintainer
supplies the commit after verifying the source. Review the archive, metadata,
and mapping diff together. Once occurrence indexing lands, an IANA update also
requires an index-version increment.

The package embeds this exact ZIP. The work package 2 loader looks up entries by
exact name in memory and never extracts archive paths to the filesystem.
Generation and updates are offline; rules never change independently on each
host.

### 7.4 Go package evaluation

| Package | Finding | Decision |
|---|---|---|
| `time/tzdata` (standard library) | Helps binaries without host zoneinfo, but prefers host data when present and therefore is not deterministic | Do not rely on a blank import alone |
| `time.LoadLocationFromTZData` + `archive/zip` (standard library) | Loads a specific TZif entry from the vendored ZIP and bypasses host data | **Use** |
| [`4d63.com/tz`](https://github.com/leighmcculloch/go-tz) | MIT/Go BSD notices and predictable embedded loading, but deprecated in 2020 with data from Go 1.15 | Reject; use the small standard-library loader instead |
| Existing `go-ical` | Useful parser/component model, but its date-time and recurrence helpers cannot resolve this design's zones | Keep for parsing/encoding; bypass those helpers |
| Existing `teambition/rrule-go` | Useful for naive wall-clock rule iteration | Keep with the adapter above |
| `golang.org/x/text` | Already present, but does not provide the required Windows mapping or recurrence semantics | No change |
| [`winianatz`](https://github.com/thommeo/winianatz) | MIT; territory-aware API and generated CLDR data, but a small single-maintainer module whose latest tag (`v0.0.2`) is from 2025-09-02 | Do not add; useful only as a cross-check reference |
| [`wtz.go`](https://github.com/yaegashi/wtz.go) | BSD-3-Clause, but latest tag is from 2020 and its table is old | Reject |
| [`windowsiana`](https://github.com/young-zhang/windowsiana) | Exposes a mutable global map and explicitly warns about mapping reliability | Reject |

No new module dependency is expected. Most importantly, using a mapping package
would not remove the CLDR notice obligation or the need to test historical/DST
behavior. A future full-`VTIMEZONE` package can be evaluated independently in
the later phase rather than changing parser and recurrence stacks now.

## 8. Licensing and notices

CLDR is under **Unicode License v3**, SPDX **`Unicode-3.0`**. It is permissive
and compatible with this MIT-licensed project; there is no copyleft blocker.
The license requires the copyright and permission notice to accompany copies of
the data/software or associated documentation.

The IANA time zone database is in the **public domain**, as stated by both IANA
and Go's `lib/time/README`. Go's archive and tooling carry a BSD-3-Clause
notice. Include both notices for the vendored archive and its provenance rather
than assuming that a public-domain data statement removes all notice obligations.

Work package 1 implements these notice requirements:

1. Add the complete CLDR notice as `docs/licenses/Unicode-3.0.txt`, sourced from
   the same pinned CLDR release as the XML.
2. Preserve the XML's existing copyright header.
3. Put source commit, input SHA-256, and a Unicode License v3 reference in the
   generated file header. Do not remove notices during regeneration.
4. Add `docs/licenses/IANA-tzdb.txt` with the IANA public-domain statement and
   Go's `lib/time/README`, plus `docs/licenses/Go-BSD-3-Clause.txt` with Go's
   license. Record the ZIP's Go version and SHA-256 in its source metadata.
5. Record CLDR and IANA data in the documentation/license inventory when the
   data is added. The release Makefile already copies `docs/`, so verify that
   release archives contain all notices; binaries distributed separately must
   be accompanied by the same associated documentation.
6. Copy only the necessary data files, not Unicode Technical Standard #35 text.
   The CLDR repository's additional terms for the specification publication are
   not a reason to reproduce that publication in White Gopher.

No legal blocker was found, but notice preservation is an acceptance criterion,
not an optional cleanup.

## 9. Occurrence indexing and migration

### 9.1 Bound rules

The SQL prefilter is only an optimization; precise evaluation remains
authoritative. Bounds must never exclude a possible match.

| Object/evaluation | `first_occ` | `last_occ` |
|---|---|---|
| Fully resolved, finite occurrences | Minimum known start | Maximum known end |
| Unbounded recurrence with a known earliest start | Known minimum | `NULL` |
| Floating `DATE-TIME` or `DATE` | `NULL` | `NULL` |
| Unknown zone or unsupported evaluation | `NULL` when the earliest is uncertain | `NULL` when the latest is uncertain |
| Cap exceeded/incomplete evaluation | Conservative known bound or `NULL` | `NULL` |

Floating/date objects remain unindexed even when a collection fallback is
present: a later query can override that fallback. Explicit IANA, Windows, and
fixed-offset bounds do not depend on the collection fallback.

Aggregate bounds across components conservatively. One unknown component can
force the corresponding aggregate bound to `NULL`.

WP4 takes the conservative branch for **every** incomplete evaluation: both
bounds are `NULL`, including for unbounded recurrences and cap exhaustion.
Partial cap results are never used as authoritative bounds. `VFREEBUSY` also
remains `NULL`/`NULL` until it has a shared-evaluator occurrence implementation.
Before indexing, every temporal value must parse and resolve explicitly, so an
unknown zone on a `RECURRENCE-ID`, `RDATE`, or `EXDATE` cannot leave misleading
authoritative bounds. This favors correctness and simpler review over candidate
scan efficiency; a later package can add proven conservative bounds through a
new index version.

### 9.2 Version every index row

Add migration `0021_time_index_version.sql` with a non-null
`time_index_version` column defaulting to `1`. The new evaluator starts at
version `2`.

`store.Object` and `index.Parsed` carry the version. Every write path sets the
current version, including PUT, COPY/MOVE, import, scheduling delivery, and
sharing merges. Unknown bounds may be `NULL`, but the row still records which
semantics produced them.

`PutObject` also enforces this invariant at the persistence boundary. If the
supplied version is zero, old, or newer than `CurrentIndexVersion`, it writes
the current version with both bounds `NULL`; only metadata already marked with
the current version keeps its bounds. The same normalization runs after a
schedule-tag merge callback. This makes zero-value writes safe and prevents a
caller from accidentally relabeling stale bounds as current. Collection COPY
likewise preserves bounds only when the source row already has the current
version; otherwise the copied row receives current-version `NULL` bounds.
Schedule-tag merges and post-PUT scheduling rewrites clear old bounds before
revalidation and restore them only after successful metadata recomputation.

The SQL prefilter treats **every different version** as a candidate:

```sql
AND (time_index_version <> ? OR last_occ IS NULL OR last_occ >= ?)
AND (time_index_version <> ? OR first_occ IS NULL OR first_occ <= ?)
```

Using `<>`, rather than only `<`, also makes downgrades safe. WP5 implements
this prefilter; WP7 applies precise shared-evaluator filtering to the candidates.

`server.Run` starts `Store.RunTimeIndexReindexer` after `store.Open` has run
migrations, and joins the worker during shutdown. CLI import/export and other
maintenance commands do not start the worker. The worker processes at most 50
rows per batch, pauses 25 ms between full batches and one minute between passes.
Keyset pagination by object ID ensures a permanently invalid row cannot block
later rows in the same pass; the next pass retries it. Only versions older than
`CurrentIndexVersion` are selected, so a newer binary's rows are never
downgraded.

Each update is a single compare-and-swap statement keyed by both object ID and
the version read by the batch (`WHERE id = ? AND time_index_version = ?`). A
concurrent write therefore wins instead of having its data or metadata
overwritten. Reindexing does not add sync changes or advance `updated_at`.
Validation failures leave
the row at its old version with its old bounds. Successfully validated objects
may receive current-version conservative `NULL` bounds; address books and XML
notifications are explicitly not occurrence-indexed and receive current `NULL`
metadata instead.

Increment the index version whenever evaluator semantics, the vendored IANA
ZIP, or CLDR mappings can change bounds. This is a release checklist item. Changing a
collection's `calendar-timezone` does not itself require reindexing because
floating/date rows are `NULL` and explicit-zone bounds are independent of that
fallback.

Sharing projection currently changes private `TRANSP`/`VALARM` data, not the
shared event's time fields. Filtering still runs after `objectForUser`, on the
exact projected data. If variants later gain independent time fields, they need
their own bounds or must bypass the base-object prefilter.

## 10. Required code changes

### Phase 1: chosen compatibility subset

| Area | Required changes |
|---|---|
| `internal/icaltime/` | WP2 adds value forms and zone resolution; WP3 adds typed occurrence results, durations, recurrence, overrides, and the work cap; WP4 integrates occurrence indexing |
| `internal/icaltime/tzdata.go` | WP1 embeds the vendored IANA ZIP; WP2 adds the deterministic `archive/zip` reader and `time.LoadLocationFromTZData` loader in `zoneinfo.go`; never fall back to host zoneinfo |
| `internal/icaltime/windows_zones*` | WP1 adds the generated default alias map, lookup, provenance, and target tests; WP2 consumes it in the resolver |
| `internal/icaltime/testdata/` | WP1 adds pinned CLDR XML, IANA ZIP, and source metadata; later packages add fixed-zone fixtures |
| `internal/gen/windowszones/` | WP1 adds the offline deterministic Windows-map generator and tests |
| `internal/gen/tzdata/` | WP1 adds offline verification and the explicit, deterministic active-toolchain update command with metadata/archive tests |
| `docs/licenses/` | WP1 adds Unicode-3.0, IANA public-domain, and Go BSD-3-Clause notices and verifies release inclusion |
| `internal/index/index.go` | Replace UTC span/bounds logic with the evaluator; apply the bound matrix; return index version metadata |
| `internal/index/validate.go` | Move reusable fixed-offset parsing to `icaltime`; use the same zone/recurrence semantics for recurrence-ID validation; retain interoperability acceptance for unknown zones |
| `internal/index/recurrence.go` | Move or wrap capped iteration through the shared evaluator; remove independent recurrence semantics |
| `internal/dav/props.go` | WP6 exposes the shared exactly-one-`VTIMEZONE` parser to collection and query paths while retaining compatible PROPPATCH behavior |
| `internal/dav/report.go` | WP6 parses zero/one query `timezone` values, including escaped XML and CDATA, rejects duplicates/malformed documents, and selects query over collection fallback; WP7 constructs evaluators |
| `internal/dav/calfilter.go` | WP7 passes the evaluator through component/property matching, removes direct `DateTime(time.UTC)` and `RecurrenceSet(time.UTC)` calls, selects source-specific override instances, and implements typed fail-open behavior |
| `internal/dav/handlers.go` | Populate current index metadata on every object write and revalidation path |
| `internal/importer/importer.go` | Populate the same metadata during import |
| `internal/sched/service.go` | Populate metadata on scheduling writes or deliberately store current-version `NULL` bounds |
| `internal/store/objects.go` | Scan/write/version rows and make SQL prefilters version-aware |
| `internal/store/collection_copy.go` | Recompute bounds or store current-version `NULL` bounds during the separate collection-copy INSERT; never copy old bounds into a row marked current |
| `internal/store/migrations/0021_time_index_version.sql` | Add the version column with old rows at version 1 |
| `internal/store/` reindexer | Add bounded, idempotent, concurrency-safe reindexing and migration tests |
| `internal/obs/` | WP8 adds fixed-cardinality unknown-zone, incomplete-evaluation, candidate-count, report-count, and duration metrics; raw TZIDs and unrecognized status labels are never exported |
| `Makefile` | WP1 adds generation, generated-file freshness, and explicit IANA-update targets |
| `.github/workflows/ci.yml` | WP1 adds the freshness check; WP8 enables `19d.8` with an explicit PASS requirement and adds static/host-independence and targeted race gates; WP9 adds scheduling/sharing race coverage; `19d.26` remains excluded |
| `go.mod` / `go.sum` | No change expected; generators and the ZIP loader use the standard library and existing modules remain pinned |

### Phase 2: consistent expansion and availability (implemented in WP9)

- `internal/dav/caldata.go` and the `withData` call chain construct one
  evaluator per rendered object with query-over-collection fallback. Expansion
  uses shared occurrences and returns the original bytes on every incomplete
  evaluation. Recurrence limiting accepts original or current override overlap
  and retains incomplete entries. FREEBUSY filtering and limiting share
  `Evaluator.Period`.
- Expanded DATE and floating values retain their forms; UTC and zone-referenced
  values become UTC. Nominal floating/DATE `DURATION` properties are preserved,
  while zone-referenced nominal durations use resolved ends so converting the
  start to UTC cannot change their meaning. VTIMEZONE components remain when an
  unexpanded component still references them.
- `internal/sched/freebusy.go` evaluates occurrences per source component and
  applies TRANSP, STATUS and ATTENDEE participation to that source. Every
  collection supplies its own fallback. Incomplete potentially busy series
  conservatively mark the request window busy.
- `internal/sharing/data.go` owns calendar strip/merge transformation and the
  scheduling-facing `CalendarForUser` projection. DAV retains raw per-user
  variant bytes and ETags; scheduling consumes variants or the same
  strip-private fallback without importing DAV or creating a package cycle.
- `internal/sched/service.go`, `apply.go`, `notify.go`, `outbox.go`, and
  `itip_validate.go` use wall-form recurrence identity, shared recurrence
  validation, calendar-aware exact/nominal inheritance, zone-aware declines and
  notification text, and calendar-date exclusive ends. Scheduling preserves
  original iTIP value forms rather than applying expansion's UTC output rule.
- `19d.26` remains excluded. A full-matrix checkpoint passed every other
  profile but stopped at the WP10 `vtodo-start-duration/start-at-end` boundary;
  later matrix cases require separate evidence rather than an assumed pass.

### Phase 3: arbitrary embedded zones

A separate design is required for custom `STANDARD`/`DAYLIGHT` observance
transitions, historical rules, `TZURL`, and territory-specific Exchange
behavior. It should reuse the same evaluator interface and index versioning
rather than creating another filtering path.

The [WP10 phase-3 proposal](time-handling-phase3.md) now records the proposed
lazy observance-transition engine, the 40-profile compatibility matrix, strict
expansion changes, external recurrence-fixture conflict, work packages, and
24-40 day estimate. **The user selected Hold WP10; it is not approved or
implemented, and implementation must not start while the hold remains.** The
proposal also clarifies that the passing `19d.35` New York fixtures do not
prove arbitrary embedded-zone evaluation because the current IANA-name resolver
can satisfy them without reading the embedded rules.

## 11. Performance and observability

Floating/date and unknown-zone objects will intentionally be scanned more often
because their bounds are `NULL`. Phase 1 accepts that cost for correctness and
retains the component SQL prefilter and per-object work caps.

WP8 adds process-local Prometheus metrics for completed candidate-evaluation
loops:

- `whitegopher_calendar_query_reports_total` and
  `whitegopher_calendar_query_candidates_total` count reports and objects
  returned by SQL for precise evaluation. Their ratio gives the mean candidate
  scan size; `TestCalendarQueryTimezoneMetrics` controls four stored objects and
  proves three candidates per report because one bounded nonmatch is removed by
  SQL. Two reports therefore record six candidates, not eight.
- `whitegopher_calendar_query_unknown_zone_evaluations_total` counts unknown-zone
  evaluation failures, not distinct zone names.
- `whitegopher_calendar_query_incomplete_evaluations_total` has only the fixed
  `status` labels `unsupported`, `limit-exceeded`, `invalid-value`, and `error`.
- `whitegopher_calendar_query_evaluation_duration_seconds` is a histogram of the
  sharing-projection, parsing, and precise-matching phase after the SQL query.

No metric contains a raw TZID, collection, object, or user label. The exposition
allowlist discards unrecognized incomplete-status keys as a second line of
defense; untrusted names must not create cardinality or expose calendar data.

Static size was measured with Go 1.27.5 on linux/amd64 using
`CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags '-s -w'`:

| Revision | Binary bytes | Delta from `main` |
|---|---:|---:|
| `main` (`4443119`) | 12,607,648 | — |
| WP7 (`80978cf`) | 13,185,184 | 577,536 |
| WP8 metrics (`1dfaf09`) | 13,189,280 | 581,632 |

WP8 metrics add 4,096 bytes over WP7. The embedded IANA ZIP is 408,467 bytes.
These are exact measurements for this toolchain and flag set, not a promise for
other Go versions or targets.

If measurements show a problem, the next optimization is a **bounded** cache or
zone-aware index keyed by object ETag plus canonical zone/rules version. An
unbounded runtime timezone service or global TZID cache is not an acceptable
solution.

## 12. Verification and acceptance criteria

### Unit and integration tests

- Every value form and fallback precedence rule, including proof that explicit
  UTC/TZID values ignore query and collection fallbacks.
- Positive, negative, and seconds-based fixed offsets; fixed definitions that
  disagree with their IANA/Windows alias.
- Every generated Windows target loads from the vendored IANA ZIP; representative
  `W. Europe Standard Time`, `Romance Standard Time`, `Eastern Standard Time`,
  and `Pacific Standard Time` cases; old IANA aliases and unknown names.
- IANA and Windows-alias recurrences across both DST transitions, including
  `COUNT`, `UNTIL`, `RDATE`, `EXDATE`, moved overrides, and cancelled instances.
- RFC gap/fold examples, nonexistent RRULE instances, and proof that invalid
  occurrences do not consume `COUNT`.
- Exact `DTEND`/`DUE` duration versus nominal `DURATION` days/weeks, plus DATE
  and end-exclusive behavior across DST.
- Unsupported recurrence forms and cap exhaustion return incomplete results,
  never authoritative partial results.
- Query XML with escaped data and CDATA, duplicate/malformed timezone elements,
  query override, collection fallback, and UTC fallback.
- Exact `calendar-query` href sets for query/collection/UTC fallback, fixed
  offsets, IANA and Windows zones, floating/DATE values, DST recurrence, and
  moved/cancelled overrides; unknown, unsupported, and cap-limited evaluations
  fail open.
- Old/new/mismatched index versions, concurrent reindex/write behavior,
  idempotent reindexing, and proof that old rows cannot be filtered out by stale
  bounds.
- Sharing projections use the projected data while retaining valid base bounds.
- WP9 proves identical DST instants for expansion and availability, floating
  query-over-collection fallback, DATE spans, original/current recurrence
  limiting, FREEBUSY periods, and original-byte fallback for incomplete
  expansion.
- WP9 proves per-user free/busy variants over HTTP, conservative incomplete
  availability, per-override TRANSP/STATUS behavior, wall-form recurrence
  identity, zoned and DATE declines, exact versus nominal override inheritance,
  all-day notification ends, fixed-zone iTIP validation, and outbox resolution.

### Conformance and client tests

- `19d.8-floating-time-filter-timezone` is enabled and CI requires an explicit
  PASS line, so a skip cannot satisfy the gate. Keep
  `19d.26-time-range-component-matrix` excluded until its separate work is
  complete. The WP9 checkpoint ran it explicitly: all other profiles retained
  their previous results, but the matrix failed at
  `vtodo-start-duration/start-at-end` (640 total, 289 pass, 1 fail, 348 skip,
  error=2). This is recorded as WP10 evidence, not a WP9 or full-matrix pass.
  The checkpoint's two strict-scheduling ERROR entries were subsequently
  identified as a WP4 recurrence-validation regression and fixed in `fa8d0f1`;
  [CI run 53223672101](https://github.com/Top-Ranger/whitegopher/actions/runs/53223672101)
  passes `19d.13` and `19d.14a` with error=0.
- `docs/client-testing/fixtures/` and `docs/client-testing.md` include floating
  agenda/day queries, all-day boundaries, Berlin/New York DST series, and an
  Outlook/Exchange-style Windows zone. Exact real-client and OS versions and
  results remain required in [timezone-results.md](client-testing/timezone-results.md).
- WP9 exercises free/busy directly and over HTTP, including collection
  fallback and per-user variants. Real-client availability evidence remains a
  later client-testing task; a filtering-only pass is not availability evidence.

### Build, generated data, and licensing

- Run `make check-generated`, `go vet ./...`, and the full database-backed test
  suite.
- Build with `CGO_ENABLED=0` and run with host zoneinfo unavailable and with a
  deliberately different `ZONEINFO` setting; results must be identical because
  the resolver never consults host data.
- Inspect the release archive for the Unicode, IANA, and Go license notices and
  verify the generated header and XML notices survive regeneration.
- Review binary size and query performance; record the expected IANA ZIP increase
  and any increase in candidate scans.

## 13. Implementation order

The roadmap divides the work into ten packages with scope, dependencies, and
acceptance criteria: [phase 1](roadmap.md#phase-1-work-packages) and
[later work](roadmap.md#later-work-packages). The critical dependency chain is
below; steps 1–7 and 9 are complete:

1. Pin generated data and notices. **(Completed in work package 1.)**
2. Add wall-time and zone primitives. **(Completed in work package 2.)**
3. Add recurrence and duration evaluation. **(Completed in work package 3.)**
4. Version the index and convert every writer. **(Completed in work package 4.)**
5. Add safe backfill and the version-aware SQL prefilter. **(Completed in work package 5.)**
6. Parse query and collection timezone context. **(Completed in work package 6.)**
7. Connect the shared evaluator to `calendar-query` filtering. **(Completed in work package 7.)**
8. Pass `19d.8`, client tests, and the phase-1 release gate.
   **`19d.8` and the automated gates pass; real-client evidence and release approval are pending.**
9. Make expansion, free/busy and scheduling consistent. **(Completed in work package 9; no full-matrix or real-client claim.)**
10. Evaluate arbitrary embedded zones and the full time-range matrix. **(On hold by user decision; proposal retained, no design approval or implementation.)**

Query-timezone parsing depended only on step 2 and could proceed in parallel
with steps 3–5. Index writes, backfill, prefiltering, and filtering are separate
review units but one release train; intermediate packages must not be released
as a partial feature. WP9 ran alongside the unfinished WP8 real-client gate;
arbitrary embedded zones and the remaining matrix stay in WP10.

## 14. Risks and review triggers

- **Alias approximation:** region or historical errors require territory hints
  or full embedded-zone handling, not more hardcoded aliases.
- **Recurrence adapter bugs:** `COUNT`, `UNTIL`, folds, and gaps are high-risk;
  incomplete results must remain fail-open.
- **Index version omitted during a rules update:** stale bounds can hide events;
  the release checklist and version-mismatch tests are mandatory.
- **Candidate-scan cost:** measure before optimizing; any cache must be bounded
  and versioned.
- **Unknown-zone fail-open:** extra results are preferable to silent loss but
  remain a documented conformance limitation. Metrics should drive coverage
  decisions using client fixtures, not raw production TZID collection.
- **Scope creep:** arbitrary custom DST rules and the full `19d.26` matrix must
  not be pulled into phases 1–2 without a new estimate and design review.

## 15. Summary

The chosen design is a **shared, explicitly bounded compatibility evaluator**:
CLDR-generated Windows aliases, vendored IANA rules, exact fixed-offset zones,
and query/collection fallback for floating/date values. It avoids a `go-ical`
fork and new module dependencies, preserves static binaries, versions occurrence
indexes for safe upgrades, and states honestly which custom zones remain
unsupported. Filtering, expansion, availability and scheduling now share those
semantics, while full `VTIMEZONE` engineering and the remaining time-range
matrix stay a separate, reviewable project.

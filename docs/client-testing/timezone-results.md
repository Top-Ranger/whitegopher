# Phase 1 timezone verification evidence

This register separates automated protocol evidence from real-client evidence.
The supported semantics and their limits are defined in
[time-handling.md](../time-handling.md).

## Automated evidence

| Check | Result | Evidence |
|---|---|---|
| `19d.8-floating-time-filter-timezone`, including exact href sets | PASS | [CI run 53217803987](https://github.com/Top-Ranger/whitegopher/actions/runs/53217803987) |
| DST gap/fold, DATE spans, recurrence, and nominal duration (`19d.35`–`19d.35c`) | PASS | [CI run 53215676259](https://github.com/Top-Ranger/whitegopher/actions/runs/53215676259) |
| Seeded floating/DATE/IANA/Windows fixtures over HTTP | PASS | [CI run 53218367528](https://github.com/Top-Ranger/whitegopher/actions/runs/53218367528), `TestClientTimezoneFixtures` |
| Candidate counts, incomplete evaluations, duration, and TZID label safety | PASS | [CI run 53218367528](https://github.com/Top-Ranger/whitegopher/actions/runs/53218367528), `TestCalendarQueryTimezoneMetrics` |
| Static build, host independence, and targeted race tests | PASS | [CI run 53218367528](https://github.com/Top-Ranger/whitegopher/actions/runs/53218367528); the metrics package also passed locally with `go test -race ./internal/obs` |
| Outlook/Exchange-style `W. Europe Standard Time` fixture | PASS (automated only) | [CI run 53218367528](https://github.com/Top-Ranger/whitegopher/actions/runs/53218367528), `windows-exchange.ics` in `TestClientTimezoneFixtures`; this is not a real Outlook test |
| WP9 expansion, DST/floating/DATE availability, scheduling and per-user free/busy tests | PASS (automated only) | [CI run 53221822855](https://github.com/Top-Ranger/whitegopher/actions/runs/53221822855), full MariaDB `test` job plus database-free unit tests; no real-client run |
| `19d.13` organizer consistency and `19d.14a` SCHEDULE-AGENT consistency | PASS (automated only) | [CI run 53223672101](https://github.com/Top-Ranger/whitegopher/actions/runs/53223672101), after the WP4 recurrence-validation regression was fixed in `fa8d0f1`; summary 639 total, 291 pass, 0 fail, 348 skip, error=0 |

`19d.26-time-range-component-matrix` remains excluded. A WP9 checkpoint ran the
full matrix explicitly in [CI run 53221822855](https://github.com/Top-Ranger/whitegopher/actions/runs/53221822855):
640 total, 289 pass, 1 fail, 348 skip, error=2. The only failure was the WP10
`vtodo-start-duration/start-at-end` boundary case; later matrix cases were not
reached and are not claimed. The checkpoint's two strict-scheduling ERROR
entries were also traced to the WP4 recurrence-validation change, not treated
as unrelated: `fa8d0f1` accepts overrides on masters with neither `RRULE` nor
`RDATE` while preserving RRULE/RDATE membership checks. The follow-up run
linked above passes both scheduling cases with error=0. Arbitrary custom
DST-bearing `VTIMEZONE` rules and the full time-range matrix remain outside the
implemented phases. The [WP10 proposal](../time-handling-phase3.md) records the
exact 40-profile status (4 passed, 1 adaptively skipped, 1 failed, 34 not
reached), the design and estimate, and an external fixture conflict. After the
server comparison, the user selected **WP10.3-WP10.6 plus targeted verification**
for the roadmap after this real-client gate; WP10.0, WP10.1, WP10.2, and WP10.7
are **after that maybe**. No WP10 implementation has started. The fixture
conflict is that same-UID recurrence masters and overrides are currently split
across resources contrary to RFC 4791 §4.1. No recurrence-matrix pass is
claimed while that fixture conflict remains. The passing `19d.35` New York
profiles also do not prove arbitrary embedded-zone support because name-based
IANA resolution can satisfy them.

## Real-client gate

**No real-client timezone runs have been recorded yet.** Automated conformance
and fixture tests do not substitute for them. Phase 1 must not be described as
client-verified or released as satisfying WP8 until every applicable row below
has exact client and OS versions, an observed result, and linked evidence.

| Client | Exact client and OS versions | Required coverage | Result | Evidence |
|---|---|---|---|---|
| DAVx5 | Not recorded | Floating agenda/day queries, all-day boundaries, Berlin DST series and override | Not run | — |
| Apple Calendar | Not recorded | Floating query/collection fallback, all-day boundaries, New York and Berlin zones, moved override | Not run | — |
| Thunderbird | Not recorded | Floating agenda/day queries, Berlin/New York DST series, Windows/Exchange fixture | Not run | — |
| Kontact (Akonadi) | Not recorded | Floating and all-day queries, Berlin DST series and override, Windows/Exchange fixture | Not run | — |
| Evolution | Not recorded | Discovery plus floating/all-day queries and IANA/Windows fixtures | Not run | — |

## Required real-client procedure

1. Seed identical data with `docs/client-testing/seed.sh` and record the server
   commit, client version, OS version, account time zone, and query time zone.
2. Run floating agenda and day queries with no zone, a collection zone, and a
   query zone that overrides it. Verify both displayed times and exact REPORT
   href sets where the client exposes them.
3. Check all-day start/end exclusivity and the two-day `allday.ics` fixture.
4. Check `weekly-berlin.ics` and `newyork.ics` across DST. Confirm the EXDATE is
   absent, the moved override appears only at 11:00, and the original 09:00
   instance is not returned.
5. Check `windows-exchange.ics`. Record whether the client sends a bare Windows
   alias or embedded observances and whether its territory matches the CLDR
   default `Europe/Berlin` mapping. Do not treat this as arbitrary `VTIMEZONE`
   support or as a real Outlook result without running Outlook itself.
6. Attach logs, screenshots, captured REPORT/response pairs, and issue links.
   Record failures and workarounds explicitly; never infer a pass from sync
   completing without visible errors.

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

`19d.26-time-range-component-matrix` remains excluded. Arbitrary custom
DST-bearing `VTIMEZONE` rules, expansion/free-busy conversion, and the full
time-range matrix are not phase-1 evidence.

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

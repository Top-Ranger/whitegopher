package icaltime

import (
	"sort"
	"time"

	"github.com/emersion/go-ical"
)

// MaxZoneOnsets caps the number of cached onsets per embedded zone. It is
// aligned to MaxRecurrenceInstances as a starting point: both bound the
// memory one object can pin through generated occurrences, and no real-world
// VTIMEZONE approaches the value (daily transitions would need ~27 years of
// distinct onsets to reach 10000). Exceeding the cap yields a sticky
// StatusLimitExceeded rather than unbounded growth. Tuning the value against
// real-world calendar data remains open.
const MaxZoneOnsets = MaxRecurrenceInstances

// MaxZoneWorkPerEvaluator caps the total observance-iterator work (RRULE
// iterator steps) across all embedded zones of one evaluator. It is aligned
// to MaxRecurrenceWorkPerObject so one object cannot multiply its work budget
// by spreading high-frequency observance rules across many zones; recurrence
// work and zone work together stay within roughly twice the per-object
// recurrence budget. Zones whose onsets come only from DTSTART/RDATE perform
// no iterator work and are unaffected. Tuning the value against real-world
// data remains open.
const MaxZoneWorkPerEvaluator = MaxRecurrenceWorkPerObject

// embeddedZone evaluates a VTIMEZONE's STANDARD/DAYLIGHT observances through
// a lazy transition engine. Onsets are generated in globally sorted order by
// a k-way merge across per-observance cursors and cached as a sorted prefix.
// A lookup extends the cache only far enough to answer the requested instant,
// then binary-searches it. Cache extension is prefix-deterministic: request
// order never changes an authoritative answer. Once a budget is exhausted or
// a conflict is found, the zone keeps a sticky error and remains incomplete
// rather than producing order-dependent answers.
//
// An embeddedZone is scoped to one evaluator and is not safe for concurrent
// use; evaluators are single-threaded. Equal TZID strings in different
// objects do not share transitional state.
type embeddedZone struct {
	tzid        string
	observances []*observanceDefinition

	cursors   []*observanceCursor // nil until first use
	cache     []onset             // sorted prefix of merged onsets
	exhausted bool                // all cursors exhausted
	err       error               // sticky error once set
	evalWork  *int                // per-evaluator iterator-work counter
}

// parseEmbeddedZone parses a VTIMEZONE component with one or more
// observances into an embeddedZone. A single fixed-offset observance
// (identical known TZOFFSETFROM and TZOFFSETTO, no RRULE/RDATE) is handled by
// the caller as a compatibility special case and does not reach here.
func parseEmbeddedZone(zone *ical.Component, tzid string) (*embeddedZone, error) {
	if len(zone.Children) == 0 {
		return nil, invalidValuef("VTIMEZONE %q has no observances", tzid)
	}
	ez := &embeddedZone{tzid: tzid}
	for _, child := range zone.Children {
		if child.Name != ical.CompTimezoneStandard && child.Name != ical.CompTimezoneDaylight {
			return nil, invalidValuef("VTIMEZONE %q has unexpected component %s", tzid, child.Name)
		}
		def, err := parseObservance(child)
		if err != nil {
			return nil, err
		}
		ez.observances = append(ez.observances, def)
	}
	if len(ez.observances) > MaxZoneOnsets {
		return nil, statusErrorf(StatusLimitExceeded, "VTIMEZONE %q has too many observances", tzid)
	}
	return ez, nil
}

// ensureCursors creates the per-observance cursors on first use. Cursor
// creation performs no iterator work; RRULE onsets are pulled lazily.
func (z *embeddedZone) ensureCursors() {
	if z.cursors != nil {
		return
	}
	z.cursors = make([]*observanceCursor, len(z.observances))
	for i, def := range z.observances {
		z.cursors[i] = newObservanceCursor(def, z)
	}
}

// chargeIteratorWork records one RRULE iterator step against the
// per-evaluator budget. It returns the sticky error once the budget is
// exhausted.
func (z *embeddedZone) chargeIteratorWork() error {
	if z.err != nil {
		return z.err
	}
	if z.evalWork != nil {
		*z.evalWork++
		if *z.evalWork > MaxZoneWorkPerEvaluator {
			z.err = statusErrorf(StatusLimitExceeded, "zone iterator work exceeds %d per object", MaxZoneWorkPerEvaluator)
			return z.err
		}
	}
	return nil
}

// emit appends one onset to the cache. Onsets arrive in globally sorted
// order, so duplicates are adjacent and only the cache tail needs checking.
// Conflicting definitions for the same onset instant are invalid and sticky.
func (z *embeddedZone) emit(o onset) error {
	if z.err != nil {
		return z.err
	}
	if n := len(z.cache); n > 0 {
		last := z.cache[n-1]
		if last.utc.Equal(o.utc) {
			if last.offsetFrom != o.offsetFrom || last.offsetTo != o.offsetTo {
				z.err = invalidValuef("conflicting observance onsets at %s in zone %q", o.utc.Format(time.RFC3339), z.tzid)
				return z.err
			}
			return nil
		}
	}
	if len(z.cache) >= MaxZoneOnsets {
		z.err = statusErrorf(StatusLimitExceeded, "zone %q onset count exceeds %d", z.tzid, MaxZoneOnsets)
		return z.err
	}
	z.cache = append(z.cache, o)
	return nil
}

// ensureUntil extends the cached onset prefix until every cursor head lies
// past target or all cursors are exhausted. After it returns, the cache
// contains every onset at or before target.
func (z *embeddedZone) ensureUntil(target time.Time) error {
	if z.err != nil {
		return z.err
	}
	if z.exhausted {
		return nil
	}
	z.ensureCursors()
	for {
		var best *observanceCursor
		var minHead *onset
		for _, c := range z.cursors {
			if err := c.fill(); err != nil {
				return err
			}
			head := c.peek()
			if head == nil {
				continue
			}
			if minHead == nil || head.utc.Before(minHead.utc) {
				minHead = head
				best = c
			}
		}
		if minHead == nil {
			z.exhausted = true
			return nil
		}
		if minHead.utc.After(target) {
			return nil
		}
		if err := z.emit(*minHead); err != nil {
			return err
		}
		best.advance()
	}
}

// searchCache returns the index of the latest cached onset at or before
// instant, or -1 when the instant precedes the first cached onset. The cache
// must already cover instant (via ensureUntil).
func (z *embeddedZone) searchCache(instant time.Time) int {
	idx := sort.Search(len(z.cache), func(i int) bool {
		return z.cache[i].utc.After(instant)
	})
	return idx - 1
}

// OffsetAt returns the UTC offset in effect at the given instant. The offset
// comes from the latest onset at or before that instant. Before the first
// onset, a multi-observance zone does not define an offset and returns a
// typed zone-coverage error.
func (z *embeddedZone) OffsetAt(instant time.Time) (int, error) {
	if err := z.ensureUntil(instant); err != nil {
		return 0, err
	}
	idx := z.searchCache(instant)
	if idx < 0 {
		return 0, &EvalError{
			Status: StatusZoneCoverage,
			TZID:   z.tzid,
			Err:    errZoneCoverage(z.tzid, instant),
		}
	}
	return z.cache[idx].offsetTo, nil
}

// CandidateOffsets returns the distinct offsets that could apply near the
// given wall time. It extends the cache across a ±72h window around the
// wall time's naive UTC approximation and collects the offset in effect at
// the window start plus both sides of every onset inside the window.
//
// The window is exhaustive, not a heuristic: parseUTCOffset bounds embedded
// offsets to ±23:59:59 per RFC 5545, so every candidate instant lies within
// 24h of the naive approximation, inside the window with >=48h margin. The
// offset in effect at any candidate instant is therefore either the window
// start offset or the offsetTo of an onset inside the window; both are
// collected. Callers still verify each candidate by mapping back to local
// fields.
func (z *embeddedZone) CandidateOffsets(wall WallTime) ([]int, error) {
	naive := wall.Naive()
	const window = 72 * time.Hour
	if err := z.ensureUntil(naive.Add(window)); err != nil {
		return nil, err
	}
	windowStart := naive.Add(-window)
	windowEnd := naive.Add(window)
	seen := make(map[int]struct{})
	// Offset in effect at the window start.
	idx := z.searchCache(windowStart)
	if idx >= 0 {
		seen[z.cache[idx].offsetTo] = struct{}{}
	}
	// Onsets inside the window contribute both sides of their transition.
	for i := idx + 1; i < len(z.cache); i++ {
		o := z.cache[i]
		if o.utc.After(windowEnd) {
			break
		}
		seen[o.offsetFrom] = struct{}{}
		seen[o.offsetTo] = struct{}{}
	}
	if len(seen) == 0 {
		return nil, &EvalError{
			Status: StatusZoneCoverage,
			TZID:   z.tzid,
			Err:    errZoneCoverage(z.tzid, naive),
		}
	}
	offsets := make([]int, 0, len(seen))
	for offset := range seen {
		offsets = append(offsets, offset)
	}
	sort.Ints(offsets)
	return offsets, nil
}

// WallAt returns the local wall time at the given UTC instant.
func (z *embeddedZone) WallAt(instant time.Time) (WallTime, error) {
	offset, err := z.OffsetAt(instant)
	if err != nil {
		return WallTime{}, err
	}
	local := instant.UTC().Add(time.Duration(offset) * time.Second)
	return wallFromTime(local, FormZoned, z.tzid), nil
}

// AbbreviationAt returns the TZNAME of the observance in effect at the given
// instant, falling back to the zone TZID when no TZNAME is set.
func (z *embeddedZone) AbbreviationAt(instant time.Time) (string, error) {
	if err := z.ensureUntil(instant); err != nil {
		return "", err
	}
	idx := z.searchCache(instant)
	if idx < 0 {
		return "", &EvalError{
			Status: StatusZoneCoverage,
			TZID:   z.tzid,
			Err:    errZoneCoverage(z.tzid, instant),
		}
	}
	if name := z.cache[idx].tzname; name != "" {
		return name, nil
	}
	return z.tzid, nil
}

func (z *embeddedZone) Name() string { return z.tzid }

// cursor source identifiers.
const (
	srcNone = iota
	srcDTSTART
	srcRRULE
	srcRDATE
)

// observanceCursor merges one observance's three onset sources (DTSTART,
// RRULE, RDATE) into a single sorted stream. RRULE onsets are pulled from the
// iterator lazily, one buffered head at a time.
type observanceCursor struct {
	def  *observanceDefinition
	zone *embeddedZone

	dtstart  *onset  // single onset; nil once consumed
	rdates   []onset // sorted by UTC instant
	rdateIdx int

	rruleNext  func() (time.Time, bool) // nil when the observance has no RRULE
	rruleHead  *onset                   // buffered next RRULE onset
	rruleDone  bool
	rruleCount int

	headSrc int // source selected by the last peek
}

func newObservanceCursor(def *observanceDefinition, zone *embeddedZone) *observanceCursor {
	c := &observanceCursor{def: def, zone: zone}
	dtstart := def.makeOnset(def.dtstart)
	c.dtstart = &dtstart
	for _, wall := range def.rdates {
		c.rdates = append(c.rdates, def.makeOnset(wall))
	}
	sort.Slice(c.rdates, func(i, j int) bool { return c.rdates[i].utc.Before(c.rdates[j].utc) })
	if def.rrule != nil && def.rrule.rule != nil {
		c.rruleNext = def.rrule.rule.Iterator()
	}
	return c
}

// fill buffers the next RRULE onset when the previous head was consumed. It
// enforces the observance RRULE's UTC-inclusive UNTIL and COUNT against the
// calculated onset instant and charges one iterator-work unit per pull.
func (c *observanceCursor) fill() error {
	if c.rruleHead != nil || c.rruleDone || c.rruleNext == nil {
		return nil
	}
	naive, ok := c.rruleNext()
	if err := c.zone.chargeIteratorWork(); err != nil {
		return err
	}
	if !ok {
		c.rruleDone = true
		return nil
	}
	c.rruleCount++
	o := c.def.makeOnset(wallFromTime(naive, FormFloating, ""))
	if c.def.rrule.hasUntil && o.utc.After(c.def.rrule.until.Naive()) {
		c.rruleDone = true
		return nil
	}
	if c.def.rrule.count > 0 && c.rruleCount > c.def.rrule.count {
		c.rruleDone = true
		return nil
	}
	c.rruleHead = &o
	return nil
}

// peek returns the smallest available source head without advancing, and
// records which source it came from for advance.
func (c *observanceCursor) peek() *onset {
	best := c.dtstart
	c.headSrc = srcNone
	if best != nil {
		c.headSrc = srcDTSTART
	}
	if c.rruleHead != nil && (best == nil || c.rruleHead.utc.Before(best.utc)) {
		best = c.rruleHead
		c.headSrc = srcRRULE
	}
	if c.rdateIdx < len(c.rdates) && (best == nil || c.rdates[c.rdateIdx].utc.Before(best.utc)) {
		best = &c.rdates[c.rdateIdx]
		c.headSrc = srcRDATE
	}
	return best
}

// advance consumes the head selected by the last peek.
func (c *observanceCursor) advance() {
	switch c.headSrc {
	case srcDTSTART:
		c.dtstart = nil
	case srcRRULE:
		c.rruleHead = nil
	case srcRDATE:
		c.rdateIdx++
	}
	c.headSrc = srcNone
}

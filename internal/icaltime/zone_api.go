package icaltime

import (
	"sort"
	"time"
)

// Zone abstracts timezone offset lookup and wall-time resolution. It replaces
// *time.Location in the evaluator's internal resolution path so embedded
// VTIMEZONE definitions, fixed offsets, and vendored IANA data share one
// interface.
type Zone interface {
	// OffsetAt returns the UTC offset in seconds in effect at the given UTC
	// instant. It returns an error when the zone cannot authoritatively
	// determine the offset (for example before the first observance onset).
	OffsetAt(instant time.Time) (int, error)

	// CandidateOffsets returns the distinct UTC offsets in seconds that could
	// apply to the given local wall time. The caller verifies each candidate
	// by mapping back to local fields.
	CandidateOffsets(wall WallTime) ([]int, error)

	// WallAt returns the local wall time in this zone at the given UTC instant.
	WallAt(instant time.Time) (WallTime, error)

	// AbbreviationAt returns the zone abbreviation (for example EST, EDT) in
	// effect at the given UTC instant.
	AbbreviationAt(instant time.Time) (string, error)

	// Name returns the zone identifier for diagnostics.
	Name() string
}

// utcZone is the UTC zone with offset zero at all instants.
type utcZone struct{}

func (utcZone) OffsetAt(time.Time) (int, error) { return 0, nil }

func (utcZone) CandidateOffsets(WallTime) ([]int, error) { return []int{0}, nil }

func (utcZone) WallAt(instant time.Time) (WallTime, error) {
	return wallFromTime(instant.UTC(), FormUTC, ""), nil
}

func (utcZone) AbbreviationAt(time.Time) (string, error) { return "UTC", nil }

func (utcZone) Name() string { return "UTC" }

// fixedZoneAdapter wraps a constant UTC offset.
type fixedZoneAdapter struct {
	name   string
	offset int
}

func (z *fixedZoneAdapter) OffsetAt(time.Time) (int, error) { return z.offset, nil }

func (z *fixedZoneAdapter) CandidateOffsets(WallTime) ([]int, error) {
	return []int{z.offset}, nil
}

func (z *fixedZoneAdapter) WallAt(instant time.Time) (WallTime, error) {
	local := instant.UTC().Add(time.Duration(z.offset) * time.Second)
	return wallFromTime(local, FormZoned, z.name), nil
}

func (z *fixedZoneAdapter) AbbreviationAt(time.Time) (string, error) {
	return z.name, nil
}

func (z *fixedZoneAdapter) Name() string { return z.name }

// ianaZoneAdapter wraps a *time.Location loaded from the vendored IANA data.
type ianaZoneAdapter struct {
	location *time.Location
}

func (z *ianaZoneAdapter) OffsetAt(instant time.Time) (int, error) {
	_, offset := instant.In(z.location).Zone()
	return offset, nil
}

// CandidateOffsets samples the offset in effect at six-hour steps across a
// ±72h window around the wall time's naive UTC approximation and returns the
// distinct offsets seen, sorted. For the pinned vendored IANA data this
// sampling is exhaustive: the largest absolute offset is 15h56m08s (Asia/
// Manila LMT), so every candidate instant lies within ~16h of the naive
// approximation and every relevant offset regime intersects the window by
// >=56h; the shortest regime in the vendored data is ~95.7h (Africa/
// Freetown, September 1939), well above the six-hour step, so every such
// intersection contains a sample point. IANA updates must re-verify these
// extremes (see docs/time-handling.md §5.2). Callers verify each candidate
// by mapping back to local fields.
func (z *ianaZoneAdapter) CandidateOffsets(wall WallTime) ([]int, error) {
	naive := wall.Naive()
	seen := make(map[int]struct{})
	for hours := -72; hours <= 72; hours += 6 {
		sample := naive.Add(time.Duration(hours) * time.Hour)
		_, offset := sample.In(z.location).Zone()
		seen[offset] = struct{}{}
	}
	offsets := make([]int, 0, len(seen))
	for offset := range seen {
		offsets = append(offsets, offset)
	}
	sort.Ints(offsets)
	return offsets, nil
}

func (z *ianaZoneAdapter) WallAt(instant time.Time) (WallTime, error) {
	local := instant.In(z.location)
	return wallFromTime(local, FormZoned, z.location.String()), nil
}

func (z *ianaZoneAdapter) AbbreviationAt(instant time.Time) (string, error) {
	name, _ := instant.In(z.location).Zone()
	return name, nil
}

func (z *ianaZoneAdapter) Name() string { return z.location.String() }

// resolveWallWithZone resolves a wall time using the Zone interface. It
// verifies candidate offsets by mapping back to local fields, chooses the
// earliest instant in a fold, and applies the requested gap policy.
func resolveWallWithZone(wall WallTime, zone Zone, gap GapPolicy) (time.Time, error) {
	if !wall.valid() {
		return time.Time{}, invalidValuef("invalid wall time %s", wall.String())
	}
	if zone == nil {
		return time.Time{}, invalidValuef("nil zone for wall time %s", wall.String())
	}
	if gap != GapUsePreTransitionOffset && gap != GapReject {
		return time.Time{}, invalidValuef("unknown gap policy %d", gap)
	}
	naive := wall.Naive()
	offsets, err := zone.CandidateOffsets(wall)
	if err != nil {
		return time.Time{}, err
	}
	type candidate struct {
		instant time.Time
		delta   time.Duration
	}
	exact := make([]time.Time, 0, 2)
	var after *candidate
	coverageErr := false
	for _, offset := range offsets {
		instant := naive.Add(-time.Duration(offset) * time.Second).UTC()
		localWall, err := zone.WallAt(instant)
		if err != nil {
			// A candidate that maps outside the zone's covered interval is
			// not a valid mapping; skip it rather than aborting the whole
			// resolution. Other candidates may still map exactly.
			if StatusOf(err) == StatusZoneCoverage {
				coverageErr = true
				continue
			}
			return time.Time{}, err
		}
		delta := localWall.Naive().Sub(naive)
		if delta == 0 {
			exact = append(exact, instant)
		}
		if delta > 0 && (after == nil || delta < after.delta || delta == after.delta && instant.Before(after.instant)) {
			after = &candidate{instant: instant, delta: delta}
		}
	}
	if len(exact) != 0 {
		sort.Slice(exact, func(i, j int) bool { return exact[i].Before(exact[j]) })
		return exact[0], nil
	}
	if gap == GapReject {
		return time.Time{}, errNonexistentWallTime(wall)
	}
	if after != nil {
		return after.instant, nil
	}
	if coverageErr {
		return time.Time{}, &EvalError{
			Status: StatusZoneCoverage,
			TZID:   zone.Name(),
			Err:    errZoneCoverage(zone.Name(), naive),
		}
	}
	return time.Time{}, invalidValuef("cannot resolve wall time %s in zone %q", wall.String(), zone.Name())
}

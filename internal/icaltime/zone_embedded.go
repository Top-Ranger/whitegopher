package icaltime

import (
	"sort"
	"time"

	"github.com/emersion/go-ical"
)

// MaxZoneOnsets caps the number of generated onsets per embedded zone. It is
// aligned to MaxRecurrenceInstances as a starting point.
const MaxZoneOnsets = MaxRecurrenceInstances

// embeddedZone evaluates a VTIMEZONE's STANDARD/DAYLIGHT observances. It is
// scoped to one evaluator; equal TZID strings in different objects do not
// share transitional state.
type embeddedZone struct {
	tzid       string
	observances []*observanceDefinition
	onsets     []onset // sorted by UTC instant; nil until first use
	onsetsErr  error
	loaded     bool
}

// parseEmbeddedZone parses a VTIMEZONE component with one or more
// observances into an embeddedZone. A single fixed-offset observance (identical
// known TZOFFSETFROM and TZOFFSETTO, no RRULE/RDATE) is handled by the caller
// as a compatibility special case and does not reach here.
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

// loadOnsets lazily generates and caches the sorted onset list from all
// observances. Conflicting definitions for the same onset instant are invalid.
func (z *embeddedZone) loadOnsets() error {
	if z.loaded {
		return z.onsetsErr
	}
	z.loaded = true
	seen := make(map[time.Time]onset)
	for _, def := range z.observances {
		onsets, err := def.onsets(MaxZoneOnsets)
		if err != nil {
			z.onsetsErr = err
			return err
		}
		for _, o := range onsets {
			if existing, ok := seen[o.utc]; ok {
				if existing.offsetFrom != o.offsetFrom || existing.offsetTo != o.offsetTo {
					z.onsetsErr = invalidValuef("conflicting observance onsets at %s in zone %q", o.utc.Format(time.RFC3339), z.tzid)
					return z.onsetsErr
				}
				continue
			}
			seen[o.utc] = o
			if len(seen) > MaxZoneOnsets {
				z.onsetsErr = statusErrorf(StatusLimitExceeded, "zone %q onset count exceeds %d", z.tzid, MaxZoneOnsets)
				return z.onsetsErr
			}
		}
	}
	z.onsets = make([]onset, 0, len(seen))
	for _, o := range seen {
		z.onsets = append(z.onsets, o)
	}
	sort.Slice(z.onsets, func(i, j int) bool { return z.onsets[i].utc.Before(z.onsets[j].utc) })
	return nil
}

// OffsetAt returns the UTC offset in effect at the given instant. The offset
// comes from the latest onset at or before that instant. Before the first
// onset, a multi-observance zone does not define an offset and returns a
// typed zone-coverage error.
func (z *embeddedZone) OffsetAt(instant time.Time) (int, error) {
	if err := z.loadOnsets(); err != nil {
		return 0, err
	}
	if len(z.onsets) == 0 {
		return 0, statusErrorf(StatusZoneCoverage, "zone %q has no onsets", z.tzid)
	}
	idx := sort.Search(len(z.onsets), func(i int) bool {
		return z.onsets[i].utc.After(instant)
	})
	if idx == 0 {
		return 0, &EvalError{
			Status: StatusZoneCoverage,
			TZID:   z.tzid,
			Err:    errZoneCoverage(z.tzid, instant),
		}
	}
	return z.onsets[idx-1].offsetTo, nil
}

// CandidateOffsets returns the distinct offsets that could apply near the
// given wall time. It samples onsets around the approximate instant.
func (z *embeddedZone) CandidateOffsets(wall WallTime) ([]int, error) {
	if err := z.loadOnsets(); err != nil {
		return nil, err
	}
	if len(z.onsets) == 0 {
		return nil, statusErrorf(StatusZoneCoverage, "zone %q has no onsets", z.tzid)
	}
	// Sample offsets from onsets within a wide window around the requested
	// wall time to capture all candidates for fold/gap resolution.
	naive := wall.Naive()
	seen := make(map[int]struct{})
	for _, o := range z.onsets {
		// Include offsets from onsets within +/- 72 hours of the naive time
		// to cover fold/gap scenarios.
		approx := naive.Add(-time.Duration(o.offsetFrom) * time.Second)
		diff := approx.Sub(o.utc)
		if diff < -72*time.Hour || diff > 72*time.Hour {
			continue
		}
		seen[o.offsetFrom] = struct{}{}
		seen[o.offsetTo] = struct{}{}
	}
	if len(seen) == 0 {
		// Fall back to the offsets of the nearest onsets before and after.
		idx := sort.Search(len(z.onsets), func(i int) bool {
			return !z.onsets[i].utc.Before(naive)
		})
		if idx > 0 {
			seen[z.onsets[idx-1].offsetTo] = struct{}{}
		}
		if idx < len(z.onsets) {
			seen[z.onsets[idx].offsetFrom] = struct{}{}
			seen[z.onsets[idx].offsetTo] = struct{}{}
		}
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
	if err := z.loadOnsets(); err != nil {
		return "", err
	}
	idx := sort.Search(len(z.onsets), func(i int) bool {
		return z.onsets[i].utc.After(instant)
	})
	if idx == 0 {
		return "", &EvalError{
			Status: StatusZoneCoverage,
			TZID:   z.tzid,
			Err:    errZoneCoverage(z.tzid, instant),
		}
	}
	if name := z.onsets[idx-1].tzname; name != "" {
		return name, nil
	}
	return z.tzid, nil
}

func (z *embeddedZone) Name() string { return z.tzid }

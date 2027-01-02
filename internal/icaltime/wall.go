package icaltime

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

var ErrNonexistentWallTime = errors.New("icaltime: nonexistent wall time")

type GapPolicy uint8

const (
	GapUsePreTransitionOffset GapPolicy = iota
	GapReject
)

type wallCandidate struct {
	instant time.Time
	delta   time.Duration
}

func ResolveWall(wall WallTime, location *time.Location, gap GapPolicy) (time.Time, error) {
	if !wall.valid() {
		return time.Time{}, invalidValuef("invalid wall time %s", wall.String())
	}
	if location == nil {
		return time.Time{}, invalidValuef("nil location for wall time %s", wall.String())
	}
	if gap != GapUsePreTransitionOffset && gap != GapReject {
		return time.Time{}, invalidValuef("unknown gap policy %d", gap)
	}
	naive := wall.Naive()
	offsets := make(map[int]struct{})
	for hours := -72; hours <= 72; hours += 6 {
		sample := naive.Add(time.Duration(hours) * time.Hour)
		_, offset := sample.In(location).Zone()
		offsets[offset] = struct{}{}
	}
	exact := make([]time.Time, 0, 2)
	var after *wallCandidate
	for offset := range offsets {
		instant := naive.Add(-time.Duration(offset) * time.Second).In(location)
		localNaive := wallFromTime(instant, FormFloating, "").Naive()
		delta := localNaive.Sub(naive)
		if delta == 0 {
			exact = append(exact, instant)
		}
		if delta > 0 && (after == nil || delta < after.delta || delta == after.delta && instant.Before(after.instant)) {
			after = &wallCandidate{instant: instant, delta: delta}
		}
	}
	if len(exact) != 0 {
		sort.Slice(exact, func(i, j int) bool { return exact[i].Before(exact[j]) })
		return exact[0], nil
	}
	if gap == GapReject {
		return time.Time{}, fmt.Errorf("%w: %s", ErrNonexistentWallTime, wall.String())
	}
	if after != nil {
		return after.instant, nil
	}
	return time.Time{}, fmt.Errorf("icaltime: cannot resolve wall time %s in location %q", wall.String(), location.String())
}

package icaltime

import "errors"

// ErrNonexistentWallTime marks a local wall time that does not occur in the
// zone (a gap). Recurrence expansion rejects such instances under GapReject.
var ErrNonexistentWallTime = errors.New("icaltime: nonexistent wall time")

// GapPolicy selects how a nonexistent local wall time is resolved.
type GapPolicy uint8

const (
	// GapUsePreTransitionOffset maps a gap wall time using the offset in
	// effect before the transition.
	GapUsePreTransitionOffset GapPolicy = iota
	// GapReject reports a gap wall time as nonexistent (ErrNonexistentWallTime).
	GapReject
)

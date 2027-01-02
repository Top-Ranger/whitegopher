package icaltime

import (
	"errors"
	"fmt"
	"time"
)

type Status string

const (
	StatusResolved      Status = "resolved"
	StatusInvalidValue  Status = "invalid-value"
	StatusUnknownZone   Status = "unknown-zone"
	StatusUnsupported   Status = "unsupported"
	StatusLimitExceeded Status = "limit-exceeded"
	StatusZoneCoverage  Status = "zone-coverage"
	StatusError         Status = "error"
)

// AllStatuses lists every defined Status. It must be updated whenever a new
// status is introduced so that consumers (filter fail-open classification,
// metrics labels) can be audited for deliberate handling; see the
// status-classification guard test in internal/dav.
var AllStatuses = []Status{
	StatusResolved,
	StatusInvalidValue,
	StatusUnknownZone,
	StatusUnsupported,
	StatusLimitExceeded,
	StatusZoneCoverage,
	StatusError,
}

type Result struct {
	Instances []Instance
	Status    Status
	Err       error
}

func (r Result) Complete() bool {
	return r.Status == StatusResolved
}

type EvalError struct {
	Status Status
	TZID   string
	Err    error
}

func (e *EvalError) Error() string {
	message := "icaltime: " + string(e.Status)
	if e.TZID != "" {
		message += fmt.Sprintf(" for TZID %q", e.TZID)
	}
	if e.Err != nil {
		message += ": " + e.Err.Error()
	}
	return message
}

func (e *EvalError) Unwrap() error {
	return e.Err
}

func StatusOf(err error) Status {
	if err == nil {
		return StatusResolved
	}
	var evalErr *EvalError
	if errors.As(err, &evalErr) {
		return evalErr.Status
	}
	return StatusError
}

func statusErrorf(status Status, format string, args ...any) *EvalError {
	return &EvalError{Status: status, Err: fmt.Errorf(format, args...)}
}

func invalidValuef(format string, args ...any) *EvalError {
	return statusErrorf(StatusInvalidValue, format, args...)
}

func unknownZonef(tzid, format string, args ...any) *EvalError {
	return &EvalError{Status: StatusUnknownZone, TZID: tzid, Err: fmt.Errorf(format, args...)}
}

func errZoneCoverage(tzid string, instant time.Time) error {
	return fmt.Errorf("zone %q does not define an offset at %s", tzid, instant.Format(time.RFC3339))
}

func errNonexistentWallTime(wall WallTime) error {
	return fmt.Errorf("%w: %s", ErrNonexistentWallTime, wall.String())
}

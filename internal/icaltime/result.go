package icaltime

import (
	"errors"
	"fmt"
)

type Status string

const (
	StatusResolved      Status = "resolved"
	StatusInvalidValue  Status = "invalid-value"
	StatusUnknownZone   Status = "unknown-zone"
	StatusUnsupported   Status = "unsupported"
	StatusLimitExceeded Status = "limit-exceeded"
	StatusError         Status = "error"
)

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

func invalidValuef(format string, args ...any) *EvalError {
	return &EvalError{Status: StatusInvalidValue, Err: fmt.Errorf(format, args...)}
}

func unknownZonef(tzid, format string, args ...any) *EvalError {
	return &EvalError{Status: StatusUnknownZone, TZID: tzid, Err: fmt.Errorf(format, args...)}
}

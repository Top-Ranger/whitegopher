package store

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func deadlockErr() error {
	return &mysql.MySQLError{Number: 1213, Message: "Deadlock found when trying to get lock; try restarting transaction"}
}

func TestIsDeadlock(t *testing.T) {
	for _, n := range []uint16{1213, 1205} {
		if !isDeadlock(&mysql.MySQLError{Number: n}) {
			t.Errorf("mysql error %d should be retryable", n)
		}
	}
	// Errors stay retryable through wrapping, as returned by the store layer.
	if !isDeadlock(fmt.Errorf("put object: %w", deadlockErr())) {
		t.Error("wrapped deadlock should be retryable")
	}
	for _, n := range []uint16{1062, 1452, 1} {
		if isDeadlock(&mysql.MySQLError{Number: n}) {
			t.Errorf("mysql error %d should not be retryable", n)
		}
	}
	if isDeadlock(errors.New("boom")) || isDeadlock(nil) {
		t.Error("non-mysql errors must not be retryable")
	}
}

func TestRetryDeadlockSucceedsAfterTransientFailures(t *testing.T) {
	calls := 0
	err := retryDeadlock(func() error {
		calls++
		if calls <= 2 {
			return deadlockErr()
		}
		return nil
	})
	if err != nil {
		t.Fatalf("err=%v, want nil", err)
	}
	if calls != 3 {
		t.Fatalf("calls=%d, want 3", calls)
	}
}

func TestRetryDeadlockGivesUpAfterBoundedAttempts(t *testing.T) {
	calls := 0
	err := retryDeadlock(func() error {
		calls++
		return deadlockErr()
	})
	if !isDeadlock(err) {
		t.Fatalf("err=%v, want the deadlock error to surface", err)
	}
	if calls != deadlockRetries+1 {
		t.Fatalf("calls=%d, want %d (initial attempt + %d retries)", calls, deadlockRetries+1, deadlockRetries)
	}
}

func TestRetryDeadlockDoesNotRetryOtherErrors(t *testing.T) {
	calls := 0
	sentinel := errors.New("boom")
	err := retryDeadlock(func() error {
		calls++
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("err=%v, want boom", err)
	}
	if calls != 1 {
		t.Fatalf("calls=%d, want 1", calls)
	}
}

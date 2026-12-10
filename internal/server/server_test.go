package server

import (
	"context"
	"testing"
	"time"

	"github.com/Top-Ranger/whitegopher/internal/config"
	"github.com/Top-Ranger/whitegopher/internal/sharing"
	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestPruneInboxRunsOnce(t *testing.T) {
	st := storetest.New(t)
	// Create a user and an inbox collection to have something to prune.
	uid, err := st.CreateUser(store.User{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := st.Inbox(uid)
	if err != nil {
		t.Fatal(err)
	}
	// Put an object in the inbox and age it.
	if _, err := st.PutObject(store.Object{
		CollectionID: inbox.ID, URI: "old.ics", UID: "old", ETag: "e",
		Data: []byte("x"), Component: "VEVENT",
	}, store.PutCond{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE objects SET updated_at = NOW() - INTERVAL 100 DAY WHERE uri = 'old.ics'`); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		pruneInbox(ctx, st, 90)
		close(done)
	}()
	// Give it a moment to run the first iteration, then cancel.
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pruneInbox did not stop after context cancel")
	}

	// The old object should be pruned.
	if _, err := st.GetObject(inbox.ID, "old.ics"); err == nil {
		t.Fatal("old inbox item should have been pruned")
	}
}

func TestPruneInboxContextCancel(t *testing.T) {
	st := storetest.New(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately
	done := make(chan struct{})
	go func() {
		pruneInbox(ctx, st, 90)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("pruneInbox did not stop after immediate cancel")
	}
}

func TestMaintainSharesContextCancel(t *testing.T) {
	st := storetest.New(t)
	shares := &sharing.Service{Store: st, BasePath: "/dav"}
	sc := config.Sharing{
		PendingExpiryDays:         30,
		DeclinedRetentionDays:     30,
		NotificationRetentionDays: 30,
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		maintainShares(ctx, st, shares, sc)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("maintainShares did not stop after immediate cancel")
	}
}

func TestMaintainSharesRunsOnce(t *testing.T) {
	st := storetest.New(t)
	shares := &sharing.Service{Store: st, BasePath: "/dav"}
	sc := config.Sharing{
		PendingExpiryDays:         30,
		DeclinedRetentionDays:     30,
		NotificationRetentionDays: 30,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		maintainShares(ctx, st, shares, sc)
		close(done)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("maintainShares did not stop after cancel")
	}
}

func TestMaintainSharesZeroDays(t *testing.T) {
	st := storetest.New(t)
	shares := &sharing.Service{Store: st, BasePath: "/dav"}
	// All zero: the loop should still run but do nothing, then wait.
	sc := config.Sharing{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		maintainShares(ctx, st, shares, sc)
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("maintainShares did not stop")
	}
}

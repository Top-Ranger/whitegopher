package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Top-Ranger/whitegopher/internal/store"
	"github.com/Top-Ranger/whitegopher/internal/storetest"
)

func TestLookupUserNotFound(t *testing.T) {
	st := storetest.New(t)
	_, err := lookupUser(st, "nobody")
	if err == nil {
		t.Fatal("expected error for missing user")
	}
	if !strings.Contains(err.Error(), "no such user") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLookupUserFound(t *testing.T) {
	st := storetest.New(t)
	if _, err := st.CreateUser(store.User{Username: "alice"}); err != nil {
		t.Fatal(err)
	}
	u, err := lookupUser(st, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "alice" {
		t.Fatalf("got %q", u.Username)
	}
}

func TestLastAdminNotAdmin(t *testing.T) {
	st := storetest.New(t)
	id, _ := st.CreateUser(store.User{Username: "bob"})
	u, _ := st.UserByName("bob")
	last, err := lastAdmin(st, u)
	if err != nil {
		t.Fatal(err)
	}
	if last {
		t.Fatal("non-admin reported as last admin")
	}
	_ = id
}

func TestLastAdminSoleAdmin(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	u, _ := st.UserByName("admin1")
	last, err := lastAdmin(st, u)
	if err != nil {
		t.Fatal(err)
	}
	if !last {
		t.Fatal("sole admin not reported as last")
	}
}

func TestLastAdminMultipleAdmins(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	st.CreateUser(store.User{Username: "admin2", IsAdmin: true})
	u, _ := st.UserByName("admin1")
	last, err := lastAdmin(st, u)
	if err != nil {
		t.Fatal(err)
	}
	if last {
		t.Fatal("one of two admins reported as last")
	}
}

func TestListUsersNoArgs(t *testing.T) {
	st := storetest.New(t)
	// list-users with extra args should error.
	err := listUsers(st, []string{"extra"})
	if err == nil {
		t.Fatal("expected error for extra args")
	}
}

func TestListUsersEmpty(t *testing.T) {
	st := storetest.New(t)
	err := listUsers(st, []string{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestListUsersWithUsers(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice", Email: "alice@example.com", IsAdmin: true})
	st.CreateUser(store.User{Username: "bob"})
	err := listUsers(st, []string{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSetPasswordNoArgs(t *testing.T) {
	st := storetest.New(t)
	err := setPassword(st, []string{})
	if err == nil {
		t.Fatal("expected error for no args")
	}
}

func TestSetPasswordUserNotFound(t *testing.T) {
	st := storetest.New(t)
	err := setPassword(st, []string{"nobody"})
	if err == nil {
		t.Fatal("expected error for missing user")
	}
	if !strings.Contains(err.Error(), "no such user") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSetAdminNoArgs(t *testing.T) {
	st := storetest.New(t)
	err := setAdmin(st, []string{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestSetAdminUserNotFound(t *testing.T) {
	st := storetest.New(t)
	err := setAdmin(st, []string{"nobody"})
	if err == nil || !strings.Contains(err.Error(), "no such user") {
		t.Fatalf("unexpected: %v", err)
	}
}

func TestSetAdminGrant(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	st.CreateUser(store.User{Username: "bob"})
	err := setAdmin(st, []string{"bob"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := st.UserByName("bob")
	if !u.IsAdmin {
		t.Fatal("bob should be admin now")
	}
}

func TestSetAdminRevokeLastAdmin(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	err := setAdmin(st, []string{"-off", "admin1"})
	if err == nil {
		t.Fatal("expected error revoking last admin")
	}
	if !strings.Contains(err.Error(), "at least one administrator") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSetAdminRevokeNonLastAdmin(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	st.CreateUser(store.User{Username: "admin2", IsAdmin: true})
	err := setAdmin(st, []string{"-off", "admin2"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := st.UserByName("admin2")
	if u.IsAdmin {
		t.Fatal("admin2 should no longer be admin")
	}
}

func TestRemoveTOTPNoArgs(t *testing.T) {
	st := storetest.New(t)
	err := removeTOTP(st, []string{})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestRemoveTOTPUserNotFound(t *testing.T) {
	st := storetest.New(t)
	err := removeTOTP(st, []string{"nobody"})
	if err == nil || !strings.Contains(err.Error(), "no such user") {
		t.Fatalf("unexpected: %v", err)
	}
}

func TestRemoveTOTPNoTOTP(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	err := removeTOTP(st, []string{"alice"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeleteUserNoYes(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "alice"})
	err := deleteUser(st, []string{"alice"})
	if err == nil {
		t.Fatal("expected refusal without -yes")
	}
	if !strings.Contains(err.Error(), "refusing to delete") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteUserNotFound(t *testing.T) {
	st := storetest.New(t)
	err := deleteUser(st, []string{"-yes", "nobody"})
	if err == nil || !strings.Contains(err.Error(), "no such user") {
		t.Fatalf("unexpected: %v", err)
	}
}

func TestDeleteUserLastAdmin(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	err := deleteUser(st, []string{"-yes", "admin1"})
	if err == nil {
		t.Fatal("expected error deleting last admin")
	}
	if !strings.Contains(err.Error(), "at least one administrator") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteUserSuccess(t *testing.T) {
	st := storetest.New(t)
	st.CreateUser(store.User{Username: "admin1", IsAdmin: true})
	st.CreateUser(store.User{Username: "bob"})
	err := deleteUser(st, []string{"-yes", "bob"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.UserByName("bob")
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("bob should be deleted: %v", err)
	}
}

func TestDeleteUserNoArgs(t *testing.T) {
	st := storetest.New(t)
	err := deleteUser(st, []string{})
	if err == nil {
		t.Fatal("expected error for no args")
	}
}

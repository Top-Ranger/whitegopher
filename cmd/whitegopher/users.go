package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/Top-Ranger/whitegopher/internal/auth"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

// lookupUser fetches a user by name with a CLI-friendly not-found error.
func lookupUser(st *store.Store, name string) (store.User, error) {
	u, err := st.UserByName(name)
	if errors.Is(err, store.ErrNotFound) {
		return u, fmt.Errorf("no such user %q", name)
	}
	return u, err
}

// lastAdmin reports whether u is the only administrator.
func lastAdmin(st *store.Store, u store.User) (bool, error) {
	if !u.IsAdmin {
		return false, nil
	}
	n, err := st.CountAdmins()
	return n <= 1, err
}

func listUsers(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("list-users", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: list-users")
	}
	us, err := st.ListUsers()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "USERNAME\tEMAIL\tADMIN\t2FA")
	for _, u := range us {
		fmt.Fprintf(w, "%s\t%s\t%t\t%t\n", u.Username, u.Email, u.IsAdmin, u.TOTPEnabled)
	}
	return w.Flush()
}

func setPassword(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("set-password", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: set-password USER (password is prompted for, or read from stdin)")
	}
	u, err := lookupUser(st, fs.Arg(0))
	if err != nil {
		return err
	}
	pw, err := readPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	// SetCredentials also drops an imported HA1 and ends the user's sessions.
	if err := st.SetCredentials(u.ID, hash); err != nil {
		return err
	}
	fmt.Printf("password changed for %q; all their sessions were ended\n", u.Username)
	return nil
}

func setAdmin(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("set-admin", flag.ContinueOnError)
	off := fs.Bool("off", false, "remove administrator rights instead of granting them")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: set-admin [-off] USER")
	}
	u, err := lookupUser(st, fs.Arg(0))
	if err != nil {
		return err
	}
	want := !*off
	if u.IsAdmin && !want {
		last, err := lastAdmin(st, u)
		if err != nil {
			return err
		}
		if last {
			return fmt.Errorf("at least one administrator is required; make another user an admin first")
		}
	}
	u.IsAdmin = want
	if err := st.UpdateUser(u); err != nil {
		return err
	}
	if want {
		fmt.Printf("%q is now an administrator\n", u.Username)
	} else {
		fmt.Printf("%q is no longer an administrator\n", u.Username)
	}
	return nil
}

func removeTOTP(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("remove-totp", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: remove-totp USER")
	}
	u, err := lookupUser(st, fs.Arg(0))
	if err != nil {
		return err
	}
	if err := st.DisableTOTP(u.ID); err != nil {
		return err
	}
	if u.TOTPEnabled {
		fmt.Printf("two-factor removed from %q (secret and recovery codes deleted)\n", u.Username)
	} else {
		fmt.Printf("%q has no two-factor set up\n", u.Username)
	}
	return nil
}

func deleteUser(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("delete-user", flag.ContinueOnError)
	yes := fs.Bool("yes", false, "confirm the deletion")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: delete-user -yes USER")
	}
	name := fs.Arg(0)
	if !*yes {
		return fmt.Errorf("refusing to delete %q without -yes: this removes the account and all its calendars, contacts and other data", name)
	}
	u, err := lookupUser(st, name)
	if err != nil {
		return err
	}
	last, err := lastAdmin(st, u)
	if err != nil {
		return err
	}
	if last {
		return fmt.Errorf("at least one administrator is required; make another user an admin first")
	}
	if err := st.DeleteUser(u.ID); err != nil {
		return err
	}
	fmt.Printf("deleted user %q and all their data\n", u.Username)
	return nil
}

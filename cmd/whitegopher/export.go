package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Top-Ranger/whitegopher/internal/exporter"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func exportUsers(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	out := fs.String("o", "", `output file (default "<user>-export.zip" for one user, "whitegopher-export.zip" for several; "-" writes the ZIP to stdout)`)
	withSecrets := fs.Bool("with-secrets", false, "write real credentials and tokens into export.json (server-to-server transfer only; never use for a GDPR data export)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: export [-o FILE] [-with-secrets] USER [USER...]")
	}
	ids := make([]int64, 0, fs.NArg())
	names := make([]string, 0, fs.NArg())
	for _, name := range fs.Args() {
		u, err := st.UserByName(name)
		if err != nil {
			return err
		}
		ids = append(ids, u.ID)
		names = append(names, u.Username)
	}
	path := *out
	if path == "" {
		if len(ids) == 1 {
			path = names[0] + "-export.zip"
		} else {
			path = "whitegopher-export.zip"
		}
	}
	var w io.Writer = os.Stdout
	var f *os.File
	if path != "-" {
		// 0600: the archive holds personal data and, with -with-secrets,
		// credentials. Assign the outer f so the Close below is checked.
		var err error
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		// An existing file keeps its mode on open; tighten it too.
		if err := f.Chmod(0o600); err != nil {
			f.Close()
			return err
		}
		defer f.Close()
		w = f
	}
	res, err := exporter.ExportUsers(st, ids, w, exporter.Options{WithSecrets: *withSecrets})
	if err != nil {
		return err
	}
	if f != nil {
		if err := f.Close(); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "users %d, calendars %d, address books %d, objects %d -> %s\n",
		res.Users, res.Calendars, res.AddressBooks, res.Objects, path)
	return nil
}

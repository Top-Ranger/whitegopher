package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Top-Ranger/whitegopher/internal/exporter"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func exportUser(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	out := fs.String("o", "", `output file (default "<user>-export.zip"; "-" writes the ZIP to stdout)`)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: export [-o FILE] USER")
	}
	u, err := st.UserByName(fs.Arg(0))
	if err != nil {
		return err
	}
	path := *out
	if path == "" {
		path = u.Username + "-export.zip"
	}
	var w io.Writer = os.Stdout
	var f *os.File
	if path != "-" {
		f, err = os.Create(path)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	res, err := exporter.Export(st, u.ID, w)
	if err != nil {
		return err
	}
	if f != nil {
		if err := f.Close(); err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "calendars %d, address books %d, objects %d -> %s\n",
		res.Calendars, res.AddressBooks, res.Objects, path)
	return nil
}

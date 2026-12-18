package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Top-Ranger/whitegopher/internal/importer"
	"github.com/Top-Ranger/whitegopher/internal/store"
)

func importTree(st *store.Store, args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	dry := fs.Bool("dry-run", false, "read and validate only; write nothing")
	maxMiB := fs.Int64("max-decompressed-mib", importer.DefaultMaxDecompressedBytes>>20, "maximum total decompressed size of a ZIP archive in MiB")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: import [-dry-run] [-max-decompressed-mib N] DIR|FILE.zip")
	}
	if *maxMiB <= 0 || *maxMiB > int64(^uint64(0)>>1)>>20 {
		return fmt.Errorf("invalid decompressed-size limit %d MiB", *maxMiB)
	}
	res, err := importer.Import(fs.Arg(0), st, importer.Options{DryRun: *dry, MaxDecompressedBytes: *maxMiB << 20})
	for _, w := range res.Warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	fmt.Printf("users %d, calendars %d, events %d, address books %d, cards %d (dry-run: %v)\n",
		res.Users, res.Calendars, res.Events, res.AddressBooks, res.Cards, *dry)
	return err
}

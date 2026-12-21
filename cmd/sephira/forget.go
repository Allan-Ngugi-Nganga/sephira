package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// runForget removes one episode or fact from the local database. The content
// goes; a content-free tombstone and an audit row ("forget") stay, so the
// deletion travels with the next `sephira sync`.
func runForget(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("forget", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || strings.TrimSpace(fs.Arg(0)) == "" {
		return fmt.Errorf("usage: sephira forget <episode-id|fact-id> [-db path]")
	}
	id := strings.TrimSpace(fs.Arg(0))
	path := *dbPath
	if path == "" {
		var err error
		path, err = store.DefaultPath()
		if err != nil {
			return fmt.Errorf("db path: %w", err)
		}
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	kind, found, err := st.Forget(ctx, id, "cli")
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("no episode or fact with id %q", id)
	}
	fmt.Fprintf(out, "forgot %s %s — content removed; audit row and tombstone recorded\n", kind, id)
	return nil
}

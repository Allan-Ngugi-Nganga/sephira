package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// runBoundary manages negative-context boundaries (what agents must never say):
//
//	sephira boundary add "<rule>" [-scope identity|work|voice|preferences|projects] [-db path]
//	sephira boundary list [-db path]
//	sephira boundary remove <id> [-db path]
//
// Flags are accepted anywhere so "<rule>" can be followed by -scope.
func runBoundary(ctx context.Context, args []string, out io.Writer) error {
	const use = `usage: sephira boundary add "<rule>" [-scope s] | list | remove <id> [-db path]`
	dbPath, scope := "", ""
	rest := []string{}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-db", "--db":
			if i+1 >= len(args) {
				return fmt.Errorf("-db needs a path")
			}
			i++
			dbPath = args[i]
		case "-scope", "--scope":
			if i+1 >= len(args) {
				return fmt.Errorf("-scope needs a value")
			}
			i++
			scope = args[i]
		default:
			rest = append(rest, args[i])
		}
	}
	if len(rest) == 0 {
		return fmt.Errorf("%s", use)
	}
	path := dbPath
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
	switch rest[0] {
	case "add":
		if len(rest) < 2 {
			return fmt.Errorf(`usage: sephira boundary add "<rule>" [-scope s]`)
		}
		rule := strings.Join(rest[1:], " ")
		b, err := st.AddBoundary(ctx, store.Boundary{Rule: rule, Scope: scope})
		if err != nil {
			return err
		}
		applies := "all scopes"
		if b.Scope != "" {
			applies = b.Scope
		}
		fmt.Fprintf(out, "added %s (%s)\n  %s\n", b.ID, applies, b.Rule)
	case "list":
		bs, err := st.ListBoundaries(ctx, true)
		if err != nil {
			return err
		}
		if len(bs) == 0 {
			fmt.Fprintln(out, "no boundaries")
			return nil
		}
		for _, b := range bs {
			status := "active"
			if b.RevokedAt != "" {
				status = "revoked"
			}
			s := b.Scope
			if s == "" {
				s = "all"
			}
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n", b.ID, status, s, b.Rule)
		}
	case "remove":
		if len(rest) != 2 {
			return fmt.Errorf("usage: sephira boundary remove <id>")
		}
		id := rest[1]
		removed, err := st.RevokeBoundary(ctx, id)
		if err != nil {
			return err
		}
		if removed {
			fmt.Fprintf(out, "removed %s\n", id)
			return nil
		}
		b, err := st.GetBoundary(ctx, id)
		if err != nil {
			return fmt.Errorf("boundary %q not found", id)
		}
		fmt.Fprintf(out, "boundary %s was already removed at %s\n", b.ID, b.RevokedAt)
	default:
		return fmt.Errorf("unknown boundary command %q (want add, list or remove)", rest[0])
	}
	return nil
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// runGrants lists OAuth grants or revokes one:
//
//	sephira grants [-db path] [list]
//	sephira grants [-db path] revoke <grant id>
func runGrants(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("grants", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) > 0 && rest[0] != "list" && rest[0] != "revoke" {
		return fmt.Errorf("unknown grants command %q (want list or revoke)", rest[0])
	}
	if len(rest) > 0 && rest[0] == "revoke" && len(rest) != 2 {
		return fmt.Errorf("usage: sephira grants revoke <grant id>")
	}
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
	if len(rest) == 2 && rest[0] == "revoke" {
		id := strings.TrimSpace(rest[1])
		revoked, err := st.RevokeGrant(ctx, id)
		if err != nil {
			return err
		}
		if revoked {
			fmt.Fprintf(out, "revoked %s\n", id)
			return nil
		}
		g, err := st.GetGrant(ctx, id)
		if err != nil {
			return fmt.Errorf("grant %q not found", id)
		}
		fmt.Fprintf(out, "grant %s was already revoked at %s\n", g.ID, g.RevokedAt)
		return nil
	}
	grants, err := st.ListGrants(ctx)
	if err != nil {
		return err
	}
	if len(grants) == 0 {
		fmt.Fprintln(out, "no grants")
		return nil
	}
	for _, g := range grants {
		status := "active"
		if g.RevokedAt != "" {
			status = "revoked " + g.RevokedAt
		}
		fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\t%s\n", g.ID, status, g.Scopes, g.Label, g.ClientID, g.CreatedAt)
	}
	return nil
}

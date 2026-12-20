package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func runReview(ctx context.Context, args []string, out io.Writer) error {
	path := ""
	pos := []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-db" || a == "--db":
			if i+1 >= len(args) {
				return errors.New("-db requires a path")
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(a, "-db="):
			path = strings.TrimPrefix(a, "-db=")
		case strings.HasPrefix(a, "--db="):
			path = strings.TrimPrefix(a, "--db=")
		default:
			pos = append(pos, a)
		}
	}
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

	if len(pos) == 0 {
		props, err := st.ListProposals(ctx, store.ProposalPending)
		if err != nil {
			return err
		}
		if len(props) == 0 {
			fmt.Fprintln(out, "no pending proposals")
			return nil
		}
		for _, p := range props {
			fmt.Fprintf(out, "%s\t%s\t%s\n", p.ID, p.Scope, p.Claim)
		}
		return nil
	}
	action := pos[0]
	if action != "accept" && action != "reject" {
		return fmt.Errorf("unknown review action %q (want accept or reject)", action)
	}
	if len(pos) != 2 {
		return fmt.Errorf("usage: sephira review [accept <id> | reject <id>]")
	}
	id := pos[1]
	switch action {
	case "accept":
		fact, err := st.AcceptProposal(ctx, id)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "accepted %s as %s\n", id, fact.ID)
	case "reject":
		if err := st.RejectProposal(ctx, id); err != nil {
			return err
		}
		fmt.Fprintf(out, "rejected %s\n", id)
	}
	return nil
}

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// searchSnippetMaxRunes matches the snippet cap used by the search_memory MCP
// tool so the CLI and the tool show the same text for a hit.
const (
	searchSnippetMaxRunes = 500
	searchMaxQueryRunes   = 200
)

func runSearch(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	limit := fs.Int("limit", 10, "maximum number of hits")
	asJSON := fs.Bool("json", false, "output hits as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if query == "" {
		return errors.New("usage: sephira search [-db path] [-limit n] [-json] <query>")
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
	return searchAndPrint(ctx, st, query, *limit, *asJSON, out)
}

// searchAndPrint runs the search, appends the audit row and writes the hits.
// It mirrors the search_memory handler's audit fields.
func searchAndPrint(ctx context.Context, st *store.Store, query string, limit int, asJSON bool, out io.Writer) error {
	if n := utf8.RuneCountInString(query); n < 1 || n > searchMaxQueryRunes {
		return fmt.Errorf("query must be between 1 and %d characters", searchMaxQueryRunes)
	}
	hits, _, err := st.Search(ctx, query, limit, time.Time{}, time.Time{}, nil)
	if err != nil {
		return err
	}
	for i := range hits {
		hits[i].Text = capSearchRunes(hits[i].Text, searchSnippetMaxRunes)
	}
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(hits); err != nil {
			return err
		}
	} else if len(hits) == 0 {
		fmt.Fprintln(out, "no matches")
	} else {
		for _, h := range hits {
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\n%s\n\n", h.EpisodeID, h.TS, h.Source, h.Role, h.Text)
		}
	}
	resultIDs := make([]string, 0, len(hits))
	for _, h := range hits {
		resultIDs = append(resultIDs, h.EpisodeID)
	}
	qsum := sha256.Sum256([]byte(query))
	if err := st.AppendAudit(ctx, store.AuditEntry{
		Actor:       "cli",
		Action:      "search",
		Scope:       "",
		QueryHash:   hex.EncodeToString(qsum[:]),
		ResultIDs:   resultIDs,
		ResultCount: len(resultIDs),
	}); err != nil {
		return fmt.Errorf("audit search: %w", err)
	}
	return nil
}

func capSearchRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

type syncCount struct {
	Received int `json:"received"`
	Imported int `json:"imported"`
	Existing int `json:"existing"`
}

type syncDeleted struct {
	Received int `json:"received"`
	Deleted  int `json:"deleted"`
}

type syncSummary struct {
	Episodes   syncCount   `json:"episodes"`
	Facts      syncCount   `json:"facts"`
	Boundaries syncCount   `json:"boundaries"`
	Deleted    syncDeleted `json:"deleted"`
}

func (t *syncSummary) add(s syncSummary) {
	t.Episodes.Received += s.Episodes.Received
	t.Episodes.Imported += s.Episodes.Imported
	t.Episodes.Existing += s.Episodes.Existing
	t.Facts.Received += s.Facts.Received
	t.Facts.Imported += s.Facts.Imported
	t.Facts.Existing += s.Facts.Existing
	t.Boundaries.Received += s.Boundaries.Received
	t.Boundaries.Imported += s.Boundaries.Imported
	t.Boundaries.Existing += s.Boundaries.Existing
	t.Deleted.Received += s.Deleted.Received
	t.Deleted.Deleted += s.Deleted.Deleted
}

// runSync pushes episodes, active facts, boundaries and deletion tombstones
// from the local database to a hosted Sephira account (POST /v1/import, bearer
// token with `sync`).
func runSync(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := fs.String("server", "", "base URL of the hosted Sephira, e.g. https://memory.example")
	dbPath := fs.String("db", "", "local database path (default store.DefaultPath)")
	tokenFile := fs.String("token-file", "", "file holding an access token with the sync scope (default $SEPHIRA_TOKEN)")
	batch := fs.Int("batch", 500, "items per request")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*server) == "" {
		return fmt.Errorf("-server is required (for example https://memory.example)")
	}
	u, err := url.Parse(strings.TrimSpace(*server))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("-server must be an http or https URL")
	}
	serverURL := strings.TrimRight(u.String(), "/")
	token := strings.TrimSpace(os.Getenv("SEPHIRA_TOKEN"))
	if *tokenFile != "" {
		b, rerr := os.ReadFile(*tokenFile)
		if rerr != nil {
			return fmt.Errorf("read token file: %w", rerr)
		}
		token = strings.TrimSpace(string(b))
	}
	if token == "" {
		return fmt.Errorf("an access token is required: set SEPHIRA_TOKEN or pass -token-file")
	}
	path := *dbPath
	if path == "" {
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
	episodes, err := st.AllEpisodes(ctx)
	if err != nil {
		return err
	}
	facts, err := st.ListFacts(ctx, "", 0)
	if err != nil {
		return err
	}
	boundaries, err := st.ListBoundaries(ctx, false)
	if err != nil {
		return err
	}
	tombstones, err := st.ListTombstones(ctx)
	if err != nil {
		return err
	}
	if *batch <= 0 {
		*batch = 500
	}
	client := &http.Client{Timeout: 120 * time.Second}
	send := func(payload any) (syncSummary, error) {
		var sum syncSummary
		body, merr := json.Marshal(payload)
		if merr != nil {
			return sum, merr
		}
		req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/v1/import", bytes.NewReader(body))
		if rerr != nil {
			return sum, rerr
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, derr := client.Do(req)
		if derr != nil {
			return sum, fmt.Errorf("contact %s: %w", serverURL, derr)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode != http.StatusOK {
			return sum, fmt.Errorf("server returned %s: %s", resp.Status, strings.TrimSpace(string(b)))
		}
		if err := json.Unmarshal(b, &sum); err != nil {
			return sum, fmt.Errorf("decode response: %w", err)
		}
		return sum, nil
	}
	var total syncSummary
	for i := 0; i < len(episodes); i += *batch {
		end := min(i+*batch, len(episodes))
		sum, err := send(map[string]any{"episodes": episodes[i:end]})
		if err != nil {
			return err
		}
		total.add(sum)
	}
	for i := 0; i < len(facts); i += *batch {
		end := min(i+*batch, len(facts))
		sum, err := send(map[string]any{"facts": facts[i:end]})
		if err != nil {
			return err
		}
		total.add(sum)
	}
	for i := 0; i < len(boundaries); i += *batch {
		end := min(i+*batch, len(boundaries))
		sum, err := send(map[string]any{"boundaries": boundaries[i:end]})
		if err != nil {
			return err
		}
		total.add(sum)
	}
	for i := 0; i < len(tombstones); i += *batch {
		end := min(i+*batch, len(tombstones))
		sum, err := send(map[string]any{"deleted": tombstones[i:end]})
		if err != nil {
			return err
		}
		total.add(sum)
	}
	fmt.Fprintf(out, "synced %d/%d episodes, %d/%d facts, %d/%d boundaries, %d/%d deleted (%d already present) to %s\n",
		total.Episodes.Imported, total.Episodes.Received,
		total.Facts.Imported, total.Facts.Received,
		total.Boundaries.Imported, total.Boundaries.Received,
		total.Deleted.Deleted, total.Deleted.Received,
		total.Episodes.Existing+total.Facts.Existing+total.Boundaries.Existing, serverURL)
	return nil
}

package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/embed"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func runIndex(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("index", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	batch := fs.Int("batch", 32, "episodes embedded per batch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *batch <= 0 {
		return fmt.Errorf("batch must be positive")
	}
	embedder := embed.FromEnv()
	if embedder == nil {
		return fmt.Errorf("embeddings are disabled (SEPHIRA_EMBED=off); unset it to use the bundled model or set SEPHIRA_EMBED_URL and SEPHIRA_EMBED_MODEL")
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
	model := embedder.Model()
	total := 0
	for {
		eps, err := st.MissingEmbeddings(ctx, model, *batch)
		if err != nil {
			return err
		}
		if len(eps) == 0 {
			break
		}
		texts := make([]string, len(eps))
		ids := make([]string, len(eps))
		for i, e := range eps {
			texts[i] = e.Text
			ids[i] = e.ID
		}
		vecs, err := embedder.Embed(ctx, texts)
		if err != nil {
			return fmt.Errorf("embed %d episodes: %w", len(eps), err)
		}
		if len(vecs) != len(ids) {
			return fmt.Errorf("embedder returned %d vectors for %d episodes", len(vecs), len(ids))
		}
		if err := st.PutEmbeddings(ctx, model, ids, vecs); err != nil {
			return err
		}
		total += len(ids)
	}
	fmt.Fprintf(out, "embedded %d episodes (model %s)\n", total, model)
	return nil
}

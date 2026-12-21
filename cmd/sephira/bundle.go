package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const bundleVersion = 1

// exportBundle is the offline backup format used by `sephira export` and
// `sephira import`: active facts, every episode and every non-revoked
// boundary, in the store's own JSON shapes.
type exportBundle struct {
	Version    int              `json:"version"`
	Episodes   []store.Episode  `json:"episodes"`
	Facts      []store.Fact     `json:"facts"`
	Boundaries []store.Boundary `json:"boundaries"`
}

func openBundleStore(ctx context.Context, dbPath string) (*store.Store, error) {
	path := dbPath
	if path == "" {
		var err error
		path, err = store.DefaultPath()
		if err != nil {
			return nil, fmt.Errorf("db path: %w", err)
		}
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	return st, nil
}

// runExport writes every episode, active fact and non-revoked boundary of a
// database to a JSON bundle (mode 0600 — the bundle holds personal content).
func runExport(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	outPath := fs.String("out", "", "bundle file to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *outPath == "" {
		return errors.New("usage: sephira export -out bundle.json [-db path]")
	}
	st, err := openBundleStore(ctx, *dbPath)
	if err != nil {
		return err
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
	b := exportBundle{Version: bundleVersion, Episodes: episodes, Facts: facts, Boundaries: boundaries}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return fmt.Errorf("encode bundle: %w", err)
	}
	if dir := filepath.Dir(*outPath); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create bundle dir: %w", err)
		}
	}
	if err := os.WriteFile(*outPath, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write bundle: %w", err)
	}
	fmt.Fprintf(out, "exported %d episodes, %d facts, %d boundaries to %s\n",
		len(b.Episodes), len(b.Facts), len(b.Boundaries), *outPath)
	return nil
}

// runImport reads a bundle written by `sephira export` into a database. Import
// is idempotent by id: rows that already exist are counted and left untouched.
func runImport(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	inPath := fs.String("in", "", "bundle file to read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPath == "" {
		return errors.New("usage: sephira import -in bundle.json [-db path]")
	}
	data, err := os.ReadFile(*inPath)
	if err != nil {
		return fmt.Errorf("read bundle: %w", err)
	}
	var b exportBundle
	if err := json.Unmarshal(data, &b); err != nil {
		return fmt.Errorf("parse bundle: %w", err)
	}
	if b.Version != bundleVersion {
		return fmt.Errorf("unsupported bundle version %d (want %d)", b.Version, bundleVersion)
	}
	st, err := openBundleStore(ctx, *dbPath)
	if err != nil {
		return err
	}
	defer st.Close()
	var epIn, epEx, fIn, fEx, bIn, bEx int
	for i, e := range b.Episodes {
		inserted, err := st.ImportEpisode(ctx, e)
		if err != nil {
			return fmt.Errorf("episode at index %d: %w", i, err)
		}
		if inserted {
			epIn++
		} else {
			epEx++
		}
	}
	for i, f := range b.Facts {
		inserted, err := st.ImportFact(ctx, f)
		if err != nil {
			return fmt.Errorf("fact at index %d: %w", i, err)
		}
		if inserted {
			fIn++
		} else {
			fEx++
		}
	}
	for i, bd := range b.Boundaries {
		inserted, err := st.ImportBoundary(ctx, bd)
		if err != nil {
			return fmt.Errorf("boundary at index %d: %w", i, err)
		}
		if inserted {
			bIn++
		} else {
			bEx++
		}
	}
	fmt.Fprintf(out, "imported %d/%d episodes, %d/%d facts, %d/%d boundaries (%d already present)\n",
		epIn, len(b.Episodes), fIn, len(b.Facts), bIn, len(b.Boundaries), epEx+fEx+bEx)
	return nil
}

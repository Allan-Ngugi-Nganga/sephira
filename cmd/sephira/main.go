// Command sephira is the local-first memory service entry point.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/claudecode"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/cline"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/codex"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/cursor"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/gemini"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/hermes"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/opencode"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/roo"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/windsurf"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/mcp"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: sephira mcp | sephira capture [-source claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|all] [-db path] [-checkpoint-dir dir] | sephira audit [-json] [-db path] | sephira review [-db path] [accept <id> | reject <id>] | sephira search [-db path] [-limit n] [-json] <query>")
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	ctx := context.Background()
	var err error
	switch os.Args[1] {
	case "mcp":
		err = runMCP(ctx)
	case "capture":
		err = runCapture(ctx, os.Args[2:], os.Stdout)
	case "audit":
		err = runAudit(ctx, os.Args[2:], os.Stdout)
	case "review":
		err = runReview(ctx, os.Args[2:], os.Stdout)
	case "search":
		err = runSearch(ctx, os.Args[2:], os.Stdout)
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func runMCP(ctx context.Context) error {
	path, err := store.DefaultPath()
	if err != nil {
		return fmt.Errorf("db path: %w", err)
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	srv := mcp.NewServer(st)
	if err := srv.Run(ctx, &sdk.StdioTransport{}); err != nil {
		return fmt.Errorf("run mcp: %w", err)
	}
	return nil
}

func defaultCheckpointDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "sephira"), nil
}

func runCapture(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("capture", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	source := fs.String("source", "all", "source to capture: claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|all")
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	cpDir := fs.String("checkpoint-dir", "", "checkpoint directory (default ~/.local/share/sephira)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch *source {
	case "claude-code", "codex", "cursor", "gemini", "hermes", "cline", "roo", "windsurf", "opencode", "all":
	default:
		return fmt.Errorf("unknown source %q (want claude-code, codex, cursor, gemini, hermes, cline, roo, windsurf, opencode or all)", *source)
	}
	path := *dbPath
	if path == "" {
		var err error
		path, err = store.DefaultPath()
		if err != nil {
			return fmt.Errorf("db path: %w", err)
		}
	}
	dir := *cpDir
	if dir == "" {
		var err error
		dir, err = defaultCheckpointDir()
		if err != nil {
			return err
		}
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()

	if *source == "claude-code" || *source == "all" {
		n, err := captureClaudeCode(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture claude-code: %w", err)
		}
		fmt.Fprintf(out, "claude-code: %d new episodes\n", n)
	}
	if *source == "codex" || *source == "all" {
		n, err := captureCodex(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture codex: %w", err)
		}
		fmt.Fprintf(out, "codex: %d new episodes\n", n)
	}
	if *source == "cursor" || *source == "all" {
		n, err := captureCursor(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture cursor: %w", err)
		}
		fmt.Fprintf(out, "cursor: %d new episodes\n", n)
	}
	if *source == "gemini" || *source == "all" {
		n, err := captureGemini(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture gemini: %w", err)
		}
		fmt.Fprintf(out, "gemini: %d new episodes\n", n)
	}
	if *source == "hermes" || *source == "all" {
		n, err := captureHermes(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture hermes: %w", err)
		}
		fmt.Fprintf(out, "hermes: %d new episodes\n", n)
	}
	if *source == "cline" || *source == "all" {
		n, err := captureCline(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture cline: %w", err)
		}
		fmt.Fprintf(out, "cline: %d new episodes\n", n)
	}
	if *source == "roo" || *source == "all" {
		n, err := captureRoo(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture roo: %w", err)
		}
		fmt.Fprintf(out, "roo: %d new episodes\n", n)
	}
	if *source == "windsurf" || *source == "all" {
		n, err := captureWindsurf(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture windsurf: %w", err)
		}
		fmt.Fprintf(out, "windsurf: %d new episodes\n", n)
	}
	if *source == "opencode" || *source == "all" {
		n, err := captureOpenCode(ctx, st, dir)
		if err != nil {
			return fmt.Errorf("capture opencode: %w", err)
		}
		fmt.Fprintf(out, "opencode: %d new episodes\n", n)
	}
	return nil
}

func captureCodex(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := codex.OpenCheckpoint(filepath.Join(dir, "codex.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	files, err := codex.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, file := range files {
		eps, err := cp.Import(file)
		if err != nil {
			return total, err
		}
		for _, e := range eps {
			if _, err := st.AddEpisode(ctx, e); err != nil {
				return total, err
			}
			total++
		}
	}
	if err := cp.Save(); err != nil {
		return total, err
	}
	return total, nil
}

func captureGemini(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := gemini.OpenCheckpoint(filepath.Join(dir, "gemini.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	files, err := gemini.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, file := range files {
		eps, err := cp.Import(file)
		if err != nil {
			return total, err
		}
		for _, e := range eps {
			if _, err := st.AddEpisode(ctx, e); err != nil {
				return total, err
			}
			total++
		}
	}
	if err := cp.Save(); err != nil {
		return total, err
	}
	return total, nil
}

func captureClaudeCode(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := claudecode.OpenCheckpoint(filepath.Join(dir, "claude-code.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	files, err := claudecode.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, file := range files {
		eps, err := cp.Import(file)
		if err != nil {
			return total, err
		}
		for _, e := range eps {
			if _, err := st.AddEpisode(ctx, e); err != nil {
				return total, err
			}
			total++
		}
	}
	if err := cp.Save(); err != nil {
		return total, err
	}
	return total, nil
}

func captureHermes(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := hermes.OpenCheckpoint(filepath.Join(dir, "hermes.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	sessions, err := hermes.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, sid := range sessions {
		eps, err := hermes.Read(sid)
		if err != nil {
			return total, err
		}
		prev, hadPrev := cp.LastTS(sid)
		maxTS := prev
		for _, e := range eps {
			ts := unixFloat(e.TS)
			if hadPrev && ts <= prev {
				continue
			}
			if _, err := st.AddEpisode(ctx, e); err != nil {
				return total, err
			}
			total++
			if ts > maxTS {
				maxTS = ts
			}
		}
		if !hadPrev || maxTS > prev {
			cp.SetLastTS(sid, maxTS)
		}
	}
	if err := cp.Save(); err != nil {
		return total, err
	}
	return total, nil
}

func captureCursor(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := cursor.OpenCheckpoint(filepath.Join(dir, "cursor.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	dbs, err := cursor.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, dbs)
}

func captureCline(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := cline.OpenCheckpoint(filepath.Join(dir, "cline.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	tasks, err := cline.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, tasks)
}

func captureRoo(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := roo.OpenCheckpoint(filepath.Join(dir, "roo.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	tasks, err := roo.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, tasks)
}

func captureWindsurf(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := windsurf.OpenCheckpoint(filepath.Join(dir, "windsurf.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	dbs, err := windsurf.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, dbs)
}

func captureOpenCode(ctx context.Context, st *store.Store, dir string) (int, error) {
	cp, err := opencode.OpenCheckpoint(filepath.Join(dir, "opencode.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	dbs, err := opencode.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, dbs)
}

func importTasks(ctx context.Context, st *store.Store, importTask func(string) ([]store.Episode, error), tasks []string) (int, error) {
	total := 0
	for _, task := range tasks {
		eps, err := importTask(task)
		if err != nil {
			return total, err
		}
		for _, e := range eps {
			if _, err := st.AddEpisode(ctx, e); err != nil {
				return total, err
			}
			total++
		}
	}
	return total, nil
}

func unixFloat(t time.Time) float64 {
	return float64(t.Unix()) + float64(t.Nanosecond())/1e9
}

func runAudit(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "output rows as JSON")
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	if err := fs.Parse(args); err != nil {
		return err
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
	rows, err := st.ListAudit(ctx, 0)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	for _, r := range rows {
		fmt.Fprintf(out, "%d\t%s\t%s\t%s\t%s\t%d\n", r.Seq, r.TS, r.Actor, r.Action, r.Scope, r.ResultCount)
	}
	return nil
}

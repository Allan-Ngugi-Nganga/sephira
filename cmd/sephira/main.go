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
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/antigravity"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/claudecode"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/cline"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/codex"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/cursor"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/gemini"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/hermes"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/opencode"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/roo"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/capture/windsurf"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/gitlink"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/mcp"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: sephira mcp | sephira serve [-addr 127.0.0.1:7837] [-issuer URL] [-db path] [-hosted [-store sqlite|postgres]] | sephira grants [-db path] [list | revoke <id>] | sephira boundary add RULE [-scope s] | list | remove <id> | sephira account add <email> [-name NAME] | list | sephira sync -server URL [-token-file path] | sephira forget <episode-id|fact-id> [-db path] | sephira export -out bundle.json [-db path] | sephira import -in bundle.json [-db path] | sephira doctor [-json] | sephira capture [-source claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|antigravity|all] [-scope identity|work|voice|preferences|projects] [-db path] [-checkpoint-dir dir] [-dry-run] | sephira audit [-json] [-verify] [-db path] | sephira review [-db path] [accept <id> | reject <id>] | sephira search [-db path] [-limit n] [-json] [-scope s] [-since RFC3339] [-until RFC3339] <query> | sephira index [-db path] [-batch n] | sephira link [-db path] [-since RFC3339] | sephira version [-json] | sephira completion <bash|zsh|fish>")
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
	case "serve":
		err = runServe(ctx, os.Args[2:], os.Stdout)
	case "grants":
		err = runGrants(ctx, os.Args[2:], os.Stdout)
	case "boundary":
		err = runBoundary(ctx, os.Args[2:], os.Stdout)
	case "account":
		err = runAccount(ctx, os.Args[2:], os.Stdin, os.Stdout)
	case "sync":
		err = runSync(ctx, os.Args[2:], os.Stdout)
	case "forget":
		err = runForget(ctx, os.Args[2:], os.Stdout)
	case "export":
		err = runExport(ctx, os.Args[2:], os.Stdout)
	case "import":
		err = runImport(ctx, os.Args[2:], os.Stdout)
	case "capture":
		err = runCapture(ctx, os.Args[2:], os.Stdout)
	case "audit":
		err = runAudit(ctx, os.Args[2:], os.Stdout)
	case "review":
		err = runReview(ctx, os.Args[2:], os.Stdout)
	case "search":
		err = runSearch(ctx, os.Args[2:], os.Stdout)
	case "index":
		err = runIndex(ctx, os.Args[2:], os.Stdout)
	case "link":
		err = runLink(ctx, os.Args[2:], os.Stdout)
	case "doctor":
		err = runDoctor(os.Args[2:], os.Stdout)
	case "version":
		err = runVersion(os.Args[2:], os.Stdout)
	case "completion":
		err = runCompletion(os.Args[2:], os.Stdout)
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

func validCaptureScope(scope string) bool {
	switch scope {
	case "identity", "work", "voice", "preferences", "projects":
		return true
	default:
		return false
	}
}

func runCapture(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("capture", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	source := fs.String("source", "all", "source to capture: claude-code|codex|cursor|gemini|hermes|cline|roo|windsurf|opencode|antigravity|all")
	scopeDefault := strings.TrimSpace(os.Getenv("SEPHIRA_SCOPE"))
	scope := fs.String("scope", scopeDefault, "episode scope: identity|work|voice|preferences|projects (default: new episodes get work, existing episodes keep their scope)")
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	cpDir := fs.String("checkpoint-dir", "", "checkpoint directory (default <db path>.checkpoints)")
	dryRun := fs.Bool("dry-run", false, "parse and count episodes per source without writing to the store or advancing checkpoints")
	if err := fs.Parse(args); err != nil {
		return err
	}
	switch *source {
	case "claude-code", "codex", "cursor", "gemini", "hermes", "cline", "roo", "windsurf", "opencode", "antigravity", "all":
	default:
		return fmt.Errorf("unknown source %q (want claude-code, codex, cursor, gemini, hermes, cline, roo, windsurf, opencode, antigravity or all)", *source)
	}
	captureScope := strings.TrimSpace(*scope)
	if captureScope != "" && !validCaptureScope(captureScope) {
		return fmt.Errorf("unknown scope %q (want identity, work, voice, preferences or projects)", *scope)
	}
	path := *dbPath
	if *dryRun {
		// Dry run: a throwaway database and checkpoint directory, so the real
		// store and its checkpoints are never touched.
		tmp, terr := os.MkdirTemp("", "sephira-dry-run-")
		if terr != nil {
			return fmt.Errorf("dry run dir: %w", terr)
		}
		defer os.RemoveAll(tmp)
		path = filepath.Join(tmp, "dry.db")
	} else if path == "" {
		var err error
		path, err = store.DefaultPath()
		if err != nil {
			return fmt.Errorf("db path: %w", err)
		}
	}
	// Checkpoints belong to one database: a second database captured from the
	// same source must not inherit another database's "already imported" marks.
	dir := *cpDir
	if dir == "" {
		dir = path + ".checkpoints"
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	if captureScope == "" {
		fmt.Fprintln(out, "scope: work for new episodes; existing episodes keep their scope")
	} else {
		fmt.Fprintf(out, "scope: %s\n", captureScope)
	}

	sources := []struct {
		name string
		run  func(context.Context, *store.Store, string, string) (int, error)
	}{
		{"claude-code", captureClaudeCode},
		{"codex", captureCodex},
		{"cursor", captureCursor},
		{"gemini", captureGemini},
		{"hermes", captureHermes},
		{"cline", captureCline},
		{"roo", captureRoo},
		{"windsurf", captureWindsurf},
		{"opencode", captureOpenCode},
		{"antigravity", captureAntigravity},
	}
	failed := 0
	for _, src := range sources {
		if *source != "all" && *source != src.name {
			continue
		}
		n, err := src.run(ctx, st, dir, captureScope)
		if err != nil {
			if *source != "all" {
				return fmt.Errorf("capture %s: %w", src.name, err)
			}
			fmt.Fprintf(out, "%s: error: %v\n", src.name, err)
			failed++
			continue
		}
		if *dryRun {
			fmt.Fprintf(out, "%s: %d episodes (dry run)\n", src.name, n)
		} else {
			fmt.Fprintf(out, "%s: %d new episodes\n", src.name, n)
		}
	}
	if *dryRun {
		fmt.Fprintln(out, "dry run: nothing written, checkpoints not advanced")
		if failed > 0 {
			return fmt.Errorf("%d source(s) failed; see lines above", failed)
		}
		return nil
	}
	linked, linkedEpisodes, linkErr := gitlink.Run(ctx, st, time.Time{})
	if linkErr != nil {
		fmt.Fprintf(out, "commits: %v\n", linkErr)
	} else if linked > 0 {
		fmt.Fprintf(out, "linked %d commits to %d episodes\n", linked, linkedEpisodes)
	}
	if failed > 0 {
		return fmt.Errorf("%d source(s) failed; see lines above", failed)
	}
	return nil
}

func runLink(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("link", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	sinceStr := fs.String("since", "", "only link episodes at or after this RFC3339 time")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var since time.Time
	if *sinceStr != "" {
		t, err := time.Parse(time.RFC3339, *sinceStr)
		if err != nil {
			return fmt.Errorf("invalid -since %q: %w", *sinceStr, err)
		}
		since = t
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
	linked, episodes, err := gitlink.Run(ctx, st, since)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "linked %d commits to %d episodes\n", linked, episodes)
	return nil
}

func captureCodex(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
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
			e.Scope = scope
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

func captureGemini(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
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
			e.Scope = scope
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

func captureClaudeCode(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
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
			e.Scope = scope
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

func captureHermes(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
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
			e.Scope = scope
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

func captureCursor(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
	cp, err := cursor.OpenCheckpoint(filepath.Join(dir, "cursor.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	dbs, err := cursor.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, dbs, scope)
}

func captureCline(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
	cp, err := cline.OpenCheckpoint(filepath.Join(dir, "cline.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	tasks, err := cline.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, tasks, scope)
}

func captureRoo(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
	cp, err := roo.OpenCheckpoint(filepath.Join(dir, "roo.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	tasks, err := roo.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, tasks, scope)
}

func captureWindsurf(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
	cp, err := windsurf.OpenCheckpoint(filepath.Join(dir, "windsurf.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	dbs, err := windsurf.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, dbs, scope)
}

func captureOpenCode(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
	cp, err := opencode.OpenCheckpoint(filepath.Join(dir, "opencode.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	dbs, err := opencode.Discover(time.Time{})
	if err != nil {
		return 0, err
	}
	return importTasks(ctx, st, cp.Import, dbs, scope)
}

func captureAntigravity(ctx context.Context, st *store.Store, dir, scope string) (int, error) {
	cp, err := antigravity.OpenCheckpoint(filepath.Join(dir, "antigravity.checkpoint.json"))
	if err != nil {
		return 0, err
	}
	files, err := antigravity.Discover(time.Time{})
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
			e.Scope = scope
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

func importTasks(ctx context.Context, st *store.Store, importTask func(string) ([]store.Episode, error), tasks []string, scope string) (int, error) {
	total := 0
	for _, task := range tasks {
		eps, err := importTask(task)
		if err != nil {
			return total, err
		}
		for _, e := range eps {
			e.Scope = scope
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
	verify := fs.Bool("verify", false, "recompute the hash chain and report the first broken row")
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
	if *verify {
		n, badSeq, ok, verr := st.VerifyAudit(ctx)
		if verr != nil {
			return verr
		}
		if !ok {
			return fmt.Errorf("audit chain broken at seq %d (%d rows checked)", badSeq, n)
		}
		fmt.Fprintf(out, "audit chain ok, %d rows\n", n)
		return nil
	}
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

func runVersion(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "output version as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(struct {
			Version string `json:"version"`
		}{Version: mcp.Version})
	}
	_, err := fmt.Fprintf(out, "sephira v%s\n", mcp.Version)
	return err
}

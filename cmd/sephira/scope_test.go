package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func distinctEpisodeScopes(t *testing.T, dbPath string) []string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT DISTINCT scope FROM episodes ORDER BY scope`)
	if err != nil {
		t.Fatalf("select scopes: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sc string
		if err := rows.Scan(&sc); err != nil {
			t.Fatalf("scan scope: %v", err)
		}
		out = append(out, sc)
	}
	return out
}

func TestCaptureScopeFlagStoresProjects(t *testing.T) {
	claudeDir, hermesDB := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)
	t.Setenv("SEPHIRA_SCOPE", "")
	dbPath := filepath.Join(t.TempDir(), "sephira.db")
	ctx := context.Background()

	var out bytes.Buffer
	args := []string{"-source", "claude-code", "-scope", "projects", "-db", dbPath, "-checkpoint-dir", t.TempDir()}
	if err := runCapture(ctx, args, &out); err != nil {
		t.Fatalf("capture: %v", err)
	}
	if !strings.Contains(out.String(), "scope: projects") {
		t.Fatalf("banner missing scope: %q", out.String())
	}
	scopes := distinctEpisodeScopes(t, dbPath)
	if len(scopes) != 1 || scopes[0] != "projects" {
		t.Fatalf("stored scopes = %v, want [projects]", scopes)
	}
}

func TestCaptureScopeDefaultsFromEnv(t *testing.T) {
	claudeDir, hermesDB := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)
	t.Setenv("SEPHIRA_SCOPE", "voice")
	dbPath := filepath.Join(t.TempDir(), "sephira.db")
	ctx := context.Background()

	var out bytes.Buffer
	if err := runCapture(ctx, []string{"-source", "hermes", "-db", dbPath, "-checkpoint-dir", t.TempDir()}, &out); err != nil {
		t.Fatalf("capture: %v", err)
	}
	if !strings.Contains(out.String(), "scope: voice") {
		t.Fatalf("banner missing env scope: %q", out.String())
	}
	scopes := distinctEpisodeScopes(t, dbPath)
	if len(scopes) != 1 || scopes[0] != "voice" {
		t.Fatalf("stored scopes = %v, want [voice]", scopes)
	}

	// Without SEPHIRA_SCOPE the default is work.
	t.Setenv("SEPHIRA_SCOPE", "")
	dbPath = filepath.Join(t.TempDir(), "sephira-default.db")
	if err := runCapture(ctx, []string{"-source", "claude-code", "-db", dbPath, "-checkpoint-dir", t.TempDir()}, &out); err != nil {
		t.Fatalf("capture default: %v", err)
	}
	scopes = distinctEpisodeScopes(t, dbPath)
	if len(scopes) != 1 || scopes[0] != "work" {
		t.Fatalf("default stored scopes = %v, want [work]", scopes)
	}
}

func TestCaptureInvalidScopeFailsBeforeCapturing(t *testing.T) {
	claudeDir, hermesDB := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)
	t.Setenv("SEPHIRA_SCOPE", "")
	ctx := context.Background()

	for _, args := range [][]string{
		{"-source", "all", "-scope", "bogus"},
		{"-source", "all"},
	} {
		dbPath := filepath.Join(t.TempDir(), "never.db")
		full := append(append([]string{}, args...), "-db", dbPath, "-checkpoint-dir", t.TempDir())
		if len(args) == 2 {
			t.Setenv("SEPHIRA_SCOPE", "bogus")
		}
		var out bytes.Buffer
		if err := runCapture(ctx, full, &out); err == nil {
			t.Fatalf("expected invalid scope error for %v", args)
		}
		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Fatalf("db created before scope validation for %v: %v", args, err)
		}
	}
}

func captureCount(t *testing.T, out string) int {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "claude-code: ") {
			var n int
			if _, err := fmt.Sscanf(line, "claude-code: %d new episodes", &n); err == nil {
				return n
			}
		}
	}
	t.Fatalf("no claude-code count in %q", out)
	return 0
}

func TestCaptureCheckpointsArePerDatabase(t *testing.T) {
	claudeDir, _ := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_SCOPE", "")
	ctx := context.Background()
	dbA := filepath.Join(t.TempDir(), "a.db")
	dbB := filepath.Join(t.TempDir(), "b.db")

	var out bytes.Buffer
	if err := runCapture(ctx, []string{"-source", "claude-code", "-db", dbA}, &out); err != nil {
		t.Fatalf("capture A: %v", err)
	}
	nA := captureCount(t, out.String())
	if nA == 0 {
		t.Fatalf("fixture produced no episodes: %q", out.String())
	}
	out.Reset()
	if err := runCapture(ctx, []string{"-source", "claude-code", "-db", dbB}, &out); err != nil {
		t.Fatalf("capture B: %v", err)
	}
	if nB := captureCount(t, out.String()); nB != nA {
		t.Fatalf("second database imported %d episodes, want %d (checkpoint leaked between databases)", nB, nA)
	}
	if _, err := os.Stat(dbA + ".checkpoints"); err != nil {
		t.Fatalf("checkpoint dir next to db: %v", err)
	}
	out.Reset()
	if err := runCapture(ctx, []string{"-source", "claude-code", "-db", dbA}, &out); err != nil {
		t.Fatalf("capture A again: %v", err)
	}
	if n := captureCount(t, out.String()); n != 0 {
		t.Fatalf("rerun into same db imported %d episodes, want 0", n)
	}
}

func TestCaptureDryRun(t *testing.T) {
	claudeDir, _ := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_SCOPE", "")
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "dry.db")

	var out bytes.Buffer
	if err := runCapture(ctx, []string{"-source", "claude-code", "-db", dbPath, "-dry-run"}, &out); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if captureCount(t, strings.ReplaceAll(out.String(), "episodes (dry run)", "new episodes")) == 0 {
		t.Fatalf("dry run reported no episodes: %q", out.String())
	}
	if !strings.Contains(out.String(), "dry run: nothing written") {
		t.Fatalf("dry run missing footer: %q", out.String())
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("dry run created the real database at %s (err %v)", dbPath, err)
	}
	if _, err := os.Stat(dbPath + ".checkpoints"); !os.IsNotExist(err) {
		t.Fatalf("dry run created the real checkpoint dir (err %v)", err)
	}
	// A real run afterwards still imports everything.
	out.Reset()
	if err := runCapture(ctx, []string{"-source", "claude-code", "-db", dbPath}, &out); err != nil {
		t.Fatalf("real run after dry run: %v", err)
	}
	if captureCount(t, out.String()) == 0 {
		t.Fatalf("real run after dry run imported nothing: %q", out.String())
	}
}

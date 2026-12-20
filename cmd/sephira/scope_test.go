package main

import (
	"bytes"
	"context"
	"database/sql"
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

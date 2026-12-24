package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/mcp"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func setupFixtures(t *testing.T) (claudeDir, hermesDB string) {
	t.Helper()
	claudeDir = t.TempDir()
	src := filepath.Join("..", "..", "internal", "capture", "claudecode", "testdata", "session-1.jsonl")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read claude fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "session-1.jsonl"), data, 0o600); err != nil {
		t.Fatalf("write claude fixture: %v", err)
	}
	hermesDB = filepath.Join(t.TempDir(), "state.db")
	db, err := sql.Open("sqlite", "file:"+hermesDB)
	if err != nil {
		t.Fatalf("open hermes db: %v", err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE sessions (id TEXT PRIMARY KEY, cwd TEXT, started_at REAL)`,
		`CREATE TABLE messages (id INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL, role TEXT NOT NULL, content TEXT, timestamp REAL NOT NULL, tool_name TEXT, active INTEGER DEFAULT 1, compacted INTEGER DEFAULT 0)`,
		`INSERT INTO sessions(id, cwd, started_at) VALUES ('s1', '/tmp/demo', 1000)`,
		`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s1', 'user', 'hello hermes', 1001.5)`,
		`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s1', 'assistant', 'hi from hermes', 1002.5)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("hermes fixture: %v", err)
		}
	}
	return claudeDir, hermesDB
}

func TestCaptureCLIIdempotent(t *testing.T) {
	claudeDir, hermesDB := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)
	dbPath := filepath.Join(t.TempDir(), "sephira.db")
	cpDir := t.TempDir()
	ctx := context.Background()

	var out bytes.Buffer
	args := []string{"-source", "all", "-db", dbPath, "-checkpoint-dir", cpDir}
	if err := runCapture(ctx, args, &out); err != nil {
		t.Fatalf("first capture: %v", err)
	}
	if !strings.Contains(out.String(), "claude-code: 3 ") || !strings.Contains(out.String(), "hermes: 2 ") {
		t.Fatalf("first capture output: %q", out.String())
	}

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	// Count episodes via search is awkward; open a second read path with SQL.
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM episodes`).Scan(&count); err != nil {
		t.Fatalf("count episodes: %v", err)
	}
	db.Close()
	if count != 5 {
		t.Fatalf("episodes = %d, want 5", count)
	}

	out.Reset()
	if err := runCapture(ctx, args, &out); err != nil {
		t.Fatalf("second capture: %v", err)
	}
	if !strings.Contains(out.String(), "claude-code: 0 ") || !strings.Contains(out.String(), "hermes: 0 ") {
		t.Fatalf("second capture output: %q", out.String())
	}
	db, err = sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT COUNT(*) FROM episodes`).Scan(&count); err != nil {
		t.Fatalf("count episodes: %v", err)
	}
	if count != 5 {
		t.Fatalf("episodes after second run = %d, want 5", count)
	}
}

func TestAuditCLIJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sephira.db")
	ctx := context.Background()
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := st.AppendAudit(ctx, store.AuditEntry{Actor: "stdio", Action: "search", QueryHash: "abc"}); err != nil {
		t.Fatalf("append: %v", err)
	}
	st.Close()
	var out bytes.Buffer
	if err := runAudit(ctx, []string{"-json", "-db", dbPath}, &out); err != nil {
		t.Fatalf("audit: %v", err)
	}
	if !strings.Contains(out.String(), `"actor": "stdio"`) || !strings.Contains(out.String(), `"result_ids": []`) {
		t.Fatalf("audit json: %s", out.String())
	}
}

func TestVersionCLI(t *testing.T) {
	var out bytes.Buffer
	if err := runVersion(nil, &out); err != nil {
		t.Fatalf("version: %v", err)
	}
	want := "sephira v" + mcp.Version + "\n"
	if out.String() != want {
		t.Fatalf("version output = %q, want %q", out.String(), want)
	}

	out.Reset()
	if err := runVersion([]string{"-json"}, &out); err != nil {
		t.Fatalf("version -json: %v", err)
	}
	var got struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal version json %q: %v", out.String(), err)
	}
	if got.Version != mcp.Version {
		t.Fatalf("json version = %q, want %q", got.Version, mcp.Version)
	}

	out.Reset()
	if err := runVersion([]string{"extra"}, &out); err == nil {
		t.Fatal("expected error for unexpected positional argument, got nil")
	}
}

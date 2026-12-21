package antigravity

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func writeSummaries(t *testing.T, appDir, convID, workspace string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(appDir, "conversation_summaries.db"))
	if err != nil {
		t.Fatalf("open summaries db: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries(
		conversation_id TEXT PRIMARY KEY,
		title TEXT NOT NULL DEFAULT "",
		workspace_uris TEXT NOT NULL DEFAULT "",
		status TEXT NOT NULL DEFAULT "",
		step_count INTEGER NOT NULL DEFAULT 0,
		last_modified_time TEXT NOT NULL DEFAULT "")`); err != nil {
		t.Fatalf("create summaries: %v", err)
	}
	uris, _ := json.Marshal([]string{workspace})
	if _, err := db.Exec(`INSERT INTO conversation_summaries(conversation_id, workspace_uris) VALUES (?, ?)`, convID, string(uris)); err != nil {
		t.Fatalf("insert summary: %v", err)
	}
}

func copyFixture(t *testing.T, appDir string) string {
	t.Helper()
	src := filepath.Join("testdata", "brain", "conv-1", ".system_generated", "logs", "transcript_full.jsonl")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	dst := filepath.Join(appDir, "brain", "conv-1", ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return dst
}

func TestReadTranscript(t *testing.T) {
	appDir := t.TempDir()
	file := copyFixture(t, appDir)
	writeSummaries(t, appDir, "conv-1", "file:///Users/maverick/code/my-project")

	eps, err := Read(file)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 3 {
		t.Fatalf("got %d episodes, want 3: %+v", len(eps), eps)
	}
	want := []struct {
		role string
		text string
		ts   string
	}{
		{"user", "what am I working on?", "2026-12-20T10:00:01Z"},
		{"assistant", "You are working on Sephira.", "2026-12-20T10:00:05Z"},
		{"user", "thanks", "2026-12-20T10:00:08Z"},
	}
	for i, w := range want {
		e := eps[i]
		if e.Role != w.role || e.Text != w.text {
			t.Fatalf("episode %d = %s %q, want %s %q", i, e.Role, e.Text, w.role, w.text)
		}
		if e.TS.UTC().Format(time.RFC3339) != w.ts {
			t.Fatalf("episode %d ts = %s, want %s", i, e.TS.Format(time.RFC3339), w.ts)
		}
		if e.Source != Source || e.ConversationID != "conv-1" || e.Project != "my-project" {
			t.Fatalf("episode %d meta = %+v", i, e)
		}
	}
}

func TestReadWithoutSummariesDB(t *testing.T) {
	appDir := t.TempDir()
	file := copyFixture(t, appDir)
	eps, err := Read(file)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 3 || eps[0].Project != "" {
		t.Fatalf("episodes = %+v", eps)
	}
}

func TestReadMissingFile(t *testing.T) {
	if _, err := Read(filepath.Join(t.TempDir(), "nope.jsonl")); err == nil {
		t.Fatalf("missing transcript should error")
	}
}

func TestDiscoverDetect(t *testing.T) {
	appDir := t.TempDir()
	file := copyFixture(t, appDir)
	// A compact sibling must not be returned in addition to the full file.
	compact := strings.Replace(file, "transcript_full.jsonl", "transcript.jsonl", 1)
	if err := os.WriteFile(compact, []byte(`{"type":"USER_INPUT","content":"hi"}`+"\n"), 0o600); err != nil {
		t.Fatalf("write compact: %v", err)
	}
	t.Setenv("SEPHIRA_ANTIGRAVITY_DIR", appDir)

	if _, exists, err := Detect(); err != nil || !exists {
		t.Fatalf("Detect = exists %v err %v", exists, err)
	}
	files, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(files) != 1 || files[0] != file {
		t.Fatalf("files = %v, want [%s]", files, file)
	}
	future, err := Discover(time.Now().Add(24 * time.Hour))
	if err != nil || len(future) != 0 {
		t.Fatalf("future discover = %v err %v", future, err)
	}

	t.Setenv("SEPHIRA_ANTIGRAVITY_DIR", filepath.Join(t.TempDir(), "missing"))
	if _, exists, err := Detect(); err != nil || exists {
		t.Fatalf("Detect missing = exists %v err %v", exists, err)
	}
	if files, err := Discover(time.Time{}); err != nil || len(files) != 0 {
		t.Fatalf("missing discover = %v err %v", files, err)
	}
}

func TestCheckpoint(t *testing.T) {
	appDir := t.TempDir()
	file := copyFixture(t, appDir)
	cp, err := OpenCheckpoint(filepath.Join(t.TempDir(), "antigravity.checkpoint.json"))
	if err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	eps, err := cp.Import(file)
	if err != nil || len(eps) != 3 {
		t.Fatalf("first import = %d eps, err %v", len(eps), err)
	}
	again, err := cp.Import(file)
	if err != nil || len(again) != 0 {
		t.Fatalf("second import = %d eps, err %v", len(again), err)
	}
}

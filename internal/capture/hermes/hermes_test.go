package hermes

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var baseTS = float64(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Unix())

func makeDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE sessions (id TEXT PRIMARY KEY, cwd TEXT, started_at REAL)`,
		`CREATE TABLE messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			role TEXT NOT NULL,
			content TEXT,
			timestamp REAL NOT NULL,
			tool_name TEXT,
			active INTEGER DEFAULT 1,
			compacted INTEGER DEFAULT 0
		)`,
		`INSERT INTO sessions(id, cwd, started_at) VALUES ('s1', '/tmp/demo', ?)`,
		`INSERT INTO sessions(id, started_at) VALUES ('s2', ?)`,
		`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s1', 'user', 'hello', ?)`,
		`INSERT INTO messages(session_id, role, content, timestamp, tool_name) VALUES ('s1', 'assistant', 'hi', ?, 'terminal')`,
		`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s1', 'system', 'sys prompt', ?)`,
		`INSERT INTO messages(session_id, role, content, timestamp, compacted) VALUES ('s1', 'user', 'old compacted', ?, 1)`,
		`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s1', 'user', '   ', ?)`,
		`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s2', 'user', 'other', ?)`,
	}
	for i, s := range stmts {
		var args []any
		switch i {
		case 2, 3:
			args = []any{baseTS}
		case 4:
			args = []any{baseTS}
		case 5:
			args = []any{baseTS + 1}
		case 6:
			args = []any{baseTS + 2}
		case 7:
			args = []any{baseTS + 3}
		case 8:
			args = []any{baseTS + 4}
		case 9:
			args = []any{baseTS - 100}
		}
		if _, err := db.Exec(s, args...); err != nil {
			t.Fatalf("stmt %d: %v", i, err)
		}
	}
	return path
}

func TestDefaultDBAndDetect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.db")
	t.Setenv("SEPHIRA_HERMES_DB", path)

	got, exists, err := Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if got != path || exists {
		t.Fatalf("Detect = (%q, %v), want (%q, false)", got, exists, path)
	}
	if d, err := DefaultDB(); err != nil || d != path {
		t.Fatalf("DefaultDB = (%q, %v), want %q", d, err, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, exists, err = Detect()
	if err != nil || got != path || !exists {
		t.Fatalf("Detect after create = (%q, %v, %v)", got, exists, err)
	}
}

func TestReadSession(t *testing.T) {
	path := makeDB(t)
	t.Setenv("SEPHIRA_HERMES_DB", path)

	eps, err := Read("s1")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("got %d episodes, want 2: %+v", len(eps), eps)
	}
	if eps[0].Source != "hermes" || eps[0].Role != "user" || eps[0].Text != "hello" {
		t.Errorf("episode 0 = %+v", eps[0])
	}
	if eps[0].ConversationID != "s1" || eps[0].Project != "/tmp/demo" {
		t.Errorf("episode 0 metadata = %+v", eps[0])
	}
	wantTS := time.Unix(int64(baseTS), 0).UTC()
	if !eps[0].TS.Equal(wantTS) || eps[0].TS.Location() != time.UTC {
		t.Errorf("episode 0 ts = %v, want %v UTC", eps[0].TS, wantTS)
	}
	if eps[1].Role != "assistant" || eps[1].Text != "hi" || eps[1].ID == "" {
		t.Errorf("episode 1 = %+v", eps[1])
	}

	// Session without cwd: project stays empty.
	other, err := Read("s2")
	if err != nil {
		t.Fatalf("Read s2: %v", err)
	}
	if len(other) != 1 || other[0].Project != "" || other[0].Text != "other" {
		t.Errorf("s2 episodes = %+v", other)
	}

	// Empty-result path.
	none, err := Read("does-not-exist")
	if err != nil {
		t.Fatalf("Read missing: %v", err)
	}
	if len(none) != 0 {
		t.Errorf("missing session = %+v", none)
	}
}

func TestDiscoverSince(t *testing.T) {
	path := makeDB(t)
	t.Setenv("SEPHIRA_HERMES_DB", path)

	all, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover all: %v", err)
	}
	if len(all) != 2 || all[0] != "s1" || all[1] != "s2" {
		t.Fatalf("Discover all = %v", all)
	}
	recent, err := Discover(time.Unix(int64(baseTS), 0).Add(500 * time.Millisecond))
	if err != nil {
		t.Fatalf("Discover recent: %v", err)
	}
	if len(recent) != 1 || recent[0] != "s1" {
		t.Fatalf("Discover since = %v", recent)
	}
	empty, err := Discover(time.Unix(int64(baseTS)+1000, 0))
	if err != nil {
		t.Fatalf("Discover future: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("Discover future = %v", empty)
	}
}

func TestCheckpointIdempotentImport(t *testing.T) {
	path := makeDB(t)
	t.Setenv("SEPHIRA_HERMES_DB", path)

	cp, err := OpenCheckpoint(filepath.Join(t.TempDir(), "checkpoint.json"))
	if err != nil {
		t.Fatalf("OpenCheckpoint: %v", err)
	}
	eps, err := cp.Import("s1")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("first import got %d episodes, want 2", len(eps))
	}
	if _, ok := cp.LastTS("s1"); !ok {
		t.Fatalf("checkpoint not updated")
	}

	again, err := cp.Import("s1")
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("re-import got %d episodes, want 0", len(again))
	}

	// Reopen from disk and confirm the checkpoint persisted.
	reopened, err := OpenCheckpoint(cp.path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got, ok := reopened.LastTS("s1"); !ok || got != baseTS+4 {
		t.Fatalf("persisted ts = (%v, %v), want %v", got, ok, baseTS+4)
	}

	// New message after the checkpoint is picked up once.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO messages(session_id, role, content, timestamp) VALUES ('s1', 'user', 'later', ?)`, baseTS+10); err != nil {
		t.Fatalf("insert: %v", err)
	}
	db.Close()
	next, err := reopened.Import("s1")
	if err != nil {
		t.Fatalf("Import later: %v", err)
	}
	if len(next) != 1 || next[0].Text != "later" {
		t.Fatalf("later import = %+v", next)
	}
	last, err := reopened.Import("s1")
	if err != nil {
		t.Fatalf("Import again: %v", err)
	}
	if len(last) != 0 {
		t.Fatalf("third import got %d episodes, want 0", len(last))
	}
}

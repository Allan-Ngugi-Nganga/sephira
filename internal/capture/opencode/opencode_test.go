package opencode

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func makeOpenCodeDB(t *testing.T, path string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture db: %v", err)
	}
	for _, stmt := range []string{
		`CREATE TABLE messages(id TEXT PRIMARY KEY, session_id TEXT, role TEXT, content TEXT, created_at TEXT)`,
		`INSERT INTO messages VALUES ('m1', 'sess-1', 'user', 'How do I exit vim?', '2026-01-02T03:04:05Z')`,
		`INSERT INTO messages VALUES ('m2', 'sess-1', 'assistant', '[{"type":"text","text":"Press Esc then :q!"}]', '2026-01-02T03:04:06Z')`,
		`INSERT INTO messages VALUES ('m3', 'sess-1', 'system', 'ignored', '2026-01-02T03:04:07Z')`,
		`INSERT INTO messages VALUES ('m4', 'sess-1', 'user', NULL, '2026-01-02T03:04:08Z')`,
		`CREATE TABLE parts(session_id TEXT, role TEXT, text BLOB, time INTEGER)`,
		`INSERT INTO parts VALUES ('sess-2', 'human', 'part text', 1767323050000)`,
		`CREATE TABLE sessions(id TEXT PRIMARY KEY, title TEXT)`,
		`INSERT INTO sessions VALUES ('sess-1', 'no role column')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
}

func TestDefaultDBEnvOverrideAndDiscover(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "opencode.db")
	t.Setenv("SEPHIRA_OPENCODE_DB", db)
	got, err := DefaultDB()
	if err != nil || got != db {
		t.Fatalf("DefaultDB = (%q, %v), want %q", got, err, db)
	}
	if files, err := Discover(time.Time{}); err != nil || len(files) != 0 {
		t.Fatalf("Discover missing = (%v, %v), want empty", files, err)
	}
	mtime := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	makeOpenCodeDB(t, db, mtime)
	files, err := Discover(time.Time{})
	if err != nil || len(files) != 1 || files[0] != db {
		t.Fatalf("Discover = (%v, %v), want [%s]", files, err, db)
	}
	future := time.Now().Add(24 * time.Hour)
	if files, err := Discover(future); err != nil || len(files) != 0 {
		t.Fatalf("Discover future = (%v, %v), want empty", files, err)
	}
}

func TestReadSyntheticDB(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "opencode.db")
	mtime := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	makeOpenCodeDB(t, dbPath, mtime)

	eps, err := Read(dbPath)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 3 {
		t.Fatalf("got %d episodes, want 3: %+v", len(eps), eps)
	}
	if eps[0].Source != "opencode" || eps[0].Role != "user" || eps[0].Text != "How do I exit vim?" {
		t.Errorf("episode 0 = %+v", eps[0])
	}
	if eps[0].ConversationID != "sess-1" {
		t.Errorf("episode 0 conv = %q", eps[0].ConversationID)
	}
	if !eps[0].TS.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("episode 0 ts = %v", eps[0].TS)
	}
	if eps[1].Role != "assistant" || eps[1].Text != "Press Esc then :q!" {
		t.Errorf("episode 1 = %+v", eps[1])
	}
	if eps[2].Role != "user" || eps[2].Text != "part text" || eps[2].ConversationID != "sess-2" {
		t.Errorf("episode 2 = %+v", eps[2])
	}
	if !eps[2].TS.Equal(time.UnixMilli(1767323050000).UTC()) {
		t.Errorf("episode 2 ts = %v", eps[2].TS)
	}

	empty := filepath.Join(t.TempDir(), "empty.db")
	db, err := sql.Open("sqlite", empty)
	if err != nil {
		t.Fatalf("open empty db: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE unrelated(x TEXT)`); err != nil {
		t.Fatalf("create unrelated: %v", err)
	}
	db.Close()
	if eps, err := Read(empty); err != nil || len(eps) != 0 {
		t.Fatalf("Read empty = (%d, %v), want 0", len(eps), err)
	}
}

func TestReadOpenCodeSQLite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE session(id TEXT PRIMARY KEY, directory TEXT)`,
		`CREATE TABLE message(id TEXT PRIMARY KEY, session_id TEXT, time_created INTEGER, data TEXT)`,
		`CREATE TABLE part(id TEXT PRIMARY KEY, message_id TEXT, session_id TEXT, time_created INTEGER, data TEXT)`,
		`INSERT INTO session VALUES ('s1', '/example/project')`,
		`INSERT INTO message VALUES ('m1', 's1', 1767323045000, '{"role":"user"}'), ('m2', 's1', 1767323046000, '{"role":"assistant"}'), ('m3', 's1', 1767323047000, '{"role":"system"}')`,
		`INSERT INTO part VALUES ('p1','m1','s1',1,'{"type":"text","text":"Hello"}'), ('p2','m1','s1',2,'{"type":"text","text":"there"}'), ('p3','m2','s1',3,'{"type":"reasoning","text":"private reasoning"}'), ('p4','m2','s1',4,'{"type":"text","text":"Welcome"}'), ('p5','m2','s1',5,'{"type":"text","text":"generated","synthetic":true}'), ('p6','m3','s1',6,'{"type":"text","text":"system"}')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	eps, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(eps) != 2 {
		t.Fatalf("got %d episodes, want 2", len(eps))
	}
	if eps[0].Role != "user" || eps[0].Text != "Hello\nthere" || eps[0].ConversationID != "s1" || eps[0].Project != "/example/project" || !eps[0].TS.Equal(time.UnixMilli(1767323045000)) {
		t.Errorf("unexpected user episode: %+v", eps[0])
	}
	if eps[1].Role != "assistant" || eps[1].Text != "Welcome" {
		t.Errorf("unexpected assistant episode: %+v", eps[1])
	}
}

func TestCheckpointIdempotent(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "opencode.db")
	mtime := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	makeOpenCodeDB(t, dbPath, mtime)
	t.Setenv("SEPHIRA_OPENCODE_DB", dbPath)

	cpPath := filepath.Join(t.TempDir(), "opencode.checkpoint.json")
	cp, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("OpenCheckpoint: %v", err)
	}
	first, err := cp.Import(dbPath)
	if err != nil || len(first) != 3 {
		t.Fatalf("first Import = (%d, %v), want 3", len(first), err)
	}
	cp2, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("reopen checkpoint: %v", err)
	}
	second, err := cp2.Import(dbPath)
	if err != nil || len(second) != 0 {
		t.Fatalf("second Import = (%d, %v), want 0", len(second), err)
	}
	if cp2.Entries[filepath.Clean(dbPath)].Count != 3 {
		t.Errorf("checkpoint count = %d, want 3", cp2.Entries[filepath.Clean(dbPath)].Count)
	}
}

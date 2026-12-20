package windsurf

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type fixtureMsg struct {
	key   string
	value string
}

func makeDB(t *testing.T, path string, msgs []fixtureMsg, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open fixture db: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE ItemTable(key TEXT, value BLOB)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	for _, m := range msgs {
		if _, err := db.Exec(`INSERT INTO ItemTable(key, value) VALUES (?, ?)`, m.key, []byte(m.value)); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
}

func chatJSON(convID string) string {
	return `{"conversationId":"` + convID + `","messages":[` +
		`{"role":"user","text":"How do I exit vim?","timestamp":"2026-01-02T03:04:05Z"},` +
		`{"role":"assistant","content":[{"type":"text","text":"Press Esc then :q!"}],"timestamp":"2026-01-02T03:04:06Z"}` +
		`]}`
}

func TestDefaultDirDetectAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "User")
	t.Setenv("SEPHIRA_WINDSURF_DIR", user)
	got, exists, err := Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if got != user || exists {
		t.Fatalf("Detect = (%q, %v), want (%q, false)", got, exists, user)
	}
	if d, err := DefaultDir(); err != nil || d != user {
		t.Fatalf("DefaultDir = (%q, %v), want %q", d, err, user)
	}
	if err := os.MkdirAll(user, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	got, exists, err = Detect()
	if err != nil || got != user || !exists {
		t.Fatalf("Detect after mkdir = (%q, %v, %v)", got, exists, err)
	}
}

func TestReadSyntheticDB(t *testing.T) {
	user := t.TempDir()
	global := filepath.Join(user, "globalStorage", "state.vscdb")
	workspace := filepath.Join(user, "workspaceStorage", "abc123hash", "state.vscdb")
	mtime := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	makeDB(t, global, []fixtureMsg{
		{key: "workbench.panel.aichat.view.aichat.chatdata", value: chatJSON("conv-global")},
		{key: "some.unrelated.setting", value: `{"theme":"dark","role":"user","text":"ignored"}`},
	}, mtime)
	makeDB(t, workspace, []fixtureMsg{
		{key: "composer.bubbles", value: chatJSON("conv-ws")},
		{key: "workbench.panel.chat.broken", value: `not valid json at all`},
		{key: "workbench.panel.chat.missingrole", value: `{"messages":[{"text":"no role here"}]}`},
	}, mtime)
	t.Setenv("SEPHIRA_WINDSURF_DIR", user)

	files, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("got %d dbs, want 2: %v", len(files), files)
	}
	future := time.Now().Add(24 * time.Hour)
	if files, err := Discover(future); err != nil || len(files) != 0 {
		t.Fatalf("Discover future = (%v, %v), want empty", files, err)
	}

	eps, err := Read(global)
	if err != nil {
		t.Fatalf("Read global: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("global got %d episodes, want 2: %+v", len(eps), eps)
	}
	if eps[0].Source != "windsurf" || eps[0].Role != "user" || eps[0].Text != "How do I exit vim?" {
		t.Errorf("episode 0 = %+v", eps[0])
	}
	if eps[0].ConversationID != "conv-global" || eps[0].Project != "" {
		t.Errorf("episode 0 metadata = %+v", eps[0])
	}
	if !eps[0].TS.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("episode 0 ts = %v", eps[0].TS)
	}
	if eps[1].Role != "assistant" || eps[1].Text != "Press Esc then :q!" {
		t.Errorf("episode 1 = %+v", eps[1])
	}

	wsEps, err := Read(workspace)
	if err != nil {
		t.Fatalf("Read workspace: %v", err)
	}
	if len(wsEps) != 2 {
		t.Fatalf("workspace got %d episodes, want 2: %+v", len(wsEps), wsEps)
	}
	if wsEps[0].Project != "abc123hash" || wsEps[0].ConversationID != "conv-ws" {
		t.Errorf("workspace metadata = %+v", wsEps[0])
	}
}

func TestFallbackMtimeAndKeyConversationID(t *testing.T) {
	user := t.TempDir()
	mtime := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	dbPath := filepath.Join(user, "globalStorage", "state.vscdb")
	makeDB(t, dbPath, []fixtureMsg{
		{key: "aichat.simple", value: `[{"role":"user","content":"no timestamp or id"}]`},
	}, mtime)
	eps, err := Read(dbPath)
	if err != nil || len(eps) != 1 {
		t.Fatalf("Read = (%d, %v)", len(eps), err)
	}
	if eps[0].ConversationID != "aichat.simple" {
		t.Errorf("conversation id = %q", eps[0].ConversationID)
	}
	if !eps[0].TS.Equal(mtime) {
		t.Errorf("fallback ts = %v, want %v", eps[0].TS, mtime)
	}
}

func TestCheckpointIdempotent(t *testing.T) {
	user := t.TempDir()
	mtime := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	dbPath := filepath.Join(user, "globalStorage", "state.vscdb")
	makeDB(t, dbPath, []fixtureMsg{
		{key: "aichat.chatdata", value: chatJSON("conv-1")},
	}, mtime)
	t.Setenv("SEPHIRA_WINDSURF_DIR", user)

	cpPath := filepath.Join(t.TempDir(), "windsurf.checkpoint.json")
	cp, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("OpenCheckpoint: %v", err)
	}
	first, err := cp.Import(dbPath)
	if err != nil || len(first) != 2 {
		t.Fatalf("first Import = (%d, %v), want 2", len(first), err)
	}
	cp2, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("reopen checkpoint: %v", err)
	}
	second, err := cp2.Import(dbPath)
	if err != nil || len(second) != 0 {
		t.Fatalf("second Import = (%d, %v), want 0", len(second), err)
	}
	if cp2.Entries[filepath.Clean(dbPath)].Count != 2 {
		t.Errorf("checkpoint count = %d, want 2", cp2.Entries[filepath.Clean(dbPath)].Count)
	}

	missing := filepath.Join(t.TempDir(), "nope")
	t.Setenv("SEPHIRA_WINDSURF_DIR", missing)
	if files, err := Discover(time.Time{}); err != nil || len(files) != 0 {
		t.Fatalf("Discover missing = (%v, %v), want empty nil error", files, err)
	}
}

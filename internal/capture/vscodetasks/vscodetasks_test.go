package vscodetasks

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRead(t *testing.T) {
	taskDir, err := filepath.Abs(filepath.Join("testdata", "tasks", "t1"))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	eps, err := Read(taskDir, "source-x")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("got %d episodes, want 2: %+v", len(eps), eps)
	}
	if eps[0].Source != "source-x" || eps[0].Role != "user" || eps[0].Text != "Shared task prompt" {
		t.Errorf("episode 0 = %+v", eps[0])
	}
	if eps[0].ConversationID != "t1" || eps[0].Project != "/tmp/shared-demo" {
		t.Errorf("episode 0 metadata = %+v", eps[0])
	}
	if eps[1].Text != "Shared task reply" || eps[1].Role != "assistant" {
		t.Errorf("episode 1 = %+v", eps[1])
	}
	if !eps[1].TS.Equal(time.Date(2026, 2, 3, 12, 0, 4, 0, time.UTC)) {
		t.Errorf("episode 1 ts = %v", eps[1].TS)
	}
}

func TestMalformedEntriesSkipped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "task-m")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	history := `[
		null,
		{"role": "user"},
		{"role": "assistant", "content": "   "},
		{"role": "user", "content": 7},
		{"role": "assistant", "content": [{"type": "text"}]},
		{"role": "user", "content": "ok", "ts": 1770000000}
	]`
	if err := os.WriteFile(filepath.Join(dir, "api_conversation_history.json"), []byte(history), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	eps, err := Read(dir, "s")
	if err != nil || len(eps) != 1 || eps[0].Text != "ok" {
		t.Fatalf("Read = (%+v, %v), want only good entry", eps, err)
	}
	if !eps[0].TS.Equal(time.Unix(1770000000, 0).UTC()) {
		t.Errorf("ts = %v, want unix 1770000000", eps[0].TS)
	}
}

func TestEmptyAndMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "task-e")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, "api_conversation_history.json")
	if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if eps, err := Read(dir, "s"); err != nil || len(eps) != 0 {
		t.Fatalf("empty read = (%+v, %v), want empty", eps, err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if eps, err := Read(dir, "s"); err != nil || len(eps) != 0 {
		t.Fatalf("corrupt read = (%+v, %v), want empty", eps, err)
	}
	tasks, err := Discover(filepath.Join(t.TempDir(), "missing"), time.Time{})
	if err != nil || len(tasks) != 0 {
		t.Fatalf("Discover missing = (%v, %v), want empty nil error", tasks, err)
	}
}

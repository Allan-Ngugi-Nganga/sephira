package cline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, parts ...string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join(append([]string{"testdata"}, parts...)...))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	return p
}

func writeTask(t *testing.T, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "task-x")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api_conversation_history.json"), []byte(content), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	return dir
}

func TestDefaultDirAndDetect(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "tasks")
	t.Setenv("SEPHIRA_CLINE_DIR", sub)

	got, exists, err := Detect()
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if got != sub || exists {
		t.Fatalf("Detect = (%q, %v), want (%q, false)", got, exists, sub)
	}
	if d, err := DefaultDir(); err != nil || d != sub {
		t.Fatalf("DefaultDir = (%q, %v), want %q", d, err, sub)
	}
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	got, exists, err = Detect()
	if err != nil || got != sub || !exists {
		t.Fatalf("Detect after mkdir = (%q, %v, %v)", got, exists, err)
	}
}

func TestRead(t *testing.T) {
	taskDir := fixture(t, "tasks", "task-1")
	eps, err := Read(taskDir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 3 {
		t.Fatalf("got %d episodes, want 3: %+v", len(eps), eps)
	}
	first := eps[0]
	if first.Source != "cline" || first.Role != "user" || first.Text != "How do I run the tests?" {
		t.Errorf("episode 0 = %+v", first)
	}
	if first.ConversationID != "task-1" || first.Project != "/tmp/cline-demo" {
		t.Errorf("episode 0 metadata = %+v", first)
	}
	if !first.TS.Equal(time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("episode 0 ts = %v", first.TS)
	}
	second := eps[1]
	if second.Role != "assistant" || second.Text != "Run make check.\nThen make build." {
		t.Errorf("episode 1 = %+v", second)
	}
	if !second.TS.Equal(time.Date(2026, 2, 1, 10, 0, 5, 0, time.UTC)) || second.Project != "" {
		t.Errorf("episode 1 metadata = %+v", second)
	}
	last := eps[2]
	if last.Role != "assistant" || last.Text != "Final answer." || last.ConversationID != "task-1" {
		t.Errorf("episode 2 = %+v", last)
	}
	info, err := os.Stat(filepath.Join(taskDir, "api_conversation_history.json"))
	if err != nil {
		t.Fatalf("stat fixture: %v", err)
	}
	if !last.TS.Equal(info.ModTime().UTC()) {
		t.Errorf("fallback ts = %v, want mtime %v", last.TS, info.ModTime().UTC())
	}
}

func TestMalformedSkipped(t *testing.T) {
	taskDir := writeTask(t, `[
		"not an object",
		null,
		{"role": "user", "content": "   "},
		{"role": "assistant", "content": 42},
		{"role": "system", "content": "ignored"},
		{"role": "user", "content": [{"type": "image", "text": "x"}]},
		{"role": "user", "content": "bad timestamp", "timestamp": "not-a-time"},
		{"role": "user", "content": "good", "timestamp": "2026-02-01T10:00:00Z"}
	]`)
	eps, err := Read(taskDir)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 1 || eps[0].Text != "good" {
		t.Fatalf("got %+v, want only the good entry", eps)
	}

	corrupt := writeTask(t, "not json at all")
	eps, err = Read(corrupt)
	if err != nil || len(eps) != 0 {
		t.Fatalf("corrupt history = (%+v, %v), want empty nil error", eps, err)
	}
}

func TestReadEmpty(t *testing.T) {
	taskDir := writeTask(t, "[]")
	eps, err := Read(taskDir)
	if err != nil || len(eps) != 0 {
		t.Fatalf("empty history = (%+v, %v), want empty nil error", eps, err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := Read(missing); err == nil {
		t.Fatal("Read missing task dir: want error")
	}
}

func TestDiscover(t *testing.T) {
	t.Setenv("SEPHIRA_CLINE_DIR", fixture(t, "tasks"))
	tasks, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(tasks) != 1 || filepath.Base(tasks[0]) != "task-1" {
		t.Fatalf("tasks = %v, want one task-1", tasks)
	}
	tasks, err = Discover(time.Now().Add(24 * time.Hour))
	if err != nil || len(tasks) != 0 {
		t.Fatalf("Discover future = (%v, %v), want empty", tasks, err)
	}
	t.Setenv("SEPHIRA_CLINE_DIR", filepath.Join(t.TempDir(), "does-not-exist"))
	tasks, err = Discover(time.Time{})
	if err != nil || len(tasks) != 0 {
		t.Fatalf("Discover missing = (%v, %v), want empty nil error", tasks, err)
	}
}

func TestCheckpointIdempotent(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(fixture(t, "tasks", "task-1"), "api_conversation_history.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	taskDir := writeTask(t, string(data))
	history := filepath.Join(taskDir, "api_conversation_history.json")
	cpPath := filepath.Join(t.TempDir(), "state", "cline.checkpoint.json")

	cp, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("OpenCheckpoint: %v", err)
	}
	eps, err := cp.Import(taskDir)
	if err != nil || len(eps) != 3 {
		t.Fatalf("first Import = (%d, %v), want 3", len(eps), err)
	}
	if _, err := os.Stat(cpPath); err != nil {
		t.Fatalf("checkpoint file not written: %v", err)
	}
	eps, err = cp.Import(taskDir)
	if err != nil || len(eps) != 0 {
		t.Fatalf("second Import = (%d, %v), want 0", len(eps), err)
	}
	reopened, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	eps, err = reopened.Import(taskDir)
	if err != nil || len(eps) != 0 {
		t.Fatalf("Import after reopen = (%d, %v), want 0", len(eps), err)
	}

	// Same size, new modtime: the stamp changed, so it re-reads.
	later := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(history, later, later); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	eps, err = reopened.Import(taskDir)
	if err != nil || len(eps) != 3 {
		t.Fatalf("Import after mtime change = (%d, %v), want 3", len(eps), err)
	}
	if eps, err := reopened.Import(taskDir); err != nil || len(eps) != 0 {
		t.Fatalf("Import after re-stamp = (%d, %v), want 0", len(eps), err)
	}

	// New size and content: one extra entry appears exactly once.
	updated := strings.TrimSpace(string(data))
	updated = strings.TrimSuffix(updated, "]")
	updated += `,
  {"role": "user", "content": "follow-up", "timestamp": "2026-02-01T10:01:00Z"}
]
`
	if err := os.WriteFile(history, []byte(updated), 0o600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	eps, err = reopened.Import(taskDir)
	if err != nil || len(eps) != 4 {
		t.Fatalf("Import after resize = (%d, %v), want 4", len(eps), err)
	}
	if eps, err := reopened.Import(taskDir); err != nil || len(eps) != 0 {
		t.Fatalf("final Import = (%d, %v), want 0", len(eps), err)
	}
}

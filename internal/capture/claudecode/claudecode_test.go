package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	return p
}

func TestDefaultDirAndDetect(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "projects")
	t.Setenv("SEPHIRA_CLAUDE_DIR", sub)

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

func TestReadSessionOne(t *testing.T) {
	eps, err := Read(fixture(t, "session-1.jsonl"))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 3 {
		t.Fatalf("got %d episodes, want 3: %+v", len(eps), eps)
	}
	if eps[0].Source != "claude-code" || eps[0].Role != "user" || eps[0].Text != "How do I exit vim?" {
		t.Errorf("episode 0 = %+v", eps[0])
	}
	if eps[0].ConversationID != "sess-1" || eps[0].Project != "/tmp/demo" {
		t.Errorf("episode 0 metadata = %+v", eps[0])
	}
	if !eps[0].TS.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Errorf("episode 0 ts = %v", eps[0].TS)
	}
	if eps[1].Role != "assistant" || !strings.Contains(eps[1].Text, "Press Esc") {
		t.Errorf("episode 1 = %+v", eps[1])
	}
	if eps[2].Role != "assistant" || !strings.Contains(eps[2].Text, "tool_use Bash") || !strings.Contains(eps[2].Text, "ls -la") {
		t.Errorf("episode 2 tool_use = %+v", eps[2])
	}
	// The file-history-snapshot line must be skipped without error.
}

func TestReadSessionTwoBlocks(t *testing.T) {
	eps, err := Read(fixture(t, filepath.Join("proj-a", "session-2.jsonl")))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 3 {
		t.Fatalf("got %d episodes, want 3: %+v", len(eps), eps)
	}
	if eps[0].Text != "Read the README" || eps[0].Role != "user" {
		t.Errorf("episode 0 = %+v", eps[0])
	}
	if !strings.Contains(eps[1].Text, "tool_use Read") || !strings.Contains(eps[1].Text, "/tmp/other/README.md") {
		t.Errorf("episode 1 tool_use = %+v", eps[1])
	}
	if eps[2].Text != "The README explains the build steps." || eps[2].Role != "assistant" {
		t.Errorf("episode 2 = %+v", eps[2])
	}
	for _, e := range eps {
		if e.ConversationID != "sess-2" || e.Project != "/tmp/other" {
			t.Errorf("metadata = %+v", e)
		}
	}
}

func TestMalformedLinesSkipped(t *testing.T) {
	data, err := os.ReadFile(fixture(t, "session-1.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	bad := strings.Join([]string{
		"",
		"not json at all",
		"{",
		`{"type":"summary","summary":"ignored"}`,
		`{"type":"user","timestamp":"not-a-time","message":{"content":"bad ts"}}`,
		`{"type":"assistant","timestamp":"2026-01-02T03:04:09Z","message":{"content":[{"type":"text","text":"ok after junk"}]}}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "mixed.jsonl")
	if err := os.WriteFile(path, append(data, []byte(bad)...), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	eps, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 4 {
		t.Fatalf("got %d episodes, want 4: %+v", len(eps), eps)
	}
	last := eps[3]
	if last.Text != "ok after junk" {
		t.Errorf("last text = %q", last.Text)
	}
	if last.ConversationID != "mixed" {
		t.Errorf("conversation id fallback = %q, want file base name", last.ConversationID)
	}
	if last.Project != "" {
		t.Errorf("project = %q, want empty when cwd missing", last.Project)
	}
}

func TestReadLongToolUseIsCapped(t *testing.T) {
	long := strings.Repeat("x", 2000)
	line := `{"type":"assistant","sessionId":"s","cwd":"/p","timestamp":"2026-01-02T03:04:05Z","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"` + long + `"}}]}}` + "\n"
	path := filepath.Join(t.TempDir(), "long.jsonl")
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	eps, err := Read(path)
	if err != nil || len(eps) != 1 {
		t.Fatalf("Read = (%d, %v)", len(eps), err)
	}
	if n := len([]rune(eps[0].Text)); n > len("tool_use Bash: ")+maxSummaryRunes+1 {
		t.Errorf("tool summary not capped: %d runes", n)
	}
}

func TestDiscover(t *testing.T) {
	t.Setenv("SEPHIRA_CLAUDE_DIR", fixture(t, ""))
	files, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("got %d files, want 2: %v", len(files), files)
	}
	future := time.Now().Add(24 * time.Hour)
	files, err = Discover(future)
	if err != nil {
		t.Fatalf("Discover future: %v", err)
	}
	if len(files) != 0 {
		t.Fatalf("got %d files after future checkpoint, want 0", len(files))
	}

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	t.Setenv("SEPHIRA_CLAUDE_DIR", missing)
	files, err = Discover(time.Time{})
	if err != nil || len(files) != 0 {
		t.Fatalf("Discover missing = (%v, %v), want empty nil error", files, err)
	}
}

func TestCheckpointImportIdempotent(t *testing.T) {
	data, err := os.ReadFile(fixture(t, "session-1.jsonl"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	dir := t.TempDir()
	session := filepath.Join(dir, "session-1.jsonl")
	if err := os.WriteFile(session, data, 0o600); err != nil {
		t.Fatalf("write session: %v", err)
	}
	cpPath := filepath.Join(dir, "state", "checkpoint.json")

	cp, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("OpenCheckpoint: %v", err)
	}
	eps, err := cp.Import(session)
	if err != nil {
		t.Fatalf("first Import: %v", err)
	}
	if len(eps) != 3 {
		t.Fatalf("first Import got %d episodes, want 3", len(eps))
	}
	if _, err := os.Stat(cpPath); err != nil {
		t.Fatalf("checkpoint file not written: %v", err)
	}

	// Same checkpoint, re-run: nothing new.
	eps, err = cp.Import(session)
	if err != nil || len(eps) != 0 {
		t.Fatalf("second Import = (%d, %v), want (0, nil)", len(eps), err)
	}

	// Simulate a restart: reload from disk, still nothing new.
	reopened, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("reopen checkpoint: %v", err)
	}
	eps, err = reopened.Import(session)
	if err != nil || len(eps) != 0 {
		t.Fatalf("Import after reopen = (%d, %v), want (0, nil)", len(eps), err)
	}

	// Appended content is imported exactly once.
	extra := `{"type":"user","sessionId":"sess-1","cwd":"/tmp/demo","timestamp":"2026-01-02T03:05:00Z","message":{"content":"a follow-up"}}` + "\n"
	f, err := os.OpenFile(session, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open append: %v", err)
	}
	if _, err := f.WriteString(extra); err != nil {
		t.Fatalf("append: %v", err)
	}
	f.Close()
	eps, err = reopened.Import(session)
	if err != nil || len(eps) != 1 || eps[0].Text != "a follow-up" {
		t.Fatalf("append Import = (%+v, %v), want one new episode", eps, err)
	}
	eps, err = reopened.Import(session)
	if err != nil || len(eps) != 0 {
		t.Fatalf("final Import = (%d, %v), want (0, nil)", len(eps), err)
	}
}

func TestReadFromLeavesPartialLine(t *testing.T) {
	first := `{"type":"user","sessionId":"s","timestamp":"2026-01-02T03:04:05Z","message":{"content":"one"}}` + "\n"
	second := `{"type":"user","sessionId":"s","timestamp":"2026-01-02T03:04:06Z","message":{"content":"two"}}` + "\n"
	path := filepath.Join(t.TempDir(), "partial.jsonl")
	half := len(second) / 2
	if err := os.WriteFile(path, []byte(first+second[:half]), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	eps, off, err := ReadFrom(path, 0)
	if err != nil || len(eps) != 1 {
		t.Fatalf("ReadFrom = (%d, %d, %v), want 1 episode", len(eps), off, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := f.WriteString(second[half:]); err != nil {
		t.Fatalf("append: %v", err)
	}
	f.Close()

	eps, off2, err := ReadFrom(path, off)
	if err != nil || len(eps) != 1 || eps[0].Text != "two" {
		t.Fatalf("ReadFrom rest = (%+v, %d, %v)", eps, off2, err)
	}
	if off2 <= off {
		t.Fatalf("offset did not advance: %d -> %d", off, off2)
	}
}

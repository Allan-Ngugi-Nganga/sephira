package gemini

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const sessionFixture = "tmp/abc123/chats/session-one.json"

func TestDiscover(t *testing.T) {
	t.Setenv("SEPHIRA_GEMINI_DIR", "testdata")
	files, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("got %d files, want 2: %v", len(files), files)
	}
	future, err := Discover(time.Now().Add(24 * time.Hour))
	if err != nil {
		t.Fatalf("Discover future: %v", err)
	}
	if len(future) != 0 {
		t.Fatalf("got %d files after future since, want 0", len(future))
	}
	t.Setenv("SEPHIRA_GEMINI_DIR", t.TempDir())
	empty, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover missing: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("got %d files from missing dir, want 0", len(empty))
	}
}

func TestDetect(t *testing.T) {
	t.Setenv("SEPHIRA_GEMINI_DIR", "testdata")
	if _, exists, err := Detect(); err != nil || !exists {
		t.Fatalf("Detect on testdata = exists %v err %v", exists, err)
	}
	t.Setenv("SEPHIRA_GEMINI_DIR", filepath.Join(t.TempDir(), "missing"))
	if _, exists, err := Detect(); err != nil || exists {
		t.Fatalf("Detect on missing = exists %v err %v", exists, err)
	}
}

func TestRead(t *testing.T) {
	eps, err := Read(filepath.Join("testdata", sessionFixture))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 5 {
		t.Fatalf("got %d episodes, want 5: %+v", len(eps), eps)
	}
	want := []struct {
		role string
		text string
	}{
		{"user", "Synthetic Gemini question"},
		{"assistant", "Synthetic Gemini reply one"},
		{"assistant", "Synthetic Gemini reply two"},
		{"user", "Nested content part"},
		{"assistant", "Type-only model role"},
	}
	for i, w := range want {
		if eps[i].Source != Source {
			t.Errorf("ep %d source = %q", i, eps[i].Source)
		}
		if eps[i].Role != w.role {
			t.Errorf("ep %d role = %q, want %q", i, eps[i].Role, w.role)
		}
		if eps[i].Text != w.text {
			t.Errorf("ep %d text = %q, want %q", i, eps[i].Text, w.text)
		}
		if eps[i].ConversationID != "session-one" {
			t.Errorf("ep %d conv = %q", i, eps[i].ConversationID)
		}
		if eps[i].Project != "abc123" {
			t.Errorf("ep %d project = %q", i, eps[i].Project)
		}
		if eps[i].TS.IsZero() {
			t.Errorf("ep %d ts is zero", i)
		}
	}
}

func TestReadArrayForm(t *testing.T) {
	eps, err := Read(filepath.Join("testdata", "tmp", "abc123", "chats", "array.json"))
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("got %d episodes, want 2: %+v", len(eps), eps)
	}
	if eps[0].Role != "user" || eps[1].Role != "assistant" {
		t.Fatalf("unexpected roles: %q, %q", eps[0].Role, eps[1].Role)
	}
	if eps[0].ConversationID != "array" || eps[0].Project != "abc123" {
		t.Fatalf("unexpected meta: %+v", eps[0])
	}
}

func TestReadMalformed(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	eps, err := Read(bad)
	if err != nil {
		t.Fatalf("Read malformed returned error: %v", err)
	}
	if len(eps) != 0 {
		t.Fatalf("got %d episodes from malformed file, want 0", len(eps))
	}
}

func TestCheckpointIdempotent(t *testing.T) {
	fixture := filepath.Join("testdata", sessionFixture)
	cpPath := filepath.Join(t.TempDir(), "gemini.checkpoint.json")
	cp, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("OpenCheckpoint: %v", err)
	}
	first, err := cp.Import(fixture)
	if err != nil {
		t.Fatalf("first Import: %v", err)
	}
	if len(first) != 5 {
		t.Fatalf("first Import got %d episodes, want 5", len(first))
	}
	second, err := cp.Import(fixture)
	if err != nil {
		t.Fatalf("second Import: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second Import got %d episodes, want 0", len(second))
	}
	reopened, err := OpenCheckpoint(cpPath)
	if err != nil {
		t.Fatalf("reopen checkpoint: %v", err)
	}
	third, err := reopened.Import(fixture)
	if err != nil {
		t.Fatalf("third Import: %v", err)
	}
	if len(third) != 0 {
		t.Fatalf("third Import got %d episodes, want 0", len(third))
	}
}

func TestReadModelNamedType(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "session-qwen.json")
	chat := `{"sessionId":"s1","projectHash":"h","messages":[
	  {"type":"user","content":"build the admin module","timestamp":"2026-01-02T03:04:06Z"},
	  {"type":"qwen","content":"Here is the admin module","timestamp":"2026-01-02T03:04:07Z"},
	  {"type":"info","content":"context compressed","timestamp":"2026-01-02T03:04:08Z"}]}`
	if err := os.WriteFile(file, []byte(chat), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	eps, err := Read(file)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(eps) != 2 {
		t.Fatalf("got %d episodes, want 2 (user + qwen assistant): %+v", len(eps), eps)
	}
	if eps[1].Role != "assistant" || eps[1].Text != "Here is the admin module" {
		t.Fatalf("qwen message = %+v, want assistant", eps[1])
	}
}

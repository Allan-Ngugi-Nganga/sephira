package codex

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

const fixtureRel = "sessions/2025/06/12/rollout-2025-06-12T10-15-30-11111111-2222-3333-4444-555555555555.jsonl"

func TestDiscover(t *testing.T) {
	t.Setenv("SEPHIRA_CODEX_DIR", "testdata")
	files, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1: %v", len(files), files)
	}
	if filepath.Base(files[0]) != filepath.Base(fixtureRel) {
		t.Fatalf("unexpected file %q", files[0])
	}

	future, err := Discover(time.Now().Add(24 * time.Hour))
	if err != nil {
		t.Fatalf("Discover future: %v", err)
	}
	if len(future) != 0 {
		t.Fatalf("got %d files after future since, want 0", len(future))
	}

	t.Setenv("SEPHIRA_CODEX_DIR", t.TempDir())
	empty, err := Discover(time.Time{})
	if err != nil {
		t.Fatalf("Discover missing: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("got %d files from missing dir, want 0", len(empty))
	}
}

func TestDetect(t *testing.T) {
	t.Setenv("SEPHIRA_CODEX_DIR", "testdata")
	if _, exists, err := Detect(); err != nil || !exists {
		t.Fatalf("Detect on testdata = exists %v err %v", exists, err)
	}
	t.Setenv("SEPHIRA_CODEX_DIR", filepath.Join(t.TempDir(), "missing"))
	if _, exists, err := Detect(); err != nil || exists {
		t.Fatalf("Detect on missing = exists %v err %v", exists, err)
	}
}

func TestRead(t *testing.T) {
	eps, err := Read(filepath.Join("testdata", fixtureRel))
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
		{"user", "Synthetic question about tests"},
		{"assistant", "Synthetic answer about tests"},
		{"user", "Synthetic follow up"},
		{"assistant", "Synthetic agent event"},
		{"assistant", "tool_use shell: go test ./..."},
	}
	const convID = "11111111-2222-3333-4444-555555555555"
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
		if eps[i].ConversationID != convID {
			t.Errorf("ep %d conv = %q, want %q", i, eps[i].ConversationID, convID)
		}
		if eps[i].Project != "/home/dev/demo" {
			t.Errorf("ep %d project = %q", i, eps[i].Project)
		}
		if eps[i].TS.IsZero() {
			t.Errorf("ep %d ts is zero", i)
		}
	}
}

func TestCheckpointIdempotent(t *testing.T) {
	fixture := filepath.Join("testdata", fixtureRel)
	cpPath := filepath.Join(t.TempDir(), "codex.checkpoint.json")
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

func TestDefaultDirUsesCodexHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SEPHIRA_CODEX_DIR", "")
	codexHome := filepath.Join(t.TempDir(), "custom-codex")
	t.Setenv("CODEX_HOME", codexHome)
	day := filepath.Join(codexHome, "sessions", "2025", "06", "12")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("testdata", fixtureRel))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(day, filepath.Base(fixtureRel)), data, 0o644); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Detect()
	if err != nil || !exists || got != codexHome {
		t.Fatalf("Detect with CODEX_HOME = %q exists=%v err=%v, want %q", got, exists, err, codexHome)
	}
	files, err := Discover(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Dir(files[0]) != day {
		t.Fatalf("Discover with CODEX_HOME = %v", files)
	}
	t.Setenv("CODEX_HOME", "")
	if got, err := DefaultDir(); err != nil || got != filepath.Join(home, ".codex") {
		t.Fatalf("fallback DefaultDir = %q err=%v, want ~/.codex", got, err)
	}
}

func TestIncrementalImportKeepsSessionCwd(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rollout-2025-06-12T10-15-30-11111111-2222-3333-4444-555555555555.jsonl")
	meta := `{"timestamp":"2025-06-12T10:15:30.000Z","type":"session_meta","payload":{"id":"11111111-2222-3333-4444-555555555555","timestamp":"2025-06-12T10:15:30.000Z","cwd":"/home/dev/demo"}}` + "\n"
	firstLine := `{"timestamp":"2025-06-12T10:15:31.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"first"}]}}` + "\n"
	if err := os.WriteFile(file, []byte(meta+firstLine), 0o644); err != nil {
		t.Fatal(err)
	}
	cp, err := OpenCheckpoint(filepath.Join(t.TempDir(), "codex.checkpoint.json"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := cp.Import(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || first[0].Project != "/home/dev/demo" {
		t.Fatalf("first import = %+v", first)
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"timestamp":"2025-06-12T10:15:32.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"second"}]}}` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := cp.Import(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 {
		t.Fatalf("second import got %d episodes, want 1", len(second))
	}
	if second[0].Project != "/home/dev/demo" {
		t.Fatalf("second import dropped cwd: project=%q, episode=%+v", second[0].Project, second[0])
	}
}

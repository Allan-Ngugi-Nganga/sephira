package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorListsSources(t *testing.T) {
	claudeDir, hermesDB := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)

	var out bytes.Buffer
	if err := runDoctor(nil, &out); err != nil {
		t.Fatalf("runDoctor: %v", err)
	}
	s := out.String()
	if !strings.Contains(s, "SOURCE") || !strings.Contains(s, "PATH") {
		t.Fatalf("doctor output missing header: %q", s)
	}
	found := false
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "claude-code") {
			found = true
			if !strings.Contains(line, claudeDir) {
				t.Fatalf("claude-code row path missing: %q", line)
			}
			if !strings.Contains(line, "yes") || !strings.Contains(line, " 1 ") {
				t.Fatalf("claude-code row should show exists=yes files=1: %q", line)
			}
		}
		if strings.HasPrefix(line, "hermes") && !strings.Contains(line, hermesDB) {
			t.Fatalf("hermes row path missing: %q", line)
		}
	}
	if !found {
		t.Fatalf("doctor output missing claude-code row: %q", s)
	}
}

func TestCaptureAllContinuesAfterSourceError(t *testing.T) {
	_, hermesDB := setupFixtures(t)
	blocked := filepath.Join(t.TempDir(), "blocked")
	sub := filepath.Join(blocked, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sub, "s.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o755) })
	t.Setenv("SEPHIRA_CLAUDE_DIR", blocked)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)

	var out bytes.Buffer
	args := []string{"-source", "all", "-db", filepath.Join(t.TempDir(), "sephira.db"),
		"-checkpoint-dir", t.TempDir()}
	err := runCapture(context.Background(), args, &out)
	if err == nil {
		t.Fatalf("expected an error for the blocked source, got nil; output: %q", out.String())
	}
	if !strings.Contains(out.String(), "claude-code: error:") {
		t.Fatalf("expected claude-code error line, output: %q", out.String())
	}
	if !strings.Contains(out.String(), "hermes: 2 new episodes") {
		t.Fatalf("hermes should still be captured after claude-code failed, output: %q", out.String())
	}
}

func TestDoctorJSON(t *testing.T) {
	claudeDir, hermesDB := setupFixtures(t)
	t.Setenv("SEPHIRA_CLAUDE_DIR", claudeDir)
	t.Setenv("SEPHIRA_HERMES_DB", hermesDB)
	var out bytes.Buffer
	if err := runDoctor([]string{"-json"}, &out); err != nil {
		t.Fatalf("runDoctor -json: %v", err)
	}
	var rows []doctorJSON
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatalf("doctor -json output not JSON: %v\n%s", err, out.String())
	}
	if len(rows) == 0 {
		t.Fatalf("no rows")
	}
	seen := false
	for _, r := range rows {
		if r.Name == "claude-code" {
			seen = true
			if !r.Exists || r.Files != 1 || r.Path != claudeDir {
				t.Fatalf("claude-code row = %+v", r)
			}
		}
	}
	if !seen {
		t.Fatalf("claude-code row missing: %+v", rows)
	}
}

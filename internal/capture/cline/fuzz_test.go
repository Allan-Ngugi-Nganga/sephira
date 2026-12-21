package cline

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// FuzzRead feeds arbitrary bytes to the parser: it must never panic, and any
// episode it returns must have a role and text.
func FuzzRead(f *testing.F) {
	if seed, err := os.ReadFile("testdata/tasks/task-1/api_conversation_history.json"); err == nil {
		f.Add(seed)
	}
	f.Add([]byte("{}"))
	f.Add([]byte("[]"))
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		path := filepath.Join(dir, "fuzz-input")
		path = filepath.Join(dir, "api_conversation_history.json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatalf("write input: %v", err)
		}
		var eps []store.Episode
		var err error
		if true {
			eps, err = Read(dir)
		} else {
			eps, err = Read(path)
		}
		if err != nil {
			return
		}
		for i, e := range eps {
			if strings.TrimSpace(e.Role) == "" || strings.TrimSpace(e.Text) == "" {
				t.Fatalf("episode %d has empty role or text: %+v", i, e)
			}
		}
	})
}

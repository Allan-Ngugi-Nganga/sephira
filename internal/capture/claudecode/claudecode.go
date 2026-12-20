// Package claudecode captures conversations stored by Claude Code as JSONL
// session files under ~/.claude/projects (override with SEPHIRA_CLAUDE_DIR).
package claudecode

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	// Source is the episode source tag for this adapter.
	Source = "claude-code"
	// maxSummaryRunes caps a tool_use summary so long commands do not bloat episodes.
	maxSummaryRunes = 500
)

// DefaultDir returns the Claude Code projects directory: SEPHIRA_CLAUDE_DIR if
// set, otherwise ~/.claude/projects.
func DefaultDir() (string, error) {
	if p := os.Getenv("SEPHIRA_CLAUDE_DIR"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// Detect reports where Claude Code keeps its history and whether that
// directory exists.
func Detect() (path string, exists bool, err error) {
	path, err = DefaultDir()
	if err != nil {
		return "", false, err
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return path, false, nil
		}
		return path, false, fmt.Errorf("stat claude dir: %w", statErr)
	}
	return path, info.IsDir(), nil
}

// Discover lists *.jsonl session files whose modification time is after since.
// A zero since matches every file. A missing directory yields an empty result.
func Discover(since time.Time) ([]string, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return discoverIn(dir, since)
}

func discoverIn(dir string, since time.Time) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		if !since.IsZero() && !info.ModTime().After(since) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("discover sessions: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

// Read parses every session line in file into episodes.
func Read(file string) ([]store.Episode, error) {
	eps, _, err := ReadFrom(file, 0)
	return eps, err
}

// ReadFrom parses complete lines in file starting at byte offset. It returns the
// episodes and the new offset just past the last processed line. A trailing line
// without a newline is left for a later call.
func ReadFrom(file string, offset int64) ([]store.Episode, int64, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, offset, fmt.Errorf("open session: %w", err)
	}
	defer f.Close()
	if offset < 0 {
		offset = 0
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, fmt.Errorf("seek session: %w", err)
	}

	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	r := bufio.NewReader(f)
	var eps []store.Episode
	consumed := offset
	for {
		line, readErr := r.ReadBytes('\n')
		if len(line) > 0 {
			if line[len(line)-1] == '\n' {
				eps = append(eps, parseLine(line, base)...)
				consumed += int64(len(line))
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return eps, consumed, fmt.Errorf("read session: %w", readErr)
		}
	}
	return eps, consumed, nil
}

type rawLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
	Message   struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type contentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// parseLine converts one JSONL line into zero or more episodes. Lines it does
// not understand are skipped, never fatal.
func parseLine(line []byte, fallbackID string) []store.Episode {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	var raw rawLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return nil
	}
	role := raw.Type
	if role != "user" && role != "assistant" {
		if raw.Message.Role == "user" || raw.Message.Role == "assistant" {
			role = raw.Message.Role
		} else {
			return nil
		}
	}
	ts, err := time.Parse(time.RFC3339Nano, raw.Timestamp)
	if err != nil {
		return nil
	}
	ts = ts.UTC()

	convID := raw.SessionID
	if convID == "" {
		convID = fallbackID
	}
	project := raw.Cwd
	meta := store.Episode{
		Source:         Source,
		Role:           role,
		TS:             ts,
		ConversationID: convID,
		Project:        project,
	}

	content := bytes.TrimSpace(raw.Message.Content)
	if len(content) == 0 {
		return nil
	}
	var out []store.Episode
	if content[0] == '"' {
		var text string
		if err := json.Unmarshal(content, &text); err != nil {
			return nil
		}
		if strings.TrimSpace(text) != "" {
			e := meta
			e.Text = text
			out = append(out, e)
		}
		return out
	}
	if content[0] != '[' {
		return nil
	}
	var blocks []contentBlock
	if err := json.Unmarshal(content, &blocks); err != nil {
		return nil
	}
	var texts []string
	flushText := func() {
		if len(texts) == 0 {
			return
		}
		e := meta
		e.Text = strings.Join(texts, "\n")
		out = append(out, e)
		texts = texts[:0]
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				texts = append(texts, b.Text)
			}
		case "tool_use":
			flushText()
			e := meta
			e.Role = "assistant"
			name := b.Name
			if name == "" {
				name = "unknown"
			}
			e.Text = "tool_use " + name + ": " + summarizeInput(b.Input)
			out = append(out, e)
		}
	}
	flushText()
	return out
}

// summarizeInput extracts a short human summary from a tool_use input object.
func summarizeInput(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "(no input)"
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, key := range []string{"command", "file_path", "path", "pattern", "url", "query", "description", "prompt", "notebook_path"} {
			if v, ok := obj[key]; ok {
				var s string
				if json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != "" {
					return truncate(s, maxSummaryRunes)
				}
			}
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			var s string
			if json.Unmarshal(obj[k], &s) == nil && strings.TrimSpace(s) != "" {
				return truncate(k+"="+s, maxSummaryRunes)
			}
		}
	}
	if len(raw) == 0 {
		return "(no input)"
	}
	return truncate(string(raw), maxSummaryRunes)
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

// Package vscodetasks parses the task history shared by VS Code task-based
// agents (Cline and Roo Code). A task directory holds an
// api_conversation_history.json array of {role, content} messages.
package vscodetasks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const historyFile = "api_conversation_history.json"

// Discover returns task directories under tasksDir that contain a conversation
// history file newer than since. A zero since matches every task. A missing
// tasksDir yields an empty result.
func Discover(tasksDir string, since time.Time) ([]string, error) {
	entries, err := os.ReadDir(tasksDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("discover tasks: %w", err)
	}
	var tasks []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		taskDir := filepath.Join(tasksDir, entry.Name())
		info, infoErr := os.Stat(historyPath(taskDir))
		if infoErr != nil || info.IsDir() {
			continue
		}
		if !since.IsZero() && !info.ModTime().After(since) {
			continue
		}
		tasks = append(tasks, taskDir)
	}
	sort.Strings(tasks)
	return tasks, nil
}

func historyPath(taskDir string) string {
	return filepath.Join(taskDir, historyFile)
}

type rawMessage struct {
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	Timestamp json.RawMessage `json:"timestamp"`
	TS        json.RawMessage `json:"ts"`
	Project   string          `json:"project"`
	Cwd       string          `json:"cwd"`
	Workspace string          `json:"workspace"`
}

// Read parses the conversation history of one task directory into episodes
// tagged with source. Malformed entries are skipped, never fatal.
func Read(taskDir, source string) ([]store.Episode, error) {
	path := historyPath(taskDir)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat task history: %w", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read task history: %w", err)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		// A corrupt history file yields no episodes rather than a fatal error.
		return nil, nil
	}
	fallback := info.ModTime().UTC()
	convID := filepath.Base(filepath.Clean(taskDir))
	var eps []store.Episode
	for _, item := range items {
		var raw rawMessage
		if err := json.Unmarshal(item, &raw); err != nil {
			continue
		}
		role := strings.TrimSpace(raw.Role)
		if role != "user" && role != "assistant" {
			continue
		}
		ts, ok := parseTS(raw, fallback)
		if !ok {
			continue
		}
		text, ok := parseContent(raw.Content)
		if !ok {
			continue
		}
		project := firstNonEmpty(raw.Project, raw.Cwd, raw.Workspace)
		eps = append(eps, store.Episode{
			Source:         source,
			Role:           role,
			TS:             ts,
			Text:           text,
			ConversationID: convID,
			Project:        project,
		})
	}
	return eps, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func parseContent(raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "", false
	}
	switch raw[0] {
	case '"':
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", false
		}
		if strings.TrimSpace(text) == "" {
			return "", false
		}
		return text, true
	case '[':
		var parts []json.RawMessage
		if err := json.Unmarshal(raw, &parts); err != nil {
			return "", false
		}
		var texts []string
		for _, partRaw := range parts {
			var part struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(partRaw, &part); err != nil {
				continue
			}
			if part.Type != "" && part.Type != "text" {
				continue
			}
			if strings.TrimSpace(part.Text) == "" {
				continue
			}
			texts = append(texts, part.Text)
		}
		if len(texts) == 0 {
			return "", false
		}
		return strings.Join(texts, "\n"), true
	default:
		return "", false
	}
}

func parseTS(raw rawMessage, fallback time.Time) (time.Time, bool) {
	value := bytes.TrimSpace(raw.Timestamp)
	if len(value) == 0 || string(value) == "null" {
		value = bytes.TrimSpace(raw.TS)
	}
	if len(value) == 0 || string(value) == "null" {
		return fallback.UTC(), true
	}
	if value[0] == '"' {
		var s string
		if err := json.Unmarshal(value, &s); err != nil {
			return time.Time{}, false
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return fallback.UTC(), true
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC(), true
			}
		}
		return time.Time{}, false
	}
	var n float64
	if err := json.Unmarshal(value, &n); err != nil {
		return time.Time{}, false
	}
	if n > 1e12 {
		n /= 1000
	}
	sec := int64(n)
	nsec := int64((n - float64(sec)) * 1e9)
	return time.Unix(sec, nsec).UTC(), true
}

// Package gemini captures conversations stored by the Gemini CLI under
// ~/.gemini/tmp/<project_hash>/chats/*.json (override with SEPHIRA_GEMINI_DIR).
package gemini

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

// Source is the episode source tag for this adapter.
const Source = "gemini"

// DefaultDir returns the Gemini CLI home directory: SEPHIRA_GEMINI_DIR if set,
// otherwise ~/.gemini.
func DefaultDir() (string, error) {
	if p := os.Getenv("SEPHIRA_GEMINI_DIR"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".gemini"), nil
}

// Detect reports where Gemini CLI keeps its history and whether that directory
// exists.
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
		return path, false, fmt.Errorf("stat gemini dir: %w", statErr)
	}
	return path, info.IsDir(), nil
}

// Discover lists tmp/<hash>/chats/*.json files whose modification time is
// after since. A zero since matches every file. A missing directory yields an
// empty result.
func Discover(since time.Time) ([]string, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return discoverIn(dir, since)
}

func discoverIn(dir string, since time.Time) ([]string, error) {
	pattern := filepath.Join(dir, "tmp", "*", "chats", "*.json")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("discover gemini chats: %w", err)
	}
	var files []string
	for _, path := range matches {
		info, statErr := os.Stat(path)
		if statErr != nil || info.IsDir() {
			continue
		}
		if !since.IsZero() && !info.ModTime().After(since) {
			continue
		}
		files = append(files, path)
	}
	sort.Strings(files)
	return files, nil
}

// Read parses a Gemini CLI chat file into episodes. Malformed files yield an
// empty result rather than an error.
func Read(file string) ([]store.Episode, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read chat: %w", err)
	}
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))

	var messages []json.RawMessage
	project := ""
	var startRaw, updatedRaw json.RawMessage
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		_ = json.Unmarshal(trimmed, &messages)
	} else {
		var chat struct {
			Messages    []json.RawMessage `json:"messages"`
			Project     string            `json:"project"`
			ProjectHash string            `json:"projectHash"`
			StartTime   json.RawMessage   `json:"startTime"`
			LastUpdated json.RawMessage   `json:"lastUpdated"`
		}
		if err := json.Unmarshal(trimmed, &chat); err != nil {
			return nil, nil
		}
		messages = chat.Messages
		project = chat.Project
		if project == "" {
			project = chat.ProjectHash
		}
		startRaw = chat.StartTime
		updatedRaw = chat.LastUpdated
	}
	if project == "" {
		// tmp/<hash>/chats/<file>.json
		project = filepath.Base(filepath.Dir(filepath.Dir(file)))
	}

	fallbackTS := parseTime(startRaw)
	if fallbackTS.IsZero() {
		fallbackTS = parseTime(updatedRaw)
	}
	if fallbackTS.IsZero() {
		if info, err := os.Stat(file); err == nil {
			fallbackTS = info.ModTime().UTC()
		}
	}

	meta := store.Episode{
		Source:         Source,
		ConversationID: base,
		Project:        project,
	}
	var eps []store.Episode
	for _, mraw := range messages {
		var msg struct {
			Role      string          `json:"role"`
			Type      string          `json:"type"`
			Content   json.RawMessage `json:"content"`
			Parts     json.RawMessage `json:"parts"`
			Text      json.RawMessage `json:"text"`
			Timestamp json.RawMessage `json:"timestamp"`
			TS        json.RawMessage `json:"ts"`
			Time      json.RawMessage `json:"time"`
		}
		if err := json.Unmarshal(mraw, &msg); err != nil {
			continue
		}
		role := normalizeRole(msg.Role)
		if role == "" {
			role = normalizeRole(msg.Type)
		}
		if role == "" {
			continue
		}
		ts := parseTime(msg.Timestamp)
		if ts.IsZero() {
			ts = parseTime(msg.TS)
		}
		if ts.IsZero() {
			ts = parseTime(msg.Time)
		}
		if ts.IsZero() {
			ts = fallbackTS
		}
		texts := extractTexts(msg.Content)
		if len(texts) == 0 {
			texts = extractTexts(msg.Parts)
		}
		if len(texts) == 0 {
			if s := rawStringValue(msg.Text); strings.TrimSpace(s) != "" {
				texts = []string{s}
			}
		}
		for _, text := range texts {
			if strings.TrimSpace(text) == "" {
				continue
			}
			e := meta
			e.Role = role
			e.TS = ts
			e.Text = text
			eps = append(eps, e)
		}
	}
	return eps, nil
}

func normalizeRole(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "user", "human":
		return "user"
	case "model", "assistant", "gemini":
		return "assistant"
	case "", "info", "error", "warning", "system", "tool", "tool_result":
		return ""
	default:
		// Gemini CLI forks that serve other models tag assistant messages with
		// the model name (for example "qwen"); treat any other non-empty type
		// as an assistant turn rather than dropping it.
		return "assistant"
	}
}

// extractTexts pulls text items from a content value that may be a string, an
// array of strings/objects, or an object with text/parts.
func extractTexts(raw json.RawMessage) []string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return []string{s}
		}
	case '[':
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) != nil {
			return nil
		}
		var out []string
		for _, item := range items {
			out = append(out, extractTexts(item)...)
		}
		return out
	case '{':
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil {
			return nil
		}
		if p, ok := obj["parts"]; ok {
			return extractTexts(p)
		}
		if t, ok := obj["text"]; ok {
			return extractTexts(t)
		}
	}
	return nil
}

func parseTime(raw json.RawMessage) time.Time {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return time.Time{}
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return time.Time{}
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t.UTC()
			}
		}
		return time.Time{}
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil && f > 0 {
		if f > 1e12 {
			return time.UnixMilli(int64(f)).UTC()
		}
		return time.Unix(int64(f), 0).UTC()
	}
	return time.Time{}
}

func rawStringValue(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

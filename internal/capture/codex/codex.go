// Package codex captures conversations stored by the Codex CLI as JSONL
// rollout files under $CODEX_HOME/sessions (default ~/.codex; SEPHIRA_CODEX_DIR
// remains a fallback override).
package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	// Source is the episode source tag for this adapter.
	Source = "codex"
	// maxSummaryRunes caps a tool summary so long commands do not bloat episodes.
	maxSummaryRunes = 500
)

var uuidSuffix = regexp.MustCompile(`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$`)

// DefaultDir returns the Codex home directory: CODEX_HOME if set (or the
// legacy SEPHIRA_CODEX_DIR override), otherwise ~/.codex.
func DefaultDir() (string, error) {
	if p := os.Getenv("SEPHIRA_CODEX_DIR"); p != "" {
		return p, nil
	}
	if p := os.Getenv("CODEX_HOME"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".codex"), nil
}

// Detect reports where Codex keeps its history and whether that directory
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
		return path, false, fmt.Errorf("stat codex dir: %w", statErr)
	}
	return path, info.IsDir(), nil
}

// Discover lists sessions/**/*.jsonl files whose modification time is after
// since. A zero since matches every file. A missing directory yields an empty
// result.
func Discover(since time.Time) ([]string, error) {
	dir, err := DefaultDir()
	if err != nil {
		return nil, err
	}
	return discoverIn(dir, since)
}

func discoverIn(dir string, since time.Time) ([]string, error) {
	sessionsDir := filepath.Join(dir, "sessions")
	var files []string
	err := filepath.WalkDir(sessionsDir, func(path string, d os.DirEntry, walkErr error) error {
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
		return nil, fmt.Errorf("discover codex sessions: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

// Read parses every session line in file into episodes.
func Read(file string) ([]store.Episode, error) {
	eps, _, err := ReadFrom(file, 0)
	return eps, err
}

type sessionState struct {
	Base    string
	ID      string
	Project string
}

// ReadFrom parses complete lines in file starting at byte offset. It returns
// the episodes and the new offset just past the last processed line. A trailing
// line without a newline is left for a later call.
func ReadFrom(file string, offset int64) ([]store.Episode, int64, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, offset, fmt.Errorf("open session: %w", err)
	}
	defer f.Close()
	if offset < 0 {
		offset = 0
	}
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	fallbackID := sessionIDFromFile(base)
	fallbackTS := fileDate(file)
	state := &sessionState{Base: base}
	// Replay only the session metadata already consumed so incremental reads
	// still know the session's cwd and id. The prefix is not emitted again.
	if offset > 0 {
		prefix := bufio.NewReader(io.NewSectionReader(f, 0, offset))
		for {
			line, readErr := prefix.ReadBytes('\n')
			if len(line) > 0 && line[len(line)-1] == '\n' {
				parseLine(line, fallbackID, fallbackTS, state)
			}
			if readErr != nil {
				break
			}
		}
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, fmt.Errorf("seek session: %w", err)
	}
	r := bufio.NewReader(f)
	var eps []store.Episode
	consumed := offset
	for {
		line, readErr := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			eps = append(eps, parseLine(line, fallbackID, fallbackTS, state)...)
			consumed += int64(len(line))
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

// sessionIDFromFile returns the trailing UUID of a rollout file name, or "".
func sessionIDFromFile(base string) string {
	if m := uuidSuffix.FindStringSubmatch(base); len(m) == 2 {
		return m[1]
	}
	if strings.HasPrefix(base, "rollout-") {
		rest := strings.TrimPrefix(base, "rollout-")
		// rollout-YYYY-MM-DDThh-mm-ss-<uuid> (no uuid case)
		return rest
	}
	return ""
}

// fileDate derives a fallback timestamp from the rollout file name, the
// sessions/YYYY/MM/DD directory layout, or the file modification time.
func fileDate(file string) time.Time {
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	if strings.HasPrefix(name, "rollout-") {
		rest := strings.TrimPrefix(name, "rollout-")
		for _, layout := range []string{"2006-01-02T15-04-05", "2006-01-02"} {
			if len(rest) >= len(layout) {
				if t, err := time.Parse(layout, rest[:len(layout)]); err == nil {
					return t.UTC()
				}
			}
		}
	}
	dir := filepath.Dir(file)
	day := filepath.Base(dir)
	month := filepath.Base(filepath.Dir(dir))
	year := filepath.Base(filepath.Dir(filepath.Dir(dir)))
	if t, err := time.Parse("2006/01/02", year+"/"+month+"/"+day); err == nil {
		return t.UTC()
	}
	if info, err := os.Stat(file); err == nil {
		return info.ModTime().UTC()
	}
	return time.Time{}
}

type rawLine struct {
	Timestamp json.RawMessage `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	Text      json.RawMessage `json:"text"`
	Message   json.RawMessage `json:"message"`
	Cwd       string          `json:"cwd"`
	SessionID string          `json:"session_id"`
	ID        string          `json:"id"`
}

// parseLine converts one JSONL line into zero or more episodes. Lines it does
// not understand are skipped, never fatal.
func parseLine(line []byte, fallbackID string, fallbackTS time.Time, state *sessionState) []store.Episode {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil
	}
	var raw rawLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return nil
	}
	ts := parseTime(raw.Timestamp)
	if ts.IsZero() {
		ts = fallbackTS
	}

	var payload map[string]json.RawMessage
	if len(raw.Payload) > 0 && raw.Payload[0] == '{' {
		_ = json.Unmarshal(raw.Payload, &payload)
	}
	payloadType := rawString(payload, "type")

	if raw.Type == "session_meta" || payloadType == "session_meta" {
		if id := rawString(payload, "id"); id != "" {
			state.ID = id
		}
		if cwd := rawString(payload, "cwd"); cwd != "" {
			state.Project = cwd
		}
		if state.ID == "" && raw.SessionID != "" {
			state.ID = raw.SessionID
		}
		if state.Project == "" && raw.Cwd != "" {
			state.Project = raw.Cwd
		}
		return nil
	}
	if state.Project == "" && raw.Cwd != "" {
		state.Project = raw.Cwd
	}

	convID := fallbackID
	if convID == "" {
		convID = state.ID
	}
	if convID == "" {
		convID = state.Base
	}
	meta := store.Episode{
		Source:         Source,
		Role:           "user",
		TS:             ts,
		ConversationID: convID,
		Project:        state.Project,
	}

	// Tool call records: summarise name and a short command/path.
	switch payloadType {
	case "function_call", "custom_tool_call", "tool_call", "local_shell_call":
		name := rawString(payload, "name")
		if name == "" {
			name = rawString(payload, "tool_name")
		}
		if name == "" {
			name = "shell"
		}
		args := firstRaw(payload, "arguments", "input", "action", "args")
		e := meta
		e.Role = "assistant"
		e.Text = "tool_use " + name + ": " + summarizeArgs(args)
		return []store.Episode{e}
	case "function_call_output", "custom_tool_call_output", "reasoning", "token_count", "turn_context", "task_started", "task_complete":
		return nil
	case "user_message":
		text := rawString(payload, "message")
		if text == "" {
			text = rawString(payload, "text")
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		e := meta
		e.Role = "user"
		e.Text = text
		return []store.Episode{e}
	case "agent_message", "assistant_message":
		text := rawString(payload, "message")
		if text == "" {
			text = rawString(payload, "text")
		}
		if strings.TrimSpace(text) == "" {
			return nil
		}
		e := meta
		e.Role = "assistant"
		e.Text = text
		return []store.Episode{e}
	case "message":
		role := normalizeRole(rawString(payload, "role"))
		if role == "" {
			return nil
		}
		return emitTexts(meta, role, extractTexts(payload["content"]))
	}

	// Top-level message object, e.g. {"role":"user","content":"..."} or a
	// nested {"message":{...}}.
	if len(raw.Message) > 0 && raw.Message[0] == '{' {
		var nested map[string]json.RawMessage
		if json.Unmarshal(raw.Message, &nested) == nil {
			role := normalizeRole(rawString(nested, "role"))
			if role == "" {
				role = normalizeRole(rawString(nested, "type"))
			}
			if role == "" {
				role = normalizeRole(raw.Type)
			}
			if role == "" {
				role = normalizeRole(raw.Role)
			}
			if role == "" {
				return nil
			}
			return emitTexts(meta, role, extractTexts(nested["content"]))
		}
	}

	role := normalizeRole(raw.Role)
	if role == "" {
		role = normalizeRole(raw.Type)
	}
	if role == "" {
		return nil
	}
	texts := extractTexts(raw.Content)
	if len(texts) == 0 {
		if s := rawStringValue(raw.Text); strings.TrimSpace(s) != "" {
			texts = []string{s}
		}
	}
	return emitTexts(meta, role, texts)
}

func emitTexts(meta store.Episode, role string, texts []string) []store.Episode {
	var out []store.Episode
	for _, t := range texts {
		if strings.TrimSpace(t) == "" {
			continue
		}
		e := meta
		e.Role = role
		e.Text = t
		out = append(out, e)
	}
	return out
}

func normalizeRole(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "user", "human":
		return "user"
	case "assistant", "model", "gemini":
		return "assistant"
	default:
		return ""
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

func rawString(m map[string]json.RawMessage, key string) string {
	if m == nil {
		return ""
	}
	return rawStringValue(m[key])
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

func firstRaw(m map[string]json.RawMessage, keys ...string) json.RawMessage {
	for _, k := range keys {
		if v, ok := m[k]; ok && len(bytes.TrimSpace(v)) > 0 && !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return v
		}
	}
	return nil
}

// summarizeArgs extracts a short summary from a tool call argument value. The
// value may be a JSON string containing an object, an object, or plain text.
func summarizeArgs(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return "(no input)"
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil {
			return "(no input)"
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return "(no input)"
		}
		if s[0] == '{' || s[0] == '[' {
			raw = []byte(s)
		} else {
			return truncate(s, maxSummaryRunes)
		}
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		for _, key := range []string{"command", "cmd", "file_path", "path", "pattern", "url", "query", "description", "prompt"} {
			v, ok := obj[key]
			if !ok {
				continue
			}
			v = bytes.TrimSpace(v)
			if len(v) == 0 {
				continue
			}
			if v[0] == '"' {
				var s string
				if json.Unmarshal(v, &s) == nil && strings.TrimSpace(s) != "" {
					return truncate(s, maxSummaryRunes)
				}
			}
			if v[0] == '[' {
				var parts []string
				if json.Unmarshal(v, &parts) == nil && len(parts) > 0 {
					return truncate(strings.Join(parts, " "), maxSummaryRunes)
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
	return truncate(string(raw), maxSummaryRunes)
}

func truncate(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

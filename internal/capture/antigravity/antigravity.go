// Package antigravity captures conversations stored by Google Antigravity
// (desktop app 2.x, the IDE, and the agy CLI). Each surface keeps a SQLite
// metadata database (conversation_summaries.db) and per-conversation JSONL
// transcripts under brain/<conversation_id>/.system_generated/logs/.
// Override the root with SEPHIRA_ANTIGRAVITY_DIR.
package antigravity

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// Source is the episode source tag for this adapter.
const Source = "antigravity"

// appDirNames are the per-surface directories under ~/.gemini.
var appDirNames = []string{"antigravity", "antigravity-ide", "antigravity-cli"}

// DefaultDir returns the primary Antigravity data directory:
// SEPHIRA_ANTIGRAVITY_DIR if set, otherwise ~/.gemini/antigravity.
func DefaultDir() (string, error) {
	if p := os.Getenv("SEPHIRA_ANTIGRAVITY_DIR"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	return filepath.Join(home, ".gemini", appDirNames[0]), nil
}

// roots lists the app data directories to scan: the override when set, else
// every standard surface directory that exists under ~/.gemini.
func roots() ([]string, error) {
	if p := os.Getenv("SEPHIRA_ANTIGRAVITY_DIR"); p != "" {
		return []string{p}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("home dir: %w", err)
	}
	var out []string
	for _, name := range appDirNames {
		dir := filepath.Join(home, ".gemini", name)
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			out = append(out, dir)
		}
	}
	return out, nil
}

// Detect reports where Antigravity keeps its data and whether that directory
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
		return path, false, fmt.Errorf("stat antigravity dir: %w", statErr)
	}
	return path, info.IsDir(), nil
}

// Discover lists transcript files whose modification time is after since. A
// zero since matches every file. When both transcript_full.jsonl and
// transcript.jsonl exist for a conversation, the full one wins.
func Discover(since time.Time) ([]string, error) {
	dirs, err := roots()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, dir := range dirs {
		found, derr := discoverIn(dir, since)
		if derr != nil {
			return nil, derr
		}
		files = append(files, found...)
	}
	sort.Strings(files)
	return files, nil
}

func discoverIn(dir string, since time.Time) ([]string, error) {
	pattern := filepath.Join(dir, "brain", "*", ".system_generated", "logs", "transcript*.jsonl")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("discover antigravity transcripts: %w", err)
	}
	chosen := map[string]string{}
	for _, path := range matches {
		info, statErr := os.Stat(path)
		if statErr != nil || info.IsDir() {
			continue
		}
		if !since.IsZero() && !info.ModTime().After(since) {
			continue
		}
		key := filepath.Dir(path)
		if filepath.Base(path) == "transcript_full.jsonl" {
			chosen[key] = path
		} else if _, ok := chosen[key]; !ok {
			chosen[key] = path
		}
	}
	out := make([]string, 0, len(chosen))
	for _, p := range chosen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

// step is one JSONL line of an Antigravity transcript.
type step struct {
	StepIndex int    `json:"step_index"`
	Type      string `json:"type"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
	Content   string `json:"content"`
}

// Read parses one transcript file into episodes: USER_INPUT steps become user
// episodes, PLANNER_RESPONSE steps with text become assistant episodes; system
// messages, tool output and errors are skipped. Malformed lines are ignored.
func Read(file string) ([]store.Episode, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("read transcript: %w", err)
	}
	defer f.Close()
	convID, appDir := conversationFromPath(file)
	project := projectFor(appDir, convID)
	fallbackTS := time.Time{}
	if info, statErr := os.Stat(file); statErr == nil {
		fallbackTS = info.ModTime().UTC()
	}
	var eps []store.Episode
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var st step
		if err := json.Unmarshal([]byte(line), &st); err != nil {
			continue
		}
		var role, text string
		switch st.Type {
		case "USER_INPUT":
			role, text = "user", cleanUserRequest(st.Content)
		case "PLANNER_RESPONSE":
			role, text = "assistant", strings.TrimSpace(st.Content)
		default:
			continue
		}
		if text == "" {
			continue
		}
		ts := parseTime(st.CreatedAt)
		if ts.IsZero() {
			ts = fallbackTS
		}
		eps = append(eps, store.Episode{
			Source:         Source,
			Role:           role,
			TS:             ts,
			Text:           text,
			ConversationID: convID,
			Project:        project,
		})
	}
	if err := sc.Err(); err != nil && !errors.Is(err, bufio.ErrTooLong) {
		return nil, fmt.Errorf("scan transcript: %w", err)
	}
	return eps, nil
}

// conversationFromPath extracts the conversation id and app data dir from a
// path shaped <appDir>/brain/<conversation id>/.system_generated/logs/...
func conversationFromPath(file string) (convID, appDir string) {
	clean := filepath.Clean(file)
	parts := strings.Split(clean, string(filepath.Separator))
	for i, p := range parts {
		if p == "brain" && i+1 < len(parts)-1 {
			return parts[i+1], strings.Join(parts[:i], string(filepath.Separator))
		}
	}
	// Unknown shape: fall back to the directory four levels up as the id.
	if len(parts) >= 5 {
		return parts[len(parts)-5], strings.Join(parts[:len(parts)-5], string(filepath.Separator))
	}
	return "", ""
}

// projectFor reads the workspace URIs for a conversation from
// conversation_summaries.db and returns the base name of the first workspace.
func projectFor(appDir, convID string) string {
	if appDir == "" || convID == "" {
		return ""
	}
	dbPath := filepath.Join(appDir, "conversation_summaries.db")
	if _, err := os.Stat(dbPath); err != nil {
		return ""
	}
	db, err := sql.Open("sqlite", dbPath+"?mode=ro")
	if err != nil {
		return ""
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var raw string
	if err := db.QueryRow(`SELECT workspace_uris FROM conversation_summaries WHERE conversation_id = ?`, convID).Scan(&raw); err != nil {
		return ""
	}
	var uris []string
	if err := json.Unmarshal([]byte(raw), &uris); err != nil || len(uris) == 0 {
		return ""
	}
	for _, u := range uris {
		parsed, perr := url.Parse(strings.TrimSpace(u))
		if perr != nil || parsed.Scheme != "file" {
			continue
		}
		p := parsed.Path
		if p == "" || p == "/" {
			continue
		}
		return filepath.Base(strings.TrimRight(p, "/"))
	}
	return ""
}

// cleanUserRequest extracts the prompt inside <USER_REQUEST>...</USER_REQUEST>
// when Antigravity wrapped the user's input in metadata tags.
func cleanUserRequest(content string) string {
	const openTag = "<USER_REQUEST>"
	const closeTag = "</USER_REQUEST>"
	if _, after, ok := strings.Cut(content, openTag); ok {
		if inner, _, ok := strings.Cut(after, closeTag); ok {
			return strings.TrimSpace(inner)
		}
		return strings.TrimSpace(after)
	}
	return strings.TrimSpace(content)
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05-07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

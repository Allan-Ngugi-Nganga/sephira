// Package windsurf captures conversations stored by Windsurf in SQLite
// state.vscdb files (override the User directory with SEPHIRA_WINDSURF_DIR).
package windsurf

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const Source = "windsurf"

var chatKeyHints = []string{"aichat", "chatdata", "composer", "bubble", "chat"}

// DefaultDir returns the Windsurf User directory: SEPHIRA_WINDSURF_DIR if set,
// otherwise the platform default.
func DefaultDir() (string, error) {
	if p := os.Getenv("SEPHIRA_WINDSURF_DIR"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Windsurf", "User"), nil
	}
	return filepath.Join(home, ".config", "Windsurf", "User"), nil
}

// Detect reports where Windsurf keeps its User directory and whether it exists.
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
		return path, false, fmt.Errorf("stat windsurf dir: %w", statErr)
	}
	return path, info.IsDir(), nil
}

// Discover lists state.vscdb files under globalStorage and workspaceStorage.
// A missing directory yields an empty result.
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
		if d.IsDir() || d.Name() != "state.vscdb" {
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
		return nil, fmt.Errorf("discover windsurf dbs: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

// projectForPath returns the workspace hash folder for workspaceStorage DBs and
// an empty project for globalStorage DBs.
func projectForPath(file string) string {
	dir := filepath.Dir(file)
	if filepath.Base(filepath.Dir(dir)) == "workspaceStorage" {
		return filepath.Base(dir)
	}
	return ""
}

func openReadOnly(file string) (*sql.DB, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, fmt.Errorf("abs db path: %w", err)
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	dsn := u.String() + "?mode=ro"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open windsurf db: %w", err)
	}
	return db, nil
}

// Read parses chat-like ItemTable values in a state.vscdb file.
func Read(file string) ([]store.Episode, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("stat windsurf db: %w", err)
	}
	fallbackTS := info.ModTime().UTC()
	project := projectForPath(file)

	db, err := openReadOnly(file)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT key, value FROM ItemTable`)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "no such table") {
			return nil, nil
		}
		return nil, fmt.Errorf("query ItemTable: %w", err)
	}
	defer rows.Close()

	var eps []store.Episode
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			continue
		}
		if len(value) == 0 || !chatLikeKey(key) {
			continue
		}
		var parsed interface{}
		if err := json.Unmarshal(value, &parsed); err != nil {
			continue
		}
		convFallback := key
		if convFallback == "" {
			convFallback = "windsurf"
		}
		w := &walker{
			key:        convFallback,
			project:    project,
			fallbackTS: fallbackTS,
		}
		w.walk(parsed, "", time.Time{})
		eps = append(eps, w.eps...)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read ItemTable: %w", err)
	}
	sort.SliceStable(eps, func(i, j int) bool {
		if !eps[i].TS.Equal(eps[j].TS) {
			return eps[i].TS.Before(eps[j].TS)
		}
		if eps[i].ConversationID != eps[j].ConversationID {
			return eps[i].ConversationID < eps[j].ConversationID
		}
		return eps[i].Text < eps[j].Text
	})
	return eps, nil
}

func chatLikeKey(key string) bool {
	k := strings.ToLower(key)
	for _, hint := range chatKeyHints {
		if strings.Contains(k, hint) {
			return true
		}
	}
	return false
}

type walker struct {
	key        string
	project    string
	fallbackTS time.Time
	eps        []store.Episode
}

func (w *walker) walk(node interface{}, conv string, ts time.Time) {
	switch n := node.(type) {
	case map[string]interface{}:
		if id := conversationID(n); id != "" {
			conv = id
		}
		if t, ok := timestampFromMap(n); ok {
			ts = t
		}
		if role, text, ok := messageFromMap(n); ok {
			useTS := ts
			if useTS.IsZero() {
				useTS = w.fallbackTS
			}
			useConv := conv
			if useConv == "" {
				useConv = w.key
			}
			w.eps = append(w.eps, store.Episode{
				Source:         Source,
				Role:           role,
				Text:           text,
				TS:             useTS.UTC(),
				ConversationID: useConv,
				Project:        w.project,
			})
			return
		}
		keys := make([]string, 0, len(n))
		for k := range n {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			w.walk(n[k], conv, ts)
		}
	case []interface{}:
		for _, item := range n {
			w.walk(item, conv, ts)
		}
	}
}

func messageFromMap(m map[string]interface{}) (role, text string, ok bool) {
	rv, ok := m["role"].(string)
	if !ok {
		return "", "", false
	}
	switch strings.ToLower(strings.TrimSpace(rv)) {
	case "user":
		role = "user"
	case "assistant":
		role = "assistant"
	case "human":
		role = "user"
	default:
		return "", "", false
	}
	if raw, exists := m["text"]; exists {
		text = extractText(raw)
	}
	if strings.TrimSpace(text) == "" {
		if raw, exists := m["content"]; exists {
			text = extractText(raw)
		}
	}
	if strings.TrimSpace(text) == "" {
		return "", "", false
	}
	return role, text, true
}

func extractText(v interface{}) string {
	switch t := v.(type) {
	case string:
		return t
	case []interface{}:
		var parts []string
		for _, item := range t {
			if s := extractText(item); strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]interface{}:
		for _, k := range []string{"text", "content", "value"} {
			if raw, ok := t[k]; ok {
				if s := extractText(raw); strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
	}
	return ""
}

func conversationID(m map[string]interface{}) string {
	for _, k := range []string{"conversationId", "conversation_id", "chatId", "chat_id", "composerId", "composer_id", "sessionId", "session_id"} {
		if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func timestampFromMap(m map[string]interface{}) (time.Time, bool) {
	for _, k := range []string{"timestamp", "createdAt", "created_at", "ts", "time"} {
		if raw, ok := m[k]; ok {
			if t, ok := parseTS(raw); ok {
				return t, true
			}
		}
	}
	return time.Time{}, false
}

func parseTS(v interface{}) (time.Time, bool) {
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return time.Time{}, false
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
			if ts, err := time.Parse(layout, s); err == nil {
				return ts.UTC(), true
			}
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return fromUnixNumber(f)
		}
	case float64:
		return fromUnixNumber(t)
	}
	return time.Time{}, false
}

func fromUnixNumber(f float64) (time.Time, bool) {
	if f <= 0 {
		return time.Time{}, false
	}
	if f >= 1e11 {
		return time.UnixMilli(int64(f)).UTC(), true
	}
	sec := int64(f)
	nsec := int64((f - float64(sec)) * 1e9)
	return time.Unix(sec, nsec).UTC(), true
}

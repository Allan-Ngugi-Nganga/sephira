// Package opencode captures conversations stored by OpenCode in its SQLite
// database (override the database path with SEPHIRA_OPENCODE_DB).
package opencode

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const Source = "opencode"

var candidateTables = map[string]bool{
	"messages": true, "message": true,
	"sessions": true, "session": true,
	"parts": true, "part": true,
}

// DefaultDB returns the OpenCode database path: SEPHIRA_OPENCODE_DB if set,
// otherwise ~/.local/share/opencode/opencode.db (or opencode.sqlite).
func DefaultDB() (string, error) {
	if p := os.Getenv("SEPHIRA_OPENCODE_DB"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	dir := filepath.Join(home, ".local", "share", "opencode")
	db := filepath.Join(dir, "opencode.db")
	if _, err := os.Stat(db); err == nil {
		return db, nil
	}
	sq := filepath.Join(dir, "opencode.sqlite")
	if _, err := os.Stat(sq); err == nil {
		return sq, nil
	}
	return db, nil
}

// Detect reports where OpenCode keeps its database and whether it exists.
func Detect() (path string, exists bool, err error) {
	path, err = DefaultDB()
	if err != nil {
		return "", false, err
	}
	info, statErr := os.Stat(path)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return path, false, nil
		}
		return path, false, fmt.Errorf("stat opencode db: %w", statErr)
	}
	return path, !info.IsDir(), nil
}

func candidates() ([]string, error) {
	p, err := DefaultDB()
	if err != nil {
		return nil, err
	}
	out := []string{p}
	if filepath.Base(p) == "opencode.db" {
		out = append(out, filepath.Join(filepath.Dir(p), "opencode.sqlite"))
	}
	return out, nil
}

// Discover lists existing OpenCode database files newer than since.
// A missing database yields an empty result.
func Discover(since time.Time) ([]string, error) {
	paths, err := candidates()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, p := range paths {
		info, statErr := os.Stat(p)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			continue
		}
		if info.IsDir() {
			continue
		}
		if !since.IsZero() && !info.ModTime().After(since) {
			continue
		}
		files = append(files, p)
	}
	sort.Strings(files)
	return files, nil
}

func openReadOnly(file string) (*sql.DB, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, fmt.Errorf("abs db path: %w", err)
	}
	uriPath := filepath.ToSlash(abs)
	if filepath.VolumeName(abs) != "" && !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	dsn := u.String() + "?mode=ro"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open opencode db: %w", err)
	}
	return db, nil
}

type tableCols struct {
	role, text, session, ts, project string
}

func pickColumn(cols map[string]string, names ...string) string {
	for _, n := range names {
		if c, ok := cols[n]; ok {
			return c
		}
	}
	return ""
}

func readColumns(db *sql.DB, table string) (map[string]string, error) {
	rows, err := db.Query(`PRAGMA table_info("` + strings.ReplaceAll(table, `"`, `""`) + `")`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			continue
		}
		out[strings.ToLower(name)] = name
	}
	return out, rows.Err()
}

func chooseCols(cols map[string]string) tableCols {
	return tableCols{
		role:    pickColumn(cols, "role", "sender", "author"),
		text:    pickColumn(cols, "text", "content", "data", "body", "message", "value"),
		session: pickColumn(cols, "session_id", "sessionid", "session", "conversation_id", "conversationid", "chat_id", "chatid", "thread_id"),
		ts:      pickColumn(cols, "timestamp", "created_at", "createdat", "created", "time", "ts", "updated_at", "updatedat"),
		project: pickColumn(cols, "directory", "project", "cwd", "worktree"),
	}
}

// Read parses message rows from an OpenCode SQLite database. Unreadable
// tables and rows are skipped; a missing table yields no episodes.
func Read(file string) ([]store.Episode, error) {
	info, err := os.Stat(file)
	if err != nil {
		return nil, fmt.Errorf("stat opencode db: %w", err)
	}
	fallbackTS := info.ModTime().UTC()

	db, err := openReadOnly(file)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	trows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		return nil, fmt.Errorf("list opencode tables: %w", err)
	}
	var tables []string
	for trows.Next() {
		var name string
		if err := trows.Scan(&name); err != nil {
			continue
		}
		if candidateTables[strings.ToLower(name)] {
			tables = append(tables, name)
		}
	}
	if err := trows.Err(); err != nil {
		trows.Close()
		return nil, fmt.Errorf("read opencode tables: %w", err)
	}
	trows.Close()
	sort.Strings(tables)

	var eps []store.Episode
	// OpenCode's SQLite store keeps the role on message.data and the actual
	// text in part.data, linked by message_id.
	modern, err := readOpenCodeSQLite(db)
	if err != nil {
		return nil, err
	}
	eps = append(eps, modern...)
	for _, table := range tables {
		cols, err := readColumns(db, table)
		if err != nil {
			continue
		}
		chosen := chooseCols(cols)
		if chosen.role == "" || chosen.text == "" {
			continue
		}
		eps = append(eps, readTable(db, table, chosen, fallbackTS)...)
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

// readOpenCodeSQLite reads the message/part schema used by OpenCode v1.2+.
// Older schemas are left to the column-based reader below.
func readOpenCodeSQLite(db *sql.DB) ([]store.Episode, error) {
	for table, required := range map[string][]string{
		"message": {"id", "session_id", "time_created", "data"},
		"part":    {"id", "message_id", "time_created", "data"},
		"session": {"id", "directory"},
	} {
		cols, err := readColumns(db, table)
		if err != nil {
			return nil, fmt.Errorf("read %s columns: %w", table, err)
		}
		for _, name := range required {
			if _, ok := cols[name]; !ok {
				return nil, nil
			}
		}
	}
	rows, err := db.Query(`SELECT m.id, m.session_id, m.time_created, m.data, p.data, COALESCE(s.directory, '')
		FROM message m JOIN part p ON p.message_id = m.id
		LEFT JOIN session s ON s.id = m.session_id
		ORDER BY m.time_created, m.id, p.time_created, p.id`)
	if err != nil {
		return nil, fmt.Errorf("read OpenCode messages: %w", err)
	}
	defer rows.Close()
	var eps []store.Episode
	var previousID string
	for rows.Next() {
		var id, session, messageJSON, partJSON, project string
		var timestamp int64
		if err := rows.Scan(&id, &session, &timestamp, &messageJSON, &partJSON, &project); err != nil {
			return nil, fmt.Errorf("read OpenCode row: %w", err)
		}
		var message struct {
			Role string `json:"role"`
		}
		var part struct {
			Type      string `json:"type"`
			Text      string `json:"text"`
			Synthetic bool   `json:"synthetic"`
			Ignored   bool   `json:"ignored"`
		}
		if json.Unmarshal([]byte(messageJSON), &message) != nil || json.Unmarshal([]byte(partJSON), &part) != nil {
			continue
		}
		role, ok := normalizeRole(message.Role)
		if !ok || part.Type != "text" || part.Synthetic || part.Ignored || strings.TrimSpace(part.Text) == "" {
			continue
		}
		if len(eps) > 0 && id == previousID {
			eps[len(eps)-1].Text += "\n" + part.Text
			continue
		}
		eps = append(eps, store.Episode{Source: Source, ConversationID: session, Project: project, Role: role, Text: part.Text, TS: time.UnixMilli(timestamp).UTC()})
		previousID = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read OpenCode rows: %w", err)
	}
	return eps, nil
}

func readTable(db *sql.DB, table string, c tableCols, fallbackTS time.Time) []store.Episode {
	sel := []string{quote(c.role), quote(c.text)}
	idx := map[string]int{"role": 0, "text": 1}
	if c.session != "" {
		idx["session"] = len(sel)
		sel = append(sel, quote(c.session))
	}
	if c.ts != "" {
		idx["ts"] = len(sel)
		sel = append(sel, quote(c.ts))
	}
	if c.project != "" {
		idx["project"] = len(sel)
		sel = append(sel, quote(c.project))
	}
	q := `SELECT ` + strings.Join(sel, `, `) + ` FROM ` + quote(table)
	rows, err := db.Query(q)
	if err != nil {
		return nil
	}
	defer rows.Close()

	var eps []store.Episode
	for rows.Next() {
		vals := make([]any, len(sel))
		ptrs := make([]any, len(sel))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		role, ok := normalizeRole(asString(vals[idx["role"]]))
		if !ok {
			continue
		}
		text := extractText(vals[idx["text"]])
		if strings.TrimSpace(text) == "" {
			continue
		}
		ts := fallbackTS
		if i, ok := idx["ts"]; ok {
			if t, ok := parseTS(vals[i]); ok {
				ts = t
			}
		}
		conv := table
		if i, ok := idx["session"]; ok {
			if s := strings.TrimSpace(asString(vals[i])); s != "" {
				conv = s
			}
		}
		project := ""
		if i, ok := idx["project"]; ok {
			project = strings.TrimSpace(asString(vals[i]))
		}
		eps = append(eps, store.Episode{
			Source:         Source,
			Role:           role,
			Text:           text,
			TS:             ts.UTC(),
			ConversationID: conv,
			Project:        project,
		})
	}
	return eps
}

func quote(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

func normalizeRole(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "user", "human":
		return "user", true
	case "assistant", "ai", "model":
		return "assistant", true
	}
	return "", false
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case nil:
		return ""
	}
	return ""
}

func extractText(v any) string {
	s := asString(v)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	trimmed := strings.TrimSpace(s)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
			if out := walkText(parsed); strings.TrimSpace(out) != "" {
				return out
			}
		}
	}
	return s
}

func walkText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var parts []string
		for _, item := range t {
			if s := walkText(item); strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		for _, k := range []string{"text", "content", "value"} {
			if raw, ok := t[k]; ok {
				if s := walkText(raw); strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
	}
	return ""
}

func parseTS(v any) (time.Time, bool) {
	switch t := v.(type) {
	case string:
		return parseTSString(t)
	case []byte:
		return parseTSString(string(t))
	case int64:
		return fromUnixNumber(float64(t))
	case float64:
		return fromUnixNumber(t)
	}
	return time.Time{}, false
}

func parseTSString(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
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

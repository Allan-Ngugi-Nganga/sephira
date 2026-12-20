// Package hermes captures conversations stored in Hermes' local SQLite state
// database (default ~/state.db, override with SEPHIRA_HERMES_DB).
package hermes

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	// Source is the episode source tag for this adapter.
	Source = "hermes"
)

// DefaultDB returns the Hermes state database path: SEPHIRA_HERMES_DB if set,
// otherwise $HERMES_HOME/state.db (then ~/state.db, then the host's
// /opt/data/state.db when present).
func DefaultDB() (string, error) {
	if p := os.Getenv("SEPHIRA_HERMES_DB"); p != "" {
		return p, nil
	}
	if h := os.Getenv("HERMES_HOME"); h != "" {
		return filepath.Join(h, "state.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	p := filepath.Join(home, "state.db")
	if _, statErr := os.Stat(p); statErr == nil {
		return p, nil
	}
	if _, statErr := os.Stat("/opt/data/state.db"); statErr == nil {
		return "/opt/data/state.db", nil
	}
	return p, nil
}

// Detect reports where Hermes keeps its state database and whether it exists.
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
		return path, false, fmt.Errorf("stat hermes db: %w", statErr)
	}
	return path, !info.IsDir(), nil
}

func openDB(path string) (*sql.DB, error) {
	dsn := "file:" + filepath.ToSlash(path) + "?mode=ro"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open hermes db: %w", err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func dbExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Discover lists session ids that have messages newer than since. A zero since
// matches every session. A missing database yields an empty result.
func Discover(since time.Time) ([]string, error) {
	path, err := DefaultDB()
	if err != nil {
		return nil, err
	}
	return discoverIn(path, since)
}

func discoverIn(path string, since time.Time) ([]string, error) {
	if !dbExists(path) {
		return nil, nil
	}
	db, err := openDB(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	query := `SELECT DISTINCT session_id FROM messages`
	var args []any
	if !since.IsZero() {
		query += ` WHERE timestamp > ?`
		args = append(args, float64(since.UnixNano())/1e9)
	}
	query += ` ORDER BY session_id`
	rows, err := db.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, fmt.Errorf("discover hermes sessions: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan hermes session: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("discover hermes sessions: %w", err)
	}
	sort.Strings(ids)
	return ids, nil
}

// Read returns the user/assistant episodes for sessionID.
func Read(sessionID string) ([]store.Episode, error) {
	path, err := DefaultDB()
	if err != nil {
		return nil, err
	}
	eps, _, err := readFrom(path, sessionID, nil)
	return eps, err
}

// readFrom reads episodes for sessionID with timestamp strictly greater than
// after when after is non-nil. It also returns the greatest timestamp seen in
// the query (including skipped rows), or zero when nothing was read.
func readFrom(path, sessionID string, after *float64) ([]store.Episode, float64, error) {
	if !dbExists(path) {
		return nil, 0, nil
	}
	db, err := openDB(path)
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()

	query := `SELECT COALESCE(s.cwd, ''), m.role, COALESCE(m.content, ''),
		m.timestamp, COALESCE(m.tool_name, ''), COALESCE(m.compacted, 0)
		FROM messages m
		LEFT JOIN sessions s ON s.id = m.session_id
		WHERE m.session_id = ? AND m.role IN ('user', 'assistant')
		AND COALESCE(m.compacted, 0) = 0`
	args := []any{sessionID}
	if after != nil {
		query += ` AND m.timestamp > ?`
		args = append(args, *after)
	}
	query += ` ORDER BY m.timestamp ASC, m.id ASC`

	rows, err := db.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("read hermes session: %w", err)
	}
	defer rows.Close()

	var eps []store.Episode
	var maxTS float64
	haveTS := false
	for rows.Next() {
		var cwd, role, content, toolName string
		var ts float64
		var compacted int
		if err := rows.Scan(&cwd, &role, &content, &ts, &toolName, &compacted); err != nil {
			return nil, 0, fmt.Errorf("scan hermes message: %w", err)
		}
		if !haveTS || ts > maxTS {
			maxTS = ts
			haveTS = true
		}
		if compacted != 0 || strings.TrimSpace(content) == "" {
			continue
		}
		sec := int64(ts)
		nsec := int64((ts - float64(sec)) * 1e9)
		e := store.Episode{
			Source:         Source,
			Role:           role,
			TS:             time.Unix(sec, nsec).UTC(),
			Text:           content,
			ConversationID: sessionID,
			Project:        cwd,
		}
		if toolName != "" {
			e.ID = episodeID(e, toolName)
		}
		eps = append(eps, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("read hermes session: %w", err)
	}
	if !haveTS {
		return eps, 0, nil
	}
	return eps, maxTS, nil
}

// episodeID derives a stable id that also distinguishes tool messages sharing
// the same content and timestamp.
func episodeID(e store.Episode, toolName string) string {
	h := sha256.New()
	for _, part := range []string{
		e.Source, e.Role, e.TS.Format(time.RFC3339Nano),
		e.ConversationID, e.Project, e.Text, toolName,
	} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return "e_" + hex.EncodeToString(h.Sum(nil))[:16]
}

package store

import (
	"context"
	"fmt"
)

// RecentEpisodes returns up to limit episodes in one scope, newest first.
func (s *Store) RecentEpisodes(ctx context.Context, scope string, limit int) ([]Episode, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, source, role, ts, text, conversation_id, project, scope
		 FROM episodes WHERE scope = ? ORDER BY ts DESC, id DESC LIMIT ?`, scope, limit)
	if err != nil {
		return nil, fmt.Errorf("recent episodes: %w", err)
	}
	defer rows.Close()
	out := []Episode{}
	for rows.Next() {
		var e Episode
		var ts string
		if err := rows.Scan(&e.ID, &e.Source, &e.Role, &ts, &e.Text, &e.ConversationID, &e.Project, &e.Scope); err != nil {
			return nil, fmt.Errorf("scan episode: %w", err)
		}
		e.TS, err = parseTS(ts)
		if err != nil {
			return nil, fmt.Errorf("episode ts: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("episode rows: %w", err)
	}
	return out, nil
}

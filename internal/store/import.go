package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// AllEpisodes returns every episode ordered by time, oldest first.
func (s *Store) AllEpisodes(ctx context.Context) ([]Episode, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, source, role, ts, text, conversation_id, project, scope FROM episodes ORDER BY ts ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("all episodes: %w", err)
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

func (s *Store) rowExists(ctx context.Context, query string, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, query, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ImportEpisode inserts an episode with its id preserved. It reports whether a
// new row was created; an episode that already exists is left untouched.
func (s *Store) ImportEpisode(ctx context.Context, e Episode) (bool, error) {
	if e.ID == "" {
		return false, errors.New("episode id is required")
	}
	exists, err := s.rowExists(ctx, `SELECT 1 FROM episodes WHERE id = ?`, e.ID)
	if err != nil {
		return false, fmt.Errorf("check episode: %w", err)
	}
	if exists {
		return false, nil
	}
	if _, err := s.AddEpisode(ctx, e); err != nil {
		return false, err
	}
	return true, nil
}

// ImportFact inserts an active fact with its id preserved and records its
// first revision. It reports whether a new row was created; an existing fact
// is left untouched.
func (s *Store) ImportFact(ctx context.Context, f Fact) (bool, error) {
	if f.ID == "" {
		return false, errors.New("fact id is required")
	}
	if f.Status != "" && f.Status != FactActive {
		return false, fmt.Errorf("only active facts can be imported (got %q)", f.Status)
	}
	f.Status = FactActive
	exists, err := s.rowExists(ctx, `SELECT 1 FROM facts WHERE id = ?`, f.ID)
	if err != nil {
		return false, fmt.Errorf("check fact: %w", err)
	}
	if exists {
		return false, nil
	}
	if _, err := s.AddFact(ctx, f); err != nil {
		return false, err
	}
	return true, nil
}

// ImportBoundary inserts a boundary with its id preserved. It reports whether a
// new row was created; an existing boundary is left untouched.
func (s *Store) ImportBoundary(ctx context.Context, b Boundary) (bool, error) {
	if b.ID == "" {
		return false, errors.New("boundary id is required")
	}
	exists, err := s.rowExists(ctx, `SELECT 1 FROM boundaries WHERE id = ?`, b.ID)
	if err != nil {
		return false, fmt.Errorf("check boundary: %w", err)
	}
	if exists {
		return false, nil
	}
	if _, err := s.AddBoundary(ctx, b); err != nil {
		return false, err
	}
	return true, nil
}

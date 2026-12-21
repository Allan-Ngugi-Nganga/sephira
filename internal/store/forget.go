package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Tombstone kinds.
const (
	TombstoneEpisode = "episode"
	TombstoneFact    = "fact"
)

// Tombstone marks a row that was intentionally forgotten, so a later sync can
// remove the same row from a hosted account. It carries no content.
type Tombstone struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	DeletedAt string `json:"deleted_at"`
}

// deleteEpisodeTx removes an episode and everything derived from it: its
// embeddings, commit links, pending proposals and the facts that cite it as
// their source episode. The episodes_fts row is removed by the delete trigger.
// It reports whether the episode existed, its scope and the ids of the derived
// facts that were removed with it.
func (s *Store) deleteEpisodeTx(ctx context.Context, tx *sql.Tx, id string) (found bool, scope string, factIDs []string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT scope FROM episodes WHERE id = ?`, id).Scan(&scope)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil, nil
	}
	if err != nil {
		return false, "", nil, fmt.Errorf("look up episode: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM facts WHERE source_episode_id = ? ORDER BY id`, id)
	if err != nil {
		return false, "", nil, fmt.Errorf("find derived facts: %w", err)
	}
	for rows.Next() {
		var fid string
		if err := rows.Scan(&fid); err != nil {
			rows.Close()
			return false, "", nil, fmt.Errorf("scan derived fact: %w", err)
		}
		factIDs = append(factIDs, fid)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, "", nil, fmt.Errorf("derived facts rows: %w", err)
	}
	rows.Close()
	for _, fid := range factIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM fact_revisions WHERE fact_id = ?`, fid); err != nil {
			return false, "", nil, fmt.Errorf("delete fact revisions: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM facts WHERE id = ?`, fid); err != nil {
			return false, "", nil, fmt.Errorf("delete derived fact: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM proposals WHERE source_episode_id = ?`, id); err != nil {
		return false, "", nil, fmt.Errorf("delete proposals: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM episode_commits WHERE episode_id = ?`, id); err != nil {
		return false, "", nil, fmt.Errorf("delete episode links: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM embeddings WHERE episode_id = ?`, id); err != nil {
		return false, "", nil, fmt.Errorf("delete embeddings: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM episodes WHERE id = ?`, id); err != nil {
		return false, "", nil, fmt.Errorf("delete episode: %w", err)
	}
	return true, scope, factIDs, nil
}

// deleteFactTx removes a fact and its revision history.
func (s *Store) deleteFactTx(ctx context.Context, tx *sql.Tx, id string) (found bool, scope string, err error) {
	err = tx.QueryRowContext(ctx, `SELECT scope FROM facts WHERE id = ?`, id).Scan(&scope)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("look up fact: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM fact_revisions WHERE fact_id = ?`, id); err != nil {
		return false, "", fmt.Errorf("delete fact revisions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM facts WHERE id = ?`, id); err != nil {
		return false, "", fmt.Errorf("delete fact: %w", err)
	}
	return true, scope, nil
}

func insertTombstone(ctx context.Context, tx *sql.Tx, kind, id, ts string) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO tombstones(id, kind, deleted_at) VALUES (?, ?, ?)`, id, kind, ts); err != nil {
		return fmt.Errorf("insert tombstone: %w", err)
	}
	return nil
}

// Forget removes an episode or a fact by id and returns which kind it was.
// It records content-free tombstones (the row, plus any facts derived from a
// forgotten episode) and appends one audit row with the action "forget", the
// removed row's scope and a count — never the content or the ids. Forgetting
// something that is already gone reports found=false and changes nothing.
func (s *Store) Forget(ctx context.Context, id, actor string) (kind string, found bool, err error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false, errors.New("id is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if actor == "" {
		actor = "cli"
	}

	// Episode first (ids are prefixed, but check both tables so any id works).
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("begin forget: %w", err)
	}
	epFound, epScope, factIDs, derr := s.deleteEpisodeTx(ctx, tx, id)
	if derr != nil {
		tx.Rollback()
		return "", false, derr
	}
	if epFound {
		if err := insertTombstone(ctx, tx, TombstoneEpisode, id, now); err != nil {
			tx.Rollback()
			return "", false, err
		}
		for _, fid := range factIDs {
			if err := insertTombstone(ctx, tx, TombstoneFact, fid, now); err != nil {
				tx.Rollback()
				return "", false, err
			}
		}
		if err := tx.Commit(); err != nil {
			return "", false, fmt.Errorf("commit forget: %w", err)
		}
		if err := s.AppendAudit(ctx, AuditEntry{
			TS: now, Actor: actor, Action: "forget", Scope: epScope, ResultIDs: []string{}, ResultCount: 1 + len(factIDs),
		}); err != nil {
			return "episode", true, err
		}
		return "episode", true, nil
	}
	tx.Rollback()

	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("begin forget: %w", err)
	}
	fFound, fScope, ferr := s.deleteFactTx(ctx, tx, id)
	if ferr != nil {
		tx.Rollback()
		return "", false, ferr
	}
	if !fFound {
		tx.Rollback()
		return "", false, nil
	}
	if err := insertTombstone(ctx, tx, TombstoneFact, id, now); err != nil {
		tx.Rollback()
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf("commit forget: %w", err)
	}
	if err := s.AppendAudit(ctx, AuditEntry{
		TS: now, Actor: actor, Action: "forget", Scope: fScope, ResultIDs: []string{}, ResultCount: 1,
	}); err != nil {
		return "fact", true, err
	}
	return "fact", true, nil
}

// ListTombstones returns every recorded deletion, oldest first.
func (s *Store) ListTombstones(ctx context.Context) ([]Tombstone, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, kind, deleted_at FROM tombstones ORDER BY deleted_at ASC, kind ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list tombstones: %w", err)
	}
	defer rows.Close()
	out := []Tombstone{}
	for rows.Next() {
		var t Tombstone
		if err := rows.Scan(&t.ID, &t.Kind, &t.DeletedAt); err != nil {
			return nil, fmt.Errorf("scan tombstone: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("tombstone rows: %w", err)
	}
	return out, nil
}

// ApplyTombstones removes the rows named by tombstones from this store, used
// by hosted import to propagate local deletions. It records no new tombstones
// and no audit row (the import handler writes the sync row) and reports how
// many tombstones actually removed something. Unknown kinds are an error.
func (s *Store) ApplyTombstones(ctx context.Context, tombs []Tombstone) (int, error) {
	removed := 0
	for _, t := range tombs {
		id := strings.TrimSpace(t.ID)
		if id == "" {
			return removed, errors.New("tombstone id is required")
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return removed, fmt.Errorf("begin tombstone: %w", err)
		}
		var found bool
		switch strings.TrimSpace(t.Kind) {
		case TombstoneEpisode:
			found, _, _, err = s.deleteEpisodeTx(ctx, tx, id)
		case TombstoneFact:
			found, _, err = s.deleteFactTx(ctx, tx, id)
		default:
			err = fmt.Errorf("unknown tombstone kind %q", t.Kind)
		}
		if err != nil {
			tx.Rollback()
			return removed, err
		}
		if err := tx.Commit(); err != nil {
			return removed, fmt.Errorf("commit tombstone: %w", err)
		}
		if found {
			removed++
		}
	}
	return removed, nil
}

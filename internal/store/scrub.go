package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/redact"
)

const scrubMigrationName = "redact-v1"

// scrubSecrets rewrites rows that were stored before redaction existed (or
// before a redaction rule was added). It runs once per database, inside
// Open's migrate step, and is recorded in data_migrations so later opens skip
// the scan. Episodes are rewritten in place, keeping their ids so facts,
// commit links and audit ids stay valid; their embeddings are dropped because
// the text they were computed from changed, and sephira index re-embeds them.
func (s *Store) scrubSecrets(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS data_migrations (
		name TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("data migrations table: %w", err)
	}
	var done int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM data_migrations WHERE name = ?`, scrubMigrationName).Scan(&done); err != nil {
		return fmt.Errorf("data migration check: %w", err)
	}
	if done > 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin scrub: %w", err)
	}
	defer tx.Rollback()

	// Episodes.
	episodes := map[string]string{}
	rows, err := tx.QueryContext(ctx, `SELECT id, text FROM episodes`)
	if err != nil {
		return fmt.Errorf("select episodes: %w", err)
	}
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			rows.Close()
			return fmt.Errorf("scan episode: %w", err)
		}
		if red := redact.Text(text); red != text {
			episodes[id] = red
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("episode rows: %w", err)
	}
	for id, text := range episodes {
		if _, err := tx.ExecContext(ctx, `UPDATE episodes SET text = ? WHERE id = ?`, text, id); err != nil {
			return fmt.Errorf("scrub episode %s: %w", id, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM embeddings WHERE episode_id = ?`, id); err != nil {
			return fmt.Errorf("drop embeddings %s: %w", id, err)
		}
	}
	// Facts, fact revisions and proposals: claims and quotes.
	if err := scrubTable(ctx, tx, `SELECT id, claim, evidence_quote FROM facts`,
		func(id, claim, quote string) error {
			_, err := tx.ExecContext(ctx, `UPDATE facts SET claim = ?, evidence_quote = ? WHERE id = ?`, claim, quote, id)
			return err
		}); err != nil {
		return fmt.Errorf("scrub facts: %w", err)
	}
	if err := scrubTable(ctx, tx, `SELECT CAST(rev AS TEXT), claim, evidence_quote FROM fact_revisions`,
		func(id, claim, quote string) error {
			_, err := tx.ExecContext(ctx, `UPDATE fact_revisions SET claim = ?, evidence_quote = ? WHERE rev = ?`, claim, quote, id)
			return err
		}); err != nil {
		return fmt.Errorf("scrub fact revisions: %w", err)
	}
	if err := scrubTable(ctx, tx, `SELECT id, claim, evidence_quote FROM proposals`,
		func(id, claim, quote string) error {
			_, err := tx.ExecContext(ctx, `UPDATE proposals SET claim = ?, evidence_quote = ? WHERE id = ?`, claim, quote, id)
			return err
		}); err != nil {
		return fmt.Errorf("scrub proposals: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO data_migrations(name, applied_at) VALUES (?, ?)`,
		scrubMigrationName, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("record scrub: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit scrub: %w", err)
	}
	return nil
}

// scrubTable applies redaction to (claim, quote) columns of one table and
// calls update for each row that changed.
func scrubTable(ctx context.Context, tx *sql.Tx, query string, update func(id, claim, quote string) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	type change struct{ id, claim, quote string }
	var changes []change
	for rows.Next() {
		var id, claim, quote string
		if err := rows.Scan(&id, &claim, &quote); err != nil {
			rows.Close()
			return err
		}
		nc, nq := redact.Text(claim), redact.Text(quote)
		if nc != claim || nq != quote {
			changes = append(changes, change{id, nc, nq})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range changes {
		if err := update(c.id, c.claim, c.quote); err != nil {
			return err
		}
	}
	return nil
}

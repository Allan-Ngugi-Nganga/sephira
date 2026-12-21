package pgstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/redact"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// RecentEpisodes returns the newest episodes of one scope.
func (s *Store) RecentEpisodes(ctx context.Context, scope string, limit int) ([]store.Episode, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, source, role, ts, text, conversation_id, project, scope
		 FROM episodes WHERE scope = $1 ORDER BY ts DESC, id DESC LIMIT $2`, scope, limit)
	if err != nil {
		return nil, fmt.Errorf("recent episodes: %w", err)
	}
	defer rows.Close()
	out := []store.Episode{}
	for rows.Next() {
		e, err := scanEpisode(rows)
		if err != nil {
			return nil, fmt.Errorf("scan episode: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("episode rows: %w", err)
	}
	return out, nil
}

// GetEpisode returns one episode by id.
func (s *Store) GetEpisode(ctx context.Context, id string) (store.Episode, error) {
	if _, err := s.dataCtx(); err != nil {
		return store.Episode{}, err
	}
	e, err := scanEpisode(s.pool.QueryRow(ctx,
		`SELECT id, source, role, ts, text, conversation_id, project, scope FROM episodes WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Episode{}, store.ErrNotFound
	}
	if err != nil {
		return store.Episode{}, fmt.Errorf("get episode: %w", err)
	}
	return e, nil
}

// ListFacts returns active facts, newest first.
func (s *Store) ListFacts(ctx context.Context, scope string, limit int) ([]store.Fact, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, err
	}
	q := `SELECT ` + factColumns + ` FROM facts WHERE status = $1`
	args := []any{store.FactActive}
	if scope != "" {
		q += ` AND scope = $2`
		args = append(args, scope)
	}
	q += ` ORDER BY valid_from DESC, rid DESC`
	if limit > 0 {
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list facts: %w", err)
	}
	defer rows.Close()
	out := []store.Fact{}
	for rows.Next() {
		f, err := scanFact(rows)
		if err != nil {
			return nil, fmt.Errorf("scan fact: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// ActiveFactByKey returns the active fact with the given scope and key.
func (s *Store) ActiveFactByKey(ctx context.Context, scope, key string) (store.Fact, bool, error) {
	if _, err := s.dataCtx(); err != nil {
		return store.Fact{}, false, err
	}
	scope, key = strings.TrimSpace(scope), strings.TrimSpace(key)
	if key == "" {
		return store.Fact{}, false, nil
	}
	f, err := scanFact(s.pool.QueryRow(ctx,
		`SELECT `+factColumns+` FROM facts WHERE status = $1 AND scope = $2 AND key = $3
		 ORDER BY valid_from DESC, rid DESC LIMIT 1`, store.FactActive, scope, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Fact{}, false, nil
	}
	if err != nil {
		return store.Fact{}, false, fmt.Errorf("find fact by key: %w", err)
	}
	return f, true, nil
}

// FactValidity checks a fact's evidence against its source episode.
func (s *Store) FactValidity(ctx context.Context, f store.Fact) (string, error) {
	if _, err := s.dataCtx(); err != nil {
		return "", err
	}
	var text string
	err := s.pool.QueryRow(ctx, `SELECT text FROM episodes WHERE id = $1`, f.SourceEpisodeID).Scan(&text)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ValidityUnverifiable, nil
	}
	if err != nil {
		return "", fmt.Errorf("fact validity: %w", err)
	}
	if q := strings.TrimSpace(f.EvidenceQuote); q != "" && !strings.Contains(text, q) {
		return store.ValidityStale, nil
	}
	return store.ValidityValid, nil
}

// AddProposal records a pending proposal; it never writes a fact.
func (s *Store) AddProposal(ctx context.Context, p store.Proposal) (store.Proposal, error) {
	acct, err := s.dataCtx()
	if err != nil {
		return store.Proposal{}, err
	}
	p.Claim = redact.Text(strings.TrimSpace(p.Claim))
	p.Scope = strings.TrimSpace(p.Scope)
	p.SourceEpisodeID = strings.TrimSpace(p.SourceEpisodeID)
	p.Key = strings.TrimSpace(p.Key)
	p.EvidenceQuote = redact.Text(strings.TrimSpace(p.EvidenceQuote))
	if p.Claim == "" || p.Scope == "" || p.SourceEpisodeID == "" {
		return store.Proposal{}, errors.New("proposal claim, scope and source episode are required")
	}
	if p.Status == "" {
		p.Status = store.ProposalPending
	}
	switch p.Status {
	case store.ProposalPending, store.ProposalAccepted, store.ProposalRejected:
	default:
		return store.Proposal{}, fmt.Errorf("unknown proposal status %q", p.Status)
	}
	now := time.Now().UTC()
	if p.CreatedAt == "" {
		p.CreatedAt = now.Format(time.RFC3339)
	}
	if p.ExpiresAt == "" {
		p.ExpiresAt = now.Add(7 * 24 * time.Hour).Format(time.RFC3339)
	}
	if p.ID == "" {
		id, err := randomID("p_")
		if err != nil {
			return store.Proposal{}, err
		}
		p.ID = id
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO proposals(account_id, id, claim, scope, source_episode_id, status, created_at, expires_at, key, evidence_quote, expected_revision)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		acct, p.ID, p.Claim, p.Scope, p.SourceEpisodeID, p.Status, p.CreatedAt, p.ExpiresAt, p.Key, p.EvidenceQuote, p.ExpectedRevision); err != nil {
		return store.Proposal{}, fmt.Errorf("insert proposal: %w", err)
	}
	return p, nil
}

// CommitsForEpisode returns commits linked to the episode, newest first.
func (s *Store) CommitsForEpisode(ctx context.Context, episodeID string) ([]store.Commit, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT c.hash, c.repo, c.ts, c.subject
		 FROM episode_commits ec JOIN commits c ON c.hash = ec.commit_hash AND c.repo = ec.repo
		 WHERE ec.episode_id = $1 ORDER BY c.ts DESC, c.hash ASC`, episodeID)
	if err != nil {
		return nil, fmt.Errorf("commits for episode: %w", err)
	}
	defer rows.Close()
	out := []store.Commit{}
	for rows.Next() {
		var c store.Commit
		if err := rows.Scan(&c.Hash, &c.Repo, &c.TS, &c.Subject); err != nil {
			return nil, fmt.Errorf("scan commit: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ActiveBoundariesFor returns the active rules that apply to scope: global
// rules plus rules scoped to scope itself.
func (s *Store) ActiveBoundariesFor(ctx context.Context, scope string) ([]store.Boundary, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, rule, scope, created_at, revoked_at FROM boundaries
		 WHERE revoked_at = '' AND (scope = '' OR scope = $1)
		 ORDER BY created_at ASC, id ASC`, scope)
	if err != nil {
		return nil, fmt.Errorf("active boundaries: %w", err)
	}
	defer rows.Close()
	out := []store.Boundary{}
	for rows.Next() {
		b, err := scanBoundary(rows)
		if err != nil {
			return nil, fmt.Errorf("scan boundary: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// AppendAudit appends one row to the account's audit hash chain.
func (s *Store) AppendAudit(ctx context.Context, e store.AuditEntry) error {
	acct, err := s.dataCtx()
	if err != nil {
		return err
	}
	if e.TS == "" {
		e.TS = time.Now().UTC().Format(time.RFC3339)
	}
	if e.ResultIDs == nil {
		e.ResultIDs = []string{}
	}
	if e.ResultCount == 0 {
		e.ResultCount = len(e.ResultIDs)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin audit: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	// Serialise appends for this account: the chain is a single writer stream.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "audit:"+acct); err != nil {
		return fmt.Errorf("lock audit: %w", err)
	}
	var prevSeq int64
	var prevHash string
	err = tx.QueryRow(ctx, `SELECT seq, hash FROM audit ORDER BY seq DESC LIMIT 1`).Scan(&prevSeq, &prevHash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("read audit head: %w", err)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		prevSeq, prevHash = 0, ""
	}
	e.Seq = prevSeq + 1
	e.PrevHash = prevHash
	h, err := store.AuditHash(prevHash, e)
	if err != nil {
		return err
	}
	e.Hash = h
	ids, err := json.Marshal(e.ResultIDs)
	if err != nil {
		return fmt.Errorf("encode result ids: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO audit(account_id, seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		acct, e.Seq, e.TS, e.Actor, e.Action, e.Scope, e.QueryHash, string(ids), e.ResultCount, e.PrevHash, e.Hash); err != nil {
		return fmt.Errorf("insert audit: %w", err)
	}
	return tx.Commit(ctx)
}

// ListAudit returns audit rows newest first.
func (s *Store) ListAudit(ctx context.Context, limit int) ([]store.AuditEntry, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, err
	}
	q := `SELECT seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash
		  FROM audit ORDER BY seq DESC`
	args := []any{}
	if limit > 0 {
		q += ` LIMIT 1` // placeholder replaced below
		args = append(args, limit)
		q = `SELECT seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash
			 FROM audit ORDER BY seq DESC LIMIT $1`
	}
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit: %w", err)
	}
	defer rows.Close()
	out := []store.AuditEntry{}
	for rows.Next() {
		var e store.AuditEntry
		var idsJSON string
		if err := rows.Scan(&e.Seq, &e.TS, &e.Actor, &e.Action, &e.Scope, &e.QueryHash, &idsJSON, &e.ResultCount, &e.PrevHash, &e.Hash); err != nil {
			return nil, fmt.Errorf("scan audit: %w", err)
		}
		if idsJSON != "" {
			_ = json.Unmarshal([]byte(idsJSON), &e.ResultIDs)
		}
		if e.ResultIDs == nil {
			e.ResultIDs = []string{}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// addEpisode inserts an episode (redacted, content id, scope default work).
func (s *Store) addEpisode(ctx context.Context, e store.Episode) (store.Episode, error) {
	acct, err := s.dataCtx()
	if err != nil {
		return store.Episode{}, err
	}
	if strings.TrimSpace(e.Source) == "" || strings.TrimSpace(e.Role) == "" {
		return store.Episode{}, errors.New("episode source and role are required")
	}
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	e.TS = e.TS.UTC()
	e.Text = redact.Text(e.Text)
	e.Scope = strings.TrimSpace(e.Scope)
	explicit := e.Scope != ""
	if !explicit {
		e.Scope = "work"
	}
	if e.ID == "" {
		e.ID = store.DeriveEpisodeID(e)
	}
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO episodes(account_id, id, source, role, ts, text, conversation_id, project, scope)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (account_id, id) DO NOTHING`,
		acct, e.ID, e.Source, e.Role, formatTS(e.TS), e.Text, e.ConversationID, e.Project, e.Scope)
	if err != nil {
		return store.Episode{}, fmt.Errorf("insert episode: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if explicit {
			if _, err := s.pool.Exec(ctx, `UPDATE episodes SET scope = $1 WHERE id = $2 AND scope <> $1`, e.Scope, e.ID); err != nil {
				return store.Episode{}, fmt.Errorf("retag episode: %w", err)
			}
		}
		_ = s.pool.QueryRow(ctx, `SELECT scope FROM episodes WHERE id = $1`, e.ID).Scan(&e.Scope)
	}
	return e, nil
}

func (s *Store) rowExists(ctx context.Context, table, id string) (bool, error) {
	var one int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM `+table+` WHERE id = $1`, id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ImportEpisode inserts an episode with its id preserved; existing rows are kept.
func (s *Store) ImportEpisode(ctx context.Context, e store.Episode) (bool, error) {
	if _, err := s.dataCtx(); err != nil {
		return false, err
	}
	if e.ID == "" {
		return false, errors.New("episode id is required")
	}
	exists, err := s.rowExists(ctx, "episodes", e.ID)
	if err != nil || exists {
		return false, err
	}
	if _, err := s.addEpisode(ctx, e); err != nil {
		return false, err
	}
	return true, nil
}

// ImportFact inserts an active fact with its id preserved and records its first revision.
func (s *Store) ImportFact(ctx context.Context, f store.Fact) (bool, error) {
	acct, err := s.dataCtx()
	if err != nil {
		return false, err
	}
	if f.ID == "" {
		return false, errors.New("fact id is required")
	}
	if f.Status != "" && f.Status != store.FactActive {
		return false, fmt.Errorf("only active facts can be imported (got %q)", f.Status)
	}
	exists, err := s.rowExists(ctx, "facts", f.ID)
	if err != nil || exists {
		return false, err
	}
	f.Claim = redact.Text(strings.TrimSpace(f.Claim))
	f.Scope = strings.TrimSpace(f.Scope)
	f.SourceEpisodeID = strings.TrimSpace(f.SourceEpisodeID)
	f.Key = strings.TrimSpace(f.Key)
	f.EvidenceQuote = redact.Text(strings.TrimSpace(f.EvidenceQuote))
	if f.Claim == "" || f.Scope == "" || f.SourceEpisodeID == "" {
		return false, errors.New("fact claim, scope and source episode are required")
	}
	if f.ValidFrom == "" {
		f.ValidFrom = time.Now().UTC().Format("2006-01-02")
	}
	f.Status = store.FactActive
	if f.Rev <= 0 {
		f.Rev = 1
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx,
		`INSERT INTO facts(account_id, id, claim, scope, source_episode_id, valid_from, superseded_by, status, key, rev, evidence_quote)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		acct, f.ID, f.Claim, f.Scope, f.SourceEpisodeID, f.ValidFrom, f.SupersededBy, f.Status, f.Key, f.Rev, f.EvidenceQuote); err != nil {
		return false, fmt.Errorf("insert fact: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO fact_revisions(account_id, fact_id, claim, scope, source_episode_id, evidence_quote, status, valid_from, changed_at, changed_by)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		acct, f.ID, f.Claim, f.Scope, f.SourceEpisodeID, f.EvidenceQuote, f.Status, f.ValidFrom, now, "user"); err != nil {
		return false, fmt.Errorf("insert fact revision: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit fact: %w", err)
	}
	return true, nil
}

// ImportBoundary inserts a boundary with its id preserved.
func (s *Store) ImportBoundary(ctx context.Context, b store.Boundary) (bool, error) {
	acct, err := s.dataCtx()
	if err != nil {
		return false, err
	}
	if b.ID == "" {
		return false, errors.New("boundary id is required")
	}
	exists, err := s.rowExists(ctx, "boundaries", b.ID)
	if err != nil || exists {
		return false, err
	}
	b.Rule = redact.Text(strings.TrimSpace(b.Rule))
	b.Scope = strings.TrimSpace(b.Scope)
	if b.Rule == "" {
		return false, errors.New("boundary rule is required")
	}
	if !validBoundaryScope(b.Scope) {
		return false, fmt.Errorf("unknown boundary scope %q", b.Scope)
	}
	if b.CreatedAt == "" {
		b.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO boundaries(account_id, id, rule, scope, created_at, revoked_at) VALUES ($1,$2,$3,$4,$5,$6)`,
		acct, b.ID, b.Rule, b.Scope, b.CreatedAt, b.RevokedAt); err != nil {
		return false, fmt.Errorf("insert boundary: %w", err)
	}
	return true, nil
}

func validBoundaryScope(scope string) bool {
	switch scope {
	case "", "identity", "work", "voice", "preferences", "projects":
		return true
	}
	return false
}

// ApplyTombstones removes the rows named by tombstones (used by hosted sync).
func (s *Store) ApplyTombstones(ctx context.Context, tombs []store.Tombstone) (int, error) {
	if _, err := s.dataCtx(); err != nil {
		return 0, err
	}
	removed := 0
	for _, t := range tombs {
		id := strings.TrimSpace(t.ID)
		if id == "" {
			return removed, errors.New("tombstone id is required")
		}
		tx, err := s.pool.Begin(ctx)
		if err != nil {
			return removed, err
		}
		var found bool
		switch strings.TrimSpace(t.Kind) {
		case store.TombstoneEpisode:
			found, err = deleteEpisodeTx(ctx, tx, id)
		case store.TombstoneFact:
			found, err = deleteFactTx(ctx, tx, id)
		default:
			err = fmt.Errorf("unknown tombstone kind %q", t.Kind)
		}
		if err != nil {
			tx.Rollback(ctx) //nolint:errcheck
			return removed, err
		}
		if err := tx.Commit(ctx); err != nil {
			return removed, err
		}
		if found {
			removed++
		}
	}
	return removed, nil
}

func deleteEpisodeTx(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	var found int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM episodes WHERE id = $1`, id).Scan(&found); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	rows, err := tx.Query(ctx, `SELECT id FROM facts WHERE source_episode_id = $1`, id)
	if err != nil {
		return false, err
	}
	var fids []string
	for rows.Next() {
		var fid string
		if err := rows.Scan(&fid); err != nil {
			rows.Close()
			return false, err
		}
		fids = append(fids, fid)
	}
	rows.Close()
	for _, fid := range fids {
		if _, err := tx.Exec(ctx, `DELETE FROM fact_revisions WHERE fact_id = $1`, fid); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM facts WHERE id = $1`, fid); err != nil {
			return false, err
		}
	}
	for _, q := range []string{
		`DELETE FROM proposals WHERE source_episode_id = $1`,
		`DELETE FROM episode_commits WHERE episode_id = $1`,
		`DELETE FROM embeddings WHERE episode_id = $1`,
		`DELETE FROM episodes WHERE id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return false, err
		}
	}
	return true, nil
}

func deleteFactTx(ctx context.Context, tx pgx.Tx, id string) (bool, error) {
	var one int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM facts WHERE id = $1`, id).Scan(&one); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM fact_revisions WHERE fact_id = $1`, id); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM facts WHERE id = $1`, id); err != nil {
		return false, err
	}
	return true, nil
}

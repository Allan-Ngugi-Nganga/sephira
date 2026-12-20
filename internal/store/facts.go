package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/redact"
)

// Fact statuses.
const (
	FactActive     = "active"
	FactSuperseded = "superseded"
	FactRejected   = "rejected"
)

// Proposal statuses.
const (
	ProposalPending  = "pending"
	ProposalAccepted = "accepted"
	ProposalRejected = "rejected"
)

// Fact validity values returned by FactValidity.
const (
	ValidityValid        = "valid"
	ValidityStale        = "stale"
	ValidityUnverifiable = "unverifiable"
)

// ErrRevisionConflict reports that accepting a keyed proposal would overwrite
// a fact revision the caller did not expect. The proposal stays pending.
type ErrRevisionConflict struct {
	FactID       string
	Key          string
	CurrentRev   int
	CurrentClaim string
}

func (e *ErrRevisionConflict) Error() string {
	msg := fmt.Sprintf("fact %s is at revision %d", e.FactID, e.CurrentRev)
	if e.Key != "" {
		msg += fmt.Sprintf(" for key %q", e.Key)
	}
	msg += fmt.Sprintf(" with claim %q; re-read and retry with expected_revision %d", e.CurrentClaim, e.CurrentRev)
	return msg
}

// Is makes errors.Is(err, &ErrRevisionConflict{}) match any revision conflict.
func (e *ErrRevisionConflict) Is(target error) bool {
	_, ok := target.(*ErrRevisionConflict)
	return ok
}

// Fact is a derived, versioned statement about the user.
type Fact struct {
	ID              string `json:"id"`
	Claim           string `json:"claim"`
	Scope           string `json:"scope"`
	SourceEpisodeID string `json:"source_episode_id"`
	ValidFrom       string `json:"valid_from"`
	SupersededBy    string `json:"superseded_by,omitempty"`
	Status          string `json:"status"`
	Key             string `json:"key,omitempty"`
	Rev             int    `json:"rev"`
	EvidenceQuote   string `json:"evidence_quote,omitempty"`
}

// Proposal is a fact an agent wants to add; a user must accept it first.
type Proposal struct {
	ID               string `json:"id"`
	Claim            string `json:"claim"`
	Scope            string `json:"scope"`
	SourceEpisodeID  string `json:"source_episode_id"`
	Status           string `json:"status"`
	CreatedAt        string `json:"created_at"`
	ExpiresAt        string `json:"expires_at"`
	Key              string `json:"key,omitempty"`
	EvidenceQuote    string `json:"evidence_quote,omitempty"`
	ExpectedRevision int    `json:"expected_revision,omitempty"`
}

// randomID returns a prefixed short random identifier, e.g. f_1a2b3c4d5e6f.
func randomID(prefix string) (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random id: %w", err)
	}
	return prefix + hex.EncodeToString(b), nil
}

// factColumns is the canonical column list for reading a Fact.
const factColumns = `id, claim, scope, source_episode_id, valid_from, superseded_by, status, key, rev, evidence_quote`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFact(r rowScanner) (Fact, error) {
	var f Fact
	err := r.Scan(&f.ID, &f.Claim, &f.Scope, &f.SourceEpisodeID, &f.ValidFrom,
		&f.SupersededBy, &f.Status, &f.Key, &f.Rev, &f.EvidenceQuote)
	return f, err
}

type execContexter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// recordRevision appends one row to fact_revisions for the fact's current state.
func recordRevision(ctx context.Context, ex execContexter, f Fact, changedBy string) error {
	if changedBy == "" {
		changedBy = "user"
	}
	if _, err := ex.ExecContext(ctx,
		`INSERT INTO fact_revisions(fact_id, claim, scope, source_episode_id, evidence_quote, status, valid_from, changed_at, changed_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.Claim, f.Scope, f.SourceEpisodeID, f.EvidenceQuote, f.Status, f.ValidFrom,
		time.Now().UTC().Format(time.RFC3339), changedBy); err != nil {
		return fmt.Errorf("insert fact revision: %w", err)
	}
	return nil
}

// AddFact inserts a fact and its first revision row in one transaction and
// returns the stored record. ID, valid_from (today), rev (1) and status
// (active) are filled in when empty.
func (s *Store) AddFact(ctx context.Context, f Fact) (Fact, error) {
	f.Claim = redact.Text(strings.TrimSpace(f.Claim))
	f.Scope = strings.TrimSpace(f.Scope)
	f.SourceEpisodeID = strings.TrimSpace(f.SourceEpisodeID)
	f.Key = strings.TrimSpace(f.Key)
	f.EvidenceQuote = redact.Text(strings.TrimSpace(f.EvidenceQuote))
	if f.Claim == "" {
		return Fact{}, errors.New("fact claim is required")
	}
	if f.Scope == "" {
		return Fact{}, errors.New("fact scope is required")
	}
	if f.SourceEpisodeID == "" {
		return Fact{}, errors.New("fact source episode is required")
	}
	if f.ValidFrom == "" {
		f.ValidFrom = time.Now().UTC().Format("2006-01-02")
	}
	if f.Status == "" {
		f.Status = FactActive
	}
	if f.Rev <= 0 {
		f.Rev = 1
	}
	switch f.Status {
	case FactActive, FactSuperseded, FactRejected:
	default:
		return Fact{}, fmt.Errorf("unknown fact status %q", f.Status)
	}
	if f.ID == "" {
		id, err := randomID("f_")
		if err != nil {
			return Fact{}, err
		}
		f.ID = id
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Fact{}, fmt.Errorf("begin add fact: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO facts(id, claim, scope, source_episode_id, valid_from, superseded_by, status, key, rev, evidence_quote)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.Claim, f.Scope, f.SourceEpisodeID, f.ValidFrom, f.SupersededBy, f.Status,
		f.Key, f.Rev, f.EvidenceQuote); err != nil {
		tx.Rollback()
		return Fact{}, fmt.Errorf("insert fact: %w", err)
	}
	if err := recordRevision(ctx, tx, f, "user"); err != nil {
		tx.Rollback()
		return Fact{}, err
	}
	if err := tx.Commit(); err != nil {
		return Fact{}, fmt.Errorf("commit add fact: %w", err)
	}
	return f, nil
}

// ActiveFactByKey returns the active fact with the given (scope, key). The
// boolean reports whether one exists; an empty key never matches.
func (s *Store) ActiveFactByKey(ctx context.Context, scope, key string) (Fact, bool, error) {
	scope = strings.TrimSpace(scope)
	key = strings.TrimSpace(key)
	if key == "" {
		return Fact{}, false, nil
	}
	row := s.db.QueryRowContext(ctx,
		`SELECT `+factColumns+` FROM facts
		 WHERE status = ? AND scope = ? AND key = ?
		 ORDER BY valid_from DESC, rowid DESC LIMIT 1`, FactActive, scope, key)
	f, err := scanFact(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Fact{}, false, nil
		}
		return Fact{}, false, fmt.Errorf("find fact by key: %w", err)
	}
	return f, true, nil
}

// ListFacts returns active facts newest first, optionally filtered by scope
// (empty scope means all scopes). A limit <= 0 returns every matching fact.
func (s *Store) ListFacts(ctx context.Context, scope string, limit int) ([]Fact, error) {
	query := `SELECT ` + factColumns + ` FROM facts WHERE status = ?`
	args := []any{FactActive}
	if scope != "" {
		query += ` AND scope = ?`
		args = append(args, scope)
	}
	query += ` ORDER BY valid_from DESC, rowid DESC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list facts: %w", err)
	}
	defer rows.Close()
	out := []Fact{}
	for rows.Next() {
		f, err := scanFact(rows)
		if err != nil {
			return nil, fmt.Errorf("scan fact: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("fact rows: %w", err)
	}
	return out, nil
}

// FactValidity checks a fact's evidence against its source episode. A missing
// source episode is unverifiable; a non-empty evidence quote that no longer
// appears in the episode text is stale; everything else is valid.
func (s *Store) FactValidity(ctx context.Context, f Fact) (string, error) {
	var text string
	err := s.db.QueryRowContext(ctx, `SELECT text FROM episodes WHERE id = ?`, f.SourceEpisodeID).Scan(&text)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ValidityUnverifiable, nil
		}
		return "", fmt.Errorf("fact validity: %w", err)
	}
	if q := strings.TrimSpace(f.EvidenceQuote); q != "" && !strings.Contains(text, q) {
		return ValidityStale, nil
	}
	return ValidityValid, nil
}

// AddProposal records a pending proposal. It never writes a fact. ID, status
// (pending), created_at and expires_at (7 days later) are filled in when empty.
func (s *Store) AddProposal(ctx context.Context, p Proposal) (Proposal, error) {
	p.Claim = redact.Text(strings.TrimSpace(p.Claim))
	p.Scope = strings.TrimSpace(p.Scope)
	p.SourceEpisodeID = strings.TrimSpace(p.SourceEpisodeID)
	p.Key = strings.TrimSpace(p.Key)
	p.EvidenceQuote = redact.Text(strings.TrimSpace(p.EvidenceQuote))
	if p.Claim == "" {
		return Proposal{}, errors.New("proposal claim is required")
	}
	if p.Scope == "" {
		return Proposal{}, errors.New("proposal scope is required")
	}
	if p.SourceEpisodeID == "" {
		return Proposal{}, errors.New("proposal source episode is required")
	}
	if p.Status == "" {
		p.Status = ProposalPending
	}
	switch p.Status {
	case ProposalPending, ProposalAccepted, ProposalRejected:
	default:
		return Proposal{}, fmt.Errorf("unknown proposal status %q", p.Status)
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
			return Proposal{}, err
		}
		p.ID = id
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO proposals(id, claim, scope, source_episode_id, status, created_at, expires_at, key, evidence_quote, expected_revision)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Claim, p.Scope, p.SourceEpisodeID, p.Status, p.CreatedAt, p.ExpiresAt,
		p.Key, p.EvidenceQuote, p.ExpectedRevision); err != nil {
		return Proposal{}, fmt.Errorf("insert proposal: %w", err)
	}
	return p, nil
}

// ListProposals returns proposals newest first, optionally filtered by status
// (empty status means all statuses).
func (s *Store) ListProposals(ctx context.Context, status string) ([]Proposal, error) {
	if status != "" {
		switch status {
		case ProposalPending, ProposalAccepted, ProposalRejected:
		default:
			return nil, fmt.Errorf("unknown proposal status %q", status)
		}
	}
	query := `SELECT id, claim, scope, source_episode_id, status, created_at, expires_at, key, evidence_quote, expected_revision FROM proposals`
	var args []any
	if status != "" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC, rowid DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list proposals: %w", err)
	}
	defer rows.Close()
	out := []Proposal{}
	for rows.Next() {
		var p Proposal
		if err := rows.Scan(&p.ID, &p.Claim, &p.Scope, &p.SourceEpisodeID,
			&p.Status, &p.CreatedAt, &p.ExpiresAt, &p.Key, &p.EvidenceQuote, &p.ExpectedRevision); err != nil {
			return nil, fmt.Errorf("scan proposal: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("proposal rows: %w", err)
	}
	return out, nil
}

// AcceptProposal creates an active fact from a pending proposal and marks the
// proposal accepted. A non-pending or unknown proposal returns an error and
// leaves all rows untouched. A proposal with a non-empty Key supersedes the
// active fact with the same (scope, key) only when its revision matches
// ExpectedRevision; otherwise it returns *ErrRevisionConflict and the proposal
// stays pending.
func (s *Store) AcceptProposal(ctx context.Context, id string) (Fact, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Fact{}, fmt.Errorf("begin accept proposal: %w", err)
	}
	var p Proposal
	err = tx.QueryRowContext(ctx,
		`SELECT id, claim, scope, source_episode_id, status, created_at, expires_at, key, evidence_quote, expected_revision
		 FROM proposals WHERE id = ?`, id).
		Scan(&p.ID, &p.Claim, &p.Scope, &p.SourceEpisodeID, &p.Status, &p.CreatedAt, &p.ExpiresAt,
			&p.Key, &p.EvidenceQuote, &p.ExpectedRevision)
	if err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return Fact{}, fmt.Errorf("proposal %q not found", id)
		}
		return Fact{}, fmt.Errorf("read proposal: %w", err)
	}
	if p.Status != ProposalPending {
		tx.Rollback()
		return Fact{}, fmt.Errorf("proposal %q is %s, not pending", id, p.Status)
	}
	fid, err := randomID("f_")
	if err != nil {
		tx.Rollback()
		return Fact{}, err
	}
	f := Fact{
		ID:              fid,
		Claim:           p.Claim,
		Scope:           p.Scope,
		SourceEpisodeID: p.SourceEpisodeID,
		ValidFrom:       time.Now().UTC().Format("2006-01-02"),
		Status:          FactActive,
		Key:             p.Key,
		Rev:             1,
		EvidenceQuote:   p.EvidenceQuote,
	}
	if p.Key != "" {
		existing, err := scanFact(tx.QueryRowContext(ctx,
			`SELECT `+factColumns+` FROM facts
			 WHERE status = ? AND scope = ? AND key = ?
			 ORDER BY valid_from DESC, rowid DESC LIMIT 1`,
			FactActive, p.Scope, p.Key))
		switch {
		case errors.Is(err, sql.ErrNoRows):
			// No active fact for this key yet: insert revision 1 below.
		case err != nil:
			tx.Rollback()
			return Fact{}, fmt.Errorf("find fact by key: %w", err)
		default:
			if existing.Rev != p.ExpectedRevision {
				tx.Rollback()
				return Fact{}, &ErrRevisionConflict{
					FactID:       existing.ID,
					Key:          p.Key,
					CurrentRev:   existing.Rev,
					CurrentClaim: existing.Claim,
				}
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE facts SET status = ?, superseded_by = ? WHERE id = ? AND status = ?`,
				FactSuperseded, fid, existing.ID, FactActive); err != nil {
				tx.Rollback()
				return Fact{}, fmt.Errorf("supersede fact: %w", err)
			}
			old := existing
			old.Status = FactSuperseded
			old.SupersededBy = fid
			if err := recordRevision(ctx, tx, old, "user"); err != nil {
				tx.Rollback()
				return Fact{}, err
			}
			f.Rev = existing.Rev + 1
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO facts(id, claim, scope, source_episode_id, valid_from, superseded_by, status, key, rev, evidence_quote)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.ID, f.Claim, f.Scope, f.SourceEpisodeID, f.ValidFrom, f.SupersededBy, f.Status,
		f.Key, f.Rev, f.EvidenceQuote); err != nil {
		tx.Rollback()
		return Fact{}, fmt.Errorf("insert fact from proposal: %w", err)
	}
	if err := recordRevision(ctx, tx, f, "user"); err != nil {
		tx.Rollback()
		return Fact{}, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE proposals SET status = ? WHERE id = ? AND status = ?`,
		ProposalAccepted, id, ProposalPending)
	if err != nil {
		tx.Rollback()
		return Fact{}, fmt.Errorf("accept proposal: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		tx.Rollback()
		if err != nil {
			return Fact{}, fmt.Errorf("accept proposal: %w", err)
		}
		return Fact{}, fmt.Errorf("proposal %q is no longer pending", id)
	}
	if err := tx.Commit(); err != nil {
		return Fact{}, fmt.Errorf("commit accept proposal: %w", err)
	}
	return f, nil
}

// RejectProposal marks a pending proposal rejected. A non-pending or unknown
// proposal returns an error and leaves all rows untouched.
func (s *Store) RejectProposal(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin reject proposal: %w", err)
	}
	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM proposals WHERE id = ?`, id).Scan(&status)
	if err != nil {
		tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("proposal %q not found", id)
		}
		return fmt.Errorf("read proposal: %w", err)
	}
	if status != ProposalPending {
		tx.Rollback()
		return fmt.Errorf("proposal %q is %s, not pending", id, status)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE proposals SET status = ? WHERE id = ? AND status = ?`,
		ProposalRejected, id, ProposalPending)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("reject proposal: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		tx.Rollback()
		if err != nil {
			return fmt.Errorf("reject proposal: %w", err)
		}
		return fmt.Errorf("proposal %q is no longer pending", id)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit reject proposal: %w", err)
	}
	return nil
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/redact"
)

// Boundary is an owner-authored negative-context rule: something the user's
// agents must never say. An empty Scope applies to every scope.
type Boundary struct {
	ID        string `json:"id"`
	Rule      string `json:"rule"`
	Scope     string `json:"scope,omitempty"`
	CreatedAt string `json:"created_at"`
	RevokedAt string `json:"revoked_at,omitempty"`
}

// validBoundaryScope reports whether scope is empty (global) or one of the
// five read scopes.
func validBoundaryScope(scope string) bool {
	switch scope {
	case "", "identity", "work", "voice", "preferences", "projects":
		return true
	default:
		return false
	}
}

// AddBoundary stores a negative-context rule. Boundaries are never indexed in
// FTS and never enter the facts or episodes tables.
func (s *Store) AddBoundary(ctx context.Context, b Boundary) (Boundary, error) {
	b.Rule = redact.Text(strings.TrimSpace(b.Rule))
	b.Scope = strings.TrimSpace(b.Scope)
	if b.Rule == "" {
		return Boundary{}, errors.New("boundary rule is required")
	}
	if !validBoundaryScope(b.Scope) {
		return Boundary{}, fmt.Errorf("unknown boundary scope %q", b.Scope)
	}
	if b.ID == "" {
		id, err := randomID("b_")
		if err != nil {
			return Boundary{}, err
		}
		b.ID = id
	}
	if b.CreatedAt == "" {
		b.CreatedAt = formatTS(time.Now())
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO boundaries(id, rule, scope, created_at, revoked_at) VALUES (?, ?, ?, ?, ?)`,
		b.ID, b.Rule, b.Scope, b.CreatedAt, b.RevokedAt); err != nil {
		return Boundary{}, fmt.Errorf("insert boundary: %w", err)
	}
	return b, nil
}

// GetBoundary returns one boundary by id.
func (s *Store) GetBoundary(ctx context.Context, id string) (Boundary, error) {
	var b Boundary
	err := s.db.QueryRowContext(ctx,
		`SELECT id, rule, scope, created_at, revoked_at FROM boundaries WHERE id = ?`, id).
		Scan(&b.ID, &b.Rule, &b.Scope, &b.CreatedAt, &b.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Boundary{}, ErrNotFound
	}
	if err != nil {
		return Boundary{}, fmt.Errorf("get boundary: %w", err)
	}
	return b, nil
}

// ListBoundaries returns every boundary (active first, then revoked) when
// includeRevoked is true; otherwise only active ones.
func (s *Store) ListBoundaries(ctx context.Context, includeRevoked bool) ([]Boundary, error) {
	query := `SELECT id, rule, scope, created_at, revoked_at FROM boundaries`
	if !includeRevoked {
		query += ` WHERE revoked_at = ''`
	}
	query += ` ORDER BY (revoked_at != '') ASC, created_at ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list boundaries: %w", err)
	}
	defer rows.Close()
	out := []Boundary{}
	for rows.Next() {
		var b Boundary
		if err := rows.Scan(&b.ID, &b.Rule, &b.Scope, &b.CreatedAt, &b.RevokedAt); err != nil {
			return nil, fmt.Errorf("scan boundary: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("boundary rows: %w", err)
	}
	return out, nil
}

// ActiveBoundariesFor returns the active rules that apply to scope: the
// global rules (empty scope) plus the rules scoped to scope itself.
func (s *Store) ActiveBoundariesFor(ctx context.Context, scope string) ([]Boundary, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, rule, scope, created_at, revoked_at FROM boundaries
		 WHERE revoked_at = '' AND (scope = '' OR scope = ?)
		 ORDER BY created_at ASC, id ASC`, scope)
	if err != nil {
		return nil, fmt.Errorf("active boundaries: %w", err)
	}
	defer rows.Close()
	out := []Boundary{}
	for rows.Next() {
		var b Boundary
		if err := rows.Scan(&b.ID, &b.Rule, &b.Scope, &b.CreatedAt, &b.RevokedAt); err != nil {
			return nil, fmt.Errorf("scan boundary: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("boundary rows: %w", err)
	}
	return out, nil
}

// RevokeBoundary marks a boundary revoked. It reports whether an active
// boundary was revoked.
func (s *Store) RevokeBoundary(ctx context.Context, id string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE boundaries SET revoked_at = ? WHERE id = ? AND revoked_at = ''`,
		formatTS(time.Now()), id)
	if err != nil {
		return false, fmt.Errorf("revoke boundary: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

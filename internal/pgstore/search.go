package pgstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// buildTSQuery turns a user query into a 'simple' tsquery string: OR of the
// alphanumeric terms. Returns "" when there is nothing to search for.
func buildTSQuery(query string) string {
	var terms []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			terms = append(terms, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(query) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	if len(terms) == 0 {
		return ""
	}
	for i, t := range terms {
		terms[i] = "'" + strings.ReplaceAll(t, "'", "''") + "'"
	}
	return strings.Join(terms, " | ")
}

// Search runs a full-text search (Postgres tsvector, 'simple' configuration).
func (s *Store) Search(ctx context.Context, query string, limit int, since, until time.Time, scopes []string) ([]store.Hit, bool, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	return s.searchN(ctx, query, limit, since, until, scopes)
}

func (s *Store) searchN(ctx context.Context, query string, limit int, since, until time.Time, scopes []string) ([]store.Hit, bool, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, false, err
	}
	match := buildTSQuery(query)
	if match == "" {
		return []store.Hit{}, false, nil
	}
	var sb strings.Builder
	sb.WriteString(`SELECT id, text, source, role, ts, scope, ts_rank_cd(tsv, q) AS rank
		FROM episodes, to_tsquery('simple', $1) AS q
		WHERE tsv @@ q`)
	args := []any{match}
	n := 2
	if !since.IsZero() {
		sb.WriteString(fmt.Sprintf(` AND ts >= $%d`, n))
		args = append(args, formatTS(since))
		n++
	}
	if !until.IsZero() {
		sb.WriteString(fmt.Sprintf(` AND ts <= $%d`, n))
		args = append(args, formatTS(until))
		n++
	}
	if len(scopes) > 0 {
		sb.WriteString(fmt.Sprintf(` AND scope = ANY($%d)`, n))
		args = append(args, scopes)
		n++
	}
	sb.WriteString(` ORDER BY rank DESC, id ASC`)
	sb.WriteString(fmt.Sprintf(` LIMIT %d`, limit+1))
	rows, err := s.pool.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, false, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	hits := []store.Hit{}
	truncated := false
	for rows.Next() {
		if len(hits) == limit {
			truncated = true
			break
		}
		var h store.Hit
		var rank float64
		if err := rows.Scan(&h.EpisodeID, &h.Text, &h.Source, &h.Role, &h.TS, &h.Scope, &rank); err != nil {
			return nil, false, fmt.Errorf("scan hit: %w", err)
		}
		h.Score = 1.0 / (1.0 + absFloat(rank)) // keep scores in (0, 1] like the SQLite leg
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("search rows: %w", err)
	}
	return hits, truncated, nil
}

func decodeVec(b []byte) ([]float32, error) {
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("vector blob length %d is not a multiple of 4", len(b))
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v, nil
}

// PutEmbeddings upserts vectors for episodes under model.
func (s *Store) PutEmbeddings(ctx context.Context, model string, ids []string, vecs [][]float32) error {
	acct, err := s.dataCtx()
	if err != nil {
		return err
	}
	if model == "" {
		return errors.New("embedding model is required")
	}
	if len(ids) != len(vecs) {
		return fmt.Errorf("got %d ids and %d vectors", len(ids), len(vecs))
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for i, id := range ids {
		if id == "" || len(vecs[i]) == 0 {
			return errors.New("episode id and vector are required")
		}
		buf := make([]byte, 4*len(vecs[i]))
		for j, f := range vecs[i] {
			binary.LittleEndian.PutUint32(buf[4*j:], math.Float32bits(f))
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO embeddings(account_id, episode_id, model, dim, vec) VALUES ($1,$2,$3,$4,$5)
			 ON CONFLICT (account_id, episode_id, model) DO UPDATE SET dim = EXCLUDED.dim, vec = EXCLUDED.vec`,
			acct, id, model, len(vecs[i]), buf); err != nil {
			return fmt.Errorf("put embeddings: %w", err)
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) hasModel(ctx context.Context, model string) (bool, error) {
	var one int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM embeddings WHERE model = $1 LIMIT 1`, model).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// SearchVector scans the model's vectors in Go and ranks by cosine similarity.
func (s *Store) SearchVector(ctx context.Context, model string, qvec []float32, limit int, since, until time.Time, scopes []string) ([]store.Hit, error) {
	if _, err := s.dataCtx(); err != nil {
		return nil, err
	}
	if len(qvec) == 0 {
		return []store.Hit{}, nil
	}
	if limit <= 0 {
		limit = 5
	}
	var sb strings.Builder
	sb.WriteString(`SELECT e.id, e.text, e.source, e.role, e.ts, e.scope, em.dim, em.vec
		FROM embeddings em JOIN episodes e ON e.id = em.episode_id
		WHERE em.model = $1`)
	args := []any{model}
	n := 2
	if !since.IsZero() {
		sb.WriteString(fmt.Sprintf(` AND e.ts >= $%d`, n))
		args = append(args, formatTS(since))
		n++
	}
	if !until.IsZero() {
		sb.WriteString(fmt.Sprintf(` AND e.ts <= $%d`, n))
		args = append(args, formatTS(until))
		n++
	}
	if len(scopes) > 0 {
		sb.WriteString(fmt.Sprintf(` AND e.scope = ANY($%d)`, n))
		args = append(args, scopes)
		n++
	}
	rows, err := s.pool.Query(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("search vector: %w", err)
	}
	defer rows.Close()
	type scored struct {
		hit store.Hit
		sim float64
	}
	hits := []scored{}
	for rows.Next() {
		var h store.Hit
		var dim int
		var blob []byte
		if err := rows.Scan(&h.EpisodeID, &h.Text, &h.Source, &h.Role, &h.TS, &h.Scope, &dim, &blob); err != nil {
			return nil, fmt.Errorf("scan vector hit: %w", err)
		}
		if dim != len(qvec) {
			continue
		}
		vec, err := decodeVec(blob)
		if err != nil || len(vec) != dim {
			continue
		}
		sim := cosine(qvec, vec)
		score := (sim + 1) / 2
		if score <= 0 {
			score = 1e-9
		}
		h.Score = score
		hits = append(hits, scored{hit: h, sim: sim})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search vector rows: %w", err)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].sim != hits[j].sim {
			return hits[i].sim > hits[j].sim
		}
		return hits[i].hit.EpisodeID < hits[j].hit.EpisodeID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]store.Hit, len(hits))
	for i := range hits {
		out[i] = hits[i].hit
	}
	return out, nil
}

// SearchHybrid fuses the FTS leg and the vector leg with Reciprocal Rank Fusion (k=60).
func (s *Store) SearchHybrid(ctx context.Context, query string, qvec []float32, model string, limit int, since, until time.Time, scopes []string) ([]store.Hit, error) {
	if limit <= 0 {
		limit = 5
	}
	if len(qvec) == 0 {
		hits, _, err := s.searchN(ctx, query, limit, since, until, scopes)
		return hits, err
	}
	has, err := s.hasModel(ctx, model)
	if err != nil {
		return nil, err
	}
	if !has {
		hits, _, err := s.searchN(ctx, query, limit, since, until, scopes)
		return hits, err
	}
	ftsHits, _, err := s.searchN(ctx, query, 100, since, until, scopes)
	if err != nil {
		return nil, err
	}
	vecHits, err := s.SearchVector(ctx, model, qvec, 100, since, until, scopes)
	if err != nil {
		return nil, err
	}
	const k = 60.0
	type fused struct {
		hit   store.Hit
		score float64
	}
	acc := map[string]*fused{}
	add := func(h store.Hit, rank int) {
		f, ok := acc[h.EpisodeID]
		if !ok {
			f = &fused{hit: h}
			acc[h.EpisodeID] = f
		}
		f.score += 1.0 / (k + float64(rank))
	}
	for i, h := range ftsHits {
		add(h, i+1)
	}
	for i, h := range vecHits {
		add(h, i+1)
	}
	out := make([]store.Hit, 0, len(acc))
	for _, f := range acc {
		f.hit.Score = f.score
		out = append(out, f.hit)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].EpisodeID < out[j].EpisodeID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

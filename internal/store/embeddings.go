package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"
)

// EncodeVec packs a vector as little-endian float32s.
func encodeVec(v []float32) []byte {
	buf := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(buf[4*i:], math.Float32bits(f))
	}
	return buf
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

// PutEmbeddings stores vectors for the given episode ids under model,
// replacing any existing vectors for the same (episode, model) pair.
func (s *Store) PutEmbeddings(ctx context.Context, model string, ids []string, vecs [][]float32) error {
	if model == "" {
		return errors.New("embedding model is required")
	}
	if len(ids) != len(vecs) {
		return fmt.Errorf("got %d ids and %d vectors", len(ids), len(vecs))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin embeddings: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO embeddings(episode_id, model, dim, vec) VALUES (?, ?, ?, ?)
		 ON CONFLICT(episode_id, model) DO UPDATE SET dim = excluded.dim, vec = excluded.vec`)
	if err != nil {
		tx.Rollback()
		return fmt.Errorf("prepare embeddings: %w", err)
	}
	defer stmt.Close()
	for i, id := range ids {
		if id == "" {
			tx.Rollback()
			return errors.New("episode id is required")
		}
		if len(vecs[i]) == 0 {
			tx.Rollback()
			return fmt.Errorf("episode %s: empty vector", id)
		}
		if _, err := stmt.ExecContext(ctx, id, model, len(vecs[i]), encodeVec(vecs[i])); err != nil {
			tx.Rollback()
			return fmt.Errorf("put embedding %s: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit embeddings: %w", err)
	}
	return nil
}

// MissingEmbeddings returns up to limit episodes that have no vector for
// model, oldest first. A limit <= 0 returns every missing episode.
func (s *Store) MissingEmbeddings(ctx context.Context, model string, limit int) ([]Episode, error) {
	query := `SELECT e.id, e.source, e.role, e.ts, e.text, e.conversation_id, e.project, e.scope
		FROM episodes e
		WHERE NOT EXISTS (
			SELECT 1 FROM embeddings em WHERE em.episode_id = e.id AND em.model = ?
		)
		ORDER BY e.ts, e.id`
	args := []any{model}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("missing embeddings: %w", err)
	}
	defer rows.Close()
	out := []Episode{}
	for rows.Next() {
		var e Episode
		var ts string
		if err := rows.Scan(&e.ID, &e.Source, &e.Role, &ts, &e.Text, &e.ConversationID, &e.Project, &e.Scope); err != nil {
			return nil, fmt.Errorf("scan missing embedding: %w", err)
		}
		t, err := parseTS(ts)
		if err != nil {
			return nil, fmt.Errorf("episode ts: %w", err)
		}
		e.TS = t
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("missing embeddings rows: %w", err)
	}
	return out, nil
}

func (s *Store) hasModel(ctx context.Context, model string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM embeddings WHERE model = ? LIMIT 1`, model).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check embeddings: %w", err)
	}
	return true, nil
}

func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// SearchVector scans the model's vectors in Go, skips rows whose dimension
// differs from qvec, and returns up to limit hits ordered by cosine similarity.
// scopes filters episodes by scope; nil or empty means no filter.
func (s *Store) SearchVector(ctx context.Context, model string, qvec []float32, limit int, since, until time.Time, scopes []string) ([]Hit, error) {
	if len(qvec) == 0 {
		return []Hit{}, nil
	}
	if limit <= 0 {
		limit = 5
	}
	query := `SELECT e.id, e.text, e.source, e.role, e.ts, e.scope, em.dim, em.vec
		FROM embeddings em JOIN episodes e ON e.id = em.episode_id
		WHERE em.model = ?`
	args := []any{model}
	if !since.IsZero() {
		query += ` AND e.ts >= ?`
		args = append(args, formatTS(since))
	}
	if !until.IsZero() {
		query += ` AND e.ts <= ?`
		args = append(args, formatTS(until))
	}
	if clause, sargs := scopeClause("e.scope", scopes); clause != "" {
		query += clause
		args = append(args, sargs...)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("search vector: %w", err)
	}
	defer rows.Close()
	type scored struct {
		hit Hit
		sim float64
	}
	hits := []scored{}
	for rows.Next() {
		var h Hit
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
	out := make([]Hit, len(hits))
	for i := range hits {
		out[i] = hits[i].hit
	}
	return out, nil
}

// SearchHybrid fuses the FTS (BM25) leg and the vector leg with Reciprocal
// Rank Fusion (k=60). When qvec is nil or the model has no vectors, the BM25
// result is returned unchanged. scopes filters both legs; nil or empty means
// no filter.
func (s *Store) SearchHybrid(ctx context.Context, query string, qvec []float32, model string, limit int, since, until time.Time, scopes []string) ([]Hit, error) {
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
		hit   Hit
		score float64
	}
	acc := map[string]*fused{}
	add := func(h Hit, rank int) {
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
	out := make([]Hit, 0, len(acc))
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

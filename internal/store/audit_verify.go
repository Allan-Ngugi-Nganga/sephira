package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// VerifyAudit walks the audit hash chain in seq order and recomputes every
// row's hash with the same canonical encoding used by AppendAudit. ok is false
// when a row's prev_hash does not match the previous row's hash or its own hash
// does not recompute; badSeq is that row's seq. An empty log is ok with 0 rows.
func (s *Store) VerifyAudit(ctx context.Context) (rows int, badSeq int64, ok bool, err error) {
	q, err := s.db.QueryContext(ctx,
		`SELECT seq, ts, actor, action, scope, query_hash, result_ids, result_count, prev_hash, hash
		 FROM audit ORDER BY seq ASC`)
	if err != nil {
		return 0, 0, false, fmt.Errorf("verify audit: %w", err)
	}
	defer q.Close()
	prev := ""
	for q.Next() {
		var e AuditEntry
		var idsJSON string
		if err := q.Scan(&e.Seq, &e.TS, &e.Actor, &e.Action, &e.Scope, &e.QueryHash,
			&idsJSON, &e.ResultCount, &e.PrevHash, &e.Hash); err != nil {
			return rows, 0, false, fmt.Errorf("scan audit: %w", err)
		}
		if idsJSON != "" {
			if err := json.Unmarshal([]byte(idsJSON), &e.ResultIDs); err != nil {
				return rows, e.Seq, false, nil
			}
		}
		if e.ResultIDs == nil {
			e.ResultIDs = []string{}
		}
		rows++
		if e.PrevHash != prev {
			return rows, e.Seq, false, nil
		}
		want, herr := auditHash(prev, auditRowOf(e))
		if herr != nil {
			return rows, e.Seq, false, nil
		}
		if e.Hash != want {
			return rows, e.Seq, false, nil
		}
		prev = e.Hash
	}
	if err := q.Err(); err != nil {
		return rows, 0, false, fmt.Errorf("audit rows: %w", err)
	}
	return rows, 0, true, nil
}

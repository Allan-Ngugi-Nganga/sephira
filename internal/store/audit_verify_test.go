package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestVerifyAudit(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	// Empty log is ok.
	if n, bad, ok, err := st.VerifyAudit(ctx); err != nil || !ok || n != 0 || bad != 0 {
		t.Fatalf("empty verify = %d %d %v %v", n, bad, ok, err)
	}
	for i, action := range []string{"search", "read", "forget"} {
		if err := st.AppendAudit(ctx, AuditEntry{
			TS: "2026-12-21T10:00:0" + string(rune('0'+i)) + "Z", Actor: "cli", Action: action,
			Scope: "work", ResultIDs: []string{"e_1"}, ResultCount: 1,
		}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if n, bad, ok, err := st.VerifyAudit(ctx); err != nil || !ok || n != 3 || bad != 0 {
		t.Fatalf("verify = %d %d %v %v", n, bad, ok, err)
	}

	// Tamper with the middle row: the chain must break exactly there.
	if _, err := st.db.ExecContext(ctx, `UPDATE audit SET actor = 'mallory' WHERE seq = 2`); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	n, bad, ok, err := st.VerifyAudit(ctx)
	if err != nil {
		t.Fatalf("verify tampered: %v", err)
	}
	if ok || bad != 2 || n != 2 {
		t.Fatalf("tampered verify = rows %d badSeq %d ok %v", n, bad, ok)
	}

	// Changing a hash field alone is also detected at that row.
	if _, err := st.db.ExecContext(ctx, `UPDATE audit SET actor = 'cli', hash = 'deadbeef' WHERE seq = 3`); err != nil {
		t.Fatalf("tamper hash: %v", err)
	}
	if n, bad, ok, _ := st.VerifyAudit(ctx); ok {
		t.Fatalf("tampered hash accepted (rows %d badSeq %d)", n, bad)
	}
}

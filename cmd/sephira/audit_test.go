package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func TestAuditCLIVerify(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "audit.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for i, action := range []string{"search", "read"} {
		if err := st.AppendAudit(ctx, store.AuditEntry{
			TS: "2026-12-21T10:00:0" + string(rune('0'+i)) + "Z", Actor: "cli", Action: action,
			ResultIDs: []string{}, ResultCount: 0,
		}); err != nil {
			t.Fatalf("append: %v", err)
		}
	}
	_ = st.Close()

	var out bytes.Buffer
	if err := runAudit(ctx, []string{"-db", path, "-verify"}, &out); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if strings.TrimSpace(out.String()) != "audit chain ok, 2 rows" {
		t.Fatalf("verify output = %q", out.String())
	}
}

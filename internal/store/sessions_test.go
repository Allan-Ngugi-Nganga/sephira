package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionsLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	hash := SessionTokenHash("cookie-token-1")
	if err := st.CreateSession(ctx, hash, "usr_1", now, 30*24*time.Hour); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got, err := st.SessionAccount(ctx, hash, now.Add(time.Hour)); err != nil || got != "usr_1" {
		t.Fatalf("live session: %q %v", got, err)
	}
	if _, err := st.SessionAccount(ctx, SessionTokenHash("other"), now); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("unknown token err = %v", err)
	}
	if _, err := st.SessionAccount(ctx, hash, now.Add(31*24*time.Hour)); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("expired session err = %v", err)
	}
	if err := st.RevokeSession(ctx, hash, now); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := st.SessionAccount(ctx, hash, now.Add(time.Minute)); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("revoked session err = %v", err)
	}
	if err := st.CreateSession(ctx, "", "usr_1", now, time.Hour); err == nil {
		t.Fatalf("empty hash accepted")
	}
}

func TestSessionTokenHash(t *testing.T) {
	if SessionTokenHash("abc") == SessionTokenHash("abd") || len(SessionTokenHash("abc")) != 64 {
		t.Fatalf("SessionTokenHash unexpected")
	}
	if SessionTokenHash("abc") != SessionTokenHash("abc") {
		t.Fatalf("SessionTokenHash not deterministic")
	}
}

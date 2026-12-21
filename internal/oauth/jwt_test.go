package oauth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignerFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key", "signing.key")
	s1, err := LoadOrCreateSigner(path)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o, want 600", fi.Mode().Perm())
	}
	s2, err := LoadOrCreateSigner(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	now := time.Now()
	tok, err := s1.Sign(Claims{Iss: "i", Aud: "a", JTI: "j", Iat: now.Unix(), Exp: now.Add(time.Minute).Unix()})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if _, err := s2.Verify(tok, now); err != nil {
		t.Fatalf("reloaded key should verify: %v", err)
	}
}

func TestJWTVerifyRejectsTamperingAndExpiry(t *testing.T) {
	s, _ := NewSigner()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	tok, _ := s.Sign(Claims{Iss: "i", Aud: "a", JTI: "j", Iat: now.Unix(), Exp: now.Add(time.Minute).Unix()})
	if _, err := s.Verify(tok, now); err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	parts := strings.Split(tok, ".")
	if _, err := s.Verify(parts[0]+"."+parts[1]+"x."+parts[2], now); err == nil {
		t.Fatalf("tampered payload accepted")
	}
	if _, err := s.Verify(tok, now.Add(2*time.Minute)); err == nil {
		t.Fatalf("expired token accepted")
	}
	if _, err := s.Verify("a.b", now); err == nil {
		t.Fatalf("malformed token accepted")
	}
}

func TestInternalScopes(t *testing.T) {
	got := InternalScopes([]string{"read:work", "propose", "read:work", "bogus", "read:projects"})
	if strings.Join(got, ",") != "work,propose,projects" {
		t.Fatalf("InternalScopes = %v", got)
	}
	if p := ParseWireScopes("read:voice read:nope propose"); strings.Join(p, ",") != "read:voice,propose" {
		t.Fatalf("ParseWireScopes = %v", p)
	}
}

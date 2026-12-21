package auth

import (
	"strings"
	"testing"
)

func TestHashVerify(t *testing.T) {
	h1, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(h1, "$argon2id$v=19$") {
		t.Fatalf("hash format = %q", h1)
	}
	if !Verify(h1, "correct horse battery staple") {
		t.Fatalf("correct password rejected")
	}
	if Verify(h1, "correct horse battery stapl") {
		t.Fatalf("wrong password accepted")
	}
	h2, err := Hash("correct horse battery staple")
	if err != nil {
		t.Fatalf("hash 2: %v", err)
	}
	if h1 == h2 {
		t.Fatalf("two hashes of the same password are identical (salt missing)")
	}
	if !Verify(h2, "correct horse battery staple") {
		t.Fatalf("second hash rejected")
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	for _, h := range []string{
		"",
		"plaintext",
		"$argon2id$v=19$m=19456,t=2,p=1$onlyfive",
		"$argon2i$v=19$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5",
		"$argon2id$v=18$m=19456,t=2,p=1$c2FsdHNhbHRzYWx0$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5",
		"$argon2id$v=19$m=999999999,t=2,p=1$c2FsdHNhbHRzYWx0$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5",
		"$argon2id$v=19$m=19456,t=2,p=1$not-base64!$a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5",
	} {
		if Verify(h, "whatever") {
			t.Fatalf("malformed hash accepted: %q", h)
		}
	}
}

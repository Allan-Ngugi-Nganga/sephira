package redact

import "testing"

func TestTextKinds(t *testing.T) {
	const pem = "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA1234567890\nabcdefghijklmnop\n-----END RSA PRIVATE KEY-----"
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"pem multiline", "before\n" + pem + "\nafter", "before\n[REDACTED:private-key]\nafter"},
		{"aws key", "key is AKIAIOSFODNN7EXAMPLE ok", "key is [REDACTED:aws-key] ok"},
		{"aws temporary", "ASIAIOSFODNN7EXAMPLE", "[REDACTED:aws-key]"},
		{"github ghp", "ghp_0123456789abcdefghijklmnopqrstuvwxyz", "[REDACTED:github-token]"},
		{"github pat", "github_pat_11ABCDEFG0123456789_abcdefghijklmnop", "[REDACTED:github-token]"},
		{"openai", "sk-proj-abcdefghijklmnopqrstuvwx1234", "[REDACTED:api-key]"},
		{"anthropic", "sk-ant-api03-abcdefghijklmnopqrstuvwx", "[REDACTED:api-key]"},
		{"slash slack", "xoxb-1234567890-abcdefghij", "[REDACTED:slack-token]"},
		{"google", "AIzaSyA1234567890abcdefghijklmnopqrstuv", "[REDACTED:google-key]"},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "[REDACTED:jwt]"},
		{"bearer", "Authorization: Bearer abcdef1234567890", "Authorization: Bearer [REDACTED:bearer]"},
		{"url creds", "postgres://alice:s3cr3t@db.example.com:5432/app", "postgres://[REDACTED:url-credentials]@db.example.com:5432/app"},
		{"password equals", `password = "hunter2pass"`, "password = [REDACTED:secret]"},
		{"password bare", "password=hunter2pass", "password=[REDACTED:secret]"},
		{"api_key colon", "api_key: abcdef1234567890", "api_key: [REDACTED:secret]"},
		{"client_secret single quote", "client_secret = 'abcdef123456'", "client_secret = [REDACTED:secret]"},
		{"refresh token", "refresh_token=abc.def.ghi123456", "refresh_token=[REDACTED:secret]"},
		{"unicode around secret", "clé=AKIAIOSFODNN7EXAMPLE. 日本語", "clé=[REDACTED:aws-key]. 日本語"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Text(tc.in)
			if got != tc.want {
				t.Fatalf("Text(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if again := Text(got); again != got {
				t.Fatalf("not idempotent: Text(%q) = %q", got, again)
			}
		})
	}
}

func TestTextNoFalsePositives(t *testing.T) {
	cases := []string{
		"Keep the retention dashboard read-only for managers.",
		"token = oauthToken",
		"max_tokens = 4096",
		"tokenCount: 12",
		"a short password=x",
		"myPassword is not a key",
		"the bearer of good news",
		"Use sk-short here",
		"函数调用 token = oauthToken 完成",
		"",
	}
	for _, in := range cases {
		if got := Text(in); got != in {
			t.Errorf("Text(%q) = %q, must be unchanged", in, got)
		}
	}
}

func TestTextIdempotent(t *testing.T) {
	in := "Authorization: Bearer abcdef1234567890\npassword = \"hunter2pass\"\nAKIAIOSFODNN7EXAMPLE\npostgres://alice:s3cr3t@db/app"
	once := Text(in)
	if twice := Text(once); twice != once {
		t.Fatalf("Text not idempotent:\n once=%q\ntwice=%q", once, twice)
	}
}

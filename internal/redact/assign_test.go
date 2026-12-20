package redact

import "testing"

func TestTextBareAssignmentsByKeyName(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		want     string
		contains string
		absent   string
	}{
		{
			name:     "password bare letters",
			in:       "PASSWORD=correcthorsepass",
			contains: "[REDACTED:secret]",
			absent:   "correcthorsepass",
		},
		{
			name:     "api_key bare letters",
			in:       "api_key=abcdefgh",
			contains: "[REDACTED:secret]",
			absent:   "abcdefgh",
		},
		{
			name:     "client_secret colon form",
			in:       "client_secret: topsecretvalue",
			contains: "[REDACTED:secret]",
			absent:   "topsecretvalue",
		},
		{
			name: "generic token prose identifier kept",
			in:   "token = oauthToken",
			want: "token = oauthToken",
		},
		{
			name: "short value kept",
			in:   "password=abc",
			want: "password=abc",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Text(tc.in)
			if tc.want != "" && got != tc.want {
				t.Fatalf("Text(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if tc.contains != "" && !contains(got, tc.contains) {
				t.Fatalf("Text(%q) = %q, want substring %q", tc.in, got, tc.contains)
			}
			if tc.absent != "" && contains(got, tc.absent) {
				t.Fatalf("Text(%q) = %q, still contains %q", tc.in, got, tc.absent)
			}
			if Text(got) != got {
				t.Fatalf("not idempotent: Text(Text(%q)) = %q", tc.in, Text(got))
			}
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// Package redact removes secret material from text before it is stored.
//
// Text is pure and safe for concurrent use: every pattern is compiled once at
// package initialisation and Go's regexp values are safe for concurrent use.
// Non-matching text is returned byte-identical. Text is idempotent.
package redact

import (
	"regexp"
	"strings"
)

// Patterns are applied in order. Specific token shapes run after key/value
// assignments so an explicit assignment gets the generic [REDACTED:secret]
// marker, and URL credentials run before nothing they could overlap.
var (
	// PEM private key blocks, including RSA/EC/OPENSSH/PGP variants.
	pemRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY[A-Z ]*-----.*?-----END [A-Z0-9 ]*PRIVATE KEY[A-Z ]*-----`)
	// URL credentials: scheme://user:pass@host -> scheme://[REDACTED:url-credentials]@host
	urlCredsRe = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)([^/\s:@]+):([^/\s@]+)@`)
	// Key/value assignments for common secret names, quoted or bare.
	assignRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|client_secret|api_key|apikey|access_token|refresh_token|auth_token|token)\b(\s*[:=]\s*)(?:"([^"\n]{8,})"|'([^'\n]{8,})'|([A-Za-z0-9._~+/=-]{8,}))`)
	// Authorization bearer tokens; keep the word "Bearer".
	bearerRe = regexp.MustCompile(`(?i)(\bBearer\s+)[A-Za-z0-9._~+/-]{8,}=*`)
	jwtRe    = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}\.[A-Za-z0-9_-]{6,}\b`)
	awsRe    = regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	githubRe = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{20,})\b`)
	// OpenAI (including sk-proj-) and Anthropic (sk-ant-) style keys.
	openaiRe = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}\b`)
	slackRe  = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)
	googleRe = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)
)

// Text returns s with secret spans replaced by bracketed markers naming the
// kind of secret. Ordinary prose and code are left untouched.
func Text(s string) string {
	s = pemRe.ReplaceAllString(s, "[REDACTED:private-key]")
	s = urlCredsRe.ReplaceAllString(s, "${1}[REDACTED:url-credentials]@")
	s = replaceAssignments(s)
	s = bearerRe.ReplaceAllString(s, "${1}[REDACTED:bearer]")
	s = jwtRe.ReplaceAllString(s, "[REDACTED:jwt]")
	s = awsRe.ReplaceAllString(s, "[REDACTED:aws-key]")
	s = githubRe.ReplaceAllString(s, "[REDACTED:github-token]")
	s = openaiRe.ReplaceAllString(s, "[REDACTED:api-key]")
	s = slackRe.ReplaceAllString(s, "[REDACTED:slack-token]")
	s = googleRe.ReplaceAllString(s, "[REDACTED:google-key]")
	return s
}

// replaceAssignments rewrites the value of secret key/value pairs while
// leaving the key name and separator intact. Quoted values of 8+ chars are
// always replaced; bare values are replaced only when they look like a
// credential (contain a digit or punctuation) rather than an identifier or
// prose word such as oauthToken.
func replaceAssignments(s string) string {
	matches := assignRe.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s
	}
	var b []byte
	last := 0
	for _, m := range matches {
		fullStart, fullEnd := m[0], m[1]
		bareStart, bareEnd := m[10], m[11]
		quoted := m[6] >= 0 || m[8] >= 0
		secretish := quoted
		if !quoted && bareStart >= 0 {
			// Unambiguous secret names: any bare value of 8+ chars is a
			// credential even when it is letters only.
			switch strings.ToLower(s[m[2]:m[3]]) {
			case "password", "passwd", "pwd", "secret", "client_secret",
				"api_key", "apikey", "access_token", "refresh_token", "auth_token":
				secretish = true
			}
		}
		if !secretish && bareStart >= 0 {
			for _, r := range s[bareStart:bareEnd] {
				if (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '~' || r == '+' || r == '/' || r == '-' || r == '=' {
					secretish = true
					break
				}
			}
		}
		if !secretish {
			continue
		}
		b = append(b, s[last:fullStart]...)
		// Keep the key name and separator, replace the whole value.
		b = append(b, s[m[2]:m[5]]...)
		b = append(b, "[REDACTED:secret]"...)
		last = fullEnd
	}
	b = append(b, s[last:]...)
	return string(b)
}

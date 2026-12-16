package store

import "strings"

// BuildFTSQuery turns plain user text into an FTS5 MATCH expression: split on
// whitespace, double any double-quotes inside each token, wrap each token in
// double quotes, and join the tokens with AND. Punctuation in the input can
// therefore never change the parse. Returns "" when there are no tokens.
func BuildFTSQuery(s string) string {
	tokens := strings.Fields(s)
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		tok = strings.ReplaceAll(tok, `"`, `""`)
		parts = append(parts, `"`+tok+`"`)
	}
	return strings.Join(parts, " AND ")
}

package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultBundleTokens = 400
	maxBundleTokens     = 2000
	bundleFactRunes     = 400
	bundleEpisodeRunes  = 600
)

type bundleFact struct {
	ID        string `json:"id"`
	Claim     string `json:"claim"`
	ValidFrom string `json:"valid_from"`
}

type bundleEpisode struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	TS     string `json:"ts"`
	Source string `json:"source"`
}

type bundleResponse struct {
	AsOf       string          `json:"as_of"`
	Scope      string          `json:"scope"`
	Facts      []bundleFact    `json:"facts"`
	Episodes   []bundleEpisode `json:"episodes"`
	Boundaries []string        `json:"boundaries"`
	Note       string          `json:"note"`
}

// tokens estimates the response's text cost at four runes per token.
func (b *bundleResponse) tokens() int {
	n := 0
	for _, f := range b.Facts {
		n += utf8.RuneCountInString(f.Claim)
	}
	for _, e := range b.Episodes {
		n += utf8.RuneCountInString(e.Text)
	}
	return (n + 3) / 4
}

// handleBundle answers GET /bundle (docs/protocol.md §7): a compact context
// card for one granted scope, trimmed to the requested token budget.
func (s *Server) handleBundle(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	q := r.URL.Query()
	scope := strings.TrimSpace(q.Get("scope"))
	if scope == "" {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", "scope is required")
		return
	}
	if !validInternalReadScope(scope) {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", "unknown scope")
		return
	}
	if !containsScope(p.InternalScopes, scope) {
		writeHTTPError(w, http.StatusForbidden, "scope_denied", "scope is not granted to this token")
		return
	}
	maxTokens := defaultBundleTokens
	if raw := strings.TrimSpace(q.Get("max_tokens")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeHTTPError(w, http.StatusBadRequest, "invalid_input", "max_tokens must be a positive integer")
			return
		}
		if n > maxBundleTokens {
			n = maxBundleTokens
		}
		maxTokens = n
	}
	now := time.Now().UTC()
	if s.Now != nil {
		now = s.Now().UTC()
	}
	facts, err := s.dataStore(r.Context()).ListFacts(r.Context(), scope, 200)
	if err != nil {
		writeHTTPError(w, http.StatusInternalServerError, "internal", "could not read facts")
		return
	}
	eps, err := s.dataStore(r.Context()).RecentEpisodes(r.Context(), scope, 30)
	if err != nil {
		writeHTTPError(w, http.StatusInternalServerError, "internal", "could not read episodes")
		return
	}
	resp := bundleResponse{AsOf: now.Format(time.RFC3339), Scope: scope, Facts: []bundleFact{}, Episodes: []bundleEpisode{}, Boundaries: []string{}}
	// Negative context: always delivered in full, outside the token budget.
	bounds, err := s.dataStore(r.Context()).ActiveBoundariesFor(r.Context(), scope)
	if err != nil {
		writeHTTPError(w, http.StatusInternalServerError, "internal", "could not read boundaries")
		return
	}
	for _, b := range bounds {
		resp.Boundaries = append(resp.Boundaries, b.Rule)
	}
	for _, f := range facts {
		resp.Facts = append(resp.Facts, bundleFact{ID: f.ID, Claim: capRunes(f.Claim, bundleFactRunes), ValidFrom: f.ValidFrom})
	}
	for _, e := range eps {
		resp.Episodes = append(resp.Episodes, bundleEpisode{
			ID: e.ID, Text: capRunes(e.Text, bundleEpisodeRunes), TS: e.TS.Format(time.RFC3339), Source: e.Source,
		})
	}
	// Trim the oldest episodes first, then the oldest facts, until the budget
	// fits (or nothing is left).
	trimmed := false
	for resp.tokens() > maxTokens && len(resp.Episodes) > 0 {
		resp.Episodes = resp.Episodes[:len(resp.Episodes)-1]
		trimmed = true
	}
	for resp.tokens() > maxTokens && len(resp.Facts) > 0 {
		resp.Facts = resp.Facts[:len(resp.Facts)-1]
		trimmed = true
	}
	switch {
	case trimmed:
		resp.Note = "trimmed to fit the token budget"
	case len(resp.Facts) == 0 && len(resp.Episodes) == 0:
		resp.Note = "nothing stored in this scope yet"
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func writeHTTPError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": msg})
}

func validInternalReadScope(s string) bool {
	switch s {
	case "identity", "work", "voice", "preferences", "projects":
		return true
	default:
		return false
	}
}

func containsScope(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func capRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}

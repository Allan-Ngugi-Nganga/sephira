// Package mcp exposes the Sephira memory service as MCP tools over stdio.
package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/embed"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// Version is the current Sephira release version.
const Version = "0.18.1"

const (
	toolDescription = "Search the user's AI conversation history for matching episodes."
	snippetMaxRunes = 500
	maxQueryRunes   = 200
)

// SearchInput is the typed input for search_memory.
type SearchInput struct {
	Query  string   `json:"query" jsonschema:"plain text search terms"`
	Scopes []string `json:"scopes,omitempty" jsonschema:"optional scopes to narrow the search"`
	Limit  int      `json:"limit,omitempty" jsonschema:"max results, default 5, max 20"`
	Since  string   `json:"since,omitempty" jsonschema:"optional RFC3339 lower bound on episode time"`
	Until  string   `json:"until,omitempty" jsonschema:"optional RFC3339 upper bound on episode time"`
}

// Match is one entry in the search_memory response.
type Match struct {
	EpisodeID string  `json:"episode_id"`
	FactID    string  `json:"fact_id,omitempty"`
	Text      string  `json:"text"`
	Source    string  `json:"source"`
	Role      string  `json:"role"`
	TS        string  `json:"ts"`
	Score     float64 `json:"score"`
}

// SearchOutput is the structured output for search_memory.
type SearchOutput struct {
	Query     string  `json:"query"`
	Matches   []Match `json:"matches"`
	Truncated bool    `json:"truncated"`
	Retrieval string  `json:"retrieval"`
}

// Server holds the tool handlers. scopes and actor override the stdio
// defaults (SEPHIRA_SCOPES and "stdio") for an authenticated HTTP principal.
type Server struct {
	store    store.Data
	embedder embed.Embedder
	scopes   map[string]bool
	actor    string
}

// who is the audit actor: the authenticated client on HTTP, "stdio" otherwise.
func (s *Server) who() string {
	if s.actor != "" {
		return s.actor
	}
	return "stdio"
}

// readScopes is the canonical order of the five read scopes.
var readScopes = []string{"identity", "work", "voice", "preferences", "projects"}

// granted returns the scopes granted to this stdio server. SEPHIRA_SCOPES is a
// comma- or space-separated list (e.g. "work,projects" or "work projects");
// "propose" is the write grant. Unset grants every read scope and propose.
// Names outside the five scopes and propose are ignored.
func (s *Server) granted() map[string]bool {
	if s.scopes != nil {
		return s.scopes
	}
	g := map[string]bool{}
	raw := strings.TrimSpace(os.Getenv("SEPHIRA_SCOPES"))
	if raw == "" {
		for _, sc := range readScopes {
			g[sc] = true
		}
		g["propose"] = true
		return g
	}
	for _, tok := range strings.Fields(strings.ReplaceAll(raw, ",", " ")) {
		if tok == "propose" || validScope(tok) {
			g[tok] = true
		}
	}
	return g
}

// auditDenied records a refused call in the audit chain: the requested scope
// and query hash are kept, never contents, and no result ids.
func (s *Server) auditDenied(ctx context.Context, action, scope, queryHash string) error {
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       s.who(),
		Action:      action,
		Scope:       scope,
		QueryHash:   queryHash,
		ResultIDs:   []string{},
		ResultCount: 0,
	}); err != nil {
		return fmt.Errorf("audit %s: %w", action, err)
	}
	return nil
}

// effectiveScopes validates requested scopes against the grant. An empty
// request defaults to the granted read scopes in canonical order.
func (s *Server) effectiveScopes(requested []string) ([]string, error) {
	g := s.granted()
	if len(requested) == 0 {
		out := make([]string, 0, len(readScopes))
		for _, sc := range readScopes {
			if g[sc] {
				out = append(out, sc)
			}
		}
		return out, nil
	}
	out := make([]string, 0, len(requested))
	for _, raw := range requested {
		sc := strings.TrimSpace(raw)
		if !validScope(sc) || !g[sc] {
			return nil, scopeDenied(sc)
		}
		out = append(out, sc)
	}
	return out, nil
}

// NewServer builds an MCP server with the Sephira tools registered. Hybrid
// retrieval uses the bundled local embedder unless SEPHIRA_EMBED_URL and
// SEPHIRA_EMBED_MODEL select an HTTP endpoint (or SEPHIRA_EMBED=off disables it).
func NewServer(st store.Data) *mcp.Server {
	return newMCPServer(&Server{store: st, embedder: embed.FromEnv()})
}

// NewScopedServer builds an MCP server for one authenticated principal: the
// granted scopes are exactly scopes (identity, work, voice, preferences,
// projects, propose) and audit rows carry actor.
func NewScopedServer(st store.Data, scopes []string, actor string) *mcp.Server {
	g := map[string]bool{}
	for _, sc := range scopes {
		sc = strings.TrimSpace(sc)
		if sc == "propose" || validScope(sc) {
			g[sc] = true
		}
	}
	return newMCPServer(&Server{store: st, embedder: embed.FromEnv(), scopes: g, actor: actor})
}

// PublicToolsList returns the JSON body of a tools/list result for the four
// Sephira tools. It is built once from the real MCP server (so the schemas
// cannot drift from what authenticated clients see) and touches no store —
// handlers are never invoked here. Used only for unauthenticated tool
// discovery; every tool call still requires OAuth.
var PublicToolsList = sync.OnceValue(func() json.RawMessage {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv := newMCPServer(&Server{})
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		return nil
	}
	defer ss.Close()
	cl := mcp.NewClient(&mcp.Implementation{Name: "sephira-tools-list", Version: "1"}, nil)
	cs, err := cl.Connect(ctx, ct, nil)
	if err != nil {
		return nil
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		return nil
	}
	b, err := json.Marshal(res)
	if err != nil {
		return nil
	}
	return b
})

func newMCPServer(s *Server) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "sephira", Version: Version}, nil)
	annotations := func(readOnly, destructive, idempotent, openWorld bool) *mcp.ToolAnnotations {
		return &mcp.ToolAnnotations{
			ReadOnlyHint:    readOnly,
			DestructiveHint: &destructive,
			IdempotentHint:  idempotent,
			OpenWorldHint:   &openWorld,
		}
	}
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "search_memory",
		Description: toolDescription,
		Annotations: annotations(true, false, true, false),
	}, s.handleSearch)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_context",
		Description: "Return active facts for a scope within a token budget.",
		Annotations: annotations(true, false, true, false),
	}, s.handleGetContext)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "remember",
		Description: "Propose a fact from a source episode for the user to review.",
		Annotations: annotations(false, false, false, false),
	}, s.handleRemember)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_episode",
		Description: "Return the full record for one episode by id.",
		Annotations: annotations(true, false, true, false),
	}, s.handleGetEpisode)
	return srv
}

// HandleSearch is the in-process entry point behind search_memory; tests call
// it directly.
func (s *Server) HandleSearch(ctx context.Context, in SearchInput) (SearchOutput, error) {
	out := SearchOutput{Query: in.Query, Matches: []Match{}, Retrieval: "keyword"}
	n := utf8.RuneCountInString(in.Query)
	if n < 1 || n > maxQueryRunes {
		return out, fmt.Errorf("query must be between 1 and %d characters", maxQueryRunes)
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}
	since, err := parseTimeBound(in.Since)
	if err != nil {
		return out, fmt.Errorf("since: %w", err)
	}
	until, err := parseTimeBound(in.Until)
	if err != nil {
		return out, fmt.Errorf("until: %w", err)
	}
	if !since.IsZero() && !until.IsZero() && until.Before(since) {
		return out, errors.New("until must not be before since")
	}
	qsum := sha256.Sum256([]byte(in.Query))
	queryHash := hex.EncodeToString(qsum[:])
	scopes, err := s.effectiveScopes(in.Scopes)
	if err != nil {
		if aerr := s.auditDenied(ctx, "search_denied", strings.Join(in.Scopes, " "), queryHash); aerr != nil {
			return out, aerr
		}
		return out, err
	}
	var hits []store.Hit
	var truncated bool
	usedHybrid := false
	// An empty effective set means the grant holds no read scope: return no
	// hits without querying the store (an empty filter there means "all").
	if len(scopes) > 0 {
		if s.embedder != nil {
			// Embedding failures never fail the tool; they fall back to keyword.
			if vecs, eerr := s.embedder.Embed(ctx, []string{in.Query}); eerr == nil && len(vecs) == 1 && len(vecs[0]) > 0 {
				hh, herr := s.store.SearchHybrid(ctx, in.Query, vecs[0], s.embedder.Model(), limit+1, since, until, scopes)
				if herr != nil {
					return out, herr
				}
				if len(hh) > limit {
					truncated = true
					hh = hh[:limit]
				}
				hits = hh
				usedHybrid = true
			}
		}
		if !usedHybrid {
			hits, truncated, err = s.store.Search(ctx, in.Query, limit, since, until, scopes)
			if err != nil {
				return out, err
			}
		} else {
			out.Retrieval = "hybrid"
		}
	}
	for _, h := range hits {
		out.Matches = append(out.Matches, Match{
			EpisodeID: h.EpisodeID,
			FactID:    h.FactID,
			Text:      capRunes(h.Text, snippetMaxRunes),
			Source:    h.Source,
			Role:      h.Role,
			TS:        h.TS,
			Score:     h.Score,
		})
	}
	out.Truncated = truncated
	resultIDs := make([]string, 0, len(out.Matches))
	for _, m := range out.Matches {
		resultIDs = append(resultIDs, m.EpisodeID)
	}
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       s.who(),
		Action:      "search",
		Scope:       strings.Join(scopes, " "),
		QueryHash:   queryHash,
		ResultIDs:   resultIDs,
		ResultCount: len(resultIDs),
	}); err != nil {
		return SearchOutput{}, fmt.Errorf("audit search: %w", err)
	}
	return out, nil
}

func (s *Server) handleSearch(ctx context.Context, _ *mcp.CallToolRequest, in SearchInput) (*mcp.CallToolResult, SearchOutput, error) {
	out, err := s.HandleSearch(ctx, in)
	if err != nil {
		return nil, SearchOutput{}, err
	}
	return &mcp.CallToolResult{}, out, nil
}

func parseTimeBound(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, errors.New("must be RFC3339")
	}
	return t.UTC(), nil
}

func capRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max])
}
